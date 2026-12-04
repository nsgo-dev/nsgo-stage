package motion

import (
	"context"
	"image"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-media/mediafile"
	"github.com/nsgo-dev/nsgo-stage/audio"
)

// Codec is a video's codec.
type Codec string

const (
	H264       Codec = mediafile.H264
	HEVC       Codec = mediafile.HEVC
	ProRes     Codec = mediafile.ProRes
	ProRes4444 Codec = mediafile.ProRes4444
	VP9        Codec = mediafile.VP9
)

// alpha reports whether c keeps a transparent composition's alpha.
func (c Codec) alpha() bool { return c == ProRes4444 || c == VP9 }

// videoWriter writes a video file; mediafile.VideoWriter is one.
type videoWriter interface {
	WriteVideo(img image.Image) error
	WriteAudio(samples []float32) error
	// Close finishes the file at its path; Abort leaves none there.
	Close() error
	Abort() error
}

// openVideo starts writing a video file.
var openVideo = func(path string, cfg mediafile.VideoConfig) (videoWriter, error) {
	return mediafile.CreateVideo(path, cfg)
}

// Video renders the composition into a video file at path: an MP4
// (.mp4, .m4v), a QuickTime movie (.mov) or a WebM (.webm), through
// nsgo-media. The file appears at path only once the video is whole; an
// error or the end of ctx leaves none. The composition's Sound is its
// sound track, AAC or Opus in WebM; a composition without one gives a
// video without a sound track.
func Video(ctx context.Context, comp Composition, path string, opts Options) error {
	if err := comp.Validate(); err != nil {
		return err
	}
	from, to, err := opts.span(comp)
	if err != nil {
		return err
	}
	start := time.Now()
	codec := opts.Codec
	if codec == "" {
		codec = H264
		if strings.EqualFold(filepath.Ext(path), ".webm") {
			codec = VP9
		}
	}
	num, den := frameRate(comp.fps())
	cfg := mediafile.VideoConfig{Video: mediafile.VideoStream{
		Codec:   string(codec),
		Width:   comp.Width,
		Height:  comp.Height,
		RateNum: num,
		RateDen: den,
		Bitrate: opts.Bitrate,
		Quality: opts.Quality,
		Alpha:   comp.Transparent && codec.alpha(),
	}}
	track := comp.soundTrack(from, to)
	if track != nil {
		cfg.Audio = &mediafile.AudioStream{SampleRate: audio.SampleRate, Channels: 2, Bitrate: opts.AudioBitrate}
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	w, err := openVideo(path, cfg)
	if err != nil {
		return err
	}
	first := sampleAt(from, comp.fps())
	err = renderFrames(ctx, comp, opts, start, func(i int, img *image.RGBA) error {
		if err := w.WriteVideo(img); err != nil {
			return err
		}
		if track == nil {
			return nil
		}
		// The frame's samples go in beside it, for the muxer to
		// interleave.
		begin, end := sampleAt(i, comp.fps())-first, sampleAt(i+1, comp.fps())-first
		return w.WriteAudio(track[2*begin : 2*end])
	})
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		w.Abort()
		return err
	}
	return w.Close()
}

// soundTrack returns the composition's sound from the first sample of
// frame from up to before frame to, silent past the sound's end, or nil
// when it has no sound.
func (c Composition) soundTrack(from, to int) []float32 {
	if c.Sound == nil {
		return nil
	}
	first := sampleAt(from, c.fps())
	out := make([]float32, 2*(sampleAt(to, c.fps())-first))
	src := c.Sound.Samples()
	if 2*first < len(src) {
		copy(out, src[2*first:])
	}
	return out
}

// sampleAt returns the first sample of a frame.
func sampleAt(frame int, fps float64) int {
	return int(math.Round(float64(frame) * audio.SampleRate / fps))
}
