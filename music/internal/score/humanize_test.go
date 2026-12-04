package score

import (
	"math"
	"testing"
)

func TestHumanizeChordRollAccentsAndClamping(t *testing.T) {
	chord := []NoteEvent{
		{Start: 0.0, Duration: 2.0, MIDI: 60, Velocity: 0.7},
		{Start: 0.0, Duration: 2.0, MIDI: 64, Velocity: 0.7},
		{Start: 0.0, Duration: 2.0, MIDI: 67, Velocity: 0.7},
		{Start: 0.5, Duration: 0.5, MIDI: 72, Velocity: 0.7},
		{Start: 3.9, Duration: 0.5, MIDI: 74, Velocity: 0.7},
	}

	// Deterministic chord roll & metric accent without RNG jitter.
	rolled := HumanizeNotes(chord, nil, HumanizeOptions{
		ChordRoll:   0.02,
		BeatAccent:  0.08,
		BeatsPerBar: 4.0,
		MinStart:    0.0,
		MaxEnd:      4.0,
	})
	if len(rolled) != len(chord) {
		t.Fatalf("len(rolled) = %d, want %d", len(rolled), len(chord))
	}
	// Ascending chord roll on beat 0: 60 @ 0.00, 64 @ 0.02, 67 @ 0.04.
	if math.Abs(rolled[0].Start-0.00) > 1e-9 ||
		math.Abs(rolled[1].Start-0.02) > 1e-9 ||
		math.Abs(rolled[2].Start-0.04) > 1e-9 {
		t.Fatalf("unexpected chord roll starts: %v, %v, %v", rolled[0].Start, rolled[1].Start, rolled[2].Start)
	}
	// Beat 0 downbeat boosted above offbeat 0.5.
	if rolled[0].Velocity <= rolled[3].Velocity {
		t.Fatalf("downbeat velocity (%v) should exceed offbeat velocity (%v)", rolled[0].Velocity, rolled[3].Velocity)
	}
	// Last note clamped inside MaxEnd = 4.0.
	if rolled[4].End() > 4.0+1e-9 {
		t.Fatalf("last note end (%v) exceeded MaxEnd 4.0", rolled[4].End())
	}

	// Input slice must not be mutated.
	if chord[1].Start != 0.0 {
		t.Fatal("HumanizeNotes mutated input slice")
	}
}
