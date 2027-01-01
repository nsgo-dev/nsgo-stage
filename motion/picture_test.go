package motion

import (
	"context"
	"errors"
	"image"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// needGPU skips where no GPU composites pictures.
func needGPU(t *testing.T) {
	t.Helper()
	needRenderer(t)
	c, err := newCompositor(4, 4, 1, 0, false)
	if errors.Is(err, gpu.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	c.close()
}

// scene draws a backdrop, a glow, cards with shadows rising in and text
// moving over them, as pictures or drawn directly, so that the two can be
// compared.
func scene(pictures bool) func(d *core.Drawing, f Frame) {
	picture := func(d *core.Drawing, f Frame, x, y, w, h float32, draw func(d *core.Drawing)) {
		if pictures {
			d.DrawImage(f.Picture(w, h, draw), x, y)
			return
		}
		d.Save().Translate(x, y)
		draw(d)
		d.Restore()
	}
	return func(d *core.Drawing, f Frame) {
		w, h := float32(f.Size.Width), float32(f.Size.Height)
		picture(d, f, 0, 0, w, h, func(d *core.Drawing) {
			d.SetFillGradient(core.CanvasLinear(0, 0, 0, h,
				core.GradientStop{Offset: 0, Color: core.RGB(0xf8f6ff)},
				core.GradientStop{Offset: 1, Color: core.RGB(0xffe0ee)})).FillRect(0, 0, w, h)
		})
		// A white glow tinted pink, drifting by fractions of a point.
		gx := 60 + 7.3*float32(math.Sin(f.Seconds()))
		if pictures {
			glow := f.Picture(80, 80, func(d *core.Drawing) {
				d.SetFillGradient(core.CanvasRadial(40, 40, 0, 40, 40, 40,
					core.GradientStop{Offset: 0, Color: core.RGBA(0xffffff, 0.55)},
					core.GradientStop{Offset: 1, Color: core.RGBA(0xffffff, 0)})).FillRect(0, 0, 80, 80)
			})
			d.DrawTintedImage(glow, core.RGB(0xff5e9a), gx-40, 30)
		} else {
			d.SetFillGradient(core.CanvasRadial(gx, 70, 0, gx, 70, 40,
				core.GradientStop{Offset: 0, Color: core.RGBA(0xff5e9a, 0.55)},
				core.GradientStop{Offset: 1, Color: core.RGBA(0xff5e9a, 0)})).FillRect(gx-40, 30, 80, 80)
		}
		// Cards rising in as they fade, and a card with a shadow
		// drifting by fractions of a point; a picture fades as one, so
		// only cards that do not cover themselves fade alike drawn
		// directly.
		for i := range 2 {
			a := float32(f.Interpolate([]float64{float64(4 * i), float64(4*i + 10)}, []float64{0, 1}))
			x, y := 20+float32(i)*90, 40+14*(1-a)
			d.Save().SetAlpha(a)
			picture(d, f, x, y, 80, 60, func(d *core.Drawing) {
				d.SetFillColor(core.RGB(0x7b61ff)).BeginPath().RoundRect(0, 0, 80, 60, 12).Fill()
			})
			d.Restore()
			d.SetFillColor(core.RGB(0x1d1d2c)).FillText("Stage", x+10, y+40+float32(f.Exact)*0.37, core.Font{Size: 14, Weight: core.FontWeightBold})
		}
		// A picture turning, and one under a clip, which is rasterized
		// with what is around it.
		d.Save().Translate(330, 220).Rotate(float32(f.Exact) * 0.1)
		picture(d, f, -30, -20, 60, 40, func(d *core.Drawing) {
			d.SetFillColor(core.RGB(0x2fbf98)).BeginPath().RoundRect(0, 0, 60, 40, 8).Fill()
		})
		d.Restore()
		d.Save().BeginPath().Rect(10, 230, 100, 30).Clip()
		picture(d, f, 0, 220, 120, 60, func(d *core.Drawing) {
			d.SetFillColor(core.RGB(0x3aa0ff)).BeginPath().Ellipse(60, 30, 50, 25).Fill()
		})
		d.Restore()
		x := 30 + 3.7*float32(f.Exact)
		d.Save().Translate(x, 0)
		picture(d, f, -16, 104, 112, 96, func(d *core.Drawing) {
			d.SetShadow(core.RGBA(0x2a2350, 0.3), 0, 4, 12).
				SetFillColor(core.RGB(0xffffff)).BeginPath().RoundRect(16, 16, 80, 40, 12).Fill()
		})
		d.Restore()
	}
}

func sceneComp(pictures bool) Timeline {
	return Timeline{
		Width: 440, Height: 300, Duration: lasting(16, 30), Scale: 2, FPS: 30,
		Background: core.RGB(0xffffff),
		MotionBlur: MotionBlur{Samples: 2},
		Tracks:     drawn(scene(pictures)),
	}
}

// diff returns how many pixels of a and b differ by more than tol in a
// channel, and the most any channel differs.
func diff(a, b *image.RGBA, tol int) (over, most int) {
	for i := range a.Pix {
		d := int(a.Pix[i]) - int(b.Pix[i])
		d = max(d, -d)
		most = max(most, d)
		if d > tol && i%4 == 0 {
			over++
		}
	}
	return over, most
}

func renderAll(t *testing.T, tl Timeline, opts Options) []*image.RGBA {
	t.Helper()
	var out []*image.RGBA
	err := Frames(context.Background(), tl, opts, func(_ int, img *image.RGBA) error {
		out = append(out, img)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPicturesMatchDrawing(t *testing.T) {
	needGPU(t)
	got := renderAll(t, sceneComp(true), Options{})
	want := renderAll(t, sceneComp(false), Options{})
	for i := range got {
		over, most := diff(got[i], want[i], 8)
		t.Logf("frame %d: %d pixels over, most %d", i, over, most)
		// Resampling moves edges by a fraction of a pixel; anything
		// more is a misplaced or misdrawn picture.
		if over > len(got[i].Pix)/4/200 {
			t.Errorf("frame %d: %d pixels differ by more than 8, most by %d", i, over, most)
		}
	}
}

func TestPicturesWithoutGPU(t *testing.T) {
	needRenderer(t)
	was := noGPU.Swap(true)
	defer noGPU.Store(was)
	got := renderAll(t, sceneComp(true), Options{From: 6, To: 10})
	want := renderAll(t, sceneComp(false), Options{From: 6, To: 10})
	for i := range got {
		if over, most := diff(got[i], want[i], 8); over > len(got[i].Pix)/4/200 {
			t.Errorf("frame %d: %d pixels differ by more than 8, most by %d", i+6, over, most)
		}
	}
}

// TestPicturesInAnyOrder renders frames alone, out of order, as a render
// starting anywhere does, and checks them against a render in order.
func TestPicturesInAnyOrder(t *testing.T) {
	needGPU(t)
	tl := sceneComp(true)
	all := renderAll(t, tl, Options{})
	for _, i := range []int{15, 3, 9, 0, 9} {
		img, err := Still(tl, i, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if over, most := diff(img, all[i], 0); over > 0 {
			t.Errorf("frame %d alone: %d pixels differ from it in order, most by %d", i, over, most)
		}
	}
}

func TestPicturesByContent(t *testing.T) {
	needRenderer(t)
	pics := newPictures(2, false)
	square := func(c core.Color) func(d *core.Drawing) {
		return func(d *core.Drawing) { d.SetFillColor(c).FillRect(0, 0, 10, 10) }
	}
	add := func(w, h float32, draw func(d *core.Drawing)) core.ImageSource {
		src, err := pics.add(w, h, draw)
		if err != nil {
			t.Fatal(err)
		}
		return src
	}
	a := add(10, 10, square(core.RGB(0xff0000)))
	b := add(10, 10, square(core.RGB(0xff0000)))
	c := add(10, 10, square(core.RGB(0x00ff00)))
	e := add(12, 10, square(core.RGB(0xff0000)))
	if a.Version != b.Version {
		t.Errorf("the same drawing made pictures %v and %v", a, b)
	}
	if a.Version == c.Version || a.Version == e.Version {
		t.Errorf("another color or size made the same picture %v", a)
	}
	// A picture of a picture rasterizes the one inside.
	outer := add(20, 20, func(d *core.Drawing) { d.DrawImage(c, 5, 5) })
	drawn := pics.take(1)
	p := drawn[outer.Version]
	if p == nil || drawn[c.Version] == nil {
		t.Fatalf("take = %v, want the outer picture and the one inside", drawn)
	}
	img, err := p.image()
	if err != nil {
		t.Fatal(err)
	}
	// The border and 5 points in, at 2 pixels a point.
	if got := img.RGBAAt(1+12, 1+12); got.G < 250 || got.R > 5 {
		t.Errorf("inside pixel = %v, want green", got)
	}
	if got := img.RGBAAt(1+2, 1+2); got.A != 0 {
		t.Errorf("outside pixel = %v, want transparent", got)
	}
	if again := pics.take(2); len(again) != 0 {
		t.Errorf("take again = %v, want nothing drawn since", again)
	}
}

func TestPicturesOfShadersByContent(t *testing.T) {
	needRenderer(t)
	pics := newPictures(1, false)
	const src = `package main

var Level float

func Fragment(dst vec4, pos vec2) vec4 {
	return vec4(0, Level, 0, 1)
}
`
	prog, again := core.MustCompileShader(src), core.MustCompileShader(src)
	add := func(p *core.ShaderProgram, level float64) core.ImageSource {
		img, err := pics.add(10, 10, func(d *core.Drawing) {
			d.DrawShader(p.Paint(core.Uniforms{"Level": level}), 0, 0, 10, 10)
		})
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	// A frame makes its paints anew, so pictures match them by content,
	// never by their addresses.
	a, b, c := add(prog, 0.5), add(again, 0.5), add(prog, 1)
	if a.Version != b.Version {
		t.Errorf("paints of the same source and uniforms made pictures %v and %v", a, b)
	}
	if a.Version == c.Version {
		t.Errorf("another uniform made the same picture %v", a)
	}
}

func TestPictureOutsideRender(t *testing.T) {
	needRenderer(t)
	src := Frame{}.Picture(3.5, 2, func(d *core.Drawing) { d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 4, 2) })
	if src.Pixels == nil || src.Size != (core.Size{Width: 4, Height: 2}) {
		t.Fatalf("Picture outside a render = %+v, want 4 by 2 points of pixels", src)
	}
	if got := src.Pixels.RGBAAt(src.Pixels.Rect.Min.X, src.Pixels.Rect.Min.Y); got.R < 250 {
		t.Errorf("pixel = %v, want red", got)
	}
}
