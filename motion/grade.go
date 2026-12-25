package motion

import (
	"fmt"
	"image"
	"math"
	"sync"
)

// Grade changes the color of a layer. Each control rests at 0, so the zero
// Grade leaves every pixel as it is, and the numbers of two grades mix, as
// InterpolateGrade does.
//
// The controls apply in the order of the fields, to straight color: a layer
// keeps its alpha, and a soft edge is graded as what it borders. Nothing is
// limited on the way, so that one control may bring back what another drove
// past white, except to a LUT's domain and at the end.
//
// Exposure, Temperature, Tint and Vignette work on linear light, as a camera
// does. The others work on sRGB values as they are encoded.
type Grade struct {
	// Exposure is how much more light there is, in stops: 1 doubles it.
	Exposure float32
	// Temperature shifts the light from daylight, in mireds (a million over
	// kelvins), as photographic filters are measured: it grows warmer above
	// 0 and cooler below. White keeps its luminance.
	Temperature float32
	// Tint shifts the light across that, to magenta above 0 and to green
	// below, in thousandths of the distance Duv.
	Tint float32
	// Lift moves black and holds white, Gain moves white and holds black,
	// and Gamma moves what lies between, each for red, green and blue. They
	// are added to where such controls rest elsewhere, 0 for a lift and 1
	// for a gamma or a gain, so that a Gain of 0.2 is a gain of 1.2.
	Lift, Gamma, Gain [3]float32
	// Contrast is added to a slope of 1 around middle gray, the gray that
	// reflects 18% of the light: at -1 all is that gray.
	Contrast float32
	// Saturation is added to 1 times the color: at -1 all is gray.
	Saturation float32
	// LUT is a table from ParseCube, which takes and gives sRGB values, and
	// LUTStrength how much of its change applies, from 0, none, to 1. A LUT
	// made for the logarithmic values of a camera does not suit it.
	LUT         *LUT
	LUTStrength float32
	// Vignette darkens the layer toward the frame's corners.
	Vignette Vignette
	// Grain is film grain over all of it.
	Grain Grain
}

// Vignette darkens a layer from the middle of the frame out, evenly along
// ellipses of the frame's shape. The frame is the Size of the Frame that draws
// the layer, in the layer's points, so a scene drawn smaller keeps its
// vignette.
type Vignette struct {
	// Strength is the share of its light a corner loses, from 0 to 1.
	Strength float32
	// Start is where it begins, from 0 in the middle to 1 in the corners.
	Start float32
}

// Grain is film grain: brighter and darker specks, the most on middle gray and
// none on pure black and white, as grains of silver scatter.
//
// It lies on the frame rather than on the layer: which specks there are
// depends only on the frame's number in the composition and the place in the
// frame. They change with every frame and are the same each time it is
// rendered, they stay put when the layer moves, and scenes with grain
// cross-fade without losing it. All motion blur samples of a frame have the
// same, so motion blur leaves it sharp.
type Grain struct {
	// Strength is the grain's standard deviation on middle gray, where 1 is
	// from black to white. Film has about 0.01 to 0.04.
	Strength float32
	// Size is about the width of a speck in points of the frame, 1 when 0,
	// so that it looks alike at each output scale. Specks smaller than a
	// pixel fade as they average.
	Size float32
}

// InterpolateGrade returns the grade t of the way from one to the other, from
// at 0 and to at 1. Between grades of two LUTs both apply, and their colors
// mix.
func InterpolateGrade(t float64, from, to Grade) Grade {
	u := float32(min(max(t, 0), 1))
	switch u {
	case 0:
		return from
	case 1:
		return to
	}
	mix := func(a, b float32) float32 { return a + (b-a)*u }
	mix3 := func(a, b [3]float32) [3]float32 {
		return [3]float32{mix(a[0], b[0]), mix(a[1], b[1]), mix(a[2], b[2])}
	}
	g := Grade{
		Exposure:    mix(from.Exposure, to.Exposure),
		Temperature: mix(from.Temperature, to.Temperature),
		Tint:        mix(from.Tint, to.Tint),
		Lift:        mix3(from.Lift, to.Lift),
		Gamma:       mix3(from.Gamma, to.Gamma),
		Gain:        mix3(from.Gain, to.Gain),
		Contrast:    mix(from.Contrast, to.Contrast),
		Saturation:  mix(from.Saturation, to.Saturation),
		Vignette:    Vignette{Strength: mix(from.Vignette.Strength, to.Vignette.Strength)},
		Grain:       Grain{Strength: mix(from.Grain.Strength, to.Grain.Strength)},
	}
	g.LUT, g.LUTStrength = mixLUTs(from.LUT, from.LUTStrength*(1-u), to.LUT, to.LUTStrength*u)
	// What is not there has the other's shape, so that it only fades.
	shape := func(a, b, sa, sb float32) float32 {
		switch {
		case sa <= 0:
			return b
		case sb <= 0:
			return a
		}
		return mix(a, b)
	}
	g.Vignette.Start = shape(from.Vignette.Start, to.Vignette.Start, from.Vignette.Strength, to.Vignette.Strength)
	g.Grain.Size = shape(from.Grain.points(), to.Grain.points(), from.Grain.Strength, to.Grain.Strength)
	return g
}

// points returns the size of g's specks in points.
func (g Grain) points() float32 {
	if g.Size <= 0 {
		return 1
	}
	return g.Size
}

// mat3 is a linear map of colors, by rows.
type mat3 [3][3]float64

func (a mat3) mul(b mat3) (out mat3) {
	for r := range 3 {
		for c := range 3 {
			out[r][c] = a[r][0]*b[0][c] + a[r][1]*b[1][c] + a[r][2]*b[2][c]
		}
	}
	return out
}

func (a mat3) apply(v [3]float64) (out [3]float64) {
	for r := range 3 {
		out[r] = a[r][0]*v[0] + a[r][1]*v[1] + a[r][2]*v[2]
	}
	return out
}

func (a mat3) inverse() (out mat3) {
	det := 0.0
	for c := range 3 {
		det += a[0][c] * (a[1][(c+1)%3]*a[2][(c+2)%3] - a[1][(c+2)%3]*a[2][(c+1)%3])
	}
	for r := range 3 {
		for c := range 3 {
			out[c][r] = (a[(r+1)%3][(c+1)%3]*a[(r+2)%3][(c+2)%3] - a[(r+1)%3][(c+2)%3]*a[(r+2)%3][(c+1)%3]) / det
		}
	}
	return out
}

var (
	// lumaWeights are the weights of linear light, and of a color's luma, in
	// Rec. 709 and sRGB.
	lumaWeights = [3]float64{0.2126, 0.7152, 0.0722}

	// xyzOfRGB takes linear sRGB to CIE XYZ, by IEC 61966-2-1.
	xyzOfRGB = mat3{{0.4124, 0.3576, 0.1805}, lumaWeights, {0.0193, 0.1192, 0.9505}}
	// bradford takes CIE XYZ to the cones' responses, by which ICC profiles
	// adapt colors to another white.
	bradford = mat3{{0.8951, 0.2664, -0.1614}, {-0.7502, 1.7135, 0.0367}, {0.0389, -0.0685, 1.0296}}
)

// daylight is the correlated color temperature of sRGB's white, D65, in mireds.
const daylight = 1e6 / 6504.0

// planckian returns the color of a black body of m mireds in CIE 1960 uv, by
// Krystek's approximation, "An algorithm to calculate correlated colour
// temperature" (1985).
func planckian(m float64) (u, v float64) {
	r := m / 1e6
	return (0.860117757*r*r + 1.54118254e-4*r + 1.28641212e-7) / (r*r + 8.42420235e-4*r + 7.08145163e-7),
		(0.317398726*r*r + 4.22806245e-5*r + 4.20481691e-8) / (r*r - 2.89741816e-5*r + 1.61456053e-7)
}

// whiteOf returns the XYZ of the white that temperature and tint turn
// daylight into, of a luminance of 1.
func whiteOf(temperature, tint float64) [3]float64 {
	white := xyzOfRGB.apply([3]float64{1, 1, 1})
	sum := white[0] + 15*white[1] + 3*white[2]
	u, v := 4*white[0]/sum, 6*white[1]/sum
	m := min(max(daylight+temperature, 0), 1000)
	u0, v0 := planckian(daylight)
	u1, v1 := planckian(m)
	// Across the locus, away from green.
	ua, va := planckian(m - 1)
	ub, vb := planckian(m + 1)
	along := math.Hypot(ub-ua, vb-va)
	duv := min(max(tint, -100), 100) / 1000
	u += u1 - u0 + duv*(vb-va)/along
	v += v1 - v0 - duv*(ub-ua)/along
	return [3]float64{3 * u / (2 * v), 1, (4 - u - 10*v) / (2 * v)}
}

// lightMatrix returns what exposure, temperature and tint do to linear sRGB.
func (g Grade) lightMatrix() mat3 {
	k := math.Exp2(float64(g.Exposure))
	gain := mat3{{k, 0, 0}, {0, k, 0}, {0, 0, k}}
	if g.Temperature == 0 && g.Tint == 0 {
		return gain
	}
	from := bradford.apply(xyzOfRGB.apply([3]float64{1, 1, 1}))
	to := bradford.apply(whiteOf(float64(g.Temperature), float64(g.Tint)))
	for i := range 3 {
		gain[i][i] *= to[i] / from[i]
	}
	cones := bradford.mul(xyzOfRGB)
	return cones.inverse().mul(gain).mul(cones)
}

// middleGray is the sRGB value of 18% of white's light.
var middleGray = encodeSRGB(0.18)

func encodeSRGB(v float64) float64 {
	if v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// gradeLook is what is done to the color of a layer, in the terms of its
// shader.
type gradeLook struct {
	shader gradeShader
	// colorMat are the layer's filters, which come first.
	colorMat colorMatrix5
	light    mat3
	// slope, offset and power are of what lies before a gamma, and mix,
	// with its bias, what comes after.
	slope, offset, power [3]float64
	mix                  mat3
	bias                 [3]float64
	luts                 []tableShare
	// vignette maps a layer's pixels to the unit square around the middle
	// of the frame.
	vignette               matrix
	vignetteBy, vignetteAt float32
	// grain is the strength of the grain of a frame, whose specks are speck
	// pixels wide.
	grain, speck float64
	frame        int
	// frameAt is where the layer's surface lies in the frame, in pixels.
	frameAt image.Point
}

// maxTables is how many LUTs a grade may mix.
const maxTables = 4

// lookOf returns what g does to a layer whose points m maps to its pixels, in
// a frame of w by h points at scale, or nil when it does nothing. frame is the
// frame's number.
func (g Grade) lookOf(m matrix, w, h, scale float64, frame int) (*gradeLook, error) {
	k := &gradeLook{}
	if g.Exposure != 0 || g.Temperature != 0 || g.Tint != 0 {
		k.shader.light, k.light = true, g.lightMatrix()
	}
	// (c + lift(1-c)) gain, as one slope and offset for each channel.
	slope, sat := 1+max(float64(g.Contrast), -1), 1+max(float64(g.Saturation), -1)
	for i := range 3 {
		lift, gain := float64(g.Lift[i]), max(1+float64(g.Gain[i]), 0)
		k.slope[i], k.offset[i], k.power[i] = (1-lift)*gain, lift*gain, 1/max(1+float64(g.Gamma[i]), 0.01)
		for j := range 3 {
			k.mix[i][j] = slope * (1 - sat) * lumaWeights[j]
			if i == j {
				k.mix[i][j] += slope * sat
			}
		}
		k.bias[i] = middleGray * (1 - slope)
	}
	k.shader.gamma = g.Gamma != [3]float32{}
	if !k.shader.gamma {
		// All of it is one matrix.
		for i := range 3 {
			for j := range 3 {
				k.bias[i] += k.mix[i][j] * k.offset[j]
				k.mix[i][j] *= k.slope[j]
			}
		}
	}
	k.shader.mix = g.Contrast != 0 || g.Saturation != 0 || !k.shader.gamma && (g.Lift != [3]float32{} || g.Gain != [3]float32{})
	if s := min(g.LUTStrength, 1); s > 0 && g.LUT != nil {
		for _, m := range g.LUT.mix {
			m.share *= s
			k.luts = append(k.luts, m)
		}
		if len(k.luts) > maxTables {
			return nil, fmt.Errorf("motion: a grade mixes %d LUTs, more than %d", len(k.luts), maxTables)
		}
		k.shader.luts = len(k.luts)
		for i, m := range k.luts {
			k.shader.cubes[i] = m.table.cube
		}
	}
	if v := g.Vignette; v.Strength > 0 && w > 0 && h > 0 {
		if inv, ok := m.inverse(); ok {
			k.shader.vignette = true
			k.vignette = matrix{2 / w, 0, 0, 2 / h, -1, -1}.mul(inv)
			k.vignetteBy, k.vignetteAt = min(v.Strength, 1), min(max(v.Start, 0), 0.99)
		}
	}
	if g.Grain.Strength > 0 {
		k.shader.grain = true
		k.grain, k.speck, k.frame = float64(g.Grain.Strength), float64(g.Grain.points())*scale, frame
	}
	if k.shader == (gradeShader{}) {
		return nil, nil
	}
	return k, nil
}

// soft reports whether k paints a ramp or a texture of its own.
func (k *gradeLook) soft() bool { return k != nil && (k.shader.vignette || k.shader.grain) }

// grainSide is the side in pixels of the squares grain is kept in. Four of
// them, in the channels of one picture, are the quarters of a larger one that
// repeats without a seam.
const grainSide = 1024

// grainTile is grain of a standard deviation of an eighth of 255 around 128.
type grainTile struct{ pix []uint8 }

// newGrainTile returns the grain of specks of speck pixels: white noise
// blurred by a Gaussian of half that, so that nothing in it follows a grid,
// and brought back to its deviation.
func newGrainTile(speck float64) *grainTile {
	const wide = 2 * grainSide
	sigma := speck / 2
	kernel := make([]float32, 2*min(int(math.Ceil(3*sigma)), grainSide/2)+1)
	weight := func(i int) float64 {
		x := float64(i-len(kernel)/2) / sigma
		return math.Exp(-x * x / 2)
	}
	sq := 0.0
	for i := range kernel {
		sq += weight(i) * weight(i)
	}
	for i := range kernel {
		kernel[i] = float32(weight(i) / math.Sqrt(sq))
	}
	noise, rows := make([]float32, wide*wide), make([]float32, wide*wide)
	var state uint64
	for i := range noise {
		// Even from -√3 to √3, which has a deviation of 1.
		noise[i] = float32((float64(splitmix(&state)>>11)/(1<<53)*2 - 1) * math.Sqrt(3))
	}
	// Converting each product keeps processors from fusing it with the sum,
	// so that all give the same grain.
	for y := range wide {
		from, to := noise[y*wide:(y+1)*wide], rows[y*wide:(y+1)*wide]
		for i, w := range kernel {
			at := i - len(kernel)/2 + wide
			for x := range to {
				to[x] += float32(from[(x+at)%wide] * w)
			}
		}
	}
	t := &grainTile{pix: make([]uint8, 4*grainSide*grainSide)}
	sum := make([]float32, wide)
	for y := range wide {
		clear(sum)
		for i, w := range kernel {
			from := rows[(y+i-len(kernel)/2+wide)%wide*wide:]
			for x := range sum {
				sum[x] += float32(from[x] * w)
			}
		}
		for x, v := range sum {
			quarter := x/grainSide + y/grainSide*2
			t.pix[4*(y%grainSide*grainSide+x%grainSide)+quarter] = uint8(min(max(float32(v*255/8)+128.5, 0), 255))
		}
	}
	return t
}

// grainTiles are the tiles the workers of renders share, by the pixels of their
// specks: few, as only a size that changes needs many.
var grainTiles struct {
	sync.Mutex
	bySpeck map[float64]*grainTile
}

func grainTileOf(speck float64) *grainTile {
	speck = max(speck, 1)
	grainTiles.Lock()
	defer grainTiles.Unlock()
	t := grainTiles.bySpeck[speck]
	if t == nil {
		if len(grainTiles.bySpeck) >= 4 || grainTiles.bySpeck == nil {
			grainTiles.bySpeck = map[float64]*grainTile{}
		}
		t = newGrainTile(speck)
		grainTiles.bySpeck[speck] = t
	}
	return t
}

// grainStart returns where in its tile a frame's grain begins.
func grainStart(frame int) image.Point {
	state := uint64(frame)
	r := splitmix(&state)
	return image.Pt(int(r%(2*grainSide)), int(r>>32%(2*grainSide)))
}
