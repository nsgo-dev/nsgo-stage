// Command hello renders a three-second title card to dist/hello.mp4,
// or the path given, with a chord swelling under it as the title rises.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/oneo-me/nsgo-motion/motion"
	"github.com/oneo-me/nsgo-motion/music"
)

func main() {
	path := "dist/hello.mp4"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	sound, err := music.Render(context.Background(), chime())
	if err != nil {
		log.Fatal(err)
	}
	err = motion.Video(context.Background(), titleCard(sound), path, motion.Options{
		Progress: motion.ProgressBar(os.Stdout),
	})
	if err != nil {
		fmt.Println()
		log.Fatal(err)
	}
}

// chime is the sound: a pad swelling from a third of a second in, when the
// title starts to rise, and a bell on it.
func chime() music.Composition {
	pad := &music.Track{Name: "pad", Instrument: music.Pad, Reverb: 0.5}
	bell := &music.Track{Name: "bell", Instrument: music.Bell, Volume: 0.6, Reverb: 0.6}
	return music.Composition{
		Tempo: 60, Bars: 1, Tracks: []*music.Track{pad, bell},
		Duration: 3 * time.Second, FadeOut: 500 * time.Millisecond,
		Compose: func(s *music.Sheet, b music.Bar) {
			s.Chord(pad, 1.0/3, 3, []int{52, 59, 64, 68}, 0.5)
			s.Note(bell, 1.0/3, 2, 76, 0.6)
		},
	}
}

// titleCard is the composition, playing sound under its title.
func titleCard(sound *music.Sound) motion.Composition {
	return motion.Composition{
		Width: 1280, Height: 720, FPS: 30, Frames: 90, Scale: 2,
		Sound:      sound,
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
			})
		},
	}
}
