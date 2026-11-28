package motion

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
)

// Codec is a video's codec.
type Codec string

const (
	H264       Codec = "h264"
	HEVC       Codec = "hevc"
	ProRes     Codec = "prores"
	ProRes4444 Codec = "prores4444"
	VP9        Codec = "vp9"
)

// alpha reports whether c keeps a transparent composition's alpha.
func (c Codec) alpha() bool { return c == ProRes4444 || c == VP9 }

// ErrNoVideoWriter means no video file writer is available: nsgo-media
// does not yet publish one.
var ErrNoVideoWriter = errors.New("motion: no video file writer")

// container is a video file's format, from its extension.
type container string

const (
	mp4  container = "mp4"
	mov  container = "mov"
	webm container = "webm"
)

// containers lists the codecs each container takes, the default first.
var containers = map[container][]Codec{
	mp4:  {H264, HEVC},
	mov:  {H264, HEVC, ProRes, ProRes4444},
	webm: {VP9},
}

// videoConfig is what a video writer writes.
type videoConfig struct {
	Path      string
	Container container
	Codec     Codec
	Width     int
	Height    int
	// RateNum/RateDen frames per second.
	RateNum, RateDen int
	Bitrate          int
	Quality          int
	// Alpha keeps the frames' alpha; the frames are then *image.NRGBA.
	Alpha bool
	// Audio is the sound track, interleaved stereo at SampleRate, or nil.
	Audio        []float32
	AudioBitrate int
}

// videoWriter writes a video file frame by frame.
type videoWriter interface {
	WriteFrame(img image.Image) error
	// Close finishes the file; Abort stops without finishing it.
	Close() error
	Abort()
}

// openVideo opens the video writer. nsgo-media has no public writer yet.
var openVideo = func(videoConfig) (videoWriter, error) { return nil, ErrNoVideoWriter }

// Video renders the composition into a video file at path: an MP4
// (.mp4, .m4v), a QuickTime movie (.mov) or a WebM (.webm). The frames
// go into a temporary file beside path, which becomes path once the
// video is whole and is removed on an error or when ctx ends. The
// sounds the frames play are mixed into its sound track; a video that
// plays none has no sound track.
func Video(ctx context.Context, comp Composition, path string, opts Options) error {
	if err := comp.Validate(); err != nil {
		return err
	}
	from, to, err := opts.span(comp)
	if err != nil {
		return err
	}
	cfg, err := videoConfigFor(comp, path, opts)
	if err != nil {
		return err
	}
	cfg.Audio = comp.soundTrack(from, to)

	ext := filepath.Ext(path)
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+strings.TrimSuffix(filepath.Base(path), ext)+".*.partial"+ext)
	if err != nil {
		return err
	}
	cfg.Path = tmp.Name()
	tmp.Close()
	done := false
	defer func() {
		if !done {
			os.Remove(cfg.Path)
		}
	}()

	w, err := openVideo(cfg)
	if err != nil {
		return err
	}
	err = Frames(ctx, comp, opts, func(_ int, img *image.RGBA) error {
		if cfg.Alpha {
			return w.WriteFrame(straight(img))
		}
		return w.WriteFrame(img)
	})
	if err != nil {
		w.Abort()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(cfg.Path, path); err != nil {
		return err
	}
	done = true
	return nil
}

func videoConfigFor(comp Composition, path string, opts Options) (videoConfig, error) {
	var c container
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v":
		c = mp4
	case ".mov":
		c = mov
	case ".webm":
		c = webm
	default:
		return videoConfig{}, fmt.Errorf("motion: %q is not an MP4, MOV or WebM file", path)
	}
	codec := opts.Codec
	if codec == "" {
		codec = containers[c][0]
	}
	ok := false
	for _, k := range containers[c] {
		ok = ok || k == codec
	}
	if !ok {
		return videoConfig{}, fmt.Errorf("motion: a %s file cannot hold %s", c, codec)
	}
	if codec != ProRes && codec != ProRes4444 && (comp.Width%2 != 0 || comp.Height%2 != 0) {
		return videoConfig{}, fmt.Errorf("motion: %s needs an even size, not %dx%d", codec, comp.Width, comp.Height)
	}
	num, den := frameRate(comp.fps())
	return videoConfig{
		Container:    c,
		Codec:        codec,
		Width:        comp.Width,
		Height:       comp.Height,
		RateNum:      num,
		RateDen:      den,
		Bitrate:      opts.Bitrate,
		Quality:      opts.Quality,
		Alpha:        comp.Transparent && codec.alpha(),
		AudioBitrate: opts.AudioBitrate,
	}, nil
}

// soundTrack records frames from up to before to for their sounds alone
// and mixes them.
func (c Composition) soundTrack(from, to int) []float32 {
	var cues cueSheet
	var d core.Drawing
	for i := from; i < to; i++ {
		f := c.frame(float64(i))
		f.cues = &cues
		c.Draw(&d, f)
		d.Reset()
	}
	return cues.mix(from, to, c.fps())
}

// straight returns img with its alpha no longer premultiplied.
func straight(img *image.RGBA) *image.NRGBA {
	out := image.NewNRGBA(img.Rect)
	for i := 0; i < len(img.Pix); i += 4 {
		a := uint32(img.Pix[i+3])
		out.Pix[i+3] = uint8(a)
		if a == 0 {
			continue
		}
		for j := range 3 {
			out.Pix[i+j] = uint8(min((uint32(img.Pix[i+j])*255+a/2)/a, 255))
		}
	}
	return out
}
