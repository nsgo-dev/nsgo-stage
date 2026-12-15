package score

import (
	"math"
	"slices"
)

// HumanizeOptions controls subtle timing, duration, velocity, and chord-roll
// variations that make programmed piano tracks sound more expressive.
type HumanizeOptions struct {
	TimingJitter   float64 // Max random onset shift in beats (symmetric around 0).
	DurationJitter float64 // Max random duration shift in beats (symmetric around 0).
	VelocityJitter float64 // Max random velocity shift in [0, 1] scale.
	ChordRoll      float64 // Upward roll spacing in beats between simultaneous chord tones.
	Lead           float64 // Onset shift in beats every note plays early by, as a melody leads its accompaniment.
	BeatAccent     float64 // Subtle metric velocity boost on bar downbeats (e.g., 0.06).
	BeatsPerBar    float64 // Bar length in beats used with BeatAccent; <= 0 defaults to 4.
	MinStart       float64 // Lower clamp for humanized note start beats (default 0).
	MaxEnd         float64 // Optional upper clamp for note end beats when > MinStart.
}

const (
	chordGroupEpsilon = 1e-6
	minNoteDuration   = 1e-3
)

// HumanizeNotes returns a deterministically humanized copy of notes using rng.
// If rng is nil, only deterministic lead, chord roll and metric accents are applied.
func HumanizeNotes(notes []NoteEvent, rng *RNG, opts HumanizeOptions) []NoteEvent {
	if len(notes) == 0 {
		return nil
	}
	out := slices.Clone(notes)
	slices.SortStableFunc(out, compareNoteEvents)

	bpb := opts.BeatsPerBar
	if bpb <= 0 {
		bpb = 4.0
	}

	// Process notes grouped by simultaneous onset so chord rolls ascend cleanly
	// from lowest to highest MIDI pitch.
	for i := 0; i < len(out); {
		j := i + 1
		for j < len(out) && math.Abs(out[j].Start-out[i].Start) <= chordGroupEpsilon {
			j++
		}
		group := out[i:j]
		for k := range group {
			n := &group[k]
			origStart := n.Start

			var timeOffset, durOffset, velOffset float64
			if rng != nil {
				if opts.TimingJitter > 0 {
					timeOffset = rng.GaussianJitter(opts.TimingJitter*0.5, opts.TimingJitter)
				}
				if opts.DurationJitter > 0 {
					durOffset = rng.GaussianJitter(opts.DurationJitter*0.5, opts.DurationJitter)
				}
				if opts.VelocityJitter > 0 {
					velOffset = rng.GaussianJitter(opts.VelocityJitter*0.5, opts.VelocityJitter)
				}
			}

			timeOffset -= opts.Lead
			if opts.ChordRoll > 0 && len(group) > 1 {
				timeOffset += float64(k) * opts.ChordRoll
			}

			if opts.BeatAccent != 0 {
				velOffset += metricAccentOffset(origStart, bpb, opts.BeatAccent)
			}

			n.Start = origStart + timeOffset
			if n.Start < opts.MinStart {
				n.Start = opts.MinStart
			}

			n.Duration = n.Duration + durOffset
			if n.Duration < minNoteDuration {
				n.Duration = minNoteDuration
			}

			if opts.MaxEnd > opts.MinStart {
				if n.Start > opts.MaxEnd-minNoteDuration {
					n.Start = opts.MaxEnd - minNoteDuration
				}
				if n.Start+n.Duration > opts.MaxEnd {
					n.Duration = max(minNoteDuration, opts.MaxEnd-n.Start)
				}
			}

			if n.Velocity > 0 {
				n.Velocity = clampFloat(n.Velocity+velOffset, 0.01, 1.0)
			}
		}
		i = j
	}

	slices.SortStableFunc(out, compareNoteEvents)
	return out
}

// HumanizeTrack humanizes track.Notes in place using rng and sorts track events.
func HumanizeTrack(track *Track, rng *RNG, opts HumanizeOptions) {
	if track == nil || len(track.Notes) == 0 {
		return
	}
	track.Notes = HumanizeNotes(track.Notes, rng, opts)
	track.SortEvents()
}

func metricAccentOffset(beat, beatsPerBar, accent float64) float64 {
	if beatsPerBar <= 0 {
		return 0
	}
	pos := math.Mod(beat, beatsPerBar)
	if pos < 0 {
		pos += beatsPerBar
	}
	// Downbeat gets full accent, half-bar (in even meters >= 4) gets half accent,
	// and off-beat subdivisions soften slightly.
	if pos < 1e-4 || math.Abs(pos-beatsPerBar) < 1e-4 {
		return accent
	}
	if beatsPerBar >= 4 && math.Abs(pos-beatsPerBar/2.0) < 1e-4 {
		return accent * 0.45
	}
	frac := pos - math.Floor(pos)
	if frac > 1e-4 && frac < 1-1e-4 {
		return -accent * 0.35
	}
	return 0
}
