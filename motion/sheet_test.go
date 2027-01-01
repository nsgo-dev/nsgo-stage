package motion

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestContactSheet(t *testing.T) {
	needRenderer(t)
	var seen []int
	tl := Timeline{Width: 200, Height: 100, Duration: lasting(60), Tracks: drawn(func(d *core.Drawing, f Frame) {
		seen = append(seen, f.Index)
		// Each frame is a red of its own.
		d.SetFillColor(core.RGB(uint32(f.Index*4)<<16)).FillRect(0, 0, 200, 100)
	})}
	path := filepath.Join(t.TempDir(), "out", "sheet.png")
	if err := ContactSheet(context.Background(), tl, path, SheetOptions{Frames: []int{50, 10, 50}, Columns: 2, Width: 100}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seen, []int{10, 50}) {
		t.Errorf("drew frames %v", seen)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	img, err := png.Decode(file)
	if err != nil {
		t.Fatal(err)
	}
	// Two columns of 100 by 50 with 12 pixels between and 26 for labels.
	if b := img.Bounds(); b != image.Rect(0, 0, 236, 188) {
		t.Fatalf("sheet is %v", b)
	}
	pixel := func(x, y int) color.RGBA { return color.RGBAModel.Convert(img.At(x, y)).(color.RGBA) }
	for _, c := range []struct {
		x, y int
		red  uint8
	}{{60, 36, 200}, {170, 36, 40}, {60, 124, 200}} {
		if got := pixel(c.x, c.y); got != (color.RGBA{c.red, 0, 0, 255}) {
			t.Errorf("(%d, %d) = %v, want red %d", c.x, c.y, got, c.red)
		}
	}
	// A label under each.
	for _, at := range []image.Point{{12, 62}, {124, 62}, {12, 150}} {
		light := 0
		for y := range 26 {
			for x := range 100 {
				if pixel(at.X+x, at.Y+y).G > 180 {
					light++
				}
			}
		}
		if light < 40 {
			t.Errorf("label at %v has %d light pixels", at, light)
		}
	}
}

func TestContactSheetDefaults(t *testing.T) {
	needRenderer(t)
	var seen []int
	tl := Timeline{Width: 1080, Height: 1920, Duration: lasting(120), Tracks: drawn(func(d *core.Drawing, f Frame) { seen = append(seen, f.Index) })}
	img, err := contactSheet(context.Background(), tl, SheetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{5, 15, 25, 35, 45, 55, 65, 75, 85, 95, 105, 115}; !slices.Equal(seen, want) {
		t.Errorf("drew frames %v", seen)
	}
	if b := img.Bounds(); b.Dx() > 2000 || b.Dy() > 2100 {
		t.Errorf("sheet is %v", b)
	}
	if _, err := contactSheet(context.Background(), tl, SheetOptions{Frames: []int{120}}); err == nil {
		t.Error("a frame past the end shows")
	}
	if err := ContactSheet(context.Background(), tl, "sheet.gif", SheetOptions{}); err == nil {
		t.Error("a GIF is written")
	}
}
