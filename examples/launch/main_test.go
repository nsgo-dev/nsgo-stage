package main

import (
	"context"
	"errors"
	"image"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/examples/launch/locales"
	"github.com/nsgo-dev/nsgo-stage/motion"
)

func TestLaunch(t *testing.T) {
	sound, err := audio.Render(context.Background(), soundtrack(length()))
	if err != nil {
		t.Fatal(err)
	}
	sc3d, err := openStage3D()
	if err != nil {
		t.Fatal(err)
	}
	defer sc3d.Close()
	if want := time.Duration(bars) * 2 * time.Second; sound.Duration() != want || length() != want {
		t.Fatalf("sound lasts %v and the film %v, want the %v of the bars", sound.Duration(), length(), want)
	}
	var posters []*image.RGBA
	for _, lang := range locales.Catalog.Languages() {
		comp := film(sound, sc3d, locales.In(lang))
		if comp.Frames != series(nil, nil, locales.In(locales.Source)).Frames() {
			t.Fatalf("%s film lasts %d frames", lang, comp.Frames)
		}

		// The first frame is the poster: the name is drawn in full.
		img, err := motion.Still(comp, 0, motion.Options{})
		if errors.Is(err, motion.ErrNoRenderer) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		posters = append(posters, img)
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
			t.Errorf("%s first frame drew the name with %d dark pixels", lang, ink)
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
			t.Fatalf("reading the %s QR code: %v", lang, err)
		}
		if res.GetText() != "https://t.me/nsgo_dev" {
			t.Errorf("%s QR code reads %q", lang, res.GetText())
		}
	}

	// The tagline under the name is in each film's language.
	var differ int
	s := film(sound, sc3d, locales.In(locales.Source)).Scale
	for y := int(370 * s); y < int(400*s); y++ {
		for x := range posters[0].Rect.Dx() {
			if posters[0].RGBAAt(x, y) != posters[1].RGBAAt(x, y) {
				differ++
			}
		}
	}
	if differ < 1000 {
		t.Errorf("the posters' taglines differ in %d pixels", differ)
	}
}

// TestPicturesMatchDrawing checks frames at rest in each scene against
// the same frames drawn directly: compositing pictures may move edges by
// a fraction of a pixel and no more.
func TestPicturesMatchDrawing(t *testing.T) {
	sound, err := audio.Render(context.Background(), soundtrack(length()))
	if err != nil {
		t.Fatal(err)
	}
	sc3d, err := openStage3D()
	if err != nil {
		t.Fatal(err)
	}
	defer sc3d.Close()
	comp := film(sound, sc3d, locales.In(locales.Source))
	for _, index := range []int{0, 80, 200, 320, 440, 540, 660, 860} {
		drawDirectly = false
		got, err := motion.Still(comp, index, motion.Options{})
		if errors.Is(err, motion.ErrNoRenderer) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		drawDirectly = true
		want, err := motion.Still(comp, index, motion.Options{})
		drawDirectly = false
		if err != nil {
			t.Fatal(err)
		}
		var over, most int
		for i := range got.Pix {
			d := int(got.Pix[i]) - int(want.Pix[i])
			d = max(d, -d)
			most = max(most, d)
			if d > 8 {
				over++
			}
		}
		t.Logf("frame %d: %d channels differ by more than 8, most by %d", index, over, most)
		if over > len(got.Pix)/1000 {
			t.Errorf("frame %d: %d channels differ by more than 8, most by %d", index, over, most)
		}
	}
}
