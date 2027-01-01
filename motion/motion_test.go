package motion

import (
	"errors"
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestInterpolate(t *testing.T) {
	in, out := []float64{10, 20, 40}, []float64{0, 1, 0}
	cases := []struct {
		x    float64
		opts []Interpolation
		want float64
	}{
		{0, nil, 0},
		{15, nil, 0.5},
		{20, nil, 1},
		{30, nil, 0.5},
		{50, nil, 0},
		{0, []Interpolation{{Left: Extend}}, -1},
		{50, []Interpolation{{Right: Extend}}, -0.5},
		{50, []Interpolation{{Right: Identity}}, 50},
		{15, []Interpolation{{Easing: core.Easing{Kind: core.EasingBezier, Bezier: core.EaseIn}}}, core.Easing{Kind: core.EasingBezier, Bezier: core.EaseIn}.At(0.5)},
	}
	for _, c := range cases {
		if got := Interpolate(c.x, in, out, c.opts...); !near(got, c.want) {
			t.Errorf("Interpolate(%v, %v) = %v, want %v", c.x, c.opts, got, c.want)
		}
	}
	if got := Interpolate(5, []float64{1}, []float64{7}); got != 7 {
		t.Errorf("one input = %v, want its output", got)
	}
}

func TestInterpolateColor(t *testing.T) {
	got := InterpolateColor(5, []float64{0, 10}, []core.Color{core.RGB(0x000000), core.RGB(0xfe02fe)})
	if want := core.RGB(0x7f017f); got != want {
		t.Errorf("midpoint = %#x, want %#x", got, want)
	}
	if got := InterpolateColor(-1, []float64{0, 10}, []core.Color{1, 2}); got != 1 {
		t.Errorf("before = %v, want the first color", got)
	}
}

func TestSpring(t *testing.T) {
	configs := map[string]core.SpringConfig{
		"under":    {},
		"critical": {Stiffness: 100, Damping: 20, Mass: 1},
		"over":     {Stiffness: 100, Damping: 40, Mass: 1},
		"velocity": {Velocity: 5},
	}
	for name, c := range configs {
		if got := Spring(0, c); got != 0 {
			t.Errorf("%s: at 0 = %v", name, got)
		}
		if got := Spring(10, c); !near(got, 1) {
			t.Errorf("%s: at rest = %v, want 1", name, got)
		}
		// Its speed at release is the configured velocity.
		h := 1e-6
		if v := Spring(h, c) / h; math.Abs(v-c.Velocity) > 1e-3 {
			t.Errorf("%s: release speed = %v, want %v", name, v, c.Velocity)
		}
	}
	peak := 0.0
	for i := range 200 {
		peak = max(peak, Spring(float64(i)/100, core.SpringConfig{}))
	}
	if peak <= 1 {
		t.Errorf("underdamped spring peaks at %v, want an overshoot", peak)
	}
	// NSGo's sampled spring agrees with the closed form.
	samples := core.SampleSpring(0, 1, core.SpringConfig{})
	for i := 0; i < len(samples); i += 7 {
		if got := Spring(float64(i)/60, core.SpringConfig{}); math.Abs(got-samples[i]) > 0.01 {
			t.Fatalf("at %d/60 s = %v, NSGo samples %v", i, got, samples[i])
		}
	}
}

func TestFrameTime(t *testing.T) {
	c := Timeline{Width: 4, Height: 4, FPS: 30, Duration: lasting(31, 30), Tracks: drawn(func(*core.Drawing, Frame) {})}
	f := c.frame(15)
	if f.Seconds() != 0.5 || f.Progress() != 0.5 || f.Time().Milliseconds() != 500 {
		t.Errorf("frame 15 = %v s, progress %v", f.Seconds(), f.Progress())
	}
	g, ok := f.Shift(10, 20)
	if !ok || g.Index != 5 || g.Count != 20 {
		t.Errorf("Shift(10, 20) = %+v, %v", g, ok)
	}
	if _, ok := f.Shift(16, 0); ok {
		t.Error("a clip starting after the frame shows it")
	}
	if _, ok := f.Shift(0, 15); ok {
		t.Error("a clip ending at the frame shows it")
	}
	if g, ok := f.Shift(5, 0); !ok || g.Count != 26 {
		t.Errorf("Shift to the end = %+v, %v", g, ok)
	}
	l := c.frame(25).Loop(10)
	if l.Index != 5 || l.Count != 10 {
		t.Errorf("Loop(10) of 25 = %+v", l)
	}
	calls := 0
	f.Sequence(0, 10, func(Frame) { calls++ })
	f.Sequence(10, 10, func(g Frame) {
		calls++
		if g.Index != 5 {
			t.Errorf("sequence frame = %d", g.Index)
		}
	})
	if calls != 1 {
		t.Errorf("sequences drawn = %d, want 1", calls)
	}
}

func TestFrameRate(t *testing.T) {
	cases := map[float64][2]int{30: {30, 1}, 29.97: {30000, 1001}, 23.976: {24000, 1001}, 59.94: {60000, 1001}, 12.5: {12500, 1000}}
	for fps, want := range cases {
		if n, d := frameRate(fps); n != want[0] || d != want[1] {
			t.Errorf("frameRate(%v) = %d/%d, want %d/%d", fps, n, d, want[0], want[1])
		}
	}
}

func TestValidate(t *testing.T) {
	draw := func(*core.Drawing, Frame) {}
	bad := []Timeline{
		{Height: 4, Duration: lasting(1), Tracks: drawn(draw)},
		{Width: 4, Height: 4, Tracks: drawn(draw)},
		{Width: 4, Height: 4, Duration: -1},
		{Width: 4, Height: 4, Duration: lasting(1), FPS: -1, Tracks: drawn(draw)},
		{Width: 4, Height: 4, Duration: lasting(1), Scale: math.NaN(), Tracks: drawn(draw)},
	}
	for _, c := range bad {
		if err := c.Validate(); !errors.Is(err, ErrInvalidTimeline) {
			t.Errorf("Validate(%+v) = %v", c, err)
		}
	}
	if err := (Timeline{Width: 4, Height: 4, Duration: lasting(1), Tracks: drawn(draw)}).Validate(); err != nil {
		t.Error(err)
	}
}
