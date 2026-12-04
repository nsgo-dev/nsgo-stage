package synth

import "math"

type envStage uint8

const (
	envIdle envStage = iota
	envDelay
	envAttack
	envHold
	envDecay
	envSustain
	envRelease
)

const envSilenceThreshold = 1e-4

// dahdsrEnvelope implements a sample-accurate Delay-Attack-Hold-Decay-Sustain-Release
// volume envelope suitable for both SoundFont 2 zones and built-in fallback voices.
type dahdsrEnvelope struct {
	stage envStage
	level float64

	delaySamples int
	holdSamples  int
	attackRate   float64
	decayCoeff   float64
	sustainLevel float64
	releaseCoeff float64
	sampleRate   float64
}

type envParams struct {
	delaySec   float64
	attackSec  float64
	holdSec    float64
	decaySec   float64
	sustain    float64 // linear level in [0, 1]
	releaseSec float64
}

func newDAHDSREnvelope(sampleRate int, p envParams) dahdsrEnvelope {
	sr := float64(sampleRate)
	if sr <= 0 {
		sr = DefaultSampleRate
	}

	sustain := clampFloatVal(p.sustain, 0, 1)
	delaySamples := max(0, int(math.Round(max(0, p.delaySec)*sr)))
	holdSamples := max(0, int(math.Round(max(0, p.holdSec)*sr)))

	// Minimum 0.5 ms attack and 2 ms release avoid step clicks on instant-envelope zones.
	attackSec := p.attackSec
	if attackSec < 0.0005 {
		attackSec = 0.0005
	}
	attackRate := 1.0 / (attackSec * sr)

	var decayCoeff float64
	if p.decaySec > 0.0005 {
		// Reach -60 dB (0.001) across decaySec.
		decayCoeff = math.Exp(-6.907755278982137 / (p.decaySec * sr))
	}

	releaseSec := p.releaseSec
	if releaseSec < 0.002 {
		releaseSec = 0.002
	}
	releaseCoeff := math.Exp(-6.907755278982137 / (releaseSec * sr))

	stage := envAttack
	if delaySamples > 0 {
		stage = envDelay
	}

	return dahdsrEnvelope{
		stage:        stage,
		level:        0,
		delaySamples: delaySamples,
		holdSamples:  holdSamples,
		attackRate:   attackRate,
		decayCoeff:   decayCoeff,
		sustainLevel: sustain,
		releaseCoeff: releaseCoeff,
		sampleRate:   sr,
	}
}

// Release transitions the envelope smoothly into its release stage.
func (e *dahdsrEnvelope) Release() {
	if e.stage == envIdle || e.stage == envRelease {
		return
	}
	e.stage = envRelease
}

// ForceRelease applies a fast 5 ms anti-click fade for voice stealing or exclusive cut.
func (e *dahdsrEnvelope) ForceRelease() {
	if e.stage == envIdle {
		return
	}
	e.releaseCoeff = math.Exp(-6.907755278982137 / (0.005 * e.sampleRate))
	e.stage = envRelease
}

// Active reports whether the envelope is still producing non-silent output.
func (e *dahdsrEnvelope) Active() bool {
	return e.stage != envIdle
}

// Releasing reports whether the envelope is currently in its release phase.
func (e *dahdsrEnvelope) Releasing() bool {
	return e.stage == envRelease
}

// Level returns the current linear amplitude envelope value in [0, 1].
func (e *dahdsrEnvelope) Level() float64 {
	return e.level
}

// Next advances the envelope by one sample and returns its linear gain in [0, 1].
func (e *dahdsrEnvelope) Next() float64 {
	switch e.stage {
	case envIdle:
		return 0

	case envDelay:
		e.delaySamples--
		if e.delaySamples <= 0 {
			e.stage = envAttack
		}
		return 0

	case envAttack:
		e.level += e.attackRate
		if e.level >= 1.0 {
			e.level = 1.0
			if e.holdSamples > 0 {
				e.stage = envHold
			} else if e.decayCoeff > 0 && e.sustainLevel < 1.0 {
				e.stage = envDecay
			} else {
				e.level = e.sustainLevel
				if e.sustainLevel <= envSilenceThreshold {
					e.stage = envIdle
					e.level = 0
				} else {
					e.stage = envSustain
				}
			}
		}
		return e.level

	case envHold:
		e.holdSamples--
		if e.holdSamples <= 0 {
			if e.decayCoeff > 0 && e.sustainLevel < 1.0 {
				e.stage = envDecay
			} else {
				e.level = e.sustainLevel
				if e.sustainLevel <= envSilenceThreshold {
					e.stage = envIdle
					e.level = 0
				} else {
					e.stage = envSustain
				}
			}
		}
		return e.level

	case envDecay:
		e.level = e.sustainLevel + (e.level-e.sustainLevel)*e.decayCoeff
		if e.level-e.sustainLevel <= envSilenceThreshold {
			e.level = e.sustainLevel
			if e.sustainLevel <= envSilenceThreshold {
				e.level = 0
				e.stage = envIdle
			} else {
				e.stage = envSustain
			}
		}
		return e.level

	case envSustain:
		return e.level

	case envRelease:
		e.level *= e.releaseCoeff
		if e.level <= envSilenceThreshold {
			e.level = 0
			e.stage = envIdle
		}
		return e.level
	}

	return 0
}
