package motion

import (
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
)

// splitLine splits a line into the pieces by asks for, unplaced.
func splitLine(line string, font core.Font, by TextUnit) []span {
	if by == ByLine || strings.ContainsAny(line, "\n\r\v\f\u0085\u2028\u2029") {
		return nil
	}
	clusters := layoutClusters(line, font)
	if clusters != nil {
		defer clusters.Release()
	}
	var spans []span
	for at := 0; at < len(line); {
		// The space before a word, then the word.
		n := strings.IndexFunc(line[at:], func(r rune) bool { return !isGap(r) })
		if n < 0 {
			n = len(line) - at
		}
		if len(spans) > 0 {
			spans[len(spans)-1].spaces = utf8.RuneCountInString(line[at : at+n])
		}
		if at += n; at == len(line) {
			break
		}
		end := len(line)
		if n := strings.IndexFunc(line[at:], isGap); n >= 0 {
			end = at + n
		}
		spans = append(spans, splitRun(line, at, end, clusters, by)...)
		at = end
	}
	return spans
}

// splitRun splits line[start:end], which has no spaces.
func splitRun(line string, start, end int, clusters *clusterLayout, by TextUnit) []span {
	run := line[start:end]
	spans := []span{{start: start, end: end, word: true}}
	if strings.ContainsFunc(run, isRTL) {
		return spans
	}
	prev := rune(-1) // the character before i, without its marks
	for i, r := range run {
		if i == 0 {
			prev = r
			continue
		}
		if extends(run[:i], r) || clusters != nil && clusters.joins(start+i) {
			continue
		}
		last := &spans[len(spans)-1]
		word := splitsWord(prev, r)
		split := word
		if by == ByCharacter {
			split = splitsCharacter(line[last.start:start+i], prev, r)
		}
		if split {
			last.end = start + i
			spans = append(spans, span{start: start + i, end: end, word: word})
		}
		prev = r
	}
	return spans
}

// splitsWord reports whether a word ends between a and b, which no space
// separates: beside a Chinese or Japanese character, but not before
// punctuation closing it, after punctuation opening the next or within
// katakana.
func splitsWord(a, b rune) bool {
	switch {
	case !isCJK(a) && !isCJK(b), closes(b), opens(a), strings.ContainsRune(smallKana, b):
		return false
	case unicode.Is(unicode.Katakana, b) && (unicode.Is(unicode.Katakana, a) || a == 'ー'):
		return false
	}
	return true
}

// splitsCharacter reports whether b, which prev comes before, starts a
// new piece after piece.
func splitsCharacter(piece string, prev, b rune) bool {
	switch {
	case unicode.In(prev, joined...) && unicode.In(b, joined...):
		return false
	case closes(b):
		return !strings.ContainsFunc(piece, isCJK)
	case opens(prev):
		return !isCJK(prev) && !isCJK(b)
	}
	return true
}

// joined are the left-to-right scripts whose letters join, or hang from
// one line; the others are right-to-left.
var joined = []*unicode.RangeTable{unicode.Mongolian, unicode.Phags_Pa,
	unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi}

// smallKana and the marks after it never start a word.
const smallKana = "ぁぃぅぇぉっゃゅょゎゕゖァィゥェォッャュョヮヵヶー々〻ゝゞヽヾ"

// isGap reports whether r separates words and draws nothing.
func isGap(r rune) bool { return unicode.IsSpace(r) || r == '\u200b' }

// isCJK reports whether r is of Chinese or Japanese, or full-width
// punctuation they use.
func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Bopomofo) ||
		r >= 0x3001 && r <= 0x303f || r >= 0x30a0 && r <= 0x30ff || r >= 0xfe30 && r <= 0xfe4f ||
		r >= 0xff01 && r <= 0xff9f
}

// closes reports whether r is punctuation that stays with the character
// before it.
func closes(r rune) bool {
	return unicode.In(r, unicode.Pe, unicode.Pf) || strings.ContainsRune(",.!?:;%、。，．・：；？！％…‥—～〜", r)
}

// opens reports whether r is punctuation that stays with the character
// after it.
func opens(r rune) bool { return unicode.In(r, unicode.Ps, unicode.Pi) }

// isRTL reports whether r is of a right-to-left script.
func isRTL(r rune) bool {
	return r >= 0x0590 && r <= 0x08ff || r >= 0xfb1d && r <= 0xfdff || r >= 0xfe70 && r <= 0xfefe ||
		r >= 0x10800 && r <= 0x10fff || r >= 0x1e800 && r <= 0x1efff
}

// viramas join the consonants beside them.
const viramas = "\u0acd\u0b4d\u0c4d\u0d4d"

// extends reports whether r continues the character text ends in, as a
// mark, a part of an emoji sequence or a Hangul letter of a syllable. The
// layout joins most of these itself, but not where a font lacks them.
func extends(text string, r rune) bool {
	last, _ := utf8.DecodeLastRuneInString(text)
	switch {
	case unicode.Is(unicode.M, r), unicode.Is(unicode.Cf, r),
		r >= 0x1f3fb && r <= 0x1f3ff,                       // skin tones
		r == 0x0e33, r == 0x0eb3, r == 0xff9e, r == 0xff9f, // Thai, Lao and half-width kana marks
		last == 0x200d, last == 0x200c, last == 0x2060, // joiners
		strings.ContainsRune(viramas, last) && unicode.IsLetter(r): // conjuncts
		return true
	case isRegional(r):
		// Flags are pairs.
		n := 0
		for len(text) > 0 {
			c, size := utf8.DecodeLastRuneInString(text)
			if !isRegional(c) {
				break
			}
			n, text = n+1, text[:len(text)-size]
		}
		return n%2 == 1
	}
	// Leading, then vowel, then trailing letters of a Hangul syllable.
	a, b := hangul(last), hangul(r)
	return b != 0 && a != 0 && a <= b
}

func isRegional(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }

// hangul returns the order of a conjoining letter in its syllable: 1
// leading, 2 vowel, 3 trailing. Letters outside them give 0.
func hangul(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115f, r >= 0xa960 && r <= 0xa97c:
		return 1
	case r >= 0x1160 && r <= 0x11a7, r >= 0xd7b0 && r <= 0xd7c6:
		return 2
	case r >= 0x11a8 && r <= 0x11ff, r >= 0xd7cb && r <= 0xd7fb:
		return 3
	}
	return 0
}

// clusterLayout is a line laid out by the platform, which knows where its
// characters are.
type clusterLayout struct {
	core.TextLayout
	tester interface {
		RangeRects(start, end int, out []core.Bounds) []core.Bounds
	}
	units []int // the UTF-16 offset of each byte
}

// layoutClusters lays text out unwrapped, or returns nil where the engine
// does not say where characters are.
func layoutClusters(text string, font core.Font) *clusterLayout {
	engine := textEngine()
	if engine == nil {
		return nil
	}
	p := engine.Prepare(&core.AttributedText{Text: text,
		Style: core.TextStyle{Font: font, Color: core.RGB(0), Align: core.TextAlignStart}})
	defer p.Release()
	l := p.Layout(p.Measure(core.Auto))
	c := &clusterLayout{TextLayout: l}
	var ok bool
	if c.tester, ok = l.(interface {
		RangeRects(start, end int, out []core.Bounds) []core.Bounds
	}); !ok {
		l.Release()
		return nil
	}
	c.units = make([]int, len(text)+1)
	for i, n := 0, 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		for range size {
			c.units[i] = n
			i++
		}
		n += utf16.RuneLen(r)
		c.units[i] = n
	}
	return c
}

// rects returns the boxes of the bytes from start to end.
func (c *clusterLayout) rects(start, end int) []core.Bounds {
	return c.tester.RangeRects(c.units[start], c.units[end], nil)
}

// joins reports whether the character starting at byte i is one shape
// with the character before it, as in a ligature: both have the same box.
func (c *clusterLayout) joins(i int) bool {
	u := c.units[i]
	a, b := c.tester.RangeRects(u-1, u, nil), c.tester.RangeRects(u, u+1, nil)
	return len(a) == 1 && len(b) == 1 && a[0] == b[0] && b[0].Size.Width > 0
}
