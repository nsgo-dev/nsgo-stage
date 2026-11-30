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
	"github.com/oneo-me/nsgo-motion"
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
	sound, err := theme(time.Duration(reelFrames) * time.Second / reelFPS)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	err = motion.Video(context.Background(), reel(sound), path, motion.Options{
		Progress: func(p motion.Progress) { fmt.Printf("\r%d/%d", p.Done, p.Total) },
	})
	fmt.Println()
	if err != nil {
		log.Fatal(err)
	}
}

// reel is the composition: five scenes joined by four transitions, with
// the sound's waveform along the bottom.
func reel(sound *motion.Sound) motion.Composition {
	series := motion.Series{
		Scenes: []motion.Scene{
			titleScene(), motionScene(), textScene(), soundScene(sound), outroScene(),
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
		Draw: func(d *core.Drawing, f motion.Frame) {
			volume := f.Interpolate([]float64{0, 24, float64(frames - 48), float64(frames - 1)}, []float64{0, 1, 1, 0})
			f.Audio(sound, motion.AudioOptions{Volume: volume})
			series.Draw(d, f)
			chrome(d, f)
			waveform(d, f, sound, volume)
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

// soundScene turns the sound around the frame into a ring of peaks.
func soundScene(sound *motion.Sound) motion.Scene {
	return motion.Scene{Frames: sceneFrames, Draw: func(d *core.Drawing, f motion.Frame) {
		heading(d, f, "SOUND", "A track mixed from frames")
		cx := float32(f.Size.Width) / 2
		const cy, inner, scale = 368, 68, 90
		d.SetAlpha(0.04).SetFillColor(paper).BeginPath().Ellipse(cx, cy, inner-8, inner-8).Fill()
		d.SetAlpha(0.15).SetStrokeColor(paper).SetLineWidth(1).
			BeginPath().Ellipse(cx, cy, inner, inner).Stroke()
		amps := sound.Waveform(f, 100*time.Millisecond, 112)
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
			FillText("github.com/oneo-me/nsgo-motion", cx, 288+12*(1-rise), core.Font{Size: 25, Family: core.FontMonospace})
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

// waveform draws the sound's peaks along the bottom, dimming as the
// composition's volume fades.
func waveform(d *core.Drawing, f motion.Frame, sound *motion.Sound, volume float64) {
	const bars, height = 96, 14
	amps := sound.Waveform(f, 100*time.Millisecond, bars)
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	step := (w - 96) / bars
	y := h - 28
	for i, a := range amps {
		bar := max(float32(a*volume)*height, 1)
		c := motion.InterpolateColor(float64(i)/float64(bars-1), []float64{0, 1}, []core.Color{amber, blue})
		d.SetFillColor(core.RGBA(uint32(c), 0.45+0.45*float32(min(a, 1)))).
			FillRect(48+float32(i)*step, y-bar, 2.5, 2*bar)
	}
}

// theme returns a thirty-second soundtrack: a four-chord progression,
// eighth-note arpeggios over it and a soft kick on every bar.
func theme(d time.Duration) (*motion.Sound, error) {
	seconds := d.Seconds()
	n := int(seconds * motion.SampleRate)
	samples := make([]float32, 2*n)
	progression := []struct {
		bass  float64
		notes []float64
	}{
		{110, []float64{220, 261.63, 329.63, 440}},
		{87.31, []float64{174.61, 220, 261.63, 349.23}},
		{130.81, []float64{261.63, 329.63, 392, 523.25}},
		{98, []float64{196, 246.94, 293.66, 392}},
	}
	const chordSeconds = 4
	for c := 0; float64(c)*chordSeconds < seconds; c++ {
		start := float64(c) * chordSeconds
		dur := min(chordSeconds, seconds-start)
		chord := progression[c%len(progression)]
		for k, note := range chord.notes {
			addPad(samples, start, dur, note, 0.012, 0.42+0.16*float64(k)/float64(len(chord.notes)-1))
		}
		addPad(samples, start, dur, chord.bass, 0.035, 0.5)
	}
	const arpStep = 0.25
	pattern := []int{0, 1, 2, 3, 2, 1, 0, 2, 1, 3, 2, 1, 0, 1, 2, 3}
	for k := 0; float64(k)*arpStep < seconds; k++ {
		chord := progression[(k/16)%len(progression)]
		pan := 0.44
		if k%2 == 1 {
			pan = 0.56
		}
		addPluck(samples, float64(k)*arpStep, chord.notes[pattern[k%len(pattern)]], 0.055, pan)
	}
	for start := 0.0; start < seconds; start++ {
		addKick(samples, start)
	}
	var peak float32
	for _, v := range samples {
		peak = max(peak, float32(math.Abs(float64(v))))
	}
	if peak > 0 {
		for i := range samples {
			samples[i] *= 0.55 / peak
		}
	}
	return motion.SoundOf(samples, motion.SampleRate, 2)
}

// addPluck adds a decaying string at start, panned between the ears.
func addPluck(out []float32, start, freq, amp, pan float64) {
	const dur = 0.9
	i0 := int(start * motion.SampleRate)
	n := min(int(dur*motion.SampleRate), len(out)/2-i0)
	for i := range n {
		t := float64(i) / motion.SampleRate
		env := min(t/0.005, 1) * math.Exp(-t/0.3) * min((dur-t)/0.05, 1)
		v := amp * env * (math.Sin(2*math.Pi*freq*t) + 0.3*math.Sin(4*math.Pi*freq*t))
		out[2*(i0+i)] += float32(v * (1 - pan))
		out[2*(i0+i)+1] += float32(v * pan)
	}
}

// addPad adds a swelling chord tone at start for dur seconds.
func addPad(out []float32, start, dur, freq, amp, pan float64) {
	i0 := int(start * motion.SampleRate)
	n := min(int(dur*motion.SampleRate), len(out)/2-i0)
	for i := range n {
		t := float64(i) / motion.SampleRate
		env := min(t/0.5, 1) * min((dur-t)/0.5, 1)
		v := amp * env * (math.Sin(2*math.Pi*freq*t) + 0.3*math.Sin(4*math.Pi*freq*t+0.7))
		out[2*(i0+i)] += float32(v * (1 - pan))
		out[2*(i0+i)+1] += float32(v * pan)
	}
}

// addKick adds a short falling thump at start.
func addKick(out []float32, start float64) {
	const dur = 0.3
	i0 := int(start * motion.SampleRate)
	n := min(int(dur*motion.SampleRate), len(out)/2-i0)
	for i := range n {
		t := float64(i) / motion.SampleRate
		env := min(t/0.002, 1) * math.Exp(-16*t)
		v := 0.045 * env * math.Sin(2*math.Pi*(80*t-58.33*t*t))
		out[2*(i0+i)] += float32(v)
		out[2*(i0+i)+1] += float32(v)
	}
}
