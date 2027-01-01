package audio

import (
	"math"
	"testing"
	"time"
)

// hum is a sound of a sine of hz, and of level over it in the right ear.
func hum(d time.Duration, hz float64) *Sound {
	s := &Sound{samples: make([]float32, 2*sampleOf(d))}
	for i := range len(s.samples) / 2 {
		v := float32(0.5 * math.Sin(2*math.Pi*hz*float64(i)/SampleRate))
		s.samples[2*i], s.samples[2*i+1] = v, v/2
	}
	return s
}

// pitch counts the left ear's rising crossings of zero per second, and returns
// it with the level of the sound.
func pitch(s *Sound, from, to time.Duration) (hz, rms float64) {
	a, b := sampleOf(from), sampleOf(to)
	for i := a + 1; i < b; i++ {
		v := s.samples[2*i]
		rms += float64(v) * float64(v)
		if s.samples[2*i-2] < 0 && v >= 0 {
			hz++
		}
	}
	return hz / (to - from).Seconds(), math.Sqrt(rms / float64(b-a))
}

func TestMixKeepsPitch(t *testing.T) {
	const sec = time.Second
	for _, hz := range []float64{80, 220, 1000, 5000} {
		snd := hum(4*sec, hz)
		for name, p := range map[string]Part{
			"faster":           {Rate: 2, Duration: 2 * sec},
			"a little faster":  {Rate: 1.1, Duration: 2 * sec},
			"slower":           {Rate: 0.5, Duration: 2 * sec},
			"backward":         {Rate: -1.5, From: 4 * sec, Duration: 2 * sec},
			"before the mix":   {Rate: 1.5, At: -sec / 2, Duration: 5 * sec / 2},
			"looping":          {Rate: 2, LoopEnd: sec, Duration: 2 * sec},
			"looping backward": {Rate: -2, From: sec, LoopEnd: sec, Duration: 2 * sec},
		} {
			p.Sound, p.KeepPitch = snd, true
			mix, err := Mix(2*sec, p)
			if err != nil {
				t.Fatal(err)
			}
			got, rms := pitch(mix, sec/10, 19*sec/10)
			if math.Abs(got-hz) > 0.02*hz+1 {
				t.Errorf("%v Hz %s: sounds at %v Hz", hz, name, got)
			}
			if want := 0.5 / math.Sqrt2; math.Abs(rms-want) > 0.05*want {
				t.Errorf("%v Hz %s: level %v, want %v", hz, name, rms, want)
			}
			for i := 0; i < len(mix.samples); i += 2 {
				if math.Abs(float64(mix.samples[i+1]-mix.samples[i]/2)) > 1e-6 {
					t.Fatalf("%v Hz %s: the ears come apart at sample %d", hz, name, i/2)
				}
			}
		}
	}
}

// TestMixKeepsPitchInTime checks that what is heard stays where the rate puts
// it, and that the sound ends there.
func TestMixKeepsPitchInTime(t *testing.T) {
	const sec = time.Second
	snd := &Sound{samples: make([]float32, 8*SampleRate)}
	burst := hum(sec/10, 440)
	copy(snd.samples[2*sampleOf(3*sec):], burst.samples)
	for name, c := range map[string]struct {
		part     Part
		from, to time.Duration
	}{
		"faster":   {Part{Rate: 2}, 1500 * time.Millisecond, 1550 * time.Millisecond},
		"slower":   {Part{Rate: 0.5, From: 2 * sec}, 2 * sec, 2200 * time.Millisecond},
		"backward": {Part{Rate: -2, From: 4 * sec}, 450 * time.Millisecond, 500 * time.Millisecond},
	} {
		c.part.Sound, c.part.Duration, c.part.KeepPitch = snd, 4*sec, true
		mix, err := Mix(4*sec, c.part)
		if err != nil {
			t.Fatal(err)
		}
		first, last := -1, 0
		for i := 0; i < len(mix.samples); i += 2 {
			if math.Abs(float64(mix.samples[i])) > 0.05 {
				if first < 0 {
					first = i / 2
				}
				last = i / 2
			}
		}
		const off = SampleRate * 35 / 1000
		if abs(first-sampleOf(c.from)) > off || abs(last-sampleOf(c.to)) > off {
			t.Errorf("%s: sounds from %v to %v, want %v to %v", name,
				float64(first)/SampleRate, float64(last)/SampleRate, c.from, c.to)
		}
	}
}

func TestMixKeepsPitchOutsideTheMix(t *testing.T) {
	snd := hum(time.Second, 330)
	for _, p := range []Part{
		{At: 2 * time.Second, Duration: time.Second, Rate: 2},
		{At: -2 * time.Second, Duration: time.Second, Rate: 2},
		{Duration: 0, Rate: 2},
		{Duration: time.Second, Rate: 1e300, From: time.Hour},
	} {
		p.Sound, p.KeepPitch = snd, true
		mix, err := Mix(time.Second, p)
		if err != nil {
			t.Fatal(err)
		}
		for i, v := range mix.samples {
			if v != 0 {
				t.Fatalf("%+v: sample %d is %v", p, i, v)
			}
		}
	}
}

func TestMixKeepsSamplesAtOwnRate(t *testing.T) {
	snd := hum(time.Second, 330)
	mix, err := Mix(time.Second, Part{Sound: snd, Duration: time.Second, KeepPitch: true})
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range snd.samples {
		if mix.samples[i] != v {
			t.Fatalf("sample %d changed from %v to %v", i, v, mix.samples[i])
		}
	}
}

func BenchmarkStretch(b *testing.B) {
	snd := hum(20*time.Second, 220)
	for b.Loop() {
		Mix(10*time.Second, Part{Sound: snd, Duration: 10 * time.Second, Rate: 2, KeepPitch: true})
	}
}
