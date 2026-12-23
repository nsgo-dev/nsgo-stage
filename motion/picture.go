package motion

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/maphash"
	"image"
	"maps"
	"math"
	"slices"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
)

// Picture records draw into a picture w by h points large, rounded up to
// whole pixels, and returns it as an image to draw with d.DrawImage,
// DrawImageIn or DrawTintedImageIn. A render rasterizes a picture once
// for all the frames and motion blur samples that record the same
// drawing, and composites it on the GPU where it can, so that moving,
// scaling, fading or tinting it costs only its compositing: wrap what
// stays the same, such as a backdrop or a card with its shadow, and move
// it with d's transform and alpha rather than inside draw. A picture
// fades as one, and drawn larger than its size it blurs.
//
// draw draws in the picture's points from its top left, and must draw
// the same each time for the same picture, as Draw must. Outside a
// render, as for a Frame made by hand, the picture is rasterized at once
// at a pixel a point.
func (f Frame) Picture(w, h float32, draw func(d *core.Drawing)) core.ImageSource {
	pics := f.pics
	if pics == nil {
		pics = newPictures(1, true)
	}
	src, err := pics.add(w, h, draw)
	if err != nil {
		f.Fail(fmt.Errorf("motion: picture at %v: %w", f.Time(), err))
	}
	return src
}

// pictureURI marks the images a render's pictures stand in for; one that
// reaches a rasterizer unresolved fails to load.
const pictureURI = "nsgo-stage:picture"

// picture is a drawing Frame.Picture recorded, rasterized at most once.
type picture struct {
	id      uint64
	key     uint64
	width   int // pixels
	height  int
	scale   float64
	size    core.Size // points: the pixels at scale
	drawing *core.Drawing
	// pics resolves the pictures drawing draws.
	pics map[uint64]*picture
	// soft is whether it draws anything soft, and gradient what it is
	// filled with when it is nothing else.
	soft     bool
	gradient *core.CanvasGradient
	// used is the last frame recorded that drew it, on the goroutine
	// that records.
	used int

	once   sync.Once
	pixels *image.RGBA
	err    error
	// floats are the pixels of a gradient alone, for GPUs.
	floatOnce sync.Once
	floats    []byte
	// inner is pixels without their border, for rasterizers to draw.
	inlineOnce sync.Once
	inner      *image.RGBA
}

// source returns the image that stands in for p in a drawing.
func (p *picture) source() core.ImageSource {
	return core.ImageSource{URI: pictureURI, Version: p.id, Size: p.size}
}

// image returns p's pixels with a transparent pixel around them, so
// that its edges fade when they are sampled between pixels.
func (p *picture) image() (*image.RGBA, error) {
	p.once.Do(func() {
		var img *image.RGBA
		img, p.err = rasterizeSoft(p.drawing, p.pics, p.size, p.scale, image.Point{})
		if p.err != nil {
			return
		}
		out := image.NewRGBA(image.Rect(0, 0, p.width+2, p.height+2))
		b := img.Bounds()
		for y := range min(p.height, b.Dy()) {
			row := out.Pix[(y+1)*out.Stride+4:]
			copy(row[:4*min(p.width, b.Dx())], img.Pix[img.PixOffset(b.Min.X, b.Min.Y+y):])
		}
		p.pixels = out
	})
	return p.pixels, p.err
}

// halves returns the pixels image does as half floats, whose steps are too
// fine to show when p is moved, faded or tinted, or nil when p draws more than
// a gradient.
func (p *picture) halves() []byte {
	p.floatOnce.Do(func() {
		if p.gradient == nil {
			return
		}
		paint := paintGradient(p.gradient, matrix{p.scale, 0, 0, p.scale, 0, 0}, 1)
		if paint == nil {
			return
		}
		p.floats = make([]byte, 8*(p.width+2)*(p.height+2))
		for y := range p.height {
			row := p.floats[8*((y+1)*(p.width+2)+1):]
			for x := range p.width {
				for i, v := range paint(float64(x)+0.5, float64(y)+0.5) {
					binary.LittleEndian.PutUint16(row[8*x+2*i:], halfBits(v/255))
				}
			}
		}
	})
	return p.floats
}

// inline returns the image a rasterizer draws for p: its pixels without
// the border.
func (p *picture) inline() (core.ImageSource, error) {
	img, err := p.image()
	if err != nil {
		return core.ImageSource{}, err
	}
	p.inlineOnce.Do(func() {
		// Rasterizers take pixels from the start of Pix.
		p.inner = image.NewRGBA(image.Rect(0, 0, p.width, p.height))
		for y := range p.height {
			copy(p.inner.Pix[y*p.inner.Stride:(y+1)*p.inner.Stride], img.Pix[img.PixOffset(1, y+1):])
		}
	})
	return core.ImageSource{Pixels: p.inner, Size: p.size}, nil
}

// pictures are the pictures of a render, by their drawings' content.
type pictures struct {
	scale float64
	// immediate rasterizes each picture as it is recorded and returns
	// its pixels, for a canvas that draws them itself.
	immediate bool
	seed      maphash.Seed
	byKey     map[uint64][]*picture
	byID      map[uint64]*picture
	next      uint64
	frame     int
	// drawn are the pictures recorded since the last call to take.
	drawn map[uint64]*picture
	// repaint, when set, changes each drawing recorded before it is kept.
	repaint func(d *core.Drawing)
}

func newPictures(scale float64, immediate bool) *pictures {
	return &pictures{
		scale: scale, immediate: immediate, seed: maphash.MakeSeed(),
		byKey: map[uint64][]*picture{}, byID: map[uint64]*picture{},
	}
}

// keep is how many frames a picture stays known after it was last drawn.
const keep = 120

// add records a picture, or finds the one with the same drawing. It fails
// for a drawing that holds an effect, and when it rasterizes the picture at
// once and that fails.
func (s *pictures) add(w, h float32, draw func(d *core.Drawing)) (core.ImageSource, error) {
	width := pixelsFor(w, s.scale)
	height := pixelsFor(h, s.scale)
	d := newDrawing()
	d.SetTextRendering(core.TextRenderingGeometricPrecision)
	if draw != nil {
		draw(d)
	}
	for _, img := range d.Images {
		if img.URI == effectURI {
			return core.ImageSource{}, errors.New("a picture cannot hold a layer or another effect; draw the picture in the layer")
		}
	}
	if s.repaint != nil {
		s.repaint(d)
	}
	var hash maphash.Hash
	hash.SetSeed(s.seed)
	writeInts(&hash, width, height)
	hashDrawing(&hash, d)
	key := hash.Sum64()
	var p *picture
	for _, q := range s.byKey[key] {
		if q.width == width && q.height == height && len(q.drawing.Ops) == len(d.Ops) {
			p = q
			break
		}
	}
	if p == nil {
		s.next++
		p = &picture{
			id: s.next, key: key, width: width, height: height, scale: s.scale,
			size:    core.Size{Width: core.Points(float64(width) / s.scale), Height: core.Points(float64(height) / s.scale)},
			drawing: d,
		}
		for _, img := range d.Images {
			if q := s.lookup(img); q != nil {
				if p.pics == nil {
					p.pics = map[uint64]*picture{}
				}
				p.pics[q.id] = q
			}
		}
		p.soft, p.gradient = softDrawing(d, p.pics), onlyGradient(d, p.size)
		s.byKey[key] = append(s.byKey[key], p)
		s.byID[p.id] = p
	}
	p.used = s.frame
	if s.immediate {
		return p.inline()
	}
	if s.drawn == nil {
		s.drawn = map[uint64]*picture{}
	}
	s.drawn[p.id] = p
	return p.source(), nil
}

// lookup returns the picture img stands in for, or nil.
func (s *pictures) lookup(img core.ImageSource) *picture {
	if img.URI != pictureURI {
		return nil
	}
	return s.byID[img.Version]
}

// take returns the pictures recorded since the last call, and forgets
// those no frame has drawn for a while; frame is the frame recorded next.
func (s *pictures) take(frame int) map[uint64]*picture {
	drawn := s.drawn
	s.drawn = nil
	for _, p := range drawn {
		for id, q := range p.pics {
			drawn[id] = q
		}
	}
	s.frame = frame
	if frame%keep == 0 {
		for id, p := range s.byID {
			if frame-p.used > keep {
				delete(s.byID, id)
				s.byKey[p.key] = slices.DeleteFunc(s.byKey[p.key], func(q *picture) bool { return q == p })
				if len(s.byKey[p.key]) == 0 {
					delete(s.byKey, p.key)
				}
			}
		}
	}
	return drawn
}

// pixelsFor returns the whole pixels that cover points at scale.
func pixelsFor(points float32, scale float64) int {
	return max(int(math.Ceil(float64(points)*scale-1e-6)), 1)
}

// hasPictures reports whether d draws a picture of pics.
func hasPictures(d *core.Drawing, pics map[uint64]*picture) bool {
	for _, img := range d.Images {
		if img.URI == pictureURI && pics[img.Version] != nil {
			return true
		}
	}
	return false
}

// resolvePictures returns d with the pictures it draws as their pixels.
func resolvePictures(d *core.Drawing, pics map[uint64]*picture) (*core.Drawing, error) {
	images, err := resolvedImages(d, pics)
	if err != nil || images == nil {
		return d, err
	}
	out := *d
	out.Images = images
	return &out, nil
}

// resolvedImages returns d's images with its pictures as their pixels,
// or nil when it draws none.
func resolvedImages(d *core.Drawing, pics map[uint64]*picture) ([]core.ImageSource, error) {
	var out []core.ImageSource
	for i, img := range d.Images {
		if img.URI != pictureURI {
			continue
		}
		p := pics[img.Version]
		if p == nil {
			return nil, fmt.Errorf("motion: a picture drawn outside the render that recorded it")
		}
		src, err := p.inline()
		if err != nil {
			return nil, err
		}
		if out == nil {
			out = slices.Clone(d.Images)
		}
		out[i] = src
	}
	return out, nil
}

// hashBuf batches small integer and float writes into a stack buffer before
// feeding them to maphash.Hash, cutting hashing overhead dramatically.
type hashBuf struct {
	h *maphash.Hash
	b [256]byte
	n int
}

func (hb *hashBuf) flush() {
	if hb.n > 0 {
		hb.h.Write(hb.b[:hb.n])
		hb.n = 0
	}
}

func (hb *hashBuf) u32(v uint32) {
	if hb.n+4 > len(hb.b) {
		hb.flush()
	}
	binary.LittleEndian.PutUint32(hb.b[hb.n:], v)
	hb.n += 4
}

func (hb *hashBuf) u64(v uint64) {
	if hb.n+8 > len(hb.b) {
		hb.flush()
	}
	binary.LittleEndian.PutUint64(hb.b[hb.n:], v)
	hb.n += 8
}

func (hb *hashBuf) f32(v float32) { hb.u32(math.Float32bits(v)) }

func (hb *hashBuf) str(s string) {
	hb.u32(uint32(len(s)))
	hb.flush()
	hb.h.WriteString(s)
}

// hashDrawing writes what d draws into h.
func hashDrawing(h *maphash.Hash, d *core.Drawing) {
	hb := hashBuf{h: h}
	hb.u64(uint64(len(d.Ops)))
	for i := range d.Ops {
		op := &d.Ops[i]
		// Pack small enum/bool fields into two uint64s.
		p0 := uint64(op.Kind) | uint64(op.Cap)<<8 | uint64(op.Join)<<16 |
			uint64(op.Composite)<<24 | uint64(op.Sampling)<<32 |
			uint64(op.TextAlign)<<40 | uint64(op.TextBaseline)<<48 |
			uint64(op.TextRendering)<<56
		p1 := uint64(op.Color) | uint64(boolInt(op.CCW))<<32 |
			uint64(boolInt(op.EvenOdd))<<33 | uint64(boolInt(op.Tinted))<<34 |
			uint64(op.ColorSpace)<<35
		hb.u64(p0)
		hb.u64(p1)
		hb.f32(op.X)
		hb.f32(op.Y)
		hb.f32(op.X1)
		hb.f32(op.Y1)
		hb.f32(op.X2)
		hb.f32(op.Y2)
		hb.f32(op.W)
		hb.f32(op.H)
		hb.f32(op.R)
		hb.f32(op.A)
		hb.f32(op.A0)
		hb.f32(op.A1)
		hb.f32(op.RY)
		if op.Kind == core.DrawFillText || op.Kind == core.DrawStrokeText {
			hb.str(op.Text)
			hashFontBuf(&hb, op.Font)
		}
		if g := op.Gradient; g != nil {
			hb.u32(1 | uint32(boolInt(g.Radial))<<1 | uint32(boolInt(g.Conic))<<2 | uint32(g.Spread)<<8)
			hb.u32(uint32(len(g.Stops)))
			hb.f32(g.X1)
			hb.f32(g.Y1)
			hb.f32(g.R1)
			hb.f32(g.X2)
			hb.f32(g.Y2)
			hb.f32(g.R2)
			hb.f32(g.Angle)
			for _, t := range g.Transform {
				hb.f32(t)
			}
			for _, s := range g.Stops {
				hb.f32(s.Offset)
				hb.u32(uint32(s.Color))
			}
		}
		if op.Dash != nil {
			hb.u32(uint32(len(*op.Dash)))
			for _, v := range *op.Dash {
				hb.f32(v)
			}
		}
		if op.ImageIndex > 0 && int(op.ImageIndex) <= len(d.Images) {
			img := d.Images[op.ImageIndex-1]
			hb.str(img.Key())
			hb.f32(float32(img.Size.Width))
			hb.f32(float32(img.Size.Height))
		}
		if op.VertexLen > 0 {
			hb.u32(uint32(op.VertexLen))
			for _, v := range d.Vertices[op.VertexStart : op.VertexStart+op.VertexLen] {
				hb.f32(float32(v.Position.X))
				hb.f32(float32(v.Position.Y))
				hb.f32(float32(v.TexCoord.X))
				hb.f32(float32(v.TexCoord.Y))
				hb.u32(uint32(v.Color))
			}
		}
		if op.SpriteLen > 0 {
			for _, s := range d.Sprites[op.SpriteStart : op.SpriteStart+op.SpriteLen] {
				hb.f32(float32(s.Rect.Origin.X))
				hb.f32(float32(s.Rect.Origin.Y))
				hb.f32(float32(s.Rect.Size.Width))
				hb.f32(float32(s.Rect.Size.Height))
				hb.f32(s.Transform.A)
				hb.f32(s.Transform.B)
				hb.f32(s.Transform.C)
				hb.f32(s.Transform.D)
				hb.f32(s.Transform.TX)
				hb.f32(s.Transform.TY)
				hb.u32(uint32(s.Color))
			}
		}
		if op.Shader != (core.ShaderPaint{}) {
			hb.flush()
			op.Shader.WriteHash(h)
		}
	}
	hb.flush()
}

func hashFontBuf(hb *hashBuf, f core.Font) {
	hb.str(f.Family)
	hb.str(f.Language)
	hb.f32(float32(f.Size))
	hb.u32(uint32(f.Weight) | uint32(boolInt(f.Italic))<<16 | uint32(f.Variant)<<24)
	for _, k := range slices.Sorted(maps.Keys(f.Axes)) {
		hb.str(k)
		hb.f32(f.Axes[k])
	}
	for _, k := range slices.Sorted(maps.Keys(f.Features)) {
		hb.str(k)
		hb.u32(uint32(f.Features[k]))
	}
}

func writeInts(h *maphash.Hash, v ...int) {
	var b [8]byte
	for _, x := range v {
		for i := range b {
			b[i] = byte(uint64(x) >> (8 * i))
		}
		h.Write(b[:])
	}
}

func writeFloats(h *maphash.Hash, v ...float32) {
	var b [4]byte
	for _, x := range v {
		u := math.Float32bits(x)
		b[0], b[1], b[2], b[3] = byte(u), byte(u>>8), byte(u>>16), byte(u>>24)
		h.Write(b[:])
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
