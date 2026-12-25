package motion

import (
	"image"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// tiltedLayer is a layer to turn into perspective: steps drawn flat on a
// surface of size pixels, which to maps to the target's and from maps back.
type tiltedLayer struct {
	steps    []step
	size     image.Point
	to, from projection
}

// tiltedFineness is how many pixels of its surface at least a tilted layer has
// for each it is seen on, along each side and where it is nearest. Sampling
// between the surface's pixels softens what is on it, the less the finer they
// are.
const tiltedFineness = 1.7

// maxTilted is how many frames' pixels the surface of a tilted layer may have,
// and maxPlaced the largest side of any layer a camera sees: what the software
// renderer has too, so that all renderers draw the same.
const maxTilted, maxPlaced = 4, 4096

// inverse returns the projection that undoes p, false when p flattens. It
// divides by one over what p does, so by more than 0 in front of the viewer.
func (p projection) inverse() (projection, bool) {
	m := mat3{{p[0], p[1], p[2]}, {p[3], p[4], p[5]}, {p[6], p[7], p[8]}}
	det := 0.0
	for c := range 3 {
		det += m[0][c] * (m[1][(c+1)%3]*m[2][(c+2)%3] - m[1][(c+2)%3]*m[2][(c+1)%3])
	}
	if !(math.Abs(det) > 1e-12) {
		return projection{}, false
	}
	m = m.inverse()
	return projection{m[0][0], m[0][1], m[0][2], m[1][0], m[1][1], m[1][2], m[2][0], m[2][1], m[2][2]}, true
}

// stretch returns how much p enlarges what lies at (x, y), at most and at
// least, by direction.
func (p projection) stretch(x, y float64) (most, least float64) {
	w := p[6]*x + p[7]*y + p[8]
	u, v := (p[0]*x+p[1]*y+p[2])/w, (p[3]*x+p[4]*y+p[5])/w
	a, b, c, d := (p[0]-u*p[6])/w, (p[3]-v*p[6])/w, (p[1]-u*p[7])/w, (p[4]-v*p[7])/w
	mid, off := math.Hypot(a+d, b-c)/2, math.Hypot(a-d, b+c)/2
	return mid + off, math.Abs(mid - off)
}

// cut returns the corners of the part of b that p maps into area, in front of
// where layers are cut off.
func (p projection) cut(b, area box) [][2]float64 {
	const far = 1e6
	b = b.intersect(box{-far, -far, far, far})
	if b.empty() || area.empty() {
		return nil
	}
	pts := [][2]float64{{b.x0, b.y0}, {b.x1, b.y0}, {b.x1, b.y1}, {b.x0, b.y1}}
	// Each is a line, positive on the side to keep.
	edge := func(row int, at, sign float64) [3]float64 {
		return [3]float64{sign * (p[3*row] - at*p[6]), sign * (p[3*row+1] - at*p[7]), sign * (p[3*row+2] - at*p[8])}
	}
	for _, l := range [5][3]float64{
		{p[6], p[7], p[8] - nearest},
		edge(0, area.x0, 1), edge(0, area.x1, -1), edge(1, area.y0, 1), edge(1, area.y1, -1),
	} {
		pts = clipLine(pts, l)
	}
	if len(pts) < 3 {
		return nil
	}
	return pts
}

// clipLine returns what of the polygon pts lies where l's x, y and 1 add up to
// 0 or more.
func clipLine(pts [][2]float64, l [3]float64) [][2]float64 {
	var out [][2]float64
	side := func(p [2]float64) float64 { return l[0]*p[0] + l[1]*p[1] + l[2] }
	for i, a := range pts {
		b := pts[(i+1)%len(pts)]
		sa, sb := side(a), side(b)
		if sa >= 0 {
			out = append(out, a)
		}
		if (sa >= 0) != (sb >= 0) {
			t := sa / (sa - sb)
			out = append(out, [2]float64{a[0] + t*(b[0]-a[0]), a[1] + t*(b[1]-a[1])})
		}
	}
	return out
}

// inPoints returns what d may draw on, in its own points, seen as at says.
func (c Composition) inPoints(d *core.Drawing, pics map[uint64]*picture, fx map[uint64]*effectEntry, at placement) box {
	b := c.covers(d, pics, fx, placement{m: identity, canvas: identity, seen: at.seen})
	k := 1 / c.scale()
	return box{b.x0 * k, b.y0 * k, b.x1 * k, b.y1 * k}
}

// coversTilted returns the pixels d may draw on whose points to maps to them,
// as far past the frame as a surface may reach.
func (c Composition) coversTilted(d *core.Drawing, pics map[uint64]*picture, fx map[uint64]*effectEntry, at placement, to projection) box {
	to = projectionOf(matrix{c.scale(), 0, 0, c.scale(), 0, 0}).mul(to)
	out := nothing
	for _, p := range to.cut(c.inPoints(d, pics, fx, at), box{0, 0, float64(c.Width), float64(c.Height)}.grow(maxSurface)) {
		x, y, _ := to.apply(p[0], p[1])
		out = out.add(x, y)
	}
	if out.empty() {
		return nothing
	}
	return out.grow(2)
}

// planTilted plans d, whose points to maps to those of c, as one layer turned
// into perspective, of which the pixels of area show. at is where it would lie
// in c.
func (c Composition) planTilted(d *core.Drawing, to projection, area box, pics map[uint64]*picture, fx map[uint64]*effectEntry, at placement) ([]step, error) {
	scale := c.scale()
	to = projectionOf(matrix{scale, 0, 0, scale, 0, 0}).mul(to)
	back, ok := to.inverse()
	if !ok {
		return nil, nil
	}
	flat, seen := nothing, nothing
	closest := 0.0
	for _, p := range to.cut(c.inPoints(d, pics, fx, at), area.grow(4)) {
		x, y, _ := to.apply(p[0], p[1])
		seen, flat = seen.add(x, y), flat.add(p[0], p[1])
		most, _ := to.stretch(p[0], p[1])
		closest = max(closest, most)
	}
	seen = seen.grow(2).intersect(area)
	if flat.empty() || seen.empty() || !(closest > 0) || math.IsInf(closest, 0) {
		return nil, nil
	}
	// Few densities, in pixels per point, let frames share texts and keep the
	// picture steady while the layer moves; and the pixels of its surface keep
	// their places on the layer. What is seen smaller than it is has the pixels
	// of its own size, as shapes thinner than a pixel do not add up.
	step4 := math.Ceil(4 * math.Log2(max(closest*tiltedFineness, scale)))
	pixels := at.framePixels
	if pixels == 0 {
		pixels = c.Width * c.Height
	}
	var corner, size image.Point
	var density float64
	for ; ; step4-- {
		density = math.Exp2(step4 / 4)
		corner = image.Pt(surfaceCorner(flat.x0*density), surfaceCorner(flat.y0*density))
		size = image.Pt(
			surfaceSide(int(math.Ceil(flat.x1*density))+layerMargin-corner.X),
			surfaceSide(int(math.Ceil(flat.y1*density))+layerMargin-corner.Y),
		)
		if max(size.X, size.Y) <= maxPlaced && size.X*size.Y <= max(maxTilted*pixels, 1<<22) || step4 < -80 {
			break
		}
	}
	on := c
	on.Width, on.Height = size.X, size.Y
	m := matrix{density / scale, 0, 0, density / scale, -float64(corner.X) / scale, -float64(corner.Y) / scale}
	steps, err := on.planDrawing(d, pics, fx, false, placement{m: m, canvas: m, placed: true, flat: true, seen: at.seen * density / scale, frameAt: at.frameAt, framePixels: pixels})
	if err != nil || len(steps) == 0 {
		return nil, err
	}
	texels := projectionOf(matrix{density, 0, 0, density, -float64(corner.X), -float64(corner.Y)})
	points := projectionOf(matrix{1 / density, 0, 0, 1 / density, float64(corner.X) / density, float64(corner.Y) / density})
	s := step{kind: stepTilted, tilted: &tiltedLayer{steps: steps, size: size, to: to.mul(points), from: texels.mul(back)}, box: seen, alpha: 1}
	if slices.ContainsFunc(steps, func(s step) bool { return !s.soft.empty() }) {
		s.soft = s.box
	}
	return []step{s}, nil
}

// texels returns where a texture of w by h pixels lands of which m maps the
// part from uvMin to uvMax, as the unit square.
func texels(m matrix, uvMin, uvMax [2]float32, w, h int) projection {
	du, dv := float64(uvMax[0]-uvMin[0])*float64(w), float64(uvMax[1]-uvMin[1])*float64(h)
	return projectionOf(m.mul(matrix{1 / du, 0, 0, 1 / dv, -float64(uvMin[0]) * float64(w) / du, -float64(uvMin[1]) * float64(h) / dv}))
}

// fineOf returns the inverse of to, which maps the pixels of a texture of w by
// h to the frame's, when more than one of them lands on some pixel, and else
// nil: then sampling between them is enough.
func fineOf(to projection, w, h float64) *projection {
	least := math.Inf(1)
	for _, p := range [4][2]float64{{0, 0}, {w, 0}, {0, h}, {w, h}} {
		_, l := to.stretch(p[0], p[1])
		least = min(least, l)
	}
	if !(least < 0.999) {
		return nil
	}
	if from, ok := to.inverse(); ok {
		return &from
	}
	return nil
}

// shows returns the step that scissors to the pixels of s on a target of size,
// and false when there are none.
func (s step) shows(size image.Point) (step, bool) {
	r := s.box.pixels(image.Rectangle{Max: size})
	if s.hasScissor {
		x, y := int(s.scissor[0]), int(s.scissor[1])
		r = r.Intersect(image.Rect(x, y, x+int(s.scissor[2]), y+int(s.scissor[3])))
	}
	return step{hasScissor: true, scissor: [4]int32{int32(r.Min.X), int32(r.Min.Y), int32(r.Dx()), int32(r.Dy())}}, !r.Empty()
}

// fineWGSL draws a texture through a projection. Each pixel is the mean of what
// it covers of the texture, taken between the texture's pixels at points no
// farther apart than those are. Where it covers very many, they are taken from
// the texture averaged down by 8.
const fineWGSL = `
@group(0) @binding(0) var tex: texture_2d<f32>;
@group(0) @binding(1) var coarse: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;

struct Finely {
	r0: vec4<f32>,   // from the target's pixels to the texture's, by rows,
	r1: vec4<f32>,
	r2: vec4<f32>,   // with the most it may divide by
	part: vec4<f32>, // the part of the texture drawn, in its pixels
	size: vec4<f32>, // one over the texture's size, whether coarse is there
	tint: vec4<f32>,
}
@group(0) @binding(3) var<uniform> u: Finely;

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	let p = vec2<f32>(f32((i << 1u) & 2u), f32(i & 2u));
	return vec4<f32>(p * 2.0 - 1.0, 0.0, 1.0);
}

// pair returns where to sample the two texels from t on for as much of each as
// lies between lo and hi, and how much that is.
fn pair(t: f32, lo: f32, hi: f32) -> vec2<f32> {
	let one = max(min(hi, t + 1.0) - max(lo, t), 0.0);
	let two = max(min(hi, t + 2.0) - max(lo, t + 1.0), 0.0);
	return vec2<f32>(t + 0.5 + two / max(one + two, 1e-6), one + two);
}

@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
	let p = vec3<f32>(pos.xy, 1.0);
	let z = dot(u.r2.xyz, p);
	if (z <= 0.0 || z > u.r2.w) {
		return vec4<f32>(0.0);
	}
	let at = vec2<f32>(dot(u.r0.xyz, p), dot(u.r1.xyz, p)) / z;
	// How far a pixel to the right and one down lie apart on the texture.
	let a = (vec2<f32>(u.r0.x, u.r1.x) - at * u.r2.x) / z;
	let b = (vec2<f32>(u.r0.y, u.r1.y) - at * u.r2.y) / z;
	let la = length(a);
	let lb = length(b);
	let far = abs(at - clamp(at, u.part.xy, u.part.zw));
	if (max(far.x, far.y) > la + lb + 1.0) {
		return vec4<f32>(0.0);
	}
	var share = 0.0;
	if (u.size.z > 0.5) {
		share = max(clamp((min(la, lb) - 6.0) * 0.5, 0.0, 1.0), clamp((max(la, lb) - 32.0) / 16.0, 0.0, 1.0));
	}
	var out = vec4<f32>(0.0);
	if (all(u.r2.xy == vec2<f32>(0.0)) && abs(a.y) + abs(b.x) < 1e-3 && max(la, lb) < 24.0 && share < 1.0) {
		// Straight, each texel counts by how much of it the pixel covers.
		let wide = max(vec2<f32>(la, lb), vec2<f32>(1.0));
		let lo = max(at - 0.5 * wide, u.part.xy);
		let hi = min(at + 0.5 * wide, u.part.zw);
		if (lo.x < hi.x && lo.y < hi.y) {
			let first = floor(lo);
			let n = vec2<i32>(ceil((hi - first) * 0.5));
			var sum = vec4<f32>(0.0);
			for (var i: i32 = 0; i < n.x; i = i + 1) {
				let x = pair(first.x + f32(2 * i), lo.x, hi.x);
				for (var j: i32 = 0; j < n.y; j = j + 1) {
					let y = pair(first.y + f32(2 * j), lo.y, hi.y);
					sum = sum + textureSampleLevel(tex, samp, vec2<f32>(x.x, y.x) * u.size.xy, 0.0) * (x.y * y.y);
				}
			}
			out = sum * ((1.0 - share) / (wide.x * wide.y));
		}
	} else if (share < 1.0) {
		// More samples than texels, or those between two would come and go.
		let na = i32(clamp(ceil(la * 1.5), 1.0, 24.0));
		let nb = i32(clamp(ceil(lb * 1.5), 1.0, 24.0));
		var sum = vec4<f32>(0.0);
		for (var i: i32 = 0; i < na; i = i + 1) {
			for (var j: i32 = 0; j < nb; j = j + 1) {
				let q = at + a * ((f32(i) + 0.5) / f32(na) - 0.5) + b * ((f32(j) + 0.5) / f32(nb) - 0.5);
				if (q.x >= u.part.x && q.y >= u.part.y && q.x <= u.part.z && q.y <= u.part.w) {
					sum = sum + textureSampleLevel(tex, samp, q * u.size.xy, 0.0);
				}
			}
		}
		out = sum * ((1.0 - share) / f32(na * nb));
	}
	if (share > 0.0) {
		let na = i32(clamp(ceil(la / 8.0), 1.0, 16.0));
		let nb = i32(clamp(ceil(lb / 8.0), 1.0, 16.0));
		var sum = vec4<f32>(0.0);
		for (var i: i32 = 0; i < na; i = i + 1) {
			for (var j: i32 = 0; j < nb; j = j + 1) {
				let q = at + a * ((f32(i) + 0.5) / f32(na) - 0.5) + b * ((f32(j) + 0.5) / f32(nb) - 0.5);
				if (q.x >= u.part.x && q.y >= u.part.y && q.x <= u.part.z && q.y <= u.part.w) {
					sum = sum + textureSampleLevel(coarse, samp, q * u.size.xy, 0.0);
				}
			}
		}
		out = out + sum * (share / f32(na * nb));
	}
	return out * u.tint;
}
`

// finely is a texture to draw through a projection, each pixel averaging what
// it covers of it.
type finely struct {
	tex  *gpu.Texture
	size image.Point
	// from maps the target's pixels to the texture's, dividing by near at
	// most, or by anything when 0.
	from         projection
	near         float64
	uvMin, uvMax [2]float32
	tint         [4]float32
	blend        core.CompositeOp
}

// coarse reports whether some pixel may cover so much of f that it is read from
// a smaller copy.
func (f finely) coarse() bool {
	to, ok := f.from.inverse()
	if !ok || min(f.size.X, f.size.Y) < 32 {
		return false
	}
	w, h := float64(f.size.X), float64(f.size.Y)
	least := math.Inf(1)
	for _, p := range [4][2]float64{{0, 0}, {w, 0}, {0, h}, {w, h}} {
		if to[6]*p[0]+to[7]*p[1]+to[8] > 0 {
			_, l := to.stretch(p[0], p[1])
			least = min(least, l)
		}
	}
	return least < 1.0/6
}

// finePipe returns the pipeline of fineWGSL that blends by op.
func (c *compositor) finePipe(op core.CompositeOp) (*gpu.Pipeline, error) {
	if p := c.finePipes[op]; p != nil {
		return p, nil
	}
	if err := c.initTransitions(); err != nil {
		return nil, err
	}
	mod, err := compileWGSLCached(fineWGSL)
	if err != nil {
		return nil, err
	}
	p, err := c.dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:  []*gpu.BindGroupLayout{c.transLay},
		Targets:  []gpu.ColorTargetState{{Format: workFormat, Blend: gpuBlendState(op)}},
	})
	if err != nil {
		return nil, err
	}
	if c.finePipes == nil {
		c.finePipes = map[core.CompositeOp]*gpu.Pipeline{}
	}
	c.finePipes[op] = p
	return p, nil
}

// drawFinely prepares to draw f. draw draws it in a pass, scissored to where it
// is to show, and done is called after that. When f is coarse no pass may be
// open.
func (c *compositor) drawFinely(enc *gpu.Encoder, f finely, st *compositeState) (draw func(p *gpu.RenderPass), done func(), err error) {
	pipe, err := c.finePipe(f.blend)
	if err != nil {
		return nil, nil, err
	}
	coarse, has := f.tex, float32(0)
	var small *surface
	if f.coarse() {
		// Four taps between pixels average 4x4 of them, then two on their
		// corners 2x2.
		half, err := c.acquire(image.Pt(max(f.size.X/4, 1), max(f.size.Y/4, 1)))
		if err != nil {
			return nil, nil, err
		}
		if err := c.cover(enc, half, f.tex, c.downPipe, st, 1/float32(f.size.X), 1/float32(f.size.Y), 0, 0); err != nil {
			return nil, nil, err
		}
		if small, err = c.acquire(image.Pt(max(f.size.X/8, 1), max(f.size.Y/8, 1))); err != nil {
			return nil, nil, err
		}
		if err := c.cover(enc, small, half.rt.Color, c.downPipe, st, 0.5/float32(half.size.X), 0.5/float32(half.size.Y), 0, 0); err != nil {
			return nil, nil, err
		}
		c.release(half)
		coarse, has = small.rt.Color, 1
	}
	w, h := float32(f.size.X), float32(f.size.Y)
	near := f.near
	if near == 0 {
		near = math.MaxFloat32
	}
	r := f.from
	buf, err := c.uniformBuf(&c.fineBufs, st.fineIdx, []float32{
		float32(r[0]), float32(r[1]), float32(r[2]), 0,
		float32(r[3]), float32(r[4]), float32(r[5]), 0,
		float32(r[6]), float32(r[7]), float32(r[8]), float32(near),
		f.uvMin[0] * w, f.uvMin[1] * h, f.uvMax[0] * w, f.uvMax[1] * h,
		1 / w, 1 / h, has, 0,
		f.tint[0], f.tint[1], f.tint[2], f.tint[3],
	})
	if err != nil {
		return nil, nil, err
	}
	st.fineIdx++
	bind, err := c.cachedBG2(c.transLay, f.tex, coarse, buf)
	if err != nil {
		return nil, nil, err
	}
	return func(p *gpu.RenderPass) {
		p.SetPipeline(pipe)
		p.SetBindGroup(0, bind)
		p.Draw(3, 0)
	}, func() { c.release(small) }, nil
}

// tiltedBackdrop appends the triangles that cover a target of size with a
// texture of by pixels, which to maps the target's to, where it is in front of
// the viewer.
func tiltedBackdrop(verts []float32, size, by image.Point, to projection) []float32 {
	w, h := float64(size.X), float64(size.Y)
	pts := clipLine([][2]float64{{0, 0}, {w, 0}, {w, h}, {0, h}}, [3]float64{to[6], to[7], to[8] - nearest})
	vertex := func(p [2]float64) {
		x, y, _ := to.apply(p[0], p[1])
		// Interpolated in perspective, the texture's place comes out right.
		k := 1 / (to[6]*p[0] + to[7]*p[1] + to[8])
		verts = append(verts,
			float32((p[0]/w*2-1)*k), float32((1-p[1]/h*2)*k), 0, float32(k),
			float32(x/float64(by.X)), float32(y/float64(by.Y)),
			1, 1, 1, 1,
		)
	}
	for i := 2; i < len(pts); i++ {
		vertex(pts[0])
		vertex(pts[i-1])
		vertex(pts[i])
	}
	return verts
}
