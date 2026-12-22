package motion

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"reflect"
	"runtime"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// Options set what a render makes and how.
type Options struct {
	// From and To choose the frames, From up to before To; To 0 is the
	// composition's end.
	From, To int
	// Workers is how many frames rasterize at once, the number of CPUs
	// when 0.
	Workers int
	// Codec is a video's codec: H264 by default, VP9 in WebM.
	Codec Codec
	// Bitrate is a video's bits per second; 0 encodes at Quality.
	Bitrate int
	// Quality, from 1 to 100, is a JPEG's quality and a video's
	// constant quality when Bitrate is 0; 0 is 90 for JPEGs and the
	// encoder's default for videos.
	Quality int
	// AudioBitrate is the sound track's bits per second, the encoder's
	// default when 0.
	AudioBitrate int
	// Palette is a GIF's colors, at most 256, or 255 in a transparent
	// composition; nil is Plan 9's, or the web-safe colors when
	// transparent.
	Palette color.Palette
	// Plays is how many times a GIF plays, forever when 0.
	Plays int
	// Progress is called after each frame is written, on the
	// goroutine that called the render.
	Progress func(Progress)
}

// Progress is how far a render is.
type Progress struct {
	// Frame is the frame just written; Done of Total are written.
	Frame, Done, Total int
	// Elapsed is the time since the render began, and Remaining
	// estimates the rest from the frames rendered so far.
	Elapsed, Remaining time.Duration
}

// ErrNoRenderer means this platform has no windowless canvas player.
var ErrNoRenderer = nsgotest.ErrNoPlayer

// rasterize plays a drawing into pixels without a window.
var rasterize = nsgotest.Render

var defaultRasterizePtr = reflect.ValueOf(nsgotest.Render).Pointer()

func usingDefaultRasterizer() bool {
	return reflect.ValueOf(rasterize).Pointer() == defaultRasterizePtr
}

func (o Options) span(c Composition) (from, to int, err error) {
	from, to = o.From, o.To
	if to == 0 {
		to = c.Frames
	}
	if from < 0 || to > c.Frames || from >= to {
		return 0, 0, fmt.Errorf("motion: frames %d to %d are outside 0 to %d", from, to, c.Frames)
	}
	return from, to, nil
}

func (o Options) workers() int {
	if o.Workers > 0 {
		return o.Workers
	}
	return runtime.GOMAXPROCS(0)
}

// Frames renders the composition's frames and hands each to fn in order,
// for an encoder of one's own. fn owns the image it gets. Draw runs on
// the calling goroutine and the frames rasterize on others. Canceling ctx
// stops the render with its error, as an error from fn does.
func Frames(ctx context.Context, comp Composition, opts Options, fn func(index int, img *image.RGBA) error) error {
	return renderFrames(ctx, comp, opts, time.Now(), fn)
}

// renderFrames renders from start, the time the render began, so that
// progress reports the whole render.
func renderFrames(ctx context.Context, comp Composition, opts Options, start time.Time, fn func(index int, img *image.RGBA) error) error {
	if err := comp.Validate(); err != nil {
		return err
	}
	from, to, err := opts.span(comp)
	if err != nil {
		return err
	}
	return renderEach(ctx, comp, opts, start, to-from, func(i int) int { return from + i }, fn)
}

// renderEach renders total frames of a valid composition, the i-th the one
// at(i) names.
func renderEach(ctx context.Context, comp Composition, opts Options, start time.Time, total int, at func(i int) int, fn func(index int, img *image.RGBA) error) error {
	// rendered clocks the frames alone, so the estimate of the rest
	// ignores what a video spent before them.
	rendered := time.Now()
	fonts.RLock()
	defer fonts.RUnlock()
	workers := opts.workers()
	limit := 2 * workers
	type job struct {
		index    int
		drawings []*core.Drawing
		pics     map[uint64]*picture
		fx       map[uint64]*effectEntry
	}
	type result struct {
		index int
		img   *image.RGBA
		err   error
	}
	jobs := make(chan job, limit)
	results := make(chan result, limit)
	quit := make(chan struct{})
	var wg sync.WaitGroup
	// Return only once the workers have, skipping the frames left.
	defer func() {
		close(quit)
		close(jobs)
		wg.Wait()
	}()
	for range workers {
		wg.Go(func() {
			// Each worker composites on a GPU renderer of its own, made
			// when a frame first draws a picture.
			var gpu *compositor
			defer func() {
				if gpu != nil {
					gpu.close()
				}
			}()
			for j := range jobs {
				select {
				case <-quit:
					continue
				default:
				}
				img, err := comp.render(j.drawings, j.pics, j.fx, &gpu)
				results <- result{j.index, img, err}
			}
		})
	}
	pics := newPictures(comp.scale(), false)
	fx := newEffects()

	pending := map[int]*image.RGBA{}
	next, deliver, inflight := 0, 0, 0
	for deliver < total {
		if err := ctx.Err(); err != nil {
			return err
		}
		if next < total && inflight < limit {
			drawings, err := comp.record(at(next), pics, fx)
			if err != nil {
				return fmt.Errorf("motion: frame %d: %w", at(next), err)
			}
			jobs <- job{next, drawings, pics.take(next + 1), fx.take()}
			next++
			inflight++
			continue
		}
		var r result
		select {
		case r = <-results:
		case <-ctx.Done():
			return ctx.Err()
		}
		inflight--
		if r.err != nil {
			return fmt.Errorf("motion: frame %d: %w", at(r.index), r.err)
		}
		pending[r.index] = r.img
		for img, ok := pending[deliver]; ok; img, ok = pending[deliver] {
			delete(pending, deliver)
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := fn(at(deliver), img); err != nil {
				return err
			}
			if opts.Progress != nil {
				done := deliver + 1
				elapsed := time.Since(start)
				var remaining time.Duration
				if done < total {
					remaining = time.Duration(float64(time.Since(rendered)) * float64(total-done) / float64(done))
				}
				opts.Progress(Progress{
					Frame: at(deliver), Done: done, Total: total,
					Elapsed: elapsed, Remaining: remaining,
				})
			}
			deliver++
		}
	}
	return nil
}

// Still renders frame index of the composition. A zero Composition.Frames
// is treated as 1 for static screens.
func Still(comp Composition, index int, opts Options) (*image.RGBA, error) {
	if comp.Frames == 0 {
		comp.Frames = 1
	}
	opts.From, opts.To, opts.Workers, opts.Progress = index, index+1, 1, nil
	var out *image.RGBA
	err := Frames(context.Background(), comp, opts, func(_ int, img *image.RGBA) error {
		out = img
		return nil
	})
	return out, err
}

// record draws frame index: one drawing, or one per motion blur sample,
// the earliest first so that clips decode forward. Samples never fall
// before frame 0, where no scene or sequence has begun.
func (c Composition) record(index int, pics *pictures, fx *effects) ([]*core.Drawing, error) {
	n := c.MotionBlur.Samples
	if n < 2 {
		d, err := c.drawFrame(c.frame(float64(index)), pics, fx)
		return []*core.Drawing{d}, err
	}
	shutter := c.MotionBlur.Shutter
	if shutter <= 0 {
		shutter = 180
	}
	out := make([]*core.Drawing, n)
	for i := range n {
		at := max(float64(index)-shutter/360*float64(n-1-i)/float64(n), 0)
		d, err := c.drawFrame(c.frame(at), pics, fx)
		if err != nil {
			return nil, err
		}
		out[i] = d
	}
	return out, nil
}

// drawFrame records f into a new drawing over the background.
func (c Composition) drawFrame(f Frame, pics *pictures, fx *effects) (*core.Drawing, error) {
	var err error
	f.err, f.pics, f.effects = &err, pics, fx
	d := newDrawing()
	bindEffects(d, fx)
	defer unbindEffects(d)
	c.drawStart(d)
	c.Draw(d, f)
	return d, err
}

// drawStart sets up d for a frame: glyphs placed exactly, so that text
// moving by fractions of a pixel moves smoothly and stays on its outline,
// then the background.
func (c Composition) drawStart(d *core.Drawing) {
	d.SetTextRendering(core.TextRenderingGeometricPrecision)
	c.drawBackground(d)
}

// drawBackground fills the composition with its background, black
// unless it is transparent.
func (c Composition) drawBackground(d *core.Drawing) {
	bg := c.Background
	if !c.Transparent {
		bg = bg.Over(core.RGB(0))
	}
	if bg&0xff != 0 {
		size := c.Size()
		d.Save().SetFillColor(bg).FillRect(0, 0, float32(size.Width), float32(size.Height)).Restore()
	}
}

// render makes a frame's pixels from its drawings: composited on the
// worker's GPU renderer whenever a hardware GPU is available (or on the
// software GPU fallback when effects are used), and rasterized on the CPU
// only when no hardware GPU is available or a custom test rasterizer is active.
func (c Composition) render(drawings []*core.Drawing, pics map[uint64]*picture, fx map[uint64]*effectEntry, gpu **compositor) (*image.RGBA, error) {
	drawnPics, drawnFX := false, false
	for _, d := range drawings {
		drawnPics = drawnPics || hasPictures(d, pics)
		drawnFX = drawnFX || hasEffects(d, fx)
	}
	defaultRaster := usingDefaultRasterizer()
	if !drawnPics && !drawnFX && (!defaultRaster || noGPU.Load()) {
		return c.rasterize(drawings)
	}
	if *gpu == nil && !noGPU.Load() {
		comp, err := c.hardwareCompositor(len(drawings))
		if err != nil {
			return nil, err
		}
		*gpu = comp
	}
	if *gpu == nil && drawnFX {
		_, clear := c.clearColor()
		comp, err := newCompositor(c.Width, c.Height, len(drawings), clear, true)
		if err != nil {
			return nil, err
		}
		*gpu = comp
	}
	if *gpu == nil || (*gpu).samples != len(drawings) || (*gpu).width != c.Width || (*gpu).height != c.Height {
		if drawnFX || (!noGPU.Load() && defaultRaster && *gpu != nil) {
			// Sample count or dimensions changed on a reused compositor.
			_, clear := c.clearColor()
			comp, err := newCompositor(c.Width, c.Height, len(drawings), clear, noGPU.Load())
			if err != nil {
				return nil, err
			}
			if *gpu != nil {
				(*gpu).close()
			}
			*gpu = comp
		} else {
			resolved := make([]*core.Drawing, len(drawings))
			for i, d := range drawings {
				r, err := resolvePictures(d, pics)
				if err != nil {
					return nil, err
				}
				resolved[i] = r
			}
			return c.rasterize(resolved)
		}
	}
	samples := make([][]step, len(drawings))
	for i, d := range drawings {
		steps, err := c.plan(d, pics, fx)
		if err != nil {
			return nil, err
		}
		samples[i] = steps
	}
	return (*gpu).composite(samples)
}

// hardwareCompositor returns a compositor on the hardware GPU, or nil and
// sets noGPU where none draws. Until one has drawn, workers try one at a
// time: devices opened together can fail for want of each other, and NSGo
// then gives a worker its OpenGL device, which may crash.
func (c Composition) hardwareCompositor(samples int) (*compositor, error) {
	if !gpuDraws.Load() {
		gpuTrial.Lock()
		defer gpuTrial.Unlock()
		if noGPU.Load() {
			return nil, nil
		}
	}
	_, clear := c.clearColor()
	comp, err := newCompositor(c.Width, c.Height, samples, clear, false)
	switch {
	case gpuUnsupported(err):
		noGPU.Store(true)
		return nil, nil
	case err != nil:
		return nil, err
	}
	gpuDraws.Store(true)
	return comp, nil
}

// rasterize plays a frame's drawings and averages them.
func (c Composition) rasterize(drawings []*core.Drawing) (*image.RGBA, error) {
	size, scale := c.Size(), c.scale()
	if len(drawings) == 1 {
		return c.pixels(drawings[0], size, scale)
	}
	var sum []uint32
	var out *image.RGBA
	for _, d := range drawings {
		img, err := c.pixels(d, size, scale)
		if err != nil {
			return nil, err
		}
		if sum == nil {
			sum, out = make([]uint32, len(img.Pix)), img
		}
		for i, v := range img.Pix {
			sum[i] += uint32(v)
		}
	}
	n := uint32(len(drawings))
	for i, v := range sum {
		out.Pix[i] = uint8((v + n/2) / n)
	}
	return out, nil
}

// pixels rasterizes d and checks it came out at the composition's size.
func (c Composition) pixels(d *core.Drawing, size core.Size, scale float64) (*image.RGBA, error) {
	img, err := rasterize(d, size, scale)
	if err != nil {
		return nil, err
	}
	if b := img.Bounds(); b.Dx() != c.Width || b.Dy() != c.Height || b.Min != (image.Point{}) {
		// Rounding the size in points may miss a pixel; fit it.
		fit := image.NewRGBA(image.Rect(0, 0, c.Width, c.Height))
		for y := range min(c.Height, b.Dy()) {
			copy(fit.Pix[y*fit.Stride:y*fit.Stride+4*min(c.Width, b.Dx())], img.Pix[img.PixOffset(b.Min.X, b.Min.Y+y):])
		}
		img = fit
	}
	return img, nil
}
