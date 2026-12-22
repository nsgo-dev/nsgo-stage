package motion

import (
	"image"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
)

// glyphs are where a text's glyphs are, in a text's own points, for reading
// the pixels under and around them wherever a frame draws the text.
type glyphs struct {
	w, h int
	// x, y is the first pixel's corner from the start of the baseline, and
	// step a pixel's size, in points.
	x, y, step float64
	em         float64 // in pixels
	cover      []uint8
	// sums are cover's running sums, a row and a column wider.
	sums []uint32
}

// glyphsKey is what glyphs depend on.
type glyphsKey struct {
	text      string
	kind      core.DrawKind
	size      core.Points
	weight    core.FontWeight
	family    string
	language  string
	italic    bool
	variant   core.FontVariant
	lineWidth float64
	scale     float64
}

// glyphs returns r's glyphs at about the size the frame draws them.
func (c *checker) glyphs(r textRun) (*glyphs, error) {
	f := r.op.Font
	scale := r.em / float64(f.Size)
	// Large glyphs need no more pixels to be found.
	const pad, most = 0.5, 2048
	size := float64(f.Size)
	w, h := r.w+2*pad*size, r.ascent+r.descent+2*pad*size
	scale = min(scale, most/max(w, h))
	key := glyphsKey{r.op.Text, r.op.Kind, f.Size, f.Weight, f.Family, f.Language, f.Italic, f.Variant, r.lineWidth, scale}
	// Axes and features have no key.
	keep := len(f.Axes) == 0 && len(f.Features) == 0
	if r.op.Kind == core.DrawFillText {
		key.lineWidth = 0
	}
	c.mu.Lock()
	g := c.shapes[key]
	c.mu.Unlock()
	if g != nil && keep {
		return g, nil
	}
	d := newDrawing()
	d.SetTextRendering(core.TextRenderingGeometricPrecision)
	x, y := float32(pad*size), float32(pad*size+r.ascent)
	if r.op.Kind == core.DrawStrokeText {
		d.SetStrokeColor(core.RGB(0xffffff)).SetLineWidth(float32(r.lineWidth)).StrokeText(r.op.Text, x, y, f)
	} else {
		d.SetFillColor(core.RGB(0xffffff)).FillText(r.op.Text, x, y, f)
	}
	img, err := rasterize(d, core.Size{Width: core.Points(w), Height: core.Points(h)}, scale)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	g = &glyphs{
		w: b.Dx(), h: b.Dy(), x: -float64(x), y: -float64(y), step: 1 / scale, em: size * scale,
		cover: make([]uint8, b.Dx()*b.Dy()), sums: make([]uint32, (b.Dx()+1)*(b.Dy()+1)),
	}
	for y := range g.h {
		row := uint32(0)
		for x := range g.w {
			a := img.Pix[img.PixOffset(b.Min.X+x, b.Min.Y+y)+3]
			g.cover[y*g.w+x] = a
			row += uint32(a)
			g.sums[(y+1)*(g.w+1)+x+1] = g.sums[y*(g.w+1)+x+1] + row
		}
	}
	c.mu.Lock()
	c.shapes[key] = g
	c.mu.Unlock()
	return g, nil
}

// around returns the cover within r pixels of (x, y), summed, and over how
// many pixels.
func (g *glyphs) around(x, y, r int) (sum uint32, n int) {
	x0, y0, x1, y1 := max(x-r, 0), max(y-r, 0), min(x+r+1, g.w), min(y+r+1, g.h)
	w := g.w + 1
	return g.sums[y1*w+x1] - g.sums[y0*w+x1] - g.sums[y1*w+x0] + g.sums[y0*w+x0], (x1 - x0) * (y1 - y0)
}

// at returns the frame's pixel that the glyphs' pixel (x, y) falls on, and
// whether r's clip lets it show there.
func (g *glyphs) at(r textRun, x, y float64) (px, py float64, ok bool) {
	px, py, ok = r.to.apply(r.x+g.x+x*g.step, r.y+g.y+y*g.step)
	return px, py, ok && r.clip.x0 <= px && px < r.clip.x1 && r.clip.y0 <= py && py < r.clip.y1
}

// bounds returns the box covering r's glyphs in the frame's pixels.
func (g *glyphs) bounds(r textRun) box {
	const seen = 64 // of 255, past the soft edge
	b := nothing
	for y := range g.h {
		row := g.cover[y*g.w : (y+1)*g.w]
		first := slices.IndexFunc(row, func(v uint8) bool { return v >= seen })
		if first < 0 {
			continue
		}
		last := len(row) - 1
		for row[last] < seen {
			last--
		}
		for _, x := range []int{first, last + 1} {
			for _, y := range []int{y, y + 1} {
				if px, py, ok := r.to.apply(r.x+g.x+float64(x)*g.step, r.y+g.y+float64(y)*g.step); ok {
					b = b.add(px, py)
				}
			}
		}
	}
	return b
}

// cell is an em of a text's length: the pixels in the middle of its
// strokes, and those around its glyphs, near them and farther.
type cell struct {
	strokes   []int
	near, far []int
}

// cells splits the glyphs into cells of pixels.
func (g *glyphs) cells() []cell {
	width := max(g.em, 8)
	out := make([]cell, int(float64(g.w)/width)+1)
	thin := max(int(math.Round(0.03*g.em)), 1)
	nearR, farR := max(int(math.Round(0.07*g.em)), 2), max(int(math.Round(0.2*g.em)), 4)
	for y := range g.h {
		for x := range g.w {
			c := &out[int(float64(x)/width)]
			i := y*g.w + x
			if g.cover[i] >= 64 {
				c.strokes = append(c.strokes, i)
				continue
			}
			if s, _ := g.around(x, y, 1); s > 24 {
				continue
			}
			if s, _ := g.around(x, y, nearR); s > 255 {
				c.near = append(c.near, i)
			} else if s, _ := g.around(x, y, farR); s > 255 {
				c.far = append(c.far, i)
			}
		}
	}
	// Keep the middle of the strokes, where the glyphs' color is purest.
	for i := range out {
		s := out[i].strokes
		deep := func(i int) uint32 { v, _ := g.around(i%g.w, i/g.w, thin); return v }
		slices.SortStableFunc(s, func(a, b int) int { return int(deep(b)) - int(deep(a)) })
		out[i].strokes = s[:min(len(s), max(len(s)/5, 6))]
	}
	return out
}

// rgb is a color with channels from 0 to 1.
type rgb [3]float64

// luminance is WCAG's relative luminance.
func (c rgb) luminance() float64 {
	for i, v := range c {
		if v <= 0.04045 {
			c[i] = v / 12.92
		} else {
			c[i] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}

func contrastOf(a, b float64) float64 { return (max(a, b) + 0.05) / (min(a, b) + 0.05) }

// sample reads img between pixels, and fails outside it or where it is
// translucent.
func sample(img *image.RGBA, x, y float64) (rgb, bool) {
	x, y = x-0.5, y-0.5
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	b := img.Rect
	if x0 < b.Min.X || y0 < b.Min.Y || x0+1 >= b.Max.X || y0+1 >= b.Max.Y {
		return rgb{}, false
	}
	fx, fy := x-float64(x0), y-float64(y0)
	var out rgb
	i := img.PixOffset(x0, y0)
	for c := range 4 {
		p, q := i+c, i+img.Stride+c
		v := (float64(img.Pix[p])*(1-fx)+float64(img.Pix[p+4])*fx)*(1-fy) +
			(float64(img.Pix[q])*(1-fx)+float64(img.Pix[q+4])*fx)*fy
		if c == 3 {
			return out, v >= 250
		}
		out[c] = v / 255
	}
	return out, true
}

// read returns the pixels of img that the glyphs' pixels fall on.
func (g *glyphs) read(img *image.RGBA, r textRun, pixels []int) (colors []rgb, cover float64) {
	for _, i := range pixels {
		px, py, ok := g.at(r, float64(i%g.w)+0.5, float64(i/g.w)+0.5)
		if !ok {
			continue
		}
		if c, ok := sample(img, px, py); ok {
			colors = append(colors, c)
			cover += float64(g.cover[i]) / 255
		}
	}
	return colors, cover / float64(max(len(colors), 1))
}

func mean(colors []rgb) rgb {
	var out rgb
	for _, c := range colors {
		for i := range out {
			out[i] += c[i] / float64(len(colors))
		}
	}
	return out
}

// contrast returns the contrast of r's glyphs in img with what is around
// them, or 0 where it cannot tell.
func (g *glyphs) contrast(img *image.RGBA, r textRun) float64 {
	var all []float64
	for _, c := range g.cells() {
		strokes, cover := g.read(img, r, c.strokes)
		if len(strokes) < 4 {
			continue
		}
		best := 0.0
		// An outline shows right at the glyphs, a glow farther out.
		for _, ring := range [][]int{c.near, c.far} {
			around, _ := g.read(img, r, ring)
			if len(around) < 6 {
				continue
			}
			back, glyph := mean(around), mean(strokes)
			// A stroke thinner than a pixel mixes with what is behind it;
			// take that out again.
			for i := range glyph {
				glyph[i] = min(max(back[i]+(glyph[i]-back[i])/max(cover, 0.3), 0), 1)
			}
			lums := make([]float64, len(around))
			for i, c := range around {
				lums[i] = c.luminance()
			}
			slices.Sort(lums)
			best = max(best, contrastOf(glyph.luminance(), lums[len(lums)/2]))
		}
		if best > 0 {
			all = append(all, best)
		}
	}
	if len(all) == 0 {
		return 0
	}
	slices.Sort(all)
	return all[(len(all)-1)/4]
}

// shows reports whether r's glyphs show in a frame, given it with the text
// painted black and painted white. Off the frame there is nothing to tell
// by, and they count as shown.
func (g *glyphs) shows(black, white *image.RGBA, r textRun) bool {
	var sum float64
	n := 0
	for _, c := range g.cells() {
		a, _ := g.read(black, r, c.strokes)
		b, _ := g.read(white, r, c.strokes)
		if len(a) != len(b) {
			continue
		}
		for i := range a {
			sum += b[i].luminance() - a[i].luminance()
			n++
		}
	}
	return n == 0 || sum/float64(n) > 0.01
}
