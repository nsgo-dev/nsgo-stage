package main

import (
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/motion"
)

func TestModel3DStill(t *testing.T) {
	sc, err := openShowcase(180, 180)
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()

	tl := film(sc, nil)
	tl.Width, tl.Height, tl.Scale = 320, 180, 1
	img, err := motion.Still(tl, 30, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	// Verify the right half (where the 3D sculpture sits) has bright rendered pixels.
	var bright int
	for y := 20; y < tl.Height-20; y++ {
		for x := tl.Width / 2; x < tl.Width-10; x++ {
			c := img.RGBAAt(x, y)
			if int(c.R)+int(c.G)+int(c.B) > 260 {
				bright++
			}
		}
	}
	if bright < 200 {
		t.Fatalf("expected 3D sculpture pixels on right half, got only %d bright pixels", bright)
	}
}
