package motion

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
)

// TextUnit is what SplitText and SplitTextBox split text into.
type TextUnit uint8

const (
	// ByCharacter splits text into the characters a reader sees: a letter
	// with its marks, an emoji sequence, a ligature. Punctuation closing
	// or opening Chinese and Japanese stays with the character it belongs
	// to. Words in right-to-left and joined scripts, such as Arabic, stay
	// whole.
	ByCharacter TextUnit = iota
	// ByWord splits text at its spaces, and Chinese and Japanese, which
	// have none, into characters and runs of katakana. Punctuation stays
	// with its word.
	ByWord
	// ByLine keeps each line whole.
	ByLine
)

// TextPiece is a piece of split text at its place at rest.
type TextPiece struct {
	// Text is what the piece draws, without the space around it.
	Text string
	// Index counts the pieces, Word the words and Line the lines with
	// text, each through the whole text, from 0 in reading order.
	Index, Word, Line int
	// X and Y are where the piece's baseline starts: in the drawing's
	// points when Fill passes the piece, and from TextPieces.Piece as
	// text aligned left at (0, 0) has it.
	X, Y float32
	// Width is how far the piece advances. Ascent and Descent reach above
	// and below the baseline, the same for all of a line.
	Width, Ascent, Descent float32

	// spaces counts the spaces after the piece on its line.
	spaces int
}

// Bounds returns the piece's box from (X, Y): as wide as it advances and
// as high as its line. Slanted and swash letters may reach past its sides.
func (p TextPiece) Bounds() core.Bounds {
	return core.Bounds{
		Origin: core.Point{Y: core.Points(-p.Ascent)},
		Size:   core.Size{Width: core.Points(p.Width), Height: core.Points(p.Ascent + p.Descent)},
	}
}

// Row returns Bounds reaching the line's height further on both sides,
// clear of all the piece draws: the mask of a piece rising or falling
// into its line.
func (p TextPiece) Row() core.Bounds {
	b := p.Bounds()
	b.Origin.X -= b.Size.Height
	b.Size.Width += 2 * b.Size.Height
	return b
}

// PieceStyle is how Fill draws a piece. Fill passes it at rest, where the
// piece looks as the whole text does, so a style function sets only what
// moves.
type PieceStyle struct {
	// X and Y move the piece from its place, in points.
	X, Y float32
	// Scale sizes the piece and Rotate turns it, in radians clockwise,
	// about its origin: OriginX and OriginY across and down its Bounds,
	// from 0 to 1. At rest Scale is 1 and the origin the middle.
	Scale, Rotate    float32
	OriginX, OriginY float32
	// Alpha multiplies the drawing's alpha, 1 at rest.
	Alpha float32
	// Color fills the piece; 0 keeps the drawing's fill, which moves
	// with the piece when it is a gradient.
	Color core.Color
	// Space widens the gap after the piece, in points, moving the rest of
	// its line, which keeps its alignment. By character each space in the
	// gap widens as well, so that one Space for every piece is letter
	// spacing.
	Space float32
	// Mask, unless zero, shows only what the piece draws inside this box
	// from (X, Y), where the box stays while the piece moves, scales and
	// turns through it. See TextPiece.Row and TextPiece.Bounds.
	Mask core.Bounds
}

var restStyle = PieceStyle{Scale: 1, OriginX: 0.5, OriginY: 0.5, Alpha: 1}

// TextPieces is text split into pieces, laid out by the platform's text
// engine. It never changes, so frames and renders may share it.
type TextPieces struct {
	pieces []TextPiece
	lines  []pieceLine
	font   core.Font
	by     TextUnit
}

// pieceLine is a line of the text and its pieces, pieces[from:to].
type pieceLine struct {
	text     string
	from, to int
	// x is where the line starts, from the point the text is drawn at,
	// by alignment: left, center and right. y is where its baseline is,
	// by the drawing's text baseline.
	x [3]float32
	y [len(baselines)]float32
	// order lists the pieces from left to right where that is not their
	// own order.
	order []int
}

var (
	aligns    = [...]core.TextAlign{core.TextAlignLeft, core.TextAlignCenter, core.TextAlignRight}
	baselines = [...]core.TextBaseline{
		core.BaselineAlphabetic, core.BaselineTop, core.BaselineHanging,
		core.BaselineMiddle, core.BaselineIdeographic, core.BaselineBottom,
	}
)

// SplitText splits one line of text, drawn in font as FillText draws it.
// Call it after registering the font, before rendering or in Draw: the
// same text splits once. A font whose letters change with their neighbors
// beyond ligatures, such as a connected script, needs ByWord. On Linux,
// text mixing Chinese and Latin needs a font with both: Pango shifts the
// baseline of a line whose fonts differ, but not of its pieces alone.
func SplitText(text string, font core.Font, by TextUnit) *TextPieces {
	return splitText(text, -1, font, by)
}

// SplitTextBox splits text wrapped at width, drawn in font as FillTextBox
// draws it, or only at its line breaks when width is 0. It splits as
// SplitText does.
func SplitTextBox(text string, width float32, font core.Font, by TextUnit) *TextPieces {
	return splitText(text, max(width, 0), font, by)
}

// Len returns how many pieces the text has.
func (t *TextPieces) Len() int { return len(t.pieces) }

// Lines returns how many lines with text the text has.
func (t *TextPieces) Lines() int { return len(t.lines) }

// Piece returns piece i, placed as text aligned left at (0, 0).
func (t *TextPieces) Piece(i int) TextPiece { return t.pieces[i] }

// Fill draws the text at (x, y), where FillText draws it, or FillTextBox
// for a SplitTextBox, in d's alignment, baseline, fill and alpha. style
// is called for each piece in order to change how it is drawn; with a nil
// style the text is drawn whole. Pieces draw in order, each with d's
// shadow, which falls on those before it.
func (t *TextPieces) Fill(d *core.Drawing, x, y float32, style func(p TextPiece, s *PieceStyle)) {
	align, baseline, alpha := textState(d)
	d.Save().SetTextAlign(core.TextAlignLeft).SetTextBaseline(core.BaselineAlphabetic)
	defer d.Restore()
	var styles []PieceStyle
	var shifts []float32
	for _, l := range t.lines {
		lx, ly := x+l.x[align], y+l.y[baseline]
		if style == nil {
			d.FillText(l.text, lx, ly, t.font)
			continue
		}
		pieces := t.pieces[l.from:l.to]
		// place moves a piece from where Piece has it.
		place := func(p TextPiece) TextPiece {
			p.X, p.Y = lx+p.X-l.x[0], ly
			return p
		}
		styles = styles[:0]
		for _, p := range pieces {
			s := restStyle
			style(place(p), &s)
			styles = append(styles, s)
		}
		shifts = t.shifts(shifts[:0], l, styles, align)
		for i, p := range pieces {
			p = place(p)
			p.X += shifts[i]
			fillPiece(d, p, styles[i], t.font, alpha)
		}
	}
}

// shifts appends how far each piece of l moves for the Space of those
// beside it, the line keeping its alignment.
func (t *TextPieces) shifts(out []float32, l pieceLine, styles []PieceStyle, align int) []float32 {
	n := l.to - l.from
	at := func(i int) int {
		if l.order != nil {
			return l.order[i]
		}
		return i
	}
	out = append(out, make([]float32, n)...)
	var sum float32
	for i := 1; i < n; i++ {
		// The gap is the earlier piece's, on either side of it.
		k := min(at(i-1), at(i))
		space := styles[k].Space
		if t.by == ByCharacter {
			space *= float32(1 + t.pieces[l.from+k].spaces)
		}
		sum += space
		out[at(i)] = sum
	}
	for i := range out {
		out[i] -= sum * float32(align) / 2
	}
	return out
}

// fillPiece draws p, placed at its X and Y, in style s.
func fillPiece(d *core.Drawing, p TextPiece, s PieceStyle, font core.Font, alpha float32) {
	if s.Alpha <= 0 || s.Scale == 0 {
		return
	}
	still := s
	still.Space = 0
	if still == restStyle {
		d.FillText(p.Text, p.X, p.Y, font)
		return
	}
	d.Save()
	if m := s.Mask; m != (core.Bounds{}) {
		d.ClipPath(new(core.Path).Rect(p.X+float32(m.Origin.X), p.Y+float32(m.Origin.Y),
			float32(m.Size.Width), float32(m.Size.Height)), core.NonZero)
	}
	if s.Alpha != 1 {
		d.SetAlpha(alpha * s.Alpha)
	}
	if s.Color != 0 {
		d.SetFillColor(s.Color)
	}
	// The text keeps its coordinates, so a gradient stays on its letters.
	if s.Scale != 1 || s.Rotate != 0 {
		ox, oy := p.X+s.OriginX*p.Width, p.Y-p.Ascent+s.OriginY*(p.Ascent+p.Descent)
		d.Translate(ox+s.X, oy+s.Y)
		if s.Rotate != 0 {
			d.Rotate(s.Rotate)
		}
		if s.Scale != 1 {
			d.Scale(s.Scale, s.Scale)
		}
		d.Translate(-ox, -oy)
	} else if s.X != 0 || s.Y != 0 {
		d.Translate(s.X, s.Y)
	}
	d.FillText(p.Text, p.X, p.Y, font).Restore()
}

// textState returns what d draws text with now: its alignment and
// baseline, as indexes of aligns and baselines, and its alpha.
func textState(d *core.Drawing) (align, baseline int, alpha float32) {
	alpha = 1
	var hasAlign, hasBaseline, hasAlpha bool
	restored := 0
	for i := len(d.Ops) - 1; i >= 0 && !(hasAlign && hasBaseline && hasAlpha); i-- {
		op := &d.Ops[i]
		switch op.Kind {
		case core.DrawRestore:
			restored++
			continue
		case core.DrawSave:
			restored = max(restored-1, 0)
			continue
		}
		if restored > 0 {
			continue
		}
		switch op.Kind {
		case core.DrawTextAlign:
			if !hasAlign {
				hasAlign = true
				switch op.TextAlign {
				case core.TextAlignCenter:
					align = 1
				case core.TextAlignEnd, core.TextAlignRight:
					align = 2
				}
			}
		case core.DrawTextBaseline:
			if !hasBaseline {
				hasBaseline = true
				for k, b := range baselines {
					if b == op.TextBaseline {
						baseline = k
					}
				}
			}
		case core.DrawAlpha:
			if !hasAlpha {
				hasAlpha = true
				// A transition multiplies the alphas its scene sets.
				if op.W != sceneAlpha {
					alpha = op.A
				}
			}
		}
	}
	return align, baseline, alpha
}

// splitKey is a text split in a font without axes or features.
type splitKey struct {
	text     string
	width    float32
	by       TextUnit
	family   string
	language string
	size     core.Points
	weight   core.FontWeight
	italic   bool
	variant  core.FontVariant
}

// splitCache keeps split texts, so that a frame may split its text again
// each time it is recorded. RegisterFont clears it.
type splitCache struct {
	mu      sync.Mutex
	entries map[splitKey]*TextPieces
}

var splits splitCache

func (c *splitCache) clear() {
	c.mu.Lock()
	c.entries = nil
	c.mu.Unlock()
}

// splitText splits text wrapped at width, or as one line when width is
// negative.
func splitText(text string, width float32, font core.Font, by TextUnit) *TextPieces {
	fonts.RLock()
	defer fonts.RUnlock()
	if len(font.Axes) > 0 || len(font.Features) > 0 {
		return newTextPieces(text, width, font, by)
	}
	k := splitKey{text, width, by, font.Family, font.Language, font.Size, font.Weight, font.Italic, font.Variant}
	splits.mu.Lock()
	defer splits.mu.Unlock()
	if t := splits.entries[k]; t != nil {
		return t
	}
	t := newTextPieces(text, width, font, by)
	if splits.entries == nil || len(splits.entries) >= 1024 {
		splits.entries = map[splitKey]*TextPieces{}
	}
	splits.entries[k] = t
	return t
}

func newTextPieces(text string, width float32, font core.Font, by TextUnit) *TextPieces {
	t := &TextPieces{font: font, by: by}
	d := newDrawing()
	// record returns the lines NSGo draws the text as, placed from (0, 0).
	record := func(a core.TextAlign, b core.TextBaseline) []core.DrawOp {
		d.SetTextAlign(a).SetTextBaseline(b)
		from := len(d.Ops)
		if width < 0 {
			d.FillText(text, 0, 0, font)
		} else {
			d.FillTextBox(text, 0, 0, width, font)
		}
		return d.Ops[from:]
	}
	for _, op := range record(core.TextAlignLeft, core.BaselineAlphabetic) {
		if strings.TrimFunc(op.Text, isGap) != "" {
			t.lines = append(t.lines, pieceLine{text: op.Text})
		}
		t.font = op.Font
	}
	each := func(ops []core.DrawOp, place func(l *pieceLine, op core.DrawOp)) {
		i := 0
		for _, op := range ops {
			if strings.TrimFunc(op.Text, isGap) != "" {
				place(&t.lines[i], op)
				i++
			}
		}
	}
	for k, a := range aligns {
		each(record(a, core.BaselineAlphabetic), func(l *pieceLine, op core.DrawOp) { l.x[k] = op.X + op.X1 })
	}
	for k, b := range baselines {
		if width >= 0 {
			// A text box has no baseline to align.
			b = core.BaselineAlphabetic
		}
		each(record(core.TextAlignLeft, b), func(l *pieceLine, op core.DrawOp) { l.y[k] = op.Y + op.Y1 })
	}
	word := 0
	for i := range t.lines {
		l := &t.lines[i]
		l.from = len(t.pieces)
		m := d.TextMetrics(l.text, t.font)
		for _, s := range placeSpans(d, l, splitLine(l.text, t.font, by), t.font) {
			if s.word && len(t.pieces) > 0 {
				word++
			}
			t.pieces = append(t.pieces, TextPiece{
				Text: l.text[s.start:s.end], Index: len(t.pieces), Word: word, Line: i,
				X: l.x[0] + s.x, Y: l.y[0], Width: s.width, Ascent: m.Ascent, Descent: m.Descent,
				spaces: s.spaces,
			})
		}
		l.to = len(t.pieces)
	}
	return t
}

// span is a piece of a line: its bytes, whether it starts a word, the
// spaces after it, and its place from the line's start.
type span struct {
	start, end int
	word       bool
	spaces     int
	x, width   float32
}

// placeSpans places spans on their line, or returns the whole line as one
// when they would not draw as it does.
func placeSpans(d *core.Drawing, l *pieceLine, spans []span, font core.Font) []span {
	whole := []span{{end: len(l.text), word: true, width: d.MeasureText(l.text, font)}}
	if len(spans) == 0 {
		return whole
	}
	if strings.ContainsFunc(l.text, isRTL) {
		if !placeBidi(d, l, spans, font) {
			return whole
		}
		return spans
	}
	for i := range spans {
		s := &spans[i]
		// What precedes a piece ends where its own width begins, which
		// counts the kerning before it and not the kerning after it.
		s.width = d.MeasureText(l.text[s.start:s.end], font)
		s.x = d.MeasureText(l.text[:s.end], font) - s.width
	}
	return spans
}

// placeBidi places the spans of a line with right-to-left text where the
// line's layout has them, and reports whether each stays in one box and
// lays out alone as it does in the line.
func placeBidi(d *core.Drawing, l *pieceLine, spans []span, font core.Font) bool {
	line := layoutClusters(l.text, font)
	if line == nil {
		return false
	}
	defer line.Release()
	all := line.rects(0, len(l.text))
	if len(all) != 1 {
		return false
	}
	slack := 0.05 * font.Size
	for i := range spans {
		s := &spans[i]
		at := line.rects(s.start, s.end)
		alone := layoutClusters(l.text[s.start:s.end], font)
		if len(at) != 1 || alone == nil {
			return false
		}
		zero := alone.rects(0, s.end-s.start)
		same := len(zero) == 1
		for k := s.start; same && k < s.end; {
			_, size := utf8.DecodeRuneInString(l.text[k:])
			a, b := line.rects(k, k+size), alone.rects(k-s.start, k-s.start+size)
			k += size
			same = len(a) == len(b)
			for j := 0; same && j < len(a); j++ {
				off := (a[j].Origin.X - at[0].Origin.X) - (b[j].Origin.X - zero[0].Origin.X)
				same = math.Abs(float64(off)) <= float64(slack)
			}
		}
		alone.Release()
		if !same {
			return false
		}
		s.x = float32(at[0].Origin.X - all[0].Origin.X)
		s.width = d.MeasureText(l.text[s.start:s.end], font)
	}
	l.order = make([]int, len(spans))
	for i := range l.order {
		l.order[i] = i
	}
	slices.SortStableFunc(l.order, func(a, b int) int { return cmp.Compare(spans[a].x, spans[b].x) })
	return true
}
