package score

import (
	"math"
	"testing"
)

func TestTimelineConstantTempoAndSamples(t *testing.T) {
	tl, err := NewTimeline(120, DefaultTimeSignature(), nil, LoopRange{Enabled: true, StartBeat: 0, EndBeat: 16})
	if err != nil {
		t.Fatalf("NewTimeline: %v", err)
	}

	const sr = 44100
	if got := tl.BeatToSeconds(4); math.Abs(got-2.0) > 1e-12 {
		t.Fatalf("BeatToSeconds(4) = %v, want 2.0", got)
	}
	if got := tl.SecondsToBeat(2.0); math.Abs(got-4.0) > 1e-12 {
		t.Fatalf("SecondsToBeat(2.0) = %v, want 4.0", got)
	}
	if got := tl.BeatToSample(4, sr); got != 88200 {
		t.Fatalf("BeatToSample(4, 44100) = %d, want 88200", got)
	}
	if got := tl.SampleToBeat(88200, sr); math.Abs(got-4.0) > 1e-9 {
		t.Fatalf("SampleToBeat(88200, 44100) = %v, want 4.0", got)
	}

	// Bar conversion checks.
	if got := tl.BarToBeat(3); got != 12.0 {
		t.Fatalf("BarToBeat(3) = %v, want 12.0", got)
	}
	bar, inBar := tl.BeatToBar(13.5)
	if bar != 3 || math.Abs(inBar-1.5) > 1e-12 {
		t.Fatalf("BeatToBar(13.5) = (%d, %v), want (3, 1.5)", bar, inBar)
	}

	// Adjacent duration spans must tile without cumulative rounding drift.
	tlOdd, err := NewTimeline(113, DefaultTimeSignature(), nil, LoopRange{})
	if err != nil {
		t.Fatalf("NewTimeline odd BPM: %v", err)
	}
	var sumSamples int64
	for i := range 32 {
		sumSamples += tlOdd.DurationSamples(float64(i)*0.5, float64(i+1)*0.5, sr)
	}
	whole := tlOdd.DurationSamples(0, 16, sr)
	if sumSamples != whole {
		t.Fatalf("tiled samples = %d, whole = %d", sumSamples, whole)
	}
}

func TestTimelineTempoChangesAndRoundTrip(t *testing.T) {
	changes := []TempoEvent{
		{Beat: 4, BPM: 60},  // 1s per beat from beat 4..8
		{Beat: 8, BPM: 240}, // 0.25s per beat from beat 8..
	}
	tl, err := NewTimeline(120, DefaultTimeSignature(), changes, LoopRange{})
	if err != nil {
		t.Fatalf("NewTimeline: %v", err)
	}

	// Beat 0..4 @ 120 BPM = 2.0s
	// Beat 4..8 @  60 BPM = 4.0s (cum 6.0s)
	// Beat 8..12 @ 240 BPM = 1.0s (cum 7.0s)
	cases := []struct {
		beat float64
		sec  float64
		bpm  float64
	}{
		{0, 0.0, 120},
		{2, 1.0, 120},
		{4, 2.0, 60},
		{6, 4.0, 60},
		{8, 6.0, 240},
		{12, 7.0, 240},
	}
	for _, tc := range cases {
		if got := tl.BeatToSeconds(tc.beat); math.Abs(got-tc.sec) > 1e-12 {
			t.Errorf("BeatToSeconds(%v) = %v, want %v", tc.beat, got, tc.sec)
		}
		if got := tl.SecondsToBeat(tc.sec); math.Abs(got-tc.beat) > 1e-12 {
			t.Errorf("SecondsToBeat(%v) = %v, want %v", tc.sec, got, tc.beat)
		}
		if got := tl.BPMAt(tc.beat); got != tc.bpm {
			t.Errorf("BPMAt(%v) = %v, want %v", tc.beat, got, tc.bpm)
		}
	}
}

func TestTimelineLoopBoundsAndWrapping(t *testing.T) {
	const sr = 48000
	loop := LoopRange{Enabled: true, StartBeat: 4, EndBeat: 20}
	tl, err := NewTimeline(120, DefaultTimeSignature(), nil, loop)
	if err != nil {
		t.Fatalf("NewTimeline: %v", err)
	}

	startSec, endSec, ok := tl.LoopBoundsSeconds()
	if !ok || startSec != 2.0 || endSec != 10.0 {
		t.Fatalf("LoopBoundsSeconds = (%v, %v, %v), want (2, 10, true)", startSec, endSec, ok)
	}
	if got := tl.LoopDurationSeconds(); got != 8.0 {
		t.Fatalf("LoopDurationSeconds = %v, want 8.0", got)
	}

	startSmp, endSmp, ok := tl.LoopBoundsSamples(sr)
	if !ok || startSmp != 96000 || endSmp != 480000 {
		t.Fatalf("LoopBoundsSamples = (%d, %d, %v), want (96000, 480000, true)", startSmp, endSmp, ok)
	}
	if got := tl.LoopDurationSamples(sr); got != 384000 {
		t.Fatalf("LoopDurationSamples = %d, want 384000", got)
	}

	// Beats before loop start stay unchanged; beats at/past loop end wrap cleanly.
	if got := tl.WrapBeat(2.5); got != 2.5 {
		t.Fatalf("WrapBeat(2.5) = %v, want 2.5", got)
	}
	if got := tl.WrapBeat(20.0); got != 4.0 {
		t.Fatalf("WrapBeat(20.0) = %v, want 4.0", got)
	}
	if got := tl.WrapBeat(23.5); math.Abs(got-7.5) > 1e-12 {
		t.Fatalf("WrapBeat(23.5) = %v, want 7.5", got)
	}
	if got := tl.WrapSample(480000, sr); got != 96000 {
		t.Fatalf("WrapSample(480000) = %d, want 96000", got)
	}
	if got := tl.WrapSample(480123, sr); got != 96123 {
		t.Fatalf("WrapSample(480123) = %d, want 96123", got)
	}

	// Render duration precedence: loop vs target duration vs content end.
	s := NewScore("Loop Track", 120, 1)
	s.SetLoop(0, 16)
	tr := s.AddTrack("piano", "piano", 0)
	tr.AddNote(0, 18, 60, 0.7)
	stl, err := s.Timeline()
	if err != nil {
		t.Fatalf("Score.Timeline: %v", err)
	}
	if got := stl.RenderDurationSeconds(s); got != 8.0 {
		t.Fatalf("loop RenderDurationSeconds = %v, want 8.0", got)
	}
	if got := stl.RenderDurationSamples(s, sr); got != 384000 {
		t.Fatalf("loop RenderDurationSamples = %d, want 384000", got)
	}

	s.TargetDuration = 30.0
	if got := stl.RenderDurationSeconds(s); got != 30.0 {
		t.Fatalf("video RenderDurationSeconds = %v, want 30.0", got)
	}
	if got := stl.RenderDurationSamples(s, sr); got != 30*sr {
		t.Fatalf("video RenderDurationSamples = %d, want %d", got, 30*sr)
	}

	s.TargetDuration = 0
	s.Loop.Enabled = false
	if got := stl.RenderDurationSeconds(s); got != 9.0 {
		t.Fatalf("content RenderDurationSeconds = %v, want 9.0", got)
	}
}
