package main

import (
	"context"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/audio"
)

func TestRainEndsAfterItsBars(t *testing.T) {
	sound, err := audio.Render(context.Background(), rain())
	if err != nil {
		t.Fatal(err)
	}
	samples := sound.Samples()
	// Twenty bars of four beats at 74 beats a minute and the 3.5-second
	// tail, and a little more where humanized notes ring past the last bar.
	seconds := float64(len(samples)) / 2 / audio.SampleRate
	if want := 20*4*60.0/74 + 3.5; seconds < want || seconds > want+0.25 {
		t.Fatalf("%.3f seconds, want %.3f", seconds, want)
	}
}

func TestBarSplitsPhrases(t *testing.T) {
	var beats []float64
	for at := range bar(phrasesA[1], 1, 4) {
		beats = append(beats, at)
	}
	if !slices.Equal(beats, []float64{0, 1, 1.5, 2}) {
		t.Fatalf("bar 1 starts notes on %v", beats)
	}
}
