package synth

import "math"

// Bowed is a bowed string, alone or as a section. A bow drags its string
// into a sawtooth that the instrument's body colors; each player's
// vibrato, pitch and bow pressure wander a little, and a section's players
// spread across the stage, never quite together.
type Bowed struct {
	// Players is how many play each note; 0 is 1.
	Players int
	// Spread is how far the players stray from the pitch, in cents.
	Spread float64
	// Vibrato is the vibrato's depth in cents, and VibratoRate its speed
	// in hertz; 0 is 5.5. Vibrato comes in after the note has begun.
	Vibrato, VibratoRate float64
	// Attack is how long the bow takes to bring the note in, in seconds,
	// for a soft note; a hard one speaks faster.
	Attack float64
	// Release is how long the note rings once the bow lifts, in seconds.
	Release float64
	// Brightness, from 0 to 1, is how much of the string's upper partials
	// the bow draws out.
	Brightness float64
	// Bow is how much of the bow's hiss is heard, from 0 to 1.
	Bow float64
	// Body is the resonances of the instrument's body.
	Body []Band
	// Width spreads a section's players across the stereo field, from 0
	// to 1.
	Width float64
	// Gain multiplies the instrument's loudness; 0 is 1.
	Gain float64
}

// The bowed instruments.
var (
	// Strings is a string section; it is audio.Strings.
	Strings = Bowed{Players: 6, Spread: 7, Vibrato: 11, Attack: 0.32, Release: 0.55, Brightness: 0.45, Bow: 0.25,
		Width: 0.85, Gain: 0.9, Body: []Band{
			{Freq: 260, Q: 1.6, Gain: 4}, {Freq: 520, Q: 2, Gain: 2}, {Freq: 1300, Q: 1, Gain: -3},
			{Freq: 2600, Q: 1, Gain: 3}, {Freq: 5500, Q: 0.7, Gain: -8}, {Kind: LowCut, Freq: 60},
		}}
	// Violin is a solo violin.
	Violin = Bowed{Players: 1, Vibrato: 18, VibratoRate: 5.8, Attack: 0.12, Release: 0.3, Brightness: 0.55, Bow: 0.5,
		Width: 0, Gain: 0.9, Body: violinBody}
	// Cello is a solo cello.
	Cello = Bowed{Players: 1, Vibrato: 15, VibratoRate: 5.2, Attack: 0.16, Release: 0.4, Brightness: 0.45, Bow: 0.45,
		Width: 0, Gain: 1.1, Body: []Band{
			{Freq: 100, Q: 2.6, Gain: 6}, {Freq: 200, Q: 2.8, Gain: 5}, {Freq: 410, Q: 2.4, Gain: 3},
			{Freq: 800, Q: 1.2, Gain: -4}, {Freq: 1700, Q: 1, Gain: 3}, {Freq: 4200, Q: 0.7, Gain: -9},
			{Kind: LowCut, Freq: 55},
		}}
	// StringPad is a section held softly under a piece: slow and dark.
	StringPad = Bowed{Players: 6, Spread: 9, Vibrato: 7, Attack: 0.9, Release: 1.3, Brightness: 0.18, Bow: 0.1,
		Width: 1, Gain: 0.8, Body: []Band{
			{Freq: 240, Q: 1.4, Gain: 3}, {Freq: 2400, Q: 0.8, Gain: -2}, {Kind: HighCut, Freq: 4200},
			{Kind: LowCut, Freq: 60},
		}}
)

type bowedPlayer struct {
	osc         Osc
	detune      float64
	vibPhase    float64
	vibRate     float64
	drift       *Drift
	gl, gr      float64
	delay, wait int
}

type bowedVoice struct {
	players     []bowedPlayer
	f0          float64
	rate        int
	vib         float64
	vibIn       float64
	vibStep     float64
	vibAmt      float64
	env         *Envelope
	tone, toneR Filter
	toneEvery   int
	bright      float64
	pressure    *Drift
	noise       Noise
	hiss        Filter
	hissGain    float64
	body        EQ
	bodyR       EQ
	gain        float64
	n           int
}

// Voice returns the voice of a bowed note.
func (b Bowed) Voice(n Note) Voice {
	vel := clamp(n.Velocity, 0, 1)
	rng := n.Rand(2)
	players := max(b.Players, 1)
	vibRate := b.VibratoRate
	if vibRate == 0 {
		vibRate = 5.5
	}
	attack := b.Attack * (1.25 - 0.6*vel)
	release := b.Release
	if release == 0 {
		release = 0.4
	}
	v := &bowedVoice{
		f0: n.Freq(), rate: n.Rate, vib: b.Vibrato,
		env:      NewEnvelope(n.Rate, attack, 3, 0.85, release),
		pressure: NewDrift(n.Rate, 1.3, mix(n.Seed, 7)),
		noise:    NewNoise(mix(n.Seed, 8)),
		hiss:     BandPass(n.Rate, clamp(n.Freq()*6, 1800, 7000), 0.7),
		hissGain: 0.05 * b.Bow,
		body:     NewEQ(n.Rate, b.Body...),
		bodyR:    NewEQ(n.Rate, b.Body...),
	}
	// Vibrato comes in a quarter second into the note, over half a
	// second.
	v.vibStep = 1 / (0.5 * float64(n.Rate))
	v.vibIn = -0.25 * float64(n.Rate) * v.vibStep
	v.bright = clamp(b.Brightness*(0.6+0.6*vel), 0.02, 1)
	v.tone = LowPass(n.Rate, v.cutoff(1), 0.6)
	v.toneR = v.tone

	for i := range players {
		p := bowedPlayer{osc: Osc{Wave: Saw, Phase: rng.Float64()}, vibPhase: rng.Float64(),
			vibRate: vibRate * (0.92 + 0.16*rng.Float64()), drift: NewDrift(n.Rate, 0.8, mix(n.Seed, uint64(i)+20))}
		if players > 1 {
			p.detune = (rng.Float64()*2 - 1) * b.Spread
			// A section never starts together.
			p.delay = int(rng.Float64() * 0.035 * float64(n.Rate))
			at := (float64(i)/float64(players-1)*2 - 1) * b.Width
			p.gl, p.gr = pan(at)
		} else {
			p.gl, p.gr = 1, 1
		}
		v.players = append(v.players, p)
	}
	g := b.Gain
	if g == 0 {
		g = 1
	}
	v.gain = g * 0.22 * math.Pow(vel, 1.2) / math.Sqrt(float64(players))
	return v
}

// cutoff returns where the bow's tone rolls off at a level of the bow.
func (v *bowedVoice) cutoff(level float64) float64 {
	return clamp(v.f0*(2+16*v.bright*(0.5+0.5*level)), 500, 0.45*float64(v.rate))
}

func (v *bowedVoice) Next() (float64, float64) {
	e := v.env.Next()
	pressure := 1 + 0.06*v.pressure.Next()
	if v.n%32 == 0 {
		f := LowPass(v.rate, v.cutoff(e*pressure), 0.6)
		v.tone.Set(f)
		v.toneR.Set(f)
	}
	v.n++
	if v.vibIn < 1 {
		v.vibIn += v.vibStep
	}
	vib := v.vib * clamp(v.vibIn, 0, 1)
	var l, r float64
	for i := range v.players {
		p := &v.players[i]
		if p.wait < p.delay {
			p.wait++
			continue
		}
		c := p.detune + vib*sine(p.vibPhase) + 3*p.drift.Next()
		p.vibPhase += p.vibRate / float64(v.rate)
		if p.vibPhase >= 1 {
			p.vibPhase--
		}
		s := p.osc.Next(v.f0*cents(c), v.rate)
		l += s * p.gl
		r += s * p.gr
	}
	hiss := v.hiss.Process(v.noise.Next()) * v.hissGain * float64(len(v.players))
	a := e * pressure * v.gain
	l = v.body.Process(v.tone.Process(l+hiss)) * a
	r = v.bodyR.Process(v.toneR.Process(r+hiss)) * a
	return l, r
}

func (v *bowedVoice) Release() { v.env.Release() }

func (v *bowedVoice) Done() bool { return v.env.Done() }
