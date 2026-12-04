package engine

import (
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo-stage/audio/synth"
)

// builtins are the built-in instruments by name, as music names them.
var builtins = map[string]synth.Synth{
	"piano":          synth.GrandPiano,
	"soft_piano":     synth.SoftPiano,
	"electric_piano": synth.Rhodes,
	"guitar":         synth.Guitar,
	"harp":           synth.Harp,
	"pizzicato":      synth.Pizzicato,
	"bass":           synth.FingerBass,
	"upright_bass":   synth.UprightBass,
	"strings":        synth.Strings,
	"violin":         synth.Violin,
	"cello":          synth.Cello,
	"flute":          synth.Flute,
	"clarinet":       synth.Clarinet,
	"marimba":        synth.Marimba,
	"vibraphone":     synth.Vibraphone,
	"glockenspiel":   synth.Glockenspiel,
	"celesta":        synth.Celesta,
	"music_box":      synth.MusicBox,
	"bell":           synth.TubularBell,
	"church_bell":    synth.ChurchBell,
	"choir":          synth.Voices,
	"humming":        synth.Humming,
	"pad":            synth.WarmPad,
}

// builtin returns the built-in instrument a track plays: the one it names,
// or else the nearest to its General MIDI program.
func builtin(name string, program int) synth.Synth {
	if s, ok := builtins[strings.ToLower(strings.TrimSpace(name))]; ok {
		return s
	}
	switch p := program; {
	case p == 4 || p == 5:
		return synth.Rhodes
	case p == 8:
		return synth.Celesta
	case p == 9 || p == 112:
		return synth.Glockenspiel
	case p == 10 || p == 108:
		return synth.MusicBox
	case p == 11:
		return synth.Vibraphone
	case p == 12 || p == 13:
		return synth.Marimba
	case p == 14 || p == 113:
		return synth.TubularBell
	case p == 15 || p == 46 || p == 107:
		return synth.Harp
	case p >= 24 && p <= 31, p >= 104 && p <= 106:
		return synth.Guitar
	case p == 32:
		return synth.UprightBass
	case p >= 33 && p <= 39:
		return synth.FingerBass
	case p == 40 || p == 41 || p == 110:
		return synth.Violin
	case p == 42 || p == 43:
		return synth.Cello
	case p == 45:
		return synth.Pizzicato
	case p == 50 || p == 51:
		return synth.StringPad
	case p >= 44 && p <= 63:
		return synth.Strings
	case p == 52 || p == 54:
		return synth.Voices
	case p == 53:
		return synth.Humming
	case p >= 64 && p <= 71, p == 109, p == 111:
		return synth.Clarinet
	case p >= 72 && p <= 87:
		return synth.Flute
	case p >= 16 && p <= 23, p >= 88 && p <= 103:
		return synth.WarmPad
	}
	return synth.GrandPiano
}

// synthVoice plays the voice of a synth.Synth.
type synthVoice struct {
	m        voiceMeta
	v        synth.Voice
	released bool
	// fade cuts a stolen voice short without a click.
	fade, fadeStep float64
	lvl, fall      float64
	rate           int
}

func newSynthVoice(s synth.Synth, sampleRate, midi int, velocity float64, seed uint64, meta voiceMeta) *synthVoice {
	n := synth.Note{Pitch: midi, Velocity: clampFloatVal(velocity, 0, 1), Rate: sampleRate, Seed: seed}
	return &synthVoice{m: meta, v: s.Voice(n), fade: 1, rate: sampleRate, fall: math.Exp(-1 / (0.05 * float64(sampleRate)))}
}

func (v *synthVoice) meta() *voiceMeta                    { return &v.m }
func (v *synthVoice) release()                            { v.released = true; v.v.Release() }
func (v *synthVoice) active() bool                        { return v.fade > 0 && !v.v.Done() }
func (v *synthVoice) releasing() bool                     { return v.released || v.fadeStep > 0 }
func (v *synthVoice) level() float64                      { return v.lvl }
func (v *synthVoice) reverbSendOverride() (float64, bool) { return 0, false }

func (v *synthVoice) forceRelease() {
	if v.fadeStep == 0 {
		v.fadeStep = 1 / (0.005 * float64(v.rate))
	}
	v.release()
}

func (v *synthVoice) renderSample() (float64, float64) {
	if !v.active() {
		return 0, 0
	}
	l, r := v.v.Next()
	if v.fadeStep > 0 {
		v.fade = max(v.fade-v.fadeStep, 0)
		l, r = l*v.fade, r*v.fade
	}
	if a := max(math.Abs(l), math.Abs(r)); a > v.lvl {
		v.lvl = a
	} else {
		v.lvl *= v.fall
	}
	return l, r
}

// noteSeed returns a note's seed from the score's, its track and its id.
func noteSeed(scoreSeed int64, track int, noteID uint64) uint64 {
	z := uint64(scoreSeed) ^ uint64(track+1)*0x9e3779b97f4a7c15 ^ noteID*0xbf58476d1ce4e5b9
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}
