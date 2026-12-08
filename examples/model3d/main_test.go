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

	comp := composition(sc, nil)
	comp.Width, comp.Height, comp.Scale = 320, 180, 1
	img, err := motion.Still(comp, 30, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	// Verify the right half (where the 3D sculpture sits) has bright rendered pixels.
	var bright int
	for y := 20; y < comp.Height-20; y++ {
		for x := comp.Width / 2; x < comp.Width-10; x++ {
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
