package motion

import (
	"encoding/binary"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// A frame is composited in floats and turned to 8 bits once. Rounding a slow
// gradient would show its steps, so where a frame is soft (see step.soft) the
// fraction between two levels becomes the share of pixels that take the upper
// one, by a fixed pattern of thresholds. The pattern depends only on where a
// pixel is, so what stands still stays still. Everywhere else rounds, so that
// flat translucent colors stay flat.

// workFormat is what a frame is composited in before output.
const workFormat = gpu.FormatRGBA16Float

// ditherMargin is how close to a level, in levels, a color takes that level
// whatever the threshold: more than a half float strays from a flat 8-bit
// color, which so stays exact.
const ditherMargin = 0.07

// ditherSize is the side of the square of thresholds that repeats.
const ditherSize = 8

// ditherAdd is what each pixel of the pattern adds before rounding down.
var ditherAdd = func() (add [ditherSize * ditherSize]float32) {
	for i := range add {
		x, y := i%ditherSize, i/ditherSize
		v := x ^ y
		rank := v&1<<5 | y&1<<4 | v&2<<2 | y&2<<1 | v&4>>1 | y&4>>2
		add[i] = 1 - float32(ditherMargin+(1-2*ditherMargin)*(float64(rank)+0.5)/float64(len(add)))
	}
	return add
}()

// ditherPixels paints the pixels of r, whose corner lies at in the frame,
// with the premultiplied colors in levels paint returns for their centers.
func ditherPixels(r image.Rectangle, at image.Point, paint func(x, y float64) [4]float32) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := range r.Dy() {
		row := out.Pix[y*out.Stride:]
		adds := ditherAdd[((at.Y+y)&(ditherSize-1))*ditherSize:]
		for x := range r.Dx() {
			c := paint(float64(r.Min.X+x)+0.5, float64(r.Min.Y+y)+0.5)
			if c[3] <= 0 {
				continue
			}
			add := adds[(at.X+x)&(ditherSize-1)]
			for i, v := range c {
				row[4*x+i] = uint8(min(max(v+add, 0), 255))
			}
		}
	}
	return out
}

// outputWGSL returns the shader that averages n samples' pixels into 8 bits,
// fs_round rounding them and fs_dither dithering them as ditherAdd does.
func outputWGSL(n int) string {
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

fn levels(at: vec2<i32>) -> vec4<f32> {
	var sum = vec4<f32>(0.0);
`)
	for i := range n {
		fmt.Fprintf(&b, "\tsum = sum + textureLoad(s%d, at, 0);\n", i)
	}
	fmt.Fprintf(&b, `	return sum * (255.0 / %d.0);
}

@fragment
fn fs_round(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
	return floor(levels(vec2<i32>(pos.xy)) + vec4<f32>(0.5)) / 255.0;
}

@fragment
fn fs_dither(@builtin(position) pos: vec4<f32>) -> @location(0) vec4<f32> {
	let x = u32(pos.x);
	let y = u32(pos.y);
	let v = x ^ y;
	let rank = ((v & 1u) << 5u) | ((y & 1u) << 4u) | ((v & 2u) << 2u) | ((y & 2u) << 1u) | ((v & 4u) >> 1u) | ((y & 4u) >> 2u);
	let add = 1.0 - (%[2]g + (1.0 - 2.0 * %[2]g) * (f32(rank) + 0.5) / 64.0);
	return floor(levels(vec2<i32>(pos.xy)) + vec4<f32>(add)) / 255.0;
}
`, n, ditherMargin)
	return b.String()
}

// limitWGSL draws white over the whole target, which blended by the minimum
// limits it to 1.
const limitWGSL = `
@vertex
fn vs_main(@builtin(vertex_index) i: u32) -> @builtin(position) vec4<f32> {
	let p = vec2<f32>(f32((i << 1u) & 2u), f32(i & 2u));
	return vec4<f32>(p * 2.0 - 1.0, 0.0, 1.0);
}

@fragment
fn fs_main() -> @location(0) vec4<f32> {
	return vec4<f32>(1.0);
}
`

// initOutput makes the target frames are read back from and the pipelines
// that turn the samples into it.
func (c *compositor) initOutput() error {
	var err error
	if c.out, err = c.dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{Width: uint32(c.width), Height: uint32(c.height), ColorFormat: gpu.FormatRGBA8Unorm}); err != nil {
		return err
	}
	entries := make([]gpu.BindGroupLayoutEntry, c.samples)
	binds := make([]gpu.BindGroupEntry, c.samples)
	for i := range c.samples {
		entries[i] = gpu.BindGroupLayoutEntry{Binding: uint32(i), Visibility: gpu.StageFragment, Type: gpu.BindingTexture}
		binds[i] = gpu.BindGroupEntry{Binding: uint32(i), Texture: c.targets[i].Color}
	}
	lay, err := c.dev.CreateBindGroupLayout(nil, entries)
	if err != nil {
		return err
	}
	if c.outBind, err = c.dev.CreateBindGroup(nil, lay, binds); err != nil {
		return err
	}
	mod, err := compileWGSLCached(outputWGSL(c.samples))
	if err != nil {
		return err
	}
	for entry, pipe := range map[string]**gpu.Pipeline{"fs_round": &c.roundPipe, "fs_dither": &c.ditherPipe} {
		if *pipe, err = c.dev.CreatePipeline(nil, gpu.PipelineDesc{
			Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
			Fragment: gpu.ShaderStage{Module: mod, EntryPoint: entry},
			Layouts:  []*gpu.BindGroupLayout{lay},
			Targets:  []gpu.ColorTargetState{{Format: gpu.FormatRGBA8Unorm}},
		}); err != nil {
			return err
		}
	}
	return nil
}

// output averages the samples into c.out, dithered in soft.
func (c *compositor) output(enc *gpu.Encoder, soft []image.Rectangle) {
	p := enc.BeginRenderPass(gpu.RenderPassDesc{ColorAttachments: []gpu.ColorAttachment{{
		Texture: c.out.Color, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore,
	}}})
	p.SetPipeline(c.roundPipe)
	p.SetBindGroup(0, c.outBind)
	if !slices.Contains(soft, image.Rect(0, 0, c.width, c.height)) {
		p.Draw(3, 0)
	}
	if len(soft) > 0 {
		p.SetPipeline(c.ditherPipe)
		p.SetBindGroup(0, c.outBind)
		for _, r := range soft {
			p.SetScissor(int32(r.Min.X), int32(r.Min.Y), int32(r.Dx()), int32(r.Dy()))
			p.Draw(3, 0)
		}
	}
	p.End()
}

// outputHalves is output for samples read back as half floats.
func outputHalves(samples [][]byte, frame image.Rectangle, soft []image.Rectangle) *image.RGBA {
	floats := halfFloats()
	out := image.NewRGBA(frame)
	level := 255 / float32(len(samples))
	paint := func(r image.Rectangle, add func(x, y int) float32) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				at, a := out.PixOffset(x, y), add(x, y)
				for i := at; i < at+4; i++ {
					var sum float32
					for _, s := range samples {
						sum += floats[binary.LittleEndian.Uint16(s[2*i:])]
					}
					out.Pix[i] = uint8(min(max(sum*level+a, 0), 255))
				}
			}
		}
	}
	if !slices.Contains(soft, frame) {
		paint(frame, func(x, y int) float32 { return 0.5 })
	}
	for _, r := range soft {
		paint(r, func(x, y int) float32 { return ditherAdd[y&(ditherSize-1)*ditherSize+x&(ditherSize-1)] })
	}
	return out
}

// halfFloats returns every half float's value by its bits.
var halfFloats = sync.OnceValue(func() *[1 << 16]float32 {
	var t [1 << 16]float32
	for i := range t {
		sign, exp, frac := 1-2*float64(i>>15), i>>10&31, float64(i&1023)/1024
		switch exp {
		case 0:
			t[i] = float32(sign * math.Ldexp(frac, -14))
		case 31: // Infinities and NaNs, which no color is.
		default:
			t[i] = float32(sign * math.Ldexp(1+frac, exp-15))
		}
	}
	return &t
})

// halfBits returns the half float nearest to v, from 0 to less than 65504.
func halfBits(v float32) uint16 {
	if v < 1.0/(1<<14) {
		return uint16(v*(1<<24) + 0.5)
	}
	return uint16((math.Float32bits(v) - 112<<23 + 1<<12) >> 13)
}

// addSoft adds the pixels steps are soft in to soft, keeping no rectangle
// inside another.
func addSoft(soft []image.Rectangle, steps []step, frame image.Rectangle) []image.Rectangle {
	for _, s := range steps {
		if s.soft.empty() {
			continue
		}
		r := s.soft.pixels(frame)
		if r.Empty() || slices.ContainsFunc(soft, r.In) {
			continue
		}
		soft = append(slices.DeleteFunc(soft, func(o image.Rectangle) bool { return o.In(r) }), r)
	}
	return soft
}

// limitPipe returns the pipeline that limits a target to 1.
func (c *compositor) limitPipe() (*gpu.Pipeline, error) {
	if c.limit != nil {
		return c.limit, nil
	}
	mod, err := compileWGSLCached(limitWGSL)
	if err != nil {
		return nil, err
	}
	least := gpu.BlendComponent{SrcFactor: gpu.BlendOne, DstFactor: gpu.BlendOne, Operation: gpu.BlendMin}
	c.limit, err = c.dev.CreatePipeline(nil, gpu.PipelineDesc{
		Vertex:   gpu.ShaderStage{Module: mod, EntryPoint: "vs_main"},
		Fragment: gpu.ShaderStage{Module: mod, EntryPoint: "fs_main"},
		Targets:  []gpu.ColorTargetState{{Format: workFormat, Blend: &gpu.BlendState{Color: least, Alpha: least}}},
	})
	return c.limit, err
}

// pixels returns the whole pixels of frame b touches.
func (b box) pixels(frame image.Rectangle) image.Rectangle {
	f := box{float64(frame.Min.X), float64(frame.Min.Y), float64(frame.Max.X), float64(frame.Max.Y)}
	return image.Rect(
		int(math.Floor(min(max(b.x0, f.x0), f.x1))), int(math.Floor(min(max(b.y0, f.y0), f.y1))),
		int(math.Ceil(min(max(b.x1, f.x0), f.x1))), int(math.Ceil(min(max(b.y1, f.y0), f.y1))),
	)
}

// join returns the box covering a and b, either of which may be empty.
func join(a, b box) box {
	switch {
	case a.empty():
		return b
	case b.empty():
		return a
	}
	return a.union(b)
}

// soften marks the pixels in b soft when paint is a gradient.
func (s *step) soften(paint gpu2dPaint, b box) {
	if paint.isLinear || paint.isGeneral {
		s.soft = join(s.soft, b)
	}
}

// softTransition returns what of a transition is soft: where its scenes are
// when it only mixes them in place, and all of it when it blurs or moves them
// or mixes them by a gradient of its own.
func softTransition(s step, frame box) box {
	if s.transKind != transFade && s.transKind != transDipTo || s.box != frame {
		return s.box
	}
	var soft box
	for _, scene := range [][]step{s.fromSteps, s.toSteps} {
		for _, child := range scene {
			soft = join(soft, child.soft)
		}
	}
	return soft
}

// softDrawing reports whether d paints anything soft: a gradient, a shadow,
// a canvas shader or a soft picture.
func softDrawing(d *core.Drawing, pics map[uint64]*picture) bool {
	for _, op := range d.Ops {
		if d.OpGradient(&op) != nil || op.Kind == core.DrawShadow && op.Color&0xff != 0 || op.Shader != (core.ShaderPaint{}) {
			return true
		}
		if op.Kind == core.DrawImage {
			if p := pictureOf(d, op, pics); p != nil && p.soft {
				return true
			}
		}
	}
	return false
}
