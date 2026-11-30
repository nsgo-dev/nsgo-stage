package motion

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestAudioWAV(t *testing.T) {
	samples := make([]float32, 2*SampleRate)
	for i := range SampleRate {
		samples[2*i], samples[2*i+1] = 0.5, -2
	}
	sound, err := SoundOf(samples, SampleRate, 2)
	if err != nil {
		t.Fatal(err)
	}
	comp := Composition{
		Width: 2, Height: 2, FPS: 10, Frames: 10,
		Draw: func(d *core.Drawing, f Frame) {
			f.Sequence(2, 0, func(f Frame) {
				f.Audio(sound, AudioOptions{Start: 100 * 1e6, VolumeAt: func(f Frame) float64 {
					return f.Interpolate([]float64{0, 4}, []float64{0, 1})
				}})
			})
		},
	}
	path := filepath.Join(t.TempDir(), "track.WAV")
	if err := Audio(context.Background(), comp, path, Options{From: 1}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	n := 9 * SampleRate / 10
	le := binary.LittleEndian
	if len(data) != 44+4*n || string(data[0:4]) != "RIFF" || le.Uint32(data[4:]) != uint32(len(data)-8) ||
		string(data[8:16]) != "WAVEfmt " || le.Uint16(data[20:]) != 1 || le.Uint16(data[22:]) != 2 ||
		le.Uint32(data[24:]) != SampleRate || le.Uint32(data[28:]) != 4*SampleRate || le.Uint16(data[32:]) != 4 ||
		le.Uint16(data[34:]) != 16 || string(data[36:40]) != "data" || le.Uint32(data[40:]) != uint32(4*n) {
		t.Fatalf("header = % x, %d bytes", data[:min(len(data), 44)], len(data))
	}
	sample := func(frame float64, ch int) float64 {
		i := int((frame - 1) * SampleRate / 10)
		return float64(int16(le.Uint16(data[44+4*i+2*ch:]))) / math.MaxInt16
	}
	for _, c := range []struct{ at, left, right float64 }{
		{1.5, 0, 0}, {3, 0.125, -0.5}, {7, 0.5, -1},
	} {
		if l, r := sample(c.at, 0), sample(c.at, 1); math.Abs(l-c.left) > 1e-3 || math.Abs(r-c.right) > 1e-3 {
			t.Errorf("at frame %v: %v, %v, want %v, %v", c.at, l, r, c.left, c.right)
		}
	}
}

func TestAudioSilent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "silent.wav")
	comp := Composition{Width: 2, Height: 2, FPS: 30, Frames: 3, Draw: func(*core.Drawing, Frame) {}}
	if err := Audio(context.Background(), comp, path, Options{}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := 44 + 4*SampleRate/10; len(data) != want {
		t.Fatalf("%d bytes, want %d", len(data), want)
	}
	for _, b := range data[44:] {
		if b != 0 {
			t.Fatal("a silent composition's track is not silent")
		}
	}
}

func TestAudioFails(t *testing.T) {
	dir := t.TempDir()
	comp := Composition{Width: 2, Height: 2, Frames: 3, Draw: func(*core.Drawing, Frame) {}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Audio(ctx, comp, filepath.Join(dir, "a.wav"), Options{}); err != context.Canceled {
		t.Errorf("canceled = %v", err)
	}
	if err := Audio(context.Background(), comp, filepath.Join(dir, "a.flac"), Options{}); err == nil {
		t.Error("Audio wrote a .flac")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("failed tracks left %v", entries)
	}
}

// TestAudioEncodes writes AAC and MP3 tracks through nsgo-media where
// FFmpeg's libraries load, and reads them back.
func TestAudioEncodes(t *testing.T) {
	tone := make([]float32, SampleRate)
	for i := range tone {
		tone[i] = float32(0.5 * math.Sin(2*math.Pi*440*float64(i)/SampleRate))
	}
	sound, err := SoundOf(tone, SampleRate, 1)
	if err != nil {
		t.Fatal(err)
	}
	comp := Composition{
		Width: 2, Height: 2, FPS: 30, Frames: 45,
		Draw: func(d *core.Drawing, f Frame) { f.Audio(sound, AudioOptions{Volume: 1, Loop: true}) },
	}
	dir := t.TempDir()
	for _, c := range []struct{ name, codec string }{{"a.m4a", "aac"}, {"a.aac", "aac"}, {"a.mp3", "mp3"}} {
		path := filepath.Join(dir, c.name)
		err := Audio(context.Background(), comp, path, Options{AudioBitrate: 128_000})
		if err != nil && strings.Contains(err.Error(), "no FFmpeg") {
			t.Skip(err)
		}
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		back, err := OpenSound(path)
		if err != nil {
			t.Fatalf("%s: reading it: %v", c.name, err)
		}
		if d := back.Duration(); d < 1450*time.Millisecond || d > 1600*time.Millisecond {
			t.Errorf("%s: lasts %v, want 1.5 s", c.name, d)
		}
		if peak := slices.Max(back.Waveform(Frame{FPS: 30, Exact: 22}, 100*time.Millisecond, 1)); peak < 0.4 || peak > 0.6 {
			t.Errorf("%s: peak %v, want the tone's 0.5", c.name, peak)
		}
		if _, err := exec.LookPath("ffprobe"); err != nil {
			continue
		}
		out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0",
			"-show_entries", "stream=codec_name,sample_rate,channels", "-of", "csv=p=0", path).Output()
		if err != nil {
			t.Fatalf("%s: ffprobe: %v", c.name, err)
		}
		if got, want := strings.TrimSpace(string(out)), c.codec+",48000,2"; got != want {
			t.Errorf("%s: ffprobe = %q, want %q", c.name, got, want)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 3 {
		t.Errorf("files written: %v", entries)
	}
}
