package score

import (
	"math"
	"math/bits"
)

// RNG is a deterministic, self-contained Xoshiro256** pseudo-random number
// generator seeded from a 64-bit integer. Because it avoids Go's global or
// runtime-version-sensitive random generators, identical seeds produce
// bit-for-bit identical sequences across platforms and Go releases.
type RNG struct {
	seed     int64
	state    [4]uint64
	hasSpare bool
	spare    float64
}

// NewRNG initializes a deterministic RNG from seed using SplitMix64 state expansion.
func NewRNG(seed int64) *RNG {
	r := &RNG{seed: seed}
	sm := uint64(seed)
	for i := range r.state {
		sm = splitMix64(&sm)
		r.state[i] = sm
	}
	return r
}

// Seed returns the original integer seed used to construct the RNG.
func (r *RNG) Seed() int64 {
	return r.seed
}

// Fork derives an independent deterministic child RNG from this generator's
// seed and salt without advancing the parent's sequence.
func (r *RNG) Fork(salt int64) *RNG {
	x := uint64(r.seed) ^ (uint64(salt) * 0x9e3779b97f4a7c15)
	mixed := splitMix64(&x)
	return NewRNG(int64(mixed))
}

// Uint64 returns the next deterministic pseudo-random uint64.
func (r *RNG) Uint64() uint64 {
	result := bits.RotateLeft64(r.state[1]*5, 7) * 9
	t := r.state[1] << 17

	r.state[2] ^= r.state[0]
	r.state[3] ^= r.state[1]
	r.state[1] ^= r.state[2]
	r.state[0] ^= r.state[3]

	r.state[2] ^= t
	r.state[3] = bits.RotateLeft64(r.state[3], 45)
	return result
}

// Float64 returns a uniform float64 in [0.0, 1.0).
func (r *RNG) Float64() float64 {
	// Use top 53 bits for exact IEEE-754 float64 mantissa precision.
	return float64(r.Uint64()>>11) * (1.0 / (1 << 53))
}

// FloatRange returns a uniform float64 in [min, max). If min > max, the bounds
// are swapped. If min == max, min is returned.
func (r *RNG) FloatRange(min, max float64) float64 {
	if min == max {
		return min
	}
	if min > max {
		min, max = max, min
	}
	return min + r.Float64()*(max-min)
}

// Intn returns a uniform integer in [0, n) using unbiased rejection sampling.
// Returns 0 if n <= 0.
func (r *RNG) Intn(n int) int {
	if n <= 0 {
		return 0
	}
	un := uint64(n)
	limit := ^uint64(0) - (^uint64(0) % un)
	for {
		v := r.Uint64()
		if v < limit {
			return int(v % un)
		}
	}
}

// IntRange returns a uniform integer in the inclusive range [min, max].
// If min > max, the bounds are swapped.
func (r *RNG) IntRange(min, max int) int {
	if min == max {
		return min
	}
	if min > max {
		min, max = max, min
	}
	span := uint64(max-min) + 1
	if span == 0 {
		return min
	}
	limit := ^uint64(0) - (^uint64(0) % span)
	for {
		v := r.Uint64()
		if v < limit {
			return min + int(v%span)
		}
	}
}

// Bool returns true or false with equal probability.
func (r *RNG) Bool() bool {
	return r.Uint64()>>63 == 1
}

// Chance returns true with probability p in [0, 1].
func (r *RNG) Chance(p float64) bool {
	if p <= 0 {
		return false
	}
	if p >= 1 {
		return true
	}
	return r.Float64() < p
}

// Gaussian returns a standard normal variate (mean 0, standard deviation 1)
// using the polar Box-Muller transform.
func (r *RNG) Gaussian() float64 {
	if r.hasSpare {
		r.hasSpare = false
		return r.spare
	}
	for {
		u := r.Float64()*2.0 - 1.0
		v := r.Float64()*2.0 - 1.0
		s := u*u + v*v
		if s > 0 && s < 1 {
			scale := math.Sqrt(-2.0 * math.Log(s) / s)
			r.spare = v * scale
			r.hasSpare = true
			return u * scale
		}
	}
}

// Normal returns a normally distributed value with the given mean and stdDev.
func (r *RNG) Normal(mean, stdDev float64) float64 {
	return mean + r.Gaussian()*stdDev
}

// Jitter returns a symmetric uniform offset in [-maxAbs, +maxAbs].
func (r *RNG) Jitter(maxAbs float64) float64 {
	if maxAbs <= 0 {
		return 0
	}
	return (r.Float64()*2.0 - 1.0) * maxAbs
}

// GaussianJitter returns a zero-mean Gaussian offset with standard deviation
// stdDev clamped to [-maxAbs, +maxAbs].
func (r *RNG) GaussianJitter(stdDev, maxAbs float64) float64 {
	if stdDev <= 0 || maxAbs <= 0 {
		return 0
	}
	return clampFloat(r.Gaussian()*stdDev, -maxAbs, maxAbs)
}

// WeightedIndex chooses an index in [0, len(weights)) with probability
// proportional to positive weights. Non-positive weights are ignored.
// Returns -1 when no positive weights exist.
func (r *RNG) WeightedIndex(weights []float64) int {
	var total float64
	lastPositive := -1
	for i, w := range weights {
		if w > 0 && !math.IsNaN(w) && !math.IsInf(w, 0) {
			total += w
			lastPositive = i
		}
	}
	if total <= 0 || lastPositive < 0 {
		return -1
	}
	target := r.Float64() * total
	var acc float64
	for i, w := range weights {
		if w <= 0 || math.IsNaN(w) || math.IsInf(w, 0) {
			continue
		}
		acc += w
		if target < acc {
			return i
		}
	}
	return lastPositive
}

// Pick returns a uniformly chosen element from items and true, or the zero value
// and false when items is empty.
func Pick[T any](r *RNG, items []T) (T, bool) {
	if len(items) == 0 {
		var zero T
		return zero, false
	}
	return items[r.Intn(len(items))], true
}

// PickWeighted selects an element from items according to weights.
func PickWeighted[T any](r *RNG, items []T, weights []float64) (T, bool) {
	n := len(items)
	if len(weights) < n {
		n = len(weights)
	}
	if n == 0 {
		var zero T
		return zero, false
	}
	idx := r.WeightedIndex(weights[:n])
	if idx < 0 {
		var zero T
		return zero, false
	}
	return items[idx], true
}

// Shuffle performs an in-place Fisher-Yates shuffle on items using r.
func Shuffle[T any](r *RNG, items []T) {
	for i := len(items) - 1; i > 0; i-- {
		j := r.Intn(i + 1)
		items[i], items[j] = items[j], items[i]
	}
}

func splitMix64(state *uint64) uint64 {
	*state += 0x9e3779b97f4a7c15
	z := *state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}
