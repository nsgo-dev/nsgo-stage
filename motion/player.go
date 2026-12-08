package motion

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// Player previews a composition in an NSGo window: Canvas draws its
// current frame, fitted to the canvas's box, and Play moves through
// the frames on the display's frames, going round at the end.
type Player struct {
	cx      *core.Scope
	comp    Composition
	frame   *core.Signal[int]
	playing *core.Signal[bool]
	// started is when frame 0 would have shown while playing.
	started time.Time
	stop    func()
	// pics keep the pictures drawn lately, rasterized; draws counts the
	// canvas's drawings for forgetting the others.
	pics  *pictures
	draws int
	// gpu composites frames that use BackdropBlur, Glass or Draw3D.
	gpu    *compositor
	fxPics *pictures
	fxVer  uint64
}

// NewPlayer returns a paused player of comp at its first frame.
func NewPlayer(cx *core.Scope, comp Composition) *Player {
	p := &Player{
		cx:      cx,
		comp:    comp,
		frame:   core.NewSignal(cx, 0),
		playing: core.NewSignal(cx, false),
		pics:    newPictures(comp.scale(), true),
		fxPics:  newPictures(comp.scale(), false),
	}
	if cx != nil {
		cx.Cleanup(func() {
			if p.gpu != nil {
				p.gpu.close()
				p.gpu = nil
			}
		})
	}
	return p
}

// Frame returns the frame shown, following it in a reactive function.
func (p *Player) Frame() int { return p.frame.Get() }

// Playing reports whether the player plays, following it in a reactive
// function.
func (p *Player) Playing() bool { return p.playing.Get() }

// Play plays from the frame shown.
func (p *Player) Play() {
	if p.playing.GetUntracked() || p.comp.Validate() != nil {
		return
	}
	p.playing.Set(true)
	p.restart(p.cx.Now())
	var tick func(at time.Time)
	tick = func(at time.Time) {
		p.frame.Set(p.frameAt(at))
		p.stop = p.cx.RequestAnimationFrame(tick)
	}
	p.stop = p.cx.RequestAnimationFrame(tick)
}

// Pause stops at the frame shown.
func (p *Player) Pause() {
	if !p.playing.GetUntracked() {
		return
	}
	p.playing.Set(false)
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
}

// Seek shows frame index, clamped to the composition, and plays on from
// it if playing.
func (p *Player) Seek(index int) {
	index = min(max(index, 0), max(p.comp.Frames-1, 0))
	p.frame.Set(index)
	p.restart(p.cx.Now())
}

func (p *Player) restart(now time.Time) {
	p.started = now.Add(-time.Duration(float64(p.frame.GetUntracked()) / p.comp.fps() * float64(time.Second)))
}

// frameAt returns the frame showing at a display frame's time.
func (p *Player) frameAt(at time.Time) int {
	i := int(math.Floor(at.Sub(p.started).Seconds() * p.comp.fps()))
	return ((i % p.comp.Frames) + p.comp.Frames) % p.comp.Frames
}

// Canvas returns a canvas drawing the frame shown, without motion blur;
// give it a size with its Class or Style.
func (p *Player) Canvas() core.Canvas {
	return core.Canvas{
		Label: "Composition preview",
		Draw: func(d *core.Drawing, size core.Size) {
			index := p.frame.Get()
			if p.comp.Validate() != nil {
				return
			}
			comp := p.comp.Size()
			fit := min(float64(size.Width)/float64(comp.Width), float64(size.Height)/float64(comp.Height))
			x := (float64(size.Width) - float64(comp.Width)*fit) / 2
			y := (float64(size.Height) - float64(comp.Height)*fit) / 2
			d.Save().Translate(float32(x), float32(y)).Scale(float32(fit), float32(fit))
			d.BeginPath().Rect(0, 0, float32(comp.Width), float32(comp.Height)).Clip()
			opsBefore := len(d.Ops)
			imgsBefore := len(d.Images)
			p.comp.drawStart(d)
			f := p.comp.frame(float64(index))
			fx := newEffects()
			f.pics = p.pics
			f.effects = fx
			bindEffects(d, fx)
			p.comp.Draw(d, f)
			unbindEffects(d)
			if len(fx.drawn) > 0 {
				// Re-render through the GPU compositor so backdrop blur, Liquid Glass
				// and 3D transforms appear in the preview window.
				d.Ops = d.Ops[:opsBefore]
				d.Images = d.Images[:imgsBefore]
				fx2 := newEffects()
				rec, err := p.comp.drawFrame(p.comp.frame(float64(index)), p.fxPics, fx2)
				if err == nil {
					img, err := p.comp.render([]*core.Drawing{rec}, p.fxPics.take(p.draws+1), fx2.take(), &p.gpu)
					if err == nil && img != nil {
						p.fxVer++
						d.DrawImageIn(core.ImageSource{Pixels: img, Version: p.fxVer, Size: comp}, 0, 0, float32(comp.Width), float32(comp.Height))
					}
				}
			}
			d.Restore()
			p.draws++
			p.pics.take(p.draws)
		},
	}
}
