package motion

import (
	"image"
	"math"
	"math/bits"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
)

// LayerOptions are what Frame.Layer does to a layer as a whole. They apply in
// the order of the fields, each to what the one before left; for another
// order, draw a layer in a layer.
//
// All of it works on premultiplied sRGB values, as they are encoded, like
// everything else frames composite.
type LayerOptions struct {
	// Blur is the Gaussian blur radius (standard deviation) in points of
	// the layer, which a transform scales with it. When zero, any
	// core.Blur in Filters is used instead.
	Blur float32
	// Filters are CSS-style color filters, as those of BackdropBlur. A
	// core.DropShadow is not one: use the drawing's SetShadow.
	Filters []core.Filter
	// Grade changes the layer's color as a grading tool does. To grade a
	// scene or a film, draw all of it in a layer, its background too.
	Grade Grade
	// Glow adds light around what is bright or opaque in the layer.
	Glow Glow
	// Mask, when set, draws what the layer shows through, in the layer's
	// points and from a fresh state, as the layer itself is drawn. Where it
	// draws nothing the layer is hidden, its glow and shadow included.
	Mask func(d *core.Drawing)
	// MaskBy is what of the mask lets the layer through: its alpha, or its
	// luminance.
	MaskBy MaskChannel
}

// Glow is light a layer gives off. It is screened over the layer and what is
// behind, so it only ever brightens them.
type Glow struct {
	// Radius is how far the light spreads: the Gaussian blur radius
	// (standard deviation) in points of the layer.
	Radius float32
	// Strength multiplies the light. There is none when 0, and past 1 its
	// middle saturates.
	Strength float32
	// Threshold is the luminance, from 0 to 1, from which the layer glows;
	// what is a little darker glows less, down to none. When 0 all of it
	// glows.
	Threshold float32
	// Color is the light's color. When zero the layer glows in its own.
	Color core.Color
}

// MaskChannel is what of a mask lets a layer through.
type MaskChannel uint8

const (
	// MaskAlpha shows the layer where the mask is opaque.
	MaskAlpha MaskChannel = iota
	// MaskLuminance shows the layer where the mask is bright: white shows
	// it, black and nothing hide it.
	MaskLuminance
)

// Layer draws what draw draws as one picture, treated as opts say. As an
// image would, it follows d's current transform, alpha, clip, shadow and
// composite operator as a whole: overlapping shapes fade as one, the shadow is
// that of the layer's outline, lies under it and fades with it, and every
// composite operator works, blend modes included.
//
// draw draws in d's current points, from a fresh state, and what it draws may
// reach anywhere: no box cuts the layer, its blur, its glow or its shadow. It
// may draw pictures, clips, effects and other layers. Backdrop blur and glass
// in a layer show what is behind the layer too; composite operators in it
// mix only with what the layer has drawn. A layer blends by the W3C's formulas
// everywhere, while a shape drawn directly blends by its platform's, which on
// macOS differ for dodge, burn and soft light.
//
// A layer is composited anew each frame in half floats, so it may change every
// frame and does not band, while Picture keeps what stays the same. A picture
// cannot hold a layer. Outside a render, as for a Frame made by hand, draw
// draws on d as it is.
func (f Frame) Layer(d *core.Drawing, opts LayerOptions, draw func(d *core.Drawing)) {
	if d == nil || draw == nil {
		return
	}
	if f.effects == nil {
		d.Save()
		draw(d)
		d.Restore()
		return
	}
	record := func(draw func(d *core.Drawing)) *core.Drawing {
		d := newDrawing()
		d.SetTextRendering(core.TextRenderingGeometricPrecision)
		draw(d)
		return d
	}
	l := &layerEffect{drawing: record(draw), opts: opts, frame: f.number}
	if f.effects.repaint != nil {
		f.effects.repaint(l.drawing)
	}
	if opts.Mask != nil {
		l.mask = record(opts.Mask)
	}
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	id := f.effects.add(&effectEntry{kind: effectLayer, w: w, h: h, layer: l})
	d.DrawImageIn(core.ImageSource{URI: effectURI, Version: id, Size: f.Size}, 0, 0, w, h)
}

// layerEffect is a layer Frame.Layer recorded.
type layerEffect struct {
	drawing *core.Drawing
	mask    *core.Drawing
	opts    LayerOptions
	// frame is the number of the frame it is drawn in.
	frame int
}

// group is a layer to composite: steps drawn on a surface of size pixels
// whose corner lies at origin in the target's, then treated by look.
type group struct {
	origin, size image.Point
	steps        []step
	// mask is drawn on a surface like that of steps, when any.
	mask      []step
	luminance bool
	look      layerLook
	alpha     float32
}

// layerLook is what is done to a layer, in pixels.
type layerLook struct {
	blur     gaussian
	hasColor bool
	colorMat colorMatrix5
	// grade is nil when the layer has none. It does the filters as well,
	// which come before it.
	grade *gradeLook
	// shadow is premultiplied, and none when transparent; its blur counts
	// the layer's own.
	shadow     [4]float32
	shadowBlur gaussian
	shadowAt   [2]float64
	// glows is whether there is a glow, of gain times the layer's own
	// colors and light times its alpha.
	glows     bool
	glowBlur  gaussian
	gain      float32
	light     [4]float32
	threshold float32
}

// lookOf returns what o and the state a layer is drawn in do to it.
func (c Composition) lookOf(o LayerOptions, st drawState) layerLook {
	scale := c.scale()
	px := matrix{scale, 0, 0, scale, 0, 0}.mul(st.m)
	var k layerLook
	var radius float32
	k.colorMat, radius, k.hasColor = filtersMatrix(o.Filters)
	k.hasColor = k.hasColor && k.colorMat != identityColorMatrix
	if o.Blur > 0 {
		radius = o.Blur
	}
	k.blur = gaussianUnder(px, float64(radius))
	if k.blur.none() {
		k.blur = gaussian{}
	}
	if sh := st.shadow; sh.Color&0xff != 0 {
		s := colorComponents(sh.Color)
		if k.hasColor {
			// Filters that fade the layer fade its shadow.
			s[3] *= k.colorMat.m[15]
		}
		k.shadow = [4]float32{s[0] * s[3], s[1] * s[3], s[2] * s[3], s[3]}
		k.shadowBlur = k.blur.add(roundGaussian(float64(sh.R) / 2 * scale))
		k.shadowAt = [2]float64{float64(sh.X) * scale, float64(sh.Y) * scale}
	}
	if g := o.Glow; g.Strength > 0 {
		k.glows, k.threshold = true, max(g.Threshold, 0)
		k.glowBlur = gaussianUnder(px, float64(max(g.Radius, 0)))
		if g.Color == 0 {
			k.gain = g.Strength
		} else {
			l := colorComponents(g.Color)
			a := l[3] * g.Strength
			k.light = [4]float32{l[0] * a, l[1] * a, l[2] * a, a}
		}
	}
	return k
}

// plain reports whether k leaves a layer as it is.
func (k layerLook) plain() bool {
	return k.blur.none() && !k.hasColor && k.grade == nil && k.shadow[3] == 0 && !k.glows
}

// spread returns the pixels a layer covering b shows on.
func (k layerLook) spread(b box) box {
	if b.empty() {
		return nothing
	}
	out := k.blur.spread(b)
	if k.shadow[3] > 0 {
		s := k.shadowBlur.spread(b)
		out = out.union(box{s.x0 + k.shadowAt[0], s.y0 + k.shadowAt[1], s.x1 + k.shadowAt[0], s.y1 + k.shadowAt[1]})
	}
	if k.glows {
		out = out.union(k.blur.add(k.glowBlur).spread(b))
	}
	return out
}

// needs returns the pixels of a layer that show on those of b.
func (k layerLook) needs(b box) box {
	k.shadowAt = [2]float64{-k.shadowAt[0], -k.shadowAt[1]}
	return k.spread(b)
}

// covers returns the pixels d, placed by at, may draw on.
func (c Composition) covers(d *core.Drawing, pics map[uint64]*picture, fx map[uint64]*effectEntry, at placement) box {
	scale := c.scale()
	w := newOpWalker(scale, everything)
	w.place(at)
	out := nothing
	for _, op := range d.Ops {
		w.apply(op)
		if !op.Kind.Paints() {
			continue
		}
		var b box
		if e := effectOf(d, op, fx); e != nil {
			b = c.effectBox(e, op, w, pics, fx)
		} else {
			b = c.paintBox(d, op, w.st, w.box)
		}
		out = join(out, w.st.clipped(b, scale))
	}
	return out
}

// clipped returns what every clip of st leaves of b, in pixels.
func (st drawState) clipped(b box, scale float64) box {
	b = st.clipBox(b)
	if k := st.clipBounds; k != everything {
		b = b.intersect(box{k.x0 * scale, k.y0 * scale, k.x1 * scale, k.y1 * scale})
	}
	return b
}

// effectBox returns the pixels an effect drawn by op may cover, and for one
// that blurs what is behind it those it reads as well.
func (c Composition) effectBox(e *effectEntry, op core.DrawOp, w *opWalker, pics map[uint64]*picture, fx map[uint64]*effectEntry) box {
	scale, st := c.scale(), w.st
	px := matrix{scale, 0, 0, scale, 0, 0}
	b := rect(px.mul(st.m), float64(op.X), float64(op.Y), float64(e.w), float64(e.h))
	switch e.kind {
	case effectBackdropBlur:
		_, radius, _ := filtersMatrix(e.blur.Filters)
		if e.blur.Radius > 0 {
			radius = e.blur.Radius
		}
		b = b.grow(3 * float64(radius) * scale)
	case effectGlass:
		_, _, _, _, _, radius := computeGlassUniforms(e.glass, e.w, e.h, scale)
		b = b.grow(3 * float64(radius) * scale)
	case effect3D:
		var visible bool
		if _, b, visible = project3DQuad(float64(op.X), float64(op.Y), float64(e.w), float64(e.h), 1, 1, e.tr3d, st.m, scale, 1, 1); !visible {
			return nothing
		}
	case effectLayer:
		at := placement{m: st.m, canvas: w.canvas}
		k := c.lookOf(e.layer.opts, st)
		b = k.spread(c.covers(e.layer.drawing, pics, fx, at))
		if e.layer.mask != nil {
			b = b.intersect(c.covers(e.layer.mask, pics, fx, at))
		}
		return b
	}
	return b.grow(2)
}

// layerMargin is how many transparent pixels surround a layer on its surface,
// so that averaging it down for a blur leaves its edges clear, and what its
// corner is a multiple of, so that a blur stays put while the layer grows.
const layerMargin = 16

// maxSurface is the largest side of a layer's surface, which GPUs guarantee.
const maxSurface = 8192

// surfaceSide returns a side for a surface that holds n pixels: one of few, so
// that layers that differ a little, or grow, share their surfaces.
func surfaceSide(n int) int {
	step := max(64, 1<<max(bits.Len(uint(n-1))-4, 0))
	return (n + step - 1) / step * step
}

// planLayer plans the layer op i of d draws, in the state of w, start being
// where d itself starts. A layer that
// is drawn as it is needs no surface of its own when nothing in it can tell.
func (c Composition) planLayer(d *core.Drawing, i int, e *effectEntry, w *opWalker, start placement, pics map[uint64]*picture, fx map[uint64]*effectEntry) ([]step, error) {
	l, st, scale := e.layer, w.st, c.scale()
	frame := box{0, 0, float64(c.Width), float64(c.Height)}
	alpha := min(max(st.alpha, 0), 1)
	unbounded := st.composite.Unbounded()
	scissor, hasScissor, ok := st.scissorRect(c.Width, c.Height)
	if _, flat := st.m.inverse(); !ok || !flat || alpha == 0 && !unbounded {
		return nil, nil
	}
	look := c.lookOf(l.opts, st)
	var err error
	if look.grade, err = l.opts.Grade.lookOf(matrix{scale, 0, 0, scale, 0, 0}.mul(st.m), float64(e.w), float64(e.h), scale, l.frame); err != nil {
		return nil, err
	}
	if look.grade != nil && look.hasColor {
		look.grade.shader.filters, look.grade.colorMat = true, look.colorMat
	}
	s := step{kind: stepGroup, blend: st.composite, hasScissor: hasScissor, scissor: scissor}
	if look.plain() && l.mask == nil && alpha == 1 && !st.clippedComplex && st.composite == core.CompositeSourceOver {
		steps, err := c.planDrawing(l.drawing, pics, fx, false, placement{m: st.m, canvas: w.canvas, clipped: st.hasClipRect, clip: st.clipRect})
		if err != nil || !slices.ContainsFunc(steps, step.mixes) {
			return steps, err
		}
		s.group = &group{size: image.Pt(c.Width, c.Height), steps: steps, alpha: 1}
		for _, child := range steps {
			s.box, s.soft = join(s.box, child.box), join(s.soft, child.soft)
		}
		return []step{s}, nil
	}

	// What shows of the layer, what it shows of, and a surface for both.
	at := placement{m: st.m, canvas: w.canvas}
	content := c.covers(l.drawing, pics, fx, at)
	s.box = st.clipped(frame, scale)
	if !unbounded {
		s.box = s.box.intersect(look.spread(content))
		if l.mask != nil {
			s.box = s.box.intersect(c.covers(l.mask, pics, fx, at))
		}
	}
	if s.box.empty() {
		return nil, nil
	}
	room := max(float64(maxSurface-4*layerMargin-max(c.Width, c.Height))/2, 0)
	area := join(content.intersect(look.needs(s.box)).intersect(frame.grow(room)), s.box)
	g := &group{alpha: alpha, look: look, luminance: l.opts.MaskBy == MaskLuminance}
	corner := func(v float64) int { return int(math.Floor(v/layerMargin))*layerMargin - layerMargin }
	g.origin = image.Pt(corner(area.x0), corner(area.y0))
	g.size = image.Pt(
		surfaceSide(int(math.Ceil(area.x1))+layerMargin-g.origin.X),
		surfaceSide(int(math.Ceil(area.y1))+layerMargin-g.origin.Y),
	)
	on := c
	on.Width, on.Height = g.size.X, g.size.Y
	shift := matrix{1, 0, 0, 1, -float64(g.origin.X) / scale, -float64(g.origin.Y) / scale}
	at.m, at.canvas = shift.mul(st.m), shift.mul(w.canvas)
	if k := look.grade; k != nil {
		k.vignette = k.vignette.mul(matrix{1, 0, 0, 1, float64(g.origin.X), float64(g.origin.Y)})
		k.frameAt = image.Pt(-int(math.Round(at.canvas[4]*scale)), -int(math.Round(at.canvas[5]*scale)))
	}
	if g.steps, err = on.planDrawing(l.drawing, pics, fx, false, at); err != nil {
		return nil, err
	}
	if l.mask != nil {
		if g.mask, err = on.planDrawing(l.mask, pics, fx, false, at); err != nil {
			return nil, err
		}
	}
	if !look.blur.none() || look.glows || look.shadow[3] > 0 || look.grade.soft() {
		s.soft = s.box
	} else {
		for _, steps := range [][]step{g.steps, g.mask} {
			for _, child := range steps {
				if b := child.soft; !b.empty() {
					x, y := float64(g.origin.X), float64(g.origin.Y)
					s.soft = join(s.soft, box{b.x0 + x, b.y0 + y, b.x1 + x, b.y1 + y}.intersect(s.box))
				}
			}
		}
	}
	if st.clippedComplex {
		clip, err := c.clipStep(d, i, w, s.box, pics, start)
		if err != nil {
			return nil, err
		}
		clip.m[4] -= float64(g.origin.X)
		clip.m[5] -= float64(g.origin.Y)
		if l.mask != nil {
			clip.blend = core.CompositeDestinationIn
		} else {
			g.luminance = false
		}
		g.mask = append(g.mask, clip)
	}
	if l.mask != nil && g.mask == nil {
		// A mask that draws nothing hides all.
		g.mask = []step{}
	}
	s.group = g
	return []step{s}, nil
}

// mixes reports whether s looks different in a layer of its own than drawn
// straight on what is behind the layer.
func (s step) mixes() bool {
	return s.blend != core.CompositeSourceOver || s.group != nil && s.group.look.glows
}

// clipStep returns a step that is opaque where the clips on op i of d, in the
// state of w, let the pixels of b through. start is where d itself starts.
func (c Composition) clipStep(d *core.Drawing, i int, w *opWalker, b box, pics map[uint64]*picture, start placement) (step, error) {
	inv, _ := w.st.m.inverse()
	scale := c.scale()
	all := rect(inv, b.x0/scale, b.y0/scale, (b.x1-b.x0)/scale, (b.y1-b.y0)/scale).grow(1)
	fill := newDrawing()
	fill.SetAlpha(1).SetShadow(0, 0, 0, 0).SetComposite(core.CompositeSourceOver).SetFillColor(core.RGB(0xffffff)).
		BeginPath().Rect(float32(all.x0), float32(all.y0), float32(all.x1-all.x0), float32(all.y1-all.y0)).Fill()
	clip := *d
	clip.Ops = append(slices.Clone(d.Ops[:i]), fill.Ops...)
	img, m, err := c.rasterSegment(&clip, &run{ops: []int{len(clip.Ops) - 1}, box: b}, pics, start)
	return step{img: img, m: m, nearest: true, box: b}, err
}
