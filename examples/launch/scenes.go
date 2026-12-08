package main

import (
	"fmt"
	"log"
	"math"
	"time"

	"github.com/makiuchi-d/gozxing/qrcode/decoder"
	"github.com/makiuchi-d/gozxing/qrcode/encoder"
	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/examples/launch/locales"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo-stage/stage3d"
	"github.com/nsgo-dev/nsgo/core"
)

// beat returns the soundtrack's beat at f of scene i.
func beat(i int, f motion.Frame) float64 {
	return (float64(starts[i])/fps + f.Seconds()) * tempo / 60
}

// cover is the first scene and the film's poster: every word of it shows
// from the first frame, and only the icon and the ribbons move.
func cover(d *core.Drawing, f motion.Frame, say locales.Messages) {
	w := float32(f.Size.Width)
	cx := w / 2
	t := f.Seconds()
	ribbons(d, f, 618, 1)

	pill(d, f, say.Release(), cx, 112, font(13, core.FontWeightSemibold), white.Faded(0.85), violet, 1)
	appIcon(d, f, cx, 218-4*float32(math.Sin(t*math.Pi/2)), 124, 1)
	text(d, f, "NSGo Stage", cx, 350, font(56, core.FontWeightBold), ink, core.TextAlignCenter, 1)

	// The tagline in two weights, centered as one line.
	lead, tail := say.TaglineLead(), say.TaglineTail()
	ft, bold := font(20, core.FontWeightNormal), font(20, core.FontWeightSemibold)
	x := cx - (d.MeasureText(lead, ft)+d.MeasureText(tail, bold))/2
	text(d, f, lead, x, 392, ft, sub, core.TextAlignLeft, 1)
	text(d, f, tail, x+d.MeasureText(lead, ft), 392, bold, ink, core.TextAlignLeft, 1)

	row(d, f, []string{say.TopicVideo(), say.TopicMusic(), say.TopicInstruments(), say.Topic3D(), say.TopicTransitions(), say.TopicCaptions()}, cx, 436,
		font(13, core.FontWeightMedium), white.Faded(0.8), sub, -100)
}

// token is a run of code in one color.
type token struct {
	s string
	c core.Color
}

var (
	keyword = core.RGB(0xd6407f)
	typ     = core.RGB(0x7b61ff)
	number  = core.RGB(0x1f8fe0)
	str     = core.RGB(0x18a37a)
)

// draw is the code the second scene types: what a composition's Draw
// writes, as the preview under it plays.
var draw = [][]token{
	{{"Draw", ink}, {": ", ink}, {"func", keyword}, {"(d *", ink}, {"core.Drawing", typ}, {", f ", ink}, {"motion.Frame", typ}, {") {", ink}},
	{{"    y := ", ink}, {"80", number}, {" * (", ink}, {"1", number}, {" - f.", ink}, {"Spring", typ}, {"(spring))", ink}},
	{{"    d.", ink}, {"FillText", typ}, {"(", ink}, {`"Stage"`, str}, {", ", ink}, {"230", number}, {", ", ink}, {"120", number}, {"+y, title)", ink}},
	{{"}", ink}},
}

// frames shows a composition's Draw being typed, and the frame it draws
// playing under it.
func frames(d *core.Drawing, f motion.Frame, say locales.Messages) {
	w := float32(f.Size.Width)
	title(d, f, violet, say.VideoEyebrow(), say.VideoTitle1(), say.VideoTitle2())

	// The code, typed a few characters a frame.
	a := appear(f, 18)
	card(d, f, 40, 232, w-80, 150, 22, a)
	d.SetAlpha(a)
	for i, c := range []core.Color{core.RGB(0xff8a80), core.RGB(0xffd166), core.RGB(0x7bd88f)} {
		d.SetFillColor(c.Faded(0.9)).BeginPath().Ellipse(64+16*float32(i), 258+14*(1-a), 4.5, 4.5).Fill()
	}
	text(d, f, "main.go", 120, 262, mono(12), faint, core.TextAlignLeft, a)
	typed := int(max(f.Exact-28, 0) * 2.4)
	ft := mono(12.5)
	for i, line := range draw {
		x, y := float32(64), 298+22*float32(i)
		for _, tk := range line {
			s := tk.s
			if typed < len(s) {
				s = s[:typed]
			}
			typed -= len(s)
			text(d, f, s, x, y, ft, tk.c, core.TextAlignLeft, a)
			x += d.MeasureText(s, ft)
		}
	}

	// The preview: the title springing up every bar, tilted in 3D perspective.
	a = appear(f, 24)
	x, y, pw, ph := float32(40), float32(404), w-80, float32(224)
	loop := f.Loop(bar / 2)
	s := float32(loop.Spring(core.SpringConfig{Damping: 11, Stiffness: 140}))
	const m = 64 // how far the shadow reaches
	preview := f.Picture(pw+2*m, ph+2*m+16, func(d *core.Drawing) {
		d.SetShadow(core.RGBA(0x7b61ff, 0.24), 0, 16, 36).
			SetFillGradient(core.CanvasLinear(m, m, m+pw, m+ph,
				core.GradientStop{Offset: 0, Color: core.RGB(0x9d8cff)},
				core.GradientStop{Offset: 1, Color: core.RGB(0xff8fbf)})).
			BeginPath().RoundRect(m, m, pw, ph, 24).Fill().
			SetShadow(core.RGBA(0, 0), 0, 0, 0)
		d.Save().BeginPath().RoundRect(m, m, pw, ph, 24).Clip().
			SetAlpha(min(s*1.4, 1)).SetTextAlign(core.TextAlignCenter).SetFillColor(white).
			FillText("Stage", m+pw/2, m+ph/2+20+60*(1-s), font(58, core.FontWeightBold)).
			Restore()
	})
	t := f.Seconds()
	d.Save().SetAlpha(a).Translate(0, 14*(1-a))
	f.Draw3D(d, preview, x-m, y-m, pw+2*m, ph+2*m+16, motion.Draw3DOptions{
		Transform: core.Transform{
			Perspective: 900,
			RotateX:     float32(18*(1-float64(a)) + 5*math.Cos(t*1.3)),
			RotateY:     float32(-16*(1-float64(a)) + 11*math.Sin(t*1.1)),
		},
	})
	d.Restore()

	// Its timeline: a play button, the time played and the frame drawn.
	ty := float32(662) + 14*(1-a)
	d.SetAlpha(a).SetFillColor(ink).BeginPath().
		MoveTo(42, ty-7).LineTo(54, ty).LineTo(42, ty+7).ClosePath().Fill()
	d.SetFillColor(ink.Faded(0.1)).BeginPath().RoundRect(70, ty-2.5, 330, 5, 2.5).Fill()
	p := float32(loop.Progress())
	d.SetFillGradient(core.CanvasLinear(70, 0, 400, 0,
		core.GradientStop{Offset: 0, Color: violet}, core.GradientStop{Offset: 1, Color: pink})).
		BeginPath().RoundRect(70, ty-2.5, 330*p, 5, 2.5).Fill()
	picture(d, f, 70+330*p-16, ty-16, 32, 34, func(d *core.Drawing) {
		d.SetFillColor(white).SetShadow(core.RGBA(0x2a2350, 0.2), 0, 2, 6).
			BeginPath().Ellipse(16, 16, 7, 7).Fill()
	})
	text(d, f, fmt.Sprintf("frame %02d", loop.Index), w-40, ty+4.5, mono(13), sub, core.TextAlignRight, a)
}

// rolled is a note of the tune as the piano roll draws it.
type rolled struct {
	at, beats float64
	pitch     int
	color     core.Color
}

// roll is the whole tune in beats from the start, colored by who plays it.
var roll = func() []rolled {
	var out []rolled
	for b := range bars {
		c := pink
		switch {
		case intro(b):
			c = cyan
		case build(b):
			c = mint
		case b%2 == 1:
			c = violet
		}
		for _, t := range melody(b) {
			out = append(out, rolled{float64(4*b) + t.beat, t.beats, t.pitch, c})
		}
	}
	return out
}()

// music shows the soundtrack's tune scrolling past a playhead, and the
// sound's waveform under it.
func music(d *core.Drawing, f motion.Frame, say locales.Messages, sound *audio.Sound) {
	w := float32(f.Size.Width)
	cx := w / 2
	title(d, f, pink, say.AudioEyebrow(), say.AudioTitle1(), say.AudioTitle2())

	a := appear(f, 18)
	card(d, f, 40, 232, w-80, 256, 22, a)
	text(d, f, "Compose(s *audio.Sheet, b audio.Bar)", 64, 262, mono(12), faint, core.TextAlignLeft, a)

	// The roll: pitches from A#4 to C7, a beat 34 points wide.
	const lo, hi, step = 70, 96, float32(34)
	left, right, top, bottom := float32(60), w-60, float32(282), float32(466)
	lane := (bottom - top) / (hi - lo + 1)
	now := beat(2, f)
	head := left + 130
	dy := 14 * (1 - a)
	d.Save().SetAlpha(a).Translate(0, dy).
		BeginPath().Rect(left, top-14, right-left, bottom-top+18).Clip()
	for b := int(now/4) - 2; b <= int(now/4)+4; b++ {
		x := head + float32(float64(4*b)-now)*step
		d.SetFillColor(ink.Faded(0.07)).FillRect(x, top, 1, bottom-top)
		d.SetTextAlign(core.TextAlignLeft).SetFillColor(faint).
			FillText(fmt.Sprint(b+1), x+5, top+2, font(10, core.FontWeightSemibold))
	}
	for _, n := range roll {
		x := head + float32(n.at-now)*step
		nw := float32(n.beats)*step - 3
		if x > right || x+nw < left {
			continue
		}
		y := bottom - float32(n.pitch-lo+1)*lane
		on := now >= n.at && now < n.at+n.beats
		switch {
		case on:
			d.SetShadow(n.color.Faded(0.5), 0, 0, 12).SetFillColor(n.color)
		case n.at < now:
			d.SetFillColor(n.color.Faded(0.75))
		default:
			d.SetFillColor(n.color.Faded(0.32))
		}
		d.BeginPath().RoundRect(x, y-1.5, nw, lane+3, (lane+3)/2).Fill().SetShadow(core.RGBA(0, 0), 0, 0, 0)
	}
	d.Restore()
	d.SetAlpha(a).SetFillColor(ink.Faded(0.85)).FillRect(head-1, top-6+dy, 2, bottom-top+8).
		BeginPath().Ellipse(head, top-8+dy, 4, 4).Fill()

	// The waveform of the sound being heard, a second and a half wide.
	a = appear(f, 24)
	card(d, f, 40, 506, w-80, 112, 22, a)
	const n = 56
	amps := sound.Waveform(time.Duration(now*float64(time.Minute)/tempo), 1500*time.Millisecond, n)
	gap := (w - 128) / n
	mid := 562 + 14*(1-a)
	d.SetAlpha(a).SetFillGradient(core.CanvasLinear(64, 0, w-64, 0,
		core.GradientStop{Offset: 0, Color: pink}, core.GradientStop{Offset: 1, Color: violet}))
	for i, v := range amps {
		h := max(float32(min(v*1.8, 1))*40, 2)
		d.BeginPath().RoundRect(64+float32(i)*gap+gap/2-2, mid-h, 4, 2*h, 2).Fill()
	}
	text(d, f, say.AudioHeard(), cx, 664, font(15, core.FontWeightMedium), sub, core.TextAlignCenter, appear(f, 30))
}

// instrument is a sound named in the instruments scene, with the bars of
// the soundtrack it plays in.
type instrument struct {
	name  func(locales.Messages) string
	color core.Color
	plays func(bar int, beat float64) bool
}

var band = []instrument{
	{locales.Messages.Piano, pink, func(b int, k float64) bool { return b >= 2 }},
	{locales.Messages.MusicBox, cyan, func(b int, k float64) bool { return intro(b) || b == bars-1 && k >= 0.5 }},
	{locales.Messages.Flute, mint, func(b int, k float64) bool { return build(b) }},
	{locales.Messages.Strings, violet, func(b int, k float64) bool { return b >= 4 }},
	{locales.Messages.Harp, violet, func(b int, k float64) bool { return intro(b) || chorus(b) || b == bars-1 }},
	{locales.Messages.Glockenspiel, core.RGB(0xff9f43), func(b int, k float64) bool {
		return chorus(b) || b%2 == 1 && b < bars-2 && k >= 3.25
	}},
	{locales.Messages.Bass, cyan, func(b int, k float64) bool { return b >= 2 }},
	{locales.Messages.Drums, pink, func(b int, k float64) bool { return b >= 2 || b == 0 && k < 2 }},
}

// level is how much an instrument sounds at beat, eased over a beat.
func (in instrument) level(beat float64) float32 {
	var on float32
	for i := range 4 {
		at := beat - 0.25*float64(i)
		if at >= 0 && in.plays(int(at/4), math.Mod(at, 4)) {
			on += 0.25
		}
	}
	return on
}

// instruments names the soundtrack's instruments, each meter moving while
// it plays.
func instruments(d *core.Drawing, f motion.Frame, say locales.Messages) {
	w := float32(f.Size.Width)
	cx := w / 2
	title(d, f, cyan, say.InstrumentsEyebrow(), say.InstrumentsTitle1(), say.InstrumentsTitle2())
	text(d, f, say.InstrumentsSamples1(), cx, 238, font(15, core.FontWeightNormal), sub, core.TextAlignCenter, appear(f, 16))
	text(d, f, say.InstrumentsSamples2(), cx, 258, font(15, core.FontWeightNormal), sub, core.TextAlignCenter, appear(f, 16))

	now := beat(3, f)
	t := f.Seconds()
	cw, ch := (w-80-14)/2, float32(78)
	for i, in := range band {
		x := 40 + float32(i%2)*(cw+14)
		y := 290 + float32(i/2)*(ch+14)
		a := appear(f, 20+2*float64(i))
		card(d, f, x, y, cw, ch, 20, a)
		y += 14 * (1 - a)
		lv := in.level(now)
		d.SetAlpha(a).SetFillColor(in.color.Faded(0.14+0.12*lv)).BeginPath().Ellipse(x+39, y+ch/2, 21, 21).Fill()
		// A meter of four bars, still while the instrument rests.
		for k := range 4 {
			v := 0.18 + lv*0.82*float32(0.35+0.65*math.Abs(noise.At2(t*3.2, float64(4*i+k))))
			bh := 22 * v
			d.SetFillColor(in.color).BeginPath().RoundRect(x+28+float32(k)*6.5, y+ch/2-bh/2, 3.5, bh, 1.75).Fill()
		}
		text(d, f, in.name(say), x+72, y+ch/2-2, font(17, core.FontWeightSemibold), ink, core.TextAlignLeft, a)
		state := say.Resting()
		if lv > 0.5 {
			state = say.Playing()
		}
		text(d, f, state, x+72, y+ch/2+16, font(12.5, core.FontWeightNormal), faint, core.TextAlignLeft, a)
	}
	text(d, f, say.SoundFont(), cx, 680, font(12, core.FontWeightNormal), faint, core.TextAlignCenter, appear(f, 36))
}

// stage3DCode is the Go snippet shown under the live 3D sculpture.
var stage3DCode = [][]token{
	{{"sc.", ink}, {"Draw", typ}, {"(d, f, x, y, w, h, ", ink}, {"stage3d.DrawOptions", typ}, {"{", ink}},
	{{"    Orbit: &", ink}, {"stage3d.Orbit", typ}, {"{AzimuthDeg: az, ElevationDeg: el},", ink}},
	{{"})", ink}},
}

// stage3dShowcase displays a live headless 3D sculpture rendered by stage3d
// and Kiln with a transparent background over the backdrop and Liquid Glass.
func stage3dShowcase(d *core.Drawing, f motion.Frame, say locales.Messages, sc *stage3d.Scene) {
	w := float32(f.Size.Width)
	cx := w / 2
	t := f.Seconds()
	title(d, f, violet, say.Stage3DEyebrow(), say.Stage3DTitle1(), say.Stage3DTitle2())

	// Soft stage halo and floating ground shadow beneath the 3D sculpture.
	a := appear(f, 8)
	cy := float32(374) + 18*(1-a)
	bob := float32(4 * math.Sin(t*math.Pi))
	d.Save().SetAlpha(a)
	picture(d, f, cx-180, cy-180, 360, 360, func(d *core.Drawing) {
		d.SetFillGradient(core.CanvasRadial(180, 180, 0, 180, 180, 180,
			core.GradientStop{Offset: 0, Color: white.Faded(0.72)},
			core.GradientStop{Offset: 0.55, Color: violetSoft.Faded(0.16)},
			core.GradientStop{Offset: 1, Color: white.Faded(0)})).
			FillRect(0, 0, 360, 360)
	})
	// Soft elliptical contact shadow that narrows slightly as the sculpture rises.
	sw := float32(124) - 4*bob
	sh := float32(20) - 0.8*bob
	picture(d, f, cx-sw, cy+134-sh, 2*sw, 2*sh, func(d *core.Drawing) {
		d.SetFillGradient(core.CanvasRadial(sw, sh, 0, sw, sh, sw,
			core.GradientStop{Offset: 0, Color: core.RGBA(0x2a2350, 0.16)},
			core.GradientStop{Offset: 0.65, Color: core.RGBA(0x2a2350, 0.05)},
			core.GradientStop{Offset: 1, Color: core.RGBA(0x2a2350, 0)})).
			BeginPath().Ellipse(sw, sh, sw, sh).Fill()
	})
	d.Restore()

	// The live 3D orbital ribbons sculpture, orbiting smoothly with transparent RGBA.
	if sc != nil {
		size := float32(368) * (0.90 + 0.10*a)
		az := float32(-28 + 135*f.Progress())
		el := float32(22 + 6*math.Sin(t*1.4) + 10*(1-float64(a)))
		dist := float32(5.25 + 0.55*(1-float64(a)))
		d.Save().SetAlpha(a)
		sc.Draw(d, f, cx-size/2, cy-size/2+bob, size, size, stage3d.DrawOptions{
			Orbit: &stage3d.Orbit{
				AzimuthDeg:   az,
				ElevationDeg: el,
				Distance:     dist,
				FOVDeg:       36,
			},
		})
		d.Restore()
	}

	// Liquid Glass code card showing the stage3d API.
	ca := appear(f, 20)
	glassCard(d, f, 40, 548, w-80, 96, 22, ca, white.Faded(0.42))
	ft := mono(11.5)
	for i, line := range stage3DCode {
		x, y := float32(60), 579+21*float32(i)
		for _, tk := range line {
			text(d, f, tk.s, x, y, ft, tk.c, core.TextAlignLeft, ca)
			x += d.MeasureText(tk.s, ft)
		}
	}

	// Highlight pills along the bottom.
	row(d, f, []string{say.Stage3DPillPBR(), say.Stage3DPillAlpha(), say.Stage3DPillOrbit()}, cx, 676,
		font(12.5, core.FontWeightSemibold), white.Faded(0.86), ink, 26)
}

// feature is a tile of the features scene: its name, a line about it and
// its animated icon in a 44-point square.
type feature struct {
	name, about func(locales.Messages) string
	icon        func(d *core.Drawing, x, y float32, t float64)
}

var featureList = []feature{
	{locales.Messages.Transitions, locales.Messages.TransitionsAbout, func(d *core.Drawing, x, y float32, t float64) {
		s := float32(math.Sin(t * math.Pi))
		d.SetFillColor(violetSoft).BeginPath().RoundRect(x+2, y+8, 26, 26, 7).Fill()
		d.SetFillColor(pink).BeginPath().RoundRect(x+16+5*s, y+12, 26, 26, 7).Fill()
	}},
	{locales.Messages.Captions, locales.Messages.CaptionsAbout, func(d *core.Drawing, x, y float32, t float64) {
		lit := int(t*2) % 3
		for i, ww := range []float32{12, 16, 10} {
			c := ink.Faded(0.14)
			if i == lit {
				c = core.RGB(0xffb020)
			}
			off := []float32{0, 15, 34}[i]
			d.SetFillColor(c).BeginPath().RoundRect(x+off, y+17, ww, 10, 5).Fill()
		}
	}},
	{locales.Messages.Shapes, locales.Messages.ShapesAbout, func(d *core.Drawing, x, y float32, t float64) {
		k := 0.5 - 0.5*math.Cos(t*math.Pi)
		p := motion.InterpolatePath(k, motion.StarPath(x+22, y+22, 5, 21, 9, 2), motion.CirclePath(x+22, y+22, 17))
		d.SetFillColor(cyan).FillPath(p, core.NonZero)
	}},
	{locales.Messages.Noise, locales.Messages.NoiseAbout, func(d *core.Drawing, x, y float32, t float64) {
		d.SetStrokeColor(mint).SetLineWidth(3).SetLineCap(core.CapRound).BeginPath()
		for i := range 23 {
			px := x + 2*float32(i)
			py := y + 22 + 16*float32(noise.At2(float64(i)*0.09+t*0.8, 3))
			if i == 0 {
				d.MoveTo(px, py)
			} else {
				d.LineTo(px, py)
			}
		}
		d.Stroke()
	}},
	{locales.Messages.MotionBlur, locales.Messages.MotionBlurAbout, func(d *core.Drawing, x, y float32, t float64) {
		for i := 5; i >= 0; i-- {
			at := 12 * float32(math.Sin((t-0.05*float64(i))*math.Pi))
			d.SetFillColor(violet.Faded(1-0.16*float32(i))).BeginPath().Ellipse(x+22+at, y+22, 11, 11).Fill()
		}
	}},
	{locales.Messages.LivePreview, locales.Messages.LivePreviewAbout, func(d *core.Drawing, x, y float32, t float64) {
		d.SetStrokeColor(pink).SetLineWidth(2.5).BeginPath().RoundRect(x+2, y+6, 40, 32, 8).Stroke()
		s := 1 + 0.12*float32(math.Sin(t*2*math.Pi))
		d.SetFillColor(pink).BeginPath().
			MoveTo(x+18, y+22-7*s).LineTo(x+18+12*s, y+22).LineTo(x+18, y+22+7*s).ClosePath().Fill()
	}},
}

// features shows the rest of the toolkit and the files it writes.
func features(d *core.Drawing, f motion.Frame, say locales.Messages) {
	w := float32(f.Size.Width)
	cx := w / 2
	title(d, f, mint, say.MoreEyebrow(), say.MoreTitle1(), say.MoreTitle2())
	t := f.Seconds()
	cw, ch := (w-80-14)/2, float32(118)
	for i, ft := range featureList {
		x := 40 + float32(i%2)*(cw+14)
		y := 232 + float32(i/2)*(ch+14)
		a := appear(f, 16+2*float64(i))
		card(d, f, x, y, cw, ch, 22, a)
		y += 14 * (1 - a)
		d.Save().SetAlpha(a)
		ft.icon(d, x+20, y+16, t)
		d.Restore()
		text(d, f, ft.name(say), x+20, y+86, font(17, core.FontWeightSemibold), ink, core.TextAlignLeft, a)
		text(d, f, ft.about(say), x+20, y+104, font(12.5, core.FontWeightNormal), sub, core.TextAlignLeft, a)
	}
	text(d, f, say.RendersTo(), cx, 652, font(11, core.FontWeightBold), faint, core.TextAlignCenter, appear(f, 30))
	row(d, f, []string{"MP4", "MOV", "WebM", "GIF", "PNG", "WAV", "AAC", "MP3"}, cx, 680,
		font(12, core.FontWeightSemibold), white.Faded(0.9), ink, 32)
}

// telegram is the QR code of the NSGo community's Telegram group, made
// before rendering.
var telegram = func() [][]bool {
	code, err := encoder.Encoder_encodeWithoutHint("https://t.me/nsgo_dev", decoder.ErrorCorrectionLevel_M)
	if err != nil {
		log.Fatal(err)
	}
	m := code.GetMatrix()
	out := make([][]bool, m.GetHeight())
	for y := range out {
		out[y] = make([]bool, m.GetWidth())
		for x := range out[y] {
			out[y][x] = m.Get(x, y) == 1
		}
	}
	return out
}()

// ending is the last scene: the name, how to install it, and where the
// community talks.
func ending(d *core.Drawing, f motion.Frame, say locales.Messages) {
	w := float32(f.Size.Width)
	cx := w / 2
	ribbons(d, f, 712, 0.9*appear(f, 30))

	a := appear(f, 0)
	appIcon(d, f, cx, 150+14*(1-a), 96, a)
	text(d, f, "NSGo Stage", cx, 256, font(44, core.FontWeightBold), ink, core.TextAlignCenter, appear(f, 4))
	text(d, f, say.TaglineLead()+say.TaglineTail(), cx, 288, font(17, core.FontWeightNormal), sub, core.TextAlignCenter, appear(f, 8))

	a = appear(f, 14)
	glassCard(d, f, 40, 318, w-80, 54, 18, a, white.Faded(0.35))
	ft := mono(13)
	cmd := "go get github.com/nsgo-dev/nsgo-stage/motion"
	x := cx - (d.MeasureText("$ ", ft)+d.MeasureText(cmd, ft))/2
	text(d, f, "$ ", x, 350, ft, faint, core.TextAlignLeft, a)
	text(d, f, cmd, x+d.MeasureText("$ ", ft), 350, ft, ink, core.TextAlignLeft, a)
	text(d, f, "github.com/nsgo-dev/nsgo-stage", cx, 398, font(14, core.FontWeightMedium), sub, core.TextAlignCenter, appear(f, 22))

	// The Telegram card: the code to scan beside the group's name.
	a = appear(f, 28)
	card(d, f, 40, 424, w-80, 180, 24, a)
	y := 424 + 14*(1-a)
	size := float32(148)
	cell := size / float32(len(telegram))
	d.SetAlpha(a)
	picture(d, f, 56, y+16, size, size, func(d *core.Drawing) {
		d.SetFillColor(ink)
		for r, line := range telegram {
			for c, on := range line {
				if on {
					d.FillRect(float32(c)*cell, float32(r)*cell, cell+0.02, cell+0.02)
				}
			}
		}
	})
	tx := float32(56) + size + 26
	text(d, f, say.Join(), tx, y+62, font(15, core.FontWeightMedium), sub, core.TextAlignLeft, a)
	text(d, f, "@nsgo_dev", tx, y+100, font(30, core.FontWeightBold), violet, core.TextAlignLeft, a)
	text(d, f, "t.me/nsgo_dev", tx, y+128, font(14, core.FontWeightNormal), faint, core.TextAlignLeft, a)
}
