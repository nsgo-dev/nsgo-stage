package motion

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// fakeVideo records what Video gives its writer and writes the frame
// count into the file at cfg.Path.
type fakeVideo struct {
	cfg     videoConfig
	frames  []image.Image
	fail    error
	aborted bool
}

func (w *fakeVideo) WriteFrame(img image.Image) error {
	w.frames = append(w.frames, img)
	return w.fail
}

func (w *fakeVideo) Close() error {
	return os.WriteFile(w.cfg.Path, []byte(strings.Repeat("f", len(w.frames))), 0o644)
}

func (w *fakeVideo) Abort() { w.aborted = true }

func useFakeVideo(t *testing.T, fail error) *fakeVideo {
	t.Helper()
	fakeRasterizer(t)
	w := &fakeVideo{fail: fail}
	old := openVideo
	t.Cleanup(func() { openVideo = old })
	openVideo = func(cfg videoConfig) (videoWriter, error) {
		if _, err := os.Stat(cfg.Path); err != nil {
			t.Errorf("temporary file %s: %v", cfg.Path, err)
		}
		w.cfg = cfg
		return w, nil
	}
	return w
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestVideo(t *testing.T) {
	w := useFakeVideo(t, nil)
	dir := t.TempDir()
	path := filepath.Join(dir, "clip.mov")
	comp := opsComp(12)
	comp.FPS = 29.97
	if err := Video(context.Background(), comp, path, Options{Codec: ProRes4444, Bitrate: 1e6}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || len(data) != 12 {
		t.Fatalf("video = %q, %v", data, err)
	}
	if names := dirNames(t, dir); len(names) != 1 {
		t.Errorf("files left = %v", names)
	}
	if !strings.HasSuffix(w.cfg.Path, ".mov") || filepath.Dir(w.cfg.Path) != dir {
		t.Errorf("temporary path = %s", w.cfg.Path)
	}
	c := w.cfg
	if c.Container != mov || c.Codec != ProRes4444 || c.RateNum != 30000 || c.RateDen != 1001 || !c.Alpha || c.Audio != nil {
		t.Errorf("config = %+v", c)
	}
	if _, ok := w.frames[0].(*image.NRGBA); !ok {
		t.Errorf("an alpha codec got %T frames", w.frames[0])
	}
}

func TestVideoRemovesPartialFiles(t *testing.T) {
	dir := t.TempDir()
	fail := errors.New("disk full")
	w := useFakeVideo(t, fail)
	if err := Video(context.Background(), opsComp(5), filepath.Join(dir, "a.mp4"), Options{}); !errors.Is(err, fail) {
		t.Errorf("err = %v", err)
	}
	if !w.aborted {
		t.Error("failed writer not aborted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w.fail = nil
	if err := Video(ctx, opsComp(5), filepath.Join(dir, "b.mp4"), Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled err = %v", err)
	}
	if names := dirNames(t, dir); len(names) != 0 {
		t.Errorf("files left = %v", names)
	}
}

func TestVideoWithoutWriter(t *testing.T) {
	fakeRasterizer(t)
	dir := t.TempDir()
	if err := Video(context.Background(), opsComp(2), filepath.Join(dir, "a.mp4"), Options{}); !errors.Is(err, ErrNoVideoWriter) {
		t.Errorf("err = %v", err)
	}
	if names := dirNames(t, dir); len(names) != 0 {
		t.Errorf("files left = %v", names)
	}
}

func TestVideoConfig(t *testing.T) {
	comp := opsComp(2)
	comp.Width, comp.Height = 4, 4
	cases := []struct {
		path  string
		codec Codec
		want  Codec
		ok    bool
	}{
		{"a.mp4", "", H264, true},
		{"a.M4V", HEVC, HEVC, true},
		{"a.webm", "", VP9, true},
		{"a.mov", ProRes, ProRes, true},
		{"a.mp4", ProRes, "", false},
		{"a.webm", H264, "", false},
		{"a.avi", "", "", false},
	}
	for _, c := range cases {
		cfg, err := videoConfigFor(comp, c.path, Options{Codec: c.codec})
		if (err == nil) != c.ok || cfg.Codec != c.want {
			t.Errorf("%s %s = %s, %v", c.path, c.codec, cfg.Codec, err)
		}
	}
	comp.Width = 5
	if _, err := videoConfigFor(comp, "a.mp4", Options{}); err == nil {
		t.Error("an odd H.264 size passed")
	}
	if _, err := videoConfigFor(comp, "a.mov", Options{Codec: ProRes}); err != nil {
		t.Errorf("odd ProRes: %v", err)
	}
	comp.Transparent = true
	if cfg, _ := videoConfigFor(comp, "a.mov", Options{Codec: ProRes}); cfg.Alpha {
		t.Error("ProRes 422 keeps alpha")
	}
}

func TestVideoSound(t *testing.T) {
	w := useFakeVideo(t, nil)
	// One second of a constant 0.5 at 8 kHz in one channel.
	samples := make([]float32, 8000)
	for i := range samples {
		samples[i] = 0.5
	}
	sound, err := SoundOf(samples, 8000, 1)
	if err != nil {
		t.Fatal(err)
	}
	if sound.Duration() != time.Second {
		t.Fatalf("duration = %v", sound.Duration())
	}
	comp := Composition{
		Width: 2, Height: 2, FPS: 10, Frames: 30,
		Draw: func(d *core.Drawing, f Frame) {
			// Heard from frame 10 for 5 frames, fading in over the first.
			f.Sequence(10, 5, func(f Frame) {
				f.Audio(sound, AudioOptions{Volume: f.Interpolate([]float64{0, 1}, []float64{0, 1})})
			})
		},
	}
	if err := Video(context.Background(), comp, filepath.Join(t.TempDir(), "a.mp4"), Options{From: 5}); err != nil {
		t.Fatal(err)
	}
	track := w.cfg.Audio
	frame := SampleRate / 10
	if len(track) != 2*25*frame {
		t.Fatalf("track has %d samples, want %d", len(track), 2*25*frame)
	}
	left := func(frameFrom5 int, within float64) float32 {
		return track[2*(frameFrom5*frame+int(within*float64(frame)))]
	}
	if v := left(4, 0.5); v != 0 {
		t.Errorf("before the sequence = %v", v)
	}
	if v := left(5, 0.5); v < 0.24 || v > 0.26 {
		t.Errorf("halfway into the fade = %v, want 0.25", v)
	}
	if v := left(7, 0.5); v != 0.5 {
		t.Errorf("in the sequence = %v, want 0.5", v)
	}
	if v := left(10, 0.1); v != 0 {
		t.Errorf("after the sequence = %v", v)
	}
}

func TestSoundLoops(t *testing.T) {
	sound, _ := SoundOf([]float32{1, 1, 2, 2}, SampleRate, 2)
	var cues cueSheet
	cues.add(0, cue{sound: sound, loop: true, volume: 1})
	track := cues.mix(0, 1, SampleRate/4)
	want := []float32{1, 1, 2, 2, 1, 1, 2, 2}
	for i, v := range want {
		if track[i] != v {
			t.Fatalf("looped track = %v, want %v", track, want)
		}
	}
	if _, err := SoundOf([]float32{1, 2, 3}, SampleRate, 2); err == nil {
		t.Error("a partial frame passed")
	}
}

func TestStraight(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	copy(img.Pix, []uint8{64, 0, 128, 128})
	if got := straight(img).Pix; got[0] != 128 || got[2] != 255 || got[3] != 128 {
		t.Errorf("straight = %v", got)
	}
}
