package main

import (
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/makiuchi-d/gozxing/qrcode/decoder"
	"github.com/makiuchi-d/gozxing/qrcode/encoder"
	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/examples/launch/locales"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo-stage/stage3d"
	"github.com/nsgo-dev/nsgo/core"
)

// beat returns the soundtrack's beat at f of scene i, which is lead in on its
// cut.
func beat(i int, f motion.Frame) float64 {
	return float64(i*sceneBars*4) + (f.Seconds()-lead.Seconds())*tempo/60
}

// smoothstep returns a smooth 0..1 S-curve for x clamped to [0, 1].
func smoothstep(x float64) float64 {
	x = min(max(x, 0), 1)
	return x * x * (3 - 2*x)
}

// cover is the first scene and the film's poster: every word of it shows
// from the first frame, and only the icon and the ribbons move.
func cover(d *core.Drawing, f motion.Frame, say locales.Messages) {
	w := float32(f.Size.Width)
	cx := w / 2
	t := f.Seconds()
	pulse := float32(0.5 + 0.5*math.Sin(t*math.Pi*0.75))
	ribbons(d, f, 622, 1, pulse)

	pill(d, f, say.Release(), cx, 108, font(13, core.FontWeightSemibold), white.Faded(0.88), violet, 1)
	appIcon(d, f, cx, 214-4*float32(math.Sin(t*math.Pi/2)), 126, 1)
	text(d, f, "NSGo Stage", cx, 350, font(56, core.FontWeightBold), ink, core.TextAlignCenter, 1)

	// The tagline in two weights, centered as one line and auto-fitted so
	// every language fits cleanly inside the poster band (y=370..400).
	lead, tail := say.TaglineLead(), say.TaglineTail()
	size := float32(20)
	ft, bold := font(size, core.FontWeightNormal), font(size, core.FontWeightSemibold)
	total := d.MeasureText(lead, ft) + d.MeasureText(tail, bold)
	if maxW := w - 64; total > maxW {
		size *= maxW / total
		ft, bold = font(size, core.FontWeightNormal), font(size, core.FontWeightSemibold)
		total = d.MeasureText(lead, ft) + d.MeasureText(tail, bold)
	}
	x := cx - total/2
	text(d, f, lead, x, 392, ft, sub, core.TextAlignLeft, 1)
	text(d, f, tail, x+d.MeasureText(lead, ft), 392, bold, ink, core.TextAlignLeft, 1)

	softRow(d, f,
		[]string{say.TopicVideo(), say.TopicMusic(), say.TopicInstruments(), say.Topic3D(), say.TopicTransitions(), say.TopicCaptions()},
		cx, 456, font(13, core.FontWeightMedium), white, sub, -100)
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

// draw is the code the second scene types: what a Draw writes, as the preview under it plays.
var draw = [][]token{
	{{"motion.Draw", typ}, {"(", ink}, {"func", keyword}, {"(d *", ink}, {"core.Drawing", typ}, {", f ", ink}, {"motion.Frame", typ}, {") {", ink}},
	{{"    y := ", ink}, {"80", number}, {" * (", ink}, {"1", number}, {" - f.", ink}, {"Spring", typ}, {"(spring))", ink}},
	{{"    d.", ink}, {"FillText", typ}, {"(", ink}, {`"Stage"`, str}, {", ", ink}, {"230", number}, {", ", ink}, {"120", number}, {"+y, title)", ink}},
	{{"})", ink}},
}

// frames shows a Motion Studio: syntax-highlighted main.go with active-line
// highlight & typing caret, a 3D-tilted live preview stage with spring curve,
// and an interactive timeline scrubber with keyframes and pointer cursor.
func frames(d *core.Drawing, f motion.Frame, say locales.Messages) {
	w := float32(f.Size.Width)
	title(d, f, violet, say.VideoEyebrow(), say.VideoTitle1(), say.VideoTitle2())

	// 1. Code editor card: pure white with soft shadow, active line & caret.
	a := appear(f, 16)
	dy := 14 * (1 - a)
	card(d, f, 36, 224, w-72, 148, 22, a)
	d.Save().SetAlpha(a)
	for i, c := range []core.Color{core.RGB(0xff7b73), core.RGB(0xffca57), core.RGB(0x6bd484)} {
		d.SetFillColor(c).BeginPath().Ellipse(60+16*float32(i), 248+dy, 4.5, 4.5).Fill()
	}
	d.Restore()
	text(d, f, "main.go", 116, 252, mono(12), sub, core.TextAlignLeft, a)
	text(d, f, "Go", w-58, 252, font(11, core.FontWeightBold), violet, core.TextAlignRight, a)

	typed := int(max(f.Exact-24, 0) * 2.5)
	ft := mono(12.2)

	// Locate active line and caret position before drawing lines.
	rem := typed
	activeLine := len(draw) - 1
	caretX := float32(60)
	caretY := float32(288)
	doneTyping := true
	for i, line := range draw {
		lineLen := 0
		for _, tk := range line {
			lineLen += len(tk.s)
		}
		if rem <= lineLen {
			activeLine = i
			caretY = 288 + 21*float32(i)
			x := float32(60)
			r := rem
			for _, tk := range line {
				s := tk.s
				if r < len(s) {
					s = s[:r]
				}
				r -= len(s)
				x += d.MeasureText(s, ft)
				if r <= 0 {
					break
				}
			}
			caretX = x
			doneTyping = false
			break
		}
		rem -= lineLen
	}

	// Soft active-line highlight band.
	if a > 0 {
		hlY := 288 + 21*float32(activeLine) - 13 + dy
		d.Save().SetAlpha(a).
			SetFillColor(violet.Faded(0.065)).
			BeginPath().RoundRect(48, hlY, w-96, 19, 6).Fill().
			Restore()
	}

	rem = typed
	for i, line := range draw {
		x, y := float32(60), 288+21*float32(i)
		for _, tk := range line {
			s := tk.s
			if rem < len(s) {
				s = s[:rem]
			}
			rem -= len(s)
			text(d, f, s, x, y, ft, tk.c, core.TextAlignLeft, a)
			x += d.MeasureText(s, ft)
		}
	}

	// Blinking/glowing typing caret.
	if a > 0 && !doneTyping {
		blink := float32(0.55 + 0.45*math.Sin(f.Seconds()*10))
		d.Save().SetAlpha(a*blink).
			SetFillColor(violet).
			BeginPath().RoundRect(caretX+1.5, caretY-11+dy, 2, 14, 1).Fill().
			Restore()
	}

	// 2. 3D-tilted live preview stage with orbiting ring, springing icon+title,
	// and live mini spring-curve visualizer (one full bar = 2s loop).
	a = appear(f, 22)
	x, y, pw, ph := float32(36), float32(392), w-72, float32(220)
	loop := f.Loop(barFrames)
	sp := float32(loop.Spring(core.SpringConfig{Damping: 12, Stiffness: 130}))
	lp := float32(loop.Progress())
	loopOut := float32(loop.Interpolate([]float64{barFrames - 6, barFrames - 1}, []float64{1, 0}, easeInOut))
	t := f.Seconds()
	const m = 64
	preview := f.Picture(pw+2*m, ph+2*m+16, func(d *core.Drawing) {
		d.SetShadow(core.RGBA(0x6d56f2, 0.24), 0, 18, 38).
			SetFillGradient(core.CanvasLinear(m, m, m+pw, m+ph,
				core.GradientStop{Offset: 0, Color: core.RGB(0x7c64ff)},
				core.GradientStop{Offset: 0.52, Color: core.RGB(0xa674ff)},
				core.GradientStop{Offset: 1, Color: core.RGB(0xff72ae)})).
			BeginPath().RoundRect(m, m, pw, ph, 24).Fill().
			SetShadow(core.RGBA(0, 0), 0, 0, 0)

		d.Save().BeginPath().RoundRect(m, m, pw, ph, 24).Clip()
		// Soft luminous highlight inside stage.
		d.SetFillGradient(core.CanvasRadial(m+pw*0.25, m+ph*0.22, 0, m+pw*0.25, m+ph*0.22, 220,
			core.GradientStop{Offset: 0, Color: white.Faded(0.24)},
			core.GradientStop{Offset: 1, Color: white.Faded(0)})).
			FillRect(m, m, pw, ph)

		// Subtle orbiting ring / motion trail arc.
		ocx, ocy := m+pw/2, m+ph/2-6
		d.SetStrokeColor(white.Faded(0.18)).SetLineWidth(1.5).
			BeginPath().Ellipse(ocx, ocy, 128, 46).Stroke()
		orbAng := t * 1.6
		ox := ocx + 128*float32(math.Cos(orbAng))
		oy := ocy + 46*float32(math.Sin(orbAng))
		d.SetFillColor(white.Faded(0.85)).BeginPath().Ellipse(ox, oy, 4, 4).Fill()

		// Springing Stage icon badge + headline, fading gently before loop reset.
		slideY := 48 * (1 - sp)
		alpha := min(sp*1.45, 1) * loopOut
		d.Save().SetAlpha(alpha)
		// Mini Stage icon tile on the left of "Stage".
		ix, iy, isize := m+pw/2-116, m+ph/2-28+slideY, float32(46)
		d.SetFillColor(white.Faded(0.96)).BeginPath().RoundRect(ix, iy, isize, isize, isize*0.24).Fill()
		for _, layer := range icon {
			d.DrawSVGIn(layer, ix+3, iy+3, isize-6, isize-6)
		}
		d.SetTextAlign(core.TextAlignLeft).SetFillColor(white).
			FillText("Stage", ix+isize+14, m+ph/2+12+slideY, font(54, core.FontWeightBold))
		d.Restore()

		// Mini spring-curve graph in the bottom-right corner.
		gx, gy, gw, gh := m+pw-118, m+ph-50, float32(98), float32(34)
		d.SetFillColor(core.RGBA(0x1d1d2c, 0.16)).BeginPath().RoundRect(gx-8, gy-6, gw+16, gh+12, 10).Fill()
		d.SetStrokeColor(white.Faded(0.45)).SetLineWidth(1).
			BeginPath().MoveTo(gx, gy+gh*0.35).LineTo(gx+gw, gy+gh*0.35).Stroke()
		d.SetStrokeColor(white.Faded(0.9)).SetLineWidth(2).SetLineCap(core.CapRound).BeginPath()
		cfg := core.SpringConfig{Damping: 12, Stiffness: 130}
		const steps = 28
		for i := range steps + 1 {
			u := float64(i) / steps
			sv := motion.Spring(u*2.0, cfg)
			px := gx + gw*float32(u)
			py := gy + gh - float32(sv)*gh*0.65
			if i == 0 {
				d.MoveTo(px, py)
			} else {
				d.LineTo(px, py)
			}
		}
		d.Stroke()
		dotX := gx + gw*lp
		dotY := gy + gh - sp*gh*0.65
		d.SetFillColor(white).BeginPath().Ellipse(dotX, dotY, 3.5, 3.5).Fill()

		d.Restore()
	})
	d.Save().SetAlpha(a).Translate(0, 14*(1-a))
	f.Draw3D(d, preview, x-m, y-m, pw+2*m, ph+2*m+16, motion.Draw3DOptions{
		Transform: core.Transform{
			Perspective: 900,
			RotateX:     float32(16*(1-float64(a)) + 4.5*math.Cos(t*1.1)),
			RotateY:     float32(-14*(1-float64(a)) + 9*math.Sin(t*0.9)),
		},
	})
	d.Restore()

	// 3. Interactive timeline scrubber card with keyframe diamonds & steady cursor.
	ta := appear(f, 26)
	tdy := 14 * (1 - ta)
	card(d, f, 36, 634, w-72, 54, 18, ta)
	ty := float32(661) + tdy
	d.Save().SetAlpha(ta)
	// Play button badge.
	d.SetFillColor(violet.Faded(0.12)).BeginPath().Ellipse(62, ty, 13, 13).Fill()
	d.SetFillColor(violet).BeginPath().
		MoveTo(58.5, ty-5.5).LineTo(68, ty).LineTo(58.5, ty+5.5).ClosePath().Fill()

	// Track with keyframe diamonds.
	trackX, trackW := float32(88), float32(280)
	d.SetFillColor(ink.Faded(0.08)).BeginPath().RoundRect(trackX, ty-2.5, trackW, 5, 2.5).Fill()
	d.SetFillGradient(core.CanvasLinear(trackX, 0, trackX+trackW, 0,
		core.GradientStop{Offset: 0, Color: violet}, core.GradientStop{Offset: 1, Color: pink})).
		BeginPath().RoundRect(trackX, ty-2.5, trackW*lp, 5, 2.5).Fill()
	for _, kf := range []float32{0.0, 0.35, 0.70, 1.0} {
		kx := trackX + trackW*kf
		kc := ink.Faded(0.22)
		if lp >= kf {
			kc = pink
		}
		d.SetFillColor(kc).BeginPath().
			MoveTo(kx, ty-5).LineTo(kx+4, ty).LineTo(kx, ty+5).LineTo(kx-4, ty).ClosePath().Fill()
	}

	// Scrub thumb.
	thumbX := trackX + trackW*lp
	picture(d, f, thumbX-16, ty-16, 32, 34, func(d *core.Drawing) {
		d.SetFillColor(white).SetShadow(core.RGBA(0x2a2350, 0.22), 0, 2, 6).
			BeginPath().Ellipse(16, 16, 7.5, 7.5).Fill().
			SetShadow(core.RGBA(0, 0), 0, 0, 0).
			SetFillColor(violet).BeginPath().Ellipse(16, 16, 3, 3).Fill()
	})

	// Pointer cursor smoothly attached to the scrub thumb (no wobble).
	cxPos := thumbX + 2
	cyPos := ty + 7
	d.SetFillColor(ink).BeginPath().
		MoveTo(cxPos, cyPos).
		LineTo(cxPos, cyPos+13).
		LineTo(cxPos+3.6, cyPos+9.8).
		LineTo(cxPos+8.8, cyPos+9.5).
		ClosePath().Fill()
	d.Restore()

	// Live frame & timecode readout using rounded frame index so motion blur
	// sub-samples in [N-0.25, N] both format as N with zero ghosted digits.
	frameNum := int(math.Round(f.Exact))
	text(d, f, fmt.Sprintf("f%02d · 00:%02d", frameNum%barFrames, frameNum/fps), w-54, 665, mono(11.5), sub, core.TextAlignRight, ta)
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

// chordAt returns the chord symbol sounding at beat b from harmony.
func chordAt(b float64) string {
	barIdx := int(b / 4)
	if barIdx < 0 {
		barIdx = 0
	}
	if barIdx >= len(harmony) {
		barIdx = len(harmony) - 1
	}
	syms := strings.Fields(harmony[barIdx])
	if len(syms) == 0 {
		return ""
	}
	half := 4.0 / float64(len(syms))
	idx := int(math.Mod(max(b, 0), 4) / half)
	if idx >= len(syms) {
		idx = len(syms) - 1
	}
	return syms[idx]
}

// isBlackKey reports whether MIDI pitch p is a sharp/flat key.
func isBlackKey(p int) bool {
	switch p % 12 {
	case 1, 3, 6, 8, 10:
		return true
	}
	return false
}

// smoothSpectrum computes a deterministic temporally and spatially smoothed
// 32-band musical spectrum around at: 9 causal/asymmetric taps over
// [at - 180ms, at + 30ms] (fast-attack, slow-decay envelope) followed by
// 2 passes of [0.22, 0.56, 0.22] spatial smoothing across adjacent bars.
func smoothSpectrum(sound *audio.Sound, at time.Duration) [32]float64 {
	var out [32]float64
	if sound == nil {
		return out
	}
	type tap struct {
		offset time.Duration
		weight float64
	}
	// Fast-attack, slow-decay temporal kernel spanning [-180ms, +30ms].
	taps := [...]tap{
		{-180 * time.Millisecond, 0.04},
		{-145 * time.Millisecond, 0.07},
		{-110 * time.Millisecond, 0.10},
		{-80 * time.Millisecond, 0.14},
		{-50 * time.Millisecond, 0.18},
		{-25 * time.Millisecond, 0.20},
		{0, 0.17},
		{15 * time.Millisecond, 0.07},
		{30 * time.Millisecond, 0.03},
	}
	const sn = 32
	for _, tp := range taps {
		raw := sound.Spectrum(at+tp.offset, 128)
		if len(raw) == 0 {
			continue
		}
		for i := range sn {
			loF := math.Pow(44, float64(i)/sn) - 1
			hiF := math.Pow(44, float64(i+1)/sn) - 1
			loBin := min(int(math.Floor(loF)), len(raw)-1)
			hiBin := min(max(int(math.Ceil(hiF)), loBin+1), len(raw))
			var peak float64
			for b := loBin; b < hiBin; b++ {
				if raw[b] > peak {
					peak = raw[b]
				}
			}
			out[i] += tp.weight * peak
		}
	}
	// Two passes of spatial smoothing so adjacent bars glide like a wave.
	for range 2 {
		var tmp [32]float64
		for i := range sn {
			l := out[max(i-1, 0)]
			r := out[min(i+1, sn-1)]
			tmp[i] = 0.22*l + 0.56*out[i] + 0.22*r
		}
		out = tmp
	}
	return out
}

// music shows the soundtrack's tune scrolling past a playhead with piano key
// guides and live chord badges, and both live waveform + 32-band spectrum below.
func music(d *core.Drawing, f motion.Frame, say locales.Messages, sound *audio.Sound) {
	w := float32(f.Size.Width)
	cx := w / 2
	title(d, f, pink, say.AudioEyebrow(), say.AudioTitle1(), say.AudioTitle2())

	now := beat(2, f)
	a := appear(f, 16)
	dy := 14 * (1 - a)

	// 1. Piano roll card.
	card(d, f, 36, 220, w-72, 242, 22, a)
	text(d, f, "Compose(s *audio.Sheet, b audio.Bar)", 56, 248, mono(11.5), faint, core.TextAlignLeft, a)

	// Live chord-name badge synced to harmony.
	chordName := chordAt(now)
	if a > 0 && chordName != "" {
		cft := font(12, core.FontWeightBold)
		cw := d.MeasureText(chordName, cft) + 20
		bx := w - 54 - cw
		by := float32(232) + dy
		d.Save().SetAlpha(a).
			SetFillColor(pink.Faded(0.13)).
			BeginPath().RoundRect(bx, by, cw, 22, 11).Fill().
			Restore()
		text(d, f, chordName, bx+cw/2, 247, cft, pink, core.TextAlignCenter, a)
	}

	// The roll: pitches from A#4 (70) to C7 (96), left-edge piano key guides.
	const lo, hi, step = 70, 96, float32(34)
	keyX := float32(52)
	left, right, top, bottom := float32(68), w-54, float32(268), float32(446)
	lane := (bottom - top) / (hi - lo + 1)
	head := left + 126

	d.Save().SetAlpha(a).Translate(0, dy)
	// Subtle left-edge piano key guides.
	for p := lo; p <= hi; p++ {
		ky := bottom - float32(p-lo+1)*lane
		if isBlackKey(p) {
			d.SetFillColor(ink.Faded(0.24)).BeginPath().RoundRect(keyX, ky+0.5, 11, lane-1, 1.5).Fill()
			d.SetFillColor(ink.Faded(0.028)).FillRect(left, ky, right-left, lane)
		} else {
			d.SetFillColor(ink.Faded(0.06)).BeginPath().RoundRect(keyX, ky+0.5, 13, lane-1, 1.5).Fill()
		}
	}
	d.Save().BeginPath().Rect(left, top-14, right-left, bottom-top+18).Clip()
	for b := int(now/4) - 2; b <= int(now/4)+4; b++ {
		x := head + float32(float64(4*b)-now)*step
		d.SetFillColor(ink.Faded(0.075)).FillRect(x, top, 1, bottom-top)
		d.SetTextAlign(core.TextAlignLeft).SetFillColor(faint).
			FillText(fmt.Sprint(b+1), x+5, top+2, font(9.5, core.FontWeightSemibold))
	}
	for _, n := range roll {
		x := head + float32(n.at-now)*step
		nw := float32(n.beats)*step - 3
		if x > right || x+nw < left {
			continue
		}
		y := bottom - float32(n.pitch-lo+1)*lane
		// Smooth attack/release glow easing over ~0.12 beats.
		attack := smoothstep((now - (n.at - 0.08)) / 0.14)
		release := smoothstep((n.at + n.beats + 0.08 - now) / 0.16)
		glow := float32(attack * release)
		baseAlpha := float32(0.30)
		if n.at < now {
			baseAlpha = float32(0.30 + 0.44*smoothstep((now-n.at)/0.14))
		}
		fillAlpha := baseAlpha + (1-baseAlpha)*glow
		if glow > 0.02 {
			d.SetShadow(n.color.Faded(0.55*glow), 0, 0, 14*glow)
		}
		d.SetFillColor(n.color.Faded(fillAlpha)).
			BeginPath().RoundRect(x, y-1.5, nw, lane+3, (lane+3)/2).Fill().
			SetShadow(core.RGBA(0, 0), 0, 0, 0)
	}
	d.Restore()
	// Crisp playhead.
	d.SetFillColor(ink.Faded(0.85)).FillRect(head-1, top-6, 2, bottom-top+8).
		BeginPath().Ellipse(head, top-8, 4, 4).Fill()
	d.Restore()

	// 2. Smooth-scrolling Live Waveform + Temporally & Spatially Smoothed 32-band Spectrum.
	a = appear(f, 22)
	wdy := 14 * (1 - a)
	card(d, f, 36, 478, w-72, 160, 22, a)
	atDur := time.Duration(now * float64(time.Minute) / tempo)

	// Top half: fixed-grid smooth-scrolling waveform (zero re-bucketing jitter).
	const wn = 56
	const binDur = 25 * time.Millisecond
	baseDur := (atDur / binDur) * binDur
	frac := float32(atDur-baseDur) / float32(binDur)
	if atDur < 0 {
		baseDur = 0
		frac = 0
	}
	amps := sound.Waveform(baseDur, time.Duration(wn+2)*binDur, wn+2)
	wleft, wwidth := float32(58), w-116
	wgap := wwidth / wn
	wmid := float32(522) + wdy
	d.Save().SetAlpha(a).
		BeginPath().Rect(wleft, wmid-34, wwidth, 68).Clip().
		SetFillGradient(core.CanvasLinear(wleft, 0, wleft+wwidth, 0,
			core.GradientStop{Offset: 0, Color: pink}, core.GradientStop{Offset: 1, Color: violet}))
	for i, v := range amps {
		h := max(float32(min(v*1.75, 1))*28, 2)
		bx := wleft + (float32(i)-1-frac)*wgap + wgap/2 - 1.8
		d.BeginPath().RoundRect(bx, wmid-h, 3.6, 2*h, 1.8).Fill()
	}
	d.Restore()

	// Bottom half: temporally & spatially smoothed 32-band frequency spectrum.
	const sn = 32
	spec := smoothSpectrum(sound, atDur)
	sgap := (w - 116) / sn
	sbase := float32(608) + wdy
	d.Save().SetAlpha(a).SetFillGradient(core.CanvasLinear(58, 0, w-58, 0,
		core.GradientStop{Offset: 0, Color: cyan},
		core.GradientStop{Offset: 0.5, Color: violet},
		core.GradientStop{Offset: 1, Color: pink}))
	for i, v := range spec {
		tilt := 1 + 0.08*float64(i)
		shaped := math.Sqrt(min(v*2.6*tilt, 1))
		bh := max(float32(shaped)*42, 3)
		bx := 58 + float32(i)*sgap + sgap*0.18
		bw := max(sgap*0.64, 4)
		d.BeginPath().RoundRect(bx, sbase-bh, bw, bh, bw/2).Fill()
	}
	d.Restore()

	// Audio mastering strip.
	text(d, f, "120 BPM · 4/4 · BS.1770 -14 LUFS", cx, 628, mono(10.5), faint, core.TextAlignCenter, a)

	textFit(d, f, say.AudioHeard(), cx, 672, w-64, font(15, core.FontWeightMedium), sub, core.TextAlignCenter, appear(f, 28))
}

// instrument is a sound named in the instruments scene, with the bars of
// the soundtrack it plays in and a custom vector icon.
type instrument struct {
	name  func(locales.Messages) string
	color core.Color
	plays func(bar int, beat float64) bool
	glyph func(d *core.Drawing, cx, cy float32, c core.Color)
}

var band = []instrument{
	{locales.Messages.Piano, pink, func(b int, k float64) bool { return b >= 2 }, drawPianoGlyph},
	{locales.Messages.MusicBox, cyan, func(b int, k float64) bool { return intro(b) || build(b) || b == bars-1 && k >= 0.5 }, drawMusicBoxGlyph},
	{locales.Messages.Flute, mint, func(b int, k float64) bool { return build(b) }, drawFluteGlyph},
	{locales.Messages.Strings, violet, func(b int, k float64) bool { return b >= 4 }, drawStringsGlyph},
	{locales.Messages.Harp, violet, func(b int, k float64) bool { return intro(b) || build(b) || chorus(b) || b == bars-1 }, drawHarpGlyph},
	{locales.Messages.Glockenspiel, amber, func(b int, k float64) bool {
		return build(b) || chorus(b) || b%2 == 1 && b < bars-2 && k >= 3.25
	}, drawGlockGlyph},
	{locales.Messages.Bass, cyan, func(b int, k float64) bool { return b >= 2 }, drawBassGlyph},
	{locales.Messages.Drums, pink, func(b int, k float64) bool { return b >= 2 || b == 0 && k < 2 }, drawDrumsGlyph},
}

func drawPianoGlyph(d *core.Drawing, cx, cy float32, c core.Color) {
	d.SetStrokeColor(c).SetLineWidth(1.8).BeginPath().RoundRect(cx-10, cy-8, 20, 16, 3).Stroke()
	d.SetFillColor(c).
		FillRect(cx-5.5, cy-8, 3, 9).
		FillRect(cx+2.5, cy-8, 3, 9)
}

func drawMusicBoxGlyph(d *core.Drawing, cx, cy float32, c core.Color) {
	d.SetStrokeColor(c).SetLineWidth(1.8).BeginPath().RoundRect(cx-9, cy-7, 18, 14, 3).Stroke()
	d.SetFillColor(c).BeginPath().Ellipse(cx, cy, 3.2, 3.2).Fill()
	d.SetStrokeColor(c).SetLineWidth(1.6).BeginPath().MoveTo(cx+9, cy).LineTo(cx+13, cy).LineTo(cx+13, cy-4).Stroke()
}

func drawFluteGlyph(d *core.Drawing, cx, cy float32, c core.Color) {
	d.SetStrokeColor(c).SetLineWidth(2.4).SetLineCap(core.CapRound).
		BeginPath().MoveTo(cx-10, cy+5).LineTo(cx+10, cy-5).Stroke()
	for _, k := range []float32{-4, 0, 4} {
		d.SetFillColor(white).BeginPath().Ellipse(cx+k, cy-k*0.5, 1.3, 1.3).Fill()
	}
}

func drawStringsGlyph(d *core.Drawing, cx, cy float32, c core.Color) {
	for i := range 4 {
		x := cx - 6 + float32(i)*4
		d.SetStrokeColor(c).SetLineWidth(1.5).SetLineCap(core.CapRound).
			BeginPath().MoveTo(x, cy-9).LineTo(x, cy+9).Stroke()
	}
	d.SetStrokeColor(c).SetLineWidth(2).BeginPath().MoveTo(cx-10, cy+3).LineTo(cx+10, cy-3).Stroke()
}

func drawHarpGlyph(d *core.Drawing, cx, cy float32, c core.Color) {
	d.SetStrokeColor(c).SetLineWidth(1.9).SetLineCap(core.CapRound).BeginPath().
		MoveTo(cx-6, cy-9).LineTo(cx-6, cy+9).LineTo(cx+8, cy+9).
		QuadTo(cx+8, cy-6, cx-6, cy-9).Stroke()
	for _, ox := range []float32{-2, 1.5, 5} {
		d.SetLineWidth(1.2).BeginPath().MoveTo(cx+ox, cy-4).LineTo(cx+ox, cy+9).Stroke()
	}
}

func drawGlockGlyph(d *core.Drawing, cx, cy float32, c core.Color) {
	for i, h := range []float32{14, 11.5, 9, 6.5} {
		x := cx - 8.5 + float32(i)*5.2
		d.SetFillColor(c).BeginPath().RoundRect(x, cy-h/2, 3.2, h, 1.5).Fill()
	}
}

func drawBassGlyph(d *core.Drawing, cx, cy float32, c core.Color) {
	d.SetFillColor(c).BeginPath().Ellipse(cx-3, cy+5, 4.5, 3.5).Fill()
	d.SetStrokeColor(c).SetLineWidth(2).SetLineCap(core.CapRound).
		BeginPath().MoveTo(cx+1, cy+5).LineTo(cx+1, cy-9).LineTo(cx+8, cy-6).Stroke()
}

func drawDrumsGlyph(d *core.Drawing, cx, cy float32, c core.Color) {
	d.SetStrokeColor(c).SetLineWidth(1.8).BeginPath().Ellipse(cx, cy-3, 9, 4).Stroke()
	d.SetStrokeColor(c).SetLineWidth(1.8).BeginPath().
		MoveTo(cx-9, cy-3).LineTo(cx-9, cy+5).
		QuadTo(cx, cy+10, cx+9, cy+5).LineTo(cx+9, cy-3).Stroke()
}

// level is how much an instrument sounds at beat, smoothly integrated over
// 1.2 beats with smoothstep so transitions never step or jump.
func (in instrument) level(beat float64) float32 {
	const taps = 16
	const span = 1.2
	var on float64
	for i := range taps {
		at := beat - span*float64(i)/float64(taps-1)
		if at >= 0 && in.plays(int(at/4), math.Mod(at, 4)) {
			on += 1.0 / taps
		}
	}
	return float32(smoothstep(on))
}

// instruments renders a sleek Studio Console of the soundtrack's eight
// instruments with custom vector badges and animated 5-bar level meters.
func instruments(d *core.Drawing, f motion.Frame, say locales.Messages) {
	w := float32(f.Size.Width)
	cx := w / 2
	title(d, f, cyan, say.InstrumentsEyebrow(), say.InstrumentsTitle1(), say.InstrumentsTitle2())
	textFit(d, f, say.InstrumentsSamples1(), cx, 224, w-64, font(14.5, core.FontWeightNormal), sub, core.TextAlignCenter, appear(f, 14))
	textFit(d, f, say.InstrumentsSamples2(), cx, 244, w-64, font(14.5, core.FontWeightNormal), sub, core.TextAlignCenter, appear(f, 14))

	now := beat(3, f)
	t := f.Seconds()
	cw, ch := (w-72-12)/2, float32(84)
	for i, in := range band {
		x := 36 + float32(i%2)*(cw+12)
		y := 270 + float32(i/2)*(ch+12)
		a := appear(f, 18+2*float64(i))
		card(d, f, x, y, cw, ch, 20, a)
		y += 14 * (1 - a)
		lv := in.level(now)

		// Tinted circular badge with custom vector instrument icon.
		d.Save().SetAlpha(a)
		badgeAlpha := float32(0.10 + 0.14*lv)
		d.SetFillColor(in.color.Faded(badgeAlpha)).BeginPath().Ellipse(x+34, y+ch/2, 20, 20).Fill()
		iconColor := in.color.Faded(0.55 + 0.45*lv)
		in.glyph(d, x+34, y+ch/2, iconColor)

		// Animated 5-bar level meter on the right side of the card.
		mx := x + cw - 46
		for k := range 5 {
			wave := 0.5 + 0.5*noise.At2(t*1.5, float64(5*i+k))
			v := 0.14 + lv*0.86*float32(0.28+0.72*wave)
			bh := 28 * v
			barColor := in.color.Faded(0.22 + 0.78*lv)
			d.SetFillColor(barColor).BeginPath().RoundRect(mx+float32(k)*6.5, y+ch/2-bh/2, 3.6, bh, 1.8).Fill()
		}
		d.Restore()

		// Clean active/idle typography contrast (no cluttered repetitive tags).
		nameColor := sub
		if lv > 0.35 {
			nameColor = ink
		}
		textFit(d, f, in.name(say), x+64, y+ch/2+5, cw-118, font(16, core.FontWeightSemibold), nameColor, core.TextAlignLeft, a)
	}
	textFit(d, f, say.SoundFont(), cx, 682, w-64, font(12, core.FontWeightNormal), faint, core.TextAlignCenter, appear(f, 34))
}

// stage3DCode is the Go snippet shown on the overlapping Liquid Glass card.
var stage3DCode = [][]token{
	{{"sc.", ink}, {"Draw", typ}, {"(d, f, x, y, w, h, ", ink}, {"stage3d.DrawOptions", typ}, {"{", ink}},
	{{"    Orbit: &", ink}, {"stage3d.Orbit", typ}, {"{AzimuthDeg: az, ElevationDeg: el},", ink}},
	{{"})", ink}},
}

// stage3dShowcase displays a live 640×640 headless 3D sculpture rendered by
// stage3d and Kiln with transparent RGBA, perspective orbital ring, camera
// telemetry pill, and an overlapping Liquid Glass code card.
func stage3dShowcase(d *core.Drawing, f motion.Frame, say locales.Messages, sc *stage3d.Scene) {
	w := float32(f.Size.Width)
	cx := w / 2
	t := f.Seconds()
	title(d, f, violet, say.Stage3DEyebrow(), say.Stage3DTitle1(), say.Stage3DTitle2())

	a := appear(f, 8)
	cy := float32(378) + 18*(1-a)
	bob := float32(4 * math.Sin(t*math.Pi))
	az := float32(-28 + 135*f.Progress())
	el := float32(22 + 6*math.Sin(t*1.4) + 10*(1-float64(a)))
	dist := float32(4.65 + 0.55*(1-float64(a)))

	// Soft stage halo, perspective orbital ring synced to AzimuthDeg, and contact shadow.
	d.Save().SetAlpha(a)
	picture(d, f, cx-185, cy-185, 370, 370, func(d *core.Drawing) {
		d.SetFillGradient(core.CanvasRadial(185, 185, 0, 185, 185, 185,
			core.GradientStop{Offset: 0, Color: white.Faded(0.76)},
			core.GradientStop{Offset: 0.52, Color: violetSoft.Faded(0.20)},
			core.GradientStop{Offset: 1, Color: white.Faded(0)})).
			FillRect(0, 0, 370, 370)
	})

	// Perspective orbital ring beneath the sculpture rotating in sync with az.
	ringY := cy + 108
	rx, ry := float32(168), float32(34)
	d.SetStrokeColor(violet.Faded(0.22)).SetLineWidth(1.5).
		BeginPath().Ellipse(cx, ringY, rx, ry).Stroke()
	d.SetStrokeColor(cyan.Faded(0.18)).SetLineWidth(1).
		BeginPath().Ellipse(cx, ringY, rx*0.76, ry*0.76).Stroke()
	rad := float64(az) * math.Pi / 180
	dotX := cx + rx*float32(math.Cos(rad))
	dotY := ringY + ry*float32(math.Sin(rad))
	d.SetFillColor(violet).BeginPath().Ellipse(dotX, dotY, 4.5, 4.5).Fill()
	d.SetFillColor(cyan).BeginPath().Ellipse(cx-rx*0.76*float32(math.Cos(rad)), ringY-ry*0.76*float32(math.Sin(rad)), 3, 3).Fill()

	// Soft elliptical contact shadow narrowing slightly as the sculpture rises.
	sw := float32(120) - 4*bob
	sh := float32(18) - 0.7*bob
	picture(d, f, cx-sw, cy+126-sh, 2*sw, 2*sh, func(d *core.Drawing) {
		d.SetFillGradient(core.CanvasRadial(sw, sh, 0, sw, sh, sw,
			core.GradientStop{Offset: 0, Color: core.RGBA(0x2a2350, 0.16)},
			core.GradientStop{Offset: 0.65, Color: core.RGBA(0x2a2350, 0.05)},
			core.GradientStop{Offset: 1, Color: core.RGBA(0x2a2350, 0)})).
			BeginPath().Ellipse(sw, sh, sw, sh).Fill()
	})
	d.Restore()

	// The live 3D orbital ribbons sculpture, orbiting smoothly with transparent RGBA.
	if sc != nil {
		size := float32(376) * (0.90 + 0.10*a)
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

	// Clean translucent camera telemetry pill.
	tele := fmt.Sprintf("AZ %+04.0f° · EL %02.0f° · FOV 36°", az, el)
	pill(d, f, tele, cx, 224+14*(1-a), mono(11), white.Faded(0.75), sub, appear(f, 14))

	// Overlapping Liquid Glass code card near the sculpture's lower edge so
	// transparent RGBA 3D compositing + Liquid Glass refraction shine together.
	ca := appear(f, 20)
	glassCard(d, f, 36, 508, w-72, 96, 22, ca, white.Faded(0.38))
	ft := mono(11.3)
	for i, line := range stage3DCode {
		x, y := float32(56), 539+21*float32(i)
		for _, tk := range line {
			text(d, f, tk.s, x, y, ft, tk.c, core.TextAlignLeft, ca)
			x += d.MeasureText(tk.s, ft)
		}
	}

	// Highlight pills along the bottom.
	softRow(d, f, []string{say.Stage3DPillPBR(), say.Stage3DPillAlpha(), say.Stage3DPillOrbit()}, cx, 654,
		font(12.5, core.FontWeightSemibold), white, ink, 24)
}

// feature is a tile of the features scene: its name, a line about it and
// its animated mini-demo in a 46-point square.
type feature struct {
	name, about func(locales.Messages) string
	tint        core.Color
	icon        func(d *core.Drawing, x, y float32, t float64)
}

var featureList = []feature{
	{locales.Messages.Transitions, locales.Messages.TransitionsAbout, pink, func(d *core.Drawing, x, y float32, t float64) {
		s := float32(math.Sin(t * math.Pi))
		d.SetFillColor(violetSoft).BeginPath().RoundRect(x+4, y+8, 22, 22, 6).Fill()
		d.SetFillColor(pink.Faded(0.92)).BeginPath().RoundRect(x+16+5*s, y+14, 22, 22, 6).Fill()
	}},
	{locales.Messages.Captions, locales.Messages.CaptionsAbout, amber, func(d *core.Drawing, x, y float32, t float64) {
		phase := math.Mod(t*1.1, 3)
		for i, ww := range []float32{10, 14, 9} {
			dist := math.Abs(phase - float64(i))
			dist = min(dist, 3-dist)
			k := smoothstep(1 - dist)
			c := motion.InterpolateColor(k, []float64{0, 1}, []core.Color{ink.Faded(0.14), amber})
			off := []float32{4, 16.5, 33}[i]
			d.SetFillColor(c).BeginPath().RoundRect(x+off, y+18, ww, 9, 4.5).Fill()
		}
	}},
	{locales.Messages.Shapes, locales.Messages.ShapesAbout, cyan, func(d *core.Drawing, x, y float32, t float64) {
		k := 0.5 - 0.5*math.Cos(t*math.Pi)
		p := motion.InterpolatePath(k, motion.StarPath(x+23, y+23, 5, 17, 7.5, 2), motion.CirclePath(x+23, y+23, 14))
		d.SetFillColor(cyan).FillPath(p, core.NonZero)
	}},
	{locales.Messages.Noise, locales.Messages.NoiseAbout, mint, func(d *core.Drawing, x, y float32, t float64) {
		d.SetStrokeColor(mint).SetLineWidth(2.6).SetLineCap(core.CapRound).BeginPath()
		for i := range 20 {
			px := x + 4 + 2*float32(i)
			py := y + 23 + 12*float32(noise.At2(float64(i)*0.1+t*0.9, 3))
			if i == 0 {
				d.MoveTo(px, py)
			} else {
				d.LineTo(px, py)
			}
		}
		d.Stroke()
	}},
	{locales.Messages.MotionBlur, locales.Messages.MotionBlurAbout, violet, func(d *core.Drawing, x, y float32, t float64) {
		for i := 5; i >= 0; i-- {
			at := 10 * float32(math.Sin((t-0.05*float64(i))*math.Pi))
			d.SetFillColor(violet.Faded(1-0.16*float32(i))).BeginPath().Ellipse(x+23+at, y+23, 8.5, 8.5).Fill()
		}
	}},
	{locales.Messages.LivePreview, locales.Messages.LivePreviewAbout, pink, func(d *core.Drawing, x, y float32, t float64) {
		d.SetStrokeColor(pink).SetLineWidth(2.2).BeginPath().RoundRect(x+5, y+9, 36, 28, 7).Stroke()
		s := 1 + 0.07*float32(math.Sin(t*1.4*math.Pi))
		d.SetFillColor(pink).BeginPath().
			MoveTo(x+19, y+23-6*s).LineTo(x+19+10*s, y+23).LineTo(x+19, y+23+6*s).ClosePath().Fill()
	}},
}

// features shows the rest of the toolkit on pure-white shadow cards and two
// balanced rows of output formats.
func features(d *core.Drawing, f motion.Frame, say locales.Messages) {
	w := float32(f.Size.Width)
	cx := w / 2
	title(d, f, mintDeep, say.MoreEyebrow(), say.MoreTitle1(), say.MoreTitle2())
	t := f.Seconds()
	cw, ch := (w-72-12)/2, float32(114)
	for i, ft := range featureList {
		x := 36 + float32(i%2)*(cw+12)
		y := 220 + float32(i/2)*(ch+12)
		a := appear(f, 16+2*float64(i))
		card(d, f, x, y, cw, ch, 22, a)
		y += 14 * (1 - a)
		d.Save().SetAlpha(a)
		// Soft tinted mini-demo stage.
		d.SetFillColor(ft.tint.Faded(0.09)).BeginPath().RoundRect(x+16, y+14, 46, 46, 13).Fill()
		ft.icon(d, x+16, y+14, t)
		d.Restore()
		textFit(d, f, ft.name(say), x+16, y+82, cw-32, font(16, core.FontWeightSemibold), ink, core.TextAlignLeft, a)
		textFit(d, f, ft.about(say), x+16, y+100, cw-32, font(12, core.FontWeightNormal), sub, core.TextAlignLeft, a)
	}
	text(d, f, say.RendersTo(), cx, 614, font(11, core.FontWeightBold), faint, core.TextAlignCenter, appear(f, 28))
	// Two balanced rows: video/image formats and audio formats.
	softRow(d, f, []string{"MP4", "MOV", "WebM", "GIF", "PNG"}, cx, 644,
		font(12, core.FontWeightSemibold), white, ink, 30)
	softRow(d, f, []string{"WAV", "AAC", "MP3"}, cx, 680,
		font(12, core.FontWeightSemibold), white, violet, 34)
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

// ending is the last scene: the floating 3D icon, name, install + agent skill
// card, and a pure-white borderless Telegram QR code card.
func ending(d *core.Drawing, f motion.Frame, say locales.Messages) {
	w := float32(f.Size.Width)
	cx := w / 2
	t := f.Seconds()
	ribbons(d, f, 718, 0.85*appear(f, 28), float32(0.5+0.5*math.Sin(t*math.Pi*0.75)))

	a := appear(f, 0)
	appIcon(d, f, cx, 126+14*(1-a)-3*float32(math.Sin(t*math.Pi/2)), 92, a)
	text(d, f, "NSGo Stage", cx, 224, font(42, core.FontWeightBold), ink, core.TextAlignCenter, appear(f, 4))
	textFit(d, f, say.TaglineLead()+say.TaglineTail(), cx, 254, w-64, font(16.5, core.FontWeightNormal), sub, core.TextAlignCenter, appear(f, 8))

	// Liquid Glass install + agent skill command card.
	a = appear(f, 14)
	dy := 14 * (1 - a)
	glassCard(d, f, 36, 282, w-72, 88, 20, a, white.Faded(0.45))
	ft := mono(12.2)
	cmds := []string{
		"go get github.com/nsgo-dev/nsgo-stage/motion",
		"bunx skills add nsgo-dev/nsgo-stage",
	}
	for i, cmd := range cmds {
		cy := float32(314 + 34*i)
		promptW := d.MeasureText("$ ", ft)
		cmdW := d.MeasureText(cmd, ft)
		x := cx - (promptW+cmdW)/2
		text(d, f, "$ ", x, cy, ft, violet, core.TextAlignLeft, a)
		text(d, f, cmd, x+promptW, cy, ft, ink, core.TextAlignLeft, a)
	}
	if a > 0 {
		d.Save().SetAlpha(a).
			SetFillColor(ink.Faded(0.06)).
			FillRect(58, 326+dy, w-116, 1).
			Restore()
	}
	text(d, f, "github.com/nsgo-dev/nsgo-stage", cx, 398, font(13.5, core.FontWeightMedium), sub, core.TextAlignCenter, appear(f, 20))

	// Pure-white, borderless, ultra-soft-shadow QR code card for Telegram @nsgo_dev.
	a = appear(f, 26)
	card(d, f, 36, 424, w-72, 188, 24, a)
	y := 424 + 14*(1-a)
	// Exact integer module size (150 / 25 = 6pt = 12px) with slight overlap so
	// finder patterns have zero subpixel hairline seams.
	size := float32(150)
	cell := size / float32(len(telegram))
	d.Save().SetAlpha(a)
	picture(d, f, 58, y+19, size, size, func(d *core.Drawing) {
		d.SetFillColor(ink)
		for r, line := range telegram {
			for c, on := range line {
				if on {
					d.FillRect(float32(c)*cell, float32(r)*cell, cell+0.25, cell+0.25)
				}
			}
		}
	})
	d.Restore()
	tx := float32(58) + size + 26
	maxRightW := (w - 36) - tx - 16
	textFit(d, f, say.Join(), tx, y+68, maxRightW, font(14.5, core.FontWeightMedium), sub, core.TextAlignLeft, a)
	text(d, f, "@nsgo_dev", tx, y+106, font(29, core.FontWeightBold), violet, core.TextAlignLeft, a)
	text(d, f, "t.me/nsgo_dev", tx, y+134, font(13.5, core.FontWeightNormal), faint, core.TextAlignLeft, a)
}
