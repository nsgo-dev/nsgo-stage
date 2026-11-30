package motion

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

// NSGo's core.Path measures, samples and trims paths. A path draws on
// as its Trim from 0 to a growing length; what is left here is morphing
// one path into another.

// InterpolatePath returns the path t of the way from from to to: from at
// 0, to at 1, and past them where t is, as a spring's overshoot. Paths of
// different shapes morph too: each subpath becomes cubic curves, the one
// with fewer has its longest curves halved until both have as many, a
// closed one of from starts where its points lie nearest to's, so that
// the morph does not twist and ends as to runs, and a path with fewer
// subpaths gains empty ones at its end.
func InterpolatePath(t float64, from, to *core.Path) *core.Path {
	a, b := cubicSubpaths(from), cubicSubpaths(to)
	if len(a) == 0 && len(b) == 0 {
		return new(core.Path)
	}
	a, b = padSubpaths(a, b), padSubpaths(b, a)
	out := new(core.Path)
	for i := range a {
		sa, sb := a[i], b[i]
		for len(sa.segs) < len(sb.segs) {
			sa.split()
		}
		for len(sb.segs) < len(sa.segs) {
			sb.split()
		}
		if sa.closed && sb.closed {
			sa = sa.alignedTo(sb)
		}
		out.MoveTo(lerpPoint(sa.start, sb.start, t).f32())
		for j := range sa.segs {
			ca, cb := sa.segs[j], sb.segs[j]
			x1, y1 := lerpPoint(ca[0], cb[0], t).f32()
			x2, y2 := lerpPoint(ca[1], cb[1], t).f32()
			x, y := lerpPoint(ca[2], cb[2], t).f32()
			out.CubicTo(x1, y1, x2, y2, x, y)
		}
		closed := sa.closed
		if t >= 0.5 {
			closed = sb.closed
		}
		if closed {
			out.ClosePath()
		}
	}
	return out
}

func lerpPoint(a, b cpoint, t float64) cpoint {
	return cpoint{a.x*(1-t) + b.x*t, a.y*(1-t) + b.y*t}
}

// cubicSub is a subpath as cubic curves from start, each its two control
// points and its end. A closed one ends at its start.
type cubicSub struct {
	start  cpoint
	segs   [][3]cpoint
	closed bool
}

// end returns where the subpath ends.
func (s *cubicSub) end() cpoint {
	if len(s.segs) == 0 {
		return s.start
	}
	return s.segs[len(s.segs)-1][2]
}

// split halves the subpath's longest curve, by its control polygon.
func (s *cubicSub) split() {
	if len(s.segs) == 0 {
		s.segs = append(s.segs, [3]cpoint{s.start, s.start, s.start})
		return
	}
	longest, most := 0, -1.0
	prev := s.start
	for i, c := range s.segs {
		l := c[0].sub(prev).length() + c[1].sub(c[0]).length() + c[2].sub(c[1]).length()
		if l > most {
			longest, most = i, l
		}
		prev = c[2]
	}
	p0 := s.start
	if longest > 0 {
		p0 = s.segs[longest-1][2]
	}
	c := s.segs[longest]
	mid := func(p, q cpoint) cpoint { return lerpPoint(p, q, 0.5) }
	ab, bc, cd := mid(p0, c[0]), mid(c[0], c[1]), mid(c[1], c[2])
	abc, bcd := mid(ab, bc), mid(bc, cd)
	m := mid(abc, bcd)
	s.segs = append(s.segs[:longest+1], s.segs[longest:]...)
	s.segs[longest] = [3]cpoint{ab, abc, m}
	s.segs[longest+1] = [3]cpoint{bcd, cd, c[2]}
}

// alignedTo returns the closed subpath s starting at the end of the curve
// that puts its curves' ends nearest to those of o, which has as many.
func (s cubicSub) alignedTo(o cubicSub) cubicSub {
	n := len(s.segs)
	best, least := 0, math.Inf(1)
	for k := range n {
		d := 0.0
		for j := range n {
			e := s.segs[(j+k)%n][2].sub(o.segs[j][2])
			d += e.x*e.x + e.y*e.y
		}
		if d < least {
			best, least = k, d
		}
	}
	if best == 0 {
		return s
	}
	segs := append(append([][3]cpoint{}, s.segs[best:]...), s.segs[:best]...)
	return cubicSub{start: s.segs[best-1][2], segs: segs, closed: true}
}

// cubicSubpaths returns p's subpaths that draw something as cubic
// curves, a closed one's closing line among them.
func cubicSubpaths(p *core.Path) []cubicSub {
	var subs []cubicSub
	var cur *cubicSub
	at := cpoint{}
	line := func(q cpoint) [3]cpoint {
		return [3]cpoint{lerpPoint(at, q, 1.0/3), lerpPoint(at, q, 2.0/3), q}
	}
	for s := range p.Segments() {
		end := cpoint{float64(s.X), float64(s.Y)}
		if s.Kind == core.PathMoveTo {
			subs = append(subs, cubicSub{start: end})
			cur, at = &subs[len(subs)-1], end
			continue
		}
		if cur == nil {
			subs = append(subs, cubicSub{start: at})
			cur = &subs[len(subs)-1]
		}
		switch s.Kind {
		case core.PathLineTo:
			cur.segs = append(cur.segs, line(end))
		case core.PathQuadTo:
			q := cpoint{float64(s.X1), float64(s.Y1)}
			cur.segs = append(cur.segs, [3]cpoint{lerpPoint(at, q, 2.0/3), lerpPoint(end, q, 2.0/3), end})
		case core.PathCubicTo:
			cur.segs = append(cur.segs, [3]cpoint{{float64(s.X1), float64(s.Y1)}, {float64(s.X2), float64(s.Y2)}, end})
		case core.PathClose:
			end = cur.start
			if at != end {
				cur.segs = append(cur.segs, line(end))
			}
			cur.closed = true
		}
		at = end
	}
	drawn := subs[:0]
	for _, s := range subs {
		if len(s.segs) > 0 {
			drawn = append(drawn, s)
		}
	}
	return drawn
}

// padSubpaths returns subs with empty subpaths added at its end, or at
// the others' starts where it has none, until it has as many as others.
func padSubpaths(subs, others []cubicSub) []cubicSub {
	for i := len(subs); i < len(others); i++ {
		at := others[i].start
		if len(subs) > 0 {
			at = subs[len(subs)-1].end()
		}
		subs = append(subs, cubicSub{start: at, closed: others[i].closed})
	}
	return subs
}
