package engine

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/audio/internal/score"
)

func TestWAVEncoding16And24Bit(t *testing.T) {
	buf := NewPCMBuffer(44100, 128)
	for f := 0; f < buf.Frames(); f++ {
		phase := 2.0 * math.Pi * 440.0 * float64(f) / float64(buf.SampleRate)
		buf.Samples[f*2] = float32(0.75 * math.Sin(phase))
		buf.Samples[f*2+1] = float32(-0.5 * math.Cos(phase))
	}

	for _, bitDepth := range []int{16, 24} {
		t.Run(func() string {
			if bitDepth == 16 {
				return "16bit"
			}
			return "24bit"
		}(), func(t *testing.T) {
			raw, err := EncodeWAV(buf, bitDepth)
			if err != nil {
				t.Fatalf("EncodeWAV(%d) failed: %v", bitDepth, err)
			}

			bytesPerSample := bitDepth / 8
			wantDataSize := uint32(buf.Frames() * buf.Channels * bytesPerSample)
			if len(raw) != int(44+wantDataSize) {
				t.Fatalf("wav length = %d, want %d", len(raw), 44+wantDataSize)
			}
			if string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" || string(raw[12:16]) != "fmt " || string(raw[36:40]) != "data" {
				t.Fatalf("invalid RIFF/WAVE chunk markers")
			}
			if got := binary.LittleEndian.Uint32(raw[4:8]); got != 36+wantDataSize {
				t.Fatalf("RIFF size = %d, want %d", got, 36+wantDataSize)
			}
			if got := binary.LittleEndian.Uint16(raw[20:22]); got != 1 {
				t.Fatalf("audio format = %d, want 1 (PCM)", got)
			}
			if got := binary.LittleEndian.Uint16(raw[22:24]); got != 2 {
				t.Fatalf("channels = %d, want 2", got)
			}
			if got := binary.LittleEndian.Uint32(raw[24:28]); got != 44100 {
				t.Fatalf("sample rate = %d, want 44100", got)
			}
			if got := binary.LittleEndian.Uint16(raw[34:36]); got != uint16(bitDepth) {
				t.Fatalf("bit depth = %d, want %d", got, bitDepth)
			}
			if got := binary.LittleEndian.Uint32(raw[40:44]); got != wantDataSize {
				t.Fatalf("data size = %d, want %d", got, wantDataSize)
			}

			// Decode samples back and confirm quantization accuracy.
			payload := raw[44:]
			maxErr := 0.0
			for i, want := range buf.Samples {
				var got float64
				if bitDepth == 16 {
					v := int16(binary.LittleEndian.Uint16(payload[i*2 : i*2+2]))
					got = float64(v) / 32767.0
				} else {
					b0 := uint32(payload[i*3])
					b1 := uint32(payload[i*3+1])
					b2 := uint32(payload[i*3+2])
					u := b0 | (b1 << 8) | (b2 << 16)
					if u&0x800000 != 0 {
						u |= 0xFF000000
					}
					got = float64(int32(u)) / 8388607.0
				}
				if diff := math.Abs(got - float64(want)); diff > maxErr {
					maxErr = diff
				}
			}
			tol := 1.0 / 32767.0
			if bitDepth == 24 {
				tol = 1.0 / 8388607.0
			}
			if maxErr > tol*1.1 {
				t.Fatalf("decoded sample max error = %g exceeds tolerance %g", maxErr, tol)
			}
		})
	}

	// Verify ExportScoreWAV writes a valid non-empty file.
	sc := score.NewScore("export-test", 120, 1)
	sc.AddTrack("piano", "piano", 0).AddNote(0, 1.0, 60, 0.8)
	outPath := filepath.Join(t.TempDir(), "track.wav")
	if err := ExportScoreWAV(outPath, sc, RenderOptions{SampleRate: 22050, TailSeconds: 0.5}, 16); err != nil {
		t.Fatalf("ExportScoreWAV failed: %v", err)
	}
	info, err := os.Stat(outPath)
	if err != nil {
		t.Fatalf("stat exported wav: %v", err)
	}
	if info.Size() <= 44 {
		t.Fatalf("exported wav unexpectedly small: %d bytes", info.Size())
	}

	// Validation errors.
	if _, err := EncodeWAV(nil, 16); err == nil {
		t.Fatalf("expected error for nil buffer")
	}
	if _, err := EncodeWAV(buf, 8); err == nil {
		t.Fatalf("expected error for unsupported 8-bit depth")
	}
}
