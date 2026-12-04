package synth

import (
	"math"
	"strings"
)

// voice is an active polyphonic note instance (either an SF2 sampler zone or a
// built-in fallback synthesizer voice).
type voice interface {
	renderSample() (left, right float64)
	release()
	forceRelease()
	active() bool
	releasing() bool
	level() float64
	reverbSendOverride() (float64, bool)
	meta() *voiceMeta
}

type voiceMeta struct {
	noteID         uint64
	trackIdx       int
	channel        int
	midi           int
	sustained      bool
	exclusiveClass int
}

// midiToFreq converts a MIDI note number to frequency in Hz (A4 = 69 = 440 Hz).
func midiToFreq(midi int) float64 {
	return 440.0 * math.Pow(2.0, float64(midi-69)/12.0)
}

// -----------------------------------------------------------------------------
// SoundFont 2 Sampler Voice
// -----------------------------------------------------------------------------

type biquadLPF struct {
	enabled        bool
	b0, b1, b2     float64
	a1, a2         float64
	x1, x2, y1, y2 float64
}

func newBiquadLPF(sampleRate int, cutoffHz, qDB float64) biquadLPF {
	sr := float64(sampleRate)
	if sr <= 0 || cutoffHz <= 0 || cutoffHz >= 0.45*sr {
		return biquadLPF{enabled: false}
	}
	fc := clampFloatVal(cutoffHz, 20.0, 0.45*sr)
	// Map SF2 filter Q (dB) into safe resonant Q factor.
	q := 0.70710678 * math.Pow(10.0, clampFloatVal(qDB, 0, 24)/20.0)
	w0 := 2.0 * math.Pi * fc / sr
	cosW0 := math.Cos(w0)
	sinW0 := math.Sin(w0)
	alpha := sinW0 / (2.0 * q)

	b0 := (1.0 - cosW0) * 0.5
	b1 := 1.0 - cosW0
	b2 := (1.0 - cosW0) * 0.5
	a0 := 1.0 + alpha
	a1 := -2.0 * cosW0
	a2 := 1.0 - alpha

	return biquadLPF{
		enabled: true,
		b0:      b0 / a0,
		b1:      b1 / a0,
		b2:      b2 / a0,
		a1:      a1 / a0,
		a2:      a2 / a0,
	}
}

func (f *biquadLPF) process(x float64) float64 {
	if !f.enabled {
		return x
	}
	y := f.b0*x + f.b1*f.x1 + f.b2*f.x2 - f.a1*f.y1 - f.a2*f.y2
	f.x2 = f.x1
	f.x1 = x
	f.y2 = f.y1
	f.y1 = y
	return y
}

type sf2Voice struct {
	m          voiceMeta
	data       []float32
	start      int
	end        int
	startLoop  int
	endLoop    int
	loopMode   SF2LoopMode
	pos        float64
	phaseInc   float64
	wrapped    bool
	gainL      float64
	gainR      float64
	reverbSend float64
	hasReverb  bool
	env        dahdsrEnvelope
	filter     biquadLPF
	finished   bool
}

func newSF2Voice(
	sf *SoundFont,
	zone *SF2Zone,
	sampleRate int,
	midi int,
	velocity float64,
	meta voiceMeta,
) *sf2Voice {
	sample := sf.Samples[zone.SampleIndex]
	playKey := midi
	if zone.OverrideKey >= 0 && zone.OverrideKey <= 127 {
		playKey = zone.OverrideKey
	}
	velNorm := clampFloatVal(velocity, 0, 1)
	if zone.OverrideVelocity >= 0 && zone.OverrideVelocity <= 127 {
		velNorm = float64(zone.OverrideVelocity) / 127.0
	}

	semitones := float64(playKey-zone.RootKey)*(float64(zone.ScaleTuning)/100.0) +
		float64(zone.CoarseTune) +
		float64(zone.FineTune+int(sample.PitchCorrection))/100.0
	srcRate := float64(sample.SampleRate)
	if srcRate <= 0 {
		srcRate = float64(sampleRate)
	}
	phaseInc := (srcRate / float64(sampleRate)) * math.Pow(2.0, semitones/12.0)

	// SF2 concave velocity curve + initial attenuation.
	velGain := velNorm * velNorm
	attGain := centibelsToGain(zone.AttenuationCB)
	baseGain := velGain * attGain

	pan := clampFloatVal(zone.Pan, -1, 1)
	angle := (pan + 1.0) * (math.Pi / 4.0)
	gainL := baseGain * math.Cos(angle)
	gainR := baseGain * math.Sin(angle)

	// Key-tracked hold and decay timecents.
	keyDelta := 60 - playKey
	holdTC := zone.HoldVolEnvTC + keyDelta*zone.KeyToVolEnvHold
	decayTC := zone.DecayVolEnvTC + keyDelta*zone.KeyToVolEnvDecay

	env := newDAHDSREnvelope(sampleRate, envParams{
		delaySec:   timecentsToSeconds(zone.DelayVolEnvTC),
		attackSec:  timecentsToSeconds(zone.AttackVolEnvTC),
		holdSec:    timecentsToSeconds(holdTC),
		decaySec:   timecentsToSeconds(decayTC),
		sustain:    centibelsToGain(zone.SustainVolEnvCB),
		releaseSec: timecentsToSeconds(zone.ReleaseVolEnvTC),
	})

	meta.exclusiveClass = zone.ExclusiveClass
	return &sf2Voice{
		m:          meta,
		data:       sf.SampleData,
		start:      zone.Start,
		end:        zone.End,
		startLoop:  zone.StartLoop,
		endLoop:    zone.EndLoop,
		loopMode:   zone.LoopMode,
		pos:        float64(zone.Start),
		phaseInc:   phaseInc,
		gainL:      gainL,
		gainR:      gainR,
		reverbSend: zone.ReverbSend,
		hasReverb:  zone.ReverbSend > 0,
		env:        env,
		filter:     newBiquadLPF(sampleRate, zone.InitialFilterFc, zone.InitialFilterQ),
	}
}

func (v *sf2Voice) meta() *voiceMeta { return &v.m }

func (v *sf2Voice) release() {
	v.env.Release()
}

func (v *sf2Voice) forceRelease() {
	v.env.ForceRelease()
}

func (v *sf2Voice) active() bool {
	return !v.finished && v.env.Active()
}

func (v *sf2Voice) releasing() bool {
	return v.env.Releasing()
}

func (v *sf2Voice) level() float64 {
	return v.env.Level()
}

func (v *sf2Voice) reverbSendOverride() (float64, bool) {
	return v.reverbSend, v.hasReverb
}

func (v *sf2Voice) loopingNow() bool {
	if v.endLoop <= v.startLoop {
		return false
	}
	switch v.loopMode {
	case SF2LoopContinuous:
		return true
	case SF2LoopUntilRelease:
		return !v.env.Releasing()
	default:
		return false
	}
}

func (v *sf2Voice) sampleAt(idx int, looping bool) float64 {
	if looping {
		loopLen := v.endLoop - v.startLoop
		if idx >= v.endLoop {
			idx = v.startLoop + ((idx - v.startLoop) % loopLen)
		} else if v.wrapped && idx < v.startLoop {
			idx = v.startLoop + (((idx-v.startLoop)%loopLen)+loopLen)%loopLen
		}
	}
	if idx < v.start {
		idx = v.start
	}
	if idx >= v.end {
		idx = v.end - 1
	}
	return float64(v.data[idx])
}

func (v *sf2Voice) renderSample() (float64, float64) {
	if v.finished || !v.env.Active() {
		v.finished = true
		return 0, 0
	}

	looping := v.loopingNow()
	if looping && v.pos >= float64(v.endLoop) {
		loopLen := float64(v.endLoop - v.startLoop)
		v.pos = float64(v.startLoop) + math.Mod(v.pos-float64(v.startLoop), loopLen)
		v.wrapped = true
	}
	if int(v.pos) >= v.end {
		v.finished = true
		return 0, 0
	}

	// 4-point Hermite cubic interpolation.
	i0 := int(v.pos)
	frac := v.pos - float64(i0)
	y0 := v.sampleAt(i0-1, looping)
	y1 := v.sampleAt(i0, looping)
	y2 := v.sampleAt(i0+1, looping)
	y3 := v.sampleAt(i0+2, looping)

	c0 := y1
	c1 := 0.5 * (y2 - y0)
	c2 := y0 - 2.5*y1 + 2.0*y2 - 0.5*y3
	c3 := 0.5*(y3-y0) + 1.5*(y1-y2)
	s := ((c3*frac+c2)*frac+c1)*frac + c0

	s = v.filter.process(s)
	envVal := v.env.Next()
	if !v.env.Active() {
		v.finished = true
	}

	v.pos += v.phaseInc
	if looping && v.pos >= float64(v.endLoop) {
		loopLen := float64(v.endLoop - v.startLoop)
		v.pos = float64(v.startLoop) + math.Mod(v.pos-float64(v.startLoop), loopLen)
		v.wrapped = true
	}

	out := s * envVal
	return out * v.gainL, out * v.gainR
}

// -----------------------------------------------------------------------------
// Built-in Pure-Go Fallback Voices
// -----------------------------------------------------------------------------

type fallbackKind uint8

const (
	fallbackPiano fallbackKind = iota
	fallbackElectricPiano
	fallbackPad
	fallbackBass
	fallbackBell
)

func selectFallbackKind(instrument string, program int) fallbackKind {
	name := strings.ToLower(strings.TrimSpace(instrument))
	switch {
	case strings.Contains(name, "electric") || strings.Contains(name, "epiano") ||
		strings.Contains(name, "e_piano") || strings.Contains(name, "rhodes") ||
		strings.Contains(name, "wurlitzer") || name == "ep":
		return fallbackElectricPiano
	case strings.Contains(name, "pad") || strings.Contains(name, "ambient") ||
		strings.Contains(name, "string") || strings.Contains(name, "choir") ||
		strings.Contains(name, "synth_pad") || strings.Contains(name, "atmosphere"):
		return fallbackPad
	case strings.Contains(name, "bass"):
		return fallbackBass
	case strings.Contains(name, "bell") || strings.Contains(name, "celesta") ||
		strings.Contains(name, "music_box") || strings.Contains(name, "glock") ||
		strings.Contains(name, "chime") || strings.Contains(name, "harp"):
		return fallbackBell
	case strings.Contains(name, "piano") || strings.Contains(name, "felt") || strings.Contains(name, "keys"):
		return fallbackPiano
	}

	// General MIDI program family fallback.
	switch {
	case program == 4 || program == 5:
		return fallbackElectricPiano
	case program >= 8 && program <= 15:
		return fallbackBell
	case program >= 32 && program <= 39:
		return fallbackBass
	case (program >= 48 && program <= 55) || (program >= 88 && program <= 103):
		return fallbackPad
	default:
		return fallbackPiano
	}
}

func newFallbackVoice(
	kind fallbackKind,
	sampleRate int,
	midi int,
	velocity float64,
	meta voiceMeta,
) voice {
	switch kind {
	case fallbackElectricPiano:
		return newElectricPianoVoice(sampleRate, midi, velocity, meta)
	case fallbackPad:
		return newPadVoice(sampleRate, midi, velocity, meta)
	case fallbackBass:
		return newBassVoice(sampleRate, midi, velocity, meta)
	case fallbackBell:
		return newBellVoice(sampleRate, midi, velocity, meta)
	default:
		return newPianoVoice(sampleRate, midi, velocity, meta)
	}
}

// pianoVoice synthesizes a warm, acoustic/felt piano using slightly inharmonic
// modal partials, subtle unison string detuning, velocity-dependent harmonic
// brightness, a deterministic soft felt-hammer transient, and subtle stereo
// keyboard imaging.
type pianoVoice struct {
	m            voiceMeta
	partialCount int
	phases       [8]float64
	phaseIncs    [8]float64
	amps         [8]float64
	decays       [8]float64

	// Second slightly detuned unison string for fundamental + 2nd harmonic warmth.
	unisonPhase1 float64
	unisonInc1   float64
	unisonPhase2 float64
	unisonInc2   float64
	unisonAmp1   float64
	unisonAmp2   float64
	unisonDecay1 float64
	unisonDecay2 float64

	// Deterministic felt-hammer strike transient.
	hammerState uint32
	hammerGain  float64
	hammerDecay float64
	hammerLP    float64

	env   dahdsrEnvelope
	gainL float64
	gainR float64
}

func newPianoVoice(sampleRate int, midi int, velocity float64, meta voiceMeta) *pianoVoice {
	sr := float64(sampleRate)
	f0 := midiToFreq(midi)
	vel := clampFloatVal(velocity, 0, 1)
	velGain := 0.28 * vel * (0.35 + 0.65*vel)

	// Subtle piano key-position stereo spread (bass slightly left, treble right).
	pan := clampFloatVal(float64(midi-60)/120.0, -0.22, 0.22)
	angle := (pan + 1.0) * (math.Pi / 4.0)

	// Piano string stiffness inharmonicity coefficient.
	inharmB := 0.00009 * math.Pow(2.0, float64(midi-60)/36.0)
	// Higher notes decay naturally faster than bass strings.
	baseDecaySec := clampFloatVal(3.4*math.Pow(2.0, float64(60-midi)/30.0), 0.7, 6.5)

	// Relative partial weights; higher partials scale strongly with velocity for felt warmth.
	weights := [8]float64{1.0, 0.48, 0.24, 0.13, 0.075, 0.042, 0.022, 0.012}
	bright := 0.28 + 0.72*vel

	v := &pianoVoice{
		m:           meta,
		hammerState: uint32(meta.noteID*2654435761) ^ uint32(midi*1013904223) ^ 0x9E3779B9,
		hammerGain:  0.045 * vel * vel,
		hammerDecay: math.Exp(-1.0 / (0.007 * sr)),
		gainL:       velGain * math.Cos(angle) * math.Sqrt2,
		gainR:       velGain * math.Sin(angle) * math.Sqrt2,
		env: newDAHDSREnvelope(sampleRate, envParams{
			attackSec:  0.004 + 0.005*(1.0-vel),
			decaySec:   baseDecaySec * 1.4,
			sustain:    0.08,
			releaseSec: clampFloatVal(0.24+0.12*float64(60-midi)/36.0, 0.16, 0.42),
		}),
	}
	if v.hammerState == 0 {
		v.hammerState = 0x12345678
	}

	nyquist := 0.44 * sr
	for k := 1; k <= 8; k++ {
		fk := float64(k) * f0 * math.Sqrt(1.0+inharmB*float64(k*k))
		if fk >= nyquist {
			break
		}
		idx := v.partialCount
		v.phaseIncs[idx] = 2.0 * math.Pi * fk / sr
		rolloff := math.Pow(bright, float64(k-1)*0.55)
		v.amps[idx] = weights[k-1] * rolloff
		// Upper partials damp faster than fundamental.
		pDecaySec := baseDecaySec / math.Pow(float64(k), 0.85)
		v.decays[idx] = math.Exp(-3.5 / (pDecaySec * sr))
		v.partialCount++
	}

	// Warm unison string detuned by +0.9 cents on partials 1 and 2.
	detuneRatio := math.Pow(2.0, 0.9/1200.0)
	v.unisonInc1 = 2.0 * math.Pi * (f0 * detuneRatio) / sr
	v.unisonAmp1 = 0.36
	v.unisonDecay1 = math.Exp(-3.5 / (baseDecaySec * 0.96 * sr))

	if 2*f0*detuneRatio < nyquist {
		v.unisonInc2 = 2.0 * math.Pi * (2.0 * f0 * detuneRatio) / sr
		v.unisonAmp2 = 0.14 * bright
		v.unisonDecay2 = math.Exp(-3.5 / (baseDecaySec * 0.52 * sr))
	}

	return v
}

func (v *pianoVoice) meta() *voiceMeta                    { return &v.m }
func (v *pianoVoice) release()                            { v.env.Release() }
func (v *pianoVoice) forceRelease()                       { v.env.ForceRelease() }
func (v *pianoVoice) active() bool                        { return v.env.Active() }
func (v *pianoVoice) releasing() bool                     { return v.env.Releasing() }
func (v *pianoVoice) level() float64                      { return v.env.Level() }
func (v *pianoVoice) reverbSendOverride() (float64, bool) { return 0, false }

func (v *pianoVoice) renderSample() (float64, float64) {
	if !v.env.Active() {
		return 0, 0
	}
	var sum float64
	for i := 0; i < v.partialCount; i++ {
		sum += math.Sin(v.phases[i]) * v.amps[i]
		v.phases[i] += v.phaseIncs[i]
		if v.phases[i] >= 2.0*math.Pi {
			v.phases[i] -= 2.0 * math.Pi
		}
		v.amps[i] *= v.decays[i]
	}

	// Unison shimmer gently widens stereo L/R.
	u1 := math.Sin(v.unisonPhase1) * v.unisonAmp1
	v.unisonPhase1 += v.unisonInc1
	if v.unisonPhase1 >= 2.0*math.Pi {
		v.unisonPhase1 -= 2.0 * math.Pi
	}
	v.unisonAmp1 *= v.unisonDecay1

	u2 := math.Sin(v.unisonPhase2) * v.unisonAmp2
	v.unisonPhase2 += v.unisonInc2
	if v.unisonPhase2 >= 2.0*math.Pi {
		v.unisonPhase2 -= 2.0 * math.Pi
	}
	v.unisonAmp2 *= v.unisonDecay2

	// Soft filtered felt-hammer thump on attack.
	var hammer float64
	if v.hammerGain > 1e-5 {
		v.hammerState = v.hammerState*1664525 + 1013904223
		white := (float64(v.hammerState>>9)/float64(1<<23))*2.0 - 1.0
		v.hammerLP += 0.16 * (white - v.hammerLP)
		hammer = v.hammerLP * v.hammerGain
		v.hammerGain *= v.hammerDecay
	}

	envVal := v.env.Next()
	l := (sum + 0.85*u1 + 0.70*u2 + hammer) * envVal * v.gainL
	r := (sum + 1.05*u1 + 0.90*u2 + hammer) * envVal * v.gainR
	return l, r
}

// electricPianoVoice synthesizes a warm Rhodes-style tine electric piano with
// mellow FM tine bell bloom and gentle stereo tremolo.
type electricPianoVoice struct {
	m voiceMeta

	carrierPhase float64
	carrierInc   float64
	modPhase     float64
	modInc       float64
	modIndex     float64
	modDecay     float64

	harm2Phase float64
	harm2Inc   float64
	harm2Amp   float64
	harm2Decay float64

	harm3Phase float64
	harm3Inc   float64
	harm3Amp   float64
	harm3Decay float64

	tremPhase float64
	tremInc   float64

	env  dahdsrEnvelope
	gain float64
}

func newElectricPianoVoice(sampleRate int, midi int, velocity float64, meta voiceMeta) *electricPianoVoice {
	sr := float64(sampleRate)
	f0 := midiToFreq(midi)
	vel := clampFloatVal(velocity, 0, 1)

	// Rhodes-like 1:7 tine overtone ratio (clamped below Nyquist).
	modFreq := f0 * 7.0
	if modFreq > 0.42*sr {
		modFreq = f0 * 3.0
	}
	decaySec := clampFloatVal(3.8*math.Pow(2.0, float64(60-midi)/36.0), 1.2, 6.0)

	return &electricPianoVoice{
		m:          meta,
		carrierInc: 2.0 * math.Pi * f0 / sr,
		modInc:     2.0 * math.Pi * modFreq / sr,
		modIndex:   0.18 + 0.85*vel*vel,
		modDecay:   math.Exp(-1.0 / (0.055 * sr)),
		harm2Inc:   2.0 * math.Pi * (2.0 * f0) / sr,
		harm2Amp:   0.24 * (0.4 + 0.6*vel),
		harm2Decay: math.Exp(-2.2 / (decaySec * 0.7 * sr)),
		harm3Inc:   2.0 * math.Pi * (3.0 * f0) / sr,
		harm3Amp:   0.08 * vel,
		harm3Decay: math.Exp(-3.0 / (decaySec * 0.45 * sr)),
		tremPhase:  float64(midi%7) * 0.4,
		tremInc:    2.0 * math.Pi * 3.4 / sr,
		gain:       0.32 * vel * (0.4 + 0.6*vel),
		env: newDAHDSREnvelope(sampleRate, envParams{
			attackSec:  0.005,
			decaySec:   decaySec,
			sustain:    0.18,
			releaseSec: 0.28,
		}),
	}
}

func (v *electricPianoVoice) meta() *voiceMeta                    { return &v.m }
func (v *electricPianoVoice) release()                            { v.env.Release() }
func (v *electricPianoVoice) forceRelease()                       { v.env.ForceRelease() }
func (v *electricPianoVoice) active() bool                        { return v.env.Active() }
func (v *electricPianoVoice) releasing() bool                     { return v.env.Releasing() }
func (v *electricPianoVoice) level() float64                      { return v.env.Level() }
func (v *electricPianoVoice) reverbSendOverride() (float64, bool) { return 0, false }

func (v *electricPianoVoice) renderSample() (float64, float64) {
	if !v.env.Active() {
		return 0, 0
	}
	tine := math.Sin(v.modPhase) * v.modIndex
	body := math.Sin(v.carrierPhase + tine)
	h2 := math.Sin(v.harm2Phase) * v.harm2Amp
	h3 := math.Sin(v.harm3Phase) * v.harm3Amp

	v.carrierPhase += v.carrierInc
	if v.carrierPhase >= 2.0*math.Pi {
		v.carrierPhase -= 2.0 * math.Pi
	}
	v.modPhase += v.modInc
	if v.modPhase >= 2.0*math.Pi {
		v.modPhase -= 2.0 * math.Pi
	}
	v.harm2Phase += v.harm2Inc
	if v.harm2Phase >= 2.0*math.Pi {
		v.harm2Phase -= 2.0 * math.Pi
	}
	v.harm3Phase += v.harm3Inc
	if v.harm3Phase >= 2.0*math.Pi {
		v.harm3Phase -= 2.0 * math.Pi
	}

	v.modIndex *= v.modDecay
	v.harm2Amp *= v.harm2Decay
	v.harm3Amp *= v.harm3Decay

	// Gentle stereo autopan tremolo.
	trem := math.Sin(v.tremPhase) * 0.09
	v.tremPhase += v.tremInc
	if v.tremPhase >= 2.0*math.Pi {
		v.tremPhase -= 2.0 * math.Pi
	}

	envVal := v.env.Next()
	sig := (body + h2 + h3) * envVal * v.gain
	return sig * (1.0 - trem), sig * (1.0 + trem)
}

// padVoice synthesizes a lush, warm stereo ambient pad using 4 detuned
// band-limited harmonic oscillators, gentle LFO filter movement, and silky
// slow attack/release envelopes.
type padVoice struct {
	m         voiceMeta
	oscPhases [4]float64
	oscIncs   [4]float64
	maxHarm   int
	lfoPhase  float64
	lfoInc    float64
	lpStateL  float64
	lpStateR  float64
	baseAlpha float64
	env       dahdsrEnvelope
	gain      float64
}

func newPadVoice(sampleRate int, midi int, velocity float64, meta voiceMeta) *padVoice {
	sr := float64(sampleRate)
	f0 := midiToFreq(midi)
	vel := clampFloatVal(velocity, 0, 1)

	detuneCents := [4]float64{-11.5, -3.5, 3.5, 11.5}
	var incs [4]float64
	var phases [4]float64
	for i, cents := range detuneCents {
		f := f0 * math.Pow(2.0, cents/1200.0)
		incs[i] = 2.0 * math.Pi * f / sr
		phases[i] = float64(i) * 0.78539816339
	}

	maxHarm := 4
	for maxHarm > 1 && float64(maxHarm)*f0 > 0.40*sr {
		maxHarm--
	}

	cutoffHz := clampFloatVal(650.0+1800.0*vel+f0*1.4, 450.0, 4200.0)
	baseAlpha := clampFloatVal(1.0-math.Exp(-2.0*math.Pi*cutoffHz/sr), 0.01, 0.65)

	return &padVoice{
		m:         meta,
		oscPhases: phases,
		oscIncs:   incs,
		maxHarm:   maxHarm,
		lfoPhase:  float64(midi%12) * 0.5235987756,
		lfoInc:    2.0 * math.Pi * 0.24 / sr,
		baseAlpha: baseAlpha,
		gain:      0.16 * vel * (0.45 + 0.55*vel),
		env: newDAHDSREnvelope(sampleRate, envParams{
			attackSec:  0.42 - 0.14*vel,
			decaySec:   0.65,
			sustain:    0.86,
			releaseSec: 1.25,
		}),
	}
}

func (v *padVoice) meta() *voiceMeta                    { return &v.m }
func (v *padVoice) release()                            { v.env.Release() }
func (v *padVoice) forceRelease()                       { v.env.ForceRelease() }
func (v *padVoice) active() bool                        { return v.env.Active() }
func (v *padVoice) releasing() bool                     { return v.env.Releasing() }
func (v *padVoice) level() float64                      { return v.env.Level() }
func (v *padVoice) reverbSendOverride() (float64, bool) { return 0, false }

func warmPadWave(phase float64, maxHarm int) float64 {
	s := math.Sin(phase)
	if maxHarm >= 2 {
		s += 0.34 * math.Sin(2.0*phase)
	}
	if maxHarm >= 3 {
		s += 0.16 * math.Sin(3.0*phase)
	}
	if maxHarm >= 4 {
		s += 0.07 * math.Sin(4.0*phase)
	}
	return s * 0.68
}

func (v *padVoice) renderSample() (float64, float64) {
	if !v.env.Active() {
		return 0, 0
	}
	o0 := warmPadWave(v.oscPhases[0], v.maxHarm)
	o1 := warmPadWave(v.oscPhases[1], v.maxHarm)
	o2 := warmPadWave(v.oscPhases[2], v.maxHarm)
	o3 := warmPadWave(v.oscPhases[3], v.maxHarm)
	for i := 0; i < 4; i++ {
		v.oscPhases[i] += v.oscIncs[i]
		if v.oscPhases[i] >= 2.0*math.Pi {
			v.oscPhases[i] -= 2.0 * math.Pi
		}
	}

	// Wide stereo distribution of detuned oscillators.
	rawL := 0.58*o0 + 0.42*o1 + 0.24*o2 + 0.16*o3
	rawR := 0.16*o0 + 0.24*o1 + 0.42*o2 + 0.58*o3

	// Slow breathing filter modulation.
	lfo := 1.0 + 0.22*math.Sin(v.lfoPhase)
	v.lfoPhase += v.lfoInc
	if v.lfoPhase >= 2.0*math.Pi {
		v.lfoPhase -= 2.0 * math.Pi
	}
	alpha := clampFloatVal(v.baseAlpha*lfo, 0.01, 0.75)
	v.lpStateL += alpha * (rawL - v.lpStateL)
	v.lpStateR += alpha * (rawR - v.lpStateR)

	envVal := v.env.Next()
	return v.lpStateL * envVal * v.gain, v.lpStateR * envVal * v.gain
}

// bassVoice synthesizes a warm, rounded acoustic/electric bass suitable for BGM underscoring.
type bassVoice struct {
	m        voiceMeta
	phase    float64
	inc      float64
	lpState  float64
	lpAlpha  float64
	lpTarget float64
	lpDecay  float64
	env      dahdsrEnvelope
	gain     float64
}

func newBassVoice(sampleRate int, midi int, velocity float64, meta voiceMeta) *bassVoice {
	sr := float64(sampleRate)
	f0 := midiToFreq(midi)
	vel := clampFloatVal(velocity, 0, 1)
	startAlpha := clampFloatVal(1.0-math.Exp(-2.0*math.Pi*(220.0+950.0*vel)/sr), 0.02, 0.6)
	targetAlpha := clampFloatVal(1.0-math.Exp(-2.0*math.Pi*260.0/sr), 0.01, 0.35)

	return &bassVoice{
		m:        meta,
		inc:      2.0 * math.Pi * f0 / sr,
		lpAlpha:  startAlpha,
		lpTarget: targetAlpha,
		lpDecay:  math.Exp(-1.0 / (0.16 * sr)),
		gain:     0.36 * vel * (0.45 + 0.55*vel),
		env: newDAHDSREnvelope(sampleRate, envParams{
			attackSec:  0.006,
			decaySec:   1.2,
			sustain:    0.55,
			releaseSec: 0.18,
		}),
	}
}

func (v *bassVoice) meta() *voiceMeta                    { return &v.m }
func (v *bassVoice) release()                            { v.env.Release() }
func (v *bassVoice) forceRelease()                       { v.env.ForceRelease() }
func (v *bassVoice) active() bool                        { return v.env.Active() }
func (v *bassVoice) releasing() bool                     { return v.env.Releasing() }
func (v *bassVoice) level() float64                      { return v.env.Level() }
func (v *bassVoice) reverbSendOverride() (float64, bool) { return 0, false }

func (v *bassVoice) renderSample() (float64, float64) {
	if !v.env.Active() {
		return 0, 0
	}
	raw := math.Sin(v.phase) + 0.42*math.Sin(2.0*v.phase) + 0.18*math.Sin(3.0*v.phase)
	v.phase += v.inc
	if v.phase >= 2.0*math.Pi {
		v.phase -= 2.0 * math.Pi
	}
	v.lpAlpha = v.lpTarget + (v.lpAlpha-v.lpTarget)*v.lpDecay
	v.lpState += v.lpAlpha * (raw - v.lpState)
	out := v.lpState * v.env.Next() * v.gain
	return out, out
}

// bellVoice synthesizes a delicate celesta/music-box bell tone.
type bellVoice struct {
	m      voiceMeta
	phases [4]float64
	incs   [4]float64
	amps   [4]float64
	decays [4]float64
	count  int
	env    dahdsrEnvelope
	gainL  float64
	gainR  float64
}

func newBellVoice(sampleRate int, midi int, velocity float64, meta voiceMeta) *bellVoice {
	sr := float64(sampleRate)
	f0 := midiToFreq(midi)
	vel := clampFloatVal(velocity, 0, 1)
	ratios := [4]float64{1.0, 2.0, 3.0, 4.16}
	weights := [4]float64{1.0, 0.38, 0.18, 0.10}
	decaySecs := [4]float64{2.4, 1.4, 0.75, 0.35}

	pan := clampFloatVal(float64(midi-66)/100.0, -0.25, 0.25)
	angle := (pan + 1.0) * (math.Pi / 4.0)
	baseGain := 0.26 * vel * (0.4 + 0.6*vel)

	v := &bellVoice{
		m:     meta,
		gainL: baseGain * math.Cos(angle) * math.Sqrt2,
		gainR: baseGain * math.Sin(angle) * math.Sqrt2,
		env: newDAHDSREnvelope(sampleRate, envParams{
			attackSec:  0.002,
			decaySec:   2.6,
			sustain:    0.04,
			releaseSec: 0.45,
		}),
	}
	nyquist := 0.44 * sr
	for i := 0; i < 4; i++ {
		f := f0 * ratios[i]
		if f >= nyquist {
			break
		}
		v.incs[v.count] = 2.0 * math.Pi * f / sr
		v.amps[v.count] = weights[i]
		v.decays[v.count] = math.Exp(-3.5 / (decaySecs[i] * sr))
		v.count++
	}
	return v
}

func (v *bellVoice) meta() *voiceMeta                    { return &v.m }
func (v *bellVoice) release()                            { v.env.Release() }
func (v *bellVoice) forceRelease()                       { v.env.ForceRelease() }
func (v *bellVoice) active() bool                        { return v.env.Active() }
func (v *bellVoice) releasing() bool                     { return v.env.Releasing() }
func (v *bellVoice) level() float64                      { return v.env.Level() }
func (v *bellVoice) reverbSendOverride() (float64, bool) { return 0, false }

func (v *bellVoice) renderSample() (float64, float64) {
	if !v.env.Active() {
		return 0, 0
	}
	var s float64
	for i := 0; i < v.count; i++ {
		s += math.Sin(v.phases[i]) * v.amps[i]
		v.phases[i] += v.incs[i]
		if v.phases[i] >= 2.0*math.Pi {
			v.phases[i] -= 2.0 * math.Pi
		}
		v.amps[i] *= v.decays[i]
	}
	out := s * v.env.Next()
	return out * v.gainL, out * v.gainR
}
