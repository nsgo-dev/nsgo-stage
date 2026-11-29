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

	// origin is the composition's frame this frame's 0 falls on, where
	// the sounds it plays start.
	origin int
	// cues collects the sounds played, nil when they are not collected.
	cues *cueSheet
	// err holds the first error drawing the frame, nil when drawing
	// errors are not collected.
	err *error
}

// fail records an error drawing the frame.
func (f Frame) fail(err error) {
	if f.err != nil && *f.err == nil {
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
	g.origin = f.origin + from
	return g, g.Exact >= 0 && g.Index < count
}

// Sequence calls draw with the shifted frame while a clip of count
// frames starting at from shows, as Shift does, and not otherwise.
func (f Frame) Sequence(from, count int, draw func(Frame)) {
	if g, ok := f.Shift(from, count); ok {
		draw(g)
	}
}

// Loop returns the frame as a clip going round every n frames sees it.
// The sounds it plays start again with each round.
func (f Frame) Loop(n int) Frame {
	if n <= 0 {
		return f
	}
	round := math.Floor(f.Exact / float64(n))
	g := f
	g.Exact = f.Exact - round*float64(n)
	g.Index = min(int(math.Floor(g.Exact+1e-9)), n-1)
	g.Count = n
	g.origin = f.origin + int(round)*n
	return g
}

// Audio plays s during this frame, from where it is at this frame of the
// clip playing it: a sound played inside a Sequence starts with the
// sequence. A composition plays a sound in each frame it is heard.
// Without options it plays at full volume from its start to its end.
func (f Frame) Audio(s *Sound, opts ...AudioOptions) {
	if f.cues == nil || s == nil {
		return
	}
	o := AudioOptions{Volume: 1}
	if len(opts) > 0 {
		o = opts[0]
	}
	g := f
	g.cues, g.err = nil, nil
	f.cues.add(f.origin+f.Index, cue{cueKey: newCueKey(s, f.origin, o), volume: o.Volume, volumeAt: o.VolumeAt, frame: g})
}
