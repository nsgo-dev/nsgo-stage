// Command launch renders NSGo Stage's launch film in each language of
// its catalogs (locales) to dist/launch-<language>.mp4, or into the
// directory given: six scenes in a 1080×1512 portrait video over a
// soundtrack written in Go, each scene two bars of it.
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
	"github.com/nsgo-dev/nsgo-stage/examples/launch/locales"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	fps = 30
	// scale is the film's pixels per point.
	scale = 2
)

func main() {
	dir := "dist"
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal(err)
	}
	sound, err := audio.Render(context.Background(), soundtrack(length()))
	if err != nil {
		log.Fatal(err)
	}
	for _, lang := range locales.Catalog.Languages() {
		path := filepath.Join(dir, "launch-"+lang+".mp4")
		fmt.Println(path)
		err = motion.Video(context.Background(), film(sound, locales.In(lang)), path, motion.Options{
			Progress: motion.ProgressBar(os.Stdout),
		})
		if err != nil {
			fmt.Println()
			log.Fatal(err)
		}
	}
}

// length is how long the film plays: its bars of music.
func length() time.Duration {
	return time.Duration(series(nil, locales.In(locales.Source)).Frames()) * time.Second / fps
}

// film is the composition in say's language: a backdrop that drifts
// from each scene's colors to the next, under the scenes.
func film(sound *audio.Sound, say locales.Messages) motion.Composition {
	s := series(sound, say)
	return motion.Composition{
		Width: 1080, Height: 1512, FPS: fps, Frames: s.Frames(), Scale: scale,
		Background: white,
		MotionBlur: motion.MotionBlur{Samples: 2},
		Sound:      sound,
		Draw: func(d *core.Drawing, f motion.Frame) {
			backdrop(d, f)
			s.Draw(d, f)
		},
	}
}

// A scene lasts two bars, 60 frames each, plus half of the transitions
// on its sides, so that the middle of each transition falls on a bar
// line. The last scene lasts three bars.
const (
	bar     = 60
	overlap = 20
)

// starts are the frames the scenes start on.
var starts = []int{0, 110, 230, 350, 470, 590}

// series is the six scenes, each drifting up and out as the next rises
// in.
func series(sound *audio.Sound, say locales.Messages) motion.Series {
	in := func(scene func(*core.Drawing, motion.Frame, locales.Messages)) func(*core.Drawing, motion.Frame) {
		return func(d *core.Drawing, f motion.Frame) { scene(d, f, say) }
	}
	scenes := []motion.Scene{
		{Frames: 2*bar + overlap/2, Draw: in(cover)},
		{Frames: 2*bar + overlap, Draw: in(frames)},
		{Frames: 2*bar + overlap, Draw: func(d *core.Drawing, f motion.Frame) { music(d, f, say, sound) }},
		{Frames: 2*bar + overlap, Draw: in(instruments)},
		{Frames: 2*bar + overlap, Draw: in(features)},
		{Frames: 3*bar + overlap/2, Draw: in(ending)},
	}
	var transitions []motion.Transition
	for range len(scenes) - 1 {
		transitions = append(transitions, motion.Transition{
			Frames: overlap, Timing: motion.LinearTiming(easeInOut), Present: drift(),
		})
	}
	return motion.Series{Scenes: scenes, Transitions: transitions}
}

// drift is the transition: the leaving scene fades as it drifts up, and
// the entering one rises in once it has gone, its parts after it one by
// one, so that neither covers the frame and their words never mix.
func drift() motion.Presentation {
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering motion.Layer) {
		out := motion.Interpolate(p, []float64{0, 0.45}, []float64{1, 0})
		in := motion.Interpolate(p, []float64{0.3, 0.6}, []float64{0, 1})
		d.Save().Translate(0, -36*float32(p))
		leaving(d, out)
		d.Restore()
		d.Save().Translate(0, 36*float32(1-p))
		entering(d, in)
		d.Restore()
	}
}

// look is a scene's backdrop: a vertical gradient and two soft glows.
type look struct {
	top, bottom core.Color
	glows       [2]glow
}

// glow is a soft light at a fraction of the frame's size.
type glow struct {
	x, y, r float64
	color   core.Color
}

var looks = []look{
	{core.RGB(0xf8f6ff), core.RGB(0xfff0f6), [2]glow{{0.12, 0.16, 330, pinkSoft}, {0.92, 0.7, 360, violetSoft}}},
	{core.RGB(0xf0f5ff), core.RGB(0xf5f0ff), [2]glow{{0.9, 0.12, 330, cyanSoft}, {0.08, 0.82, 360, violetSoft}}},
	{core.RGB(0xfff3f7), core.RGB(0xfff6ee), [2]glow{{0.15, 0.1, 330, pinkSoft}, {0.88, 0.86, 360, core.RGB(0xffd2a8)}}},
	{core.RGB(0xf4f1ff), core.RGB(0xecf7ff), [2]glow{{0.86, 0.2, 330, violetSoft}, {0.12, 0.84, 360, cyanSoft}}},
	{core.RGB(0xeffaf6), core.RGB(0xf2f4ff), [2]glow{{0.1, 0.24, 330, core.RGB(0xa6ebd6)}, {0.9, 0.86, 360, cyanSoft}}},
	{core.RGB(0xfbfaff), core.RGB(0xf3f1fb), [2]glow{{0.5, 0.06, 360, violetSoft}, {0.5, 0.98, 380, pinkSoft}}},
}

// noise moves the glows.
var noise = motion.NewNoise(7)

// backdrop fills the frame with the look of the scene showing, easing
// into the next look across each transition.
func backdrop(d *core.Drawing, f motion.Frame) {
	w, h := float64(f.Size.Width), float64(f.Size.Height)
	// at is the scene showing, with a fraction while the next eases in.
	var at float64
	for i := 1; i < len(starts); i++ {
		mid := float64(starts[i] + overlap/2)
		at += f.Interpolate([]float64{mid - 24, mid + 24}, []float64{0, 1}, easeInOut)
	}
	i := min(int(at), len(looks)-2)
	k := at - float64(i)
	a, b := looks[i], looks[i+1]
	mix := func(x, y core.Color) core.Color {
		return motion.InterpolateColor(k, []float64{0, 1}, []core.Color{x, y})
	}
	lerp := func(x, y float64) float64 { return x + (y-x)*k }

	// The gradients: the look's, and the next one's fading in over it,
	// which mixes their colors as one gradient of the mixed colors does.
	gradient := func(l look) {
		picture(d, f, 0, 0, float32(w), float32(h), func(d *core.Drawing) {
			d.SetFillGradient(core.CanvasLinear(0, 0, 0, float32(h),
				core.GradientStop{Offset: 0, Color: l.top},
				core.GradientStop{Offset: 1, Color: l.bottom})).
				FillRect(0, 0, float32(w), float32(h))
		})
	}
	gradient(a)
	if k > 0 {
		d.Save().SetAlpha(float32(k))
		gradient(b)
		d.Restore()
	}
	t := f.Seconds()
	for j := range 2 {
		g, n := a.glows[j], b.glows[j]
		x := lerp(g.x, n.x)*w + 24*noise.At2(t*0.25, float64(j))
		y := lerp(g.y, n.y)*h + 24*noise.At2(float64(j)+5, t*0.25)
		r := float32(lerp(g.r, n.r) * (1 + 0.04*math.Sin(t*1.3+float64(j))))
		glowAt(d, f, float32(x), float32(y), r, mix(g.color, n.color))
	}
}

// glowR is the radius the glows are rasterized at, the largest they grow.
const glowR = 400

// glowAt draws a soft light of radius r and color c centered on (x, y):
// a white glow tinted, so that one picture serves every color and size.
func glowAt(d *core.Drawing, f motion.Frame, x, y, r float32, c core.Color) {
	stops := func(c core.Color) []core.GradientStop {
		return []core.GradientStop{{Offset: 0, Color: c.Faded(0.55)}, {Offset: 0.55, Color: c.Faded(0.22)}, {Offset: 1, Color: c.Faded(0)}}
	}
	if drawDirectly {
		d.SetFillGradient(core.CanvasRadial(x, y, 0, x, y, r, stops(c)...)).FillRect(x-r, y-r, 2*r, 2*r)
		return
	}
	glow := f.Picture(2*glowR, 2*glowR, func(d *core.Drawing) {
		d.SetFillGradient(core.CanvasRadial(glowR, glowR, 0, glowR, glowR, glowR, stops(white)...)).
			FillRect(0, 0, 2*glowR, 2*glowR)
	})
	d.DrawTintedImageIn(glow, c, x-r, y-r, 2*r, 2*r)
}
