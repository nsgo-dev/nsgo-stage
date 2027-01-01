package motion

import (
	"image"
	"reflect"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// ink returns the box of img's dark pixels.
func ink(img *image.RGBA) image.Rectangle {
	var box image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if at(img, x, y).R < 128 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

// inkRows returns how many bands of rows with dark pixels img has.
func inkRows(img *image.RGBA) int {
	bands, inBand := 0, false
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		dark := false
		for x := b.Min.X; x < b.Max.X && !dark; x++ {
			dark = at(img, x, y).R < 128
		}
		if dark && !inBand {
			bands++
		}
		inBand = dark
	}
	return bands
}

func textComp(draw func(d *core.Drawing, f Frame)) Timeline {
	return Timeline{
		Width: 800, Height: 400, Duration: lasting(1), Scale: 2,
		Background: core.RGB(0xffffff),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0x000000))
			draw(d, f)
		}),
	}
}

func TestCenteredText(t *testing.T) {
	needRenderer(t)
	for _, align := range []core.TextAlign{core.TextAlignCenter, core.TextAlignEnd, core.TextAlignRight} {
		tl := textComp(func(d *core.Drawing, f Frame) {
			x := float32(f.Size.Width) / 2
			if align != core.TextAlignCenter {
				x = float32(f.Size.Width) - 20
			}
			d.SetTextAlign(align).FillText("Wide Motion", x, 60, core.Font{Size: 32, Weight: core.FontWeightBold})
		})
		img, err := Still(tl, 0, Options{})
		if err != nil {
			t.Fatal(err)
		}
		box := ink(img)
		if box.Empty() {
			t.Fatalf("align %v: no text drawn", align)
		}
		left, right := box.Min.X, tl.Width-box.Max.X
		if align == core.TextAlignCenter && abs(left-right) > 4 {
			t.Errorf("centered text spans %v: %d px left of it, %d right", box, left, right)
		}
		// The text ends 20 points from the edge, less the last glyph's
		// side bearing.
		if align != core.TextAlignCenter && (right < 40 || right > 46) {
			t.Errorf("align %v: text spans %v, %d px right of it, want about 40", align, box, right)
		}
	}
}

func TestWrappedParagraph(t *testing.T) {
	needRenderer(t)
	const text = "Each frame of a timeline is drawn from its time and wrapped at a width."
	font := core.Font{Size: 16}
	var lines int
	tl := textComp(func(d *core.Drawing, f Frame) {
		lines = len(d.WrapText(text, 100, font))
		d.SetTextAlign(core.TextAlignCenter).FillTextBox(text, 50, 10, 100, font)
	})
	img, err := Still(tl, 0, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if lines < 4 {
		t.Fatalf("WrapText gave %d lines, want 4 or more at 100 points", lines)
	}
	if n := inkRows(img); n != lines {
		t.Errorf("drew %d lines, want %d", n, lines)
	}
	// The paragraph stays in its box, 50 to 150 points, centered in it.
	box := ink(img)
	if box.Min.X < 100 || box.Max.X > 300 {
		t.Errorf("paragraph spans %v, outside 100 to 300 px", box)
	}
	if left, right := box.Min.X-100, 300-box.Max.X; abs(left-right) > 4 {
		t.Errorf("paragraph spans %v: %d px left of it, %d right", box, left, right)
	}
}

func TestTextDeterministic(t *testing.T) {
	needRenderer(t)
	tl := textComp(func(d *core.Drawing, f Frame) {
		d.SetTextAlign(core.TextAlignCenter).
			FillText("Same", float32(f.Size.Width)/2, 40, core.Font{Size: 24}).
			FillTextBox("The same frame measures the same each time it is drawn.", 20, 80, 160, core.Font{Size: 14})
	})
	first, err := tl.record(0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		again, err := tl.record(0, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(first[0].Ops, again[0].Ops) {
			t.Fatal("recording a frame again changed its text")
		}
	}
}

func TestRegisterFontDuringRender(t *testing.T) {
	var err error
	tl := Timeline{Width: 4, Height: 4, Duration: lasting(1), Tracks: drawn(func(*core.Drawing, Frame) {
		err = RegisterFont(nil)
	})}
	fakeRasterizer(t)
	if _, e := Still(tl, 0, Options{}); e != nil {
		t.Fatal(e)
	}
	if err != ErrRendering {
		t.Errorf("RegisterFont while drawing = %v, want ErrRendering", err)
	}
}

func abs(n int) int { return max(n, -n) }
