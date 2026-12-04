package score

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
)

type tempoSegment struct {
	startBeat float64
	startSec  float64
	bpm       float64
}

// Timeline converts between musical beats, bars, wall-clock seconds, and audio
// sample offsets while accounting for tempo changes and loop boundaries.
type Timeline struct {
	timeSignature TimeSignature
	loop          LoopRange
	segments      []tempoSegment
}

// NewTimeline builds a Timeline from base tempo, meter, optional tempo changes,
// and loop metadata.
func NewTimeline(baseBPM float64, ts TimeSignature, changes []TempoEvent, loop LoopRange) (*Timeline, error) {
	if baseBPM <= 0 || math.IsNaN(baseBPM) || math.IsInf(baseBPM, 0) {
		return nil, fmt.Errorf("invalid base BPM: %v", baseBPM)
	}
	if !ts.Valid() {
		ts = DefaultTimeSignature()
	}
	if loop.Enabled && !loop.Valid() {
		return nil, fmt.Errorf("invalid loop range: [%v, %v)", loop.StartBeat, loop.EndBeat)
	}

	sorted := slices.Clone(changes)
	for i, tc := range sorted {
		if tc.Beat < 0 || math.IsNaN(tc.Beat) || math.IsInf(tc.Beat, 0) {
			return nil, fmt.Errorf("tempo change %d has invalid beat: %v", i, tc.Beat)
		}
		if tc.BPM <= 0 || math.IsNaN(tc.BPM) || math.IsInf(tc.BPM, 0) {
			return nil, fmt.Errorf("tempo change %d has invalid BPM: %v", i, tc.BPM)
		}
	}
	slices.SortStableFunc(sorted, func(a, b TempoEvent) int {
		return cmp.Compare(a.Beat, b.Beat)
	})

	segments := []tempoSegment{{startBeat: 0, startSec: 0, bpm: baseBPM}}
	for _, tc := range sorted {
		last := &segments[len(segments)-1]
		if tc.Beat == last.startBeat {
			// Later tempo change at the same beat overrides the earlier one.
			last.bpm = tc.BPM
			continue
		}
		elapsed := (tc.Beat - last.startBeat) * (60.0 / last.bpm)
		segments = append(segments, tempoSegment{
			startBeat: tc.Beat,
			startSec:  last.startSec + elapsed,
			bpm:       tc.BPM,
		})
	}

	return &Timeline{
		timeSignature: ts,
		loop:          loop,
		segments:      segments,
	}, nil
}

// TimeSignature returns the meter associated with the timeline.
func (t *Timeline) TimeSignature() TimeSignature {
	return t.timeSignature
}

// BeatsPerBar returns the number of quarter-note beats per bar.
func (t *Timeline) BeatsPerBar() float64 {
	return t.timeSignature.BeatsPerBar()
}

// Loop returns the configured loop metadata.
func (t *Timeline) Loop() LoopRange {
	return t.loop
}

// BPMAt returns the active tempo in BPM at the given beat position.
func (t *Timeline) BPMAt(beat float64) float64 {
	if beat <= 0 || len(t.segments) == 1 {
		return t.segments[0].bpm
	}
	idx := sort.Search(len(t.segments), func(i int) bool {
		return t.segments[i].startBeat > beat
	}) - 1
	if idx < 0 {
		idx = 0
	}
	return t.segments[idx].bpm
}

// BarToBeat converts a 0-indexed bar number into its starting beat.
func (t *Timeline) BarToBeat(bar int) float64 {
	return float64(bar) * t.BeatsPerBar()
}

// BeatToBar converts a beat position into a 0-indexed bar number and beat offset
// within that bar.
func (t *Timeline) BeatToBar(beat float64) (bar int, beatInBar float64) {
	bpb := t.BeatsPerBar()
	barF := math.Floor(beat / bpb)
	bar = int(barF)
	beatInBar = beat - barF*bpb
	return bar, beatInBar
}

// BeatToSeconds converts a beat position to seconds using the piecewise tempo map.
func (t *Timeline) BeatToSeconds(beat float64) float64 {
	if beat <= 0 {
		return beat * (60.0 / t.segments[0].bpm)
	}
	idx := sort.Search(len(t.segments), func(i int) bool {
		return t.segments[i].startBeat > beat
	}) - 1
	if idx < 0 {
		idx = 0
	}
	seg := t.segments[idx]
	return seg.startSec + (beat-seg.startBeat)*(60.0/seg.bpm)
}

// SecondsToBeat converts a timestamp in seconds back to a beat position.
func (t *Timeline) SecondsToBeat(seconds float64) float64 {
	if seconds <= 0 {
		return seconds * (t.segments[0].bpm / 60.0)
	}
	idx := sort.Search(len(t.segments), func(i int) bool {
		return t.segments[i].startSec > seconds
	}) - 1
	if idx < 0 {
		idx = 0
	}
	seg := t.segments[idx]
	return seg.startBeat + (seconds-seg.startSec)*(seg.bpm/60.0)
}

// BeatToSample converts a beat position to the nearest sample index at sampleRate.
func (t *Timeline) BeatToSample(beat float64, sampleRate int) int64 {
	if sampleRate <= 0 {
		return 0
	}
	return int64(math.Round(t.BeatToSeconds(beat) * float64(sampleRate)))
}

// SampleToBeat converts a sample index at sampleRate into a beat position.
func (t *Timeline) SampleToBeat(sample int64, sampleRate int) float64 {
	if sampleRate <= 0 {
		return 0
	}
	return t.SecondsToBeat(float64(sample) / float64(sampleRate))
}

// DurationSeconds returns the exact elapsed seconds between startBeat and endBeat.
func (t *Timeline) DurationSeconds(startBeat, endBeat float64) float64 {
	return t.BeatToSeconds(endBeat) - t.BeatToSeconds(startBeat)
}

// DurationSamples returns the exact sample count between startBeat and endBeat.
// Computing it as the difference of absolute sample positions ensures adjacent
// regions tile without rounding drift.
func (t *Timeline) DurationSamples(startBeat, endBeat float64, sampleRate int) int64 {
	if sampleRate <= 0 {
		return 0
	}
	return t.BeatToSample(endBeat, sampleRate) - t.BeatToSample(startBeat, sampleRate)
}

// LoopBoundsSeconds returns the loop start and end positions in seconds when
// looping is enabled and valid.
func (t *Timeline) LoopBoundsSeconds() (startSec, endSec float64, ok bool) {
	if !t.loop.Valid() {
		return 0, 0, false
	}
	return t.BeatToSeconds(t.loop.StartBeat), t.BeatToSeconds(t.loop.EndBeat), true
}

// LoopBoundsSamples returns the loop start and end sample offsets when looping
// is enabled and valid.
func (t *Timeline) LoopBoundsSamples(sampleRate int) (startSample, endSample int64, ok bool) {
	if !t.loop.Valid() || sampleRate <= 0 {
		return 0, 0, false
	}
	return t.BeatToSample(t.loop.StartBeat, sampleRate), t.BeatToSample(t.loop.EndBeat, sampleRate), true
}

// LoopDurationSeconds returns the duration of one loop iteration in seconds, or 0
// when looping is disabled.
func (t *Timeline) LoopDurationSeconds() float64 {
	start, end, ok := t.LoopBoundsSeconds()
	if !ok {
		return 0
	}
	return end - start
}

// LoopDurationSamples returns the exact sample length of one loop iteration, or 0
// when looping is disabled.
func (t *Timeline) LoopDurationSamples(sampleRate int) int64 {
	start, end, ok := t.LoopBoundsSamples(sampleRate)
	if !ok {
		return 0
	}
	return end - start
}

// WrapBeat wraps beat into [loop.StartBeat, loop.EndBeat) when looping is enabled
// and beat is at or past loop.StartBeat.
func (t *Timeline) WrapBeat(beat float64) float64 {
	if !t.loop.Valid() || beat < t.loop.StartBeat {
		return beat
	}
	length := t.loop.EndBeat - t.loop.StartBeat
	rel := math.Mod(beat-t.loop.StartBeat, length)
	if rel < 0 {
		rel += length
	}
	if rel >= length {
		rel = 0
	}
	return t.loop.StartBeat + rel
}

// WrapSample wraps sample into [loopStart, loopEnd) when looping is enabled and
// sample is at or past loopStart.
func (t *Timeline) WrapSample(sample int64, sampleRate int) int64 {
	start, end, ok := t.LoopBoundsSamples(sampleRate)
	if !ok || sample < start || end <= start {
		return sample
	}
	length := end - start
	rel := (sample - start) % length
	if rel < 0 {
		rel += length
	}
	return start + rel
}

// RenderDurationSeconds returns the primary render length in seconds for score:
// loop end/length when seamless looping is active (from 0 to Loop.EndBeat when
// Loop.StartBeat == 0, or the loop duration otherwise when TargetDuration == 0),
// TargetDuration when specified for timed video mode, or the natural musical
// content end beat.
func (t *Timeline) RenderDurationSeconds(s *Score) float64 {
	if s == nil {
		return 0
	}
	if s.Loop.Valid() && s.TargetDuration <= 0 {
		return t.BeatToSeconds(s.Loop.EndBeat)
	}
	if s.TargetDuration > 0 {
		return s.TargetDuration
	}
	return t.BeatToSeconds(s.ContentEndBeat())
}

// RenderDurationSamples returns the primary render length in samples for score.
func (t *Timeline) RenderDurationSamples(s *Score, sampleRate int) int64 {
	if s == nil || sampleRate <= 0 {
		return 0
	}
	if s.Loop.Valid() && s.TargetDuration <= 0 {
		return t.BeatToSample(s.Loop.EndBeat, sampleRate)
	}
	if s.TargetDuration > 0 {
		return int64(math.Round(s.TargetDuration * float64(sampleRate)))
	}
	return t.BeatToSample(s.ContentEndBeat(), sampleRate)
}
