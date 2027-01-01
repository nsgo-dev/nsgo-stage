package motion

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestPlayer(t *testing.T) {
	var seen []int
	tl := Timeline{
		Width: 200, Height: 100, FPS: 10, Duration: lasting(20, 10),
		Tracks: drawn(func(d *core.Drawing, f Frame) { seen = append(seen, f.Index) }),
	}
	var p *Player
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p = NewPlayer(cx, tl)
		c := p.Canvas()
		c.TestID = "preview"
		c.Class = "w-[400px] h-[400px]"
		return c
	})
	app.Advance(0)
	if len(seen) == 0 || seen[len(seen)-1] != 0 {
		t.Fatalf("drawn = %v, want frame 0", seen)
	}
	if v := app.Find("preview"); v.Drawing == nil || len(v.Drawing.Ops) == 0 {
		t.Fatal("preview drew nothing")
	}

	p.Seek(7)
	app.Advance(0)
	if p.Frame() != 7 || seen[len(seen)-1] != 7 {
		t.Fatalf("after Seek(7): frame %d, drawn %v", p.Frame(), seen)
	}

	p.Play()
	app.Advance(550 * time.Millisecond)
	if !p.Playing() || p.Frame() < 11 || p.Frame() > 13 {
		t.Fatalf("playing 0.55 s from 7 shows frame %d", p.Frame())
	}
	// It goes round at the end.
	app.Advance(time.Second)
	if f := p.Frame(); f < 1 || f > 3 {
		t.Fatalf("1.55 s from 7 shows frame %d, want about 2", f)
	}
	p.Pause()
	f := p.Frame()
	app.Advance(time.Second)
	if p.Playing() || p.Frame() != f {
		t.Fatalf("paused player moved from %d to %d", f, p.Frame())
	}
}
