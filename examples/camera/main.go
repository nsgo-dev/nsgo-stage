// Command camera renders eight seconds of a camera moving through layers placed
// in depth to dist/camera.mp4, or the path given: under the sea it moves slowly
// in between kelp and rocks, and its focus goes from a fish nearby to a
// jellyfish and a title far behind.
package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	path := "dist/camera.mp4"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	// Grain takes more bits than a clean picture does.
	err := motion.Video(context.Background(), film(), path, motion.Options{
		Quality: 90, Progress: motion.ProgressBar(os.Stdout),
	})
	if err != nil {
		fmt.Println()
		log.Fatal(err)
	}
}

// film is the timeline: the sea, graded as a whole.
func film() motion.Timeline {
	return motion.Timeline{
		Width: 1280, Height: 720, FPS: 30, Scale: 2, Duration: 8 * time.Second,
		Background: core.RGB(0x03101f),
		Tracks: []motion.Track{{
			Clips: []motion.Clip{{Source: motion.Draw(sea)}},
			Style: func(_ motion.Frame, s *motion.Style) {
				s.Layer.Grade = motion.Grade{
					Contrast: 0.08, Vignette: motion.Vignette{Strength: 0.55, Start: 0.35}, Grain: motion.Grain{Strength: 0.009},
				}
			},
		}},
	}
}

// The depths things stand at. The camera starts 495 points in front of 0.
const (
	kelpZ  = 235
	fishZ  = 200
	jellyZ = -300
	titleZ = -370
)

// camera is where the camera stands in a frame, and what it is focused on.
func camera(f motion.Frame) motion.Camera {
	ease := motion.Interpolation{Easing: core.Easing{Kind: core.EasingSin, Mode: core.EaseModeInOut}}
	cam := f.Camera()
	cam.Position.Z -= float32(f.Interpolate([]float64{0, 239}, []float64{0, 110}, ease))
	x := float32(f.Interpolate([]float64{0, 239}, []float64{-14, 16}, ease))
	cam.Position.X += x
	cam.Target.X += x * 0.4
	cam.Roll = float32(f.Interpolate([]float64{0, 239}, []float64{-0.8, 0.6}, ease))
	// The lens turns evenly in the inverse of the distance, as a focus ring
	// does.
	near, far := cam.Depth(motion.Point3{Z: fishZ}), cam.Depth(motion.Point3{Z: jellyZ})
	to := float32(f.Interpolate([]float64{75, 125}, []float64{0, 1}, ease))
	cam.Aperture = 13
	cam.Focus = 1 / ((1-to)/near + to/far)
	return cam
}

// sea places everything.
func sea(d *core.Drawing, f motion.Frame) {
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	rest := f.Camera()
	// The water has no depth to move or blur by.
	water(d, f, w, h)
	f.Space(d, camera(f), func(d *core.Drawing, s *motion.Space) {
		// at places a layer z deep so that from where the camera of a frame
		// stands it looks as drawn: composed flat, it comes apart as the
		// camera moves.
		at := func(z float32) motion.Place {
			k := rest.Depth(motion.Point3{Z: z}) / rest.Depth(motion.Point3{})
			return motion.Place{X: w / 2 * (1 - k), Y: h / 2 * (1 - k), Z: z, Scale: k}
		}
		plain := motion.LayerOptions{}
		s.Layer(d, at(-2000), plain, func(d *core.Drawing) { rocks(d, w, h, 3, 186, 44, core.RGB(0x0f4a66)) })
		s.Layer(d, at(-1300), plain, func(d *core.Drawing) { rocks(d, w, h, 8, 206, 40, core.RGB(0x0b3650)) })
		// The floor lies flat, 150 points under the eye.
		s.Layer(d, motion.Place{X: w / 2, Y: h/2 + 150, Z: -900, RotateX: 90}, plain, floor)
		s.Layer(d, at(titleZ), motion.LayerOptions{Glow: motion.Glow{Radius: 16, Strength: 0.35, Color: core.RGB(0x58c8ff)}}, func(d *core.Drawing) {
			in := float32(f.Interpolate([]float64{95, 140}, []float64{0, 1}))
			d.SetAlpha(in * 0.95).SetTextAlign(core.TextAlignCenter).SetFillColor(core.RGB(0xe9f8ff))
			d.FillText("Below the light", w/2-66, h/2-40, core.Font{Size: 38, Weight: core.FontWeightMedium})
		})
		s.Layer(d, at(-700), plain, func(d *core.Drawing) {
			for i, x := range []float32{40, 66, 96, 566, 598, 622} {
				frond(d, f, x, h+30, 190+float32(i%3)*46, 7, uint64(i), core.RGB(0x0a4650))
			}
		})
		s.Layer(d, at(-1000), motion.LayerOptions{Glow: motion.Glow{Radius: 8, Strength: 0.5}}, func(d *core.Drawing) {
			jellyfish(d, f, 178, 96, 15, 5)
			jellyfish(d, f, 236, 66, 10, 9)
		})
		s.Layer(d, at(jellyZ), motion.LayerOptions{Glow: motion.Glow{Radius: 18, Strength: 0.75}}, func(d *core.Drawing) {
			jellyfish(d, f, 470, 128, 42, 1)
		})
		for i, z := range []float32{-420, 150} {
			s.Layer(d, at(z), plain, func(d *core.Drawing) { plankton(d, f, w, h, uint64(i)) })
		}
		s.Layer(d, at(fishZ), plain, func(d *core.Drawing) { fish(d, f) })
		s.Layer(d, at(kelpZ), plain, func(d *core.Drawing) {
			for i, x := range []float32{-34, 6, 44, 604, 640, 676} {
				frond(d, f, x, h+40, 300+float32(i*37%90), 15, uint64(20+i), core.RGB(0x04222b))
			}
		})
	})
}

var noise = motion.NewNoise(7)

// water is what lies behind all: light falling from above.
func water(d *core.Drawing, f motion.Frame, w, h float32) {
	d.SetFillGradient(core.CanvasLinear(0, -40, 0, h,
		core.GradientStop{Offset: 0, Color: core.RGB(0x52c3d6)},
		core.GradientStop{Offset: 0.35, Color: core.RGB(0x1f7f9f)},
		core.GradientStop{Offset: 0.75, Color: core.RGB(0x125676)},
		core.GradientStop{Offset: 1, Color: core.RGB(0x0b3a58)})).FillRect(0, 0, w, h)
	f.Layer(d, motion.LayerOptions{Blur: 9}, func(d *core.Drawing) {
		for i := range 7 {
			t := f.Seconds()*0.12 + float64(i)*3
			x := float32(i)*105 - 20 + 26*float32(noise.At2(t, 1))
			a := 0.1 + 0.07*float32(noise.At2(t*2, 2))
			d.SetFillGradient(core.CanvasLinear(0, -20, 0, h*0.9,
				core.GradientStop{Offset: 0, Color: core.RGBA(0xd8fbff, a*2)},
				core.GradientStop{Offset: 1, Color: core.RGBA(0xd8fbff, 0)}))
			d.BeginPath().MoveTo(x, -30).LineTo(x+34, -30).LineTo(x-40, h).LineTo(x-130, h).ClosePath().Fill()
		}
	})
}

// rocks draws a ridge whose top wanders by rise around y.
func rocks(d *core.Drawing, w, h float32, seed float64, y, rise float32, c core.Color) {
	d.SetFillColor(c).BeginPath().MoveTo(-w, 2*h)
	for x := -w; x <= 2*w; x += 6 {
		v := noise.At2(float64(x)/150, seed) + 0.35*noise.At2(float64(x)/42, seed+9) + 0.12*noise.At2(float64(x)/13, seed+18)
		d.LineTo(x, y-rise*float32(v))
	}
	d.LineTo(2*w, 2*h).ClosePath().Fill()
}

// floor is sand with ripples, fading into the water far away: up is away.
func floor(d *core.Drawing) {
	d.SetFillGradient(core.CanvasLinear(0, -1100, 0, 900,
		core.GradientStop{Offset: 0, Color: core.RGBA(0x0b3650, 0)},
		core.GradientStop{Offset: 0.25, Color: core.RGB(0x0e3f56)},
		core.GradientStop{Offset: 0.6, Color: core.RGB(0x1d5563)},
		core.GradientStop{Offset: 1, Color: core.RGB(0x17414b)})).FillRect(-3000, -1100, 6000, 2400)
	d.SetLineWidth(5).SetStrokeColor(core.RGBA(0x9fdcdc, 0.09))
	for i := range 34 {
		y := float32(i)*46 - 640
		d.BeginPath()
		for x := float32(-1500); x <= 1500; x += 30 {
			d.LineTo(x, y+26*float32(noise.At2(float64(x)/260, float64(i)*0.35)))
		}
		d.Stroke()
	}
}

// frond draws kelp of a height growing from x, y, its leaves width long at
// most, that sways.
func frond(d *core.Drawing, f motion.Frame, x, y, height, width float32, seed uint64, c core.Color) {
	sway := func(up float32) float32 {
		t := f.Seconds()*0.35 + float64(seed)*1.7
		return up * up * width * 3.2 * float32(noise.At2(t-float64(up)*0.7, float64(seed)))
	}
	const n = 26
	d.SetFillColor(c).SetStrokeColor(c).SetLineWidth(width * 0.18).SetLineCap(core.CapRound).BeginPath()
	for i := range n + 1 {
		up := float32(i) / n
		d.LineTo(x+sway(up), y-height*up)
	}
	d.Stroke()
	for i := 1; i <= n; i++ {
		up := float32(i) / n
		px, py := x+sway(up), y-height*up
		side := float32(1 - i%2*2)
		long := width * (2.7 - 1.5*up) * (0.8 + 0.4*float32(motion.Random(seed*100+uint64(i))))
		droop := long * 0.45 * float32(1+0.4*noise.At2(f.Seconds()*0.5, float64(i)+float64(seed)*9))
		d.BeginPath().MoveTo(px, py).
			QuadTo(px+side*long*0.55, py-long*0.55, px+side*long, py-long*0.2+droop*0.4).
			QuadTo(px+side*long*0.5, py+long*0.08, px, py+width*0.25).ClosePath().Fill()
	}
}

// jellyfish draws one around x, y whose bell is r wide to each side.
func jellyfish(d *core.Drawing, f motion.Frame, x, y, r float32, seed float64) {
	t := f.Seconds()
	beat := float32(math.Sin(t*2.1 + seed))
	y += 7*float32(math.Sin(t*0.8+seed)) - beat*r*0.05
	wide, tall := r*(1+0.07*beat), r*(0.95-0.08*beat)
	d.SetLineCap(core.CapRound)
	for i := range 11 {
		from := (float32(i)/10 - 0.5) * 1.6
		thick := i%3 == 1
		long, line, a := r*(2.6+0.9*float32(noise.At2(float64(i), seed))), r*0.025, float32(0.5)
		if thick {
			long, line, a = r*2, r*0.09, 0.4
		}
		d.SetLineWidth(line).SetStrokeGradient(core.CanvasLinear(0, y, 0, y+long,
			core.GradientStop{Offset: 0, Color: core.RGBA(0xffc7e6, a)},
			core.GradientStop{Offset: 1, Color: core.RGBA(0x9fb4ff, 0)}))
		d.BeginPath()
		for k := range 25 {
			down := float32(k) / 24
			wave := float32(noise.At3(float64(from)*0.8, float64(down)*1.3-t*0.45, seed))
			d.LineTo(x+from*wide*(1-0.35*down)+wave*down*r*0.55, y+down*long)
		}
		d.Stroke()
	}
	bell := func(k float32) {
		d.BeginPath().MoveTo(x-wide*k, y+r*0.06).
			CubicTo(x-wide*k, y-tall*1.35*k, x+wide*k, y-tall*1.35*k, x+wide*k, y+r*0.06)
		// The rim hangs in folds.
		const folds = 7
		for i := range folds {
			a := x + wide*k*(1-2*float32(i)/folds)
			b := x + wide*k*(1-2*float32(i+1)/folds)
			d.QuadTo((a+b)/2, y+r*0.26*k, b, y+r*0.06)
		}
		d.ClosePath()
	}
	d.SetFillGradient(core.CanvasRadial(x, y-tall*0.25, r*0.1, x, y-tall*0.2, r*1.15,
		core.GradientStop{Offset: 0, Color: core.RGBA(0xffb3da, 0.55)},
		core.GradientStop{Offset: 0.65, Color: core.RGBA(0xd58bf0, 0.6)},
		core.GradientStop{Offset: 1, Color: core.RGBA(0xf3e4ff, 0.9)}))
	bell(1)
	d.Fill()
	d.SetFillGradient(core.CanvasLinear(0, y-tall, 0, y,
		core.GradientStop{Offset: 0, Color: core.RGBA(0xffffff, 0.35)},
		core.GradientStop{Offset: 1, Color: core.RGBA(0xff8fcf, 0.25)}))
	bell(0.62)
	d.Fill()
}

// fish draws a small one that hovers by the kelp and swims off.
func fish(d *core.Drawing, f motion.Frame) {
	t := f.Seconds()
	leave := float32(f.Interpolate([]float64{70, 150}, []float64{0, 1}, motion.Interpolation{Easing: core.Easing{Kind: core.EasingQuad, Mode: core.EaseModeIn}}))
	d.Translate(214-leave*330, 236+4*float32(math.Sin(t*1.7))-leave*30).Rotate(0.05*float32(math.Sin(t*1.3))).Scale(0.92, 0.92)
	beat := float32(math.Sin(t * (6 + 5*float64(leave))))
	orange, white, dark := core.RGB(0xff8a2a), core.RGB(0xfff3e2), core.RGB(0x2b1a16)
	// Tail and fins behind the body.
	d.SetFillColor(core.RGB(0xf06a1c))
	d.BeginPath().MoveTo(34, 0).QuadTo(50, -20+beat*5, 62, -17+beat*9).QuadTo(56, beat*6, 62, 17+beat*9).QuadTo(50, 20+beat*5, 34, 0).ClosePath().Fill()
	d.BeginPath().MoveTo(-14, -18).QuadTo(6, -40, 26, -13).ClosePath().Fill()
	d.BeginPath().MoveTo(-4, 18).QuadTo(10, 34, 22, 12).ClosePath().Fill()
	body := func() {
		d.BeginPath().MoveTo(-44, 2).CubicTo(-30, -28, 14, -28, 40, 0).CubicTo(14, 28, -30, 26, -44, 2).ClosePath()
	}
	d.SetFillGradient(core.CanvasLinear(0, -24, 0, 24,
		core.GradientStop{Offset: 0, Color: core.RGB(0xffa53d)}, core.GradientStop{Offset: 1, Color: orange}))
	body()
	d.Fill()
	d.Save()
	body()
	d.Clip()
	for _, x := range []float32{-17, 14} {
		for _, k := range []struct {
			wide float32
			c    core.Color
		}{{13, dark}, {9, white}} {
			d.SetFillColor(k.c).BeginPath().MoveTo(x-k.wide/2, -30).QuadTo(x-k.wide/2-6, 0, x-k.wide/2, 30).
				LineTo(x+k.wide/2, 30).QuadTo(x+k.wide/2-6, 0, x+k.wide/2, -30).ClosePath().Fill()
		}
	}
	d.Restore()
	d.SetFillColor(core.RGB(0xf06a1c)).BeginPath().MoveTo(0, 4).QuadTo(14, -2+beat*3, 17, 10+beat*4).QuadTo(8, 14, 0, 4).ClosePath().Fill()
	d.SetFillColor(white).BeginPath().Arc(-31, -4, 4.6, 0, 7, false).Fill()
	d.SetFillColor(dark).BeginPath().Arc(-32, -4, 2.8, 0, 7, false).Fill()
	d.SetFillColor(white).BeginPath().Arc(-33, -5, 0.9, 0, 7, false).Fill()
}

// plankton draws specks that drift.
func plankton(d *core.Drawing, f motion.Frame, w, h float32, seed uint64) {
	d.SetComposite(core.CompositeLighter)
	for i := range 40 {
		at := func(k uint64) float64 { return motion.Random(seed*1000 + uint64(i)*4 + k) }
		x := float32(at(0))*(w+120) - 60 + 14*float32(noise.At2(f.Seconds()*0.12, at(3)*90))
		y := float32(math.Mod(at(1)*float64(h+80)+f.Seconds()*4, float64(h+80))) - 40
		d.SetFillColor(core.RGBA(0xc9f6ff, 0.18+0.4*float32(at(2)))).BeginPath().Arc(x, y, 0.6+1.1*float32(at(3)), 0, 7, false).Fill()
	}
}
