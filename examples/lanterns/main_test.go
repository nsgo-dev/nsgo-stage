package main

import (
	"context"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
)

func TestLanternsKeepsItsPhrasesInTime(t *testing.T) {
	sound, err := audio.Render(context.Background(), lanterns())
	if err != nil {
		t.Fatal(err)
	}
	// Rubato gives back the time it takes, so the piece lasts its bars at
	// their tempos, 72, then 66 and 60 into the coda, and the tail, and a
	// little more where humanized notes ring past the last bar.
	seconds := float64(len(sound.Samples())) / 2 / audio.SampleRate
	if want := 28*4*60.0/72 + 8*60.0/66 + 8*60.0/60 + 4; seconds < want || seconds > want+0.25 {
		t.Fatalf("%.3f seconds, want %.3f", seconds, want)
	}
}

func TestUnderSingsAChordTone(t *testing.T) {
	c, err := theory.ParseChord("C/E", 4)
	if err != nil {
		t.Fatal(err)
	}
	// Under C5 a diatonic third would be A4, out of the chord: G4 sings.
	if got, ok := under(theory.Note("C5"), c); !ok || got != theory.Note("G4") {
		t.Fatalf("under C5 sings %v, want G4", theory.FormatNote(got))
	}
}
