// Command reel renders a thirty-second reel of the library's scenes and
// sound to dist/reel.mp4, or the path given.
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
	"github.com/oneo-me/nsgo-motion/motion"
	"github.com/oneo-me/nsgo-motion/music"
)

const (
	reelWidth  = 1920
	reelHeight = 1080
	reelFPS    = 30
	reelFrames = 900
	// sceneFrames is each scene's length, and turnFrames how long its
	// neighbor overlaps it, so five scenes make exactly thirty seconds.
	sceneFrames = 200
	turnFrames  = 25
)

var (
	paper      = core.RGB(0xf1f5f8)
	muted      = core.RGB(0x8a97a5)
	background = core.RGB(0x0d1117)
	amber      = core.RGB(0xf0b25e)
	blue       = core.RGB(0x58a6e0)
	mint       = core.RGB(0x63c99b)
	violet     = core.RGB(0xb291f0)
	rose       = core.RGB(0xf07a8a)
)

func main() {
	path := "dist/reel.mp4"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	sound, err := music.Render(context.Background(), theme())
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	err = motion.Video(context.Background(), reel(sound), path, motion.Options{
		Progress: motion.ProgressBar(os.Stdout),
	})
	if err != nil {
		fmt.Println()
		log.Fatal(err)
	}
}

// reel is the composition: five scenes joined by four transitions, with
// the sound's waveform along the bottom.
func reel(sound *music.Sound) motion.Composition {
	series := motion.Series{
		Scenes: []motion.Scene{
			titleScene(), motionScene(), textScene(), soundScene(sound, 3*(sceneFrames-turnFrames)), outroScene(),
		},
		Transitions: []motion.Transition{
			{Frames: turnFrames, Present: motion.Fade()},
			{
				Frames:  turnFrames,
				Timing:  motion.SpringTiming(core.SpringConfig{Damping: 14}),
				Present: motion.Slide(motion.FromRight),
			},
			{
				Frames:  turnFrames,
				Timing:  motion.LinearTiming(motion.Interpolation{Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeInOut}}),
				Present: motion.Slide(motion.FromBottom),
			},
			{Frames: turnFrames, Present: motion.Fade()},
		},
	}
	frames := series.Frames()
	return motion.Composition{
		Width: reelWidth, Height: reelHeight, FPS: reelFPS, Frames: frames, Scale: 2,
		Background: background,
		MotionBlur: motion.MotionBlur{Samples: 3},
		Sound:      sound,
		Draw: func(d *core.Drawing, f motion.Frame) {
			series.Draw(d, f)
			chrome(d, f)
			waveform(d, f, sound)
		},
	}
}

// titleScene introduces the reel over a halo of rings.
func titleScene() motion.Scene {
	return motion.Scene{Frames: sceneFrames, Draw: func(d *core.Drawing, f motion.Frame) {
		backdrop(d, f)
		w := float32(f.Size.Width)
		cx := w / 2
		halo := float32(f.Interpolate([]float64{0, 30}, []float64{0, 0.05}))
		d.SetAlpha(halo).SetStrokeColor(paper).SetLineWidth(1)
		for _, r := range []float32{120, 170, 220} {
			d.BeginPath().Ellipse(cx, 278, r, r).Stroke()
		}
		rise := float32(min(f.Spring(core.SpringConfig{Damping: 13}), 1))
		fade := float32(f.Interpolate([]float64{0, 14}, []float64{0, 1}))
		d.SetAlpha(fade).SetTextAlign(core.TextAlignCenter).
			SetFillColor(amber).
			FillText("NSGO MOTION", cx, 218, core.Font{Size: 11, Weight: core.FontWeightBold})
		d.SetAlpha(rise).SetFillColor(paper).
			FillText("Thirty seconds, drawn in Go", cx, 278+16*(1-rise), core.Font{Size: 48, Weight: core.FontWeightBold})
		sub := float32(f.Interpolate([]float64{14, 40}, []float64{0, 1}))
		d.SetAlpha(sub).SetFillColor(muted).
			FillText("Five scenes, one composition, every frame from its time.", cx, 320, core.Font{Size: 15})
		ease := motion.Interpolation{Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeOut}}
		rule := float32(f.Interpolate([]float64{20, 55}, []float64{0, 1}, ease))
		d.SetAlpha(1).SetFillColor(motion.InterpolateColor(f.Exact, []float64{20, 55}, []core.Color{amber, blue})).
			FillRect(cx-70*rule, 344, 140*rule, 2)
	}}
}

// motionScene releases five shapes on springs and lets them drift.
func motionScene() motion.Scene {
	return motion.Scene{Frames: sceneFrames, Draw: func(d *core.Drawing, f motion.Frame) {
		backdrop(d, f)
		heading(d, f, "MOTION", "Every frame from its time")
		cx := float32(f.Size.Width) / 2
		const step = 90
		d.SetAlpha(0.12).SetStrokeColor(paper).SetLineWidth(1).
			BeginPath().MoveTo(cx-2*step-36, 372).LineTo(cx+2*step+36, 372).Stroke()
		colors := []core.Color{amber, blue, mint, violet, rose}
		for i := range colors {
			// Each shape is released a little after the one before.
			t := max(f.Seconds()-0.08*float64(i), 0)
			s := float32(motion.Spring(t, core.SpringConfig{Damping: 9, Stiffness: 80}))
			x := cx + float32(i-2)*step + 14*float32(math.Sin(f.Seconds()*1.3+float64(i)*0.6))
			y := 330 - 44*s + 8*float32(math.Sin(f.Seconds()*0.9+float64(i)*0.8))
			angle := float32(f.Seconds()*0.9) + float32(i)*0.5
			d.Save()
			d.SetAlpha(float32(min(max(s, 0), 1))).SetFillColor(colors[i]).SetStrokeColor(colors[i]).
				Translate(x, y).Rotate(angle)
			switch i {
			case 0:
				d.BeginPath().Ellipse(0, 0, 22, 22).Fill()
			case 1:
				d.BeginPath().RoundRect(-20, -20, 40, 40, 9).Fill()
			case 2:
				d.SetLineWidth(4).BeginPath().Ellipse(0, 0, 21, 21).Stroke()
			case 3:
				d.BeginPath().MoveTo(0, -25).LineTo(25, 0).LineTo(0, 25).LineTo(-25, 0).ClosePath().Fill()
			default:
				d.BeginPath().MoveTo(0, -25)
				for k := 1; k < 10; k++ {
					r, a := float32(25), -math.Pi/2+float64(k)*math.Pi/5
					if k%2 == 0 {
						r = 11
					}
					d.LineTo(r*float32(math.Cos(a)), r*float32(math.Sin(a)))
				}
				d.ClosePath().Fill()
			}
			d.Restore()
		}
		d.SetAlpha(1).SetTextAlign(core.TextAlignCenter).SetFillColor(muted).
			FillText("interpolate · spring · sequence", cx, 408, core.Font{Size: 12, Family: core.FontMonospace})
	}}
}

// textScene wraps a paragraph in a measured column.
func textScene() motion.Scene {
	return motion.Scene{Frames: sceneFrames, Draw: func(d *core.Drawing, f motion.Frame) {
		backdrop(d, f)
		heading(d, f, "TYPE", "Text, measured by the canvas")
		cx := float32(f.Size.Width) / 2
		fade := float32(f.Interpolate([]float64{18, 48}, []float64{0, 1}))
		slide := float32(f.Interpolate([]float64{18, 48}, []float64{12, 0}))
		d.SetAlpha(fade).SetTextAlign(core.TextAlignStart).
			SetFillColor(amber).FillRect(cx-212, 268+slide, 3, 104)
		d.SetFillColor(paper).FillTextBox(
			"Draw every frame from its time. Ask for the same frame twice and it comes out the same — that is what turns a composition into a video.",
			cx-190, 264+slide, 420, core.Font{Size: 20})
		d.SetAlpha(fade).SetFillColor(muted).
			FillText("THE ONE RULE", cx-190, 402+slide, core.Font{Size: 10, Weight: core.FontWeightBold})
	}}
}

// soundScene turns the sound around the frame into a ring of peaks. The
// scene starts at frame from of the reel, where the sound's time is.
func soundScene(sound *music.Sound, from int) motion.Scene {
	return motion.Scene{Frames: sceneFrames, Draw: func(d *core.Drawing, f motion.Frame) {
		heading(d, f, "SOUND", "Music written bar by bar")
		cx := float32(f.Size.Width) / 2
		const cy, inner, scale = 368, 68, 90
		d.SetAlpha(0.04).SetFillColor(paper).BeginPath().Ellipse(cx, cy, inner-8, inner-8).Fill()
		d.SetAlpha(0.15).SetStrokeColor(paper).SetLineWidth(1).
			BeginPath().Ellipse(cx, cy, inner, inner).Stroke()
		at := time.Duration(float64(from)/reelFPS*float64(time.Second)) + f.Time()
		amps := sound.Waveform(at, 100*time.Millisecond, 112)
		for i, a := range amps {
			angle := -math.Pi/2 + 2*math.Pi*float64(i)/float64(len(amps))
			r := inner + 3 + scale*float32(min(a, 1))
			cos, sin := float32(math.Cos(angle)), float32(math.Sin(angle))
			c := motion.InterpolateColor(float64(i)/float64(len(amps)-1), []float64{0, 1}, []core.Color{amber, blue})
			d.SetAlpha(0.5+0.5*float32(min(a, 1))).SetStrokeColor(c).SetLineWidth(2).
				BeginPath().MoveTo(cx+inner*cos, cy+inner*sin).
				LineTo(cx+r*cos, cy+r*sin).Stroke()
		}
		d.SetAlpha(1).SetFillColor(amber).BeginPath().Ellipse(cx, cy, 4, 4).Fill()
	}}
}

// outroScene ends on the address of the repository.
func outroScene() motion.Scene {
	return motion.Scene{Frames: sceneFrames, Draw: func(d *core.Drawing, f motion.Frame) {
		backdrop(d, f)
		cx := float32(f.Size.Width) / 2
		rise := float32(min(f.Spring(core.SpringConfig{Damping: 13}), 1))
		fade := float32(f.Interpolate([]float64{0, 14}, []float64{0, 1}))
		d.SetAlpha(fade).SetTextAlign(core.TextAlignCenter).SetFillColor(amber).
			FillText("THANKS FOR WATCHING", cx, 232, core.Font{Size: 11, Weight: core.FontWeightBold})
		d.SetAlpha(rise).SetFillColor(paper).
			FillText("github.com/oneo-me/nsgo-motion/motion", cx, 288+12*(1-rise), core.Font{Size: 25, Family: core.FontMonospace})
		ease := motion.Interpolation{Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeOut}}
		rule := float32(f.Interpolate([]float64{18, 50}, []float64{0, 1}, ease))
		d.SetAlpha(1).SetFillColor(amber).FillRect(cx-60*rule, 312, 120*rule, 2)
		d.SetAlpha(fade).SetFillColor(muted).
			FillText("Thirty seconds, drawn frame by frame.", cx, 350, core.Font{Size: 14})
	}}
}

// backdrop paints the scene's own background, so a transition reveals it
// instead of the scene underneath.
func backdrop(d *core.Drawing, f motion.Frame) {
	d.SetAlpha(1).SetFillColor(background).
		FillRect(0, 0, float32(f.Size.Width), float32(f.Size.Height))
}

// heading draws a scene's label and title, both rising into view.
func heading(d *core.Drawing, f motion.Frame, label, title string) {
	cx := float32(f.Size.Width) / 2
	rise := float32(min(f.Spring(core.SpringConfig{Damping: 13}), 1))
	fade := float32(f.Interpolate([]float64{0, 12}, []float64{0, 1}))
	d.SetAlpha(fade).SetTextAlign(core.TextAlignCenter).SetFillColor(amber).
		FillText(label, cx, 184, core.Font{Size: 11, Weight: core.FontWeightBold})
	d.SetAlpha(rise).SetFillColor(paper).
		FillText(title, cx, 234+12*(1-rise), core.Font{Size: 40, Weight: core.FontWeightBold})
}

// chrome draws the brand, the scene number and a thin rule on every frame.
func chrome(d *core.Drawing, f motion.Frame) {
	w := float32(f.Size.Width)
	chapter := min(f.Index/(sceneFrames-turnFrames), 4) + 1
	d.SetAlpha(0.55).SetTextAlign(core.TextAlignStart).SetFillColor(muted).
		FillText("NSGO MOTION", 62, 54, core.Font{Size: 9, Weight: core.FontWeightBold})
	d.SetTextAlign(core.TextAlignEnd).
		FillText(fmt.Sprintf("%02d / 05", chapter), w-56, 54, core.Font{Size: 9, Weight: core.FontWeightBold})
	d.SetAlpha(0.08).SetStrokeColor(paper).SetLineWidth(1).
		BeginPath().MoveTo(56, 68).LineTo(w-56, 68).Stroke()
	d.SetAlpha(0.9).SetFillColor(amber).BeginPath().Ellipse(48, 51, 3, 3).Fill()
}

// waveform draws the sound's peaks along the bottom.
func waveform(d *core.Drawing, f motion.Frame, sound *music.Sound) {
	const bars, height = 96, 14
	amps := sound.Waveform(f.Time(), 100*time.Millisecond, bars)
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	step := (w - 96) / bars
	y := h - 28
	for i, a := range amps {
		bar := max(float32(a)*height, 1)
		c := motion.InterpolateColor(float64(i)/float64(bars-1), []float64{0, 1}, []core.Color{amber, blue})
		d.SetFillColor(core.RGBA(uint32(c), 0.45+0.45*float32(min(a, 1)))).
			FillRect(48+float32(i)*step, y-bar, 2.5, 2*bar)
	}
}

// theme is the thirty-second soundtrack: at 60 beats a minute, a chord
// a bar over a pad and a bass, sixteenth-note arpeggios, and a kick on
// every beat played from samples the program makes.
func theme() music.Composition {
	pad := &music.Track{Name: "pad", Instrument: music.Pad, Volume: 0.5, Reverb: 0.5}
	bass := &music.Track{Name: "bass", Instrument: music.Bass, Volume: 0.8}
	arp := &music.Track{Name: "arp", Instrument: music.ElectricPiano, Volume: 0.7, Reverb: 0.35,
		Humanize: music.Humanize{Velocity: 0.05}}
	drums := &music.Track{Name: "drums", Volume: 0.9}
	kick := kickSound()
	chords := []struct {
		bass  int
		notes []int
	}{
		{45, []int{57, 60, 64, 69}}, // Am
		{41, []int{53, 57, 60, 65}}, // F
		{48, []int{60, 64, 67, 72}}, // C
		{43, []int{55, 59, 62, 67}}, // G
	}
	pattern := []int{0, 1, 2, 3, 2, 1, 0, 2, 1, 3, 2, 1, 0, 1, 2, 3}
	return music.Composition{
		Tempo: 60, Bars: 8,
		Tracks:   []*music.Track{pad, bass, arp, drums},
		Duration: time.Duration(reelFrames) * time.Second / reelFPS,
		FadeIn:   800 * time.Millisecond, FadeOut: 1600 * time.Millisecond,
		Compose: func(s *music.Sheet, b music.Bar) {
			c := chords[b.Loop(len(chords)).Index]
			s.Chord(pad, 0, b.Beats, c.notes, 0.35)
			s.Note(bass, 0, b.Beats-0.1, c.bass, 0.6)
			for i, k := range pattern {
				v := 0.5
				if i%4 == 0 {
					v = 0.62
				}
				s.Note(arp, float64(i)/4, 0.22, c.notes[k]+12, v)
			}
			for beat := range 4 {
				s.Play(drums, kick, float64(beat))
			}
		},
	}
}

// kickSound returns a short falling thump.
func kickSound() *music.Sound {
	samples := make([]float32, int(0.3*music.SampleRate))
	for i := range samples {
		t := float64(i) / music.SampleRate
		env := min(t/0.002, 1) * math.Exp(-16*t)
		samples[i] = float32(0.5 * env * math.Sin(2*math.Pi*(80*t-58.33*t*t)))
	}
	sound, err := music.SoundOf(samples, music.SampleRate, 1)
	if err != nil {
		log.Fatal(err)
	}
	return sound
}
