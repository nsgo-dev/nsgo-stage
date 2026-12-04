package engine

import (
	"go/parser"
	"go/token"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/audio/internal/score"
)

func buildDemoPianoAndPadScore(loop bool) *score.Score {
	sc := score.NewScore("Demo BGM", 100, 12345)
	piano := sc.AddTrack("piano", "piano", 0)
	piano.Volume = 0.85
	piano.ReverbSend = 0.35

	pad := sc.AddTrack("pad", "pad", 88)
	pad.Volume = 0.55
	pad.ReverbSend = 0.50

	chords := [][]int{
		{48, 55, 60, 64}, // C
		{45, 52, 57, 60}, // Am
		{41, 48, 53, 57}, // F
		{43, 50, 55, 59}, // G
	}
	for bar, ch := range chords {
		start := float64(bar * 4)
		piano.AddPedal(start, start+3.85)
		pad.AddChord(start, 3.8, ch[:3], 0.65)
		for i, note := range ch {
			piano.AddNote(start+float64(i)*0.5, 1.5, note, 0.72)
		}
		piano.AddNote(start+2.5, 1.5, ch[len(ch)-1]+12, 0.78)
	}
	if loop {
		sc.SetLoopBars(0, 4)
	}
	return sc
}

func TestBuiltInInstrumentsMusicalOutput(t *testing.T) {
	voices := []struct {
		instrument string
		program    int
	}{
		{"piano", 0},
		{"electric_piano", 4},
		{"pad", 88},
		{"bass", 32},
		{"bell", 10},
	}

	var pianoEarly, padEarly float64
	for _, tc := range voices {
		t.Run(tc.instrument, func(t *testing.T) {
			sc := score.NewScore(tc.instrument, 120, 7)
			tr := sc.AddTrack("main", tc.instrument, tc.program)
			tr.AddChord(0, 2.0, []int{48, 55, 60, 64}, 0.8)

			buf, err := Render(sc, RenderOptions{SampleRate: 44100})
			if err != nil {
				t.Fatalf("Render %s failed: %v", tc.instrument, err)
			}
			if buf.Frames() == 0 {
				t.Fatalf("Render %s produced empty buffer", tc.instrument)
			}
			peak := buf.Peak()
			if peak < 0.02 || peak > 1.0 {
				t.Fatalf("Render %s peak = %f, expected in [0.02, 1.0]", tc.instrument, peak)
			}
			for i, s := range buf.Samples {
				if math.IsNaN(float64(s)) || math.IsInf(float64(s), 0) {
					t.Fatalf("Render %s produced non-finite sample at %d", tc.instrument, i)
				}
			}

			earlyL, _ := channelRMS(buf, 0, 2205) // first 50 ms
			if tc.instrument == "piano" {
				pianoEarly = earlyL
			}
			if tc.instrument == "pad" {
				padEarly = earlyL
			}
		})
	}

	if padEarly >= pianoEarly {
		t.Fatalf("expected ambient pad to swell slower than piano (padEarly=%f, pianoEarly=%f)", padEarly, pianoEarly)
	}
}

func TestSustainPedalHoldAndRelease(t *testing.T) {
	renderPedalCase := func(usePedal bool) *PCMBuffer {
		sc := score.NewScore("pedal-test", 120, 1)
		tr := sc.AddTrack("piano", "piano", 0)
		tr.ReverbSend = 0
		if usePedal {
			tr.AddPedal(0, 3.0) // hold until 1.5 s
		}
		// Short 0.25 s note at t=0.
		tr.AddNote(0, 0.5, 60, 0.85)
		buf, err := Render(sc, RenderOptions{
			SampleRate:     44100,
			TailSeconds:    1.0,
			DisableEffects: true,
			Effects:        EffectsConfig{LimiterCeiling: -1},
		})
		if err != nil {
			t.Fatalf("Render pedal case failed: %v", err)
		}
		return buf
	}

	noPedal := renderPedalCase(false)
	withPedal := renderPedalCase(true)

	// Measure energy at 0.9s..1.2s (well after note-off at 0.25s, while pedal is still down until 1.5s).
	rmsNoPedal, _ := channelRMS(noPedal, int(0.9*44100), int(1.2*44100))
	rmsWithPedal, _ := channelRMS(withPedal, int(0.9*44100), int(1.2*44100))

	if rmsWithPedal < rmsNoPedal*5.0 || rmsWithPedal < 0.01 {
		t.Fatalf("sustain pedal did not hold note: withPedal RMS=%f, noPedal RMS=%f", rmsWithPedal, rmsNoPedal)
	}

	// After pedal release at 1.5s, note should decay cleanly by 2.3s.
	rmsAfterRelease, _ := channelRMS(withPedal, int(2.2*44100), withPedal.Frames())
	if rmsAfterRelease >= rmsWithPedal*0.2 {
		t.Fatalf("note did not release cleanly after pedal up: afterRelease=%f, held=%f", rmsAfterRelease, rmsWithPedal)
	}
}

func TestTrackStereoPanningAndEffects(t *testing.T) {
	// 1. Track stereo panning (with effects disabled to isolate dry pan).
	scPan := score.NewScore("pan-test", 120, 1)
	tr := scPan.AddTrack("ep", "electric_piano", 4)
	tr.Pan = -1.0
	tr.ReverbSend = 0
	tr.AddNote(0, 1.0, 60, 0.8)

	bufLeft, err := Render(scPan, RenderOptions{
		SampleRate:     44100,
		DisableEffects: true,
		Effects:        EffectsConfig{LimiterCeiling: -1},
	})
	if err != nil {
		t.Fatalf("Render left pan failed: %v", err)
	}
	lRMS, rRMS := channelRMS(bufLeft, 1000, 15000)
	if lRMS < 0.01 || rRMS > 1e-6 {
		t.Fatalf("hard left pan expected L>0 R=0, got L=%f R=%f", lRMS, rRMS)
	}

	tr.Pan = 1.0
	bufRight, err := Render(scPan, RenderOptions{
		SampleRate:     44100,
		DisableEffects: true,
		Effects:        EffectsConfig{LimiterCeiling: -1},
	})
	if err != nil {
		t.Fatalf("Render right pan failed: %v", err)
	}
	lRMS2, rRMS2 := channelRMS(bufRight, 1000, 15000)
	if rRMS2 < 0.01 || lRMS2 > 1e-6 {
		t.Fatalf("hard right pan expected R>0 L=0, got L=%f R=%f", lRMS2, rRMS2)
	}

	// 2. Reverb adds audible stereo tail after short dry note ends.
	scRev := score.NewScore("reverb-test", 120, 1)
	trRev := scRev.AddTrack("bell", "bell", 10)
	trRev.ReverbSend = 0.8
	trRev.AddNote(0, 0.2, 72, 0.9)

	dryBuf, err := Render(scRev, RenderOptions{
		SampleRate:     44100,
		TailSeconds:    2.0,
		DisableEffects: true,
	})
	if err != nil {
		t.Fatalf("Render dry failed: %v", err)
	}
	wetBuf, err := Render(scRev, RenderOptions{
		SampleRate:  44100,
		TailSeconds: 2.0,
	})
	if err != nil {
		t.Fatalf("Render wet failed: %v", err)
	}
	dryTailL, _ := channelRMS(dryBuf, int(1.0*44100), int(1.8*44100))
	wetTailL, wetTailR := channelRMS(wetBuf, int(1.0*44100), int(1.8*44100))
	if wetTailL <= dryTailL*1.3 || wetTailR <= dryTailL*1.3 {
		t.Fatalf("expected reverb tail to exceed dry tail: dry=%f wet=(%f, %f)", dryTailL, wetTailL, wetTailR)
	}

	// 3. Warmth low-pass filter attenuates high frequencies while preserving low frequencies.
	wf := NewWarmthFilter(44100, 1000.0)
	var lowPow, highPow float64
	for i := 0; i < 4410; i++ {
		s := math.Sin(2.0 * math.Pi * 200.0 * float64(i) / 44100.0)
		l, _ := wf.Process(s, s)
		if i > 1000 {
			lowPow += l * l
		}
	}
	wf2 := NewWarmthFilter(44100, 1000.0)
	for i := 0; i < 4410; i++ {
		s := math.Sin(2.0 * math.Pi * 8000.0 * float64(i) / 44100.0)
		l, _ := wf2.Process(s, s)
		if i > 1000 {
			highPow += l * l
		}
	}
	if highPow >= lowPow*0.05 {
		t.Fatalf("warmth LPF did not attenuate 8 kHz relative to 200 Hz: highPow=%f lowPow=%f", highPow, lowPow)
	}

	// 4. Soft limiter prevents digital clipping under heavy polyphonic overload.
	scHot := score.NewScore("overload", 120, 1)
	scHot.MasterVolume = 4.5
	trHot := scHot.AddTrack("piano", "piano", 0)
	trHot.Volume = 2.0
	trHot.AddChord(0, 2.0, []int{36, 43, 48, 52, 55, 60, 64, 67, 72, 76, 79, 84}, 1.0)

	hotBuf, err := Render(scHot, RenderOptions{
		SampleRate:   44100,
		MaxPolyphony: 16,
	})
	if err != nil {
		t.Fatalf("Render hot chord failed: %v", err)
	}
	if peak := hotBuf.Peak(); peak > 0.985 || peak < 0.85 {
		t.Fatalf("soft limiter peak = %f, want tightly limited in [0.85, 0.985]", peak)
	}
}

func TestSeamlessLoopExactLengthTailWrapAndContinuity(t *testing.T) {
	const sr = 44100

	for _, startBar := range []int{0, 1} {
		name := "start_bar_0"
		if startBar == 1 {
			name = "start_bar_1"
		}
		t.Run(name, func(t *testing.T) {
			sc := score.NewScore("loop-bgm", 120, 99)
			tr := sc.AddTrack("piano", "piano", 0)
			tr.ReverbSend = 0.6
			// Intro note when startBar == 1 (should not leak into loop boundary click).
			if startBar == 1 {
				tr.AddNote(0, 2.0, 48, 0.8)
			}
			// Loop region spans 2 bars (8 beats = 4.0 seconds at 120 BPM).
			baseBeat := float64(startBar * 4)
			tr.AddChord(baseBeat+0.25, 2.0, []int{60, 64, 67}, 0.75)
			// Strong chord near the very end of the loop whose sustain + reverb tail
			// must wrap cleanly onto the start of the loop.
			tr.AddPedal(baseBeat+6.0, baseBeat+8.0)
			tr.AddChord(baseBeat+6.5, 1.5, []int{55, 59, 62, 67}, 0.85)
			sc.SetLoopBars(startBar, startBar+2)

			buf, err := Render(sc, RenderOptions{
				SampleRate:  sr,
				Mode:        ModeSeamlessLoop,
				TailSeconds: 3.0,
			})
			if err != nil {
				t.Fatalf("Render seamless loop failed: %v", err)
			}

			tl, err := sc.Timeline()
			if err != nil {
				t.Fatalf("Timeline failed: %v", err)
			}
			wantFrames := int(tl.LoopDurationSamples(sr))
			if buf.Frames() != wantFrames {
				t.Fatalf("loop frames = %d, want exact %d", buf.Frames(), wantFrames)
			}

			// Tail from the bar-2 ending chord must be wrapped into the start of the loop
			// BEFORE the first note at baseBeat+0.25 (first 0.125s = 5512 frames).
			leadL, leadR := channelRMS(buf, 0, 4000)
			if leadL < 0.005 || leadR < 0.005 {
				t.Fatalf("expected wrapped tail energy at loop start, got L=%f R=%f", leadL, leadR)
			}

			// Verify zero boundary click: jump from last frame to frame 0 must match
			// normal local sample-to-sample derivative scale.
			last := buf.Frames() - 1
			jumpL := math.Abs(float64(buf.Samples[0] - buf.Samples[last*2]))
			jumpR := math.Abs(float64(buf.Samples[1] - buf.Samples[last*2+1]))

			var maxAdj float64
			for f := last - 64; f < last; f++ {
				dl := math.Abs(float64(buf.Samples[(f+1)*2] - buf.Samples[f*2]))
				dr := math.Abs(float64(buf.Samples[(f+1)*2+1] - buf.Samples[f*2+1]))
				if dl > maxAdj {
					maxAdj = dl
				}
				if dr > maxAdj {
					maxAdj = dr
				}
			}
			// Allow a small margin above local slope, well below any audible click step.
			limit := math.Max(maxAdj*3.0, 0.015)
			if jumpL > limit || jumpR > limit {
				t.Fatalf("boundary discontinuity too large: jumpL=%f jumpR=%f (local maxAdj=%f, limit=%f)", jumpL, jumpR, maxAdj, limit)
			}
		})
	}
}

func TestSeamlessLoopTailLongerThanLoop(t *testing.T) {
	sc := score.NewScore("short-loop", 120, 5)
	tr := sc.AddTrack("pad", "pad", 88)
	tr.ReverbSend = 0.7
	tr.AddChord(0, 2.0, []int{60, 64, 67}, 0.7)
	sc.SetLoop(0, 2.0) // 1.0 second loop

	buf, err := Render(sc, RenderOptions{
		SampleRate:  22050,
		Mode:        ModeSeamlessLoop,
		TailSeconds: 3.5, // tail is 3.5x longer than the loop itself
	})
	if err != nil {
		t.Fatalf("Render short loop with long tail failed: %v", err)
	}
	if buf.Frames() != 22050 {
		t.Fatalf("frames = %d, want 22050", buf.Frames())
	}
	if buf.Peak() > 0.99 {
		t.Fatalf("expected limiter to keep multi-wrapped loop below 0.99, got %f", buf.Peak())
	}
}

func TestTimedVideoModeDurationAndFades(t *testing.T) {
	const sr = 22050
	sc := buildDemoPianoAndPadScore(true) // 4-bar loop (9.6 s at 100 BPM)
	sc.TargetDuration = 12.0              // longer than 1 loop iteration so tiling exercises too
	sc.FadeIn = 0.5
	sc.FadeOut = 1.5

	buf, err := Render(sc, RenderOptions{
		SampleRate: sr,
		Mode:       ModeAuto,
	})
	if err != nil {
		t.Fatalf("Render timed video failed: %v", err)
	}

	wantFrames := int(math.Round(12.0 * float64(sr)))
	if buf.Frames() != wantFrames {
		t.Fatalf("timed video frames = %d, want %d", buf.Frames(), wantFrames)
	}

	// Frame 0 must start at 0 due to fade-in.
	if math.Abs(float64(buf.Samples[0])) > 1e-6 || math.Abs(float64(buf.Samples[1])) > 1e-6 {
		t.Fatalf("expected fade-in to start at 0, got (%f, %f)", buf.Samples[0], buf.Samples[1])
	}

	// Final frame must reach exact 0 due to fade-out.
	last := (buf.Frames() - 1) * 2
	if math.Abs(float64(buf.Samples[last])) > 1e-6 || math.Abs(float64(buf.Samples[last+1])) > 1e-6 {
		t.Fatalf("expected fade-out to end at 0, got (%f, %f)", buf.Samples[last], buf.Samples[last+1])
	}

	// Tiled second pass (~10.0s..10.5s, before fade-out completes) should still have musical energy,
	// and fade-out tail (last 0.15s) should be much quieter than body.
	bodyL, _ := channelRMS(buf, 5*sr, 7*sr)
	tiledL, _ := channelRMS(buf, 10*sr, 10*sr+sr/2)
	endL, _ := channelRMS(buf, buf.Frames()-sr*15/100, buf.Frames())
	if bodyL < 0.02 {
		t.Fatalf("expected strong mid-track body energy, got %f", bodyL)
	}
	if tiledL < 0.01 {
		t.Fatalf("expected loop tiling to sustain musical audio past first loop, got %f", tiledL)
	}
	if endL >= bodyL*0.15 {
		t.Fatalf("expected fade-out end to be quiet: end=%f body=%f", endL, bodyL)
	}
}

func TestBitForBitDeterminism(t *testing.T) {
	sf, err := ParseSoundFontBytes(buildMultiZoneTestSF2())
	if err != nil {
		t.Fatalf("parse sf2: %v", err)
	}

	cases := []struct {
		name string
		opts RenderOptions
		sc   func() *score.Score
	}{
		{
			name: "fallback_seamless_loop",
			opts: RenderOptions{SampleRate: 22050, Mode: ModeSeamlessLoop, TailSeconds: 1.5},
			sc:   func() *score.Score { return buildDemoPianoAndPadScore(true) },
		},
		{
			name: "sf2_and_fallback_timed_video",
			opts: RenderOptions{SampleRate: 22050, Mode: ModeTimedVideo, SoundFont: sf, TargetDuration: 3.0, FadeIn: 0.2, FadeOut: 0.5},
			sc:   func() *score.Score { return buildDemoPianoAndPadScore(false) },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.sc()
			buf1, err := Render(s, tc.opts)
			if err != nil {
				t.Fatalf("first Render failed: %v", err)
			}
			buf2, err := Render(s, tc.opts)
			if err != nil {
				t.Fatalf("second Render failed: %v", err)
			}
			if !slices.Equal(buf1.Samples, buf2.Samples) {
				t.Fatalf("two identical renders differed in PCM samples")
			}

			wav1, err := EncodeWAV(buf1, 16)
			if err != nil {
				t.Fatalf("EncodeWAV 1 failed: %v", err)
			}
			wav2, err := EncodeWAV(buf2, 16)
			if err != nil {
				t.Fatalf("EncodeWAV 2 failed: %v", err)
			}
			if !slices.Equal(wav1, wav2) {
				t.Fatalf("two identical WAV encodings differed")
			}
		})
	}
}

func TestRenderValidationErrors(t *testing.T) {
	if _, err := Render(nil, DefaultRenderOptions()); err == nil {
		t.Fatalf("expected error for nil score")
	}

	sc := score.NewScore("no-loop", 120, 1)
	if _, err := Render(sc, RenderOptions{Mode: ModeSeamlessLoop}); err == nil {
		t.Fatalf("expected error for seamless loop mode without enabled loop")
	}
	if _, err := Render(sc, RenderOptions{Mode: ModeTimedVideo}); err == nil {
		t.Fatalf("expected error for timed video mode without TargetDuration")
	}
}

func TestPackageHasNoUIOrCgoImports(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if p == "C" || p == "github.com/nsgo-dev/nsgo" || strings.HasPrefix(p, "github.com/nsgo-dev/nsgo/") {
				t.Fatalf("engine file %s must not import %q", name, p)
			}
		}
	}
}
