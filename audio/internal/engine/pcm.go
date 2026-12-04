package engine

import (
	"math"
	"slices"
	"time"
)

// PCMBuffer holds interleaved stereo float32 PCM samples in [-1, 1].
type PCMBuffer struct {
	SampleRate int
	Channels   int
	Samples    []float32
}

// NewPCMBuffer allocates a zeroed stereo PCM buffer for frames sample frames.
func NewPCMBuffer(sampleRate, frames int) *PCMBuffer {
	if sampleRate <= 0 {
		sampleRate = DefaultSampleRate
	}
	if frames < 0 {
		frames = 0
	}
	const channels = 2
	return &PCMBuffer{
		SampleRate: sampleRate,
		Channels:   channels,
		Samples:    make([]float32, frames*channels),
	}
}

// Frames returns the number of multi-channel sample frames in the buffer.
func (b *PCMBuffer) Frames() int {
	if b == nil || b.Channels <= 0 {
		return 0
	}
	return len(b.Samples) / b.Channels
}

// Duration returns the wall-clock duration of the buffer.
func (b *PCMBuffer) Duration() time.Duration {
	if b == nil || b.SampleRate <= 0 {
		return 0
	}
	sec := float64(b.Frames()) / float64(b.SampleRate)
	return time.Duration(math.Round(sec * float64(time.Second)))
}

// Peak returns the maximum absolute sample amplitude in the buffer.
func (b *PCMBuffer) Peak() float32 {
	if b == nil {
		return 0
	}
	var peak float32
	for _, s := range b.Samples {
		if s < 0 {
			s = -s
		}
		if s > peak {
			peak = s
		}
	}
	return peak
}

// RMS returns the root-mean-square amplitude across all samples in the buffer.
func (b *PCMBuffer) RMS() float32 {
	if b == nil || len(b.Samples) == 0 {
		return 0
	}
	var sum float64
	for _, s := range b.Samples {
		v := float64(s)
		sum += v * v
	}
	return float32(math.Sqrt(sum / float64(len(b.Samples))))
}

// Clone returns a deep copy of the PCM buffer.
func (b *PCMBuffer) Clone() *PCMBuffer {
	if b == nil {
		return nil
	}
	return &PCMBuffer{
		SampleRate: b.SampleRate,
		Channels:   b.Channels,
		Samples:    slices.Clone(b.Samples),
	}
}
