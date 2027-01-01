package engine

import "math"

// The master brings a mix to a loudness, measured as ITU-R BS.1770 does,
// and holds its true peaks under a ceiling with a look-ahead limiter. It
// works on the whole rendered sound, so that every piece reaches the same
// loudness however densely it is written, and the limiter lowers a peak
// before it arrives instead of clipping it.

const (
	// DefaultLoudness is the integrated loudness in LUFS the master brings
	// a mix to: near what streaming services play, with headroom enough
	// that a piano's attacks are barely limited.
	DefaultLoudness = -16.0
	// DefaultCeiling is the true-peak ceiling in dBTP.
	DefaultCeiling = -1.0

	limiterLookahead = 0.005
	limiterRelease   = 0.12
	// loopWarmup is how much of a loop's end the limiter hears before its
	// start, so that its gain is continuous across the seam.
	loopWarmup = 1.0
)

// biquad is one second-order section in direct form I.
type biquad struct {
	b0, b1, b2, a1, a2 float64
	x1, x2, y1, y2     float64
}

func (f *biquad) process(x float64) float64 {
	y := f.b0*x + f.b1*f.x1 + f.b2*f.x2 - f.a1*f.y1 - f.a2*f.y2
	f.x2, f.x1 = f.x1, x
	f.y2, f.y1 = f.y1, y
	return y
}

// kWeighting returns BS.1770's K-weighting at sampleRate: a high shelf
// for the head's effect, then a high-pass for the ear's.
func kWeighting(sampleRate int) [2]biquad {
	sr := float64(sampleRate)
	k := math.Tan(math.Pi * 1681.974450955533 / sr)
	q := 0.7071752369554196
	vh := math.Pow(10, 3.999843853973347/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q + k*k
	shelf := biquad{
		b0: (vh + vb*k/q + k*k) / a0,
		b1: 2 * (k*k - vh) / a0,
		b2: (vh - vb*k/q + k*k) / a0,
		a1: 2 * (k*k - 1) / a0,
		a2: (1 - k/q + k*k) / a0,
	}
	k = math.Tan(math.Pi * 38.13547087613982 / sr)
	q = 0.5003270373238773
	a0 = 1 + k/q + k*k
	high := biquad{b0: 1, b1: -2, b2: 1, a1: 2 * (k*k - 1) / a0, a2: (1 - k/q + k*k) / a0}
	return [2]biquad{shelf, high}
}

// loudness returns the integrated loudness in LUFS of interleaved stereo
// samples, each frame scaled by gain(frame) when gain is not nil: the
// K-weighted power of 400 ms blocks overlapping by 75%, gated at -70 LUFS
// and then 10 LU under their mean. Silence is -Inf.
func loudness(samples []float32, sampleRate int, gain func(frame int) float64) float64 {
	frames := len(samples) / 2
	seg := max(1, sampleRate/10)
	segs := frames / seg
	if segs == 0 {
		segs, seg = 1, max(1, frames)
	}
	power := make([]float64, segs)
	for ch := range 2 {
		f := kWeighting(sampleRate)
		for i := range segs * seg {
			x := float64(samples[i*2+ch])
			if gain != nil {
				x *= gain(i)
			}
			y := f[1].process(f[0].process(x))
			power[i/seg] += y * y
		}
	}
	size := min(4, segs)
	var blocks []float64
	for s := 0; s+size <= segs; s++ {
		var sum float64
		for _, p := range power[s : s+size] {
			sum += p
		}
		blocks = append(blocks, sum/float64(size*seg))
	}
	toLUFS := func(p float64) float64 { return -0.691 + 10*math.Log10(p) }
	gate := func(threshold float64) (float64, int) {
		var sum float64
		n := 0
		for _, p := range blocks {
			if p > 0 && toLUFS(p) > threshold {
				sum += p
				n++
			}
		}
		return sum, n
	}
	sum, n := gate(-70)
	if n == 0 {
		return math.Inf(-1)
	}
	sum, n = gate(toLUFS(sum/float64(n)) - 10)
	return toLUFS(sum / float64(n))
}

// truePeakTaps are windowed-sinc filters that interpolate a signal at a
// quarter, half and three quarters of the way to its next sample, so that
// peaks between samples, which a converter reconstructs, are seen.
var truePeakTaps = func() [3][16]float64 {
	var taps [3][16]float64
	for p := range taps {
		frac := float64(p+1) / 4
		var sum float64
		for i := range 16 {
			t := frac - float64(i-7)
			w := 0.42 + 0.5*math.Cos(math.Pi*t/8) + 0.08*math.Cos(2*math.Pi*t/8)
			taps[p][i] = math.Sin(math.Pi*t) / (math.Pi * t) * w
			sum += taps[p][i]
		}
		for i := range taps[p] {
			taps[p][i] /= sum
		}
	}
	return taps
}()

// truePeaks returns, for each frame, the highest absolute value of either
// channel on either side of it, between samples included. A loop reads
// past its ends around to its other end.
func truePeaks(samples []float32, loop bool) []float32 {
	n := len(samples) / 2
	at := func(i, ch int) float64 {
		if i < 0 || i >= n {
			if !loop {
				return 0
			}
			i = ((i % n) + n) % n
		}
		return float64(samples[i*2+ch])
	}
	peaks := make([]float32, n)
	for j := range n {
		peak := 0.0
		for ch := range 2 {
			peak = max(peak, math.Abs(at(j, ch)))
			for _, taps := range truePeakTaps {
				var y float64
				for i, c := range taps {
					y += c * at(j+i-7, ch)
				}
				peak = max(peak, math.Abs(y))
			}
		}
		peaks[j] = float32(peak)
	}
	// Each frame also takes the peak between it and the frame before.
	last := peaks[n-1]
	for j := n - 1; j > 0; j-- {
		peaks[j] = max(peaks[j], peaks[j-1])
	}
	if loop {
		peaks[0] = max(peaks[0], last)
	}
	return peaks
}

// limiterGains returns the gain of each frame that keeps peaks times
// scale under ceiling. It lowers the gain over the look-ahead before a
// peak, so the gain is smooth when the peak arrives, and lets it recover
// over the release. A loop's gain is continuous across its seam.
func limiterGains(peaks []float32, scale, ceiling float64, sampleRate int, loop bool) []float32 {
	n := len(peaks)
	gains := make([]float32, n)
	if n == 0 {
		return gains
	}
	ahead := max(1, int(math.Round(limiterLookahead*float64(sampleRate))))
	warm := 0
	if loop {
		warm = int(loopWarmup * float64(sampleRate))
	}
	// need is the gain frame i needs, i from -warm-ahead to n+ahead.
	need := func(i int) float64 {
		if i < 0 || i >= n {
			if !loop {
				return 1
			}
			i = ((i % n) + n) % n
		}
		if p := float64(peaks[i]) * scale; p > ceiling {
			return ceiling / p
		}
		return 1
	}
	lo := -warm - ahead
	length := n + 2*ahead + warm
	// held[k] is the least need over the look-ahead window ending at
	// frame lo+k, found with a monotonic queue.
	held := make([]float32, length)
	queue := make([]int, 0, ahead+1)
	for k := range length {
		v := need(lo + k)
		for len(queue) > 0 && need(lo+queue[len(queue)-1]) >= v {
			queue = queue[:len(queue)-1]
		}
		queue = append(queue, k)
		if queue[0] < k-ahead {
			queue = queue[1:]
		}
		held[k] = float32(need(lo + queue[0]))
	}
	// Averaging held over the next ahead+1 frames ramps the gain down
	// before a peak while never letting it exceed what any frame needs.
	recover := 1 - math.Exp(-1/(limiterRelease*float64(sampleRate)))
	var sum float64
	for k := 0; k <= ahead; k++ {
		sum += float64(held[k])
	}
	g := 1.0
	for k := 0; k+ahead < length; k++ {
		if k > 0 {
			sum += float64(held[k+ahead]) - float64(held[k-1])
		}
		attack := min(sum/float64(ahead+1), need(lo+k))
		if attack < g {
			g = attack
		} else {
			g += (attack - g) * recover
		}
		if i := lo + k; i >= 0 && i < n {
			gains[i] = float32(g)
		}
	}
	return gains
}

// master brings interleaved stereo samples to target LUFS with their true
// peaks under ceiling dBTP, in place. A loop is limited around its seam.
func master(samples []float32, sampleRate int, target, ceilingDB float64, loop bool) {
	if len(samples) < 2 {
		return
	}
	measured := loudness(samples, sampleRate, nil)
	if math.IsInf(measured, -1) || math.IsNaN(measured) {
		return
	}
	scale := math.Pow(10, (target-measured)/20)
	ceiling := math.Pow(10, ceilingDB/20)
	peaks := truePeaks(samples, loop)
	gains := limiterGains(peaks, scale, ceiling, sampleRate, loop)
	// The limiter takes some loudness away; bring it back once.
	limited := loudness(samples, sampleRate, func(i int) float64 { return scale * float64(gains[i]) })
	if !math.IsInf(limited, -1) && !math.IsNaN(limited) {
		scale *= math.Pow(10, (target-limited)/20)
		gains = limiterGains(peaks, scale, ceiling, sampleRate, loop)
	}
	for i := range samples {
		v := float64(samples[i]) * scale * float64(gains[i/2])
		samples[i] = float32(min(max(v, -ceiling), ceiling))
	}
}

// Limit holds the true peaks of interleaved stereo samples under ceiling
// dBTP, in place. Samples already under it stay as they are.
func Limit(samples []float32, sampleRate int, ceilingDB float64) {
	if len(samples) < 2 {
		return
	}
	ceiling := math.Pow(10, ceilingDB/20)
	gains := limiterGains(truePeaks(samples, false), 1, ceiling, sampleRate, false)
	for i := range samples {
		if g := gains[i/2]; g < 1 {
			samples[i] = float32(min(max(float64(samples[i])*float64(g), -ceiling), ceiling))
		}
	}
}
