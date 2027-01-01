package audio

import (
	"math"
	"testing"
	"time"
)

// ramp is a sound of n samples, each its index over scale.
func ramp(n int, scale float32) *Sound {
	s := &Sound{samples: make([]float32, 2*n)}
	for i := range n {
		s.samples[2*i], s.samples[2*i+1] = float32(i)/scale, -float32(i)/scale
	}
	return s
}

func TestMixPlacesParts(t *testing.T) {
	const sec = SampleRate
	snd := ramp(sec, 4*sec)
	value := func(i int) float32 { return float32(i) / (4 * sec) }
	for name, c := range map[string]struct {
		part Part
		want map[int]float32
	}{
		"trimmed": {Part{At: time.Second, From: 250 * time.Millisecond, Duration: 500 * time.Millisecond},
			map[int]float32{sec - 1: 0, sec: value(sec / 4), sec + 100: value(sec/4 + 100), sec*3/2 - 1: value(sec*3/4 - 1), sec * 3 / 2: 0}},
		"twice as fast": {Part{Rate: 2, Duration: time.Second},
			map[int]float32{100: value(200), sec/2 - 1: value(sec - 2), sec / 2: 0}},
		"backward": {Part{Rate: -1, From: time.Second, Duration: time.Second},
			map[int]float32{0: value(sec - 1), 100: value(sec - 101), sec - 1: 0}},
		"before its start": {Part{From: -250 * time.Millisecond, Duration: time.Second},
			map[int]float32{100: 0, sec/4 + 100: value(100)}},
		"looping": {Part{From: 250 * time.Millisecond, LoopStart: 500 * time.Millisecond, LoopEnd: time.Second, Duration: 3 * time.Second},
			map[int]float32{0: value(sec / 4), sec*3/4 - 1: value(sec - 1), sec * 3 / 4: value(sec / 2), sec * 5 / 4: value(sec / 2)}},
		"looping backward": {Part{Rate: -1, From: time.Second, LoopEnd: time.Second, Duration: 3 * time.Second},
			map[int]float32{0: value(sec - 1), sec: value(sec - 1), sec + 5: value(sec - 6)}},
		"quieter": {Part{Volume: 0.5, Duration: time.Second}, map[int]float32{1000: value(500)}},
	} {
		c.part.Sound = snd
		mix, err := Mix(3*time.Second, c.part)
		if err != nil {
			t.Fatal(err)
		}
		if mix.Duration() != 3*time.Second {
			t.Errorf("%s: lasts %v", name, mix.Duration())
		}
		for i, want := range c.want {
			if got := mix.samples[2*i]; math.Abs(float64(got-want)) > 1e-7 || mix.samples[2*i+1] != -got {
				t.Errorf("%s: sample %d = %v, %v, want %v", name, i, got, mix.samples[2*i+1], want)
			}
		}
	}
}

func TestMixFadesAndLimits(t *testing.T) {
	flat := &Sound{samples: make([]float32, 4*SampleRate)}
	for i := range flat.samples {
		flat.samples[i] = 0.5
	}
	// Two parts crossing keep their power.
	a := Part{Sound: flat, Duration: time.Second, FadeOut: 500 * time.Millisecond}
	b := Part{Sound: flat, At: 500 * time.Millisecond, Duration: time.Second, FadeIn: 500 * time.Millisecond}
	one, err := Mix(2*time.Second, a)
	if err != nil {
		t.Fatal(err)
	}
	two, err := Mix(2*time.Second, b)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{SampleRate / 2, SampleRate * 3 / 4, SampleRate - 1} {
		x, y := float64(one.samples[2*i]), float64(two.samples[2*i])
		if p := x*x + y*y; math.Abs(p-0.25) > 1e-3 {
			t.Errorf("sample %d: %v and %v have power %v, want 0.25", i, x, y, p)
		}
	}
	// Many parts at once stay under the ceiling.
	var parts []Part
	for range 5 {
		parts = append(parts, Part{Sound: flat, Duration: 2 * time.Second})
	}
	loud, err := Mix(2*time.Second, parts...)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range loud.samples {
		if v > 0.8913 {
			t.Fatalf("sample %d = %v, over -1 dBFS", i, v)
		}
	}
	if _, err := Mix(time.Second, Part{Duration: time.Second}); err == nil {
		t.Error("a part without a sound mixed")
	}
}
