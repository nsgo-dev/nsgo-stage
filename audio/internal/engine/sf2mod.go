package engine

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
)

// sf2Mod is a SoundFont modulator: a source, scaled by an amount and an
// amount source, added to a destination generator when a note starts.
type sf2Mod struct {
	src, dest, amtSrc, trans uint16
	amount                   int16
}

// same reports whether two modulators are the same one, which a zone's
// own replaces rather than adds to.
func (m sf2Mod) same(o sf2Mod) bool {
	return m.src == o.src && m.dest == o.dest && m.amtSrc == o.amtSrc && m.trans == o.trans
}

func parseMods(raw []byte) ([]sf2Mod, error) {
	if len(raw)%10 != 0 {
		return nil, fmt.Errorf("sf2 modulator chunk size %d is not a multiple of 10", len(raw))
	}
	mods := make([]sf2Mod, len(raw)/10)
	for i := range mods {
		r := raw[i*10:]
		mods[i] = sf2Mod{
			src:    binary.LittleEndian.Uint16(r[0:]),
			dest:   binary.LittleEndian.Uint16(r[2:]),
			amount: int16(binary.LittleEndian.Uint16(r[4:])),
			amtSrc: binary.LittleEndian.Uint16(r[6:]),
			trans:  binary.LittleEndian.Uint16(r[8:]),
		}
	}
	return mods, nil
}

// bagMods returns the modulators of bag bagIdx.
func bagMods(bags []rawBag, mods []sf2Mod, bagIdx int) []sf2Mod {
	if bagIdx < 0 || bagIdx+1 >= len(bags) {
		return nil
	}
	start, end := bags[bagIdx].modIdx, bags[bagIdx+1].modIdx
	if start < 0 || end < start || end > len(mods) {
		return nil
	}
	return mods[start:end]
}

// overlay returns base with mods laid over it: each replaces the same
// modulator of base, or joins it.
func overlay(base, mods []sf2Mod) []sf2Mod {
	out := slices.Clone(base)
	for _, m := range mods {
		if i := slices.IndexFunc(out, m.same); i >= 0 {
			out[i] = m
		} else {
			out = append(out, m)
		}
	}
	return out
}

// Modulator sources: the controller palette and flags of the specification.
const (
	modSrcNone       = 0
	modSrcVelocity   = 2
	modSrcKey        = 3
	modSrcPitchWheel = 14
	modSrcWheelRange = 16
	modSrcCC         = 0x80
	modDirNegative   = 0x100
	modPolarBipolar  = 0x200
	modTypeLinear    = 0 << 10
	modTypeConcave   = 1 << 10
	modTypeSwitch    = 3 << 10
	modTransAbsolute = 2
)

// defaultMods are the modulators every zone has unless it replaces them,
// as FluidSynth defines them after the SoundFont 2.04 specification; the
// SoundFonts written for FluidSynth expect them.
var defaultMods = []sf2Mod{
	// Velocity to attenuation, and to the filter for the louder half.
	{src: modSrcVelocity | modDirNegative | modTypeConcave, dest: genInitialAttenuation, amount: 960},
	{src: modSrcVelocity | modDirNegative | modTypeLinear, dest: genInitialFilterFc, amount: -2400,
		amtSrc: modSrcVelocity | modTypeSwitch},
	// The mod wheel and channel pressure to vibrato.
	{src: 13, dest: genVibLfoToPitch, amount: 50},
	{src: modSrcCC | 1, dest: genVibLfoToPitch, amount: 50},
	// Volume and expression to attenuation, and pan.
	{src: modSrcCC | 7 | modDirNegative | modTypeConcave, dest: genInitialAttenuation, amount: 960},
	{src: modSrcCC | 11 | modDirNegative | modTypeConcave, dest: genInitialAttenuation, amount: 960},
	{src: modSrcCC | 10 | modPolarBipolar, dest: genPan, amount: 500},
	// The pitch wheel, scaled by its range.
	{src: modSrcPitchWheel | modPolarBipolar, dest: genFineTune, amount: 12700, amtSrc: modSrcWheelRange},
}

// controllers are the values a channel's controllers rest at: a piece
// never moves them.
var controllers = func() [128]float64 {
	var cc [128]float64
	cc[7] = 100 // Volume
	cc[10] = 64 // Pan, centered
	cc[11] = 127
	return cc
}()

// sourceValue returns a modulator source's value, from -1 to 1, for a note
// of key and velocity from 0 to 127. Values divide by 128, as FluidSynth's
// do, so that 64 is a bipolar source's middle.
func sourceValue(src uint16, key, velocity int) float64 {
	idx := src & 0x7f
	var x float64
	switch {
	case src&modSrcCC != 0:
		x = controllers[idx] / 128
	case idx == modSrcNone:
		return 1
	case idx == modSrcVelocity:
		x = float64(velocity) / 128
	case idx == modSrcKey:
		x = float64(key) / 128
	case idx == modSrcPitchWheel:
		x = 8192.0 / 16384
	case idx == modSrcWheelRange:
		x = 2.0 / 128
	default:
		// Pressures and links rest at 0.
		x = 0
	}
	if src&modDirNegative != 0 {
		x = 1 - x
	}
	bipolar := src&modPolarBipolar != 0
	curve := func(x float64) float64 {
		switch (src >> 10) & 0x3f {
		case 1: // Concave
			if x >= 1 {
				return 1
			}
			return clampFloatVal(-(40.0/96.0)*math.Log10(1-x), 0, 1)
		case 2: // Convex
			if x <= 0 {
				return 0
			}
			return clampFloatVal(1+(40.0/96.0)*math.Log10(x), 0, 1)
		case 3: // Switch
			if x >= 0.5 {
				return 1
			}
			return 0
		}
		return x
	}
	if !bipolar {
		return curve(x)
	}
	// A bipolar source bends each half from the middle outward.
	if x >= 0.5 {
		return curve(2*x - 1)
	}
	return -curve(1 - 2*x)
}

// modDeltas returns what a note's modulators add to each generator.
func modDeltas(z *SF2Zone, key, velocity int) [64]float64 {
	var d [64]float64
	for _, list := range [][]sf2Mod{z.Mods, z.PresetMods} {
		for _, m := range list {
			if m.dest >= 64 || m.src&0x7f == 127 {
				continue // Links to other modulators are not supported.
			}
			v := float64(m.amount) * sourceValue(m.src, key, velocity) * sourceValue(m.amtSrc, key, velocity)
			if m.trans == modTransAbsolute {
				v = math.Abs(v)
			}
			d[m.dest] += v
		}
	}
	return d
}
