package motion

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"io"
	"math"
	"path/filepath"
	"strings"
)

// GIF renders the composition into an animated GIF at path, for short
// clips in documents and chats, with Go's image/gif rather than FFmpeg.
// Each frame is dithered to Options.Palette, and the GIF plays
// Options.Plays times. A transparent composition's pixels less than half
// covered become transparent. The frames wait in memory, a byte a pixel,
// until the file is written, which appears at path only once it is whole;
// an error or the end of ctx leaves none.
func GIF(ctx context.Context, comp Composition, path string, opts Options) error {
	if !strings.EqualFold(filepath.Ext(path), ".gif") {
		return fmt.Errorf("motion: %q is not a GIF", path)
	}
	if err := comp.Validate(); err != nil {
		return err
	}
	from, to, err := opts.span(comp)
	if err != nil {
		return err
	}
	pal, err := gifPalette(opts.Palette, comp.Transparent)
	if err != nil {
		return err
	}
	g := &gif.GIF{
		Image:     make([]*image.Paletted, to-from),
		Delay:     make([]int, to-from),
		LoopCount: loopCount(opts.Plays),
	}
	err = framesOnWorkers(ctx, comp, opts, func(index int, img *image.RGBA) error {
		g.Image[index-from] = paletted(img, pal, comp.Transparent)
		return nil
	})
	if err != nil {
		return err
	}
	for i := range g.Delay {
		g.Delay[i] = centiseconds(i+1, comp.fps()) - centiseconds(i, comp.fps())
	}
	if comp.Transparent {
		// Clear each frame before the next, which would otherwise show
		// through its transparent pixels.
		g.Disposal = make([]byte, len(g.Image))
		for i := range g.Disposal {
			g.Disposal[i] = gif.DisposalBackground
		}
	}
	return writeFile(ctx, path, func(w io.Writer) error { return gif.EncodeAll(w, g) })
}

// gifPalette returns the colors of a GIF's frames, the transparent one
// first in a transparent composition.
func gifPalette(p color.Palette, transparent bool) (color.Palette, error) {
	limit := 256
	if transparent {
		limit--
	}
	if p == nil {
		// Plan 9's 256 colors leave no room for a transparent one.
		p = palette.Plan9
		if transparent {
			p = palette.WebSafe
		}
	}
	if len(p) == 0 || len(p) > limit {
		return nil, fmt.Errorf("motion: a palette of %d colors; a GIF takes 1 to %d", len(p), limit)
	}
	if !transparent {
		return p, nil
	}
	return append(color.Palette{color.RGBA{}}, p...), nil
}

// loopCount returns image/gif's loop count of a GIF that plays plays
// times, forever when 0 or less.
func loopCount(plays int) int {
	switch {
	case plays <= 0:
		return 0
	case plays == 1:
		return -1
	}
	return plays - 1
}

// centiseconds returns when frame index starts, in a GIF's hundredths of
// a second, so that rounding each delay never adds up to a drift.
func centiseconds(index int, fps float64) int {
	return int(math.Round(float64(index) * 100 / fps))
}

// paletted dithers img to pal, whose first color is the transparent one
// when transparent is.
func paletted(img *image.RGBA, pal color.Palette, transparent bool) *image.Paletted {
	out := image.NewPaletted(img.Rect, pal)
	if !transparent {
		draw.FloydSteinberg.Draw(out, out.Rect, img, img.Rect.Min)
		return out
	}
	// Dither the colors as if opaque, so that no edge is dithered into
	// transparency, then clear the pixels mostly uncovered.
	opaque := image.NewRGBA(img.Rect)
	for i := 0; i < len(img.Pix); i += 4 {
		a := uint32(img.Pix[i+3])
		if a != 0 {
			for c := range 3 {
				opaque.Pix[i+c] = uint8((uint32(img.Pix[i+c])*255 + a/2) / a)
			}
		}
		opaque.Pix[i+3] = 0xff
	}
	draw.FloydSteinberg.Draw(out, out.Rect, opaque, opaque.Rect.Min)
	for i := range out.Pix {
		if img.Pix[4*i+3] < 0x80 {
			out.Pix[i] = 0
		}
	}
	return out
}
