package motion

import (
	"context"
	"errors"
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-media/mediafile"
	"github.com/nsgo-dev/nsgo/core"
)

// fakeVideo records what Video gives its writer, and writes the frame
// count to the path on Close only, as mediafile does.
type fakeVideo struct {
	path    string
	cfg     mediafile.VideoConfig
	frames  []image.Image
	audio   []int // samples written after each frame
	fail    error
	aborted bool
}

func (w *fakeVideo) WriteVideo(img image.Image) error {
	w.frames = append(w.frames, img)
	return w.fail
}

func (w *fakeVideo) WriteAudio(samples []float32) error {
	w.audio = append(w.audio, len(samples))
	return nil
}

func (w *fakeVideo) Close() error {
	return os.WriteFile(w.path, []byte(strings.Repeat("f", len(w.frames))), 0o644)
}

func (w *fakeVideo) Abort() error { w.aborted = true; return nil }

func useFakeVideo(t *testing.T, fail error) *fakeVideo {
	t.Helper()
	fakeRasterizer(t)
	w := &fakeVideo{fail: fail}
	old := openVideo
	t.Cleanup(func() { openVideo = old })
	openVideo = func(path string, cfg mediafile.VideoConfig) (videoWriter, error) {
		w.path, w.cfg = path, cfg
		return w, nil
	}
	return w
}

func TestVideo(t *testing.T) {
	w := useFakeVideo(t, nil)
	path := filepath.Join(t.TempDir(), "clip.mov")
	comp := opsComp(12)
	comp.FPS = 29.97
	if err := Video(context.Background(), comp, path, Options{Codec: ProRes4444, Bitrate: 1e6}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || len(data) != 12 {
		t.Fatalf("video = %q, %v", data, err)
	}
	v := w.cfg.Video
	if v.Codec != mediafile.ProRes4444 || v.RateNum != 30000 || v.RateDen != 1001 || !v.Alpha || v.Bitrate != 1e6 || w.cfg.Audio != nil {
		t.Errorf("config = %+v", w.cfg)
	}
	if len(w.audio) != 0 {
		t.Errorf("a silent video wrote audio %v", w.audio)
	}
}

func TestVideoCodecs(t *testing.T) {
	w := useFakeVideo(t, nil)
	comp := opsComp(1)
	comp.Transparent = true
	cases := []struct {
		path  string
		codec Codec
		want  string
		alpha bool
	}{
		{"a.mp4", "", mediafile.H264, false},
		{"a.WEBM", "", mediafile.VP9, true},
		{"a.mov", ProRes, mediafile.ProRes, false},
		{"a.mov", HEVC, mediafile.HEVC, false},
	}
	for _, c := range cases {
		if err := Video(context.Background(), comp, filepath.Join(t.TempDir(), c.path), Options{Codec: c.codec}); err != nil {
			t.Fatal(err)
		}
		if v := w.cfg.Video; v.Codec != c.want || v.Alpha != c.alpha {
			t.Errorf("%s %s: codec %s alpha %v", c.path, c.codec, v.Codec, v.Alpha)
		}
	}
}

func TestVideoAborts(t *testing.T) {
	dir := t.TempDir()
	fail := errors.New("disk full")
	w := useFakeVideo(t, fail)
	if err := Video(context.Background(), opsComp(5), filepath.Join(dir, "a.mp4"), Options{}); !errors.Is(err, fail) {
		t.Errorf("err = %v", err)
	}
	if !w.aborted {
		t.Error("failed writer not aborted")
	}
	w.fail, w.aborted = nil, false
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	comp := opsComp(50)
	comp.Draw = func(d *core.Drawing, f Frame) {
		// Cancel while the frames render, after the sound pass.
		if n++; n == 60 {
			cancel()
		}
	}
	if err := Video(ctx, comp, filepath.Join(dir, "b.mp4"), Options{}); !errors.Is(err, context.Canceled) || !w.aborted {
		t.Errorf("canceled: err = %v, aborted %v", err, w.aborted)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("files left: %v", entries)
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
	if a := w.cfg.Audio; a == nil || a.SampleRate != SampleRate || a.Channels != 2 {
		t.Fatalf("audio = %+v", a)
	}
	frame := SampleRate / 10
	if len(w.audio) != 25 || w.audio[0] != 2*frame {
		t.Fatalf("audio written per frame = %v, want 25 of %d", w.audio, 2*frame)
	}
	track := comp.soundTrack(5, 30)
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
	cues.add(0, cue{cueKey: newCueKey(sound, 0, AudioOptions{Loop: true}), volume: 1})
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

// TestVideoEncodes writes real files through nsgo-media where FFmpeg's
// libraries load, and reads them back.
func TestVideoEncodes(t *testing.T) {
	needRenderer(t)
	tone := make([]float32, SampleRate)
	for i := range tone {
		tone[i] = float32(0.3 * math.Sin(2*math.Pi*440*float64(i)/SampleRate))
	}
	sound, err := SoundOf(tone, SampleRate, 1)
	if err != nil {
		t.Fatal(err)
	}
	comp := Composition{
		Width: 320, Height: 180, FPS: 30, Frames: 45, Scale: 2,
		Background: core.RGB(0x202830),
		Draw: func(d *core.Drawing, f Frame) {
			x := f.Interpolate([]float64{0, 44}, []float64{0, 140})
			d.SetFillColor(core.RGB(0xf0b040)).FillRect(float32(x), 30, 20, 20)
			f.Audio(sound, AudioOptions{Volume: 1, Loop: true})
		},
	}
	dir := t.TempDir()
	for _, c := range []struct {
		name  string
		codec Codec
	}{{"a.mp4", H264}, {"a.mov", ProRes4444}, {"a.webm", VP9}} {
		path := filepath.Join(dir, c.name)
		err := Video(context.Background(), comp, path, Options{Codec: c.codec})
		if err != nil && strings.Contains(err.Error(), "no FFmpeg") {
			t.Skip(err)
		}
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		back, err := OpenSound(path)
		if err != nil {
			t.Fatalf("%s: reading its sound: %v", c.name, err)
		}
		if d := back.Duration(); d < 1400*time.Millisecond || d > 1600*time.Millisecond {
			t.Errorf("%s: sound lasts %v, want 1.5 s", c.name, d)
		}
		if _, err := exec.LookPath("ffprobe"); err != nil {
			continue
		}
		out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-count_frames",
			"-show_entries", "stream=codec_name,nb_read_frames,width,height", "-of", "csv=p=0", path).Output()
		if err != nil {
			t.Fatalf("%s: ffprobe: %v", c.name, err)
		}
		fields := strings.Split(strings.TrimSpace(string(out)), ",")
		if len(fields) != 4 || fields[1] != "320" || fields[2] != "180" {
			t.Errorf("%s: ffprobe = %q", c.name, out)
		} else if n, _ := strconv.Atoi(fields[3]); n != 45 {
			t.Errorf("%s: %d frames, want 45", c.name, n)
		}
	}
}
