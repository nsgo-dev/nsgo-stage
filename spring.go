package motion

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

// Spring returns where a damped spring released from 0 towards 1 is
// after t seconds: past 1 where it overshoots, and 0 before it starts.
// Zero fields take NSGo's defaults (stiffness 100, damping 10, mass 1),
// and Velocity is its speed at release, in distances to 1 per second.
// It is the closed form of the spring, so fractional frames are exact.
func Spring(t float64, c core.SpringConfig) float64 {
	if t <= 0 {
		return 0
	}
	k, d, m := c.Stiffness, c.Damping, c.Mass
	if k <= 0 {
		k = 100
	}
	if d <= 0 {
		d = 10
	}
	if m <= 0 {
		m = 1
	}
	w0 := math.Sqrt(k / m)
	zeta := d / (2 * math.Sqrt(k*m))
	v0 := c.Velocity
	// e is the distance to 1, from -1 at release.
	var e float64
	switch {
	case zeta < 1:
		wd := w0 * math.Sqrt(1-zeta*zeta)
		b := (v0 - zeta*w0) / wd
		e = math.Exp(-zeta*w0*t) * (-math.Cos(wd*t) + b*math.Sin(wd*t))
	case zeta == 1:
		e = (-1 + (v0-w0)*t) * math.Exp(-w0*t)
	default:
		s := math.Sqrt(zeta*zeta - 1)
		r1, r2 := -w0*(zeta-s), -w0*(zeta+s)
		c2 := (v0 + r1) / (r2 - r1)
		c1 := -1 - c2
		e = c1*math.Exp(r1*t) + c2*math.Exp(r2*t)
	}
	return 1 + e
}
