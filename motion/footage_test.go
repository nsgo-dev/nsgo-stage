package motion

import (
	"context"
	"image/color"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo/core"
)

// clipColors are the colors of a test clip's seconds.
var clipColors = []core.Color{core.RGB(0xff0000), core.RGB(0x00ff00), core.RGB(0x0000ff)}

// testFootage encodes a three-second clip at 10 FPS, one color a second,
// and opens it.
func testFootage(t *testing.T) *Footage {
	t.Helper()
	c, err := OpenFootage(clipFile(t, false))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// clipFile encodes testFootage's clip, with a tone when sound is set, and
// returns its path.
func clipFile(t *testing.T, sound bool) string {
	t.Helper()
	needRenderer(t)
	src := Timeline{
		Width: 64, Height: 32, FPS: 10, Duration: lasting(30, 10),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
			d.SetFillColor(clipColors[f.Index/10]).FillRect(0, 0, 64, 32)
		}),
	}
	if sound {
		samples := make([]float32, 3*audio.SampleRate)
		for i := range samples {
			samples[i] = float32(0.5 * math.Sin(2*math.Pi*440*float64(i)/audio.SampleRate))
		}
		snd, err := audio.SoundOf(samples, audio.SampleRate, 1)
		if err != nil {
			t.Fatal(err)
		}
		src.Tracks = append(src.Tracks, Track{Clips: []Clip{{Source: Sound(snd)}}})
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	err := Video(context.Background(), src, path, Options{Quality: 95})
	if err != nil && strings.Contains(err.Error(), "no FFmpeg") {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// nearColor reports whether c is within a lossy codec's error of want.
func nearColor(c color.RGBA, want core.Color) bool {
	r, g, b := uint8(want>>24), uint8(want>>16), uint8(want>>8)
	d := func(a, b uint8) bool { return math.Abs(float64(a)-float64(b)) <= 24 }
	return d(c.R, r) && d(c.G, g) && d(c.B, b) && c.A == 255
}

func TestFootagePictures(t *testing.T) {
	clip := testFootage(t)
	if w, h := clip.Size(); w != 64 || h != 32 {
		t.Fatalf("size = %dx%d", w, h)
	}
	tl := Timeline{
		Width: 32, Height: 16, FPS: 10, Duration: lasting(100, 10),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
			// Frames 40 on show the clip from its second second, looping.
			f.Sequence(40, 0, func(f Frame) {
				f.Footage(d, clip, 0, 0, 32, 16, FootageOptions{Start: time.Second, Loop: true})
			})
		}),
	}
	for _, c := range []struct {
		frame int
		want  core.Color
	}{
		{30, core.RGB(0)}, // before the clip
		{45, clipColors[1]},
		{55, clipColors[2]},
		{65, clipColors[1]}, // looped back to Start
		{41, clipColors[1]}, // backward, after the reads ahead
	} {
		img, err := Still(tl, c.frame, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got := at(img, 16, 8); !nearColor(got, c.want) {
			t.Errorf("frame %d = %v, want %08x", c.frame, got, uint32(c.want))
		}
	}
	blurred := tl
	blurred.MotionBlur = MotionBlur{Samples: 4}
	if _, err := Still(blurred, 50, Options{}); err != nil {
		t.Fatal(err)
	}
}

// TestFootageSound reads a clip's sound through music, as a Sheet plays it.
func TestFootageSound(t *testing.T) {
	path := clipFile(t, true)
	sound, err := audio.OpenSound(path)
	if err != nil {
		t.Fatal(err)
	}
	if d := sound.Duration(); d < 2900*time.Millisecond || d > 3100*time.Millisecond {
		t.Errorf("lasts %v, want 3s", d)
	}
	if p := sound.Waveform(1500*time.Millisecond, 100*time.Millisecond, 1)[0]; p < 0.4 || p > 0.6 {
		t.Errorf("peak %v, want 0.5", p)
	}
}

// TestFootageClips cuts, turns round and nests footage on a track, its sound
// with it.
func TestFootageClips(t *testing.T) {
	v, err := OpenFootage(clipFile(t, true))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	sec := time.Second
	tl := Timeline{Width: 32, Height: 16, FPS: 10, Tracks: []Track{{Clips: InOrder(
		Clip{Source: v, In: 2 * sec, Duration: sec / 2},
		Clip{Source: v, Speed: -1},
		Clip{Source: v, In: sec, Duration: sec, Mute: true},
		Clip{Source: v, In: sec, Freeze: true, Duration: sec},
	)}}}
	if n := tl.Frames(); n != 55 {
		t.Fatalf("%d frames, want 55", n)
	}
	for frame, want := range map[int]core.Color{
		2: clipColors[2], 5: clipColors[2], 20: clipColors[1], 34: clipColors[0], 40: clipColors[1], 54: clipColors[1],
	} {
		img, err := Still(tl, frame, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got := at(img, 16, 8); !nearColor(got, want) {
			t.Errorf("frame %d = %v, want %08x", frame, got, uint32(want))
		}
	}
	snd, err := tl.Sound()
	if err != nil {
		t.Fatal(err)
	}
	for at, want := range map[time.Duration]float64{sec / 4: 0.5, 2 * sec: 0.5, 4 * sec: 0, 5 * sec: 0} {
		if got := snd.Waveform(at, 100*time.Millisecond, 1)[0]; math.Abs(got-want) > 0.1 {
			t.Errorf("at %v peaks at %v, want %v", at, got, want)
		}
	}
	// A file without a sound is silent, not an error.
	if snd, err := testFootage(t).Sound(); snd != nil || err != nil {
		t.Errorf("silent footage sounds: %v, %v", snd, err)
	}
}

func TestFootageFailsTheRender(t *testing.T) {
	clip := testFootage(t)
	clip.Close()
	tl := Timeline{
		Width: 2, Height: 2, FPS: 10, Duration: lasting(2, 10),
		Tracks: drawn(func(d *core.Drawing, f Frame) { f.Footage(d, clip, 0, 0, 2, 2) }),
	}
	if _, err := Still(tl, 0, Options{}); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Errorf("a closed clip rendered: %v", err)
	}
}
