package motion

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// Frame is the frame being drawn and its time. A composition reads time
// only from it.
type Frame struct {
	// Index is the frame's number from 0.
	Index int
	// Exact is the frame's position in frames: Index, or a fraction
	// past it for a motion blur sample.
	Exact float64
	// Count is the number of frames: the composition's, or a sequence's.
	Count int
	// FPS is frames per second.
	FPS float64
	// Size is the composition's size in points.
	Size core.Size

	// err holds the first error drawing the frame, nil when drawing
	// errors are not collected.
	err *error
	// pics are the render's pictures, nil outside a render.
	pics *pictures
	// effects are the frame's GPU effects (backdrop blur, glass, 3D), nil outside a render.
	effects *effects
	// number is the frame's number in the composition, whatever part of it
	// a sequence sees, and that of the whole frame for a motion blur sample.
	number int
	// unseen is what Unseen reports.
	unseen bool
}

// Unseen reports that the frame is drawn only to find its text, as Check
// does, and its pixels are never looked at. A source of images that takes
// long to make one, as a 3D renderer does, may then draw an empty image in
// its place; the text drawn and where it goes must stay the same.
func (f Frame) Unseen() bool { return f.unseen }

// Fail records an error drawing the frame, stopping the render with it.
// External frame sources such as 3D renderers call Fail when a frame cannot
// be produced.
func (f Frame) Fail(err error) {
	if err != nil && f.err != nil && *f.err == nil {
		*f.err = err
	}
}

// Time returns the frame's time from its 0.
func (f Frame) Time() time.Duration {
	return time.Duration(f.Seconds() * float64(time.Second))
}

// Seconds returns the frame's time from its 0 in seconds.
func (f Frame) Seconds() float64 { return f.Exact / f.FPS }

// Progress returns how far the frame is from the first to the last:
// 0 at the first, 1 at the last.
func (f Frame) Progress() float64 {
	if f.Count <= 1 {
		return 0
	}
	return min(max(f.Exact/float64(f.Count-1), 0), 1)
}

// Interpolate maps the frame's position from the frames in to the
// values out, as the package's Interpolate does.
func (f Frame) Interpolate(in, out []float64, opts ...Interpolation) float64 {
	return Interpolate(f.Exact, in, out, opts...)
}

// InterpolateColor maps the frame's position from the frames in to the
// colors out, as the package's InterpolateColor does.
func (f Frame) InterpolateColor(in []float64, out []core.Color, opts ...Interpolation) core.Color {
	return InterpolateColor(f.Exact, in, out, opts...)
}

// Spring returns where a spring released from 0 at the frame's 0 is
// at this frame on its way to 1: past 1 where it overshoots, and 0
// before it starts.
func (f Frame) Spring(c core.SpringConfig) float64 {
	return Spring(f.Seconds(), c)
}

// Shift returns the frame as a clip of count frames starting at from
// sees it, counting from 0 at from, and whether the clip shows it.
// A count of 0 or less runs the clip to the end.
func (f Frame) Shift(from, count int) (Frame, bool) {
	if count <= 0 {
		count = f.Count - from
	}
	g := f
	g.Exact = f.Exact - float64(from)
	g.Index = int(math.Floor(g.Exact + 1e-9))
	g.Count = count
	return g, g.Exact >= 0 && g.Index < count
}

// Sequence calls draw with the shifted frame while a clip of count
// frames starting at from shows, as Shift does, and not otherwise.
func (f Frame) Sequence(from, count int, draw func(Frame)) {
	if g, ok := f.Shift(from, count); ok {
		draw(g)
	}
}

// Stagger returns the frame as item i of several sees it, each starting
// gap frames after the one before: the item animates by the frame it gets,
// counting from 0 at its own start. Before that Exact is negative, where
// Interpolate clamps and Spring is 0.
func (f Frame) Stagger(i int, gap float64) Frame {
	late := float64(i) * gap
	g := f
	g.Exact = f.Exact - late
	g.Index = int(math.Floor(g.Exact + 1e-9))
	g.Count = max(f.Count-int(math.Ceil(late)), 1)
	return g
}

// Loop returns the frame as a clip going round every n frames sees it.
func (f Frame) Loop(n int) Frame {
	if n <= 0 {
		return f
	}
	round := math.Floor(f.Exact / float64(n))
	g := f
	g.Exact = f.Exact - round*float64(n)
	g.Index = min(int(math.Floor(g.Exact+1e-9)), n-1)
	g.Count = n
	return g
}
