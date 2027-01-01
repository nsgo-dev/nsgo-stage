// Command cut renders a ten-second edit to dist/cut.mp4, or the path given: a
// shot of a bouncing ball cut into normal speed, slow motion, a freeze and a
// rewind, on tracks with a picture in picture, captions and music. The shot is
// a timeline with sounds of its own, so its sound follows every cut; give a
// video file as the second argument to cut that instead.
package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	path := "dist/cut.mp4"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	var shot motion.Source
	if len(os.Args) > 2 {
		footage, err := motion.OpenFootage(os.Args[2])
		if err != nil {
			log.Fatal(err)
		}
		defer footage.Close()
		if footage.Duration() < shotLength {
			log.Fatalf("%s is shorter than %v", os.Args[2], shotLength)
		}
		shot = footage
	} else {
		knock, err := audio.Render(context.Background(), knock())
		if err != nil {
			log.Fatal(err)
		}
		shot = ball(knock)
	}
	music, err := audio.Render(context.Background(), bed())
	if err != nil {
		log.Fatal(err)
	}
	err = motion.Video(context.Background(), edit(shot, music), path, motion.Options{
		Progress: motion.ProgressBar(os.Stdout),
	})
	if err != nil {
		fmt.Println()
		log.Fatal(err)
	}
}

// shotLength is how much of the shot the edit uses.
const shotLength = 4 * time.Second

// edit is the timeline.
func edit(shot motion.Source, music *audio.Sound) motion.Timeline {
	const sec = time.Second
	// The main track: the cuts stay on whole seconds whatever joins them.
	main := motion.InOrder(
		motion.Clip{Source: shot, Duration: 3 * sec, Fit: motion.FitCover},
		motion.Clip{Source: shot, In: sec, Duration: 3 * sec, Speed: 0.5, Fit: motion.FitCover,
			Enter: motion.Transition{Duration: sec / 2, Present: motion.WhipPan(motion.FromRight)}},
		motion.Clip{Source: shot, In: 5 * sec / 2, Duration: sec, Freeze: true, Fit: motion.FitCover, Style: pushIn},
		motion.Clip{Source: shot, Duration: 3 * sec, Speed: -1, Fit: motion.FitCover,
			Exit: motion.Transition{Duration: sec / 2, Present: motion.DipTo(core.RGB(0))}},
	)
	// The captions: one for each cut, fading in and out.
	var captions []motion.Clip
	fade := motion.Transition{Duration: sec / 4}
	for i, text := range []string{"Real time", "Half speed", "Freeze", "Rewind"} {
		captions = append(captions, motion.Clip{
			Source: caption(text), At: main[i].At + sec/4, Duration: main[i].Duration - sec/2, Enter: fade, Exit: fade,
		})
	}
	return motion.Timeline{
		Width: 1280, Height: 720, FPS: 30, Scale: 2,
		Tracks: []motion.Track{
			{Clips: main},
			// The whole shot again, small in a corner while it slows down.
			{
				Clips: []motion.Clip{{Source: shot, At: 7 * sec / 2, Duration: 2 * sec, In: sec, Mute: true, Enter: fade, Exit: fade}},
				Style: func(_ motion.Frame, s *motion.Style) {
					s.Scale, s.OriginX, s.OriginY = 0.28, 0.96, 0.07
				},
			},
			{Clips: captions},
			{Volume: 0.5, Clips: []motion.Clip{{Source: motion.Sound(music), Duration: 10 * sec, Exit: motion.Transition{Duration: sec}}}},
		},
	}
}

// pushIn moves slowly in on a clip.
func pushIn(f motion.Frame, s *motion.Style) {
	s.Scale = 1 + 0.12*float32(f.Progress())
}

// caption is text in a pill at the bottom left.
func caption(text string) motion.Draw {
	font := core.Font{Size: 20, Weight: core.FontWeightSemibold}
	return func(d *core.Drawing, f motion.Frame) {
		y := float32(f.Size.Height) - 34
		d.SetFillColor(core.RGBA(0x0b1020, 0.75)).BeginPath().RoundRect(28, y-26, d.MeasureText(text, font)+32, 38, 19).Fill()
		d.SetFillColor(core.RGB(0xffffff)).FillText(text, 44, y, font)
	}
}

// ball is the shot: a ball that bounces once a second, knocking as it lands.
func ball(knock *audio.Sound) motion.Timeline {
	var knocks []motion.Clip
	for i := range int(shotLength / time.Second) {
		knocks = append(knocks, motion.Clip{Source: motion.Sound(knock), At: time.Duration(i) * time.Second, Duration: knockLength})
	}
	return motion.Timeline{
		Width: 1280, Height: 720, FPS: 30, Scale: 2, Duration: shotLength,
		Tracks: []motion.Track{{Clips: []motion.Clip{{Source: motion.Draw(bounce)}}}, {Clips: knocks}},
	}
}

// bounce draws the ball over its floor.
func bounce(d *core.Drawing, f motion.Frame) {
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	d.SetFillGradient(core.CanvasLinear(0, 0, 0, h,
		core.GradientStop{Offset: 0, Color: core.RGB(0x3b6fe0)},
		core.GradientStop{Offset: 1, Color: core.RGB(0xf2b6c6)})).FillRect(0, 0, w, h)
	d.SetFillColor(core.RGB(0x2a2f55)).FillRect(0, h-70, w, 70)
	t := math.Mod(f.Seconds(), 1)
	up := float32(4 * t * (1 - t))
	x := w * (0.15 + 0.7*float32(f.Seconds()/shotLength.Seconds()))
	d.SetFillColor(core.RGBA(0x000000, 0.35-0.25*up)).BeginPath().Ellipse(x, h-52, 34+16*up, 7).Fill()
	d.SetFillColor(core.RGB(0xffd34d)).BeginPath().Arc(x, h-84-190*up, 30, 0, 7, false).Fill()
}

const knockLength = 900 * time.Millisecond

// knock is the sound of the ball landing.
func knock() audio.Composition {
	wood := &audio.Track{Name: "wood", Instrument: audio.Marimba, Reverb: 0.2}
	return audio.Composition{
		Tempo: 60, Bars: 1, Tracks: []*audio.Track{wood}, Duration: knockLength, FadeOut: 200 * time.Millisecond,
		Compose: func(s *audio.Sheet, _ audio.Bar) { s.Note(wood, 0, 0.5, 48, 0.9) },
	}
}

// bed is the music under the edit.
func bed() audio.Composition {
	pad := &audio.Track{Name: "pad", Instrument: audio.Pad, Reverb: 0.5}
	return audio.Composition{
		Tempo: 96, Bars: 4, Tracks: []*audio.Track{pad}, Duration: 10 * time.Second, Loudness: -22,
		Compose: func(s *audio.Sheet, b audio.Bar) {
			s.Chord(pad, 0, 4, [][]int{{50, 57, 62, 66}, {47, 54, 62, 66}, {43, 55, 59, 62}, {45, 57, 61, 64}}[b.Index], 0.5)
		},
	}
}
