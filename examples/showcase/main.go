// Command showcase renders three scenes joined by transitions into
// dist/showcase.mp4, or the path given, with the sound's waveform under
// them.
package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/oneo-me/nsgo-motion"
)

func main() {
	path := "dist/showcase.mp4"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	sound, err := theme()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	err = motion.Video(context.Background(), showcase(sound), path, motion.Options{
		Progress: func(p motion.Progress) { fmt.Printf("\r%d/%d", p.Done, p.Total) },
	})
	fmt.Println()
	if err != nil {
		log.Fatal(err)
	}
}

// showcase is the composition: three scenes joined by slides and a clock
// wipe, with the waveform of its sound drawn along the bottom.
func showcase(sound *motion.Sound) motion.Composition {
	series := motion.Series{
		Scenes: []motion.Scene{titleScene(), motionScene(), outroScene()},
		Transitions: []motion.Transition{
			{
				Frames:  26,
				Timing:  motion.SpringTiming(core.SpringConfig{Damping: 15}),
				Present: motion.Slide(motion.FromBottom),
			},
			{
				Frames:  34,
				Timing:  motion.LinearTiming(motion.Interpolation{Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeInOut}}),
				Present: motion.ClockWipe(),
			},
		},
	}
	frames := series.Frames()
	return motion.Composition{
		Width: 1280, Height: 720, FPS: 30, Frames: frames, Scale: 2,
		Background: core.RGB(0x101418),
		MotionBlur: motion.MotionBlur{Samples: 3},
		Draw: func(d *core.Drawing, f motion.Frame) {
			// Fade in over the first frames and out over the last.
			volume := f.Interpolate([]float64{0, 20, float64(frames - 30), float64(frames - 1)}, []float64{0, 1, 1, 0})
			f.Audio(sound, motion.AudioOptions{Volume: volume})
			series.Draw(d, f)
			waveform(d, f, sound)
		},
	}
}

// titleScene introduces the library.
func titleScene() motion.Scene {
	return motion.Scene{Frames: 76, Draw: func(d *core.Drawing, f motion.Frame) {
		w, h := float32(f.Size.Width), float32(f.Size.Height)
		cx := w / 2
		rise := float32(min(f.Spring(core.SpringConfig{Damping: 12}), 1))
		fade := float32(f.Interpolate([]float64{0, 16}, []float64{0, 1}))
		d.SetAlpha(fade).SetTextAlign(core.TextAlignCenter).
			SetFillColor(core.RGB(0xf0b040)).
			FillText("NSGO MOTION", cx, h/2-62, core.Font{Size: 11, Weight: core.FontWeightBold})
		d.SetAlpha(rise).SetFillColor(core.RGB(0xffffff)).
			FillText("Frames drawn in Go", cx, h/2-4+18*(1-rise), core.Font{Size: 50, Weight: core.FontWeightBold})
		sub := float32(f.Interpolate([]float64{12, 30}, []float64{0, 1}))
		d.SetAlpha(sub).SetFillColor(core.RGB(0x8a96a3)).
			FillText("A video is a composition, drawn one frame at a time.", cx, h/2+28, core.Font{Size: 15})
		ease := motion.Interpolation{Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeOut}}
		rule := float32(f.Interpolate([]float64{8, 34}, []float64{0, 1}, ease))
		d.SetAlpha(1).
			SetFillColor(f.InterpolateColor([]float64{8, 44}, []core.Color{core.RGB(0xf0b040), core.RGB(0x40b0f0)})).
			FillRect(cx-90*rule, h/2+52, 180*rule, 2)
	}}
}

// motionScene shows springs moving shapes from their own time.
func motionScene() motion.Scene {
	return motion.Scene{Frames: 76, Draw: func(d *core.Drawing, f motion.Frame) {
		w, h := float32(f.Size.Width), float32(f.Size.Height)
		cx := w / 2
		rise := float32(min(f.Spring(core.SpringConfig{Damping: 12}), 1))
		fade := float32(f.Interpolate([]float64{0, 16}, []float64{0, 1}))
		d.SetAlpha(fade).SetTextAlign(core.TextAlignCenter).
			SetFillColor(core.RGB(0x8a96a3)).
			FillText("MOTION", cx, h/2-62, core.Font{Size: 11, Weight: core.FontWeightBold})
		d.SetAlpha(rise).SetFillColor(core.RGB(0xffffff)).
			FillText("Drawn from its time", cx, h/2-4+14*(1-rise), core.Font{Size: 42, Weight: core.FontWeightBold})
		colors := []core.Color{core.RGB(0xf0b040), core.RGB(0x40b0f0), core.RGB(0x50c878)}
		for i, c := range colors {
			// Each shape is released a little after the one before.
			t := max(f.Seconds()-0.12*float64(i), 0)
			s := float32(motion.Spring(t, core.SpringConfig{Damping: 9, Stiffness: 80}))
			d.SetFillColor(c).BeginPath().
				Ellipse(cx-64+64*float32(i), h/2+42-30*s, 11, 11).Fill()
		}
		d.SetAlpha(fade).SetFillColor(core.RGB(0x8a96a3)).
			FillText("interpolate · spring · sequence", cx, h/2+80, core.Font{Size: 12, Family: core.FontMonospace})
	}}
}

// outroScene ends on the address of the repository.
func outroScene() motion.Scene {
	return motion.Scene{Frames: 80, Draw: func(d *core.Drawing, f motion.Frame) {
		w, h := float32(f.Size.Width), float32(f.Size.Height)
		cx := w / 2
		rise := float32(min(f.Spring(core.SpringConfig{Damping: 12}), 1))
		fade := float32(f.Interpolate([]float64{0, 16}, []float64{0, 1}))
		d.SetAlpha(fade).SetTextAlign(core.TextAlignCenter).
			SetFillColor(core.RGB(0x8a96a3)).
			FillText("MADE IN GO", cx, h/2-62, core.Font{Size: 11, Weight: core.FontWeightBold})
		d.SetAlpha(rise).SetFillColor(core.RGB(0xffffff)).
			FillText("github.com/oneo-me/nsgo-motion", cx, h/2-4+14*(1-rise), core.Font{Size: 22, Family: core.FontMonospace})
		d.SetAlpha(fade).SetFillColor(core.RGB(0x8a96a3)).
			FillText("Composed with NSGo and nsgo-media", cx, h/2+30, core.Font{Size: 14})
	}}
}

// waveform draws the sound's peaks around the frame as mirrored bars.
func waveform(d *core.Drawing, f motion.Frame, sound *motion.Sound) {
	const bars, height = 64, 18
	amps := sound.Waveform(f, 80*time.Millisecond, bars)
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	step := (w - 80) / bars
	y := h - 24
	for i, a := range amps {
		bar := max(float32(a)*height, 1)
		d.SetFillColor(core.RGBA(0x40b0f0, 0.35+0.65*float32(min(a, 1)))).
			FillRect(40+float32(i)*step, y-bar, 3, 2*bar)
	}
}

// theme returns the soundtrack: an arpeggio over a low drone, panned
// across the ears.
func theme() (*motion.Sound, error) {
	const seconds = 6.0
	n := int(seconds * motion.SampleRate)
	samples := make([]float32, 2*n)
	notes := []float64{220, 261.63, 329.63, 440, 523.25, 440, 329.63, 261.63}
	for i := range 23 {
		f := notes[i%len(notes)]
		start, pan := float64(i)*0.25, 0.65
		if i%2 == 1 {
			pan = 0.35
		}
		for j := int(start * motion.SampleRate); j < min(int((start+0.8)*motion.SampleRate), n); j++ {
			t := float64(j)/motion.SampleRate - start
			env := math.Exp(-4 * t)
			if t < 0.008 {
				env *= t / 0.008
			}
			v := 0.1 * env * (math.Sin(2*math.Pi*f*t) + 0.35*math.Sin(4*math.Pi*f*t))
			samples[2*j] += float32(v * (1 - pan))
			samples[2*j+1] += float32(v * pan)
		}
	}
	for j := range n {
		t := float64(j) / motion.SampleRate
		swell := 0.5 - 0.5*math.Cos(2*math.Pi*t/seconds)
		v := 0.03*swell*math.Sin(2*math.Pi*110*t) + 0.02*swell*math.Sin(2*math.Pi*165*t)
		samples[2*j] += float32(v)
		samples[2*j+1] += float32(v)
	}
	// Leave room for the mix.
	var peak float32
	for _, v := range samples {
		peak = max(peak, float32(math.Abs(float64(v))))
	}
	if peak > 0 {
		for i := range samples {
			samples[i] *= 0.5 / peak
		}
	}
	return motion.SoundOf(samples, motion.SampleRate, 2)
}
