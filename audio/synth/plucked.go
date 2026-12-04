package synth

import "math"

// Plucked is a plucked string: a String plucked into the shape a finger
// leaves, sounding through its instrument's body.
type Plucked struct {
	// Decay is how long a middle C rings, in seconds; lower notes ring
	// longer and higher ones shorter.
	Decay float64
	// Brightness, from 0 to 1, is how long the highs ring beside the
	// fundamental.
	Brightness float64
	// Position is where along the string it is plucked, from 0 to 0.5: near
	// the bridge sounds thin and bright, the middle round and hollow.
	Position float64
	// Softness, from 0 to 1, rounds the pluck as a fingertip does, where
	// 0 is a pick.
	Softness float64
	// Mute is how long the string rings once the note is let go, in
	// seconds, as a finger stops it; 0 lets it ring on.
	Mute float64
	// Body is the resonances of the instrument's body.
	Body []Band
	// Width spreads the instrument's notes across the stereo field by
	// pitch, from 0 to 1.
	Width float64
	// Gain multiplies the instrument's loudness; 0 is 1.
	Gain float64
}

// The plucked instruments.
var (
	// Guitar is a nylon-string classical guitar.
	Guitar = Plucked{Decay: 4.5, Brightness: 0.55, Position: 0.17, Softness: 0.45, Mute: 0.12, Width: 0.3,
		Body: []Band{
			{Freq: 98, Q: 2.5, Gain: 7}, {Freq: 204, Q: 3, Gain: 6}, {Freq: 400, Q: 2, Gain: 2},
			{Freq: 1200, Q: 1, Gain: -3}, {Freq: 2800, Q: 1.2, Gain: 2},
			{Kind: LowCut, Freq: 70}, {Kind: HighCut, Freq: 7000},
		}}
	// Harp is a concert harp: round, plucked in the middle, left to ring.
	Harp = Plucked{Decay: 7, Brightness: 0.62, Position: 0.42, Softness: 0.65, Mute: 0.9, Width: 0.55, Gain: 1.1,
		Body: []Band{
			{Freq: 180, Q: 1.4, Gain: 4}, {Freq: 420, Q: 1.6, Gain: 2},
			{Kind: HighShelfBand, Freq: 3500, Gain: -4}, {Kind: LowCut, Freq: 50},
		}}
	// Pizzicato is a section of strings plucked.
	Pizzicato = Plucked{Decay: 0.75, Brightness: 0.4, Position: 0.3, Softness: 0.7, Mute: 0.08, Width: 0.4, Gain: 1.4,
		Body: []Band{
			{Freq: 110, Q: 1.5, Gain: 4}, {Freq: 280, Q: 2, Gain: 5}, {Freq: 460, Q: 2.5, Gain: 3},
			{Freq: 1300, Q: 1.2, Gain: -3}, {Freq: 2500, Q: 1, Gain: 3}, {Kind: LowCut, Freq: 50},
		}}
	// FingerBass is a fingered electric bass; it is audio.Bass.
	FingerBass = Plucked{Decay: 6, Brightness: 0.3, Position: 0.12, Softness: 0.55, Mute: 0.09, Gain: 1.3,
		Body: []Band{
			{Freq: 80, Q: 0.8, Gain: 3}, {Freq: 700, Q: 0.9, Gain: -3},
			{Kind: HighCut, Freq: 2600}, {Kind: LowCut, Freq: 30},
		}}
	// UprightBass is a plucked double bass.
	UprightBass = Plucked{Decay: 2.6, Brightness: 0.28, Position: 0.22, Softness: 0.75, Mute: 0.1, Gain: 1.5,
		Body: []Band{
			{Freq: 62, Q: 2.4, Gain: 6}, {Freq: 115, Q: 2.4, Gain: 5}, {Freq: 260, Q: 1.8, Gain: 2},
			{Kind: HighCut, Freq: 3200}, {Kind: LowCut, Freq: 35},
		}}
)

type pluckedVoice struct {
	str     *String
	body    EQ
	gl, gr  float64
	mute    float64
	release bool
	level   follower
	start   int
}

// Voice returns the voice of a plucked note.
func (p Plucked) Voice(n Note) Voice {
	f0 := n.Freq()
	vel := clamp(n.Velocity, 0, 1)
	decay := p.Decay
	if decay == 0 {
		decay = 4
	}
	decay = clamp(decay*math.Pow(261.63/f0, 0.55), 0.15, 30)
	bright := clamp(p.Brightness*(0.75+0.35*vel), 0, 1)
	str := NewString(n.Rate, f0, decay, bright)

	// A string plucked at x leaves a triangle peaking at x, rounded by the
	// finger and roughened a little, as no two plucks are alike.
	period := str.Period()
	pos := clamp(p.Position, 0.04, 0.5)
	noise := NewNoise(n.Seed)
	shape := make([]float64, period)
	for i := range shape {
		x := (float64(i) + 0.5) / float64(period)
		if x < pos {
			shape[i] = x / pos
		} else {
			shape[i] = (1 - x) / (1 - pos)
		}
		shape[i] += 0.06 * noise.Next()
	}
	// A soft finger and a gentle pluck round the shape's corner.
	soft := clamp(p.Softness+(1-vel)*0.3, 0, 0.98)
	if soft > 0 {
		lp := NewOnePole(n.Rate, f0*(1.5+40*(1-soft)*(1-soft)))
		for pass := 0; pass < 2; pass++ {
			for i := range shape {
				shape[i] = lp.Process(shape[i])
			}
		}
	}
	var mean float64
	for _, x := range shape {
		mean += x
	}
	mean /= float64(len(shape))
	for i := range shape {
		shape[i] -= mean
	}
	str.Pluck(shape)

	g := p.Gain
	if g == 0 {
		g = 1
	}
	g *= 0.32 * math.Pow(vel, 1.3)
	l, r := pan(clamp((float64(n.Pitch)-60)/36, -1, 1) * p.Width * 0.6)
	return &pluckedVoice{
		str:   str,
		body:  NewEQ(n.Rate, p.Body...),
		gl:    g * l,
		gr:    g * r,
		mute:  p.Mute,
		level: newFollower(n.Rate),
	}
}

func (v *pluckedVoice) Next() (float64, float64) {
	y := v.body.Process(v.str.Next(0))
	v.start++
	v.level.track(y, y)
	return y * v.gl, y * v.gr
}

func (v *pluckedVoice) Release() {
	if v.mute > 0 && !v.release && v.str.Decay() > v.mute {
		v.str.SetDecay(v.mute)
	}
	v.release = true
}

func (v *pluckedVoice) Done() bool {
	return v.start > 2*v.str.Period()+64 && v.level.level < silence
}

// The resonances of a violin's body: the air and wood modes, a dip above
// them and the bridge's hill around 2.5 kHz.
var violinBody = []Band{
	{Freq: 280, Q: 3, Gain: 6}, {Freq: 460, Q: 3.2, Gain: 5}, {Freq: 560, Q: 3, Gain: 3},
	{Freq: 1300, Q: 1.2, Gain: -4}, {Freq: 2500, Q: 1, Gain: 5}, {Freq: 5200, Q: 0.8, Gain: -7},
	{Kind: LowCut, Freq: 190},
}
