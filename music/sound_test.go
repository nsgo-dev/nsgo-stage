package music

import (
	"context"
	"math"
	"testing"
	"time"
)

// tone returns seconds of a sine at hz and amplitude.
func tone(t *testing.T, hz, amplitude float64, seconds int) *Sound {
	t.Helper()
	samples := make([]float32, seconds*SampleRate)
	for i := range samples {
		samples[i] = float32(amplitude * math.Sin(2*math.Pi*hz*float64(i)/SampleRate))
	}
	s, err := SoundOf(samples, SampleRate, 1)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSoundOf(t *testing.T) {
	s, err := SoundOf([]float32{0, 1, 0, 1}, SampleRate/2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Samples(); len(got) != 16 || got[0] != 0 || got[2] != 0.5 || got[3] != 0.5 {
		t.Fatalf("resampled to %v", got)
	}
	if _, err := SoundOf([]float32{1, 2, 3}, SampleRate, 2); err == nil {
		t.Fatal("took half a frame")
	}
	if d := tone(t, 440, 0.5, 2).Duration(); d != 2*time.Second {
		t.Fatalf("lasts %v", d)
	}
}

func TestPlay(t *testing.T) {
	click := make([]float32, SampleRate/10)
	for i := range click {
		click[i] = float32(0.5 * math.Sin(2*math.Pi*1000*float64(i)/SampleRate))
	}
	snd, _ := SoundOf(click, SampleRate, 1)
	sfx := &Track{Name: "sfx"}
	c := Composition{
		Tempo: 60, Bars: 1, Tracks: []*Track{sfx}, Duration: 4 * time.Second,
		Compose: func(s *Sheet, b Bar) {
			// One second in, and at half volume sped up twice three seconds in.
			s.Play(sfx, snd, 1)
			s.Play(sfx, snd, 3, PlayOptions{Volume: 0.5, Rate: 2})
		},
	}
	out, err := Render(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	level := func(at time.Duration) float64 {
		return out.Waveform(at, 20*time.Millisecond, 1)[0]
	}
	if l := level(500 * time.Millisecond); l > 0.01 {
		t.Errorf("before the sound: %v", l)
	}
	loud := level(1050 * time.Millisecond)
	if loud < 0.3 {
		t.Errorf("playing: %v", loud)
	}
	if l := level(3020 * time.Millisecond); math.Abs(l-loud/2) > 0.05 {
		t.Errorf("at half volume: %v, want about %v", l, loud/2)
	}
	if l := level(3070 * time.Millisecond); l > 0.05 {
		t.Errorf("twice as fast, it lasts 50ms, yet plays on at %v", l)
	}

	// Without Duration, the piece lasts until its sounds end.
	c.Duration = 0
	long := tone(t, 440, 0.3, 3)
	c.Compose = func(s *Sheet, b Bar) { s.Play(sfx, long, 2) }
	out, err = Render(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if d := out.Duration(); d < 5*time.Second {
		t.Errorf("lasts %v, want past the sound's end at 5s", d)
	}
}

func TestWaveform(t *testing.T) {
	// Silent for half a second, then a loud tone.
	sound := tone(t, 1000, 0.8, 1)
	for i := range SampleRate {
		sound.samples[i] = 0
	}
	w := sound.Waveform(500*time.Millisecond, 100*time.Millisecond, 4)
	if len(w) != 4 || w[0] != 0 || w[1] != 0 || w[2] < 0.79 || w[3] < 0.79 || w[3] > 0.81 {
		t.Errorf("around the tone's start: %v", w)
	}
}

func TestSpectrum(t *testing.T) {
	// 64 bands of 375 Hz each: 3000 Hz falls in band 8.
	sound := tone(t, 3000+375/2, 0.5, 1)
	s := sound.Spectrum(time.Second/3, 64)
	if len(s) != 64 {
		t.Fatalf("%d bands", len(s))
	}
	peak := 0
	for i, v := range s {
		if v > s[peak] {
			peak = i
		}
	}
	if peak != 8 || s[8] < 0.4 || s[8] > 0.55 {
		t.Errorf("peak in band %d at %v, want band 8 at 0.5", peak, s[peak])
	}
	if s[30] > 0.01 {
		t.Errorf("far from the tone: %v", s[30])
	}
	for i, v := range sound.Spectrum(2*time.Second, 64) {
		if v != 0 {
			t.Fatalf("band %d after the end: %v", i, v)
		}
	}
}
