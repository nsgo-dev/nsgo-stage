package motion

import (
	"errors"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo/core"
)

// recorder is a source that records the frames it draws in seen.
func recorder(seen *[]Frame) Draw {
	return func(_ *core.Drawing, f Frame) { *seen = append(*seen, f) }
}

// sources returns the source frames of the clips a track draws at frame i.
func sources(tl Timeline, seen *[]Frame, i float64) []Frame {
	*seen = nil
	tl.draw(core.NewDrawing(nil), tl.frame(i))
	return *seen
}

func TestTimelineLength(t *testing.T) {
	blank := Draw(func(*core.Drawing, Frame) {})
	tone := Sound(constant(2*time.Second, 0.1))
	for name, c := range map[string]struct {
		tl   Timeline
		want int
	}{
		"the last clip's end": {Timeline{Tracks: []Track{
			{Clips: InOrder(Clip{Source: blank, Duration: time.Second}, Clip{Source: blank, At: time.Second / 2, Duration: time.Second})},
			{Clips: []Clip{{Source: blank}}},
		}}, 75},
		"transitions keep it": {Timeline{Tracks: []Track{{Clips: InOrder(
			Clip{Source: blank, Duration: time.Second},
			Clip{Source: blank, Duration: time.Second, Enter: Transition{Duration: time.Second / 2}})}}}, 60},
		"a source's rest":  {Timeline{Tracks: []Track{{Clips: []Clip{{Source: tone, At: time.Second, In: time.Second, Speed: -2}}}}}, 45},
		"its own":          {Timeline{Duration: time.Second, Tracks: []Track{{Clips: []Clip{{Source: tone}}}}}, 30},
		"another timeline": {Timeline{Tracks: []Track{{Clips: []Clip{{Source: Timeline{Width: 4, Height: 4, FPS: 60, Tracks: drawn(blank), Duration: time.Second}}}}}}, 30},
		"NTSC":             {Timeline{FPS: 29.97, Duration: 10 * time.Second}, 300},
		"nothing":          {Timeline{Tracks: drawn(blank)}, 0},
	} {
		if got := c.tl.Frames(); got != c.want {
			t.Errorf("%s: %d frames, want %d", name, got, c.want)
		}
	}
}

// TestClipFrames checks which frame of its source a clip shows.
func TestClipFrames(t *testing.T) {
	var seen []Frame
	src := recorder(&seen)
	inner := Timeline{Width: 4, Height: 4, FPS: 60, Duration: time.Second, Tracks: drawn(src)}
	type shown struct{ index, count int }
	for name, c := range map[string]struct {
		clip Clip
		want map[int]shown
	}{
		"placed":                 {Clip{Source: src, At: time.Second, Duration: time.Second}, map[int]shown{29: {-1, 0}, 30: {0, 30}, 59: {29, 30}, 60: {-1, 0}}},
		"from In":                {Clip{Source: src, In: time.Second / 3, Duration: time.Second}, map[int]shown{0: {10, 40}, 29: {39, 40}}},
		"faster":                 {Clip{Source: src, Speed: 2, Duration: time.Second}, map[int]shown{0: {0, 60}, 10: {20, 60}}},
		"slower":                 {Clip{Source: src, Speed: 0.5, Duration: time.Second}, map[int]shown{1: {0, 15}, 10: {5, 15}}},
		"backward":               {Clip{Source: src, Speed: -1, In: time.Second, Duration: time.Second}, map[int]shown{0: {59, 60}, 29: {30, 60}}},
		"frozen":                 {Clip{Source: src, Freeze: true, In: time.Second, Duration: time.Second}, map[int]shown{0: {30, 31}, 29: {30, 31}}},
		"a timeline at its rate": {Clip{Source: inner}, map[int]shown{10: {20, 60}, 29: {58, 60}}},
		"a timeline looping":     {Clip{Source: inner, Loop: true, In: time.Second / 2}, map[int]shown{0: {30, 60}, 14: {58, 60}, 15: {30, 60}, 50: {40, 60}}},
		"looping backward":       {Clip{Source: inner, Loop: true, Speed: -1}, map[int]shown{0: {58, 60}, 29: {0, 60}, 30: {58, 60}}},
		"past a timeline's end":  {Clip{Source: inner, Duration: 2 * time.Second}, map[int]shown{45: {59, 60}}},
	} {
		tl := Timeline{Width: 4, Height: 4, Duration: 3 * time.Second, Tracks: []Track{{Clips: []Clip{c.clip}}}}
		if err := tl.Validate(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for i, want := range c.want {
			got := shown{-1, 0}
			if s := sources(tl, &seen, float64(i)); len(s) == 1 {
				got = shown{s[0].Index, s[0].Count}
			}
			if got != want {
				t.Errorf("%s: frame %d shows %d of %d, want %d of %d", name, i, got.index, got.count, want.index, want.count)
			}
		}
	}
}

// TestTransitionFrames checks that a transition is centered on its cut, and
// what the clips on both sides of it show.
func TestTransitionFrames(t *testing.T) {
	var a, b []Frame
	in := Transition{Duration: lasting(10)}
	tl := Timeline{Width: 4, Height: 4, Tracks: []Track{{Clips: InOrder(
		Clip{Source: recorder(&a), Duration: lasting(20), Enter: in},
		Clip{Source: recorder(&b), Duration: lasting(20), In: lasting(3), Enter: in, Exit: in},
	)}}}
	if err := tl.Validate(); err != nil {
		t.Fatal(err)
	}
	if n := tl.Frames(); n != 40 {
		t.Fatalf("%d frames, want 40", n)
	}
	// The second enters 5 frames before the cut at 20, holds its first frame
	// until it has one to show, and is at In on the cut.
	for i, want := range map[int][2]int{0: {0, -1}, 14: {14, -1}, 15: {15, 0}, 17: {17, 0}, 18: {18, 1}, 20: {20, 3}, 24: {24, 7}, 25: {-1, 8}, 39: {-1, 22}} {
		a, b = nil, nil
		tl.draw(core.NewDrawing(nil), tl.frame(float64(i)))
		got := [2]int{-1, -1}
		if len(a) == 1 {
			got[0] = a[0].Index
			if a[0].Count != 25 {
				t.Errorf("the leaving clip counts %d frames, want the 25 it shows", a[0].Count)
			}
		}
		if len(b) == 1 {
			got[1] = b[0].Index
		}
		if got != want {
			t.Errorf("frame %d shows %v, want %v", i, got, want)
		}
	}
	// Progress runs up as a clip enters and back down as one goes to nothing.
	var at []float64
	tl.Tracks[0].Clips[1].Exit.Present = func(_ *core.Drawing, _ core.Size, p float64, _, _ Layer) { at = append(at, p) }
	for _, i := range []float64{30, 35} {
		tl.draw(core.NewDrawing(nil), tl.frame(i))
	}
	if len(at) != 2 || !near(at[0], 1) || !near(at[1], 0.5) {
		t.Errorf("a clip leaves at %v, want 1 and 0.5", at)
	}
}

// TestTransitionsFillClip checks that transitions as long as their clip fit it
// wherever their ends round to.
func TestTransitionsFillClip(t *testing.T) {
	fade := Transition{Duration: time.Second / 4}
	for at := time.Duration(0); at < time.Second; at += 7 * time.Millisecond {
		tl := Timeline{Width: 4, Height: 4, Tracks: []Track{{Clips: []Clip{{
			Source: Draw(func(*core.Drawing, Frame) {}), At: at, Duration: time.Second / 2, Enter: fade, Exit: fade,
		}}}}}
		if err := tl.Validate(); err != nil {
			t.Fatalf("at %v: %v", at, err)
		}
	}
}

func TestTracksInvalid(t *testing.T) {
	src := Draw(func(*core.Drawing, Frame) {})
	sec := time.Second
	tone := Sound(constant(sec, 0.1))
	for want, clips := range map[string][]Clip{
		"Source is nil":         {{Duration: sec}},
		"the footage is nil":    {{Source: (*Footage)(nil), Duration: sec}},
		"before clip 0 ends":    {{Source: src, Duration: sec}, {Source: src, At: sec / 2, Duration: sec}},
		"put it on another":     {{Source: src}, {Source: src, At: sec, Duration: sec}},
		"negative":              {{Source: src, At: -1, Duration: sec}},
		"past the source's end": {{Source: tone, In: sec}},
		"Loop needs":            {{Source: src, Loop: true, Duration: sec}},
		"transitions take":      {{Source: src, Duration: sec, Enter: Transition{Duration: sec}, Exit: Transition{Duration: sec}}},
		"use the Enter":         {{Source: src, Duration: sec, Exit: Transition{Duration: sec / 2}}, {Source: src, At: sec, Duration: sec}},
		"Speed":                 {{Source: src, Duration: sec, Speed: math.NaN()}},
		"Volume":                {{Source: src, Duration: sec, Volume: -1}},
		"no Size":               {{Source: Photo(core.ImageSource{URI: "a.png"}), Duration: sec}},
		"size 0x0":              {{Source: Timeline{}, Duration: sec}},
	} {
		err := Timeline{Width: 4, Height: 4, Tracks: []Track{{Clips: clips}}}.Validate()
		if !errors.Is(err, ErrInvalidTimeline) || !strings.Contains(err.Error(), want) {
			t.Errorf("want an error saying %q, got %v", want, err)
		}
	}
}

// TestClipsDrawn checks the pixels of fitted, styled and nested clips.
func TestClipsDrawn(t *testing.T) {
	needRenderer(t)
	wide := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for i := range 40 * 20 {
		c := color.RGBA{255, 0, 0, 255}
		if i%40 >= 20 {
			c = color.RGBA{0, 255, 0, 255}
		}
		wide.SetRGBA(i%40, i/40, c)
	}
	photo := Photo(core.ImageSource{Pixels: wide})
	red, blue, black := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{0, 0, 0, 255}
	overlapping := Draw(func(d *core.Drawing, f Frame) {
		d.SetFillColor(core.RGB(0x00ff00)).FillRect(0, 0, 40, 40)
		d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 40, 40)
	})
	nested := Timeline{Width: 80, Height: 80, Scale: 2, Duration: time.Second, Tracks: drawn(func(d *core.Drawing, f Frame) {
		d.SetFillColor(core.RGB(0x0000ff)).FillRect(-100, 0, 120, 40)
	})}
	for name, c := range map[string]struct {
		track Track
		want  map[image.Point]color.RGBA
	}{
		"contained": {Track{Clips: []Clip{{Source: photo}}},
			map[image.Point]color.RGBA{{10, 20}: red, {10, 5}: black, {10, 35}: black}},
		"covering": {Track{Clips: []Clip{{Source: photo, Fit: FitCover}}},
			map[image.Point]color.RGBA{{10, 3}: red, {30, 37}: {0, 255, 0, 255}}},
		"stretched": {Track{Clips: []Clip{{Source: photo, Fit: FitStretch}}},
			map[image.Point]color.RGBA{{10, 3}: red, {10, 37}: red}},
		"cropped and small": {Track{Clips: []Clip{{Source: photo, Fit: FitCover, Style: func(_ Frame, s *Style) { s.Scale = 0.5 }}}},
			map[image.Point]color.RGBA{{15, 20}: red, {5, 20}: black}},
		"faded as one": {Track{Clips: []Clip{{Source: overlapping}}, Style: func(_ Frame, s *Style) { s.Alpha = 0.5 }},
			map[image.Point]color.RGBA{{20, 20}: {128, 0, 0, 255}}},
		"moved": {Track{Clips: []Clip{{Source: overlapping, Style: func(f Frame, s *Style) { s.X = 20 + float32(f.Index) }}}},
			map[image.Point]color.RGBA{{10, 20}: black, {30, 20}: red}},
		"nested": {Track{Clips: []Clip{{Source: nested, Style: func(_ Frame, s *Style) { s.X = 10 }}}},
			map[image.Point]color.RGBA{{5, 20}: black, {15, 20}: blue, {35, 20}: black}},
		"entering from nothing": {Track{Clips: []Clip{{Source: overlapping, Duration: lasting(10), Enter: Transition{Duration: lasting(10)}}}},
			map[image.Point]color.RGBA{{20, 20}: {0, 0, 0, 255}}},
	} {
		tl := Timeline{Width: 40, Height: 40, Duration: lasting(10), Tracks: []Track{c.track}}
		img, err := Still(tl, 0, Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for p, want := range c.want {
			got := at(img, p.X, p.Y)
			if !near8(got.R, want.R) || !near8(got.G, want.G) || !near8(got.B, want.B) {
				t.Errorf("%s: %v is %v, want %v", name, p, got, want)
			}
		}
	}
	// Going to nothing, a clip fades as it came.
	tl := Timeline{Width: 40, Height: 40, Tracks: []Track{{Clips: []Clip{{Source: overlapping, Duration: lasting(20), Exit: Transition{Duration: lasting(10)}}}}}}
	for i, want := range map[int]uint8{9: 255, 15: 128} {
		img, err := Still(tl, i, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got := at(img, 20, 20); !near8(got.R, want) || got.G > 4 {
			t.Errorf("leaving at frame %d: %v, want red %d", i, got, want)
		}
	}
}

// constant is a sound of value for d.
func constant(d time.Duration, value float32) *audio.Sound {
	samples := make([]float32, int(d.Seconds()*audio.SampleRate))
	for i := range samples {
		samples[i] = value
	}
	s, err := audio.SoundOf(samples, audio.SampleRate, 1)
	if err != nil {
		panic(err)
	}
	return s
}

func TestTimelineSound(t *testing.T) {
	sec := time.Second
	quiet, loud := Sound(constant(4*sec, 0.1)), Sound(constant(4*sec, 0.4))
	tl := Timeline{Width: 4, Height: 4, Tracks: []Track{
		{Clips: InOrder(Clip{Source: quiet, Duration: sec, In: sec}, Clip{Source: loud, In: sec, Duration: 2 * sec, Enter: Transition{Duration: sec}, Exit: Transition{Duration: sec / 2}})},
		{Volume: 0.5, Clips: []Clip{{Source: quiet, At: 2 * sec, Duration: sec / 2, Volume: 2}}},
		{Mute: true, Clips: []Clip{{Source: loud}}},
		{Clips: []Clip{{Source: loud, Mute: true}}},
		{Clips: []Clip{{Source: loud, Freeze: true}}},
		// A timeline plays its own sounds, moved with the clip.
		{Clips: []Clip{{At: 5 * sec, Duration: sec, In: sec / 2, Source: Timeline{Width: 4, Height: 4, Tracks: []Track{{Clips: []Clip{{Source: quiet, At: sec, Duration: sec}}}}}}}},
	}}
	tl.Duration = 6 * sec
	snd, err := tl.Sound()
	if err != nil {
		t.Fatal(err)
	}
	if snd.Duration() != 6*sec {
		t.Errorf("lasts %v", snd.Duration())
	}
	half := math.Sqrt2 / 2
	for at, want := range map[time.Duration]float64{
		sec / 4:                 0.1,
		sec:                     0.1*half + 0.4*half, // the middle of the transition
		1750 * time.Millisecond: 0.4,
		2250 * time.Millisecond: 0.5,
		2750 * time.Millisecond: 0.4 * half,
		4 * sec:                 0,
		5250 * time.Millisecond: 0,
		5750 * time.Millisecond: 0.1,
	} {
		if got := float64(snd.Samples()[2*int(at.Seconds()*audio.SampleRate)]); math.Abs(got-want) > 1e-3 {
			t.Errorf("at %v: %v, want %v", at, got, want)
		}
	}
	if snd, err := (Timeline{Width: 4, Height: 4, Duration: sec, Tracks: []Track{{Clips: []Clip{{Source: Sound(nil)}}}}}).Sound(); snd != nil || err != nil {
		t.Errorf("a silent timeline sounds: %v, %v", snd, err)
	}
}

func TestKeepPitch(t *testing.T) {
	sec := time.Second
	samples := make([]float32, 2*audio.SampleRate)
	for i := range samples {
		samples[i] = float32(0.5 * math.Sin(2*math.Pi*200*float64(i)/audio.SampleRate))
	}
	tone, err := audio.SoundOf(samples, audio.SampleRate, 1)
	if err != nil {
		t.Fatal(err)
	}
	for keep, want := range map[bool]int{false: 400, true: 200} {
		for _, speed := range []float64{2, -2} {
			snd, err := Timeline{Width: 4, Height: 4, Tracks: []Track{{Clips: []Clip{{Source: Sound(tone), Speed: speed, KeepPitch: keep}}}}}.Sound()
			if err != nil {
				t.Fatal(err)
			}
			if snd.Duration() != sec {
				t.Errorf("at speed %v it lasts %v", speed, snd.Duration())
			}
			waves, s := 0, snd.Samples()
			for i := 2; i < len(s); i += 2 {
				if s[i-2] < 0 && s[i] >= 0 {
					waves++
				}
			}
			if waves < want-4 || waves > want+4 {
				t.Errorf("KeepPitch %v at speed %v: %d Hz, want %d", keep, speed, waves, want)
			}
		}
	}
}
