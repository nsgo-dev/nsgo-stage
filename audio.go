package motion

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo-media/mediafile"
)

// SampleRate is the rate of every sound and of a video's sound track.
const SampleRate = 48000

// Sound is audio in memory, at SampleRate in stereo.
type Sound struct {
	// samples are interleaved left and right.
	samples []float32
}

// AudioOptions set how Frame.Audio plays a sound.
type AudioOptions struct {
	// Volume multiplies the samples: 0 is silent, 1 as recorded. It may
	// change from frame to frame and moves smoothly across each.
	Volume float64
	// Start is where in the sound it plays from.
	Start time.Duration
	// Loop plays it again from Start each time it ends.
	Loop bool
}

// SoundOf returns a sound of samples, interleaved by channels, at rate
// samples per second. One channel plays in both ears; of more than two,
// the first two play. It resamples the samples to SampleRate.
func SoundOf(samples []float32, rate, channels int) (*Sound, error) {
	if rate <= 0 || channels <= 0 {
		return nil, fmt.Errorf("motion: sound of %d channels at %d Hz", channels, rate)
	}
	if len(samples)%channels != 0 {
		return nil, errors.New("motion: sound's samples are not whole frames")
	}
	n := len(samples) / channels
	at := func(i, ch int) float32 {
		if channels == 1 {
			ch = 0
		}
		return samples[i*channels+ch]
	}
	if rate == SampleRate {
		out := make([]float32, 2*n)
		for i := range n {
			out[2*i], out[2*i+1] = at(i, 0), at(i, 1)
		}
		return &Sound{samples: out}, nil
	}
	m := int(math.Round(float64(n) * SampleRate / float64(rate)))
	out := make([]float32, 2*m)
	step := float64(rate) / SampleRate
	for j := range m {
		x := float64(j) * step
		i := int(x)
		t := float32(x - float64(i))
		for ch := range 2 {
			a := at(min(i, n-1), ch)
			b := at(min(i+1, n-1), ch)
			out[2*j+ch] = a + (b-a)*t
		}
	}
	return &Sound{samples: out}, nil
}

// OpenSound decodes the first audio track of the file at path, in any
// format nsgo-media's FFmpeg reads, into memory. Open sounds before
// rendering, not while drawing a frame.
func OpenSound(path string) (*Sound, error) {
	samples, err := mediafile.DecodeAudio(path, SampleRate, 2)
	if err != nil {
		return nil, err
	}
	return &Sound{samples: samples}, nil
}

// Duration returns how long s plays.
func (s *Sound) Duration() time.Duration {
	return time.Duration(len(s.samples)/2) * time.Second / SampleRate
}

// cue is a sound played during one frame.
type cue struct {
	sound  *Sound
	origin int
	start  time.Duration
	loop   bool
	volume float64
}

// key is what makes cues of neighboring frames the same playing.
func (c cue) key() cue { c.volume = 0; return c }

// cueSheet holds the cues of a composition's frames.
type cueSheet struct {
	frames map[int][]cue
}

func (s *cueSheet) add(frame int, c cue) {
	if s.frames == nil {
		s.frames = map[int][]cue{}
	}
	s.frames[frame] = append(s.frames[frame], c)
}

// mix returns the sound track of frames from up to before to, as
// interleaved stereo at SampleRate, or nil when no frame plays a sound.
func (s *cueSheet) mix(from, to int, fps float64) []float32 {
	if len(s.frames) == 0 {
		return nil
	}
	first := sampleAt(from, fps)
	out := make([]float32, 2*(sampleAt(to, fps)-first))
	for frame := from; frame < to; frame++ {
		start, end := sampleAt(frame, fps), sampleAt(frame+1, fps)
		for _, c := range s.frames[frame] {
			next := c.volume
			for _, n := range s.frames[frame+1] {
				if n.key() == c.key() {
					next = n.volume
					break
				}
			}
			// The sound's position at the frame's first sample.
			pos := start - sampleAt(c.origin, fps) + int(c.start*SampleRate/time.Second)
			src := c.sound.samples
			length := len(src) / 2
			loopStart := int(c.start * SampleRate / time.Second)
			for i := start; i < end; i++ {
				p := pos + i - start
				if p >= length {
					if !c.loop || length <= loopStart {
						break
					}
					p = loopStart + (p-loopStart)%(length-loopStart)
				}
				if p < 0 {
					continue
				}
				v := float32(lerp(c.volume, next, float64(i-start)/float64(end-start)))
				o := 2 * (i - first)
				out[o] += src[2*p] * v
				out[o+1] += src[2*p+1] * v
			}
		}
	}
	return out
}

// sampleAt returns the first sample of a frame.
func sampleAt(frame int, fps float64) int {
	return int(math.Round(float64(frame) * SampleRate / fps))
}
