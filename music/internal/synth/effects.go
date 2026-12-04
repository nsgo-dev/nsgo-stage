package synth

import "math"

// EffectsConfig configures the master bus reverb, low-pass warmth filter, and
// soft limiter. Zero values resolve to musical defaults; negative values disable
// the corresponding effect stage.
type EffectsConfig struct {
	ReverbRoomSize float64 // Room feedback in (0, 1); 0 uses default (0.78).
	ReverbDamping  float64 // High-frequency damping in (0, 1); 0 uses default (0.46).
	ReverbWidth    float64 // Stereo width in [0, 1]; 0 uses default (0.85).
	ReverbMix      float64 // Aux reverb return level; 0 uses default (0.9), <0 disables reverb.
	WarmthCutoffHz float64 // Master low-pass cutoff in Hz; 0 uses default (11500), <0 disables LPF.
	LimiterCeiling float64 // Soft limiter ceiling in (0, 1]; 0 uses default (0.98), <0 disables limiter.
}

// DefaultEffectsConfig returns balanced master bus defaults for piano and ambient BGM.
func DefaultEffectsConfig() EffectsConfig {
	return EffectsConfig{
		ReverbRoomSize: 0.78,
		ReverbDamping:  0.46,
		ReverbWidth:    0.85,
		ReverbMix:      0.90,
		WarmthCutoffHz: 11500.0,
		LimiterCeiling: 0.98,
	}
}

func (c EffectsConfig) resolved() EffectsConfig {
	def := DefaultEffectsConfig()
	out := c
	if out.ReverbRoomSize == 0 {
		out.ReverbRoomSize = def.ReverbRoomSize
	}
	if out.ReverbDamping == 0 {
		out.ReverbDamping = def.ReverbDamping
	}
	if out.ReverbWidth == 0 {
		out.ReverbWidth = def.ReverbWidth
	}
	if out.ReverbMix == 0 {
		out.ReverbMix = def.ReverbMix
	}
	if out.WarmthCutoffHz == 0 {
		out.WarmthCutoffHz = def.WarmthCutoffHz
	}
	if out.LimiterCeiling == 0 {
		out.LimiterCeiling = def.LimiterCeiling
	}
	return out
}

// -----------------------------------------------------------------------------
// Smooth Stereo Reverb (Freeverb topology with pre-delay and LP damping)
// -----------------------------------------------------------------------------

type combFilter struct {
	buf      []float64
	idx      int
	feedback float64
	damp1    float64
	damp2    float64
	store    float64
}

func newCombFilter(size int, feedback, damp float64) combFilter {
	if size < 1 {
		size = 1
	}
	return combFilter{
		buf:      make([]float64, size),
		feedback: feedback,
		damp1:    damp,
		damp2:    1.0 - damp,
	}
}

func (c *combFilter) process(in float64) float64 {
	out := c.buf[c.idx]
	c.store = out*c.damp2 + c.store*c.damp1
	if math.Abs(c.store) < 1e-20 {
		c.store = 0
	}
	c.buf[c.idx] = in + c.store*c.feedback
	c.idx++
	if c.idx >= len(c.buf) {
		c.idx = 0
	}
	return out
}

type allpassFilter struct {
	buf      []float64
	idx      int
	feedback float64
}

func newAllpassFilter(size int) allpassFilter {
	if size < 1 {
		size = 1
	}
	return allpassFilter{
		buf:      make([]float64, size),
		feedback: 0.5,
	}
}

func (a *allpassFilter) process(in float64) float64 {
	bufOut := a.buf[a.idx]
	out := -in + bufOut
	a.buf[a.idx] = in + bufOut*a.feedback
	if math.Abs(a.buf[a.idx]) < 1e-20 {
		a.buf[a.idx] = 0
	}
	a.idx++
	if a.idx >= len(a.buf) {
		a.idx = 0
	}
	return out
}

// StereoReverb implements a smooth, lush stereo reverb with subtle pre-delay and
// high-frequency damping tailored for piano and ambient background music.
type StereoReverb struct {
	enabled bool
	wet1    float64
	wet2    float64
	mix     float64

	preDelayL []float64
	preDelayR []float64
	preIdx    int

	combsL   [8]combFilter
	combsR   [8]combFilter
	allpassL [4]allpassFilter
	allpassR [4]allpassFilter
}

// NewStereoReverb creates a stereo reverb scaled cleanly to sampleRate.
func NewStereoReverb(sampleRate int, roomSize, damping, width, mix float64) *StereoReverb {
	if mix <= 0 || sampleRate <= 0 {
		return &StereoReverb{enabled: false}
	}
	scale := float64(sampleRate) / 44100.0
	scaleLen := func(n int) int {
		v := int(math.Round(float64(n) * scale))
		if v < 1 {
			return 1
		}
		return v
	}

	room := clampFloatVal(roomSize, 0.1, 0.96)
	feedback := 0.70 + 0.26*room
	damp := clampFloatVal(damping, 0.05, 0.92) * 0.55
	w := clampFloatVal(width, 0, 1)

	combTunings := [8]int{1116, 1188, 1277, 1356, 1422, 1491, 1557, 1617}
	allpassTunings := [4]int{556, 441, 341, 225}
	const stereoSpread = 23

	preLen := max(1, int(math.Round(0.014*float64(sampleRate))))
	r := &StereoReverb{
		enabled:   true,
		wet1:      0.5 * (1.0 + w),
		wet2:      0.5 * (1.0 - w),
		mix:       mix,
		preDelayL: make([]float64, preLen),
		preDelayR: make([]float64, preLen),
	}
	for i := 0; i < 8; i++ {
		r.combsL[i] = newCombFilter(scaleLen(combTunings[i]), feedback, damp)
		r.combsR[i] = newCombFilter(scaleLen(combTunings[i]+stereoSpread), feedback, damp)
	}
	for i := 0; i < 4; i++ {
		r.allpassL[i] = newAllpassFilter(scaleLen(allpassTunings[i]))
		r.allpassR[i] = newAllpassFilter(scaleLen(allpassTunings[i] + stereoSpread))
	}
	return r
}

// Process feeds one stereo send sample into the reverb and returns the wet stereo return.
func (r *StereoReverb) Process(inL, inR float64) (float64, float64) {
	if !r.enabled {
		return 0, 0
	}
	// Short pre-delay preserves dry attack clarity before early reflections bloom.
	pdL := r.preDelayL[r.preIdx]
	pdR := r.preDelayR[r.preIdx]
	r.preDelayL[r.preIdx] = inL
	r.preDelayR[r.preIdx] = inR
	r.preIdx++
	if r.preIdx >= len(r.preDelayL) {
		r.preIdx = 0
	}

	// Gently cross-feed stereo inputs for natural room envelopment.
	const inputGain = 0.022
	feedL := (0.72*pdL + 0.28*pdR) * inputGain
	feedR := (0.28*pdL + 0.72*pdR) * inputGain

	var accL, accR float64
	for i := 0; i < 8; i++ {
		accL += r.combsL[i].process(feedL)
		accR += r.combsR[i].process(feedR)
	}
	for i := 0; i < 4; i++ {
		accL = r.allpassL[i].process(accL)
		accR = r.allpassR[i].process(accR)
	}

	outL := (accL*r.wet1 + accR*r.wet2) * r.mix
	outR := (accR*r.wet1 + accL*r.wet2) * r.mix
	return outL, outR
}

// -----------------------------------------------------------------------------
// Master Low-Pass Warmth Filter + DC Blocker
// -----------------------------------------------------------------------------

// WarmthFilter applies a gentle stereo 2-pole Butterworth low-pass filter and a
// sub-audible DC blocker to soften harsh highs without dulling piano sparkle.
type WarmthFilter struct {
	lpfL biquadLPF
	lpfR biquadLPF

	// One-pole DC blocker (~18 Hz HPF).
	dcR        float64
	dcPrevInL  float64
	dcPrevOutL float64
	dcPrevInR  float64
	dcPrevOutR float64
}

// NewWarmthFilter creates a stereo warmth low-pass and DC blocking stage.
func NewWarmthFilter(sampleRate int, cutoffHz float64) *WarmthFilter {
	sr := float64(sampleRate)
	if sr <= 0 {
		sr = DefaultSampleRate
	}
	dcR := math.Exp(-2.0 * math.Pi * 18.0 / sr)
	return &WarmthFilter{
		lpfL: newBiquadLPF(sampleRate, cutoffHz, 0),
		lpfR: newBiquadLPF(sampleRate, cutoffHz, 0),
		dcR:  dcR,
	}
}

// Process filters a single stereo sample pair.
func (w *WarmthFilter) Process(inL, inR float64) (float64, float64) {
	// DC blocker first.
	yL := inL - w.dcPrevInL + w.dcR*w.dcPrevOutL
	w.dcPrevInL = inL
	w.dcPrevOutL = yL

	yR := inR - w.dcPrevInR + w.dcR*w.dcPrevOutR
	w.dcPrevInR = inR
	w.dcPrevOutR = yR

	return w.lpfL.process(yL), w.lpfR.process(yR)
}

// -----------------------------------------------------------------------------
// Stereo-Linked Soft Limiter
// -----------------------------------------------------------------------------

// SoftLimiter combines stereo-linked smooth peak gain reduction with a smooth
// hyperbolic-tangent safety ceiling so output never digitally clips regardless
// of polyphony or chord density.
type SoftLimiter struct {
	enabled      bool
	threshold    float64
	ceiling      float64
	knee         float64
	attackCoeff  float64
	releaseCoeff float64
	env          float64
}

// NewSoftLimiter creates a stereo-linked soft limiter with the given ceiling in (0, 1].
func NewSoftLimiter(sampleRate int, ceiling float64) *SoftLimiter {
	if ceiling <= 0 {
		return &SoftLimiter{enabled: false}
	}
	sr := float64(sampleRate)
	if sr <= 0 {
		sr = DefaultSampleRate
	}
	ceil := clampFloatVal(ceiling, 0.2, 0.999)
	threshold := ceil * 0.84
	return &SoftLimiter{
		enabled:      true,
		threshold:    threshold,
		ceiling:      ceil,
		knee:         ceil - threshold,
		attackCoeff:  math.Exp(-1.0 / (0.0005 * sr)), // 0.5 ms fast attack
		releaseCoeff: math.Exp(-1.0 / (0.085 * sr)),  // 85 ms smooth release
	}
}

// Process limits a stereo sample pair while preserving stereo balance.
func (l *SoftLimiter) Process(inL, inR float64) (float64, float64) {
	if !l.enabled {
		return inL, inR
	}

	peak := math.Max(math.Abs(inL), math.Abs(inR))
	if peak > l.env {
		l.env = peak + (l.env-peak)*l.attackCoeff
	} else {
		l.env = peak + (l.env-peak)*l.releaseCoeff
	}

	gain := 1.0
	if l.env > l.threshold {
		// Smoothly compress envelope excursions above threshold toward ceiling.
		excess := l.env - l.threshold
		target := l.threshold + l.knee*math.Tanh(excess/l.knee)
		gain = target / l.env
	}

	outL := l.softClip(inL * gain)
	outR := l.softClip(inR * gain)
	return outL, outR
}

func (l *SoftLimiter) softClip(x float64) float64 {
	ax := math.Abs(x)
	if ax <= l.threshold {
		return x
	}
	excess := ax - l.threshold
	shaped := l.threshold + l.knee*math.Tanh(excess/l.knee)
	if x < 0 {
		return -shaped
	}
	return shaped
}

// Reset clears the limiter envelope state.
func (l *SoftLimiter) Reset() {
	l.env = 0
}
