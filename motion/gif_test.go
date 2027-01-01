package motion

import (
	"context"
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// colorRasterizer fills a frame of opsComp with red when its index is
// even and blue when odd, and leaves its right column half covered and
// its bottom right pixel uncovered.
func colorRasterizer(t *testing.T) {
	t.Helper()
	old := rasterize
	t.Cleanup(func() { rasterize = old })
	rasterize = func(d *core.Drawing, size core.Size, scale float64) (*image.RGBA, error) {
		img := image.NewRGBA(image.Rect(0, 0, int(float64(size.Width)*scale), int(float64(size.Height)*scale)))
		c := color.RGBA{0xff, 0, 0, 0xff}
		if len(d.Ops)%2 == 1 {
			c = color.RGBA{0, 0, 0xff, 0xff}
		}
		b := img.Bounds()
		for y := range b.Dy() {
			for x := range b.Dx() {
				img.SetRGBA(x, y, c)
			}
			img.SetRGBA(b.Dx()-1, y, color.RGBA{c.R / 2, c.G / 2, c.B / 2, 0x80})
		}
		img.SetRGBA(b.Dx()-1, b.Dy()-1, color.RGBA{})
		return img, nil
	}
}

func readGIF(t *testing.T, path string) *gif.GIF {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	g, err := gif.DecodeAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestGIF(t *testing.T) {
	colorRasterizer(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "out", "clip.gif")
	tl := opsComp(12)
	tl.FPS = 30
	red, blue := color.RGBA{0xff, 0, 0, 0xff}, color.RGBA{0, 0, 0xff, 0xff}
	opts := Options{From: 2, Palette: color.Palette{color.RGBA{0, 0, 0, 0xff}, red, blue}, Plays: 3}
	if err := GIF(context.Background(), tl, path, opts); err != nil {
		t.Fatal(err)
	}
	g := readGIF(t, path)
	if len(g.Image) != 10 {
		t.Fatalf("%d frames, want 10", len(g.Image))
	}
	want := []int{3, 4, 3, 3, 4, 3, 3, 4, 3, 3}
	for i, d := range g.Delay {
		if d != want[i] {
			t.Errorf("delays = %v, want %v", g.Delay, want)
			break
		}
	}
	if g.LoopCount != 2 {
		t.Errorf("loop count = %d, want 2 for three plays", g.LoopCount)
	}
	for i, img := range g.Image {
		c := red
		if (i+2)%2 == 1 {
			c = blue
		}
		if got := img.At(0, 0); got != color.Color(c) {
			t.Errorf("frame %d = %v, want %v", i+2, got, c)
		}
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("files left beside the GIF: %v", entries)
	}

	for plays, want := range map[int]int{0: 0, 1: -1} {
		opts := Options{Plays: plays}
		if err := GIF(context.Background(), tl, path, opts); err != nil {
			t.Fatal(err)
		}
		if g := readGIF(t, path); g.LoopCount != want {
			t.Errorf("%d plays: loop count %d, want %d", plays, g.LoopCount, want)
		}
	}
}

func TestGIFTransparent(t *testing.T) {
	colorRasterizer(t)
	path := filepath.Join(t.TempDir(), "clip.gif")
	if err := GIF(context.Background(), opsComp(2), path, Options{}); err != nil {
		t.Fatal(err)
	}
	g := readGIF(t, path)
	for i, img := range g.Image {
		if g.Disposal[i] != gif.DisposalBackground {
			t.Errorf("frame %d disposal = %d", i, g.Disposal[i])
		}
		if _, _, _, a := img.At(1, 1).RGBA(); a != 0 {
			t.Errorf("frame %d: an uncovered pixel is opaque", i)
		}
		if r, _, _, a := img.At(1, 0).RGBA(); a != 0xffff || r < 0xf000 && i == 0 {
			t.Errorf("frame %d: a half covered pixel = %v, want its opaque color", i, img.At(1, 0))
		}
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0xffff {
			t.Errorf("frame %d: a covered pixel is transparent", i)
		}
	}
}

func TestGIFFails(t *testing.T) {
	colorRasterizer(t)
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tl := opsComp(20)
	draw := tl.draw
	tl.Tracks = drawn(func(d *core.Drawing, f Frame) {
		if f.Index == 10 {
			cancel()
		}
		draw(d, f)
	})
	if err := GIF(ctx, tl, filepath.Join(dir, "a.gif"), Options{}); err != context.Canceled {
		t.Errorf("canceled GIF = %v", err)
	}
	if err := GIF(context.Background(), opsComp(2), filepath.Join(dir, "b.gif"), Options{Palette: make(color.Palette, 256)}); err == nil {
		t.Error("a transparent GIF took 256 colors and a transparent one")
	}
	if err := GIF(context.Background(), opsComp(2), filepath.Join(dir, "c.png"), Options{}); err == nil {
		t.Error("GIF wrote a .png")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("failed GIFs left %v", entries)
	}
}

// TestGIFRenders writes a GIF of real frames.
func TestGIFRenders(t *testing.T) {
	needRenderer(t)
	tl := Timeline{
		Width: 64, Height: 32, FPS: 25, Duration: lasting(5, 25),
		Background: core.RGB(0x000000),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0xffffff)).FillRect(float32(8*f.Index), 0, 8, 32)
		}),
	}
	path := filepath.Join(t.TempDir(), "bar.gif")
	if err := GIF(context.Background(), tl, path, Options{}); err != nil {
		t.Fatal(err)
	}
	g := readGIF(t, path)
	if len(g.Image) != 5 || g.Delay[0] != 4 {
		t.Fatalf("%d frames, delay %d", len(g.Image), g.Delay[0])
	}
	white := color.RGBA{0xff, 0xff, 0xff, 0xff}
	for i, img := range g.Image {
		if got := color.RGBAModel.Convert(img.At(8*i+4, 16)); got != white {
			t.Errorf("frame %d: the bar is %v", i, got)
		}
		if got := color.RGBAModel.Convert(img.At(60, 16)); got != (color.RGBA{0, 0, 0, 0xff}) {
			t.Errorf("frame %d: the background is %v", i, got)
		}
	}
}
