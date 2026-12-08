package engine

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo-stage/audio/internal/score"
	"github.com/nsgo-dev/nsgo-stage/audio/synth"
)

const (
	// DefaultSampleRate is the default synthesis sample rate in Hz.
	DefaultSampleRate = 44100
	// DefaultBitDepth is the default WAV export bit depth.
	DefaultBitDepth = 16
	// DefaultMaxPolyphony is the default simultaneous voice cap.
	DefaultMaxPolyphony = 64
	// DefaultLoopTailSeconds is the default release/reverb tail wrapped at loop boundaries.
	DefaultLoopTailSeconds = 4.0
	// DefaultNaturalTailSeconds is the default release/reverb tail appended in natural mode.
	DefaultNaturalTailSeconds = 2.5
)

// RenderMode controls how a score's ending and loop semantics are rendered.
type RenderMode int

const (
	// ModeAuto chooses ModeSeamlessLoop when Score.Loop is valid and no target
	// duration is requested, ModeTimedVideo when TargetDuration > 0, and
	// ModeNatural otherwise.
	ModeAuto RenderMode = iota
	// ModeSeamlessLoop renders the score's loop region, synthesizes release and
	// reverb tails past the loop end, and wraps them sample-accurately into the
	// start of the loop buffer for an exact loop-length output with zero clicks.
	ModeSeamlessLoop
	// ModeTimedVideo renders to an exact target duration with smooth fade-in and
	// musical fade-out.
	ModeTimedVideo
	// ModeNatural renders all musical content plus release and reverb decay tail.
	ModeNatural
)

// RenderOptions configures offline and streaming score synthesis.
type RenderOptions struct {
	SampleRate     int           // Output sample rate in Hz (default 44100).
	Mode           RenderMode    // Ending and loop rendering mode (default ModeAuto).
	SoundFont      *SoundFont    // Optional loaded .sf2 SoundFont; nil plays the built-in instruments.
	MaxPolyphony   int           // Maximum simultaneous active voices (default 64).
	TargetDuration float64       // Optional target duration override in seconds (> 0).
	FadeIn         float64       // Optional fade-in override in seconds (> 0).
	FadeOut        float64       // Optional fade-out override in seconds (> 0).
	TailSeconds    float64       // Optional tail duration override in seconds (> 0).
	Effects        EffectsConfig // Master bus reverb, warmth filter, and limiter settings.
	DisableEffects bool          // Bypass master reverb and warmth filter (soft limiter still applies unless LimiterCeiling < 0).
}

// DefaultRenderOptions returns standard high-quality rendering options.
func DefaultRenderOptions() RenderOptions {
	return RenderOptions{
		SampleRate:   DefaultSampleRate,
		Mode:         ModeAuto,
		MaxPolyphony: DefaultMaxPolyphony,
		Effects:      DefaultEffectsConfig(),
	}
}

type eventKind uint8

// Ordering matters at identical sample offsets:
// release old notes -> pedal up -> pedal down -> trigger new notes.
const (
	evNoteOff eventKind = iota
	evPedalUp
	evPedalDown
	evNoteOn
	evSound
)

type synthEvent struct {
	sample   int64
	kind     eventKind
	trackIdx int
	channel  int
	midi     int
	velocity float64
	noteID   uint64
	order    int
	sound    *score.SoundEvent
}

type trackState struct {
	track       *score.Track
	preset      *SF2Preset
	synth       synth.Synth
	sustainDown bool
	panL        float64
	panR        float64
}

type synthEngine struct {
	sampleRate   int
	seed         int64
	maxPolyphony int
	soundFont    *SoundFont
	masterVolume float64
	tracks       []trackState
	voices       []voice
	zoneScratch  []*SF2Zone
	reverb       *StereoReverb
	warmth       *WarmthFilter
	limiter      *SoftLimiter
}

func newSynthEngine(s *score.Score, opts RenderOptions) *synthEngine {
	sr := opts.SampleRate
	if sr <= 0 {
		sr = DefaultSampleRate
	}
	maxPoly := opts.MaxPolyphony
	if maxPoly <= 0 {
		maxPoly = DefaultMaxPolyphony
	}

	fx := opts.Effects.resolved()
	var reverb *StereoReverb
	var warmth *WarmthFilter
	if opts.DisableEffects {
		reverb = &StereoReverb{enabled: false}
		warmth = NewWarmthFilter(sr, -1)
	} else {
		reverb = NewStereoReverb(sr, fx.ReverbRoomSize, fx.ReverbDamping, fx.ReverbWidth, fx.ReverbMix)
		warmth = NewWarmthFilter(sr, fx.WarmthCutoffHz)
	}
	limiter := NewSoftLimiter(sr, fx.LimiterCeiling)

	tracks := make([]trackState, len(s.Tracks))
	for i, tr := range s.Tracks {
		if tr == nil {
			continue
		}
		pan := clampFloatVal(tr.Pan, -1, 1)
		angle := (pan + 1.0) * (math.Pi / 4.0)
		tracks[i] = trackState{
			track:  tr,
			preset: resolveTrackPreset(opts.SoundFont, tr),
			synth:  tr.Synth,
			panL:   math.Cos(angle) * math.Sqrt2,
			panR:   math.Sin(angle) * math.Sqrt2,
		}
	}

	masterVol := s.MasterVolume
	if masterVol < 0 {
		masterVol = 0
	}

	return &synthEngine{
		sampleRate:   sr,
		seed:         s.Seed,
		maxPolyphony: maxPoly,
		soundFont:    opts.SoundFont,
		masterVolume: masterVol,
		tracks:       tracks,
		voices:       make([]voice, 0, maxPoly),
		zoneScratch:  make([]*SF2Zone, 0, 8),
		reverb:       reverb,
		warmth:       warmth,
		limiter:      limiter,
	}
}

func resolveTrackPreset(sf *SoundFont, tr *score.Track) *SF2Preset {
	if sf == nil || tr == nil {
		return nil
	}
	if tr.Instrument != "" {
		if p := sf.FindPresetByName(tr.Instrument); p != nil {
			return p
		}
	}
	return sf.FindPreset(tr.Bank, tr.Program)
}

func (e *synthEngine) handleEvent(ev synthEvent) {
	if ev.trackIdx < 0 || ev.trackIdx >= len(e.tracks) {
		return
	}
	ts := &e.tracks[ev.trackIdx]
	if ts.track == nil || ts.track.Muted {
		return
	}

	switch ev.kind {
	case evNoteOn:
		e.triggerNote(ev, ts)
	case evSound:
		e.ensureVoiceSlot()
		e.voices = append(e.voices, newSoundVoice(ev.sound, e.sampleRate, voiceMeta{trackIdx: ev.trackIdx}))
	case evNoteOff:
		for _, v := range e.voices {
			m := v.meta()
			if m.noteID == ev.noteID {
				if ts.sustainDown {
					m.sustained = true
				} else {
					v.release()
				}
			}
		}
	case evPedalDown:
		ts.sustainDown = true
	case evPedalUp:
		ts.sustainDown = false
		for _, v := range e.voices {
			m := v.meta()
			if m.trackIdx == ev.trackIdx && m.sustained {
				m.sustained = false
				v.release()
			}
		}
	}
}

func (e *synthEngine) releaseAll() {
	for i := range e.tracks {
		e.tracks[i].sustainDown = false
	}
	for _, v := range e.voices {
		v.meta().sustained = false
		v.release()
	}
}

func (e *synthEngine) triggerNote(ev synthEvent, ts *trackState) {
	meta := voiceMeta{
		noteID:   ev.noteID,
		trackIdx: ev.trackIdx,
		channel:  ev.channel,
		midi:     ev.midi,
	}

	if ts.synth == nil && ts.preset != nil && e.soundFont != nil {
		midiVel := clampIntVal(int(math.Round(clampFloatVal(ev.velocity, 0, 1)*127.0)), 1, 127)
		e.zoneScratch = ts.preset.MatchZones(ev.midi, midiVel, e.zoneScratch[:0])
		if len(e.zoneScratch) > 0 {
			for _, z := range e.zoneScratch {
				if z.ExclusiveClass > 0 {
					e.cutExclusiveClass(ev.trackIdx, z.ExclusiveClass)
				}
				e.ensureVoiceSlot()
				e.voices = append(e.voices, newSF2Voice(e.soundFont, z, e.sampleRate, ev.midi, ev.velocity, meta))
			}
			return
		}
	}

	s := ts.synth
	if s == nil {
		s = builtin(ts.track.Instrument, ts.track.Program)
	}
	e.ensureVoiceSlot()
	seed := noteSeed(e.seed, ev.trackIdx, ev.noteID)
	e.voices = append(e.voices, newSynthVoice(s, e.sampleRate, ev.midi, ev.velocity, seed, meta))
}

func (e *synthEngine) cutExclusiveClass(trackIdx, exclusiveClass int) {
	for _, v := range e.voices {
		m := v.meta()
		if m.trackIdx == trackIdx && m.exclusiveClass == exclusiveClass {
			m.sustained = false
			v.forceRelease()
		}
	}
}

func (e *synthEngine) ensureVoiceSlot() {
	if len(e.voices) < e.maxPolyphony {
		return
	}
	// First prune inactive voices.
	e.pruneInactiveVoices()
	if len(e.voices) < e.maxPolyphony {
		return
	}
	// Deterministically steal the quietest releasing voice, or oldest active voice.
	stealIdx := -1
	bestLevel := math.MaxFloat64
	for i, v := range e.voices {
		if v.releasing() {
			lv := v.level()
			if lv < bestLevel {
				bestLevel = lv
				stealIdx = i
			}
		}
	}
	// Otherwise the oldest note: a sound is cut only when nothing else plays.
	for i, v := range e.voices {
		if _, isSound := v.(*soundVoice); stealIdx < 0 && !isSound {
			stealIdx = i
		}
	}
	if stealIdx < 0 {
		stealIdx = 0
	}
	e.voices = append(e.voices[:stealIdx], e.voices[stealIdx+1:]...)
}

func (e *synthEngine) pruneInactiveVoices() {
	n := 0
	for _, v := range e.voices {
		if v.active() {
			e.voices[n] = v
			n++
		}
	}
	clear(e.voices[n:])
	e.voices = e.voices[:n]
}

// renderSamplePreLimiter synthesizes one stereo sample through track mixing,
// aux stereo reverb, warmth low-pass filter, and master volume, stopping just
// before the soft limiter so seamless loop wrapping can sum linearly first.
func (e *synthEngine) renderSamplePreLimiter() (float64, float64) {
	var dryL, dryR float64
	var wetInL, wetInR float64

	alive := 0
	for _, v := range e.voices {
		if !v.active() {
			continue
		}
		vl, vr := v.renderSample()
		if v.active() {
			e.voices[alive] = v
			alive++
		}

		ts := &e.tracks[v.meta().trackIdx]
		vol := ts.track.Volume
		sl := vl * vol * ts.panL
		sr := vr * vol * ts.panR
		dryL += sl
		dryR += sr

		revSend := ts.track.ReverbSend
		if zRev, ok := v.reverbSendOverride(); ok && zRev > revSend {
			revSend = zRev
		}
		if revSend > 0 {
			wetInL += sl * revSend
			wetInR += sr * revSend
		}
	}
	if alive < len(e.voices) {
		clear(e.voices[alive:])
		e.voices = e.voices[:alive]
	}

	wetL, wetR := e.reverb.Process(wetInL, wetInR)
	mixL := (dryL + wetL) * e.masterVolume
	mixR := (dryR + wetR) * e.masterVolume
	return e.warmth.Process(mixL, mixR)
}

const renderBlockSize = 256

// renderBlockPreLimiter synthesizes n <= renderBlockSize stereo samples into
// outL/outR (pre-limiter) using block voice rendering.
func (e *synthEngine) renderBlockPreLimiter(n int, outL, outR []float64) {
	var dryL, dryR, wetInL, wetInR [renderBlockSize]float64
	dL, dR := dryL[:n], dryR[:n]
	wL, wR := wetInL[:n], wetInR[:n]

	alive := 0
	for _, v := range e.voices {
		if !v.active() {
			continue
		}
		ts := &e.tracks[v.meta().trackIdx]
		vol := ts.track.Volume
		trGainL := vol * ts.panL
		trGainR := vol * ts.panR
		revSend := ts.track.ReverbSend
		if zRev, ok := v.reverbSendOverride(); ok && zRev > revSend {
			revSend = zRev
		}
		if sv, ok := v.(*sf2Voice); ok {
			sv.renderBlock(n, dL, dR, wL, wR, trGainL, trGainR, revSend)
		} else {
			for i := range n {
				if !v.active() {
					break
				}
				vl, vr := v.renderSample()
				sl := vl * trGainL
				sr := vr * trGainR
				dL[i] += sl
				dR[i] += sr
				if revSend > 0 {
					wL[i] += sl * revSend
					wR[i] += sr * revSend
				}
			}
		}
		if v.active() {
			e.voices[alive] = v
			alive++
		}
	}
	if alive < len(e.voices) {
		clear(e.voices[alive:])
		e.voices = e.voices[:alive]
	}

	mv := e.masterVolume
	for i := range n {
		rl, rr := e.reverb.Process(wL[i], wR[i])
		outL[i], outR[i] = e.warmth.Process((dL[i]+rl)*mv, (dR[i]+rr)*mv)
	}
}

func resolveModeAndDurations(s *score.Score, opts RenderOptions) (mode RenderMode, targetDur, fadeIn, fadeOut, tail float64, err error) {
	targetDur = s.TargetDuration
	if opts.TargetDuration > 0 {
		targetDur = opts.TargetDuration
	}
	fadeIn = s.FadeIn
	if opts.FadeIn > 0 {
		fadeIn = opts.FadeIn
	}
	fadeOut = s.FadeOut
	if opts.FadeOut > 0 {
		fadeOut = opts.FadeOut
	}
	tail = s.TailSeconds
	if opts.TailSeconds > 0 {
		tail = opts.TailSeconds
	}

	mode = opts.Mode
	if mode == ModeAuto {
		if s.Loop.Valid() && targetDur <= 0 {
			mode = ModeSeamlessLoop
		} else if targetDur > 0 {
			mode = ModeTimedVideo
		} else {
			mode = ModeNatural
		}
	}

	switch mode {
	case ModeSeamlessLoop:
		if !s.Loop.Valid() {
			return 0, 0, 0, 0, 0, errors.New("seamless loop mode requires a valid enabled score.Loop")
		}
		if tail <= 0 {
			tail = DefaultLoopTailSeconds
		}
	case ModeTimedVideo:
		if targetDur <= 0 {
			return 0, 0, 0, 0, 0, errors.New("timed video mode requires TargetDuration > 0")
		}
	case ModeNatural:
		if tail <= 0 {
			tail = DefaultNaturalTailSeconds
		}
	default:
		return 0, 0, 0, 0, 0, fmt.Errorf("unknown render mode: %d", mode)
	}
	return mode, targetDur, fadeIn, fadeOut, tail, nil
}

func buildScoreEvents(
	s *score.Score,
	tl *score.Timeline,
	sampleRate int,
	windowStartSample int64,
	windowEndSample int64,
	tileLoop bool,
) ([]synthEvent, []bool) {
	events := make([]synthEvent, 0, 128)
	initialSustain := make([]bool, len(s.Tracks))
	var nextNoteID uint64 = 1
	order := 0

	addPass := func(offsetSamples int64, srcStart, srcEnd int64, checkInitialPedal bool) {
		for ti, tr := range s.Tracks {
			if tr == nil || tr.Muted {
				continue
			}
			for _, p := range tr.Pedals {
				ps := tl.BeatToSample(p.Beat, sampleRate)
				if checkInitialPedal && ps < srcStart {
					initialSustain[ti] = p.IsDown()
					continue
				}
				if ps < srcStart || (srcEnd > 0 && ps >= srcEnd) {
					continue
				}
				rel := ps - srcStart + offsetSamples
				kind := evPedalUp
				if p.IsDown() {
					kind = evPedalDown
				}
				events = append(events, synthEvent{
					sample:   rel,
					kind:     kind,
					trackIdx: ti,
					order:    order,
				})
				order++
			}
			for si := range tr.Sounds {
				snd := &tr.Sounds[si]
				ss := tl.BeatToSample(snd.Beat, sampleRate)
				if ss < srcStart || (srcEnd > 0 && ss >= srcEnd) {
					continue
				}
				events = append(events, synthEvent{
					sample:   ss - srcStart + offsetSamples,
					kind:     evSound,
					trackIdx: ti,
					order:    order,
					sound:    snd,
				})
				order++
			}
			for _, n := range tr.Notes {
				ns := tl.BeatToSample(n.Start, sampleRate)
				if ns < srcStart || (srcEnd > 0 && ns >= srcEnd) {
					continue
				}
				ne := tl.BeatToSample(n.End(), sampleRate)
				if ne <= ns {
					ne = ns + 1
				}
				relStart := ns - srcStart + offsetSamples
				relEnd := ne - srcStart + offsetSamples
				id := nextNoteID
				nextNoteID++
				events = append(events,
					synthEvent{
						sample:   relStart,
						kind:     evNoteOn,
						trackIdx: ti,
						channel:  n.Channel,
						midi:     n.MIDI,
						velocity: n.Velocity,
						noteID:   id,
						order:    order,
					},
					synthEvent{
						sample:   relEnd,
						kind:     evNoteOff,
						trackIdx: ti,
						channel:  n.Channel,
						midi:     n.MIDI,
						noteID:   id,
						order:    order + 1,
					},
				)
				order += 2
			}
		}
	}

	if tileLoop && s.Loop.Valid() {
		loopStart, loopEnd, ok := tl.LoopBoundsSamples(sampleRate)
		loopLen := loopEnd - loopStart
		if ok && loopLen > 0 && windowEndSample > loopEnd {
			// Play initial intro + first loop [0, loopEnd).
			addPass(0, 0, loopEnd, false)
			// Repeat loop region [loopStart, loopEnd) to fill up to windowEndSample.
			for offset := loopEnd; offset < windowEndSample; offset += loopLen {
				addPass(offset, loopStart, loopEnd, false)
			}
		} else {
			addPass(0, windowStartSample, windowEndSample, windowStartSample > 0)
		}
	} else {
		addPass(0, windowStartSample, windowEndSample, windowStartSample > 0)
	}

	slices.SortFunc(events, compareSynthEvents)
	return events, initialSustain
}

func compareSynthEvents(a, b synthEvent) int {
	if c := cmp.Compare(a.sample, b.sample); c != 0 {
		return c
	}
	if c := cmp.Compare(a.kind, b.kind); c != 0 {
		return c
	}
	if c := cmp.Compare(a.trackIdx, b.trackIdx); c != 0 {
		return c
	}
	if c := cmp.Compare(a.midi, b.midi); c != 0 {
		return c
	}
	return cmp.Compare(a.order, b.order)
}

// Render deterministically synthesizes s into a stereo float32 PCMBuffer.
func Render(s *score.Score, opts RenderOptions) (*PCMBuffer, error) {
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("validate score: %w", err)
	}
	sr := opts.SampleRate
	if sr <= 0 {
		sr = DefaultSampleRate
	}
	opts.SampleRate = sr

	sc := s.Clone()
	sc.Normalize()

	tl, err := sc.Timeline()
	if err != nil {
		return nil, fmt.Errorf("build timeline: %w", err)
	}
	mode, targetDur, fadeIn, fadeOut, tailSec, err := resolveModeAndDurations(sc, opts)
	if err != nil {
		return nil, err
	}

	switch mode {
	case ModeSeamlessLoop:
		return renderSeamlessLoop(sc, tl, opts, tailSec)
	case ModeTimedVideo:
		return renderTimedVideo(sc, tl, opts, targetDur, fadeIn, fadeOut)
	default:
		return renderNatural(sc, tl, opts, tailSec, fadeIn, fadeOut)
	}
}

func renderSeamlessLoop(s *score.Score, tl *score.Timeline, opts RenderOptions, tailSec float64) (*PCMBuffer, error) {
	sr := opts.SampleRate
	loopStart, loopEnd, ok := tl.LoopBoundsSamples(sr)
	if !ok || loopEnd <= loopStart {
		return nil, errors.New("invalid loop sample bounds")
	}
	loopFrames := int(loopEnd - loopStart)
	tailFrames := max(0, int(math.Round(tailSec*float64(sr))))

	events, initialSustain := buildScoreEvents(s, tl, sr, loopStart, loopEnd, false)
	eng := newSynthEngine(s, opts)
	for i, down := range initialSustain {
		if i < len(eng.tracks) {
			eng.tracks[i].sustainDown = down
		}
	}

	// Render body + tail linearly (pre-limiter) in float64 for clean wrap summation.
	body := make([]float64, loopFrames*2)
	tail := make([]float64, tailFrames*2)

	var blkL, blkR [renderBlockSize]float64
	evIdx := 0
	for f := 0; f < loopFrames; {
		for evIdx < len(events) && events[evIdx].sample <= int64(f) {
			eng.handleEvent(events[evIdx])
			evIdx++
		}
		end := min(f+renderBlockSize, loopFrames)
		if evIdx < len(events) && events[evIdx].sample < int64(end) {
			end = int(events[evIdx].sample)
		}
		n := end - f
		eng.renderBlockPreLimiter(n, blkL[:n], blkR[:n])
		for i := range n {
			body[(f+i)*2] = blkL[i]
			body[(f+i)*2+1] = blkR[i]
		}
		f = end
	}

	// Release held sustain pedals at the loop end so sustained chords decay smoothly
	// into the wrapped tail instead of ringing infinitely.
	for i := range eng.tracks {
		if eng.tracks[i].sustainDown {
			eng.handleEvent(synthEvent{kind: evPedalUp, trackIdx: i})
		}
	}

	for f := 0; f < tailFrames; {
		samplePos := int64(loopFrames + f)
		for evIdx < len(events) && events[evIdx].sample <= samplePos {
			if events[evIdx].kind != evNoteOn {
				eng.handleEvent(events[evIdx])
			}
			evIdx++
		}
		end := min(f+renderBlockSize, tailFrames)
		if evIdx < len(events) && events[evIdx].sample < int64(loopFrames+end) {
			end = int(events[evIdx].sample) - loopFrames
		}
		n := end - f
		eng.renderBlockPreLimiter(n, blkL[:n], blkR[:n])
		for i := range n {
			tail[(f+i)*2] = blkL[i]
			tail[(f+i)*2+1] = blkR[i]
		}
		f = end
	}

	// Apply a short raised-cosine fade-out on the very end of the tail so truncating
	// residual reverb decay never introduces a step inside the wrapped region.
	tailFade := min(tailFrames, max(1, sr/20)) // 50 ms
	if tailFade > 1 {
		startFade := tailFrames - tailFade
		for i := 0; i < tailFade; i++ {
			u := float64(i) / float64(tailFade-1)
			g := 0.5 * (1.0 + math.Cos(math.Pi*u))
			idx := (startFade + i) * 2
			tail[idx] *= g
			tail[idx+1] *= g
		}
	}

	// Wrap tail sample-accurately into the loop buffer.
	for f := 0; f < tailFrames; f++ {
		dst := f % loopFrames
		body[dst*2] += tail[f*2]
		body[dst*2+1] += tail[f*2+1]
	}

	// Pre-roll the soft limiter over the end of the wrapped loop so its envelope state
	// is continuous across the loop boundary (frame loopFrames-1 -> frame 0).
	preRoll := min(loopFrames, sr/4) // up to 250 ms
	for f := loopFrames - preRoll; f < loopFrames; f++ {
		_, _ = eng.limiter.Process(body[f*2], body[f*2+1])
	}

	out := NewPCMBuffer(sr, loopFrames)
	for f := 0; f < loopFrames; f++ {
		l, r := eng.limiter.Process(body[f*2], body[f*2+1])
		out.Samples[f*2] = float32(l)
		out.Samples[f*2+1] = float32(r)
	}
	return out, nil
}

func renderTimedVideo(s *score.Score, tl *score.Timeline, opts RenderOptions, targetDur, fadeIn, fadeOut float64) (*PCMBuffer, error) {
	sr := opts.SampleRate
	totalFrames := int(math.Round(targetDur * float64(sr)))
	if totalFrames <= 0 {
		return NewPCMBuffer(sr, 0), nil
	}

	events, _ := buildScoreEvents(s, tl, sr, 0, int64(totalFrames), true)
	eng := newSynthEngine(s, opts)

	fadeInFrames := min(totalFrames, max(0, int(math.Round(fadeIn*float64(sr)))))
	fadeOutFrames := min(totalFrames, max(0, int(math.Round(fadeOut*float64(sr)))))

	out := NewPCMBuffer(sr, totalFrames)
	var blkL, blkR [renderBlockSize]float64
	evIdx := 0
	for f := 0; f < totalFrames; {
		for evIdx < len(events) && events[evIdx].sample <= int64(f) {
			eng.handleEvent(events[evIdx])
			evIdx++
		}
		end := min(f+renderBlockSize, totalFrames)
		if evIdx < len(events) && events[evIdx].sample < int64(end) {
			end = int(events[evIdx].sample)
		}
		n := end - f
		eng.renderBlockPreLimiter(n, blkL[:n], blkR[:n])
		for i := range n {
			g := fadeGain(f+i, totalFrames, fadeInFrames, fadeOutFrames)
			l, r := eng.limiter.Process(blkL[i]*g, blkR[i]*g)
			out.Samples[(f+i)*2] = float32(l)
			out.Samples[(f+i)*2+1] = float32(r)
		}
		f = end
	}
	return out, nil
}

func renderNatural(s *score.Score, tl *score.Timeline, opts RenderOptions, tailSec, fadeIn, fadeOut float64) (*PCMBuffer, error) {
	sr := opts.SampleRate
	contentEnd := tl.BeatToSample(max(s.ContentEndBeat(), s.Length), sr)
	// Sounds play to their own end, which beats do not measure.
	soundEnd := int64(0)
	for _, tr := range s.Tracks {
		if tr == nil || tr.Muted {
			continue
		}
		for _, snd := range tr.Sounds {
			soundEnd = max(soundEnd, tl.BeatToSample(snd.Beat, sr)+snd.Frames(sr))
		}
	}
	contentEnd = max(contentEnd, soundEnd)
	tailFrames := max(0, int64(math.Round(tailSec*float64(sr))))
	totalFrames := int(contentEnd + tailFrames)
	if totalFrames <= 0 {
		return NewPCMBuffer(sr, 0), nil
	}

	events, _ := buildScoreEvents(s, tl, sr, 0, 0, false)
	eng := newSynthEngine(s, opts)

	fadeInFrames := min(totalFrames, max(0, int(math.Round(fadeIn*float64(sr)))))
	fadeOutFrames := min(totalFrames, max(0, int(math.Round(fadeOut*float64(sr)))))

	out := NewPCMBuffer(sr, totalFrames)
	var blkL, blkR [renderBlockSize]float64
	evIdx := 0
	releasedAtEnd := false
	for f := 0; f < totalFrames; {
		for evIdx < len(events) && events[evIdx].sample <= int64(f) {
			eng.handleEvent(events[evIdx])
			evIdx++
		}
		if !releasedAtEnd && int64(f) >= contentEnd {
			releasedAtEnd = true
			eng.releaseAll()
		}
		end := min(f+renderBlockSize, totalFrames)
		if evIdx < len(events) && events[evIdx].sample < int64(end) {
			end = int(events[evIdx].sample)
		}
		if !releasedAtEnd && int64(end) > contentEnd {
			end = int(contentEnd)
		}
		n := end - f
		eng.renderBlockPreLimiter(n, blkL[:n], blkR[:n])
		for i := range n {
			g := fadeGain(f+i, totalFrames, fadeInFrames, fadeOutFrames)
			l, r := eng.limiter.Process(blkL[i]*g, blkR[i]*g)
			out.Samples[(f+i)*2] = float32(l)
			out.Samples[(f+i)*2+1] = float32(r)
		}
		f = end
	}
	return out, nil
}

func fadeGain(frame, totalFrames, fadeInFrames, fadeOutFrames int) float64 {
	g := 1.0
	if fadeInFrames > 1 && frame < fadeInFrames {
		u := float64(frame) / float64(fadeInFrames-1)
		g *= 0.5 * (1.0 - math.Cos(math.Pi*u))
	}
	if fadeOutFrames > 1 && frame >= totalFrames-fadeOutFrames {
		pos := frame - (totalFrames - fadeOutFrames)
		u := float64(pos) / float64(fadeOutFrames-1)
		g *= 0.5 * (1.0 + math.Cos(math.Pi*u))
	} else if fadeOutFrames == 1 && frame == totalFrames-1 {
		g = 0
	}
	return g
}
