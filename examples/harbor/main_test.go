package main

import (
	"context"
	"testing"

	"github.com/oneo-me/nsgo-motion/music"
)

func TestLoopLastsItsBars(t *testing.T) {
	sound, err := music.Render(context.Background(), harbor())
	if err != nil {
		t.Fatal(err)
	}
	samples := sound.Samples()
	// Eight bars of four beats at 80 beats a minute: 24 seconds.
	if got, want := len(samples), 2*24*music.SampleRate; got != want {
		t.Fatalf("%d samples, want %d", got, want)
	}
	// What rings past the end plays over the start, so the seam is smooth.
	n := len(samples)
	for ch := range 2 {
		if jump := samples[ch] - samples[n-2+ch]; jump > 0.05 || jump < -0.05 {
			t.Errorf("channel %d jumps %v across the seam", ch, jump)
		}
	}
}
