package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/motion"
)

func TestLaunch(t *testing.T) {
	sound, err := audio.Render(context.Background(), soundtrack(length()))
	if err != nil {
		t.Fatal(err)
	}
	comp := film(sound)
	if want := time.Duration(bars) * 2 * time.Second; sound.Duration() != want || length() != want {
		t.Fatalf("sound lasts %v and the film %v, want the %v of the bars", sound.Duration(), length(), want)
	}

	// The first frame is the poster: the name is drawn in full.
	img, err := motion.Still(comp, 0, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	var ink int
	s := comp.Scale
	for y := int(305 * s); y < int(355*s); y++ {
		for x := range comp.Width {
			if c := img.RGBAAt(x, y); c.R < 60 && c.G < 60 && c.B < 80 {
				ink++
			}
		}
	}
	if ink < 5000 {
		t.Errorf("first frame drew the name with %d dark pixels", ink)
	}

	// The last frame's code opens the Telegram group.
	img, err = motion.Still(comp, comp.Frames-1, motion.Options{})
	if err != nil {
		t.Fatal(err)
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		t.Fatal(err)
	}
	res, err := qrcode.NewQRCodeReader().Decode(bmp, nil)
	if err != nil {
		t.Fatalf("reading the QR code: %v", err)
	}
	if res.GetText() != "https://t.me/nsgo_dev" {
		t.Errorf("QR code reads %q", res.GetText())
	}
}
