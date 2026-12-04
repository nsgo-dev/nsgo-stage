package engine

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"

	"github.com/nsgo-dev/nsgo-stage/audio/internal/score"
)

// WriteWAV encodes buf as a canonical RIFF/WAVE PCM stream (16-bit or 24-bit
// signed little-endian integer samples) and writes it to w.
func WriteWAV(w io.Writer, buf *PCMBuffer, bitDepth int) error {
	if w == nil {
		return errors.New("wav writer is nil")
	}
	if buf == nil {
		return errors.New("pcm buffer is nil")
	}
	if buf.SampleRate <= 0 {
		return fmt.Errorf("invalid sample rate: %d", buf.SampleRate)
	}
	if buf.Channels <= 0 || buf.Channels > 2 {
		return fmt.Errorf("unsupported channel count: %d", buf.Channels)
	}
	if bitDepth == 0 {
		bitDepth = DefaultBitDepth
	}
	if bitDepth != 16 && bitDepth != 24 {
		return fmt.Errorf("unsupported WAV bit depth: %d (expected 16 or 24)", bitDepth)
	}

	bytesPerSample := bitDepth / 8
	numSamples := buf.Frames() * buf.Channels
	dataSize := uint64(numSamples) * uint64(bytesPerSample)
	if dataSize > math.MaxUint32-36 {
		return fmt.Errorf("wav payload too large: %d bytes", dataSize)
	}

	blockAlign := uint16(buf.Channels * bytesPerSample)
	byteRate := uint32(buf.SampleRate) * uint32(blockAlign)

	var header [44]byte
	copy(header[0:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], uint32(36+dataSize))
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16) // PCM fmt chunk size
	binary.LittleEndian.PutUint16(header[20:22], 1)  // PCM format tag
	binary.LittleEndian.PutUint16(header[22:24], uint16(buf.Channels))
	binary.LittleEndian.PutUint32(header[24:28], uint32(buf.SampleRate))
	binary.LittleEndian.PutUint32(header[28:32], byteRate)
	binary.LittleEndian.PutUint16(header[32:34], blockAlign)
	binary.LittleEndian.PutUint16(header[34:36], uint16(bitDepth))
	copy(header[36:40], "data")
	binary.LittleEndian.PutUint32(header[40:44], uint32(dataSize))

	if _, err := w.Write(header[:]); err != nil {
		return fmt.Errorf("write wav header: %w", err)
	}

	// Write payload in chunked scratch buffer for low allocation overhead.
	const chunkSamples = 4096
	scratch := make([]byte, chunkSamples*bytesPerSample)
	samples := buf.Samples[:numSamples]

	for off := 0; off < numSamples; off += chunkSamples {
		end := min(off+chunkSamples, numSamples)
		chunk := samples[off:end]
		outLen := len(chunk) * bytesPerSample
		if bitDepth == 16 {
			for i, s := range chunk {
				v := floatToInt16(s)
				binary.LittleEndian.PutUint16(scratch[i*2:i*2+2], uint16(v))
			}
		} else {
			for i, s := range chunk {
				v := floatToInt24(s)
				scratch[i*3] = byte(v)
				scratch[i*3+1] = byte(v >> 8)
				scratch[i*3+2] = byte(v >> 16)
			}
		}
		if _, err := w.Write(scratch[:outLen]); err != nil {
			return fmt.Errorf("write wav samples: %w", err)
		}
	}
	return nil
}

// EncodeWAV encodes buf into an in-memory RIFF/WAVE byte slice.
func EncodeWAV(buf *PCMBuffer, bitDepth int) ([]byte, error) {
	var out bytes.Buffer
	if buf != nil {
		bps := bitDepth / 8
		if bitDepth == 0 {
			bps = DefaultBitDepth / 8
		}
		out.Grow(44 + buf.Frames()*buf.Channels*bps)
	}
	if err := WriteWAV(&out, buf, bitDepth); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ExportWAVFile writes buf as a WAV file to path.
func ExportWAVFile(path string, buf *PCMBuffer, bitDepth int) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create wav file %q: %w", path, err)
	}
	writeErr := WriteWAV(f, buf, bitDepth)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return fmt.Errorf("close wav file %q: %w", path, closeErr)
	}
	return nil
}

// RenderWAV renders s with opts and writes the resulting WAV stream to w.
func RenderWAV(w io.Writer, s *score.Score, opts RenderOptions, bitDepth int) error {
	buf, err := Render(s, opts)
	if err != nil {
		return err
	}
	return WriteWAV(w, buf, bitDepth)
}

// ExportScoreWAV renders s with opts and writes the resulting WAV file to path.
func ExportScoreWAV(path string, s *score.Score, opts RenderOptions, bitDepth int) error {
	buf, err := Render(s, opts)
	if err != nil {
		return err
	}
	return ExportWAVFile(path, buf, bitDepth)
}

func floatToInt16(s float32) int16 {
	v := float64(s)
	if math.IsNaN(v) {
		return 0
	}
	if v > 1.0 {
		v = 1.0
	} else if v < -1.0 {
		v = -1.0
	}
	q := int32(math.Round(v * 32767.0))
	if q > 32767 {
		q = 32767
	} else if q < -32768 {
		q = -32768
	}
	return int16(q)
}

func floatToInt24(s float32) int32 {
	v := float64(s)
	if math.IsNaN(v) {
		return 0
	}
	if v > 1.0 {
		v = 1.0
	} else if v < -1.0 {
		v = -1.0
	}
	q := int32(math.Round(v * 8388607.0))
	if q > 8388607 {
		q = 8388607
	} else if q < -8388608 {
		q = -8388608
	}
	return q
}
