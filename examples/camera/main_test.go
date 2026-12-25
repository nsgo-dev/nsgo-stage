package main

import (
	"errors"
	"image"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/motion"
)

// still renders a frame at half the size.
func still(t *testing.T, frame int) *image.RGBA {
	t.Helper()
	comp := film()
	comp.Width, comp.Height, comp.Scale = 640, 360, 1
	img, err := motion.Still(comp, frame, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// steepest returns the largest step between neighbors in r.
func steepest(img *image.RGBA, r image.Rectangle) (most int) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X + 1; x < r.Max.X; x++ {
			step := int(img.RGBAAt(x, y).R) - int(img.RGBAAt(x-1, y).R)
			most = max(most, step, -step)
		}
	}
	return most
}

// TestFocusMovesToTheBack checks that the fish is sharp first and the title
// and the jellyfish last.
func TestFocusMovesToTheBack(t *testing.T) {
	first, last := still(t, 20), still(t, 239)
	fish, jelly := image.Rect(180, 205, 290, 260), image.Rect(420, 70, 560, 150)
	if got := steepest(first, fish); got < 120 {
		t.Errorf("the fish's edges step %d levels while it is in focus", got)
	}
	if early, late := steepest(first, jelly), steepest(last, jelly); early > 40 || late < 60 {
		t.Errorf("the jellyfish's edges step %d levels out of focus and %d in it", early, late)
	}
	if got := steepest(last, image.Rect(60, 90, 430, 150)); got < 120 {
		t.Errorf("the title's edges step %d levels in focus", got)
	}
}
