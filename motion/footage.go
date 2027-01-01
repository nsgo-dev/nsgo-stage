package motion

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo-media/mediafile"
	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo/core"
)

// Footage is a video file, the source of clips that play its pictures and its
// sound. Open footage before rendering and close it after. Several clips may
// play one, but each that shows another part of it at the same time, or plays
// backward, seeks for every picture: open the file again for such a clip, and
// encode long stretches to play backward with few frames between keyframes.
type Footage struct {
	reader *mediafile.VideoReader
	info   mediafile.VideoInfo
	// heard decodes the sound the first time it is asked for.
	heard func() (*audio.Sound, error)

	mu sync.Mutex
	// shown is the picture drawn last and when it starts in the file,
	// kept while frames fall on it, as motion blur samples do.
	shown   core.ImageSource
	shownAt time.Duration
}

// FootageOptions set how Frame.Footage plays footage.
type FootageOptions struct {
	// Start is where in the footage it plays from.
	Start time.Duration
	// Loop plays it again from Start each time it ends; otherwise its
	// last picture stays.
	Loop bool
}

// pictureVersion tells the pictures given to drawings apart, so a
// renderer caching images never shows one in another's place.
var pictureVersion atomic.Uint64

// OpenFootage opens the video file at path, in any format nsgo-media's
// FFmpeg reads.
func OpenFootage(path string) (*Footage, error) {
	r, err := mediafile.OpenVideo(path, mediafile.ReadConfig{Hardware: true})
	if err != nil {
		return nil, err
	}
	return &Footage{reader: r, info: r.Info(), heard: sync.OnceValues(func() (*audio.Sound, error) {
		snd, err := audio.OpenSound(path)
		if errors.Is(err, audio.ErrNoAudio) {
			return nil, nil
		}
		return snd, err
	})}, nil
}

// Close releases the file.
func (v *Footage) Close() error { return v.reader.Close() }

// Sound returns the footage's sound, nil when the file has none, to draw or to
// play apart from its pictures. It is decoded whole into memory the first time
// it is asked for, by a render of a clip that plays it or here.
func (v *Footage) Sound() (*audio.Sound, error) { return v.heard() }

// Size returns the size of the footage's pictures in pixels, upright.
func (v *Footage) Size() (width, height int) { return v.info.Width, v.info.Height }

// Duration returns how long the footage's pictures play, 0 when the file
// does not say.
func (v *Footage) Duration() time.Duration { return v.info.Duration }

// at returns the time in the file the footage shows at t of its playing.
func (v *Footage) at(t time.Duration, o FootageOptions) time.Duration {
	t = max(t, 0) + o.Start
	if o.Loop && v.info.Duration > o.Start {
		t = o.Start + (t-o.Start)%(v.info.Duration-o.Start)
	}
	return t
}

// picture returns the footage's picture at t in the file.
func (v *Footage) picture(t time.Duration) (core.ImageSource, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	img, at, err := v.reader.Frame(t)
	if err != nil {
		return core.ImageSource{}, err
	}
	if v.shown.Pixels != nil && at == v.shownAt {
		return v.shown, nil
	}
	rgba, ok := img.(*image.RGBA)
	if !ok {
		rgba = image.NewRGBA(img.Bounds())
		draw.Draw(rgba, rgba.Rect, img, img.Bounds().Min, draw.Src)
	}
	// Drawings take premultiplied pixels, as image.RGBA holds them.
	v.shown = core.ImageSource{Pixels: rgba, Version: pictureVersion.Add(1)}
	v.shownAt = at
	return v.shown, nil
}

// Footage draws v stretched into the rectangle x, y, w, h as it shows at this
// frame, for a Draw that shows it in a shape or a place a footage's Style cannot.
// It is silent, as a Draw is: play v.Sound on a track beside it. Without
// options it plays from its start. A picture that fails to decode fails the
// render.
func (f Frame) Footage(d *core.Drawing, v *Footage, x, y, w, h float32, opts ...FootageOptions) {
	if v == nil {
		return
	}
	if f.unseen {
		return
	}
	var o FootageOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	img, err := v.picture(v.at(seconds(f.Seconds()), o))
	if err != nil {
		f.Fail(fmt.Errorf("motion: footage at %v: %w", f.Time(), err))
		return
	}
	d.DrawImageIn(img, x, y, w, h)
}

// seconds converts seconds into a duration, rounded to the nanosecond.
func seconds(s float64) time.Duration {
	return time.Duration(math.Round(s * float64(time.Second)))
}
