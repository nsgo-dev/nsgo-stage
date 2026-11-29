package main

import (
	"errors"
	"image"
	"testing"

	"github.com/oneo-me/nsgo-motion"
)

func TestTitleCentered(t *testing.T) {
	sound, err := motion.SoundOf(make([]float32, 10), motion.SampleRate, 1)
	if err != nil {
		t.Fatal(err)
	}
	comp := titleCard(sound)
	img, err := motion.Still(comp, comp.Frames-1, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	// The title is the only white above the bar.
	var box image.Rectangle
	for y := range comp.Height/2 + 70 {
		for x := range comp.Width {
			if c := img.RGBAAt(x, y); c.R > 200 && c.G > 200 && c.B > 200 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if box.Empty() {
		t.Fatal("no title drawn")
	}
	if left, right := box.Min.X, comp.Width-box.Max.X; max(left-right, right-left) > 6 {
		t.Errorf("title spans %v: %d px left of it, %d right", box, left, right)
	}
}
