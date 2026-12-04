// Package synth is the synthesizer that plays audio's instruments, and the
// parts to build more with.
//
// An instrument is a Synth: for each note it makes a Voice, which returns
// the note's sound one stereo sample at a time until it is done. The
// built-in instruments model how real ones make their sound: a piano's
// hammered strings, a plucked string, a bow on a string body, a breath in a
// flute, a mallet on a bar, a choir's vowels. Each is a struct whose fields
// shape it, and its presets are values of it, so a variation is a copy with
// a field changed:
//
//	warm := synth.Guitar
//	warm.Brightness = 0.3
//
// A Synth of your own is built from the parts: Osc, Envelope, Filter, EQ,
// Noise, Drift, Delay, String and Modes, and Stack layers instruments.
//
// Every part is deterministic: a note's sound depends only on its Note, so
// its randomness comes from Note.Seed and never from the clock.
package synth

import (
	"math"
	"math/rand/v2"
)

// Note is a note a Synth plays.
type Note struct {
	// Pitch is the MIDI note number: 60 is middle C.
	Pitch int
	// Velocity is how hard the note is played, from 0 to 1.
	Velocity float64
	// Rate is the samples per second the voice returns.
	Rate int
	// Seed is the note's own random seed: the same note of the same
	// composition always has the same seed.
	Seed uint64
}

// Freq returns the note's frequency in hertz, with A4 at 440.
func (n Note) Freq() float64 { return Freq(float64(n.Pitch)) }

// Rand returns random numbers that depend only on the note's seed and
// stream, so that each part of a voice can draw its own.
func (n Note) Rand(stream uint64) *rand.Rand {
	return rand.New(rand.NewPCG(n.Seed, stream^0x9e3779b97f4a7c15))
}

// Freq returns the frequency in hertz of a MIDI pitch, which may fall
// between notes.
func Freq(pitch float64) float64 { return 440 * math.Pow(2, (pitch-69)/12) }

// Voice is one note sounding.
type Voice interface {
	// Next returns the voice's next stereo sample, each channel near the
	// range from -1 to 1.
	Next() (left, right float64)
	// Release lets the note go, as a key or a bow is lifted; the voice
	// then fades as its instrument does.
	Release()
	// Done reports that the voice is silent for good.
	Done() bool
}

// Synth is an instrument: it makes the voice that plays a note.
type Synth interface {
	Voice(n Note) Voice
}

// Func is a Synth written as a function.
type Func func(n Note) Voice

// Voice calls f.
func (f Func) Voice(n Note) Voice { return f(n) }

// Layer is one instrument of a Stack.
type Layer struct {
	Synth Synth
	// Gain multiplies the layer's sound; 0 plays at 1.
	Gain float64
	// Transpose shifts the layer's notes by semitones, such as 12 to
	// double a part an octave up.
	Transpose int
	// Velocity multiplies the velocity of the layer's notes; 0 is 1.
	Velocity float64
}

// Stack plays its layers together as one instrument, such as a piano
// doubled by soft strings.
type Stack []Layer

// Voice returns the layers' voices for n, summed.
func (s Stack) Voice(n Note) Voice {
	v := &stackVoice{voices: make([]Voice, 0, len(s)), gains: make([]float64, 0, len(s))}
	for i, l := range s {
		if l.Synth == nil {
			continue
		}
		ln := n
		ln.Pitch += l.Transpose
		if l.Velocity > 0 {
			ln.Velocity = min(n.Velocity*l.Velocity, 1)
		}
		ln.Seed = mix(n.Seed, uint64(i)+1)
		g := l.Gain
		if g == 0 {
			g = 1
		}
		v.voices = append(v.voices, l.Synth.Voice(ln))
		v.gains = append(v.gains, g)
	}
	return v
}

type stackVoice struct {
	voices []Voice
	gains  []float64
}

func (v *stackVoice) Next() (float64, float64) {
	var l, r float64
	for i, x := range v.voices {
		if x.Done() {
			continue
		}
		a, b := x.Next()
		l += a * v.gains[i]
		r += b * v.gains[i]
	}
	return l, r
}

func (v *stackVoice) Release() {
	for _, x := range v.voices {
		x.Release()
	}
}

func (v *stackVoice) Done() bool {
	for _, x := range v.voices {
		if !x.Done() {
			return false
		}
	}
	return true
}

// mix hashes a seed with a value into a new seed.
func mix(seed, v uint64) uint64 {
	z := seed + v*0x9e3779b97f4a7c15
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// pan returns the left and right gains that place a mono sound at p, from
// -1, left, to 1, right, at equal power.
func pan(p float64) (float64, float64) {
	p = clamp(p, -1, 1)
	a := (p + 1) * math.Pi / 4
	return math.Cos(a) * math.Sqrt2, math.Sin(a) * math.Sqrt2
}

func clamp(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }

// cents returns the frequency ratio of an interval in cents. Voices call
// it every sample for small intervals, so near unison it sums the series
// of the exponential, which is exact to a billionth within a quarter tone.
func cents(c float64) float64 {
	if c > 50 || c < -50 {
		return math.Pow(2, c/1200)
	}
	x := c * (math.Ln2 / 1200)
	return 1 + x*(1+x*(0.5+x*(1.0/6+x*(1.0/24))))
}

// sine returns sin(2πp) for p from 0 to 1, close enough for a vibrato or a
// tremolo and far cheaper than math.Sin.
func sine(p float64) float64 {
	// A parabola per half cycle, refined: off by at most 0.1%.
	x := 2*p - 1 // -1 to 1, the sine's negative half first
	y := 4 * x * (1 - math.Abs(x))
	y = 0.225*(y*math.Abs(y)-y) + y
	return -y
}

// t60 returns the gain per sample that falls by 60 dB in seconds.
func t60(seconds float64, rate int) float64 {
	if seconds <= 0 {
		return 0
	}
	return math.Pow(10, -3/(seconds*float64(rate)))
}

// follower tracks a voice's level, so that a voice can tell when it has
// fallen silent.
type follower struct {
	level float64
	fall  float64
}

func newFollower(rate int) follower { return follower{fall: t60(0.05, rate)} }

func (f *follower) track(l, r float64) {
	a := math.Max(math.Abs(l), math.Abs(r))
	if a > f.level {
		f.level = a
	} else {
		f.level *= f.fall
	}
}

// silence is the level under which a voice counts as silent.
const silence = 2e-5
