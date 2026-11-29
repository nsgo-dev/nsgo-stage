package motion

import (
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

func TestSeriesSound(t *testing.T) {
	sound := rampSound(t)
	play := Scene{Frames: 20, Draw: func(_ *core.Drawing, f Frame) { f.Audio(sound) }}
	s := Series{Scenes: []Scene{play, play}, Transitions: []Transition{{Frames: 10, Present: Wipe(FromLeft)}}}
	// 480 samples a frame: the second scene starts at sample 4800.
	comp := Composition{Width: 2, Height: 2, FPS: 100, Frames: s.Frames(), Draw: s.Draw}
	track := comp.soundTrack(0, comp.Frames)
	for _, c := range []struct {
		sample int
		want   float32
	}{
		{2400, 2400},
		// Both scenes, each from its own start.
		{7200, 7200 + 2400},
		{12000, 7200},
	} {
		if got := track[2*c.sample]; got != c.want {
			t.Errorf("sample %d = %v, want %v", c.sample, got, c.want)
		}
	}
}
