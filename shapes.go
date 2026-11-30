package motion

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

// The shapes return paths in a drawing's points to fill, stroke or clip
// with. Each takes a corner radius, shrunk where a corner has no room for
// it, so that shapes round alike; 0 keeps the corners sharp.

// Direction is where a triangle points.
type Direction uint8

const (
	PointUp Direction = iota
	PointRight
	PointDown
	PointLeft
)

// RectPath returns the w×h rectangle at (x, y).
func RectPath(x, y, w, h, corner float32) *core.Path {
	return new(core.Path).RoundRect(x, y, w, h, max(corner, 0))
}

// CirclePath returns the circle of radius r around (cx, cy).
func CirclePath(cx, cy, r float32) *core.Path {
	return new(core.Path).Ellipse(cx, cy, r, r)
}

// EllipsePath returns the ellipse of radii rx and ry around (cx, cy).
func EllipsePath(cx, cy, rx, ry float32) *core.Path {
	return new(core.Path).Ellipse(cx, cy, rx, ry)
}

// TrianglePath returns the equilateral triangle with sides of length
// side around (cx, cy), its centroid, pointing in dir.
func TrianglePath(cx, cy, side float32, dir Direction, corner float32) *core.Path {
	r := float64(side) / math.Sqrt(3)
	return roundedPolygon(regular(cx, cy, 3, r, r, float64(dir)*math.Pi/2), corner)
}

// PolygonPath returns the regular polygon of sides corners on the circle
// of the radius around (cx, cy), the first at the top.
func PolygonPath(cx, cy float32, sides int, radius, corner float32) *core.Path {
	if sides < 3 {
		return new(core.Path)
	}
	return roundedPolygon(regular(cx, cy, sides, float64(radius), float64(radius), 0), corner)
}

// StarPath returns the star of points tips on the circle of radius outer
// around (cx, cy), the first at the top, and its inner corners on the
// circle of radius inner.
func StarPath(cx, cy float32, points int, outer, inner, corner float32) *core.Path {
	if points < 2 {
		return new(core.Path)
	}
	return roundedPolygon(regular(cx, cy, 2*points, float64(outer), float64(inner), 0), corner)
}

// regular returns n points around (cx, cy), alternately at radii r0 and
// r1, the first at the top turned clockwise by turn radians.
func regular(cx, cy float32, n int, r0, r1, turn float64) []cpoint {
	pts := make([]cpoint, n)
	for i := range pts {
		r := r0
		if i%2 == 1 {
			r = r1
		}
		sin, cos := math.Sincos(-math.Pi/2 + turn + 2*math.Pi*float64(i)/float64(n))
		pts[i] = cpoint{float64(cx) + r*cos, float64(cy) + r*sin}
	}
	return pts
}

// cpoint is a point in float64, for the shapes' math.
type cpoint struct{ x, y float64 }

func (p cpoint) sub(q cpoint) cpoint { return cpoint{p.x - q.x, p.y - q.y} }
func (p cpoint) length() float64     { return math.Hypot(p.x, p.y) }
func (p cpoint) f32() (x, y float32) { return float32(p.x), float32(p.y) }
func polar(c cpoint, r, a float64) cpoint {
	sin, cos := math.Sincos(a)
	return cpoint{c.x + r*cos, c.y + r*sin}
}

// roundedPolygon returns the closed polygon through pts with each corner
// rounded by corner, or less where its edges are too short: a corner's
// arc never takes more than half of either edge.
func roundedPolygon(pts []cpoint, corner float32) *core.Path {
	p := new(core.Path)
	n := len(pts)
	last, first := pts[n-1], pts[0]
	p.MoveTo(float32((last.x+first.x)/2), float32((last.y+first.y)/2))
	for i, v := range pts {
		prev, next := pts[(i+n-1)%n], pts[(i+1)%n]
		a, b := prev.sub(v), next.sub(v)
		la, lb := a.length(), b.length()
		r := 0.0
		if corner > 0 && la > 0 && lb > 0 {
			theta := math.Acos(min(max((a.x*b.x+a.y*b.y)/(la*lb), -1), 1))
			r = min(float64(corner), min(la, lb)/2*math.Tan(theta/2))
		}
		x1, y1 := v.f32()
		x2, y2 := next.f32()
		p.ArcTo(x1, y1, x2, y2, float32(r))
	}
	return p.ClosePath()
}

// PiePath returns the slice of the circle of the radius around (cx, cy)
// from angle from to angle to in radians, as Drawing.Arc measures them:
// clockwise from the right when to is greater, counterclockwise when it
// is less. A slice of a whole turn or more is the circle.
func PiePath(cx, cy, radius, from, to, corner float32) *core.Path {
	p := new(core.Path)
	c := cpoint{float64(cx), float64(cy)}
	R := float64(radius)
	a0, a1 := float64(from), float64(to)
	sweep := a1 - a0
	switch {
	case R <= 0 || sweep == 0:
		return p
	case math.Abs(sweep) >= 2*math.Pi:
		return CirclePath(cx, cy, radius)
	}
	sign := 1.0
	if sweep < 0 {
		sign = -1
	}
	ccw := sign < 0
	half := math.Abs(sweep) / 2
	// A corner's circle touches a straight side and, inside, the arc. Its
	// radius is at most what lets the two at the arc's ends meet.
	s := math.Sin(min(half, math.Pi/2))
	rc := min(max(float64(corner), 0), R*s/(1+s))
	if rc < 1e-6 {
		p.MoveTo(c.f32())
		end := polar(c, R, a0)
		p.LineTo(end.f32())
		p.Arc(cx, cy, radius, from, to, ccw)
		return p.ClosePath()
	}
	delta := math.Asin(rc / (R - rc))
	side := (R - rc) * math.Cos(delta)
	t0 := polar(c, side, a0)
	f0, f1 := polar(c, R-rc, a0+sign*delta), polar(c, R-rc, a1-sign*delta)
	p.MoveTo(t0.f32())
	p.Arc(float32(f0.x), float32(f0.y), float32(rc), float32(a0-sign*math.Pi/2), float32(a0+sign*delta), ccw)
	if math.Abs(sweep)-2*delta > 1e-4 {
		p.Arc(cx, cy, radius, float32(a0+sign*delta), float32(a1-sign*delta), ccw)
	}
	p.Arc(float32(f1.x), float32(f1.y), float32(rc), float32(a1-sign*delta), float32(a1+sign*math.Pi/2), ccw)
	// The corner at the center, between the straight sides.
	theta := min(math.Abs(sweep), 2*math.Pi-math.Abs(sweep))
	rCenter := min(rc, side*math.Tan(theta/2))
	tx, ty := t0.f32()
	p.ArcTo(cx, cy, tx, ty, float32(rCenter))
	return p.ClosePath()
}
