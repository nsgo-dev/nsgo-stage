package music

import (
	"math/rand/v2"
)

// Bar is the bar being written and its place. A composition reads its
// place in the piece only from it.
type Bar struct {
	// Index is the bar's number from 0.
	Index int
	// Count is the number of bars: the composition's, or a sequence's.
	Count int
	// Beats is the bar's length in quarter-note beats.
	Beats float64
}

// Progress returns how far the bar is from the first to the last: 0 at
// the first, 1 at the last.
func (b Bar) Progress() float64 {
	if b.Count <= 1 {
		return 0
	}
	return min(max(float64(b.Index)/float64(b.Count-1), 0), 1)
}

// Interpolate maps the bar's index from the bars in to the values out, as
// the package's Interpolate does.
func (b Bar) Interpolate(in, out []float64) float64 {
	return Interpolate(float64(b.Index), in, out)
}

// Shift returns the bar as a section of count bars starting at from sees
// it, counting from 0 at from, and whether the section plays it. A count
// of 0 or less runs the section to the end.
func (b Bar) Shift(from, count int) (Bar, bool) {
	if count <= 0 {
		count = b.Count - from
	}
	g := b
	g.Index = b.Index - from
	g.Count = count
	return g, g.Index >= 0 && g.Index < count
}

// Sequence calls write with the shifted bar while a section of count bars
// starting at from plays, as Shift does, and not otherwise.
func (b Bar) Sequence(from, count int, write func(Bar)) {
	if g, ok := b.Shift(from, count); ok {
		write(g)
	}
}

// Loop returns the bar as a section going round every n bars sees it.
func (b Bar) Loop(n int) Bar {
	if n <= 0 {
		return b
	}
	g := b
	g.Index = ((b.Index % n) + n) % n
	g.Count = n
	return g
}

// Rand returns a source of random numbers that depends only on seed and
// the bar's index, the same each time the bar is written. Inside a Loop,
// each round draws the same numbers.
func (b Bar) Rand(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, uint64(b.Index)))
}

// Interpolate maps x from the ascending inputs in to the outputs out,
// linearly segment by segment, holding the first or last output outside
// them. in and out must have the same length, at least 1.
func Interpolate(x float64, in, out []float64) float64 {
	if len(in) == 0 || len(in) != len(out) {
		panic("music: Interpolate needs as many inputs as outputs, at least 1")
	}
	if x <= in[0] {
		return out[0]
	}
	for i := 1; i < len(in); i++ {
		if x < in[i] {
			t := (x - in[i-1]) / (in[i] - in[i-1])
			return out[i-1] + (out[i]-out[i-1])*t
		}
	}
	return out[len(out)-1]
}
