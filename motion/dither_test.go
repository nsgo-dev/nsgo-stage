package motion

import (
	"image"
	"math"
	"runtime"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// compositeOn renders frames 0 up to n of tl on the GPU compositor, the
// software one unless hardware is set, rounding what is soft too if round is.
func compositeOn(t *testing.T, tl Timeline, n int, hardware, round bool) []*image.RGBA {
	t.Helper()
	needRenderer(t)
	_, clear := tl.clearColor()
	c, err := newCompositor(tl.Width, tl.Height, tl.MotionBlur.Samples, clear, !hardware)
	if gpuLost(err) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	pics, fx := newPictures(tl.scale(), false), newEffects()
	var out []*image.RGBA
	for i := range n {
		drawings, err := tl.record(i, pics, fx)
		if err != nil {
			t.Fatal(err)
		}
		drawn, effects := pics.take(i+1), fx.take()
		samples := make([][]step, len(drawings))
		for s, d := range drawings {
			if samples[s], err = tl.plan(d, drawn, effects); err != nil {
				t.Fatal(err)
			}
			for i := range samples[s] {
				if round {
					samples[s][i].soft = box{}
				}
			}
		}
		img, err := c.composite(samples)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, img)
	}
	return out
}

// onRenderers runs test on the software GPU, the CPU rasterizer and, where
// there is one, the hardware GPU.
func onRenderers(t *testing.T, test func(t *testing.T, render func(tl Timeline, n int) []*image.RGBA)) {
	for name, hardware := range map[string]bool{"software GPU": false, "GPU": true} {
		t.Run(name, func(t *testing.T) {
			test(t, func(tl Timeline, n int) []*image.RGBA { return compositeOn(t, tl, n, hardware, false) })
		})
	}
	t.Run("CPU", func(t *testing.T) {
		needRenderer(t)
		test(t, func(tl Timeline, n int) []*image.RGBA {
			var out []*image.RGBA
			for i := range n {
				out = append(out, renderCPU(t, tl, i))
			}
			return out
		})
	})
}

// softGlow fills a w by h rectangle with a light of c that fades to nothing.
func softGlow(d *core.Drawing, w, h, x, y, r float32, c core.Color) {
	d.SetFillGradient(core.CanvasRadial(x, y, 0, x, y, r,
		core.GradientStop{Offset: 0, Color: c.Faded(0.3)},
		core.GradientStop{Offset: 1, Color: c.Faded(0)})).FillRect(0, 0, w, h)
}

const softW, softH = 64, 720

var softScenes = map[string]func(d *core.Drawing, f Frame){
	"linear": func(d *core.Drawing, f Frame) {
		d.SetFillGradient(core.CanvasLinear(0, 0, 0, softH,
			core.GradientStop{Offset: 0, Color: core.RGB(0xf8f6ff)},
			core.GradientStop{Offset: 1, Color: core.RGB(0xf0eaf8)})).FillRect(0, 0, softW, softH)
	},
	"glow": func(d *core.Drawing, f Frame) {
		softGlow(d, softW, softH, 32, -600, 2600, core.RGB(0xc0a0ff))
	},
	"tinted picture": func(d *core.Drawing, f Frame) {
		d.DrawTintedImageIn(f.Picture(softW, softH, func(d *core.Drawing) {
			softGlow(d, softW, softH, 32, -600, 2600, core.RGB(0xffffff))
		}), core.RGB(0xc0a0ff), 0, 0, softW, softH)
	},
	"faded picture": func(d *core.Drawing, f Frame) {
		d.Save().SetAlpha(0.7).DrawImage(f.Picture(softW, softH, func(d *core.Drawing) {
			softGlow(d, softW, softH, 32, -600, 2000, core.RGB(0xc0a0ff))
			d.SetFillColor(core.RGB(0x000000)).FillRect(0, 0, 4, 4)
		}), 0, 0).Restore()
	},
	// NSGo dithers shadows itself, but not yet on Windows (nsgo-dev/nsgo#5736).
	"shadow": func(d *core.Drawing, f Frame) {
		// Below the frame, with the middle of its shadow's edge in the frame.
		d.SetShadow(core.RGBA(0x000000, 0.12), 0, -softH/2, 400).SetFillColor(core.RGB(0xffffff)).FillRect(-800, softH, 1600+softW, 1600)
	},
	"clipped": func(d *core.Drawing, f Frame) {
		d.Save().BeginPath().RoundRect(-10, -10, softW+20, softH+20, 5).Clip()
		softGlow(d, softW, softH, 32, -600, 2600, core.RGB(0xc0a0ff))
		d.Restore()
	},
}

// widest returns the most rows in a row of 8 by 8 blocks whose mean green
// stays the same: a dithered slow gradient's follows it, and a rounded one's
// stays on each step.
func widest(img *image.RGBA) int {
	most, run, last := 0, 0, -1
	for y := 8; y+8 <= img.Rect.Dy()-8; y++ {
		sum := 0
		for j := range 8 {
			for i := range 8 {
				sum += int(img.RGBAAt(24+i, y+j).G)
			}
		}
		if sum != last {
			run = 0
		}
		run, last = run+1, sum
		most = max(most, run)
	}
	return most
}

func TestSlowGradientsHaveNoSteps(t *testing.T) {
	tl := Timeline{Width: softW, Height: softH, Duration: lasting(4), Background: core.RGB(0xffffff)}
	check := func(t *testing.T, img *image.RGBA) {
		t.Helper()
		if w := widest(img); w > 24 {
			t.Errorf("a slow gradient stays flat for %d rows", w)
		} else {
			t.Logf("flat for %d rows at most", w)
		}
	}
	for name, draw := range softScenes {
		tl.Tracks = drawn(draw)
		t.Run(name, func(t *testing.T) {
			if name == "shadow" && runtime.GOOS == "windows" {
				t.Skip("NSGo does not dither shadows on Windows")
			}
			// What is rasterized natively is dithered before it is composited,
			// so rounding the output shows the steps of the rest alone.
			if w := widest(compositeOn(t, tl, 1, false, true)[0]); name != "faded picture" && name != "clipped" && name != "shadow" && w < 40 {
				t.Errorf("rounded, it stays flat for %d rows only, too few to tell", w)
			}
			onRenderers(t, func(t *testing.T, render func(Timeline, int) []*image.RGBA) { check(t, render(tl, 1)[0]) })
		})
	}
	t.Run("motion blur", func(t *testing.T) {
		tl := tl
		tl.MotionBlur = MotionBlur{Samples: 3}
		tl.Tracks = drawn(func(d *core.Drawing, f Frame) {
			d.Translate(0, float32(f.Exact)*5)
			softScenes["glow"](d, f)
		})
		onRenderers(t, func(t *testing.T, render func(Timeline, int) []*image.RGBA) { check(t, render(tl, 3)[2]) })
	})
	for _, hardware := range []bool{false, true} {
		t.Run(map[bool]string{false: "blur on the software GPU", true: "blur on the GPU"}[hardware], func(t *testing.T) {
			tl := tl
			tl.Tracks = drawn(func(d *core.Drawing, f Frame) {
				softScenes["linear"](d, f)
				f.BackdropBlur(d, 0, 0, softW, softH, BackdropBlur{Radius: 30, Tint: core.RGBA(0xffffff, 0.2)})
			})
			check(t, compositeOn(t, tl, 1, hardware, false)[0])
		})
	}
}

// TestDitherKeepsFlatColors checks that dithering leaves flat colors, those of
// a transparent frame and text as they are, inside what is soft and out.
func TestDitherKeepsFlatColors(t *testing.T) {
	const w, h = 256, 96
	soft := func(d *core.Drawing) { softGlow(d, w, 40, 100, 20, 300, core.RGB(0xff60a0)) }
	swatches := func(d *core.Drawing) {
		// Every level, over the glow and beside it.
		for i := range 256 {
			d.SetFillColor(core.RGB(uint32(i)*0x010101)).FillRect(float32(i), 10, 1, 20).FillRect(float32(i), 45, 1, 10)
		}
	}
	scene := func(glow bool) Timeline {
		return Timeline{Width: w, Height: h, Duration: lasting(1), Background: core.RGB(0xffffff), Tracks: drawn(func(d *core.Drawing, f Frame) {
			if glow {
				soft(d)
			}
			swatches(d)
			d.SetFillColor(core.RGBA(0x3050a0, 0.37)).FillRect(4, 60, 40, 30)
			d.SetFillColor(core.RGB(0x1d1d2c)).FillText("Stage", 60, 80, core.Font{Size: 18, Weight: core.FontWeightBold})
		})}
	}
	onRenderers(t, func(t *testing.T, render func(Timeline, int) []*image.RGBA) {
		img, plain := render(scene(true), 1)[0], render(scene(false), 1)[0]
		for i := range 256 {
			for _, y := range []int{10, 20, 29, 45, 54} {
				if c := img.RGBAAt(i, y); int(c.R) != i || int(c.G) != i || int(c.B) != i || c.A != 255 {
					t.Fatalf("level %d at row %d is %v", i, y, c)
				}
			}
		}
		// The translucent rectangle and the text miss the glow.
		first := img.RGBAAt(10, 70)
		for y := 60; y < h; y++ {
			for x := range w {
				if c := img.RGBAAt(x, y); c != plain.RGBAAt(x, y) {
					t.Fatalf("pixel %d, %d is %v with a glow elsewhere and %v without", x, y, c, plain.RGBAAt(x, y))
				} else if x >= 5 && x < 43 && y > 60 && y < 89 && c != first {
					t.Fatalf("a flat translucent color is %v and %v", first, c)
				}
			}
		}

		clear := Timeline{Width: w, Height: h, Duration: lasting(1), Transparent: true, Tracks: drawn(func(d *core.Drawing, f Frame) { soft(d) })}
		img = render(clear, 1)[0]
		for y := range h {
			for x := range w {
				c := img.RGBAAt(x, y)
				if y >= 40 && c.A != 0 {
					t.Fatalf("transparent pixel %d, %d is %v", x, y, c)
				}
				if c.R > c.A || c.G > c.A || c.B > c.A {
					t.Fatalf("pixel %d, %d is %v, brighter than its alpha", x, y, c)
				}
			}
		}

		white := Timeline{Width: w, Height: h, Duration: lasting(1), Background: core.RGB(0xffffff), Tracks: drawn(func(d *core.Drawing, f Frame) {
			softGlow(d, w, h, 100, 20, 300, core.RGB(0xffffff))
		})}
		least := uint8(255)
		if strings.HasSuffix(t.Name(), "/GPU") {
			// Intel's GPUs round what they blend in half floats down, by up to
			// an eighth of a level near white, more than the margin.
			least = 254
		}
		for i, v := range render(white, 1)[0].Pix {
			if v < least {
				t.Fatalf("a white glow over white is %d at %d", v, i)
			}
		}
	})
}

// TestDitherHoldsStill checks that neighboring frames dither alike: what
// stands still keeps its pixels, and a drifting glow's rarely turn back.
func TestDitherHoldsStill(t *testing.T) {
	const w, h, n = 96, 96, 12
	tl := Timeline{Width: w, Height: h, Duration: lasting(n), Background: core.RGB(0xffffff), Tracks: drawn(func(d *core.Drawing, f Frame) {
		softGlow(d, w/2, h, 20, 20, 300, core.RGB(0x8060ff))
		// It drifts away from the pixels, which so only brighten.
		glow := f.Picture(200, 200, func(d *core.Drawing) { softGlow(d, 200, 200, 100, 100, 100, core.RGB(0xffffff)) })
		d.DrawTintedImage(glow, core.RGB(0xff5e9a), 30+0.31*float32(f.Index), -50)
	})}
	onRenderers(t, func(t *testing.T, render func(Timeline, int) []*image.RGBA) {
		frames := render(tl, n)
		back, pixels := 0, 0
		for i, img := range frames[1:] {
			for y := range h {
				for x := range w {
					c, was := img.RGBAAt(x, y), frames[i].RGBAAt(x, y)
					if x < 30 && c != was {
						t.Fatalf("frame %d changed still pixel %d, %d from %v to %v", i+1, x, y, was, c)
					}
					if x < 50 || x >= 90 {
						continue
					}
					pixels++
					if c.G < was.G {
						back++
					}
					if d := int(c.G) - int(was.G); d > 2 || d < -2 {
						t.Fatalf("frame %d moved pixel %d, %d from %v to %v", i+1, x, y, was, c)
					}
				}
			}
		}
		// The CPU rasterizer dithers a glow's color and alpha before blending
		// them in 8 bits, so they step apart.
		limit := 0.02
		if strings.HasSuffix(t.Name(), "CPU") {
			limit = 0.1
		}
		if share := float64(back) / float64(pixels); share > limit {
			t.Errorf("%.1f%% of pixels turned back", 100*share)
		} else {
			t.Logf("%.2f%% of pixels turned back", 100*share)
		}
	})
}

// TestLighterStaysWithinWhite checks that light adds up to white at most
// before anything covers it, as it does in 8 bits.
func TestLighterStaysWithinWhite(t *testing.T) {
	tl := Timeline{Width: 40, Height: 40, Duration: lasting(1), Background: core.RGB(0x808080), Tracks: drawn(func(d *core.Drawing, f Frame) {
		d.Save().SetComposite(core.CompositeLighter).SetFillColor(core.RGB(0xc0c040)).
			FillRect(0, 0, 40, 40).FillRect(0, 0, 40, 20).Restore()
		d.SetFillColor(core.RGBA(0x000000, 0.5)).FillRect(0, 0, 40, 40)
	})}
	onRenderers(t, func(t *testing.T, render func(Timeline, int) []*image.RGBA) {
		img := render(tl, 1)[0]
		for y, want := range map[int][3]float64{10: {127.5, 127.5, 127.5}, 30: {127.5, 127.5, 96}} {
			c := img.RGBAAt(20, y)
			for i, v := range [3]uint8{c.R, c.G, c.B} {
				if math.Abs(float64(v)-want[i]) > 1 {
					t.Errorf("row %d is %v, want %v", y, c, want)
				}
			}
		}
	})
}
