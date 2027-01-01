package motion

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// onGPUs runs test on the software GPU and, where there is one, the hardware
// one: the renderers layers draw on.
func onGPUs(t *testing.T, test func(t *testing.T, render func(tl Timeline) *image.RGBA)) {
	for name, hardware := range map[string]bool{"software": false, "hardware": true} {
		t.Run(name, func(t *testing.T) {
			test(t, func(tl Timeline) *image.RGBA {
				tl = tl.orStill()
				return compositeOn(t, tl, tl.Frames(), hardware, false)[tl.Frames()-1]
			})
		})
	}
}

// wantPixel fails unless the pixel at x, y is within tol of want.
func wantPixel(t *testing.T, img *image.RGBA, x, y int, want color.RGBA, tol int) {
	t.Helper()
	c := img.RGBAAt(x, y)
	if max(absDiff(c.R, want.R), absDiff(c.G, want.G), absDiff(c.B, want.B), absDiff(c.A, want.A)) > tol {
		t.Errorf("pixel %d, %d is %v, want %v within %d", x, y, c, want, tol)
	}
}

// layerContent draws some of everything a layer may hold.
func layerContent(d *core.Drawing, f Frame) {
	d.SetFillColor(core.RGB(0x3060c0)).FillRect(20, 10, 60, 40)
	d.SetFillColor(core.RGBA(0xffc040, 0.6)).BeginPath().Arc(80, 40, 22, 0, 7, false).Fill()
	d.SetFillGradient(core.CanvasLinear(10, 0, 110, 0,
		core.GradientStop{Offset: 0, Color: core.RGB(0xff3060)},
		core.GradientStop{Offset: 1, Color: core.RGBA(0x30ff90, 0.2)})).BeginPath().RoundRect(12, 58, 90, 24, 8).Fill()
	d.SetFillColor(core.RGB(0xffffff)).FillText("Layer", 24, 40, core.Font{Size: 18})
	d.DrawImage(f.Picture(20, 20, func(d *core.Drawing) {
		d.SetFillColor(core.RGB(0x20c0a0)).BeginPath().Arc(10, 10, 9, 0, 7, false).Fill()
	}), 88, 8)
	// Drawn by the platform's rasterizer, in a state of its own.
	d.Save().SetShadow(core.RGBA(0, 0.7), 3, 2, 6).SetFillColor(core.RGB(0xf0f0f0)).FillRect(30, 62, 16, 12).Restore()
	d.Save().BeginPath().Arc(70, 70, 9, 0, 7, false).Clip()
	d.SetFillColor(core.RGB(0x202060)).FillRect(60, 60, 12, 20).Restore()
	d.Save().Translate(100, 60).Rotate(0.4).SetStrokeColor(core.RGB(0xe0e0ff)).SetLineWidth(3)
	d.BeginPath().Rect(-8, -8, 16, 16).Stroke().Restore()
}

// TestLayerKeepsItsPixels checks that a layer nothing is done to looks as its
// content drawn directly does, where it needs no surface and where it does.
func TestLayerKeepsItsPixels(t *testing.T) {
	places := map[string]func(d *core.Drawing){
		"as it is":     func(d *core.Drawing) {},
		"transformed":  func(d *core.Drawing) { d.Translate(30, -6).Rotate(0.2).Scale(0.9, 1.1) },
		"off the edge": func(d *core.Drawing) { d.Translate(-45.3, 31.7) },
		"clipped":      func(d *core.Drawing) { d.BeginPath().Rect(30, 20, 50, 45).Clip() },
		"in a circle":  func(d *core.Drawing) { d.BeginPath().Arc(60, 45, 30, 0, 7, false).Clip() },
	}
	draws := map[string]func(d *core.Drawing, f Frame){
		"inline": func(d *core.Drawing, f Frame) {
			f.Layer(d, LayerOptions{}, func(d *core.Drawing) { layerContent(d, f) })
		},
		// Over what is opaque, source-atop is source-over.
		"on a surface": func(d *core.Drawing, f Frame) {
			d.SetComposite(core.CompositeSourceAtop)
			f.Layer(d, LayerOptions{}, func(d *core.Drawing) { layerContent(d, f) })
		},
	}
	onGPUs(t, func(t *testing.T, render func(Timeline) *image.RGBA) {
		for place, at := range places {
			tl := func(draw func(d *core.Drawing, f Frame)) Timeline {
				return Timeline{Width: 120, Height: 90, Background: core.RGB(0x506070), Tracks: drawn(func(d *core.Drawing, f Frame) {
					d.Save()
					at(d)
					draw(d, f)
					d.Restore()
				})}
			}
			want := render(tl(layerContent))
			for name, draw := range draws {
				if over, most := diff(render(tl(draw)), want, 3); over > 150 || most > 60 {
					t.Errorf("%s %s: %d values differ from drawing directly, by up to %d", place, name, over, most)
				}
			}
		}
		moving := func(draw func(d *core.Drawing, f Frame)) Timeline {
			return Timeline{
				Width: 120, Height: 90, Duration: lasting(3), Background: core.RGB(0x506070), MotionBlur: MotionBlur{Samples: 4, Shutter: 360},
				Tracks: drawn(func(d *core.Drawing, f Frame) { draw(d.Translate(12*float32(f.Exact), 0), f) }),
			}
		}
		want := render(moving(layerContent))
		for name, draw := range draws {
			if over, most := diff(render(moving(draw)), want, 3); over > 150 || most > 60 {
				t.Errorf("motion blur %s: %d values differ from drawing directly, by up to %d", name, over, most)
			}
		}
	})
}

// TestLayerBlur checks blurred edges against the Gaussian they are, whatever
// the output scale and the transform, and past the frame's edge.
func TestLayerBlur(t *testing.T) {
	// edge is a white half plane right of x = 100 points, blurred by sigma.
	edge := func(scale int, sigma float32, place func(d *core.Drawing)) Timeline {
		return Timeline{Width: 200 * scale, Height: 40 * scale, Scale: float64(scale), Background: core.RGB(0), Tracks: drawn(func(d *core.Drawing, f Frame) {
			d.Translate(100, 20)
			place(d)
			f.Layer(d, LayerOptions{Blur: sigma}, func(d *core.Drawing) {
				d.SetFillColor(core.RGB(0xffffff)).FillRect(0, -400, 400, 800)
			})
		})}
	}
	still := func(d *core.Drawing) {}
	onGPUs(t, func(t *testing.T, render func(Timeline) *image.RGBA) {
		for _, c := range []struct {
			name  string
			scale int
			sigma float32
			place func(d *core.Drawing)
			want  float64
		}{
			{"sharp", 1, 0, still, 0.01},
			{"narrow", 1, 2, still, 2},
			{"narrow at scale 2", 2, 2, still, 2},
			{"wide", 1, 12, still, 12},
			{"wide at scale 2", 2, 12, still, 12},
			{"widest", 2, 30, still, 30},
			{"scaled", 2, 5, func(d *core.Drawing) { d.Scale(3, 3) }, 15},
			{"stretched", 2, 4, func(d *core.Drawing) { d.Scale(4, 0.5) }, 16},
			{"turned", 2, 10, func(d *core.Drawing) { d.Rotate(math.Pi) }, -10},
		} {
			img := render(edge(c.scale, c.sigma, c.place))
			worst := 0.0
			for x := range img.Bounds().Dx() {
				at := (float64(x)+0.5)/float64(c.scale) - 100
				want := 127.5 * (1 + math.Erf(at/c.want/math.Sqrt2))
				worst = max(worst, math.Abs(float64(img.RGBAAt(x, 20*c.scale).R)-want))
			}
			if worst > 4 {
				t.Errorf("%s: the edge strays %.1f levels from its Gaussian", c.name, worst)
			}
		}
		// A square wholly outside still shows its blur inside.
		img := render(Timeline{Width: 100, Height: 100, Background: core.RGB(0), Tracks: drawn(func(d *core.Drawing, f Frame) {
			f.Layer(d, LayerOptions{Blur: 10}, func(d *core.Drawing) { d.SetFillColor(core.RGB(0xffffff)).FillRect(-60, 0, 58, 100) })
		})})
		if c := img.RGBAAt(0, 50); c.R < 90 || c.R > 125 {
			t.Errorf("beside a blurred square outside the frame is %v, want a little under half", c)
		}
	})
}

// TestLayerBlurFollowsTransform checks the shape a blurred square spreads to
// under a transform that turns, stretches and leans it, by its moments.
func TestLayerBlurFollowsTransform(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Timeline) *image.RGBA) {
		for _, sigma := range []float32{2, 9} {
			m := matrix{2, 0.3, -0.2, 0.7, 0, 0}
			img := render(Timeline{Width: 241, Height: 121, Background: core.RGB(0), Tracks: drawn(func(d *core.Drawing, f Frame) {
				d.Translate(120, 60).Transform(float32(m[0]), float32(m[1]), float32(m[2]), float32(m[3]), 0, 0)
				f.Layer(d, LayerOptions{Blur: sigma}, func(d *core.Drawing) { d.SetFillColor(core.RGB(0xffffff)).FillRect(-sigma, -sigma, 2*sigma, 2*sigma) })
			})})
			var n, mx, my, xx, xy, yy float64
			for y := range 121 {
				for x := range 241 {
					v, px, py := float64(img.RGBAAt(x, y).R), float64(x)+0.5-120, float64(y)+0.5-60
					n, mx, my, xx, xy, yy = n+v, mx+v*px, my+v*py, xx+v*px*px, xy+v*px*py, yy+v*py*py
				}
			}
			// A square's own variance is a twelfth of its side's square.
			want := gaussianUnder(m, float64(sigma)*math.Sqrt(1+4.0/12))
			if near := 0.04*want.xx + 0.3; math.Hypot(mx/n, my/n) > 0.05 || math.Abs(xx/n-want.xx) > near || math.Abs(xy/n-want.xy) > near || math.Abs(yy/n-want.yy) > near {
				t.Errorf("blur %v lies at %.2f, %.2f with moments %.1f %.1f %.1f, want %.1f", sigma, mx/n, my/n, xx/n, xy/n, yy/n, want)
			}
		}
	})
}

// TestLayerDoesNotBand checks that a wide blur, a glow and a soft mask have no
// steps to see, as TestSlowGradientsHaveNoSteps does for gradients.
func TestLayerDoesNotBand(t *testing.T) {
	scenes := map[string]func(d *core.Drawing, f Frame){
		"blur": func(d *core.Drawing, f Frame) {
			f.Layer(d, LayerOptions{Blur: 160}, func(d *core.Drawing) { d.SetFillColor(core.RGB(0x282838)).FillRect(-600, 360, 1200, 900) })
		},
		"glow": func(d *core.Drawing, f Frame) {
			f.Layer(d, LayerOptions{Glow: Glow{Radius: 160, Strength: 0.12, Color: core.RGB(0xffffff)}}, func(d *core.Drawing) { d.SetFillColor(core.RGB(0x101018)).FillRect(-600, 360, 1200, 900) })
		},
		"mask": func(d *core.Drawing, f Frame) {
			f.Layer(d, LayerOptions{Mask: func(d *core.Drawing) {
				d.SetFillGradient(core.CanvasLinear(0, 0, 0, softH, core.GradientStop{Offset: 0, Color: core.RGB(0)}, core.GradientStop{Offset: 1, Color: core.RGBA(0, 0)})).FillRect(0, 0, softW, softH)
			}}, func(d *core.Drawing) { d.SetFillColor(core.RGB(0x282838)).FillRect(0, 0, softW, softH) })
		},
	}
	onGPUs(t, func(t *testing.T, render func(Timeline) *image.RGBA) {
		for name, draw := range scenes {
			if w := widest(render(Timeline{Width: softW, Height: softH, Background: core.RGB(0x101018), Tracks: drawn(draw)})); w > 24 {
				t.Errorf("%s shows a step %d pixels wide", name, w)
			}
		}
	})
}

func TestLayerFilters(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Timeline) *image.RGBA) {
		img := render(Timeline{Width: 60, Height: 20, Background: core.RGB(0xffffff), Tracks: drawn(func(d *core.Drawing, f Frame) {
			f.Layer(d, LayerOptions{Filters: []core.Filter{core.Grayscale(1)}}, func(d *core.Drawing) { d.SetFillColor(core.RGB(0xff0000)).FillRect(0, 0, 20, 20) })
			f.Layer(d, LayerOptions{Filters: []core.Filter{core.Invert(1), core.Fade(0.5)}}, func(d *core.Drawing) { d.SetFillColor(core.RGB(0xffff00)).FillRect(20, 0, 20, 20) })
		})})
		wantPixel(t, img, 10, 10, color.RGBA{54, 54, 54, 255}, 1)
		wantPixel(t, img, 30, 10, color.RGBA{128, 128, 255, 255}, 1)
		wantPixel(t, img, 50, 10, color.RGBA{255, 255, 255, 255}, 0)
	})
}

func TestLayerGlow(t *testing.T) {
	square := func(c uint32, x float32) func(d *core.Drawing) {
		return func(d *core.Drawing) { d.SetFillColor(core.RGB(c)).FillRect(x, 30, 20, 20) }
	}
	scene := func(bg uint32, g Glow, draws ...func(d *core.Drawing)) Timeline {
		return Timeline{Width: 80, Height: 80, Background: core.RGB(bg), Tracks: drawn(func(d *core.Drawing, f Frame) {
			f.Layer(d, LayerOptions{Glow: g}, func(d *core.Drawing) {
				for _, draw := range draws {
					draw(d)
				}
			})
		})}
	}
	onGPUs(t, func(t *testing.T, render func(Timeline) *image.RGBA) {
		lit := render(scene(0, Glow{Radius: 6, Strength: 1}, square(0xff8000, 30)))
		if c := lit.RGBAAt(26, 40); c.R < 40 || c.G < 15 || c.B != 0 || c.R < c.G {
			t.Errorf("beside a glowing square is %v, want its color, dimmer", c)
		}
		if c := render(scene(0, Glow{Radius: 6}, square(0xff8000, 30))).RGBAAt(26, 40); c != (color.RGBA{0, 0, 0, 255}) {
			t.Errorf("a glow without strength leaves %v", c)
		}
		if c := render(scene(0, Glow{Radius: 6, Strength: 1, Color: core.RGB(0x0000ff)}, square(0xff8000, 30))).RGBAAt(26, 40); c.B < 40 || c.R != 0 {
			t.Errorf("beside a square with a blue glow is %v", c)
		}
		// Only the bright square glows, at the threshold and not past it.
		g := Glow{Radius: 3, Strength: 1, Threshold: 0.6}
		img := render(scene(0, g, square(0xffffff, 10), square(0x606060, 50)))
		if bright, dark := img.RGBAAt(8, 40), img.RGBAAt(48, 40); bright.R < 40 || dark.R != 0 {
			t.Errorf("beside a bright and a dark square are %v and %v", bright, dark)
		}
		wantPixel(t, img, 60, 40, color.RGBA{0x60, 0x60, 0x60, 255}, 1)
		// Light never darkens, on whatever it falls.
		for _, bg := range []uint32{0, 0x406080, 0xf0e8d0, 0xffffff} {
			for _, g := range []Glow{{Radius: 6, Strength: 1}, {Radius: 6, Strength: 3, Color: core.RGB(0x300000)}, {Radius: 2, Strength: 0.4, Threshold: 0.2}} {
				with, without := render(scene(bg, g, square(0x804020, 30))), render(scene(bg, Glow{}, square(0x804020, 30)))
				for i, v := range with.Pix {
					if int(v) < int(without.Pix[i])-1 {
						t.Fatalf("a glow over %06x darkens %d to %d", bg, without.Pix[i], v)
					}
				}
			}
		}
	})
}

func TestLayerShadow(t *testing.T) {
	scene := func(alpha float32) Timeline {
		return Timeline{Width: 100, Height: 60, Background: core.RGB(0xffffff), Tracks: drawn(func(d *core.Drawing, f Frame) {
			d.SetAlpha(alpha).SetShadow(core.RGB(0), 20, 0, 0)
			f.Layer(d, LayerOptions{}, func(d *core.Drawing) {
				d.SetFillColor(core.RGB(0xff0000)).FillRect(10, 10, 30, 40)
				d.SetFillColor(core.RGB(0x0000ff)).FillRect(30, 10, 30, 40)
			})
		})}
	}
	onGPUs(t, func(t *testing.T, render func(Timeline) *image.RGBA) {
		img := render(scene(1))
		wantPixel(t, img, 20, 30, color.RGBA{255, 0, 0, 255}, 0)
		wantPixel(t, img, 50, 30, color.RGBA{0, 0, 255, 255}, 0)
		wantPixel(t, img, 70, 30, color.RGBA{0, 0, 0, 255}, 0)
		// It fades as one: neither shape shows the other or the shadow.
		img = render(scene(0.5))
		wantPixel(t, img, 35, 30, color.RGBA{128, 128, 255, 255}, 1)
		wantPixel(t, img, 50, 30, color.RGBA{128, 128, 255, 255}, 1)
		wantPixel(t, img, 70, 30, color.RGBA{128, 128, 128, 255}, 1)

		// NSGo's blur is twice the deviation, whatever the transform.
		img = render(Timeline{Width: 200, Height: 60, Background: core.RGB(0xffffff), Tracks: drawn(func(d *core.Drawing, f Frame) {
			d.SetShadow(core.RGB(0), 100, 0, 20).Scale(2, 2)
			f.Layer(d, LayerOptions{}, func(d *core.Drawing) { d.SetFillColor(core.RGB(0xff0000)).FillRect(-100, -100, 125, 300) })
		})})
		for _, x := range []int{130, 145, 150, 160, 170} {
			v := uint8(math.Round(127.5 * (1 + math.Erf((float64(x)+0.5-150)/10/math.Sqrt2))))
			wantPixel(t, img, x, 30, color.RGBA{v, v, v, 255}, 4)
		}
	})
}

// blended returns src over dst by the W3C's Compositing and Blending formulas,
// premultiplied.
func blended(op core.CompositeOp, src, dst core.Color) color.RGBA {
	s, d := colorComponents(src), colorComponents(dst)
	as, ad := float64(s[3]), float64(d[3])
	mix := func(i int) uint8 {
		cs, cb := float64(s[i]), float64(d[i])
		var b float64
		switch {
		case op == core.CompositeColorDodge && cs < 1:
			b = min(1, cb/(1-cs))
		case op == core.CompositeColorDodge && cb > 0, op == core.CompositeColorBurn && cb == 1:
			b = 1
		case op == core.CompositeColorBurn && cs > 0:
			b = 1 - min(1, (1-cb)/cs)
		case op == core.CompositeSoftLight && cs <= 0.5:
			b = cb - (1-2*cs)*cb*(1-cb)
		case op == core.CompositeSoftLight:
			g := math.Sqrt(cb)
			if cb <= 0.25 {
				g = ((16*cb-12)*cb + 4) * cb
			}
			b = cb + (2*cs-1)*(g-cb)
		}
		return uint8(math.Round(255 * (as*(1-ad)*cs + ad*(1-as)*cb + as*ad*b)))
	}
	return color.RGBA{mix(0), mix(1), mix(2), uint8(math.Round(255 * (as + ad - as*ad)))}
}

// TestLayerComposites checks every composite operator and blend mode against
// the platform's rasterizer, or the W3C's formulas where platforms disagree.
func TestLayerComposites(t *testing.T) {
	needRenderer(t)
	const cell = 12
	colors := []core.Color{core.RGB(0xe08020), core.RGBA(0x3060ff, 0.5), core.RGB(0x181818), core.RGB(0xf0fff0), core.RGBA(0x40d070, 0.8)}
	scene := func(op core.CompositeOp, layer bool) Timeline {
		return Timeline{Width: cell * (len(colors) + 1), Height: cell * (len(colors) + 1), Transparent: true, Tracks: drawn(func(d *core.Drawing, f Frame) {
			for i, c := range colors {
				d.SetFillColor(c).FillRect(float32(i*cell), 0, cell, float32(cell*(len(colors)+1)))
			}
			d.SetComposite(op)
			for i, c := range colors {
				// Each row alone, as some operators clear all else.
				d.Save().BeginPath().Rect(0, float32(i*cell), float32(cell*(len(colors)+1)), cell).Clip()
				row := func(d *core.Drawing) {
					d.SetFillColor(c).FillRect(cell, float32(i*cell), float32(cell*len(colors)), cell)
				}
				if layer {
					f.Layer(d, LayerOptions{}, row)
				} else {
					row(d)
				}
				d.Restore()
			}
		})}
	}
	onGPUs(t, func(t *testing.T, render func(Timeline) *image.RGBA) {
		for op := core.CompositeSourceOver; op <= core.CompositeLuminosity; op++ {
			got, want := render(scene(op, true)), renderCPU(t, scene(op, false), 0)
			for y := cell / 2; y < got.Rect.Dy(); y += cell {
				for x := cell / 2; x < got.Rect.Dx(); x += cell {
					a, b := got.RGBAAt(x, y), want.RGBAAt(x, y)
					if op == core.CompositeCopy && x < cell && y < cell*len(colors) {
						// Beside what is drawn copy clears, which not every
						// platform's rasterizer does.
						b = color.RGBA{}
					}
					if op == core.CompositeColorDodge || op == core.CompositeColorBurn || op == core.CompositeSoftLight {
						// CoreGraphics has formulas of its own for these.
						if x >= cell && max(x, y) < cell*len(colors) {
							b = blended(op, colors[y/cell], colors[x/cell])
						}
					}
					if max(absDiff(a.R, b.R), absDiff(a.G, b.G), absDiff(a.B, b.B), absDiff(a.A, b.A)) > 3 {
						t.Errorf("%s of %v on %v is %v, want %v", op.Name(), y/cell, x/cell, a, b)
					}
				}
			}
		}
	})
}

func TestLayerMask(t *testing.T) {
	scene := func(by MaskChannel, mask func(d *core.Drawing, f Frame), opts LayerOptions) Timeline {
		return Timeline{Width: 100, Height: 40, Background: core.RGB(0), Tracks: drawn(func(d *core.Drawing, f Frame) {
			opts := opts
			opts.MaskBy, opts.Mask = by, func(d *core.Drawing) { mask(d, f) }
			f.Layer(d, opts, func(d *core.Drawing) { d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, 100, 40) })
		})}
	}
	bars := func(d *core.Drawing, f Frame) {
		for i, c := range []core.Color{core.RGB(0), core.RGB(0xffffff), core.RGBA(0xffffff, 0.5), core.RGB(0x00ff00)} {
			d.SetFillColor(c).FillRect(float32(i*20), 0, 20, 40)
		}
	}
	gray := func(v uint8) color.RGBA { return color.RGBA{v, v, v, 255} }
	onGPUs(t, func(t *testing.T, render func(Timeline) *image.RGBA) {
		for by, want := range map[MaskChannel][5]uint8{MaskAlpha: {255, 255, 128, 255, 0}, MaskLuminance: {0, 255, 128, 182, 0}} {
			img := render(scene(by, bars, LayerOptions{}))
			for i, v := range want {
				wantPixel(t, img, i*20+10, 20, gray(v), 1)
			}
		}
		// A gradient gives a soft edge, and a layer in the mask another.
		img := render(scene(MaskAlpha, func(d *core.Drawing, f Frame) {
			d.SetFillGradient(core.CanvasLinear(0, 0, 100, 0, core.GradientStop{Offset: 0, Color: core.RGB(0)}, core.GradientStop{Offset: 1, Color: core.RGBA(0, 0)})).FillRect(0, 0, 100, 40)
		}, LayerOptions{}))
		for _, x := range []int{5, 50, 90} {
			wantPixel(t, img, x, 20, gray(uint8(255-2.55*(float64(x)+0.5))), 2)
		}
		img = render(scene(MaskAlpha, func(d *core.Drawing, f Frame) {
			f.Layer(d, LayerOptions{Blur: 8}, func(d *core.Drawing) { d.FillRect(-100, -100, 150, 300) })
		}, LayerOptions{}))
		wantPixel(t, img, 5, 20, gray(255), 1)
		wantPixel(t, img, 50, 20, gray(121), 4)
		wantPixel(t, img, 95, 20, gray(0), 1)
		// The mask hides glow and shadow as well, and nothing hides all.
		img = render(scene(MaskAlpha, func(d *core.Drawing, f Frame) { d.FillRect(0, 0, 50, 40) }, LayerOptions{Glow: Glow{Radius: 10, Strength: 2}}))
		wantPixel(t, img, 60, 20, gray(0), 0)
		img = render(scene(MaskAlpha, func(d *core.Drawing, f Frame) {}, LayerOptions{}))
		wantPixel(t, img, 50, 20, gray(0), 0)
	})
}

// TestLayerNests checks layers in layers, in a round clip, and what blurs its
// backdrop in a layer.
func TestLayerNests(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Timeline) *image.RGBA) {
		img := render(Timeline{Width: 120, Height: 60, Background: core.RGB(0xffffff), Tracks: drawn(func(d *core.Drawing, f Frame) {
			d.Save().Translate(10, 0).SetAlpha(0.5)
			f.Layer(d, LayerOptions{Filters: []core.Filter{core.Invert(1)}}, func(d *core.Drawing) {
				d.Translate(10, 10).SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, 40, 40)
				d.SetAlpha(0.5)
				f.Layer(d, LayerOptions{Filters: []core.Filter{core.Invert(1)}}, func(d *core.Drawing) {
					d.SetFillColor(core.RGB(0x00ffff)).FillRect(20, 0, 40, 40)
				})
			})
			d.Restore()
			d.Save().BeginPath().Arc(100, 30, 15, 0, 7, false).Clip()
			f.Layer(d, LayerOptions{Blur: 1}, func(d *core.Drawing) { d.SetFillColor(core.RGB(0x00ff00)).FillRect(70, 0, 60, 60) })
			d.Restore()
		})})
		wantPixel(t, img, 25, 30, color.RGBA{128, 128, 128, 255}, 1)
		// Red at half over white is inverted to cyan at half over black.
		wantPixel(t, img, 45, 30, color.RGBA{128, 191, 191, 255}, 1)
		wantPixel(t, img, 65, 30, color.RGBA{191, 255, 255, 255}, 1)
		wantPixel(t, img, 100, 30, color.RGBA{0, 255, 0, 255}, 0)
		wantPixel(t, img, 87, 17, color.RGBA{255, 255, 255, 255}, 0)

		// Glass fading in shows what is behind the layer from the start.
		behind := func(inLayer bool) Timeline {
			return Timeline{Width: 120, Height: 80, Tracks: drawn(func(d *core.Drawing, f Frame) {
				d.SetFillColor(core.RGB(0xd04020)).FillRect(0, 0, 60, 80)
				d.SetFillColor(core.RGB(0x2060e0)).FillRect(60, 0, 60, 80)
				blur := func(d *core.Drawing) { f.BackdropBlur(d, 10, 10, 100, 60, BackdropBlur{Radius: 8}) }
				if !inLayer {
					blur(d)
					return
				}
				d.SetComposite(core.CompositeSourceAtop)
				f.Layer(d, LayerOptions{}, func(d *core.Drawing) { f.Layer(d.SetComposite(core.CompositeLighter), LayerOptions{}, blur) })
			})}
		}
		if over, most := diff(render(behind(true)), render(behind(false)), 3); over > 0 {
			t.Errorf("a backdrop blur two layers deep differs in %d values, by up to %d", over, most)
		}
	})
}

// TestLayerInTransition checks layers in the scenes of a transition, and a
// transition in a layer.
func TestLayerInTransition(t *testing.T) {
	scene := func(c uint32) Draw {
		return func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0x101010)).FillRect(0, 0, 80, 40)
			f.Layer(d, LayerOptions{Blur: 0.5, Glow: Glow{Radius: 4, Strength: 0.5}}, func(d *core.Drawing) { d.SetFillColor(core.RGB(c)).FillRect(20, 10, 40, 20) })
		}
	}
	onGPUs(t, func(t *testing.T, render func(Timeline) *image.RGBA) {
		for _, p := range []Presentation{Fade(), BlurFade(4), Flip(FromLeft)} {
			s := Timeline{Width: 80, Height: 40, Tracks: crossing(20, 10, Transition{Present: p}, scene(0xff0000), scene(0x0000ff))}
			s.Duration = lasting(14)
			plain := render(s)
			if c := plain.RGBAAt(40, 20); int(c.R)+int(c.B) < 150 {
				t.Errorf("mid-transition is %v, want the layers' colors", c)
			}
			moved := render(Timeline{Width: 100, Height: 60, Duration: lasting(14), Tracks: drawn(func(d *core.Drawing, f Frame) {
				f.Size = core.Size{Width: 80, Height: 40}
				d.Translate(16, 16).SetComposite(core.CompositeSourceAtop)
				f.Layer(d, LayerOptions{}, func(d *core.Drawing) { s.draw(d, f) })
			})})
			for _, x := range []int{8, 25, 40, 55, 72} {
				wantPixel(t, moved, x+16, 36, plain.RGBAAt(x, 20), 3)
			}
		}
	})
}

// TestLayerRenderersAgree compares the hardware's pixels with the software's
// for a frame with all layers do.
func TestLayerRenderersAgree(t *testing.T) {
	tl := Timeline{Width: 480, Height: 270, Scale: 2, Duration: lasting(1), Background: core.RGB(0x203048), Tracks: drawn(func(d *core.Drawing, f Frame) {
		content := func(d *core.Drawing) { layerContent(d, f) }
		f.Layer(d, LayerOptions{Blur: 1.5, Glow: Glow{Radius: 9, Strength: 0.8, Threshold: 0.4}}, content)
		d.Save().Translate(110, 10).Rotate(0.3).SetAlpha(0.8).SetShadow(core.RGBA(0, 0.6), 4, 6, 12)
		f.Layer(d, LayerOptions{Filters: []core.Filter{core.HueRotate(80)}}, content)
		d.Restore()
		d.Save().Translate(10, 60).SetComposite(core.CompositeSoftLight)
		f.Layer(d, LayerOptions{Blur: 12, MaskBy: MaskLuminance, Mask: func(d *core.Drawing) { softGlow(d, 120, 90, 60, 45, 50, core.RGB(0xffffff)) }}, content)
		d.Restore()
	})}
	soft, hard := compositeOn(t, tl, 1, false, true)[0], compositeOn(t, tl, 1, true, true)[0]
	// A pixel whose center lies on a shape's edge may fall to either side.
	if over, most := diff(hard, soft, 2); over > 10 {
		t.Errorf("%d values differ, by up to %d", over, most)
	}
}

// TestLayersShareSurfaces checks that layers beside one another draw on the
// same surfaces, frame after frame.
func TestLayersShareSurfaces(t *testing.T) {
	needRenderer(t)
	tl := Timeline{Width: 300, Height: 200, Duration: lasting(1), Tracks: drawn(func(d *core.Drawing, f Frame) {
		for i := range 12 {
			d.Save().Translate(float32(i%4)*70, float32(i/4)*60)
			f.Layer(d, LayerOptions{Blur: 2, Glow: Glow{Radius: 4, Strength: 1}}, func(d *core.Drawing) { d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, 40, 30) })
			d.Restore()
		}
	})}
	c, err := newCompositor(tl.Width, tl.Height, 1, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	count := func() (n int) {
		for _, free := range c.free {
			n += len(free)
		}
		return n
	}
	for range 2 {
		fx := newEffects()
		drawings, err := tl.record(0, newPictures(1, false), fx)
		if err != nil {
			t.Fatal(err)
		}
		steps, err := tl.plan(drawings[0], nil, fx.take())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.composite([][]step{steps}); err != nil {
			t.Fatal(err)
		}
		if n := count(); n > 6 {
			t.Fatalf("12 layers hold %d surfaces", n)
		}
	}
	for range keepSurface + 1 {
		if _, err := c.composite([][]step{nil}); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(); n != 0 {
		t.Errorf("%d surfaces stay after no layer drew for a while", n)
	}
}

func TestPictureHoldsNoLayer(t *testing.T) {
	needRenderer(t)
	_, err := Still(Timeline{Width: 20, Height: 20, Tracks: drawn(func(d *core.Drawing, f Frame) {
		d.DrawImage(f.Picture(20, 20, func(d *core.Drawing) { f.Layer(d, LayerOptions{Blur: 2}, func(d *core.Drawing) {}) }), 0, 0)
	})}, 0, Options{})
	if err == nil || !strings.Contains(err.Error(), "picture cannot hold a layer") {
		t.Errorf("a layer in a picture gives %v", err)
	}
}

// TestLayerOutsideRender checks that a layer of a frame made by hand draws.
func TestLayerOutsideRender(t *testing.T) {
	d := newDrawing()
	Frame{}.Layer(d, LayerOptions{Blur: 4}, func(d *core.Drawing) { d.FillRect(0, 0, 10, 10) })
	if len(d.Ops) == 0 {
		t.Error("a layer outside a render draws nothing")
	}
}

// TestCheckLooksIntoLayers checks that texts in layers are judged where they
// are drawn, and not when a mask hides them.
func TestCheckLooksIntoLayers(t *testing.T) {
	found := checked(t, CheckOptions{}, func(d *core.Drawing, f Frame) {
		d.Save().Translate(200, 0)
		f.Layer(d, LayerOptions{Glow: Glow{Radius: 3, Strength: 0.2}}, func(d *core.Drawing) {
			d.Translate(80, 0)
			f.Layer(d, LayerOptions{}, func(d *core.Drawing) { title(d, "Cut off", 0, 60) })
		})
		d.Restore()
		f.Layer(d, LayerOptions{Blur: 0.2}, func(d *core.Drawing) {
			d.SetFillColor(core.RGB(0x282828)).FillText("Too dark", 20, 120, checkFont)
		})
		f.Layer(d, LayerOptions{Mask: func(d *core.Drawing) { d.FillRect(0, 0, 10, 10) }}, func(d *core.Drawing) { title(d, "Hidden", 280, 160) })
		f.Layer(d, LayerOptions{}, func(d *core.Drawing) { title(d, "Fine", 20, 40) })
	})
	if len(found) != 2 || found[0].Problem != TextOutside || found[0].Text != "Cut off" || found[1].Problem != TextFaint || found[1].Text != "Too dark" {
		t.Fatalf("found %v, want one text cut off and one too dark", found)
	}
	if x := found[0].Box.Origin.X; x < 279 || x > 281 {
		t.Errorf("found at %v, want 280 points from the left", found[0].Box)
	}
}

// TestPlayerShowsLayers checks that the preview composites layers.
func TestPlayerShowsLayers(t *testing.T) {
	needRenderer(t)
	tl := Timeline{Width: 60, Height: 40, Duration: lasting(1), Background: core.RGB(0), Tracks: drawn(func(d *core.Drawing, f Frame) {
		f.Layer(d, LayerOptions{Blur: 6}, func(d *core.Drawing) { d.SetFillColor(core.RGB(0xffffff)).FillRect(30, -50, 100, 200) })
	})}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		c := NewPlayer(cx, tl).Canvas()
		c.TestID, c.Class = "preview", "w-[60px] h-[40px]"
		return c
	})
	app.Advance(0)
	for _, img := range app.Find("preview").Drawing.Images {
		if img.Pixels != nil {
			wantPixel(t, img.Pixels, 30, 20, color.RGBA{132, 132, 132, 255}, 4)
			return
		}
	}
	t.Error("the preview shows no composited frame")
}

// BenchmarkLayer measures a frame of the launch film's size with a layer, where
// there is no GPU on the software renderer.
func BenchmarkLayer(b *testing.B) {
	for _, radius := range []float32{0, 4, 60} {
		b.Run(fmt.Sprint("blur ", radius), func(b *testing.B) {
			tl := Timeline{Width: 1080, Height: 1512, Scale: 2, Tracks: drawn(func(d *core.Drawing, f Frame) {
				f.Layer(d, LayerOptions{Blur: radius}, func(d *core.Drawing) {
					d.SetFillColor(core.RGB(0xff8800)).BeginPath().RoundRect(100, 200, 340, 300, 40).Fill()
				})
			})}
			for b.Loop() {
				if _, err := Still(tl, 0, Options{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
