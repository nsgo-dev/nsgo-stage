package main

import (
	"context"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/audio"
)

func TestKitesKeepsItsTempo(t *testing.T) {
	sound, err := audio.Render(context.Background(), kites())
	if err != nil {
		t.Fatal(err)
	}
	// A groove keeps its tempo: thirty-nine bars at 152 beats a minute and
	// the 2.5-second tail, and a little more where notes ring past them.
	seconds := float64(len(sound.Samples())) / 2 / audio.SampleRate
	if want := 39*4*60.0/152 + 2.5; seconds < want-0.01 || seconds > want+0.25 {
		t.Fatalf("%.3f seconds, want %.3f", seconds, want)
	}
}
