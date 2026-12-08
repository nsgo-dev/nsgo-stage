package engine

import (
	"math"
)

// voice is a sounding note: an SF2 sampler zone, the voice of a
// synth.Synth, or a recorded sound.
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

// setCoefficients takes g's tuning and keeps f's state, so that a moving
// filter does not click.
func (f *biquadLPF) setCoefficients(g biquadLPF) {
	if !g.enabled {
		return
	}
	f.b0, f.b1, f.b2, f.a1, f.a2 = g.b0, g.b1, g.b2, g.a1, g.a2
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

	// Modulation: the pitch's and the filter's base, and what moves them.
	sampleRate   int
	basePhaseInc float64
	fcCents      float64
	filterQ      float64
	modulated    bool
	tick         int
	modEnv       dahdsrEnvelope
	modEnvLevel  float64
	modEnvPitch  float64
	modEnvFc     float64
	modLFO       sf2LFO
	modLfoPitch  float64
	modLfoFc     float64
	modLfoVolCB  float64
	vibLFO       sf2LFO
	vibPitch     float64
	lfoGain      float64
}

// sf2LFO is a SoundFont LFO: a triangle from -1 to 1 after a delay.
type sf2LFO struct {
	delay int
	phase float64
	inc   float64
}

// advance moves the LFO on by n samples and returns its value.
func (l *sf2LFO) advance(n int) float64 {
	if l.delay > 0 {
		l.delay -= n
		return 0
	}
	l.phase += l.inc * float64(n)
	l.phase -= math.Floor(l.phase)
	// A triangle starting at 0 and rising, as the specification has it.
	p := l.phase
	switch {
	case p < 0.25:
		return 4 * p
	case p < 0.75:
		return 2 - 4*p
	}
	return 4*p - 4
}

// sf2ModBlock is how many samples share one computation of the
// modulators' pitch and filter.
const sf2ModBlock = 16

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
	midiVel := clampIntVal(int(math.Round(clampFloatVal(velocity, 0, 1)*127)), 1, 127)
	if zone.OverrideVelocity >= 0 && zone.OverrideVelocity <= 127 {
		midiVel = zone.OverrideVelocity
	}
	// What the modulators add to each generator: velocity's loudness and
	// tone among them.
	d := modDeltas(zone, playKey, midiVel)
	tc := func(base int, gen uint16) float64 { return timecentsToSeconds(base + int(math.Round(d[gen]))) }

	semitones := float64(playKey-zone.RootKey)*(float64(zone.ScaleTuning)/100.0) +
		float64(zone.CoarseTune) + d[genCoarseTune] +
		(float64(zone.FineTune+int(sample.PitchCorrection))+d[genFineTune])/100.0
	srcRate := float64(sample.SampleRate)
	if srcRate <= 0 {
		srcRate = float64(sampleRate)
	}
	phaseInc := (srcRate / float64(sampleRate)) * math.Pow(2.0, semitones/12.0)

	baseGain := centibelsToGain(clampFloatVal(zone.AttenuationCB+d[genInitialAttenuation], 0, 1440)) * sf2Gain

	pan := clampFloatVal(zone.Pan+d[genPan]/500, -1, 1)
	angle := (pan + 1.0) * (math.Pi / 4.0)
	gainL := baseGain * math.Cos(angle)
	gainR := baseGain * math.Sin(angle)

	// Key-tracked hold and decay timecents.
	keyDelta := 60 - playKey
	holdTC := zone.HoldVolEnvTC + keyDelta*zone.KeyToVolEnvHold
	decayTC := zone.DecayVolEnvTC + keyDelta*zone.KeyToVolEnvDecay

	env := newDAHDSREnvelope(sampleRate, envParams{
		delaySec:   tc(zone.DelayVolEnvTC, genDelayVolEnv),
		attackSec:  tc(zone.AttackVolEnvTC, genAttackVolEnv),
		holdSec:    tc(holdTC, genHoldVolEnv),
		decaySec:   tc(decayTC, genDecayVolEnv),
		sustain:    centibelsToGain(clampFloatVal(zone.SustainVolEnvCB+d[genSustainVolEnv], 0, 1440)),
		releaseSec: tc(zone.ReleaseVolEnvTC, genReleaseVolEnv),
	})

	meta.exclusiveClass = zone.ExclusiveClass
	modHold := zone.HoldModEnvTC + keyDelta*zone.KeyToModEnvHold
	modDecay := zone.DecayModEnvTC + keyDelta*zone.KeyToModEnvDecay
	sr := float64(sampleRate)
	fcCents := zone.FilterFcCents + d[genInitialFilterFc]
	v := &sf2Voice{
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
	}
	v.sampleRate = sampleRate
	v.basePhaseInc = phaseInc
	v.fcCents = fcCents
	v.filterQ = clampFloatVal(zone.InitialFilterQ+d[genInitialFilterQ]/10, 0, 96)
	v.modEnvPitch = float64(zone.ModEnvToPitch) + d[genModEnvToPitch]
	v.modEnvFc = float64(zone.ModEnvToFilterFc) + d[genModEnvToFilterFc]
	v.modLfoPitch = float64(zone.ModLfoToPitch) + d[genModLfoToPitch]
	v.modLfoFc = float64(zone.ModLfoToFilterFc) + d[genModLfoToFilterFc]
	v.modLfoVolCB = float64(zone.ModLfoToVolCB) + d[genModLfoToVolume]
	v.vibPitch = float64(zone.VibLfoToPitch) + d[genVibLfoToPitch]
	v.lfoGain = 1
	if v.modEnvPitch != 0 || v.modEnvFc != 0 {
		v.modEnv = newDAHDSREnvelope(sampleRate, envParams{
			delaySec:   tc(zone.DelayModEnvTC, genDelayModEnv),
			attackSec:  tc(zone.AttackModEnvTC, genAttackModEnv),
			holdSec:    tc(modHold, genHoldModEnv),
			decaySec:   tc(modDecay, genDecayModEnv),
			sustain:    clampFloatVal(zone.SustainModEnv-d[genSustainModEnv]/1000, 0, 1),
			releaseSec: tc(zone.ReleaseModEnvTC, genReleaseModEnv),
		})
	}
	v.modLFO = sf2LFO{delay: int(tc(zone.DelayModLFOTC, genDelayModLFO) * sr),
		inc: zone.FreqModLFO * math.Pow(2, d[genFreqModLFO]/1200) / sr}
	v.vibLFO = sf2LFO{delay: int(tc(zone.DelayVibLFOTC, genDelayVibLFO) * sr),
		inc: zone.FreqVibLFO * math.Pow(2, d[genFreqVibLFO]/1200) / sr}
	v.modulated = v.modEnvPitch != 0 || v.modEnvFc != 0 || v.modLfoPitch != 0 || v.modLfoFc != 0 ||
		v.modLfoVolCB != 0 || v.vibPitch != 0
	if v.modulated || fcCents < 13450 {
		v.filter = newBiquadLPF(sampleRate, v.cutoff(0), zone.InitialFilterQ)
	}
	return v
}

// cutoff returns the filter's cutoff in hertz, moved by cents.
func (v *sf2Voice) cutoff(cents float64) float64 {
	return clampFloatVal(absCentsToHz(clampFloatVal(v.fcCents+cents, 1500, 13500)), 20, 0.44*float64(v.sampleRate))
}

// modulate advances the modulators by a block and sets the pitch, the
// filter and the LFO's gain for it.
func (v *sf2Voice) modulate() {
	mod := v.modLFO.advance(sf2ModBlock)
	vib := v.vibLFO.advance(sf2ModBlock)
	pitch := v.modEnvPitch*v.modEnvLevel + v.modLfoPitch*mod + v.vibPitch*vib
	v.phaseInc = v.basePhaseInc * math.Pow(2, pitch/1200)
	if v.filter.enabled {
		f := newBiquadLPF(v.sampleRate, v.cutoff(v.modEnvFc*v.modEnvLevel+v.modLfoFc*mod), v.filterQ)
		v.filter.setCoefficients(f)
	}
	v.lfoGain = 1
	if v.modLfoVolCB != 0 {
		v.lfoGain = math.Pow(10, -v.modLfoVolCB*mod/200)
	}
}

func (v *sf2Voice) meta() *voiceMeta { return &v.m }

func (v *sf2Voice) release() {
	v.env.Release()
	v.modEnv.Release()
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

	if v.modulated {
		v.modEnvLevel = v.modEnv.Next()
		if v.tick%sf2ModBlock == 0 {
			v.modulate()
		}
		v.tick++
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

	out := s * envVal * v.lfoGain
	return out * v.gainL, out * v.gainR
}

// renderBlock accumulates up to n samples of v into dryL/dryR (and wetL/wetR
// when revSend > 0) with track gain (trGainL, trGainR), avoiding per-sample
// interface dispatch and bounds/modulo overhead on the interior of the sample.
func (v *sf2Voice) renderBlock(n int, dryL, dryR, wetL, wetR []float64, trGainL, trGainR, revSend float64) {
	if v.finished || !v.env.Active() {
		v.finished = true
		return
	}
	data := v.data
	start := v.start
	end := v.end
	startLoop := v.startLoop
	endLoop := v.endLoop
	loopLen := float64(endLoop - startLoop)
	endLoopF := float64(endLoop)
	looping := v.loopingNow()
	limit := end
	if looping {
		limit = endLoop
	}
	safeLo := start + 1
	safeHi := limit - 2

	gL := v.gainL * trGainL
	gR := v.gainR * trGainR
	wL := gL * revSend
	wR := gR * revSend
	hasWet := revSend > 0

	pos := v.pos
	phaseInc := v.phaseInc
	lfoGain := v.lfoGain
	wrapped := v.wrapped
	modulated := v.modulated

	fltEnabled := v.filter.enabled
	b0, b1, b2 := v.filter.b0, v.filter.b1, v.filter.b2
	a1, a2 := v.filter.a1, v.filter.a2
	x1, x2 := v.filter.x1, v.filter.x2
	y1, y2 := v.filter.y1, v.filter.y2

	for i := range n {
		if modulated {
			v.modEnvLevel = v.modEnv.Next()
			if v.tick%sf2ModBlock == 0 {
				v.filter.x1, v.filter.x2, v.filter.y1, v.filter.y2 = x1, x2, y1, y2
				v.modulate()
				phaseInc = v.phaseInc
				lfoGain = v.lfoGain
				if fltEnabled {
					b0, b1, b2 = v.filter.b0, v.filter.b1, v.filter.b2
					a1, a2 = v.filter.a1, v.filter.a2
				}
			}
			v.tick++
		}
		if looping && pos >= endLoopF {
			pos -= loopLen
			if pos >= endLoopF {
				pos = float64(startLoop) + math.Mod(pos-float64(startLoop), loopLen)
			}
			wrapped = true
		}
		i0 := int(pos)
		if i0 >= end {
			v.finished = true
			break
		}
		frac := pos - float64(i0)
		var sy0, sy1, sy2, sy3 float64
		if i0 >= safeLo && i0 < safeHi {
			sy0 = float64(data[i0-1])
			sy1 = float64(data[i0])
			sy2 = float64(data[i0+1])
			sy3 = float64(data[i0+2])
		} else {
			v.wrapped = wrapped
			sy0 = v.sampleAt(i0-1, looping)
			sy1 = v.sampleAt(i0, looping)
			sy2 = v.sampleAt(i0+1, looping)
			sy3 = v.sampleAt(i0+2, looping)
		}

		c0 := sy1
		c1 := 0.5 * (sy2 - sy0)
		c2 := sy0 - 2.5*sy1 + 2.0*sy2 - 0.5*sy3
		c3 := 0.5*(sy3-sy0) + 1.5*(sy1-sy2)
		s := ((c3*frac+c2)*frac+c1)*frac + c0

		if fltEnabled {
			y := b0*s + b1*x1 + b2*x2 - a1*y1 - a2*y2
			x2, x1 = x1, s
			y2, y1 = y1, y
			s = y
		}

		envVal := v.env.Next()
		out := s * envVal * lfoGain
		dryL[i] += out * gL
		dryR[i] += out * gR
		if hasWet {
			wetL[i] += out * wL
			wetR[i] += out * wR
		}

		pos += phaseInc
		if looping && pos >= endLoopF {
			pos -= loopLen
			if pos >= endLoopF {
				pos = float64(startLoop) + math.Mod(pos-float64(startLoop), loopLen)
			}
			wrapped = true
		}

		if !v.env.Active() {
			v.finished = true
			break
		}
	}

	v.pos = pos
	v.wrapped = wrapped
	v.filter.x1, v.filter.x2, v.filter.y1, v.filter.y2 = x1, x2, y1, y2
}

// sf2Gain makes up the 4 dB a channel's resting volume of 100 takes off
// every SoundFont note, so that samples play about as loud as the
// synthesized instruments a piece was mixed for.
const sf2Gain = 1.6
