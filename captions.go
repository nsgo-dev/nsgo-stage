package motion

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/nsgo-dev/nsgo/core"
)

// Caption is text shown from Start until End: a cue of a subtitle file,
// or a word a speech-to-text tool timed. A word's Text keeps the space
// before it, as Whisper gives it, so that a page's words join into its
// text in any language.
type Caption struct {
	Text       string
	Start, End time.Duration
}

// shows reports whether c is shown at t.
func (c Caption) shows(t time.Duration) bool { return c.Start <= t && t < c.End }

// CaptionAt returns the index of the first of captions shown at t, such
// as a Frame's Time, or -1 when none is.
func CaptionAt(captions []Caption, t time.Duration) int {
	for i, c := range captions {
		if c.shows(t) {
			return i
		}
	}
	return -1
}

// Page is words shown together, from its first word's start to its last
// word's end.
type Page struct {
	Start, End time.Duration
	Words      []Caption
}

// Text returns the page's words joined, without the space before the
// first.
func (p Page) Text() string {
	var b strings.Builder
	for _, w := range p.Words {
		b.WriteString(w.Text)
	}
	return strings.TrimLeftFunc(b.String(), unicode.IsSpace)
}

// WordAt returns the index of the page's word spoken at t, or -1
// between words and outside the page.
func (p Page) WordAt(t time.Duration) int { return CaptionAt(p.Words, t) }

// PageAt returns the index of the first of pages shown at t, or -1 when
// none is.
func PageAt(pages []Page, t time.Duration) int {
	for i, p := range pages {
		if p.Start <= t && t < p.End {
			return i
		}
	}
	return -1
}

// paginate groups words in order, starting a new page before each word
// fits rejects. fits never sees an empty page.
func paginate(words []Caption, fits func(page []Caption, next Caption) bool) []Page {
	var pages []Page
	start := 0
	for i := range words {
		if i > start && !fits(words[start:i], words[i]) {
			pages = append(pages, newPage(words[start:i]))
			start = i
		}
	}
	if start < len(words) {
		pages = append(pages, newPage(words[start:]))
	}
	return pages
}

func newPage(words []Caption) Page {
	p := Page{Start: words[0].Start, End: words[0].End, Words: words}
	for _, w := range words[1:] {
		p.Start, p.End = min(p.Start, w.Start), max(p.End, w.End)
	}
	return p
}

// PagesByCount groups words into pages of n words, the last page
// holding what is left.
func PagesByCount(words []Caption, n int) []Page {
	return paginate(words, func(page []Caption, _ Caption) bool { return len(page) < n })
}

// PagesByDuration groups words into pages that last at most d from
// their first word's start to their last word's end. A word longer than
// d gets a page of its own.
func PagesByDuration(words []Caption, d time.Duration) []Page {
	return paginate(words, func(page []Caption, next Caption) bool { return next.End-page[0].Start <= d })
}

// PagesByWidth groups words into pages whose text is at most width
// points wide in font, measured by the platform's text engine as frames
// draw it. A word wider than width gets a page of its own. Call it
// before rendering, after registering the font.
func PagesByWidth(words []Caption, width float32, font core.Font) []Page {
	fonts.RLock()
	defer fonts.RUnlock()
	d := newDrawing()
	return paginate(words, func(page []Caption, next Caption) bool {
		text := Page{Words: append(page[:len(page):len(page)], next)}.Text()
		return d.MeasureText(text, font) <= width
	})
}

// ParseSRT parses a SubRip file's cues in the file's order. Their
// numbers are optional and their formatting tags are dropped.
func ParseSRT(data []byte) ([]Caption, error) {
	var captions []Caption
	for _, b := range blocks(data) {
		lines, at := b.lines, 0
		if !strings.Contains(lines[0], "-->") {
			if _, err := strconv.Atoi(strings.TrimSpace(lines[0])); err != nil || len(lines) < 2 {
				return nil, fmt.Errorf("motion: SRT line %d: want a cue number and its timing, got %q", b.line, lines[0])
			}
			at = 1
		}
		c, err := parseCue(lines[at:], b.line+at, "SRT")
		if err != nil {
			return nil, err
		}
		captions = append(captions, c)
	}
	return captions, nil
}

// ParseVTT parses a WebVTT file's cues in the file's order. Comments,
// styles, regions, cue settings and cue identifiers are skipped, and the
// cues' tags dropped.
func ParseVTT(data []byte) ([]Caption, error) {
	bs := blocks(data)
	if len(bs) == 0 || bs[0].line != 1 || !vttKeyword(bs[0].lines[0], "WEBVTT") {
		return nil, fmt.Errorf("motion: VTT line 1: want the WEBVTT header")
	}
	var captions []Caption
	for _, b := range bs[1:] {
		lines, at := b.lines, 0
		if !strings.Contains(lines[0], "-->") {
			if vttKeyword(lines[0], "NOTE") || vttKeyword(lines[0], "STYLE") || vttKeyword(lines[0], "REGION") {
				continue
			}
			if len(lines) < 2 || !strings.Contains(lines[1], "-->") {
				return nil, fmt.Errorf("motion: VTT line %d: want a cue timing, got %q", b.line, lines[0])
			}
			at = 1
		}
		c, err := parseCue(lines[at:], b.line+at, "VTT")
		if err != nil {
			return nil, err
		}
		c.Text = decodeEntities(c.Text)
		captions = append(captions, c)
	}
	return captions, nil
}

// vttKeyword reports whether line is keyword alone or followed by a
// space or tab.
func vttKeyword(line, keyword string) bool {
	rest, ok := strings.CutPrefix(line, keyword)
	return ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t')
}

type block struct {
	line  int // the 1-based line the block starts on
	lines []string
}

// blocks splits a subtitle file into its blocks of lines between blank
// lines.
func blocks(data []byte) []block {
	text := strings.TrimPrefix(string(data), "\uFEFF")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	var bs []block
	inBlock := false
	for i, line := range strings.Split(text, "\n") {
		switch {
		case strings.TrimSpace(line) == "":
			inBlock = false
		case inBlock:
			bs[len(bs)-1].lines = append(bs[len(bs)-1].lines, line)
		default:
			bs, inBlock = append(bs, block{line: i + 1, lines: []string{line}}), true
		}
	}
	return bs
}

// parseCue parses a cue's timing line and the text lines after it; line
// is the timing line's number.
func parseCue(lines []string, line int, format string) (Caption, error) {
	from, to, ok := strings.Cut(lines[0], "-->")
	fail := func(what string) (Caption, error) {
		return Caption{}, fmt.Errorf("motion: %s line %d: %s in %q", format, line, what, lines[0])
	}
	if !ok {
		return fail("want start --> end")
	}
	// Settings, such as WebVTT's position, follow the end.
	fields := strings.Fields(to)
	if len(fields) == 0 {
		return fail("missing end time")
	}
	start, err := parseTimestamp(strings.TrimSpace(from))
	if err != nil {
		return fail(err.Error())
	}
	end, err := parseTimestamp(fields[0])
	if err != nil {
		return fail(err.Error())
	}
	if end < start {
		return fail("end before start")
	}
	return Caption{Text: stripTags(strings.Join(lines[1:], "\n")), Start: start, End: end}, nil
}

// parseTimestamp parses [hours:]minutes:seconds.milliseconds, with a
// comma or a point before the milliseconds.
func parseTimestamp(s string) (time.Duration, error) {
	bad := fmt.Errorf("bad time %q", s)
	hms, ms, ok := strings.Cut(strings.Replace(s, ",", ".", 1), ".")
	parts := strings.Split(hms, ":")
	if !ok || len(ms) != 3 || len(parts) < 2 || len(parts) > 3 {
		return 0, bad
	}
	if len(parts) == 2 {
		parts = append([]string{"0"}, parts...)
	}
	var v [4]int
	for i, p := range append(parts, ms) {
		n, err := strconv.Atoi(p)
		if err != nil || strings.Trim(p, "0123456789") != "" || (i == 1 || i == 2) && len(p) != 2 {
			return 0, bad
		}
		v[i] = n
	}
	if v[1] > 59 || v[2] > 59 {
		return 0, bad
	}
	return time.Duration(v[0])*time.Hour + time.Duration(v[1])*time.Minute +
		time.Duration(v[2])*time.Second + time.Duration(v[3])*time.Millisecond, nil
}

// stripTags drops markup a caption is styled with: HTML-like tags, which
// include WebVTT's voices and word timestamps, and SubStation's {\…}.
func stripTags(s string) string {
	var b strings.Builder
	for {
		i := strings.IndexAny(s, "<{")
		if i < 0 {
			break
		}
		end := ">"
		if s[i] == '{' {
			if !strings.HasPrefix(s[i:], `{\`) {
				b.WriteString(s[:i+1])
				s = s[i+1:]
				continue
			}
			end = "}"
		}
		j := strings.Index(s[i:], end)
		if j < 0 {
			break
		}
		b.WriteString(s[:i])
		s = s[i+j+1:]
	}
	b.WriteString(s)
	return b.String()
}

var entities = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'",
	"&nbsp;", " ", "&lrm;", "‎", "&rlm;", "‏")

// decodeEntities decodes WebVTT's character references.
func decodeEntities(s string) string { return entities.Replace(s) }
