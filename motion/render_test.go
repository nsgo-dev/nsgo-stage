package motion

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// needRenderer skips where no windowless canvas player renders.
func needRenderer(t *testing.T) {
	t.Helper()
	d := &core.Drawing{}
	if _, err := nsgotest.Render(d, core.Size{Width: 1, Height: 1}, 1); errors.Is(err, nsgotest.ErrNoPlayer) {
		t.Skip(err)
	}
}

func at(img *image.RGBA, x, y int) color.RGBA { return img.RGBAAt(x, y) }

func near8(a, b uint8) bool { return math.Abs(float64(a)-float64(b)) <= 2 }

func TestStill(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 40, Height: 20, Frames: 10, Scale: 2,
		Background: core.RGB(0xff0000),
		Draw: func(d *core.Drawing, f Frame) {
			// The left half in points, blue.
			d.SetFillColor(core.RGB(0x0000ff)).FillRect(0, 0, float32(f.Size.Width)/2, float32(f.Size.Height))
		},
	}
	img, err := Still(comp, 3, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds() != image.Rect(0, 0, 40, 20) {
		t.Fatalf("bounds = %v", img.Bounds())
	}
	if c := at(img, 5, 10); c != (color.RGBA{0, 0, 255, 255}) {
		t.Errorf("left = %v, want blue", c)
	}
	if c := at(img, 35, 10); c != (color.RGBA{255, 0, 0, 255}) {
		t.Errorf("right = %v, want red", c)
	}
}

func TestStillBackgrounds(t *testing.T) {
	needRenderer(t)
	draw := func(*core.Drawing, Frame) {}
	cases := []struct {
		comp Composition
		want color.RGBA
	}{
		{Composition{}, color.RGBA{0, 0, 0, 255}},
		{Composition{Background: core.RGBA(0xffffff, 0.5)}, color.RGBA{128, 128, 128, 255}},
		{Composition{Transparent: true}, color.RGBA{}},
		{Composition{Transparent: true, Background: core.RGB(0x00ff00)}, color.RGBA{0, 255, 0, 255}},
	}
	for _, c := range cases {
		c.comp.Width, c.comp.Height, c.comp.Frames, c.comp.Draw = 4, 4, 1, draw
		img, err := Still(c.comp, 0, Options{})
		if err != nil {
			t.Fatal(err)
		}
		got := at(img, 2, 2)
		if !near8(got.R, c.want.R) || !near8(got.G, c.want.G) || !near8(got.B, c.want.B) || got.A != c.want.A {
			t.Errorf("%+v: pixel = %v, want %v", c.comp, got, c.want)
		}
	}
}

func TestMotionBlur(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 4, Height: 4, Frames: 3,
		MotionBlur: MotionBlur{Samples: 2, Shutter: 360},
		Draw: func(d *core.Drawing, f Frame) {
			// White on whole frames only: the sample half a frame
			// before is black.
			if f.Exact == math.Trunc(f.Exact) {
				d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, 4, 4)
			}
		},
	}
	img, err := Still(comp, 1, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if c := at(img, 1, 1); !near8(c.R, 128) || c.A != 255 {
		t.Errorf("blurred pixel = %v, want half white", c)
	}
}

func TestMotionBlurFirstFrame(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 4, Height: 4, Frames: 3,
		MotionBlur: MotionBlur{Samples: 4},
		Draw: func(d *core.Drawing, f Frame) {
			f.Sequence(0, 3, func(Frame) {
				d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, 4, 4)
			})
		},
	}
	img, err := Still(comp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if c := at(img, 1, 1); c.R != 255 {
		t.Errorf("first frame pixel = %v, want white", c)
	}
}

// TestMotionBlurKeepsStills checks that averaging the samples of a picture
// that does not move leaves its pixels where they were.
func TestMotionBlurKeepsStills(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 8, Height: 8, Frames: 1,
		Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 8, 2)
			d.SetFillColor(core.RGB(0x0000ff)).FillRect(0, 2, 3, 6)
		},
	}
	want, err := Still(comp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	comp.MotionBlur = MotionBlur{Samples: 3}
	got, err := Still(comp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for y := range 8 {
		for x := range 8 {
			if g, w := at(got, x, y), at(want, x, y); g != w {
				t.Fatalf("pixel (%d, %d) = %v blurred, want %v", x, y, g, w)
			}
		}
	}
}

// TestGPUTrial starts many workers where no GPU has been tried yet: one
// tries, and the others take its word.
func TestGPUTrial(t *testing.T) {
	needRenderer(t)
	no, draws := noGPU.Swap(false), gpuDraws.Swap(false)
	defer func() {
		noGPU.Store(no)
		gpuDraws.Store(draws)
	}()
	comp := Composition{Width: 32, Height: 32, Frames: 64, Draw: func(d *core.Drawing, f Frame) {
		d.DrawImage(f.Picture(16, 16, func(d *core.Drawing) {
			d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 16, 16)
		}), float32(f.Index%16), 0)
	}}
	err := Frames(context.Background(), comp, Options{Workers: 16}, func(i int, img *image.RGBA) error {
		if c := at(img, i%16+8, 8); c != (color.RGBA{255, 0, 0, 255}) {
			t.Errorf("frame %d drew %v", i, c)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if noGPU.Load() == gpuDraws.Load() {
		t.Errorf("no GPU %v, and it draws %v", noGPU.Load(), gpuDraws.Load())
	}
}

// fakeRasterizer rasterizes a drawing into a frame whose first pixel's red
// is the drawing's op count, after a random pause.
func fakeRasterizer(t *testing.T) {
	old := rasterize
	t.Cleanup(func() { rasterize = old })
	rasterize = func(d *core.Drawing, size core.Size, scale float64) (*image.RGBA, error) {
		time.Sleep(time.Duration(rand.IntN(2000)) * time.Microsecond)
		img := image.NewRGBA(image.Rect(0, 0, int(float64(size.Width)*scale), int(float64(size.Height)*scale)))
		img.Pix[0] = uint8(len(d.Ops))
		return img, nil
	}
}

// opsComp draws index ops in frame index, after the background's.
func opsComp(frames int) Composition {
	return Composition{
		Width: 2, Height: 2, Frames: frames, Transparent: true,
		Draw: func(d *core.Drawing, f Frame) {
			for range f.Index {
				d.Save()
			}
		},
	}
}

func TestFramesInOrder(t *testing.T) {
	fakeRasterizer(t)
	var got []int
	var progress []Progress
	err := Frames(context.Background(), opsComp(40), Options{From: 5, To: 37, Workers: 8, Progress: func(p Progress) { progress = append(progress, p) }},
		func(i int, img *image.RGBA) error {
			if int(img.Pix[0]) != i {
				t.Errorf("frame %d got the pixels of frame %d", i, img.Pix[0])
			}
			got = append(got, i)
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 32 || got[0] != 5 || got[31] != 36 {
		t.Fatalf("frames = %v", got)
	}
	for i, v := range got {
		if v != 5+i {
			t.Fatalf("frames out of order: %v", got)
		}
	}
	if last := progress[len(progress)-1]; last.Frame != 36 || last.Done != 32 || last.Total != 32 || last.Remaining != 0 {
		t.Errorf("last progress = %+v", last)
	}
}

func TestFramesStops(t *testing.T) {
	fakeRasterizer(t)
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	err := Frames(ctx, opsComp(100), Options{Workers: 4}, func(int, *image.RGBA) error {
		if n++; n == 3 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || n != 3 {
		t.Errorf("canceled render = %v after %d frames", err, n)
	}
	stop := errors.New("stop")
	if err := Frames(context.Background(), opsComp(10), Options{}, func(int, *image.RGBA) error { return stop }); err != stop {
		t.Errorf("fn's error = %v", err)
	}
	if err := Frames(context.Background(), opsComp(10), Options{From: 4, To: 11}, nil); err == nil {
		t.Error("frames past the end rendered")
	}
}

func TestImages(t *testing.T) {
	needRenderer(t)
	dir := t.TempDir()
	comp := Composition{
		Width: 8, Height: 8, Frames: 4, Transparent: true,
		Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGBA(0x00ff00, float32(f.Progress()))).FillRect(0, 0, 8, 8)
		},
	}
	if err := Images(context.Background(), comp, filepath.Join(dir, "out", "f%02d.png"), Options{}); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		file, err := os.Open(filepath.Join(dir, "out", "f0"+string(rune('0'+i))+".png"))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		_, g, _, a := img.At(4, 4).RGBA()
		if want := uint32(math.Round(float64(i) / 3 * 255)); !near8(uint8(a>>8), uint8(want)) || (a > 0 && g != a) {
			t.Errorf("frame %d: green %d alpha %d, want alpha %d", i, g>>8, a>>8, want)
		}
	}
	if err := Images(context.Background(), comp, filepath.Join(dir, "f.png"), Options{}); err == nil {
		t.Error("a pattern without a verb rendered")
	}
	if err := Images(context.Background(), comp, filepath.Join(dir, "f%d.gif"), Options{}); err == nil {
		t.Error("a GIF pattern rendered")
	}
	if err := Images(context.Background(), comp, filepath.Join(dir, "j%d.jpg"), Options{Quality: 50}); err != nil {
		t.Fatal(err)
	}
}

func TestImage(t *testing.T) {
	needRenderer(t)
	dir := t.TempDir()

	// Static screen without setting Frames or FPS, with transparency.
	static := Composition{
		Width: 16, Height: 12, Scale: 2, Transparent: true,
		Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGBA(0x00ff00, 0.5)).FillRect(0, 0, float32(f.Size.Width)/2, float32(f.Size.Height))
		},
	}
	pngPath := filepath.Join(dir, "nested", "screen.png")
	if err := Image(context.Background(), static, pngPath, Options{}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(pngPath)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds() != image.Rect(0, 0, 16, 12) {
		t.Fatalf("png bounds = %v, want 16x12", img.Bounds())
	}
	_, g, _, a := img.At(2, 6).RGBA()
	if !near8(uint8(a>>8), 128) || g != a {
		t.Errorf("left pixel = (g=%d, a=%d), want half-transparent green", g>>8, a>>8)
	}
	if _, _, _, rightA := img.At(14, 6).RGBA(); rightA != 0 {
		t.Errorf("right pixel alpha = %d, want transparent", rightA>>8)
	}

	// Still also accepts a zero Frames for static screens.
	still, err := Still(static, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if still.Bounds() != image.Rect(0, 0, 16, 12) {
		t.Fatalf("still bounds = %v, want 16x12", still.Bounds())
	}

	// Multi-frame composition selecting a specific frame as JPEG.
	anim := Composition{
		Width: 16, Height: 16, Frames: 5,
		Draw: func(d *core.Drawing, f Frame) {
			if f.Index == 3 {
				d.SetFillColor(core.RGB(0x0000ff)).FillRect(0, 0, 16, 16)
			}
		},
	}
	jpgPath := filepath.Join(dir, "frame3.jpg")
	if err := Image(context.Background(), anim, jpgPath, Options{From: 3, Quality: 95}); err != nil {
		t.Fatal(err)
	}
	jf, err := os.Open(jpgPath)
	if err != nil {
		t.Fatal(err)
	}
	jimg, err := jpeg.Decode(jf)
	jf.Close()
	if err != nil {
		t.Fatal(err)
	}
	if jimg.Bounds() != image.Rect(0, 0, 16, 16) {
		t.Fatalf("jpg bounds = %v, want 16x16", jimg.Bounds())
	}
	r, _, b, _ := jimg.At(8, 8).RGBA()
	if r>>8 > 16 || b>>8 < 230 {
		t.Errorf("jpg frame 3 = (r=%d, b=%d), want blue", r>>8, b>>8)
	}

	// Validation and error paths.
	if err := Image(context.Background(), static, filepath.Join(dir, "bad.gif"), Options{}); err == nil {
		t.Error("unsupported extension rendered")
	}
	if err := Image(context.Background(), static, filepath.Join(dir, "oob.png"), Options{From: 1}); err == nil {
		t.Error("out-of-range frame rendered")
	}
	neg := static
	neg.Frames = -1
	if err := Image(context.Background(), neg, filepath.Join(dir, "neg.png"), Options{}); !errors.Is(err, ErrInvalidComposition) {
		t.Errorf("negative Frames err = %v, want ErrInvalidComposition", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	canceledPath := filepath.Join(dir, "canceled.png")
	if err := Image(ctx, static, canceledPath, Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled err = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(canceledPath); !os.IsNotExist(err) {
		t.Errorf("canceled render left file behind: %v", err)
	}
}

func TestStillText(t *testing.T) {
	needRenderer(t)
	comp := Composition{
		Width: 120, Height: 40, Frames: 1,
		Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0xffffff)).FillText("Motion", 4, 30, core.Font{Size: 24})
		},
	}
	img, err := Still(comp, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	lit := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 128 {
			lit++
		}
	}
	if lit < 50 {
		t.Errorf("text lit %d pixels", lit)
	}
}

func TestTextMovesSmoothly(t *testing.T) {
	needRenderer(t)
	// Text moving 0.2 px a frame on both axes, which a pixel grid would
	// snap to steps of 0, 1/4 or 1 px.
	comp := Composition{
		Width: 240, Height: 80, Frames: 12, Scale: 2,
		Draw: func(d *core.Drawing, f Frame) {
			p := 10 + 0.1*float32(f.Index)
			d.SetFillColor(core.RGB(0xffffff)).FillText("Motion", p, 20+p, core.Font{Size: 18})
		},
	}
	var prevX, prevY float64
	for i := range comp.Frames {
		img, err := Still(comp, i, Options{})
		if err != nil {
			t.Fatal(err)
		}
		var sx, sy, s float64
		for y := range img.Bounds().Dy() {
			for x := range img.Bounds().Dx() {
				v := float64(img.RGBAAt(x, y).R)
				sx, sy, s = sx+v*float64(x), sy+v*float64(y), s+v
			}
		}
		x, y := sx/s, sy/s
		if i > 0 && (math.Abs(x-prevX-0.2) > 0.08 || math.Abs(y-prevY-0.2) > 0.08) {
			t.Errorf("frame %d moved (%.3f, %.3f) px, want (0.2, 0.2)", i, x-prevX, y-prevY)
		}
		prevX, prevY = x, y
	}
}

func TestFramesMatchAcrossWorkers(t *testing.T) {
	needRenderer(t)
	// Shadows under translucent shapes, and translucent strokes then fills
	// without one, whose colors change every frame, which CoreGraphics
	// mixes up between bitmaps drawn at once.
	colors := []uint32{0x000000, 0x2b95ff, 0x9b6bff, 0xff4f8b}
	comp := Composition{
		Width: 1080, Height: 1512, Frames: 24, Scale: 2, Background: core.RGB(0xffffff),
		Draw: func(d *core.Drawing, f Frame) {
			c := colors[f.Index%len(colors)]
			for k := range 6 {
				d.Save().SetAlpha(0.3+0.1*float32(f.Index%4)).SetShadow(core.RGBA(c, 0.5), 0, 6, 10)
				d.SetFillColor(core.RGB(0xffffff)).BeginPath().RoundRect(float32(10+k*24), 20, 18, 30, 6).Fill()
				d.Restore()
			}
			// A halo and translucent radial strokes, without shadows.
			d.Save().Translate(220, 120)
			d.SetAlpha(0.3).SetStrokeColor(core.RGB(0xffffff)).SetLineWidth(2.5).BeginPath().Ellipse(0, 0, 60, 60).Stroke()
			d.SetAlpha(0.2).SetStrokeColor(core.RGB(0x9b6bff)).SetLineWidth(1.5).BeginPath().Ellipse(0, 0, 72, 72).Stroke()
			d.SetLineCap(core.CapRound).SetLineWidth(3)
			for k := range 72 {
				a := 2 * math.Pi * float64(k) / 72
				r := float32(30 + 20*math.Abs(math.Sin(float64(f.Index)+a*3)))
				cos, sin := float32(math.Cos(a)), float32(math.Sin(a))
				d.SetAlpha(0.65 + 0.35*float32(k%3)/2).SetStrokeColor(core.RGB(colors[(f.Index+k)%len(colors)]))
				d.BeginPath().MoveTo(24*cos, 24*sin).LineTo(r*cos, r*sin).Stroke()
			}
			d.Restore()
		},
	}
	render := func(workers int) []*image.RGBA {
		var out []*image.RGBA
		err := Frames(context.Background(), comp, Options{Workers: workers}, func(_ int, img *image.RGBA) error {
			out = append(out, img)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	want := render(1)
	for round := range 3 {
		for i, img := range render(8) {
			if !slices.Equal(img.Pix, want[i].Pix) {
				t.Fatalf("round %d: frame %d differs from the one rendered alone", round, i)
			}
		}
	}
}
