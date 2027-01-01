package motion

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// Track is clips played one at a time, each drawn over the tracks before it
// and heard with all of them.
type Track struct {
	// Clips are in the order they play and may leave gaps, but not overlap:
	// what plays at the same time goes on tracks of its own. InOrder places
	// clips end to end.
	Clips []Clip
	// Style, when set, changes how the whole track is drawn. It gets the
	// timeline's frame, and is called for every frame, as a source draws it.
	Style func(f Frame, s *Style)
	// Volume multiplies the track's sound; 0 plays at 1. Mute silences it.
	Volume float64
	Mute   bool
}

// Clip is a stretch of a source placed on a track: its pictures and its sound,
// which stay together however the clip is cut, moved or sped up.
//
// Pictures start and end on the frames nearest to the clip's times, and its
// sound on the samples nearest to them.
type Clip struct {
	// Source is what plays: a Draw, a *Footage, a Photo, a Sound or a
	// Timeline.
	Source Source
	// At is when the clip starts on the timeline.
	At time.Duration
	// Duration is how long it plays there. 0 plays the source from In to its
	// end, and up to the timeline's end when it has none, as a Draw and a
	// Photo do not, or when it loops or freezes. Past its source's end a clip
	// holds the last picture, silent.
	Duration time.Duration
	// In is where in the source the clip starts.
	In time.Duration
	// Speed is how fast the source plays: 2 is twice as fast, its sound an
	// octave higher unless KeepPitch is set. Below 0 it plays the same stretch
	// backward; 0 plays at 1.
	Speed float64
	// KeepPitch keeps the sound's own pitch at any Speed, for a voice. It
	// suits speeds from about a half to 2.
	KeepPitch bool
	// Loop plays the source again from In each time it ends.
	Loop bool
	// Freeze holds the source's picture at In, without its sound.
	Freeze bool
	// Fit is how footage, a photo or a timeline fills the frame.
	Fit Fit
	// Style, when set, changes how the clip is drawn. Its frame counts from 0
	// where the clip starts on the track, whatever the source plays; within a
	// transition it is below 0 before that, and past its Count after the end.
	Style func(f Frame, s *Style)
	// Volume multiplies the clip's sound; 0 plays at 1. Mute silences it.
	Volume float64
	Mute   bool
	// Enter is how the clip comes in. Where it starts as the clip before it
	// ends, Enter joins the two: it is centered on the cut, which stays where
	// it is, and each clip plays on past it for half the transition, with what
	// its source has there. A source that has nothing before its start or past
	// its end holds its first or last picture, silent, so give the entering
	// clip an In of half the transition when it should move from the first
	// frame. Elsewhere Enter starts with the clip, from nothing.
	//
	// The sounds fade with it, so that on a clip of sound Enter fades it in.
	Enter Transition
	// Exit is how the clip goes where no clip follows it at once: as its
	// Enter would bring it in, backward, ending with the clip.
	Exit Transition
}

// Style is how a clip or a track is drawn on the frame. It starts at rest,
// where the clip is drawn as it is.
type Style struct {
	// X and Y move it, in points.
	X, Y float32
	// Scale sizes it and Rotate turns it, in radians clockwise, about its
	// origin: OriginX and OriginY across and down the frame, from 0 to 1. At
	// rest Scale is 1 and the origin the middle.
	Scale, Rotate    float32
	OriginX, OriginY float32
	// Alpha is how opaque it is as a whole, 1 at rest.
	Alpha float32
	// Composite is how it mixes with the tracks under it.
	Composite core.CompositeOp
	// Layer blurs, grades, lights or masks it as a whole, as Frame.Layer does.
	// Its mask moves with it.
	Layer LayerOptions
}

// Fit is how a picture fills the frame it is drawn in.
type Fit uint8

const (
	// FitContain shows all of the picture, as large as fits, in the middle.
	FitContain Fit = iota
	// FitCover fills the frame and crops what reaches past it.
	FitCover
	// FitStretch fills the frame, out of proportion when it must.
	FitStretch
)

// place returns where a picture of size w, h goes in the frame size.
func (f Fit) place(w, h float32, size core.Size) (x, y, pw, ph float32) {
	fw, fh := float32(size.Width), float32(size.Height)
	if f == FitStretch || w <= 0 || h <= 0 {
		return 0, 0, fw, fh
	}
	k := min(fw/w, fh/h)
	if f == FitCover {
		k = max(fw/w, fh/h)
	}
	pw, ph = w*k, h*k
	return (fw - pw) / 2, (fh - ph) / 2, pw, ph
}

// InOrder returns clips placed end to end from the timeline's start: each
// starts where the one before it ends, its own At later. Only the last may be
// without a length.
func InOrder(clips ...Clip) []Clip {
	out := make([]Clip, len(clips))
	var at time.Duration
	for i, c := range clips {
		c.At += at
		d, _ := c.length()
		at = c.At + d
		out[i] = c
	}
	return out
}

// speed returns how fast the clip plays, without its direction.
func (c Clip) speed() float64 {
	if c.Speed == 0 {
		return 1
	}
	return math.Abs(c.Speed)
}

// length returns how long the clip plays, and false when it has no end of its
// own.
func (c Clip) length() (time.Duration, bool) {
	if c.Duration > 0 {
		return c.Duration, true
	}
	if c.Source == nil || c.Loop || c.Freeze {
		return 0, false
	}
	n := c.Source.length()
	if n <= 0 {
		return 0, false
	}
	return time.Duration(math.Round(float64(max(n-c.In, 0)) / c.speed())), true
}

// placed is a clip where it plays, in the timeline's frames.
type placed struct {
	*Clip
	// length is how long it plays.
	length time.Duration
	// It plays from frame start up to before end, and lead and tail frames
	// more on each side, in transitions with its neighbors.
	start, end, lead, tail int
	// entering and leaving are the lengths of Enter and Exit, 0 for a cut, and
	// joins is whether Enter joins the clip to the one before.
	entering, leaving int
	joins             bool
}

// place returns where t's clips play on a timeline that ends at end.
func (c Timeline) place(t Track, end time.Duration) []placed {
	out := make([]placed, len(t.Clips))
	for i := range t.Clips {
		clip := &t.Clips[i]
		d, ok := clip.length()
		if !ok {
			d = max(end-clip.At, 0)
		}
		p := placed{Clip: clip, length: d, start: c.FrameAt(clip.At), end: c.FrameAt(clip.At + d)}
		// Transitions take the frames between their own times, so those that
		// fill a clip exactly still do on its frames.
		var before time.Duration
		if i > 0 && out[i-1].end == p.start {
			p.joins = true
			before = clip.Enter.Duration / 2
		}
		p.lead = p.start - c.FrameAt(clip.At-before)
		p.entering = c.FrameAt(clip.At+clip.Enter.Duration-before) - p.start + p.lead
		p.leaving = p.end - c.FrameAt(clip.At+d-clip.Exit.Duration)
		if p.joins {
			out[i-1].tail = p.entering - p.lead
		}
		out[i] = p
	}
	return out
}

// validateTrack reports what keeps t from playing.
func (c Timeline) validateTrack(t Track) error {
	if !(t.Volume >= 0) || math.IsInf(t.Volume, 0) {
		return fmt.Errorf("Volume %v", t.Volume)
	}
	for i, clip := range t.Clips {
		if err := clip.validate(); err != nil {
			return fmt.Errorf("clip %d: %w", i, err)
		}
	}
	placed := c.place(t, c.end())
	for i, p := range placed {
		in, out := p.entering-p.lead, p.leaving
		if i+1 < len(placed) {
			next := placed[i+1]
			_, ends := p.Clip.length()
			if next.start < p.end || !ends {
				return fmt.Errorf("clip %d starts at %v, before clip %d ends: put it on another track", i+1, next.At, i)
			}
			if next.joins {
				if p.leaving > 0 {
					return fmt.Errorf("clip %d has an Exit though clip %d follows at once: use the Enter of that", i, i+1)
				}
				out = next.lead
			}
		}
		if in+out > p.end-p.start {
			return fmt.Errorf("clip %d: its transitions take %d frames of its %d", i, in+out, p.end-p.start)
		}
	}
	return nil
}

// validate reports what is wrong with the clip by itself.
func (c Clip) validate() error {
	switch {
	case c.Source == nil:
		return errors.New("Source is nil")
	case c.At < 0 || c.Duration < 0 || c.In < 0 || c.Enter.Duration < 0 || c.Exit.Duration < 0:
		return errors.New("a time is negative")
	case math.IsNaN(c.Speed) || math.IsInf(c.Speed, 0):
		return fmt.Errorf("Speed %v", c.Speed)
	case !(c.Volume >= 0) || math.IsInf(c.Volume, 0):
		return fmt.Errorf("Volume %v", c.Volume)
	}
	if err := c.Source.validate(); err != nil {
		return err
	}
	switch n := c.Source.length(); {
	case n > 0 && c.In >= n:
		return fmt.Errorf("In %v is past the source's end at %v", c.In, n)
	case n <= 0 && c.Loop:
		return errors.New("Loop needs a source that ends; loop a Draw with Frame.Loop")
	}
	return nil
}

// draw draws the tracks at f.
func (c Timeline) draw(d *core.Drawing, f Frame) {
	end := c.end()
	for _, t := range c.Tracks {
		clips := c.place(t, end)
		i, joined := showing(clips, f.Exact)
		if i < 0 || !clips[i].Source.visual() && !(joined && clips[i].joins && clips[i-1].Source.visual()) {
			continue
		}
		styled(d, f, t.Style, f, func(d *core.Drawing) {
			p := clips[i]
			if !joined {
				p.draw(d, f)
				return
			}
			p.join(d, f, clips, i)
		})
	}
}

// showing returns which of clips shows at a frame, -1 for none, and whether it
// is entering or leaving.
func showing(clips []placed, exact float64) (i int, joined bool) {
	const eps = 1e-9
	exact += eps
	for i := len(clips) - 1; i >= 0; i-- {
		p := clips[i]
		if exact < float64(p.start-p.lead) {
			continue
		}
		if exact < float64(p.start-p.lead+p.entering) {
			return i, true
		}
		if exact < float64(p.end) {
			return i, exact >= float64(p.end-p.leaving)
		}
		return -1, false
	}
	return -1, false
}

// join draws clips[i], which is p, entering or leaving at f.
func (p placed) join(d *core.Drawing, f Frame, clips []placed, i int) {
	shown := layer(func(d *core.Drawing) { p.draw(d, f) })
	nothing := layer(nil)
	if g, ok := f.Shift(p.start-p.lead, p.entering); ok && p.entering > 0 {
		leaving := nothing
		if p.joins {
			leaving = layer(func(d *core.Drawing) { clips[i-1].draw(d, f) })
		}
		p.Enter.draw(d, f, p.Enter.progress(g), leaving, shown)
		return
	}
	g, _ := f.Shift(p.end-p.leaving, p.leaving)
	p.Exit.draw(d, f, 1-p.Exit.progress(g), nothing, shown)
}

// draw draws the clip as it shows at the timeline's frame f.
func (p placed) draw(d *core.Drawing, f Frame) {
	if !p.Source.visual() {
		return
	}
	g := f
	g.Exact = f.Exact - float64(p.start)
	g.Index = int(math.Floor(g.Exact + 1e-9))
	g.Count = max(p.end-p.start, 1)
	styled(d, f, p.Style, g, func(d *core.Drawing) {
		p.Source.drawAt(d, p.source(f), p.Fit)
	})
}

// source returns the frame of the clip's source that shows at the timeline's
// frame f, counted at the timeline's rate.
func (p placed) source(f Frame) Frame {
	in := whole(p.In.Seconds() * f.FPS)
	local := f.Exact - float64(p.start)
	frames, speed := float64(p.end-p.start), p.speed()
	span, last := frames*speed, (frames+float64(p.tail))*speed
	if p.Loop {
		span = max(whole((p.Source.length()-p.In).Seconds()*f.FPS), 1)
		last = span
	}
	x := local * speed
	if p.Speed < 0 {
		x = span - (local+1)*speed
		last = max(last, span+float64(p.lead)*speed)
	}
	if p.Loop && (x >= 0 || p.Speed < 0) {
		x = math.Mod(math.Mod(whole(x), span)+span, span)
	}
	if p.Freeze {
		x, last = 0, 1
	}
	g := f
	g.Exact = max(whole(in+x), 0)
	g.Index = int(math.Floor(g.Exact + 1e-9))
	g.Count = max(int(math.Ceil(whole(in+last))), 1)
	return g
}

// whole returns x, or the whole number it is but for the rounding of a time to
// nanoseconds.
func whole(x float64) float64 {
	if r := math.Round(x); math.Abs(x-r) < 1e-4 {
		return r
	}
	return x
}

// styled calls draw with what style makes of it, from a state of its own. at is
// the frame style gets.
func styled(d *core.Drawing, f Frame, style func(Frame, *Style), at Frame, draw func(d *core.Drawing)) {
	d.Save()
	defer d.Restore()
	if style == nil {
		draw(d)
		return
	}
	s := Style{Scale: 1, OriginX: 0.5, OriginY: 0.5, Alpha: 1}
	style(at, &s)
	if s.Alpha <= 0 || s.Scale == 0 {
		return
	}
	ox, oy := s.OriginX*float32(f.Size.Width), s.OriginY*float32(f.Size.Height)
	if s.X != 0 || s.Y != 0 {
		d.Translate(s.X, s.Y)
	}
	if s.Scale != 1 || s.Rotate != 0 {
		d.Translate(ox, oy)
		if s.Rotate != 0 {
			d.Rotate(s.Rotate)
		}
		if s.Scale != 1 {
			d.Scale(s.Scale, s.Scale)
		}
		d.Translate(-ox, -oy)
	}
	if s.Alpha >= 1 && s.Composite == core.CompositeSourceOver && s.Layer.rests() {
		draw(d)
		return
	}
	if s.Alpha < 1 {
		d.SetAlpha(s.Alpha)
	}
	if s.Composite != core.CompositeSourceOver {
		d.SetComposite(s.Composite)
	}
	f.Layer(d, s.Layer, draw)
}

// rests reports whether o leaves a layer as it is.
func (o LayerOptions) rests() bool {
	return o.Blur == 0 && len(o.Filters) == 0 && o.Grade == (Grade{}) && o.Glow == (Glow{}) && o.Mask == nil
}
