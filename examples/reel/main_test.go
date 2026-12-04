package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/oneo-me/nsgo-motion/motion"
	"github.com/oneo-me/nsgo-motion/music"
)

func TestReel(t *testing.T) {
	sound, err := music.Render(context.Background(), theme())
	if err != nil {
		t.Fatal(err)
	}
	comp := reel(sound)
	if comp.Frames != reelFrames {
		t.Fatalf("reel lasts %d frames, want %d", comp.Frames, reelFrames)
	}
	if sound.Duration() != time.Duration(reelFrames)*time.Second/reelFPS {
		t.Fatalf("sound lasts %v, reel lasts 30s", sound.Duration())
	}
	img, err := motion.Still(comp, comp.Frames-1, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	// The end card's address is the only white in its line.
	s := comp.Scale
	var white int
	for y := int(260 * s); y < int(292*s); y++ {
		for x := comp.Width / 6; x < 5*comp.Width/6; x++ {
			if c := img.RGBAAt(x, y); c.R > 220 && c.G > 220 && c.B > 220 {
				white++
			}
		}
	}
	if white < 100 {
		t.Errorf("end card drawn with %d white pixels", white)
	}
}
