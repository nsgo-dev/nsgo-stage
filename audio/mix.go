package audio

import (
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio/internal/engine"
)

// Part is a stretch of a sound placed in a Mix, as a video's timeline places
// the sounds of its clips.
type Part struct {
	Sound *Sound
	// At is when the part starts in the mix, and Duration how long it plays.
	At, Duration time.Duration
	// From is where in the sound it starts. Before the sound's start and past
	// its end the part is silent.
	From time.Duration
	// Rate is how fast it plays: 2 is twice as fast and an octave higher, as
	// a tape sped up. Below 0 it plays backward from From; 0 plays at 1.
	Rate float64
	// KeepPitch keeps the sound's own pitch whatever the Rate, for a voice
	// that speaks faster or slower. It suits rates from about a half to 2:
	// slower, sharp sounds such as drums stutter, and faster, short ones are
	// lost.
	KeepPitch bool
	// LoopStart and LoopEnd, when LoopEnd is the later, are the stretch of the
	// sound played again each time the part comes to its end.
	LoopStart, LoopEnd time.Duration
	// Volume multiplies the samples; 0 plays at 1.
	Volume float64
	// FadeIn and FadeOut are how long the part's start and end fade, at equal
	// power, so that two parts fading into each other stay as loud.
	FadeIn, FadeOut time.Duration
}

// Mix plays parts together into one sound of length, and holds its true
// peaks under -1 dBTP. What stays under that is not changed: a part that plays
// alone, at its own rate, keeps its samples.
func Mix(length time.Duration, parts ...Part) (*Sound, error) {
	if length < 0 {
		return nil, fmt.Errorf("audio: mix of %v", length)
	}
	out := make([]float32, 2*sampleOf(length))
	for i, p := range parts {
		if p.Sound == nil {
			return nil, fmt.Errorf("audio: part %d of the mix has no sound", i)
		}
		if math.IsNaN(p.Rate) || math.IsInf(p.Rate, 0) || !(p.Volume >= 0) || math.IsInf(p.Volume, 0) {
			return nil, fmt.Errorf("audio: part %d of the mix plays at rate %v and volume %v", i, p.Rate, p.Volume)
		}
		p.mix(out)
	}
	engine.Limit(out, SampleRate, engine.DefaultCeiling)
	return &Sound{samples: out}, nil
}

// mix adds the part to the samples of a mix.
func (p Part) mix(out []float32) {
	src := p.Sound.samples
	frames := len(src) / 2
	start := sampleOf(p.At)
	n := sampleOf(p.At+p.Duration) - start
	rate, volume := p.Rate, p.Volume
	if rate == 0 {
		rate = 1
	}
	if volume == 0 {
		volume = 1
	}
	from := float64(sampleOf(p.From))
	if rate < 0 {
		// The sample before From is the first going backward.
		from += rate
	}
	loopStart, loop := float64(sampleOf(p.LoopStart)), float64(sampleOf(p.LoopEnd)-sampleOf(p.LoopStart))
	fadeIn, fadeOut := sampleOf(p.FadeIn), sampleOf(p.FadeOut)
	at := func(i, ch int) float64 {
		if i < 0 || i >= frames {
			return 0
		}
		return float64(src[2*i+ch])
	}
	var stretched []float32
	if length := min(n, len(out)/2-start); p.KeepPitch && math.Abs(rate) != 1 && length > 0 {
		// Stretch what plays from the part's start, in its direction.
		step := 1
		if rate < 0 {
			step, from = -1, from-rate-1
		}
		stretched = stretch(length, math.Abs(rate), func(i int) (l, r float32) {
			j := int(from) + step*i
			if s, n := int(loopStart), int(loop); n > 0 && (step > 0 && j >= s+n || step < 0 && j < s) {
				j = s + ((j-s)%n+n)%n
			}
			if j < 0 || j >= frames {
				return 0, 0
			}
			return src[2*j], src[2*j+1]
		})
	}
	for k := max(0, -start); k < n && start+k < len(out)/2; k++ {
		gain := volume
		if k < fadeIn {
			gain *= math.Sin(math.Pi / 2 * (float64(k) + 0.5) / float64(fadeIn))
		}
		if left := n - k; left <= fadeOut {
			gain *= math.Sin(math.Pi / 2 * (float64(left) - 0.5) / float64(fadeOut))
		}
		if stretched != nil {
			for ch := range 2 {
				out[2*(start+k)+ch] += float32(float64(stretched[2*k+ch]) * gain)
			}
			continue
		}
		x := from + float64(k)*rate
		if loop > 0 && (rate > 0 && x >= loopStart+loop || rate < 0 && x < loopStart) {
			x = loopStart + math.Mod(math.Mod(x-loopStart, loop)+loop, loop)
		}
		if x <= -1 || x >= float64(frames) {
			continue
		}
		i := int(math.Floor(x))
		t := x - float64(i)
		for ch := range 2 {
			v := at(i, ch)
			if t > 0 {
				v += (at(i+1, ch) - v) * t
			}
			out[2*(start+k)+ch] += float32(v * gain)
		}
	}
}

// sampleOf returns the sample nearest to d.
func sampleOf(d time.Duration) int {
	return int(math.Round(d.Seconds() * SampleRate))
}
