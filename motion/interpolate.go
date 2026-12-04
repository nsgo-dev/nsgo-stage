package motion

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

// Interpolation shapes Interpolate: the Easing each segment follows,
// linear by default, and what happens before the first input (Left)
// and after the last (Right).
type Interpolation struct {
	Easing      core.Easing
	Left, Right Extrapolate
}

// Extrapolate is what Interpolate returns outside its inputs.
type Extrapolate uint8

const (
	// Clamp holds the first or the last output.
	Clamp Extrapolate = iota
	// Extend continues the first or the last segment.
	Extend
	// Identity returns the input itself.
	Identity
)

// Interpolate maps x from the ascending inputs in to the outputs out,
// segment by segment. in and out must have the same length, at least 2;
// otherwise it returns the first output, or 0 without one.
func Interpolate(x float64, in, out []float64, opts ...Interpolation) float64 {
	if len(in) < 2 || len(in) != len(out) {
		if len(out) > 0 {
			return out[0]
		}
		return 0
	}
	var o Interpolation
	if len(opts) > 0 {
		o = opts[0]
	}
	last := len(in) - 1
	switch {
	case x < in[0]:
		switch o.Left {
		case Clamp:
			return out[0]
		case Identity:
			return x
		}
		return lerp(out[0], out[1], (x-in[0])/(in[1]-in[0]))
	case x > in[last]:
		switch o.Right {
		case Clamp:
			return out[last]
		case Identity:
			return x
		}
		return lerp(out[last-1], out[last], (x-in[last-1])/(in[last]-in[last-1]))
	}
	i, t := segment(x, in)
	return lerp(out[i], out[i+1], o.Easing.At(t))
}

// InterpolateColor maps x from the ascending inputs in to the colors
// out, as Interpolate does, mixing their channels. Extend and Identity
// clamp the colors.
func InterpolateColor(x float64, in []float64, out []core.Color, opts ...Interpolation) core.Color {
	if len(in) < 2 || len(in) != len(out) {
		if len(out) > 0 {
			return out[0]
		}
		return 0
	}
	var o Interpolation
	if len(opts) > 0 {
		o = opts[0]
	}
	last := len(in) - 1
	switch {
	case x <= in[0]:
		return out[0]
	case x >= in[last]:
		return out[last]
	}
	i, t := segment(x, in)
	return mixColor(out[i], out[i+1], o.Easing.At(t))
}

// segment returns the segment of in that x, within in, falls in and how
// far along it.
func segment(x float64, in []float64) (int, float64) {
	i := 0
	for i < len(in)-2 && x >= in[i+1] {
		i++
	}
	span := in[i+1] - in[i]
	if !(span > 0) {
		return i, 1
	}
	return i, (x - in[i]) / span
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func mixColor(a, b core.Color, t float64) core.Color {
	var c core.Color
	for shift := 0; shift < 32; shift += 8 {
		ca, cb := float64(a>>shift&0xff), float64(b>>shift&0xff)
		v := math.Round(min(max(lerp(ca, cb, t), 0), 255))
		c |= core.Color(v) << shift
	}
	return c
}
