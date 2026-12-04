package synth

import "math"

// Piano is a hammered-string piano. Each note is up to three slightly
// detuned strings whose stiff partials ring at their own rates, a quick
// "prompt" sound over a long "aftersound", a felt hammer whose softness
// sets the tone, a knock through the soundboard and dampers that stop the
// strings once the key and the pedal let go.
type Piano struct {
	// Brightness is how much of the upper partials a hard blow brings out,
	// from 0, felt-soft, to 1, a bright concert grand; 0 is 0.5.
	Brightness float64
	// Sustain multiplies how long the strings ring; 0 is 1.
	Sustain float64
	// Detune is how far apart a note's strings are tuned, in cents; 0 is
	// 0.6, and more sounds like an old upright.
	Detune float64
	// Hammer is how loud the hammer's knock and the soundboard's thump
	// are beside the strings; 0 is 1.
	Hammer float64
}

// GrandPiano is a concert grand; it is audio.Piano.
var GrandPiano = Piano{}

// SoftPiano is a felt-muted piano: dark, close and gentle.
var SoftPiano = Piano{Brightness: 0.18, Sustain: 0.75, Detune: 0.8, Hammer: 1.6}

// pianoPartials is the most partials a note rings; bass notes need many.
const pianoPartials = 40

type pianoVoice struct {
	// Each partial is a phasor per string, decaying at the aftersound's
	// rate, plus the prompt sound that dies early.
	re, im, cr, ci []float64
	gl, gr         []float64
	prompt, pfall  []float64
	strings        int
	partials       int

	knock     Noise
	knockLP   OnePole
	knockEnv  float64
	knockFall float64
	board     EQ

	attack, attackStep float64
	damp               float64 // Gain per sample once the dampers fall.
	released, damped   bool
	n                  int
	noDamper           bool
	level              follower
}

// Voice returns the voice of a piano note.
func (p Piano) Voice(n Note) Voice {
	rate := float64(n.Rate)
	f0 := n.Freq()
	vel := clamp(n.Velocity, 0, 1)
	midi := float64(n.Pitch)
	bright := p.Brightness
	if bright == 0 {
		bright = 0.5
	}
	sustain := p.Sustain
	if sustain == 0 {
		sustain = 1
	}
	detune := p.Detune
	if detune == 0 {
		detune = 0.6
	}
	hammer := p.Hammer
	if hammer == 0 {
		hammer = 1
	}
	rng := n.Rand(1)

	v := &pianoVoice{level: newFollower(n.Rate), noDamper: n.Pitch > 88}
	// The lowest notes have one or two strings.
	v.strings = 3
	switch {
	case n.Pitch < 28:
		v.strings = 1
	case n.Pitch < 41:
		v.strings = 2
	}

	// Stiffness bends the partials sharp, more so up the keyboard.
	b := 0.00028 * math.Pow(2, (midi-60)/14)
	// The aftersound of the fundamental, long in the bass and short at the
	// top, and the prompt sound under it.
	after := clamp(50*math.Pow(2, -(midi-21)/19), 1.2, 30) * sustain
	promptT := clamp(after/4, 0.4, 6)
	// The felt's corner: a hard blow brings out the partials above it.
	corner := f0 * (1.2 + (3+14*bright)*math.Pow(vel, 1.4))
	corner = clamp(corner, 180, 9000)
	// The hammer strikes about an eighth of the way along the string,
	// which hushes the partials near multiples of eight.
	strike := 1 / (7.6 + rng.Float64()*0.8)

	notePan := clamp((midi-64)/70, -0.42, 0.42)
	limit := min(0.45*rate, 15000)
	var total float64
	for k := 1; k <= pianoPartials; k++ {
		fk := float64(k) * f0 * math.Sqrt(1+b*float64(k*k))
		if fk >= limit {
			break
		}
		a := (math.Abs(math.Sin(math.Pi*float64(k)*strike)) + 0.12) / math.Pow(float64(k), 0.55)
		a /= math.Pow(1+(fk/corner)*(fk/corner), 0.8)
		if k == 1 && f0 < 110 {
			// A low string's fundamental is weak beside its partials.
			a *= math.Sqrt(f0 / 110)
		}
		// Higher partials lose their energy faster.
		dk := after / (1 + math.Pow(fk/900, 1.15)*0.9) / math.Pow(float64(k), 0.25)
		pk := promptT / (1 + fk/2500)
		total += a
		strs := v.strings
		if k > 8 {
			// Beats matter most in the lower partials; above them one
			// string stands for all.
			strs = 1
		}
		for s := range strs {
			off := 0.0
			if strs > 1 {
				off = (float64(s) - float64(strs-1)/2) * detune * (0.7 + 0.6*rng.Float64())
			}
			f := fk * cents(off)
			w := 2 * math.Pi * f / rate
			r := t60(dk*(0.85+0.3*rng.Float64()), n.Rate)
			v.re = append(v.re, 0)
			// Each partial of each string starts at a phase of its own, so
			// that they do not pile up into a spike.
			ph := 2 * math.Pi * rng.Float64()
			v.im = append(v.im, math.Sin(ph))
			v.re[len(v.re)-1] = math.Cos(ph)
			v.cr = append(v.cr, r*math.Cos(w))
			v.ci = append(v.ci, r*math.Sin(w))
			sp := notePan + 0.12*(float64(s)-float64(strs-1)/2)
			l, rr := pan(sp)
			g := a / float64(strs)
			v.gl = append(v.gl, g*l)
			v.gr = append(v.gr, g*rr)
			v.prompt = append(v.prompt, 1.3)
			v.pfall = append(v.pfall, t60(pk, n.Rate))
		}
		v.partials++
	}
	// Loudness follows the velocity, and every note is about as loud
	// whatever its partials.
	gain := 0.62 * math.Pow(vel, 1.5) / max(total, 1e-9) * math.Pow(clamp(f0/261.63, 0.5, 4), 0.2)
	for i := range v.gl {
		v.gl[i] *= gain
		v.gr[i] *= gain
	}

	// The hammer's knock and the soundboard's thump: a short burst of
	// noise through the board's low resonances.
	v.knock = NewNoise(n.Seed)
	v.knockLP = NewOnePole(n.Rate, 600+2600*vel)
	v.knockEnv = 0.06 * hammer * math.Pow(vel, 1.8) * clamp(1.4-(midi-21)/90, 0.5, 1.4)
	v.knockFall = t60(0.07, n.Rate)
	v.board = NewEQ(n.Rate,
		Band{Freq: 95, Q: 1.8, Gain: 10},
		Band{Freq: 210, Q: 2.2, Gain: 7},
		Band{Freq: 520, Q: 1.5, Gain: 3},
		Band{Kind: LowCut, Freq: 45},
	)

	// The felt touches the string for a millisecond or two, less for a
	// hard blow.
	v.attackStep = 1 / ((0.0008 + 0.0022*(1-vel)) * rate)
	// Dampers stop the bass slower than the treble.
	v.damp = t60(clamp(0.5-(midi-36)/120, 0.12, 0.5), n.Rate)
	return v
}

func (v *pianoVoice) Next() (float64, float64) {
	var l, r float64
	for i := range v.re {
		re := v.re[i]*v.cr[i] - v.im[i]*v.ci[i]
		im := v.re[i]*v.ci[i] + v.im[i]*v.cr[i]
		v.re[i], v.im[i] = re, im
		x := im * (1 + v.prompt[i])
		v.prompt[i] *= v.pfall[i]
		l += x * v.gl[i]
		r += x * v.gr[i]
	}
	if v.attack < 1 {
		v.attack = min(v.attack+v.attackStep, 1)
		a := math.Sin(v.attack * math.Pi / 2)
		l *= a
		r *= a
	}
	if v.knockEnv > 1e-6 {
		k := v.board.Process(v.knockLP.Process(v.knock.Next())) * v.knockEnv
		v.knockEnv *= v.knockFall
		l += k
		r += k
	}
	if v.released && !v.noDamper && !v.damped {
		for i := range v.cr {
			v.cr[i] *= v.damp
			v.ci[i] *= v.damp
		}
		v.damped = true
	}
	v.level.track(l, r)
	if v.n++; v.n%512 == 0 {
		v.prune()
	}
	return l, r
}

// prune drops the partials that have died away, which is most of them
// soon after the blow.
func (v *pianoVoice) prune() {
	k := 0
	for i := range v.re {
		amp := (v.re[i]*v.re[i] + v.im[i]*v.im[i]) * (v.gl[i]*v.gl[i] + v.gr[i]*v.gr[i])
		if amp < 1e-14 {
			continue
		}
		v.re[k], v.im[k], v.cr[k], v.ci[k] = v.re[i], v.im[i], v.cr[i], v.ci[i]
		v.gl[k], v.gr[k], v.prompt[k], v.pfall[k] = v.gl[i], v.gr[i], v.prompt[i], v.pfall[i]
		k++
	}
	v.re, v.im, v.cr, v.ci = v.re[:k], v.im[:k], v.cr[:k], v.ci[:k]
	v.gl, v.gr, v.prompt, v.pfall = v.gl[:k], v.gr[:k], v.prompt[:k], v.pfall[:k]
}

func (v *pianoVoice) Release() { v.released = true }

func (v *pianoVoice) Done() bool {
	return v.attack >= 1 && v.knockEnv <= 1e-6 && v.level.level < silence
}
