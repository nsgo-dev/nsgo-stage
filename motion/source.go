package motion

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo/core"
)

// Source is what a clip plays: a Draw, a *Footage, a Photo, a Sound or a
// Timeline. Anything else that makes pictures, as a 3D renderer does, is drawn
// by a Draw.
type Source interface {
	// length is how long it plays, 0 when it has no end.
	length() time.Duration
	// visual reports whether it draws.
	visual() bool
	// drawAt draws it as it shows at f, in the frame f has the size of.
	drawAt(d *core.Drawing, f Frame, fit Fit)
	// sound is what it plays, nil for nothing. It may load it.
	sound() (*audio.Sound, error)
	validate() error
}

// Draw is a source drawn in Go: it draws frame f into d, in points from the top
// left. It must draw the same frame the same way each time, reading time only
// from f, which counts from 0 at the source's start, moved by the clip's In and
// Speed. Its Count reaches to the last frame the clip shows, in a transition
// too.
type Draw func(d *core.Drawing, f Frame)

func (s Draw) length() time.Duration                  { return 0 }
func (s Draw) visual() bool                           { return true }
func (s Draw) drawAt(d *core.Drawing, f Frame, _ Fit) { s(d, f) }
func (s Draw) sound() (*audio.Sound, error)           { return nil, nil }
func (s Draw) validate() error {
	if s == nil {
		return errors.New("Draw is nil")
	}
	return nil
}

// Photo returns a source showing img, which a clip fits to the frame. Load it
// before rendering, and give it its Size when it does not hold Pixels.
func Photo(img core.ImageSource) Source {
	if img.Pixels != nil && img.Version == 0 {
		img.Version = pictureVersion.Add(1)
	}
	return photo{img}
}

type photo struct{ img core.ImageSource }

func (p photo) size() (w, h float32) {
	w, h = float32(p.img.Size.Width), float32(p.img.Size.Height)
	if (w <= 0 || h <= 0) && p.img.Pixels != nil {
		b := p.img.Pixels.Bounds()
		w, h = float32(b.Dx()), float32(b.Dy())
	}
	return w, h
}

func (p photo) length() time.Duration        { return 0 }
func (p photo) visual() bool                 { return true }
func (p photo) sound() (*audio.Sound, error) { return nil, nil }
func (p photo) validate() error {
	if w, h := p.size(); w <= 0 || h <= 0 {
		return errors.New("the photo has no Size")
	}
	return nil
}

func (p photo) drawAt(d *core.Drawing, f Frame, fit Fit) {
	w, h := p.size()
	fitted(d, f, fit, w, h, func(x, y, w, h float32) { d.DrawImageIn(p.img, x, y, w, h) })
}

// Sound returns a source playing s, which draws nothing: music from
// audio.Render, a voice or an effect from audio.OpenSound, or the sound of
// footage cut apart from its pictures. A nil s is silent and
// has no end.
func Sound(s *audio.Sound) Source { return soundSource{s} }

type soundSource struct{ snd *audio.Sound }

func (s soundSource) visual() bool                     { return false }
func (s soundSource) drawAt(*core.Drawing, Frame, Fit) {}
func (s soundSource) sound() (*audio.Sound, error)     { return s.snd, nil }
func (s soundSource) validate() error                  { return nil }
func (s soundSource) length() time.Duration {
	if s.snd == nil {
		return 0
	}
	return s.snd.Duration()
}

func (v *Footage) visual() bool                 { return true }
func (v *Footage) sound() (*audio.Sound, error) { return v.Sound() }
func (v *Footage) length() time.Duration {
	if v == nil {
		return 0
	}
	return v.info.Duration
}
func (v *Footage) validate() error {
	if v == nil {
		return errors.New("the footage is nil")
	}
	return nil
}

func (v *Footage) drawAt(d *core.Drawing, f Frame, fit Fit) {
	w, h := v.Size()
	fitted(d, f, fit, float32(w), float32(h), func(x, y, w, h float32) { f.Footage(d, v, x, y, w, h) })
}

func (c Timeline) length() time.Duration        { return c.end() }
func (c Timeline) visual() bool                 { return true }
func (c Timeline) sound() (*audio.Sound, error) { return c.Sound() }

// drawAt draws the timeline in a clip of another.
func (c Timeline) drawAt(d *core.Drawing, f Frame, fit Fit) {
	size := c.Size()
	g := f
	g.FPS, g.Size, g.Count = c.fps(), size, c.Frames()
	g.Exact = min(whole(f.Exact*g.FPS/f.FPS), float64(g.Count-1))
	g.Index = int(math.Floor(g.Exact + 1e-9))
	w, h := float32(size.Width), float32(size.Height)
	x, y, pw, ph := fit.place(w, h, f.Size)
	if size != f.Size {
		d.Translate(x, y).Scale(pw/w, ph/h)
	}
	d.BeginPath().Rect(0, 0, w, h).Clip()
	if c.Background&0xff != 0 {
		d.Save().SetFillColor(c.Background).FillRect(0, 0, w, h).Restore()
	}
	c.draw(d, g)
}

// fitted calls draw with where a picture of size w, h goes in f's frame, and
// crops what reaches past it.
func fitted(d *core.Drawing, f Frame, fit Fit, w, h float32, draw func(x, y, w, h float32)) {
	x, y, pw, ph := fit.place(w, h, f.Size)
	if fw, fh := float32(f.Size.Width), float32(f.Size.Height); pw > fw+0.01 || ph > fh+0.01 {
		d.BeginPath().Rect(0, 0, fw, fh).Clip()
	}
	draw(x, y, pw, ph)
}

// Sound returns what the timeline sounds like: the sounds of its clips, mixed
// by audio.Mix, or nil when it has none. Video plays it as its sound track, and
// audio.WriteSound writes it alone.
func (c Timeline) Sound() (*audio.Sound, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	end := c.end()
	var parts []audio.Part
	for i, t := range c.Tracks {
		if t.Mute {
			continue
		}
		clips := c.place(t, end)
		for j, p := range clips {
			if p.Mute || p.Freeze || p.length <= 0 {
				continue
			}
			snd, err := p.Source.sound()
			if err != nil {
				return nil, fmt.Errorf("motion: track %d, clip %d: %w", i, j, err)
			}
			if snd == nil {
				continue
			}
			part := p.part(snd)
			if j+1 < len(clips) && clips[j+1].joins {
				enter := clips[j+1].Enter.Duration
				part.Duration += enter - enter/2
				part.FadeOut = enter
			}
			part.Volume = unity(p.Volume) * unity(t.Volume)
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return nil, nil
	}
	return audio.Mix(end, parts...)
}

// part returns the clip's sound in the mix, without the transition into the
// clip after it.
func (p placed) part(snd *audio.Sound) audio.Part {
	speed := p.speed()
	scaled := func(d time.Duration) time.Duration { return time.Duration(math.Round(float64(d) * speed)) }
	lead := time.Duration(0)
	if p.joins {
		lead = p.Enter.Duration / 2
	}
	part := audio.Part{
		Sound: snd, At: p.At - lead, Duration: p.length + lead, Rate: speed, KeepPitch: p.KeepPitch,
		From: p.In - scaled(lead), FadeIn: p.Enter.Duration, FadeOut: p.Exit.Duration,
	}
	span := scaled(p.length)
	if p.Loop {
		part.LoopStart, part.LoopEnd = p.In, p.Source.length()
		span = part.LoopEnd - part.LoopStart
	}
	if p.Speed < 0 {
		part.Rate = -speed
		part.From = p.In + span + scaled(lead)
	}
	return part
}

// unity returns a volume, whose 0 plays at 1.
func unity(v float64) float64 {
	if v == 0 {
		return 1
	}
	return v
}
