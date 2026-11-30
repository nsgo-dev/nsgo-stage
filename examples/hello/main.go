// Command hello renders a three-second title card to dist/hello.mp4,
// or the path given, with a tone fading in under it.
package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/oneo-me/nsgo-motion"
)

func main() {
	path := "dist/hello.mp4"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	tone := make([]float32, motion.SampleRate)
	for i := range tone {
		tone[i] = float32(0.2 * math.Sin(2*math.Pi*330*float64(i)/motion.SampleRate))
	}
	sound, err := motion.SoundOf(tone, motion.SampleRate, 1)
	if err != nil {
		log.Fatal(err)
	}
	err = motion.Video(context.Background(), titleCard(sound), path, motion.Options{
		Progress: func(p motion.Progress) { fmt.Printf("\r%d/%d", p.Done, p.Total) },
	})
	fmt.Println()
	if err != nil {
		log.Fatal(err)
	}
}

// titleCard is the composition, playing sound under its title.
func titleCard(sound *motion.Sound) motion.Composition {
	return motion.Composition{
		Width: 1280, Height: 720, FPS: 30, Frames: 90, Scale: 2,
		Background: core.RGB(0x101418),
		MotionBlur: motion.MotionBlur{Samples: 4},
		Draw: func(d *core.Drawing, f motion.Frame) {
			w, h := float32(f.Size.Width), float32(f.Size.Height)
			// A bar sweeping in, then the title rising on a spring.
			bar := float32(f.Interpolate([]float64{0, 20}, []float64{0, 1}, motion.Interpolation{
				Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeOut},
			}))
			d.SetFillColor(f.InterpolateColor([]float64{0, 89}, []core.Color{core.RGB(0xf0b040), core.RGB(0x40b0f0)})).
				FillRect(0, h/2+40, w*bar, 6)
			f.Sequence(10, 0, func(f motion.Frame) {
				s := float32(f.Spring(core.SpringConfig{Damping: 12}))
				d.SetAlpha(min(s, 1)).
					SetTextAlign(core.TextAlignCenter).
					SetFillColor(core.RGB(0xffffff)).
					FillText("NSGo Motion", w/2, h/2+20-40*(1-s), core.Font{Size: 56, Weight: core.FontWeightBold})
				f.Audio(sound, motion.AudioOptions{Volume: f.Interpolate([]float64{0, 30}, []float64{0, 1}), Loop: true})
			})
		},
	}
}
