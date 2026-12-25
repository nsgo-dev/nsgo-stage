package motion

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
)

// Point3 is a point of a space, in points: X to the right and Y down from the
// frame's top left, as in a drawing, and Z toward the viewer, so that what is
// farther has a smaller Z.
type Point3 struct{ X, Y, Z float32 }

// Camera is how Frame.Space sees the layers placed in a space. It is a plain
// value a frame computes, which nothing keeps: start from Frame.Camera, and
// move its numbers as any others.
type Camera struct {
	// Position is where the camera stands, and Target the point it has in
	// the middle of its picture.
	Position, Target Point3
	// Roll is how far the camera turns clockwise around its view, in
	// degrees, which turns the picture the other way.
	Roll float32
	// FOV is the vertical field of view, in degrees from the top of the
	// picture to its bottom, whatever its width.
	FOV float32
	// Aperture is the diameter of the lens in points, which blurs what is
	// out of focus. At 0 everything is sharp.
	//
	// As behind a thin lens, a point at depth z spreads over
	// Aperture·|z-Focus|/z points of the plane in focus: evenly to both
	// sides of it, and never past the aperture itself however far away.
	// The blur is the Gaussian of the same deviation.
	Aperture float32
	// Focus is the depth that is sharp, as Depth measures it, and the
	// target's when 0.
	Focus float32
}

// defaultFOV is the vertical field of view of Frame.Camera, as stage3d's.
const defaultFOV = 40

// nearest is the depth at which layers are cut off, as a share of that at
// which they have their own size.
const nearest = 0.01

// smallest is the size, as a share of its own, under which a layer that faces
// the camera is drawn at its own and averaged down.
const smallest = 0.5

// Camera returns the camera that shows layers as they are: every layer at a
// depth of 0 that faces it looks as Frame.Layer draws it. It stands in front
// of the middle of the frame, looks straight at it with a FOV of 40 degrees,
// and keeps everything sharp.
func (f Frame) Camera() Camera {
	middle := Point3{X: float32(f.Size.Width) / 2, Y: float32(f.Size.Height) / 2}
	c := Camera{Position: middle, Target: middle, FOV: defaultFOV}
	c.Position.Z = float32(focalLength(float64(f.Size.Height), defaultFOV))
	return c
}

// focalLength returns the depth at which what a camera of a vertical field of
// view of fov degrees sees is height large.
func focalLength(height, fov float64) float64 { return height / 2 / math.Tan(fov*math.Pi/360) }

// Depth returns how far p lies in front of the camera, along its view: what
// Focus takes, and what orders layers. It is negative behind the camera.
func (c Camera) Depth(p Point3) float32 {
	forward, ok := c.forward()
	if !ok {
		return 0
	}
	return float32(vec3Of(p).sub(vec3Of(c.Position)).dot(forward))
}

func (c Camera) forward() (vec3, bool) {
	return vec3Of(c.Target).sub(vec3Of(c.Position)).unit()
}

// Place is where a layer lies in a space. The zero Place leaves the layer's
// points where they are in the frame, at a depth of 0.
type Place struct {
	// X, Y and Z are where the layer's point 0, 0 lies. The layer scales
	// and turns about it, and its depth is the layer's, for the order
	// layers are drawn in and for how far out of focus they are: to turn a
	// card about its middle, draw it around 0, 0.
	X, Y, Z float32
	// RotateX, RotateY and RotateZ turn the layer, in degrees, as those of
	// Draw3D's Transform do: about Z in its own plane first, clockwise,
	// then about Y, its right side away from the viewer, then about X, its
	// top away.
	RotateX, RotateY, RotateZ float32
	// Scale sizes the layer, 1 when 0.
	Scale float32
}

// vec3 is a direction or a point in a space.
type vec3 [3]float64

func vec3Of(p Point3) vec3 { return vec3{float64(p.X), float64(p.Y), float64(p.Z)} }

func (a vec3) sub(b vec3) vec3      { return vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vec3) scale(k float64) vec3 { return vec3{a[0] * k, a[1] * k, a[2] * k} }
func (a vec3) dot(b vec3) float64   { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vec3) cross(b vec3) vec3 {
	return vec3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

// unit returns a at a length of 1, and false when it has no direction.
func (a vec3) unit() (vec3, bool) {
	n := math.Sqrt(a.dot(a))
	if !(n > 1e-6) || math.IsInf(n, 0) {
		return vec3{}, false
	}
	return a.scale(1 / n), true
}

// cameraView is a Camera ready to see a picture of a size.
type cameraView struct {
	at                   vec3
	right, down, forward vec3
	// focal is the depth at which layers have their own size, and middle
	// the picture's.
	focal  float64
	middle [2]float64
	// focus is the depth in focus.
	aperture, focus float64
}

// view returns c seeing a picture of size, or why it cannot.
func (c Camera) view(size core.Size) (*cameraView, error) {
	for _, v := range []float32{c.Position.X, c.Position.Y, c.Position.Z, c.Target.X, c.Target.Y, c.Target.Z, c.Roll, c.FOV, c.Aperture, c.Focus} {
		if v != v || math.IsInf(float64(v), 0) {
			return nil, fmt.Errorf("motion: a number of the camera is not one: %+v", c)
		}
	}
	if !(c.FOV > 0 && c.FOV < 180) {
		return nil, fmt.Errorf("motion: the camera's FOV is %v degrees, not between 0 and 180; start from Frame.Camera", c.FOV)
	}
	forward, ok := c.forward()
	if !ok {
		return nil, fmt.Errorf("motion: the camera stands on its target, %+v; start from Frame.Camera", c.Target)
	}
	if c.Aperture < 0 || c.Focus < 0 {
		return nil, fmt.Errorf("motion: the camera's Aperture %v or Focus %v is negative", c.Aperture, c.Focus)
	}
	right, ok := forward.cross(vec3{0, 1, 0}).unit()
	if !ok {
		// Straight up or down, where the picture's sides still are the space's.
		right = vec3{1, 0, 0}
	}
	down := right.cross(forward)
	v := &cameraView{
		at: vec3Of(c.Position), right: right, down: down, forward: forward,
		focal:    focalLength(float64(size.Height), float64(c.FOV)),
		middle:   [2]float64{float64(size.Width) / 2, float64(size.Height) / 2},
		aperture: float64(c.Aperture), focus: float64(c.Focus),
	}
	if c.Roll != 0 {
		sin, cos := math.Sincos(float64(c.Roll) * math.Pi / 180)
		for i := range 3 {
			v.right[i] = cos*right[i] + sin*down[i]
			v.down[i] = cos*down[i] - sin*right[i]
		}
	}
	if v.focus == 0 {
		v.focus = math.Sqrt(vec3Of(c.Target).sub(v.at).dot(vec3Of(c.Target).sub(v.at)))
	}
	return v, nil
}

func (v *cameraView) depth(p vec3) float64 { return p.sub(v.at).dot(v.forward) }

// project returns the projection from the points of a layer at p to those of
// the picture. What it divides by is the depth, 1 where layers have their own
// size.
func (v *cameraView) project(p Place) projection {
	k := float64(p.Scale)
	if k == 0 {
		k = 1
	}
	sx, cx := math.Sincos(float64(p.RotateX) * math.Pi / 180)
	sy, cy := math.Sincos(float64(p.RotateY) * math.Pi / 180)
	sz, cz := math.Sincos(float64(p.RotateZ) * math.Pi / 180)
	// The columns of the turns about X, Y and Z, of which the last acts first.
	across := vec3{cy * cz, cx*sz + sx*sy*cz, sx*sz - cx*sy*cz}.scale(k)
	along := vec3{-cy * sz, cx*cz - sx*sy*sz, sx*cz + cx*sy*sz}.scale(k)
	from := vec3{float64(p.X), float64(p.Y), float64(p.Z)}.sub(v.at)
	var out projection
	for i, c := range [3]vec3{across, along, from} {
		w := c.dot(v.forward) / v.focal
		out[i] = c.dot(v.right) + v.middle[0]*w
		out[3+i] = c.dot(v.down) + v.middle[1]*w
		out[6+i] = w
	}
	return out
}

// blur returns the deviation, in points of the picture, of how the lens blurs
// what lies at a depth.
func (v *cameraView) blur(depth float64) float64 {
	if v.aperture == 0 {
		return 0
	}
	depth = max(depth, nearest*v.focal)
	// The spread of an even disc is a quarter of its width.
	return v.aperture * math.Abs(depth-v.focus) / depth * v.focal / v.focus / 4
}

// Space is a space Frame.Space draws, in which layers are placed.
type Space struct {
	f    Frame
	view *cameraView
	// d is the drawing the layers are placed on, nil once it is drawn.
	d *core.Drawing
	// depths are those of the layers, by their effects.
	depths map[uint64]float64
}

// Space draws the layers draw places in depth, as cam sees them: near ones
// larger and moving faster than far ones, those out of focus blurred, and
// those behind the camera not at all. Whatever moves the camera, such as
// Interpolate, a spring or noise, is the frame's to compute; each sample of
// motion blur has a camera of its own.
//
// Layers are drawn from the farthest to the nearest, by the depth of the X, Y
// and Z of their places along the camera's view, and at the same depth in the
// order they are placed. That is so for tilted layers too, and layers that cut
// through each other are not parted. What comes closer than a hundredth of the
// depth at which layers have their own size is cut off.
//
// The middle of the picture is that of the frame's Size. As a layer does, it
// follows d's transform, alpha, clip, shadow and composite operator as a whole,
// and what blends in it blends with what it holds alone. draw may set the state
// of the drawing it gets for each layer but paint only layers there, or the
// frame fails. Outside a render, as for a Frame made by hand, layers are
// drawn as they are, in the order they are placed.
func (f Frame) Space(d *core.Drawing, cam Camera, draw func(d *core.Drawing, s *Space)) {
	if d == nil || draw == nil {
		return
	}
	view, err := cam.view(f.Size)
	if err != nil {
		f.Fail(err)
		return
	}
	s := &Space{f: f, view: view, depths: map[uint64]float64{}}
	f.Layer(d, LayerOptions{}, func(d *core.Drawing) {
		s.d = d
		draw(d, s)
		s.d = nil
		if f.effects != nil {
			f.Fail(s.sort(d))
		}
	})
}

// Layer draws what draw draws as one picture lying at at, treated as opts say,
// as Frame.Layer does for one in the frame's plane. d is the drawing of the
// space. Its transform, clip, alpha, shadow and composite operator apply to
// the layer as the camera shows it.
//
// draw draws in the layer's points. A layer facing the camera is drawn at the
// size it is seen, so it is as sharp close up as at rest. A tilted one is drawn
// flat, as fine as its nearest part is seen, and turned into perspective; a
// large one that comes close to the camera is softer there, as its picture is
// limited to four times the frame's pixels.
//
// Everything in the layer grows as it comes closer, shadows, Blur and Glow
// included. A tilted layer has its Blur and Glow, and the blur of the lens, as
// large all over as at its place. The lens blurs the finished layer, its mask,
// glow and shadow too. The shadow of the layer itself, set on d, keeps its
// offset and size, as it does under a transform. The
// vignette and the grain of its Grade belong to the frame: they stay where
// they are and sharp wherever the layer lies. Those of a layer drawn inside a
// tilted one are turned with it.
//
// Backdrop blur and glass show the layers behind, and a layer may hold a space
// of its own, which lies flat in it.
func (s *Space) Layer(d *core.Drawing, at Place, opts LayerOptions, draw func(d *core.Drawing)) {
	if d == nil || draw == nil {
		return
	}
	if d != s.d {
		s.f.Fail(errors.New("motion: a layer is placed on another drawing than its space's"))
		return
	}
	for _, v := range []float32{at.X, at.Y, at.Z, at.RotateX, at.RotateY, at.RotateZ, at.Scale} {
		if v != v || math.IsInf(float64(v), 0) {
			s.f.Fail(fmt.Errorf("motion: a number of a layer's place is not one: %+v", at))
			return
		}
	}
	p, depth := s.view.project(at), s.view.depth(vec3{float64(at.X), float64(at.Y), float64(at.Z)})
	id := s.f.layer(d, &layerEffect{opts: opts, place: &p, lens: s.view.blur(depth)}, draw)
	s.depths[id] = depth
}

// sort puts the ops of d that draw layers in the order of their depths, each
// with the state it was drawn in, and fails when d paints anything else.
func (s *Space) sort(d *core.Drawing) error {
	type placed struct {
		depth float64
		ops   []core.DrawOp
	}
	var layers []placed
	// state are the ops that make the state so far, and open those that a
	// Save in it began, by where it is.
	var state []core.DrawOp
	var open []int
	for _, op := range d.Ops {
		switch {
		case op.Kind.Paints():
			var depth float64
			ok := op.ImageIndex > 0 && int(op.ImageIndex) <= len(d.Images) && d.Images[op.ImageIndex-1].URI == effectURI
			if ok {
				depth, ok = s.depths[d.Images[op.ImageIndex-1].Version]
			}
			if !ok {
				return errors.New("motion: a space holds only layers; draw in a layer placed with Space.Layer")
			}
			ops := append([]core.DrawOp{{Kind: core.DrawSave}}, state...)
			ops = append(ops, op)
			for range len(open) + 1 {
				ops = append(ops, core.DrawOp{Kind: core.DrawRestore})
			}
			layers = append(layers, placed{depth, ops})
		case op.Kind == core.DrawSave:
			open = append(open, len(state))
			state = append(state, op)
		case op.Kind == core.DrawRestore:
			if len(open) == 0 {
				continue
			}
			from := open[len(open)-1]
			open = open[:len(open)-1]
			if slices.ContainsFunc(state[from:], func(op core.DrawOp) bool { return op.Kind == core.DrawBeginPath || op.Kind.BuildsPath() }) {
				// Its path outlives the state.
				state = append(state, op)
			} else {
				state = state[:from]
			}
		default:
			state = append(state, op)
		}
	}
	farther := func(a, b placed) int {
		switch {
		case a.depth > b.depth:
			return -1
		case a.depth < b.depth:
			return 1
		}
		return 0
	}
	if slices.IsSortedFunc(layers, farther) {
		return nil
	}
	slices.SortStableFunc(layers, farther)
	d.Ops = d.Ops[:0]
	for _, l := range layers {
		d.Ops = append(d.Ops, l.ops...)
	}
	return nil
}

// seen returns how l is seen on a canvas that m maps to points of the
// composition: under a transform when it faces the camera or has no place,
// and else through the projection from its points to the composition's, with
// the transform that is closest to it at the layer's place. A layer wholly
// closer than the camera sees is not seen.
func (l *layerEffect) seen(m matrix, size core.Size, scale float64) (at matrix, tilted *projection, ok bool) {
	if l.place == nil {
		return m, nil, true
	}
	p := *l.place
	w := max(p[8], nearest)
	// The transform at 0, 0: how far a step there moves, less how far the
	// change of depth does.
	near := matrix{
		(p[0] - p[2]/w*p[6]) / w, (p[3] - p[5]/w*p[6]) / w,
		(p[1] - p[2]/w*p[7]) / w, (p[4] - p[5]/w*p[7]) / w,
		p[2] / w, p[5] / w,
	}
	width, height := float64(size.Width), float64(size.Height)
	reach := math.Hypot(width, height)
	// How far the perspective moves a point across the frame, in pixels.
	bend := math.Hypot(p[6], p[7]) / w * reach / max(math.Sqrt(math.Abs(near[0]*near[3]-near[1]*near[2])), 1e-9) * reach * scale
	if bend > 0.02 {
		p = projectionOf(m).mul(p)
		return m.mul(near), &p, true
	}
	if p[8] < nearest {
		return m, nil, false
	}
	if near.size() < smallest {
		p = projectionOf(m).mul(p)
		return m.mul(near), &p, true
	}
	// Rounding must not tell a layer at its own size from one without a place.
	off := 0.0
	for _, c := range [3][2]float64{{0, 0}, {width, 0}, {0, height}} {
		x, y := near.apply(c[0], c[1])
		off = max(off, math.Abs(x-c[0]), math.Abs(y-c[1]))
	}
	if off*scale < 1e-3 {
		return m, nil, true
	}
	return m.mul(near), nil, true
}
