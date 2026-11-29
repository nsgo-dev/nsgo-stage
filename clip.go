package motion

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo-media/mediafile"
	"github.com/nsgo-dev/nsgo/core"
)

// Clip is a video file a composition shows: its pictures drawn at the
// frames' times and its sound mixed into the sound track. Open clips
// before rendering and close them after.
type Clip struct {
	reader *mediafile.VideoReader
	info   mediafile.VideoInfo
	// sound is nil when the file has no audio track.
	sound *Sound

	mu sync.Mutex
	// shown is the picture drawn last and when it starts in the file,
	// kept while frames fall on it, as motion blur samples do.
	shown   core.ImageSource
	shownAt time.Duration
}

// ClipOptions set how Frame.Clip plays a clip.
type ClipOptions struct {
	// Start is where in the clip it plays from.
	Start time.Duration
	// Loop plays it again from Start each time it ends; otherwise its
	// last picture stays.
	Loop bool
	// Volume multiplies its sound, as AudioOptions.Volume does.
	Volume float64
}

// pictureVersion tells the pictures given to drawings apart, so a
// renderer caching images never shows one in another's place.
var pictureVersion atomic.Uint64

// OpenClip opens the video file at path, in any format nsgo-media's
// FFmpeg reads, and decodes its sound into memory.
func OpenClip(path string) (*Clip, error) {
	r, err := mediafile.OpenVideo(path, mediafile.ReadConfig{Hardware: true})
	if err != nil {
		return nil, err
	}
	c := &Clip{reader: r, info: r.Info()}
	if c.sound, err = OpenSound(path); err != nil {
		// mediafile has no error value for a file without sound.
		if !strings.Contains(err.Error(), "no audio track") {
			r.Close()
			return nil, err
		}
		c.sound = nil
	}
	return c, nil
}

// Close releases the file.
func (c *Clip) Close() error { return c.reader.Close() }

// Size returns the size of the clip's pictures in pixels, upright.
func (c *Clip) Size() (width, height int) { return c.info.Width, c.info.Height }

// Duration returns how long the clip's pictures play, 0 when the file
// does not say.
func (c *Clip) Duration() time.Duration { return c.info.Duration }

// Sound returns the clip's sound, nil when it has none.
func (c *Clip) Sound() *Sound { return c.sound }

// at returns the time in the file the clip shows at t of its playing.
func (c *Clip) at(t time.Duration, o ClipOptions) time.Duration {
	t = max(t, 0) + o.Start
	if o.Loop && c.info.Duration > o.Start {
		t = o.Start + (t-o.Start)%(c.info.Duration-o.Start)
	}
	return t
}

// picture returns the clip's picture at t in the file.
func (c *Clip) picture(t time.Duration) (core.ImageSource, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	img, at, err := c.reader.Frame(t)
	if err != nil {
		return core.ImageSource{}, err
	}
	if c.shown.Pixels != nil && at == c.shownAt {
		return c.shown, nil
	}
	rgba, ok := img.(*image.RGBA)
	if !ok {
		rgba = image.NewRGBA(img.Bounds())
		draw.Draw(rgba, rgba.Rect, img, img.Bounds().Min, draw.Src)
	}
	// Drawings take premultiplied pixels, as image.RGBA holds them.
	c.shown = core.ImageSource{Pixels: rgba, Version: pictureVersion.Add(1)}
	c.shownAt = at
	return c.shown, nil
}

// Clip draws c stretched into the rectangle x, y, w, h as it shows at
// this frame of the clip playing it, and plays its sound, as Audio does:
// a clip played inside a Sequence starts with the sequence. Without
// options it plays from its start at full volume. A picture that fails
// to decode fails the render.
func (f Frame) Clip(d *core.Drawing, c *Clip, x, y, w, h float32, opts ...ClipOptions) {
	if c == nil {
		return
	}
	o := ClipOptions{Volume: 1}
	if len(opts) > 0 {
		o = opts[0]
	}
	if f.cues != nil {
		// Recording the sound alone; the pictures are not drawn.
		f.Audio(c.sound, AudioOptions{Volume: o.Volume, Start: o.Start, Loop: o.Loop})
		return
	}
	img, err := c.picture(c.at(seconds(f.Seconds()), o))
	if err != nil {
		f.fail(fmt.Errorf("motion: clip at %v: %w", f.Time(), err))
		return
	}
	d.DrawImageIn(img, x, y, w, h)
}

// seconds converts seconds into a duration, rounded to the nanosecond.
func seconds(s float64) time.Duration {
	return time.Duration(math.Round(s * float64(time.Second)))
}
