package main

import (
	"errors"
	"image"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/motion"
)

func still(t *testing.T, frame int) *image.RGBA {
	t.Helper()
	comp, err := film()
	if err != nil {
		t.Fatal(err)
	}
	img, err := motion.Still(comp, frame, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// TestBeforeAndAfter checks that the line parts plain colors from warm ones,
// and that night is dark and blue.
func TestBeforeAndAfter(t *testing.T) {
	// mean averages the grain away over a hill, left or right of the line.
	mean := func(img *image.RGBA, x int) (r, g, b int) {
		for i := range 400 {
			c := img.RGBAAt(x+i%20, 480+i/20)
			r, g, b = r+int(c.R), g+int(c.G), b+int(c.B)
		}
		return r / 400, g / 400, b / 400
	}
	before, split, night := still(t, 0), still(t, 62), still(t, 150)
	const left, right = 90, 900
	if split.RGBAAt(left, 480) != before.RGBAAt(left, 480) {
		t.Errorf("left of the line the hill is %v, not %v as drawn", split.RGBAAt(left, 480), before.RGBAAt(left, 480))
	}
	r0, _, b0 := mean(before, right)
	r1, _, b1 := mean(split, right)
	if r1-b1 < r0-b0+8 {
		t.Errorf("right of the line red leads blue by %d, and by %d before", r1-b1, r0-b0)
	}
	if r, _, b := mean(night, right); r > r0/2 || b < r+20 {
		t.Errorf("at night the hill has %d of red and %d of blue", r, b)
	}
}
