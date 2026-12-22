package motion

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// SheetOptions set what a ContactSheet shows. The zero value shows twelve
// frames spread over the composition.
type SheetOptions struct {
	// Frames are the frames shown, in the order given.
	Frames []int
	// Columns is how many frames stand side by side, 4 when 0.
	Columns int
	// Width is how wide each frame is, in pixels; when 0 a sheet of 4
	// columns is about 2000 pixels wide, or less for upright frames.
	Width int
	// Quality is a JPEG's quality, as Options.Quality is.
	Quality int
	// Workers is how many frames rasterize at once, the number of CPUs
	// when 0.
	Workers int
}

// ContactSheet renders chosen frames of the composition, as its video shows
// them, side by side into one PNG or JPEG file at path, each under its index
// and time, to look a video over without playing it.
func ContactSheet(ctx context.Context, comp Composition, path string, opts SheetOptions) error {
	encode, err := fileImageEncoder(path, opts.Quality, png.DefaultCompression)
	if err != nil {
		return err
	}
	img, err := contactSheet(ctx, comp, opts)
	if err != nil {
		return err
	}
	return writeFile(ctx, path, func(w io.Writer) error { return encode(w, img) })
}

func contactSheet(ctx context.Context, comp Composition, opts SheetOptions) (*image.RGBA, error) {
	if comp.Frames == 0 {
		comp.Frames = 1
	}
	if err := comp.Validate(); err != nil {
		return nil, err
	}
	frames := opts.Frames
	if len(frames) == 0 {
		// The middle of each twelfth.
		n := min(12, comp.Frames)
		for i := range n {
			frames = append(frames, (2*i+1)*comp.Frames/(2*n))
		}
	}
	for _, i := range frames {
		if i < 0 || i >= comp.Frames {
			return nil, fmt.Errorf("motion: frame %d is outside 0 to %d", i, comp.Frames)
		}
	}
	columns := opts.Columns
	if columns <= 0 {
		columns = 4
	}
	columns = min(columns, len(frames))
	aspect := float64(comp.Height) / float64(comp.Width)
	width := opts.Width
	if width <= 0 {
		width = int(480 * min(1, math.Sqrt(0.75/aspect)))
	}
	width = min(width, comp.Width)
	height := max(int(math.Round(float64(width)*aspect)), 1)

	const gap, label = 12, 26
	rows := (len(frames) + columns - 1) / columns
	sheet := Composition{
		Width: gap + columns*(width+gap), Height: gap + rows*(height+label+gap), Frames: 1,
		Background: core.RGB(0x2a2c31),
	}
	sheet.Draw = func(*core.Drawing, Frame) {}
	if err := sheet.Validate(); err != nil {
		return nil, fmt.Errorf("motion: contact sheet of %d frames: %w", len(frames), err)
	}

	// Each frame is rendered once and in order, however often it is shown.
	order := slices.Compact(slices.Sorted(slices.Values(frames)))
	shown := make([]*image.RGBA, len(order))
	render := Options{Workers: min(Options{Workers: opts.Workers}.workers(), len(order))}
	i := 0
	err := eachOnWorkers(render.workers(), func(run func(int, *image.RGBA) error) error {
		return renderEach(ctx, comp, render, time.Now(), len(order), func(i int) int { return order[i] },
			func(_ int, img *image.RGBA) error {
				i++
				return run(i-1, img)
			})
	}, func(i int, img *image.RGBA) error {
		shown[i] = shrink(img, width, height)
		return nil
	})
	if err != nil {
		return nil, err
	}

	sheet.Draw = func(d *core.Drawing, _ Frame) {
		for i, index := range frames {
			x := float32(gap + i%columns*(width+gap))
			y := float32(gap + i/columns*(height+label+gap))
			n, _ := slices.BinarySearch(order, index)
			// A transparent composition shows over the middle gray.
			d.SetFillColor(core.RGB(0x808080)).FillRect(x, y, float32(width), float32(height)).
				DrawImageIn(core.ImageSource{Pixels: shown[n], Version: pictureVersion.Add(1)}, x, y, float32(width), float32(height)).
				SetFillColor(core.RGB(0xffffff)).
				FillText(fmt.Sprintf("#%d  %.2fs", index, float64(index)/comp.fps()), x, y+float32(height)+18, core.Font{Size: 15, Weight: core.FontWeightSemibold})
		}
	}
	return Still(sheet, 0, Options{})
}

// shrink returns img at width by height pixels, no larger than it is, each
// the mean of those it covers.
func shrink(img *image.RGBA, width, height int) *image.RGBA {
	b := img.Bounds()
	if b.Dx() == width && b.Dy() == height {
		return img
	}
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		y0, y1 := y*b.Dy()/height, max((y+1)*b.Dy()/height, y*b.Dy()/height+1)
		for x := range width {
			x0, x1 := x*b.Dx()/width, max((x+1)*b.Dx()/width, x*b.Dx()/width+1)
			var sum [4]int
			for sy := y0; sy < y1; sy++ {
				row := img.Pix[img.PixOffset(b.Min.X+x0, b.Min.Y+sy):]
				for i := range 4 * (x1 - x0) {
					sum[i%4] += int(row[i])
				}
			}
			n := (y1 - y0) * (x1 - x0)
			for c, v := range sum {
				out.Pix[out.PixOffset(x, y)+c] = uint8((v + n/2) / n)
			}
		}
	}
	return out
}
