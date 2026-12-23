package main

import (
	"errors"
	"image"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/motion"
)

func still(t *testing.T, frame int) *image.RGBA {
	t.Helper()
	img, err := motion.Still(film(), frame, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// TestTitleComesIntoFocus checks that the title's edges sharpen.
func TestTitleComesIntoFocus(t *testing.T) {
	steepest := func(img *image.RGBA) (most int) {
		for x := 1; x < 1280; x++ {
			most = max(most, int(img.RGBAAt(x, 380).R)-int(img.RGBAAt(x-1, 380).R))
		}
		return most
	}
	if early, late := steepest(still(t, 6)), steepest(still(t, 54)); early > 20 || late < 100 {
		t.Errorf("the title's edges step %d levels early and %d at rest", early, late)
	}
}

// TestCardsUncover checks that the soft edge hides what it has not reached.
func TestCardsUncover(t *testing.T) {
	const x, y = 900, 480 // on the second card, clear of the light
	if early, late := still(t, 125).RGBAAt(x, y), still(t, 170).RGBAAt(x, y); early.R > 80 || late.R < 200 {
		t.Errorf("the card is %v before the edge reaches it and %v after", early, late)
	}
}
