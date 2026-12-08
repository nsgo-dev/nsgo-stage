package main

import (
	"context"
	"errors"
	"image"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/examples/launch/locales"
	"github.com/nsgo-dev/nsgo-stage/motion"
)

// BenchmarkFilm renders the whole film, motion blur included, without
// encoding it, and reports frames rendered a second: with its pictures
// composited, and drawn directly as every frame was before pictures.
//
//	go test ./launch -run '^$' -bench Film -benchtime 3x
func BenchmarkFilm(b *testing.B) {
	sound, err := audio.Render(context.Background(), soundtrack(length()))
	if err != nil {
		b.Fatal(err)
	}
	sc3d, err := openStage3D()
	if err != nil {
		b.Fatal(err)
	}
	defer sc3d.Close()
	comp := film(sound, sc3d, locales.In(locales.Source))
	for _, direct := range []bool{false, true} {
		name := "pictures"
		if direct {
			name = "direct"
		}
		b.Run(name, func(b *testing.B) {
			drawDirectly = direct
			defer func() { drawDirectly = false }()
			var frames int
			var spent time.Duration
			for b.Loop() {
				start := time.Now()
				err := motion.Frames(context.Background(), comp, motion.Options{}, func(int, *image.RGBA) error {
					frames++
					return nil
				})
				if errors.Is(err, motion.ErrNoRenderer) {
					b.Skip(err)
				}
				if err != nil {
					b.Fatal(err)
				}
				spent += time.Since(start)
			}
			b.ReportMetric(float64(frames)/spent.Seconds(), "fps")
		})
	}
}
