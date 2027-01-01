// Package motion makes videos from timelines written in Go: each frame
// is drawn into a core.Drawing from the frame's time, rendered without a
// window by NSGo's canvas player, and encoded to a video or images.
package motion

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// Timeline is a video as an editor cuts one: tracks of clips, each placed in
// time, over and beside each other. What draws, plays or nests in a clip is its
// Source.
//
// A timeline is a plain value that rendering never changes, so a program may
// cut one from another, and it is a Source too: a clip of a timeline plays it.
//
// Colors must be concrete, here and in all a timeline takes: a video has no
// theme, so resolve a theme's color, or CurrentColor, with Scope.ResolveColor
// before rendering.
type Timeline struct {
	// Width and Height are the frames' size in pixels.
	Width, Height int
	// FPS is frames per second, 30 when 0. 29.97, 59.94 and 23.976 are
	// NTSC's rates (30000/1001 and the like) to encoders.
	FPS float64
	// Scale is pixels per point, 1 when 0: a 1920×1080 timeline at
	// scale 2 draws in 960×540 points, as a window on a Retina display.
	Scale float64
	// Background fills each frame under the tracks, black when unset. A
	// Transparent timeline, or one a clip plays, is filled only where
	// Background is set.
	Background core.Color
	// Transparent keeps what the tracks leave unpainted transparent, in PNGs
	// and in the codecs with alpha (ProRes 4444 and VP9); others show it
	// black.
	Transparent bool
	// MotionBlur blurs what moves within a frame, off when Samples < 2. A
	// timeline a clip plays takes that of the one it plays in.
	MotionBlur MotionBlur
	// Duration is how long the video lasts, cutting clips that go on past
	// it; 0 is until the last clip ends.
	Duration time.Duration
	// Tracks play at the same time, each drawn over the one before it.
	Tracks []Track
}

// MotionBlur blurs what moves as a camera's shutter does: each frame is
// the mean of Samples frames drawn at times spread over the time the
// shutter is open before it.
type MotionBlur struct {
	Samples int
	// Shutter is how long the shutter is open, in degrees of a frame's
	// time: 180, half of it, when 0.
	Shutter float64
}

// ErrInvalidTimeline is wrapped by the errors of a timeline that
// cannot be rendered.
var ErrInvalidTimeline = errors.New("motion: invalid timeline")

func (c Timeline) fps() float64 {
	if c.FPS == 0 {
		return 30
	}
	return c.FPS
}

func (c Timeline) scale() float64 {
	if c.Scale == 0 {
		return 1
	}
	return c.Scale
}

// end returns when the timeline ends, 0 when nothing in it says.
func (c Timeline) end() time.Duration {
	if c.Duration > 0 {
		return c.Duration
	}
	var end time.Duration
	for _, t := range c.Tracks {
		for _, clip := range t.Clips {
			if d, ok := clip.length(); ok {
				end = max(end, clip.At+d)
			}
		}
	}
	return end
}

// Frames returns the timeline's length in frames.
func (c Timeline) Frames() int { return c.FrameAt(c.end()) }

// FrameAt returns the frame that starts nearest to t, where a cut at t falls.
func (c Timeline) FrameAt(t time.Duration) int {
	return int(math.Round(t.Seconds() * c.fps()))
}

// orStill returns c, lasting one frame when nothing in it says how long it
// does, as a static screen does not.
func (c Timeline) orStill() Timeline {
	if c.Duration == 0 && c.end() == 0 {
		c.Duration = time.Duration(math.Ceil(float64(time.Second) / c.fps()))
	}
	return c
}

// Size returns the size the timeline draws in, in points.
func (c Timeline) Size() core.Size {
	s := c.scale()
	return core.Size{Width: core.Points(float64(c.Width) / s), Height: core.Points(float64(c.Height) / s)}
}

// Validate reports why c cannot be rendered, or nil.
func (c Timeline) Validate() error {
	if err := c.validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidTimeline, err)
	}
	return nil
}

// validate is Validate without saying that it is about a timeline, as a source
// in another.
func (c Timeline) validate() error {
	switch {
	case c.Width <= 0 || c.Height <= 0:
		return fmt.Errorf("size %dx%d is not positive", c.Width, c.Height)
	case c.Width*c.Height > 16<<20:
		return fmt.Errorf("size %dx%d is over 16 Mi pixels", c.Width, c.Height)
	case !(c.fps() > 0) || math.IsInf(c.fps(), 0):
		return fmt.Errorf("FPS %v is not positive", c.FPS)
	case !(c.scale() > 0) || math.IsInf(c.scale(), 0):
		return fmt.Errorf("Scale %v is not positive", c.Scale)
	case c.Duration < 0:
		return fmt.Errorf("Duration %v is negative", c.Duration)
	}
	for i, t := range c.Tracks {
		if err := c.validateTrack(t); err != nil {
			return fmt.Errorf("track %d: %w", i, err)
		}
	}
	if c.Frames() <= 0 {
		return errors.New("it has no length: set Duration, its own or that of a clip")
	}
	return nil
}

// frameRate returns the frame rate as a fraction, NTSC's rates as
// multiples of 1000/1001.
func frameRate(fps float64) (num, den int) {
	for _, n := range []int{24, 30, 48, 60, 120} {
		if ntsc := float64(n) * 1000 / 1001; math.Abs(fps-ntsc) < 0.01 {
			return n * 1000, 1001
		}
	}
	if r := math.Round(fps); math.Abs(fps-r) < 1e-9 {
		return int(r), 1
	}
	return int(math.Round(fps * 1000)), 1000
}

// frame returns the Frame at exact, a frame index that is fractional for
// motion blur samples.
func (c Timeline) frame(exact float64) Frame {
	index := int(math.Floor(exact + 1e-9))
	return Frame{
		Index:  index,
		Exact:  exact,
		Count:  c.Frames(),
		FPS:    c.fps(),
		Size:   c.Size(),
		number: index,
	}
}
