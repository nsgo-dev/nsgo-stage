package motion

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func ms(n int) time.Duration { return time.Duration(n) * time.Millisecond }

func TestParseSRT(t *testing.T) {
	// A byte order mark, Windows line ends, a cue without its number,
	// extra blank lines and formatting tags.
	src := "\uFEFF1\r\n00:00:01,000 --> 00:00:02,500\r\n<i>Hello</i> there\r\n\r\n\r\n" +
		"00:00:03,000 --> 00:00:04,000 X1:10 X2:20\r\n{\\an8}Two\r\nlines\r\n\r\n" +
		"3\r\n01:02:03.004 --> 01:02:04,000\r\n\r\n"
	got, err := ParseSRT([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []Caption{
		{"Hello there", ms(1000), ms(2500)},
		{"Two\nlines", ms(3000), ms(4000)},
		{"", time.Hour + 2*time.Minute + 3*time.Second + ms(4), time.Hour + 2*time.Minute + 4*time.Second},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseSRT = %q, want %q", got, want)
	}
	if got, err := ParseSRT(nil); err != nil || len(got) != 0 {
		t.Errorf("empty file = %v, %v; want no captions", got, err)
	}
}

func TestParseSRTErrors(t *testing.T) {
	for _, src := range []string{
		"1\nHello\n", // no timing
		"1\n",        // a number alone
		"one\n00:00:01,000 --> 00:00:02,000\nHi\n", // not a number
		"1\n00:00:01,000 -> 00:00:02,000\nHi\n",    // no arrow
		"1\n00:00:01,000 -->\nHi\n",                // no end
		"1\n00:00:01 --> 00:00:02,000\nHi\n",       // no milliseconds
		"1\n00:00:01,00 --> 00:00:02,000\nHi\n",    // two digits of milliseconds
		"1\n00:61:01,000 --> 00:62:02,000\nHi\n",   // minutes past 59
		"1\n00:00:1a,000 --> 00:00:02,000\nHi\n",   // not a digit
		"1\n00:00:-1,000 --> 00:00:02,000\nHi\n",   // a sign
		"1\n00:00:03,000 --> 00:00:02,000\nHi\n",   // ends before it starts
		"1\n00:00:01,000 --> 00:00:02,000\nHi\n\nstray\n",
	} {
		if got, err := ParseSRT([]byte(src)); err == nil {
			t.Errorf("ParseSRT(%q) = %q, want an error", src, got)
		} else if !strings.Contains(err.Error(), "SRT line ") {
			t.Errorf("ParseSRT(%q) error %q names no line", src, err)
		}
	}
}

func TestParseVTT(t *testing.T) {
	src := `WEBVTT - Example
Kind: captions

NOTE a comment
that spans lines

STYLE
::cue { color: yellow }

intro
00:01.000 --> 00:02.000 align:start position:10%
<v Ann>Fish &amp; chips</v>

00:00:02.000 --> 00:00:03.500
<00:00:02.000><c>One</c> <00:00:02.500><c>two</c>
&lt;three&gt;
`
	got, err := ParseVTT([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []Caption{
		{"Fish & chips", ms(1000), ms(2000)},
		{"One two\n<three>", ms(2000), ms(3500)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseVTT = %q, want %q", got, want)
	}
}

func TestParseVTTErrors(t *testing.T) {
	for _, src := range []string{
		"",
		"00:01.000 --> 00:02.000\nNo header\n",
		"WEBVTTX\n\n00:01.000 --> 00:02.000\nHi\n",
		"\nWEBVTT\n\n00:01.000 --> 00:02.000\nHi\n",
		"WEBVTT\n\nid\nHi\n",                         // an identifier without a timing
		"WEBVTT\n\n00:01.000 --> 00:02\nHi\n",        // no milliseconds
		"WEBVTT\n\n1:00:01.000 --> 1:0:02.000\nHi\n", // one digit of minutes
		"WEBVTT\n\n00:03.000 --> 00:02.000\nHi\n",    // ends before it starts
	} {
		if got, err := ParseVTT([]byte(src)); err == nil {
			t.Errorf("ParseVTT(%q) = %q, want an error", src, got)
		}
	}
}

// words returns words of 400ms each, 100ms apart, from 0.
func words(texts ...string) []Caption {
	ws := make([]Caption, len(texts))
	for i, text := range texts {
		ws[i] = Caption{Text: text, Start: ms(500 * i), End: ms(500*i + 400)}
	}
	return ws
}

func TestCaptionAt(t *testing.T) {
	captions := []Caption{{"a", ms(1000), ms(2000)}, {"b", ms(2000), ms(3000)}, {"c", ms(4000), ms(5000)}}
	for _, c := range []struct {
		t    time.Duration
		want int
	}{{0, -1}, {ms(1000), 0}, {ms(1999), 0}, {ms(2000), 1}, {ms(3500), -1}, {ms(4999), 2}, {ms(5000), -1}} {
		if got := CaptionAt(captions, c.t); got != c.want {
			t.Errorf("CaptionAt(%v) = %d, want %d", c.t, got, c.want)
		}
	}
	// A frame's time picks the caption, inside a sequence from the
	// sequence's start.
	f := Frame{Exact: 75, Count: 300, FPS: 30}
	if got := CaptionAt(captions, f.Time()); got != 1 {
		t.Errorf("caption at frame 75 = %d, want 1", got)
	}
	g, _ := f.Shift(30, 0)
	if got := CaptionAt(captions, g.Time()); got != 0 {
		t.Errorf("caption at frame 45 of a sequence = %d, want 0", got)
	}
}

func pageTexts(pages []Page) []string {
	var texts []string
	for _, p := range pages {
		texts = append(texts, p.Text())
	}
	return texts
}

func TestPagesByCount(t *testing.T) {
	ws := words("One", " two", " three", " four", " five")
	pages := PagesByCount(ws, 2)
	if got, want := pageTexts(pages), []string{"One two", "three four", "five"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("pages %q, want %q", got, want)
	}
	if p := pages[1]; p.Start != ms(1000) || p.End != ms(1900) {
		t.Errorf("second page %v to %v, want 1s to 1.9s", p.Start, p.End)
	}
	for _, c := range []struct {
		t          time.Duration
		page, word int
	}{{ms(200), 0, 0}, {ms(600), 0, 1}, {ms(950), -1, -1}, {ms(1450), 1, -1}, {ms(1500), 1, 1}, {ms(2399), 2, 0}, {ms(2400), -1, -1}} {
		page := PageAt(pages, c.t)
		word := -1
		if page >= 0 {
			word = pages[page].WordAt(c.t)
		}
		if page != c.page || word != c.word {
			t.Errorf("at %v: page %d word %d, want page %d word %d", c.t, page, word, c.page, c.word)
		}
	}
	if got := PagesByCount(nil, 3); got != nil {
		t.Errorf("no words gave pages %v", got)
	}
}

func TestPagesByDuration(t *testing.T) {
	ws := words("A", " b", " c", " d", " e")
	ws = append(ws, Caption{" long", ms(2500), ms(4000)}, Caption{" f", ms(4000), ms(4200)})
	got := pageTexts(PagesByDuration(ws, ms(900)))
	if want := []string{"A b", "c d", "e", "long", "f"}; !reflect.DeepEqual(got, want) {
		t.Errorf("pages %q, want %q", got, want)
	}
}

func TestPagesByWidth(t *testing.T) {
	ws := words("Captions", " grouped", " into", " pages", " by", " the", " width", " their", " words", " take", " up")
	font := core.Font{Size: 20}
	const width = 150
	pages := PagesByWidth(ws, width, font)
	d := newDrawing()
	n := 0
	for i, p := range pages {
		n += len(p.Words)
		if w := d.MeasureText(p.Text(), font); w > width {
			t.Errorf("page %q is %v wide, over %v", p.Text(), w, width)
		}
		if i+1 < len(pages) {
			more := Page{Words: append(p.Words[:len(p.Words):len(p.Words)], pages[i+1].Words[0])}
			if w := d.MeasureText(more.Text(), font); w <= width {
				t.Errorf("page %q would fit its next word: %v wide", more.Text(), w)
			}
		}
	}
	if n != len(ws) || len(pages) < 3 {
		t.Errorf("%d pages of %d words, want 3 or more of %d", len(pages), n, len(ws))
	}
	// A word wider than the page gets one of its own.
	if got := pageTexts(PagesByWidth(words("a", " extraordinarily", " b"), 30, font)); !reflect.DeepEqual(got, []string{"a", "extraordinarily", "b"}) {
		t.Errorf("narrow pages %q", got)
	}
}

func TestHighlightedWord(t *testing.T) {
	needRenderer(t)
	pages := PagesByCount(words("Say", " each", " word"), 3)
	font := core.Font{Size: 32, Weight: core.FontWeightBold}
	red := core.RGB(0xff0000)
	var spans [3][2]float32
	tl := Timeline{
		Width: 800, Height: 200, FPS: 10, Duration: lasting(20, 10), Scale: 2,
		Background: core.RGB(0xffffff),
		Tracks: drawn(func(d *core.Drawing, f Frame) {
			p := PageAt(pages, f.Time())
			if p < 0 {
				return
			}
			page := pages[p]
			current := page.WordAt(f.Time())
			for i, w := range page.Words {
				// Each word starts where the words before it end, and
				// keeps the space before it.
				x := 20 + d.MeasureText(Page{Words: page.Words[:i]}.Text(), font)
				spans[i] = [2]float32{x, 20 + d.MeasureText(Page{Words: page.Words[:i+1]}.Text(), font)}
				color := core.RGB(0x000000)
				if i == current {
					color = red
				}
				d.SetFillColor(color).FillText(w.Text, x, 60, font)
			}
		}),
	}
	// Frame 6 is 600ms in, while the second word is spoken.
	img, err := Still(tl, 6, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var reds, darks [3]int
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := at(img, x, y)
			pt := float32(x) / 2
			for i, s := range spans {
				if pt < s[0] || pt >= s[1] {
					continue
				}
				switch {
				case c.R > 200 && c.G < 60 && c.B < 60:
					reds[i]++
				case c.R < 60 && c.G < 60 && c.B < 60:
					darks[i]++
				}
			}
		}
	}
	if reds[1] < 50 || reds[0] != 0 || reds[2] != 0 {
		t.Errorf("red pixels per word %v, want only the second's", reds)
	}
	if darks[0] < 50 || darks[2] < 50 || darks[1] != 0 {
		t.Errorf("black pixels per word %v, want the first's and third's", darks)
	}
	// Between pages nothing is drawn.
	img, err = Still(tl, 15, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if box := ink(img); !box.Empty() {
		t.Errorf("drew %v after the page ended", box)
	}
}
