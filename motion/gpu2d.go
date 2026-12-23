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

// poly2dWGSL renders batched triangulated polygons and stroked paths with
// per-vertex linear gradient parameter and boundary anti-aliasing coverage.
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

// grad2dEvalWGSL is shared by sdf2dGradWGSL and poly2dGradWGSL to evaluate
// multi-stop (up to 8 stops) linear, two-circle radial and conic gradients with
// pad/reflect/repeat spread modes and optional gradient transform.
const grad2dEvalWGSL = `
struct GradParams {
	header: vec4<f32>,  // kind (0=lin,1=rad,2=conic), spread (0=pad,1=reflect,2=repeat), count, alpha
	geom0: vec4<f32>,   // lin:(x1,y1,x2,y2) rad:(x1,y1,r1,0) conic:(x1,y1,angle,0)
	geom1: vec4<f32>,   // lin:(dx/l2,dy/l2,0,0) rad:(x2,y2,r2,0)
	invMat0: vec4<f32>, // (a, c, e, 0)
	invMat1: vec4<f32>, // (b, d, f, 0)
	offs0: vec4<f32>,
	offs1: vec4<f32>,
	c0: vec4<f32>,
	c1: vec4<f32>,
	c2: vec4<f32>,
	c3: vec4<f32>,
	c4: vec4<f32>,
	c5: vec4<f32>,
	c6: vec4<f32>,
	c7: vec4<f32>,
}
@group(0) @binding(0) var<uniform> u: GradParams;

fn gradStopOff(i: i32) -> f32 {
	if (i == 0) { return u.offs0.x; }
	if (i == 1) { return u.offs0.y; }
	if (i == 2) { return u.offs0.z; }
	if (i == 3) { return u.offs0.w; }
	if (i == 4) { return u.offs1.x; }
	if (i == 5) { return u.offs1.y; }
	if (i == 6) { return u.offs1.z; }
	return u.offs1.w;
}

fn gradStopCol(i: i32) -> vec4<f32> {
	if (i == 0) { return u.c0; }
	if (i == 1) { return u.c1; }
	if (i == 2) { return u.c2; }
	if (i == 3) { return u.c3; }
	if (i == 4) { return u.c4; }
	if (i == 5) { return u.c5; }
	if (i == 6) { return u.c6; }
	return u.c7;
}

fn evalGrad(userPos: vec2<f32>) -> vec4<f32> {
	let g = vec2<f32>(
		u.invMat0.x * userPos.x + u.invMat0.y * userPos.y + u.invMat0.z,
		u.invMat1.x * userPos.x + u.invMat1.y * userPos.y + u.invMat1.z,
	);
	let kind = i32(u.header.x + 0.5);
	var t: f32 = 0.0;
	if (kind == 0) {
		let d = g - u.geom0.xy;
		t = dot(d, u.geom1.xy);
	} else if (kind == 1) {
		let c0 = u.geom0.xy;
		let r0 = u.geom0.z;
		let c1 = u.geom1.xy;
		let r1 = u.geom1.z;
		let cd = c1 - c0;
		let dr = r1 - r0;
		let pd = g - c0;
		let A = dot(cd, cd) - dr * dr;
		let B = dot(pd, cd) + r0 * dr;
		let C = dot(pd, pd) - r0 * r0;
		if (abs(A) < 1e-6) {
			if (abs(B) < 1e-6) {
				return vec4<f32>(0.0, 0.0, 0.0, 0.0);
			}
			let tLin = C / (2.0 * B);
			if (r0 + tLin * dr < 0.0) {
				return vec4<f32>(0.0, 0.0, 0.0, 0.0);
			}
			t = tLin;
		} else {
			let disc = B * B - A * C;
			if (disc < 0.0) {
				return vec4<f32>(0.0, 0.0, 0.0, 0.0);
			}
			let s = sqrt(disc);
			let t1 = (B + s) / A;
			let t2 = (B - s) / A;
			let ok1 = (r0 + t1 * dr) >= 0.0;
			let ok2 = (r0 + t2 * dr) >= 0.0;
			if (ok1 && ok2) {
				t = max(t1, t2);
			} else if (ok1) {
				t = t1;
			} else if (ok2) {
				t = t2;
			} else {
				return vec4<f32>(0.0, 0.0, 0.0, 0.0);
			}
		}
	} else {
		let d = g - u.geom0.xy;
		let a = (atan2(d.y, d.x) - u.geom0.z) / 6.28318530718;
		t = a - floor(a);
	}
	let spread = i32(u.header.y + 0.5);
	if (spread == 1) {
		let u2 = t - 2.0 * floor(t * 0.5);
		t = select(2.0 - u2, u2, u2 <= 1.0);
	} else if (spread == 2) {
		t = t - floor(t);
	} else {
		t = clamp(t, 0.0, 1.0);
	}
	let count = i32(u.header.z + 0.5);
	if (t <= gradStopOff(0)) {
		let c = u.c0;
		return vec4<f32>(c.rgb, c.a * u.header.w);
	}
	var prevO = u.offs0.x;
	var prevC = u.c0;
	for (var i: i32 = 1; i < 8; i = i + 1) {
		if (i >= count) {
			break;
		}
		let curO = gradStopOff(i);
		let curC = gradStopCol(i);
		if (t <= curO) {
			let span = max(curO - prevO, 1e-6);
			let f = clamp((t - prevO) / span, 0.0, 1.0);
			let c = mix(prevC, curC, f);
			return vec4<f32>(c.rgb, c.a * u.header.w);
		}
		prevO = curO;
		prevC = curC;
	}
	return vec4<f32>(prevC.rgb, prevC.a * u.header.w);
}
`

const sdf2dGradWGSL = grad2dEvalWGSL + `
struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) local: vec2<f32>,
	@location(1) shape: vec4<f32>,
	@location(2) userPos: vec2<f32>,
	@location(3) extra: vec2<f32>,
}

@vertex
fn vs_main(
	@location(0) pos: vec2<f32>,
	@location(1) local: vec2<f32>,
	@location(2) shape: vec4<f32>,
	@location(3) userPos: vec2<f32>,
	@location(4) extra: vec2<f32>,
) -> VertexOut {
	var out: VertexOut;
	out.pos = vec4<f32>(pos, 0.0, 1.0);
	out.local = local;
	out.shape = shape;
	out.userPos = userPos;
	out.extra = extra;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	var sd: f32;
	if (in.extra.x > 0.5) {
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
	let c = evalGrad(in.userPos);
	let a = c.a * cov;
	return vec4<f32>(c.rgb * a, a);
}
`

const poly2dGradWGSL = grad2dEvalWGSL + `
struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) userPos: vec2<f32>,
	@location(1) extra: vec2<f32>, // cov, 0
}

@vertex
fn vs_main(
	@location(0) pos: vec2<f32>,
	@location(1) userPos: vec2<f32>,
	@location(2) extra: vec2<f32>,
) -> VertexOut {
	var out: VertexOut;
	out.pos = vec4<f32>(pos, 0.0, 1.0);
	out.userPos = userPos;
	out.extra = extra;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	let cov = clamp(in.extra.x, 0.0, 1.0);
	if (cov <= 0.0) {
		return vec4<f32>(0.0, 0.0, 0.0, 0.0);
	}
	let c = evalGrad(in.userPos);
	let a = c.a * cov;
	return vec4<f32>(c.rgb * a, a);
}
`

const (
	sdf2dFloatsPerVert      = 18 // 2 + 2 + 4 + 4 + 4 + 2
	poly2dFloatsPerVert     = 12 // 2 + 4 + 4 + 2
	sdf2dGradFloatsPerVert  = 12 // 2 + 2 + 4 + 2 + 2
	poly2dGradFloatsPerVert = 6  // 2 + 2 + 2
	gradUniformFloats       = 60 // 15 vec4s
	maxGPUGradStops         = 8
	maxGPUPolyVerts         = 4096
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

type pathSub struct {
	pts    [][2]float64
	closed bool
}

type trackedPath struct {
	kind       pathKind
	x, y, w, h float64
	r, rx, ry  float64
	subs       []pathSub
	curX, curY float64
	hasCur     bool
}

func (p *trackedPath) reset() {
	p.kind = pathEmpty
	p.subs = p.subs[:0]
	p.hasCur = false
}

// ensurePoly converts an analytic primitive (rect, roundRect, ellipse) into
// explicit polygon subpaths so additional path ops, non-uniform transforms, or
// dashed strokes can operate on it uniformly.
func (p *trackedPath) ensurePoly(tol float64) {
	switch p.kind {
	case pathPoly:
		return
	case pathEmpty:
		p.kind = pathPoly
		return
	case pathRect:
		pts := [][2]float64{
			{p.x, p.y},
			{p.x + p.w, p.y},
			{p.x + p.w, p.y + p.h},
			{p.x, p.y + p.h},
		}
		p.subs = append(p.subs[:0], pathSub{pts: pts, closed: true})
		p.curX, p.curY, p.hasCur = p.x, p.y, true
		p.kind = pathPoly
	case pathRoundRect:
		pts := flattenRoundRect(p.x, p.y, p.w, p.h, p.r, tol)
		p.subs = append(p.subs[:0], pathSub{pts: pts, closed: true})
		if len(pts) > 0 {
			p.curX, p.curY, p.hasCur = pts[0][0], pts[0][1], true
		}
		p.kind = pathPoly
	case pathEllipse:
		pts := flattenEllipse(p.x, p.y, p.rx, p.ry, tol)
		p.subs = append(p.subs[:0], pathSub{pts: pts, closed: true})
		if len(pts) > 0 {
			p.curX, p.curY, p.hasCur = pts[0][0], pts[0][1], true
		}
		p.kind = pathPoly
	}
}

func (p *trackedPath) moveTo(x, y float64) {
	if p.kind == pathComplex {
		return
	}
	if p.kind != pathEmpty && p.kind != pathPoly {
		p.ensurePoly(0.25)
	}
	p.kind = pathPoly
	p.subs = append(p.subs, pathSub{pts: [][2]float64{{x, y}}})
	p.curX, p.curY, p.hasCur = x, y, true
}

func (p *trackedPath) lineTo(x, y float64) {
	if p.kind == pathComplex {
		return
	}
	if p.kind != pathPoly {
		if p.kind == pathEmpty {
			p.moveTo(x, y)
			return
		}
		p.ensurePoly(0.25)
	}
	if len(p.subs) == 0 {
		p.moveTo(x, y)
		return
	}
	sub := &p.subs[len(p.subs)-1]
	sub.pts = append(sub.pts, [2]float64{x, y})
	p.curX, p.curY, p.hasCur = x, y, true
}

func (p *trackedPath) quadTo(x1, y1, x2, y2, tol float64) {
	if p.kind == pathComplex {
		return
	}
	if !p.hasCur {
		p.moveTo(x1, y1)
	}
	if p.kind != pathPoly {
		p.ensurePoly(tol)
	}
	if len(p.subs) == 0 {
		p.moveTo(p.curX, p.curY)
	}
	sub := &p.subs[len(p.subs)-1]
	flattenQuad(&sub.pts, p.curX, p.curY, x1, y1, x2, y2, tol, 0)
	p.curX, p.curY, p.hasCur = x2, y2, true
}

func (p *trackedPath) cubicTo(x1, y1, x2, y2, x3, y3, tol float64) {
	if p.kind == pathComplex {
		return
	}
	if !p.hasCur {
		p.moveTo(x1, y1)
	}
	if p.kind != pathPoly {
		p.ensurePoly(tol)
	}
	if len(p.subs) == 0 {
		p.moveTo(p.curX, p.curY)
	}
	sub := &p.subs[len(p.subs)-1]
	flattenCubic(&sub.pts, p.curX, p.curY, x1, y1, x2, y2, x3, y3, tol, 0)
	p.curX, p.curY, p.hasCur = x3, y3, true
}

func (p *trackedPath) arc(cx, cy, r, a0, a1 float64, ccw bool, tol float64) {
	if p.kind == pathComplex || r <= 0 {
		return
	}
	if p.kind != pathEmpty && p.kind != pathPoly {
		p.ensurePoly(tol)
	}
	p.kind = pathPoly
	sx, sy := cx+r*math.Cos(a0), cy+r*math.Sin(a0)
	if !p.hasCur || len(p.subs) == 0 {
		p.subs = append(p.subs, pathSub{pts: [][2]float64{{sx, sy}}})
	} else {
		sub := &p.subs[len(p.subs)-1]
		sub.pts = append(sub.pts, [2]float64{sx, sy})
	}
	da := arcSweep(a0, a1, ccw)
	if math.Abs(da) > 1e-9 {
		maxStep := arcAngleStep(r, tol)
		steps := min(max(int(math.Ceil(math.Abs(da)/maxStep)), 1), 256)
		sub := &p.subs[len(p.subs)-1]
		for i := 1; i <= steps; i++ {
			a := a0 + da*float64(i)/float64(steps)
			sub.pts = append(sub.pts, [2]float64{cx + r*math.Cos(a), cy + r*math.Sin(a)})
		}
	}
	ex, ey := cx+r*math.Cos(a0+da), cy+r*math.Sin(a0+da)
	p.curX, p.curY, p.hasCur = ex, ey, true
}

func (p *trackedPath) closePath() {
	if p.kind != pathPoly || len(p.subs) == 0 {
		return
	}
	sub := &p.subs[len(p.subs)-1]
	sub.closed = true
	if len(sub.pts) > 0 {
		p.curX, p.curY = sub.pts[0][0], sub.pts[0][1]
	}
}

func arcSweep(a0, a1 float64, ccw bool) float64 {
	const tau = 2 * math.Pi
	if !ccw {
		if a1-a0 >= tau-1e-9 {
			return tau
		}
		for a1 < a0 {
			a1 += tau
		}
		return a1 - a0
	}
	if a0-a1 >= tau-1e-9 {
		return -tau
	}
	for a1 > a0 {
		a1 -= tau
	}
	return a1 - a0
}

func arcAngleStep(r, tol float64) float64 {
	if r <= tol || tol <= 0 {
		return math.Pi / 4
	}
	c := max(1-tol/r, -1)
	step := 2 * math.Acos(c)
	return max(step, 2*math.Pi/256)
}

func flattenQuad(dst *[][2]float64, x0, y0, x1, y1, x2, y2, tol float64, depth int) {
	// Distance from control point to chord midpoint scaled by 0.5 bounds error.
	dx := x0 - 2*x1 + x2
	dy := y0 - 2*y1 + y2
	if depth >= 10 || 0.25*(dx*dx+dy*dy) <= tol*tol {
		*dst = append(*dst, [2]float64{x2, y2})
		return
	}
	mx01, my01 := 0.5*(x0+x1), 0.5*(y0+y1)
	mx12, my12 := 0.5*(x1+x2), 0.5*(y1+y2)
	mx, my := 0.5*(mx01+mx12), 0.5*(my01+my12)
	flattenQuad(dst, x0, y0, mx01, my01, mx, my, tol, depth+1)
	flattenQuad(dst, mx, my, mx12, my12, x2, y2, tol, depth+1)
}

func flattenCubic(dst *[][2]float64, x0, y0, x1, y1, x2, y2, x3, y3, tol float64, depth int) {
	// Exact Wang/de Casteljau flatness bound: max(|3p1-2p0-p3|, |3p2-p0-2p3|)^2 <= 16*tol^2.
	ux := 3*x1 - 2*x0 - x3
	uy := 3*y1 - 2*y0 - y3
	vx := 3*x2 - x0 - 2*x3
	vy := 3*y2 - y0 - 2*y3
	if depth >= 10 || max(ux*ux+uy*uy, vx*vx+vy*vy) <= 16*tol*tol {
		*dst = append(*dst, [2]float64{x3, y3})
		return
	}
	m01x, m01y := 0.5*(x0+x1), 0.5*(y0+y1)
	m12x, m12y := 0.5*(x1+x2), 0.5*(y1+y2)
	m23x, m23y := 0.5*(x2+x3), 0.5*(y2+y3)
	m012x, m012y := 0.5*(m01x+m12x), 0.5*(m01y+m12y)
	m123x, m123y := 0.5*(m12x+m23x), 0.5*(m12y+m23y)
	mx, my := 0.5*(m012x+m123x), 0.5*(m012y+m123y)
	flattenCubic(dst, x0, y0, m01x, m01y, m012x, m012y, mx, my, tol, depth+1)
	flattenCubic(dst, mx, my, m123x, m123y, m23x, m23y, x3, y3, tol, depth+1)
}

func flattenRoundRect(x, y, w, h, r, tol float64) [][2]float64 {
	if w <= 0 || h <= 0 {
		return nil
	}
	r = min(max(r, 0), min(w/2, h/2))
	if r <= 1e-6 {
		return [][2]float64{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
	}
	step := arcAngleStep(r, tol)
	segs := min(max(int(math.Ceil((math.Pi/2)/step)), 2), 64)
	pts := make([][2]float64, 0, 4*(segs+1))
	corners := [4][3]float64{
		{x + w - r, y + r, -math.Pi / 2},
		{x + w - r, y + h - r, 0},
		{x + r, y + h - r, math.Pi / 2},
		{x + r, y + r, math.Pi},
	}
	for _, cn := range corners {
		for i := 0; i <= segs; i++ {
			a := cn[2] + (math.Pi/2)*float64(i)/float64(segs)
			pts = append(pts, [2]float64{cn[0] + r*math.Cos(a), cn[1] + r*math.Sin(a)})
		}
	}
	return pts
}

func flattenEllipse(cx, cy, rx, ry, tol float64) [][2]float64 {
	if rx <= 0 || ry <= 0 {
		return nil
	}
	step := arcAngleStep(max(rx, ry), tol)
	segs := min(max(int(math.Ceil(2*math.Pi/step)), 12), 256)
	pts := make([][2]float64, segs)
	for i := range segs {
		a := 2 * math.Pi * float64(i) / float64(segs)
		pts[i] = [2]float64{cx + rx*math.Cos(a), cy + ry*math.Sin(a)}
	}
	return pts
}

// gpuBlendSupported reports whether op can be executed directly with a GPU
// hardware blend state on individual shapes/layers without clearing pixels
// outside the drawn primitive.
func gpuBlendSupported(op core.CompositeOp) bool {
	switch op {
	case core.CompositeSourceOver,
		core.CompositeLighter,
		core.CompositeDestinationOver,
		core.CompositeSourceAtop,
		core.CompositeDestinationOut:
		return true
	}
	return false
}

func gpuBlendState(op core.CompositeOp) *gpu.BlendState {
	switch op {
	case core.CompositeLighter:
		return &gpu.BlendState{
			Color: gpu.BlendComponent{SrcFactor: gpu.BlendOne, DstFactor: gpu.BlendOne, Operation: gpu.BlendAdd},
			Alpha: gpu.BlendComponent{SrcFactor: gpu.BlendOne, DstFactor: gpu.BlendOne, Operation: gpu.BlendAdd},
		}
	case core.CompositeDestinationOver:
		return &gpu.BlendState{
			Color: gpu.BlendComponent{SrcFactor: gpu.BlendOneMinusDstAlpha, DstFactor: gpu.BlendOne, Operation: gpu.BlendAdd},
			Alpha: gpu.BlendComponent{SrcFactor: gpu.BlendOneMinusDstAlpha, DstFactor: gpu.BlendOne, Operation: gpu.BlendAdd},
		}
	case core.CompositeSourceAtop:
		return &gpu.BlendState{
			Color: gpu.BlendComponent{SrcFactor: gpu.BlendDstAlpha, DstFactor: gpu.BlendOneMinusSrcAlpha, Operation: gpu.BlendAdd},
			Alpha: gpu.BlendComponent{SrcFactor: gpu.BlendDstAlpha, DstFactor: gpu.BlendOneMinusSrcAlpha, Operation: gpu.BlendAdd},
		}
	case core.CompositeDestinationOut:
		return &gpu.BlendState{
			Color: gpu.BlendComponent{SrcFactor: gpu.BlendZero, DstFactor: gpu.BlendOneMinusSrcAlpha, Operation: gpu.BlendAdd},
			Alpha: gpu.BlendComponent{SrcFactor: gpu.BlendZero, DstFactor: gpu.BlendOneMinusSrcAlpha, Operation: gpu.BlendAdd},
		}
	case core.CompositeSourceIn:
		return blendBoth(gpu.BlendDstAlpha, gpu.BlendZero)
	case core.CompositeSourceOut:
		return blendBoth(gpu.BlendOneMinusDstAlpha, gpu.BlendZero)
	case core.CompositeDestinationIn:
		return blendBoth(gpu.BlendZero, gpu.BlendSrcAlpha)
	case core.CompositeDestinationAtop:
		return blendBoth(gpu.BlendOneMinusDstAlpha, gpu.BlendSrcAlpha)
	case core.CompositeCopy:
		return blendBoth(gpu.BlendOne, gpu.BlendZero)
	case core.CompositeXor:
		return blendBoth(gpu.BlendOneMinusDstAlpha, gpu.BlendOneMinusSrcAlpha)
	case core.CompositeScreen:
		return blendBoth(gpu.BlendOne, gpu.BlendOneMinusSrc)
	default:
		return gpu.BlendPremultipliedAlpha()
	}
}

// blendBoth blends colors and alpha alike.
func blendBoth(src, dst gpu.BlendFactor) *gpu.BlendState {
	b := gpu.BlendComponent{SrcFactor: src, DstFactor: dst, Operation: gpu.BlendAdd}
	return &gpu.BlendState{Color: b, Alpha: b}
}

// initGPU2D lazily creates the default SourceOver SDF, polygon and gradient
// 2D pipelines.
func (c *compositor) initGPU2D() error {
	if c.gpu2dReady {
		return nil
	}
	var err error
	if c.grad2dLay, err = c.dev.CreateBindGroupLayout(nil, []gpu.BindGroupLayoutEntry{
		{Binding: 0, Visibility: gpu.StageFragment, Type: gpu.BindingUniform},
	}); err != nil {
		return err
	}
	if c.sdf2dPipe, err = c.createSDF2DPipe(core.CompositeSourceOver); err != nil {
		return err
	}
	if c.poly2dPipe, err = c.createPoly2DPipe(core.CompositeSourceOver); err != nil {
		return err
	}
	if c.sdf2dGradPipe, err = c.createSDF2DGradPipe(core.CompositeSourceOver); err != nil {
		return err
	}
	if c.poly2dGradPipe, err = c.createPoly2DGradPipe(core.CompositeSourceOver); err != nil {
		return err
	}
	c.gpu2dReady = true
	return nil
}

func (c *compositor) createSDF2DPipe(op core.CompositeOp) (*gpu.Pipeline, error) {
	mod, err := compileWGSLCached(sdf2dWGSL)
	if err != nil {
		return nil, err
	}
	return c.dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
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
		Targets: []gpu.ColorTargetState{{Format: workFormat, Blend: gpuBlendState(op)}},
	})
}

func (c *compositor) createPoly2DPipe(op core.CompositeOp) (*gpu.Pipeline, error) {
	mod, err := compileWGSLCached(poly2dWGSL)
	if err != nil {
		return nil, err
	}
	return c.dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		VertexBuffers: []gpu.VertexBufferLayout{{
			Stride: poly2dFloatsPerVert * 4,
			Attributes: []gpu.VertexAttribute{
				{Location: 0, Format: gpu.VertexFloat32x2, Offset: 0},
				{Location: 1, Format: gpu.VertexFloat32x4, Offset: 2 * 4},
				{Location: 2, Format: gpu.VertexFloat32x4, Offset: 6 * 4},
				{Location: 3, Format: gpu.VertexFloat32x2, Offset: 10 * 4},
			},
		}},
		Targets: []gpu.ColorTargetState{{Format: workFormat, Blend: gpuBlendState(op)}},
	})
}

func (c *compositor) createSDF2DGradPipe(op core.CompositeOp) (*gpu.Pipeline, error) {
	mod, err := compileWGSLCached(sdf2dGradWGSL)
	if err != nil {
		return nil, err
	}
	return c.dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:  []*gpu.BindGroupLayout{c.grad2dLay},
		VertexBuffers: []gpu.VertexBufferLayout{{
			Stride: sdf2dGradFloatsPerVert * 4,
			Attributes: []gpu.VertexAttribute{
				{Location: 0, Format: gpu.VertexFloat32x2, Offset: 0},
				{Location: 1, Format: gpu.VertexFloat32x2, Offset: 2 * 4},
				{Location: 2, Format: gpu.VertexFloat32x4, Offset: 4 * 4},
				{Location: 3, Format: gpu.VertexFloat32x2, Offset: 8 * 4},
				{Location: 4, Format: gpu.VertexFloat32x2, Offset: 10 * 4},
			},
		}},
		Targets: []gpu.ColorTargetState{{Format: workFormat, Blend: gpuBlendState(op)}},
	})
}

func (c *compositor) createPoly2DGradPipe(op core.CompositeOp) (*gpu.Pipeline, error) {
	mod, err := compileWGSLCached(poly2dGradWGSL)
	if err != nil {
		return nil, err
	}
	return c.dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:  []*gpu.BindGroupLayout{c.grad2dLay},
		VertexBuffers: []gpu.VertexBufferLayout{{
			Stride: poly2dGradFloatsPerVert * 4,
			Attributes: []gpu.VertexAttribute{
				{Location: 0, Format: gpu.VertexFloat32x2, Offset: 0},
				{Location: 1, Format: gpu.VertexFloat32x2, Offset: 2 * 4},
				{Location: 2, Format: gpu.VertexFloat32x2, Offset: 4 * 4},
			},
		}},
		Targets: []gpu.ColorTargetState{{Format: workFormat, Blend: gpuBlendState(op)}},
	})
}

func (c *compositor) layerPipeFor(op core.CompositeOp) (*gpu.Pipeline, error) {
	if op == core.CompositeSourceOver {
		return c.pipe, nil
	}
	if p := c.blendLayerPipes[op]; p != nil {
		return p, nil
	}
	mod, err := compileWGSLCached(layerWGSL)
	if err != nil {
		return nil, err
	}
	p, err := c.dev.CreatePipeline(nil, gpu.PipelineDesc{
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
		Targets: []gpu.ColorTargetState{{Format: workFormat, Blend: gpuBlendState(op)}},
	})
	if err != nil {
		return nil, err
	}
	if c.blendLayerPipes == nil {
		c.blendLayerPipes = map[core.CompositeOp]*gpu.Pipeline{}
	}
	c.blendLayerPipes[op] = p
	return p, nil
}

type blendPipeKey struct {
	kind stepKind
	op   core.CompositeOp
}

func (c *compositor) gpu2dPipeFor(kind stepKind, op core.CompositeOp) (*gpu.Pipeline, error) {
	if op == core.CompositeSourceOver {
		switch kind {
		case stepSDF2D:
			return c.sdf2dPipe, nil
		case stepPoly2D:
			return c.poly2dPipe, nil
		case stepSDF2DGrad:
			return c.sdf2dGradPipe, nil
		case stepPoly2DGrad:
			return c.poly2dGradPipe, nil
		}
	}
	if c.blend2dPipes == nil {
		c.blend2dPipes = map[blendPipeKey]*gpu.Pipeline{}
	}
	k := blendPipeKey{kind: kind, op: op}
	if p := c.blend2dPipes[k]; p != nil {
		return p, nil
	}
	var p *gpu.Pipeline
	var err error
	switch kind {
	case stepSDF2D:
		p, err = c.createSDF2DPipe(op)
	case stepPoly2D:
		p, err = c.createPoly2DPipe(op)
	case stepSDF2DGrad:
		p, err = c.createSDF2DGradPipe(op)
	case stepPoly2DGrad:
		p, err = c.createPoly2DGradPipe(op)
	}
	if err != nil {
		return nil, err
	}
	c.blend2dPipes[k] = p
	return p, nil
}

// gpu2dPaint resolves solid, 2-stop linear, or general multi-stop
// linear/radial/conic gradient paint for GPU 2D drawing.
type gpu2dPaint struct {
	// Fast path (solid or 2-stop [0,1] linear without spread/transform):
	c0, c1   [4]float32
	isLinear bool
	gx0, gy0 float64
	gdx, gdy float64
	invLenSq float64

	// General gradient path (multi-stop, radial, conic, spread or transform):
	isGeneral bool
	grad      [gradUniformFloats]float32
}

func resolveGPU2DPaint(col core.Color, grad *core.CanvasGradient, alpha float32) (gpu2dPaint, bool) {
	a := min(max(alpha, 0), 1)
	if grad == nil {
		c := colorComponents(col)
		c[3] *= a
		return gpu2dPaint{c0: c, c1: c}, true
	}
	if len(grad.Stops) == 0 {
		return gpu2dPaint{}, true
	}
	if len(grad.Stops) == 1 {
		c := colorComponents(grad.Stops[0].Color)
		c[3] *= a
		return gpu2dPaint{c0: c, c1: c}, true
	}
	// Ultra-fast zero-bind-group path for simple 2-stop [0,1] linear gradients.
	if !grad.Radial && !grad.Conic && grad.Spread == 0 && grad.Transform == ([6]float32{}) &&
		len(grad.Stops) == 2 && grad.Stops[0].Offset == 0 && grad.Stops[1].Offset == 1 {
		dx := float64(grad.X2 - grad.X1)
		dy := float64(grad.Y2 - grad.Y1)
		l2 := dx*dx + dy*dy
		if l2 >= 1e-12 {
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
	}
	if len(grad.Stops) > maxGPUGradStops {
		return gpu2dPaint{}, false
	}
	// Invert gradient transform (gradient space -> user space).
	gm := grad.Matrix()
	ga, gb, gc, gd, ge, gf := float64(gm[0]), float64(gm[1]), float64(gm[2]), float64(gm[3]), float64(gm[4]), float64(gm[5])
	det := ga*gd - gb*gc
	if math.Abs(det) < 1e-12 {
		return gpu2dPaint{}, false
	}
	invDet := 1.0 / det
	ia, ib, ic, id := gd*invDet, -gb*invDet, -gc*invDet, ga*invDet
	ie := -(ia*ge + ic*gf)
	if_ := -(ib*ge + id*gf)

	var u [gradUniformFloats]float32
	var kind float32
	switch {
	case grad.Radial:
		kind = 1
		if math.Abs(float64(grad.X2-grad.X1)) < 1e-6 && math.Abs(float64(grad.Y2-grad.Y1)) < 1e-6 &&
			math.Abs(float64(grad.R2-grad.R1)) < 1e-6 {
			return gpu2dPaint{}, false
		}
		u[4], u[5], u[6] = grad.X1, grad.Y1, grad.R1
		u[8], u[9], u[10] = grad.X2, grad.Y2, grad.R2
	case grad.Conic:
		kind = 2
		u[4], u[5], u[6] = grad.X1, grad.Y1, grad.Angle
	default:
		dx := float64(grad.X2 - grad.X1)
		dy := float64(grad.Y2 - grad.Y1)
		l2 := dx*dx + dy*dy
		if l2 < 1e-12 {
			return gpu2dPaint{}, false
		}
		u[4], u[5], u[6], u[7] = grad.X1, grad.Y1, grad.X2, grad.Y2
		u[8], u[9] = float32(dx/l2), float32(dy/l2)
	}
	u[0] = kind
	u[1] = float32(grad.Spread)
	u[2] = float32(len(grad.Stops))
	u[3] = a
	u[12], u[13], u[14] = float32(ia), float32(ic), float32(ie)
	u[16], u[17], u[18] = float32(ib), float32(id), float32(if_)
	for i := range maxGPUGradStops {
		si := min(i, len(grad.Stops)-1)
		s := grad.Stops[si]
		u[20+i] = s.Offset
		cc := colorComponents(s.Color)
		base := 28 + 4*i
		u[base], u[base+1], u[base+2], u[base+3] = cc[0], cc[1], cc[2], cc[3]
	}
	return gpu2dPaint{isGeneral: true, grad: u}, true
}

func (p gpu2dPaint) tAt(x, y float64) float32 {
	if !p.isLinear {
		return 0
	}
	return float32(((x-p.gx0)*p.gdx + (y-p.gy0)*p.gdy) * p.invLenSq)
}

func (p gpu2dPaint) isOpaque() bool {
	if !p.isGeneral {
		return p.c0[3] >= 0.999 && p.c1[3] >= 0.999
	}
	if p.grad[3] < 0.999 {
		return false
	}
	n := int(p.grad[2] + 0.5)
	for i := range n {
		if p.grad[28+4*i+3] < 0.999 {
			return false
		}
	}
	return true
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
// into verts (using the fast solid/2-stop layout or the general gradient layout
// depending on paint.isGeneral), returning the updated slice and screen-pixel
// bounding box.
func (c Composition) emitSDF2D(verts []float32, tp *trackedPath, st drawState, paint gpu2dPaint, scale float64, stroke bool) ([]float32, box, bool) {
	iso, ok := isotropicScale(st.m)
	if !ok {
		return verts, nothing, false
	}
	pxPerPt := iso * scale
	if stroke && (len(st.dash) > 0 || st.lineWidth <= 0) {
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

	corners := [4][2]float64{
		{-hwPt - padPt, -hhPt - padPt},
		{hwPt + padPt, -hhPt - padPt},
		{hwPt + padPt, hhPt + padPt},
		{-hwPt - padPt, hhPt + padPt},
	}
	var ndc [4][2]float32
	var loc [4][2]float32
	var usr [4][2]float32
	var gradT [4]float32
	b := nothing
	for i, pt := range corners {
		lx, ly := cx+pt[0], cy+pt[1]
		sx, sy := st.m.apply(lx, ly)
		px, py := sx*scale, sy*scale
		b = b.add(px, py)
		ndc[i] = [2]float32{float32(px/wF*2 - 1), float32(1 - py/hF*2)}
		loc[i] = [2]float32{float32(pt[0] * pxPerPt), float32(pt[1] * pxPerPt)}
		usr[i] = [2]float32{float32(lx), float32(ly)}
		if !paint.isGeneral {
			gradT[i] = paint.tAt(lx, ly)
		}
	}
	frame := box{0, 0, wF, hF}
	if !b.overlaps(frame) {
		return verts, nothing, true
	}
	b = box{max(b.x0, 0), max(b.y0, 0), min(b.x1, wF), min(b.y1, hF)}

	shape := [4]float32{float32(hwPx), float32(hhPx), float32(rPx), float32(strokeHalfPx)}
	el := float32(isEllipse)
	if paint.isGeneral {
		for _, idx := range [6]int{0, 1, 2, 0, 2, 3} {
			verts = append(verts,
				ndc[idx][0], ndc[idx][1],
				loc[idx][0], loc[idx][1],
				shape[0], shape[1], shape[2], shape[3],
				usr[idx][0], usr[idx][1],
				el, 0,
			)
		}
	} else {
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
	}
	return verts, b, true
}

// emitPoly2D triangulates simple closed polygon subpath(s) and appends interior
// triangles plus a boundary anti-aliasing fringe into verts.
func (c Composition) emitPoly2D(verts []float32, subs []pathSub, st drawState, paint gpu2dPaint, scale float64) ([]float32, box, bool) {
	if len(subs) == 0 {
		return verts, nothing, true
	}
	// Reject overlapping multi-subpath fills (e.g. holes / winding rules) so the
	// CPU rasterizer handles them with exact winding semantics.
	if len(subs) > 1 {
		subBoxes := make([]box, 0, len(subs))
		for _, sub := range subs {
			if len(sub.pts) < 3 {
				continue
			}
			sb := nothing
			for _, pt := range sub.pts {
				sx, sy := st.m.apply(pt[0], pt[1])
				sb = sb.add(sx*scale, sy*scale)
			}
			for _, prev := range subBoxes {
				if sb.overlaps(prev) {
					return verts, nothing, false
				}
			}
			subBoxes = append(subBoxes, sb)
		}
	}
	startLen := len(verts)
	totalBox := nothing
	for _, sub := range subs {
		var sb box
		var ok bool
		verts, sb, ok = c.emitSinglePoly2D(verts, sub.pts, st, paint, scale)
		if !ok {
			return verts[:startLen], nothing, false
		}
		if !sb.empty() {
			totalBox = totalBox.union(sb)
		}
	}
	return verts, totalBox, true
}

func (c Composition) emitSinglePoly2D(verts []float32, rawPts [][2]float64, st drawState, paint gpu2dPaint, scale float64) ([]float32, box, bool) {
	if len(rawPts) < 3 || len(rawPts) > maxGPUPolyVerts {
		return verts, nothing, false
	}

	n0 := len(rawPts)
	pxPts := make([][2]float64, 0, n0)
	usrPts := make([][2]float64, 0, n0)
	tVals := make([]float32, 0, n0)
	b := nothing
	for _, pt := range rawPts {
		sx, sy := st.m.apply(pt[0], pt[1])
		px, py := sx*scale, sy*scale
		if len(pxPts) > 0 {
			dx, dy := px-pxPts[len(pxPts)-1][0], py-pxPts[len(pxPts)-1][1]
			if dx*dx+dy*dy < 1e-6 {
				continue
			}
		}
		pxPts = append(pxPts, [2]float64{px, py})
		usrPts = append(usrPts, pt)
		if !paint.isGeneral {
			tVals = append(tVals, paint.tAt(pt[0], pt[1]))
		}
		b = b.add(px, py)
	}
	if len(pxPts) > 1 {
		dx := pxPts[0][0] - pxPts[len(pxPts)-1][0]
		dy := pxPts[0][1] - pxPts[len(pxPts)-1][1]
		if dx*dx+dy*dy < 1e-6 {
			pxPts = pxPts[:len(pxPts)-1]
			usrPts = usrPts[:len(usrPts)-1]
			if !paint.isGeneral {
				tVals = tVals[:len(tVals)-1]
			}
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

	var area2 float64
	for i := range n {
		j := (i + 1) % n
		area2 += pxPts[i][0]*pxPts[j][1] - pxPts[j][0]*pxPts[i][1]
	}
	if math.Abs(area2) < 1e-4 {
		return verts, nothing, true
	}
	if area2 < 0 {
		for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
			pxPts[i], pxPts[j] = pxPts[j], pxPts[i]
			usrPts[i], usrPts[j] = usrPts[j], usrPts[i]
			if !paint.isGeneral {
				tVals[i], tVals[j] = tVals[j], tVals[i]
			}
		}
	}

	tris, ok := triangulatePoly(pxPts)
	if !ok {
		return verts, nothing, false
	}

	invW, invH := 2.0/wF, 2.0/hF
	addV := func(px, py float64, ux, uy float64, t, cov float32) {
		if paint.isGeneral {
			verts = append(verts,
				float32(px*invW-1), float32(1-py*invH),
				float32(ux), float32(uy),
				cov, 0,
			)
		} else {
			verts = append(verts,
				float32(px*invW-1), float32(1-py*invH),
				paint.c0[0], paint.c0[1], paint.c0[2], paint.c0[3],
				paint.c1[0], paint.c1[1], paint.c1[2], paint.c1[3],
				t, cov,
			)
		}
	}

	for i := 0; i < len(tris); i += 3 {
		a, bIdx, cIdx := tris[i], tris[i+1], tris[i+2]
		var ta, tb, tc float32
		if !paint.isGeneral {
			ta, tb, tc = tVals[a], tVals[bIdx], tVals[cIdx]
		}
		addV(pxPts[a][0], pxPts[a][1], usrPts[a][0], usrPts[a][1], ta, 1)
		addV(pxPts[bIdx][0], pxPts[bIdx][1], usrPts[bIdx][0], usrPts[bIdx][1], tb, 1)
		addV(pxPts[cIdx][0], pxPts[cIdx][1], usrPts[cIdx][0], usrPts[cIdx][1], tc, 1)
	}

	const feather = 0.5
	for i := range n {
		j := (i + 1) % n
		p0, p1 := pxPts[i], pxPts[j]
		ex, ey := p1[0]-p0[0], p1[1]-p0[1]
		el := math.Hypot(ex, ey)
		if el < 1e-4 {
			continue
		}
		nx, ny := ey/el*feather, -ex/el*feather
		var t0, t1 float32
		if !paint.isGeneral {
			t0, t1 = tVals[i], tVals[j]
		}
		u0, u1 := usrPts[i], usrPts[j]
		addV(p0[0], p0[1], u0[0], u0[1], t0, 0.5)
		addV(p1[0], p1[1], u1[0], u1[1], t1, 0.5)
		addV(p1[0]+nx, p1[1]+ny, u1[0], u1[1], t1, 0)
		addV(p0[0], p0[1], u0[0], u0[1], t0, 0.5)
		addV(p1[0]+nx, p1[1]+ny, u1[0], u1[1], t1, 0)
		addV(p0[0]+nx, p0[1]+ny, u0[0], u0[1], t0, 0)
	}
	return verts, b, true
}

// emitStroke2D expands open or closed polylines (with optional dashes, caps
// and joins) into anti-aliased GPU triangles.
func (c Composition) emitStroke2D(verts []float32, subs []pathSub, st drawState, paint gpu2dPaint, scale float64) ([]float32, box, bool) {
	if st.lineWidth <= 0 || len(subs) == 0 {
		return verts, nothing, true
	}
	pxPerPt := st.m.norm() * scale
	if pxPerPt < 1e-6 {
		return verts, nothing, true
	}
	hw := st.lineWidth * 0.5
	covScale := float32(1)
	if strokePx := st.lineWidth * pxPerPt; strokePx < 1.0 {
		covScale = float32(strokePx)
		hw = 0.5 / pxPerPt
	}

	var polylines []pathSub
	if len(st.dash) > 0 {
		for _, sub := range subs {
			polylines = append(polylines, dashSubpath(sub, st.dash, st.dashOffset)...)
		}
	} else {
		polylines = subs
	}

	wF, hF := float64(c.Width), float64(c.Height)
	invW, invH := 2.0/wF, 2.0/hF
	frame := box{0, 0, wF, hF}
	totalBox := nothing
	startLen := len(verts)

	toPx := func(pt [2]float64) [2]float64 {
		sx, sy := st.m.apply(pt[0], pt[1])
		return [2]float64{sx * scale, sy * scale}
	}

	emitVert := func(px, py, ux, uy float64, cov float32) {
		if paint.isGeneral {
			verts = append(verts,
				float32(px*invW-1), float32(1-py*invH),
				float32(ux), float32(uy),
				cov, 0,
			)
		} else {
			verts = append(verts,
				float32(px*invW-1), float32(1-py*invH),
				paint.c0[0], paint.c0[1], paint.c0[2], paint.c0[3],
				paint.c1[0], paint.c1[1], paint.c1[2], paint.c1[3],
				paint.tAt(ux, uy), cov,
			)
		}
	}

	emitTri := func(u0, u1, u2 [2]float64) {
		p0, p1, p2 := toPx(u0), toPx(u1), toPx(u2)
		emitVert(p0[0], p0[1], u0[0], u0[1], covScale)
		emitVert(p1[0], p1[1], u1[0], u1[1], covScale)
		emitVert(p2[0], p2[1], u2[0], u2[1], covScale)
	}

	// emitEdgeFeather adds an outward 0.5px AA fringe (0.5 -> 0) on edge u0->u1,
	// matching centered analytic coverage clamp(0.5 - sd, 0, 1) outside the edge.
	const feather = 0.5
	emitEdgeFeather := func(u0, u1, outHint [2]float64) {
		p0, p1 := toPx(u0), toPx(u1)
		ex, ey := p1[0]-p0[0], p1[1]-p0[1]
		el := math.Hypot(ex, ey)
		if el < 1e-4 {
			return
		}
		// Candidate normal perpendicular to screen edge.
		nx, ny := -ey/el, ex/el
		// Map outHint direction through the linear part of st.m * scale.
		ox := (st.m[0]*outHint[0] + st.m[2]*outHint[1]) * scale
		oy := (st.m[1]*outHint[0] + st.m[3]*outHint[1]) * scale
		if nx*ox+ny*oy < 0 {
			nx, ny = -nx, -ny
		}
		fx, fy := nx*feather, ny*feather
		edgeCov := covScale * 0.5
		emitVert(p0[0], p0[1], u0[0], u0[1], edgeCov)
		emitVert(p1[0], p1[1], u1[0], u1[1], edgeCov)
		emitVert(p1[0]+fx, p1[1]+fy, u1[0], u1[1], 0)
		emitVert(p0[0], p0[1], u0[0], u0[1], edgeCov)
		emitVert(p1[0]+fx, p1[1]+fy, u1[0], u1[1], 0)
		emitVert(p0[0]+fx, p0[1]+fy, u0[0], u0[1], 0)
	}

	// emitArcFan emits a circular sector from angle a0 to a1 (sweep da) around
	// center c with radius hw and AA feather along the outer rim.
	tolUsr := 0.25 / pxPerPt
	emitArcFan := func(center [2]float64, a0, da float64) {
		if math.Abs(da) < 1e-5 {
			return
		}
		step := arcAngleStep(hw, tolUsr)
		segs := min(max(int(math.Ceil(math.Abs(da)/step)), 2), 64)
		prev := [2]float64{center[0] + hw*math.Cos(a0), center[1] + hw*math.Sin(a0)}
		for i := 1; i <= segs; i++ {
			a := a0 + da*float64(i)/float64(segs)
			cur := [2]float64{center[0] + hw*math.Cos(a), center[1] + hw*math.Sin(a)}
			emitTri(center, prev, cur)
			mid := a0 + da*(float64(i)-0.5)/float64(segs)
			emitEdgeFeather(prev, cur, [2]float64{math.Cos(mid), math.Sin(mid)})
			prev = cur
		}
	}

	miterLimit := max(st.miterLimit, 1)

	for _, sub := range polylines {
		// Deduplicate consecutive identical points in user space.
		pts := make([][2]float64, 0, len(sub.pts))
		for _, pt := range sub.pts {
			if len(pts) > 0 {
				dx, dy := pt[0]-pts[len(pts)-1][0], pt[1]-pts[len(pts)-1][1]
				if (dx*dx+dy*dy)*pxPerPt*pxPerPt < 1e-6 {
					continue
				}
			}
			pts = append(pts, pt)
		}
		closed := sub.closed
		if closed && len(pts) > 1 {
			dx, dy := pts[0][0]-pts[len(pts)-1][0], pts[0][1]-pts[len(pts)-1][1]
			if (dx*dx+dy*dy)*pxPerPt*pxPerPt < 1e-6 {
				pts = pts[:len(pts)-1]
			}
		}
		if len(pts) == 0 {
			continue
		}
		if len(pts) == 1 {
			if st.lineCap == core.CapRound {
				p := toPx(pts[0])
				sb := box{p[0] - hw*pxPerPt - 1.5, p[1] - hw*pxPerPt - 1.5, p[0] + hw*pxPerPt + 1.5, p[1] + hw*pxPerPt + 1.5}
				if sb.overlaps(frame) {
					emitArcFan(pts[0], 0, 2*math.Pi)
					totalBox = totalBox.union(box{max(sb.x0, 0), max(sb.y0, 0), min(sb.x1, wF), min(sb.y1, hF)})
				}
			}
			continue
		}

		// Quick screen-space bounding check for this subpath.
		sb := nothing
		for _, pt := range pts {
			p := toPx(pt)
			sb = sb.add(p[0], p[1])
		}
		padPx := hw*miterLimit*pxPerPt + 2
		sb = sb.grow(padPx)
		if !sb.overlaps(frame) {
			continue
		}
		sb = box{max(sb.x0, 0), max(sb.y0, 0), min(sb.x1, wF), min(sb.y1, hF)}
		totalBox = totalBox.union(sb)

		m := len(pts)
		segCount := m - 1
		if closed {
			segCount = m
		}
		if segCount > maxGPUPolyVerts {
			return verts[:startLen], nothing, false
		}
		// Translucent multi-segment strokes can overlap slightly at sharp inner
		// corners; fall back to exact rasterization so alpha never double-blends.
		if segCount > 1 && (!paint.isOpaque() || covScale < 0.999) {
			return verts[:startLen], nothing, false
		}

		// Precompute unit tangent and left normal for every segment.
		type segInfo struct {
			p0, p1 [2]float64
			t, n   [2]float64 // n = (-t.y, t.x)
		}
		segs := make([]segInfo, segCount)
		for i := range segCount {
			p0 := pts[i]
			p1 := pts[(i+1)%m]
			dx, dy := p1[0]-p0[0], p1[1]-p0[1]
			l := math.Hypot(dx, dy)
			if l < 1e-12 {
				continue
			}
			t := [2]float64{dx / l, dy / l}
			segs[i] = segInfo{p0: p0, p1: p1, t: t, n: [2]float64{-t[1], t[0]}}
		}

		// Emit segment quads + outer AA feathers.
		for i, sg := range segs {
			l0 := [2]float64{sg.p0[0] + hw*sg.n[0], sg.p0[1] + hw*sg.n[1]}
			r0 := [2]float64{sg.p0[0] - hw*sg.n[0], sg.p0[1] - hw*sg.n[1]}
			l1 := [2]float64{sg.p1[0] + hw*sg.n[0], sg.p1[1] + hw*sg.n[1]}
			r1 := [2]float64{sg.p1[0] - hw*sg.n[0], sg.p1[1] - hw*sg.n[1]}
			if !closed {
				if i == 0 && st.lineCap == core.CapSquare {
					l0 = [2]float64{l0[0] - hw*sg.t[0], l0[1] - hw*sg.t[1]}
					r0 = [2]float64{r0[0] - hw*sg.t[0], r0[1] - hw*sg.t[1]}
				}
				if i == segCount-1 && st.lineCap == core.CapSquare {
					l1 = [2]float64{l1[0] + hw*sg.t[0], l1[1] + hw*sg.t[1]}
					r1 = [2]float64{r1[0] + hw*sg.t[0], r1[1] + hw*sg.t[1]}
				}
			}
			emitTri(l0, l1, r1)
			emitTri(l0, r1, r0)
			emitEdgeFeather(l0, l1, sg.n)
			emitEdgeFeather(r0, r1, [2]float64{-sg.n[0], -sg.n[1]})

			// Start / end caps for open polylines.
			if !closed && i == 0 {
				if st.lineCap == core.CapRound {
					a0 := math.Atan2(sg.n[1], sg.n[0])
					emitArcFan(sg.p0, a0, math.Pi)
				} else {
					emitEdgeFeather(l0, r0, [2]float64{-sg.t[0], -sg.t[1]})
				}
			}
			if !closed && i == segCount-1 {
				if st.lineCap == core.CapRound {
					a0 := math.Atan2(-sg.n[1], -sg.n[0])
					emitArcFan(sg.p1, a0, math.Pi)
				} else {
					emitEdgeFeather(l1, r1, sg.t)
				}
			}
		}

		// Emit joins between adjacent segments.
		joinCount := segCount - 1
		if closed {
			joinCount = segCount
		}
		for i := range joinCount {
			s0 := segs[i]
			s1 := segs[(i+1)%segCount]
			cross := s0.t[0]*s1.t[1] - s0.t[1]*s1.t[0]
			dot := s0.t[0]*s1.t[0] + s0.t[1]*s1.t[1]
			if math.Abs(cross) < 1e-5 && dot > 0 {
				continue
			}
			p := s0.p1
			// Determine outer normals: if cross > 0 (turning toward +n), -n is outer;
			// if cross < 0 (turning toward -n), +n is outer.
			sign := 1.0
			if cross > 0 {
				sign = -1.0
			}
			n0 := [2]float64{sign * s0.n[0], sign * s0.n[1]}
			n1 := [2]float64{sign * s1.n[0], sign * s1.n[1]}
			o0 := [2]float64{p[0] + hw*n0[0], p[1] + hw*n0[1]}
			o1 := [2]float64{p[0] + hw*n1[0], p[1] + hw*n1[1]}

			switch st.lineJoin {
			case core.JoinRound:
				a0 := math.Atan2(n0[1], n0[0])
				a1 := math.Atan2(n1[1], n1[0])
				da := a1 - a0
				if sign < 0 {
					for da < 0 {
						da += 2 * math.Pi
					}
					if da > math.Pi {
						da -= 2 * math.Pi
					}
				} else {
					for da > 0 {
						da -= 2 * math.Pi
					}
					if da < -math.Pi {
						da += 2 * math.Pi
					}
				}
				emitArcFan(p, a0, da)
			case core.JoinMiter:
				denom := 1 + dot
				if denom > 1e-6 {
					// miterLen / hw = sqrt(2 / (1 + dot))
					ml := math.Sqrt(2 / denom)
					if ml <= miterLimit {
						mx, my := (n0[0]+n1[0])/denom, (n0[1]+n1[1])/denom
						om := [2]float64{p[0] + hw*mx, p[1] + hw*my}
						emitTri(p, o0, om)
						emitTri(p, om, o1)
						emitEdgeFeather(o0, om, n0)
						emitEdgeFeather(om, o1, n1)
						continue
					}
				}
				emitTri(p, o0, o1)
				emitEdgeFeather(o0, o1, [2]float64{n0[0] + n1[0], n0[1] + n1[1]})
			default: // JoinBevel
				emitTri(p, o0, o1)
				emitEdgeFeather(o0, o1, [2]float64{n0[0] + n1[0], n0[1] + n1[1]})
			}
		}
	}

	return verts, totalBox, true
}

// dashSubpath splits a subpath into dashed open sub-polylines following Canvas
// 2D dash semantics.
func dashSubpath(sub pathSub, dash []float32, offset float64) []pathSub {
	// Duplicate odd-length dash patterns per Canvas 2D spec.
	pat := make([]float64, 0, len(dash)*2)
	var period float64
	for _, v := range dash {
		if v < 0 {
			return []pathSub{sub}
		}
		pat = append(pat, float64(v))
		period += float64(v)
	}
	if len(pat)%2 == 1 {
		pat = append(pat, pat...)
		period *= 2
	}
	if period < 1e-9 || len(sub.pts) < 2 {
		return []pathSub{sub}
	}

	pts := sub.pts
	if sub.closed {
		pts = append(append([][2]float64(nil), pts...), pts[0])
	}

	off := math.Mod(offset, period)
	if off < 0 {
		off += period
	}
	idx := 0
	rem := pat[0]
	for off >= rem {
		off -= rem
		idx = (idx + 1) % len(pat)
		rem = pat[idx]
	}
	rem -= off
	drawOn := idx%2 == 0

	var out []pathSub
	var cur [][2]float64
	if drawOn {
		cur = append(cur, pts[0])
	}
	for i := 0; i < len(pts)-1; i++ {
		p0, p1 := pts[i], pts[i+1]
		dx, dy := p1[0]-p0[0], p1[1]-p0[1]
		segLen := math.Hypot(dx, dy)
		if segLen < 1e-9 {
			continue
		}
		pos := 0.0
		for pos < segLen {
			step := min(rem, segLen-pos)
			pos += step
			t := pos / segLen
			pt := [2]float64{p0[0] + dx*t, p0[1] + dy*t}
			if drawOn {
				cur = append(cur, pt)
			}
			rem -= step
			if rem <= 1e-9 {
				if drawOn && len(cur) >= 2 {
					out = append(out, pathSub{pts: cur})
					cur = nil
				}
				idx = (idx + 1) % len(pat)
				rem = pat[idx]
				drawOn = idx%2 == 0
				if drawOn {
					cur = [][2]float64{pt}
				}
			}
		}
	}
	if drawOn && len(cur) >= 2 {
		out = append(out, pathSub{pts: cur})
	}
	return out
}

// triangulatePoly triangulates a simple polygon with positive signed area
// (CW in Y-down screen coordinates), using O(n) fan triangulation for convex
// polygons and ear clipping for concave polygons.
func triangulatePoly(pts [][2]float64) ([]int, bool) {
	n := len(pts)
	convex := true
	for i := range n {
		a, b, c := pts[i], pts[(i+1)%n], pts[(i+2)%n]
		if (b[0]-a[0])*(c[1]-b[1])-(b[1]-a[1])*(c[0]-b[0]) < -1e-9 {
			convex = false
			break
		}
	}
	if convex {
		tris := make([]int, 0, 3*(n-2))
		for i := 1; i < n-1; i++ {
			tris = append(tris, 0, i, i+1)
		}
		return tris, true
	}
	return triangulateEarClip(pts)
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
		cross := (b[0]-a[0])*(c[1]-b[1]) - (b[1]-a[1])*(c[0]-b[0])
		if cross <= 1e-9 {
			i = (i + 1) % rem
			continue
		}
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
