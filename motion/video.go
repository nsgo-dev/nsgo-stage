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

// alpha reports whether c keeps a transparent timeline's alpha.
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

// Video renders the timeline into a video file at path: an MP4
// (.mp4, .m4v), a QuickTime movie (.mov) or a WebM (.webm), through
// nsgo-media. The file appears at path only once the video is whole; an
// error or the end of ctx leaves none. What Timeline.Sound returns is its
// sound track, AAC or Opus in WebM; a timeline without sound gives a video
// without a sound track.
func Video(ctx context.Context, tl Timeline, path string, opts Options) error {
	if err := tl.Validate(); err != nil {
		return err
	}
	from, to, err := opts.span(tl)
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
	num, den := frameRate(tl.fps())
	cfg := mediafile.VideoConfig{Video: mediafile.VideoStream{
		Codec:   string(codec),
		Width:   tl.Width,
		Height:  tl.Height,
		RateNum: num,
		RateDen: den,
		Bitrate: opts.Bitrate,
		Quality: opts.Quality,
		Alpha:   tl.Transparent && codec.alpha(),
	}}
	track, err := tl.soundTrack(from, to)
	if err != nil {
		return err
	}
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
	first := sampleAt(from, tl.fps())
	err = renderFrames(ctx, tl, opts, start, func(i int, img *image.RGBA) error {
		if err := w.WriteVideo(img); err != nil {
			return err
		}
		if track == nil {
			return nil
		}
		// The frame's samples go in beside it, for the muxer to
		// interleave.
		begin, end := sampleAt(i, tl.fps())-first, sampleAt(i+1, tl.fps())-first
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

// soundTrack returns the timeline's sound from the first sample of
// frame from up to before frame to, silent past the sound's end, or nil
// when it has no sound.
func (c Timeline) soundTrack(from, to int) ([]float32, error) {
	snd, err := c.Sound()
	if snd == nil || err != nil {
		return nil, err
	}
	first := sampleAt(from, c.fps())
	out := make([]float32, 2*(sampleAt(to, c.fps())-first))
	src := snd.Samples()
	if 2*first < len(src) {
		copy(out, src[2*first:])
	}
	return out, nil
}

// sampleAt returns the first sample of a frame.
func sampleAt(frame int, fps float64) int {
	return int(math.Round(float64(frame) * audio.SampleRate / fps))
}
