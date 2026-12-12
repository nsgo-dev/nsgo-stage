package motion

import (
	"image"
	"image/color"
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestBackdropBlur(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 160, Height: 120, Frames: 1,
		Background: core.RGB(0x000000),
		Draw: func(d *core.Drawing, f Frame) {
			// Left half red, right half blue.
			d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 80, 120)
			d.SetFillColor(core.RGB(0x0000ff)).FillRect(80, 0, 80, 120)
			// Backdrop blur across the seam with rounded corners.
			f.BackdropBlur(d, 40, 20, 80, 80, BackdropBlur{
				Radius:       10,
				CornerRadius: 20,
			})
			// Foreground green square on top must stay sharp.
			d.SetFillColor(core.RGB(0x00ff00)).FillRect(74, 54, 12, 12)
		},
	}
	img, err := Still(comp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}

	// Outside the blur region: pure red on left, pure blue on right.
	left := img.RGBAAt(10, 60)
	if left.R < 240 || left.B > 10 {
		t.Fatalf("outside left = %v, want pure red", left)
	}
	right := img.RGBAAt(150, 60)
	if right.B < 240 || right.R > 10 {
		t.Fatalf("outside right = %v, want pure blue", right)
	}

	// Inside the blur region near the seam (above the green square): red and blue blended.
	seam := img.RGBAAt(80, 40)
	if seam.R < 60 || seam.B < 60 {
		t.Fatalf("blurred seam = %v, want red and blue blended", seam)
	}

	// Top-left corner of the rounded rect (41, 21) is outside the 20px corner radius: stays pure red.
	corner := img.RGBAAt(41, 21)
	if corner.R < 240 || corner.B > 10 {
		t.Fatalf("outside rounded corner = %v, want pure red", corner)
	}

	// Foreground green square drawn after BackdropBlur must remain sharp green.
	fg := img.RGBAAt(80, 60)
	if fg.G < 240 || fg.R > 15 || fg.B > 15 {
		t.Fatalf("foreground over blur = %v, want sharp green", fg)
	}
}

func TestBackdropBlurTintAndFilters(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 120, Height: 120, Frames: 1,
		Background: core.RGB(0xff2020),
		Draw: func(d *core.Drawing, f Frame) {
			// Grayscale filter over bright red should turn it neutral gray.
			f.BackdropBlur(d, 20, 20, 80, 80, BackdropBlur{
				Radius:  4,
				Filters: []core.Filter{core.Grayscale(1)},
			})
		},
	}
	img, err := Still(comp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	in := img.RGBAAt(60, 60)
	if absDiff(in.R, in.G) > 5 || absDiff(in.G, in.B) > 5 {
		t.Fatalf("grayscale backdrop pixel = %v, want neutral gray", in)
	}
	out := img.RGBAAt(5, 5)
	if out.R < 240 || out.G > 50 {
		t.Fatalf("outside pixel = %v, want original red", out)
	}
}

func TestBackdropBlurLargeRadius(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 200, Height: 120, Frames: 1, Scale: 2,
		Background: core.RGB(0x000000),
		Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, 50, 60)
			d.SetFillColor(core.RGB(0x000000)).FillRect(50, 0, 50, 60)
			// 24pt at scale 2 = 48px sigma, exercising multi-pass blur.
			f.BackdropBlur(d, 10, 10, 80, 40, BackdropBlur{
				Radius:       24,
				CornerRadius: 8,
				Tint:         core.RGBA(0x3366ff, 0.25),
			})
		},
	}
	img, err := Still(comp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// At the seam (x=100 px, y=60 px), white+black blurred + blue tint should be mid-gray shifted toward blue.
	c := img.RGBAAt(100, 60)
	if c.B <= c.R {
		t.Fatalf("tinted large blur center = %v, want blue > red", c)
	}
	if c.R < 60 || c.R > 210 {
		t.Fatalf("tinted large blur center = %v, want blended mid-tone", c)
	}
}

func TestGlass(t *testing.T) {
	needRenderer(t)
	renderGlass := func(g Glass) *image.RGBA {
		t.Helper()
		comp := Composition{
			Width: 200, Height: 160, Frames: 1,
			Background: core.RGB(0x204080),
			Draw: func(d *core.Drawing, f Frame) {
				// High-contrast vertical stripes behind the glass.
				d.SetFillColor(core.RGB(0xf05030)).FillRect(0, 0, 100, 160)
				d.SetFillColor(core.RGB(0x2080f0)).FillRect(100, 0, 100, 160)
				f.Glass(d, 30, 20, 140, 120, g)
			},
		}
		img, err := Still(comp, 0, Options{})
		if err != nil {
			t.Fatal(err)
		}
		return img
	}

	light := renderGlass(Glass{Effect: core.GlassRegular, CornerRadius: 24})
	dark := renderGlass(Glass{Effect: core.GlassRegular, Dark: true, CornerRadius: 24})
	clearGlass := renderGlass(Glass{Effect: core.GlassClear, CornerRadius: 24})

	// Light regular glass lifts luminance more than dark regular glass.
	lC := light.RGBAAt(100, 80)
	dC := dark.RGBAAt(100, 80)
	cC := clearGlass.RGBAAt(100, 80)
	lLum := luminance(lC)
	dLum := luminance(dC)
	if lLum <= dLum+20 {
		t.Fatalf("light glass (%v, lum=%.1f) should be brighter than dark glass (%v, lum=%.1f)", lC, lLum, dC, dLum)
	}
	// Clear glass should also differ from light regular glass (less lifted floor).
	if absDiff(lC.R, cC.R) < 10 && absDiff(lC.G, cC.G) < 10 && absDiff(lC.B, cC.B) < 10 {
		t.Fatalf("clear glass (%v) unexpectedly identical to light regular glass (%v)", cC, lC)
	}

	// Corner outside the 24px radius should stay the original orange-red backdrop.
	outside := light.RGBAAt(31, 21)
	if outside.R < 220 || outside.B > 70 {
		t.Fatalf("outside glass rounded corner = %v, want original backdrop", outside)
	}
}

func TestDraw3DPerspective(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 200, Height: 200, Frames: 1,
		Background: core.RGB(0x000000),
		Draw: func(d *core.Drawing, f Frame) {
			card := f.Picture(100, 100, func(d *core.Drawing) {
				d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, 100, 100)
			})
			f.Draw3D(d, card, 50, 50, 100, 100, Draw3DOptions{
				Transform: core.Transform{
					Perspective: 300,
					RotateY:     45,
				},
			})
		},
	}
	img, err := Still(comp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}

	// Measure the vertical white span on the left side vs right side of the rotated card.
	// With perspective + RotateY(45), one side is closer (taller) and the other is farther (shorter).
	colHeight := func(x int) int {
		h := 0
		for y := range img.Bounds().Dy() {
			if img.RGBAAt(x, y).R > 128 {
				h++
			}
		}
		return h
	}
	leftH := colHeight(75)
	rightH := colHeight(125)
	if leftH == 0 || rightH == 0 {
		t.Fatalf("rotated 3D card missing pixels: leftH=%d rightH=%d", leftH, rightH)
	}
	if math.Abs(float64(leftH-rightH)) < 10 {
		t.Fatalf("expected perspective foreshortening: leftH=%d, rightH=%d", leftH, rightH)
	}
}

func TestDraw3DBackfaceHidden(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 100, Height: 100, Frames: 1,
		Background: core.RGB(0x102030),
		Draw: func(d *core.Drawing, f Frame) {
			card := f.Picture(60, 60, func(d *core.Drawing) {
				d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 60, 60)
			})
			f.Draw3D(d, card, 20, 20, 60, 60, Draw3DOptions{
				Transform: core.Transform{
					Perspective: 500,
					RotateY:     180,
				},
				BackfaceHidden: true,
			})
		},
	}
	img, err := Still(comp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := img.RGBAAt(50, 50)
	if c.R > 30 || c.G < 20 || c.B < 35 {
		t.Fatalf("backface-hidden 3D card should not draw, got center %v", c)
	}
}

func TestDraw3DRawImage(t *testing.T) {
	needRenderer(t)
	src := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for y := range 40 {
		for x := range 40 {
			src.SetRGBA(x, y, color.RGBA{R: 0x20, G: 0xe0, B: 0x40, A: 0xff})
		}
	}
	comp := Composition{
		Width: 120, Height: 120, Frames: 1,
		Background: core.RGB(0x000000),
		Draw: func(d *core.Drawing, f Frame) {
			f.Draw3D(d, core.ImageSource{Pixels: src, Size: core.Size{Width: 60, Height: 60}}, 30, 30, 0, 0, Draw3DOptions{
				Transform: core.Transform{
					Perspective: 400,
					RotateX:     25,
				},
			})
		},
	}
	img, err := Still(comp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := img.RGBAAt(60, 60)
	if c.G < 200 || c.R > 60 {
		t.Fatalf("raw image Draw3D center = %v, want green", c)
	}
}

func TestEffectsMotionBlurAndTransform(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 160, Height: 120, Frames: 10,
		Background: core.RGB(0x101828),
		MotionBlur: MotionBlur{Samples: 3},
		Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0xff4040)).FillRect(0, 0, 80, 120)
			d.SetFillColor(core.RGB(0x4080ff)).FillRect(80, 0, 80, 120)

			// Transformed & semi-transparent glass.
			d.Save().Translate(20, 15).SetAlpha(0.85)
			f.Glass(d, 0, 0, 120, 90, Glass{Effect: core.GlassRegular, CornerRadius: 16})
			d.Restore()

			// Rotating 3D card with motion blur.
			angle := float32(f.Interpolate([]float64{0, 9}, []float64{-30, 30}))
			card := f.Picture(60, 40, func(d *core.Drawing) {
				d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, 60, 40)
			})
			f.Draw3D(d, card, 50, 40, 60, 40, Draw3DOptions{
				Transform: core.Transform{Perspective: 500, RotateY: angle},
			})
		},
	}
	img, err := Still(comp, 5, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// Center of the white 3D card should be bright.
	c := img.RGBAAt(80, 60)
	if c.R < 200 || c.G < 200 || c.B < 200 {
		t.Fatalf("motion-blurred 3D card center = %v, want bright white", c)
	}
}

func TestEffectsSoftwareFallback(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 120, Height: 120, Frames: 1,
		Background: core.RGB(0x000000),
		Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 60, 120)
			d.SetFillColor(core.RGB(0x0000ff)).FillRect(60, 0, 60, 120)
			f.BackdropBlur(d, 20, 10, 80, 40, BackdropBlur{Radius: 6, CornerRadius: 8})
			f.Glass(d, 20, 60, 80, 45, Glass{Effect: core.GlassRegular, CornerRadius: 12})
			card := f.Picture(40, 20, func(d *core.Drawing) {
				d.SetFillColor(core.RGB(0x00ff00)).FillRect(0, 0, 40, 20)
			})
			f.Draw3D(d, card, 40, 50, 40, 20, Draw3DOptions{
				Transform: core.Transform{Perspective: 400, RotateY: 20},
			})
		},
	}
	pics := newPictures(1, false)
	fx := newEffects()
	drawings, err := comp.record(0, pics, fx)
	if err != nil {
		t.Fatal(err)
	}
	_, clear := comp.clearColor()
	sw, err := newCompositor(comp.Width, comp.Height, 1, clear, true)
	if err != nil {
		t.Fatal(err)
	}
	defer sw.close()

	steps, err := comp.plan(drawings[0], pics.take(1), fx.take())
	if err != nil {
		t.Fatal(err)
	}
	img, err := sw.composite([][]step{steps})
	if err != nil {
		t.Fatal(err)
	}
	// Blurred seam at (60, 30) should blend red and blue.
	seam := img.RGBAAt(60, 30)
	if seam.R < 50 || seam.B < 50 {
		t.Fatalf("software fallback blur seam = %v, want red+blue blend", seam)
	}
	// Green 3D card at center (60, 60) should be green.
	center := img.RGBAAt(60, 60)
	if center.G < 200 {
		t.Fatalf("software fallback 3D card center = %v, want green", center)
	}
}

func absDiff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func luminance(c color.RGBA) float64 {
	return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
}

func TestEffectsRotated(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 160, Height: 160, Frames: 1,
		Background: core.RGB(0x000000),
		Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 80, 160)
			d.SetFillColor(core.RGB(0x0000ff)).FillRect(80, 0, 80, 160)
			d.Save().Translate(80, 80).Rotate(float32(math.Pi / 6))
			f.Glass(d, -40, -30, 80, 60, Glass{Effect: core.GlassRegular, CornerRadius: 12})
			d.Restore()
		},
	}
	img, err := Still(comp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// Center of the rotated glass over the red/blue seam should be lifted & blended.
	c := img.RGBAAt(80, 80)
	if c.R < 100 || c.B < 100 || c.G < 80 {
		t.Fatalf("rotated glass center = %v, want lifted blended glass color", c)
	}
	// Far corner must remain untouched pure red.
	corner := img.RGBAAt(5, 5)
	if corner.R < 240 || corner.B > 10 {
		t.Fatalf("far corner = %v, want pure red", corner)
	}
}

func TestPlayerWithEffects(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 120, Height: 80, FPS: 10, Frames: 5,
		Background: core.RGB(0x203040),
		Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0xff4040)).FillRect(0, 0, 60, 80)
			f.BackdropBlur(d, 20, 15, 80, 50, BackdropBlur{Radius: 6, CornerRadius: 10})
		},
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p := NewPlayer(cx, comp)
		c := p.Canvas()
		c.TestID = "fx-preview"
		c.Class = "w-[240px] h-[160px]"
		return c
	})
	app.Advance(0)
	v := app.Find("fx-preview")
	if v.Drawing == nil || len(v.Drawing.Images) == 0 || v.Drawing.Images[0].Pixels == nil {
		t.Fatal("player preview with effects did not composite into an image")
	}
}

func TestGlassAndBackdropBlurInsideTransition(t *testing.T) {
	needRenderer(t)
	s := Series{
		Scenes: []Scene{
			{
				Frames: 10,
				Draw: func(d *core.Drawing, f Frame) {
					f.Glass(d, 20, 20, 60, 40, Glass{
						Effect:       core.GlassRegular,
						CornerRadius: 12,
						Tint:         core.RGBA(0xffffff, 0.3),
					})
					f.BackdropBlur(d, 100, 20, 60, 40, BackdropBlur{
						Radius:       8,
						CornerRadius: 12,
					})
				},
			},
			{
				Frames: 10,
				Draw:   func(d *core.Drawing, f Frame) {},
			},
		},
		Transitions: []Transition{
			{Frames: 6, Timing: LinearTiming(), Present: BlurFade(6)},
		},
	}
	comp := Composition{
		Width: 180, Height: 80, Frames: s.Frames(),
		Background: core.RGB(0xf8f0ff),
		Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0xf8f0ff)).FillRect(0, 0, 180, 80)
			s.Draw(d, f)
		},
	}
	// Frame 2 is before the transition; frame 5 is near the start of the transition.
	before, err := Still(comp, 2, Options{})
	if err != nil {
		t.Fatal(err)
	}
	during, err := Still(comp, 5, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// Glass pill center (50, 40) must remain bright during the transition rather
	// than sampling transparent black from the offscreen transition target.
	bg := before.RGBAAt(50, 40)
	dg := during.RGBAAt(50, 40)
	if dg.R < 220 || dg.G < 220 || dg.B < 220 {
		t.Fatalf("glass during transition = %v (before = %v), want bright glass without darkening", dg, bg)
	}
	// BackdropBlur center (130, 40) must likewise sample the bright parent backdrop.
	db := during.RGBAAt(130, 40)
	if db.R < 220 || db.G < 220 || db.B < 220 {
		t.Fatalf("backdrop blur during transition = %v, want bright parent backdrop", db)
	}
}

// TestCanvasShader checks that NSGo canvas shaders render inside a frame,
// under the drawing's transform, with uniforms a frame sets from its time.
func TestCanvasShader(t *testing.T) {
	needRenderer(t)
	kage := core.MustCompileShader(`package main

var Level float

func Fragment(dst vec4, pos vec2) vec4 {
	return vec4(0, Level, 0, 1)
}
`)
	wgsl, err := core.CompileWGSL(`fn shade(uv: vec2f) -> vec4f { return vec4f(uv.x, 0.0, 1.0, 1.0); }`)
	if err != nil {
		t.Fatal(err)
	}
	comp := Composition{
		Width: 80, Height: 40, Frames: 5,
		Background: core.RGB(0xff0000),
		Draw: func(d *core.Drawing, f Frame) {
			d.Save().Translate(10, 0)
			d.DrawShader(kage.Paint(core.Uniforms{"Level": f.Progress()}), 0, 0, 20, 40)
			d.Restore()
			d.DrawShader(wgsl.Paint(nil), 40, 0, 40, 40)
		},
	}
	var first, mid *image.RGBA
	for _, i := range []int{0, 2, 2} {
		img, err := Still(comp, i, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if c := at(img, 5, 20); c != (color.RGBA{255, 0, 0, 255}) {
			t.Errorf("frame %d: outside = %v, want the red background", i, c)
		}
		switch {
		case i == 0:
			first = img
		case mid == nil:
			mid = img
		case !slices.Equal(img.Pix, mid.Pix):
			t.Error("frame 2 rendered twice differs")
		}
	}
	if c := at(first, 20, 20); c != (color.RGBA{0, 0, 0, 255}) {
		t.Errorf("frame 0: Kage = %v, want black", c)
	}
	if c := at(mid, 20, 20); c.R != 0 || !near8(c.G, 128) || c.B != 0 {
		t.Errorf("frame 2: Kage = %v, want half green", c)
	}
	left, right := at(mid, 42, 20), at(mid, 77, 20)
	if left.B != 255 || right.B != 255 || left.R >= 20 || right.R <= 235 {
		t.Errorf("WGSL = %v to %v, want blue with red rising from 0 to 255", left, right)
	}
}
