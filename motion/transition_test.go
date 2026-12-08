package motion

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func fillScene(c core.Color, frames int) Scene {
	return Scene{Frames: frames, Draw: func(d *core.Drawing, f Frame) {
		// Its own alpha, which a fade multiplies.
		d.SetAlpha(1).SetFillColor(c).FillRect(0, 0, float32(f.Size.Width), float32(f.Size.Height))
	}}
}

func TestSeriesFrames(t *testing.T) {
	a, b, c := Scene{Frames: 20}, Scene{Frames: 20}, Scene{Frames: 15}
	cases := []struct {
		s    Series
		want int
	}{
		{Series{}, 0},
		{Series{Scenes: []Scene{a}}, 20},
		{Series{Scenes: []Scene{a, b, c}}, 55},
		{Series{Scenes: []Scene{a, b, c}, Transitions: []Transition{{Frames: 10}}}, 45},
		{Series{Scenes: []Scene{a, b, c}, Transitions: []Transition{{Frames: 10}, {Frames: 5}}}, 40},
		// The second shortens to the 10 frames b has left.
		{Series{Scenes: []Scene{a, b, c}, Transitions: []Transition{{Frames: 10}, {Frames: 30}}}, 35},
	}
	for _, c := range cases {
		if got := c.s.Frames(); got != c.want {
			t.Errorf("%d scenes, %+v: Frames = %d, want %d", len(c.s.Scenes), c.s.Transitions, got, c.want)
		}
	}
}

func TestSeriesFrame(t *testing.T) {
	var seen []Frame
	record := func(frames int) Scene {
		return Scene{Frames: frames, Draw: func(_ *core.Drawing, f Frame) { seen = append(seen, f) }}
	}
	s := Series{Scenes: []Scene{record(20), record(20)}, Transitions: []Transition{{Frames: 10}}}
	comp := Composition{Width: 4, Height: 4, FPS: 30, Frames: s.Frames()}
	for i, want := range map[int][]int{5: {5}, 15: {15, 5}, 25: {15}} {
		seen = nil
		s.Draw(core.NewDrawing(nil), comp.frame(float64(i)))
		if len(seen) != len(want) {
			t.Fatalf("frame %d drew %d scenes, want %d", i, len(seen), len(want))
		}
		for j, f := range seen {
			if f.Index != want[j] || f.Count != 20 {
				t.Errorf("frame %d, scene %d: index %d of %d, want %d of 20", i, j, f.Index, f.Count, want[j])
			}
		}
	}
}

func TestTransitions(t *testing.T) {
	needRenderer(t)
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	type pixel struct {
		x, y int
		want color.RGBA
	}
	cases := []struct {
		name    string
		present Presentation
		pixels  []pixel
	}{
		{"fade", Fade(), []pixel{{20, 10, color.RGBA{128, 0, 128, 255}}}},
		{"slide left", Slide(FromLeft), []pixel{{5, 10, blue}, {35, 10, red}}},
		{"slide bottom", Slide(FromBottom), []pixel{{20, 15, blue}, {20, 5, red}}},
		{"wipe left", Wipe(FromLeft), []pixel{{5, 10, blue}, {35, 10, red}}},
		{"wipe top", Wipe(FromTop), []pixel{{20, 5, blue}, {20, 15, red}}},
		{"zoom", Zoom(), []pixel{{20, 10, blue}, {12, 7, blue}, {5, 10, red}, {20, 2, red}}},
		{"clock wipe", ClockWipe(), []pixel{{35, 10, blue}, {22, 2, blue}, {5, 10, red}, {18, 2, red}}},
		{"custom", func(d *core.Drawing, _ core.Size, p float64, leaving, entering Layer) {
			entering(d, 1)
			leaving(d, 1-p)
		}, []pixel{{20, 10, color.RGBA{128, 0, 128, 255}}}},
	}
	for _, c := range cases {
		s := Series{
			Scenes:      []Scene{fillScene(core.RGB(0xff0000), 20), fillScene(core.RGB(0x0000ff), 20)},
			Transitions: []Transition{{Frames: 10, Present: c.present}},
		}
		comp := Composition{Width: 40, Height: 20, Frames: s.Frames(), Draw: s.Draw}
		// Halfway through the transition, frames 10 to 19.
		img, err := Still(comp, 15, Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range c.pixels {
			got := at(img, p.x, p.y)
			if !near8(got.R, p.want.R) || !near8(got.G, p.want.G) || !near8(got.B, p.want.B) {
				t.Errorf("%s: (%d, %d) = %v, want %v", c.name, p.x, p.y, got, p.want)
			}
		}
	}
}

func TestTimings(t *testing.T) {
	f := Frame{Count: 10, FPS: 30}
	at := func(timing Timing, x float64) float64 {
		g := f
		g.Exact = x
		return timing(g)
	}
	linear := LinearTiming()
	if got := at(linear, 5); !near(got, 0.5) {
		t.Errorf("linear halfway = %v", got)
	}
	eased := LinearTiming(Interpolation{Easing: core.Easing{Kind: core.EasingBezier, Bezier: core.EaseIn}})
	if got := at(eased, 5); got >= 0.5 {
		t.Errorf("eased in halfway = %v, want below 0.5", got)
	}
	spring := SpringTiming(core.SpringConfig{})
	if got := at(spring, 0); got != 0 {
		t.Errorf("spring at 0 = %v", got)
	}
	if got := at(spring, 10); math.Abs(got-1) > 0.005 {
		t.Errorf("spring at the end = %v, want at rest", got)
	}
	peak := 0.0
	for x := 0.0; x <= 10; x += 0.1 {
		peak = max(peak, at(spring, x))
	}
	if peak <= 1 {
		t.Errorf("spring peaks at %v, want an overshoot", peak)
	}
}

func TestFadeOffscreenNoBleedThrough(t *testing.T) {
	needRenderer(t)
	// Leaving scene has a green rect completely covered by a red rect.
	// With offscreen compositing, fading to blue must NOT bleed green through.
	leaving := Scene{Frames: 20, Draw: func(d *core.Drawing, f Frame) {
		w, h := float32(f.Size.Width), float32(f.Size.Height)
		d.SetFillColor(core.RGB(0x00ff00)).FillRect(0, 0, w, h)
		d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, w, h)
	}}
	entering := fillScene(core.RGB(0x0000ff), 20)
	s := Series{
		Scenes:      []Scene{leaving, entering},
		Transitions: []Transition{{Frames: 10, Present: Fade()}},
	}
	comp := Composition{Width: 40, Height: 20, Frames: s.Frames(), Draw: s.Draw}
	img, err := Still(comp, 15, Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := at(img, 20, 10)
	if !near8(got.R, 128) || got.G > 4 || !near8(got.B, 128) {
		t.Fatalf("offscreen fade center = %v, want ~{128, 0, 128, 255} with no green bleed", got)
	}
}

func TestFadePreservesBackdrop(t *testing.T) {
	needRenderer(t)
	// Transparent scenes over a yellow backdrop: outside the scenes' boxes,
	// the yellow backdrop must stay intact during an offscreen transition.
	leftBox := Scene{Frames: 20, Draw: func(d *core.Drawing, _ Frame) {
		d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 20, 20)
	}}
	rightBox := Scene{Frames: 20, Draw: func(d *core.Drawing, _ Frame) {
		d.SetFillColor(core.RGB(0x0000ff)).FillRect(20, 0, 20, 20)
	}}
	s := Series{
		Scenes:      []Scene{leftBox, rightBox},
		Transitions: []Transition{{Frames: 10, Present: Fade()}},
	}
	comp := Composition{
		Width: 60, Height: 20, Frames: s.Frames(),
		Background: core.RGB(0xffff00),
		Draw:       s.Draw,
	}
	img, err := Still(comp, 15, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// Far right (50, 10) is uncovered by either scene: stays pure yellow.
	bg := at(img, 50, 10)
	if bg.R < 245 || bg.G < 245 || bg.B > 10 {
		t.Fatalf("backdrop pixel = %v, want yellow", bg)
	}
	// Left box (10, 10) fades red over yellow -> (255, 128, 0).
	lb := at(img, 10, 10)
	if lb.R < 245 || !near8(lb.G, 128) || lb.B > 10 {
		t.Fatalf("left box over yellow = %v, want ~(255, 128, 0)", lb)
	}
}

func TestGPUTransitions(t *testing.T) {
	needRenderer(t)
	red := color.RGBA{255, 0, 0, 255}
	blue := color.RGBA{0, 0, 255, 255}
	white := color.RGBA{255, 255, 255, 255}

	renderAt := func(present Presentation, frame int) *image.RGBA {
		t.Helper()
		s := Series{
			Scenes:      []Scene{fillScene(core.RGB(0xff0000), 20), fillScene(core.RGB(0x0000ff), 20)},
			Transitions: []Transition{{Frames: 10, Present: present}},
		}
		comp := Composition{Width: 80, Height: 40, Frames: s.Frames(), Draw: s.Draw}
		img, err := Still(comp, frame, Options{})
		if err != nil {
			t.Fatalf("render failed: %v", err)
		}
		return img
	}

	t.Run("DipTo", func(t *testing.T) {
		mid := renderAt(DipTo(core.RGB(0xffffff)), 15)
		got := at(mid, 40, 20)
		if !near8(got.R, white.R) || !near8(got.G, white.G) || !near8(got.B, white.B) {
			t.Errorf("DipTo midpoint = %v, want white", got)
		}
	})

	t.Run("SoftWipe", func(t *testing.T) {
		img := renderAt(SoftWipe(FromLeft, 0.2), 15)
		if got := at(img, 4, 20); !near8(got.R, blue.R) || !near8(got.B, blue.B) {
			t.Errorf("SoftWipe left = %v, want blue", got)
		}
		if got := at(img, 76, 20); !near8(got.R, red.R) || !near8(got.B, red.B) {
			t.Errorf("SoftWipe right = %v, want red", got)
		}
		mid := at(img, 40, 20)
		if mid.R < 30 || mid.B < 30 {
			t.Errorf("SoftWipe feathered seam = %v, want blended red+blue", mid)
		}
	})

	t.Run("Iris", func(t *testing.T) {
		img := renderAt(Iris(0.08), 15)
		if got := at(img, 40, 20); !near8(got.R, blue.R) || !near8(got.B, blue.B) {
			t.Errorf("Iris center = %v, want blue", got)
		}
		if got := at(img, 2, 2); !near8(got.R, red.R) || !near8(got.B, red.B) {
			t.Errorf("Iris corner = %v, want red", got)
		}
	})

	t.Run("Blinds", func(t *testing.T) {
		img := renderAt(Blinds(FromLeft, 4), 15)
		// Strip 0: x in [0..20). Left side of strip is blue, right side is red.
		if got := at(img, 2, 20); got.B < 200 {
			t.Errorf("Blinds strip start = %v, want blue", got)
		}
		if got := at(img, 18, 20); got.R < 200 {
			t.Errorf("Blinds strip end = %v, want red", got)
		}
		// Strip 2: x in [40..60).
		if got := at(img, 42, 20); got.B < 200 {
			t.Errorf("Blinds 3rd strip start = %v, want blue", got)
		}
	})

	t.Run("BlurFade", func(t *testing.T) {
		// Leaving scene: left half white, right half black; entering: solid green.
		split := Scene{Frames: 20, Draw: func(d *core.Drawing, _ Frame) {
			d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, 40, 40)
			d.SetFillColor(core.RGB(0x000000)).FillRect(40, 0, 40, 40)
		}}
		s := Series{
			Scenes:      []Scene{split, fillScene(core.RGB(0x00ff00), 20)},
			Transitions: []Transition{{Frames: 10, Present: BlurFade(12)}},
		}
		comp := Composition{Width: 80, Height: 40, Frames: s.Frames(), Draw: s.Draw}
		img, err := Still(comp, 15, Options{})
		if err != nil {
			t.Fatal(err)
		}
		seam := at(img, 40, 20)
		if seam.G < 100 || seam.R < 30 || seam.R > 120 {
			t.Errorf("BlurFade seam = %v, want blurred white/black blended with green", seam)
		}
	})

	t.Run("WhipPan", func(t *testing.T) {
		img := renderAt(WhipPan(FromLeft), 15)
		if got := at(img, 6, 20); got.B < 200 {
			t.Errorf("WhipPan left = %v, want blue", got)
		}
		if got := at(img, 74, 20); got.R < 200 {
			t.Errorf("WhipPan right = %v, want red", got)
		}
	})

	t.Run("ZoomBlur", func(t *testing.T) {
		img := renderAt(ZoomBlur(), 15)
		mid := at(img, 40, 20)
		if mid.R < 80 || mid.B < 80 {
			t.Errorf("ZoomBlur center = %v, want blended red+blue", mid)
		}
	})

	t.Run("Dissolve", func(t *testing.T) {
		img := renderAt(Dissolve(12), 15)
		var sawRed, sawBlue bool
		for y := 0; y < 40; y += 2 {
			for x := 0; x < 80; x += 2 {
				c := at(img, x, y)
				if c.R > 200 && c.B < 55 {
					sawRed = true
				}
				if c.B > 200 && c.R < 55 {
					sawBlue = true
				}
			}
		}
		if !sawRed || !sawBlue {
			t.Errorf("Dissolve midpoint: sawRed=%v sawBlue=%v, want both", sawRed, sawBlue)
		}
	})

	t.Run("StylizedDeterministic", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			present Presentation
		}{
			{"Ripple", Ripple()},
			{"Swirl", Swirl()},
			{"Glitch", Glitch()},
			{"Pixelate", Pixelate(12)},
		} {
			a := renderAt(tc.present, 15)
			b := renderAt(tc.present, 15)
			if len(a.Pix) != len(b.Pix) {
				t.Fatalf("%s: pixel buffer length mismatch", tc.name)
			}
			for i := range a.Pix {
				if a.Pix[i] != b.Pix[i] {
					t.Fatalf("%s: non-deterministic output at byte %d", tc.name, i)
				}
			}
		}
	})

	t.Run("Flip", func(t *testing.T) {
		// Frame 12 is p=0.2 (first half: leaving red), frame 18 is p=0.8 (second half: entering blue).
		early := renderAt(Flip(FromLeft), 12)
		if got := at(early, 40, 20); got.R < 150 || got.B > 15 {
			t.Errorf("Flip early center = %v, want red", got)
		}
		late := renderAt(Flip(FromLeft), 18)
		if got := at(late, 40, 20); got.B < 150 || got.R > 15 {
			t.Errorf("Flip late center = %v, want blue", got)
		}
	})

	t.Run("Cube", func(t *testing.T) {
		// FromRight: leaving (red) rotates out to the left, entering (blue) rotates in from the right.
		img := renderAt(Cube(FromRight), 15)
		left := at(img, 20, 20)
		right := at(img, 60, 20)
		if left.R < 120 || left.B > 20 {
			t.Errorf("Cube(FromRight) left = %v, want shaded red", left)
		}
		if right.B < 120 || right.R > 20 {
			t.Errorf("Cube(FromRight) right = %v, want shaded blue", right)
		}
	})

	t.Run("Doorway", func(t *testing.T) {
		img := renderAt(Doorway(), 15)
		center := at(img, 40, 20)
		if center.B < 120 || center.R > 20 {
			t.Errorf("Doorway center = %v, want entering blue", center)
		}
		edge := at(img, 4, 20)
		if edge.R < 100 {
			t.Errorf("Doorway left edge = %v, want leaving red door", edge)
		}
	})
}

func TestShaderTransition(t *testing.T) {
	needRenderer(t)
	// Custom WGSL shader that splits horizontally at u.params0.x.
	custom := ShaderTransition(`
fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> {
	let a = sampleFrom(uv);
	let b = sampleTo(uv);
	return select(a, b, uv.x < u.params0.x);
}
`, 0.3)
	s := Series{
		Scenes:      []Scene{fillScene(core.RGB(0xff0000), 20), fillScene(core.RGB(0x0000ff), 20)},
		Transitions: []Transition{{Frames: 10, Present: custom}},
	}
	comp := Composition{Width: 40, Height: 20, Frames: s.Frames(), Draw: s.Draw}
	img, err := Still(comp, 15, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := at(img, 4, 10); got.B < 240 || got.R > 10 {
		t.Errorf("custom shader left = %v, want blue", got)
	}
	if got := at(img, 30, 10); got.R < 240 || got.B > 10 {
		t.Errorf("custom shader right = %v, want red", got)
	}

	// Invalid WGSL must return an error rather than silently succeeding.
	bad := ShaderTransition(`fn transition(uv: vec2<f32>, p: f32) -> vec4<f32> { return invalid_symbol; }`)
	sBad := Series{
		Scenes:      []Scene{fillScene(core.RGB(0xff0000), 20), fillScene(core.RGB(0x0000ff), 20)},
		Transitions: []Transition{{Frames: 10, Present: bad}},
	}
	compBad := Composition{Width: 40, Height: 20, Frames: sBad.Frames(), Draw: sBad.Draw}
	if _, err := Still(compBad, 15, Options{}); err == nil {
		t.Fatal("invalid WGSL transition succeeded, want error")
	}
}

func TestTransitionWithMotionBlurAndNestedEffects(t *testing.T) {
	needRenderer(t)
	sceneWithBlur := Scene{Frames: 20, Draw: func(d *core.Drawing, f Frame) {
		d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 40, 40)
		d.SetFillColor(core.RGB(0x00ff00)).FillRect(40, 0, 40, 40)
		f.BackdropBlur(d, 20, 5, 40, 30, BackdropBlur{Radius: 6})
	}}
	s := Series{
		Scenes:      []Scene{sceneWithBlur, fillScene(core.RGB(0x0000ff), 20)},
		Transitions: []Transition{{Frames: 10, Present: Fade()}},
	}
	comp := Composition{
		Width: 80, Height: 40, Frames: s.Frames(),
		MotionBlur: MotionBlur{Samples: 2},
		Draw:       s.Draw,
	}
	img, err := Still(comp, 15, Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := at(img, 40, 20)
	if c.B < 80 || c.R < 30 || c.G < 30 {
		t.Errorf("nested BackdropBlur + MotionBlur + Fade center = %v, want blended RGB", c)
	}
}
