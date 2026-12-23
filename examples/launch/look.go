package main

import (
	"embed"
	"log"
	"math"

	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

// The palette: deep slate ink, neutral greys, and the icon's luminous ribbons.
var (
	ink    = core.RGB(0x1d1d2c)
	sub    = core.RGB(0x5a5c72)
	faint  = core.RGB(0x9496ab)
	white  = core.RGB(0xffffff)
	pink   = core.RGB(0xff5e9a)
	violet = core.RGB(0x7b61ff)
	cyan   = core.RGB(0x3aa0ff)
	mint   = core.RGB(0x2fbf98)
	amber  = core.RGB(0xff9f43)

	mintDeep = core.RGB(0x158a6b) // Mint for small text on light.

	pinkSoft   = core.RGB(0xff9ec8)
	violetSoft = core.RGB(0xb49eff)
	cyanSoft   = core.RGB(0x7ce2ff)
	mintSoft   = core.RGB(0x82e6c8)
	amberSoft  = core.RGB(0xffca96)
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
	if a <= 0 || s == "" {
		return
	}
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

// textFit draws s like text, shrinking its font size slightly if needed so it
// never exceeds maxW points in any language.
func textFit(d *core.Drawing, f motion.Frame, s string, x, y, maxW float32, ft core.Font, c core.Color, align core.TextAlign, a float32) {
	if a <= 0 || s == "" {
		return
	}
	if w := d.MeasureText(s, ft); w > maxW && maxW > 0 {
		ft.Size = core.Points(float32(ft.Size) * maxW / w)
	}
	text(d, f, s, x, y, ft, c, align, a)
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
// one after another, auto-fitting each line to the canvas width.
func title(d *core.Drawing, f motion.Frame, accent core.Color, eyebrow string, lines ...string) {
	cx := float32(f.Size.Width) / 2
	maxW := float32(f.Size.Width) - 72
	text(d, f, eyebrow, cx, 92, font(13, core.FontWeightBold), accent, core.TextAlignCenter, appear(f, 0))
	for i, l := range lines {
		textFit(d, f, l, cx, 138+44*float32(i), maxW, font(36, core.FontWeightBold), ink, core.TextAlignCenter, appear(f, 3+3*float64(i)))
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

// card draws a pure-white borderless rounded card with an ultra-soft diffused
// shadow under it.
func card(d *core.Drawing, f motion.Frame, x, y, w, h, r, a float32) {
	if a <= 0 {
		return
	}
	const m = 48
	dy := 14 * (1 - a)
	d.Save().SetAlpha(a)
	picture(d, f, x-m, y-m+dy, w+2*m, h+2*m+16, func(d *core.Drawing) {
		d.SetShadow(core.RGBA(0x231d48, 0.085), 0, 14, 34).
			SetFillColor(white).BeginPath().RoundRect(m, m, w, h, r).Fill().
			SetShadow(core.RGBA(0, 0), 0, 0, 0)
	})
	d.Restore()
}

// frostedCard draws a translucent backdrop-blur card with a soft diffused shadow.
func frostedCard(d *core.Drawing, f motion.Frame, x, y, w, h, r, a float32, tint core.Color) {
	if a <= 0 {
		return
	}
	const m = 48
	dy := 14 * (1 - a)
	d.Save().SetAlpha(a)
	picture(d, f, x-m, y-m+dy, w+2*m, h+2*m+12, func(d *core.Drawing) {
		d.SetShadow(core.RGBA(0x231d48, 0.09), 0, 12, 30).
			SetFillColor(white.Faded(0.01)).BeginPath().RoundRect(m, m, w, h, r).Fill()
	})
	f.BackdropBlur(d, x, y+dy, w, h, motion.BackdropBlur{
		Radius:       18,
		CornerRadius: r,
		Tint:         tint,
		Filters:      []core.Filter{core.Saturate(1.3)},
	})
	d.Restore()
}

// glassCard draws a Liquid Glass rounded card with a soft shadow under it.
func glassCard(d *core.Drawing, f motion.Frame, x, y, w, h, r, a float32, tint core.Color) {
	if a <= 0 {
		return
	}
	const m = 48
	dy := 14 * (1 - a)
	d.Save().SetAlpha(a)
	picture(d, f, x-m, y-m+dy, w+2*m, h+2*m+12, func(d *core.Drawing) {
		d.SetShadow(core.RGBA(0x231d48, 0.10), 0, 12, 32).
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
	if a <= 0 {
		return 0
	}
	m := d.TextMetrics(s, ft)
	w := m.Width + 1.9*float32(ft.Size)
	h := 2.15 * float32(ft.Size)
	d.Save().SetAlpha(a)
	f.Glass(d, cx-w/2, cy-h/2, w, h, motion.Glass{
		Effect:       core.GlassRegular,
		CornerRadius: h / 2,
		Tint:         fill.Faded(0.38),
	})
	textAt(d, f, s, cx-m.Width/2, cy+(m.Ascent-m.Descent)/2, ft, color)
	d.Restore()
	return w
}

// softPill draws s in a clean pure-white capsule with a delicate shadow.
func softPill(d *core.Drawing, f motion.Frame, s string, cx, cy float32, ft core.Font, fill, color core.Color, a float32) float32 {
	if a <= 0 {
		return 0
	}
	m := d.TextMetrics(s, ft)
	w := m.Width + 1.9*float32(ft.Size)
	h := 2.15 * float32(ft.Size)
	const pad = 16
	d.Save().SetAlpha(a)
	picture(d, f, cx-w/2-pad, cy-h/2-pad, w+2*pad, h+2*pad+6, func(d *core.Drawing) {
		d.SetShadow(core.RGBA(0x231d48, 0.08), 0, 4, 12).
			SetFillColor(fill).BeginPath().RoundRect(pad, pad, w, h, h/2).Fill().
			SetShadow(core.RGBA(0, 0), 0, 0, 0)
	})
	textAt(d, f, s, cx-m.Width/2, cy+(m.Ascent-m.Descent)/2, ft, color)
	d.Restore()
	return w
}

// row draws pills side by side, centered on cx, each entering a little
// after the one before from frame at. If the pills exceed maxW, they wrap
// cleanly into balanced centered rows so no language overflows.
func row(d *core.Drawing, f motion.Frame, words []string, cx, cy float32, ft core.Font, fill, color core.Color, at float64) {
	rowIn(d, f, words, cx, cy, float32(f.Size.Width)-64, ft, fill, color, at, false)
}

// softRow draws pure-white shadow pills, auto-wrapping into balanced centered rows.
func softRow(d *core.Drawing, f motion.Frame, words []string, cx, cy float32, ft core.Font, fill, color core.Color, at float64) {
	rowIn(d, f, words, cx, cy, float32(f.Size.Width)-64, ft, fill, color, at, true)
}

func rowIn(d *core.Drawing, f motion.Frame, words []string, cx, cy, maxW float32, ft core.Font, fill, color core.Color, at float64, soft bool) {
	if len(words) == 0 {
		return
	}
	const gap = 8
	widths := make([]float32, len(words))
	total := float32(gap * (len(words) - 1))
	for i, w := range words {
		widths[i] = d.MeasureText(w, ft) + 1.9*float32(ft.Size)
		total += widths[i]
	}

	// Split into balanced lines if the single row would exceed maxW.
	var lines [][]int
	if total <= maxW {
		idx := make([]int, len(words))
		for i := range idx {
			idx[i] = i
		}
		lines = [][]int{idx}
	} else {
		// Find a split point that keeps two rows balanced, or greedy wrap if >2.
		bestSplit := -1
		bestDiff := float32(1e9)
		for split := 1; split < len(words); split++ {
			var w1, w2 float32
			for i := 0; i < split; i++ {
				w1 += widths[i]
			}
			w1 += float32(gap * (split - 1))
			for i := split; i < len(words); i++ {
				w2 += widths[i]
			}
			w2 += float32(gap * (len(words) - split - 1))
			if w1 <= maxW && w2 <= maxW {
				diff := w1 - w2
				if diff < 0 {
					diff = -diff
				}
				if diff < bestDiff {
					bestDiff = diff
					bestSplit = split
				}
			}
		}
		if bestSplit > 0 {
			l1 := make([]int, bestSplit)
			for i := range l1 {
				l1[i] = i
			}
			l2 := make([]int, len(words)-bestSplit)
			for i := range l2 {
				l2[i] = bestSplit + i
			}
			lines = [][]int{l1, l2}
		} else {
			var cur []int
			var curW float32
			for i := range words {
				add := widths[i]
				if len(cur) > 0 {
					add += gap
				}
				if len(cur) > 0 && curW+add > maxW {
					lines = append(lines, cur)
					cur = []int{i}
					curW = widths[i]
				} else {
					cur = append(cur, i)
					curW += add
				}
			}
			if len(cur) > 0 {
				lines = append(lines, cur)
			}
		}
	}

	lineH := 2.15*float32(ft.Size) + 9
	startY := cy - float32(len(lines)-1)*lineH/2
	order := 0
	for li, line := range lines {
		var lw float32
		for i, idx := range line {
			lw += widths[idx]
			if i > 0 {
				lw += gap
			}
		}
		x := cx - lw/2
		y := startY + float32(li)*lineH
		for _, idx := range line {
			a := appear(f, at+2.5*float64(order))
			if soft {
				softPill(d, f, words[idx], x+widths[idx]/2, y+10*(1-a), ft, fill, color, a)
			} else {
				pill(d, f, words[idx], x+widths[idx]/2, y+10*(1-a), ft, fill, color, a)
			}
			x += widths[idx] + gap
			order++
		}
	}
}

// appIcon draws the icon: its ribbons on a white tile, size points wide,
// centered on (cx, cy), backed by a soft luminous halo and tilted gently in 3D.
func appIcon(d *core.Drawing, f motion.Frame, cx, cy, size, a float32) {
	if a <= 0 {
		return
	}
	m := size / 2
	t := f.Seconds()

	// Soft luminous multi-hue aura behind the floating tile.
	hr := size * 1.12
	d.Save().SetAlpha(a * 0.85)
	picture(d, f, cx-hr, cy-hr, 2*hr, 2*hr, func(d *core.Drawing) {
		d.SetFillGradient(core.CanvasRadial(hr, hr, 0, hr, hr, hr,
			core.GradientStop{Offset: 0, Color: violetSoft.Faded(0.34)},
			core.GradientStop{Offset: 0.48, Color: pinkSoft.Faded(0.18)},
			core.GradientStop{Offset: 1, Color: white.Faded(0)})).
			FillRect(0, 0, 2*hr, 2*hr)
	})
	d.Restore()

	tile := f.Picture(size+2*m, size+2*m, func(d *core.Drawing) {
		d.SetShadow(core.RGBA(0x2a2350, 0.16), 0, size/9, size/3.6).
			SetFillGradient(core.CanvasLinear(m, m, m, m+size,
				core.GradientStop{Offset: 0, Color: white},
				core.GradientStop{Offset: 1, Color: core.RGB(0xf3f2fa)})).
			BeginPath().RoundRect(m, m, size, size, size*0.225).Fill().
			SetShadow(core.RGBA(0, 0), 0, 0, 0)
		for _, layer := range icon {
			d.DrawSVGIn(layer, m, m, size, size)
		}
	})
	d.Save().SetAlpha(a)
	f.Draw3D(d, tile, cx-size/2-m, cy-size/2-m, size+2*m, size+2*m, motion.Draw3DOptions{
		Transform: core.Transform{
			Perspective: 680,
			RotateX:     float32(7 * math.Cos(t*1.1)),
			RotateY:     float32(14 * math.Sin(t*1.35)),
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
		// Smooth C∞ width modulation (no sharp V-cusps from math.Abs).
		half := width / 2 * float32(taper*(0.52+0.48*(0.5+0.5*math.Cos(a+1.2))))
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

// ribbons draws the layered luminous ribbons gliding smoothly with time
// around y, gently breathing with pulse (0..1).
func ribbons(d *core.Drawing, f motion.Frame, y, a, pulse float32) {
	if a <= 0 {
		return
	}
	w := float32(f.Size.Width)
	t := float32(f.Seconds())
	swell := 1 + 0.05*pulse
	d.Save().SetAlpha(a)
	// Soft luminous veil behind the main ribbons.
	ribbon(d, -70, w+70, y+18, 20*swell, 290, 0.8+0.42*t, 24*swell, mintSoft.Faded(0.45), cyanSoft.Faded(0.55))
	ribbon(d, -60, w+60, y+8, 24*swell, 310, 1.9+0.58*t, 30*swell, cyanSoft, cyan)
	ribbon(d, -60, w+60, y, 28*swell, 350, 3.4+0.46*t, 36*swell, violetSoft, violet)
	ribbon(d, -60, w+60, y-6, 32*swell, 390, 0.2+0.52*t, 42*swell, pinkSoft, pink)
	d.Restore()
}
