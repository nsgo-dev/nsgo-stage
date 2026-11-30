package motion

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"
)

// Audio renders the composition's sound track alone into an audio file
// at path: the 48 kHz stereo mix Video puts beside the frames, as a WAV
// (.wav) of 16-bit samples. A composition that plays no sound gives
// silence as long as its frames. The file appears at path only once it is
// whole; an error or the end of ctx leaves none.
func Audio(ctx context.Context, comp Composition, path string, opts Options) error {
	if !strings.EqualFold(filepath.Ext(path), ".wav") {
		return fmt.Errorf("motion: %q is not a WAV file", path)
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
	return writeFile(ctx, path, func(w io.Writer) error { return writeWAV(w, track) })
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
