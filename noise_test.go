package motion

import (
	"math"
	"testing"
)

func TestNoiseSeeded(t *testing.T) {
	a, b, other := NewNoise(7), NewNoise(7), NewNoise(8)
	differs := false
	for i := range 200 {
		x, y, z, w := float64(i)*0.37, float64(i)*0.11-3, float64(i)*0.23+1, float64(i)*0.05
		for _, v := range [][2]float64{
			{a.At2(x, y), b.At2(x, y)},
			{a.At3(x, y, z), b.At3(x, y, z)},
			{a.At4(x, y, z, w), b.At4(x, y, z, w)},
		} {
			if v[0] != v[1] {
				t.Fatalf("same seed at %d: %v != %v", i, v[0], v[1])
			}
			if v[0] < -1 || v[0] > 1 {
				t.Errorf("noise %v out of -1..1", v[0])
			}
		}
		differs = differs || a.At2(x, y) != other.At2(x, y)
	}
	if !differs {
		t.Error("seeds 7 and 8 give the same noise")
	}
	// The values a seed gives stay the same from release to release.
	n := NewNoise(1)
	for _, c := range []struct{ got, want float64 }{
		{n.At2(0.5, 1.25), noiseGolden[0]},
		{n.At3(0.5, 1.25, 2), noiseGolden[1]},
		{n.At4(0.5, 1.25, 2, 3.5), noiseGolden[2]},
	} {
		if !near(c.got, c.want) {
			t.Errorf("noise = %v, want %v", c.got, c.want)
		}
	}
}

var noiseGolden = [3]float64{-0.39102952364651034, 0.3825951171875, 0.015056314129014918}

func TestNoiseSmooth(t *testing.T) {
	n := NewNoise(3)
	for _, f := range []func(v float64) float64{
		func(v float64) float64 { return n.At2(v, 0.3) },
		func(v float64) float64 { return n.At3(v, 0.3, 0.7) },
		func(v float64) float64 { return n.At4(v, 0.3, 0.7, 1.1) },
	} {
		lo, hi := 1.0, -1.0
		for i := range 1000 {
			v := float64(i) * 0.01
			if d := math.Abs(f(v+0.001) - f(v)); d > 0.02 {
				t.Fatalf("jump of %v at %v", d, v)
			}
			lo, hi = min(lo, f(v)), max(hi, f(v))
		}
		if hi-lo < 0.5 {
			t.Errorf("noise spans only %v..%v", lo, hi)
		}
	}
}

func TestRandom(t *testing.T) {
	if Random(5) != Random(5) || Random(5) == Random(6) {
		t.Error("Random depends on something besides its seed")
	}
	for s := range uint64(1000) {
		if v := Random(s); v < 0 || v >= 1 {
			t.Fatalf("Random(%d) = %v", s, v)
		}
	}
	f := Frame{Index: 4, Exact: 4, FPS: 30}
	blur := f
	blur.Exact = 4.5
	if a, b := f.Rand(1).Float64(), blur.Rand(1).Float64(); a != b {
		t.Errorf("a frame's samples differ: %v, %v", a, b)
	}
	next := Frame{Index: 5, Exact: 5, FPS: 30}
	if f.Rand(1).Float64() == next.Rand(1).Float64() {
		t.Error("frames 4 and 5 give the same numbers")
	}
}
