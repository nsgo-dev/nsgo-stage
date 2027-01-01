// Command launch renders NSGo Stage's launch film in each language of
// its catalogs (locales) to dist/launch-<language>.mp4, or into the
// directory given: seven scenes in a 1080×1512 portrait video over a
// soundtrack written in Go, each scene two bars of it.
package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"image/png"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/examples/launch/locales"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo-stage/stage3d"
	"github.com/nsgo-dev/nsgo/core"
)

//go:embed scene3d/*
var stage3DFiles embed.FS

// openStage3D opens the embedded 3D orbital ribbons sculpture and its
// looping cutscene for headless rendering.
func openStage3D() (*stage3d.Scene, error) {
	sub, err := fs.Sub(stage3DFiles, "scene3d")
	if err != nil {
		return nil, err
	}
	return stage3d.OpenFS(sub, "stage.scene.yaml", stage3d.Options{
		Width:          640,
		Height:         640,
		MSAA:           4,
		StudioLighting: true,
		CutscenePath:   "stage.cutscene.yaml",
		CutsceneLoop:   true,
	})
}

const (
	fps = 30
	// scale is the film's pixels per point.
	scale = 2
)

// stillFrames are representative key frames across all seven scenes for
// visual QA (poster frame 0, then one settled frame inside each scene).
var stillFrames = []struct {
	name  string
	index int
}{
	{"01-cover", 0},
	{"02-frames", 185},
	{"03-music", 310},
	{"04-instruments", 425},
	{"05-stage3d", 545},
	{"06-features", 665},
	{"07-ending", 865},
}

func main() {
	langsFlag := flag.String("langs", "", "comma-separated subset of languages to render (default all)")
	stillsDir := flag.String("stills", "", "optional directory to export key-frame PNGs for every scene")
	flag.Parse()

	dir := "dist"
	if flag.NArg() > 0 {
		dir = flag.Arg(0)
	}

	langs := locales.Catalog.Languages()
	if *langsFlag != "" {
		allowed := make(map[string]bool, len(langs))
		for _, l := range langs {
			allowed[l] = true
		}
		var picked []string
		for _, raw := range strings.Split(*langsFlag, ",") {
			l := strings.TrimSpace(raw)
			if l == "" {
				continue
			}
			if !allowed[l] {
				log.Fatalf("unknown language %q (available: %s)", l, strings.Join(langs, ", "))
			}
			picked = append(picked, l)
		}
		if len(picked) > 0 {
			langs = picked
		}
	}

	sound, err := audio.Render(context.Background(), soundtrack(length()))
	if err != nil {
		log.Fatal(err)
	}
	sc3d, err := openStage3D()
	if err != nil {
		log.Fatal(err)
	}
	defer sc3d.Close()

	if *stillsDir != "" {
		for _, lang := range langs {
			outDir := filepath.Join(*stillsDir, lang)
			if err := os.MkdirAll(outDir, 0o755); err != nil {
				log.Fatal(err)
			}
			tl := film(sound, sc3d, locales.In(lang))
			for _, sf := range stillFrames {
				path := filepath.Join(outDir, sf.name+".png")
				fmt.Println(path)
				img, err := motion.Still(tl, sf.index, motion.Options{})
				if err != nil {
					log.Fatal(err)
				}
				f, err := os.Create(path)
				if err != nil {
					log.Fatal(err)
				}
				if err := png.Encode(f, img); err != nil {
					f.Close()
					log.Fatal(err)
				}
				if err := f.Close(); err != nil {
					log.Fatal(err)
				}
			}
		}
		if flag.NArg() == 0 {
			return
		}
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal(err)
	}
	for _, lang := range langs {
		path := filepath.Join(dir, "launch-"+lang+".mp4")
		fmt.Println(path)
		err = motion.Video(context.Background(), film(sound, sc3d, locales.In(lang)), path, motion.Options{
			Progress: motion.ProgressBar(os.Stdout),
		})
		if err != nil {
			fmt.Println()
			log.Fatal(err)
		}
	}
}

// barLength is a bar of the music, and lead how long before its cut a scene
// starts to come in: half of a transition.
const (
	barLength = 4 * time.Minute / tempo
	lead      = time.Second / 3

	barFrames  = 4 * 60 * fps / tempo
	leadFrames = fps / 3
)

// length is how long the film plays: its bars of music.
func length() time.Duration { return bars * barLength }

// film is the timeline in say's language: a backdrop that drifts from each
// scene's colors to the next, the scenes and the music.
func film(sound *audio.Sound, sc3d *stage3d.Scene, say locales.Messages) motion.Timeline {
	return motion.Timeline{
		Width: 1080, Height: 1512, FPS: fps, Scale: scale,
		Background: white,
		MotionBlur: motion.MotionBlur{Samples: 2},
		Tracks: []motion.Track{
			{Clips: []motion.Clip{{Source: motion.Draw(backdrop)}}},
			{Clips: scenes(sound, sc3d, say)},
			{Clips: []motion.Clip{{Source: motion.Sound(sound), Duration: length()}}},
		},
	}
}

// Every scene is cut on a bar line, sceneBars after the one before, and the
// last plays to the end.
const sceneBars = 2

// scenes are the seven scenes, joined by silky GPU-composited transitions. Each
// but the first moves from its first frame as it comes in, lead before its cut.
func scenes(sound *audio.Sound, sc3d *stage3d.Scene, say locales.Messages) []motion.Clip {
	scene := func(present motion.Presentation, draw func(*core.Drawing, motion.Frame, locales.Messages)) motion.Clip {
		return motion.Clip{
			Source:   motion.Draw(func(d *core.Drawing, f motion.Frame) { draw(d, f, say) }),
			Duration: sceneBars * barLength,
			In:       lead,
			Enter:    motion.Transition{Duration: 2 * lead, Timing: motion.LinearTiming(easeInOut), Present: present},
		}
	}
	first, last := scene(nil, cover), scene(motion.BlurFade(20), ending)
	first.In, first.Enter = 0, motion.Transition{}
	last.Duration = 3 * barLength
	return motion.InOrder(
		first,
		scene(motion.BlurFade(18), frames),
		scene(motion.SoftWipe(motion.FromRight, 0.22), func(d *core.Drawing, f motion.Frame, say locales.Messages) {
			music(d, f, say, sound)
		}),
		scene(motion.BlurFade(16), instruments),
		scene(motion.Cube(motion.FromRight), func(d *core.Drawing, f motion.Frame, say locales.Messages) {
			stage3dShowcase(d, f, say, sc3d)
		}),
		scene(motion.SoftWipe(motion.FromBottom, 0.22), features),
		last,
	)
}

// look is a scene's backdrop: a vertical gradient and three luminous radial glow clouds.
type look struct {
	top, bottom core.Color
	glows       [3]glow
}

// glow is a soft light at a fraction of the frame's size.
type glow struct {
	x, y, r float64
	color   core.Color
}

var looks = []look{
	// 1. Cover: luminous pearl with rose, violet, and airy cyan clouds.
	{core.RGB(0xf9f6ff), core.RGB(0xfff1f7), [3]glow{
		{0.10, 0.14, 340, pinkSoft},
		{0.92, 0.62, 370, violetSoft},
		{0.18, 0.88, 320, cyanSoft},
	}},
	// 2. Frames (Motion Studio): cool sky & indigo studio light.
	{core.RGB(0xeef5ff), core.RGB(0xf4f0ff), [3]glow{
		{0.88, 0.12, 350, cyanSoft},
		{0.08, 0.78, 370, violetSoft},
		{0.85, 0.88, 300, mintSoft},
	}},
	// 3. Music: warm coral rose & sunset peach over soft lavender.
	{core.RGB(0xfff2f7), core.RGB(0xfff5ec), [3]glow{
		{0.14, 0.12, 350, pinkSoft},
		{0.88, 0.82, 370, amberSoft},
		{0.86, 0.24, 310, violetSoft},
	}},
	// 4. Instruments: electric violet & crisp cyan console glow.
	{core.RGB(0xf2efff), core.RGB(0xebf7ff), [3]glow{
		{0.86, 0.18, 350, violetSoft},
		{0.10, 0.80, 370, cyanSoft},
		{0.78, 0.90, 310, mintSoft},
	}},
	// 5. Stage3D: sculpted lavender, icy cyan, and coral rim light.
	{core.RGB(0xf0eeff), core.RGB(0xfceeff), [3]glow{
		{0.16, 0.30, 360, cyanSoft},
		{0.86, 0.64, 370, pinkSoft},
		{0.50, 0.12, 320, violetSoft},
	}},
	// 6. Features: fresh mint & airy sky atmosphere.
	{core.RGB(0xecfbf6), core.RGB(0xf1f4ff), [3]glow{
		{0.12, 0.20, 350, mintSoft},
		{0.90, 0.84, 370, cyanSoft},
		{0.84, 0.18, 290, amberSoft},
	}},
	// 7. Ending: serene luminous pearl with balanced violet, rose, and cyan clouds.
	{core.RGB(0xfaf8ff), core.RGB(0xf4f1fc), [3]glow{
		{0.50, 0.08, 370, violetSoft},
		{0.88, 0.84, 370, pinkSoft},
		{0.12, 0.76, 330, cyanSoft},
	}},
}

// noise moves the glows.
var noise = motion.NewNoise(7)

// backdrop fills the frame with the look of the scene showing, easing
// into the next look across each transition.
func backdrop(d *core.Drawing, f motion.Frame) {
	w, h := float64(f.Size.Width), float64(f.Size.Height)
	// at is the scene showing, with a fraction while the next eases in.
	var at float64
	for i := 1; i < len(looks); i++ {
		mid := (time.Duration(i) * sceneBars * barLength).Seconds() * fps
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
	for j := range 3 {
		g, n := a.glows[j], b.glows[j]
		x := lerp(g.x, n.x)*w + 26*noise.At2(t*0.25, float64(j))
		y := lerp(g.y, n.y)*h + 26*noise.At2(float64(j)+5, t*0.25)
		r := float32(lerp(g.r, n.r) * (1 + 0.045*math.Sin(t*1.3+float64(j))))
		glowAt(d, f, float32(x), float32(y), r, mix(g.color, n.color))
	}
}

// glowR is the radius the glows are rasterized at, the largest they grow.
const glowR = 400

// glowAt draws a soft light of radius r and color c centered on (x, y):
// a white glow tinted, so that one picture serves every color and size.
func glowAt(d *core.Drawing, f motion.Frame, x, y, r float32, c core.Color) {
	stops := func(c core.Color) []core.GradientStop {
		return []core.GradientStop{
			{Offset: 0, Color: c.Faded(0.62)},
			{Offset: 0.52, Color: c.Faded(0.26)},
			{Offset: 1, Color: c.Faded(0)},
		}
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
