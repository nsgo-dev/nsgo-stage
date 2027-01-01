package main

import (
	"errors"
	"image"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/motion"
)

func TestTitleCentered(t *testing.T) {
	film := titleCard(nil)
	img, err := motion.Still(film, film.Frames()-1, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	// The title is the only white above the bar.
	var box image.Rectangle
	for y := range film.Height/2 + 70 {
		for x := range film.Width {
			if c := img.RGBAAt(x, y); c.R > 200 && c.G > 200 && c.B > 200 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if box.Empty() {
		t.Fatal("no title drawn")
	}
	if left, right := box.Min.X, film.Width-box.Max.X; max(left-right, right-left) > 6 {
		t.Errorf("title spans %v: %d px left of it, %d right", box, left, right)
	}
}
