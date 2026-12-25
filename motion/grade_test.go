package motion

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// cubeFile returns the .cube file of a table of size over 0 to 1 that f fills.
func cubeFile(size int, f func(r, g, b float64) (float64, float64, float64)) []byte {
	var out strings.Builder
	fmt.Fprintf(&out, "# made by a test\nTITLE \"Test\"\nLUT_3D_SIZE %d\n\n", size)
	at := func(i int) float64 { return float64(i) / float64(size-1) }
	for b := range size {
		for g := range size {
			for r := range size {
				x, y, z := f(at(r), at(g), at(b))
				fmt.Fprintf(&out, "%.6f %.6f %.6f\n", x, y, z)
			}
		}
	}
	return []byte(out.String())
}

func mustParseCube(t testing.TB, data []byte) *LUT {
	t.Helper()
	lut, err := ParseCube(data)
	if err != nil {
		t.Fatal(err)
	}
	return lut
}

// patches draws a square of 10 points of each of colors, in a layer with g.
func patches(g Grade, colors ...core.Color) Composition {
	return Composition{Width: 10 * len(colors), Height: 10, Background: core.RGB(0), Draw: func(d *core.Drawing, f Frame) {
		f.Layer(d, LayerOptions{Grade: g}, func(d *core.Drawing) {
			for i, c := range colors {
				d.SetFillColor(c).FillRect(float32(10*i), 0, 10, 10)
			}
		})
	}}
}

// TestGradeControls checks each control on colors worked out by its formula.
func TestGradeControls(t *testing.T) {
	rgb := core.RGB
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		for _, c := range []struct {
			name     string
			g        Grade
			in, want []core.Color
		}{
			// Twice and half the light: 0.2140 of light is 0x7f, or 127.5.
			{"exposure", Grade{Exposure: 1}, []core.Color{rgb(0), rgb(0x5d5d5d), rgb(0x808080), rgb(0xffffff)}, []core.Color{rgb(0), rgb(0x808080), rgb(0xb0b0b0), rgb(0xffffff)}},
			{"less exposure", Grade{Exposure: -1}, []core.Color{rgb(0xffffff), rgb(0x804000)}, []core.Color{rgb(0xbcbcbc), rgb(0x5d2d00)}},
			{"lift", Grade{Lift: [3]float32{0.2, 0, -0.1}}, []core.Color{rgb(0), rgb(0x808080), rgb(0xffffff)}, []core.Color{rgb(0x330000), rgb(0x998073), rgb(0xffffff)}},
			{"gamma", Grade{Gamma: [3]float32{1, 0, -0.5}}, []core.Color{rgb(0), rgb(0x404040), rgb(0xffffff)}, []core.Color{rgb(0), rgb(0x804010), rgb(0xffffff)}},
			{"gain", Grade{Gain: [3]float32{0.5, 0, -0.5}}, []core.Color{rgb(0), rgb(0x404040), rgb(0xffffff)}, []core.Color{rgb(0), rgb(0x604020), rgb(0xffff80)}},
			// ((0.25+0.2*0.75)*0.8)^(1/2) is 0.5657.
			{"lift, gamma and gain", Grade{Lift: [3]float32{0.2, 0.2, 0.2}, Gamma: [3]float32{1, 1, 1}, Gain: [3]float32{-0.2, -0.2, -0.2}}, []core.Color{rgb(0x404040)}, []core.Color{rgb(0x909090)}},
			// Middle gray is 0.4613, or 117.6.
			{"contrast", Grade{Contrast: 0.5}, []core.Color{rgb(0x202020), rgb(0x767676), rgb(0x969696), rgb(0xe0e0e0)}, []core.Color{rgb(0), rgb(0x767676), rgb(0xa6a6a6), rgb(0xffffff)}},
			{"no contrast", Grade{Contrast: -1}, []core.Color{rgb(0), rgb(0x3080f0)}, []core.Color{rgb(0x767676), rgb(0x767676)}},
			{"no color", Grade{Saturation: -1}, []core.Color{rgb(0xff0000), rgb(0x00ff00), rgb(0x0000ff), rgb(0x808080)}, []core.Color{rgb(0x363636), rgb(0xb6b6b6), rgb(0x121212), rgb(0x808080)}},
			{"more color", Grade{Saturation: 1}, []core.Color{rgb(0x806040)}, []core.Color{rgb(0x9b5b1b)}},
			// What gain drives past white, contrast brings back.
			{"past white", Grade{Gain: [3]float32{1, 1, 1}, Contrast: -0.5}, []core.Color{rgb(0xc0c0c0)}, []core.Color{rgb(0xfbfbfb)}},
		} {
			img := render(patches(c.g, c.in...))
			for i, want := range c.want {
				w := colorComponents(want)
				wantPixel(t, img, 10*i+5, 5, color.RGBA{uint8(w[0]*255 + 0.5), uint8(w[1]*255 + 0.5), uint8(w[2]*255 + 0.5), 255}, 1)
			}
			if t.Failed() {
				t.Fatalf("%s is off", c.name)
			}
		}
	})
}

// TestGradeWhite checks the whites a grade adapts to against published ones.
func TestGradeWhite(t *testing.T) {
	for _, c := range []struct{ kelvin, x, y float64 }{
		// Black bodies in CIE 1931 xy, but D65 itself at its own temperature.
		{2000, 0.5267, 0.4133}, {2856, 0.4476, 0.4074}, {4000, 0.3805, 0.3768}, {10000, 0.2807, 0.2884},
	} {
		// Off the locus by as much as D65 is.
		u0, v0 := planckian(daylight)
		sum := func(x, y float64) (u, v float64) { return 4 * x / (-2*x + 12*y + 3), 6 * y / (-2*x + 12*y + 3) }
		ud, vd := sum(0.3127, 0.3290)
		u, v := sum(c.x, c.y)
		w := whiteOf(1e6/c.kelvin-daylight, 0)
		gu, gv := sum(w[0]/(w[0]+w[1]+w[2]), w[1]/(w[0]+w[1]+w[2]))
		if d := math.Hypot(gu-(u+ud-u0), gv-(v+vd-v0)); d > 3e-4 {
			t.Errorf("%v K is %.4f %.4f in uv, %.5f off", c.kelvin, gu, gv, d)
		}
	}
	// White keeps its luminance, and the tint's sides.
	for _, g := range []Grade{{Temperature: 40}, {Temperature: -60}, {Tint: 20}, {Tint: -20}} {
		w := g.lightMatrix().apply([3]float64{1, 1, 1})
		if y := lumaWeights[0]*w[0] + lumaWeights[1]*w[1] + lumaWeights[2]*w[2]; math.Abs(y-1) > 1e-3 {
			t.Errorf("%+v gives white a luminance of %v", g, y)
		}
		if warm, magenta := w[0]-w[2], (w[0]+w[2])/2-w[1]; g.Temperature*float32(warm) < 0 || g.Tint*float32(magenta) < 0 {
			t.Errorf("%+v turns white to %.3f", g, w)
		}
	}
}

// TestNeutralGradeKeepsPixels checks that grades that change nothing leave
// every pixel exactly as it was, soft ones and translucent edges included.
func TestNeutralGradeKeepsPixels(t *testing.T) {
	needRenderer(t)
	same := func(r, g, b float64) (float64, float64, float64) { return r, g, b }
	curve := "LUT_1D_SIZE 7\n"
	for i := range 7 {
		curve += fmt.Sprintf("%[1]f %[1]f %[1]f\n", float64(i)/6)
	}
	wide := "LUT_3D_SIZE 2\nDOMAIN_MIN -1 -1 -1\nDOMAIN_MAX 2 2 2\n"
	for i := range 8 {
		wide += fmt.Sprintln(3*(i&1)-1, 3*(i>>1&1)-1, 3*(i>>2)-1)
	}
	identity := mustParseCube(t, cubeFile(33, same))
	grades := map[string]Grade{
		"zero":                 {},
		"an unused LUT":        {LUT: identity},
		"an identity cube":     {LUT: identity, LUTStrength: 1},
		"half an identity":     {LUT: identity, LUTStrength: 0.5},
		"an odd identity":      {LUT: mustParseCube(t, cubeFile(20, same)), LUTStrength: 1},
		"an identity curve":    {LUT: mustParseCube(t, []byte(curve)), LUTStrength: 1},
		"a wide identity":      {LUT: mustParseCube(t, []byte(wide)), LUTStrength: 1},
		"a shapeless vignette": {Vignette: Vignette{Start: 0.4}, Grain: Grain{Size: 3}},
	}
	scene := func(g Grade) Composition {
		return Composition{Width: 200, Height: 90, Background: core.RGB(0x506070), Draw: func(d *core.Drawing, f Frame) {
			// On a surface without a grade too, as drawing inline rounds
			// what is translucent in another order.
			d.SetComposite(core.CompositeSourceAtop)
			f.Layer(d, LayerOptions{Grade: g}, func(d *core.Drawing) {
				layerContent(d, f)
				d.SetFillGradient(core.CanvasLinear(120, 0, 200, 0,
					core.GradientStop{Offset: 0, Color: core.RGB(0x101018)}, core.GradientStop{Offset: 1, Color: core.RGB(0x282838)})).FillRect(120, 0, 80, 90)
			})
		}}
	}
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		want := render(scene(Grade{}))
		for name, g := range grades {
			if over, most := diff(render(scene(g)), want, 0); most > 0 {
				t.Errorf("%s changes %d values, by up to %d", name, over, most)
			}
		}
		var colors []core.Color
		for i := range uint32(256) {
			colors = append(colors, core.RGB(i<<16|(255-i)<<8|i*7%256))
		}
		plain := render(patches(Grade{}, colors...))
		for name, g := range grades {
			if over, most := diff(render(patches(g, colors...)), plain, 0); over > 0 {
				t.Errorf("%s changes %d values of flat colors, by up to %d", name, over, most)
			}
		}
	})
}

// TestGradeLight checks a gray under illuminant A, 1.0985 1 0.3558 in XYZ,
// which lies on the locus while D65 lies a little above it.
func TestGradeLight(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		img := render(patches(Grade{Temperature: 1e6/2856 - daylight}, core.RGB(0x808080)))
		wantPixel(t, img, 5, 5, color.RGBA{169, 117, 63, 255}, 4)
	})
}

// TestLUTInterpolation checks tables of a single white corner, whose
// tetrahedral interpolation has a form of its own in each corner, over all six
// orders of the channels.
func TestLUTInterpolation(t *testing.T) {
	var colors []core.Color
	var in [][3]float64
	for _, c := range [][3]uint32{{220, 130, 40}, {220, 40, 130}, {130, 220, 40}, {40, 220, 130}, {130, 40, 220}, {40, 130, 220}, {99, 99, 99}, {200, 200, 60}, {255, 0, 255}, {255, 255, 255}} {
		colors = append(colors, core.RGB(c[0]<<16|c[1]<<8|c[2]))
		in = append(in, [3]float64{float64(c[0]) / 255, float64(c[1]) / 255, float64(c[2]) / 255})
	}
	corners := map[string]func(r, g, b float64) float64{
		"1 0 0": func(r, g, b float64) float64 { return max(r-max(g, b), 0) },
		"0 1 0": func(r, g, b float64) float64 { return max(g-max(r, b), 0) },
		"0 0 1": func(r, g, b float64) float64 { return max(b-max(r, g), 0) },
		"1 1 0": func(r, g, b float64) float64 { return max(min(r, g)-b, 0) },
		"1 0 1": func(r, g, b float64) float64 { return max(min(r, b)-g, 0) },
		"0 1 1": func(r, g, b float64) float64 { return max(min(g, b)-r, 0) },
		"1 1 1": func(r, g, b float64) float64 { return min(r, g, b) },
	}
	level := func(v float64) uint8 { return uint8(min(max(v, 0), 1)*255 + 0.5) }
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		check := func(name string, g Grade, want func(c [3]float64) [3]float64) {
			t.Helper()
			img := render(patches(g, colors...))
			for i, c := range in {
				w := want(c)
				wantPixel(t, img, 10*i+5, 5, color.RGBA{level(w[0]), level(w[1]), level(w[2]), 255}, 1)
			}
			if t.Failed() {
				t.Fatalf("%s is off", name)
			}
		}
		one := func(name string) *LUT {
			return mustParseCube(t, cubeFile(2, func(r, g, b float64) (float64, float64, float64) {
				if fmt.Sprint(r, g, b) == name {
					return 1, 1, 1
				}
				return 0, 0, 0
			}))
		}
		for name, f := range corners {
			check(name, Grade{LUT: one(name), LUTStrength: 1}, func(c [3]float64) [3]float64 {
				v := f(c[0], c[1], c[2])
				return [3]float64{v, v, v}
			})
		}
		// A table of many colors lies near what fills it, and half of its
		// strength half way there.
		film := func(r, g, b float64) (float64, float64, float64) {
			return 0.1 + 0.8*r*r, math.Sqrt(g*0.9 + 0.1*b), b * (1 - r/2)
		}
		lut := mustParseCube(t, cubeFile(33, film))
		for _, s := range []float64{1, 0.5} {
			check(fmt.Sprint("film at ", s), Grade{LUT: lut, LUTStrength: float32(s)}, func(c [3]float64) [3]float64 {
				r, g, b := film(c[0], c[1], c[2])
				return [3]float64{c[0] + (r-c[0])*s, c[1] + (g-c[1])*s, c[2] + (b-c[2])*s}
			})
		}
		// Between two LUTs, both apply.
		inverse := mustParseCube(t, cubeFile(2, func(r, g, b float64) (float64, float64, float64) { return 1 - r, 1 - g, 1 - b }))
		check("from one LUT to another", InterpolateGrade(0.25, Grade{LUT: lut, LUTStrength: 1}, Grade{LUT: inverse, LUTStrength: 1}), func(c [3]float64) [3]float64 {
			r, g, b := film(c[0], c[1], c[2])
			return [3]float64{0.75*r + 0.25*(1-c[0]), 0.75*g + 0.25*(1-c[1]), 0.75*b + 0.25*(1-c[2])}
		})
		// A curve turns each channel by itself, and holds past its domain.
		curve := mustParseCube(t, []byte("LUT_1D_SIZE 3\nDOMAIN_MIN 0 0 0.25\nDOMAIN_MAX 1 1 0.75\n0 1 0\n1 0.5 0.5\n0 0 1\n"))
		check("a curve", Grade{LUT: curve, LUTStrength: 1}, func(c [3]float64) [3]float64 {
			return [3]float64{1 - math.Abs(2*c[0]-1), 1 - c[1], min(max(2*c[2]-0.5, 0), 1)}
		})
	})
}

func TestParseCube(t *testing.T) {
	cube := string(cubeFile(2, func(r, g, b float64) (float64, float64, float64) { return r, g, b }))
	lut, err := ParseCube([]byte("\ufeff" + strings.ReplaceAll(cube, "\n", "\r\n")))
	if err != nil || lut.Title() != "Test" {
		t.Errorf("a file of Windows gives %v, %v", lut, err)
	}
	lut, err = ParseCube([]byte("LUT_1D_SIZE 2\nLUT_1D_INPUT_RANGE -0.5 2\n\t-1e-1 0 0\n#\n1.5 1 1"))
	if err != nil {
		t.Fatal(err)
	}
	if m := lut.mix[0].table; m.lo != [3]float32{-0.5, -0.5, -0.5} || m.hi != [3]float32{2, 2, 2} || m.deltas[0] != [3]float32{0.4, 0.5, 0.5} {
		t.Errorf("a curve with a range is %+v", m)
	}
	for _, c := range []struct{ file, want string }{
		{"", "line 0: the file ends without"},
		{"# only this\n", "line 1: the file ends without"},
		{"0 0 0\n", "line 1: colors come before"},
		{"LUT_1D_SIZE 1\n", "line 1: LUT_1D_SIZE is 1,"},
		{"LUT_1D_SIZE 65537\n", "line 1: LUT_1D_SIZE is 65537,"},
		{"\nLUT_3D_SIZE 257\n", "line 2: LUT_3D_SIZE is 257,"},
		{"LUT_3D_SIZE two\n", "line 1: LUT_3D_SIZE is two,"},
		{"LUT_3D_SIZE\n", "line 1: LUT_3D_SIZE takes one"},
		{"LUT_3D_SIZE 2\nLUT_1D_SIZE 2\n", "line 2: a second table"},
		{"TITLE Film\n", "line 1: TITLE is not in quotes"},
		{"SIZE 2\n", `line 1: unknown keyword "SIZE"`},
		{"DOMAIN_MIN 0 0\n", "line 1: DOMAIN_MIN: 2 values"},
		{"LUT_3D_INPUT_RANGE 0 0 0\n", "line 1: LUT_3D_INPUT_RANGE: 3 values"},
		{"LUT_1D_SIZE 2\nDOMAIN_MAX 1 0 1\n0 0 0\n1 1 1\n", "line 2: the domain"},
		{"LUT_1D_SIZE 2\n0 0 0\n1 1\n", "line 3: 2 values"},
		{"LUT_1D_SIZE 2\n0 0 0\n1 1 x\n", `line 3: "x" is not a number`},
		{"LUT_1D_SIZE 2\n0 0 0\n1 1 1e9\n", `line 3: "1e9" is not a number`},
		{"LUT_1D_SIZE 2\n0 0 0\nDOMAIN_MIN 0 0 0\n", "line 3: DOMAIN_MIN among the colors, after 1 of 2"},
		{"LUT_1D_SIZE 2\n0 0 0\n", "line 2: the file ends after 1 of 2"},
		{"LUT_1D_SIZE 2\n0 0 0\n1 1 1\n1 1 1\n", "line 4: more than the 2"},
	} {
		if _, err := ParseCube([]byte(c.file)); err == nil || !strings.Contains(err.Error(), "motion: cube "+c.want) {
			t.Errorf("%q gives %v, want %s", c.file, err, c.want)
		}
	}
}

func TestInterpolateGrade(t *testing.T) {
	a, b := &LUT{mix: []tableShare{{&lutTable{}, 1}}}, &LUT{mix: []tableShare{{&lutTable{}, 1}}}
	from := Grade{Exposure: 1, Lift: [3]float32{0.2}, LUT: a, LUTStrength: 1, Grain: Grain{Strength: 0.04, Size: 3}}
	to := Grade{Saturation: -1, LUT: b, LUTStrength: 0.5, Vignette: Vignette{Strength: 1, Start: 0.5}}
	if InterpolateGrade(-1, from, to) != from || InterpolateGrade(1, from, to) != to {
		t.Error("the ends are not the grades themselves")
	}
	g := InterpolateGrade(0.5, from, to)
	if g.Exposure != 0.5 || g.Lift[0] != 0.1 || g.Saturation != -0.5 || g.Grain != (Grain{0.02, 3}) || g.Vignette != (Vignette{0.5, 0.5}) {
		t.Errorf("half way is %+v", g)
	}
	if m := g.LUT.mix; g.LUTStrength != 0.75 || len(m) != 2 || m[0].table != a.mix[0].table || math.Abs(float64(m[0].share)-2.0/3) > 1e-6 {
		t.Errorf("half way mixes %+v at %v", m, g.LUTStrength)
	}
	if g := InterpolateGrade(0.5, g, from); len(g.LUT.mix) != 2 {
		t.Errorf("back again mixes %d tables, want 2", len(g.LUT.mix))
	}
	if g := InterpolateGrade(0.25, Grade{}, from); g.LUT != a || g.LUTStrength != 0.25 {
		t.Errorf("from no LUT to one gives %v at %v", g.LUT, g.LUTStrength)
	}
}

// grayGrain is a composition of gray under grain of a speck of one point.
func grayGrain(w, h int, scale float64, strength float32) Composition {
	return Composition{Width: w, Height: h, Scale: scale, Frames: 4, Draw: func(d *core.Drawing, f Frame) {
		f.Layer(d, LayerOptions{Grade: Grade{Grain: Grain{Strength: strength}}}, func(d *core.Drawing) {
			d.SetFillColor(core.RGB(0x808080)).FillRect(0, 0, float32(f.Size.Width), float32(f.Size.Height))
		})
	}}
}

// spread returns the mean and the standard deviation of img's greens, each
// averaged over n by n pixels.
func spread(img *image.RGBA, n int) (mean, deviation float64) {
	var sum, sq, count float64
	for y := 0; y+n <= img.Rect.Dy(); y += n {
		for x := 0; x+n <= img.Rect.Dx(); x += n {
			v := 0.0
			for i := range n * n {
				v += float64(img.RGBAAt(x+i%n, y+i/n).G)
			}
			v /= float64(n * n)
			sum, sq, count = sum+v, sq+v*v, count+1
		}
	}
	mean = sum / count
	return mean, math.Sqrt(sq/count - mean*mean)
}

func TestGrain(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		img := render(grayGrain(400, 300, 2, 0.04))
		if mean, dev := spread(img, 1); math.Abs(mean-128) > 0.5 || math.Abs(dev-0.04*255) > 0.4 {
			t.Errorf("grain of 0.04 on a gray of 128 has a mean of %.2f and a deviation of %.2f", mean, dev)
		}
		// It looks alike at half the scale: a point deviates about as much.
		_, fine := spread(img, 2)
		if _, coarse := spread(render(grayGrain(200, 150, 1, 0.04)), 1); coarse < fine || coarse > 1.35*fine {
			t.Errorf("a point deviates by %.2f at scale 2 and by %.2f at 1", fine, coarse)
		}
		// Nor do specks smaller than a pixel grow to one.
		small := grayGrain(200, 150, 0.5, 0.04)
		if _, dev := spread(render(small), 1); math.Abs(dev-0.02*255) > 0.3 {
			t.Errorf("specks of half a pixel deviate by %.2f, want half of their strength", dev)
		}
		// No column or row stands out, as a seam or a grid would.
		for name, at := range map[string]func(i, j int) uint8{
			"column": func(i, j int) uint8 { return img.RGBAAt(i, j%300).G },
			"row":    func(i, j int) uint8 { return img.RGBAAt(j, i%300).G },
		} {
			for i := 1; i < 300; i++ {
				step := 0
				for j := range 300 {
					step += absDiff(at(i, j), at(i-1, j))
				}
				if s := float64(step) / 300; s < 4 || s > 7 {
					t.Errorf("%s %d differs from the next by %.1f", name, i, s)
				}
			}
		}
		// Black and white have none.
		ends := render(patches(Grade{Grain: Grain{Strength: 0.2}}, core.RGB(0), core.RGB(0xffffff), core.RGB(0xff0000)))
		if over, most := diff(ends, render(patches(Grade{}, core.RGB(0), core.RGB(0xffffff), core.RGB(0xff0000))), 0); over > 0 {
			t.Errorf("grain moves pure colors by up to %d", most)
		}
	})
}

// TestGrainFollowsTheFrame checks that grain depends on the frame and the
// place in it alone.
func TestGrainFollowsTheFrame(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		grade := LayerOptions{Grade: Grade{Grain: Grain{Strength: 0.05}}}
		gray := func(d *core.Drawing) { d.SetFillColor(core.RGB(0x808080)).FillRect(-50, -50, 400, 400) }
		at := func(frame int, blur MotionBlur, draw func(d *core.Drawing, f Frame)) *image.RGBA {
			return render(Composition{Width: 80, Height: 60, Frames: frame + 1, MotionBlur: blur, Draw: draw})
		}
		plain := func(d *core.Drawing, f Frame) { f.Layer(d, grade, gray) }
		want := at(3, MotionBlur{}, plain)
		if over, _ := diff(at(2, MotionBlur{}, plain), want, 3); over < 80*60/2 {
			t.Errorf("only %d pixels change from a frame to the next", over)
		}
		for name, draw := range map[string]func(d *core.Drawing, f Frame){
			"again": plain,
			"moved, turned and larger": func(d *core.Drawing, f Frame) {
				d.Translate(33.4, 21.7).Rotate(1).Scale(3, 3)
				f.Layer(d, grade, gray)
			},
			"in a sequence":  func(d *core.Drawing, f Frame) { f.Sequence(2, 0, func(f Frame) { f.Layer(d, grade, gray) }) },
			"under a shadow": func(d *core.Drawing, f Frame) { f.Layer(d.SetShadow(core.RGB(0), 200, 0, 1), grade, gray) },
			"in a layer that moves": func(d *core.Drawing, f Frame) {
				d.Translate(-20, 10).SetComposite(core.CompositeSourceAtop)
				f.Layer(d, LayerOptions{}, func(d *core.Drawing) { f.Layer(d.Translate(5, 5), grade, gray) })
			},
			"in a cross-fade": func(d *core.Drawing, f Frame) {
				s := Series{Scenes: []Scene{{Frames: 6, Draw: plain}, {Frames: 6, Draw: plain}}, Transitions: []Transition{{Frames: 6, Present: Fade()}}}
				s.Draw(d, f)
			},
		} {
			if over, most := diff(at(3, MotionBlur{}, draw), want, 1); over > 0 {
				t.Errorf("%s, %d values of the grain differ, by up to %d", name, over, most)
			}
		}
		if over, most := diff(at(3, MotionBlur{Samples: 4, Shutter: 360}, plain), want, 1); over > 0 {
			t.Errorf("motion blur changes %d values of the grain, by up to %d", over, most)
		}
	})
}

// TestGrainOnWorkers checks that frames come out the same whichever worker
// renders them.
func TestGrainOnWorkers(t *testing.T) {
	needRenderer(t)
	comp := grayGrain(60, 40, 1, 0.05)
	one, many := renderAll(t, comp, Options{Workers: 1}), renderAll(t, comp, Options{Workers: 4})
	for i := range one {
		if over, most := diff(one[i], many[i], 0); over > 0 {
			t.Errorf("frame %d differs in %d values, by up to %d", i, over, most)
		}
	}
}

func TestVignette(t *testing.T) {
	vignette := func(v Vignette, place func(d *core.Drawing)) Composition {
		return Composition{Width: 200, Height: 100, Scale: 2, Background: core.RGB(0), Draw: func(d *core.Drawing, f Frame) {
			place(d)
			f.Layer(d, LayerOptions{Grade: Grade{Vignette: v}}, func(d *core.Drawing) {
				d.SetFillColor(core.RGB(0xffffff)).FillRect(0, 0, 100, 50)
			})
		}}
	}
	still := func(d *core.Drawing) {}
	// want is white after the light a vignette leaves at x, y of 200 by 100.
	want := func(v Vignette, x, y float64) color.RGBA {
		r := math.Sqrt((math.Pow((x+0.5)/100-1, 2) + math.Pow((y+0.5)/50-1, 2)) / 2)
		at := max(r-float64(v.Start), 0) / (1 - float64(v.Start))
		c := uint8(math.Round(255 * encodeSRGB(1-float64(v.Strength)*at*at*(3-2*at))))
		return color.RGBA{c, c, c, 255}
	}
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		for _, v := range []Vignette{{Strength: 1}, {Strength: 0.5, Start: 0.4}} {
			img := render(vignette(v, still))
			for _, p := range [][2]int{{0, 0}, {199, 99}, {100, 50}, {0, 50}, {40, 20}, {150, 90}} {
				wantPixel(t, img, p[0], p[1], want(v, float64(p[0]), float64(p[1])), 2)
			}
		}
		// It follows a scene drawn at half its size.
		img := render(vignette(Vignette{Strength: 1}, func(d *core.Drawing) { d.Translate(20, 10).Scale(0.5, 0.5) }))
		for _, p := range [][2]int{{2, 2}, {50, 25}, {20, 40}} {
			wantPixel(t, img, 40+p[0], 20+p[1], want(Vignette{Strength: 1}, 2*float64(p[0])+0.5, 2*float64(p[1])+0.5), 2)
		}
	})
}

// TestGradesDoNotBand checks that graded gradients and a vignette have no
// steps to see.
func TestGradesDoNotBand(t *testing.T) {
	film := mustParseCube(t, cubeFile(17, func(r, g, b float64) (float64, float64, float64) {
		return 0.02 + r*0.9, g * (0.8 + 0.2*g), 0.05 + b*0.9
	}))
	grades := map[string]Grade{
		"exposure":              {Exposure: 0.4},
		"temperature":           {Temperature: 30, Tint: 5},
		"lift, gamma and gain":  {Lift: [3]float32{0.02, 0.02, 0.02}, Gamma: [3]float32{0.1, 0.1, 0.1}},
		"contrast and no color": {Contrast: 0.2, Saturation: -0.5},
		"a LUT":                 {LUT: film, LUTStrength: 1},
	}
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		for name, g := range grades {
			w := widest(render(Composition{Width: softW, Height: softH, Background: core.RGB(0), Draw: func(d *core.Drawing, f Frame) {
				f.Layer(d, LayerOptions{Grade: g}, func(d *core.Drawing) {
					d.SetFillGradient(core.CanvasLinear(0, 0, 0, softH,
						core.GradientStop{Offset: 0, Color: core.RGB(0x404048)}, core.GradientStop{Offset: 1, Color: core.RGB(0x585868)})).FillRect(0, 0, softW, softH)
				})
			}}))
			if w > 24 {
				t.Errorf("a gradient through %s shows a step %d pixels wide", name, w)
			}
		}
		img := render(Composition{Width: softW, Height: 2 * softH, Background: core.RGB(0), Draw: func(d *core.Drawing, f Frame) {
			f.Layer(d, LayerOptions{Grade: Grade{Vignette: Vignette{Strength: 0.5}}}, func(d *core.Drawing) {
				d.SetFillColor(core.RGB(0x303038)).FillRect(0, 0, softW, 2*softH)
			})
		}})
		// Its middle and its end are flat by themselves.
		if w := widest(&image.RGBA{Pix: img.Pix[img.PixOffset(0, softH+150):], Stride: img.Stride, Rect: image.Rect(0, 0, softW, softH-300)}); w > 24 {
			t.Errorf("a vignette shows a step %d pixels wide", w)
		}
	})
}

// TestGradeInLayer checks a grade among all else a layer does: after its
// filters, before its glow, shadow, mask, alpha and blend mode.
func TestGradeInLayer(t *testing.T) {
	double := Grade{Gain: [3]float32{1, 1, 1}}
	square := func(c uint32) func(d *core.Drawing) {
		return func(d *core.Drawing) { d.SetFillColor(core.RGB(c)).FillRect(20, 20, 40, 40) }
	}
	scene := func(bg uint32, opts LayerOptions, set func(d *core.Drawing), draw func(d *core.Drawing)) Composition {
		return Composition{Width: 80, Height: 80, Background: core.RGB(bg), Draw: func(d *core.Drawing, f Frame) {
			set(d)
			f.Layer(d, opts, draw)
		}}
	}
	still := func(d *core.Drawing) {}
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		// Inverted to 0x20 and doubled, not doubled and inverted.
		img := render(scene(0, LayerOptions{Filters: []core.Filter{core.Invert(1)}, Grade: double}, still, square(0xdfdfdf)))
		wantPixel(t, img, 40, 40, color.RGBA{0x40, 0x40, 0x40, 255}, 1)
		wantPixel(t, img, 5, 5, color.RGBA{0, 0, 0, 255}, 0)
		img = render(scene(0, LayerOptions{Filters: []core.Filter{core.Fade(0.5)}, Grade: double}, still, square(0x404040)))
		wantPixel(t, img, 40, 40, color.RGBA{0x40, 0x40, 0x40, 255}, 1)
		// A lift does not show where nothing is drawn, nor change how
		// opaque a translucent color is.
		img = render(scene(0xffffff, LayerOptions{Grade: Grade{Lift: [3]float32{0.5, 0.5, 0.5}}}, still, func(d *core.Drawing) {
			d.SetFillColor(core.RGBA(0, 0.5)).FillRect(20, 20, 40, 40)
		}))
		wantPixel(t, img, 5, 5, color.RGBA{255, 255, 255, 255}, 0)
		wantPixel(t, img, 40, 40, color.RGBA{191, 191, 191, 255}, 1)
		// The glow is graded and the shadow is not.
		only := func(k [3]float32) Grade { return Grade{Gain: k} }
		img = render(scene(0, LayerOptions{Grade: only([3]float32{0, -1, -1}), Glow: Glow{Radius: 6, Strength: 1}}, still, square(0xffffff)))
		if c := img.RGBAAt(17, 40); c.R < 40 || c.G != 0 {
			t.Errorf("beside a square graded red glows %v", c)
		}
		img = render(scene(0xffffff, LayerOptions{Grade: only([3]float32{0, -1, -1})}, func(d *core.Drawing) { d.SetShadow(core.RGB(0x0000ff), 15, 0, 0) }, square(0xffffff)))
		wantPixel(t, img, 40, 40, color.RGBA{255, 0, 0, 255}, 0)
		wantPixel(t, img, 70, 40, color.RGBA{0, 0, 255, 255}, 0)
		// Masks, alpha, clips and blend modes take the graded colors.
		img = render(scene(0, LayerOptions{Grade: double, Mask: func(d *core.Drawing) { d.FillRect(0, 0, 40, 80) }}, func(d *core.Drawing) { d.SetAlpha(0.5) }, square(0x404040)))
		wantPixel(t, img, 30, 40, color.RGBA{0x40, 0x40, 0x40, 255}, 1)
		wantPixel(t, img, 50, 40, color.RGBA{0, 0, 0, 255}, 0)
		img = render(scene(0x808080, LayerOptions{Grade: double}, func(d *core.Drawing) {
			d.SetComposite(core.CompositeMultiply).BeginPath().Rect(0, 0, 40, 80).Clip()
		}, square(0x404040)))
		wantPixel(t, img, 30, 40, color.RGBA{0x40, 0x40, 0x40, 255}, 1)
		wantPixel(t, img, 50, 40, color.RGBA{0x80, 0x80, 0x80, 255}, 0)
		img = render(scene(0x808080, LayerOptions{Grade: double}, func(d *core.Drawing) {
			d.SetAlpha(0.5).SetComposite(core.CompositeLighter).BeginPath().Rect(0, 0, 40, 80).Clip()
		}, square(0x404040)))
		wantPixel(t, img, 30, 40, color.RGBA{0xc0, 0xc0, 0xc0, 255}, 1)
		wantPixel(t, img, 50, 40, color.RGBA{0x80, 0x80, 0x80, 255}, 0)
	})
}

// TestGradeRenderersAgree compares the hardware's pixels with the software's
// for a frame that uses all of a grade.
func TestGradeRenderersAgree(t *testing.T) {
	lut := mustParseCube(t, cubeFile(17, func(r, g, b float64) (float64, float64, float64) { return r * r, 0.1 + 0.8*g, math.Sqrt(b) }))
	curve := mustParseCube(t, []byte("LUT_1D_SIZE 3\n0.05 0 0\n0.4 0.6 0.5\n1 0.9 1\n"))
	all := Grade{
		Exposure: 0.3, Temperature: 25, Tint: -4, Lift: [3]float32{0.02, 0, 0.05}, Gamma: [3]float32{0.1, 0, -0.1}, Gain: [3]float32{0, 0.1, 0},
		Contrast: 0.2, Saturation: 0.3, LUT: lut, LUTStrength: 0.7, Vignette: Vignette{Strength: 0.6, Start: 0.2}, Grain: Grain{Strength: 0.03, Size: 1.5},
	}
	comp := Composition{Width: 480, Height: 270, Scale: 2, Frames: 1, Background: core.RGB(0x203048), Draw: func(d *core.Drawing, f Frame) {
		f.Layer(d, LayerOptions{Grade: InterpolateGrade(0.3, all, Grade{LUT: curve, LUTStrength: 1})}, func(d *core.Drawing) {
			for i := range 24 {
				d.SetFillColor(core.RGB(uint32(i*0x3a1f57)&0xffffff)).FillRect(float32(i%8)*30, float32(i/8)*45, 30, 45)
			}
			layerContent(d, f)
		})
	}}
	soft, hard := compositeOn(t, comp, 1, false, true)[0], compositeOn(t, comp, 1, true, true)[0]
	if over, most := diff(hard, soft, 2); over > 10 {
		t.Errorf("%d values differ, by up to %d", over, most)
	}
}

// TestCheckSeesGrades checks that texts are judged in their graded colors.
func TestCheckSeesGrades(t *testing.T) {
	found := checked(t, CheckOptions{}, func(d *core.Drawing, f Frame) {
		f.Layer(d, LayerOptions{Grade: Grade{Exposure: -5, Grain: Grain{Strength: 0.01}}}, func(d *core.Drawing) { title(d, "Dimmed", 20, 60) })
		f.Layer(d, LayerOptions{Grade: Grade{Exposure: 5, Grain: Grain{Strength: 0.01}}}, func(d *core.Drawing) {
			d.SetFillColor(core.RGB(0x282828)).FillText("Lit", 20, 120, checkFont)
		})
	})
	if len(found) != 1 || found[0].Problem != TextFaint || found[0].Text != "Dimmed" {
		t.Errorf("found %v, want only the dimmed text too faint", found)
	}
}

func TestGradeMixesFewLUTs(t *testing.T) {
	needRenderer(t)
	g := Grade{}
	for i := range maxTables + 1 {
		lut := mustParseCube(t, []byte("LUT_1D_SIZE 2\n0 0 0\n1 1 1\n"))
		g = InterpolateGrade(1/float64(i+2), g, Grade{LUT: lut, LUTStrength: 1})
	}
	_, err := Still(patches(g, core.RGB(0)), 0, Options{})
	if err == nil || !strings.Contains(err.Error(), "mixes 5 LUTs, more than 4") {
		t.Errorf("a grade of too many LUTs gives %v", err)
	}
}

// BenchmarkGrade measures a frame of the launch film's size with all of it
// graded, where there is no GPU on the software renderer.
func BenchmarkGrade(b *testing.B) {
	lut := mustParseCube(b, cubeFile(33, func(r, g, b float64) (float64, float64, float64) { return r * r, g, b }))
	all := Grade{
		Exposure: 0.3, Temperature: 25, Gamma: [3]float32{0.1, 0, 0}, Contrast: 0.1, LUT: lut, LUTStrength: 1,
		Vignette: Vignette{Strength: 0.5}, Grain: Grain{Strength: 0.03},
	}
	for _, c := range []struct {
		name  string
		grade Grade
	}{{"none", Grade{}}, {"contrast", Grade{Contrast: 0.2}}, {"exposure", Grade{Exposure: 0.3}}, {"LUT", Grade{LUT: lut, LUTStrength: 1}},
		{"vignette", Grade{Vignette: Vignette{Strength: 0.5}}}, {"grain", Grade{Grain: Grain{Strength: 0.03}}}, {"all", all}} {
		b.Run(c.name, func(b *testing.B) {
			comp := Composition{Width: 1080, Height: 1512, Scale: 2, Frames: b.N, Draw: func(d *core.Drawing, f Frame) {
				f.Layer(d, LayerOptions{Grade: c.grade}, func(d *core.Drawing) {
					d.SetFillColor(core.RGB(0xc08050)).FillRect(0, 0, 540, 756)
				})
			}}
			if err := Frames(b.Context(), comp, Options{Workers: 1}, func(int, *image.RGBA) error { return nil }); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// TestGradeOfBlurredLayer checks that a grade keeps a blurred layer in place,
// which has fewer pixels the wider it is blurred.
func TestGradeOfBlurredLayer(t *testing.T) {
	onGPUs(t, func(t *testing.T, render func(Composition) *image.RGBA) {
		for _, radius := range []float32{1, 4, 10, 40} {
			at := func(g Grade) *image.RGBA {
				return render(Composition{Width: 300, Height: 200, Background: core.RGB(0x204060), Draw: func(d *core.Drawing, f Frame) {
					f.Layer(d, LayerOptions{Blur: radius, Grade: g}, func(d *core.Drawing) {
						d.SetFillColor(core.RGB(0xc08040)).FillRect(100, 60, 110, 90)
					})
				}})
			}
			// So little that no color changes by a level.
			if _, most := diff(at(Grade{Contrast: 1e-4}), at(Grade{}), 0); most > 1 {
				t.Errorf("blurred by %v, a grade that does nothing changes a pixel by %d", radius, most)
			}
		}
	})
}
