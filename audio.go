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
	// VolumeAt, when set, replaces Volume: it returns the volume at a
	// frame of the sound's playing, counted from where it starts, and is
	// called for each sample with a fractional Exact. It must depend on
	// the frame alone.
	VolumeAt func(f Frame) float64
	// Start is where in the sound it plays from.
	Start time.Duration
	// End is where in the sound it stops, 0 for its end.
	End time.Duration
	// Rate is how fast it plays: 2 is twice as fast and an octave
	// higher, as a tape sped up. 0 or less plays at 1.
	Rate float64
	// Loop plays it again from Start each time it reaches End.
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
	cueKey
	volume   float64
	volumeAt func(Frame) float64
	// frame is the sound's frame, for volumeAt.
	frame Frame
}

// cueKey is what makes cues of neighboring frames the same playing.
type cueKey struct {
	sound      *Sound
	origin     int
	start, end int
	rate       float64
	loop       bool
}

// newCueKey returns the playing of s from origin with o, its trim in
// samples.
func newCueKey(s *Sound, origin int, o AudioOptions) cueKey {
	length := len(s.samples) / 2
	end := length
	if o.End > 0 {
		end = min(toSamples(o.End), length)
	}
	rate := o.Rate
	if rate <= 0 {
		rate = 1
	}
	return cueKey{sound: s, origin: origin, start: max(toSamples(o.Start), 0), end: end, rate: rate, loop: o.Loop}
}

// position returns where in the sound the playing is elapsed samples
// after it starts, and false where it is silent.
func (k cueKey) position(elapsed float64) (float64, bool) {
	if elapsed < 0 || k.end <= k.start {
		return 0, false
	}
	x := float64(k.start) + elapsed*k.rate
	if x >= float64(k.end) {
		if !k.loop {
			return 0, false
		}
		span := float64(k.end - k.start)
		x = float64(k.start) + math.Mod(x-float64(k.start), span)
	}
	return x, true
}

// at returns the sound's left and right at position x, between its
// samples where x falls between them.
func (k cueKey) at(x float64) (float32, float32) {
	src := k.sound.samples
	i := int(x)
	t := float32(x - float64(i))
	if t == 0 {
		return src[2*i], src[2*i+1]
	}
	j := min(i+1, k.end-1)
	return src[2*i] + (src[2*j]-src[2*i])*t, src[2*i+1] + (src[2*j+1]-src[2*i+1])*t
}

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
				if n.cueKey == c.cueKey {
					next = n.volume
					break
				}
			}
			origin := sampleAt(c.origin, fps)
			for i := start; i < end; i++ {
				x, ok := c.position(float64(i - origin))
				if !ok {
					continue
				}
				within := float64(i-start) / float64(end-start)
				var v float32
				if c.volumeAt != nil {
					g := c.frame
					g.Exact += within
					v = float32(c.volumeAt(g))
				} else {
					v = float32(lerp(c.volume, next, within))
				}
				l, r := c.at(x)
				o := 2 * (i - first)
				out[o] += l * v
				out[o+1] += r * v
			}
		}
	}
	return out
}

// sampleAt returns the first sample of a frame.
func sampleAt(frame int, fps float64) int {
	return int(math.Round(float64(frame) * SampleRate / fps))
}

// toSamples converts a duration into samples at SampleRate.
func toSamples(d time.Duration) int {
	return int(d * SampleRate / time.Second)
}

// Waveform returns n amplitudes of s across window of the sound centered
// on where it is at f, as Frame.Audio with opts would play it there:
// the peak of each nth of the window, from 0 for silence to 1 for full
// scale, of its channels averaged. Without opts the sound starts at f's 0.
// It reads only the samples in memory, so a frame may call it.
func (s *Sound) Waveform(f Frame, window time.Duration, n int, opts ...AudioOptions) []float64 {
	if s == nil || n <= 0 {
		return nil
	}
	k, x := s.positionAt(f, opts)
	w := float64(window) * SampleRate / float64(time.Second)
	out := make([]float64, n)
	from := x - w/2
	for b := range n {
		lo := int(math.Floor(from + w*float64(b)/float64(n)))
		hi := max(int(math.Floor(from+w*float64(b+1)/float64(n))), lo+1)
		for i := lo; i < hi; i++ {
			out[b] = max(out[b], math.Abs(k.mono(i)))
		}
	}
	return out
}

// Spectrum returns the loudness of n bands of frequencies, evenly spaced
// from 0 to half SampleRate, in the sound centered on where it is at f,
// as Waveform finds it: 1 for a full-scale sine in a band. Its window
// is the shortest power of two of samples at least 2n long, so more
// bands look at a longer stretch of the sound.
func (s *Sound) Spectrum(f Frame, n int, opts ...AudioOptions) []float64 {
	if s == nil || n <= 0 {
		return nil
	}
	k, x := s.positionAt(f, opts)
	size := 1
	for size < 2*n {
		size *= 2
	}
	re, im := make([]float64, size), make([]float64, size)
	first := int(math.Round(x)) - size/2
	var gain float64
	for i := range size {
		// A Hann window, so the stretch's edges do not ring.
		w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(size))
		re[i] = k.mono(first+i) * w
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

// positionAt returns the playing of s at f with opts and the position
// in the sound it is at.
func (s *Sound) positionAt(f Frame, opts []AudioOptions) (cueKey, float64) {
	var o AudioOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	k := newCueKey(s, 0, o)
	x, ok := k.position(f.Exact * SampleRate / f.FPS)
	if !ok {
		// Silent there: a stretch outside the playing.
		x = -math.MaxInt32
	}
	return k, x
}

// mono returns the sound's channels averaged at sample i of the
// playing's trim, 0 outside it.
func (k cueKey) mono(i int) float64 {
	if i < k.start || i >= k.end {
		return 0
	}
	return float64(k.sound.samples[2*i]+k.sound.samples[2*i+1]) / 2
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
