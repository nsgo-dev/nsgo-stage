package motion

import (
	"bytes"
	"context"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestProgressElapsed(t *testing.T) {
	old := rasterize
	t.Cleanup(func() { rasterize = old })
	rasterize = func(*core.Drawing, core.Size, float64) (*image.RGBA, error) {
		time.Sleep(10 * time.Millisecond)
		return image.NewRGBA(image.Rect(0, 0, 2, 2)), nil
	}
	var progress []Progress
	err := Frames(context.Background(), opsComp(5), Options{Workers: 1, Progress: func(p Progress) { progress = append(progress, p) }},
		func(int, *image.RGBA) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(progress) != 5 {
		t.Fatalf("progress called %d times", len(progress))
	}
	for i, p := range progress {
		if p.Done != i+1 || p.Total != 5 {
			t.Errorf("progress %d = %+v", i, p)
		}
		if i > 0 && p.Elapsed < progress[i-1].Elapsed {
			t.Errorf("elapsed went back from %v to %v", progress[i-1].Elapsed, p.Elapsed)
		}
	}
	last := progress[len(progress)-1]
	if last.Elapsed < 40*time.Millisecond {
		t.Errorf("five 10ms frames took %v", last.Elapsed)
	}
	if last.Remaining != 0 {
		t.Errorf("remaining at the end = %v", last.Remaining)
	}
	// The estimate covers the frames left.
	if first := progress[0]; first.Remaining < 3*10*time.Millisecond {
		t.Errorf("remaining after one frame = %v", first.Remaining)
	}
}

func TestProgressBar(t *testing.T) {
	var buf bytes.Buffer
	bar := progressBar(&buf, true)
	bar(Progress{Done: 3, Total: 4, Elapsed: 6 * time.Second, Remaining: 2 * time.Second})
	if strings.Contains(buf.String(), "GPU") {
		t.Errorf("a bar of frames the GPU drew mentions it:\n%s", buf.String())
	}
	bar(Progress{Done: 4, Total: 4, Software: 1, Elapsed: 8 * time.Second})
	out := buf.String()
	if got := strings.Count(out, "\r"); got != 2 {
		t.Errorf("lines start with %d carriage returns, want 2", got)
	}
	if !strings.HasSuffix(out, "\n") {
		t.Errorf("completed bar does not end its line:\n%q", out)
	}
	for _, want := range []string{
		"75% 3/4", "0:06.0 elapsed", "0:02.0 left",
		strings.Repeat("█", 22) + strings.Repeat("░", 8),
		"100% 4/4", "0:08.0 elapsed", "1 without GPU",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("progress bar lacks %q:\n%s", want, out)
		}
	}
}

func TestProgressBarLog(t *testing.T) {
	var buf bytes.Buffer
	bar := ProgressBar(&buf)
	// The first update prints, then at most one each 100ms.
	bar(Progress{Done: 1, Total: 8, Elapsed: 20 * time.Millisecond})
	bar(Progress{Done: 2, Total: 8, Elapsed: 120 * time.Millisecond})
	bar(Progress{Done: 3, Total: 8, Elapsed: 180 * time.Millisecond})
	bar(Progress{Done: 4, Total: 8, Elapsed: 220 * time.Millisecond})
	bar(Progress{Done: 8, Total: 8, Elapsed: 240 * time.Millisecond})
	out := buf.String()
	if strings.Contains(out, "\r") {
		t.Errorf("log bar has a carriage return:\n%q", out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("log bar printed %d lines, want 4:\n%s", len(lines), out)
	}
	for _, want := range []string{"12% 1/8", "25% 2/8", "50% 4/8", "100% 8/8"} {
		if !strings.Contains(out, want) {
			t.Errorf("log bar lacks %q:\n%s", want, out)
		}
	}
	// The estimate waits for a second, but the last line has it.
	if strings.Contains(lines[0], "left") {
		t.Errorf("first log line shows the estimate:\n%s", lines[0])
	}
	if !strings.Contains(lines[len(lines)-1], "left") {
		t.Errorf("last log line lacks the estimate:\n%s", lines[len(lines)-1])
	}
	if isTerminal(&buf) {
		t.Error("a buffer is a terminal")
	}
}

func TestClock(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{-time.Second, "0:00.0"},
		{625 * time.Millisecond, "0:00.6"},
		{6 * time.Second, "0:06.0"},
		{59*time.Second + 900*time.Millisecond, "0:59.9"},
		{time.Minute, "1:00"},
		{2*time.Hour + 3*time.Minute + 4*time.Second, "2:03:04"},
	}
	for _, c := range cases {
		if got := clock(c.d); got != c.want {
			t.Errorf("clock(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}
