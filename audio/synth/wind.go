package synth

import "math"

// Wind is a woodwind: a tone of a few harmonics carried on breath, with a
// breathy "chiff" as the note speaks and a vibrato that swells the tone as
// it bends it.
type Wind struct {
	// Harmonics are the levels of the tone's harmonics, the fundamental
	// first.
	Harmonics []float64
	// Breath is how much breath is heard beside the tone, from 0 to 1.
	Breath float64
	// Chiff is how loud the burst of air is as the note speaks, from 0
	// to 1.
	Chiff float64
	// Vibrato is the vibrato's depth in cents; it comes in after the note
	// has begun, at 5 hertz.
	Vibrato float64
	// Attack and Release are how long the note takes to speak and to stop,
	// in seconds.
	Attack, Release float64
	// Brightness, from 0 to 1, is how much a strong breath brings out the
	// upper harmonics.
	Brightness float64
	// Gain multiplies the instrument's loudness; 0 is 1.
	Gain float64
}

// The woodwinds.
var (
	// Flute is a concert flute.
	Flute = Wind{Harmonics: []float64{1, 0.32, 0.14, 0.07, 0.035, 0.02}, Breath: 0.5, Chiff: 0.6,
		Vibrato: 13, Attack: 0.07, Release: 0.14, Brightness: 0.5}
	// Clarinet is a clarinet in its warm low register: its odd harmonics
	// sing over the even ones.
	Clarinet = Wind{Harmonics: []float64{1, 0.04, 0.5, 0.05, 0.3, 0.04, 0.16, 0.03, 0.08, 0.02, 0.04},
		Breath: 0.18, Chiff: 0.25, Vibrato: 4, Attack: 0.05, Release: 0.1, Brightness: 0.45, Gain: 0.9}
)

type windVoice struct {
	amps     []float64
	f0       float64
	rate     int
	phase    float64
	env      *Envelope
	vib      float64
	vibIn    float64
	vibStep  float64
	vibPhase float64
	drift    *Drift
	noise    Noise
	breathF  Filter
	breathH  Filter
	breath   float64
	chiff    float64
	chiffF   Filter
	fall     float64
	gain     float64
	gl, gr   float64
}

// Voice returns the voice of a wind note.
func (w Wind) Voice(n Note) Voice {
	vel := clamp(n.Velocity, 0, 1)
	f0 := n.Freq()
	release := w.Release
	if release == 0 {
		release = 0.12
	}
	v := &windVoice{
		f0: f0, rate: n.Rate, vib: w.Vibrato,
		env:     NewEnvelope(n.Rate, w.Attack*(1.3-0.6*vel), 2, 0.9, release),
		drift:   NewDrift(n.Rate, 1.5, mix(n.Seed, 3)),
		noise:   NewNoise(mix(n.Seed, 4)),
		breathF: BandPass(n.Rate, f0, 6),
		breathH: BandPass(n.Rate, clamp(f0*4, 1500, 8000), 0.6),
		breath:  w.Breath,
		chiff:   w.Chiff * (0.5 + 0.5*vel),
		chiffF:  BandPass(n.Rate, clamp(f0*3, 800, 9000), 1.4),
		fall:    t60(0.06, n.Rate),
	}
	v.vibStep = 1 / (0.4 * float64(n.Rate))
	v.vibIn = -0.3 * float64(n.Rate) * v.vibStep
	v.vibPhase = n.Rand(5).Float64()
	// A strong breath brings out the upper harmonics.
	tilt := 0.35 + 0.65*clamp(w.Brightness*(0.5+vel), 0, 1.5)
	var total float64
	for k, a := range w.Harmonics {
		if float64(k+1)*f0 >= 0.45*float64(n.Rate) {
			break
		}
		a *= math.Pow(tilt, float64(k))
		v.amps = append(v.amps, a)
		total += math.Abs(a)
	}
	g := w.Gain
	if g == 0 {
		g = 1
	}
	v.gain = g * 0.26 * math.Pow(vel, 1.1) / max(total, 1e-9) * 1.4
	v.gl, v.gr = pan(0)
	return v
}

func (v *windVoice) Next() (float64, float64) {
	e := v.env.Next()
	if v.vibIn < 1 {
		v.vibIn += v.vibStep
	}
	vibIn := clamp(v.vibIn, 0, 1)
	vs := sine(v.vibPhase)
	v.vibPhase += 5.0 / float64(v.rate)
	if v.vibPhase >= 1 {
		v.vibPhase--
	}
	c := v.vib*vibIn*vs + 2*v.drift.Next()
	f := v.f0 * cents(c)
	v.phase += f / float64(v.rate)
	v.phase -= math.Floor(v.phase)
	// The harmonics by the recurrence sin((k+1)θ) = 2cosθ·sin(kθ) − sin((k−1)θ).
	var tone float64
	th := 2 * math.Pi * v.phase
	s1, c1 := math.Sincos(th)
	prev, cur := 0.0, s1
	for _, a := range v.amps {
		tone += a * cur
		prev, cur = cur, 2*c1*cur-prev
	}
	// The vibrato swells the tone a little as it bends it.
	tone *= 1 + 0.08*vibIn*vs
	nz := v.noise.Next()
	breath := v.breath * (0.35*v.breathF.Process(nz)*6 + 0.05*v.breathH.Process(nz))
	out := (tone + breath) * e
	if v.chiff > 1e-4 {
		out += v.chiffF.Process(nz) * v.chiff * 0.6
		v.chiff *= v.fall
	}
	out *= v.gain
	return out * v.gl, out * v.gr
}

func (v *windVoice) Release() { v.env.Release() }

func (v *windVoice) Done() bool { return v.env.Done() }
