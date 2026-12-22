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

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	path := "dist/hello.mp4"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	sound, err := audio.Render(context.Background(), chime())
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
func chime() audio.Composition {
	pad := &audio.Track{Name: "pad", Instrument: audio.Pad, Reverb: 0.5}
	bell := &audio.Track{Name: "bell", Instrument: audio.Celesta, Volume: 0.6, Reverb: 0.6}
	return audio.Composition{
		Tempo: 60, Bars: 1, Tracks: []*audio.Track{pad, bell},
		Duration: 3 * time.Second, FadeOut: 500 * time.Millisecond,
		Compose: func(s *audio.Sheet, b audio.Bar) {
			s.Chord(pad, 1.0/3, 3, []int{52, 59, 64, 68}, 0.5)
			s.Note(bell, 1.0/3, 2, 76, 0.6)
		},
	}
}

// titleCard is the composition, playing sound under its title.
func titleCard(sound *audio.Sound) motion.Composition {
	title := motion.SplitText("NSGo Stage", core.Font{Size: 56, Weight: core.FontWeightBold}, motion.ByCharacter)
	return motion.Composition{
		Width: 1280, Height: 720, FPS: 30, Frames: 90, Scale: 2,
		Sound:      sound,
		Background: core.RGB(0x101418),
		MotionBlur: motion.MotionBlur{Samples: 4},
		Draw: func(d *core.Drawing, f motion.Frame) {
			w, h := float32(f.Size.Width), float32(f.Size.Height)
			// A bar sweeping in, then the title's letters rising
			// one after another on springs, from behind their line.
			bar := float32(f.Interpolate([]float64{0, 20}, []float64{0, 1}, motion.Interpolation{
				Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeOut},
			}))
			d.SetFillColor(f.InterpolateColor([]float64{0, 89}, []core.Color{core.RGB(0xf0b040), core.RGB(0x40b0f0)})).
				FillRect(0, h/2+40, w*bar, 6)
			f.Sequence(10, 0, func(f motion.Frame) {
				d.SetTextAlign(core.TextAlignCenter).SetFillColor(core.RGB(0xffffff))
				title.Fill(d, w/2, h/2+20, func(p motion.TextPiece, s *motion.PieceStyle) {
					in := float32(f.Stagger(p.Index, 1.5).Spring(core.SpringConfig{Damping: 12}))
					s.Y, s.Mask = 70*(1-in), p.Row()
				})
			})
		},
	}
}
