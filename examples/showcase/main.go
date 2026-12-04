// Command showcase renders three scenes joined by transitions into
// dist/showcase.mp4, or the path given, with the sound's waveform under
// them.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/oneo-me/nsgo-motion/motion"
	"github.com/oneo-me/nsgo-motion/music"
)

func main() {
	path := "dist/showcase.mp4"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	sound, err := music.Render(context.Background(), theme(length()))
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	err = motion.Video(context.Background(), showcase(sound), path, motion.Options{
		Progress: motion.ProgressBar(os.Stdout),
	})
	if err != nil {
		fmt.Println()
		log.Fatal(err)
	}
}

// series is the three scenes joined by slides and a clock wipe.
func series() motion.Series {
	return motion.Series{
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
}

// length is how long the scenes play.
func length() time.Duration { return time.Duration(series().Frames()) * time.Second / 30 }

// showcase is the composition: the scenes, with the waveform of their
// sound drawn along the bottom.
func showcase(sound *music.Sound) motion.Composition {
	series := series()
	return motion.Composition{
		Width: 1280, Height: 720, FPS: 30, Frames: series.Frames(), Scale: 2,
		Background: core.RGB(0x101418),
		MotionBlur: motion.MotionBlur{Samples: 3},
		Sound:      sound,
		Draw: func(d *core.Drawing, f motion.Frame) {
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
			FillText("github.com/oneo-me/nsgo-motion/motion", cx, h/2-4+14*(1-rise), core.Font{Size: 22, Family: core.FontMonospace})
		d.SetAlpha(fade).SetFillColor(core.RGB(0x8a96a3)).
			FillText("Composed with NSGo and nsgo-media", cx, h/2+30, core.Font{Size: 14})
	}}
}

// waveform draws the sound's peaks around the frame as mirrored bars.
func waveform(d *core.Drawing, f motion.Frame, sound *music.Sound) {
	const bars, height = 64, 18
	amps := sound.Waveform(f.Time(), 80*time.Millisecond, bars)
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	step := (w - 80) / bars
	y := h - 24
	for i, a := range amps {
		bar := max(float32(a)*height, 1)
		d.SetFillColor(core.RGBA(0x40b0f0, 0.35+0.65*float32(min(a, 1)))).
			FillRect(40+float32(i)*step, y-bar, 3, 2*bar)
	}
}

// theme is the soundtrack, d long: at 120 beats a minute, an arpeggio in
// eighths over a low drone, fading in and out with the scenes.
func theme(d time.Duration) music.Composition {
	pluck := &music.Track{Name: "pluck", Instrument: music.Piano, Volume: 0.8, Reverb: 0.4}
	drone := &music.Track{Name: "drone", Instrument: music.Pad, Volume: 0.5, Reverb: 0.5}
	notes := []int{57, 60, 64, 69, 72, 69, 64, 60}
	return music.Composition{
		Tempo: 120, Bars: 4, Tracks: []*music.Track{pluck, drone},
		Duration: d, FadeIn: 660 * time.Millisecond, FadeOut: time.Second,
		Compose: func(s *music.Sheet, b music.Bar) {
			if b.Index == 0 {
				s.Chord(drone, 0, 4*b.Beats, []int{45, 52}, 0.4)
			}
			for i, n := range notes {
				s.Note(pluck, float64(i)/2, 0.45, n, b.Interpolate([]float64{0, 3}, []float64{0.5, 0.65}))
			}
		},
	}
}
