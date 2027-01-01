// Command layers renders six seconds of what Frame.Layer does to a group of
// drawings to dist/layers.mp4, or the path given: a title blurring into focus
// with a glow, waves seen through letters, and cards uncovered by a soft edge
// under a light leak.
package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	path := "dist/layers.mp4"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	err := motion.Video(context.Background(), film(), path, motion.Options{
		Progress: motion.ProgressBar(os.Stdout),
	})
	if err != nil {
		fmt.Println()
		log.Fatal(err)
	}
}

var bold = core.Font{Size: 96, Weight: core.FontWeightBold}

// film is the timeline: three clips of two seconds that fade into each other.
// Each enters before its cut, so it starts a little in to move from its first
// frame.
func film() motion.Timeline {
	fade := motion.Transition{Duration: 400 * time.Millisecond}
	clip := func(draw motion.Draw) motion.Clip {
		return motion.Clip{Source: draw, Duration: 2 * time.Second, In: fade.Duration / 2, Enter: fade}
	}
	return motion.Timeline{
		Width: 1280, Height: 720, FPS: 30, Scale: 2,
		Background: core.RGB(0x0c0f1a),
		Tracks: []motion.Track{{Clips: motion.InOrder(
			motion.Clip{Source: motion.Draw(focus), Duration: 2 * time.Second}, clip(letters), clip(cards),
		)}},
	}
}

// focus blurs a title into focus as it fades in, then lets it glow.
func focus(d *core.Drawing, f motion.Frame) {
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	in := float32(f.Interpolate([]float64{0, 30}, []float64{0, 1}, motion.Interpolation{
		Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeOut},
	}))
	glow := float32(f.Interpolate([]float64{25, 40, 60}, []float64{0, 1, 0.6}))
	d.SetAlpha(in)
	f.Layer(d, motion.LayerOptions{
		Blur: 24 * (1 - in),
		Glow: motion.Glow{Radius: 14, Strength: glow, Color: core.RGB(0x4d7dff)},
	}, func(d *core.Drawing) {
		d.SetTextAlign(core.TextAlignCenter).SetFillColor(core.RGB(0xffffff)).FillText("In focus", w/2, h/2+30, bold)
	})
}

// letters shows moving waves through the luminance of a word.
func letters(d *core.Drawing, f motion.Frame) {
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	f.Layer(d, motion.LayerOptions{
		MaskBy: motion.MaskLuminance,
		Mask: func(d *core.Drawing) {
			font := bold
			font.Size = 170
			d.SetTextAlign(core.TextAlignCenter).SetFillColor(core.RGB(0xffffff)).FillText("OCEAN", w/2, h/2+60, font)
		},
	}, func(d *core.Drawing) {
		d.SetFillColor(core.RGB(0xbfe9ff)).FillRect(0, 0, w, h)
		for i, c := range []core.Color{core.RGB(0x5cc4f2), core.RGB(0x2388d9), core.RGB(0x1450a3)} {
			y := h/2 - 45 + float32(i)*42
			d.BeginPath().MoveTo(0, h)
			for x := float32(0); x <= w; x += 8 {
				d.LineTo(x, y+12*float32(math.Sin(float64(x)/50+f.Seconds()*3+float64(i)*2)))
			}
			d.LineTo(w, h).ClosePath().SetFillColor(c).Fill()
		}
	})
}

// cards uncovers two overlapping cards, which share one shadow, by a soft edge
// moving across, and screens a blurred light over them.
func cards(d *core.Drawing, f motion.Frame) {
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	d.SetFillColor(core.RGB(0x2a3350)).FillRect(0, 0, w, h)
	edge := float32(f.Interpolate([]float64{5, 45}, []float64{-160, float64(w)}))
	d.Save().SetShadow(core.RGBA(0x000000, 0.6), 0, 14, 40)
	f.Layer(d, motion.LayerOptions{Mask: func(d *core.Drawing) {
		d.SetFillGradient(core.CanvasLinear(edge, 0, edge+160, 0,
			core.GradientStop{Offset: 0, Color: core.RGB(0xffffff)},
			core.GradientStop{Offset: 1, Color: core.RGBA(0xffffff, 0)})).FillRect(0, 0, w, h)
	}}, func(d *core.Drawing) {
		d.SetFillColor(core.RGB(0xf2f4fb)).BeginPath().RoundRect(130, 90, 240, 150, 22).Fill()
		d.SetFillColor(core.RGB(0xff6b57)).BeginPath().RoundRect(290, 140, 220, 140, 22).Fill()
	})
	d.Restore()
	d.SetComposite(core.CompositeScreen).SetAlpha(0.7)
	f.Layer(d, motion.LayerOptions{Blur: 50}, func(d *core.Drawing) {
		x := float32(f.Interpolate([]float64{0, 69}, []float64{-60, float64(w) + 60}))
		d.SetFillColor(core.RGB(0xffa24a)).BeginPath().Ellipse(x, 40, 90, 170).Fill()
	})
}
