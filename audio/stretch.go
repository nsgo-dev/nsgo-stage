package audio

import "math"

const (
	// stretchHop is how long each piece of a stretched sound fades into the
	// next: 20 ms, a few periods of a voice and shorter than its syllables.
	stretchHop = SampleRate / 50
	// stretchReach is how far from its place a piece may be taken to continue
	// the one before it. Both ways together it covers a period of 40 Hz.
	stretchReach = SampleRate / 80
	// stretchCoarse is how many samples the first search takes as one.
	stretchCoarse = 4
)

// stretch returns n stereo samples of a sound played at rate, above 0, at its
// own pitch. It lays pieces of the sound over each other, each taken near where
// rate puts it, at the place that best continues the waveform of the one
// before (WSOLA). read returns the sound's sample i at a rate of 1.
func stretch(n int, rate float64, read func(i int) (l, r float32)) []float32 {
	out := make([]float32, 2*n)
	next := make([]float32, stretchHop)
	near := make([]float32, 2*stretchReach+stretchHop)
	mono := func(dst []float32, from int) {
		for i := range dst {
			l, r := read(from + i)
			dst[i] = l + r
		}
	}
	place := 0 // where in the sound the last piece starts
	for start := 0; start < n; start += stretchHop {
		if start == 0 {
			for i := range min(n, stretchHop) {
				out[2*i], out[2*i+1] = read(i)
			}
			continue
		}
		place += stretchHop
		// Far past any sound's end, where a large rate soon gets, stay within
		// what an int counts.
		target := int(math.Round(min(float64(start)*rate, 1<<40)))
		first := max(0, target-stretchReach)
		mono(next, place)
		mono(near, first)
		from := first + bestMatch(next, near, target-first)
		for i := range min(n-start, stretchHop) {
			w := float32(math.Sin(math.Pi / 2 * (float64(i) + 0.5) / stretchHop))
			w *= w
			l0, r0 := read(place + i)
			l1, r1 := read(from + i)
			out[2*(start+i)], out[2*(start+i)+1] = l0+(l1-l0)*w, r0+(r1-r0)*w
		}
		place = from
	}
	return out
}

// bestMatch returns where in near the samples are most like want, and rest
// where nothing is, as in silence.
func bestMatch(want, near []float32, rest int) int {
	// Search averages first, then the samples around the best of them.
	w, s := averages(want), averages(near)
	coarse := match(w, s, 0, len(s)-len(w), rest/stretchCoarse)
	if coarse < 0 {
		return rest
	}
	at := coarse * stretchCoarse
	last := len(near) - len(want)
	if best := match(want, near, max(0, at-stretchCoarse), min(last, at+stretchCoarse), at); best >= 0 {
		return best
	}
	return rest
}

// match returns the offset from first to last at which near correlates best
// with want, the one closest to rest among equals, or -1 when none does.
func match(want, near []float32, first, last, rest int) int {
	best, score := -1, 0.0
	for o := first; o <= last; o++ {
		var dot, energy float64
		for i, v := range near[o : o+len(want)] {
			dot += float64(v) * float64(want[i])
			energy += float64(v) * float64(v)
		}
		if dot <= 0 {
			continue
		}
		s := dot / math.Sqrt(energy)
		if s > score*(1+1e-6) || s > score*(1-1e-6) && abs(o-rest) < abs(best-rest) {
			best, score = o, s
		}
	}
	return best
}

// averages returns the means of each stretchCoarse samples.
func averages(samples []float32) []float32 {
	out := make([]float32, len(samples)/stretchCoarse)
	for i := range out {
		for _, v := range samples[i*stretchCoarse : (i+1)*stretchCoarse] {
			out[i] += v / stretchCoarse
		}
	}
	return out
}

func abs(n int) int { return max(n, -n) }
