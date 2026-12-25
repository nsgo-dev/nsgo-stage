package motion

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// spaced returns a frame of 160 by 120 points, seen as move moves the camera.
func spaced(move func(cam *Camera), draw func(d *core.Drawing, f Frame, s *Space)) Composition {
	return Composition{Width: 160, Height: 120, Background: core.RGB(0x506070), Draw: func(d *core.Drawing, f Frame) {
		cam := f.Camera()
		if move != nil {
			move(&cam)
		}
		f.Space(d, cam, func(d *core.Drawing, s *Space) { draw(d, f, s) })
	}}
}

// square draws a square of c of 2r points around 0, 0.
func square(r float32, c uint32) func(d *core.Drawing) {
	return func(d *core.Drawing) { d.SetFillColor(core.RGB(c)).FillRect(-r, -r, 2*r, 2*r) }
}

// wantAlike fails unless a and b differ by at most mean of 255 levels on average, as
// the root of the squares' mean, and by most anywhere.
func wantAlike(t *testing.T, a, b *image.RGBA, mean float64, most int) {
	t.Helper()
	sum, top, at := 0.0, 0, image.Point{}
	for i := range a.Pix {
		d := absDiff(a.Pix[i], b.Pix[i])
		sum += float64(d * d)
		if d > top {
			top, at = d, image.Pt(i%a.Stride/4, i/a.Stride)
		}
	}
	if got := math.Sqrt(sum / float64(len(a.Pix))); got > mean || top > most {
		t.Errorf("pictures differ by %.2f levels, %d at %v; want at most %.2f and %d", got, top, at, mean, most)
	}
}

// middleOf returns the middle of the light in r of img, and how many white
// pixels it adds up to.
func middleOf(img *image.RGBA, r image.Rectangle) (x, y, sum float64) {
	for j := r.Min.Y; j < r.Max.Y; j++ {
		for i := r.Min.X; i < r.Max.X; i++ {
			v := float64(img.RGBAAt(i, j).R)
			sum += v
			x += v * (float64(i) + 0.5)
			y += v * (float64(j) + 0.5)
		}
	}
	return x / sum, y / sum, sum / 255
}

// TestCameraProjects checks where a camera shows points against values worked
// out by hand.
func TestCameraProjects(t *testing.T) {
	f := Frame{Size: core.Size{Width: 160, Height: 120}}
	far := 60 / math.Tan(20*math.Pi/180)
	z := float32(far)
	still := f.Camera()
	if still.FOV != 40 || still.Position != (Point3{80, 60, z}) || still.Target != (Point3{80, 60, 0}) {
		t.Fatalf("the camera of a frame is %+v", still)
	}
	moved := func(move func(c *Camera)) Camera { c := still; move(&c); return c }
	half := float32(far / 2)
	root := math.Sqrt(0.5)
	for name, c := range map[string]struct {
		cam   Camera
		at    Place
		x, y  float64
		wantX float64
		wantY float64
		depth float64
	}{
		"at rest":        {still, Place{}, 30, 20, 30, 20, far},
		"placed":         {still, Place{X: 10, Y: -5}, 30, 20, 40, 15, far},
		"twice as far":   {still, Place{Z: -z}, 30, 20, 55, 40, 2 * far},
		"half as far":    {still, Place{Z: half}, 30, 20, -20, -20, far / 2},
		"scaled":         {still, Place{X: 80, Y: 60, Scale: 2}, 10, 5, 100, 70, far},
		"moved right":    {moved(func(c *Camera) { c.Position.X += 10; c.Target.X += 10 }), Place{}, 30, 20, 20, 20, far},
		"parallax":       {moved(func(c *Camera) { c.Position.X += 10; c.Target.X += 10 }), Place{Z: -z}, 30, 20, 50, 40, 2 * far},
		"closer":         {moved(func(c *Camera) { c.Position.Z = half }), Place{}, 30, 20, -20, -20, far / 2},
		"wider":          {moved(func(c *Camera) { c.FOV = 90 }), Place{}, 80, 60 + far, 80, 120, far},
		"rolled":         {moved(func(c *Camera) { c.Roll = 90 }), Place{}, 90, 60, 80, 50, far},
		"turned in face": {still, Place{X: 80, Y: 60, RotateZ: 90}, 10, 0, 80, 70, far},
		// Its right side lies 5·√2 farther, and its bottom nearer.
		"about y": {still, Place{X: 80, Y: 60, RotateY: 45}, 10, 0, 80 + 10*root*far/(far+10*root), 60, far},
		"about x": {still, Place{X: 80, Y: 60, RotateX: 45}, 0, 10, 80, 60 + 10*root*far/(far-10*root), far},
		// Z before Y before X: across turns to down, which Y leaves and X
		// brings nearer.
		"in order": {still, Place{X: 80, Y: 60, RotateX: 90, RotateY: 90, RotateZ: 90}, 20, 0, 80, 60, far},
		// Looking to the right by 45 degrees, straight ahead lies as far to the left.
		"turned camera": {moved(func(c *Camera) { c.Target = Point3{80 + z, 60, 0} }), Place{}, 80 + far, 60, 80, 60, far / root},
		"from above":    {moved(func(c *Camera) { c.Position = Point3{80, 60 - z, 0}; c.Target = Point3{80, 60, 0} }), Place{X: 80, Y: 60}, 10, 0, 90, 60, far},
	} {
		v, err := c.cam.view(f.Size)
		if err != nil {
			t.Fatal(name, err)
		}
		x, y, _ := v.project(c.at).apply(c.x, c.y)
		if math.Abs(x-c.wantX) > 1e-3 || math.Abs(y-c.wantY) > 1e-3 {
			t.Errorf("%s: %v, %v is seen at %.4f, %.4f, want %.4f, %.4f", name, c.x, c.y, x, y, c.wantX, c.wantY)
		}
		if d := c.cam.Depth(Point3{c.at.X, c.at.Y, c.at.Z}); name != "turned camera" && math.Abs(float64(d)-c.depth) > 1e-3 {
			t.Errorf("%s: at a depth of %v, want %v", name, d, c.depth)
		}
	}
}

// TestCameraAtRest checks that the camera of a frame keeps every pixel, of a
// layer with effects too.
func TestCameraAtRest(t *testing.T) {
	soft := LayerOptions{Glow: Glow{Radius: 6, Strength: 0.7}, Grade: Grade{Contrast: 0.2, Vignette: Vignette{Strength: 0.6}, Grain: Grain{Strength: 0.05, Size: 2}}}
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		comp := func(draw func(d *core.Drawing, f Frame)) Composition {
			return Composition{Width: 240, Height: 180, Scale: 2, Background: core.RGB(0x506070), Draw: draw}
		}
		for name, opts := range map[string]LayerOptions{"plain": {}, "treated": soft} {
			want := render(comp(func(d *core.Drawing, f Frame) {
				f.Layer(d, LayerOptions{}, func(d *core.Drawing) { f.Layer(d, opts, func(d *core.Drawing) { layerContent(d, f) }) })
			}))
			if name == "plain" {
				want = render(comp(layerContent))
			}
			for _, aperture := range []float32{0, 30} {
				got := render(comp(func(d *core.Drawing, f Frame) {
					cam := f.Camera()
					cam.Aperture = aperture
					f.Space(d, cam, func(d *core.Drawing, s *Space) {
						s.Layer(d, Place{}, opts, func(d *core.Drawing) { layerContent(d, f) })
					})
				}))
				if _, most := diff(got, want, 0); most > 0 {
					t.Errorf("%s, aperture %v: pixels differ by up to %d", name, aperture, most)
				}
			}
		}
	})
}

// TestSpaceDrawsByDepth checks which layer is in front, and that each keeps the
// state it was drawn in.
func TestSpaceDrawsByDepth(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		img := render(spaced(nil, func(d *core.Drawing, f Frame, s *Space) {
			s.Layer(d, Place{X: 40, Y: 60, Z: 1}, LayerOptions{}, square(10, 0x0000ff))
			d.Save().BeginPath().Rect(0, 0, 40, 120).Clip()
			d.Save().SetAlpha(0.5)
			s.Layer(d, Place{X: 40, Y: 60, Z: 0.5}, LayerOptions{}, square(20, 0xff0000))
			d.Restore()
			s.Layer(d, Place{X: 40, Y: 60, Z: 2}, LayerOptions{}, square(5, 0xffffff))
			d.Restore()
			s.Layer(d, Place{X: 40, Y: 60, Z: -3}, LayerOptions{}, square(30, 0x000000))
			// At one depth, the last is in front, tilted or not.
			s.Layer(d, Place{X: 110, Y: 60}, LayerOptions{}, square(20, 0xff0000))
			s.Layer(d, Place{X: 110, Y: 60, RotateX: 80}, LayerOptions{}, square(15, 0x00ff00))
			d.Translate(0, 5)
			s.Layer(d, Place{X: 110, Y: 60}, LayerOptions{}, square(5, 0x0000ff))
		}))
		for _, p := range []struct {
			x, y int
			want color.RGBA
		}{
			{37, 60, color.RGBA{255, 255, 255, 255}}, {43, 60, color.RGBA{0, 0, 255, 255}}, {32, 60, color.RGBA{0, 0, 255, 255}},
			{25, 60, color.RGBA{128, 0, 0, 255}}, {55, 60, color.RGBA{0, 0, 0, 255}}, {15, 60, color.RGBA{0, 0, 0, 255}},
			{110, 68, color.RGBA{0, 0, 255, 255}}, {110, 58, color.RGBA{0, 255, 0, 255}}, {110, 45, color.RGBA{255, 0, 0, 255}},
		} {
			wantPixel(t, img, p.x, p.y, p.want, 2)
		}
	})
}

// TestSpaceNearCamera checks that what reaches past the camera is cut off, and
// what lies behind it is not drawn.
func TestSpaceNearCamera(t *testing.T) {
	floor := func(d *core.Drawing) { d.SetFillColor(core.RGB(0xffffff)).FillRect(-2000, -2000, 4000, 4000) }
	bare := color.RGBA{0x50, 0x60, 0x70, 255}
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		// Level under the camera, a floor fills the picture up to the
		// horizon, however much of it lies behind.
		img := render(spaced(nil, func(d *core.Drawing, f Frame, s *Space) {
			s.Layer(d, Place{X: 80, Y: 80, RotateX: 90}, LayerOptions{}, floor)
		}))
		wantPixel(t, img, 80, 58, bare, 1)
		for _, x := range []int{1, 80, 158} {
			for _, y := range []int{66, 90, 119} {
				wantPixel(t, img, x, y, color.RGBA{255, 255, 255, 255}, 1)
			}
		}
		for _, z := range []float32{164, 165, 400} {
			for _, r := range []float32{0, 40, 90, 180} {
				for _, soft := range []float32{0, 20} {
					img := render(spaced(func(c *Camera) { c.Aperture = soft }, func(d *core.Drawing, f Frame, s *Space) {
						s.Layer(d, Place{X: 80, Y: 60, Z: z, RotateY: r}, LayerOptions{}, square(0.4, 0xffffff))
					}))
					if soft == 0 && z > 164 {
						wantPixel(t, img, 80, 60, bare, 0)
					}
				}
			}
		}
	})
}

// TestCameraFocus checks the lens against a Gaussian of the deviation it is
// meant to have, and that there is none in focus.
func TestCameraFocus(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		const aperture = 24
		at := func(focus, z float32, opts LayerOptions) *image.RGBA {
			c := spaced(func(c *Camera) { c.Aperture, c.Focus = aperture, c.Position.Z+focus }, func(d *core.Drawing, f Frame, s *Space) {
				s.Layer(d, Place{X: 80, Y: 60, Z: z}, opts, square(20, 0xffffff))
			})
			c.Background = core.RGB(0)
			return render(c)
		}
		focal := 60 / math.Tan(20*math.Pi/180)
		for _, focus := range []float64{-60, 90, 200} {
			// The layer lies at focal, of its own size.
			sigma := aperture * math.Abs(focus) / focal * focal / (focal + focus) / 4
			img := at(float32(focus), 0, LayerOptions{})
			cdf := func(x float64) float64 { return (1 + math.Erf(x/sigma/math.Sqrt2)) / 2 }
			for x := 40; x < 80; x++ {
				want := cdf(float64(x)+0.5-60) - cdf(float64(x)+0.5-100)
				want *= cdf(20) - cdf(-20)
				if got := float64(img.RGBAAt(x, 60).R) / 255; math.Abs(got-want) > 0.012 {
					t.Errorf("focus %v off: at %d there is %.3f, want %.3f", focus, x, got, want)
				}
			}
			// It spreads the light, and loses none.
			if _, _, sum := middleOf(img, img.Rect); math.Abs(sum-1600) > 8 {
				t.Errorf("focus %v off: the light adds up to %.1f, want 1600", focus, sum)
			}
			// With a blur of its own, their squares add.
			both, one := at(float32(focus), 0, LayerOptions{Blur: 3}), at(0, 0, LayerOptions{Blur: float32(math.Hypot(3, sigma))})
			wantAlike(t, both, one, 0.6, 3)
		}
		sharp := at(0, 0, LayerOptions{})
		wantPixel(t, sharp, 60, 60, color.RGBA{255, 255, 255, 255}, 0)
		wantPixel(t, sharp, 59, 60, color.RGBA{0, 0, 0, 255}, 0)
		// Through focus it comes and goes without a step.
		last := -1.0
		for i := -12; i <= 12; i++ {
			img := at(float32(i)*0.5, 0, LayerOptions{})
			edge := float64(img.RGBAAt(59, 60).R)
			if last >= 0 && math.Abs(edge-last) > 14 {
				t.Errorf("a focus off by %v changes an edge by %v levels at once", float64(i)*0.5, edge-last)
			}
			last = edge
		}
	})
}

// TestFocusKeepsEdges checks that blurred layers neither darken nor show the
// surface they are drawn on.
func TestFocusKeepsEdges(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		for _, tilt := range []float32{0, 20} {
			img := render(spaced(func(c *Camera) { c.Aperture, c.Focus = 40, 80 }, func(d *core.Drawing, f Frame, s *Space) {
				// Of the background's color, and past the frame on three sides.
				s.Layer(d, Place{X: 80, Y: 60, RotateY: tilt}, LayerOptions{}, func(d *core.Drawing) {
					d.SetFillColor(core.RGB(0x506070)).FillRect(-20, -300, 500, 600)
				})
			}))
			for y := range 120 {
				for x := range 160 {
					wantPixel(t, img, x, y, color.RGBA{0x50, 0x60, 0x70, 255}, 1)
				}
			}
		}
	})
}

// TestTiltedLayerEffects checks that all a layer does looks alike on one that
// barely turns from the camera and one that faces it.
func TestTiltedLayerEffects(t *testing.T) {
	content := func(f Frame) func(d *core.Drawing) {
		return func(d *core.Drawing) {
			d.Translate(-60, -45)
			layerContent(d, f)
			// Windows puts letters on whole pixels, other ones on each surface.
			d.Ops = slices.DeleteFunc(d.Ops, func(op core.DrawOp) bool { return op.Kind == core.DrawFillText })
		}
	}
	cases := map[string]struct {
		state func(d *core.Drawing)
		opts  LayerOptions
		draw  func(d *core.Drawing, f Frame)
		lens  float32
	}{
		"plain":   {},
		"lens":    {lens: 30},
		"blur":    {opts: LayerOptions{Blur: 3}},
		"grade":   {opts: LayerOptions{Grade: Grade{Exposure: 0.5, Saturation: -0.6, Vignette: Vignette{Strength: 0.8}, Grain: Grain{Strength: 0.05, Size: 3}}}},
		"soft":    {opts: LayerOptions{Blur: 2, Grade: Grade{Vignette: Vignette{Strength: 0.8}, Grain: Grain{Strength: 0.05, Size: 3}}}, lens: 20},
		"glow":    {opts: LayerOptions{Glow: Glow{Radius: 6, Strength: 0.8}}, lens: 6},
		"bright":  {opts: LayerOptions{Glow: Glow{Radius: 6, Strength: 0.8, Threshold: 0.4}}, lens: 6},
		"mask":    {opts: LayerOptions{Mask: func(d *core.Drawing) { d.BeginPath().Arc(0, 0, 30, 0, 7, false).Fill() }}},
		"fade":    {state: func(d *core.Drawing) { d.SetAlpha(0.4) }},
		"shadow":  {state: func(d *core.Drawing) { d.SetShadow(core.RGBA(0, 0.8), 5, 7, 8) }},
		"blend":   {state: func(d *core.Drawing) { d.SetComposite(core.CompositeMultiply) }, lens: 10},
		"clipped": {state: func(d *core.Drawing) { d.BeginPath().Arc(80, 60, 35, 0, 7, false).Clip() }, lens: 10},
		"all": {
			state: func(d *core.Drawing) {
				d.Translate(4, 2).Rotate(0.1).SetAlpha(0.8).SetShadow(core.RGBA(0, 0.8), 5, 7, 8).SetComposite(core.CompositeOverlay)
			},
			opts: LayerOptions{Glow: Glow{Radius: 6, Strength: 0.5}, Blur: 1, Mask: func(d *core.Drawing) { d.BeginPath().Arc(0, 0, 40, 0, 7, false).Fill() }},
			lens: 10,
		},
		"backdrop": {draw: func(d *core.Drawing, f Frame) {
			f.BackdropBlur(d, -40, -30, 80, 60, BackdropBlur{Radius: 6, CornerRadius: 10, Tint: core.RGBA(0xffffff, 0.2)})
		}},
		"glass": {draw: func(d *core.Drawing, f Frame) { f.Glass(d, -40, -30, 80, 60, Glass{CornerRadius: 16}) }},
		"3d": {draw: func(d *core.Drawing, f Frame) {
			f.Draw3D(d, f.Picture(60, 40, func(d *core.Drawing) { d.SetFillColor(core.RGB(0xffa020)).FillRect(0, 0, 60, 40) }), -30, -20, 60, 40, Draw3DOptions{Transform: core.Transform{RotateY: 30, Perspective: 400}})
		}},
		"nested": {draw: func(d *core.Drawing, f Frame) {
			f.Layer(d, LayerOptions{Blur: 2}, content(f))
			f.Space(d, f.Camera(), func(d *core.Drawing, s *Space) {
				s.Layer(d, Place{RotateY: 30}, LayerOptions{}, square(25, 0x30c060))
			})
		}},
	}
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		// Where there is no such GPU, it skips here.
		render(spaced(nil, func(d *core.Drawing, f Frame, s *Space) {}))
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				at := func(turn float32) *image.RGBA {
					comp := spaced(func(cam *Camera) { cam.Aperture, cam.Focus = c.lens, 100 }, func(d *core.Drawing, f Frame, s *Space) {
						s.Layer(d, Place{X: 80, Y: 60, Z: -300, Scale: 3}, LayerOptions{}, func(d *core.Drawing) {
							for i := range 12 {
								d.SetFillColor(core.RGB([]uint32{0xc04040, 0x40c060, 0x4060c0}[i%3])).FillRect(float32(i)*20-120, -90, 20, 200)
							}
						})
						if c.state != nil {
							c.state(d)
						}
						s.Layer(d, Place{X: 80, Y: 60, Z: 20, RotateY: turn}, c.opts, func(d *core.Drawing) {
							if c.draw != nil {
								c.draw(d, f)
								return
							}
							content(f)(d)
						})
					})
					return render(comp)
				}
				wantAlike(t, at(0.1), at(0), 1.7, 80)
			})
		}
	})
}

// TestCameraScalesWhatLayersHold checks that all in a layer grows as it comes
// closer: its shadows too, which a transform leaves as they are.
func TestCameraScalesWhatLayersHold(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		draw := func(f Frame, k float32) func(d *core.Drawing) {
			return func(d *core.Drawing) {
				d.Save().SetShadow(core.RGBA(0, 0.8), 4*k, 6*k, 5*k).SetFillColor(core.RGB(0xf0f0f0)).
					BeginPath().RoundRect(-20*k, -20*k, 25*k, 15*k, 4*k).Fill().Restore()
				d.Save().SetShadow(core.RGBA(0, 0.8), 3*k, 3*k, 4*k)
				f.Layer(d, LayerOptions{Blur: k / 2}, func(d *core.Drawing) { square(6*k, 0xffa020)(d) })
				d.Restore()
				f.BackdropBlur(d, -20*k, 6*k, 40*k, 8*k, BackdropBlur{Radius: 2 * k})
			}
		}
		at := func(place Place, k float32) *image.RGBA {
			return render(spaced(nil, func(d *core.Drawing, f Frame, s *Space) {
				s.Layer(d, place, LayerOptions{}, draw(f, k))
			}))
		}
		z := float32(60 / math.Tan(20*math.Pi/180) / 2)
		want := at(Place{X: 80, Y: 60}, 2)
		wantAlike(t, at(Place{X: 80, Y: 60, Z: z}, 1), want, 0.5, 6)
		wantAlike(t, at(Place{X: 80, Y: 60, Scale: 2}, 1), want, 0.5, 6)
		wantAlike(t, at(Place{X: 80, Y: 60, Scale: 2, RotateY: 0.1}, 1), want, 1.7, 40)
	})
}

// TestCameraLeavesTheFrame checks that the vignette and the grain of a layer
// stay on the frame wherever the camera shows the layer, and out of its lens.
func TestCameraLeavesTheFrame(t *testing.T) {
	grade := LayerOptions{Grade: Grade{Vignette: Vignette{Strength: 0.7, Start: 0.2}, Grain: Grain{Strength: 0.06, Size: 2}}}
	gray := func(d *core.Drawing) { d.SetFillColor(core.RGB(0x808080)).FillRect(-2000, -2000, 4000, 4000) }
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		at := func(place Place, aperture float32) *image.RGBA {
			return render(spaced(func(c *Camera) { c.Aperture, c.Focus = aperture, 50 }, func(d *core.Drawing, f Frame, s *Space) {
				s.Layer(d, place, grade, gray)
			}))
		}
		want := at(Place{}, 0)
		for _, place := range []Place{{}, {X: 30, Z: 40, RotateZ: 20}, {X: 80, Y: 60, RotateY: 30}} {
			for _, aperture := range []float32{0, 12} {
				if _, most := diff(at(place, aperture), want, 0); most > 2 {
					t.Errorf("at %+v, aperture %v, the vignette or grain differs by %d", place, aperture, most)
				}
			}
		}
	})
}

// TestCameraMovesSmoothly pushes slowly in on small letters, a hairline and
// tilted ones, which must move evenly from frame to frame.
func TestCameraMovesSmoothly(t *testing.T) {
	const frames = 14
	for tilt, uneven := range map[float32]float64{0: 0.05, 10: 0.12} {
		comp := spaced(nil, nil)
		comp.Width, comp.Height, comp.Scale, comp.Frames, comp.Background = 640, 160, 2, frames, core.RGB(0)
		comp.Draw = func(d *core.Drawing, f Frame) {
			cam := f.Camera()
			cam.Position.Z -= 1 + float32(f.Exact)*0.06
			f.Space(d, cam, func(d *core.Drawing, s *Space) {
				s.Layer(d, Place{X: 160, Y: 40, RotateY: tilt}, LayerOptions{}, func(d *core.Drawing) {
					d.SetFillColor(core.RGB(0xffffff)).FillText("S m a l l t e x t", -140, 0, core.Font{Size: 11})
					d.FillRect(60, -10, 0.5, 20)
				})
			})
		}
		needRenderer(t)
		var at [frames][]float64
		for i, img := range compositeOn(t, comp, frames, false, false) {
			// Letters stand apart.
			from := -1
			for x := range comp.Width {
				empty := true
				for y := range comp.Height {
					empty = empty && img.RGBAAt(x, y).R < 2
				}
				if from < 0 && !empty {
					from = x
				} else if from >= 0 && empty {
					middle, _, _ := middleOf(img, image.Rect(from, 0, x, comp.Height))
					at[i], from = append(at[i], middle), -1
				}
			}
			if len(at[i]) != len(at[0]) || len(at[i]) < 9 {
				t.Fatalf("tilted by %v, frame %d has %d letters, the first %d", tilt, i, len(at[i]), len(at[0]))
			}
		}
		for i := 1; i+1 < frames; i++ {
			for j := range at[i] {
				if off := at[i+1][j] - 2*at[i][j] + at[i-1][j]; math.Abs(off) > uneven {
					t.Errorf("tilted by %v, letter %d moves by %.3f pixels at frame %d and %.3f before", tilt, j, at[i+1][j]-at[i][j], i, at[i][j]-at[i-1][j])
				}
			}
		}
	}
}

// TestCameraDoesNotAlias checks that a fine pattern averages out far away and
// steeply tilted, drawn as shapes and as a picture.
func TestCameraDoesNotAlias(t *testing.T) {
	stripes := func(d *core.Drawing) {
		d.SetFillColor(core.RGB(0xffffff))
		for i := range 100 {
			d.FillRect(0, float32(i)*2, 200, 1)
		}
	}
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		for name, draw := range map[string]func(d *core.Drawing, f Frame){
			"shapes":  func(d *core.Drawing, f Frame) { d.Translate(-100, -100); stripes(d) },
			"picture": func(d *core.Drawing, f Frame) { d.DrawImage(f.Picture(200, 200, stripes), -100, -100) },
		} {
			for place, r := range map[Place]image.Rectangle{
				{X: 80, Y: 60, Z: -1500}:                         image.Rect(72, 52, 88, 68),
				{X: 80, Y: 60, Z: -800, RotateX: 30}:             image.Rect(70, 50, 90, 70),
				{X: 80, Y: 60, Z: -200, RotateX: 82}:             image.Rect(60, 58, 100, 62),
				{X: 80, Y: 60, Z: -900, RotateZ: 30, RotateY: 5}: image.Rect(72, 52, 88, 68),
			} {
				c := spaced(nil, func(d *core.Drawing, f Frame, s *Space) {
					s.Layer(d, place, LayerOptions{}, func(d *core.Drawing) { draw(d, f) })
				})
				c.Background = core.RGB(0)
				img := render(c)
				for y := r.Min.Y; y < r.Max.Y; y++ {
					for x := r.Min.X; x < r.Max.X; x++ {
						if v := img.RGBAAt(x, y).R; v < 128-30 || v > 128+30 {
							t.Fatalf("%s at %+v are %d at %d, %d, want about 128", name, place, v, x, y)
						}
					}
				}
			}
		}
	})
}

// TestCameraBlursMotion checks that each sample of motion blur has a camera of
// its own.
func TestCameraBlursMotion(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		c := spaced(nil, nil)
		c.Background, c.Frames, c.MotionBlur = core.RGB(0), 2, MotionBlur{Samples: 4, Shutter: 360}
		c.Draw = func(d *core.Drawing, f Frame) {
			cam := f.Camera()
			cam.Position.X -= float32(f.Exact) * 40
			cam.Target.X = cam.Position.X
			f.Space(d, cam, func(d *core.Drawing, s *Space) {
				s.Layer(d, Place{X: 40, Y: 60}, LayerOptions{}, square(5, 0xffffff))
			})
		}
		img := render(c)
		// It shows at four places, 10 points apart.
		seen := 0
		for x := range 160 {
			if v := img.RGBAAt(x, 60).R; v > 50 && v < 78 {
				seen++
			}
		}
		if seen != 40 {
			t.Errorf("a quarter of the light falls on %d pixels, want 40", seen)
		}
	})
}

// TestCheckLooksThroughCamera checks that texts are judged where and as large as
// a camera shows them.
func TestCheckLooksThroughCamera(t *testing.T) {
	space := func(place Place) func(d *core.Drawing, f Frame) {
		return func(d *core.Drawing, f Frame) {
			f.Space(d, f.Camera(), func(d *core.Drawing, s *Space) {
				s.Layer(d, place, LayerOptions{}, func(d *core.Drawing) { title(d, "Placed", 0, 0) })
			})
		}
	}
	d := newDrawing()
	wide := float64(d.MeasureText("Placed", checkFont))
	focal := 90 / math.Tan(20*math.Pi/180)
	z := float32(focal / 2)

	// Twice as large, from the middle of the frame past its right side.
	f := only(t, checked(t, CheckOptions{}, space(Place{X: 220, Y: 90, Z: z})), TextOutside, "Placed")
	if past := 2*wide - 40; math.Abs(f.Value-past) > 5 || math.Abs(float64(f.Box.Origin.X)-280) > 1 || math.Abs(float64(f.Box.Size.Width)-2*wide) > 2 {
		t.Errorf("found %v, want it 280 points from the left, %v wide and %v outside", f, 2*wide, past)
	}
	// Turned upright, it ends nearer to the viewer.
	f = only(t, checked(t, CheckOptions{}, space(Place{X: 160, Y: 150, RotateX: 60, RotateZ: 90})), TextOutside, "Placed")
	down := 90 + (60+wide*0.5)*focal/(focal-wide*math.Sqrt(3)/2)
	if past := down - 180; math.Abs(f.Value-past) > 5 {
		t.Errorf("found %v, want it %v outside", f, past)
	}
	// Behind the camera and half as large, there is nothing to find.
	for _, place := range []Place{{X: 160, Y: 90, Z: 3 * z}, {X: 100, Y: 90, Z: -float32(focal)}} {
		if found := checked(t, CheckOptions{}, space(place)); len(found) > 0 {
			t.Errorf("at %+v there is %v", place, found)
		}
	}
}

// TestCameraInTransition checks that spaces look the same between scenes and in
// a layer drawn elsewhere.
func TestCameraInTransition(t *testing.T) {
	scene := func(c uint32) Scene {
		return Scene{Frames: 20, Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0x101010)).FillRect(0, 0, 80, 40)
			f.Space(d, f.Camera(), func(d *core.Drawing, s *Space) {
				s.Layer(d, Place{X: 40, Y: 20, RotateY: 40}, LayerOptions{}, square(16, c))
			})
		}}
	}
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		for _, p := range []Presentation{Fade(), Flip(FromLeft)} {
			s := Series{Scenes: []Scene{scene(0xff0000), scene(0x0000ff)}, Transitions: []Transition{{Frames: 10, Present: p}}}
			plain := render(Composition{Width: 80, Height: 40, Frames: 14, Draw: s.Draw})
			if c := plain.RGBAAt(40, 20); int(c.R)+int(c.B) < 150 {
				t.Errorf("mid-transition is %v, want the layers' colors", c)
			}
			moved := render(Composition{Width: 100, Height: 60, Frames: 14, Draw: func(d *core.Drawing, f Frame) {
				f.Size = core.Size{Width: 80, Height: 40}
				d.Translate(16, 16)
				f.Layer(d, LayerOptions{}, func(d *core.Drawing) { s.Draw(d, f) })
			}})
			for _, x := range []int{8, 25, 40, 55, 72} {
				wantPixel(t, moved, x+16, 36, plain.RGBAAt(x, 20), 3)
			}
		}
	})
}

// TestPlayerShowsSpaces checks that the preview shows what a camera sees.
func TestPlayerShowsSpaces(t *testing.T) {
	needRenderer(t)
	comp := spaced(func(c *Camera) { c.Aperture, c.Focus = 10, 100 }, func(d *core.Drawing, f Frame, s *Space) {
		s.Layer(d, Place{X: 80, Y: 60, Z: -160, RotateY: 20}, LayerOptions{}, square(40, 0xffffff))
	})
	comp.Frames = 1
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c := NewPlayer(cx, comp).Canvas()
		c.TestID, c.Class = "preview", "w-[160px] h-[120px]"
		return c
	})
	app.Advance(0)
	for _, img := range app.Find("preview").Drawing.Images {
		if img.Pixels != nil {
			wantPixel(t, img.Pixels, 80, 60, color.RGBA{255, 255, 255, 255}, 1)
			wantPixel(t, img.Pixels, 30, 60, color.RGBA{0x50, 0x60, 0x70, 255}, 2)
			return
		}
	}
	t.Error("the preview shows no composited frame")
}

// TestSpaceErrors checks that what a space cannot draw fails its frame.
func TestSpaceErrors(t *testing.T) {
	needRenderer(t)
	nan := float32(math.NaN())
	fine := func(d *core.Drawing, f Frame, s *Space) { s.Layer(d, Place{}, LayerOptions{}, square(5, 0)) }
	for name, c := range map[string]struct {
		cam  func(c *Camera)
		draw func(d *core.Drawing, f Frame, s *Space)
		want string
	}{
		"zero camera":   {func(c *Camera) { *c = Camera{} }, fine, "start from Frame.Camera"},
		"no direction":  {func(c *Camera) { c.Target = c.Position }, fine, "stands on its target"},
		"flat view":     {func(c *Camera) { c.FOV = 180 }, fine, "not between 0 and 180"},
		"no number":     {func(c *Camera) { c.Roll = nan }, fine, "not one"},
		"negative lens": {func(c *Camera) { c.Aperture = -1 }, fine, "negative"},
		"no place": {nil, func(d *core.Drawing, f Frame, s *Space) {
			s.Layer(d, Place{X: nan}, LayerOptions{}, func(d *core.Drawing) {})
		}, "place is not one"},
		"painted on": {nil, func(d *core.Drawing, f Frame, s *Space) { fine(d, f, s); d.FillRect(0, 0, 10, 10) }, "holds only layers"},
		"unplaced":   {nil, func(d *core.Drawing, f Frame, s *Space) { f.Layer(d, LayerOptions{}, square(5, 0)) }, "holds only layers"},
		"elsewhere": {nil, func(d *core.Drawing, f Frame, s *Space) {
			f.Layer(d, LayerOptions{}, func(d *core.Drawing) { fine(d, f, s) })
		}, "another drawing"},
	} {
		if _, err := Still(spaced(c.cam, c.draw), 0, Options{}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: the frame gives %v, want an error with %q", name, err, c.want)
		}
	}
}

// TestSpaceOutsideRender checks that a space of a frame made by hand draws.
func TestSpaceOutsideRender(t *testing.T) {
	d := newDrawing()
	f := Frame{Size: core.Size{Width: 160, Height: 120}}
	f.Space(d, f.Camera(), func(d *core.Drawing, s *Space) { s.Layer(d, Place{Z: 5}, LayerOptions{}, square(5, 0)) })
	if len(d.Ops) == 0 {
		t.Error("a space outside a render draws nothing")
	}
}

// BenchmarkCamera measures a frame of the launch film's size with eight layers
// placed in depth, where there is no GPU on the software renderer.
func BenchmarkCamera(b *testing.B) {
	for _, aperture := range []float32{0, 30} {
		for _, tilt := range []float32{0, 15} {
			b.Run(fmt.Sprintf("aperture %v tilted %v", aperture, tilt), func(b *testing.B) {
				comp := Composition{Width: 1080, Height: 1512, Scale: 2, Frames: 1 << 20, FPS: 60, Draw: func(d *core.Drawing, f Frame) {
					cam := f.Camera()
					cam.Position.Z -= float32(math.Mod(f.Exact, 100)) * 0.5
					cam.Aperture = aperture
					f.Space(d, cam, func(d *core.Drawing, s *Space) {
						for i := range 8 {
							s.Layer(d, Place{X: 150 + float32(i%3)*120, Y: 120 + float32(i)*75, Z: float32(i-4) * 80, RotateY: tilt}, LayerOptions{}, func(d *core.Drawing) {
								d.SetFillColor(core.RGB(0x3060c0)).BeginPath().RoundRect(-110, -70, 220, 140, 16).Fill()
								d.SetFillColor(core.RGB(0xffffff)).FillText("Placed in depth", -90, -10, core.Font{Size: 22})
								d.FillText("Small print below the title", -90, 20, core.Font{Size: 12})
							})
						}
					})
				}}
				n := b.N
				b.ResetTimer()
				if err := Frames(b.Context(), Composition{Width: comp.Width, Height: comp.Height, Scale: comp.Scale, Frames: n, FPS: comp.FPS, Draw: comp.Draw}, Options{}, func(int, *image.RGBA) error { return nil }); err != nil {
					b.Fatal(err)
				}
			})
		}
	}
}
