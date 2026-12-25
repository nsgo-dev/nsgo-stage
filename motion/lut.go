package motion

import (
	"bufio"
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// LUT is a color look-up table, for Grade.LUT. It never changes, so any number
// of frames and compositions may share it.
type LUT struct {
	title string
	// mix are the tables the LUT gives the mean of, by their shares.
	mix []tableShare
}

// Title returns the title the file gives itself, empty when it has none.
func (l *LUT) Title() string { return l.title }

type tableShare struct {
	table *lutTable
	share float32
}

// lutTable is a table of colors over a domain. It holds how far each color is
// from the input it stands for, so that one which changes nothing interpolates
// to exactly nothing in half floats.
type lutTable struct {
	size   int
	cube   bool
	lo, hi [3]float32
	// deltas are in the order of a .cube file.
	deltas [][3]float32
}

const (
	maxCube  = 256
	maxCurve = 65536
	// cubeDigits is less than the six decimals of most files tell apart, so
	// that a third written as 0.333333 is no difference.
	cubeDigits = 1e-6
)

// ParseCube parses a .cube file as Adobe's Cube LUT Specification 1.0 and
// DaVinci Resolve write them: a 1D or a 3D table, over a domain of 0 to 1 or
// of its own. Parse a LUT once, before rendering.
func ParseCube(data []byte) (*LUT, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	t := &lutTable{hi: [3]float32{1, 1, 1}}
	lut := &LUT{mix: []tableShare{{t, 1}}}
	line, sized, domainAt := 0, false, 0
	fail := func(format string, args ...any) (*LUT, error) {
		return nil, fmt.Errorf("motion: cube line %d: %s", line, fmt.Sprintf(format, args...))
	}
	want := 0
	// Old Macs end lines with a return alone.
	if !bytes.Contains(data, []byte("\n")) {
		data = bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))
	}
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		line++
		text := strings.TrimSpace(lines.Text())
		if text == "" || text[0] == '#' {
			continue
		}
		fields := strings.Fields(text)
		key := fields[0]
		if c := key[0]; c >= '0' && c <= '9' || c == '-' || c == '+' || c == '.' {
			if !sized {
				return fail("colors come before LUT_1D_SIZE or LUT_3D_SIZE")
			}
			if len(t.deltas) == want {
				return fail("more than the %d colors of the table", want)
			}
			color, err := cubeNumbers(fields, 3)
			if err != nil {
				return fail("%v", err)
			}
			t.deltas = append(t.deltas, [3]float32(color))
			continue
		}
		if len(t.deltas) > 0 {
			return fail("%s among the colors, after %d of %d", key, len(t.deltas), want)
		}
		switch key {
		case "TITLE":
			title := strings.TrimSpace(strings.TrimPrefix(text, key))
			if len(title) < 2 || title[0] != '"' || title[len(title)-1] != '"' {
				return fail("TITLE is not in quotes")
			}
			lut.title = title[1 : len(title)-1]
		case "LUT_1D_SIZE", "LUT_3D_SIZE":
			if sized {
				return fail("a second table size; only one table is supported")
			}
			most := maxCurve
			if t.cube = key == "LUT_3D_SIZE"; t.cube {
				most = maxCube
			}
			if len(fields) != 2 {
				return fail("%s takes one number", key)
			}
			n, err := strconv.Atoi(fields[1])
			if err != nil || n < 2 || n > most {
				return fail("%s is %s, not a whole number from 2 to %d", key, fields[1], most)
			}
			t.size, want, sized = n, n, true
			if t.cube {
				want = n * n * n
			}
		case "DOMAIN_MIN", "DOMAIN_MAX":
			v, err := cubeNumbers(fields[1:], 3)
			if err != nil {
				return fail("%s: %v", key, err)
			}
			domainAt = line
			if key == "DOMAIN_MIN" {
				t.lo = [3]float32(v)
			} else {
				t.hi = [3]float32(v)
			}
		case "LUT_1D_INPUT_RANGE", "LUT_3D_INPUT_RANGE":
			v, err := cubeNumbers(fields[1:], 2)
			if err != nil {
				return fail("%s: %v", key, err)
			}
			domainAt = line
			t.lo, t.hi = [3]float32{v[0], v[0], v[0]}, [3]float32{v[1], v[1], v[1]}
		default:
			return fail("unknown keyword %q", key)
		}
	}
	if err := lines.Err(); err != nil {
		line++
		return fail("%v", err)
	}
	switch {
	case !sized:
		return fail("the file ends without LUT_1D_SIZE or LUT_3D_SIZE")
	case len(t.deltas) != want:
		return fail("the file ends after %d of %d colors", len(t.deltas), want)
	}
	for i := range 3 {
		if t.lo[i] >= t.hi[i] {
			line = domainAt
			return fail("the domain from %v to %v is empty", t.lo, t.hi)
		}
	}
	for i := range t.deltas {
		at := [3]int{i, i, i}
		if t.cube {
			at = [3]int{i % t.size, i / t.size % t.size, i / t.size / t.size}
		}
		for k := range 3 {
			lo, hi := float64(t.lo[k]), float64(t.hi[k])
			d := float64(t.deltas[i][k]) - (lo + (hi-lo)*float64(at[k])/float64(t.size-1))
			if math.Abs(d) < cubeDigits {
				d = 0
			}
			t.deltas[i][k] = float32(d)
		}
	}
	return lut, nil
}

// cubeNumbers parses fields as n numbers a half float holds.
func cubeNumbers(fields []string, n int) ([]float32, error) {
	if len(fields) != n {
		return nil, fmt.Errorf("%d values, want %d numbers", len(fields), n)
	}
	out := make([]float32, n)
	for i, f := range fields {
		v, err := strconv.ParseFloat(f, 32)
		if err != nil || math.IsNaN(v) || math.Abs(v) > 32768 {
			return nil, fmt.Errorf("%q is not a number of a color", f)
		}
		out[i] = float32(v)
	}
	return out, nil
}

// mixLUTs returns the LUT and strength that do s times what a does and t times
// what b does.
func mixLUTs(a *LUT, s float32, b *LUT, t float32) (*LUT, float32) {
	if a == nil {
		s = 0
	}
	if b == nil {
		t = 0
	}
	switch {
	case s <= 0 && t <= 0:
		return nil, 0
	case a == b:
		return a, s + t
	case t <= 0:
		return a, s
	case s <= 0:
		return b, t
	}
	out := &LUT{}
	for _, from := range []struct {
		lut   *LUT
		share float32
	}{{a, s / (s + t)}, {b, t / (s + t)}} {
	next:
		for _, m := range from.lut.mix {
			m.share *= from.share
			for i := range out.mix {
				if out.mix[i].table == m.table {
					out.mix[i].share += m.share
					continue next
				}
			}
			out.mix = append(out.mix, m)
		}
	}
	return out, s + t
}
