package motion

import (
	"hash/fnv"
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

type transitionKind uint8

const (
	transFade transitionKind = iota + 1
	transDipTo
	transSoftWipe
	transIris
	transBlinds
	transBlurFade
	transWhipPan
	transZoomBlur
	transDissolve
	transRipple
	transSwirl
	transGlitch
	transPixelate
	transFlip
	transCube
	transDoorway
	transCustomShader
)

type transitionEffect struct {
	kind       transitionKind
	from       *core.Drawing
	to         *core.Drawing
	progress   float32
	params     [8]float32
	blurFrom   float32 // points
	blurTo     float32 // points
	edge       Edge
	shaderBody string
	shaderKey  uint64
}

type trans3DQuad struct {
	isTo  bool
	clip  [4][4]float32
	uvMin [2]float32
	uvMax [2]float32
	tint  [4]float32
}

func hashShader(kind transitionKind, body string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte{byte(kind)})
	_, _ = h.Write([]byte(body))
	return h.Sum64()
}

// wrapTransitionWGSL wraps a WGSL fragment body defining
// `fn transition(uv: vec2<f32>, p: f32) -> vec4<f32>` into a full
// vertex+fragment WGSL module for the transition pipeline.
func wrapTransitionWGSL(body string) string {
	return `
struct TransitionUniforms {
	size: vec2<f32>,
	progress: f32,
	alpha: f32,
	params0: vec4<f32>,
	params1: vec4<f32>,
}

@group(0) @binding(0) var fromTex: texture_2d<f32>;
@group(0) @binding(1) var toTex: texture_2d<f32>;
@group(0) @binding(2) var samp: sampler;
@group(0) @binding(3) var<uniform> u: TransitionUniforms;

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) uv: vec2<f32>,
}

@vertex
fn vs_main(@location(0) pos: vec2<f32>, @location(1) uv: vec2<f32>, @location(2) _unused: vec2<f32>) -> VertexOut {
	var out: VertexOut;
	out.pos = vec4<f32>(pos, 0.0, 1.0);
	out.uv = uv;
	return out;
}

fn sampleFrom(uv: vec2<f32>) -> vec4<f32> {
	let c = textureSample(fromTex, samp, clamp(uv, vec2<f32>(0.0), vec2<f32>(1.0)));
	let inside = uv.x >= 0.0 && uv.x <= 1.0 && uv.y >= 0.0 && uv.y <= 1.0;
	return select(vec4<f32>(0.0), c, inside);
}

fn sampleTo(uv: vec2<f32>) -> vec4<f32> {
	let c = textureSample(toTex, samp, clamp(uv, vec2<f32>(0.0), vec2<f32>(1.0)));
	let inside = uv.x >= 0.0 && uv.x <= 1.0 && uv.y >= 0.0 && uv.y <= 1.0;
	return select(vec4<f32>(0.0), c, inside);
}

` + body + `

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	return clamp(transition(in.uv, u.progress) * u.alpha, vec4<f32>(0.0), vec4<f32>(1.0));
}
`
}

func builtinTransitionWGSL(kind transitionKind) string {
	switch kind {
	case transFade, transBlurFade:
		return `
fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	return mix(sampleFrom(uv), sampleTo(uv), q);
}
`
	case transDipTo:
		// params0 = premultiplied dip color RGBA
		return `
fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	let a = sampleFrom(uv);
	let b = sampleTo(uv);
	let dip = u.params0;
	let first = mix(a, dip, clamp(q * 2.0, 0.0, 1.0));
	let second = mix(dip, b, clamp((q - 0.5) * 2.0, 0.0, 1.0));
	return select(second, first, q < 0.5);
}
`
	case transSoftWipe:
		// params0 = (dx, dy, feather, 0)
		return `
fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	let a = sampleFrom(uv);
	let b = sampleTo(uv);
	let dir = u.params0.xy;
	let f = max(u.params0.z, 0.0001);
	let coord = select(
		select(select(uv.x, 1.0 - uv.x, dir.x < 0.0), uv.y, dir.y > 0.0),
		1.0 - uv.y,
		dir.y < 0.0
	);
	let edge = q * (1.0 + f);
	let m = 1.0 - smoothstep(edge - f, edge, coord);
	return mix(a, b, m);
}
`
	case transIris:
		// params0 = (feather, 0, 0, 0)
		return `
fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	let a = sampleFrom(uv);
	let b = sampleTo(uv);
	let aspect = u.size.x / max(u.size.y, 1.0);
	let d = (uv - vec2<f32>(0.5)) * vec2<f32>(aspect, 1.0);
	let dist = length(d);
	let maxR = length(vec2<f32>(0.5 * aspect, 0.5));
	let f = max(u.params0.x, 0.0001) * maxR;
	let r = q * (maxR + f);
	let m = 1.0 - smoothstep(r - f, r, dist);
	return mix(a, b, m);
}
`
	case transBlinds:
		// params0 = (dx, dy, count, feather)
		return `
fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	let a = sampleFrom(uv);
	let b = sampleTo(uv);
	let dir = u.params0.xy;
	let count = max(u.params0.z, 1.0);
	let f = max(u.params0.w, 0.001);
	let coord = select(
		select(select(uv.x, 1.0 - uv.x, dir.x < 0.0), uv.y, dir.y > 0.0),
		1.0 - uv.y,
		dir.y < 0.0
	);
	let local = fract(coord * count);
	let edge = q * (1.0 + f);
	let m = 1.0 - smoothstep(edge - f, edge, local);
	return mix(a, b, m);
}
`
	case transWhipPan:
		// params0 = (dx, dy, 0, 0)
		return `
fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	let dir = u.params0.xy;
	let speed = sin(q * 3.14159265);
	let blurStep = dir * (speed * 0.035);
	var sum = vec4<f32>(0.0);
	for (var i = -4; i <= 4; i = i + 1) {
		let fi = f32(i) / 4.0;
		let suv = uv + blurStep * fi;
		let uFrom = suv - dir * q;
		let uTo = suv - dir * (q - 1.0);
		let cFrom = sampleFrom(uFrom);
		let cTo = sampleTo(uTo);
		let fromIn = uFrom.x >= 0.0 && uFrom.x <= 1.0 && uFrom.y >= 0.0 && uFrom.y <= 1.0;
		let c = select(cTo, cFrom, fromIn);
		sum = sum + c;
	}
	return sum / 9.0;
}
`
	case transZoomBlur:
		return `
fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	let strength = sin(q * 3.14159265) * 0.35;
	let toCenter = vec2<f32>(0.5) - uv;
	var sumA = vec4<f32>(0.0);
	var sumB = vec4<f32>(0.0);
	var total = 0.0;
	for (var i = 0; i < 12; i = i + 1) {
		let t = f32(i) / 11.0;
		let w = 1.0 - abs(t - 0.5) * 1.5;
		let off = toCenter * (t * strength);
		sumA = sumA + sampleFrom(uv + off * (1.0 + q * 0.5)) * w;
		sumB = sumB + sampleTo(uv - off * (1.0 + (1.0 - q) * 0.5)) * w;
		total = total + w;
	}
	let blend = smoothstep(0.25, 0.75, q);
	return mix(sumA / total, sumB / total, blend);
}
`
	case transDissolve:
		// params0 = (scale, softness, 0, 0)
		return `
fn hash21(p: vec2<f32>) -> f32 {
	var p3 = fract(vec3<f32>(p.x, p.y, p.x) * 0.1031);
	p3 = p3 + vec3<f32>(dot(p3, p3.yzx + vec3<f32>(33.33)));
	return fract((p3.x + p3.y) * p3.z);
}

fn valueNoise(uv: vec2<f32>) -> f32 {
	let i = floor(uv);
	let f = fract(uv);
	let u = f * f * (3.0 - 2.0 * f);
	let a = hash21(i);
	let b = hash21(i + vec2<f32>(1.0, 0.0));
	let c = hash21(i + vec2<f32>(0.0, 1.0));
	let d = hash21(i + vec2<f32>(1.0, 1.0));
	return mix(mix(a, b, u.x), mix(c, d, u.x), u.y);
}

fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	let a = sampleFrom(uv);
	let b = sampleTo(uv);
	let aspect = u.size.x / max(u.size.y, 1.0);
	let sc = max(u.params0.x, 1.0);
	let soft = max(u.params0.y, 0.001);
	let puv = uv * vec2<f32>(aspect, 1.0) * sc;
	let n = valueNoise(puv) * 0.65 + valueNoise(puv * 2.13) * 0.35;
	let edge = q * (1.0 + soft);
	let m = 1.0 - smoothstep(edge - soft, edge, n);
	return mix(a, b, m);
}
`
	case transRipple:
		// params0 = (amplitude, frequency, 0, 0)
		return `
fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	let aspect = u.size.x / max(u.size.y, 1.0);
	let dir = uv - vec2<f32>(0.5);
	let d = length(dir * vec2<f32>(aspect, 1.0));
	let amp = u.params0.x;
	let freq = u.params0.y;
	let wave = sin(d * freq - q * 18.0) * amp * sin(q * 3.14159265);
	let offset = normalize(dir + vec2<f32>(1e-5)) * wave;
	let a = sampleFrom(uv + offset);
	let b = sampleTo(uv - offset * 0.5);
	let m = smoothstep(0.0, 1.0, q);
	return mix(a, b, m);
}
`
	case transSwirl:
		// params0 = (rotations, 0, 0, 0)
		return `
fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	let aspect = u.size.x / max(u.size.y, 1.0);
	var d = (uv - vec2<f32>(0.5)) * vec2<f32>(aspect, 1.0);
	let r = length(d);
	let radius = max(0.5 * aspect, 0.5) * 1.2;
	let factor = max(1.0 - r / radius, 0.0);
	let angle = factor * factor * sin(q * 3.14159265) * u.params0.x * 6.2831853;
	let cs = cos(angle);
	let sn = sin(angle);
	let rot = vec2<f32>(d.x * cs - d.y * sn, d.x * sn + d.y * cs) / vec2<f32>(aspect, 1.0) + vec2<f32>(0.5);
	let a = sampleFrom(rot);
	let b = sampleTo(rot);
	return mix(a, b, smoothstep(0.15, 0.85, q));
}
`
	case transGlitch:
		// params0 = (intensity, 0, 0, 0)
		return `
fn hash11(x: f32) -> f32 {
	return fract(sin(x * 127.1 + 311.7) * 43758.5453123);
}

fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	let burst = sin(q * 3.14159265) * u.params0.x;
	let band = floor(uv.y * 24.0);
	let stepT = floor(q * 16.0);
	let rnd = hash11(band + stepT * 37.0) - 0.5;
	let shiftX = rnd * 0.16 * burst;
	let rgbSplit = 0.025 * burst;
	let uvBase = vec2<f32>(uv.x + shiftX, uv.y);

	let aR = sampleFrom(uvBase + vec2<f32>(rgbSplit, 0.0)).r;
	let aC = sampleFrom(uvBase);
	let aB = sampleFrom(uvBase - vec2<f32>(rgbSplit, 0.0)).b;
	let fromCol = vec4<f32>(aR, aC.g, aB, aC.a);

	let bR = sampleTo(uvBase - vec2<f32>(rgbSplit, 0.0)).r;
	let bC = sampleTo(uvBase);
	let bB = sampleTo(uvBase + vec2<f32>(rgbSplit, 0.0)).b;
	let toCol = vec4<f32>(bR, bC.g, bB, bC.a);

	let blockRnd = hash11(floor(uv.y * 12.0) * 19.0 + stepT * 7.0);
	let pickTo = select(0.0, 1.0, q + (blockRnd - 0.5) * 0.35 * burst > 0.5);
	return mix(fromCol, toCol, pickTo);
}
`
	case transPixelate:
		// params0 = (maxBlockPx, 0, 0, 0)
		return `
fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let q = clamp(p, 0.0, 1.0);
	let maxBlock = max(u.params0.x, 1.0);
	let k = sin(q * 3.14159265);
	let block = 1.0 + k * k * (maxBlock - 1.0);
	let cells = max(u.size / block, vec2<f32>(1.0));
	let puv = (floor(uv * cells) + vec2<f32>(0.5)) / cells;
	let a = sampleFrom(puv);
	let b = sampleTo(puv);
	return mix(a, b, smoothstep(0.4, 0.6, q));
}
`
	default:
		return ""
	}
}

// 3D matrix helpers for Flip, Cube, and Doorway transitions.
// Column-major 4x4 matrices matching CSS matrix3d / core.Matrix3D,
// with X right, Y down, and Z pointing toward the viewer.

func mat3DIdentity() core.Matrix3D {
	return core.Matrix3D{
		1, 0, 0, 0,
		0, 1, 0, 0,
		0, 0, 1, 0,
		0, 0, 0, 1,
	}
}

func mat3DTranslate(x, y, z float64) core.Matrix3D {
	return core.Matrix3D{
		1, 0, 0, 0,
		0, 1, 0, 0,
		0, 0, 1, 0,
		x, y, z, 1,
	}
}

func mat3DScale(sx, sy, sz float64) core.Matrix3D {
	return core.Matrix3D{
		sx, 0, 0, 0,
		0, sy, 0, 0,
		0, 0, sz, 0,
		0, 0, 0, 1,
	}
}

func mat3DRotateX(rad float64) core.Matrix3D {
	c, s := math.Cos(rad), math.Sin(rad)
	return core.Matrix3D{
		1, 0, 0, 0,
		0, c, s, 0,
		0, -s, c, 0,
		0, 0, 0, 1,
	}
}

func mat3DRotateY(rad float64) core.Matrix3D {
	c, s := math.Cos(rad), math.Sin(rad)
	return core.Matrix3D{
		c, 0, -s, 0,
		0, 1, 0, 0,
		s, 0, c, 0,
		0, 0, 0, 1,
	}
}

func mat3DPerspective(d float64) core.Matrix3D {
	return core.Matrix3D{
		1, 0, 0, 0,
		0, 1, 0, 0,
		0, 0, 1, -1 / d,
		0, 0, 0, 1,
	}
}

func projectSubQuad(
	x0, y0, x1, y1 float64,
	uvMin, uvMax [2]float32,
	m3d core.Matrix3D,
	stM matrix,
	scale, frameW, frameH float64,
	backfaceHidden bool,
	isTo bool,
	shade, alpha float32,
) (trans3DQuad, bool) {
	px2d := matrix{scale, 0, 0, scale, 0, 0}.mul(stM)
	mpx := core.Matrix3D{
		px2d[0], px2d[1], 0, 0,
		px2d[2], px2d[3], 0, 0,
		0, 0, 1, 0,
		px2d[4], px2d[5], 0, 1,
	}
	m := mpx.Mul(m3d)

	corners := [4][2]float64{
		{x0, y0},
		{x1, y0},
		{x1, y1},
		{x0, y1},
	}
	var clip [4][4]float32
	var screen [4][2]float64
	for i, pt := range corners {
		lx, ly := pt[0], pt[1]
		px := m[0]*lx + m[4]*ly + m[12]
		py := m[1]*lx + m[5]*ly + m[13]
		pw := m[3]*lx + m[7]*ly + m[15]
		if pw <= 1e-4 {
			return trans3DQuad{}, false
		}
		screen[i] = [2]float64{px / pw, py / pw}
		clip[i] = [4]float32{
			float32(2*px/frameW - pw),
			float32(pw - 2*py/frameH),
			0,
			float32(pw),
		}
	}
	if backfaceHidden {
		cross := (screen[1][0]-screen[0][0])*(screen[2][1]-screen[0][1]) -
			(screen[1][1]-screen[0][1])*(screen[2][0]-screen[0][0])
		if cross <= 0 {
			return trans3DQuad{}, false
		}
	}
	s := shade * alpha
	return trans3DQuad{
		isTo:  isTo,
		clip:  clip,
		uvMin: uvMin,
		uvMax: uvMax,
		tint:  [4]float32{s, s, s, alpha},
	}, true
}

// planTransition3D computes the ordered 3D quads (back-to-front) for Flip,
// Cube, and Doorway transitions.
func planTransition3D(
	e *transitionEffect,
	w, h float64,
	stM matrix,
	alpha float32,
	scale, frameW, frameH float64,
) []trans3DQuad {
	q := min(max(float64(e.progress), 0), 1)
	cx, cy := w/2, h/2
	persp := max(w, h) * 2.0
	toCenter := mat3DTranslate(cx, cy, 0).Mul(mat3DPerspective(persp))
	fromCenter := mat3DTranslate(-cx, -cy, 0)

	var quads []trans3DQuad
	fullMin, fullMax := [2]float32{0, 0}, [2]float32{1, 1}

	switch e.kind {
	case transFlip:
		horizontal := e.edge == FromLeft || e.edge == FromRight
		sign := 1.0
		if e.edge == FromRight || e.edge == FromTop {
			sign = -1.0
		}
		var angle float64
		var isTo bool
		if q < 0.5 {
			angle = sign * q * math.Pi
			isTo = false
		} else {
			angle = sign * (q - 1.0) * math.Pi
			isTo = true
		}
		var rot core.Matrix3D
		if horizontal {
			rot = mat3DRotateY(angle)
		} else {
			rot = mat3DRotateX(angle)
		}
		m := toCenter.Mul(rot).Mul(fromCenter)
		shade := float32(0.75 + 0.25*math.Abs(math.Cos(angle)))
		if qd, ok := projectSubQuad(0, 0, w, h, fullMin, fullMax, m, stM, scale, frameW, frameH, true, isTo, shade, alpha); ok {
			quads = append(quads, qd)
		}

	case transCube:
		horizontal := e.edge == FromLeft || e.edge == FromRight
		half := w / 2
		if !horizontal {
			half = h / 2
		}
		sign := 1.0
		if e.edge == FromRight || e.edge == FromTop {
			sign = -1.0
		}
		aFrom := sign * q * (math.Pi / 2)
		aTo := aFrom - sign*(math.Pi/2)

		makeFace := func(angle float64, isTo bool) (trans3DQuad, bool) {
			var rot core.Matrix3D
			if horizontal {
				rot = mat3DRotateY(angle)
			} else {
				rot = mat3DRotateX(angle)
			}
			// Pivot at z = -half so the front face sits cleanly on z = 0 at 0 deg.
			m := toCenter.
				Mul(mat3DTranslate(0, 0, -half)).
				Mul(rot).
				Mul(mat3DTranslate(0, 0, half)).
				Mul(fromCenter)
			shade := float32(0.65 + 0.35*max(math.Cos(angle), 0))
			return projectSubQuad(0, 0, w, h, fullMin, fullMax, m, stM, scale, frameW, frameH, true, isTo, shade, alpha)
		}
		// Draw the farther face first (the one at a larger angle from 0).
		if q < 0.5 {
			if qd, ok := makeFace(aTo, true); ok {
				quads = append(quads, qd)
			}
			if qd, ok := makeFace(aFrom, false); ok {
				quads = append(quads, qd)
			}
		} else {
			if qd, ok := makeFace(aFrom, false); ok {
				quads = append(quads, qd)
			}
			if qd, ok := makeFace(aTo, true); ok {
				quads = append(quads, qd)
			}
		}

	case transDoorway:
		// Entering scene scales up from behind as the leaving scene splits open like double doors.
		sc := 0.72 + 0.28*q
		mTo := mat3DTranslate(cx, cy, 0).Mul(mat3DScale(sc, sc, 1)).Mul(fromCenter)
		toAlpha := alpha * float32(min(q*1.6, 1))
		if qd, ok := projectSubQuad(0, 0, w, h, fullMin, fullMax, mTo, stM, scale, frameW, frameH, false, true, 1, toAlpha); ok {
			quads = append(quads, qd)
		}
		openAngle := q * (math.Pi * 0.52)
		doorShade := float32(0.7 + 0.3*max(math.Cos(openAngle), 0))
		doorAlpha := alpha * float32(min((1-q)*2.5, 1))
		// Left door hinged on x = 0, swinging outward/away.
		mLeft := mat3DTranslate(0, cy, 0).
			Mul(mat3DPerspective(persp)).
			Mul(mat3DRotateY(openAngle)).
			Mul(mat3DTranslate(0, -cy, 0))
		if qd, ok := projectSubQuad(0, 0, cx, h, [2]float32{0, 0}, [2]float32{0.5, 1}, mLeft, stM, scale, frameW, frameH, false, false, doorShade, doorAlpha); ok {
			quads = append(quads, qd)
		}
		// Right door hinged on x = w, swinging symmetrically.
		mRight := mat3DTranslate(w, cy, 0).
			Mul(mat3DPerspective(persp)).
			Mul(mat3DRotateY(-openAngle)).
			Mul(mat3DTranslate(-w, -cy, 0))
		if qd, ok := projectSubQuad(cx, 0, w, h, [2]float32{0.5, 0}, [2]float32{1, 1}, mRight, stM, scale, frameW, frameH, false, false, doorShade, doorAlpha); ok {
			quads = append(quads, qd)
		}
	}
	return quads
}
