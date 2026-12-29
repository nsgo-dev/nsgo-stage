// Package motion makes videos from compositions written in Go: each frame
// is drawn into a core.Drawing from the frame's time, rendered without a
// window by NSGo's canvas player, and encoded to a video or images.
package motion

import (
	"errors"
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo/core"
)

// Composition is a video: its size, frame rate and length, and how each
// frame is drawn.
type Composition struct {
	// Width and Height are the frames' size in pixels.
	Width, Height int
	// FPS is frames per second, 30 when 0. 29.97, 59.94 and 23.976 are
	// NTSC's rates (30000/1001 and the like) to encoders.
	FPS float64
	// Frames is the video's length in frames.
	Frames int
	// Scale is pixels per point, 1 when 0: a 1920×1080 composition at
	// scale 2 draws in 960×540 points, as a window on a Retina display.
	Scale float64
	// Background fills each frame before Draw, black when unset. A
	// Transparent composition is filled only where Background is set.
	Background core.Color
	// Transparent keeps what Draw leaves unpainted transparent, in PNGs
	// and in the codecs with alpha (ProRes 4444 and VP9); others show it
	// black.
	Transparent bool
	// MotionBlur blurs what moves within a frame, off when Samples < 2.
	MotionBlur MotionBlur
	// Draw draws frame f into d, in points from the top left. It must
	// draw the same frame the same way each time, reading time only
	// from f.
	//
	// Colors must be concrete, here and in all a composition takes: a
	// video has no theme, so resolve a theme's color, or CurrentColor,
	// with Scope.ResolveColor before rendering.
	Draw func(d *core.Drawing, f Frame)
	// Sound is the video's sound track, from its first frame: music
	// rendered with audio.Render, effects and recordings included. Past
	// its end the video is silent, and it is cut at the video's.
	Sound *audio.Sound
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

// ErrInvalidComposition is wrapped by the errors of a composition that
// cannot be rendered.
var ErrInvalidComposition = errors.New("motion: invalid composition")

func (c Composition) fps() float64 {
	if c.FPS == 0 {
		return 30
	}
	return c.FPS
}

func (c Composition) scale() float64 {
	if c.Scale == 0 {
		return 1
	}
	return c.Scale
}

// Size returns the size Draw draws in, in points.
func (c Composition) Size() core.Size {
	s := c.scale()
	return core.Size{Width: core.Points(float64(c.Width) / s), Height: core.Points(float64(c.Height) / s)}
}

// Validate reports why c cannot be rendered, or nil.
func (c Composition) Validate() error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidComposition, fmt.Sprintf(format, args...))
	}
	switch {
	case c.Width <= 0 || c.Height <= 0:
		return bad("size %dx%d is not positive", c.Width, c.Height)
	case c.Width*c.Height > 16<<20:
		return bad("size %dx%d is over 16 Mi pixels", c.Width, c.Height)
	case !(c.fps() > 0) || math.IsInf(c.fps(), 0):
		return bad("FPS %v is not positive", c.FPS)
	case c.Frames <= 0:
		return bad("Frames %d is not positive", c.Frames)
	case !(c.scale() > 0) || math.IsInf(c.scale(), 0):
		return bad("Scale %v is not positive", c.Scale)
	case c.Draw == nil:
		return bad("Draw is nil")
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
func (c Composition) frame(exact float64) Frame {
	index := int(math.Floor(exact + 1e-9))
	return Frame{
		Index:  index,
		Exact:  exact,
		Count:  c.Frames,
		FPS:    c.fps(),
		Size:   c.Size(),
		number: index,
	}
}
