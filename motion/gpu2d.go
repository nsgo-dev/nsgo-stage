package motion

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// sdf2dWGSL renders batched anti-aliased rectangles, rounded rectangles and
// ellipses (filled or stroked, solid or 2-stop linear gradient) in a single
// draw call with zero bind groups.
const sdf2dWGSL = `
struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) local: vec2<f32>,
	@location(1) shape: vec4<f32>,  // halfW, halfH, radius, strokeHalfW
	@location(2) color0: vec4<f32>, // straight RGBA (alpha already scaled by global alpha)
	@location(3) color1: vec4<f32>, // straight RGBA
	@location(4) extra: vec2<f32>,  // gradT, isEllipse
}

@vertex
fn vs_main(
	@location(0) pos: vec2<f32>,
	@location(1) local: vec2<f32>,
	@location(2) shape: vec4<f32>,
	@location(3) color0: vec4<f32>,
	@location(4) color1: vec4<f32>,
	@location(5) extra: vec2<f32>,
) -> VertexOut {
	var out: VertexOut;
	out.pos = vec4<f32>(pos, 0.0, 1.0);
	out.local = local;
	out.shape = shape;
	out.color0 = color0;
	out.color1 = color1;
	out.extra = extra;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	var sd: f32;
	if (in.extra.y > 0.5) {
		let ab = max(in.shape.xy, vec2<f32>(1e-4, 1e-4));
		let p = in.local / ab;
		let l = length(p);
		if (l < 1e-5) {
			sd = -min(ab.x, ab.y);
		} else {
			let g = p / ab;
			sd = (l - 1.0) * l / max(length(g), 1e-5);
		}
	} else {
		let r = min(in.shape.z, min(in.shape.x, in.shape.y));
		let q = abs(in.local) - vec2<f32>(in.shape.x - r, in.shape.y - r);
		sd = length(max(q, vec2<f32>(0.0, 0.0))) + min(max(q.x, q.y), 0.0) - r;
	}
	if (in.shape.w > 0.0) {
		sd = abs(sd) - in.shape.w;
	}
	let cov = clamp(0.5 - sd, 0.0, 1.0);
	if (cov <= 0.0) {
		return vec4<f32>(0.0, 0.0, 0.0, 0.0);
	}
	let c = mix(in.color0, in.color1, clamp(in.extra.x, 0.0, 1.0));
	let a = c.a * cov;
	return vec4<f32>(c.rgb * a, a);
}
`

// poly2dWGSL renders batched triangulated polygons with per-vertex linear
// gradient parameter and boundary anti-aliasing coverage.
const poly2dWGSL = `
struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) color0: vec4<f32>,
	@location(1) color1: vec4<f32>,
	@location(2) gradCov: vec2<f32>, // gradT, cov
}

@vertex
fn vs_main(
	@location(0) pos: vec2<f32>,
	@location(1) color0: vec4<f32>,
	@location(2) color1: vec4<f32>,
	@location(3) gradCov: vec2<f32>,
) -> VertexOut {
	var out: VertexOut;
	out.pos = vec4<f32>(pos, 0.0, 1.0);
	out.color0 = color0;
	out.color1 = color1;
	out.gradCov = gradCov;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let cov = clamp(in.gradCov.y, 0.0, 1.0);
	let c = mix(in.color0, in.color1, clamp(in.gradCov.x, 0.0, 1.0));
	let a = c.a * cov;
	return vec4<f32>(c.rgb * a, a);
}
`

const (
	sdf2dFloatsPerVert  = 18 // 2 + 2 + 4 + 4 + 4 + 2
	poly2dFloatsPerVert = 12 // 2 + 4 + 4 + 2
)

type pathKind uint8

const (
	pathEmpty pathKind = iota
	pathRect
	pathRoundRect
	pathEllipse
	pathPoly
	pathComplex
)

type trackedPath struct {
	kind       pathKind
	x, y, w, h float64
	r, rx, ry  float64
	pts        [][2]float64
}

func (p *trackedPath) reset() {
	p.kind = pathEmpty
	p.pts = p.pts[:0]
}

// initGPU2D lazily creates the SDF and polygon 2D pipelines.
func (c *compositor) initGPU2D() error {
	if c.gpu2dReady {
		return nil
	}
	dev := c.dev
	sdfMod, err := compileWGSLCached(sdf2dWGSL)
	if err != nil {
		return err
	}
	if c.sdf2dPipe, err = dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: sdfMod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: sdfMod, EntryPoint: "fs_main"},
		VertexBuffers: []gpu.VertexBufferLayout{{
			Stride: sdf2dFloatsPerVert * 4,
			Attributes: []gpu.VertexAttribute{
				{Location: 0, Format: gpu.VertexFloat32x2, Offset: 0},
				{Location: 1, Format: gpu.VertexFloat32x2, Offset: 2 * 4},
				{Location: 2, Format: gpu.VertexFloat32x4, Offset: 4 * 4},
				{Location: 3, Format: gpu.VertexFloat32x4, Offset: 8 * 4},
				{Location: 4, Format: gpu.VertexFloat32x4, Offset: 12 * 4},
				{Location: 5, Format: gpu.VertexFloat32x2, Offset: 16 * 4},
			},
		}},
		Targets: []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm, Blend: gpu.BlendPremultipliedAlpha()}},
	}); err != nil {
		return err
	}
	polyMod, err := compileWGSLCached(poly2dWGSL)
	if err != nil {
		return err
	}
	if c.poly2dPipe, err = dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: polyMod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: polyMod, EntryPoint: "fs_main"},
		VertexBuffers: []gpu.VertexBufferLayout{{
			Stride: poly2dFloatsPerVert * 4,
			Attributes: []gpu.VertexAttribute{
				{Location: 0, Format: gpu.VertexFloat32x2, Offset: 0},
				{Location: 1, Format: gpu.VertexFloat32x4, Offset: 2 * 4},
				{Location: 2, Format: gpu.VertexFloat32x4, Offset: 6 * 4},
				{Location: 3, Format: gpu.VertexFloat32x2, Offset: 10 * 4},
			},
		}},
		Targets: []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm, Blend: gpu.BlendPremultipliedAlpha()}},
	}); err != nil {
		return err
	}
	c.gpu2dReady = true
	return nil
}

// gpu2dPaint resolves solid or 2-stop linear gradient paint for GPU 2D drawing.
type gpu2dPaint struct {
	c0, c1   [4]float32
	isLinear bool
	gx0, gy0 float64
	gdx, gdy float64
	invLenSq float64
}

func resolveGPU2DPaint(col core.Color, grad *core.CanvasGradient, alpha float32) (gpu2dPaint, bool) {
	a := min(max(alpha, 0), 1)
	if grad == nil {
		c := colorComponents(col)
		c[3] *= a
		return gpu2dPaint{c0: c, c1: c}, true
	}
	if grad.Radial || grad.Conic || grad.Spread != 0 || grad.Transform != ([6]float32{}) || len(grad.Stops) != 2 {
		return gpu2dPaint{}, false
	}
	if grad.Stops[0].Offset != 0 || grad.Stops[1].Offset != 1 {
		return gpu2dPaint{}, false
	}
	dx := float64(grad.X2 - grad.X1)
	dy := float64(grad.Y2 - grad.Y1)
	l2 := dx*dx + dy*dy
	if l2 < 1e-12 {
		return gpu2dPaint{}, false
	}
	c0 := colorComponents(grad.Stops[0].Color)
	c1 := colorComponents(grad.Stops[1].Color)
	c0[3] *= a
	c1[3] *= a
	return gpu2dPaint{
		c0: c0, c1: c1, isLinear: true,
		gx0: float64(grad.X1), gy0: float64(grad.Y1),
		gdx: dx, gdy: dy, invLenSq: 1.0 / l2,
	}, true
}

func (p gpu2dPaint) tAt(x, y float64) float32 {
	if !p.isLinear {
		return 0
	}
	return float32(((x-p.gx0)*p.gdx + (y-p.gy0)*p.gdy) * p.invLenSq)
}

// isotropicScale returns the uniform scale factor of m if m is a similarity
// transform (translation, rotation, uniform scale, or reflection), and ok=false
// for non-uniform scale or skew.
func isotropicScale(m matrix) (float64, bool) {
	l1 := m[0]*m[0] + m[1]*m[1]
	l2 := m[2]*m[2] + m[3]*m[3]
	if l1 < 1e-12 || l2 < 1e-12 {
		return 0, false
	}
	if math.Abs(l1-l2) > 1e-4*max(l1, l2) {
		return 0, false
	}
	dot := m[0]*m[2] + m[1]*m[3]
	if math.Abs(dot) > 1e-4*l1 {
		return 0, false
	}
	return math.Sqrt(l1), true
}

// emitSDF2D appends 6 vertices (2 triangles) for a Rect, RoundRect or Ellipse
// into verts, returning the updated slice and the screen-pixel bounding box.
func (c Composition) emitSDF2D(verts []float32, tp *trackedPath, st drawState, scale float64, stroke bool) ([]float32, box, bool) {
	iso, ok := isotropicScale(st.m)
	if !ok {
		return verts, nothing, false
	}
	pxPerPt := iso * scale
	var paint gpu2dPaint
	if stroke {
		if st.hasDash || st.lineWidth <= 0 {
			return verts, nothing, false
		}
		paint, ok = resolveGPU2DPaint(st.strokeColor, st.strokeGrad, st.alpha)
	} else {
		paint, ok = resolveGPU2DPaint(st.fillColor, st.fillGrad, st.alpha)
	}
	if !ok {
		return verts, nothing, false
	}

	var cx, cy, hwPt, hhPt, rPx, isEllipse float64
	switch tp.kind {
	case pathRect:
		if tp.w <= 0 || tp.h <= 0 {
			return verts, nothing, true
		}
		cx, cy = tp.x+tp.w/2, tp.y+tp.h/2
		hwPt, hhPt = tp.w/2, tp.h/2
	case pathRoundRect:
		if tp.w <= 0 || tp.h <= 0 {
			return verts, nothing, true
		}
		cx, cy = tp.x+tp.w/2, tp.y+tp.h/2
		hwPt, hhPt = tp.w/2, tp.h/2
		rPx = max(tp.r, 0) * pxPerPt
	case pathEllipse:
		if tp.rx <= 0 || tp.ry <= 0 {
			return verts, nothing, true
		}
		cx, cy = tp.x, tp.y
		hwPt, hhPt = tp.rx, tp.ry
		isEllipse = 1
	default:
		return verts, nothing, false
	}

	var strokeHalfPx float64
	if stroke {
		strokeHalfPx = st.lineWidth * 0.5 * pxPerPt
	}
	padPx := 1.5 + strokeHalfPx
	padPt := padPx / pxPerPt

	hwPx := hwPt * pxPerPt
	hhPx := hhPt * pxPerPt
	wF, hF := float64(c.Width), float64(c.Height)

	// Four corners in local points around (cx, cy).
	corners := [4][2]float64{
		{-hwPt - padPt, -hhPt - padPt},
		{hwPt + padPt, -hhPt - padPt},
		{hwPt + padPt, hhPt + padPt},
		{-hwPt - padPt, hhPt + padPt},
	}
	var ndc [4][2]float32
	var loc [4][2]float32
	var gradT [4]float32
	b := nothing
	for i, pt := range corners {
		lx, ly := cx+pt[0], cy+pt[1]
		sx, sy := st.m.apply(lx, ly)
		px, py := sx*scale, sy*scale
		b = b.add(px, py)
		ndc[i] = [2]float32{float32(px/wF*2 - 1), float32(1 - py/hF*2)}
		loc[i] = [2]float32{float32(pt[0] * pxPerPt), float32(pt[1] * pxPerPt)}
		gradT[i] = paint.tAt(lx, ly)
	}
	frame := box{0, 0, wF, hF}
	if !b.overlaps(frame) {
		return verts, nothing, true
	}
	b = box{max(b.x0, 0), max(b.y0, 0), min(b.x1, wF), min(b.y1, hF)}

	shape := [4]float32{float32(hwPx), float32(hhPx), float32(rPx), float32(strokeHalfPx)}
	el := float32(isEllipse)
	for _, idx := range [6]int{0, 1, 2, 0, 2, 3} {
		verts = append(verts,
			ndc[idx][0], ndc[idx][1],
			loc[idx][0], loc[idx][1],
			shape[0], shape[1], shape[2], shape[3],
			paint.c0[0], paint.c0[1], paint.c0[2], paint.c0[3],
			paint.c1[0], paint.c1[1], paint.c1[2], paint.c1[3],
			gradT[idx], el,
		)
	}
	return verts, b, true
}

// emitPoly2D triangulates a simple closed polygon and appends its interior
// triangles plus a 1px anti-aliasing boundary fringe into verts.
func (c Composition) emitPoly2D(verts []float32, tp *trackedPath, st drawState, scale float64) ([]float32, box, bool) {
	if tp.kind != pathPoly || len(tp.pts) < 3 || len(tp.pts) > 512 {
		return verts, nothing, false
	}
	paint, ok := resolveGPU2DPaint(st.fillColor, st.fillGrad, st.alpha)
	if !ok {
		return verts, nothing, false
	}

	// Transform vertices to screen pixels, deduplicating consecutive coincident points.
	n0 := len(tp.pts)
	pxPts := make([][2]float64, 0, n0)
	tVals := make([]float32, 0, n0)
	b := nothing
	for _, pt := range tp.pts {
		sx, sy := st.m.apply(pt[0], pt[1])
		px, py := sx*scale, sy*scale
		if len(pxPts) > 0 {
			dx, dy := px-pxPts[len(pxPts)-1][0], py-pxPts[len(pxPts)-1][1]
			if dx*dx+dy*dy < 1e-6 {
				continue
			}
		}
		pxPts = append(pxPts, [2]float64{px, py})
		tVals = append(tVals, paint.tAt(pt[0], pt[1]))
		b = b.add(px, py)
	}
	if len(pxPts) > 1 {
		dx := pxPts[0][0] - pxPts[len(pxPts)-1][0]
		dy := pxPts[0][1] - pxPts[len(pxPts)-1][1]
		if dx*dx+dy*dy < 1e-6 {
			pxPts = pxPts[:len(pxPts)-1]
			tVals = tVals[:len(tVals)-1]
		}
	}
	n := len(pxPts)
	if n < 3 {
		return verts, nothing, true
	}

	wF, hF := float64(c.Width), float64(c.Height)
	b = b.grow(1.5)
	if !b.overlaps(box{0, 0, wF, hF}) {
		return verts, nothing, true
	}
	b = box{max(b.x0, 0), max(b.y0, 0), min(b.x1, wF), min(b.y1, hF)}

	// Signed area (in screen coords where +Y is down): >0 is clockwise on screen.
	var area2 float64
	for i := range n {
		j := (i + 1) % n
		area2 += pxPts[i][0]*pxPts[j][1] - pxPts[j][0]*pxPts[i][1]
	}
	if math.Abs(area2) < 1e-4 {
		return verts, nothing, true
	}
	// Normalize winding to area2 > 0 (CW in Y-down screen space).
	if area2 < 0 {
		for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
			pxPts[i], pxPts[j] = pxPts[j], pxPts[i]
			tVals[i], tVals[j] = tVals[j], tVals[i]
		}
	}

	tris, ok := triangulateEarClip(pxPts)
	if !ok {
		return verts, nothing, false
	}

	invW, invH := 2.0/wF, 2.0/hF
	addV := func(px, py float64, t, cov float32) {
		verts = append(verts,
			float32(px*invW-1), float32(1-py*invH),
			paint.c0[0], paint.c0[1], paint.c0[2], paint.c0[3],
			paint.c1[0], paint.c1[1], paint.c1[2], paint.c1[3],
			t, cov,
		)
	}

	for i := 0; i < len(tris); i += 3 {
		a, bIdx, cIdx := tris[i], tris[i+1], tris[i+2]
		addV(pxPts[a][0], pxPts[a][1], tVals[a], 1)
		addV(pxPts[bIdx][0], pxPts[bIdx][1], tVals[bIdx], 1)
		addV(pxPts[cIdx][0], pxPts[cIdx][1], tVals[cIdx], 1)
	}

	// Outward 0.65px AA feather along each boundary edge.
	const feather = 0.65
	for i := range n {
		j := (i + 1) % n
		p0, p1 := pxPts[i], pxPts[j]
		ex, ey := p1[0]-p0[0], p1[1]-p0[1]
		el := math.Hypot(ex, ey)
		if el < 1e-4 {
			continue
		}
		// For CW winding in Y-down space, outward normal is (ey, -ex) / el.
		nx, ny := ey/el*feather, -ex/el*feather
		t0, t1 := tVals[i], tVals[j]
		addV(p0[0], p0[1], t0, 1)
		addV(p1[0], p1[1], t1, 1)
		addV(p1[0]+nx, p1[1]+ny, t1, 0)
		addV(p0[0], p0[1], t0, 1)
		addV(p1[0]+nx, p1[1]+ny, t1, 0)
		addV(p0[0]+nx, p0[1]+ny, t0, 0)
	}
	return verts, b, true
}

// triangulateEarClip triangulates a simple polygon with positive signed area
// (CW in Y-down screen coordinates). Returns triangle indices or ok=false if
// the polygon is degenerate or self-intersecting.
func triangulateEarClip(pts [][2]float64) ([]int, bool) {
	n := len(pts)
	idx := make([]int, n)
	for i := range n {
		idx[i] = i
	}
	tris := make([]int, 0, 3*(n-2))
	rem := n
	guard := n * n
	i := 0
	for rem > 3 && guard > 0 {
		guard--
		prev := idx[(i+rem-1)%rem]
		cur := idx[i%rem]
		next := idx[(i+1)%rem]
		a, b, c := pts[prev], pts[cur], pts[next]
		// Convex ear check for positive-area (CW in Y-down) polygon:
		// cross(b-a, c-b) > 0.
		cross := (b[0]-a[0])*(c[1]-b[1]) - (b[1]-a[1])*(c[0]-b[0])
		if cross <= 1e-9 {
			i = (i + 1) % rem
			continue
		}
		// Ensure no other remaining vertex lies inside triangle (a, b, c).
		minX := min(a[0], min(b[0], c[0]))
		maxX := max(a[0], max(b[0], c[0]))
		minY := min(a[1], min(b[1], c[1]))
		maxY := max(a[1], max(b[1], c[1]))
		inside := false
		for k := range rem {
			vi := idx[k]
			if vi == prev || vi == cur || vi == next {
				continue
			}
			p := pts[vi]
			if p[0] < minX || p[0] > maxX || p[1] < minY || p[1] > maxY {
				continue
			}
			if pointInTriCW(p, a, b, c) {
				inside = true
				break
			}
		}
		if inside {
			i = (i + 1) % rem
			continue
		}
		tris = append(tris, prev, cur, next)
		copy(idx[i%rem:], idx[i%rem+1:rem])
		rem--
		if i >= rem {
			i = 0
		}
	}
	if rem != 3 {
		return nil, false
	}
	tris = append(tris, idx[0], idx[1], idx[2])
	return tris, true
}

func pointInTriCW(p, a, b, c [2]float64) bool {
	c1 := (b[0]-a[0])*(p[1]-a[1]) - (b[1]-a[1])*(p[0]-a[0])
	if c1 < -1e-9 {
		return false
	}
	c2 := (c[0]-b[0])*(p[1]-b[1]) - (c[1]-b[1])*(p[0]-b[0])
	if c2 < -1e-9 {
		return false
	}
	c3 := (a[0]-c[0])*(p[1]-c[1]) - (a[1]-c[1])*(p[0]-c[0])
	return c3 >= -1e-9
}
