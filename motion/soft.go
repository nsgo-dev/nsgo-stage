package motion

import (
	"image"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
)

// rasterizeSoft rasterizes d with its pictures as their pixels. A native
// rasterizer paints in 8 bits, so soft pictures it would fade, tint or resize
// are painted here in floats, dithered, and handed to it as pixels. So are
// gradient fills, which NSGo does not dither on Windows yet
// (nsgo-dev/nsgo#5736). at is where the raster's corner lies in the
// frame, which the dither's pattern follows.
func rasterizeSoft(d *core.Drawing, pics map[uint64]*picture, size core.Size, scale float64, at image.Point) (*image.RGBA, error) {
	d, err := paintSoft(d, pics, size, scale, at)
	if err != nil {
		return nil, err
	}
	if d, err = resolvePictures(d, pics); err != nil {
		return nil, err
	}
	return rasterize(d, size, scale)
}

// paintSoft returns d with its soft paints as images of dithered pixels.
// Gradients in strokes and text, and paints with a shadow, are left to NSGo to
// dither, as an image cannot take their shape.
func paintSoft(d *core.Drawing, pics map[uint64]*picture, size core.Size, scale float64, at image.Point) (*core.Drawing, error) {
	if !softDrawing(d, pics) || len(d.Slots) > 0 || len(d.ViewPaints) > 0 {
		return d, nil
	}
	px := matrix{scale, 0, 0, scale, 0, 0}
	frame := box{0, 0, math.Ceil(float64(size.Width)*scale - 1e-6), math.Ceil(float64(size.Height)*scale - 1e-6)}
	bounds := frame.pixels(image.Rect(0, 0, int(frame.x1), int(frame.y1)))
	st := drawState{m: identity, alpha: 1, hasClipRect: true, clipRect: frame}
	var stack []drawState
	path := nothing
	// pathBox is what the clip leaves of the path, in pixels.
	pathBox := func() box {
		return st.clipBox(box{path.x0 * scale, path.y0 * scale, path.x1 * scale, path.y1 * scale}.grow(1))
	}
	out := *d
	out.Ops = make([]core.DrawOp, 0, len(d.Ops)+16)
	out.Images = slices.Clone(d.Images)
	for _, op := range d.Ops {
		path = path.trace(st.m, op)
		st.m = st.m.play(op)
		var paint func(x, y float64) [4]float32
		var covers box
		plain := st.shadow.Color&0xff == 0 && op.Shader == (core.ShaderPaint{}) && gpuBlendSupported(st.composite)
		switch op.Kind {
		case core.DrawBeginPath:
			path = nothing
		case core.DrawSave:
			stack = append(stack, st)
		case core.DrawRestore:
			if n := len(stack); n > 0 {
				st, stack = stack[n-1], stack[:n-1]
			}
		case core.DrawAlpha:
			st.alpha = op.A()
		case core.DrawShadow:
			st.shadow = op
		case core.DrawComposite:
			st.composite = op.Composite()
		case core.DrawFillColor:
			st.fillGrad = nil
		case core.DrawFillGradient:
			st.fillGrad = d.OpGradient(&op)
		case core.DrawClip:
			st.clipRect = pathBox()
		case core.DrawFill:
			if plain && st.fillGrad != nil {
				paint = paintGradient(st.fillGrad, px.mul(st.m), st.alpha)
				covers = pathBox()
			}
		case core.DrawImage:
			p := pictureOf(d, op, pics)
			if !plain || p == nil || !p.soft || op.X2 != 0 || op.Y2 != 0 || op.Sampling() == core.ImageSamplingNearest {
				break
			}
			var err error
			if paint, covers, err = paintPicture(p, op, st, px); err != nil {
				return nil, err
			}
			covers = st.clipBox(covers)
		}
		if paint == nil {
			out.Ops = append(out.Ops, op)
			continue
		}
		r := covers.pixels(bounds)
		if covers.empty() || r.Empty() {
			continue
		}
		img := ditherPixels(r, at.Add(r.Min), paint)
		w, h := float32(float64(r.Dx())/scale), float32(float64(r.Dy())/scale)
		// NSGo plays images only once a program draws one through DrawImage or
		// its kin, so one records the op, after the images of out to give it their next index.
		drawn := newDrawing()
		drawn.Images = out.Images
		drawn.SetImageSmoothing(false).DrawImageIn(
			core.ImageSource{Pixels: img, Size: core.Size{Width: core.Points(w), Height: core.Points(h)}},
			float32(float64(r.Min.X)/scale), float32(float64(r.Min.Y)/scale), w, h)
		draw := drawn.Ops[len(drawn.Ops)-1]
		out.Images = drawn.Images
		out.Ops = append(out.Ops, core.DrawOp{Kind: core.DrawSave})
		if op.Kind == core.DrawFill {
			// A fill and a clip keep their rule alike.
			clip := op
			clip.Kind = core.DrawClip
			out.Ops = append(out.Ops, clip)
		}
		out.Ops = append(out.Ops,
			core.DrawOp{Kind: core.DrawSetTransform, X1: 1, Y2: 1},
			core.DrawOp{Kind: core.DrawAlpha, X1: 1},
			draw,
			core.DrawOp{Kind: core.DrawRestore})
	}
	return &out, nil
}

// softPaint reports whether op paints anything soft in state st.
func softPaint(d *core.Drawing, op core.DrawOp, st drawState, pics map[uint64]*picture) bool {
	if st.shadow.Color&0xff != 0 || op.Shader != (core.ShaderPaint{}) {
		return true
	}
	switch op.Kind {
	case core.DrawFill, core.DrawFillText:
		return st.fillGrad != nil
	case core.DrawStroke, core.DrawStrokeText:
		return st.strokeGrad != nil
	case core.DrawImage:
		p := pictureOf(d, op, pics)
		return p != nil && p.soft
	}
	return false
}

// onlyGradient returns the gradient d fills a picture of size with when that
// is all it draws, or nil.
func onlyGradient(d *core.Drawing, size core.Size) *core.CanvasGradient {
	var g, painted *core.CanvasGradient
	var area core.DrawOp
	rects := 0
	for _, op := range d.Ops {
		switch op.Kind {
		case core.DrawFillColor:
			g = nil
		case core.DrawFillGradient:
			g = d.OpGradient(&op)
		case core.DrawBeginPath:
			rects = 0
		case core.DrawRect:
			area = op
			rects++
		case core.DrawFill:
			if painted != nil || g == nil || rects != 1 || op.Shader != (core.ShaderPaint{}) ||
				area.X > 0 || area.Y > 0 || area.X+area.W < float32(size.Width)-1e-3 || area.Y+area.H < float32(size.Height)-1e-3 {
				return nil
			}
			painted = g
		default:
			return nil
		}
	}
	return painted
}

// onPixels reports whether s draws its picture's pixels, already dithered,
// as they are.
func (s step) onPixels() bool {
	whole := func(v float64) bool { return math.Abs(v-math.Round(v)) < 1e-3 }
	return s.tint == [4]float32{1, 1, 1, 1} &&
		math.Abs(s.m[0]-float64(s.pic.width+2)) < 1e-3 && math.Abs(s.m[3]-float64(s.pic.height+2)) < 1e-3 &&
		math.Abs(s.m[1]) < 1e-3 && math.Abs(s.m[2]) < 1e-3 && whole(s.m[4]) && whole(s.m[5])
}

// fromPicture maps the points of p to where op draws them.
func (p *picture) fromPicture(op core.DrawOp) matrix {
	w, h := float64(op.W), float64(op.H)
	if w == 0 && h == 0 {
		return matrix{1, 0, 0, 1, float64(op.X), float64(op.Y)}
	}
	return matrix{w / float64(p.size.Width), 0, 0, h / float64(p.size.Height), float64(op.X), float64(op.Y)}
}

// paintPicture paints p as op draws it in state st, and returns the pixels it
// covers. It paints nothing when p's own pixels are drawn as they are, or are
// shrunk so much that sampling them would skip some.
func paintPicture(p *picture, op core.DrawOp, st drawState, px matrix) (func(x, y float64) [4]float32, box, error) {
	s := Composition{}.placed(p, op, st, px)
	unit, ok := s.m.inverse()
	if !ok || s.onPixels() {
		return nil, box{}, nil
	}
	// From the frame's pixels to those of the picture and its border.
	inv := matrix{float64(p.width + 2), 0, 0, float64(p.height + 2), 0, 0}.mul(unit)
	w, h := float64(p.width+2), float64(p.height+2)
	if p.gradient != nil {
		if paint := paintGradient(p.gradient, px.mul(st.m).mul(p.fromPicture(op)), 1); paint != nil {
			// The picture's edges fade over a pixel of the frame.
			sharp := 1 / inv.norm()
			return func(x, y float64) [4]float32 {
				u, v := inv.apply(x, y)
				in := min(u-1, w-1-u, v-1, h-1-v)*sharp + 0.5
				if in <= 0 {
					return [4]float32{}
				}
				c := paint(x, y)
				for i := range c {
					c[i] *= s.tint[i] * float32(min(in, 1))
				}
				return c
			}, s.box, nil
		}
	}
	if inv.norm() > 2 {
		return nil, box{}, nil
	}
	img, err := p.image()
	if err != nil {
		return nil, box{}, err
	}
	return func(x, y float64) (c [4]float32) {
		u, v := inv.apply(x, y)
		u, v = u-0.5, v-0.5
		if !(u > 0 && v > 0 && u < w-1 && v < h-1) {
			return c
		}
		x0, y0 := int(u), int(v)
		fx, fy := float32(u-float64(x0)), float32(v-float64(y0))
		top := img.Pix[y0*img.Stride+4*x0:]
		low := img.Pix[(y0+1)*img.Stride+4*x0:]
		_, _ = top[7], low[7]
		for i := range c {
			a := float32(top[i]) + (float32(top[i+4])-float32(top[i]))*fx
			b := float32(low[i]) + (float32(low[i+4])-float32(low[i]))*fx
			c[i] = (a + (b-a)*fy) * s.tint[i]
		}
		return c
	}, s.box, nil
}

// paintGradient paints g, whose points m maps to pixels, faded by alpha, as
// evalGrad in grad2dEvalWGSL does. It is nil for a gradient without a
// direction, which each platform paints its own way.
func paintGradient(g *core.CanvasGradient, m matrix, alpha float32) func(x, y float64) [4]float32 {
	gm := g.Matrix()
	var own matrix
	for i, v := range gm {
		own[i] = float64(v)
	}
	inv, ok := m.mul(own).inverse()
	if !ok || len(g.Stops) < 2 {
		return nil
	}
	x1, y1, r1 := float64(g.X1), float64(g.Y1), float64(g.R1)
	dx, dy, dr := float64(g.X2)-x1, float64(g.Y2)-y1, float64(g.R2)-r1
	var at func(x, y float64) (t float64, ok bool)
	switch {
	case g.Radial:
		if dx == 0 && dy == 0 && dr == 0 {
			return nil
		}
		a := dx*dx + dy*dy - dr*dr
		at = func(x, y float64) (float64, bool) {
			x, y = x-x1, y-y1
			b, c := x*dx+y*dy+r1*dr, x*x+y*y-r1*r1
			if math.Abs(a) < 1e-6 {
				t := c / (2 * b)
				return t, math.Abs(b) >= 1e-6 && r1+t*dr >= 0
			}
			disc := b*b - a*c
			if disc < 0 {
				return 0, false
			}
			s := math.Sqrt(disc)
			t, u := (b+s)/a, (b-s)/a
			if t < u {
				t, u = u, t
			}
			if r1+t*dr >= 0 {
				return t, true
			}
			return u, r1+u*dr >= 0
		}
	case g.Conic:
		start := float64(g.Angle)
		at = func(x, y float64) (float64, bool) {
			t := (math.Atan2(y-y1, x-x1) - start) / (2 * math.Pi)
			return t - math.Floor(t), true
		}
	default:
		l := dx*dx + dy*dy
		if l < 1e-12 {
			return nil
		}
		at = func(x, y float64) (float64, bool) { return ((x-x1)*dx + (y-y1)*dy) / l, true }
	}
	type stop struct {
		at float64
		c  [4]float32
	}
	stops := make([]stop, len(g.Stops))
	alpha = min(max(alpha, 0), 1)
	for i, s := range g.Stops {
		c := colorComponents(s.Color)
		stops[i] = stop{float64(s.Offset), [4]float32{c[0], c[1], c[2], c[3] * alpha * 255}}
	}
	spread := g.Spread
	return func(x, y float64) [4]float32 {
		t, ok := at(inv.apply(x, y))
		if !ok {
			return [4]float32{}
		}
		switch spread {
		case core.SpreadReflect:
			t -= 2 * math.Floor(t/2)
			if t > 1 {
				t = 2 - t
			}
		case core.SpreadRepeat:
			t -= math.Floor(t)
		}
		c := stops[0].c
		for i := 1; i < len(stops) && t > stops[i-1].at; i++ {
			lo, hi := stops[i-1], stops[i]
			c = hi.c
			if t <= hi.at {
				f := float32((t - lo.at) / max(hi.at-lo.at, 1e-6))
				for j := range c {
					c[j] = lo.c[j] + (hi.c[j]-lo.c[j])*f
				}
				break
			}
		}
		return [4]float32{c[0] * c[3], c[1] * c[3], c[2] * c[3], c[3]}
	}
}
