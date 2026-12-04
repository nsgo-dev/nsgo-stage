package synth

import (
	"math"
	"testing"
)

const rate = 44100

var presets = map[string]Synth{
	"GrandPiano": GrandPiano, "SoftPiano": SoftPiano, "Rhodes": Rhodes,
	"Guitar": Guitar, "Harp": Harp, "Pizzicato": Pizzicato, "FingerBass": FingerBass, "UprightBass": UprightBass,
	"Strings": Strings, "Violin": Violin, "Cello": Cello, "StringPad": StringPad,
	"Flute": Flute, "Clarinet": Clarinet,
	"Marimba": Marimba, "Vibraphone": Vibraphone, "Glockenspiel": Glockenspiel, "Celesta": Celesta,
	"MusicBox": MusicBox, "TubularBell": TubularBell, "ChurchBell": ChurchBell,
	"Voices": Voices, "Humming": Humming, "WarmPad": WarmPad,
}

// play renders a note held for hold seconds, then up to max seconds after
// it, and returns the left channel and when the voice was done.
func play(s Synth, pitch int, vel, hold, most float64) (left []float64, done int) {
	v := s.Voice(Note{Pitch: pitch, Velocity: vel, Rate: rate, Seed: 42})
	n := int(most * rate)
	for i := range n {
		if i == int(hold*rate) {
			v.Release()
		}
		if v.Done() {
			return left, i
		}
		l, _ := v.Next()
		left = append(left, l)
	}
	return left, -1
}

func TestPresetsSoundAndEnd(t *testing.T) {
	for name, s := range presets {
		for _, pitch := range []int{36, 60, 84} {
			out, done := play(s, pitch, 0.7, 0.8, 40)
			var peak float64
			for i, x := range out {
				if math.IsNaN(x) || math.IsInf(x, 0) {
					t.Fatalf("%s %d: sample %d is %v", name, pitch, i, x)
				}
				peak = math.Max(peak, math.Abs(x))
			}
			if peak < 0.01 || peak > 1.2 {
				t.Errorf("%s %d: peak %.3f", name, pitch, peak)
			}
			if done < 0 {
				t.Errorf("%s %d: still sounds 40s in", name, pitch)
			}
		}
	}
}

func TestPresetsDeterministic(t *testing.T) {
	for name, s := range presets {
		a, _ := play(s, 64, 0.6, 0.3, 0.6)
		b, _ := play(s, 64, 0.6, 0.3, 0.6)
		for i := range a {
			if a[i] != b[i] {
				t.Fatalf("%s: sample %d differs", name, i)
			}
		}
	}
}

// pitchOf estimates the fundamental of x by autocorrelation.
func pitchOf(x []float64, lo, hi float64) float64 {
	best, bestLag := -1.0, 0
	for lag := int(rate / hi); lag <= int(rate/lo); lag++ {
		var c, e float64
		for i := 0; i+lag < len(x); i++ {
			c += x[i] * x[i+lag]
			e += x[i+lag] * x[i+lag]
		}
		if c /= math.Sqrt(e) + 1e-12; c > best {
			best, bestLag = c, lag
		}
	}
	// Refine between lags with a parabola through the neighbors.
	at := func(lag int) float64 {
		var c, e float64
		for i := 0; i+lag < len(x); i++ {
			c += x[i] * x[i+lag]
			e += x[i+lag] * x[i+lag]
		}
		return c / (math.Sqrt(e) + 1e-12)
	}
	a, b, c := at(bestLag-1), at(bestLag), at(bestLag+1)
	shift := 0.5 * (a - c) / (a - 2*b + c)
	return rate / (float64(bestLag) + shift)
}

func TestPresetsInTune(t *testing.T) {
	for name, s := range presets {
		if name == "ChurchBell" || name == "TubularBell" {
			continue // A bell's partials are not harmonic.
		}
		for _, pitch := range []int{48, 69, 81} {
			out, _ := play(s, pitch, 0.6, 2, 1.2)
			f := Freq(float64(pitch))
			got := pitchOf(out[int(0.4*rate):int(0.4*rate)+4096], f/1.4, f*1.4)
			if c := 1200 * math.Log2(got/f); math.Abs(c) > 20 {
				t.Errorf("%s %d: %.1f cents off", name, pitch, c)
			}
		}
	}
}

func TestStringTuning(t *testing.T) {
	for _, f := range []float64{55, 220, 440, 1046.5, 2093} {
		st := NewString(rate, f, 4, 0.6)
		shape := make([]float64, st.Period())
		for i := range shape {
			shape[i] = math.Sin(2 * math.Pi * float64(i) / float64(len(shape)))
		}
		st.Pluck(shape)
		out := make([]float64, 20000)
		for i := range out {
			out[i] = st.Next(0)
		}
		got := crossings(out[2048:])
		if c := 1200 * math.Log2(got/f); math.Abs(c) > 3 {
			t.Errorf("string at %v Hz: %.2f cents off", f, c)
		}
	}
}

func TestStackLayersVoices(t *testing.T) {
	s := Stack{{Synth: Celesta}, {Synth: Celesta, Transpose: 12, Gain: 0.5}}
	out, done := play(s, 72, 0.7, 0.2, 20)
	if done < 0 || len(out) == 0 {
		t.Fatal("stack never finished")
	}
}

func TestEnvelopeShape(t *testing.T) {
	e := NewEnvelope(rate, 0.01, 0.1, 0.5, 0.05)
	var peak float64
	for range int(0.2 * rate) {
		peak = math.Max(peak, e.Next())
	}
	if peak < 0.99 || math.Abs(e.Next()-0.5) > 0.01 {
		t.Fatalf("peak %v, sustain %v", peak, e.Next())
	}
	e.Release()
	for range int(0.1 * rate) {
		e.Next()
	}
	if !e.Done() {
		t.Fatal("envelope did not release")
	}
}

// crossings measures the frequency of a sine-like x from its rising zero
// crossings, found between samples.
func crossings(x []float64) float64 {
	first, last, n := 0.0, 0.0, -1
	for i := 1; i < len(x); i++ {
		if x[i-1] < 0 && x[i] >= 0 {
			at := float64(i-1) - x[i-1]/(x[i]-x[i-1])
			if n < 0 {
				first = at
			}
			last = at
			n++
		}
	}
	return float64(n) * rate / (last - first)
}

func TestFastSineAndCents(t *testing.T) {
	var worst float64
	for i := range 10000 {
		p := float64(i) / 10000
		worst = math.Max(worst, math.Abs(sine(p)-math.Sin(2*math.Pi*p)))
	}
	if worst > 0.002 {
		t.Fatalf("sine off by %v", worst)
	}
	for c := -120.0; c <= 120; c += 0.5 {
		if math.Abs(cents(c)/math.Pow(2, c/1200)-1) > 1e-9 {
			t.Fatalf("cents(%v) = %v", c, cents(c))
		}
	}
}
