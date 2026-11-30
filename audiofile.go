package motion

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo-media/mediafile"
)

// Audio renders the composition's sound track alone into an audio file
// at path: the 48 kHz stereo mix Video puts beside the frames. A WAV
// (.wav) of 16-bit samples is written here; an AAC in MP4 (.m4a) or ADTS
// (.aac), or an MP3 (.mp3), is encoded through nsgo-media at
// Options.AudioBitrate. A composition that plays no sound gives silence as
// long as its frames. The file appears at path only once it is whole; an
// error or the end of ctx leaves none.
func Audio(ctx context.Context, comp Composition, path string, opts Options) error {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".wav", ".m4a", ".aac", ".mp3":
	default:
		return fmt.Errorf("motion: %q is not a WAV, AAC or MP3 file", path)
	}
	if err := comp.Validate(); err != nil {
		return err
	}
	from, to, err := opts.span(comp)
	if err != nil {
		return err
	}
	// The sound pass measures text, as frames do.
	fonts.RLock()
	defer fonts.RUnlock()
	track := comp.soundTrack(from, to)
	if track == nil {
		track = make([]float32, 2*(sampleAt(to, comp.fps())-sampleAt(from, comp.fps())))
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if ext == ".wav" {
		return writeFile(ctx, path, func(w io.Writer) error { return writeWAV(w, track) })
	}
	return encodeAudio(ctx, path, track, opts.AudioBitrate)
}

// encodeAudio encodes a sound track into the file at path through
// mediafile, a second of it at a time so that ctx can stop it.
func encodeAudio(ctx context.Context, path string, track []float32, bitrate int) error {
	w, err := mediafile.CreateAudio(path, mediafile.AudioConfig{SampleRate: SampleRate, Channels: 2, Bitrate: bitrate})
	if err != nil {
		return err
	}
	for len(track) > 0 && err == nil {
		if err = ctx.Err(); err != nil {
			break
		}
		n := min(len(track), 2*SampleRate)
		err = w.WriteAudio(track[:n])
		track = track[n:]
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		w.Abort()
		return err
	}
	return w.Close()
}

// writeWAV writes interleaved stereo samples at SampleRate as 16-bit PCM,
// clipping those beyond full scale.
func writeWAV(w io.Writer, samples []float32) error {
	const channels, bytes = 2, 2
	size := len(samples) * bytes
	header := []any{
		[4]byte{'R', 'I', 'F', 'F'}, uint32(36 + size), [4]byte{'W', 'A', 'V', 'E'},
		[4]byte{'f', 'm', 't', ' '}, uint32(16), uint16(1), uint16(channels),
		uint32(SampleRate), uint32(SampleRate * channels * bytes), uint16(channels * bytes), uint16(8 * bytes),
		[4]byte{'d', 'a', 't', 'a'}, uint32(size),
	}
	for _, v := range header {
		if err := binary.Write(w, binary.LittleEndian, v); err != nil {
			return err
		}
	}
	buf := make([]byte, 0, 4096)
	for i, s := range samples {
		v := int16(math.Round(float64(max(-1, min(1, s))) * math.MaxInt16))
		buf = binary.LittleEndian.AppendUint16(buf, uint16(v))
		if len(buf) == cap(buf) || i == len(samples)-1 {
			if _, err := w.Write(buf); err != nil {
				return err
			}
			buf = buf[:0]
		}
	}
	return nil
}
