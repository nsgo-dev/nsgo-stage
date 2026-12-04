package engine

import "math"

// hallReverb is a concert hall: early reflections off near walls, then a
// dense, smooth tail from eight delay lines fed back through a Hadamard
// matrix, the feedback delay network of Jot. Highs die sooner than lows,
// as air and seats absorb them, and two lines drift slowly in length so
// the tail never rings at one pitch.
type hallReverb struct {
	pre          ring
	preDelay     int
	diffL, diffR [4]diffuser
	taps         [8]tap
	lines        [8]ring
	lengths      [8]float64
	gains        [8]float64
	damp         [8]float64
	lowState     [8]float64
	modPhase     [2]float64
	modInc       [2]float64
	modDepth     float64
	early, late  float64
	wet1, wet2   float64
	mix          float64
}

// ring is a delay line read whole or between samples.
type ring struct {
	buf []float64
	w   int
}

func newRing(n int) ring { return ring{buf: make([]float64, max(n, 4))} }

func (r *ring) write(x float64) {
	r.buf[r.w] = x
	r.w++
	if r.w == len(r.buf) {
		r.w = 0
	}
}

// at returns the sample written d samples ago, d from 1.
func (r *ring) at(d int) float64 {
	k := r.w - d
	if k < 0 {
		k += len(r.buf)
	}
	return r.buf[k]
}

// frac returns the sample d samples ago, between samples.
func (r *ring) frac(d float64) float64 {
	i := int(d)
	t := d - float64(i)
	return r.at(i)*(1-t) + r.at(i+1)*t
}

// diffuser is a Schroeder allpass that smears a click into a cloud.
type diffuser struct {
	r ring
	n int
	g float64
}

func (d *diffuser) process(x float64) float64 {
	z := d.r.at(d.n)
	v := x + d.g*z
	d.r.write(v)
	return z - d.g*v
}

// tap is one early reflection: a delay, a gain and a side.
type tap struct {
	d    int
	g    float64
	left bool
}

func newHallReverb(sampleRate int, roomSize, damping, width, mix float64) *hallReverb {
	sr := float64(sampleRate)
	ms := func(x float64) int { return max(1, int(math.Round(x*sr/1000))) }
	room := clampFloatVal(roomSize, 0.1, 0.96)
	// The tail's time to fall by 60 dB: about 2.3 s at the default size.
	t60 := 0.5 + 2.3*room
	// The highs' corner in the feedback: damping darkens the tail.
	corner := 11000 - 8500*clampFloatVal(damping, 0, 1)
	w := clampFloatVal(width, 0, 1)

	h := &hallReverb{
		preDelay: ms(18),
		pre:      newRing(ms(18) + ms(90) + 4),
		mix:      mix,
		wet1:     0.5 * (1 + w),
		wet2:     0.5 * (1 - w),
		// Levels that match the send of the reverb this one replaced.
		early:    0.2,
		late:     0.36,
		modDepth: 0.0011 * sr,
	}
	// Input diffusion: four short allpasses a side, tuned apart.
	diffMS := [4]float64{4.7, 3.6, 12.7, 9.3}
	for i, d := range diffMS {
		g := 0.72
		if i >= 2 {
			g = 0.62
		}
		h.diffL[i] = diffuser{r: newRing(ms(d) + 2), n: ms(d), g: g}
		h.diffR[i] = diffuser{r: newRing(ms(d*1.07) + 2), n: ms(d * 1.07), g: g}
	}
	// Early reflections, alternating sides and fading with distance.
	tapMS := [8]float64{7.1, 11.9, 19.3, 23.7, 31.1, 41.3, 53.9, 67.7}
	for i, d := range tapMS {
		h.taps[i] = tap{d: ms(d), g: 0.9 * math.Pow(0.82, float64(i)), left: i%2 == 0}
	}
	// The lines' lengths are spread and coprime, so their echoes never line
	// up; they grow with the room.
	lineMS := [8]float64{29.7, 37.1, 41.1, 43.7, 53.3, 59.9, 67.3, 79.1}
	scale := 0.7 + 0.6*room
	a := math.Exp(-2 * math.Pi * corner / sr)
	for i, d := range lineMS {
		n := d * scale * sr / 1000
		h.lengths[i] = n
		h.lines[i] = newRing(int(n) + int(h.modDepth) + 8)
		h.gains[i] = math.Pow(10, -3*n/(t60*sr))
		h.damp[i] = a
	}
	h.modInc = [2]float64{2 * math.Pi * 0.31 / sr, 2 * math.Pi * 0.47 / sr}
	return h
}

func (h *hallReverb) process(inL, inR float64) (float64, float64) {
	// The pre-delay holds both sides, summed: the reflections and the tail
	// spread them again.
	h.pre.write(0.5 * (inL + inR))
	x := h.pre.at(h.preDelay)

	var eL, eR float64
	for _, t := range h.taps {
		s := h.pre.at(h.preDelay+t.d) * t.g
		if t.left {
			eL += s
		} else {
			eR += s
		}
	}

	dl, dr := x+0.3*inL, x+0.3*inR
	for i := range h.diffL {
		dl = h.diffL[i].process(dl)
		dr = h.diffR[i].process(dr)
	}

	// Read every line, the first and fifth drifting slowly in length.
	var o [8]float64
	for i := range h.lines {
		d := h.lengths[i]
		switch i {
		case 0:
			d += h.modDepth * (1 + math.Sin(h.modPhase[0])) / 2
		case 4:
			d += h.modDepth * (1 + math.Sin(h.modPhase[1])) / 2
		}
		y := h.lines[i].frac(d)
		// Absorption: the highs fade faster than the lows.
		h.lowState[i] = y*(1-h.damp[i]) + h.lowState[i]*h.damp[i]
		if math.Abs(h.lowState[i]) < 1e-20 {
			h.lowState[i] = 0
		}
		o[i] = h.lowState[i] * h.gains[i]
	}
	for i := range h.modPhase {
		h.modPhase[i] += h.modInc[i]
		if h.modPhase[i] > 2*math.Pi {
			h.modPhase[i] -= 2 * math.Pi
		}
	}

	// The tail leaves before the matrix mixes it back in.
	lL := o[0] - o[1] + o[2] - o[3] + o[4] - o[5] + o[6] - o[7]
	lR := o[0] + o[1] - o[2] - o[3] + o[4] + o[5] - o[6] - o[7]

	hadamard8(&o)
	for i := range h.lines {
		in := dl
		if i%2 == 1 {
			in = dr
		}
		h.lines[i].write(o[i] + in)
	}

	outL := (eL*h.early + lL*h.late*0.5)
	outR := (eR*h.early + lR*h.late*0.5)
	return (outL*h.wet1 + outR*h.wet2) * h.mix, (outR*h.wet1 + outL*h.wet2) * h.mix
}

// hadamard8 mixes eight values through a normalized Hadamard matrix,
// which keeps their energy.
func hadamard8(x *[8]float64) {
	for size := 1; size < 8; size *= 2 {
		for i := 0; i < 8; i += 2 * size {
			for j := i; j < i+size; j++ {
				a, b := x[j], x[j+size]
				x[j], x[j+size] = a+b, a-b
			}
		}
	}
	const norm = 0.35355339059327373 // 1/sqrt(8)
	for i := range x {
		x[i] *= norm
	}
}
