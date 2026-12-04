package synth

import "math"

// Mallet is a struck bar, plate, tine or bell: its Modes, set ringing by a
// mallet whose hardness decides which of them speak.
type Mallet struct {
	// Modes are the instrument's resonances. Their decays are a middle
	// C's: lower notes ring longer and higher ones shorter.
	Modes []Mode
	// Hardness, from 0 to 1, is how hard the mallet is: a hard one touches
	// briefly and sets the high modes ringing.
	Hardness float64
	// Damper is how long a note rings once let go, in seconds, as a damper
	// stops it; 0 lets it ring.
	Damper float64
	// Tremolo is a vibraphone's motor: the rate in hertz at which it pulses
	// the sound, and TremoloDepth how deeply, from 0 to 1.
	Tremolo, TremoloDepth float64
	// Click is how loud the mallet's own knock is, from 0 to 1.
	Click float64
	// Width spreads the instrument's notes across the stereo field by
	// pitch, from 0 to 1.
	Width float64
	// Gain multiplies the instrument's loudness; 0 is 1.
	Gain float64
}

// The struck instruments.
var (
	// Marimba is a marimba: rosewood bars tuned so that their first
	// overtone is two octaves up, over tube resonators.
	Marimba = Mallet{Hardness: 0.35, Click: 0.3, Width: 0.6, Gain: 1.2, Modes: []Mode{
		{Ratio: 1, Decay: 1.3, Gain: 1}, {Ratio: 3.99, Decay: 0.45, Gain: 0.32},
		{Ratio: 10.65, Decay: 0.12, Gain: 0.12}, {Ratio: 1.002, Decay: 0.9, Gain: 0.35},
	}}
	// Vibraphone is a vibraphone: aluminum bars that ring long, pulsed by
	// its motor and stopped by its damper.
	Vibraphone = Mallet{Hardness: 0.4, Damper: 0.25, Tremolo: 5.2, TremoloDepth: 0.3, Click: 0.15, Width: 0.6,
		Modes: []Mode{
			{Ratio: 1, Decay: 7, Gain: 1}, {Ratio: 3.98, Decay: 2.2, Gain: 0.25},
			{Ratio: 9.9, Decay: 0.6, Gain: 0.08},
		}}
	// Glockenspiel is a glockenspiel: small steel bars, bright and long.
	Glockenspiel = Mallet{Hardness: 0.8, Click: 0.2, Width: 0.5, Gain: 0.7, Modes: []Mode{
		{Ratio: 1, Decay: 4.5, Gain: 1}, {Ratio: 2.756, Decay: 1.6, Gain: 0.35},
		{Ratio: 5.404, Decay: 0.7, Gain: 0.15}, {Ratio: 8.933, Decay: 0.3, Gain: 0.06},
	}}
	// Celesta is a celesta: felt hammers on steel plates over wooden
	// resonators, soft and sweet, with dampers.
	Celesta = Mallet{Hardness: 0.3, Damper: 0.35, Click: 0.08, Width: 0.5, Gain: 0.9, Modes: []Mode{
		{Ratio: 1, Decay: 2.6, Gain: 1}, {Ratio: 2, Decay: 0.9, Gain: 0.08},
		{Ratio: 3.93, Decay: 0.5, Gain: 0.1}, {Ratio: 1.0015, Decay: 2.2, Gain: 0.3},
	}}
	// MusicBox is a music box: plucked steel teeth on a wooden box.
	MusicBox = Mallet{Hardness: 0.9, Click: 0.35, Width: 0.4, Gain: 0.8, Modes: []Mode{
		{Ratio: 1, Decay: 2.4, Gain: 1}, {Ratio: 2.0, Decay: 0.8, Gain: 0.12},
		{Ratio: 5.93, Decay: 0.5, Gain: 0.2}, {Ratio: 16.6, Decay: 0.12, Gain: 0.08},
	}}
	// TubularBell is a tubular bell, a concert chime; it is audio.Bell.
	TubularBell = Mallet{Hardness: 0.55, Damper: 1.2, Click: 0.1, Width: 0.3, Gain: 0.8, Modes: []Mode{
		{Ratio: 1, Decay: 9, Gain: 0.6}, {Ratio: 1.0012, Decay: 8, Gain: 0.4},
		{Ratio: 2.0, Decay: 6, Gain: 0.45}, {Ratio: 2.76, Decay: 4.5, Gain: 0.6},
		{Ratio: 3.55, Decay: 3.5, Gain: 0.5}, {Ratio: 4.34, Decay: 2.6, Gain: 0.35},
		{Ratio: 5.39, Decay: 1.8, Gain: 0.2}, {Ratio: 6.67, Decay: 1.1, Gain: 0.1},
	}}
	// ChurchBell is a cast bell: its hum an octave below, a minor third
	// in its tone and a long, beating ring.
	ChurchBell = Mallet{Hardness: 0.6, Click: 0.12, Gain: 0.75, Modes: []Mode{
		{Ratio: 0.5, Decay: 14, Gain: 0.5}, {Ratio: 0.5008, Decay: 12, Gain: 0.3},
		{Ratio: 1, Decay: 9, Gain: 0.55}, {Ratio: 1.19, Decay: 7, Gain: 0.45},
		{Ratio: 1.5, Decay: 5.5, Gain: 0.3}, {Ratio: 2, Decay: 4.5, Gain: 0.5},
		{Ratio: 2.0021, Decay: 4, Gain: 0.3}, {Ratio: 2.51, Decay: 3, Gain: 0.25},
		{Ratio: 2.67, Decay: 2.6, Gain: 0.2}, {Ratio: 3.01, Decay: 2, Gain: 0.15},
		{Ratio: 4.1, Decay: 1.4, Gain: 0.1}, {Ratio: 5.2, Decay: 0.9, Gain: 0.05},
	}}
)

type malletVoice struct {
	modes    *Modes
	pulse    []float64
	i        int
	click    float64
	clickF   Filter
	noise    Noise
	fall     float64
	damper   float64
	trem     float64
	tremRate float64
	tremAmt  float64
	gl, gr   float64
	rate     int
	level    follower
}

// Voice returns the voice of a struck note.
func (m Mallet) Voice(n Note) Voice {
	f0 := n.Freq()
	vel := clamp(n.Velocity, 0, 1)
	scale := math.Pow(261.63/f0, 0.45)
	modes := make([]Mode, len(m.Modes))
	for i, md := range m.Modes {
		md.Decay = clamp(md.Decay*scale, 0.03, 40)
		modes[i] = md
	}
	// A hard mallet and a hard blow touch the bar briefly, and a brief
	// touch reaches the high modes.
	hard := clamp(m.Hardness*(0.6+0.6*vel), 0, 1)
	// Even a soft mallet leaves the bar within a period of its note.
	contact := min((0.0045-0.0041*hard)*math.Pow(261.63/f0, 0.15), 0.6/f0)
	length := max(int(contact*float64(n.Rate)), 1)
	pulse := make([]float64, length)
	var sum float64
	for i := range pulse {
		pulse[i] = math.Sin(math.Pi * (float64(i) + 0.5) / float64(length))
		sum += pulse[i]
	}
	for i := range pulse {
		pulse[i] /= sum
	}
	g := m.Gain
	if g == 0 {
		g = 1
	}
	// The modes ring at about their gain for a pulse; the slower the
	// mode's turn per sample, the less a pulse loses.
	g *= 0.3 * math.Pow(vel, 1.3)
	l, r := pan(clamp((float64(n.Pitch)-66)/36, -1, 1) * m.Width * 0.6)
	v := &malletVoice{
		modes:  NewModes(n.Rate, f0, modes),
		pulse:  pulse,
		click:  m.Click * 0.25 * hard,
		clickF: BandPass(n.Rate, clamp(f0*5, 2000, 9000), 0.8),
		noise:  NewNoise(n.Seed),
		fall:   t60(0.012, n.Rate),
		damper: m.Damper,
		gl:     g * l, gr: g * r,
		rate:     n.Rate,
		tremRate: m.Tremolo, tremAmt: m.TremoloDepth,
		level: newFollower(n.Rate),
	}
	return v
}

func (v *malletVoice) Next() (float64, float64) {
	var in float64
	if v.i < len(v.pulse) {
		in = v.pulse[v.i]
		v.i++
	}
	y := v.modes.Next(in)
	if v.click > 1e-5 {
		y += v.clickF.Process(v.noise.Next()) * v.click
		v.click *= v.fall
	}
	if v.tremAmt > 0 {
		y *= 1 - v.tremAmt*0.5*(1-math.Cos(2*math.Pi*v.trem))
		v.trem += v.tremRate / float64(v.rate)
		if v.trem >= 1 {
			v.trem--
		}
	}
	v.level.track(y, y)
	return y * v.gl, y * v.gr
}

func (v *malletVoice) Release() {
	if v.damper > 0 {
		v.modes.Damp(v.damper)
	}
}

func (v *malletVoice) Done() bool {
	return v.i >= len(v.pulse) && v.click <= 1e-5 && v.level.level < silence
}
