package motion

import (
	"image"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// shapeImage renders path filled black on white in a 100×100 timeline
// at scale 1, or stroked 4 points wide when stroke is set.
func shapeImage(t *testing.T, path *core.Path, stroke bool) *image.RGBA {
	t.Helper()
	tl := Timeline{
		Width: 100, Height: 100, Duration: lasting(1), Scale: 1,
		Background: core.RGB(0xffffff),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
			if stroke {
				d.SetStrokeColor(core.RGB(0x000000)).SetLineWidth(4).StrokePath(path)
				return
			}
			d.SetFillColor(core.RGB(0x000000)).FillPath(path, core.NonZero)
		}),
	}
	img, err := Still(tl, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func dark(img *image.RGBA, x, y int) bool { return at(img, x, y).R < 128 }

func TestShapes(t *testing.T) {
	needRenderer(t)
	type px struct{ x, y int }
	cases := []struct {
		name     string
		path     *core.Path
		in, out  []px
		box      image.Rectangle
		boxSlack int
	}{
		{"rect", RectPath(10, 20, 80, 60, 0), []px{{11, 21}, {88, 78}}, []px{{8, 50}, {50, 18}}, image.Rect(10, 20, 90, 80), 0},
		// A rounded corner leaves the rectangle's corner out.
		{"rounded rect", RectPath(10, 20, 80, 60, 20), []px{{50, 21}, {11, 50}, {16, 26}}, []px{{11, 21}, {88, 78}}, image.Rect(10, 20, 90, 80), 0},
		{"circle", CirclePath(50, 50, 30), []px{{50, 50}, {50, 22}, {78, 50}}, []px{{27, 27}, {50, 18}}, image.Rect(20, 20, 80, 80), 1},
		{"ellipse", EllipsePath(50, 50, 40, 20), []px{{12, 50}, {50, 32}}, []px{{50, 28}, {15, 35}}, image.Rect(10, 30, 90, 70), 1},
		// Pointing up, its tip is at the top and its base at the bottom.
		{"triangle", TrianglePath(50, 50, 60, PointUp, 0), []px{{50, 18}, {25, 63}, {75, 63}}, []px{{30, 30}, {70, 30}}, image.Rect(20, 15, 80, 66), 1},
		{"triangle right", TrianglePath(50, 50, 60, PointRight, 0), []px{{82, 50}, {37, 25}, {37, 75}}, []px{{70, 30}, {70, 70}}, image.Rect(34, 20, 85, 80), 1},
		{"hexagon", PolygonPath(50, 50, 6, 40, 0), []px{{50, 12}, {50, 88}, {83, 50}}, []px{{88, 50}, {12, 50}}, image.Rect(15, 10, 85, 90), 1},
		// The star's tips are filled and the gaps between them are not.
		{"star", StarPath(50, 50, 5, 40, 15, 0), []px{{50, 14}, {50, 50}, {78, 40}}, []px{{50, 70}, {30, 25}, {70, 25}}, image.Rect(12, 10, 88, 83), 2},
		// A quarter from the right, clockwise, is the bottom right.
		{"pie", PiePath(50, 50, 40, 0, math.Pi/2, 0), []px{{60, 60}, {85, 55}, {55, 85}}, []px{{40, 60}, {60, 40}, {80, 80}}, image.Rect(50, 50, 90, 90), 1},
		{"pie counterclockwise", PiePath(50, 50, 40, 0, -math.Pi/2, 0), []px{{60, 40}}, []px{{60, 60}, {40, 40}}, image.Rect(50, 10, 90, 50), 1},
		{"pie whole", PiePath(50, 50, 40, 0, 7, 0), []px{{20, 50}, {80, 50}}, nil, image.Rect(10, 10, 90, 90), 1},
	}
	for _, c := range cases {
		img := shapeImage(t, c.path, false)
		for _, p := range c.in {
			if !dark(img, p.x, p.y) {
				t.Errorf("%s: (%d, %d) is not filled", c.name, p.x, p.y)
			}
		}
		for _, p := range c.out {
			if dark(img, p.x, p.y) {
				t.Errorf("%s: (%d, %d) is filled", c.name, p.x, p.y)
			}
		}
		if got := ink(img); !nearBox(got, c.box, c.boxSlack) {
			t.Errorf("%s: filled %v, want %v", c.name, got, c.box)
		}
	}
}

func nearBox(a, b image.Rectangle, slack int) bool {
	return abs(a.Min.X-b.Min.X) <= slack && abs(a.Min.Y-b.Min.Y) <= slack &&
		abs(a.Max.X-b.Max.X) <= slack && abs(a.Max.Y-b.Max.Y) <= slack
}

func TestRoundedCorners(t *testing.T) {
	needRenderer(t)
	cases := []struct {
		name         string
		sharp, round *core.Path
		// corner is a point inside the sharp shape, near a corner, that
		// rounding leaves out; side is one inside both.
		corner, side image.Point
	}{
		{"triangle", TrianglePath(50, 50, 60, PointUp, 0), TrianglePath(50, 50, 60, PointUp, 10), image.Pt(50, 19), image.Pt(50, 50)},
		{"polygon", PolygonPath(50, 50, 4, 40, 0), PolygonPath(50, 50, 4, 40, 12), image.Pt(50, 13), image.Pt(50, 50)},
		{"star", StarPath(50, 50, 5, 40, 15, 0), StarPath(50, 50, 5, 40, 15, 4), image.Pt(50, 13), image.Pt(50, 50)},
		{"pie", PiePath(50, 50, 40, 0, math.Pi/2, 0), PiePath(50, 50, 40, 0, math.Pi/2, 10), image.Pt(51, 51), image.Pt(70, 70)},
		{"pie end", PiePath(50, 50, 40, 0, math.Pi/2, 0), PiePath(50, 50, 40, 0, math.Pi/2, 10), image.Pt(88, 51), image.Pt(70, 70)},
	}
	for _, c := range cases {
		sharp, round := shapeImage(t, c.sharp, false), shapeImage(t, c.round, false)
		if !dark(sharp, c.corner.X, c.corner.Y) || dark(round, c.corner.X, c.corner.Y) {
			t.Errorf("%s: corner %v filled sharp %v, round %v", c.name, c.corner, dark(sharp, c.corner.X, c.corner.Y), dark(round, c.corner.X, c.corner.Y))
		}
		if !dark(round, c.side.X, c.side.Y) {
			t.Errorf("%s: rounding emptied %v", c.name, c.side)
		}
	}
	// A radius too large for a corner shrinks to fit instead of looping.
	img := shapeImage(t, TrianglePath(50, 50, 60, PointUp, 1000), false)
	if !dark(img, 50, 50) {
		t.Error("a huge radius emptied the triangle")
	}
	img = shapeImage(t, PiePath(50, 50, 40, 0, math.Pi/2, 1000), false)
	if !dark(img, 65, 65) {
		t.Error("a huge radius emptied the pie")
	}
}

func TestStrokedShape(t *testing.T) {
	needRenderer(t)
	img := shapeImage(t, PolygonPath(50, 50, 6, 40, 6), true)
	if !dark(img, 50, 11) || !dark(img, 50, 89) {
		t.Error("the outline is not stroked")
	}
	if dark(img, 50, 50) {
		t.Error("a stroked shape is filled")
	}
}
