package motion

import (
	"errors"
	"fmt"
	"image"
	"math"
	"strings"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// step is one layer of a sample, composited over the steps before it:
// a picture placed by a transform, or pixels rasterized from what the
// drawing draws between pictures, at a place in the frame.
type step struct {
	pic *picture
	img *image.RGBA
	// m maps the unit square of the picture's pixels, border included,
	// or of img, to the frame's pixels.
	m       matrix
	tint    [4]float32
	nearest bool
	// box bounds the pixels the step covers.
	box box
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
	m          matrix
	alpha      float32
	clipped    bool
	composite  core.CompositeOp
	shadow     core.DrawOp
	lineWidth  float64
	miterLimit float64
}

// run is what a drawing draws between pictures: the paint ops in it and
// the pixels they cover.
type run struct {
	ops []int
	box box
}

// plan splits a sample's drawing into the steps that composite it: each
// picture drawn where a transform, alpha and tint alone place it, and
// what is drawn around them rasterized as small as it covers. What is
// drawn between pictures goes with what is drawn after the next picture
// when either misses that picture, so that few rasterize. A picture under
// a clip, a shadow or another composite operator is rasterized with what
// is around it, and a drawing that clears or composites otherwise is
// rasterized whole.
func (c Composition) plan(d *core.Drawing, pics map[uint64]*picture) ([]step, error) {
	whole := func() ([]step, error) {
		img, err := c.rasterResolved(d, pics)
		return []step{{img: img, m: matrix{float64(c.Width), 0, 0, float64(c.Height), 0, 0}, nearest: true}}, err
	}
	if len(d.Slots) > 0 || len(d.ViewPaints) > 0 {
		return whole()
	}
	scale := c.scale()
	frame := box{0, 0, float64(c.Width), float64(c.Height)}
	px := matrix{scale, 0, 0, scale, 0, 0}
	st := drawState{m: identity, alpha: 1, lineWidth: 1, miterLimit: 10}
	var stack []drawState
	path := nothing
	var steps []step
	var segs []*run
	cur := &run{box: nothing}
	// The background, when the compositor clears to it, is not drawn.
	skip, _ := c.clearColor()
	// flush ends the segment under way, before a picture.
	flush := func() {
		if len(cur.ops) == 0 {
			return
		}
		// Join the last segment if one of the two misses the pictures
		// after it.
		last := -1
		for i := len(steps) - 1; i >= 0; i-- {
			if steps[i].pic == nil {
				last = i
				break
			}
		}
		if last >= 0 {
			prev := segs[last]
			downOK, upOK := true, true
			for _, s := range steps[last+1:] {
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
			switch k {
			case core.DrawMoveTo, core.DrawLineTo:
				path = path.add(st.m.apply(float64(op.X), float64(op.Y)))
			case core.DrawQuadTo:
				path = path.add(st.m.apply(float64(op.X1), float64(op.Y1))).add(st.m.apply(float64(op.X), float64(op.Y)))
			case core.DrawCubicTo:
				path = path.add(st.m.apply(float64(op.X1), float64(op.Y1))).add(st.m.apply(float64(op.X2), float64(op.Y2))).
					add(st.m.apply(float64(op.X), float64(op.Y)))
			case core.DrawArc:
				r := float64(op.R)
				path = path.union(rect(st.m, float64(op.X)-r, float64(op.Y)-r, 2*r, 2*r))
			case core.DrawRect, core.DrawRoundRect:
				path = path.union(rect(st.m, float64(op.X), float64(op.Y), float64(op.W), float64(op.H)))
			case core.DrawEllipse:
				path = path.union(rect(st.m, float64(op.X-op.R), float64(op.Y-op.RY), 2*float64(op.R), 2*float64(op.RY)))
			}
			continue
		}
		switch k {
		case core.DrawBeginPath:
			path = nothing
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
			st.clipped = true
		case core.DrawShadow:
			st.shadow = op
		case core.DrawComposite:
			st.composite = op.Composite
		case core.DrawLineWidth:
			st.lineWidth = float64(op.W)
		case core.DrawMiterLimit:
			st.miterLimit = float64(op.W)
		}
		if !k.Paints() || i < skip {
			continue
		}
		if k == core.DrawClear || st.composite != core.CompositeSourceOver {
			return whole()
		}
		if k == core.DrawImage {
			if p := pictureOf(d, op, pics); p != nil && !st.clipped && st.shadow.Color&0xff == 0 &&
				op.Shader == (core.ShaderPaint{}) && op.X2 == 0 && op.Y2 == 0 {
				flush()
				steps = append(steps, c.placed(p, op, st, px))
				segs = append(segs, nil)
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

// noGPU is set once a renderer found no GPU, so that later renders
// rasterize pictures without trying again.
var noGPU atomic.Bool

// compositor composites a worker's frames on its own GPU renderer.
type compositor struct {
	r       *gpu.HardwareRenderer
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
	// verts holds each sample's quads, grown as needed.
	verts []*gpu.Buffer
	// runs are textures for what is rasterized between pictures, by
	// sample, reused frame after frame.
	runs     [][]*texture
	textures map[*picture]*texture
	frame    int
}

// texture is a texture on the GPU and how a layer binds it.
type texture struct {
	tex     *gpu.Texture
	linear  *gpu.BindGroup
	nearest *gpu.BindGroup
	used    int
}

// layerWGSL draws a texture on a quad, its premultiplied pixels times a
// tint that carries the alpha.
const layerWGSL = `
@group(0) @binding(0) var tex: texture_2d<f32>;
@group(0) @binding(1) var samp: sampler;

struct VertexOut {
	@builtin(position) pos: vec4<f32>,
	@location(0) uv: vec2<f32>,
	@location(1) tint: vec4<f32>,
}

@vertex
fn vs_main(@location(0) pos: vec2<f32>, @location(1) uv: vec2<f32>, @location(2) tint: vec4<f32>) -> VertexOut {
	var out: VertexOut;
	out.pos = vec4<f32>(pos, 0.0, 1.0);
	out.uv = uv;
	out.tint = tint;
	return out;
}

@fragment
fn fs_main(in: VertexOut) -> @location(0) vec4<f32> {
	return textureSample(tex, samp, in.uv) * in.tint;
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
// averaging samples samples over clear, or returns an error wrapping
// gpu.ErrUnsupported where there is no GPU.
func newCompositor(width, height, samples int, clear core.Color) (*compositor, error) {
	r, err := gpu.NewHardwareRenderer(1, 1, gpu.FormatUndefined)
	if err != nil {
		return nil, err
	}
	c := &compositor{r: r, dev: r.Device(), width: width, height: height, samples: max(samples, 1), clear: clear, textures: map[*picture]*texture{}}
	if err := c.init(); err != nil {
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
	mod, err := gpu.CompileWGSL(layerWGSL)
	if err != nil {
		return err
	}
	if c.pipe, err = dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Layouts:  []*gpu.BindGroupLayout{c.layout},
		VertexBuffers: []gpu.VertexBufferLayout{{
			Stride: 8 * 4,
			Attributes: []gpu.VertexAttribute{
				{Location: 0, Format: gpu.VertexFloat32x2, Offset: 0},
				{Location: 1, Format: gpu.VertexFloat32x2, Offset: 2 * 4},
				{Location: 2, Format: gpu.VertexFloat32x4, Offset: 4 * 4},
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
	avg, err := gpu.CompileWGSL(averageWGSL(c.samples))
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

// run returns the i-th texture of a sample for what it rasterized
// between pictures, of the frame's size, with img at its top left.
func (c *compositor) run(sample, i int, img *image.RGBA) (*texture, error) {
	runs := c.runs[sample]
	if i >= len(runs) {
		t, err := c.upload(image.NewRGBA(image.Rect(0, 0, c.width, c.height)))
		if err != nil {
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

// composite composites a frame's samples, each a list of steps, and
// reads back their average.
func (c *compositor) composite(samples [][]step) (*image.RGBA, error) {
	c.frame++
	enc := c.dev.BeginEncoder()
	for s, steps := range samples {
		verts := make([]float32, 0, 6*8*len(steps))
		binds := make([]*gpu.BindGroup, 0, len(steps))
		runs := 0
		for _, st := range steps {
			var t *texture
			var err error
			uv := [2]float64{1, 1}
			if st.pic != nil {
				t, err = c.picture(st.pic)
			} else {
				t, err = c.run(s, runs, st.img)
				runs++
				b := st.img.Bounds()
				uv = [2]float64{float64(b.Dx()) / float64(c.width), float64(b.Dy()) / float64(c.height)}
				st.tint = [4]float32{1, 1, 1, 1}
			}
			if err != nil {
				return nil, err
			}
			if st.nearest {
				binds = append(binds, t.nearest)
			} else {
				binds = append(binds, t.linear)
			}
			verts = c.quad(verts, st.m, uv, st.tint)
		}
		if err := c.vertices(s, verts); err != nil {
			return nil, err
		}
		p := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
			Texture: c.targets[s].Color, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore, ClearColor: c.clear,
		}}})
		p.SetPipeline(c.pipe)
		p.SetVertexBuffer(0, c.verts[s], 0)
		for i, g := range binds {
			p.SetBindGroup(0, g)
			p.Draw(6, uint32(6*i))
		}
		p.End()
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
	w, h := float64(c.width), float64(c.height)
	for _, p := range [6][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 0}, {1, 1}, {0, 1}} {
		x, y := m.apply(p[0], p[1])
		verts = append(verts, float32(x/w*2-1), float32(1-y/h*2), float32(p[0]*uv[0]), float32(p[1]*uv[1]),
			tint[0], tint[1], tint[2], tint[3])
	}
	return verts
}

// vertices puts sample's quads in its vertex buffer.
func (c *compositor) vertices(sample int, verts []float32) error {
	if len(verts) == 0 {
		verts = make([]float32, 8)
	}
	data := make([]byte, 4*len(verts))
	for i, v := range verts {
		u := math.Float32bits(v)
		data[4*i], data[4*i+1], data[4*i+2], data[4*i+3] = byte(u), byte(u>>8), byte(u>>16), byte(u>>24)
	}
	if b := c.verts[sample]; b == nil || b.Size() < uint64(len(data)) {
		if b != nil {
			b.Close()
		}
		buf, err := c.dev.CreateBuffer(nil, gpu.BufferDesc{Size: uint64(max(len(data), 4096)), Usage: gpu.UsageVertex | gpu.UsageCopyDst})
		if err != nil {
			return err
		}
		c.verts[sample] = buf
	}
	c.dev.WriteBuffer(c.verts[sample], 0, data)
	return nil
}

// forget releases the textures of pictures no frame has drawn for a
// while.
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
}

// gpuUnsupported reports whether err says there is no GPU to composite on.
func gpuUnsupported(err error) bool { return errors.Is(err, gpu.ErrUnsupported) }
