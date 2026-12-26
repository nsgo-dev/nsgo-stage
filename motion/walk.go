package motion

import (
	"image"
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

// opWalker follows the state of a drawing through its ops: what decides
// where each paint lands, whoever asks.
type opWalker struct {
	// scale is pixels per point, and bounds the pixels clips are cut to.
	scale  float64
	bounds box
	st     drawState
	stack  []drawState
	// path is the current path in its own points, and box bounds it in
	// the drawing's.
	path trackedPath
	box  box
	// canvas is where the canvas lies, from which a transform set anew
	// counts.
	canvas matrix
	// frameAt is where the drawing's surface lies in the frame, in pixels, and
	// framePixels how many the frame has, 0 when the surface is the frame.
	frameAt     image.Point
	framePixels int
}

// placement is where a drawing inside another starts: m maps its points to
// those of the composition, canvas those of its canvas, which only ever moves,
// and clip bounds its pixels when clipped. Where a camera placed the drawing its
// canvas is the drawing's own points, and placed is set, with flat on the
// surface of a tilted layer.
type placement struct {
	m, canvas matrix
	clipped   bool
	clip      box
	placed    bool
	flat      bool
	// seen is how much larger than its own size a camera shows the canvas, 1
	// when none does.
	seen float64
	// frameAt and framePixels are those of the walker of the drawing.
	frameAt     image.Point
	framePixels int
}

// unplaced is the placement of a drawing of its own.
var unplaced = placement{m: identity, canvas: identity, seen: 1}

func newOpWalker(scale float64, bounds box) *opWalker {
	return &opWalker{
		scale: scale, bounds: bounds, box: nothing, canvas: identity,
		st: drawState{
			m: identity, seen: 1, alpha: 1, lineWidth: 1, miterLimit: 10,
			fillColor: core.RGB(0), strokeColor: core.RGB(0),
			clipBounds: everything,
		},
	}
}

// place starts the walk of a drawing placed by at.
func (w *opWalker) place(at placement) {
	w.canvas, w.st.m = at.canvas, at.m
	w.st.placed, w.st.flat, w.st.seen = at.placed, at.flat, at.seen
	w.frameAt, w.framePixels = at.frameAt, at.framePixels
	w.st.hasClipRect, w.st.clipRect = at.clipped, at.clip
}

// op returns the op that places a drawing for a rasterizer, which starts from
// no transform.
func (at placement) op() core.DrawOp {
	m := at.m
	return core.DrawOp{
		Kind: core.DrawTransform, X1: float32(m[0]), Y1: float32(m[1]), X2: float32(m[2]), Y2: float32(m[3]),
		X: float32(m[4]), Y: float32(m[5]),
	}
}

// on returns op as it is on the canvas of at, moved back by dx, dy: what
// counts from the canvas is a transform set anew, and shadows, which no
// transform sizes but a camera does.
func (at placement) on(op core.DrawOp, dx, dy float32) core.DrawOp {
	if op.Kind == core.DrawShadow {
		return shadowAt(op, at.seen)
	}
	if op.Kind != core.DrawSetTransform {
		return op
	}
	if m := at.canvas; m[0] != 1 || m[1] != 0 || m[2] != 0 || m[3] != 1 {
		m = m.play(core.DrawOp{Kind: core.DrawTransform, X1: op.X1, Y1: op.Y1, X2: op.X2, Y2: op.Y2, X: op.X, Y: op.Y})
		op.X1, op.Y1, op.X2, op.Y2 = float32(m[0]), float32(m[1]), float32(m[2]), float32(m[3])
		op.X, op.Y = float32(m[4])-dx, float32(m[5])-dy
		return op
	}
	op.X += float32(at.canvas[4]) - dx
	op.Y += float32(at.canvas[5]) - dy
	return op
}

// shadowAt returns op, which sets a shadow, k times as large.
func shadowAt(op core.DrawOp, k float64) core.DrawOp {
	if k != 1 {
		op.X, op.Y, op.X1 = float32(float64(op.X)*k), float32(float64(op.Y)*k), float32(float64(op.X1)*k)
	}
	return op
}

// apply takes the state op of d leaves; an op that paints leaves it alone.
func (w *opWalker) apply(d *core.Drawing, op core.DrawOp) {
	k, st, tp := op.Kind, &w.st, &w.path
	if k.BuildsPath() {
		w.box = w.box.trace(st.m, op)
		tol := 0.25 / max(st.m.norm()*w.scale, 1e-3)
		switch k {
		case core.DrawMoveTo:
			tp.moveTo(float64(op.X), float64(op.Y))
		case core.DrawLineTo:
			tp.lineTo(float64(op.X), float64(op.Y))
		case core.DrawQuadTo:
			tp.quadTo(float64(op.X1), float64(op.Y1), float64(op.X), float64(op.Y), tol)
		case core.DrawCubicTo:
			tp.cubicTo(float64(op.X1), float64(op.Y1), float64(op.X2), float64(op.Y2), float64(op.X), float64(op.Y), tol)
		case core.DrawArc:
			r := float64(op.R())
			tp.arc(float64(op.X), float64(op.Y), r, float64(op.A0()), float64(op.A1()), op.CCW(), tol)
		case core.DrawClosePath:
			tp.closePath()
		case core.DrawRect:
			if tp.kind == pathEmpty {
				tp.kind = pathRect
				tp.x, tp.y, tp.w, tp.h = float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
			} else if tp.kind != pathComplex {
				tp.ensurePoly(tol)
				x, y := float64(op.X), float64(op.Y)
				x1, y1 := x+float64(op.W), y+float64(op.H)
				tp.subs = append(tp.subs, pathSub{
					pts:    [][2]float64{{x, y}, {x1, y}, {x1, y1}, {x, y1}},
					closed: true,
				})
				tp.curX, tp.curY, tp.hasCur = x, y, true
			}
		case core.DrawRoundRect:
			if tp.kind == pathEmpty {
				tp.kind = pathRoundRect
				tp.x, tp.y, tp.w, tp.h, tp.r = float64(op.X), float64(op.Y), float64(op.W), float64(op.H), float64(op.R())
			} else if tp.kind != pathComplex {
				tp.ensurePoly(tol)
				pts := flattenRoundRect(float64(op.X), float64(op.Y), float64(op.W), float64(op.H), float64(op.R()), tol)
				if len(pts) > 0 {
					tp.subs = append(tp.subs, pathSub{pts: pts, closed: true})
					tp.curX, tp.curY, tp.hasCur = pts[0][0], pts[0][1], true
				}
			}
		case core.DrawEllipse:
			if tp.kind == pathEmpty {
				tp.kind = pathEllipse
				tp.x, tp.y, tp.rx, tp.ry = float64(op.X), float64(op.Y), float64(op.R()), float64(op.RY())
			} else if tp.kind != pathComplex {
				tp.ensurePoly(tol)
				pts := flattenEllipse(float64(op.X), float64(op.Y), float64(op.R()), float64(op.RY()), tol)
				if len(pts) > 0 {
					tp.subs = append(tp.subs, pathSub{pts: pts, closed: true})
					tp.curX, tp.curY, tp.hasCur = pts[0][0], pts[0][1], true
				}
			}
		}
		return
	}
	switch k {
	case core.DrawBeginPath:
		w.box = nothing
		tp.reset()
	case core.DrawSave:
		w.stack = append(w.stack, *st)
	case core.DrawRestore:
		if n := len(w.stack); n > 0 {
			*st, w.stack = w.stack[n-1], w.stack[:n-1]
		}
	case core.DrawTranslate, core.DrawScale, core.DrawRotate, core.DrawTransform, core.DrawSetTransform:
		st.m = st.m.play(op)
		if k == core.DrawSetTransform {
			st.m = w.canvas.mul(st.m)
		}
	case core.DrawAlpha:
		st.alpha = op.A()
	case core.DrawClip:
		st.clipBounds = st.clipBounds.intersect(w.box)
		if !st.clippedComplex && tp.kind == pathRect && axisAlignedTransform(st.m) {
			r := rect(matrix{w.scale, 0, 0, w.scale, 0, 0}.mul(st.m), tp.x, tp.y, tp.w, tp.h).intersect(w.bounds)
			if st.hasClipRect {
				r = r.intersect(st.clipRect)
			}
			st.hasClipRect = true
			st.clipRect = r
		} else {
			st.clippedComplex = true
		}
	case core.DrawShadow:
		st.shadow = shadowAt(op, st.seen)
	case core.DrawComposite:
		st.composite = op.Composite()
	case core.DrawLineWidth:
		st.lineWidth = float64(op.W)
	case core.DrawLineCap:
		st.lineCap = op.Cap()
	case core.DrawLineJoin:
		st.lineJoin = op.Join()
	case core.DrawMiterLimit:
		st.miterLimit = float64(op.W)
	case core.DrawFillColor:
		st.fillColor = op.Color
		st.fillGrad = nil
	case core.DrawFillGradient:
		st.fillGrad = d.OpGradient(&op)
	case core.DrawStrokeColor:
		st.strokeColor = op.Color
		st.strokeGrad = nil
	case core.DrawStrokeGradient:
		st.strokeGrad = d.OpGradient(&op)
	case core.DrawLineDash:
		if dash := d.OpDash(&op); dash != nil && len(*dash) > 0 {
			st.dash = *dash
		} else {
			st.dash = nil
		}
	case core.DrawLineDashOffset:
		st.dashOffset = float64(op.X)
	}
}

// play returns m after op, when op transforms.
func (m matrix) play(op core.DrawOp) matrix {
	switch op.Kind {
	case core.DrawTranslate:
		return m.mul(matrix{1, 0, 0, 1, float64(op.X), float64(op.Y)})
	case core.DrawScale:
		return m.mul(matrix{float64(op.X), 0, 0, float64(op.Y), 0, 0})
	case core.DrawRotate:
		s, c := math.Sincos(float64(op.A()))
		return m.mul(matrix{c, s, -s, c, 0, 0})
	case core.DrawTransform:
		return m.mul(matrix{float64(op.X1), float64(op.Y1), float64(op.X2), float64(op.Y2), float64(op.X), float64(op.Y)})
	case core.DrawSetTransform:
		return matrix{float64(op.X1), float64(op.Y1), float64(op.X2), float64(op.Y2), float64(op.X), float64(op.Y)}
	}
	return m
}

// trace grows b by what op adds to the path, mapped by m.
func (b box) trace(m matrix, op core.DrawOp) box {
	switch op.Kind {
	case core.DrawMoveTo, core.DrawLineTo:
		return b.add(m.apply(float64(op.X), float64(op.Y)))
	case core.DrawQuadTo:
		return b.add(m.apply(float64(op.X1), float64(op.Y1))).add(m.apply(float64(op.X), float64(op.Y)))
	case core.DrawCubicTo:
		return b.add(m.apply(float64(op.X1), float64(op.Y1))).add(m.apply(float64(op.X2), float64(op.Y2))).
			add(m.apply(float64(op.X), float64(op.Y)))
	case core.DrawArc:
		r := float64(op.R())
		return b.union(rect(m, float64(op.X)-r, float64(op.Y)-r, 2*r, 2*r))
	case core.DrawRect, core.DrawRoundRect:
		return b.union(rect(m, float64(op.X), float64(op.Y), float64(op.W), float64(op.H)))
	case core.DrawEllipse:
		return b.union(rect(m, float64(op.X-op.R()), float64(op.Y-op.RY()), 2*float64(op.R()), 2*float64(op.RY())))
	}
	return b
}

// projection maps points of a drawing to pixels of the frame, through
// whatever pictures and 3D transforms stand between them: (x, y) maps to
// the first two rows' sums over the third's.
type projection [9]float64

func projectionOf(m matrix) projection {
	return projection{m[0], m[2], m[4], m[1], m[3], m[5], 0, 0, 1}
}

// mul returns p after q: q applied first.
func (p projection) mul(q projection) projection {
	var out projection
	for r := range 3 {
		for c := range 3 {
			out[3*r+c] = p[3*r]*q[c] + p[3*r+1]*q[3+c] + p[3*r+2]*q[6+c]
		}
	}
	return out
}

// apply reports false for a point behind the viewer.
func (p projection) apply(x, y float64) (px, py float64, ok bool) {
	w := p[6]*x + p[7]*y + p[8]
	if w <= 1e-4 {
		return 0, 0, false
	}
	return (p[0]*x + p[1]*y + p[2]) / w, (p[3]*x + p[4]*y + p[5]) / w, true
}

// rect returns the box covering the rectangle x, y, w, h, and false when
// part of it is behind the viewer.
func (p projection) rect(x, y, w, h float64) (box, bool) {
	b := nothing
	for _, c := range [4][2]float64{{x, y}, {x + w, y}, {x, y + h}, {x + w, y + h}} {
		px, py, ok := p.apply(c[0], c[1])
		if !ok {
			return nothing, false
		}
		b = b.add(px, py)
	}
	return b, true
}

// textRun is a text a frame draws and where it lands.
type textRun struct {
	op        core.DrawOp
	text      string
	font      core.Font
	lineWidth float64
	// x, y is where its baseline starts, w its width, ascent and descent
	// its line's reach from the baseline, in points that to maps to the
	// frame's pixels.
	x, y, w, ascent, descent float64
	to                       projection
	// box covers its line in pixels, em is its font size in them, and
	// clip bounds what clips and pictures' edges let through.
	box  box
	em   float64
	clip box
	// alpha is how opaque it is drawn, its color's alpha included.
	alpha float64
	// joining means a transition between scenes draws it.
	joining bool
}

// textWalk finds the texts of a frame's drawing, those inside pictures,
// 3D transforms and transitions included.
type textWalk struct {
	pics map[uint64]*picture
	fx   map[uint64]*effectEntry
	// spans are the ops transitions drew.
	spans []opSpan
	runs  []textRun
}

// opSpan is a run of a drawing's ops, from up to before to.
type opSpan struct {
	d        *core.Drawing
	from, to int
}

func (t *textWalk) joining(d *core.Drawing, op int) bool {
	for _, s := range t.spans {
		if s.d == d && s.from <= op && op < s.to {
			return true
		}
	}
	return false
}

// drawing walks d, whose points to maps to pixels, drawn at alpha within
// clip.
func (t *textWalk) drawing(d *core.Drawing, to projection, clip box, alpha float64, joining bool) {
	if d == nil {
		return
	}
	w := newOpWalker(1, everything)
	for i, op := range d.Ops {
		w.apply(d, op)
		k := op.Kind
		if k != core.DrawFillText && k != core.DrawStrokeText && k != core.DrawImage {
			continue
		}
		st := &w.st
		at := to.mul(projectionOf(st.m))
		a := alpha * float64(min(max(st.alpha, 0), 1))
		within := clip
		if st.clipBounds != everything {
			c := st.clipBounds
			if c.empty() {
				continue
			}
			if b, ok := to.rect(c.x0, c.y0, c.x1-c.x0, c.y1-c.y0); ok {
				within = within.intersect(b)
			}
		}
		joins := joining || t.joining(d, i)
		if k != core.DrawImage {
			t.text(d, op, st, at, within, a, joins)
			continue
		}
		if op.Tinted() {
			a *= float64(op.Color&0xff) / 255
		}
		if p := pictureOf(d, op, t.pics); p != nil {
			t.picture(p, op, at, within, a, joins)
			continue
		}
		e := effectOf(d, op, t.fx)
		if e == nil {
			continue
		}
		switch e.kind {
		case effect3D:
			if e.img.URI != pictureURI || t.pics[e.img.Version] == nil {
				continue
			}
			x, y, ew, eh := float64(op.X), float64(op.Y), float64(e.w), float64(e.h)
			if _, _, visible := project3DQuad(x, y, ew, eh, 0, 0, e.tr3d, st.m, 1, 1, 1); !visible {
				continue
			}
			m := place3D(x, y, ew, eh, e.tr3d, st.m, 1)
			flat := projection{m[0], m[4], m[12], m[1], m[5], m[13], m[3], m[7], m[15]}
			if e.tr3d.Tint != 0 {
				a *= float64(e.tr3d.Tint&0xff) / 255
			}
			t.picture(t.pics[e.img.Version], core.DrawOp{W: e.w, H: e.h}, to.mul(flat), within, a, joins)
		case effectLayer:
			if p := e.layer.place; p != nil {
				if p[6] == 0 && p[7] == 0 && p[8] < nearest {
					continue
				}
				at = at.mul(*p)
			}
			t.drawing(e.layer.drawing, at, within, a, joins)
		case effectTransition:
			// A shader bends the scenes on their way; where they rest is
			// where their texts belong.
			at := at.mul(projectionOf(matrix{1, 0, 0, 1, float64(op.X), float64(op.Y)}))
			t.drawing(e.transition.from, at, within, a, true)
			t.drawing(e.transition.to, at, within, a, true)
		}
	}
}

// picture walks p as op draws it, to mapping op's points to pixels.
func (t *textWalk) picture(p *picture, op core.DrawOp, to projection, clip box, alpha float64, joining bool) {
	pw, ph := float64(p.size.Width), float64(p.size.Height)
	w, h := float64(op.W), float64(op.H)
	if w == 0 && h == 0 {
		w, h = pw, ph
	}
	// The part of the picture drawn.
	sx, sy, sw, sh := float64(op.X1), float64(op.Y1), float64(op.X2), float64(op.Y2)
	if sw == 0 && sh == 0 {
		sx, sy, sw, sh = 0, 0, pw, ph
	}
	if sw <= 0 || sh <= 0 {
		return
	}
	b, ok := to.rect(float64(op.X), float64(op.Y), w, h)
	if !ok {
		return
	}
	kx, ky := w/sw, h/sh
	at := to.mul(projectionOf(matrix{kx, 0, 0, ky, float64(op.X) - sx*kx, float64(op.Y) - sy*ky}))
	t.drawing(p.drawing, at, clip.intersect(b), alpha, joining)
}

func (t *textWalk) text(d *core.Drawing, op core.DrawOp, st *drawState, to projection, clip box, alpha float64, joining bool) {
	color, plain := st.fillColor, st.fillGrad == nil
	if op.Kind == core.DrawStrokeText {
		color, plain = st.strokeColor, st.strokeGrad == nil
	}
	if plain {
		alpha *= float64(color&0xff) / 255
	}
	text, font := d.OpText(&op), d.OpFont(&op)
	if font.Size <= 0 {
		return
	}
	m := d.TextMetrics(text, font)
	r := textRun{
		op: op, text: text, font: font, lineWidth: st.lineWidth, to: to, clip: clip, alpha: alpha, joining: joining,
		x: float64(op.X + op.X1), y: float64(op.Y + op.Y1),
		w: float64(m.Width), ascent: float64(m.Ascent), descent: float64(m.Descent),
	}
	var ok bool
	if r.box, ok = to.rect(r.x, r.y-r.ascent, r.w, r.ascent+r.descent); !ok {
		return
	}
	// The font size where the line's middle lands.
	x0, y0, ok0 := to.apply(r.x+r.w/2, r.y)
	x1, y1, ok1 := to.apply(r.x+r.w/2, r.y-float64(font.Size))
	if r.em = math.Hypot(x1-x0, y1-y0); !ok0 || !ok1 || !(r.em > 0) {
		return
	}
	t.runs = append(t.runs, r)
}
