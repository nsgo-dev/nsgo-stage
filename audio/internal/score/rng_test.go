package score

import (
	"math"
	"slices"
	"testing"
)

func TestRNGDeterminismAndFork(t *testing.T) {
	a := NewRNG(123456789)
	b := NewRNG(123456789)
	c := NewRNG(987654321)

	if a.Seed() != 123456789 {
		t.Fatalf("Seed = %d, want 123456789", a.Seed())
	}

	diffCount := 0
	for i := range 200 {
		va := a.Uint64()
		vb := b.Uint64()
		vc := c.Uint64()
		if va != vb {
			t.Fatalf("step %d: same seed diverged (%d != %d)", i, va, vb)
		}
		if va != vc {
			diffCount++
		}
	}
	if diffCount == 0 {
		t.Fatal("different seeds produced identical sequence")
	}

	// Forking with identical salt is deterministic and does not mutate parent.
	p1 := NewRNG(42)
	p2 := NewRNG(42)
	f1 := p1.Fork(7)
	f2 := p2.Fork(7)
	f3 := p1.Fork(8)

	if p1.Uint64() != p2.Uint64() {
		t.Fatal("Fork altered parent state unexpectedly")
	}
	for range 32 {
		if f1.Uint64() != f2.Uint64() {
			t.Fatal("identical Fork salts diverged")
		}
	}
	if NewRNG(42).Fork(7).Uint64() == f3.Uint64() {
		t.Fatal("different Fork salts collided on first output")
	}
}

func TestRNGHelpersBoundsAndDistributions(t *testing.T) {
	r := NewRNG(2026)

	for range 500 {
		f := r.Float64()
		if f < 0 || f >= 1 {
			t.Fatalf("Float64 out of [0,1): %v", f)
		}
		fr := r.FloatRange(10, -5) // swapped bounds
		if fr < -5 || fr >= 10 {
			t.Fatalf("FloatRange out of [-5,10): %v", fr)
		}
		n := r.Intn(7)
		if n < 0 || n >= 7 {
			t.Fatalf("Intn(7) out of range: %d", n)
		}
		ir := r.IntRange(5, 2) // swapped bounds
		if ir < 2 || ir > 5 {
			t.Fatalf("IntRange(5,2) out of [2,5]: %d", ir)
		}
		j := r.Jitter(0.05)
		if j < -0.05 || j > 0.05 {
			t.Fatalf("Jitter out of bounds: %v", j)
		}
		gj := r.GaussianJitter(0.02, 0.05)
		if gj < -0.05 || gj > 0.05 || math.IsNaN(gj) {
			t.Fatalf("GaussianJitter out of bounds: %v", gj)
		}
	}

	if r.Intn(0) != 0 || r.Intn(-3) != 0 {
		t.Fatal("Intn with non-positive n should return 0")
	}
	if r.Chance(0) || !r.Chance(1) {
		t.Fatal("Chance boundary failed")
	}

	// WeightedIndex distribution check.
	weights := []float64{0, 1, 9, -2}
	counts := make([]int, len(weights))
	for range 2000 {
		idx := r.WeightedIndex(weights)
		if idx != 1 && idx != 2 {
			t.Fatalf("WeightedIndex selected non-positive weight index %d", idx)
		}
		counts[idx]++
	}
	if counts[2] <= counts[1]*5 {
		t.Fatalf("WeightedIndex distribution skewed unexpectedly: %v", counts)
	}
	if r.WeightedIndex([]float64{0, -1}) != -1 {
		t.Fatal("WeightedIndex with no positive weights should return -1")
	}

	// Pick, PickWeighted, Shuffle determinism.
	items := []string{"I", "IV", "V", "vi"}
	r1 := NewRNG(77)
	r2 := NewRNG(77)
	s1 := slices.Clone(items)
	s2 := slices.Clone(items)
	Shuffle(r1, s1)
	Shuffle(r2, s2)
	if !slices.Equal(s1, s2) {
		t.Fatalf("Shuffle not deterministic: %v vs %v", s1, s2)
	}
	if _, ok := Pick(r1, []int(nil)); ok {
		t.Fatal("Pick on empty slice should return false")
	}
	got1, ok1 := PickWeighted(r1, items, []float64{1, 2, 3, 4})
	got2, ok2 := PickWeighted(r2, items, []float64{1, 2, 3, 4})
	if !ok1 || !ok2 || got1 != got2 {
		t.Fatalf("PickWeighted mismatch: (%q,%v) vs (%q,%v)", got1, ok1, got2, ok2)
	}
}
