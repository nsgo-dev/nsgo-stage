// Command grade renders seven seconds of one landscape in different color to
// dist/grade.mp4, or the path given: before and after a warm film look, parted
// by a line moving across, then the look turning into night and back to day.
package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	path := "dist/grade.mp4"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	tl, err := film()
	if err != nil {
		log.Fatal(err)
	}
	// Grain takes more bits than a clean picture does.
	err = motion.Video(context.Background(), tl, path, motion.Options{
		Quality: 90, Progress: motion.ProgressBar(os.Stdout),
	})
	if err != nil {
		fmt.Println()
		log.Fatal(err)
	}
}

// film is the timeline.
func film() (motion.Timeline, error) {
	lut, err := motion.ParseCube(printLUT())
	if err != nil {
		return motion.Timeline{}, err
	}
	grain := motion.Grain{Strength: 0.02}
	warm := motion.Grade{
		Exposure: 0.1, Temperature: 18, Tint: 3,
		Lift: [3]float32{-0.02, 0, 0.03}, Gain: [3]float32{0.04, 0, -0.04},
		Saturation: 0.1, LUT: lut, LUTStrength: 0.8,
		Vignette: motion.Vignette{Strength: 0.5, Start: 0.3}, Grain: grain,
	}
	night := motion.Grade{
		Exposure: -1.7, Temperature: -70,
		Gamma: [3]float32{-0.15, -0.05, 0.1}, Contrast: 0.15, Saturation: -0.35,
		Vignette: motion.Vignette{Strength: 0.7, Start: 0.2}, Grain: grain,
	}
	return motion.Timeline{
		Width: 1280, Height: 720, FPS: 30, Scale: 2, Duration: 7 * time.Second,
		Tracks: []motion.Track{{Clips: []motion.Clip{{Source: motion.Draw(func(d *core.Drawing, f motion.Frame) {
			w, h := float32(f.Size.Width), float32(f.Size.Height)
			ease := motion.Interpolation{Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeInOut}}
			landscape(d, f)
			// Left of the line is as drawn, right of it is graded.
			x := float32(f.Interpolate([]float64{10, 55, 70, 95}, []float64{float64(w), float64(w) / 2, float64(w) / 2, 0}, ease))
			look := motion.InterpolateGrade(f.Interpolate([]float64{100, 135}, []float64{0, 1}, ease), warm, night)
			look = motion.InterpolateGrade(f.Interpolate([]float64{165, 200}, []float64{0, 1}, ease), look, motion.Grade{})
			if x < w {
				d.Save().BeginPath().Rect(x, 0, w-x, h).Clip()
				f.Layer(d, motion.LayerOptions{Grade: look}, func(d *core.Drawing) { landscape(d, f) })
				d.Restore()
			}
			if x > 0 && x < w {
				d.SetFillColor(core.RGB(0xffffff)).FillRect(x-1, 0, 2, h)
				label(d, "Before", x-14, 34, core.TextAlignRight)
				label(d, "After", x+14, 34, core.TextAlignLeft)
			}
		})}}}},
	}, nil
}

func label(d *core.Drawing, text string, x, y float32, align core.TextAlign) {
	d.SetTextAlign(align).SetFillColor(core.RGB(0xffffff)).FillText(text, x, y, core.Font{Size: 20, Weight: core.FontWeightBold})
}

// landscape draws hills behind a lake under a low sun, in plain colors.
func landscape(d *core.Drawing, f motion.Frame) {
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	d.SetFillGradient(core.CanvasLinear(0, 0, 0, 230,
		core.GradientStop{Offset: 0, Color: core.RGB(0x5f93c4)},
		core.GradientStop{Offset: 1, Color: core.RGB(0xf0e2cc)})).FillRect(0, 0, w, h)
	sun := w*0.68 + float32(f.Exact)*0.1
	d.SetFillGradient(core.CanvasRadial(sun, 150, 0, sun, 150, 170,
		core.GradientStop{Offset: 0, Color: core.RGBA(0xfff6d8, 0.9)},
		core.GradientStop{Offset: 1, Color: core.RGBA(0xfff6d8, 0)})).FillRect(0, 0, w, h)
	d.SetFillColor(core.RGB(0xfffbee)).BeginPath().Arc(sun, 150, 20, 0, 7, false).Fill()
	for i, c := range []core.Color{core.RGB(0x9fb2bd), core.RGB(0x6f9187), core.RGB(0x4d7a4c)} {
		n := float64(i)
		d.BeginPath().MoveTo(0, h)
		for x := float32(0); x <= w; x += 4 {
			at := float64(x)/(110-18*n) + 2.1*n
			d.LineTo(x, 190+float32(n)*24-float32((26-5*n)*(math.Sin(at)+0.4*math.Sin(2.3*at+n))))
		}
		d.LineTo(w, h).ClosePath().SetFillColor(c).Fill()
	}
	d.SetFillGradient(core.CanvasLinear(0, 262, 0, h,
		core.GradientStop{Offset: 0, Color: core.RGB(0xc9d3cf)},
		core.GradientStop{Offset: 1, Color: core.RGB(0x3f6f92)})).FillRect(0, 262, w, h-262)
	for i := range 14 {
		y := 270 + float32(i*i)*0.45
		half := 10 + 5*float32(i) + 6*float32(math.Sin(f.Seconds()*2+float64(i)*1.7))
		d.SetFillColor(core.RGBA(0xfff6d8, 0.55-0.03*float32(i))).FillRect(sun-half, y, 2*half, 1+float32(i)*0.15)
	}
	// A red cabin with a lit window.
	d.SetFillColor(core.RGB(0xb23a2e)).FillRect(118, 226, 64, 36)
	d.SetFillColor(core.RGB(0x4a3530)).BeginPath().MoveTo(110, 228).LineTo(150, 200).LineTo(190, 228).ClosePath().Fill()
	d.SetFillColor(core.RGB(0xffe08a)).FillRect(134, 238, 13, 13)
	d.SetFillColor(core.RGB(0x6b2a22)).FillRect(158, 238, 12, 24)
}

// printLUT returns a .cube file with the soft contrast of a film print, its
// shadows leaning to teal and its highlights to orange. A file from a grading
// tool parses the same.
func printLUT() []byte {
	const size = 17
	var out strings.Builder
	fmt.Fprintf(&out, "TITLE \"Print\"\nLUT_3D_SIZE %d\n", size)
	for i := range size * size * size {
		c := [3]float64{float64(i%size) / (size - 1), float64(i/size%size) / (size - 1), float64(i/size/size) / (size - 1)}
		luma := 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
		for k, lean := range [3]float64{0.05, 0, -0.05} {
			v := 0.02 + 0.96*c[k]
			v += 0.35 * (v*v*(3-2*v) - v)
			fmt.Fprintf(&out, "%.6f ", min(max(v+lean*(2*luma-1), 0), 1))
		}
		out.WriteString("\n")
	}
	return []byte(out.String())
}
