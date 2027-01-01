package motion

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func near32(a, b float32, tol float64) bool { return math.Abs(float64(a-b)) <= tol }

func TestShapeLengths(t *testing.T) {
	cases := []struct {
		name string
		path *core.Path
		want float64
	}{
		{"rect", RectPath(0, 0, 30, 20, 0), 100},
		{"circle", CirclePath(0, 0, 10), 20 * math.Pi},
		{"triangle", TrianglePath(0, 0, 30, PointUp, 0), 90},
		{"hexagon", PolygonPath(0, 0, 6, 10, 0), 60},
		// Rounding a square's corners trades each corner's two radii for
		// a quarter circle.
		{"rounded rect", RectPath(0, 0, 40, 40, 5), 160 - 8*5 + 2*math.Pi*5},
		{"pie", PiePath(0, 0, 10, 0, math.Pi/2, 0), 20 + 5*math.Pi},
	}
	for _, c := range cases {
		if got := c.path.Length(); !near32(got, float32(c.want), 0.05) {
			t.Errorf("%s: length %v, want %v", c.name, got, c.want)
		}
	}
	// A polygon starts halfway along the side that ends at its first
	// corner, the tip of a triangle pointing up.
	tri := TrianglePath(0, 0, 30, PointUp, 0)
	x, y := tri.PointAt(15)
	if tip := float32(-30 / math.Sqrt(3)); !near32(x, 0, 1e-3) || !near32(y, tip, 1e-3) {
		t.Errorf("triangle at 15 = (%v, %v), want its tip", x, y)
	}
}

func TestInterpolatePath(t *testing.T) {
	small, big := RectPath(0, 0, 10, 10, 0), RectPath(10, 10, 30, 30, 0)
	mid := InterpolatePath(0.5, small, big)
	if got := mid.Length(); !near32(got, 80, 1e-3) {
		t.Errorf("halfway length %v, want 80", got)
	}
	if x, y := mid.PointAt(0); !near32(x, 5, 1e-4) || !near32(y, 5, 1e-4) {
		t.Errorf("halfway start (%v, %v), want (5, 5)", x, y)
	}
	if x, y := mid.PointAt(30); !near32(x, 25, 1e-3) || !near32(y, 15, 1e-3) {
		t.Errorf("halfway at 30 = (%v, %v), want (25, 15)", x, y)
	}
	// Its ends are the paths themselves, and it runs on past them.
	for _, c := range []struct {
		t    float64
		want float32
	}{{0, 40}, {1, 120}, {1.5, 160}} {
		if got := InterpolatePath(c.t, small, big).Length(); !near32(got, c.want, 1e-3) {
			t.Errorf("at %v length %v, want %v", c.t, got, c.want)
		}
	}

	// A triangle morphs into a star of more corners: both ends are as
	// long as the shapes, and it ends running as the star does.
	tri, star := TrianglePath(50, 50, 60, PointUp, 0), StarPath(50, 50, 5, 40, 15, 4)
	for _, c := range []struct {
		t    float64
		path *core.Path
	}{{0, tri}, {1, star}} {
		got := InterpolatePath(c.t, tri, star)
		if !near32(got.Length(), c.path.Length(), 1e-2) {
			t.Errorf("morph at %v length %v, want %v", c.t, got.Length(), c.path.Length())
		}
		for l := float32(0); c.t == 1 && l < c.path.Length(); l += 7 {
			gx, gy := got.PointAt(l)
			wx, wy := c.path.PointAt(l)
			if !near32(gx, wx, 0.05) || !near32(gy, wy, 0.05) {
				t.Errorf("morph at %v, %v along: (%v, %v), want (%v, %v)", c.t, l, gx, gy, wx, wy)
				break
			}
		}
	}

	// A closed path starting at another corner morphs into the same
	// square, not through a twist.
	square := new(core.Path).MoveTo(0, 0).LineTo(10, 0).LineTo(10, 10).LineTo(0, 10).ClosePath()
	turned := new(core.Path).MoveTo(10, 10).LineTo(0, 10).LineTo(0, 0).LineTo(10, 0).ClosePath()
	if got := InterpolatePath(0.5, square, turned).Length(); !near32(got, 40, 1e-3) {
		t.Errorf("square to itself turned: length %v, want 40", got)
	}

	// A path with fewer subpaths grows the others from a point.
	two := RectPath(0, 0, 10, 10, 0).AddPath(RectPath(20, 0, 10, 10, 0))
	if got := InterpolatePath(0, RectPath(0, 0, 10, 10, 0), two).Length(); !near32(got, 40, 1e-3) {
		t.Errorf("one subpath at 0: length %v, want 40", got)
	}
	if got := InterpolatePath(1, RectPath(0, 0, 10, 10, 0), two).Length(); !near32(got, 80, 1e-3) {
		t.Errorf("one subpath at 1: length %v, want 80", got)
	}
	if got := InterpolatePath(0.5, new(core.Path), new(core.Path)).Length(); got != 0 {
		t.Errorf("empty paths: length %v", got)
	}
}

func TestDrawOn(t *testing.T) {
	needRenderer(t)
	// A line across the timeline draws on over 11 frames.
	line := new(core.Path).MoveTo(10, 50).LineTo(90, 50)
	tl := Timeline{
		Width: 100, Height: 100, Duration: lasting(11), Scale: 1,
		Background: core.RGB(0xffffff),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
			part := line.Trim(0, float32(f.Progress())*line.Length())
			d.SetStrokeColor(core.RGB(0x000000)).SetLineWidth(6).StrokePath(part)
		}),
	}
	for _, c := range []struct {
		frame    int
		drawnTo  int
		emptyAt  int
		anything bool
	}{{0, 0, 15, false}, {5, 45, 55, true}, {10, 88, 0, true}} {
		img, err := Still(tl, c.frame, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if c.anything && (!dark(img, 12, 50) || !dark(img, c.drawnTo, 50)) {
			t.Errorf("frame %d: not drawn to %d", c.frame, c.drawnTo)
		}
		if c.emptyAt > 0 && dark(img, c.emptyAt, 50) {
			t.Errorf("frame %d: drawn at %d", c.frame, c.emptyAt)
		}
	}

	// A circle drawn halfway on, clockwise from the right, covers the
	// bottom half.
	tl.Tracks = drawn(func(d *core.Drawing, f Frame) {
		circle := CirclePath(50, 50, 30)
		d.SetStrokeColor(core.RGB(0x000000)).SetLineWidth(6).StrokePath(circle.Trim(0, circle.Length()/2))
	})
	img, err := Still(tl, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !dark(img, 50, 80) || dark(img, 50, 20) {
		t.Errorf("half a circle: bottom %v, top %v", dark(img, 50, 80), dark(img, 50, 20))
	}
}
