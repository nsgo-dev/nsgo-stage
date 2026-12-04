package engine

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

// StereoReverb is the master bus's hall reverb, fed by the tracks' sends.
type StereoReverb struct {
	enabled bool
	hall    *hallReverb
}

// NewStereoReverb returns a hall at sampleRate; mix at or below 0 turns it
// off.
func NewStereoReverb(sampleRate int, roomSize, damping, width, mix float64) *StereoReverb {
	if mix <= 0 || sampleRate <= 0 {
		return &StereoReverb{enabled: false}
	}
	return &StereoReverb{enabled: true, hall: newHallReverb(sampleRate, roomSize, damping, width, mix)}
}

// Process feeds one stereo send sample into the reverb and returns the wet stereo return.
func (r *StereoReverb) Process(inL, inR float64) (float64, float64) {
	if !r.enabled {
		return 0, 0
	}
	return r.hall.process(inL, inR)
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
