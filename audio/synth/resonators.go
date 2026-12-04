package synth

import "math"

// String is a vibrating string, a digital waveguide (Karplus–Strong): a
// wave travels a delay line one period long and loses a little of its
// highs on each trip, as a real string does. Pluck it with a shape, or
// drive it sample by sample.
type String struct {
	buf     []float64
	w       int
	n       int     // Whole samples of the loop's delay.
	ap      float64 // The tuning allpass's coefficient and state.
	apX     float64
	apY     float64
	s       float64 // The loop filter's weight on the previous sample.
	rho     float64 // The loop's gain per trip.
	prev    float64
	freq    float64
	rate    int
	damping float64
}

// NewString returns a string at rate tuned to freq hertz, whose
// fundamental rings for decay seconds before it falls by 60 dB.
// Brightness, from 0 to 1, is how long its highs ring beside the
// fundamental.
func NewString(rate int, freq, decay, brightness float64) *String {
	freq = clamp(freq, 20, 0.3*float64(rate))
	period := float64(rate) / freq
	s := 0.5 - 0.48*clamp(brightness, 0, 1)
	// The loop filter delays the wave by about s samples and the allpass
	// makes up the fraction, between 0.2 and 1.2 samples where it tunes
	// best; both are solved at the fundamental, where it matters.
	w := 2 * math.Pi * freq / float64(rate)
	loop := math.Atan2(s*math.Sin(w), (1-s)+s*math.Cos(w)) / w
	n := int(math.Floor(period - loop - 0.2))
	frac := period - loop - float64(n)
	st := &String{buf: make([]float64, n+2), n: n, s: s, freq: freq, rate: rate, damping: decay}
	st.ap = math.Sin((1-frac)*w/2) / math.Sin((1+frac)*w/2)
	st.SetDecay(decay)
	return st
}

// SetDecay changes how long the string rings, as a finger damping it does.
func (st *String) SetDecay(decay float64) {
	w := 2 * math.Pi * st.freq / float64(st.rate)
	// The loop filter's own loss at the fundamental is made up, so that
	// decay is the fundamental's.
	h := math.Sqrt((1-st.s)*(1-st.s) + st.s*st.s + 2*st.s*(1-st.s)*math.Cos(w))
	st.rho = math.Pow(10, -3/(max(decay, 0.005)*st.freq)) / h
	st.damping = decay
}

// Decay returns how long the string rings now.
func (st *String) Decay() float64 { return st.damping }

// Period returns the string's period in samples.
func (st *String) Period() int { return st.n + 1 }

// Pluck adds a shape, one period long, to the string's displacement.
func (st *String) Pluck(shape []float64) {
	for i, x := range shape {
		k := (st.w - 1 - i) % len(st.buf)
		if k < 0 {
			k += len(st.buf)
		}
		st.buf[k] += x
	}
}

// Next adds in to the string and returns its next sample.
func (st *String) Next(in float64) float64 {
	k := st.w - st.n
	if k < 0 {
		k += len(st.buf)
	}
	x := st.buf[k]
	// The loop filter: a two-point average weighted by brightness.
	y := st.rho * ((1-st.s)*x + st.s*st.prev)
	st.prev = x
	// The allpass tunes the loop between samples.
	a := st.ap*y + st.apX - st.ap*st.apY
	st.apX, st.apY = y, a
	out := a + in
	st.buf[st.w] = out
	st.w++
	if st.w == len(st.buf) {
		st.w = 0
	}
	return out
}

// Mode is one resonance of a Modes: a partial at Ratio times the note's
// frequency that rings for Decay seconds, before it falls by 60 dB, at
// Gain.
type Mode struct {
	Ratio, Decay, Gain float64
}

// Modes is a bank of resonators, the way a struck bar, plate or bell
// rings: each mode a sine that decays at its own rate. Strike it, or drive
// it sample by sample.
type Modes struct {
	re, im []float64
	cr, ci []float64
	gain   []float64
	freqs  []float64
	rate   int
}

// NewModes returns the modes of an instrument tuned to freq hertz at rate;
// modes above the highest frequency a rate holds are left out.
func NewModes(rate int, freq float64, modes []Mode) *Modes {
	m := &Modes{rate: rate}
	for _, md := range modes {
		f := freq * md.Ratio
		if f <= 0 || f >= 0.45*float64(rate) || md.Gain == 0 {
			continue
		}
		m.freqs = append(m.freqs, f)
		m.gain = append(m.gain, md.Gain)
		m.re = append(m.re, 0)
		m.im = append(m.im, 0)
		m.cr = append(m.cr, 0)
		m.ci = append(m.ci, 0)
		m.setDecay(len(m.freqs)-1, md.Decay)
	}
	return m
}

func (m *Modes) setDecay(i int, decay float64) {
	r := t60(max(decay, 0.002), m.rate)
	w := 2 * math.Pi * m.freqs[i] / float64(m.rate)
	m.cr[i], m.ci[i] = r*math.Cos(w), r*math.Sin(w)
}

// Damp shortens every mode's ring to at most decay seconds, as a damper
// on a bar does.
func (m *Modes) Damp(decay float64) {
	r := t60(max(decay, 0.002), m.rate)
	for i := range m.freqs {
		if math.Hypot(m.cr[i], m.ci[i]) > r {
			m.setDecay(i, decay)
		}
	}
}

// Len returns how many modes ring.
func (m *Modes) Len() int { return len(m.freqs) }

// Next drives the modes with in and returns their sum.
func (m *Modes) Next(in float64) float64 {
	var out float64
	for i := range m.re {
		re := m.re[i]*m.cr[i] - m.im[i]*m.ci[i]
		im := m.re[i]*m.ci[i] + m.im[i]*m.cr[i] + in*m.gain[i]
		m.re[i], m.im[i] = re, im
		out += im
	}
	return out
}
