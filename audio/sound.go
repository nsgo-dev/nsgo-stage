package audio

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-media/mediafile"
	"github.com/nsgo-dev/nsgo-stage/audio/internal/score"
)

// SampleRate is the rate of every Sound: 48 kHz, a video's.
const SampleRate = 48000

// Sound is audio in memory at SampleRate in stereo: a rendered composition,
// a decoded file or samples a program made. A Sheet plays one, a Mix
// or a video's timeline plays several, and a frame may draw its Waveform or
// Spectrum.
type Sound struct {
	// samples are interleaved left and right.
	samples []float32
}

// SoundOf returns a sound of samples, interleaved by channels, at rate
// samples per second. One channel plays in both ears; of more than two,
// the first two play. It resamples the samples to SampleRate.
func SoundOf(samples []float32, rate, channels int) (*Sound, error) {
	if rate <= 0 || channels <= 0 {
		return nil, fmt.Errorf("audio: sound of %d channels at %d Hz", channels, rate)
	}
	if len(samples)%channels != 0 {
		return nil, errors.New("audio: sound's samples are not whole frames")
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

// ErrNoAudio is wrapped by OpenSound's error for a file without an audio
// track, such as a silent video.
var ErrNoAudio = errors.New("audio: no audio track")

// OpenSound decodes the first audio track of the file at path, in any
// format nsgo-media's FFmpeg reads, video files included, into memory.
// Open sounds before rendering, not while writing a bar. A file without an
// audio track gives ErrNoAudio.
func OpenSound(path string) (*Sound, error) {
	samples, err := mediafile.DecodeAudio(path, SampleRate, 2)
	if err != nil && strings.Contains(err.Error(), "no audio track") {
		// mediafile has no error to tell this one by.
		return nil, fmt.Errorf("%w: %s", ErrNoAudio, path)
	}
	if err != nil {
		return nil, err
	}
	return &Sound{samples: samples}, nil
}

// Samples returns the sound's samples, left and right interleaved. They
// are the sound's own: do not change them.
func (s *Sound) Samples() []float32 { return s.samples }

// Duration returns how long s plays.
func (s *Sound) Duration() time.Duration {
	return time.Duration(len(s.samples)/2) * time.Second / SampleRate
}

// PlayOptions set how Sheet.Play plays a sound.
type PlayOptions struct {
	// Volume multiplies the samples; 0 plays at 1.
	Volume float64
	// Start is where in the sound it plays from, and End where it stops,
	// 0 for its end.
	Start, End time.Duration
	// Rate is how fast it plays: 2 is twice as fast and an octave higher,
	// as a tape sped up. 0 plays at 1.
	Rate float64
}

// Play plays snd on t from beat, through the track's volume, pan and
// reverb, until it ends.
func (s *Sheet) Play(t *Track, snd *Sound, beat float64, opts ...PlayOptions) {
	tr := s.track(t)
	if tr == nil || snd == nil {
		return
	}
	var o PlayOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	frames := len(snd.samples) / 2
	e := score.SoundEvent{
		Beat: s.start + beat, Samples: snd.samples, Rate: SampleRate,
		Speed: o.Rate, Volume: o.Volume, End: frames,
		Start: min(max(toSamples(o.Start), 0), frames),
	}
	if o.End > 0 {
		e.End = min(toSamples(o.End), frames)
	}
	if e.Speed <= 0 {
		e.Speed = 1
	}
	if e.Volume == 0 {
		e.Volume = 1
	}
	e.End = max(e.End, e.Start)
	tr.Sounds = append(tr.Sounds, e)
}

// toSamples converts a duration into samples at SampleRate.
func toSamples(d time.Duration) int {
	return int(d * SampleRate / time.Second)
}

// Waveform returns n amplitudes of s across window of the sound centered
// on at: the peak of each nth of the window, from 0 for silence to 1 for
// full scale, of its channels averaged. It reads only the samples in
// memory, so a video frame may call it with its Time.
func (s *Sound) Waveform(at, window time.Duration, n int) []float64 {
	if s == nil || n <= 0 {
		return nil
	}
	x := float64(at) * SampleRate / float64(time.Second)
	w := float64(window) * SampleRate / float64(time.Second)
	out := make([]float64, n)
	from := x - w/2
	for b := range n {
		lo := int(math.Floor(from + w*float64(b)/float64(n)))
		hi := max(int(math.Floor(from+w*float64(b+1)/float64(n))), lo+1)
		for i := lo; i < hi; i++ {
			out[b] = max(out[b], math.Abs(s.mono(i)))
		}
	}
	return out
}

// Spectrum returns the loudness of n bands of frequencies, evenly spaced
// from 0 to half SampleRate, in the sound centered on at: 1 for a
// full-scale sine in a band. Its window is the shortest power of two of
// samples at least 2n long, so more bands look at a longer stretch.
func (s *Sound) Spectrum(at time.Duration, n int) []float64 {
	if s == nil || n <= 0 {
		return nil
	}
	size := 1
	for size < 2*n {
		size *= 2
	}
	re, im := make([]float64, size), make([]float64, size)
	first := int(math.Round(float64(at)*SampleRate/float64(time.Second))) - size/2
	var gain float64
	for i := range size {
		// A Hann window, so the stretch's edges do not ring.
		w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(size))
		re[i] = s.mono(first+i) * w
		gain += w
	}
	fft(re, im)
	bins := size / 2
	out := make([]float64, n)
	for b := range n {
		lo, hi := b*bins/n, (b+1)*bins/n
		for i := lo; i < hi; i++ {
			out[b] = max(out[b], 2*math.Hypot(re[i], im[i])/gain)
		}
	}
	return out
}

// mono returns the sound's channels averaged at sample i, 0 outside it.
func (s *Sound) mono(i int) float64 {
	if i < 0 || i >= len(s.samples)/2 {
		return 0
	}
	return float64(s.samples[2*i]+s.samples[2*i+1]) / 2
}

// fft transforms re and im, of a power of two long, in place.
func fft(re, im []float64) {
	n := len(re)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j |= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for size := 2; size <= n; size *= 2 {
		step := -2 * math.Pi / float64(size)
		for at := 0; at < n; at += size {
			for k := range size / 2 {
				c, s := math.Cos(step*float64(k)), math.Sin(step*float64(k))
				a, b := at+k, at+k+size/2
				tr := re[b]*c - im[b]*s
				ti := re[b]*s + im[b]*c
				re[b], im[b] = re[a]-tr, im[a]-ti
				re[a], im[a] = re[a]+tr, im[a]+ti
			}
		}
	}
}
