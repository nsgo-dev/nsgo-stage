package motion

import (
	"image"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/gpu"
)

// surface is a target steps are composited into, in workFormat.
type surface struct {
	rt   *gpu.RenderTarget
	size image.Point
	// used is the last frame that drew on it.
	used int
}

// acquire returns a surface of size pixels, to be cleared by its first pass
// and released once what reads it is recorded. Passes run in the order they
// are recorded, so the next to acquire one may draw on it at once.
func (c *compositor) acquire(size image.Point) (*surface, error) {
	if free := c.free[size]; len(free) > 0 {
		s := free[len(free)-1]
		c.free[size] = free[:len(free)-1]
		s.used = c.frame
		return s, nil
	}
	rt, err := c.dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{Width: uint32(size.X), Height: uint32(size.Y), ColorFormat: workFormat})
	if err != nil {
		return nil, err
	}
	return &surface{rt: rt, size: size, used: c.frame}, nil
}

func (c *compositor) release(surfaces ...*surface) {
	for _, s := range surfaces {
		if s != nil {
			c.free[s.size] = append(c.free[s.size], s)
		}
	}
}

// keepSurface is how many frames of a compositor a surface nothing draws on
// stays: few, as those of layers that grow come in many sizes.
const keepSurface = 8

// shrink closes the surfaces no frame has drawn on for a while. The GPU must
// be idle.
func (c *compositor) shrink() {
	for size, free := range c.free {
		c.free[size] = slices.DeleteFunc(free, func(s *surface) bool {
			if c.frame-s.used <= min(keepSurface, c.keep) {
				return false
			}
			c.unbind(s.rt.Color)
			s.rt.Close()
			return true
		})
		if len(c.free[size]) == 0 {
			delete(c.free, size)
		}
	}
}

// unbind closes the cached bind groups of tex, which is to be closed.
func (c *compositor) unbind(tex *gpu.Texture) {
	for k, bg := range c.bgCache {
		if slices.Contains(k.tex[:], tex) {
			bg.Close()
			delete(c.bgCache, k)
		}
	}
}

// pass begins a render pass over all of s, cleared first or drawn onto.
func (s *surface) pass(enc *gpu.Encoder, load gpu.LoadOp) *gpu.RenderPass {
	return enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
		Texture: s.rt.Color, LoadOp: load, StoreOp: gpu.StoreStore,
	}}})
}

// backdrop is what lies under a target: the pixels of on, where m, or tilted
// when set, maps those of the target, over what is behind them.
type backdrop struct {
	on     *surface
	m      matrix
	tilted *projection
	behind *backdrop
}

// drawBackdrop draws b, with all behind it, on dst.
func (c *compositor) drawBackdrop(enc *gpu.Encoder, dst *surface, b *backdrop, st *compositeState) error {
	var verts []float32
	var binds []*gpu.BindGroup
	// ends is where the vertices of each end.
	var ends []uint32
	m := identity
	// tilted takes the place of m once something on the way is.
	var tilted *projection
	for ; b != nil; b = b.behind {
		bind, err := c.cachedTexBG(b.on.rt.Color)
		if err != nil {
			return err
		}
		if b.tilted != nil || tilted != nil {
			to, from := projectionOf(b.m), projectionOf(m)
			if b.tilted != nil {
				to = *b.tilted
			}
			if tilted != nil {
				from = *tilted
			}
			to = to.mul(from)
			tilted = &to
			verts = tiltedBackdrop(verts, dst.size, b.on.size, to)
			binds, ends = append(binds, bind), append(ends, uint32(len(verts)/10))
			continue
		}
		m = b.m.mul(m)
		// Past b's edges its last pixels go on, as they do in its own blurs.
		var uv [4][2]float32
		w, h := float64(dst.size.X), float64(dst.size.Y)
		for i, p := range [4][2]float64{{0, 0}, {w, 0}, {w, h}, {0, h}} {
			x, y := m.apply(p[0], p[1])
			uv[i] = [2]float32{float32(x / float64(b.on.size.X)), float32(y / float64(b.on.size.Y))}
		}
		verts = quadUV(verts, [4][4]float32{{-1, 1, 0, 1}, {1, 1, 0, 1}, {1, -1, 0, 1}, {-1, -1, 0, 1}}, uv, [4]float32{1, 1, 1, 1})
		binds, ends = append(binds, bind), append(ends, uint32(len(verts)/10))
	}
	buf, err := c.pooledVerts(&c.subVerts, st.vertIdx, verts, 10)
	if err != nil {
		return err
	}
	st.vertIdx++
	p := dst.pass(enc, gpu.LoadClear)
	p.SetPipeline(c.pipe)
	p.SetVertexBuffer(0, buf, 0)
	for i, bind := range slices.Backward(binds) {
		from := uint32(0)
		if i > 0 {
			from = ends[i-1]
		}
		if ends[i] > from {
			p.SetBindGroup(0, bind)
			p.Draw(ends[i]-from, from)
		}
	}
	p.End()
	return nil
}

// gaussian is a blur by its covariance in square pixels, so that one under a
// transform keeps its shape and two in a row add up.
type gaussian struct{ xx, xy, yy float64 }

// roundGaussian blurs by sigma pixels every way.
func roundGaussian(sigma float64) gaussian { return gaussian{sigma * sigma, 0, sigma * sigma} }

// gaussianUnder is a blur by sigma in the points m maps to pixels.
func gaussianUnder(m matrix, sigma float64) gaussian {
	v := sigma * sigma
	return gaussian{(m[0]*m[0] + m[2]*m[2]) * v, (m[0]*m[1] + m[2]*m[3]) * v, (m[1]*m[1] + m[3]*m[3]) * v}
}

func (g gaussian) add(o gaussian) gaussian { return gaussian{g.xx + o.xx, g.xy + o.xy, g.yy + o.yy} }

// none reports whether g is too small to blur.
func (g gaussian) none() bool { return max(g.xx, g.yy) <= 0.1*0.1 }

// spread returns b grown by as far as g shows.
func (g gaussian) spread(b box) box {
	x, y := 3*math.Sqrt(g.xx), 3*math.Sqrt(g.yy)
	return box{b.x0 - x, b.y0 - y, b.x1 + x, b.y1 + y}
}

// axes returns the two directions g parts into, at right angles, and the
// variance along each.
func (g gaussian) axes() (dir [2][2]float64, variance [2]float64) {
	if math.Abs(g.xy) <= 1e-6*(g.xx+g.yy) {
		return [2][2]float64{{1, 0}, {0, 1}}, [2]float64{g.xx, g.yy}
	}
	mid, off := (g.xx+g.yy)/2, math.Hypot(2*g.xy, g.xx-g.yy)/2
	sin, cos := math.Sincos(math.Atan2(2*g.xy, g.xx-g.yy) / 2)
	return [2][2]float64{{cos, sin}, {-sin, cos}}, [2]float64{mid + off, max(mid-off, 0)}
}

// cover covers dst with src through pipe, params in its uniform.
func (c *compositor) cover(enc *gpu.Encoder, dst *surface, src *gpu.Texture, pipe *gpu.Pipeline, st *compositeState, params ...float32) error {
	buf, err := c.uniformBuf(&c.blurBufs, st.blurIdx, params)
	if err != nil {
		return err
	}
	st.blurIdx++
	bg, err := c.cachedBG1(c.blurLayout, src, buf)
	if err != nil {
		return err
	}
	p := dst.pass(enc, gpu.LoadClear)
	p.SetPipeline(pipe)
	p.SetBindGroup(0, bg)
	p.Draw(3, 0)
	p.End()
	return nil
}

// blur returns src blurred by g, to be stretched over src's size and released
// by the caller. A wide blur works on src averaged down, which looks the same
// at a fraction of the cost.
func (c *compositor) blur(enc *gpu.Encoder, src *surface, g gaussian, st *compositeState) (*surface, error) {
	dir, variance := g.axes()
	least := math.Sqrt(min(variance[0], variance[1]))
	level := 0
	for _, from := range [...]float64{3, 8, 18, 36, 72, 144} {
		if least <= from || min(src.size.X, src.size.Y)>>(level+1) < 4 {
			break
		}
		level++
	}
	draw := func(dst, src *surface, pipe *gpu.Pipeline, params ...float32) error {
		return c.cover(enc, dst, src.rt.Color, pipe, st, params...)
	}
	at := src
	// next moves on to dst, drawn from at.
	next := func(dst *surface) {
		if at != src {
			c.release(at)
		}
		at = dst
	}
	for l := 0; l < level; {
		// Four taps between pixels average 4x4 of them, or 2x2 on their
		// corners.
		by, tap := 2, 1.0
		if level-l == 1 {
			by, tap = 1, 0.5
		}
		dst, err := c.acquire(image.Pt(at.size.X>>by, at.size.Y>>by))
		if err != nil {
			return nil, err
		}
		if err := draw(dst, at, c.downPipe, float32(tap/float64(at.size.X)), float32(tap/float64(at.size.Y)), 0, 0); err != nil {
			return nil, err
		}
		next(dst)
		l += by
	}
	var sigma [2]float64
	for i, v := range variance {
		if level > 0 {
			// Averaging down and stretching back up blur a little too.
			down := math.Ldexp(1, 2*level)
			v = max(v/down-(1-1/down)/12-1.0/6, 0)
		}
		sigma[i] = math.Sqrt(v)
	}
	passes := 1
	if most := max(sigma[0], sigma[1]) / 16; most > 1 {
		passes = min(int(math.Ceil(most*most)), 4)
	}
	for range passes {
		for i, d := range dir {
			s := sigma[i] / math.Sqrt(float64(passes))
			pairs := 0
			if s > 0.1 {
				pairs = min(max(int(math.Ceil(3*s/2)), 1), 24)
			}
			if pairs == 0 && at != src {
				continue
			}
			dst, err := c.acquire(at.size)
			if err != nil {
				return nil, err
			}
			if err := draw(dst, at, c.blurPipe, float32(d[0]/float64(at.size.X)), float32(d[1]/float64(at.size.Y)), float32(s), float32(pairs)); err != nil {
				return nil, err
			}
			next(dst)
		}
	}
	return at, nil
}
