package main

import (
	"context"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/synth"
)

func TestNeonKeepsItsTempo(t *testing.T) {
	sound, err := audio.Render(context.Background(), neon())
	if err != nil {
		t.Fatal(err)
	}
	// Sixty-four bars at 124 beats a minute and the 2.5-second tail.
	seconds := float64(len(sound.Samples())) / 2 / audio.SampleRate
	if want := 64*4*60.0/124 + 2.5; seconds < want-0.01 || seconds > want+0.25 {
		t.Fatalf("%.3f seconds, want %.3f", seconds, want)
	}
}

func TestSawsSoundAndEnd(t *testing.T) {
	const rate = 48000
	for name, s := range map[string]Saw{"supersaw": Supersaw, "lead": Lead, "pluck": Pluck, "sub bass": SubBass} {
		v := s.Voice(synth.Note{Pitch: 57, Velocity: 1, Rate: rate, Seed: 1})
		var peak float64
		for i := 0; i < rate*3 && !v.Done(); i++ {
			if i == rate/2 {
				v.Release()
			}
			l, r := v.Next()
			peak = max(peak, math.Abs(l), math.Abs(r))
		}
		if peak < 0.05 || peak > 2 {
			t.Errorf("%s peaks at %v", name, peak)
		}
		if !v.Done() {
			t.Errorf("%s still sounds 2.5 seconds after its release", name)
		}
	}
}
