package motion

import (
	"context"
	"image/color"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// clipColors are the colors of a test clip's seconds.
var clipColors = []core.Color{core.RGB(0xff0000), core.RGB(0x00ff00), core.RGB(0x0000ff)}

// testClip encodes a three-second clip at 10 FPS, one color a second,
// with a tone when sound is set, and opens it.
func testClip(t *testing.T, sound bool) *Clip {
	t.Helper()
	needRenderer(t)
	var tone *Sound
	if sound {
		samples := make([]float32, 3*SampleRate)
		for i := range samples {
			samples[i] = float32(0.5 * math.Sin(2*math.Pi*440*float64(i)/SampleRate))
		}
		tone, _ = SoundOf(samples, SampleRate, 1)
	}
	src := Composition{
		Width: 64, Height: 32, FPS: 10, Frames: 30,
		Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(clipColors[f.Index/10]).FillRect(0, 0, 64, 32)
			f.Audio(tone)
		},
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	err := Video(context.Background(), src, path, Options{Quality: 95})
	if err != nil && strings.Contains(err.Error(), "no FFmpeg") {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	c, err := OpenClip(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// nearColor reports whether c is within a lossy codec's error of want.
func nearColor(c color.RGBA, want core.Color) bool {
	r, g, b := uint8(want>>24), uint8(want>>16), uint8(want>>8)
	d := func(a, b uint8) bool { return math.Abs(float64(a)-float64(b)) <= 24 }
	return d(c.R, r) && d(c.G, g) && d(c.B, b) && c.A == 255
}

func TestClipPictures(t *testing.T) {
	clip := testClip(t, false)
	if w, h := clip.Size(); w != 64 || h != 32 {
		t.Fatalf("size = %dx%d", w, h)
	}
	if clip.Sound() != nil {
		t.Error("a silent clip has a sound")
	}
	comp := Composition{
		Width: 32, Height: 16, FPS: 10, Frames: 100,
		Draw: func(d *core.Drawing, f Frame) {
			// Frames 40 on show the clip from its second second, looping.
			f.Sequence(40, 0, func(f Frame) {
				f.Clip(d, clip, 0, 0, 32, 16, ClipOptions{Start: time.Second, Loop: true})
			})
		},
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
		img, err := Still(comp, c.frame, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got := at(img, 16, 8); !nearColor(got, c.want) {
			t.Errorf("frame %d = %v, want %08x", c.frame, got, uint32(c.want))
		}
	}
	blurred := comp
	blurred.MotionBlur = MotionBlur{Samples: 4}
	if _, err := Still(blurred, 50, Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestClipSound(t *testing.T) {
	clip := testClip(t, true)
	if clip.Sound() == nil {
		t.Fatal("the clip has no sound")
	}
	comp := Composition{
		Width: 2, Height: 2, FPS: 10, Frames: 20,
		Draw: func(d *core.Drawing, f Frame) {
			f.Sequence(10, 0, func(f Frame) { f.Clip(d, clip, 0, 0, 2, 2) })
		},
	}
	track := comp.soundTrack(0, 20)
	peak := func(from, to int) (p float32) {
		for _, v := range track[2*sampleAt(from, 10) : 2*sampleAt(to, 10)] {
			p = max(p, float32(math.Abs(float64(v))))
		}
		return p
	}
	if p := peak(0, 10); p != 0 {
		t.Errorf("before the clip, peak %v", p)
	}
	if p := peak(11, 20); p < 0.4 || p > 0.6 {
		t.Errorf("during the clip, peak %v, want 0.5", p)
	}
}

func TestClipFailsTheRender(t *testing.T) {
	clip := testClip(t, false)
	clip.Close()
	comp := Composition{
		Width: 2, Height: 2, FPS: 10, Frames: 2,
		Draw: func(d *core.Drawing, f Frame) { f.Clip(d, clip, 0, 0, 2, 2) },
	}
	if _, err := Still(comp, 0, Options{}); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Errorf("a closed clip rendered: %v", err)
	}
}
