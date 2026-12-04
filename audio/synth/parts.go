package synth

import "math"

// Wave is the shape of an Osc.
type Wave uint8

const (
	Sine Wave = iota
	Triangle
	// Saw holds every harmonic, as a bowed string or a voice does.
	Saw
	// Square holds the odd harmonics, as a clarinet does.
	Square
)

// Osc is an oscillator. Its saw and square are band-limited, so high notes
// do not alias.
type Osc struct {
	Wave Wave
	// Phase is where the wave is, from 0 to 1; set it to start elsewhere.
	Phase float64
}

// Next returns the wave at its phase and advances it by one sample at freq
// hertz, which may change from sample to sample.
func (o *Osc) Next(freq float64, rate int) float64 {
	dt := freq / float64(rate)
	p := o.Phase
	var y float64
	switch o.Wave {
	case Triangle:
		y = 1 - 4*math.Abs(p-0.5)
	case Saw:
		y = 2*p - 1 - blep(p, dt)
	case Square:
		y = 1.0
		if p >= 0.5 {
			y = -1
		}
		y += blep(p, dt) - blep(math.Mod(p+0.5, 1), dt)
	default:
		y = math.Sin(2 * math.Pi * p)
	}
	o.Phase += dt
	o.Phase -= math.Floor(o.Phase)
	return y
}

// blep smooths a wave's jump at phase 0 over the samples beside it.
func blep(p, dt float64) float64 {
	switch {
	case dt <= 0:
		return 0
	case p < dt:
		t := p / dt
		return t + t - t*t - 1
	case p > 1-dt:
		t := (p - 1) / dt
		return t*t + t + t + 1
	}
	return 0
}

// Envelope shapes a sound's level: it rises over Attack seconds, falls over
// Decay to Sustain while the note is held, and falls over Release once the
// note is let go. Decay and Release are the times to fall by 60 dB.
type Envelope struct {
	level, attack, decay, sustain, release float64
	stage                                  uint8
}

const (
	envAttack uint8 = iota
	envDecay
	envRelease
	envDone
)

// NewEnvelope returns an envelope at rate samples a second.
func NewEnvelope(rate int, attack, decay, sustain, release float64) *Envelope {
	e := &Envelope{sustain: clamp(sustain, 0, 1), decay: t60(decay, rate), release: t60(max(release, 0.003), rate)}
	e.attack = 1 / (max(attack, 0.0005) * float64(rate))
	return e
}

// Next returns the envelope's level, from 0 to 1, and advances it a sample.
func (e *Envelope) Next() float64 {
	switch e.stage {
	case envAttack:
		e.level += e.attack
		if e.level >= 1 {
			e.level, e.stage = 1, envDecay
		}
		// A raised-cosine rise starts and ends without a corner.
		return 0.5 - 0.5*math.Cos(math.Pi*e.level)
	case envDecay:
		e.level = e.sustain + (e.level-e.sustain)*e.decay
	case envRelease:
		e.level *= e.release
		if e.level < silence {
			e.level, e.stage = 0, envDone
		}
	}
	return e.level
}

// Release starts the envelope's release from where it is.
func (e *Envelope) Release() {
	if e.stage == envAttack {
		e.level = 0.5 - 0.5*math.Cos(math.Pi*e.level)
	}
	if e.stage != envDone {
		e.stage = envRelease
	}
}

// Done reports that the envelope has released to silence.
func (e *Envelope) Done() bool { return e.stage == envDone }

// Filter is a two-pole filter (a biquad). Make one with LowPass, HighPass,
// BandPass, Peak, LowShelf or HighShelf; Set retunes it as it runs.
type Filter struct {
	b0, b1, b2, a1, a2 float64
	z1, z2             float64
}

// Process filters one sample.
func (f *Filter) Process(x float64) float64 {
	y := f.b0*x + f.z1
	f.z1 = f.b1*x - f.a1*y + f.z2
	f.z2 = f.b2*x - f.a2*y
	return y
}

// Set takes g's tuning and keeps f's state, so that a sweeping filter does
// not click.
func (f *Filter) Set(g Filter) { f.b0, f.b1, f.b2, f.a1, f.a2 = g.b0, g.b1, g.b2, g.a1, g.a2 }

// biquad returns the filter of the RBJ cookbook's coefficients.
func biquad(b0, b1, b2, a0, a1, a2 float64) Filter {
	return Filter{b0: b0 / a0, b1: b1 / a0, b2: b2 / a0, a1: a1 / a0, a2: a2 / a0}
}

// omega returns a frequency's angle per sample, kept below Nyquist.
func omega(freq float64, rate int) (cos, sin float64) {
	w := 2 * math.Pi * clamp(freq, 1, 0.49*float64(rate)) / float64(rate)
	return math.Cos(w), math.Sin(w)
}

// LowPass passes what is below freq, resonating there by q: 0.707 is flat.
func LowPass(rate int, freq, q float64) Filter {
	c, s := omega(freq, rate)
	a := s / (2 * q)
	return biquad((1-c)/2, 1-c, (1-c)/2, 1+a, -2*c, 1-a)
}

// HighPass passes what is above freq.
func HighPass(rate int, freq, q float64) Filter {
	c, s := omega(freq, rate)
	a := s / (2 * q)
	return biquad((1+c)/2, -(1 + c), (1+c)/2, 1+a, -2*c, 1-a)
}

// BandPass passes a band around freq, narrower as q grows, at its own
// level at freq.
func BandPass(rate int, freq, q float64) Filter {
	c, s := omega(freq, rate)
	a := s / (2 * q)
	return biquad(a, 0, -a, 1+a, -2*c, 1-a)
}

// Peak raises or lowers a band around freq by gain decibels.
func Peak(rate int, freq, q, gain float64) Filter {
	c, s := omega(freq, rate)
	A := math.Pow(10, gain/40)
	a := s / (2 * q)
	return biquad(1+a*A, -2*c, 1-a*A, 1+a/A, -2*c, 1-a/A)
}

// LowShelf raises or lowers what is below freq by gain decibels.
func LowShelf(rate int, freq, gain float64) Filter {
	c, s := omega(freq, rate)
	A := math.Pow(10, gain/40)
	a := s / math.Sqrt2
	r := 2 * math.Sqrt(A) * a
	return biquad(A*((A+1)-(A-1)*c+r), 2*A*((A-1)-(A+1)*c), A*((A+1)-(A-1)*c-r),
		(A+1)+(A-1)*c+r, -2*((A-1)+(A+1)*c), (A+1)+(A-1)*c-r)
}

// HighShelf raises or lowers what is above freq by gain decibels.
func HighShelf(rate int, freq, gain float64) Filter {
	c, s := omega(freq, rate)
	A := math.Pow(10, gain/40)
	a := s / math.Sqrt2
	r := 2 * math.Sqrt(A) * a
	return biquad(A*((A+1)+(A-1)*c+r), -2*A*((A-1)+(A+1)*c), A*((A+1)+(A-1)*c-r),
		(A+1)-(A-1)*c+r, 2*((A-1)-(A+1)*c), (A+1)-(A-1)*c-r)
}

// Band is one band of an EQ: a peak at Freq, or a shelf or a cut by Kind.
type Band struct {
	Kind BandKind
	Freq float64
	// Q is how narrow a peak is, or how resonant a cut; 0 is 0.707.
	Q float64
	// Gain is a peak's or a shelf's gain in decibels.
	Gain float64
}

// BandKind is what a Band does.
type BandKind uint8

const (
	PeakBand BandKind = iota
	LowShelfBand
	HighShelfBand
	LowCut
	HighCut
)

// EQ filters a sound through its bands one after another, such as the
// resonances of an instrument's body.
type EQ []Filter

// NewEQ returns the EQ of bands at rate.
func NewEQ(rate int, bands ...Band) EQ {
	eq := make(EQ, len(bands))
	for i, b := range bands {
		q := b.Q
		if q == 0 {
			q = math.Sqrt2 / 2
		}
		switch b.Kind {
		case LowShelfBand:
			eq[i] = LowShelf(rate, b.Freq, b.Gain)
		case HighShelfBand:
			eq[i] = HighShelf(rate, b.Freq, b.Gain)
		case LowCut:
			eq[i] = HighPass(rate, b.Freq, q)
		case HighCut:
			eq[i] = LowPass(rate, b.Freq, q)
		default:
			eq[i] = Peak(rate, b.Freq, q, b.Gain)
		}
	}
	return eq
}

// Process filters one sample through every band.
func (eq EQ) Process(x float64) float64 {
	for i := range eq {
		x = eq[i].Process(x)
	}
	return x
}

// OnePole is a gentle one-pole low-pass filter.
type OnePole struct {
	a, y float64
}

// NewOnePole returns a one-pole low-pass at freq hertz.
func NewOnePole(rate int, freq float64) OnePole {
	return OnePole{a: 1 - math.Exp(-2*math.Pi*clamp(freq, 0.01, 0.49*float64(rate))/float64(rate))}
}

// Process filters one sample.
func (f *OnePole) Process(x float64) float64 {
	f.y += f.a * (x - f.y)
	return f.y
}

// Noise is seeded white noise.
type Noise struct{ s uint64 }

// NewNoise returns noise from seed: the same seed makes the same noise.
func NewNoise(seed uint64) Noise { return Noise{s: mix(seed, 0x6e6f697365)} }

// Next returns the next noise sample, from -1 to 1.
func (n *Noise) Next() float64 {
	n.s += 0x9e3779b97f4a7c15
	z := n.s
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z ^= z >> 31
	return float64(z>>11)/float64(1<<52) - 1
}

// Drift is a slow random wander from about -1 to 1, such as a player's
// pitch or a bow's pressure, that moves at about Speed hertz.
type Drift struct {
	noise  Noise
	lp, l2 OnePole
	gain   float64
}

// NewDrift returns a drift at rate that wanders at speed hertz.
func NewDrift(rate int, speed float64, seed uint64) *Drift {
	d := &Drift{noise: NewNoise(seed), lp: NewOnePole(rate, speed), l2: NewOnePole(rate, speed)}
	// Two poles at speed pass about this much of white noise's spread.
	d.gain = math.Sqrt(float64(rate)/(math.Pi*speed)) * 0.9
	return d
}

// Next returns the drift's next sample.
func (d *Drift) Next() float64 {
	return clamp(d.l2.Process(d.lp.Process(d.noise.Next()))*d.gain, -1.5, 1.5)
}

// Delay is a delay line read between samples.
type Delay struct {
	buf []float64
	w   int
}

// NewDelay returns a delay line that holds up to n samples.
func NewDelay(n int) *Delay { return &Delay{buf: make([]float64, max(n, 4))} }

// Write pushes a sample in.
func (d *Delay) Write(x float64) {
	d.buf[d.w] = x
	d.w++
	if d.w == len(d.buf) {
		d.w = 0
	}
}

// Read returns the sample written delay samples ago, from 1, the last, to
// the line's length, interpolated between samples.
func (d *Delay) Read(delay float64) float64 {
	delay = clamp(delay, 1, float64(len(d.buf)-2))
	i := int(delay)
	t := delay - float64(i)
	at := func(k int) float64 {
		k = d.w - k
		if k < 0 {
			k += len(d.buf)
		}
		return d.buf[k]
	}
	// Cubic Hermite through four samples.
	y0, y1, y2, y3 := at(i-1+boolInt(i == 1)), at(i), at(i+1), at(i+2)
	c1 := 0.5 * (y2 - y0)
	c2 := y0 - 2.5*y1 + 2*y2 - 0.5*y3
	c3 := 0.5*(y3-y0) + 1.5*(y1-y2)
	return ((c3*t+c2)*t+c1)*t + y1
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
