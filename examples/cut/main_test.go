package main

import (
	"errors"
	"image/color"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-stage/motion"
)

// TestEdit checks that the cuts show the shot as they should: the rewind is
// the first clip backward.
func TestEdit(t *testing.T) {
	tl := edit(ball(nil), nil)
	if err := tl.Validate(); err != nil {
		t.Fatal(err)
	}
	if n := tl.Frames(); n != 300 {
		t.Fatalf("%d frames, want 300", n)
	}
	// Without captions, the music and the small picture.
	tl.Tracks = tl.Tracks[:1]
	for _, d := range []time.Duration{time.Second, 3 * time.Second / 2} {
		i := tl.FrameAt(d)
		forward, err := motion.Still(tl, i, motion.Options{})
		if errors.Is(err, motion.ErrNoRenderer) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		backward, err := motion.Still(tl, tl.FrameAt(10*time.Second)-1-i, motion.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range [][2]int{{200, 200}, {640, 500}, {640, 300}} {
			if a, b := forward.RGBAAt(p[0], p[1]), backward.RGBAAt(p[0], p[1]); !near(a, b) {
				t.Errorf("%v in and %v before the end differ at %v: %v and %v", d, d, p, a, b)
			}
		}
	}
}

func near(a, b color.RGBA) bool {
	d := func(x, y uint8) bool { return max(x, y)-min(x, y) <= 3 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B)
}
