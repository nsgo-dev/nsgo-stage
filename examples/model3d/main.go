// Command model3d renders a four-second video compositing a 3D scene rendered
// headlessly with Kiln over a 2D gradient, Liquid Glass card, and typography.
package main

import (
	"context"
	"embed"
	"fmt"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo-stage/stage3d"
	"github.com/nsgo-dev/nsgo/core"
)

//go:embed *.yaml
var sceneFS embed.FS

func main() {
	path := "dist/model3d.mp4"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}

	sc, err := openShowcase(720, 720)
	if err != nil {
		log.Fatal(err)
	}
	defer sc.Close()

	if strings.HasSuffix(strings.ToLower(path), ".png") {
		img, err := motion.Still(film(sc, nil), 30, motion.Options{})
		if err != nil {
			log.Fatal(err)
		}
		f, err := os.Create(path)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			log.Fatal(err)
		}
		return
	}

	sound, err := audio.Render(context.Background(), soundtrack())
	if err != nil {
		log.Fatal(err)
	}

	err = motion.Video(context.Background(), film(sc, sound), path, motion.Options{
		Progress: motion.ProgressBar(os.Stdout),
	})
	if err != nil {
		fmt.Println()
		log.Fatal(err)
	}
}

func openShowcase(w, h int) (*stage3d.Scene, error) {
	return stage3d.OpenFS(sceneFS, "showcase.scene.yaml", stage3d.Options{
		Width:          w,
		Height:         h,
		MSAA:           4,
		StudioLighting: true,
	})
}

func soundtrack() audio.Composition {
	pad := &audio.Track{Name: "pad", Instrument: audio.Pad, Reverb: 0.55}
	bell := &audio.Track{Name: "bell", Instrument: audio.Celesta, Volume: 0.55, Reverb: 0.6}
	return audio.Composition{
		Tempo: 60, Bars: 1, Tracks: []*audio.Track{pad, bell},
		Duration: 4 * time.Second, FadeOut: 600 * time.Millisecond,
		Compose: func(s *audio.Sheet, b audio.Bar) {
			s.Chord(pad, 0, 4, []int{50, 57, 62, 66}, 0.45)
			s.Note(bell, 0.25, 1.5, 74, 0.5)
			s.Note(bell, 1.75, 1.5, 78, 0.5)
		},
	}
}

func film(sc *stage3d.Scene, sound *audio.Sound) motion.Timeline {
	return motion.Timeline{
		Width: 1280, Height: 720, FPS: 30, Scale: 2, Duration: 4 * time.Second,
		Background: core.RGB(0x0d1322),
		Tracks: []motion.Track{{Clips: []motion.Clip{{Source: motion.Draw(func(d *core.Drawing, f motion.Frame) {
			w, h := float32(f.Size.Width), float32(f.Size.Height)

			// Soft gradient backdrop behind the 3D viewport.
			d.SetFillGradient(core.CanvasLinear(0, 0, w, h,
				core.GradientStop{Offset: 0, Color: core.RGB(0x0d1322)},
				core.GradientStop{Offset: 0.65, Color: core.RGB(0x182b4d)},
				core.GradientStop{Offset: 1, Color: core.RGB(0x1f3d68)},
			)).FillRect(0, 0, w, h)

			// Left Liquid Glass info card.
			rise := float32(f.Spring(core.SpringConfig{Damping: 14}))
			cardX, cardY := float32(36), float32(72)+24*(1-rise)
			cardW, cardH := float32(252), float32(216)
			d.Save()
			d.SetAlpha(min(rise, 1))
			f.Glass(d, cardX, cardY, cardW, cardH, motion.Glass{
				Dark:         true,
				CornerRadius: 20,
				Tint:         core.RGBA(0x2a4570, 0.22),
			})
			d.SetFillColor(core.RGB(0x7cc8ff)).
				FillText("NSGO STAGE + KILN", cardX+22, cardY+46, core.Font{Size: 11, Weight: core.FontWeightBold})
			d.SetFillColor(core.RGB(0xffffff)).
				FillText("Headless 3D", cardX+22, cardY+92, core.Font{Size: 30, Weight: core.FontWeightBold}).
				FillText("in Go Videos", cardX+22, cardY+128, core.Font{Size: 30, Weight: core.FontWeightBold})
			d.SetFillColor(core.RGBA(0xd8e4f6, 0.85)).
				FillText("Transparent RGBA compositing", cardX+22, cardY+168, core.Font{Size: 13}).
				FillText("driven by Frame time.", cardX+22, cardY+188, core.Font{Size: 13})
			d.Restore()

			// Right 3D model orbiting smoothly over the transparent background.
			az := float32(25 + f.Progress()*360)
			el := float32(18 + 6*math.Sin(f.Progress()*2*math.Pi))
			modelSize := h * 0.92
			sc.Draw(d, f, w*0.44, (h-modelSize)/2, modelSize, modelSize, stage3d.DrawOptions{
				Orbit: &stage3d.Orbit{
					AzimuthDeg:   az,
					ElevationDeg: el,
				},
			})
		})}}}, {Clips: []motion.Clip{{Source: motion.Sound(sound)}}}},
	}
}
