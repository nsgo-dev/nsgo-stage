package motion

import (
	"image"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// groupShader is what a shader of layers does, in the order of its fields.
// Each of the few combinations a film uses is a shader of its own, as the
// software renderer pays for every operation of every pixel.
type groupShader struct {
	filters bool
	// bright keeps what is brighter than the threshold.
	bright bool
	// light turns the layer into the light of its glow.
	light  bool
	shadow bool
	mask   bool
	// luminance reads the mask's luminance rather than its alpha.
	luminance bool
	blend     core.CompositeOp
}

// groupBlends are the blend modes whose result no blend state of a GPU gives:
// each defines mixed, of the layer's color s and that behind it b.
var groupBlends = map[core.CompositeOp]string{
	core.CompositeMultiply:   `fn mixed(s: vec3<f32>, b: vec3<f32>) -> vec3<f32> { return s * b; }`,
	core.CompositeDarken:     `fn mixed(s: vec3<f32>, b: vec3<f32>) -> vec3<f32> { return min(s, b); }`,
	core.CompositeLighten:    `fn mixed(s: vec3<f32>, b: vec3<f32>) -> vec3<f32> { return max(s, b); }`,
	core.CompositeDifference: `fn mixed(s: vec3<f32>, b: vec3<f32>) -> vec3<f32> { return abs(s - b); }`,
	core.CompositeExclusion:  `fn mixed(s: vec3<f32>, b: vec3<f32>) -> vec3<f32> { return s + b - 2.0 * s * b; }`,
	core.CompositeOverlay:    perChannel(`return hard(b, s);`),
	core.CompositeHardLight:  perChannel(`return hard(s, b);`),
	core.CompositeColorDodge: perChannel(`
	if (b <= 0.0) { return 0.0; }
	if (s >= 1.0) { return 1.0; }
	return min(b / (1.0 - s), 1.0);`),
	core.CompositeColorBurn: perChannel(`
	if (b >= 1.0) { return 1.0; }
	if (s <= 0.0) { return 0.0; }
	return 1.0 - min((1.0 - b) / s, 1.0);`),
	core.CompositeSoftLight: perChannel(`
	if (s <= 0.5) { return b - (1.0 - 2.0 * s) * b * (1.0 - b); }
	var d = sqrt(b);
	if (b <= 0.25) { d = ((16.0 * b - 12.0) * b + 4.0) * b; }
	return b + (2.0 * s - 1.0) * (d - b);`),
	core.CompositeHue:        hslWGSL + `fn mixed(s: vec3<f32>, b: vec3<f32>) -> vec3<f32> { return withLum(withSat(s, sat(b)), lum(b)); }`,
	core.CompositeSaturation: hslWGSL + `fn mixed(s: vec3<f32>, b: vec3<f32>) -> vec3<f32> { return withLum(withSat(b, sat(s)), lum(b)); }`,
	core.CompositeColor:      hslWGSL + `fn mixed(s: vec3<f32>, b: vec3<f32>) -> vec3<f32> { return withLum(s, lum(b)); }`,
	core.CompositeLuminosity: hslWGSL + `fn mixed(s: vec3<f32>, b: vec3<f32>) -> vec3<f32> { return withLum(b, lum(s)); }`,
}

func perChannel(body string) string {
	return `
fn hard(s: f32, b: f32) -> f32 {
	if (s <= 0.5) { return 2.0 * s * b; }
	return 1.0 - 2.0 * (1.0 - s) * (1.0 - b);
}
fn channel(s: f32, b: f32) -> f32 {` + body + `
}
fn mixed(s: vec3<f32>, b: vec3<f32>) -> vec3<f32> {
	return vec3<f32>(channel(s.r, b.r), channel(s.g, b.g), channel(s.b, b.b));
}
`
}

// hslWGSL are the functions of the W3C's non-separable blend modes.
const hslWGSL = `
fn lum(c: vec3<f32>) -> f32 { return 0.3 * c.r + 0.59 * c.g + 0.11 * c.b; }
fn sat(c: vec3<f32>) -> f32 { return max(max(c.r, c.g), c.b) - min(min(c.r, c.g), c.b); }
fn withLum(c: vec3<f32>, l: f32) -> vec3<f32> {
	var o = c + vec3<f32>(l - lum(c));
	let n = min(min(o.r, o.g), o.b);
	let x = max(max(o.r, o.g), o.b);
	if (n < 0.0) { o = vec3<f32>(l) + (o - vec3<f32>(l)) * (l / (l - n)); }
	if (x > 1.0) { o = vec3<f32>(l) + (o - vec3<f32>(l)) * ((1.0 - l) / (x - l)); }
	return o;
}
fn withSat(c: vec3<f32>, s: f32) -> vec3<f32> {
	let n = min(min(c.r, c.g), c.b);
	let d = sat(c);
	if (d <= 0.0) { return vec3<f32>(0.0); }
	return (c - vec3<f32>(n)) * (s / d);
}
`

// groupUniforms is how many floats the shader of a layer reads: its color
// matrix by rows and bias, then shadow, places, gain and light.
const groupUniforms = 9 * 4

func (k groupShader) wgsl() string {
	var b strings.Builder
	b.WriteString(`
@group(0) @binding(0) var layer: texture_2d<f32>;
@group(0) @binding(1) var shadow: texture_2d<f32>;
@group(0) @binding(2) var mask: texture_2d<f32>;
@group(0) @binding(3) var under: texture_2d<f32>;
@group(0) @binding(4) var samp: sampler;

struct Look {
	m0: vec4<f32>,
	m1: vec4<f32>,
	m2: vec4<f32>,
	m3: vec4<f32>,
	bias: vec4<f32>,
	shadow: vec4<f32>, // premultiplied
	at: vec4<f32>,     // the shadow's offset in UV, the glow's threshold
	gain: vec4<f32>,
	light: vec4<f32>,  // premultiplied
}
@group(0) @binding(5) var<uniform> u: Look;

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
`)
	b.WriteString(groupBlends[k.blend])
	b.WriteString(`
@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	var c = textureSample(layer, samp, in.uv);
`)
	if k.filters {
		b.WriteString(`
	let straight = vec4<f32>(c.rgb / max(c.a, 1e-5), c.a);
	let a = clamp(dot(u.m3, straight) + u.bias.w, 0.0, 1.0);
	let rgb = vec3<f32>(dot(u.m0, straight), dot(u.m1, straight), dot(u.m2, straight)) + u.bias.xyz;
	c = vec4<f32>(clamp(rgb, vec3<f32>(0.0), vec3<f32>(1.0)) * a, a);
`)
	}
	if k.bright {
		b.WriteString(`
	let bright = dot(c.rgb, vec3<f32>(0.2126, 0.7152, 0.0722)) / max(c.a, 1e-5);
	let ramp = clamp((bright / u.at.z - 0.8) * 5.0, 0.0, 1.0);
	c = c * (ramp * ramp * (3.0 - 2.0 * ramp));
`)
	}
	if k.light {
		b.WriteString("	c = min(c * u.gain.x + u.light * c.a, vec4<f32>(1.0));\n")
	}
	if k.shadow {
		b.WriteString("	c = c + u.shadow * (textureSample(shadow, samp, in.uv - u.at.xy).a * (1.0 - c.a));\n")
	}
	switch {
	case k.luminance:
		b.WriteString("	c = c * dot(textureSample(mask, samp, in.uv).rgb, vec3<f32>(0.2126, 0.7152, 0.0722));\n")
	case k.mask:
		b.WriteString("	c = c * textureSample(mask, samp, in.uv).a;\n")
	}
	b.WriteString("	c = c * in.tint;\n")
	if groupBlends[k.blend] != "" {
		// As source-over, where what is behind shows the mix of both.
		b.WriteString(`
	let b = textureSample(under, samp, in.uv);
	let s = min(c.rgb / max(c.a, 1e-5), vec3<f32>(1.0));
	let below = min(b.rgb / max(b.a, 1e-5), vec3<f32>(1.0));
	c = vec4<f32>(c.rgb * (1.0 - b.a) + mixed(s, below) * (c.a * b.a), c.a);
`)
	}
	b.WriteString("	return c;\n}\n")
	return b.String()
}

// groupPipe returns the pipeline of k.
func (c *compositor) groupPipe(k groupShader) (*gpu.Pipeline, error) {
	if p := c.groupPipes[k]; p != nil {
		return p, nil
	}
	if c.groupLay == nil {
		var entries []gpu.BindGroupLayoutEntry
		for i, t := range []gpu.BindingType{gpu.BindingTexture, gpu.BindingTexture, gpu.BindingTexture, gpu.BindingTexture, gpu.BindingSampler, gpu.BindingUniform} {
			entries = append(entries, gpu.BindGroupLayoutEntry{Binding: uint32(i), Visibility: gpu.StageFragment, Type: t})
		}
		lay, err := c.dev.CreateBindGroupLayout(nil, entries)
		if err != nil {
			return nil, err
		}
		c.groupLay, c.groupPipes = lay, map[groupShader]*gpu.Pipeline{}
	}
	mod, err := compileWGSLCached(k.wgsl())
	if err != nil {
		return nil, err
	}
	p, err := c.dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:  []*gpu.BindGroupLayout{c.groupLay},
		VertexBuffers: []gpu.VertexBufferLayout{{
			Stride: 10 * 4,
			Attributes: []gpu.VertexAttribute{
				{Location: 0, Format: gpu.VertexFloat32x4, Offset: 0},
				{Location: 1, Format: gpu.VertexFloat32x2, Offset: 4 * 4},
				{Location: 2, Format: gpu.VertexFloat32x4, Offset: 6 * 4},
			},
		}},
		Targets: []gpu.ColorTargetState{{Format: workFormat, Blend: gpuBlendState(k.blend)}},
	})
	if err != nil {
		return nil, err
	}
	c.groupPipes[k] = p
	return p, nil
}

// groupBind returns the bind group of a layer's textures, any but the first
// nil when its shader does not read it.
func (c *compositor) groupBind(texs [4]*surface, buf *gpu.Buffer) (*gpu.BindGroup, error) {
	k := bgCacheKey{layout: c.groupLay, buf: buf}
	entries := make([]gpu.BindGroupEntry, 0, 6)
	for i, t := range texs {
		if t == nil {
			t = texs[0]
		}
		k.tex[i] = t.rt.Color
		entries = append(entries, gpu.BindGroupEntry{Binding: uint32(i), Texture: k.tex[i]})
	}
	if bg := c.bgCache[k]; bg != nil {
		return bg, nil
	}
	bg, err := c.dev.CreateBindGroup(nil, c.groupLay, append(entries,
		gpu.BindGroupEntry{Binding: 4, Sampler: c.linear}, gpu.BindGroupEntry{Binding: 5, Buffer: buf}))
	if err != nil {
		return nil, err
	}
	c.bgCache[k] = bg
	return bg, nil
}

// drawGroup composites the layer s holds onto target. behind is what lies
// under target.
func (c *compositor) drawGroup(enc *gpu.Encoder, sample int, runs *int, target *surface, s step, behind *backdrop, st *compositeState) error {
	g, look := s.group, s.group.look
	var held []*surface
	defer func() { c.release(held...) }()
	acquire := func() (*surface, error) {
		t, err := c.acquire(g.size)
		held = append(held, t)
		return t, err
	}
	blurred := func(src *surface, by gaussian) (*surface, error) {
		if by.none() {
			return src, nil
		}
		t, err := c.blur(enc, src, by, st)
		held = append(held, t)
		return t, err
	}
	onTarget := matrix{1, 0, 0, 1, float64(g.origin.X), float64(g.origin.Y)}

	layer, err := acquire()
	if err != nil {
		return err
	}
	if err := c.renderSteps(enc, sample, runs, layer, 0, g.steps, &backdrop{on: target, m: onTarget, behind: behind}, st); err != nil {
		return err
	}
	var mask, clip, shadow, under *surface
	for _, m := range []struct {
		steps []step
		on    **surface
	}{{g.mask, &mask}, {g.clip, &clip}} {
		if m.steps == nil {
			continue
		}
		if *m.on, err = acquire(); err != nil {
			return err
		}
		if err := c.renderSteps(enc, sample, runs, *m.on, 0, m.steps, nil, st); err != nil {
			return err
		}
	}
	r, whole := s.box.pixels(image.Rectangle{Max: target.size}), image.Rectangle{Max: g.size}
	// Grain is the frame's, which no lens blurs.
	var grain *gradeLook
	if k := look.grade; k != nil && k.shader.grain && !look.lens.none() {
		rest, only := *k, *k
		rest.shader.grain, only.shader = false, gradeShader{grain: true}
		look.grade, grain = &rest, &only
		if rest.shader == (gradeShader{}) {
			look.grade = nil
		}
	}
	// What only blurs twice blurs once.
	focused := !look.lens.none() && mask == nil && look.grade == nil && !look.hasColor && !(look.glows && look.threshold > 0)
	by := look.blur
	if focused {
		by = by.add(look.lens)
	}
	shown, err := blurred(layer, by)
	if err != nil {
		return err
	}
	if k := look.grade; k != nil {
		if mask == nil && look.shadow[3] == 0 && !look.glows && look.lens.none() && groupBlends[s.blend] == "" {
			// Nothing comes after it.
			if s.hasScissor {
				x, y := int(s.scissor[0]), int(s.scissor[1])
				r = r.Intersect(image.Rect(x, y, x+int(s.scissor[2]), y+int(s.scissor[3])))
			}
			if r.Empty() {
				return nil
			}
			return c.drawGrade(enc, target, gpu.LoadLoad, r, shown, whole.Add(g.origin), k, s.blend, g.alpha, st)
		}
		graded, err := acquire()
		if err != nil {
			return err
		}
		if err := c.drawGrade(enc, graded, gpu.LoadClear, whole, shown, whole, k, core.CompositeCopy, 1, st); err != nil {
			return err
		}
		// It did the filters too.
		shown, look.hasColor = graded, false
	}
	if look.shadow[3] > 0 {
		by := look.shadowBlur
		if mask == nil {
			by = by.add(look.lens)
		}
		if shadow, err = blurred(layer, by); err != nil {
			return err
		}
	}
	if groupBlends[s.blend] != "" {
		if under, err = acquire(); err != nil {
			return err
		}
		if err := c.drawBackdrop(enc, under, &backdrop{on: target, m: onTarget}, st); err != nil {
			return err
		}
	}

	m := look.colorMat
	uniforms := make([]float32, 0, groupUniforms)
	uniforms = append(append(uniforms, m.m[:]...), m.bias[:]...)
	uniforms = append(uniforms, look.shadow[:]...)
	uniforms = append(uniforms, float32(look.shadowAt[0]/float64(g.size.X)), float32(look.shadowAt[1]/float64(g.size.Y)), look.threshold, 0,
		look.gain, 0, 0, 0)
	uniforms = append(uniforms, look.light[:]...)
	buf, err := c.uniformBuf(&c.groupBufs, st.groupIdx, uniforms)
	if err != nil {
		return err
	}
	st.groupIdx++
	// draw draws texs through k on what of dst r covers, uv apart from its
	// corner.
	draw := func(dst *surface, load gpu.LoadOp, r image.Rectangle, corner image.Point, k groupShader, alpha float32, texs [4]*surface) error {
		var pipe *gpu.Pipeline
		var bind *gpu.BindGroup
		var err error
		if (k == groupShader{blend: k.blend}) && groupBlends[k.blend] == "" {
			pipe, err = c.layerPipeFor(k.blend)
			if err == nil {
				bind, err = c.cachedTexBG(texs[0].rt.Color)
			}
		} else if pipe, err = c.groupPipe(k); err == nil {
			bind, err = c.groupBind(texs, buf)
		}
		if err != nil {
			return err
		}
		uv := func(p image.Point) [2]float32 {
			p = p.Sub(corner)
			return [2]float32{float32(float64(p.X) / float64(g.size.X)), float32(float64(p.Y) / float64(g.size.Y))}
		}
		place := matrix{float64(r.Dx()), 0, 0, float64(r.Dy()), float64(r.Min.X), float64(r.Min.Y)}
		verts, err := c.pooledVerts(&c.subVerts, st.vertIdx, dst.quadRect(nil, place, uv(r.Min), uv(r.Max), [4]float32{alpha, alpha, alpha, alpha}), 10)
		if err != nil {
			return err
		}
		st.vertIdx++
		p := dst.pass(enc, load)
		if s.hasScissor && dst == target {
			p.SetScissor(s.scissor[0], s.scissor[1], s.scissor[2], s.scissor[3])
		}
		p.SetPipeline(pipe)
		p.SetVertexBuffer(0, verts, 0)
		p.SetBindGroup(0, bind)
		p.Draw(6, 0)
		p.End()
		return nil
	}
	if r.Empty() {
		return nil
	}
	masked := groupShader{mask: mask != nil, luminance: mask != nil && g.luminance}
	k := masked
	k.filters, k.shadow, k.blend = look.hasColor, shadow != nil, s.blend
	// through returns what k draws of texs, blurred by the lens.
	through := func(k groupShader, texs [4]*surface) (*surface, error) {
		t, err := acquire()
		if err != nil {
			return nil, err
		}
		if err := draw(t, gpu.LoadClear, whole, image.Point{}, k, 1, texs); err != nil {
			return nil, err
		}
		return blurred(t, look.lens)
	}
	// final is shown with all but its shadow done to it.
	final := shown
	if !look.lens.none() {
		if !focused {
			all := masked
			all.filters = look.hasColor
			if final, err = through(all, [4]*surface{shown, nil, mask}); err != nil {
				return err
			}
		}
		if grain != nil {
			t, err := acquire()
			if err != nil {
				return err
			}
			if err := c.drawGrade(enc, t, gpu.LoadClear, whole, final, whole, grain, core.CompositeCopy, 1, st); err != nil {
				return err
			}
			final = t
		}
		k = groupShader{shadow: shadow != nil, mask: clip != nil, blend: s.blend}
		if shadow != nil && mask != nil {
			// The mask hides the shadow before the lens blurs it.
			none, err := acquire()
			if err != nil {
				return err
			}
			none.pass(enc, gpu.LoadClear).End()
			cast := masked
			cast.shadow = true
			under, err := through(cast, [4]*surface{none, shadow, mask})
			if err != nil {
				return err
			}
			both, err := acquire()
			if err != nil {
				return err
			}
			for i, t := range []*surface{under, final} {
				if err := draw(both, [2]gpu.LoadOp{gpu.LoadClear, gpu.LoadLoad}[i], whole, image.Point{}, groupShader{}, 1, [4]*surface{t}); err != nil {
					return err
				}
			}
			final, k.shadow = both, false
		}
	}
	last := mask
	if !look.lens.none() {
		last = clip
	}
	if err := draw(target, gpu.LoadLoad, r, g.origin, k, g.alpha, [4]*surface{final, shadow, last, under}); err != nil {
		return err
	}
	if !look.glows {
		return nil
	}
	// All of a layer in its own colors glows as the layer blurred once more.
	light, by := layer, look.blur.add(look.glowBlur)
	if look.grade != nil {
		light, by = shown, look.glowBlur
	}
	if look.threshold > 0 || look.hasColor {
		if light, err = acquire(); err != nil {
			return err
		}
		by = look.glowBlur
		k := groupShader{filters: look.hasColor, bright: look.threshold > 0}
		if err := draw(light, gpu.LoadClear, whole, image.Point{}, k, 1, [4]*surface{shown}); err != nil {
			return err
		}
	}
	if mask == nil {
		by = by.add(look.lens)
	}
	if light, err = blurred(light, by); err != nil {
		return err
	}
	k = masked
	k.light = true
	if !look.lens.none() {
		if mask != nil {
			if light, err = through(k, [4]*surface{light, nil, mask}); err != nil {
				return err
			}
			k = groupShader{}
		}
		k.mask = clip != nil
	}
	k.blend = core.CompositeScreen
	return draw(target, gpu.LoadLoad, r, g.origin, k, g.alpha, [4]*surface{light, nil, last, nil})
}
