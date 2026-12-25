package motion

import (
	"encoding/binary"
	"fmt"
	"image"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// gradeShader is what a shader of a grade does, in order. As with groupShader,
// each combination is a shader of its own.
type gradeShader struct {
	filters, light, gamma, mix bool
	// luts is how many tables it mixes, those of cubes 3D.
	luts            int
	cubes           [maxTables]bool
	vignette, grain bool
	// stretch draws a layer of fewer pixels than it covers, as blur returns.
	stretch bool
	// blend is how its result is drawn on what is there.
	blend core.CompositeOp
}

// tableWidth is the width of the texture of a LUT, whose colors follow each
// other row by row. A 2D texture read by texel, rather than a 3D one, gives
// every device the same tetrahedral interpolation, on its own arithmetic
// rather than on its filter's few bits.
const tableWidth = 4096

// gradeUniforms is how many floats the shader of a grade reads.
const gradeUniforms = (18 + 2*maxTables) * 4

func (k gradeShader) wgsl() string {
	var b strings.Builder
	b.WriteString(`
@group(0) @binding(0) var layer: texture_2d<f32>;
@group(0) @binding(1) var grain: texture_2d<f32>;
`)
	for i := range k.luts {
		fmt.Fprintf(&b, "@group(0) @binding(%d) var lut%d: texture_2d<f32>;\n", 3+i, i)
	}
	b.WriteString(`
struct Look {
	at: vec4<f32>,   // the layer's corner on the target, alpha
	specks: vec4<f32>, // where the grain begins, its strength
	// The last of each is how many pixels the layer has for one covered.
	f0: vec4<f32>,   // filters, by rows
	f1: vec4<f32>,
	f2: vec4<f32>,
	f3: vec4<f32>,
	fb: vec4<f32>,
	l0: vec4<f32>,   // light, by rows
	l1: vec4<f32>,
	l2: vec4<f32>,
	slope: vec4<f32>,
	offset: vec4<f32>,
	power: vec4<f32>,
	m0: vec4<f32>,   // mix, by rows with its bias
	m1: vec4<f32>,
	m2: vec4<f32>,
	v0: vec4<f32>,   // vignette, by rows, with its strength and start
	v1: vec4<f32>,
`)
	for i := range maxTables {
		// A table's domain from lo to hi, its size and its share.
		fmt.Fprintf(&b, "\tlo%d: vec4<f32>,\n\thi%d: vec4<f32>,\n", i, i)
	}
	b.WriteString(`}
@group(0) @binding(2) var<uniform> u: Look;

@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	let p = vec2<f32>(f32((i << 1u) & 2u), f32(i & 2u));
	return vec4<f32>(p * 2.0 - 1.0, 0.0, 1.0);
}
`)
	if k.light || k.vignette {
		// IEC 61966-2-1, mirrored below 0.
		b.WriteString(`
fn decode(c: vec3<f32>) -> vec3<f32> {
	let a = abs(c);
	return select(sign(c) * pow((a + 0.055) / 1.055, vec3<f32>(2.4)), c / 12.92, a <= vec3<f32>(0.04045));
}
fn encode(c: vec3<f32>) -> vec3<f32> {
	let a = abs(c);
	return select(sign(c) * (1.055 * pow(a, vec3<f32>(1.0 / 2.4)) - 0.055), c * 12.92, a <= vec3<f32>(0.0031308));
}
`)
	}
	for i := range k.luts {
		fmt.Fprintf(&b, "\nfn color%[1]d(i: i32) -> vec3<f32> { return textureLoad(lut%[1]d, vec2<i32>(i %% %[2]d, i / %[2]d), 0).rgb; }\n", i, tableWidth)
		body := curveWGSL
		if k.cubes[i] {
			body = cubeWGSL
		}
		b.WriteString(strings.ReplaceAll(body, "#", fmt.Sprint(i)))
	}
	b.WriteString(`
@fragment
fn fs_main(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
	let at = pos.xy - u.at.xy;
`)
	if k.stretch {
		b.WriteString(`
	let x = at * vec2<f32>(u.at.w, u.specks.w) - 0.5;
	let i = vec2<i32>(floor(x));
	let f = x - floor(x);
	let end = vec2<i32>(textureDimensions(layer)) - 1;
	let p0 = clamp(i, vec2<i32>(0), end);
	let p1 = clamp(i + 1, vec2<i32>(0), end);
	let layered = mix(mix(textureLoad(layer, p0, 0), textureLoad(layer, vec2<i32>(p1.x, p0.y), 0), f.x),
		mix(textureLoad(layer, vec2<i32>(p0.x, p1.y), 0), textureLoad(layer, p1, 0), f.x), f.y);
`)
	} else {
		b.WriteString("	let layered = textureLoad(layer, vec2<i32>(at), 0);\n")
	}
	b.WriteString(`	var a = layered.a;
	if (a <= 0.0) { return vec4<f32>(0.0); }
	let premultiplied = clamp(layered.rgb, vec3<f32>(0.0), vec3<f32>(a));
	let straight = min(premultiplied / a, vec3<f32>(1.0));
	var c = straight;
`)
	if k.filters {
		b.WriteString(`
	let s = vec4<f32>(c, a);
	c = clamp(vec3<f32>(dot(u.f0, s), dot(u.f1, s), dot(u.f2, s)) + u.fb.xyz, vec3<f32>(0.0), vec3<f32>(1.0));
	a = clamp(dot(u.f3, s) + u.fb.w, 0.0, 1.0);
`)
	}
	if k.light {
		b.WriteString(`
	let l = decode(c);
	c = encode(vec3<f32>(dot(u.l0.xyz, l), dot(u.l1.xyz, l), dot(u.l2.xyz, l)));
`)
	}
	if k.gamma {
		b.WriteString(`
	let g = c * u.slope.xyz + u.offset.xyz;
	c = sign(g) * pow(max(abs(g), vec3<f32>(1e-6)), u.power.xyz);
`)
	}
	if k.mix {
		b.WriteString(`
	let m = vec4<f32>(c, 1.0);
	c = vec3<f32>(dot(u.m0, m), dot(u.m1, m), dot(u.m2, m));
`)
	}
	if k.luts > 0 {
		b.WriteString("	let before = c;\n")
		for i := range k.luts {
			fmt.Fprintf(&b, "	c += (looked%[1]d(before) - before) * u.hi%[1]d.w;\n", i)
		}
	}
	b.WriteString("	c = clamp(c, vec3<f32>(0.0), vec3<f32>(1.0));\n")
	if k.vignette {
		b.WriteString(`
	let p = vec3<f32>(at, 1.0);
	let q = vec2<f32>(dot(u.v0.xyz, p), dot(u.v1.xyz, p));
	let t = clamp((sqrt(dot(q, q) * 0.5) - u.v1.w) / (1.0 - u.v1.w), 0.0, 1.0);
	c = encode(decode(c) * (1.0 - u.v0.w * t * t * (3.0 - 2.0 * t)));
`)
	}
	if k.grain {
		fmt.Fprintf(&b, `
	let speck = vec2<i32>(at + u.specks.xy);
	let specks = textureLoad(grain, speck %% %[1]d, 0);
	let quarter = (speck / %[1]d) %% 2;
`, grainSide)
		b.WriteString(`	var n = 0.0;
	if (quarter.y == 0) {
		if (quarter.x == 0) { n = specks.r; } else { n = specks.g; }
	} else {
		if (quarter.x == 0) { n = specks.b; } else { n = specks.a; }
	}
	c += sqrt(c * (1.0 - c)) * ((n - 128.0 / 255.0) * u.specks.z);
	c = clamp(c, vec3<f32>(0.0), vec3<f32>(1.0));
`)
	}
	if k.filters {
		b.WriteString("	return vec4<f32>(c * a, a) * u.at.z;\n}\n")
	} else {
		// Adding what changed leaves a color that did not exactly as it was,
		// where dividing by a and multiplying again may not.
		b.WriteString("	return vec4<f32>(premultiplied + (c - straight) * a, a) * u.at.z;\n}\n")
	}
	return b.String()
}

// cubeWGSL looks a color up in a 3D table by tetrahedral interpolation: of the
// cell around the color, the two corners on its gray diagonal and the two on
// the way between them past the color, along the axes in the order of how far
// it lies on each. Tables hold differences from their input.
const cubeWGSL = `
fn looked#(v: vec3<f32>) -> vec3<f32> {
	let c = clamp(v, u.lo#.xyz, u.hi#.xyz);
	let n = i32(u.lo#.w);
	let x = (c - u.lo#.xyz) / (u.hi#.xyz - u.lo#.xyz) * (u.lo#.w - 1.0);
	let cell = min(vec3<i32>(x), vec3<i32>(n - 2));
	let f = x - vec3<f32>(cell);
	let g = n;
	let b = n * n;
	let first = cell.x + cell.y * g + cell.z * b;
	var o = vec2<i32>(1, 1 + g);
	var w = f.xyz;
	if (f.x >= f.y) {
		if (f.y < f.z) {
			if (f.x >= f.z) { o.y = 1 + b; w = f.xzy; } else { o = vec2<i32>(b, 1 + b); w = f.zxy; }
		}
	} else if (f.x >= f.z) {
		o.x = g;
		w = f.yxz;
	} else if (f.y >= f.z) {
		o = vec2<i32>(g, g + b);
		w = f.yzx;
	} else {
		o = vec2<i32>(b, g + b);
		w = f.zyx;
	}
	return c + color#(first) * (1.0 - w.x) + color#(first + o.x) * (w.x - w.y) + color#(first + o.y) * (w.y - w.z) + color#(first + 1 + g + b) * w.z;
}
`

// curveWGSL looks each channel up in a 1D table by itself.
const curveWGSL = `
fn looked#(v: vec3<f32>) -> vec3<f32> {
	let c = clamp(v, u.lo#.xyz, u.hi#.xyz);
	let x = (c - u.lo#.xyz) / (u.hi#.xyz - u.lo#.xyz) * (u.lo#.w - 1.0);
	let i = min(vec3<i32>(x), vec3<i32>(i32(u.lo#.w) - 2));
	let f = x - vec3<f32>(i);
	let from = vec3<f32>(color#(i.x).r, color#(i.y).g, color#(i.z).b);
	let to = vec3<f32>(color#(i.x + 1).r, color#(i.y + 1).g, color#(i.z + 1).b);
	return c + from * (1.0 - f) + to * f;
}
`

// gradePipe returns the pipeline of k and the layout of what it binds.
func (c *compositor) gradePipe(k gradeShader) (*gpu.Pipeline, *gpu.BindGroupLayout, error) {
	if c.gradePipes == nil {
		c.gradePipes = map[gradeShader]*gpu.Pipeline{}
	}
	lay := c.gradeLays[k.luts]
	if lay == nil {
		types := []gpu.BindingType{gpu.BindingTexture, gpu.BindingTexture, gpu.BindingUniform}
		for range k.luts {
			types = append(types, gpu.BindingTexture)
		}
		var entries []gpu.BindGroupLayoutEntry
		for i, t := range types {
			entries = append(entries, gpu.BindGroupLayoutEntry{Binding: uint32(i), Visibility: gpu.StageFragment, Type: t})
		}
		var err error
		if lay, err = c.dev.CreateBindGroupLayout(nil, entries); err != nil {
			return nil, nil, err
		}
		c.gradeLays[k.luts] = lay
	}
	if p := c.gradePipes[k]; p != nil {
		return p, lay, nil
	}
	mod, err := compileWGSLCached(k.wgsl())
	if err != nil {
		return nil, nil, err
	}
	p, err := c.dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:  []*gpu.BindGroupLayout{lay},
		Targets:  []gpu.ColorTargetState{{Format: workFormat, Blend: gpuBlendState(k.blend)}},
	})
	if err != nil {
		return nil, nil, err
	}
	c.gradePipes[k] = p
	return p, lay, nil
}

// lookTexture is a texture a grade reads: a LUT's table or a tile of grain.
type lookTexture struct {
	tex  *gpu.Texture
	used int
}

// lookTexture returns the texture of key, a *lutTable or a *grainTile,
// uploading it the first time.
func (c *compositor) lookTexture(key any) (*gpu.Texture, error) {
	if t := c.lookTextures[key]; t != nil {
		t.used = c.frame
		return t.tex, nil
	}
	var pix []byte
	var w, h, texel int
	format := gpu.FormatRGBA8Unorm
	switch t := key.(type) {
	case *grainTile:
		pix, w, h, texel = t.pix, grainSide, grainSide, 4
	case *lutTable:
		w, texel, format = min(len(t.deltas), tableWidth), 8, gpu.FormatRGBA16Float
		h = (len(t.deltas) + w - 1) / w
		pix = make([]byte, w*h*texel)
		for i, d := range t.deltas {
			for k, v := range d {
				bits := halfBits(max(v, -v))
				if v < 0 {
					bits |= 1 << 15
				}
				binary.LittleEndian.PutUint16(pix[8*i+2*k:], bits)
			}
		}
	}
	tex, err := c.dev.CreateTexture(nil, gpu.TextureDesc{
		Width: uint32(w), Height: uint32(h), Format: format, Usage: gpu.TextureSampled | gpu.TextureCopyDst,
	})
	if err != nil {
		return nil, err
	}
	c.dev.WriteTextureRegion(gpu.TextureWrite{Texture: tex, Width: uint32(w), Height: uint32(h)},
		pix, gpu.DataLayout{BytesPerRow: uint32(texel * w), RowsPerImage: uint32(h)})
	if c.lookTextures == nil {
		c.lookTextures = map[any]*lookTexture{}
	}
	c.lookTextures[key] = &lookTexture{tex: tex, used: c.frame}
	return tex, nil
}

// drawGrade draws the pixels of clip of layer, which covers covers of dst,
// through look at alpha.
func (c *compositor) drawGrade(enc *gpu.Encoder, dst *surface, load gpu.LoadOp, clip image.Rectangle, layer *surface, covers image.Rectangle, look *gradeLook, blend core.CompositeOp, alpha float32, st *compositeState) error {
	k := look.shader
	k.blend, k.stretch = blend, layer.size != covers.Size()
	pipe, lay, err := c.gradePipe(k)
	if err != nil {
		return err
	}
	texs := []*gpu.Texture{layer.rt.Color, layer.rt.Color}
	specks := [4]float32{}
	if k.grain {
		tile := grainTileOf(look.speck)
		if texs[1], err = c.lookTexture(tile); err != nil {
			return err
		}
		// What lies before the frame's corner counts from the tile's end.
		at := grainStart(look.frame).Add(look.frameAt).Mod(image.Rect(0, 0, 2*grainSide, 2*grainSide))
		specks = [4]float32{float32(at.X), float32(at.Y), float32(look.grain * min(look.speck, 1) * 2 * 8), 0}
	}
	for _, m := range look.luts {
		t, err := c.lookTexture(m.table)
		if err != nil {
			return err
		}
		texs = append(texs, t)
	}

	uniforms := make([]float32, 0, gradeUniforms)
	row := func(v [3]float64, w float64) {
		uniforms = append(uniforms, float32(v[0]), float32(v[1]), float32(v[2]), float32(w))
	}
	row([3]float64{float64(covers.Min.X), float64(covers.Min.Y), float64(alpha)}, float64(layer.size.X)/float64(covers.Dx()))
	specks[3] = float32(layer.size.Y) / float32(covers.Dy())
	uniforms = append(uniforms, specks[:]...)
	uniforms = append(append(uniforms, look.colorMat.m[:]...), look.colorMat.bias[:]...)
	for _, r := range look.light {
		row(r, 0)
	}
	row(look.slope, 0)
	row(look.offset, 0)
	row(look.power, 0)
	for i, r := range look.mix {
		row(r, look.bias[i])
	}
	v := look.vignette
	row([3]float64{v[0], v[2], v[4]}, float64(look.vignetteBy))
	row([3]float64{v[1], v[3], v[5]}, float64(look.vignetteAt))
	for _, m := range look.luts {
		uniforms = append(append(uniforms, m.table.lo[:]...), float32(m.table.size))
		uniforms = append(append(uniforms, m.table.hi[:]...), m.share)
	}
	buf, err := c.uniformBuf(&c.gradeBufs, st.gradeIdx, uniforms[:cap(uniforms)][:gradeUniforms])
	if err != nil {
		return err
	}
	st.gradeIdx++

	key := bgCacheKey{layout: lay, buf: buf}
	copy(key.tex[:], texs)
	bind := c.bgCache[key]
	if bind == nil {
		entries := []gpu.BindGroupEntry{{Binding: 0, Texture: texs[0]}, {Binding: 1, Texture: texs[1]}, {Binding: 2, Buffer: buf}}
		for i, t := range texs[2:] {
			entries = append(entries, gpu.BindGroupEntry{Binding: uint32(3 + i), Texture: t})
		}
		if bind, err = c.dev.CreateBindGroup(nil, lay, entries); err != nil {
			return err
		}
		c.bgCache[key] = bind
	}
	p := dst.pass(enc, load)
	p.SetScissor(int32(clip.Min.X), int32(clip.Min.Y), int32(clip.Dx()), int32(clip.Dy()))
	p.SetPipeline(pipe)
	p.SetBindGroup(0, bind)
	p.Draw(3, 0)
	p.End()
	return nil
}
