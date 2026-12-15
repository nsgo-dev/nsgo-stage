package main

import (
	"math"

	"github.com/nsgo-dev/nsgo-stage/audio/synth"
)

// Saw is a stack of detuned saw waves spread across the stereo field
// through a low-pass filter that an envelope sweeps open on each note:
// with many voices a supersaw for chords and leads, with few and a quick
// sweep a pluck.
type Saw struct {
	// Voices is how many saws sound, and Detune how far apart the
	// outermost are, in cents.
	Voices int
	Detune float64
	// Width spreads the saws from the middle, from 0 to 1.
	Width float64
	// Cutoff is the filter's frequency at rest, and Sweep how far above
	// it the note opens it, falling back over SweepDecay seconds.
	Cutoff, Sweep, SweepDecay float64
	// Resonance rings the filter at its cutoff; 0.707 is flat.
	Resonance float64
	// Attack, Decay, Sustain and Release shape the level, as
	// synth.NewEnvelope does.
	Attack, Decay, Sustain, Release float64
	// Sub adds a sine at the note's pitch, for a bass's weight.
	Sub float64
	// Gain multiplies the sound.
	Gain float64
}

var (
	// Supersaw is a wide, bright chord sound whose slow attack swells
	// after each beat, as a mix ducked by its kick does.
	Supersaw = Saw{Voices: 7, Detune: 38, Width: 0.9, Cutoff: 1400, Sweep: 2600, SweepDecay: 0.5,
		Resonance: 0.8, Attack: 0.11, Decay: 1.2, Sustain: 0.8, Release: 0.18, Gain: 0.55}
	// Lead sings a melody over the chords.
	Lead = Saw{Voices: 3, Detune: 14, Width: 0.35, Cutoff: 2200, Sweep: 2400, SweepDecay: 0.35,
		Resonance: 1.1, Attack: 0.008, Decay: 1.6, Sustain: 0.75, Release: 0.16, Gain: 0.6}
	// Pluck is a short bright note for arpeggios.
	Pluck = Saw{Voices: 2, Detune: 10, Width: 0.6, Cutoff: 500, Sweep: 5200, SweepDecay: 0.16,
		Resonance: 1.4, Attack: 0.002, Decay: 0.45, Sustain: 0, Release: 0.12, Gain: 0.6}
	// SubBass is a round low bass with a little edge.
	SubBass = Saw{Voices: 1, Cutoff: 220, Sweep: 500, SweepDecay: 0.12, Resonance: 0.9,
		Attack: 0.004, Decay: 2, Sustain: 0.85, Release: 0.06, Sub: 1.4, Gain: 0.5}
)

// Voice returns the voice that plays n.
func (s Saw) Voice(n synth.Note) synth.Voice {
	count := max(s.Voices, 1)
	r := n.Rand(1)
	v := &sawVoice{
		saw:   s,
		rate:  n.Rate,
		freq:  n.Freq(),
		level: n.Velocity * s.Gain / math.Sqrt(float64(count)),
		amp:   synth.NewEnvelope(n.Rate, s.Attack, s.Decay, s.Sustain, s.Release),
		oscs:  make([]sawOsc, count),
	}
	for i := range v.oscs {
		spread := 0.0
		if count > 1 {
			spread = float64(i)/float64(count-1)*2 - 1
		}
		a := (spread*s.Width + 1) * math.Pi / 4
		v.oscs[i] = sawOsc{
			osc:   synth.Osc{Wave: synth.Saw, Phase: r.Float64()},
			ratio: math.Pow(2, spread*s.Detune/2/1200),
			left:  math.Cos(a) * math.Sqrt2,
			right: math.Sin(a) * math.Sqrt2,
		}
	}
	v.filterL = synth.LowPass(n.Rate, s.Cutoff+s.Sweep, s.resonance())
	v.filterR = v.filterL
	return v
}

func (s Saw) resonance() float64 {
	if s.Resonance <= 0 {
		return 0.707
	}
	return s.Resonance
}

type sawOsc struct {
	osc         synth.Osc
	ratio       float64
	left, right float64
}

type sawVoice struct {
	saw              Saw
	rate             int
	freq, level      float64
	amp              *synth.Envelope
	oscs             []sawOsc
	sub              synth.Osc
	filterL, filterR synth.Filter
	t                int
}

// retune is how many samples the filter keeps one tuning.
const retune = 16

func (v *sawVoice) Next() (float64, float64) {
	if v.t%retune == 0 {
		sweep := v.saw.Sweep * math.Exp(-float64(v.t)/(v.saw.SweepDecay*float64(v.rate)/6.9))
		f := synth.LowPass(v.rate, v.saw.Cutoff+sweep, v.saw.resonance())
		v.filterL.Set(f)
		v.filterR.Set(f)
	}
	v.t++
	var l, r float64
	for i := range v.oscs {
		o := &v.oscs[i]
		x := o.osc.Next(v.freq*o.ratio, v.rate)
		l += x * o.left
		r += x * o.right
	}
	l, r = v.filterL.Process(l), v.filterR.Process(r)
	if v.saw.Sub > 0 {
		sub := v.sub.Next(v.freq, v.rate) * v.saw.Sub
		l += sub
		r += sub
	}
	g := v.amp.Next() * v.level
	return l * g, r * g
}

func (v *sawVoice) Release() { v.amp.Release() }

func (v *sawVoice) Done() bool { return v.amp.Done() }
