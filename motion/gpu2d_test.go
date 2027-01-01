package motion

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// renderCPU forces a timeline through the CPU rasterizer for GPU-vs-CPU parity checks.
func renderCPU(t *testing.T, tl Timeline, frame int) *image.RGBA {
	t.Helper()
	was := noGPU.Swap(true)
	defer noGPU.Store(was)
	img, err := Still(tl, frame, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// TestGPU2DMatchesRasterizer checks that plain timelines (without pictures
// or effects) automatically render on the GPU and match CPU rasterization
// within antialiasing tolerance.
func TestGPU2DMatchesRasterizer(t *testing.T) {
	needGPU(t)
	tl := Timeline{
		Width: 560, Height: 340, Duration: lasting(1), Scale: 2,
		Background: core.RGB(0xf8f6ff),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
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
		}),
	}

	want := renderCPU(t, tl, 0)
	got, err := Still(tl, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}

	over, most := diff(got, want, 6)
	total := want.Bounds().Dx() * want.Bounds().Dy()
	ratio := float64(over) / float64(total)
	if ratio > 0.015 {
		t.Fatalf("GPU 2D differed from rasterizer on %d/%d pixels (%.2f%%, max channel diff %d)", over, total, ratio*100, most)
	}
}

// TestGPUPlanZeroCPURasterization verifies that a rich plain 2D scene with
// multi-stop gradients, curves, strokes, dashes, rectangular clips, blend modes,
// and pixel images produces zero CPU rasterSegment steps.
func TestGPUPlanZeroCPURasterization(t *testing.T) {
	needGPU(t)
	pix := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for i := 0; i < len(pix.Pix); i += 4 {
		pix.Pix[i], pix.Pix[i+1], pix.Pix[i+2], pix.Pix[i+3] = 0x20, 0xc0, 0x80, 0xff
	}
	tl := Timeline{
		Width: 320, Height: 240, Duration: lasting(1), Scale: 2,
		Background: core.RGB(0x101418),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
			// 3-stop linear gradient background.
			d.SetFillGradient(core.CanvasLinear(0, 0, 160, 120,
				core.GradientStop{Offset: 0, Color: core.RGB(0x0d1322)},
				core.GradientStop{Offset: 0.65, Color: core.RGB(0x182b4d)},
				core.GradientStop{Offset: 1, Color: core.RGB(0x1f3d68)},
			)).FillRect(0, 0, 160, 120)

			// Radial gradient glow with additive blend.
			d.Save().SetComposite(core.CompositeLighter).
				SetFillGradient(core.CanvasRadial(80, 60, 0, 80, 60, 50,
					core.GradientStop{Offset: 0, Color: core.RGBA(0xff60a0, 0.7)},
					core.GradientStop{Offset: 0.5, Color: core.RGBA(0x7b61ff, 0.3)},
					core.GradientStop{Offset: 1, Color: core.RGBA(0x7b61ff, 0)},
				)).BeginPath().Ellipse(80, 60, 50, 50).Fill().Restore()

			// Curved path (StarPath) + dashed stroke inside a rectangular clip.
			d.Save().BeginPath().Rect(10, 10, 140, 100).Clip()
			d.SetFillColor(core.RGB(0x3aa0ff)).FillPath(StarPath(50, 60, 5, 25, 11, 2), core.NonZero)
			d.SetStrokeColor(core.RGB(0xffffff)).SetLineWidth(2).SetLineCap(core.CapRound).
				SetLineDash(6, 4).SetLineDashOffset(1).
				BeginPath().MoveTo(15, 95).QuadTo(80, 75, 145, 95).Stroke()
			d.DrawImageIn(core.ImageSource{Pixels: pix, Version: 1}, 100, 30, 32, 32)
			d.Restore()
		}),
	}

	pics := newPictures(tl.scale(), false)
	fx := newEffects()
	drawings, err := tl.record(0, pics, fx)
	if err != nil {
		t.Fatal(err)
	}
	steps, err := tl.plan(drawings[0], pics.take(1), fx.take())
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) == 0 {
		t.Fatal("expected GPU steps, got none")
	}
	for i, s := range steps {
		if s.kind == stepLayer && s.pic == nil {
			t.Fatalf("step %d fell back to CPU rasterSegment (box=%+v)", i, s.box)
		}
	}
}

// TestGPU2DGradientsMatchRasterizer checks multi-stop linear, radial, and conic
// gradients (including reflect/repeat spread and gradient transforms) against
// the CPU rasterizer.
func TestGPU2DGradientsMatchRasterizer(t *testing.T) {
	needGPU(t)
	tl := Timeline{
		Width: 480, Height: 320, Duration: lasting(1), Scale: 2,
		Background: core.RGB(0x10141c),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
			// 3-stop linear gradient.
			d.SetFillGradient(core.CanvasLinear(10, 10, 110, 70,
				core.GradientStop{Offset: 0, Color: core.RGB(0xff4080)},
				core.GradientStop{Offset: 0.4, Color: core.RGB(0xffe040)},
				core.GradientStop{Offset: 1, Color: core.RGB(0x20c0ff)},
			)).BeginPath().RoundRect(10, 10, 100, 60, 10).Fill()

			// 3-stop radial gradient with alpha fade.
			d.SetFillGradient(core.CanvasRadial(180, 40, 4, 180, 40, 40,
				core.GradientStop{Offset: 0, Color: core.RGBA(0xffffff, 0.9)},
				core.GradientStop{Offset: 0.55, Color: core.RGBA(0x7b61ff, 0.5)},
				core.GradientStop{Offset: 1, Color: core.RGBA(0x7b61ff, 0)},
			)).FillRect(140, 0, 80, 80)

			// Conic gradient on a circle.
			d.SetFillGradient(core.CanvasConic(0.5, 55, 120,
				core.GradientStop{Offset: 0, Color: core.RGB(0xff5e9a)},
				core.GradientStop{Offset: 0.33, Color: core.RGB(0x7b61ff)},
				core.GradientStop{Offset: 0.66, Color: core.RGB(0x3aa0ff)},
				core.GradientStop{Offset: 1, Color: core.RGB(0xff5e9a)},
			)).BeginPath().Ellipse(55, 120, 35, 35).Fill()

			// Multi-stop linear gradient on a curved polygon (StarPath).
			d.SetFillGradient(core.CanvasLinear(120, 85, 220, 155,
				core.GradientStop{Offset: 0, Color: core.RGB(0x2fbf98)},
				core.GradientStop{Offset: 0.5, Color: core.RGB(0x3aa0ff)},
				core.GradientStop{Offset: 1, Color: core.RGB(0xff5e9a)},
			)).FillPath(StarPath(170, 120, 5, 35, 15, 3), core.NonZero)
		}),
	}

	want := renderCPU(t, tl, 0)
	got, err := Still(tl, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	over, most := diff(got, want, 8)
	total := want.Bounds().Dx() * want.Bounds().Dy()
	ratio := float64(over) / float64(total)
	if ratio > 0.015 {
		t.Fatalf("GPU gradients differed from rasterizer on %d/%d pixels (%.2f%%, max diff %d)", over, total, ratio*100, most)
	}
}

// TestGPU2DCurvesStrokesAndDashesMatchRasterizer checks curve flattening,
// non-uniform scaling, stroked polylines (caps/joins), and dashed strokes.
func TestGPU2DCurvesStrokesAndDashesMatchRasterizer(t *testing.T) {
	needGPU(t)
	tl := Timeline{
		Width: 480, Height: 320, Duration: lasting(1), Scale: 2,
		Background: core.RGB(0xf8f6ff),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
			// Morphed curved path (Star -> Circle).
			p := InterpolatePath(0.4, StarPath(50, 45, 5, 32, 14, 2), CirclePath(50, 45, 26))
			d.SetFillColor(core.RGB(0x3aa0ff)).FillPath(p, core.NonZero)

			// PiePath slice.
			d.SetFillColor(core.RGB(0xff5e9a)).FillPath(PiePath(130, 45, 30, -math.Pi/2, math.Pi*0.75, 4), core.NonZero)

			// Non-uniformly scaled rounded rect.
			d.Save().Translate(200, 45).Scale(1.6, 0.7).
				SetFillColor(core.RGB(0x7b61ff)).BeginPath().RoundRect(-18, -18, 36, 36, 6).Fill().Restore()

			// Stroked polyline with round caps and round joins.
			d.SetStrokeColor(core.RGB(0x2fbf98)).SetLineWidth(4).
				SetLineCap(core.CapRound).SetLineJoin(core.JoinRound).
				BeginPath().MoveTo(15, 110).LineTo(45, 92).LineTo(75, 128).LineTo(105, 102).Stroke()

			// Stroked polyline with square caps and miter joins.
			d.SetStrokeColor(core.RGB(0x1d1d2c)).SetLineWidth(3.5).
				SetLineCap(core.CapSquare).SetLineJoin(core.JoinMiter).
				BeginPath().MoveTo(125, 125).LineTo(150, 92).LineTo(175, 125).Stroke()

			// Dashed curved arc stroke.
			d.SetStrokeColor(core.RGB(0xff8020)).SetLineWidth(3).
				SetLineCap(core.CapButt).SetLineDash(8, 5).SetLineDashOffset(2).
				BeginPath().Arc(205, 115, 22, -math.Pi/2, math.Pi, false).Stroke()
		}),
	}

	want := renderCPU(t, tl, 0)
	got, err := Still(tl, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	over, most := diff(got, want, 10)
	total := want.Bounds().Dx() * want.Bounds().Dy()
	ratio := float64(over) / float64(total)
	if ratio > 0.02 {
		t.Fatalf("GPU curves/strokes differed from rasterizer on %d/%d pixels (%.2f%%, max diff %d)", over, total, ratio*100, most)
	}
}

// TestGPUClipBlendRawImageAndTextMatchRasterizer checks GPU scissor clipping,
// blend modes, raw pixel ImageSource compositing (full & cropped), and cached
// GPU text rendering against the CPU rasterizer.
func TestGPUClipBlendRawImageAndTextMatchRasterizer(t *testing.T) {
	needGPU(t)
	// Checkerboard pixel image (red/green/blue/yellow quadrants).
	pix := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			var c color.RGBA
			switch {
			case x < 16 && y < 16:
				c = color.RGBA{255, 0, 0, 255}
			case x >= 16 && y < 16:
				c = color.RGBA{0, 255, 0, 255}
			case x < 16 && y >= 16:
				c = color.RGBA{0, 0, 255, 255}
			default:
				c = color.RGBA{255, 255, 0, 255}
			}
			pix.SetRGBA(x, y, c)
		}
	}
	imgSrc := core.ImageSource{Pixels: pix, Version: 42, Size: core.Size{Width: 32, Height: 32}}

	tl := Timeline{
		Width: 440, Height: 260, Duration: lasting(1), Scale: 2,
		Background: core.RGB(0x10141c),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
			// Rectangular clip scissor over shapes and raw image.
			d.Save().BeginPath().Rect(10, 10, 80, 50).Clip()
			d.SetFillColor(core.RGB(0x7b61ff)).BeginPath().Ellipse(50, 35, 60, 40).Fill()
			d.DrawImageIn(imgSrc, 60, 20, 40, 40)
			d.Restore()

			// Cropped DrawImageFrom (bottom-right yellow quadrant only).
			d.DrawImageFrom(imgSrc, 16, 16, 16, 16, 110, 15, 40, 40)

			// Additive blending (CompositeLighter): red + blue -> magenta.
			d.SetFillColor(core.RGB(0xc00000)).FillRect(165, 15, 36, 36)
			d.Save().SetComposite(core.CompositeLighter).
				SetFillColor(core.RGB(0x0000c0)).FillRect(175, 25, 36, 36).Restore()

			// Direct FillText rendered via GPU text cache.
			d.SetFillColor(core.RGB(0xffffff)).SetTextAlign(core.TextAlignCenter).
				FillText("GPU Stage", 110, 105, core.Font{Size: 22, Weight: core.FontWeightBold})
		}),
	}

	want := renderCPU(t, tl, 0)
	got, err := Still(tl, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	over, most := diff(got, want, 10)
	total := want.Bounds().Dx() * want.Bounds().Dy()
	ratio := float64(over) / float64(total)
	if ratio > 0.02 {
		t.Fatalf("GPU clip/blend/image/text differed from rasterizer on %d/%d pixels (%.2f%%, max diff %d)", over, total, ratio*100, most)
	}

	// Verify additive overlap pixel directly (at scale 2, user (185, 35) -> pixel (370, 70)).
	mag := got.RGBAAt(370, 70)
	if mag.R < 180 || mag.B < 180 || mag.G > 10 {
		t.Errorf("additive overlap pixel = %v, want magenta (~192, 0, 192)", mag)
	}
	// Verify cropped quadrant pixel directly (at scale 2, user (130, 35) -> pixel (260, 70)).
	yel := got.RGBAAt(260, 70)
	if yel.R < 240 || yel.G < 240 || yel.B > 10 {
		t.Errorf("cropped quadrant pixel = %v, want yellow", yel)
	}
	// Verify scissor clip kept pixels outside (10..90, 10..60) dark background.
	out := got.RGBAAt(186, 70) // user x=93, outside clip x=90
	if out.R > 30 || out.G > 35 || out.B > 45 {
		t.Errorf("outside clip pixel = %v, want background", out)
	}
}
