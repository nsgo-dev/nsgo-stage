package motion

import (
	"math"
	"math/rand/v2"
)

// Noise is simplex noise, smooth values from -1 to 1 that wander as
// their coordinates move. It depends only on its seed, so frames that
// read it come out the same each time they are drawn.
type Noise struct {
	perm [512]uint8
}

// NewNoise returns the noise of seed. Make it once, outside Draw, where
// many frames read it.
func NewNoise(seed uint64) *Noise {
	n := &Noise{}
	var p [256]uint8
	for i := range p {
		p[i] = uint8(i)
	}
	// Shuffled by splitmix64 rather than math/rand, so that a seed keeps
	// its noise across Go releases.
	state := seed
	for i := len(p) - 1; i > 0; i-- {
		j := splitmix(&state) % uint64(i+1)
		p[i], p[j] = p[j], p[i]
	}
	for i := range n.perm {
		n.perm[i] = p[i&255]
	}
	return n
}

// splitmix advances state and returns its next 64 random bits.
func splitmix(state *uint64) uint64 {
	*state += 0x9e3779b97f4a7c15
	z := *state
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return z ^ z>>31
}

// Random returns a number from 0 up to 1 that depends only on seed.
func Random(seed uint64) float64 {
	return float64(splitmix(&seed)>>11) / (1 << 53)
}

// Rand returns a source of random numbers that depends only on seed and
// the frame's index, the same each time the frame is drawn, its motion
// blur samples included.
func (f Frame) Rand(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, uint64(f.Index)))
}

var grad3 = [12][3]float64{
	{1, 1, 0}, {-1, 1, 0}, {1, -1, 0}, {-1, -1, 0},
	{1, 0, 1}, {-1, 0, 1}, {1, 0, -1}, {-1, 0, -1},
	{0, 1, 1}, {0, -1, 1}, {0, 1, -1}, {0, -1, -1},
}

var grad4 = [32][4]float64{
	{0, 1, 1, 1}, {0, 1, 1, -1}, {0, 1, -1, 1}, {0, 1, -1, -1},
	{0, -1, 1, 1}, {0, -1, 1, -1}, {0, -1, -1, 1}, {0, -1, -1, -1},
	{1, 0, 1, 1}, {1, 0, 1, -1}, {1, 0, -1, 1}, {1, 0, -1, -1},
	{-1, 0, 1, 1}, {-1, 0, 1, -1}, {-1, 0, -1, 1}, {-1, 0, -1, -1},
	{1, 1, 0, 1}, {1, 1, 0, -1}, {1, -1, 0, 1}, {1, -1, 0, -1},
	{-1, 1, 0, 1}, {-1, 1, 0, -1}, {-1, -1, 0, 1}, {-1, -1, 0, -1},
	{1, 1, 1, 0}, {1, 1, -1, 0}, {1, -1, 1, 0}, {1, -1, -1, 0},
	{-1, 1, 1, 0}, {-1, 1, -1, 0}, {-1, -1, 1, 0}, {-1, -1, -1, 0},
}

// corner returns a simplex corner's share of the noise: its falloff
// from radius² r2 to the fourth power, times its gradient's dot product.
func corner(r2, sq, dot float64) float64 {
	t := r2 - sq
	if t < 0 {
		return 0
	}
	t *= t
	return t * t * dot
}

func fastFloor(v float64) int { return int(math.Floor(v)) }

// At2 returns the noise at (x, y).
func (n *Noise) At2(x, y float64) float64 {
	const (
		f2 = 0.36602540378443864676 // (√3 - 1) / 2
		g2 = 0.21132486540518711775 // (3 - √3) / 6
	)
	s := (x + y) * f2
	i, j := fastFloor(x+s), fastFloor(y+s)
	t := float64(i+j) * g2
	x0, y0 := x-(float64(i)-t), y-(float64(j)-t)
	i1, j1 := 0, 1
	if x0 > y0 {
		i1, j1 = 1, 0
	}
	x1, y1 := x0-float64(i1)+g2, y0-float64(j1)+g2
	x2, y2 := x0-1+2*g2, y0-1+2*g2
	ii, jj := i&255, j&255
	p := &n.perm
	g0 := grad3[int(p[ii+int(p[jj])])%12]
	g1 := grad3[int(p[ii+i1+int(p[jj+j1])])%12]
	gg := grad3[int(p[ii+1+int(p[jj+1])])%12]
	return 70 * (corner(0.5, x0*x0+y0*y0, g0[0]*x0+g0[1]*y0) +
		corner(0.5, x1*x1+y1*y1, g1[0]*x1+g1[1]*y1) +
		corner(0.5, x2*x2+y2*y2, gg[0]*x2+gg[1]*y2))
}

// At3 returns the noise at (x, y, z).
func (n *Noise) At3(x, y, z float64) float64 {
	const f3, g3 = 1.0 / 3, 1.0 / 6
	s := (x + y + z) * f3
	i, j, k := fastFloor(x+s), fastFloor(y+s), fastFloor(z+s)
	t := float64(i+j+k) * g3
	x0, y0, z0 := x-(float64(i)-t), y-(float64(j)-t), z-(float64(k)-t)
	var i1, j1, k1, i2, j2, k2 int
	switch {
	case x0 >= y0 && y0 >= z0:
		i1, i2, j2 = 1, 1, 1
	case x0 >= y0 && x0 >= z0:
		i1, i2, k2 = 1, 1, 1
	case x0 >= y0:
		k1, i2, k2 = 1, 1, 1
	case y0 < z0:
		k1, j2, k2 = 1, 1, 1
	case x0 < z0:
		j1, j2, k2 = 1, 1, 1
	default:
		j1, i2, j2 = 1, 1, 1
	}
	ii, jj, kk := i&255, j&255, k&255
	p := &n.perm
	sum := 0.0
	offsets := [4][3]int{{0, 0, 0}, {i1, j1, k1}, {i2, j2, k2}, {1, 1, 1}}
	for c, o := range offsets {
		cx := x0 - float64(o[0]) + float64(c)*g3
		cy := y0 - float64(o[1]) + float64(c)*g3
		cz := z0 - float64(o[2]) + float64(c)*g3
		g := grad3[int(p[ii+o[0]+int(p[jj+o[1]+int(p[kk+o[2]])])])%12]
		sum += corner(0.6, cx*cx+cy*cy+cz*cz, g[0]*cx+g[1]*cy+g[2]*cz)
	}
	return 32 * sum
}

// At4 returns the noise at (x, y, z, w), such as a 3D point that
// changes over time in w.
func (n *Noise) At4(x, y, z, w float64) float64 {
	const (
		f4 = 0.30901699437494742410 // (√5 - 1) / 4
		g4 = 0.13819660112501051518 // (5 - √5) / 20
	)
	s := (x + y + z + w) * f4
	i, j, k, l := fastFloor(x+s), fastFloor(y+s), fastFloor(z+s), fastFloor(w+s)
	t := float64(i+j+k+l) * g4
	d0 := [4]float64{x - (float64(i) - t), y - (float64(j) - t), z - (float64(k) - t), w - (float64(l) - t)}
	// Each axis's rank among the four orders the simplex's corners.
	var rank [4]int
	for a := range 4 {
		for b := a + 1; b < 4; b++ {
			if d0[a] > d0[b] {
				rank[a]++
			} else {
				rank[b]++
			}
		}
	}
	cell := [4]int{i & 255, j & 255, k & 255, l & 255}
	p := &n.perm
	sum := 0.0
	for c := range 5 {
		var o [4]int
		var d [4]float64
		sq, dot := 0.0, 0.0
		for a := range 4 {
			if rank[a] >= 4-c {
				o[a] = 1
			}
			d[a] = d0[a] - float64(o[a]) + float64(c)*g4
			sq += d[a] * d[a]
		}
		h := int(p[cell[0]+o[0]+int(p[cell[1]+o[1]+int(p[cell[2]+o[2]+int(p[cell[3]+o[3]])])])])
		g := grad4[h%32]
		for a := range 4 {
			dot += g[a] * d[a]
		}
		sum += corner(0.6, sq, dot)
	}
	return 27 * sum
}
