package motion

import (
	"errors"
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

type stepKind uint8

const (
	stepLayer stepKind = iota
	stepRawImage
	stepText
	step3D
	stepBackdropBlur
	stepGlass
	stepTransition
	stepSDF2D
	stepPoly2D
	stepSDF2DGrad
	stepPoly2DGrad
)

type gpuTextReq struct {
	key           textTexKey
	text          string
	font          core.Font
	color         core.Color
	textRendering core.TextRendering
	effScale      float64
	pw, ph        int
	rw, rh        float64
	padL, padT    float64
}

type textTexKey struct {
	fontGen       uint64
	text          string
	family        string
	language      string
	size          core.Points
	weight        core.FontWeight
	italic        bool
	variant       core.FontVariant
	color         core.Color
	textRendering core.TextRendering
	scaleQ        int32
	subXQ         int8
	subYQ         int8
}

type imgTexKey struct {
	pix *image.RGBA
	ver uint64
}

// step is one layer of a sample, composited over the steps before it:
// a picture placed by a transform, pixels rasterized from what the
// drawing draws between pictures, a 3D-transformed image, a backdrop
// blur, a Liquid Glass surface, or an offscreen scene transition.
type step struct {
	kind stepKind
	pic  *picture
	img  *image.RGBA
	// m maps the unit square of the picture's pixels, border included,
	// or of img, to the frame's pixels (for stepLayer / stepRawImage / stepText).
	m       matrix
	uvMin   [2]float32
	uvMax   [2]float32
	imgVer  uint64
	textReq *gpuTextReq
	tint    [4]float32
	nearest bool
	blend   core.CompositeOp
	// Optional hardware scissor clip rectangle (x, y, w, h) in screen pixels.
	hasScissor bool
	scissor    [4]int32
	// box bounds the pixels the step covers.
	box box

	// 3D quad homogeneous clip-space vertices (TL, TR, BR, BL) for step3D.
	clip [4][4]float32

	// Backdrop blur / Glass parameters.
	blurRadius    float32
	boxSize       [2]float32
	radii         [4]float32
	alpha         float32
	hasColor      bool
	colorMat      colorMatrix5
	glassP0       [4]float32
	glassP2       [4]float32
	glassP3       [4]float32
	localToScreen matrix

	// Offscreen scene transition parameters (for stepTransition).
	fromSteps      []step
	toSteps        []step
	transKind      transitionKind
	transProgress  float32
	transParams    [8]float32
	transBlurFrom  float32
	transBlurTo    float32
	transShader    string
	transShaderKey uint64
	trans3D        []trans3DQuad

	// Batched GPU 2D vertices for stepSDF2D, stepPoly2D, stepSDF2DGrad, stepPoly2DGrad.
	sdfVerts  []float32
	polyVerts []float32
	grad      [gradUniformFloats]float32
}

// matrix is a canvas transform: (x, y) maps to (a*x + c*y + e,
// b*x + d*y + f).
type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

// mul returns m after n: n applied first.
func (m matrix) mul(n matrix) matrix {
	return matrix{
		m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5],
	}
}

func (m matrix) apply(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

// norm bounds how much m stretches a length.
func (m matrix) norm() float64 {
	return max(math.Abs(m[0])+math.Abs(m[2]), math.Abs(m[1])+math.Abs(m[3]))
}

// box is a rectangle of pixels, empty when x0 >= x1 or y0 >= y1.
type box struct{ x0, y0, x1, y1 float64 }

var nothing = box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}

func (b box) empty() bool { return !(b.x0 < b.x1 && b.y0 < b.y1) }

func (b box) union(o box) box {
	return box{min(b.x0, o.x0), min(b.y0, o.y0), max(b.x1, o.x1), max(b.y1, o.y1)}
}

func (b box) add(x, y float64) box { return b.union(box{x, y, x, y}) }

func (b box) grow(by float64) box { return box{b.x0 - by, b.y0 - by, b.x1 + by, b.y1 + by} }

func (b box) overlaps(o box) bool {
	return !b.empty() && !o.empty() && b.x0 < o.x1 && o.x0 < b.x1 && b.y0 < o.y1 && o.y0 < b.y1
}

// rect returns the box covering the rectangle x, y, w, h under m.
func rect(m matrix, x, y, w, h float64) box {
	b := nothing
	for _, p := range [4][2]float64{{x, y}, {x + w, y}, {x, y + h}, {x + w, y + h}} {
		b = b.add(m.apply(p[0], p[1]))
	}
	return b
}

// drawState is the part of a drawing's state that decides where a
// paint lands and how a picture composites.
type drawState struct {
	m              matrix
	alpha          float32
	clippedComplex bool
	hasClipRect    bool
	clipRect       box
	composite      core.CompositeOp
	shadow         core.DrawOp
	lineWidth      float64
	lineCap        core.LineCap
	lineJoin       core.LineJoin
	miterLimit     float64
	fillColor      core.Color
	fillGrad       *core.CanvasGradient
	strokeColor    core.Color
	strokeGrad     *core.CanvasGradient
	dash           []float32
	dashOffset     float64
}

func (st drawState) scissorRect(w, h int) ([4]int32, bool, bool) {
	if !st.hasClipRect {
		return [4]int32{}, false, true
	}
	x0 := int32(math.Round(st.clipRect.x0))
	y0 := int32(math.Round(st.clipRect.y0))
	x1 := int32(math.Round(st.clipRect.x1))
	y1 := int32(math.Round(st.clipRect.y1))
	x0 = min(max(x0, 0), int32(w))
	y0 = min(max(y0, 0), int32(h))
	x1 = min(max(x1, 0), int32(w))
	y1 = min(max(y1, 0), int32(h))
	if x1 <= x0 || y1 <= y0 {
		return [4]int32{}, true, false
	}
	return [4]int32{x0, y0, x1 - x0, y1 - y0}, true, true
}

func (st drawState) clipBox(b box) box {
	if !st.hasClipRect {
		return b
	}
	return box{
		max(b.x0, st.clipRect.x0),
		max(b.y0, st.clipRect.y0),
		min(b.x1, st.clipRect.x1),
		min(b.y1, st.clipRect.y1),
	}
}

func axisAlignedTransform(m matrix) bool {
	return (math.Abs(m[1]) < 1e-6 && math.Abs(m[2]) < 1e-6) ||
		(math.Abs(m[0]) < 1e-6 && math.Abs(m[3]) < 1e-6)
}

// run is what a drawing draws between pictures: the paint ops in it and
// the pixels they cover.
type run struct {
	ops []int
	box box
}

// plan splits a sample's drawing into the steps that composite it: each
// picture drawn where a transform, alpha and tint alone place it, each
// effect (backdrop blur, Liquid Glass, 3D transform), and what is drawn
// around them rasterized as small as it covers. What is drawn between
// pictures goes with what is drawn after the next picture when either
// misses that picture, so that few rasterize. A picture under a clip, a
// shadow or another composite operator is rasterized with what is around
// it, and a drawing without effects that clears or composites otherwise
// is rasterized whole.
func (c Composition) plan(d *core.Drawing, pics map[uint64]*picture, fx map[uint64]*effectEntry) ([]step, error) {
	return c.planDrawing(d, pics, fx, true)
}

func (c Composition) planDrawing(d *core.Drawing, pics map[uint64]*picture, fx map[uint64]*effectEntry, skipBG bool) ([]step, error) {
	if d == nil || len(d.Ops) == 0 {
		return nil, nil
	}
	hasFX := hasEffects(d, fx)
	whole := func() ([]step, error) {
		img, err := c.rasterResolved(d, pics)
		return []step{{img: img, m: matrix{float64(c.Width), 0, 0, float64(c.Height), 0, 0}, nearest: true}}, err
	}
	if !hasFX && (len(d.Slots) > 0 || len(d.ViewPaints) > 0) {
		return whole()
	}
	scale := c.scale()
	frame := box{0, 0, float64(c.Width), float64(c.Height)}
	px := matrix{scale, 0, 0, scale, 0, 0}
	st := drawState{
		m: identity, alpha: 1, lineWidth: 1, miterLimit: 10,
		fillColor: core.RGB(0), strokeColor: core.RGB(0),
	}
	var stack []drawState
	path := nothing
	var tp trackedPath
	var steps []step
	var segs []*run
	cur := &run{box: nothing}
	// The background, when the compositor clears to it, is not drawn.
	skip := 0
	if skipBG {
		skip, _ = c.clearColor()
	}
	// flush ends the segment under way, before a picture or effect.
	flush := func() {
		if len(cur.ops) == 0 {
			return
		}
		// Join the last segment if one of the two misses the pictures
		// after it. Never merge across effects (which read the backdrop
		// or project in 3D).
		last := -1
		for i := len(steps) - 1; i >= 0; i-- {
			if steps[i].kind == stepLayer && steps[i].pic == nil {
				last = i
				break
			}
		}
		if last >= 0 {
			prev := segs[last]
			downOK, upOK := true, true
			for _, s := range steps[last+1:] {
				if s.blend != core.CompositeSourceOver ||
					(s.kind != stepLayer && s.kind != stepRawImage && s.kind != stepText &&
						s.kind != stepSDF2D && s.kind != stepPoly2D &&
						s.kind != stepSDF2DGrad && s.kind != stepPoly2DGrad) {
					downOK, upOK = false, false
					break
				}
				downOK = downOK && !cur.box.overlaps(s.box)
				upOK = upOK && !prev.box.overlaps(s.box)
			}
			switch {
			case downOK:
				prev.ops = append(prev.ops, cur.ops...)
				prev.box = prev.box.union(cur.box)
				steps[last].box = prev.box
				cur = &run{box: nothing}
				return
			case upOK:
				cur.ops = append(prev.ops, cur.ops...)
				cur.box = prev.box.union(cur.box)
				steps = append(steps[:last], steps[last+1:]...)
				segs = append(segs[:last], segs[last+1:]...)
			}
		}
		steps = append(steps, step{box: cur.box})
		segs = append(segs, cur)
		cur = &run{box: nothing}
	}
	for i, op := range d.Ops {
		k := op.Kind
		if k.BuildsPath() {
			tol := 0.25 / max(st.m.norm()*scale, 1e-3)
			switch k {
			case core.DrawMoveTo:
				path = path.add(st.m.apply(float64(op.X), float64(op.Y)))
				tp.moveTo(float64(op.X), float64(op.Y))
			case core.DrawLineTo:
				path = path.add(st.m.apply(float64(op.X), float64(op.Y)))
				tp.lineTo(float64(op.X), float64(op.Y))
			case core.DrawQuadTo:
				path = path.add(st.m.apply(float64(op.X1), float64(op.Y1))).add(st.m.apply(float64(op.X), float64(op.Y)))
				tp.quadTo(float64(op.X1), float64(op.Y1), float64(op.X), float64(op.Y), tol)
			case core.DrawCubicTo:
				path = path.add(st.m.apply(float64(op.X1), float64(op.Y1))).add(st.m.apply(float64(op.X2), float64(op.Y2))).
					add(st.m.apply(float64(op.X), float64(op.Y)))
				tp.cubicTo(float64(op.X1), float64(op.Y1), float64(op.X2), float64(op.Y2), float64(op.X), float64(op.Y), tol)
			case core.DrawArc:
				r := float64(op.R)
				path = path.union(rect(st.m, float64(op.X)-r, float64(op.Y)-r, 2*r, 2*r))
				tp.arc(float64(op.X), float64(op.Y), r, float64(op.A0), float64(op.A1), op.CCW, tol)
			case core.DrawClosePath:
				tp.closePath()
			case core.DrawRect:
				path = path.union(rect(st.m, float64(op.X), float64(op.Y), float64(op.W), float64(op.H)))
				if tp.kind == pathEmpty {
					tp.kind = pathRect
					tp.x, tp.y, tp.w, tp.h = float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
				} else if tp.kind != pathComplex {
					tp.ensurePoly(tol)
					x, y, w, h := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
					tp.subs = append(tp.subs, pathSub{
						pts:    [][2]float64{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}},
						closed: true,
					})
					tp.curX, tp.curY, tp.hasCur = x, y, true
				}
			case core.DrawRoundRect:
				path = path.union(rect(st.m, float64(op.X), float64(op.Y), float64(op.W), float64(op.H)))
				if tp.kind == pathEmpty {
					tp.kind = pathRoundRect
					tp.x, tp.y, tp.w, tp.h, tp.r = float64(op.X), float64(op.Y), float64(op.W), float64(op.H), float64(op.R)
				} else if tp.kind != pathComplex {
					tp.ensurePoly(tol)
					pts := flattenRoundRect(float64(op.X), float64(op.Y), float64(op.W), float64(op.H), float64(op.R), tol)
					if len(pts) > 0 {
						tp.subs = append(tp.subs, pathSub{pts: pts, closed: true})
						tp.curX, tp.curY, tp.hasCur = pts[0][0], pts[0][1], true
					}
				}
			case core.DrawEllipse:
				path = path.union(rect(st.m, float64(op.X-op.R), float64(op.Y-op.RY), 2*float64(op.R), 2*float64(op.RY)))
				if tp.kind == pathEmpty {
					tp.kind = pathEllipse
					tp.x, tp.y, tp.rx, tp.ry = float64(op.X), float64(op.Y), float64(op.R), float64(op.RY)
				} else if tp.kind != pathComplex {
					tp.ensurePoly(tol)
					pts := flattenEllipse(float64(op.X), float64(op.Y), float64(op.R), float64(op.RY), tol)
					if len(pts) > 0 {
						tp.subs = append(tp.subs, pathSub{pts: pts, closed: true})
						tp.curX, tp.curY, tp.hasCur = pts[0][0], pts[0][1], true
					}
				}
			}
			continue
		}
		switch k {
		case core.DrawBeginPath:
			path = nothing
			tp.reset()
		case core.DrawSave:
			stack = append(stack, st)
		case core.DrawRestore:
			if n := len(stack); n > 0 {
				st, stack = stack[n-1], stack[:n-1]
			}
		case core.DrawTranslate:
			st.m = st.m.mul(matrix{1, 0, 0, 1, float64(op.X), float64(op.Y)})
		case core.DrawScale:
			st.m = st.m.mul(matrix{float64(op.X), 0, 0, float64(op.Y), 0, 0})
		case core.DrawRotate:
			s, c := math.Sincos(float64(op.A))
			st.m = st.m.mul(matrix{c, s, -s, c, 0, 0})
		case core.DrawTransform:
			st.m = st.m.mul(matrix{float64(op.X1), float64(op.Y1), float64(op.X2), float64(op.Y2), float64(op.X), float64(op.Y)})
		case core.DrawSetTransform:
			st.m = matrix{float64(op.X1), float64(op.Y1), float64(op.X2), float64(op.Y2), float64(op.X), float64(op.Y)}
		case core.DrawAlpha:
			st.alpha = op.A
		case core.DrawClip:
			if !st.clippedComplex && tp.kind == pathRect && axisAlignedTransform(st.m) {
				r := rect(px.mul(st.m), tp.x, tp.y, tp.w, tp.h)
				r = box{max(r.x0, frame.x0), max(r.y0, frame.y0), min(r.x1, frame.x1), min(r.y1, frame.y1)}
				if st.hasClipRect {
					r = box{max(r.x0, st.clipRect.x0), max(r.y0, st.clipRect.y0), min(r.x1, st.clipRect.x1), min(r.y1, st.clipRect.y1)}
				}
				st.hasClipRect = true
				st.clipRect = r
			} else {
				st.clippedComplex = true
			}
		case core.DrawShadow:
			st.shadow = op
		case core.DrawComposite:
			st.composite = op.Composite
		case core.DrawLineWidth:
			st.lineWidth = float64(op.W)
		case core.DrawLineCap:
			st.lineCap = op.Cap
		case core.DrawLineJoin:
			st.lineJoin = op.Join
		case core.DrawMiterLimit:
			st.miterLimit = float64(op.W)
		case core.DrawFillColor:
			st.fillColor = op.Color
			st.fillGrad = nil
		case core.DrawFillGradient:
			st.fillGrad = op.Gradient
		case core.DrawStrokeColor:
			st.strokeColor = op.Color
			st.strokeGrad = nil
		case core.DrawStrokeGradient:
			st.strokeGrad = op.Gradient
		case core.DrawLineDash:
			if op.Dash != nil && len(*op.Dash) > 0 {
				st.dash = *op.Dash
			} else {
				st.dash = nil
			}
		case core.DrawLineDashOffset:
			st.dashOffset = float64(op.X)
		}
		if !k.Paints() || i < skip {
			continue
		}
		if !hasFX && (k == core.DrawClear || !gpuBlendSupported(st.composite)) {
			return whole()
		}
		if (k == core.DrawFill || k == core.DrawStroke) && !st.clippedComplex && st.shadow.Color&0xff == 0 &&
			gpuBlendSupported(st.composite) && op.Shader == (core.ShaderPaint{}) {
			if st.alpha <= 0 {
				continue
			}
			scRect, hasSc, scOK := st.scissorRect(c.Width, c.Height)
			if !scOK {
				continue
			}
			stroke := k == core.DrawStroke
			var paint gpu2dPaint
			var paintOK bool
			if stroke {
				paint, paintOK = resolveGPU2DPaint(st.strokeColor, st.strokeGrad, st.alpha)
			} else {
				paint, paintOK = resolveGPU2DPaint(st.fillColor, st.fillGrad, st.alpha)
			}
			if paintOK {
				handled := false
				// Try analytic SDF first for Rect/RoundRect/Ellipse.
				if tp.kind == pathRect || tp.kind == pathRoundRect || tp.kind == pathEllipse {
					if !paint.isGeneral {
						var base []float32
						merge := len(cur.ops) == 0 && len(steps) > 0 && steps[len(steps)-1].kind == stepSDF2D &&
							steps[len(steps)-1].blend == st.composite &&
							steps[len(steps)-1].hasScissor == hasSc && steps[len(steps)-1].scissor == scRect
						if merge {
							base = steps[len(steps)-1].sdfVerts
						}
						if verts, sb, ok := c.emitSDF2D(base, &tp, st, paint, scale, stroke); ok {
							sb = st.clipBox(sb)
							if !sb.empty() {
								if merge {
									steps[len(steps)-1].sdfVerts = verts
									steps[len(steps)-1].box = steps[len(steps)-1].box.union(sb)
								} else {
									flush()
									steps = append(steps, step{kind: stepSDF2D, sdfVerts: verts, box: sb, blend: st.composite, hasScissor: hasSc, scissor: scRect})
									segs = append(segs, nil)
								}
							}
							handled = true
						}
					} else if verts, sb, ok := c.emitSDF2D(nil, &tp, st, paint, scale, stroke); ok {
						sb = st.clipBox(sb)
						if !sb.empty() {
							flush()
							steps = append(steps, step{kind: stepSDF2DGrad, sdfVerts: verts, grad: paint.grad, box: sb, blend: st.composite, hasScissor: hasSc, scissor: scRect})
							segs = append(segs, nil)
						}
						handled = true
					}
				}
				// Polygon fill or stroke expansion (also handles non-uniformly
				// scaled/skewed or dashed Rect/RoundRect/Ellipse).
				if !handled && tp.kind != pathEmpty && tp.kind != pathComplex {
					subs := tp.subs
					if tp.kind != pathPoly {
						tmp := tp
						tmp.ensurePoly(0.25 / max(st.m.norm()*scale, 1e-3))
						subs = tmp.subs
					}
					if !stroke && !op.EvenOdd {
						if !paint.isGeneral {
							var base []float32
							merge := len(cur.ops) == 0 && len(steps) > 0 && steps[len(steps)-1].kind == stepPoly2D &&
								steps[len(steps)-1].blend == st.composite &&
								steps[len(steps)-1].hasScissor == hasSc && steps[len(steps)-1].scissor == scRect
							if merge {
								base = steps[len(steps)-1].polyVerts
							}
							if verts, sb, ok := c.emitPoly2D(base, subs, st, paint, scale); ok {
								sb = st.clipBox(sb)
								if !sb.empty() {
									if merge {
										steps[len(steps)-1].polyVerts = verts
										steps[len(steps)-1].box = steps[len(steps)-1].box.union(sb)
									} else {
										flush()
										steps = append(steps, step{kind: stepPoly2D, polyVerts: verts, box: sb, blend: st.composite, hasScissor: hasSc, scissor: scRect})
										segs = append(segs, nil)
									}
								}
								handled = true
							}
						} else if verts, sb, ok := c.emitPoly2D(nil, subs, st, paint, scale); ok {
							sb = st.clipBox(sb)
							if !sb.empty() {
								flush()
								steps = append(steps, step{kind: stepPoly2DGrad, polyVerts: verts, grad: paint.grad, box: sb, blend: st.composite, hasScissor: hasSc, scissor: scRect})
								segs = append(segs, nil)
							}
							handled = true
						}
					} else if stroke {
						if !paint.isGeneral {
							var base []float32
							merge := len(cur.ops) == 0 && len(steps) > 0 && steps[len(steps)-1].kind == stepPoly2D &&
								steps[len(steps)-1].blend == st.composite &&
								steps[len(steps)-1].hasScissor == hasSc && steps[len(steps)-1].scissor == scRect
							if merge {
								base = steps[len(steps)-1].polyVerts
							}
							if verts, sb, ok := c.emitStroke2D(base, subs, st, paint, scale); ok {
								sb = st.clipBox(sb)
								if !sb.empty() {
									if merge {
										steps[len(steps)-1].polyVerts = verts
										steps[len(steps)-1].box = steps[len(steps)-1].box.union(sb)
									} else {
										flush()
										steps = append(steps, step{kind: stepPoly2D, polyVerts: verts, box: sb, blend: st.composite, hasScissor: hasSc, scissor: scRect})
										segs = append(segs, nil)
									}
								}
								handled = true
							}
						} else if verts, sb, ok := c.emitStroke2D(nil, subs, st, paint, scale); ok {
							sb = st.clipBox(sb)
							if !sb.empty() {
								flush()
								steps = append(steps, step{kind: stepPoly2DGrad, polyVerts: verts, grad: paint.grad, box: sb, blend: st.composite, hasScissor: hasSc, scissor: scRect})
								segs = append(segs, nil)
							}
							handled = true
						}
					}
				}
				if handled {
					continue
				}
			}
		}
		if k == core.DrawImage {
			if e := effectOf(d, op, fx); e != nil {
				flush()
				s, ok, err := c.planEffect(e, op, st, px, pics, fx)
				if err != nil {
					return nil, err
				}
				if ok {
					scRect, hasSc, scOK := st.scissorRect(c.Width, c.Height)
					if !scOK {
						continue
					}
					s.hasScissor, s.scissor = hasSc, scRect
					s.box = st.clipBox(s.box)
					steps = append(steps, s)
					segs = append(segs, nil)
				}
				continue
			}
			if p := pictureOf(d, op, pics); p != nil && !st.clippedComplex && st.shadow.Color&0xff == 0 &&
				op.Shader == (core.ShaderPaint{}) && op.X2 == 0 && op.Y2 == 0 && gpuBlendSupported(st.composite) {
				scRect, hasSc, scOK := st.scissorRect(c.Width, c.Height)
				if !scOK {
					continue
				}
				flush()
				s := c.placed(p, op, st, px)
				s.blend = st.composite
				s.hasScissor, s.scissor = hasSc, scRect
				s.box = st.clipBox(s.box)
				steps = append(steps, s)
				segs = append(segs, nil)
				continue
			}
			if op.ImageIndex > 0 && int(op.ImageIndex) <= len(d.Images) {
				src := d.Images[op.ImageIndex-1]
				if src.Pixels != nil && !st.clippedComplex && st.shadow.Color&0xff == 0 &&
					op.Shader == (core.ShaderPaint{}) && gpuBlendSupported(st.composite) {
					scRect, hasSc, scOK := st.scissorRect(c.Width, c.Height)
					if !scOK {
						continue
					}
					if s, ok := c.placedRawImage(src, op, st, px); ok {
						s.blend = st.composite
						s.hasScissor, s.scissor = hasSc, scRect
						s.box = st.clipBox(s.box)
						if !s.box.empty() {
							flush()
							steps = append(steps, s)
							segs = append(segs, nil)
						}
						continue
					}
				}
			}
		}
		if k == core.DrawFillText && !st.clippedComplex && st.shadow.Color&0xff == 0 &&
			st.fillGrad == nil && op.Shader == (core.ShaderPaint{}) && gpuBlendSupported(st.composite) &&
			len(op.Font.Axes) == 0 && len(op.Font.Features) == 0 {
			if op.Text == "" || st.alpha <= 0 || st.fillColor&0xff == 0 {
				continue
			}
			scRect, hasSc, scOK := st.scissorRect(c.Width, c.Height)
			if !scOK {
				continue
			}
			if s, ok := c.placedText(d, op, st, px, scale); ok {
				s.blend = st.composite
				s.hasScissor, s.scissor = hasSc, scRect
				s.box = st.clipBox(s.box)
				if !s.box.empty() {
					flush()
					steps = append(steps, s)
					segs = append(segs, nil)
				}
				continue
			}
		}
		// What op paints, in pixels.
		var b box
		switch k {
		case core.DrawFill:
			b = path
		case core.DrawStroke:
			b = path.grow(st.lineWidth * max(st.miterLimit, 1) / 2 * st.m.norm())
		case core.DrawFillText, core.DrawStrokeText:
			size := float64(op.Font.Size)
			w := float64(d.MeasureText(op.Text, op.Font))
			b = rect(st.m, float64(op.X+op.X1)-size/2, float64(op.Y+op.Y1)-1.4*size, w+size, 2.2*size)
			if k == core.DrawStrokeText {
				b = b.grow(st.lineWidth * st.m.norm())
			}
		case core.DrawImage:
			w, h := float64(op.W), float64(op.H)
			if w == 0 && h == 0 && op.ImageIndex > 0 {
				size := d.Images[op.ImageIndex-1].Size
				w, h = float64(size.Width), float64(size.Height)
			}
			if w == 0 && h == 0 {
				b = box{math.Inf(-1), math.Inf(-1), math.Inf(1), math.Inf(1)}
			} else {
				b = rect(st.m, float64(op.X), float64(op.Y), w, h)
			}
		default:
			b = box{math.Inf(-1), math.Inf(-1), math.Inf(1), math.Inf(1)}
		}
		b = box{b.x0 * scale, b.y0 * scale, b.x1 * scale, b.y1 * scale}
		if sh := st.shadow; sh.Color&0xff != 0 {
			reach := (2*float64(sh.R) + math.Abs(float64(sh.X)) + math.Abs(float64(sh.Y))) * scale
			b = b.grow(reach)
		}
		b = b.grow(2)
		b = box{max(b.x0, frame.x0), max(b.y0, frame.y0), min(b.x1, frame.x1), min(b.y1, frame.y1)}
		if b.empty() {
			continue
		}
		cur.ops = append(cur.ops, i)
		cur.box = cur.box.union(b)
	}
	flush()
	for i, sg := range segs {
		if sg == nil {
			continue
		}
		img, m, err := c.rasterSegment(d, sg, pics)
		if err != nil {
			return nil, err
		}
		steps[i].img, steps[i].m, steps[i].nearest = img, m, true
	}
	return steps, nil
}

// planEffect builds the compositor step for an effect op.
func (c Composition) planEffect(e *effectEntry, op core.DrawOp, st drawState, px matrix, pics map[uint64]*picture, fx map[uint64]*effectEntry) (step, bool, error) {
	scale := c.scale()
	a := min(max(st.alpha, 0), 1)
	if a <= 0 {
		return step{}, false, nil
	}
	switch e.kind {
	case effectBackdropBlur:
		cm, filterBlur, hasColor := filtersMatrix(e.blur.Filters)
		radius := e.blur.Radius
		if radius <= 0 {
			radius = filterBlur
		}
		radiiPt := fitCorners(e.blur.Corners, e.blur.CornerRadius, e.w, e.h)
		sc := float32(scale)
		bw, bh := float64(e.w)*scale, float64(e.h)*scale
		l2s := px.mul(st.m).mul(matrix{1 / scale, 0, 0, 1 / scale, float64(op.X), float64(op.Y)})
		return step{
			kind:          stepBackdropBlur,
			blurRadius:    max(radius, 0) * sc,
			boxSize:       [2]float32{float32(bw), float32(bh)},
			radii:         [4]float32{radiiPt[0] * sc, radiiPt[1] * sc, radiiPt[2] * sc, radiiPt[3] * sc},
			alpha:         a,
			tint:          colorComponents(e.blur.Tint),
			hasColor:      hasColor,
			colorMat:      cm,
			localToScreen: l2s,
			box:           rect(l2s, 0, 0, bw, bh),
		}, true, nil

	case effectGlass:
		radii, p0, p1, p2, p3, blurPt := computeGlassUniforms(e.glass, e.w, e.h, scale)
		bw, bh := float64(e.w)*scale, float64(e.h)*scale
		l2s := px.mul(st.m).mul(matrix{1 / scale, 0, 0, 1 / scale, float64(op.X), float64(op.Y)})
		return step{
			kind:          stepGlass,
			blurRadius:    max(blurPt, 0) * float32(scale),
			boxSize:       [2]float32{float32(bw), float32(bh)},
			radii:         radii,
			alpha:         a,
			tint:          p1,
			glassP0:       p0,
			glassP2:       p2,
			glassP3:       p3,
			localToScreen: l2s,
			box:           rect(l2s, 0, 0, bw, bh),
		}, true, nil

	case effect3D:
		var p *picture
		var img *image.RGBA
		var bw, bh float64
		if e.img.URI == pictureURI && pics != nil {
			p = pics[e.img.Version]
		}
		if p != nil {
			bw, bh = float64(e.w)/float64(p.width), float64(e.h)/float64(p.height)
		} else {
			var err error
			img, err = c.resolveEffectImage(e.img, e.w, e.h)
			if err != nil {
				return step{}, false, err
			}
			b := img.Bounds()
			bw = float64(e.w) / float64(max(b.Dx()-2, 1))
			bh = float64(e.h) / float64(max(b.Dy()-2, 1))
		}
		clip, bounds, visible := project3DQuad(
			float64(op.X), float64(op.Y), float64(e.w), float64(e.h), bw, bh,
			e.tr3d, st.m, scale, float64(c.Width), float64(c.Height),
		)
		if !visible {
			return step{}, false, nil
		}
		tint := [4]float32{a, a, a, a}
		if e.tr3d.Tint != 0 {
			tc := colorComponents(e.tr3d.Tint)
			tint = [4]float32{tc[0] * tc[3] * a, tc[1] * tc[3] * a, tc[2] * tc[3] * a, tc[3] * a}
		}
		return step{
			kind:    step3D,
			pic:     p,
			img:     img,
			clip:    clip,
			tint:    tint,
			nearest: op.Sampling == core.ImageSamplingNearest,
			box:     bounds,
		}, true, nil

	case effectTransition:
		te := e.transition
		if te == nil {
			return step{}, false, nil
		}
		fromSteps, err := c.planDrawing(te.from, pics, fx, false)
		if err != nil {
			return step{}, false, err
		}
		toSteps, err := c.planDrawing(te.to, pics, fx, false)
		if err != nil {
			return step{}, false, err
		}
		sc := float32(scale)
		bw, bh := float64(e.w)*scale, float64(e.h)*scale
		l2s := px.mul(st.m).mul(matrix{1 / scale, 0, 0, 1 / scale, float64(op.X), float64(op.Y)})
		s := step{
			kind:           stepTransition,
			fromSteps:      fromSteps,
			toSteps:        toSteps,
			transKind:      te.kind,
			transProgress:  te.progress,
			transParams:    te.params,
			transBlurFrom:  max(te.blurFrom, 0) * sc,
			transBlurTo:    max(te.blurTo, 0) * sc,
			transShader:    te.shaderBody,
			transShaderKey: te.shaderKey,
			boxSize:        [2]float32{float32(bw), float32(bh)},
			alpha:          a,
			localToScreen:  l2s,
			box:            rect(l2s, 0, 0, bw, bh),
		}
		if te.kind == transFlip || te.kind == transCube || te.kind == transDoorway {
			place2d := st.m.mul(matrix{1, 0, 0, 1, float64(op.X), float64(op.Y)})
			s.trans3D = planTransition3D(te, float64(e.w), float64(e.h), place2d, a, scale, float64(c.Width), float64(c.Height))
		}
		return s, true, nil
	}
	return step{}, false, nil
}

// placed returns the step drawing picture p as op draws it in state st,
// px mapping points to pixels.
func (c Composition) placed(p *picture, op core.DrawOp, st drawState, px matrix) step {
	w, h := float64(op.W), float64(op.H)
	if w == 0 && h == 0 {
		w, h = float64(p.size.Width), float64(p.size.Height)
	}
	// The texture's unit square, a pixel wider on each side than the
	// picture, onto the rectangle drawn.
	bw, bh := w/float64(p.width), h/float64(p.height)
	place := matrix{w + 2*bw, 0, 0, h + 2*bh, float64(op.X) - bw, float64(op.Y) - bh}
	m := px.mul(st.m).mul(place)
	a := min(max(st.alpha, 0), 1)
	tint := [4]float32{a, a, a, a}
	if op.Tinted {
		r, g, b, ta := float32(op.Color>>24)/255, float32(op.Color>>16&0xff)/255, float32(op.Color>>8&0xff)/255, float32(op.Color&0xff)/255
		tint = [4]float32{r * ta * a, g * ta * a, b * ta * a, ta * a}
	}
	return step{pic: p, m: m, tint: tint, nearest: op.Sampling == core.ImageSamplingNearest, box: rect(m, 0, 0, 1, 1)}
}

// placedRawImage returns a GPU step drawing a pixel-backed core.ImageSource
// (such as a stage3d render, Frame.Clip video frame, or in-memory RGBA image)
// directly as a textured quad without CPU rasterization.
func (c Composition) placedRawImage(src core.ImageSource, op core.DrawOp, st drawState, px matrix) (step, bool) {
	if src.Pixels == nil {
		return step{}, false
	}
	b := src.Pixels.Bounds()
	pw, ph := b.Dx(), b.Dy()
	if pw <= 0 || ph <= 0 {
		return step{}, false
	}
	w, h := float64(op.W), float64(op.H)
	if w == 0 && h == 0 {
		w, h = float64(src.Size.Width), float64(src.Size.Height)
		if w == 0 && h == 0 {
			w, h = float64(pw), float64(ph)
		}
	}
	if w <= 0 || h <= 0 {
		return step{}, false
	}
	var place matrix
	uvMin := [2]float32{0, 0}
	uvMax := [2]float32{1, 1}
	if op.X2 == 0 && op.Y2 == 0 {
		bw, bh := w/float64(pw), h/float64(ph)
		place = matrix{w + 2*bw, 0, 0, h + 2*bh, float64(op.X) - bw, float64(op.Y) - bh}
	} else {
		iw, ih := float64(src.Size.Width), float64(src.Size.Height)
		if iw <= 0 || ih <= 0 {
			iw, ih = float64(pw), float64(ph)
		}
		u0 := (1 + float64(op.X1)/iw*float64(pw)) / float64(pw+2)
		v0 := (1 + float64(op.Y1)/ih*float64(ph)) / float64(ph+2)
		u1 := (1 + float64(op.X1+op.X2)/iw*float64(pw)) / float64(pw+2)
		v1 := (1 + float64(op.Y1+op.Y2)/ih*float64(ph)) / float64(ph+2)
		uvMin = [2]float32{float32(u0), float32(v0)}
		uvMax = [2]float32{float32(u1), float32(v1)}
		place = matrix{w, 0, 0, h, float64(op.X), float64(op.Y)}
	}
	m := px.mul(st.m).mul(place)
	a := min(max(st.alpha, 0), 1)
	if a <= 0 {
		return step{box: nothing}, true
	}
	tint := [4]float32{a, a, a, a}
	if op.Tinted {
		r, g, bl, ta := float32(op.Color>>24)/255, float32(op.Color>>16&0xff)/255, float32(op.Color>>8&0xff)/255, float32(op.Color&0xff)/255
		tint = [4]float32{r * ta * a, g * ta * a, bl * ta * a, ta * a}
	}
	frame := box{0, 0, float64(c.Width), float64(c.Height)}
	sb := rect(m, 0, 0, 1, 1)
	if !sb.overlaps(frame) {
		return step{box: nothing}, true
	}
	sb = box{max(sb.x0, 0), max(sb.y0, 0), min(sb.x1, frame.x1), min(sb.y1, frame.y1)}
	return step{
		kind:    stepRawImage,
		img:     src.Pixels,
		imgVer:  src.Version,
		m:       m,
		uvMin:   uvMin,
		uvMax:   uvMax,
		tint:    tint,
		nearest: op.Sampling == core.ImageSamplingNearest,
		box:     sb,
	}, true
}

// placedText returns a GPU step drawing FillText from a cached GPU glyph-run
// texture, rasterizing the text once per unique (text, font, color, scale).
func (c Composition) placedText(d *core.Drawing, op core.DrawOp, st drawState, px matrix, scale float64) (step, bool) {
	iso, ok := isotropicScale(st.m)
	if !ok || op.Font.Size <= 0 {
		return step{}, false
	}
	effScale := iso * scale
	if effScale <= 0 {
		return step{}, false
	}
	size := float64(op.Font.Size)
	tw := float64(d.MeasureText(op.Text, op.Font))
	padL, padT := size*0.5, size*1.5
	boxW, boxH := tw+size+1, 2.3*size+1
	pw, ph := pixelsFor(float32(boxW), effScale), pixelsFor(float32(boxH), effScale)
	if pw > 4096 || ph > 4096 {
		return step{}, false
	}
	rw, rh := float64(pw)/effScale, float64(ph)/effScale
	ox, oy := float64(op.X+op.X1), float64(op.Y+op.Y1)

	var (
		m            matrix
		subXQ, subYQ int8
		drawX, drawY = padL, padT
	)
	if math.Abs(st.m[1]) < 1e-6 && math.Abs(st.m[2]) < 1e-6 && st.m[0] > 0 && st.m[3] > 0 {
		// Axis-aligned positive scale: snap the bitmap onto integer screen pixels
		// and bake a 1/8-pixel sub-pixel phase into the cached glyph run so static
		// text stays pixel-crisp while moving text shifts smoothly.
		sx, sy := px.mul(st.m).apply(ox, oy)
		ix, iy := math.Floor(sx), math.Floor(sy)
		qx := int(math.Round((sx - ix) * 8))
		qy := int(math.Round((sy - iy) * 8))
		if qx == 8 {
			qx = 0
			ix++
		}
		if qy == 8 {
			qy = 0
			iy++
		}
		subXQ, subYQ = int8(qx), int8(qy)
		phaseX, phaseY := float64(qx)/8, float64(qy)/8
		resX, resY := sx-(ix+phaseX), sy-(iy+phaseY)
		padLPx, padTPx := math.Ceil(padL*effScale), math.Ceil(padT*effScale)
		drawX = (padLPx + phaseX) / effScale
		drawY = (padTPx + phaseY) / effScale
		m = matrix{
			float64(pw + 2), 0,
			0, float64(ph + 2),
			ix - padLPx + resX - 1, iy - padTPx + resY - 1,
		}
	} else {
		bw, bh := rw/float64(pw), rh/float64(ph)
		place := matrix{rw + 2*bw, 0, 0, rh + 2*bh, ox - padL - bw, oy - padT - bh}
		m = px.mul(st.m).mul(place)
	}
	frame := box{0, 0, float64(c.Width), float64(c.Height)}
	sb := rect(m, 0, 0, 1, 1)
	if !sb.overlaps(frame) {
		return step{box: nothing}, true
	}
	sb = box{max(sb.x0, 0), max(sb.y0, 0), min(sb.x1, frame.x1), min(sb.y1, frame.y1)}
	a := min(max(st.alpha, 0), 1)
	req := &gpuTextReq{
		key: textTexKey{
			fontGen:       fontGeneration.Load(),
			text:          op.Text,
			family:        op.Font.Family,
			language:      op.Font.Language,
			size:          op.Font.Size,
			weight:        op.Font.Weight,
			italic:        op.Font.Italic,
			variant:       op.Font.Variant,
			color:         st.fillColor,
			textRendering: op.TextRendering,
			scaleQ:        int32(math.Round(effScale * 1000)),
			subXQ:         subXQ,
			subYQ:         subYQ,
		},
		text:          op.Text,
		font:          op.Font,
		color:         st.fillColor,
		textRendering: op.TextRendering,
		effScale:      effScale,
		pw:            pw,
		ph:            ph,
		rw:            rw,
		rh:            rh,
		padL:          drawX,
		padT:          drawY,
	}
	return step{
		kind:    stepText,
		textReq: req,
		m:       m,
		uvMin:   [2]float32{0, 0},
		uvMax:   [2]float32{1, 1},
		tint:    [4]float32{a, a, a, a},
		box:     sb,
	}, true
}

// rasterSegment rasterizes the paint ops of sg, with every op before
// them that sets the state, in the whole pixels its box covers, and
// returns them with the matrix placing them in the frame.
func (c Composition) rasterSegment(d *core.Drawing, sg *run, pics map[uint64]*picture) (*image.RGBA, matrix, error) {
	scale := c.scale()
	x0, y0 := math.Floor(sg.box.x0), math.Floor(sg.box.y0)
	x1, y1 := math.Ceil(sg.box.x1), math.Ceil(sg.box.y1)
	w, h := int(x1-x0), int(y1-y0)
	// The segment's pixels from the frame's: every transform moves by
	// its corner.
	dx, dy := float32(x0/scale), float32(y0/scale)
	last := sg.ops[len(sg.ops)-1]
	ops := make([]core.DrawOp, 0, last+3)
	ops = append(ops, core.DrawOp{Kind: core.DrawSave}, core.DrawOp{Kind: core.DrawTranslate, X: -dx, Y: -dy})
	next := 0
	for i, op := range d.Ops[:last+1] {
		if op.Kind.Paints() {
			if next >= len(sg.ops) || sg.ops[next] != i {
				continue
			}
			next++
		}
		if op.Kind == core.DrawSetTransform {
			op.X -= dx
			op.Y -= dy
		}
		ops = append(ops, op)
	}
	seg := *d
	seg.Ops = ops
	r, err := resolvePictures(&seg, pics)
	if err != nil {
		return nil, matrix{}, err
	}
	img, err := rasterize(r, core.Size{Width: core.Points(float64(w) / scale), Height: core.Points(float64(h) / scale)}, scale)

	if err != nil {
		return nil, matrix{}, err
	}
	b := img.Bounds()
	return img, matrix{float64(b.Dx()), 0, 0, float64(b.Dy()), x0, y0}, nil
}

// clearColor returns the color the compositor clears each sample to and
// how many of a recording's first ops draw it: the background when it is
// opaque, which the ops leave out, and transparent otherwise.
func (c Composition) clearColor() (ops int, color core.Color) {
	bg := c.Background
	if !c.Transparent {
		bg = bg.Over(core.RGB(0))
	}
	if bg&0xff != 0xff {
		return 0, 0
	}
	d := newDrawing()
	c.drawStart(d)
	return len(d.Ops), bg
}

// pictureOf returns the picture op draws, or nil.
func pictureOf(d *core.Drawing, op core.DrawOp, pics map[uint64]*picture) *picture {
	if op.ImageIndex <= 0 || int(op.ImageIndex) > len(d.Images) {
		return nil
	}
	img := d.Images[op.ImageIndex-1]
	if img.URI != pictureURI {
		return nil
	}
	return pics[img.Version]
}

// rasterResolved rasterizes d at the composition's size with the
// pictures it draws as their pixels.
func (c Composition) rasterResolved(d *core.Drawing, pics map[uint64]*picture) (*image.RGBA, error) {
	d, err := resolvePictures(d, pics)
	if err != nil {
		return nil, err
	}
	return c.pixels(d, c.Size(), c.scale())
}

// noGPU is set once a renderer found no hardware GPU, so that later renders
// rasterize pictures without trying again (and use SoftwareRenderer for effects).
var noGPU atomic.Bool

// gpuDraws is set once a hardware GPU drew, and gpuTrial is held while the
// first tries to.
var (
	gpuDraws atomic.Bool
	gpuTrial sync.Mutex
)

// gpuRenderer is implemented by both gpu.HardwareRenderer and gpu.SoftwareRenderer.
type gpuRenderer interface {
	Device() *gpu.Device
	WaitIdle()
	LastError() error
	Close()
}

// compositor composites a worker's frames on its own GPU renderer.
type compositor struct {
	r       gpuRenderer
	dev     *gpu.Device
	width   int
	height  int
	samples int
	clear   core.Color
	layout  *gpu.BindGroupLayout
	pipe    *gpu.Pipeline
	linear  *gpu.Sampler
	nearest *gpu.Sampler
	// targets are a render target for each sample, and out averages them.
	targets []*gpu.RenderTarget
	out     *gpu.RenderTarget
	average *gpu.Pipeline
	avgLay  *gpu.BindGroupLayout
	avgBind *gpu.BindGroup
	// verts holds each sample's layer/3D quads, grown as needed.
	verts []*gpu.Buffer
	// runs are textures for what is rasterized between pictures, by
	// sample, reused frame after frame.
	runs         [][]*texture
	textures     map[*picture]*texture
	imgTextures  map[imgTexKey]*texture
	textTextures map[textTexKey]*texture
	frame        int

	// Lazy-initialized effect pipelines and ping-pong blur targets.
	fxReady       bool
	blurA         *gpu.RenderTarget
	blurB         *gpu.RenderTarget
	blurDown      [3]*gpu.RenderTarget
	blurTmp       [3]*gpu.RenderTarget
	blurDownW     [3]int
	blurDownH     [3]int
	blurLayout    *gpu.BindGroupLayout
	blurPipe      *gpu.Pipeline
	downPipe      *gpu.Pipeline
	backdropLay   *gpu.BindGroupLayout
	backdropPipe  *gpu.Pipeline
	glassLay      *gpu.BindGroupLayout
	glassPipe     *gpu.Pipeline
	fullQuadVerts *gpu.Buffer
	fxVerts       []*gpu.Buffer
	blurBufs      []uniformSlot
	backdropBufs  []uniformSlot
	glassBufs     []uniformSlot
	// Cached bind groups keyed by (layout, texture, buffer) to avoid
	// creating and destroying Metal/GPU bind groups every frame.
	bgCache map[bgCacheKey]*gpu.BindGroup

	// Lazy-initialized transition pipelines, offscreen targets and pooled buffers.
	transReady   bool
	transLay     *gpu.BindGroupLayout
	transPipes   map[uint64]*gpu.Pipeline
	transTargets [][2]*gpu.RenderTarget
	transBufs    []uniformSlot
	subVerts     []*gpu.Buffer
	subFxVerts   []*gpu.Buffer

	// Lazy-initialized GPU 2D vector pipelines and pooled vertex/uniform buffers.
	gpu2dReady       bool
	grad2dLay        *gpu.BindGroupLayout
	sdf2dPipe        *gpu.Pipeline
	poly2dPipe       *gpu.Pipeline
	sdf2dGradPipe    *gpu.Pipeline
	poly2dGradPipe   *gpu.Pipeline
	blendLayerPipes  map[core.CompositeOp]*gpu.Pipeline
	blend2dPipes     map[blendPipeKey]*gpu.Pipeline
	gradBufs         []uniformSlot
	subSDFVerts      []*gpu.Buffer
	subPolyVerts     []*gpu.Buffer
	subSDFGradVerts  []*gpu.Buffer
	subPolyGradVerts []*gpu.Buffer
}

// texture is a texture on the GPU and how a layer binds it.
type texture struct {
	tex     *gpu.Texture
	linear  *gpu.BindGroup
	nearest *gpu.BindGroup
	used    int
}

type bgCacheKey struct {
	layout *gpu.BindGroupLayout
	tex0   *gpu.Texture
	tex1   *gpu.Texture
	buf    *gpu.Buffer
}

type uniformSlot struct {
	buf  *gpu.Buffer
	last []float32
}

// compiledWGSL caches compiled gpu.ShaderModules globally so workers do not
// re-parse and re-translate the same WGSL source on every render.
var compiledWGSL sync.Map // map[string]*gpu.ShaderModule

func compileWGSLCached(src string) (*gpu.ShaderModule, error) {
	if v, ok := compiledWGSL.Load(src); ok {
		return v.(*gpu.ShaderModule), nil
	}
	mod, err := gpu.CompileWGSL(src)
	if err != nil {
		return nil, err
	}
	actual, _ := compiledWGSL.LoadOrStore(src, mod)
	return actual.(*gpu.ShaderModule), nil
}

// downsampleWGSL performs a 2x2 or 4x4 bilinear box downsample.
// For 2x2: halfTexel = (0.5/srcW, 0.5/srcH).
// For 4x4: halfTexel = (1.0/srcW, 1.0/srcH) (4 bilinear taps = exact 4x4 average).
const downsampleWGSL = `
@group(0) @binding(0) var tex: texture_2d<f32>;
@group(0) @binding(1) var samp: sampler;

struct DownParams {
	halfTexel: vec4<f32>,
}
@group(0) @binding(2) var<uniform> u: DownParams;

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) uv: vec2<f32>,
}

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> VertexOut {
	let p = vec2<f32>(f32((i << 1u) & 2u), f32(i & 2u));
	var out: VertexOut;
	out.pos = vec4<f32>(p * 2.0 - 1.0, 0.0, 1.0);
	out.uv = vec2<f32>(p.x, 1.0 - p.y);
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let d = u.halfTexel.xy;
	let c0 = textureSample(tex, samp, in.uv + vec2<f32>(-d.x, -d.y));
	let c1 = textureSample(tex, samp, in.uv + vec2<f32>( d.x, -d.y));
	let c2 = textureSample(tex, samp, in.uv + vec2<f32>(-d.x,  d.y));
	let c3 = textureSample(tex, samp, in.uv + vec2<f32>( d.x,  d.y));
	return (c0 + c1 + c2 + c3) * 0.25;
}
`

// layerWGSL draws a texture on a quad with 4D homogeneous clip coordinates
// (enabling perspective-correct texture mapping for 3D transforms) and a
// premultiplied tint carrying alpha.
const layerWGSL = `
@group(0) @binding(0) var tex: texture_2d<f32>;
@group(0) @binding(1) var samp: sampler;

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) uv: vec2<f32>,
	@location(1) tint: vec4<f32>,
}

@vertex
fn vs_main(@location(0) pos: vec4<f32>, @location(1) uv: vec2<f32>, @location(2) tint: vec4<f32>) -> VertexOut {
	var out: VertexOut;
	out.pos = pos;
	out.uv = uv;
	out.tint = tint;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	return textureSample(tex, samp, in.uv) * in.tint;
}
`

// blurWGSL performs a 1D separable Gaussian blur pass using linear-filtered
// paired taps. When sigma <= 0.1 it copies the source texture unchanged.
const blurWGSL = `
@group(0) @binding(0) var tex: texture_2d<f32>;
@group(0) @binding(1) var samp: sampler;

struct BlurParams {
	// dir.x, dir.y = step per pixel in UV; sigma = Gaussian sigma in pixels; pairs = number of bilinear tap pairs.
	params: vec4<f32>,
}
@group(0) @binding(2) var<uniform> u: BlurParams;

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) uv: vec2<f32>,
}

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> VertexOut {
	let p = vec2<f32>(f32((i << 1u) & 2u), f32(i & 2u));
	var out: VertexOut;
	out.pos = vec4<f32>(p * 2.0 - 1.0, 0.0, 1.0);
	out.uv = vec2<f32>(p.x, 1.0 - p.y);
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let sigma = u.params.z;
	let pairs = i32(u.params.w);
	if (sigma <= 0.1 || pairs <= 0) {
		return textureSample(tex, samp, in.uv);
	}
	let dir = u.params.xy;
	let inv2s2 = -0.5 / (sigma * sigma);
	var sum = textureSample(tex, samp, in.uv);
	var wsum = 1.0;
	for (var i: i32 = 1; i <= pairs; i = i + 1) {
		let f1 = f32(2 * i - 1);
		let f2 = f32(2 * i);
		let w1 = exp(f1 * f1 * inv2s2);
		let w2 = exp(f2 * f2 * inv2s2);
		let w = w1 + w2;
		let off = (f1 * w1 + f2 * w2) / max(w, 1e-6);
		let d = dir * off;
		sum = sum + (textureSample(tex, samp, in.uv + d) + textureSample(tex, samp, in.uv - d)) * w;
		wsum = wsum + 2.0 * w;
	}
	return sum / wsum;
}
`

// backdropWGSL composites a blurred backdrop inside a rounded rectangle with
// optional CSS color-filter matrix, straight-RGBA tint and anti-aliased edges.
const backdropWGSL = `
@group(0) @binding(0) var blurred: texture_2d<f32>;
@group(0) @binding(1) var samp: sampler;

struct BackdropParams {
	size: vec4<f32>,  // bw, bh, alpha, hasColor
	radii: vec4<f32>, // tl, tr, br, bl in pixels
	tint: vec4<f32>,  // straight RGBA
	m0: vec4<f32>,
	m1: vec4<f32>,
	m2: vec4<f32>,
	m3: vec4<f32>,
	bias: vec4<f32>,
}
@group(0) @binding(2) var<uniform> u: BackdropParams;

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) local: vec2<f32>,
	@location(1) screenUV: vec2<f32>,
}

@vertex
fn vs_main(@location(0) pos: vec2<f32>, @location(1) local: vec2<f32>, @location(2) screenUV: vec2<f32>) -> VertexOut {
	var out: VertexOut;
	out.pos = vec4<f32>(pos, 0.0, 1.0);
	out.local = local;
	out.screenUV = screenUV;
	return out;
}

fn sdRoundRect(p: vec2<f32>, sz: vec2<f32>, radii: vec4<f32>) -> f32 {
	let h = sz * 0.5;
	let q = p - h;
	var r = radii.z;
	if (q.x < 0.0) {
		if (q.y < 0.0) {
			r = radii.x;
		} else {
			r = radii.w;
		}
	} else if (q.y < 0.0) {
		r = radii.y;
	}
	let a = abs(q) - h + vec2<f32>(r, r);
	return length(max(a, vec2<f32>(0.0, 0.0))) + min(max(a.x, a.y), 0.0) - r;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let sd = sdRoundRect(in.local, u.size.xy, u.radii);
	let cov = clamp(0.5 - sd, 0.0, 1.0);
	if (cov <= 0.0) {
		return vec4<f32>(0.0, 0.0, 0.0, 0.0);
	}
	var pm = textureSample(blurred, samp, clamp(in.screenUV, vec2<f32>(0.0, 0.0), vec2<f32>(1.0, 1.0)));
	if (u.size.w > 0.5) {
		var c = vec4<f32>(0.0, 0.0, 0.0, pm.a);
		if (pm.a > 1e-5) {
			c = vec4<f32>(pm.rgb / pm.a, pm.a);
		}
		let r = dot(u.m0, c) + u.bias.x;
		let g = dot(u.m1, c) + u.bias.y;
		let b = dot(u.m2, c) + u.bias.z;
		let a = dot(u.m3, c) + u.bias.w;
		let ca = clamp(a, 0.0, 1.0);
		pm = vec4<f32>(clamp(vec3<f32>(r, g, b), vec3<f32>(0.0, 0.0, 0.0), vec3<f32>(1.0, 1.0, 1.0)) * ca, ca);
	}
	if (u.tint.a > 0.0) {
		let ta = u.tint.a;
		pm = vec4<f32>(u.tint.rgb * ta, ta) + pm * (1.0 - ta);
	}
	return pm * (cov * u.size.z);
}
`

// glassWGSL renders Liquid Glass matching NSGo's glass shader (macOS NSGlassEffectView):
// edge lens refraction, luminance tone curve, tint, specular rim and anti-aliased
// rounded rectangle mask.
const glassWGSL = `
@group(0) @binding(0) var blurred: texture_2d<f32>;
@group(0) @binding(1) var samp: sampler;

struct GlassParams {
	size: vec4<f32>,   // bw, bh, alpha, 0
	radii: vec4<f32>,  // tl, tr, br, bl in pixels
	p0: vec4<f32>,     // bezel, refraction, rim, rimWidth
	p1: vec4<f32>,     // straight RGBA tint
	p2: vec4<f32>,     // low, high, curve, saturation
	p3: vec4<f32>,     // light direction (x, y, 0, 0)
	uvMat0: vec4<f32>, // local pixel -> screen UV.x (a/W, c/W, e/W, 0)
	uvMat1: vec4<f32>, // local pixel -> screen UV.y (b/H, d/H, f/H, 0)
}
@group(0) @binding(2) var<uniform> u: GlassParams;

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) local: vec2<f32>,
}

@vertex
fn vs_main(@location(0) pos: vec2<f32>, @location(1) local: vec2<f32>, @location(2) _unused: vec2<f32>) -> VertexOut {
	var out: VertexOut;
	out.pos = vec4<f32>(pos, 0.0, 1.0);
	out.local = local;
	return out;
}

fn sdRoundRect(p: vec2<f32>, sz: vec2<f32>, radii: vec4<f32>) -> f32 {
	let h = sz * 0.5;
	let q = p - h;
	var r = radii.z;
	if (q.x < 0.0) {
		if (q.y < 0.0) {
			r = radii.x;
		} else {
			r = radii.w;
		}
	} else if (q.y < 0.0) {
		r = radii.y;
	}
	let a = abs(q) - h + vec2<f32>(r, r);
	return length(max(a, vec2<f32>(0.0, 0.0))) + min(max(a.x, a.y), 0.0) - r;
}

fn glassLens(t: f32, bezel: f32) -> f32 {
	if (bezel <= 0.0 || t >= bezel) {
		return 0.0;
	}
	let uu = 1.0 - max(t, 0.0) / bezel;
	let u2 = uu * uu;
	let v = max(1.0 - u2 * u2, 0.0);
	let a = sqrt(v * sqrt(v));
	let b = u2 * uu;
	let n = max(sqrt(a * a + b * b), 1e-6);
	let s = b / n;
	let c = a / n;
	let st = s / 1.5;
	let ct = sqrt(max(1.0 - st * st, 0.0));
	return (s * ct - c * st) / max(c * ct + s * st, 1e-6) / 1.1180340;
}

fn glassNormal(p: vec2<f32>, sz: vec2<f32>, radii: vec4<f32>) -> vec2<f32> {
	let h = sz * 0.5;
	let q = p - h;
	var r = radii.z;
	if (q.x < 0.0) {
		if (q.y < 0.0) {
			r = radii.x;
		} else {
			r = radii.w;
		}
	} else if (q.y < 0.0) {
		r = radii.y;
	}
	r = min(r * 1.5, min(h.x, h.y));
	let a = abs(q) - (h - vec2<f32>(r, r));
	var sx = 1.0;
	if (q.x < 0.0) {
		sx = -1.0;
	}
	var sy = 1.0;
	if (q.y < 0.0) {
		sy = -1.0;
	}
	let sq = vec2<f32>(sx, sy);
	if (a.x > 0.0 || a.y > 0.0) {
		let m = max(a, vec2<f32>(0.0, 0.0));
		return sq * m / max(sqrt(m.x * m.x + m.y * m.y), 1e-6);
	}
	if (a.x > a.y) {
		return vec2<f32>(sx, 0.0);
	}
	return vec2<f32>(0.0, sy);
}

fn glassTone(c: vec3<f32>, p2: vec4<f32>) -> vec3<f32> {
	let l = 0.2126 * c.r + 0.7152 * c.g + 0.0722 * c.b;
	let t = p2.x + (p2.y - p2.x) * (1.0 - pow(max(1.0 - l, 1e-6), p2.z));
	let k = (p2.y - p2.x) * p2.w;
	return clamp(vec3<f32>(t, t, t) + (c - vec3<f32>(l, l, l)) * k, vec3<f32>(0.0, 0.0, 0.0), vec3<f32>(1.0, 1.0, 1.0));
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let p = in.local;
	let sd = sdRoundRect(p, u.size.xy, u.radii);
	let cov = clamp(0.5 - sd, 0.0, 1.0);
	if (cov <= 0.0) {
		return vec4<f32>(0.0, 0.0, 0.0, 0.0);
	}
	let t = max(-sd, 0.0);
	let bezel = u.p0.x;
	let rimWidth = u.p0.w;
	var n = vec2<f32>(0.0, 0.0);
	if (t < bezel || t < 3.0 * rimWidth) {
		n = glassNormal(p, u.size.xy, u.radii);
	}
	var q = p;
	if (t < bezel) {
		q = q - n * (u.p0.y * glassLens(t, bezel));
	}
	let uv = vec2<f32>(
		u.uvMat0.x * q.x + u.uvMat0.y * q.y + u.uvMat0.z,
		u.uvMat1.x * q.x + u.uvMat1.y * q.y + u.uvMat1.z,
	);
	let pm = textureSample(blurred, samp, clamp(uv, vec2<f32>(0.0, 0.0), vec2<f32>(1.0, 1.0)));
	var bg = vec3<f32>(0.0, 0.0, 0.0);
	if (pm.a > 1e-5) {
		bg = pm.rgb / pm.a;
	}
	var c = glassTone(bg, u.p2);
	c = c + (u.p1.rgb - c) * u.p1.a;
	if (u.p0.z > 0.0 && t < 3.0 * rimWidth) {
		let r = t / max(rimWidth, 1e-4);
		let a = u.p0.z * exp(-r * r);
		let l = abs(n.x * u.p3.x + n.y * u.p3.y);
		c = c + (vec3<f32>(l, l, l) - c) * a;
	}
	let outA = cov * u.size.z;
	return vec4<f32>(c * outA, outA);
}
`

// averageWGSL returns the shader that averages n samples' pixels.
func averageWGSL(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "@group(0) @binding(%d) var s%d: texture_2d<f32>;\n", i, i)
	}
	b.WriteString(`
@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	let p = vec2<f32>(f32((i << 1u) & 2u), f32(i & 2u));
	return vec4<f32>(p * 2.0 - 1.0, 0.0, 1.0);
}

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
	let at = vec2<i32>(pos.xy);
	var sum = vec4<f32>(0.0);
`)
	for i := range n {
		fmt.Fprintf(&b, "\tsum = sum + textureLoad(s%d, at, 0);\n", i)
	}
	fmt.Fprintf(&b, "\treturn sum / %d.0;\n}\n", n)
	return b.String()
}

// newCompositor makes a compositor of frames width by height pixels
// averaging samples samples over clear. When software is true it uses
// gpu.NewSoftwareRenderer; otherwise it tries gpu.NewHardwareRenderer and
// returns an error wrapping gpu.ErrUnsupported where there is no GPU that
// draws.
func newCompositor(width, height, samples int, clear core.Color, software bool) (*compositor, error) {
	var r gpuRenderer
	if software {
		r = gpu.NewSoftwareRenderer(1, 1, gpu.FormatUndefined)
	} else {
		hr, err := gpu.NewHardwareRenderer(1, 1, gpu.FormatUndefined)
		if err != nil {
			return nil, err
		}
		r = hr
	}
	c := &compositor{
		r: r, dev: r.Device(), width: width, height: height,
		samples: max(samples, 1), clear: clear,
		textures:     map[*picture]*texture{},
		imgTextures:  map[imgTexKey]*texture{},
		textTextures: map[textTexKey]*texture{},
		bgCache:      map[bgCacheKey]*gpu.BindGroup{},
	}
	switch c.dev.Adapter().API {
	case gpu.APIOpenGL, gpu.APIOpenGLES:
		// NSGo's OpenGL device averages motion blur upside down and crashes
		// when several processes draw.
		r.Close()
		return nil, gpu.Error{Code: gpu.ErrUnsupported, Message: "compositing on OpenGL"}
	}
	err := c.init()
	if err == nil {
		// NSGo's headless Vulkan device computes but cannot draw, and says so
		// only once a submission hands it the pipelines.
		c.dev.Submit(c.dev.BeginEncoder().Finish())
		r.WaitIdle()
		err = r.LastError()
	}
	if err != nil {
		r.Close()
		return nil, err
	}
	return c, nil
}

func (c *compositor) init() error {
	dev := c.dev
	var err error
	if c.layout, err = dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
		{Binding: 0, Visibility: gpu.StageFragment, Type: gpu.BindingTexture},
		{Binding: 1, Visibility: gpu.StageFragment, Type: gpu.BindingSampler},
	}); err != nil {
		return err
	}
	mod, err := compileWGSLCached(layerWGSL)
	if err != nil {
		return err
	}
	if c.pipe, err = dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:  []*gpu.BindGroupLayout{c.layout},
		VertexBuffers: []gpu.VertexBufferLayout{{
			Stride: 10 * 4,
			Attributes: []gpu.VertexAttribute{
				{Location: 0, Format: gpu.VertexFloat32x4, Offset: 0},
				{Location: 1, Format: gpu.VertexFloat32x2, Offset: 4 * 4},
				{Location: 2, Format: gpu.VertexFloat32x4, Offset: 6 * 4},
			},
		}},
		Targets: []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm, Blend: gpu.BlendPremultipliedAlpha()}},
	}); err != nil {
		return err
	}
	clamp := func(f gpu.FilterMode) (*gpu.Sampler, error) {
		return dev.CreateSampler(nil, gpu.SamplerDesc{MinFilter: f, MagFilter: f,
			AddressU: gpu.AddressClampToEdge, AddressV: gpu.AddressClampToEdge})
	}
	if c.linear, err = clamp(gpu.FilterLinear); err != nil {
		return err
	}
	if c.nearest, err = clamp(gpu.FilterNearest); err != nil {
		return err
	}
	for range c.samples {
		t, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{Width: uint32(c.width), Height: uint32(c.height), ColorFormat: gpu.FormatRGBA8Unorm})
		if err != nil {
			return err
		}
		c.targets = append(c.targets, t)
	}
	c.verts = make([]*gpu.Buffer, c.samples)
	c.runs = make([][]*texture, c.samples)
	if c.samples == 1 {
		return nil
	}
	if c.out, err = dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{Width: uint32(c.width), Height: uint32(c.height), ColorFormat: gpu.FormatRGBA8Unorm}); err != nil {
		return err
	}
	entries := make([]gpu.BindGroupLayoutEntry, c.samples)
	binds := make([]gpu.BindGroupEntry, c.samples)
	for i := range c.samples {
		entries[i] = gpu.BindGroupLayoutEntry{Binding: uint32(i), Visibility: gpu.StageFragment, Type: gpu.BindingTexture}
		binds[i] = gpu.BindGroupEntry{Binding: uint32(i), Texture: c.targets[i].Color}
	}
	if c.avgLay, err = dev.CreateBindGroupLayout(nil, entries); err != nil {
		return err
	}
	avg, err := compileWGSLCached(averageWGSL(c.samples))
	if err != nil {
		return err
	}
	if c.average, err = dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: avg, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: avg, EntryPoint: "fs_main"},
		Layouts:  []*gpu.BindGroupLayout{c.avgLay},
		Targets:  []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm}},
	}); err != nil {
		return err
	}
	c.avgBind, err = dev.CreateBindGroup(nil, c.avgLay, binds)
	return err
}

// initEffects lazily creates the blur ping-pong targets and backdrop/glass pipelines.
func (c *compositor) initEffects() error {
	if c.fxReady {
		return nil
	}
	dev := c.dev
	var err error
	desc := gpu.RenderTargetDesc{Width: uint32(c.width), Height: uint32(c.height), ColorFormat: gpu.FormatRGBA8Unorm}
	if c.blurA, err = dev.CreateRenderTarget(nil, desc); err != nil {
		return err
	}
	if c.blurB, err = dev.CreateRenderTarget(nil, desc); err != nil {
		return err
	}
	dw, dh := c.width, c.height
	for l := range len(c.blurDown) {
		nw, nh := dw/2, dh/2
		if nw < 4 || nh < 4 {
			break
		}
		dDesc := gpu.RenderTargetDesc{Width: uint32(nw), Height: uint32(nh), ColorFormat: gpu.FormatRGBA8Unorm}
		if c.blurDown[l], err = dev.CreateRenderTarget(nil, dDesc); err != nil {
			return err
		}
		if c.blurTmp[l], err = dev.CreateRenderTarget(nil, dDesc); err != nil {
			return err
		}
		c.blurDownW[l], c.blurDownH[l] = nw, nh
		dw, dh = nw, nh
	}
	fxEntries := []gpu.BindGroupLayoutEntry{
		{Binding: 0, Visibility: gpu.StageFragment, Type: gpu.BindingTexture},
		{Binding: 1, Visibility: gpu.StageFragment, Type: gpu.BindingSampler},
		{Binding: 2, Visibility: gpu.StageFragment, Type: gpu.BindingUniform},
	}
	if c.blurLayout, err = dev.CreateBindGroupLayout(nil, fxEntries); err != nil {
		return err
	}
	blurMod, err := compileWGSLCached(blurWGSL)
	if err != nil {
		return err
	}
	if c.blurPipe, err = dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: blurMod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: blurMod, EntryPoint: "fs_main"},
		Layouts:  []*gpu.BindGroupLayout{c.blurLayout},
		Targets:  []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm}},
	}); err != nil {
		return err
	}
	downMod, err := compileWGSLCached(downsampleWGSL)
	if err != nil {
		return err
	}
	if c.downPipe, err = dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: downMod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: downMod, EntryPoint: "fs_main"},
		Layouts:  []*gpu.BindGroupLayout{c.blurLayout},
		Targets:  []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm}},
	}); err != nil {
		return err
	}
	fxVertLayout := []gpu.VertexBufferLayout{{
		Stride: 6 * 4,
		Attributes: []gpu.VertexAttribute{
			{Location: 0, Format: gpu.VertexFloat32x2, Offset: 0},
			{Location: 1, Format: gpu.VertexFloat32x2, Offset: 2 * 4},
			{Location: 2, Format: gpu.VertexFloat32x2, Offset: 4 * 4},
		},
	}}
	if c.backdropLay, err = dev.CreateBindGroupLayout(nil, fxEntries); err != nil {
		return err
	}
	bdMod, err := compileWGSLCached(backdropWGSL)
	if err != nil {
		return err
	}
	if c.backdropPipe, err = dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:        gpu.ShaderStage{Module: bdMod, EntryPoint: "vs_main"},
		Fragment:      gpu.ShaderStage{Module: bdMod, EntryPoint: "fs_main"},
		Layouts:       []*gpu.BindGroupLayout{c.backdropLay},
		VertexBuffers: fxVertLayout,
		Targets:       []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm, Blend: gpu.BlendPremultipliedAlpha()}},
	}); err != nil {
		return err
	}
	if c.glassLay, err = dev.CreateBindGroupLayout(nil, fxEntries); err != nil {
		return err
	}
	glMod, err := compileWGSLCached(glassWGSL)
	if err != nil {
		return err
	}
	if c.glassPipe, err = dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:        gpu.ShaderStage{Module: glMod, EntryPoint: "vs_main"},
		Fragment:      gpu.ShaderStage{Module: glMod, EntryPoint: "fs_main"},
		Layouts:       []*gpu.BindGroupLayout{c.glassLay},
		VertexBuffers: fxVertLayout,
		Targets:       []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm, Blend: gpu.BlendPremultipliedAlpha()}},
	}); err != nil {
		return err
	}
	c.fxVerts = make([]*gpu.Buffer, c.samples)
	fq := c.quad(nil, matrix{float64(c.width), 0, 0, float64(c.height), 0, 0}, [2]float64{1, 1}, [4]float32{1, 1, 1, 1})
	if err := c.writeVerts(&c.fullQuadVerts, fq, 10); err != nil {
		return err
	}
	c.fxReady = true
	return nil
}

// initTransitions lazily creates the shared bind group layout and pipeline cache
// for GPU transitions.
func (c *compositor) initTransitions() error {
	if c.transReady {
		return nil
	}
	lay, err := c.dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
		{Binding: 0, Visibility: gpu.StageFragment, Type: gpu.BindingTexture},
		{Binding: 1, Visibility: gpu.StageFragment, Type: gpu.BindingTexture},
		{Binding: 2, Visibility: gpu.StageFragment, Type: gpu.BindingSampler},
		{Binding: 3, Visibility: gpu.StageFragment, Type: gpu.BindingUniform},
	})
	if err != nil {
		return err
	}
	c.transLay = lay
	c.transPipes = map[uint64]*gpu.Pipeline{}
	c.transReady = true
	return nil
}

// transitionPipe returns the cached GPU pipeline for a transition shader,
// compiling and caching it on first use.
func (c *compositor) transitionPipe(key uint64, body string) (*gpu.Pipeline, error) {
	if err := c.initTransitions(); err != nil {
		return nil, err
	}
	if p := c.transPipes[key]; p != nil {
		return p, nil
	}
	mod, err := compileWGSLCached(wrapTransitionWGSL(body))
	if err != nil {
		return nil, fmt.Errorf("motion: transition shader: %w", err)
	}
	fxVertLayout := []gpu.VertexBufferLayout{{
		Stride: 6 * 4,
		Attributes: []gpu.VertexAttribute{
			{Location: 0, Format: gpu.VertexFloat32x2, Offset: 0},
			{Location: 1, Format: gpu.VertexFloat32x2, Offset: 2 * 4},
			{Location: 2, Format: gpu.VertexFloat32x2, Offset: 4 * 4},
		},
	}}
	p, err := c.dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:        gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment:      gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:       []*gpu.BindGroupLayout{c.transLay},
		VertexBuffers: fxVertLayout,
		Targets:       []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm, Blend: gpu.BlendPremultipliedAlpha()}},
	})
	if err != nil {
		return nil, fmt.Errorf("motion: transition pipeline: %w", err)
	}
	c.transPipes[key] = p
	return p, nil
}

// transitionTargets returns the pair of offscreen render targets for transition
// nesting depth, creating them lazily.
func (c *compositor) transitionTargets(depth int) ([2]*gpu.RenderTarget, error) {
	desc := gpu.RenderTargetDesc{Width: uint32(c.width), Height: uint32(c.height), ColorFormat: gpu.FormatRGBA8Unorm}
	for len(c.transTargets) <= depth {
		a, err := c.dev.CreateRenderTarget(nil, desc)
		if err != nil {
			return [2]*gpu.RenderTarget{}, err
		}
		b, err := c.dev.CreateRenderTarget(nil, desc)
		if err != nil {
			return [2]*gpu.RenderTarget{}, err
		}
		c.transTargets = append(c.transTargets, [2]*gpu.RenderTarget{a, b})
	}
	return c.transTargets[depth], nil
}

// pooledVerts writes verts into the idx-th buffer of pool, growing pool as needed.
func (c *compositor) pooledVerts(pool *[]*gpu.Buffer, idx int, verts []float32, minFloats int) (*gpu.Buffer, error) {
	for len(*pool) <= idx {
		*pool = append(*pool, nil)
	}
	if err := c.writeVerts(&(*pool)[idx], verts, minFloats); err != nil {
		return nil, err
	}
	return (*pool)[idx], nil
}

// close releases the GPU renderer and all made on it.
func (c *compositor) close() { c.r.Close() }

// upload makes a texture of img.
func (c *compositor) upload(img *image.RGBA) (*texture, error) {
	b := img.Bounds()
	tex, err := c.dev.CreateTexture(nil, gpu.TextureDesc{
		Width: uint32(b.Dx()), Height: uint32(b.Dy()), Format: gpu.FormatRGBA8Unorm,
		Usage: gpu.TextureSampled | gpu.TextureCopyDst,
	})
	if err != nil {
		return nil, err
	}
	c.dev.WriteTextureRGBA(tex, 0, 0, img)
	t := &texture{tex: tex}
	if t.linear, err = c.dev.CreateBindGroup(nil, c.layout, []gpu.BindGroupEntry{{Binding: 0, Texture: tex}, {Binding: 1, Sampler: c.linear}}); err != nil {
		return nil, err
	}
	if t.nearest, err = c.dev.CreateBindGroup(nil, c.layout, []gpu.BindGroupEntry{{Binding: 0, Texture: tex}, {Binding: 1, Sampler: c.nearest}}); err != nil {
		return nil, err
	}
	return t, nil
}

// picture returns p's texture, uploading it the first time.
func (c *compositor) picture(p *picture) (*texture, error) {
	if t := c.textures[p]; t != nil {
		t.used = c.frame
		return t, nil
	}
	img, err := p.image()
	if err != nil {
		return nil, err
	}
	t, err := c.upload(img)
	if err != nil {
		return nil, err
	}
	t.used = c.frame
	c.textures[p] = t
	return t, nil
}

// padRGBA1 wraps img with a 1-pixel transparent border on all sides so linear
// sampling at quad edges fades smoothly to transparent.
func padRGBA1(img *image.RGBA) *image.RGBA {
	b := img.Bounds()
	pw, ph := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, pw+2, ph+2))
	for y := range ph {
		copy(out.Pix[(y+1)*out.Stride+4:(y+1)*out.Stride+4+4*pw],
			img.Pix[img.PixOffset(b.Min.X, b.Min.Y+y):])
	}
	return out
}

// rawImage uploads a pixel-backed ImageSource as a bordered GPU texture,
// caching it by (Pixels, Version) when Version != 0.
func (c *compositor) rawImage(img *image.RGBA, ver uint64, st *compositeState) (*texture, error) {
	if ver != 0 {
		k := imgTexKey{pix: img, ver: ver}
		if t := c.imgTextures[k]; t != nil {
			t.used = c.frame
			return t, nil
		}
		t, err := c.upload(padRGBA1(img))
		if err != nil {
			return nil, err
		}
		t.used = c.frame
		c.imgTextures[k] = t
		return t, nil
	}
	t, err := c.upload(padRGBA1(img))
	if err != nil {
		return nil, err
	}
	st.tempTex = append(st.tempTex, t)
	return t, nil
}

// textTexture returns the cached bordered GPU texture for a FillText run,
// rasterizing it once per unique (text, font, color, scale).
func (c *compositor) textTexture(req *gpuTextReq) (*texture, error) {
	if t := c.textTextures[req.key]; t != nil {
		t.used = c.frame
		return t, nil
	}
	d := newDrawing()
	d.SetTextRendering(req.textRendering).
		SetTextAlign(core.TextAlignLeft).
		SetTextBaseline(core.BaselineAlphabetic).
		SetFillColor(req.color).
		FillText(req.text, float32(req.padL), float32(req.padT), req.font)
	img, err := rasterize(d, core.Size{Width: core.Points(req.rw), Height: core.Points(req.rh)}, req.effScale)
	if err != nil {
		return nil, err
	}
	out := image.NewRGBA(image.Rect(0, 0, req.pw+2, req.ph+2))
	b := img.Bounds()
	for y := range min(req.ph, b.Dy()) {
		row := out.Pix[(y+1)*out.Stride+4:]
		copy(row[:4*min(req.pw, b.Dx())], img.Pix[img.PixOffset(b.Min.X, b.Min.Y+y):])
	}
	t, err := c.upload(out)
	if err != nil {
		return nil, err
	}
	t.used = c.frame
	c.textTextures[req.key] = t
	return t, nil
}

// run returns the i-th texture of a sample for what it rasterized
// between pictures, of the frame's size, with img at its top left.
func (c *compositor) run(sample, i int, img *image.RGBA) (*texture, error) {
	runs := c.runs[sample]
	if i >= len(runs) {
		tex, err := c.dev.CreateTexture(nil, gpu.TextureDesc{
			Width: uint32(c.width), Height: uint32(c.height), Format: gpu.FormatRGBA8Unorm,
			Usage: gpu.TextureSampled | gpu.TextureCopyDst,
		})
		if err != nil {
			return nil, err
		}
		t := &texture{tex: tex}
		if t.linear, err = c.dev.CreateBindGroup(nil, c.layout, []gpu.BindGroupEntry{{Binding: 0, Texture: tex}, {Binding: 1, Sampler: c.linear}}); err != nil {
			return nil, err
		}
		if t.nearest, err = c.dev.CreateBindGroup(nil, c.layout, []gpu.BindGroupEntry{{Binding: 0, Texture: tex}, {Binding: 1, Sampler: c.nearest}}); err != nil {
			return nil, err
		}
		runs = append(runs, t)
		c.runs[sample] = runs
	}
	b := img.Bounds()
	c.dev.WriteTextureRegion(gpu.TextureWrite{Texture: runs[i].tex, Width: uint32(b.Dx()), Height: uint32(b.Dy())},
		img.Pix[img.PixOffset(b.Min.X, b.Min.Y):], gpu.DataLayout{BytesPerRow: uint32(img.Stride), RowsPerImage: uint32(b.Dy())})
	return runs[i], nil
}

// cachedBG0 returns a cached bind group binding only uniform buf under layout.
func (c *compositor) cachedBG0(layout *gpu.BindGroupLayout, buf *gpu.Buffer) (*gpu.BindGroup, error) {
	k := bgCacheKey{layout: layout, buf: buf}
	if bg := c.bgCache[k]; bg != nil {
		return bg, nil
	}
	bg, err := c.dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{
		{Binding: 0, Buffer: buf},
	})
	if err != nil {
		return nil, err
	}
	c.bgCache[k] = bg
	return bg, nil
}

// cachedBG1 returns a cached bind group binding (tex, linear, buf) under layout.
func (c *compositor) cachedBG1(layout *gpu.BindGroupLayout, tex *gpu.Texture, buf *gpu.Buffer) (*gpu.BindGroup, error) {
	k := bgCacheKey{layout: layout, tex0: tex, buf: buf}
	if bg := c.bgCache[k]; bg != nil {
		return bg, nil
	}
	bg, err := c.dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{
		{Binding: 0, Texture: tex},
		{Binding: 1, Sampler: c.linear},
		{Binding: 2, Buffer: buf},
	})
	if err != nil {
		return nil, err
	}
	c.bgCache[k] = bg
	return bg, nil
}

// cachedBG2 returns a cached bind group binding (tex0, tex1, linear, buf) under layout.
func (c *compositor) cachedBG2(layout *gpu.BindGroupLayout, tex0, tex1 *gpu.Texture, buf *gpu.Buffer) (*gpu.BindGroup, error) {
	k := bgCacheKey{layout: layout, tex0: tex0, tex1: tex1, buf: buf}
	if bg := c.bgCache[k]; bg != nil {
		return bg, nil
	}
	bg, err := c.dev.CreateBindGroup(nil, layout, []gpu.BindGroupEntry{
		{Binding: 0, Texture: tex0},
		{Binding: 1, Texture: tex1},
		{Binding: 2, Sampler: c.linear},
		{Binding: 3, Buffer: buf},
	})
	if err != nil {
		return nil, err
	}
	c.bgCache[k] = bg
	return bg, nil
}

// cachedTexBG returns a cached bind group binding (tex, linear) under c.layout.
func (c *compositor) cachedTexBG(tex *gpu.Texture) (*gpu.BindGroup, error) {
	k := bgCacheKey{layout: c.layout, tex0: tex}
	if bg := c.bgCache[k]; bg != nil {
		return bg, nil
	}
	bg, err := c.dev.CreateBindGroup(nil, c.layout, []gpu.BindGroupEntry{
		{Binding: 0, Texture: tex},
		{Binding: 1, Sampler: c.linear},
	})
	if err != nil {
		return nil, err
	}
	c.bgCache[k] = bg
	return bg, nil
}

// uniformBuf returns the idx-th uniform buffer from pool of at least size bytes,
// writing data into it only when the values differ from what was last uploaded.
func (c *compositor) uniformBuf(pool *[]uniformSlot, idx int, floats []float32) (*gpu.Buffer, error) {
	data := packFloat32s(floats)
	for len(*pool) <= idx {
		buf, err := c.dev.CreateBuffer(nil, gpu.BufferDesc{
			Size:  uint64(len(data)),
			Usage: gpu.UsageUniform | gpu.UsageCopyDst,
		})
		if err != nil {
			return nil, err
		}
		*pool = append(*pool, uniformSlot{buf: buf})
	}
	slot := &(*pool)[idx]
	if len(slot.last) == len(floats) {
		same := true
		for i, v := range floats {
			if math.Float32bits(slot.last[i]) != math.Float32bits(v) {
				same = false
				break
			}
		}
		if same {
			return slot.buf, nil
		}
	}
	c.dev.WriteBuffer(slot.buf, 0, data)
	if cap(slot.last) < len(floats) {
		slot.last = make([]float32, len(floats))
	} else {
		slot.last = slot.last[:len(floats)]
	}
	copy(slot.last, floats)
	return slot.buf, nil
}

type compositeState struct {
	tempBinds       []*gpu.BindGroup
	tempTex         []*texture
	blurIdx         int
	bdIdx           int
	glIdx           int
	trIdx           int
	gradIdx         int
	vertIdx         int
	fxVertIdx       int
	sdfVertIdx      int
	polyVertIdx     int
	sdfGradVertIdx  int
	polyGradVertIdx int
}

// runGaussianBlur runs separable Gaussian blur from src and returns the texture
// holding the blurred result. Large sigmas downsample into a mip pyramid before
// blurring, matching full-resolution Gaussian blur at a fraction of the cost.
func (c *compositor) runGaussianBlur(enc *gpu.Encoder, src *gpu.Texture, sigma float64, st *compositeState) (*gpu.Texture, error) {
	level := 0
	if sigma > 3.0 && c.blurDown[0] != nil {
		level = 1
	}
	if sigma > 8.0 && c.blurDown[1] != nil {
		level = 2
	}
	if sigma > 18.0 && c.blurDown[2] != nil {
		level = 3
	}

	curSrc := src
	curW, curH := c.width, c.height
	if level >= 2 {
		// Exact 4x4 box downsample in a single pass: 4 bilinear taps at ±1 texel
		// average all 16 full-resolution texels equally.
		dBuf, err := c.uniformBuf(&c.blurBufs, st.blurIdx, []float32{
			float32(1.0 / float64(curW)), float32(1.0 / float64(curH)), 0, 0,
		})
		if err != nil {
			return nil, err
		}
		st.blurIdx++
		dBG, err := c.cachedBG1(c.blurLayout, curSrc, dBuf)
		if err != nil {
			return nil, err
		}
		bp := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
			Texture: c.blurDown[1].Color, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore,
		}}})
		bp.SetPipeline(c.downPipe)
		bp.SetBindGroup(0, dBG)
		bp.Draw(3, 0)
		bp.End()
		curSrc = c.blurDown[1].Color
		curW, curH = c.blurDownW[1], c.blurDownH[1]
		for l := 2; l < level; l++ {
			dBuf, err := c.uniformBuf(&c.blurBufs, st.blurIdx, []float32{
				float32(0.5 / float64(curW)), float32(0.5 / float64(curH)), 0, 0,
			})
			if err != nil {
				return nil, err
			}
			st.blurIdx++
			dBG, err := c.cachedBG1(c.blurLayout, curSrc, dBuf)
			if err != nil {
				return nil, err
			}
			bp := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
				Texture: c.blurDown[l].Color, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore,
			}}})
			bp.SetPipeline(c.downPipe)
			bp.SetBindGroup(0, dBG)
			bp.Draw(3, 0)
			bp.End()
			curSrc = c.blurDown[l].Color
			curW, curH = c.blurDownW[l], c.blurDownH[l]
		}
	} else if level == 1 {
		dBuf, err := c.uniformBuf(&c.blurBufs, st.blurIdx, []float32{
			float32(0.5 / float64(curW)), float32(0.5 / float64(curH)), 0, 0,
		})
		if err != nil {
			return nil, err
		}
		st.blurIdx++
		dBG, err := c.cachedBG1(c.blurLayout, curSrc, dBuf)
		if err != nil {
			return nil, err
		}
		bp := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
			Texture: c.blurDown[0].Color, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore,
		}}})
		bp.SetPipeline(c.downPipe)
		bp.SetBindGroup(0, dBG)
		bp.Draw(3, 0)
		bp.End()
		curSrc = c.blurDown[0].Color
		curW, curH = c.blurDownW[0], c.blurDownH[0]
	}

	scale := float64(int(1) << level)
	dsSigma := sigma / scale
	tmpTex := c.blurA.Color
	dstTex := c.blurB.Color
	if level > 0 {
		tmpTex = c.blurTmp[level-1].Color
		dstTex = c.blurDown[level-1].Color
	}

	passes := 1
	subSigma := dsSigma
	if dsSigma > 16 {
		passes = min(int(math.Ceil((dsSigma/16)*(dsSigma/16))), 4)
		subSigma = dsSigma / math.Sqrt(float64(passes))
	}
	pairs := 0
	if subSigma > 0.1 {
		pairs = min(max(int(math.Ceil(3*subSigma/2)), 1), 24)
	}
	invW := float32(1.0 / float64(curW))
	invH := float32(1.0 / float64(curH))
	for range passes {
		hBuf, err := c.uniformBuf(&c.blurBufs, st.blurIdx, []float32{invW, 0, float32(subSigma), float32(pairs)})
		if err != nil {
			return nil, err
		}
		st.blurIdx++
		hBG, err := c.cachedBG1(c.blurLayout, curSrc, hBuf)
		if err != nil {
			return nil, err
		}
		bp := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
			Texture: tmpTex, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore,
		}}})
		bp.SetPipeline(c.blurPipe)
		bp.SetBindGroup(0, hBG)
		bp.Draw(3, 0)
		bp.End()

		vBuf, err := c.uniformBuf(&c.blurBufs, st.blurIdx, []float32{0, invH, float32(subSigma), float32(pairs)})
		if err != nil {
			return nil, err
		}
		st.blurIdx++
		vBG, err := c.cachedBG1(c.blurLayout, tmpTex, vBuf)
		if err != nil {
			return nil, err
		}
		bp = enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
			Texture: dstTex, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore,
		}}})
		bp.SetPipeline(c.blurPipe)
		bp.SetBindGroup(0, vBG)
		bp.Draw(3, 0)
		bp.End()

		curSrc = dstTex
	}
	return dstTex, nil
}

// runGaussianBlurInto blurs src and writes the result into dst (which may alias src).
func (c *compositor) runGaussianBlurInto(enc *gpu.Encoder, src, dst *gpu.Texture, sigma float64, st *compositeState) error {
	blurred, err := c.runGaussianBlur(enc, src, sigma, st)
	if err != nil {
		return err
	}
	if blurred == dst {
		return nil
	}
	cBuf, err := c.uniformBuf(&c.blurBufs, st.blurIdx, []float32{0, 0, 0, 0})
	if err != nil {
		return err
	}
	st.blurIdx++
	cBG, err := c.cachedBG1(c.blurLayout, blurred, cBuf)
	if err != nil {
		return err
	}
	bp := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
		Texture: dst, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore,
	}}})
	bp.SetPipeline(c.blurPipe)
	bp.SetBindGroup(0, cBG)
	bp.Draw(3, 0)
	bp.End()
	return nil
}

// renderSteps composites a list of steps into target, clearing it to clearColor.
// It recurses for stepTransition to render leaving and entering scenes into
// offscreen render targets before blending them onto target. When rendering a
// transparent offscreen scene (depth > 0), parentBackdrop is the enclosing
// target's color texture so BackdropBlur and Glass effects inside the scene
// sample the composite of the scene over the parent backdrop rather than empty
// transparent black.
func (c *compositor) renderSteps(enc *gpu.Encoder, sample int, runs *int, target *gpu.RenderTarget, clearColor core.Color, steps []step, depth int, parentBackdrop *gpu.Texture, st *compositeState) error {
	layerVerts := make([]float32, 0, 6*10*len(steps))
	fxVerts := make([]float32, 0)
	var sdfVerts, polyVerts, sdfGradVerts, polyGradVerts []float32
	type drawItem struct {
		kind      stepKind
		step      step
		bind      *gpu.BindGroup
		vertStart uint32
		vertCount uint32
	}
	items := make([]drawItem, 0, len(steps))
	needFX := false
	needTrans := false
	needGPU2D := false
	for _, s := range steps {
		switch s.kind {
		case stepLayer, stepRawImage, stepText, step3D:
			var t *texture
			var err error
			uvMin := [2]float32{0, 0}
			uvMax := [2]float32{1, 1}
			switch s.kind {
			case stepRawImage:
				t, err = c.rawImage(s.img, s.imgVer, st)
				uvMin, uvMax = s.uvMin, s.uvMax
			case stepText:
				t, err = c.textTexture(s.textReq)
				uvMin, uvMax = s.uvMin, s.uvMax
			case step3D:
				if s.pic != nil {
					t, err = c.picture(s.pic)
				} else {
					t, err = c.upload(s.img)
					if err == nil {
						st.tempTex = append(st.tempTex, t)
					}
				}
			default:
				if s.pic != nil {
					t, err = c.picture(s.pic)
				} else {
					t, err = c.run(sample, *runs, s.img)
					*runs++
					b := s.img.Bounds()
					uvMax = [2]float32{float32(b.Dx()) / float32(c.width), float32(b.Dy()) / float32(c.height)}
					s.tint = [4]float32{1, 1, 1, 1}
				}
			}
			if err != nil {
				return err
			}
			bg := t.linear
			if s.nearest {
				bg = t.nearest
			}
			start := uint32(len(layerVerts) / 10)
			if s.kind == step3D {
				layerVerts = c.quad3DRect(layerVerts, s.clip, uvMin, uvMax, s.tint)
			} else {
				layerVerts = c.quadRect(layerVerts, s.m, uvMin, uvMax, s.tint)
			}
			items = append(items, drawItem{kind: s.kind, step: s, bind: bg, vertStart: start})

		case stepBackdropBlur, stepGlass:
			needFX = true
			start := uint32(len(fxVerts) / 6)
			fxVerts = c.fxQuad(fxVerts, s.localToScreen, float64(s.boxSize[0]), float64(s.boxSize[1]))
			items = append(items, drawItem{kind: s.kind, step: s, vertStart: start})

		case stepTransition:
			needTrans = true
			if s.transBlurFrom > 0 || s.transBlurTo > 0 {
				needFX = true
			}
			start := uint32(len(fxVerts) / 6)
			if len(s.trans3D) == 0 && s.transKind != transFlip && s.transKind != transCube && s.transKind != transDoorway {
				fxVerts = c.transQuad(fxVerts, s.localToScreen, float64(s.boxSize[0]), float64(s.boxSize[1]))
			}
			items = append(items, drawItem{kind: s.kind, step: s, vertStart: start})

		case stepSDF2D:
			if len(s.sdfVerts) == 0 {
				continue
			}
			needGPU2D = true
			start := uint32(len(sdfVerts) / sdf2dFloatsPerVert)
			count := uint32(len(s.sdfVerts) / sdf2dFloatsPerVert)
			sdfVerts = append(sdfVerts, s.sdfVerts...)
			items = append(items, drawItem{kind: s.kind, step: s, vertStart: start, vertCount: count})

		case stepPoly2D:
			if len(s.polyVerts) == 0 {
				continue
			}
			needGPU2D = true
			start := uint32(len(polyVerts) / poly2dFloatsPerVert)
			count := uint32(len(s.polyVerts) / poly2dFloatsPerVert)
			polyVerts = append(polyVerts, s.polyVerts...)
			items = append(items, drawItem{kind: s.kind, step: s, vertStart: start, vertCount: count})

		case stepSDF2DGrad:
			if len(s.sdfVerts) == 0 {
				continue
			}
			needGPU2D = true
			start := uint32(len(sdfGradVerts) / sdf2dGradFloatsPerVert)
			count := uint32(len(s.sdfVerts) / sdf2dGradFloatsPerVert)
			sdfGradVerts = append(sdfGradVerts, s.sdfVerts...)
			items = append(items, drawItem{kind: s.kind, step: s, vertStart: start, vertCount: count})

		case stepPoly2DGrad:
			if len(s.polyVerts) == 0 {
				continue
			}
			needGPU2D = true
			start := uint32(len(polyGradVerts) / poly2dGradFloatsPerVert)
			count := uint32(len(s.polyVerts) / poly2dGradFloatsPerVert)
			polyGradVerts = append(polyGradVerts, s.polyVerts...)
			items = append(items, drawItem{kind: s.kind, step: s, vertStart: start, vertCount: count})
		}
	}
	if needFX {
		if err := c.initEffects(); err != nil {
			return err
		}
	}
	if needTrans {
		if err := c.initTransitions(); err != nil {
			return err
		}
	}
	if needGPU2D {
		if err := c.initGPU2D(); err != nil {
			return err
		}
	}
	var sdfBuf, polyBuf, sdfGradBuf, polyGradBuf *gpu.Buffer
	if len(sdfVerts) > 0 {
		var err error
		sdfBuf, err = c.pooledVerts(&c.subSDFVerts, st.sdfVertIdx, sdfVerts, sdf2dFloatsPerVert)
		if err != nil {
			return err
		}
		st.sdfVertIdx++
	}
	if len(polyVerts) > 0 {
		var err error
		polyBuf, err = c.pooledVerts(&c.subPolyVerts, st.polyVertIdx, polyVerts, poly2dFloatsPerVert)
		if err != nil {
			return err
		}
		st.polyVertIdx++
	}
	if len(sdfGradVerts) > 0 {
		var err error
		sdfGradBuf, err = c.pooledVerts(&c.subSDFGradVerts, st.sdfGradVertIdx, sdfGradVerts, sdf2dGradFloatsPerVert)
		if err != nil {
			return err
		}
		st.sdfGradVertIdx++
	}
	if len(polyGradVerts) > 0 {
		var err error
		polyGradBuf, err = c.pooledVerts(&c.subPolyGradVerts, st.polyGradVertIdx, polyGradVerts, poly2dGradFloatsPerVert)
		if err != nil {
			return err
		}
		st.polyGradVertIdx++
	}
	var fxBuf *gpu.Buffer
	if len(fxVerts) > 0 {
		var err error
		fxBuf, err = c.pooledVerts(&c.subFxVerts, st.fxVertIdx, fxVerts, 6)
		if err != nil {
			return err
		}
		st.fxVertIdx++
	}
	var layerBuf *gpu.Buffer
	if len(layerVerts) > 0 {
		var err error
		layerBuf, err = c.pooledVerts(&c.subVerts, st.vertIdx, layerVerts, 10)
		if err != nil {
			return err
		}
		st.vertIdx++
	}

	cleared := false
	var curPass *gpu.RenderPass
	fullScissor := [4]int32{0, 0, int32(c.width), int32(c.height)}
	curScissor := fullScissor
	ensureTargetPass := func() {
		if curPass != nil {
			return
		}
		load := gpu.LoadLoad
		if !cleared {
			load = gpu.LoadClear
			cleared = true
		}
		curPass = enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
			Texture: target.Color, LoadOp: load, StoreOp: gpu.StoreStore, ClearColor: clearColor,
		}}})
		curScissor = fullScissor
	}
	applyScissor := func(s step) {
		want := fullScissor
		if s.hasScissor {
			want = s.scissor
		}
		if want != curScissor {
			curPass.SetScissor(want[0], want[1], want[2], want[3])
			curScissor = want
		}
	}
	endTargetPass := func() {
		if curPass != nil {
			curPass.End()
			curPass = nil
		}
	}

	if len(items) == 0 {
		ensureTargetPass()
		endTargetPass()
		return nil
	}

	var (
		blurHasCache   bool
		blurCacheTex   *gpu.Texture
		blurCacheSigma float32
		blurDirty      = nothing
	)

	for _, it := range items {
		switch it.kind {
		case stepLayer, stepRawImage, stepText, step3D:
			pipe, err := c.layerPipeFor(it.step.blend)
			if err != nil {
				return err
			}
			ensureTargetPass()
			applyScissor(it.step)
			curPass.SetPipeline(pipe)
			curPass.SetVertexBuffer(0, layerBuf, 0)
			curPass.SetBindGroup(0, it.bind)
			curPass.Draw(6, it.vertStart)
			if blurHasCache {
				blurDirty = blurDirty.union(it.step.box)
			}

		case stepSDF2D:
			pipe, err := c.gpu2dPipeFor(stepSDF2D, it.step.blend)
			if err != nil {
				return err
			}
			ensureTargetPass()
			applyScissor(it.step)
			curPass.SetPipeline(pipe)
			curPass.SetVertexBuffer(0, sdfBuf, 0)
			curPass.Draw(it.vertCount, it.vertStart)
			if blurHasCache {
				blurDirty = blurDirty.union(it.step.box)
			}

		case stepPoly2D:
			pipe, err := c.gpu2dPipeFor(stepPoly2D, it.step.blend)
			if err != nil {
				return err
			}
			ensureTargetPass()
			applyScissor(it.step)
			curPass.SetPipeline(pipe)
			curPass.SetVertexBuffer(0, polyBuf, 0)
			curPass.Draw(it.vertCount, it.vertStart)
			if blurHasCache {
				blurDirty = blurDirty.union(it.step.box)
			}

		case stepSDF2DGrad, stepPoly2DGrad:
			pipe, err := c.gpu2dPipeFor(it.kind, it.step.blend)
			if err != nil {
				return err
			}
			uBuf, err := c.uniformBuf(&c.gradBufs, st.gradIdx, it.step.grad[:])
			if err != nil {
				return err
			}
			st.gradIdx++
			bg, err := c.cachedBG0(c.grad2dLay, uBuf)
			if err != nil {
				return err
			}
			ensureTargetPass()
			applyScissor(it.step)
			curPass.SetPipeline(pipe)
			if it.kind == stepSDF2DGrad {
				curPass.SetVertexBuffer(0, sdfGradBuf, 0)
			} else {
				curPass.SetVertexBuffer(0, polyGradBuf, 0)
			}
			curPass.SetBindGroup(0, bg)
			curPass.Draw(it.vertCount, it.vertStart)
			if blurHasCache {
				blurDirty = blurDirty.union(it.step.box)
			}

		case stepBackdropBlur, stepGlass:
			if !cleared {
				ensureTargetPass()
			}
			r := it.step.blurRadius
			need := it.step.box.grow(float64(3*r + 4))
			var blurredTex *gpu.Texture
			if blurHasCache && math.Abs(float64(r-blurCacheSigma)) <= 0.25 && !blurDirty.overlaps(need) {
				blurredTex = blurCacheTex
			} else {
				endTargetPass()
				blurSrc := target.Color
				if parentBackdrop != nil {
					// Composite target over parentBackdrop into c.blurB so
					// transparent regions of an offscreen transition scene
					// blur the parent backdrop instead of transparent black.
					pBG, err := c.cachedTexBG(parentBackdrop)
					if err != nil {
						return err
					}
					tBG, err := c.cachedTexBG(target.Color)
					if err != nil {
						return err
					}
					cp := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
						Texture: c.blurB.Color, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore,
					}}})
					cp.SetPipeline(c.pipe)
					cp.SetVertexBuffer(0, c.fullQuadVerts, 0)
					cp.SetBindGroup(0, pBG)
					cp.Draw(6, 0)
					cp.SetBindGroup(0, tBG)
					cp.Draw(6, 0)
					cp.End()
					blurSrc = c.blurB.Color
				}
				var err error
				blurredTex, err = c.runGaussianBlur(enc, blurSrc, float64(r), st)
				if err != nil {
					return err
				}
				blurHasCache = true
				blurCacheTex = blurredTex
				blurCacheSigma = r
				blurDirty = nothing
			}

			ensureTargetPass()
			applyScissor(it.step)
			if it.kind == stepBackdropBlur {
				hasColor := float32(0)
				if it.step.hasColor {
					hasColor = 1
				}
				cm := it.step.colorMat
				uBuf, err := c.uniformBuf(&c.backdropBufs, st.bdIdx, []float32{
					it.step.boxSize[0], it.step.boxSize[1], it.step.alpha, hasColor,
					it.step.radii[0], it.step.radii[1], it.step.radii[2], it.step.radii[3],
					it.step.tint[0], it.step.tint[1], it.step.tint[2], it.step.tint[3],
					cm.m[0], cm.m[1], cm.m[2], cm.m[3],
					cm.m[4], cm.m[5], cm.m[6], cm.m[7],
					cm.m[8], cm.m[9], cm.m[10], cm.m[11],
					cm.m[12], cm.m[13], cm.m[14], cm.m[15],
					cm.bias[0], cm.bias[1], cm.bias[2], cm.bias[3],
				})
				if err != nil {
					return err
				}
				st.bdIdx++
				bg, err := c.cachedBG1(c.backdropLay, blurredTex, uBuf)
				if err != nil {
					return err
				}
				curPass.SetPipeline(c.backdropPipe)
				curPass.SetVertexBuffer(0, fxBuf, 0)
				curPass.SetBindGroup(0, bg)
				curPass.Draw(6, it.vertStart)
			} else {
				l2s := it.step.localToScreen
				w, h := float64(c.width), float64(c.height)
				uBuf, err := c.uniformBuf(&c.glassBufs, st.glIdx, []float32{
					it.step.boxSize[0], it.step.boxSize[1], it.step.alpha, 0,
					it.step.radii[0], it.step.radii[1], it.step.radii[2], it.step.radii[3],
					it.step.glassP0[0], it.step.glassP0[1], it.step.glassP0[2], it.step.glassP0[3],
					it.step.tint[0], it.step.tint[1], it.step.tint[2], it.step.tint[3],
					it.step.glassP2[0], it.step.glassP2[1], it.step.glassP2[2], it.step.glassP2[3],
					it.step.glassP3[0], it.step.glassP3[1], it.step.glassP3[2], it.step.glassP3[3],
					float32(l2s[0] / w), float32(l2s[2] / w), float32(l2s[4] / w), 0,
					float32(l2s[1] / h), float32(l2s[3] / h), float32(l2s[5] / h), 0,
				})
				if err != nil {
					return err
				}
				st.glIdx++
				bg, err := c.cachedBG1(c.glassLay, blurredTex, uBuf)
				if err != nil {
					return err
				}
				curPass.SetPipeline(c.glassPipe)
				curPass.SetVertexBuffer(0, fxBuf, 0)
				curPass.SetBindGroup(0, bg)
				curPass.Draw(6, it.vertStart)
			}
			blurDirty = blurDirty.union(it.step.box)

		case stepTransition:
			if !cleared {
				ensureTargetPass()
			}
			endTargetPass()
			blurHasCache = false

			rts, err := c.transitionTargets(depth)
			if err != nil {
				return err
			}
			fromRT, toRT := rts[0], rts[1]
			childBackdrop := target.Color
			if parentBackdrop != nil && !cleared {
				childBackdrop = parentBackdrop
			}
			if err := c.renderSteps(enc, sample, runs, fromRT, 0, it.step.fromSteps, depth+1, childBackdrop, st); err != nil {
				return err
			}
			if err := c.renderSteps(enc, sample, runs, toRT, 0, it.step.toSteps, depth+1, childBackdrop, st); err != nil {
				return err
			}
			if it.step.transBlurFrom > 0.1 {
				if err := c.runGaussianBlurInto(enc, fromRT.Color, fromRT.Color, float64(it.step.transBlurFrom), st); err != nil {
					return err
				}
			}
			if it.step.transBlurTo > 0.1 {
				if err := c.runGaussianBlurInto(enc, toRT.Color, toRT.Color, float64(it.step.transBlurTo), st); err != nil {
					return err
				}
			}

			if it.step.transKind == transFlip || it.step.transKind == transCube || it.step.transKind == transDoorway {
				if len(it.step.trans3D) == 0 {
					continue
				}
				qVerts := make([]float32, 0, 6*10*len(it.step.trans3D))
				for _, q := range it.step.trans3D {
					qVerts = c.quad3DRect(qVerts, q.clip, q.uvMin, q.uvMax, q.tint)
				}
				qBuf, err := c.pooledVerts(&c.subVerts, st.vertIdx, qVerts, 10)
				if err != nil {
					return err
				}
				st.vertIdx++
				fromBG, err := c.cachedTexBG(fromRT.Color)
				if err != nil {
					return err
				}
				toBG, err := c.cachedTexBG(toRT.Color)
				if err != nil {
					return err
				}

				ensureTargetPass()
				applyScissor(it.step)
				curPass.SetPipeline(c.pipe)
				curPass.SetVertexBuffer(0, qBuf, 0)
				for qi, q := range it.step.trans3D {
					if q.isTo {
						curPass.SetBindGroup(0, toBG)
					} else {
						curPass.SetBindGroup(0, fromBG)
					}
					curPass.Draw(6, uint32(qi*6))
				}
				continue
			}

			pipe, err := c.transitionPipe(it.step.transShaderKey, it.step.transShader)
			if err != nil {
				return err
			}
			p := it.step.transParams
			uBuf, err := c.uniformBuf(&c.transBufs, st.trIdx, []float32{
				it.step.boxSize[0], it.step.boxSize[1], it.step.transProgress, it.step.alpha,
				p[0], p[1], p[2], p[3],
				p[4], p[5], p[6], p[7],
			})
			if err != nil {
				return err
			}
			st.trIdx++
			bg, err := c.cachedBG2(c.transLay, fromRT.Color, toRT.Color, uBuf)
			if err != nil {
				return err
			}

			ensureTargetPass()
			applyScissor(it.step)
			curPass.SetPipeline(pipe)
			curPass.SetVertexBuffer(0, fxBuf, 0)
			curPass.SetBindGroup(0, bg)
			curPass.Draw(6, it.vertStart)
		}
	}
	endTargetPass()
	return nil
}

// composite composites a frame's samples, each a list of steps, and
// reads back their average.
func (c *compositor) composite(samples [][]step) (*image.RGBA, error) {
	c.frame++
	enc := c.dev.BeginEncoder()
	var st compositeState
	defer func() {
		for _, bg := range st.tempBinds {
			bg.Close()
		}
		for _, t := range st.tempTex {
			t.linear.Close()
			t.nearest.Close()
			t.tex.Close()
		}
	}()

	for s, steps := range samples {
		runs := 0
		if err := c.renderSteps(enc, s, &runs, c.targets[s], c.clear, steps, 0, nil, &st); err != nil {
			return nil, err
		}
	}
	result := c.targets[0]
	if len(samples) > 1 {
		p := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
			Texture: c.out.Color, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore,
		}}})
		p.SetPipeline(c.average)
		p.SetBindGroup(0, c.avgBind)
		p.Draw(3, 0)
		p.End()
		result = c.out
	}
	c.dev.Submit(enc.Finish())
	var pixels []byte
	var readErr error
	c.dev.ReadTexture(result.Color, gpu.TextureRegion{Width: uint32(c.width), Height: uint32(c.height)}, func(rgba []byte, err error) {
		pixels, readErr = rgba, err
	})
	c.r.WaitIdle()
	if readErr == nil {
		readErr = c.r.LastError()
	}
	if readErr != nil {
		return nil, fmt.Errorf("motion: compositing on the GPU: %w", readErr)
	}
	if len(pixels) != 4*c.width*c.height {
		return nil, fmt.Errorf("motion: compositing on the GPU read %d bytes, want %d", len(pixels), 4*c.width*c.height)
	}
	c.forget()
	return &image.RGBA{Pix: pixels, Stride: 4 * c.width, Rect: image.Rect(0, 0, c.width, c.height)}, nil
}

// quad appends the two triangles of the unit square mapped by m to
// pixels, in clip space, with their texture coordinates up to uv and
// their tint.
func (c *compositor) quad(verts []float32, m matrix, uv [2]float64, tint [4]float32) []float32 {
	return c.quadRect(verts, m, [2]float32{0, 0}, [2]float32{float32(uv[0]), float32(uv[1])}, tint)
}

// quadRect appends the two triangles of the unit square mapped by m to
// pixels, in clip space, with an arbitrary UV sub-rectangle and tint.
func (c *compositor) quadRect(verts []float32, m matrix, uvMin, uvMax [2]float32, tint [4]float32) []float32 {
	w, h := float64(c.width), float64(c.height)
	du, dv := float64(uvMax[0]-uvMin[0]), float64(uvMax[1]-uvMin[1])
	for _, p := range [6][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 0}, {1, 1}, {0, 1}} {
		x, y := m.apply(p[0], p[1])
		verts = append(verts,
			float32(x/w*2-1), float32(1-y/h*2), 0, 1,
			uvMin[0]+float32(p[0]*du), uvMin[1]+float32(p[1]*dv),
			tint[0], tint[1], tint[2], tint[3],
		)
	}
	return verts
}

// quad3D appends the two triangles of a 3D-projected quad using homogeneous
// clip-space coordinates so the GPU performs perspective-correct interpolation.
func (c *compositor) quad3D(verts []float32, clip [4][4]float32, uv [2]float64, tint [4]float32) []float32 {
	return c.quad3DRect(verts, clip, [2]float32{0, 0}, [2]float32{float32(uv[0]), float32(uv[1])}, tint)
}

// quad3DRect appends a 3D-projected quad with an arbitrary UV sub-rectangle.
func (c *compositor) quad3DRect(verts []float32, clip [4][4]float32, uvMin, uvMax [2]float32, tint [4]float32) []float32 {
	uvs := [4][2]float32{
		{uvMin[0], uvMin[1]},
		{uvMax[0], uvMin[1]},
		{uvMax[0], uvMax[1]},
		{uvMin[0], uvMax[1]},
	}
	for _, idx := range [6]int{0, 1, 2, 0, 2, 3} {
		v := clip[idx]
		t := uvs[idx]
		verts = append(verts,
			v[0], v[1], v[2], v[3],
			t[0], t[1],
			tint[0], tint[1], tint[2], tint[3],
		)
	}
	return verts
}

// transQuad appends the two triangles of a transition quad covering [0..bw] x [0..bh]
// mapped by localToScreen, with clip position and normalized [0..1] UV.
func (c *compositor) transQuad(verts []float32, l2s matrix, bw, bh float64) []float32 {
	w, h := float64(c.width), float64(c.height)
	for _, p := range [6][4]float64{
		{0, 0, 0, 0}, {bw, 0, 1, 0}, {bw, bh, 1, 1},
		{0, 0, 0, 0}, {bw, bh, 1, 1}, {0, bh, 0, 1},
	} {
		x, y := l2s.apply(p[0], p[1])
		verts = append(verts,
			float32(x/w*2-1), float32(1-y/h*2),
			float32(p[2]), float32(p[3]),
			0, 0,
		)
	}
	return verts
}

// fxQuad appends the two triangles of a local box [0..bw] x [0..bh] mapped by
// localToScreen to screen pixels, with clip position, local pixel position,
// and screen UV.
func (c *compositor) fxQuad(verts []float32, l2s matrix, bw, bh float64) []float32 {
	w, h := float64(c.width), float64(c.height)
	for _, p := range [6][2]float64{{0, 0}, {bw, 0}, {bw, bh}, {0, 0}, {bw, bh}, {0, bh}} {
		x, y := l2s.apply(p[0], p[1])
		verts = append(verts,
			float32(x/w*2-1), float32(1-y/h*2),
			float32(p[0]), float32(p[1]),
			float32(x/w), float32(y/h),
		)
	}
	return verts
}

func packFloat32s(verts []float32) []byte {
	if len(verts) == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(&verts[0])), 4*len(verts))
}

// writeVerts puts verts in *dst, growing the GPU buffer as needed.
func (c *compositor) writeVerts(dst **gpu.Buffer, verts []float32, minFloats int) error {
	if len(verts) == 0 {
		verts = make([]float32, minFloats)
	}
	data := packFloat32s(verts)
	if b := *dst; b == nil || b.Size() < uint64(len(data)) {
		if b != nil {
			b.Close()
		}
		buf, err := c.dev.CreateBuffer(nil, gpu.BufferDesc{Size: uint64(max(len(data), 4096)), Usage: gpu.UsageVertex | gpu.UsageCopyDst})
		if err != nil {
			return err
		}
		*dst = buf
	}
	c.dev.WriteBuffer(*dst, 0, data)
	return nil
}

// forget releases the textures of pictures, images and text runs no frame
// has drawn for a while.
func (c *compositor) forget() {
	if c.frame%keep != 0 {
		return
	}
	for p, t := range c.textures {
		if c.frame-t.used > keep {
			t.linear.Close()
			t.nearest.Close()
			t.tex.Close()
			delete(c.textures, p)
		}
	}
	for k, t := range c.imgTextures {
		if c.frame-t.used > keep {
			t.linear.Close()
			t.nearest.Close()
			t.tex.Close()
			delete(c.imgTextures, k)
		}
	}
	for k, t := range c.textTextures {
		if c.frame-t.used > keep {
			t.linear.Close()
			t.nearest.Close()
			t.tex.Close()
			delete(c.textTextures, k)
		}
	}
}

// gpuUnsupported reports whether err says there is no GPU to composite on.
func gpuUnsupported(err error) bool { return errors.Is(err, gpu.ErrUnsupported) }
