package motion

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

// Scene is one clip of a Series: Frames long and drawn by Draw with its
// own Frame, which counts from 0 where the scene starts.
type Scene struct {
	Frames int
	Draw   func(d *core.Drawing, f Frame)
}

// Transition joins two neighboring scenes of a Series. They overlap for
// Frames, during which Present draws both at the progress Timing gives.
// A Transition of 0 frames cuts.
type Transition struct {
	Frames int
	// Timing gives the progress, linear when nil.
	Timing Timing
	// Present draws the scenes, a Fade when nil.
	Present Presentation
}

// Timing returns a transition's progress at a frame of it, counted from
// 0 where the transition starts and with the transition's length as its
// Count: 0 as it starts and 1 as it ends, past 1 where it overshoots.
type Timing func(f Frame) float64

// LinearTiming moves a transition's progress from 0 to 1 as its frames
// pass, eased as opts say.
func LinearTiming(opts ...Interpolation) Timing {
	return func(f Frame) float64 {
		return f.Interpolate([]float64{0, float64(f.Count)}, []float64{0, 1}, opts...)
	}
}

// SpringTiming moves a transition's progress as a spring of c, its time
// stretched or squeezed so that it comes to rest as the transition ends.
func SpringTiming(c core.SpringConfig) Timing {
	rest := springRest(c)
	return func(f Frame) float64 {
		if f.Count <= 0 {
			return 1
		}
		return Spring(f.Exact/float64(f.Count)*rest, c)
	}
}

// springRest returns the seconds after which a spring of c stays within
// half a percent of 1.
func springRest(c core.SpringConfig) float64 {
	const step, limit = 1.0 / 1000, 60.0
	rest := limit
	for t := limit; t > 0; t -= step {
		if math.Abs(Spring(t, c)-1) > 0.005 {
			break
		}
		rest = t
	}
	return rest
}

// Layer draws one scene of a transition at alpha, which also multiplies
// the alphas the scene sets itself. A Layer restores the drawing's state
// after it, so a presentation may transform or clip before calling it.
type Layer func(d *core.Drawing, alpha float64)

// Presentation draws a transition at progress p: the scene leaving and
// the scene entering, inside the composition's size. It calls both
// layers on every frame, even where one is hidden, so that the sounds of
// both scenes play through the overlap.
type Presentation func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer)

// Series is scenes played one after another, each neighbor joined by
// the transition of the same index: Transitions[i] joins Scenes[i] and
// Scenes[i+1], and a missing one cuts. A transition longer than its
// scenes allow shortens so that no more than two scenes overlap.
type Series struct {
	Scenes      []Scene
	Transitions []Transition
}

// starts returns the frame each scene starts on, how long each
// transition overlaps its scenes, and the series' length.
func (s Series) starts() (starts, overlaps []int, length int) {
	starts = make([]int, len(s.Scenes))
	overlaps = make([]int, max(len(s.Scenes)-1, 0))
	in := 0
	for i, sc := range s.Scenes {
		n := max(sc.Frames, 0)
		if i > 0 {
			starts[i] = starts[i-1] + max(s.Scenes[i-1].Frames, 0) - overlaps[i-1]
		}
		if i < len(overlaps) && i < len(s.Transitions) {
			next := max(s.Scenes[i+1].Frames, 0)
			overlaps[i] = min(max(s.Transitions[i].Frames, 0), n-in, next)
		}
		if i < len(overlaps) {
			in = overlaps[i]
		}
		length = starts[i] + n
	}
	return starts, overlaps, length
}

// Frames returns the series' length: its scenes' frames less the frames
// its transitions overlap.
func (s Series) Frames() int {
	_, _, n := s.starts()
	return n
}

// Draw draws the series at f, as a Composition's Draw: the scene showing
// at f with its own Frame, or both scenes of a transition through its
// presentation.
func (s Series) Draw(d *core.Drawing, f Frame) {
	starts, overlaps, _ := s.starts()
	for i := range s.Scenes {
		g, ok := f.Shift(starts[i], s.Scenes[i].Frames)
		if !ok || s.Scenes[i].Frames <= 0 {
			continue
		}
		if i+1 < len(s.Scenes) && overlaps[i] > 0 {
			if tf, ok := f.Shift(starts[i+1], overlaps[i]); ok {
				next, _ := f.Shift(starts[i+1], s.Scenes[i+1].Frames)
				t := s.Transitions[i]
				timing, present := t.Timing, t.Present
				if timing == nil {
					timing = LinearTiming()
				}
				if present == nil {
					present = Fade()
				}
				present(d, f.Size, timing(tf), layer(s.Scenes[i].Draw, g), layer(s.Scenes[i+1].Draw, next))
				return
			}
		}
		if s.Scenes[i].Draw != nil {
			s.Scenes[i].Draw(d, g)
		}
		return
	}
}

// layer returns the Layer drawing a scene at f.
func layer(draw func(*core.Drawing, Frame), f Frame) Layer {
	return func(d *core.Drawing, alpha float64) {
		if draw == nil {
			return
		}
		a := float32(min(max(alpha, 0), 1))
		d.Save().SetAlpha(a)
		from := len(d.Ops)
		draw(d, f)
		if a < 1 {
			for i := from; i < len(d.Ops); i++ {
				if d.Ops[i].Kind == core.DrawAlpha {
					d.Ops[i].A *= a
				}
			}
		}
		d.Restore()
	}
}

// Edge is the side of the composition a scene enters from.
type Edge uint8

const (
	FromLeft Edge = iota
	FromRight
	FromTop
	FromBottom
)

// toward returns the unit step, in sizes of the composition, from where
// a scene entering from e starts to where it ends.
func (e Edge) toward() (x, y float32) {
	switch e {
	case FromRight:
		return -1, 0
	case FromTop:
		return 0, 1
	case FromBottom:
		return 0, -1
	}
	return 1, 0
}

// Fade fades the entering scene in over the leaving one.
func Fade() Presentation {
	return func(d *core.Drawing, _ core.Size, p float64, leaving, entering Layer) {
		leaving(d, 1)
		entering(d, p)
	}
}

// Slide slides the entering scene in from e, pushing the leaving one
// out on the other side.
func Slide(e Edge) Presentation {
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer) {
		dx, dy := e.toward()
		w, h, q := float32(size.Width), float32(size.Height), float32(p)
		d.Save().Translate(dx*w*q, dy*h*q)
		leaving(d, 1)
		d.Restore()
		d.Save().Translate(dx*w*(q-1), dy*h*(q-1))
		entering(d, 1)
		d.Restore()
	}
}

// Wipe uncovers the entering scene over the leaving one with an edge
// moving across from e.
func Wipe(e Edge) Presentation {
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer) {
		w, h := float32(size.Width), float32(size.Height)
		q := float32(min(max(p, 0), 1))
		leaving(d, 1)
		d.Save().BeginPath()
		switch e {
		case FromRight:
			d.Rect(w*(1-q), 0, w*q, h)
		case FromTop:
			d.Rect(0, 0, w, h*q)
		case FromBottom:
			d.Rect(0, h*(1-q), w, h*q)
		default:
			d.Rect(0, 0, w*q, h)
		}
		d.Clip()
		entering(d, 1)
		d.Restore()
	}
}

// Zoom grows the entering scene from nothing at the composition's
// center over the leaving one.
func Zoom() Presentation {
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer) {
		cx, cy := float32(size.Width)/2, float32(size.Height)/2
		// A scale of 0 would leave no transform to draw with.
		s := float32(max(p, 1e-4))
		leaving(d, 1)
		d.Save().Translate(cx, cy).Scale(s, s).Translate(-cx, -cy)
		entering(d, 1)
		d.Restore()
	}
}

// ClockWipe uncovers the entering scene over the leaving one with a hand
// sweeping clockwise from twelve o'clock round the composition's center.
func ClockWipe() Presentation {
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering Layer) {
		w, h := float32(size.Width), float32(size.Height)
		cx, cy := w/2, h/2
		q := min(max(p, 0), 1)
		leaving(d, 1)
		d.Save().BeginPath()
		switch {
		case q >= 1:
			d.Rect(0, 0, w, h)
		case q > 0:
			r := float32(math.Hypot(float64(w), float64(h)))
			top := float32(-math.Pi / 2)
			d.MoveTo(cx, cy).Arc(cx, cy, r, top, top+float32(2*math.Pi*q), false).ClosePath()
		default:
			d.Rect(0, 0, 0, 0)
		}
		d.Clip()
		entering(d, 1)
		d.Restore()
	}
}
