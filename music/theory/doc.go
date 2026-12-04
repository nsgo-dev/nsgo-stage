// Package theory names the notes, scales, chords and progressions a
// composition plays, and voices chords so they move smoothly.
//
// Pitches are MIDI note numbers: 60 is middle C (C4).
package theory

const (
	// MinMIDI is the lowest MIDI note, C-1.
	MinMIDI = 0
	// MaxMIDI is the highest MIDI note, G9.
	MaxMIDI = 127
)

func clampInt(v, low, high int) int { return min(max(v, low), high) }
