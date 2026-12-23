package motion

import (
	"fmt"
	"image"
	"math"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
)

// BackdropBlur configures a backdrop blur drawn by Frame.BackdropBlur.
type BackdropBlur struct {
	// Radius is the Gaussian blur radius (standard deviation) in points.
	// When zero, any core.Blur in Filters is used instead.
	Radius float32
	// CornerRadius rounds every corner by the same radius in points when
	// Corners is zero.
	CornerRadius float32
	// Corners sets per-corner radii in points, overriding CornerRadius when
	// non-zero.
	Corners core.Corners
	// Tint is an optional color blended over the blurred backdrop.
	Tint core.Color
	// Filters are optional CSS-style filters applied to the backdrop after
	// blurring (such as core.Saturate, core.Brightness, core.Contrast,
	// core.Grayscale, core.HueRotate, core.Invert, core.Sepia, core.Opacity).
	Filters []core.Filter
}

// Glass configures a Liquid Glass surface drawn by Frame.Glass, matching
// NSGo's Liquid Glass material.
type Glass struct {
	// Effect selects the glass material: core.GlassRegular (default when
	// zero) or core.GlassClear.
	Effect core.GlassEffect
	// Dark selects the dark-mode tone curve for core.GlassRegular.
	Dark bool
	// CornerRadius rounds every corner by the same radius in points when
	// Corners is zero.
	CornerRadius float32
	// Corners sets per-corner radii in points, overriding CornerRadius when
	// non-zero.
	Corners core.Corners
	// Tint is an optional color blended into the glass.
	Tint core.Color
	// Blur overrides the material's default backdrop blur radius in points
	// when positive.
	Blur float32
}

// Draw3DOptions configures a 3D-transformed image drawn by Frame.Draw3D.
type Draw3DOptions struct {
	// Transform is the 3D transform applied around Origin (perspective,
	// rotations around X/Y/Z, skew, scale, translation, or an arbitrary
	// core.Matrix3D in Then).
	Transform core.Transform
	// Origin is the point in the box that Transform acts around; zero is
	// the center.
	Origin core.ObjectPosition
	// BackfaceHidden hides the image while its 3D rotation turns its back
	// toward the viewer.
	BackfaceHidden bool
	// Tint multiplies the image's color when non-zero.
	Tint core.Color
}

// BackdropBlur blurs what has been drawn behind the rectangle (x, y, w, h)
// in points, rounded by opts' corners, with optional color filters and tint.
// It follows d's current transform and alpha.
func (f Frame) BackdropBlur(d *core.Drawing, x, y, w, h float32, opts BackdropBlur) {
	if d == nil || w <= 0 || h <= 0 || f.effects == nil {
		return
	}
	id := f.effects.add(&effectEntry{
		kind: effectBackdropBlur,
		w:    w,
		h:    h,
		blur: opts,
	})
	d.DrawImageIn(core.ImageSource{
		URI:     effectURI,
		Version: id,
		Size:    core.Size{Width: core.Points(w), Height: core.Points(h)},
	}, x, y, w, h)
}

// Glass draws a Liquid Glass surface over the rectangle (x, y, w, h) in
// points, blurring and refracting what has been drawn behind it with edge
// lens distortion, tone mapping and a specular rim. It follows d's current
// transform and alpha.
func (f Frame) Glass(d *core.Drawing, x, y, w, h float32, opts Glass) {
	if d == nil || w <= 0 || h <= 0 || f.effects == nil {
		return
	}
	id := f.effects.add(&effectEntry{
		kind:  effectGlass,
		w:     w,
		h:     h,
		glass: opts,
	})
	d.DrawImageIn(core.ImageSource{
		URI:     effectURI,
		Version: id,
		Size:    core.Size{Width: core.Points(w), Height: core.Points(h)},
	}, x, y, w, h)
}

// Draw3D draws img in the rectangle (x, y, w, h) in points, transformed in
// 3D by opts.Transform with perspective-correct texture mapping. When w and h
// are both zero, img.Size is used. img may be a Frame.Picture or any
// core.ImageSource. It follows d's current transform and alpha.
func (f Frame) Draw3D(d *core.Drawing, img core.ImageSource, x, y, w, h float32, opts Draw3DOptions) {
	if d == nil || img.Empty() || f.effects == nil {
		return
	}
	if w == 0 && h == 0 {
		w, h = float32(img.Size.Width), float32(img.Size.Height)
		if (w == 0 || h == 0) && img.Pixels != nil {
			b := img.Pixels.Bounds()
			w, h = float32(b.Dx()), float32(b.Dy())
		}
	}
	if w <= 0 || h <= 0 {
		return
	}
	id := f.effects.add(&effectEntry{
		kind: effect3D,
		w:    w,
		h:    h,
		img:  img,
		tr3d: opts,
	})
	d.DrawImageIn(core.ImageSource{
		URI:     effectURI,
		Version: id,
		Size:    core.Size{Width: core.Points(w), Height: core.Points(h)},
	}, x, y, w, h)
}

// effectURI marks the placeholder image ops recorded for Frame.BackdropBlur,
// Frame.Glass, Frame.Draw3D and Frame.Layer.
const effectURI = "nsgo-stage:effect"

type effectKind uint8

const (
	effectBackdropBlur effectKind = iota + 1
	effectGlass
	effect3D
	effectTransition
	effectLayer
)

type effectEntry struct {
	id         uint64
	kind       effectKind
	w, h       float32
	blur       BackdropBlur
	glass      Glass
	img        core.ImageSource
	tr3d       Draw3DOptions
	transition *transitionEffect
	layer      *layerEffect
}

// drawingEffects associates an active frame's Drawing with its effects collector
// during Series transitions, so Presentation functions can register GPU-composited
// transitions without changing the Presentation signature.
var drawingEffects sync.Map // map[*core.Drawing]*effects

func bindEffects(d *core.Drawing, fx *effects) {
	if d != nil && fx != nil {
		drawingEffects.Store(d, fx)
	}
}

func unbindEffects(d *core.Drawing) {
	if d != nil {
		drawingEffects.Delete(d)
	}
}

func effectsOf(d *core.Drawing) *effects {
	if d == nil {
		return nil
	}
	v, ok := drawingEffects.Load(d)
	if !ok {
		return nil
	}
	return v.(*effects)
}

type effects struct {
	next  uint64
	drawn map[uint64]*effectEntry
	// joins are the ops transitions between scenes drew, for finding
	// what is on its way.
	joins []opSpan
	// repaint, when set, changes each layer's drawing recorded.
	repaint func(d *core.Drawing)
}

func newEffects() *effects { return &effects{} }

func (e *effects) add(entry *effectEntry) uint64 {
	e.next++
	entry.id = e.next
	if e.drawn == nil {
		e.drawn = map[uint64]*effectEntry{}
	}
	e.drawn[entry.id] = entry
	return entry.id
}

func (e *effects) take() map[uint64]*effectEntry {
	out := e.drawn
	e.drawn, e.joins = nil, nil
	return out
}

func hasEffects(d *core.Drawing, fx map[uint64]*effectEntry) bool {
	if len(fx) == 0 {
		return false
	}
	for _, img := range d.Images {
		if img.URI == effectURI && fx[img.Version] != nil {
			return true
		}
	}
	return false
}

func effectOf(d *core.Drawing, op core.DrawOp, fx map[uint64]*effectEntry) *effectEntry {
	if len(fx) == 0 || op.ImageIndex <= 0 || int(op.ImageIndex) > len(d.Images) {
		return nil
	}
	img := d.Images[op.ImageIndex-1]
	if img.URI != effectURI {
		return nil
	}
	return fx[img.Version]
}

// fitCorners returns the four corner radii (top-left, top-right, bottom-right,
// bottom-left) in points, fitted to a box of w by h points per CSS rules.
func fitCorners(corners core.Corners, radius, w, h float32) [4]float32 {
	if corners == (core.Corners{}) && radius > 0 {
		corners = core.AllCorners(core.Points(radius))
	}
	tl := max(float32(corners.TopLeft), 0)
	tr := max(float32(corners.TopRight), 0)
	br := max(float32(corners.BottomRight), 0)
	bl := max(float32(corners.BottomLeft), 0)
	f := float32(1)
	if s := tl + tr; s > w && s > 0 {
		f = min(f, w/s)
	}
	if s := bl + br; s > w && s > 0 {
		f = min(f, w/s)
	}
	if s := tl + bl; s > h && s > 0 {
		f = min(f, h/s)
	}
	if s := tr + br; s > h && s > 0 {
		f = min(f, h/s)
	}
	return [4]float32{tl * f, tr * f, br * f, bl * f}
}

// colorMatrix5 is a 4x4 linear color transform plus a 4-component bias,
// matching CSS/SVG feColorMatrix on straight RGBA in [0, 1].
type colorMatrix5 struct {
	m    [16]float32 // row-major 4x4
	bias [4]float32
}

var identityColorMatrix = colorMatrix5{
	m: [16]float32{
		1, 0, 0, 0,
		0, 1, 0, 0,
		0, 0, 1, 0,
		0, 0, 0, 1,
	},
}

// mul returns a after b (b applied first, then a).
func (a colorMatrix5) mul(b colorMatrix5) colorMatrix5 {
	var out colorMatrix5
	for r := range 4 {
		for c := range 4 {
			var s float32
			for k := range 4 {
				s += a.m[r*4+k] * b.m[k*4+c]
			}
			out.m[r*4+c] = s
		}
		var bs float32
		for k := range 4 {
			bs += a.m[r*4+k] * b.bias[k]
		}
		out.bias[r] = bs + a.bias[r]
	}
	return out
}

// filtersMatrix combines CSS color filters into one color matrix and returns
// the maximum blur radius found in filters (in points).
func filtersMatrix(filters []core.Filter) (cm colorMatrix5, blur float32, hasColor bool) {
	cm = identityColorMatrix
	for _, f := range filters {
		switch f.Kind {
		case core.FilterBlur:
			if f.Amount > blur {
				blur = f.Amount
			}
		case core.FilterBrightness:
			a := max(f.Amount, 0)
			cm = colorMatrix5{m: [16]float32{
				a, 0, 0, 0,
				0, a, 0, 0,
				0, 0, a, 0,
				0, 0, 0, 1,
			}}.mul(cm)
			hasColor = true
		case core.FilterContrast:
			a := max(f.Amount, 0)
			o := 0.5 * (1 - a)
			cm = colorMatrix5{
				m: [16]float32{
					a, 0, 0, 0,
					0, a, 0, 0,
					0, 0, a, 0,
					0, 0, 0, 1,
				},
				bias: [4]float32{o, o, o, 0},
			}.mul(cm)
			hasColor = true
		case core.FilterGrayscale:
			a := min(max(f.Amount, 0), 1)
			inv := 1 - a
			cm = colorMatrix5{m: [16]float32{
				0.2126*a + inv, 0.7152 * a, 0.0722 * a, 0,
				0.2126 * a, 0.7152*a + inv, 0.0722 * a, 0,
				0.2126 * a, 0.7152 * a, 0.0722*a + inv, 0,
				0, 0, 0, 1,
			}}.mul(cm)
			hasColor = true
		case core.FilterSaturate:
			s := max(f.Amount, 0)
			cm = colorMatrix5{m: [16]float32{
				0.2126 + 0.7874*s, 0.7152 - 0.7152*s, 0.0722 - 0.0722*s, 0,
				0.2126 - 0.2126*s, 0.7152 + 0.2848*s, 0.0722 - 0.0722*s, 0,
				0.2126 - 0.2126*s, 0.7152 - 0.7152*s, 0.0722 + 0.9278*s, 0,
				0, 0, 0, 1,
			}}.mul(cm)
			hasColor = true
		case core.FilterInvert:
			a := min(max(f.Amount, 0), 1)
			k := 1 - 2*a
			cm = colorMatrix5{
				m: [16]float32{
					k, 0, 0, 0,
					0, k, 0, 0,
					0, 0, k, 0,
					0, 0, 0, 1,
				},
				bias: [4]float32{a, a, a, 0},
			}.mul(cm)
			hasColor = true
		case core.FilterSepia:
			a := min(max(f.Amount, 0), 1)
			inv := 1 - a
			cm = colorMatrix5{m: [16]float32{
				inv + 0.393*a, 0.769 * a, 0.189 * a, 0,
				0.349 * a, inv + 0.686*a, 0.168 * a, 0,
				0.272 * a, 0.534 * a, inv + 0.131*a, 0,
				0, 0, 0, 1,
			}}.mul(cm)
			hasColor = true
		case core.FilterHueRotate:
			rad := float64(f.Amount) * math.Pi / 180
			sin, cos := float32(math.Sin(rad)), float32(math.Cos(rad))
			cm = colorMatrix5{m: [16]float32{
				0.213 + cos*0.787 - sin*0.213, 0.715 - cos*0.715 - sin*0.715, 0.072 - cos*0.072 + sin*0.928, 0,
				0.213 - cos*0.213 + sin*0.143, 0.715 + cos*0.285 + sin*0.140, 0.072 - cos*0.072 - sin*0.283, 0,
				0.213 - cos*0.213 - sin*0.787, 0.715 - cos*0.715 + sin*0.715, 0.072 + cos*0.928 + sin*0.072, 0,
				0, 0, 0, 1,
			}}.mul(cm)
			hasColor = true
		case core.FilterOpacity:
			a := min(max(f.Amount, 0), 1)
			cm = colorMatrix5{m: [16]float32{
				1, 0, 0, 0,
				0, 1, 0, 0,
				0, 0, 1, 0,
				0, 0, 0, a,
			}}.mul(cm)
			hasColor = true
		}
	}
	return cm, blur, hasColor
}

// colorComponents returns c as straight float32 RGBA in [0, 1].
func colorComponents(c core.Color) [4]float32 {
	if c == 0 {
		return [4]float32{}
	}
	r, g, b, a := c.Components()
	return [4]float32{float32(r), float32(g), float32(b), float32(a)}
}

// computeGlassUniforms computes the Liquid Glass shader parameters for a box of
// w by h points at scale pixels per point, matching NSGo's Liquid Glass material.
func computeGlassUniforms(g Glass, w, h float32, scale float64) (radii, p0, p1, p2, p3 [4]float32, blur float32) {
	sc := float32(scale)
	corners := fitCorners(g.Corners, g.CornerRadius, w, h)
	radii = [4]float32{corners[0] * sc, corners[1] * sc, corners[2] * sc, corners[3] * sc}
	m := min(w, h)
	bezel := min(36, m/2)
	p0 = [4]float32{bezel * sc, 1.6 * bezel * sc, 0.35, max(sc*0.75, 1)}
	p1 = colorComponents(g.Tint)
	p3 = [4]float32{0, 1, 0, 0}
	blur = min(max(m*0.035, 1), 10)
	switch {
	case g.Effect == core.GlassClear:
		blur = 1
		p2 = [4]float32{0.125, 1.082, 1, 1}
	case g.Dark:
		p2 = [4]float32{0.15, 0.51, 2, 2.2}
	default:
		p2 = [4]float32{0.541, 1, 1.2, 1}
	}
	if g.Blur > 0 {
		blur = g.Blur
	}
	return radii, p0, p1, p2, p3, blur
}

// place3D returns the matrix from points of the rectangle (x, y, w, h), from
// its top left, to pixels: opts.Transform, then the canvas state stM.
func place3D(x, y, w, h float64, opts Draw3DOptions, stM matrix, scale float64) core.Matrix3D {
	ox, oy := w/2, h/2
	if opts.Origin != (core.ObjectPosition{}) {
		at := opts.Origin.Place(core.Size{Width: core.Points(w), Height: core.Points(h)}, core.Size{})
		ox, oy = float64(at.X), float64(at.Y)
	}
	m3d := opts.Transform.Matrix(core.Point{X: core.Points(ox), Y: core.Points(oy)})
	place2d := stM.mul(matrix{1, 0, 0, 1, x, y})
	px2d := matrix{scale, 0, 0, scale, 0, 0}.mul(place2d)
	mpx := core.Matrix3D{
		px2d[0], px2d[1], 0, 0,
		px2d[2], px2d[3], 0, 0,
		0, 0, 1, 0,
		px2d[4], px2d[5], 0, 1,
	}
	return mpx.Mul(m3d)
}

// project3DQuad computes the 4 clip-space homogeneous vertices (TL, TR, BR, BL)
// and 2D screen bounding box for a rectangle (x, y, w, h) in points with a
// 1-pixel transparent border (bw, bh in points), transformed by opts.Transform
// and the current 2D canvas state st.m. Returns visible=false if culled or
// behind the camera.
func project3DQuad(
	x, y, w, h, bw, bh float64,
	opts Draw3DOptions,
	stM matrix,
	scale float64,
	frameW, frameH float64,
) (clip [4][4]float32, bounds box, visible bool) {
	m := place3D(x, y, w, h, opts, stM, scale)
	corners := [4][2]float64{
		{-bw, -bh},
		{w + bw, -bh},
		{w + bw, h + bh},
		{-bw, h + bh},
	}
	var screen [4][2]float64
	bounds = nothing
	for i, c := range corners {
		lx, ly := c[0], c[1]
		px := m[0]*lx + m[4]*ly + m[12]
		py := m[1]*lx + m[5]*ly + m[13]
		pw := m[3]*lx + m[7]*ly + m[15]
		if pw <= 1e-4 {
			return clip, nothing, false
		}
		sx, sy := px/pw, py/pw
		screen[i] = [2]float64{sx, sy}
		bounds = bounds.add(sx, sy)
		clip[i] = [4]float32{
			float32(2*px/frameW - pw),
			float32(pw - 2*py/frameH),
			0,
			float32(pw),
		}
	}
	if opts.BackfaceHidden {
		// In screen space (Y down), a front-facing TL->TR->BR triangle has positive cross product.
		cross := (screen[1][0]-screen[0][0])*(screen[2][1]-screen[0][1]) -
			(screen[1][1]-screen[0][1])*(screen[2][0]-screen[0][0])
		if cross <= 0 {
			return clip, nothing, false
		}
	}
	return clip, bounds, true
}

// resolveEffectImage loads or rasterizes a non-Picture ImageSource into an
// *image.RGBA with a 1-pixel transparent border for smooth 3D edge sampling.
func (c Composition) resolveEffectImage(src core.ImageSource, w, h float32) (*image.RGBA, error) {
	if src.Pixels != nil {
		b := src.Pixels.Bounds()
		pw, ph := b.Dx(), b.Dy()
		if pw <= 0 || ph <= 0 {
			return nil, fmt.Errorf("motion: Draw3D image has empty bounds")
		}
		out := image.NewRGBA(image.Rect(0, 0, pw+2, ph+2))
		for y := range ph {
			copy(out.Pix[(y+1)*out.Stride+4:(y+1)*out.Stride+4+4*pw],
				src.Pixels.Pix[src.Pixels.PixOffset(b.Min.X, b.Min.Y+y):])
		}
		return out, nil
	}
	scale := c.scale()
	pw, ph := pixelsFor(w, scale), pixelsFor(h, scale)
	size := core.Size{Width: core.Points(float64(pw) / scale), Height: core.Points(float64(ph) / scale)}
	d := newDrawing()
	d.DrawImageIn(src, 0, 0, float32(size.Width), float32(size.Height))
	img, err := rasterize(d, size, scale)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, pw+2, ph+2))
	for y := range min(ph, b.Dy()) {
		copy(out.Pix[(y+1)*out.Stride+4:(y+1)*out.Stride+4+4*min(pw, b.Dx())],
			img.Pix[img.PixOffset(b.Min.X, b.Min.Y+y):])
	}
	return out, nil
}
