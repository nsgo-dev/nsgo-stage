package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/oneo-me/nsgo-motion/motion"
	"github.com/oneo-me/nsgo-motion/music"
)

func TestShowcase(t *testing.T) {
	sound, err := music.Render(context.Background(), theme(length()))
	if err != nil {
		t.Fatal(err)
	}
	comp := showcase(sound)
	if sound.Duration() != time.Duration(comp.Frames)*time.Second/30 {
		t.Fatalf("sound lasts %v, composition %v", sound.Duration(), time.Duration(comp.Frames)*time.Second/30)
	}
	img, err := motion.Still(comp, comp.Frames-1, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	// The end card's address is the only white in its line.
	var white int
	for y := comp.Height/2 - 80; y < comp.Height/2; y++ {
		for x := range comp.Width {
			if c := img.RGBAAt(x, y); c.R > 220 && c.G > 220 && c.B > 220 {
				white++
			}
		}
	}
	if white < 100 {
		t.Errorf("end card drawn with %d white pixels", white)
	}
}
