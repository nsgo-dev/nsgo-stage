package synth

import "math"

// Choir is a choir singing a vowel: each singer's voice, its own vibrato
// and pitch, shaped by the formants of the vowel.
type Choir struct {
	// Vowel is the vowel sung.
	Vowel Vowel
	// Singers is how many sing each note; 0 is 1.
	Singers int
	// Spread is how far the singers stray from the pitch, in cents.
	Spread float64
	// Vibrato is the vibrato's depth in cents.
	Vibrato float64
	// Attack and Release are how long a note takes to come in and to die
	// away, in seconds.
	Attack, Release float64
	// Breath is how much breath is heard, from 0 to 1.
	Breath float64
	// Gain multiplies the choir's loudness; 0 is 1.
	Gain float64
}

// Vowel is the formants of a sung vowel: the frequencies, widths and
// levels, in decibels, of the resonances that make it.
type Vowel []Formant

// Formant is one resonance of a Vowel.
type Formant struct {
	Freq, Width, Gain float64
}

// Vowels a choir sings.
var (
	Aah = Vowel{{800, 80, 0}, {1150, 90, -6}, {2900, 120, -32}, {3900, 130, -20}, {4950, 140, -50}}
	Ooh = Vowel{{350, 50, 0}, {600, 60, -20}, {2700, 170, -17}, {2900, 180, -14}, {3300, 200, -26}}
	Eeh = Vowel{{350, 60, 0}, {2000, 100, -20}, {2800, 120, -15}, {3600, 150, -40}, {4950, 200, -56}}
	Mmm = Vowel{{250, 60, 0}, {1000, 120, -30}, {2200, 150, -40}}
)

// The choirs.
var (
	// Voices is a choir singing "aah"; it is audio.Choir.
	Voices = Choir{Vowel: Aah, Singers: 5, Spread: 9, Vibrato: 14, Attack: 0.28, Release: 0.6, Breath: 0.25}
	// Humming is a choir humming "ooh", soft and round.
	Humming = Choir{Vowel: Ooh, Singers: 5, Spread: 8, Vibrato: 9, Attack: 0.5, Release: 0.9, Breath: 0.15, Gain: 1.4}
)

type choirVoice struct {
	singers  []bowedPlayer
	f0       float64
	rate     int
	vib      float64
	vibIn    float64
	vibStep  float64
	env      *Envelope
	fl, fr   []Filter
	gains    []float64
	noise    Noise
	breath   float64
	glottal  OnePole
	glottalR OnePole
	gain     float64
}

// Voice returns the voice of a sung note.
func (c Choir) Voice(n Note) Voice {
	vel := clamp(n.Velocity, 0, 1)
	rng := n.Rand(6)
	singers := max(c.Singers, 1)
	release := c.Release
	if release == 0 {
		release = 0.5
	}
	vowel := c.Vowel
	if len(vowel) == 0 {
		vowel = Aah
	}
	v := &choirVoice{
		f0: n.Freq(), rate: n.Rate, vib: c.Vibrato,
		env:    NewEnvelope(n.Rate, c.Attack*(1.2-0.4*vel), 3, 0.9, release),
		noise:  NewNoise(mix(n.Seed, 9)),
		breath: c.Breath * 0.05,
	}
	// The glottis's pulses fall off at about 12 dB an octave.
	v.glottal = NewOnePole(n.Rate, clamp(v.f0*1.5, 150, 2000))
	v.glottalR = v.glottal
	v.vibStep = 1 / (0.6 * float64(n.Rate))
	v.vibIn = -0.2 * float64(n.Rate) * v.vibStep
	for _, f := range vowel {
		// A section's formants blur, each singer's a little apart.
		q := f.Freq / (1.6 * max(f.Width, 10))
		bp := BandPass(n.Rate, f.Freq, q)
		v.fl = append(v.fl, bp)
		v.fr = append(v.fr, bp)
		v.gains = append(v.gains, math.Pow(10, f.Gain/20))
	}
	for i := range singers {
		p := bowedPlayer{osc: Osc{Wave: Saw, Phase: rng.Float64()}, vibPhase: rng.Float64(),
			vibRate: 5.2 * (0.9 + 0.2*rng.Float64()), drift: NewDrift(n.Rate, 1.1, mix(n.Seed, uint64(i)+40))}
		if singers > 1 {
			p.detune = (rng.Float64()*2 - 1) * c.Spread
			p.delay = int(rng.Float64() * 0.05 * float64(n.Rate))
			p.gl, p.gr = pan((float64(i)/float64(singers-1)*2 - 1) * 0.8)
		} else {
			p.gl, p.gr = 1, 1
		}
		v.singers = append(v.singers, p)
	}
	g := c.Gain
	if g == 0 {
		g = 1
	}
	v.gain = g * 1.4 * math.Pow(vel, 1.2) / math.Sqrt(float64(singers))
	return v
}

func (v *choirVoice) Next() (float64, float64) {
	e := v.env.Next()
	if v.vibIn < 1 {
		v.vibIn += v.vibStep
	}
	vib := v.vib * clamp(v.vibIn, 0, 1)
	var l, r float64
	for i := range v.singers {
		p := &v.singers[i]
		if p.wait < p.delay {
			p.wait++
			continue
		}
		c := p.detune + vib*sine(p.vibPhase) + 4*p.drift.Next()
		p.vibPhase += p.vibRate / float64(v.rate)
		if p.vibPhase >= 1 {
			p.vibPhase--
		}
		s := p.osc.Next(v.f0*cents(c), v.rate)
		l += s * p.gl
		r += s * p.gr
	}
	b := v.noise.Next() * v.breath
	l = v.glottal.Process(l) + b
	r = v.glottalR.Process(r) + b
	var ol, or float64
	for i := range v.fl {
		ol += v.fl[i].Process(l) * v.gains[i]
		or += v.fr[i].Process(r) * v.gains[i]
	}
	a := e * v.gain
	return ol * a, or * a
}

func (v *choirVoice) Release() { v.env.Release() }

func (v *choirVoice) Done() bool { return v.env.Done() }

// ElectricPiano is a tine electric piano: a tine struck by a hammer rings
// beside its tone bar, a pickup takes up both and colors them as it
// saturates, and a tremolo moves the sound from side to side.
type ElectricPiano struct {
	// Bark is how much a hard blow drives the pickup, from 0 to 1.
	Bark float64
	// Tremolo is how far the sound moves between the speakers, from 0 to
	// 1; it moves at 4.5 hertz.
	Tremolo float64
	// Gain multiplies the instrument's loudness; 0 is 1.
	Gain float64
}

// Rhodes is a tine electric piano; it is audio.ElectricPiano.
var Rhodes = ElectricPiano{Bark: 0.4, Tremolo: 0.22}

type epianoVoice struct {
	rate     int
	modes    *Modes
	tine     *Modes
	pulse    []float64
	i        int
	drive    float64
	trem     float64
	tremRate float64
	tremAmt  float64
	gain     float64
	env      *Envelope
	level    follower
}

// Voice returns the voice of an electric piano note.
func (e ElectricPiano) Voice(n Note) Voice {
	f0 := n.Freq()
	vel := clamp(n.Velocity, 0, 1)
	midi := float64(n.Pitch)
	decay := clamp(9*math.Pow(2, -(midi-48)/22), 1.2, 12)
	// The tone bar and the tine's fundamental, and the tine's bell-like
	// overtone that blooms on a hard blow and fades fast.
	body := NewModes(n.Rate, f0, []Mode{
		{Ratio: 1, Decay: decay, Gain: 1}, {Ratio: 2, Decay: decay * 0.4, Gain: 0.12 + 0.2*vel},
		{Ratio: 3, Decay: decay * 0.2, Gain: 0.05 * vel},
	})
	tine := NewModes(n.Rate, f0, []Mode{
		{Ratio: 7.1, Decay: 0.18, Gain: 0.18 * vel * vel}, {Ratio: 14.2, Decay: 0.05, Gain: 0.05 * vel},
	})
	length := max(int((0.0025-0.0015*vel)*float64(n.Rate)), 1)
	pulse := make([]float64, length)
	var sum float64
	for i := range pulse {
		pulse[i] = math.Sin(math.Pi * (float64(i) + 0.5) / float64(length))
		sum += pulse[i]
	}
	for i := range pulse {
		pulse[i] /= sum
	}
	g := e.Gain
	if g == 0 {
		g = 1
	}
	return &epianoVoice{
		modes: body, tine: tine, pulse: pulse,
		rate:     n.Rate,
		drive:    1 + 3*e.Bark*vel*vel,
		tremRate: 4.5, tremAmt: e.Tremolo, trem: float64(n.Pitch%7) / 7,
		gain:  g * 0.32 * math.Pow(vel, 1.2),
		env:   NewEnvelope(n.Rate, 0.001, 30, 1, 0.12),
		level: newFollower(n.Rate),
	}
}

func (v *epianoVoice) Next() (float64, float64) {
	var in float64
	if v.i < len(v.pulse) {
		in = v.pulse[v.i]
		v.i++
	}
	x := v.modes.Next(in) + v.tine.Next(in)
	// The pickup saturates softly, more on a hard blow.
	y := math.Tanh(x*v.drive) / v.drive * v.env.Next() * v.gain
	t := math.Sin(2 * math.Pi * v.trem)
	v.trem += v.tremRate / float64(v.rate)
	if v.trem >= 1 {
		v.trem--
	}
	l, r := y*(1-v.tremAmt*t), y*(1+v.tremAmt*t)
	v.level.track(l, r)
	return l, r
}

func (v *epianoVoice) Release() { v.env.Release() }

func (v *epianoVoice) Done() bool {
	return v.env.Done() || (v.i >= len(v.pulse) && v.level.level < silence)
}

// WarmPad is a soft pad of strings and a humming choir, held under a
// piece; it is audio.Pad.
var WarmPad = Stack{
	{Synth: StringPad, Gain: 0.8},
	{Synth: Humming, Gain: 0.45, Velocity: 0.9},
}
