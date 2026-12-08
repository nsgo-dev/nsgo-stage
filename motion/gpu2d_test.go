package motion

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// TestGPU2DMatchesRasterizer checks that GPU-accelerated 2D shapes (rects,
// rounded rects, ellipses, strokes, linear gradients and filled polygons) match
// Core Graphics rasterization within antialiasing tolerance.
func TestGPU2DMatchesRasterizer(t *testing.T) {
	needGPU(t)
	drawShapes := func(d *core.Drawing, f Frame) {
		// Solid rect and rounded rect.
		d.SetFillColor(core.RGB(0x7b61ff)).FillRect(10, 10, 60, 40)
		d.SetFillColor(core.RGBA(0xff5e9a, 0.7)).BeginPath().RoundRect(80, 12, 70, 36, 12).Fill()

		// Linear gradient rounded rect.
		d.SetFillGradient(core.CanvasLinear(10, 60, 150, 100,
			core.GradientStop{Offset: 0, Color: core.RGB(0x3aa0ff)},
			core.GradientStop{Offset: 1, Color: core.RGB(0x2fbf98)})).
			BeginPath().RoundRect(10, 60, 140, 36, 10).Fill()

		// Filled and stroked ellipses.
		d.SetFillColor(core.RGB(0xffb020)).BeginPath().Ellipse(45, 130, 30, 18).Fill()
		d.SetStrokeColor(core.RGB(0x1d1d2c)).SetLineWidth(3).BeginPath().Ellipse(120, 130, 24, 24).Stroke()

		// Rotated stroked rounded rect.
		d.Save().Translate(200, 50).Rotate(0.35).SetAlpha(0.85).
			SetStrokeColor(core.RGB(0x7b61ff)).SetLineWidth(2.5).
			BeginPath().RoundRect(-25, -15, 50, 30, 6).Stroke().Restore()

		// Filled concave polygon (ribbon-like wave) with linear gradient.
		d.SetFillGradient(core.CanvasLinear(170, 0, 270, 0,
			core.GradientStop{Offset: 0, Color: core.RGB(0xff5e9a)},
			core.GradientStop{Offset: 1, Color: core.RGB(0x3aa0ff)})).
			BeginPath().MoveTo(170, 100)
		for i := 1; i <= 12; i++ {
			x := 170 + float32(i)*8
			y := 100 + 8*float32(math.Sin(float64(i)*0.6))
			d.LineTo(x, y)
		}
		for i := 12; i >= 0; i-- {
			x := 170 + float32(i)*8
			y := 122 + 8*float32(math.Sin(float64(i)*0.6))
			d.LineTo(x, y)
		}
		d.ClosePath().Fill()
	}

	// Render directly via rasterizer (no pictures/effects).
	directComp := Composition{
		Width: 560, Height: 340, Frames: 1, Scale: 2,
		Background: core.RGB(0xf8f6ff),
		Draw:       drawShapes,
	}
	want, err := Still(directComp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}

	// Render through the GPU compositor by including a 1x1 transparent picture.
	gpuComp := Composition{
		Width: 560, Height: 340, Frames: 1, Scale: 2,
		Background: core.RGB(0xf8f6ff),
		Draw: func(d *core.Drawing, f Frame) {
			d.DrawImage(f.Picture(1, 1, func(*core.Drawing) {}), 0, 0)
			drawShapes(d, f)
		},
	}
	got, err := Still(gpuComp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}

	// Compare: almost all interior pixels must match closely; only sub-pixel AA
	// edges may differ slightly between GPU analytic SDF/feather and Core Graphics.
	over, most := diff(got, want, 6)
	total := want.Bounds().Dx() * want.Bounds().Dy()
	ratio := float64(over) / float64(total)
	if ratio > 0.015 {
		t.Fatalf("GPU 2D differed from rasterizer on %d/%d pixels (%.2f%%, max channel diff %d)", over, total, ratio*100, most)
	}
}
