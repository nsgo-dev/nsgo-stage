package motion

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// rampSound returns a second of a sound whose samples count up from 0,
// in both ears, so a track's samples tell where in it they come from.
func rampSound(t *testing.T) *Sound {
	t.Helper()
	samples := make([]float32, SampleRate)
	for i := range samples {
		samples[i] = float32(i)
	}
	s, err := SoundOf(samples, SampleRate, 1)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestVolumeAt(t *testing.T) {
	samples := make([]float32, SampleRate)
	for i := range samples {
		samples[i] = 1
	}
	sound, _ := SoundOf(samples, SampleRate, 1)
	var got []float64
	comp := Composition{
		Width: 2, Height: 2, FPS: 10, Frames: 10,
		Draw: func(d *core.Drawing, f Frame) {
			f.Sequence(2, 0, func(f Frame) {
				f.Audio(sound, AudioOptions{VolumeAt: func(f Frame) float64 {
					got = append(got, f.Exact)
					// Faded in over the sound's first 4 frames.
					return f.Interpolate([]float64{0, 4}, []float64{0, 1})
				}})
			})
		},
	}
	track := comp.soundTrack(0, 10)
	frame := SampleRate / 10
	left := func(at float64) float32 { return track[2*int(at*float64(frame))] }
	for _, c := range []struct {
		at   float64
		want float32
	}{{1.5, 0}, {2, 0}, {3, 0.25}, {4.5, 0.625}, {6.5, 1}} {
		if v := left(c.at); math.Abs(float64(v-c.want)) > 1e-3 {
			t.Errorf("at frame %v: %v, want %v", c.at, v, c.want)
		}
	}
	if len(got) == 0 || got[0] != 0 {
		t.Errorf("VolumeAt first saw frame %v, want the sound's 0", got[:min(len(got), 1)])
	}
}

func TestSoundEndAndRate(t *testing.T) {
	sound := rampSound(t)
	play := func(o AudioOptions) []float32 {
		var cues cueSheet
		cues.add(0, cue{cueKey: newCueKey(sound, 0, o), volume: 1})
		return cues.mix(0, 1, 1)
	}
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }

	track := play(AudioOptions{Start: ms(10), End: ms(20)})
	if track[0] != 480 || track[2*479] != 959 || track[2*480] != 0 {
		t.Errorf("trimmed: %v, %v, %v; want 480, 959, 0", track[0], track[2*479], track[2*480])
	}
	track = play(AudioOptions{Start: ms(10), End: ms(20), Loop: true})
	if track[2*480] != 480 || track[2*1000] != 480+40 {
		t.Errorf("trimmed loop: %v, %v; want 480, 520", track[2*480], track[2*1000])
	}
	track = play(AudioOptions{Rate: 2})
	if track[2*100] != 200 || track[2*24000] != 0 {
		t.Errorf("at rate 2: %v, %v; want 200, 0 after half a second", track[2*100], track[2*24000])
	}
	track = play(AudioOptions{Rate: 0.5})
	if track[2*101] != 50.5 || track[2*SampleRate-2] != 23999.5 {
		t.Errorf("at rate 0.5: %v, %v; want 50.5, 23999.5", track[2*101], track[2*SampleRate-2])
	}
}

// tone returns seconds of a sine of hz at amplitude.
func tone(t *testing.T, hz, amplitude float64, seconds int) *Sound {
	t.Helper()
	samples := make([]float32, seconds*SampleRate)
	for i := range samples {
		samples[i] = float32(amplitude * math.Sin(2*math.Pi*hz*float64(i)/SampleRate))
	}
	s, err := SoundOf(samples, SampleRate, 1)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestWaveform(t *testing.T) {
	// Silent for half a second, then a loud tone.
	sound := tone(t, 1000, 0.8, 1)
	for i := range SampleRate {
		sound.samples[i] = 0
	}
	f := Frame{Index: 15, Exact: 15, Count: 30, FPS: 30}
	w := sound.Waveform(f, 100*time.Millisecond, 4)
	if len(w) != 4 || w[0] != 0 || w[1] != 0 || w[2] < 0.79 || w[3] < 0.79 || w[3] > 0.81 {
		t.Errorf("around the tone's start: %v", w)
	}
	// Started half a second into the sound, it is loud from the first frame.
	f.Index, f.Exact = 0, 0
	w = sound.Waveform(f, 100*time.Millisecond, 2, AudioOptions{Start: 500 * time.Millisecond})
	if w[0] != 0 || w[1] < 0.79 {
		t.Errorf("trimmed: %v", w)
	}
	if again := sound.Waveform(f, 100*time.Millisecond, 2, AudioOptions{Start: 500 * time.Millisecond}); again[1] != w[1] {
		t.Errorf("a second call gave %v, then %v", w, again)
	}
}

func TestSpectrum(t *testing.T) {
	// 64 bands of 375 Hz each: 3000 Hz falls in band 8.
	sound := tone(t, 3000+375/2, 0.5, 1)
	f := Frame{Index: 10, Exact: 10, Count: 30, FPS: 30}
	s := sound.Spectrum(f, 64)
	if len(s) != 64 {
		t.Fatalf("%d bands", len(s))
	}
	peak := 0
	for i, v := range s {
		if v > s[peak] {
			peak = i
		}
	}
	if peak != 8 || s[8] < 0.4 || s[8] > 0.55 {
		t.Errorf("peak in band %d at %v, want band 8 at 0.5", peak, s[peak])
	}
	if s[30] > 0.01 {
		t.Errorf("far from the tone: %v", s[30])
	}
	// Past the sound's end it is silent.
	f.Index, f.Exact = 60, 60
	for i, v := range sound.Spectrum(f, 64) {
		if v != 0 {
			t.Fatalf("band %d after the end: %v", i, v)
		}
	}
}
