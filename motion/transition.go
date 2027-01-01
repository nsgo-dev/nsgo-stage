package motion

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// Transition is how a clip comes in or goes, over Duration: Present draws it
// at the progress Timing gives. A Transition of no Duration cuts.
type Transition struct {
	Duration time.Duration
	// Timing gives the progress, linear when nil.
	Timing Timing
	// Present draws the clips, a Fade when nil.
	Present Presentation
}

// progress returns how far the transition is at f, a frame of its own.
func (t Transition) progress(f Frame) float64 {
	if t.Timing == nil {
		return LinearTiming()(f)
	}
	return t.Timing(f)
}

// draw draws the transition at progress p of the timeline's frame f.
func (t Transition) draw(d *core.Drawing, f Frame, p float64, leaving, entering Layer) {
	present := t.Present
	if present == nil {
		present = Fade()
	}
	if f.effects != nil && effectsOf(d) == nil {
		bindEffects(d, f.effects)
		defer unbindEffects(d)
	}
	from := len(d.Ops)
	present(d, f.Size, p, leaving, entering)
	if f.effects != nil {
		f.effects.joins = append(f.effects.joins, opSpan{d, from, len(d.Ops)})
	}
}

// Timing returns a transition's progress at a frame of it, counted from
// 0 where the transition starts and with the transition's length as its
// Count: 0 as it starts and 1 as it ends, past 1 where it overshoots.
type Timing func(f Frame) float64

// LinearTiming moves a transition's progress from 0 to 1 as its frames
// pass, eased as opts say.
func LinearTiming(opts ...Interpolation) Timing {
	return func(f Frame) float64 {
		return f.Interpolate([]float64{0, float64(f.Count)}, []float64{0, 1}, opts...)
	}
}

// SpringTiming moves a transition's progress as a spring of c, its time
// stretched or squeezed so that it comes to rest as the transition ends.
func SpringTiming(c core.SpringConfig) Timing {
	rest := springRest(c)
	return func(f Frame) float64 {
		if f.Count <= 0 {
			return 1
		}
		return Spring(f.Exact/float64(f.Count)*rest, c)
	}
}

// springRest returns the seconds after which a spring of c stays within
// half a percent of 1.
func springRest(c core.SpringConfig) float64 {
	const step, limit = 1.0 / 1000, 60.0
	rest := limit
	for t := limit; t > 0; t -= step {
		if math.Abs(Spring(t, c)-1) > 0.005 {
			break
		}
		rest = t
	}
	return rest
}

// Layer draws one clip of a transition at alpha, which also multiplies
// the alphas the clip sets itself. A Layer restores the drawing's state
// after it, so a presentation may transform or clip before calling it.
type Layer func(d *core.Drawing, alpha float64)

// Presentation draws a transition at progress p: the clip leaving and the clip
// entering, inside the timeline's size. Where a clip comes in from nothing,
// leaving draws nothing; where one goes to nothing it is the entering one, as
// p runs back from 1 to 0.
type Presentation func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer)

// clipAlpha marks, in the W of a DrawAlpha it has no other use for, the
// alpha a Layer draws a clip at. The clip does not see it: to the clip
// its alpha is 1, as the Layer multiplies those the clip sets.
const clipAlpha = 1

// layer returns the Layer drawing what draw does, nothing when nil.
func layer(draw func(d *core.Drawing)) Layer {
	return func(d *core.Drawing, alpha float64) {
		if draw == nil {
			return
		}
		a := float32(min(max(alpha, 0), 1))
		d.Save().SetAlpha(a)
		from := len(d.Ops)
		d.Ops[from-1].W = clipAlpha
		draw(d)
		if a < 1 {
			for i := from; i < len(d.Ops); i++ {
				if d.Ops[i].Kind == core.DrawAlpha {
					d.Ops[i].X1 *= a
				}
			}
		}
		d.Restore()
	}
}

// Edge is the side of the timeline a clip enters from.
type Edge uint8

const (
	FromLeft Edge = iota
	FromRight
	FromTop
	FromBottom
)

// toward returns the unit step, in sizes of the timeline, from where
// a clip entering from e starts to where it ends.
func (e Edge) toward() (x, y float32) {
	switch e {
	case FromRight:
		return -1, 0
	case FromTop:
		return 0, 1
	case FromBottom:
		return 0, -1
	}
	return 1, 0
}

// recordTransition records leaving and entering into offscreen drawings and
// registers a GPU-composited transition effect on d. It returns false when d
// is not being recorded for a render or preview (for example, a bare Drawing).
func recordTransition(d *core.Drawing, size core.Size, leaving, entering Layer, te *transitionEffect) bool {
	fx := effectsOf(d)
	if fx == nil || size.Width <= 0 || size.Height <= 0 {
		return false
	}
	fromD := newDrawing()
	fromD.SetTextRendering(core.TextRenderingGeometricPrecision)
	if leaving != nil {
		leaving(fromD, 1)
	}
	toD := newDrawing()
	toD.SetTextRendering(core.TextRenderingGeometricPrecision)
	if entering != nil {
		entering(toD, 1)
	}
	te.from = fromD
	te.to = toD
	w, h := float32(size.Width), float32(size.Height)
	id := fx.add(&effectEntry{
		kind:       effectTransition,
		w:          w,
		h:          h,
		transition: te,
	})
	d.DrawImageIn(core.ImageSource{
		URI:     effectURI,
		Version: id,
		Size:    size,
	}, 0, 0, w, h)
	return true
}

func shaderPresentation(kind transitionKind, body string, params [8]float32, blurFrom, blurTo float32, edge Edge, fallback Presentation) Presentation {
	key := hashShader(kind, body)
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer) {
		te := &transitionEffect{
			kind:       kind,
			progress:   float32(p),
			params:     params,
			blurFrom:   blurFrom,
			blurTo:     blurTo,
			edge:       edge,
			shaderBody: body,
			shaderKey:  key,
		}
		if recordTransition(d, size, leaving, entering, te) {
			return
		}
		if fallback != nil {
			fallback(d, size, p, leaving, entering)
			return
		}
		leaving(d, 1)
		entering(d, p)
	}
}

// Fade cross-fades the leaving and entering clips as whole offscreen layers,
// so overlapping shapes within a clip fade together without showing through
// each other.
func Fade() Presentation {
	body := builtinTransitionWGSL(transFade)
	return shaderPresentation(transFade, body, [8]float32{}, 0, 0, FromLeft, func(d *core.Drawing, _ core.Size, p float64, leaving, entering Layer) {
		leaving(d, 1)
		entering(d, p)
	})
}

// DipTo fades the leaving clip to color c in the first half of the transition,
// then fades from c to the entering clip in the second half (e.g., dip to
// black or flash to white).
func DipTo(c core.Color) Presentation {
	cc := colorComponents(c)
	premul := [8]float32{cc[0] * cc[3], cc[1] * cc[3], cc[2] * cc[3], cc[3]}
	return shaderPresentation(transDipTo, builtinTransitionWGSL(transDipTo), premul, 0, 0, FromLeft, nil)
}

// SoftWipe uncovers the entering clip over the leaving one with a feathered
// edge moving across from e. feather is the soft edge width as a fraction of
// the frame (defaults to 0.15 when <= 0).
func SoftWipe(e Edge, feather float64) Presentation {
	if feather <= 0 {
		feather = 0.15
	}
	dx, dy := e.toward()
	return shaderPresentation(transSoftWipe, builtinTransitionWGSL(transSoftWipe), [8]float32{dx, dy, float32(feather)}, 0, 0, e, Wipe(e))
}

// Iris uncovers the entering clip with an expanding circle from the center of
// the timeline. feather is the soft edge width as a fraction of the radius
// (defaults to 0.08 when <= 0).
func Iris(feather float64) Presentation {
	if feather <= 0 {
		feather = 0.08
	}
	return shaderPresentation(transIris, builtinTransitionWGSL(transIris), [8]float32{float32(feather)}, 0, 0, FromLeft, nil)
}

// Blinds uncovers the entering clip across count parallel Venetian-blind
// strips moving from e (defaults to 8 strips when count <= 0).
func Blinds(e Edge, count int) Presentation {
	if count <= 0 {
		count = 8
	}
	dx, dy := e.toward()
	return shaderPresentation(transBlinds, builtinTransitionWGSL(transBlinds), [8]float32{dx, dy, float32(count), 0.08}, 0, 0, e, Wipe(e))
}

// BlurFade cross-fades the clips while blurring the leaving clip out and
// sharpening the entering clip in. radius is the peak Gaussian blur radius in
// points (defaults to 24 when <= 0).
func BlurFade(radius float32) Presentation {
	if radius <= 0 {
		radius = 24
	}
	body := builtinTransitionWGSL(transBlurFade)
	key := hashShader(transBlurFade, body)
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer) {
		q := float32(min(max(p, 0), 1))
		te := &transitionEffect{
			kind:       transBlurFade,
			progress:   q,
			blurFrom:   radius * q,
			blurTo:     radius * (1 - q),
			shaderBody: body,
			shaderKey:  key,
		}
		if recordTransition(d, size, leaving, entering, te) {
			return
		}
		leaving(d, 1)
		entering(d, p)
	}
}

// WhipPan rapidly pans from the leaving clip to the entering clip from e
// with directional motion blur.
func WhipPan(e Edge) Presentation {
	dx, dy := e.toward()
	return shaderPresentation(transWhipPan, builtinTransitionWGSL(transWhipPan), [8]float32{dx, dy}, 0, 0, e, Slide(e))
}

// ZoomBlur transitions between clips with a radial zoom-blur burst toward the
// center of the timeline.
func ZoomBlur() Presentation {
	return shaderPresentation(transZoomBlur, builtinTransitionWGSL(transZoomBlur), [8]float32{}, 0, 0, FromLeft, Zoom())
}

// Dissolve transitions between clips using a deterministic smooth noise mask.
// scale controls the noise feature frequency (defaults to 20 when <= 0).
func Dissolve(scale float64) Presentation {
	if scale <= 0 {
		scale = 20
	}
	return shaderPresentation(transDissolve, builtinTransitionWGSL(transDissolve), [8]float32{float32(scale), 0.12}, 0, 0, FromLeft, nil)
}

// Ripple transitions between clips with a refracting ripple wave expanding
// from the center.
func Ripple() Presentation {
	return shaderPresentation(transRipple, builtinTransitionWGSL(transRipple), [8]float32{0.03, 28}, 0, 0, FromLeft, nil)
}

// Swirl twists both clips around the center in a vortex as they blend.
func Swirl() Presentation {
	return shaderPresentation(transSwirl, builtinTransitionWGSL(transSwirl), [8]float32{1.25}, 0, 0, FromLeft, nil)
}

// Glitch transitions between clips with deterministic horizontal slice shifts
// and RGB chromatic separation.
func Glitch() Presentation {
	return shaderPresentation(transGlitch, builtinTransitionWGSL(transGlitch), [8]float32{1}, 0, 0, FromLeft, nil)
}

// Pixelate pixelates the leaving clip into increasingly coarse blocks, swaps
// to the entering clip at the midpoint, and sharpens it back to full
// resolution. maxBlock is the peak block size in pixels (defaults to 32 when
// <= 0).
func Pixelate(maxBlock float32) Presentation {
	if maxBlock <= 0 {
		maxBlock = 32
	}
	return shaderPresentation(transPixelate, builtinTransitionWGSL(transPixelate), [8]float32{maxBlock}, 0, 0, FromLeft, nil)
}

// Flip rotates the leaving clip 180 degrees in 3D around its center to reveal
// the entering clip on its back face. FromLeft and FromRight flip horizontally
// around the Y axis; FromTop and FromBottom flip vertically around the X axis.
func Flip(e Edge) Presentation {
	return shaderPresentation(transFlip, "", [8]float32{}, 0, 0, e, Slide(e))
}

// Cube rotates the leaving and entering clips as adjacent faces of a 3D cube
// turning 90 degrees from e.
func Cube(e Edge) Presentation {
	return shaderPresentation(transCube, "", [8]float32{}, 0, 0, e, Slide(e))
}

// Doorway splits the leaving clip open like 3D double doors while the entering
// clip scales forward from behind.
func Doorway() Presentation {
	return shaderPresentation(transDoorway, "", [8]float32{}, 0, 0, FromLeft, Zoom())
}

// ShaderTransition runs a custom WGSL fragment function to transition between
// the leaving and entering clips.
//
// body must define:
//
//	fn transition(uv: vec2<f32>, p: f32) -> vec4<f32>
//
// Inside body, sampleFrom(uv) and sampleTo(uv) sample the premultiplied RGBA
// offscreen textures of the leaving and entering clips (returning 0 outside
// [0, 1]), u.size holds the frame size in pixels, and u.params0 / u.params1
// hold up to 8 float32 parameters passed in params. Any WGSL compilation error
// fails the render.
func ShaderTransition(body string, params ...float32) Presentation {
	var p [8]float32
	copy(p[:], params)
	return shaderPresentation(transCustomShader, body, p, 0, 0, FromLeft, nil)
}

// Slide slides the entering clip in from e, pushing the leaving one
// out on the other side.
func Slide(e Edge) Presentation {
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer) {
		dx, dy := e.toward()
		w, h, q := float32(size.Width), float32(size.Height), float32(p)
		d.Save().Translate(dx*w*q, dy*h*q)
		leaving(d, 1)
		d.Restore()
		d.Save().Translate(dx*w*(q-1), dy*h*(q-1))
		entering(d, 1)
		d.Restore()
	}
}

// Wipe uncovers the entering clip over the leaving one with an edge
// moving across from e.
func Wipe(e Edge) Presentation {
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer) {
		w, h := float32(size.Width), float32(size.Height)
		q := float32(min(max(p, 0), 1))
		leaving(d, 1)
		d.Save().BeginPath()
		switch e {
		case FromRight:
			d.Rect(w*(1-q), 0, w*q, h)
		case FromTop:
			d.Rect(0, 0, w, h*q)
		case FromBottom:
			d.Rect(0, h*(1-q), w, h*q)
		default:
			d.Rect(0, 0, w*q, h)
		}
		d.Clip()
		entering(d, 1)
		d.Restore()
	}
}

// Zoom grows the entering clip from nothing at the timeline's
// center over the leaving one.
func Zoom() Presentation {
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer) {
		cx, cy := float32(size.Width)/2, float32(size.Height)/2
		// A scale of 0 would leave no transform to draw with.
		s := float32(max(p, 1e-4))
		leaving(d, 1)
		d.Save().Translate(cx, cy).Scale(s, s).Translate(-cx, -cy)
		entering(d, 1)
		d.Restore()
	}
}

// ClockWipe uncovers the entering clip over the leaving one with a hand
// sweeping clockwise from twelve o'clock round the timeline's center.
func ClockWipe() Presentation {
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer) {
		w, h := float32(size.Width), float32(size.Height)
		cx, cy := w/2, h/2
		q := min(max(p, 0), 1)
		leaving(d, 1)
		d.Save().BeginPath()
		switch {
		case q >= 1:
			d.Rect(0, 0, w, h)
		case q > 0:
			r := float32(math.Hypot(float64(w), float64(h)))
			top := float32(-math.Pi / 2)
			d.MoveTo(cx, cy).Arc(cx, cy, r, top, top+float32(2*math.Pi*q), false).ClosePath()
		default:
			d.Rect(0, 0, 0, 0)
		}
		d.Clip()
		entering(d, 1)
		d.Restore()
	}
}
