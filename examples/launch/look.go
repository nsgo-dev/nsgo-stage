package main

import (
	"embed"
	"log"
	"math"

	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

// The palette: near-black ink, two greys, and the icon's three ribbons.
var (
	ink    = core.RGB(0x1d1d2c)
	sub    = core.RGB(0x5f6075)
	faint  = core.RGB(0x9a9bb0)
	white  = core.RGB(0xffffff)
	pink   = core.RGB(0xff5e9a)
	violet = core.RGB(0x7b61ff)
	cyan   = core.RGB(0x3aa0ff)
	mint   = core.RGB(0x2fbf98)

	pinkSoft   = core.RGB(0xffa3cf)
	violetSoft = core.RGB(0xb9a6ff)
	cyanSoft   = core.RGB(0x8eebff)
)

//go:embed icon/*.svg
var iconFiles embed.FS

// icon is the app icon's ribbons, back to front, parsed before rendering.
var icon = func() []*core.SVG {
	var layers []*core.SVG
	for _, name := range []string{"03-ribbon-cyan.svg", "02-ribbon-violet.svg", "01-ribbon-pink.svg"} {
		data, err := iconFiles.ReadFile("icon/" + name)
		if err != nil {
			log.Fatal(err)
		}
		svg, err := core.ParseSVG(data)
		if err != nil {
			log.Fatal(err)
		}
		layers = append(layers, svg)
	}
	return layers
}()

var (
	easeOut   = motion.Interpolation{Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeOut}}
	easeInOut = motion.Interpolation{Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeInOut}}
)

// appear is how far an element that starts entering on frame at of f
// has come in, eased from 0 to 1 over two thirds of a second. Frames
// count from just before the middle of the scene's entering transition.
func appear(f motion.Frame, at float64) float32 {
	at += overlap/2 - 3
	return float32(f.Interpolate([]float64{at, at + 20}, []float64{0, 1}, easeOut))
}

// font returns the system font at size and weight.
func font(size float32, weight core.FontWeight) core.Font {
	return core.Font{Size: core.Points(size), Weight: weight}
}

// mono returns the fixed-pitch font at size.
func mono(size float32) core.Font {
	return core.Font{Size: core.Points(size), Family: core.FontMonospace}
}

// text draws s with its baseline at y, rising into place as a goes from
// 0 to 1.
func text(d *core.Drawing, f motion.Frame, s string, x, y float32, ft core.Font, c core.Color, align core.TextAlign, a float32) {
	d.SetAlpha(a).SetTextAlign(align).SetFillColor(c)
	switch align {
	case core.TextAlignCenter:
		x -= d.MeasureText(s, ft) / 2
	case core.TextAlignRight, core.TextAlignEnd:
		x -= d.MeasureText(s, ft)
	}
	textAt(d, f, s, x, y+14*(1-a), ft, c)
	d.SetAlpha(1)
}

// textAt draws s from x with its baseline at y as a picture in a box on
// whole pixels, so that its glyphs land where they would drawn directly.
// Text is drawn into a picture alone, as glyphs come out the same over
// nothing as over what is opaque, but not over what is translucent.
func textAt(d *core.Drawing, f motion.Frame, s string, x, y float32, ft core.Font, c core.Color) {
	if s == "" {
		return
	}
	size := float32(ft.Size)
	bx, by := snap(x-size/2), snap(y-1.5*size)
	picture(d, f, bx, by, d.MeasureText(s, ft)+size+1, 2.2*size+1, func(d *core.Drawing) {
		d.SetTextAlign(core.TextAlignLeft).SetFillColor(c).FillText(s, x-bx, y-by, ft)
	})
}

// snap returns v down to a whole pixel.
func snap(v float32) float32 { return float32(math.Floor(float64(v*scale))) / scale }

// title draws a scene's eyebrow and its two-line headline, entering
// one after another.
func title(d *core.Drawing, f motion.Frame, accent core.Color, eyebrow string, lines ...string) {
	cx := float32(f.Size.Width) / 2
	text(d, f, eyebrow, cx, 100, font(13, core.FontWeightBold), accent, core.TextAlignCenter, appear(f, 0))
	for i, l := range lines {
		text(d, f, l, cx, 148+44*float32(i), font(38, core.FontWeightBold), ink, core.TextAlignCenter, appear(f, 3+3*float64(i)))
	}
}

// drawDirectly draws what pictures hold straight into the frame, for
// tests to compare with them.
var drawDirectly bool

// picture draws what draw draws in a w by h point box at x, y, with d's
// transform and alpha: as a picture, rasterized once and moved, faded and
// blurred as pixels, or drawn directly to compare.
func picture(d *core.Drawing, f motion.Frame, x, y, w, h float32, draw func(d *core.Drawing)) {
	if drawDirectly {
		d.Save().Translate(x, y)
		draw(d)
		d.Restore()
		return
	}
	d.DrawImage(f.Picture(w, h, draw), x, y)
}

// card fills a frosted backdrop-blur rounded card with a soft shadow and crisp
// glass edge under it.
func card(d *core.Drawing, f motion.Frame, x, y, w, h, r, a float32) {
	// m is how far the shadow reaches.
	const m = 48
	dy := 14 * (1 - a)
	d.Save().SetAlpha(a)
	picture(d, f, x-m, y-m+dy, w+2*m, h+2*m+12, func(d *core.Drawing) {
		d.SetShadow(core.RGBA(0x2a2350, 0.10), 0, 12, 32).
			SetFillColor(white.Faded(0.01)).BeginPath().RoundRect(m, m, w, h, r).Fill()
	})
	f.BackdropBlur(d, x, y+dy, w, h, motion.BackdropBlur{
		Radius:       18,
		CornerRadius: r,
		Tint:         white.Faded(0.68),
		Filters:      []core.Filter{core.Saturate(1.35)},
	})
	picture(d, f, x-1, y-1+dy, w+2, h+2, func(d *core.Drawing) {
		d.SetStrokeColor(white.Faded(0.75)).SetLineWidth(1).
			BeginPath().RoundRect(1, 1, w, h, r).Stroke()
	})
	d.Restore()
}

// glassCard draws a Liquid Glass rounded card with a soft shadow under it.
func glassCard(d *core.Drawing, f motion.Frame, x, y, w, h, r, a float32, tint core.Color) {
	const m = 48
	dy := 14 * (1 - a)
	d.Save().SetAlpha(a)
	picture(d, f, x-m, y-m+dy, w+2*m, h+2*m+12, func(d *core.Drawing) {
		d.SetShadow(core.RGBA(0x2a2350, 0.10), 0, 12, 32).
			SetFillColor(white.Faded(0.01)).BeginPath().RoundRect(m, m, w, h, r).Fill()
	})
	f.Glass(d, x, y+dy, w, h, motion.Glass{
		Effect:       core.GlassRegular,
		CornerRadius: r,
		Tint:         tint,
	})
	d.Restore()
}

// pill draws s in a Liquid Glass rounded capsule centered on cx, returning its width.
func pill(d *core.Drawing, f motion.Frame, s string, cx, cy float32, ft core.Font, fill, color core.Color, a float32) float32 {
	m := d.TextMetrics(s, ft)
	w := m.Width + 2*float32(ft.Size)
	h := 2.2 * float32(ft.Size)
	d.Save().SetAlpha(a)
	f.Glass(d, cx-w/2, cy-h/2, w, h, motion.Glass{
		Effect:       core.GlassRegular,
		CornerRadius: h / 2,
		Tint:         fill.Faded(0.32),
	})
	textAt(d, f, s, cx-m.Width/2, cy+(m.Ascent-m.Descent)/2, ft, color)
	d.Restore()
	return w
}

// row draws pills side by side, centered on cx, each entering a little
// after the one before from frame at.
func row(d *core.Drawing, f motion.Frame, words []string, cx, cy float32, ft core.Font, fill, color core.Color, at float64) {
	const gap = 8
	widths := make([]float32, len(words))
	total := float32(gap * (len(words) - 1))
	for i, w := range words {
		widths[i] = d.MeasureText(w, ft) + 2*float32(ft.Size)
		total += widths[i]
	}
	x := cx - total/2
	for i, w := range words {
		a := appear(f, at+3*float64(i))
		pill(d, f, w, x+widths[i]/2, cy+10*(1-a), ft, fill, color, a)
		x += widths[i] + gap
	}
}

// appIcon draws the icon: its ribbons on a white tile, size points wide,
// centered on (cx, cy), tilted gently in 3D.
func appIcon(d *core.Drawing, f motion.Frame, cx, cy, size, a float32) {
	// m is how far the shadow reaches.
	m := size / 2
	t := f.Seconds()
	tile := f.Picture(size+2*m, size+2*m, func(d *core.Drawing) {
		d.SetShadow(core.RGBA(0x2a2350, 0.14), 0, size/10, size/4).
			SetFillGradient(core.CanvasLinear(m, m, m, m+size,
				core.GradientStop{Offset: 0, Color: white},
				core.GradientStop{Offset: 1, Color: core.RGB(0xf1f0f8)})).
			BeginPath().RoundRect(m, m, size, size, size*0.225).Fill().
			SetShadow(core.RGBA(0, 0), 0, 0, 0)
		for _, layer := range icon {
			d.DrawSVGIn(layer, m, m, size, size)
		}
	})
	d.Save().SetAlpha(a)
	f.Draw3D(d, tile, cx-size/2-m, cy-size/2-m, size+2*m, size+2*m, motion.Draw3DOptions{
		Transform: core.Transform{
			Perspective: 650,
			RotateX:     float32(7 * math.Cos(t*1.1)),
			RotateY:     float32(15 * math.Sin(t*1.4)),
		},
	})
	d.Restore()
}

// ribbon fills a band waving across the frame from x0 to x1 like the
// icon's ribbons: around y by amp, wave points long, its width swelling
// and thinning as it twists, tapered at both ends, shaded from c0 to c1.
func ribbon(d *core.Drawing, x0, x1, y, amp, wave, phase, width float32, c0, c1 core.Color) {
	const n = 96
	top := make([][2]float32, n+1)
	bottom := make([][2]float32, n+1)
	for i := range n + 1 {
		t := float64(i) / n
		x := x0 + (x1-x0)*float32(t)
		a := 2*math.Pi*float64(x/wave) + float64(phase)
		c := y + amp*float32(math.Sin(a))
		taper := math.Pow(math.Sin(math.Pi*t), 0.5)
		half := width / 2 * float32(taper*(0.45+0.55*math.Abs(math.Cos(a*0.5+0.6))))
		top[i] = [2]float32{x, c - half}
		bottom[i] = [2]float32{x, c + half}
	}
	d.SetFillGradient(core.CanvasLinear(x0, 0, x1, 0,
		core.GradientStop{Offset: 0, Color: c0},
		core.GradientStop{Offset: 1, Color: c1})).
		BeginPath().MoveTo(top[0][0], top[0][1])
	for _, p := range top[1:] {
		d.LineTo(p[0], p[1])
	}
	for i := n; i >= 0; i-- {
		d.LineTo(bottom[i][0], bottom[i][1])
	}
	d.ClosePath().Fill()
}

// ribbons draws the three ribbons flowing with time around y.
func ribbons(d *core.Drawing, f motion.Frame, y, a float32) {
	w := float32(f.Size.Width)
	t := float32(f.Seconds())
	d.Save().SetAlpha(a)
	ribbon(d, -60, w+60, y+6, 26, 300, 1.9+0.9*t, 30, cyanSoft, cyan)
	ribbon(d, -60, w+60, y, 30, 340, 3.4+0.7*t, 36, violetSoft, violet)
	ribbon(d, -60, w+60, y-4, 34, 380, 0.2+0.8*t, 42, pinkSoft, pink)
	d.Restore()
}
