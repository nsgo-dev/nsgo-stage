package engine

import "math"

// EffectsConfig configures the master bus reverb, low-pass warmth filter, and
// master. Zero values resolve to musical defaults; negative values disable
// the reverb and the filter.
type EffectsConfig struct {
	ReverbRoomSize float64 // Room feedback in (0, 1); 0 uses default (0.78).
	ReverbDamping  float64 // High-frequency damping in (0, 1); 0 uses default (0.46).
	ReverbWidth    float64 // Stereo width in [0, 1]; 0 uses default (0.85).
	ReverbMix      float64 // Aux reverb return level; 0 uses default (0.9), <0 disables reverb.
	WarmthCutoffHz float64 // Master low-pass cutoff in Hz; 0 uses default (11500), <0 disables LPF.
	Loudness       float64 // Integrated loudness in LUFS the master brings the mix to; 0 uses default (-16).
	Ceiling        float64 // True-peak ceiling in dBTP; 0 uses default (-1).
	NoMaster       bool    // Leave the mix as rendered: neither brought to Loudness nor limited.
}

// DefaultEffectsConfig returns balanced master bus defaults for piano and ambient BGM.
func DefaultEffectsConfig() EffectsConfig {
	return EffectsConfig{
		ReverbRoomSize: 0.78,
		ReverbDamping:  0.46,
		ReverbWidth:    0.85,
		ReverbMix:      0.90,
		WarmthCutoffHz: 11500.0,
		Loudness:       DefaultLoudness,
		Ceiling:        DefaultCeiling,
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
	if out.Loudness == 0 {
		out.Loudness = def.Loudness
	}
	if out.Ceiling == 0 {
		out.Ceiling = def.Ceiling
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
