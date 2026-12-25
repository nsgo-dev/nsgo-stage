package motion

import (
	"context"
	"fmt"
	"image"
	"runtime"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// texts returns the texts of t's pieces.
func texts(t *TextPieces) []string {
	var out []string
	for i := range t.Len() {
		out = append(out, t.Piece(i).Text)
	}
	return out
}

// atRest leaves pieces as they are, but has Fill draw each of them.
func atRest(TextPiece, *PieceStyle) {}

// slack is how much a pixel of text at the same place may differ: the GPU
// draws a text at the nearest eighth of a pixel, each piece at its own.
const slack = 80

// differ returns the largest difference between two images' channels and
// how many pixels differ by more than slack.
func differ(a, b *image.RGBA) (most, count int) {
	for i := 0; i < len(a.Pix); i += 4 {
		d := 0
		for c := range 4 {
			d = max(d, abs(int(a.Pix[i+c])-int(b.Pix[i+c])))
		}
		most = max(most, d)
		if d > slack {
			count++
		}
	}
	return most, count
}

// differNearby is differ for images whose pixels may have moved by one.
func differNearby(a, b *image.RGBA) (most, count int) {
	for y := range a.Rect.Dy() {
		for x := range a.Rect.Dx() {
			c, least := b.RGBAAt(x, y), 255
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					o := a.RGBAAt(x+dx, y+dy)
					least = min(least, max(abs(int(c.R)-int(o.R)), abs(int(c.G)-int(o.G)), abs(int(c.B)-int(o.B)), abs(int(c.A)-int(o.A))))
				}
			}
			most = max(most, least)
			if least > slack {
				count++
			}
		}
	}
	return most, count
}

func still(t testing.TB, comp Composition, index int) *image.RGBA {
	t.Helper()
	img, err := Still(comp, index, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestTextPiecesAtRest(t *testing.T) {
	needRenderer(t)
	for _, c := range []struct{ name, text string }{
		{"kerning", "AVATAR To. Wave, Type"},
		{"ligatures", "office affluent flow"},
		{"title", "Animate every title by line, word and char"},
		{"marks", "Crème e\u0301te\u0301 q\u0303a"},
		{"chinese", "你好，世界。逐字动画！"},
		{"chinese quotes", "你好，世界。“逐字”动画！"},
		{"chinese and latin", "用 Go 写视频, Hi"},
		{"latin first", "NSGo 舞台，Go 写"},
		{"chinese first", "中文 Hxg 混排 AVATAR"},
		{"japanese", "カメラで「撮影」、ちょっと。"},
		{"emoji", "Go 👨‍👩‍👧‍👦 🇨🇳🇯🇵 👍🏽 1️⃣ ok"},
		{"arabic", "مرحبا بالعالم الجميل"},
		{"hebrew and latin", "Hello שלום world"},
		{"bidi", "Hello שלום! مرحبا (abc)"},
		{"devanagari", "नमस्ते दुनिया क्षत्रिय"},
		{"thai", "สวัสดีชาวโลก กำลัง"},
	} {
		t.Run(c.name, func(t *testing.T) {
			differ := differ
			switch {
			case c.name == "emoji" && runtime.GOOS == "windows":
				t.Skip("NSGo snaps the letters of a text with an emoji to half pixels (nsgo-dev/nsgo#6230)")
			case c.name == "emoji" && runtime.GOOS == "darwin":
				// Core Graphics places an emoji at quarters of a pixel.
				differ = differNearby
			}
			for _, font := range []core.Font{
				{Size: 32},
				{Size: 27, Weight: core.FontWeightBold, Italic: true},
			} {
				want := still(t, textComp(func(d *core.Drawing, _ Frame) { d.FillText(c.text, 20.3, 60, font) }), 0)
				if ink(want).Empty() {
					t.Fatal("no text drawn")
				}
				for _, by := range []TextUnit{ByCharacter, ByWord, ByLine} {
					split := SplitText(c.text, font, by)
					got := still(t, textComp(func(d *core.Drawing, _ Frame) { split.Fill(d, 20.3, 60, atRest) }), 0)
					if most, count := differ(want, got); count > 0 {
						t.Errorf("size %v split by %d into %q differs by up to %d, %d px by more than slack",
							font.Size, by, texts(split), most, count)
					}
				}
			}
		})
	}
}

func TestTextPiecesAlign(t *testing.T) {
	needRenderer(t)
	font := core.Font{Size: 22}
	const line, text = "Aligned To Wave", "Each frame of a composition is drawn from its time.\n\nAnd wrapped, To."
	for _, align := range []core.TextAlign{core.TextAlignStart, core.TextAlignCenter, core.TextAlignRight} {
		for _, baseline := range baselines {
			draw := func(fill func(d *core.Drawing)) *image.RGBA {
				return still(t, textComp(func(d *core.Drawing, _ Frame) {
					d.SetTextAlign(align).SetTextBaseline(baseline)
					// Restored state does not count.
					d.Save().SetTextAlign(core.TextAlignEnd).SetTextBaseline(core.BaselineBottom).SetAlpha(0).Restore()
					fill(d)
				}), 0)
			}
			want := draw(func(d *core.Drawing) { d.FillText(line, 200, 40, font).FillTextBox(text, 120, 70, 170, font) })
			for _, by := range []TextUnit{ByCharacter, ByWord, ByLine} {
				for _, style := range []func(TextPiece, *PieceStyle){nil, atRest} {
					got := draw(func(d *core.Drawing) {
						SplitText(line, font, by).Fill(d, 200, 40, style)
						SplitTextBox(text, 170, font, by).Fill(d, 120, 70, style)
					})
					if most, count := differ(want, got); count > 0 || style == nil && most > 1 {
						t.Errorf("align %v, baseline %v, by %d, styled %v: differs by up to %d, %d px by more than slack",
							align, baseline, by, style != nil, most, count)
					}
				}
			}
		}
	}
}

func TestSplitText(t *testing.T) {
	needRenderer(t)
	font := core.Font{Size: 20}
	for _, c := range []struct {
		text string
		by   TextUnit
		want []string
	}{
		{"Go, now", ByCharacter, []string{"G", "o", ",", "n", "o", "w"}},
		{"Go,  (now) don’t", ByWord, []string{"Go,", "(now)", "don’t"}},
		{"你好，“世界”！Go", ByCharacter, []string{"你", "好，", "“世", "界”！", "G", "o"}},
		{"你好，“世界”！Go", ByWord, []string{"你", "好，", "“世", "界”！", "Go"}},
		{"「カメラ」でちょっと", ByCharacter, []string{"「カ", "メ", "ラ」", "で", "ち", "ょ", "っ", "と"}},
		{"「カメラ」でちょっと", ByWord, []string{"「カメラ」", "で", "ちょっ", "と"}},
		{"👨‍👩‍👧‍👦🇨🇳🇯🇵👍🏽1️⃣", ByCharacter, []string{"👨‍👩‍👧‍👦", "🇨🇳", "🇯🇵", "👍🏽", "1️⃣"}},
		{"e\u0301q\u0303각", ByCharacter, []string{"e\u0301", "q\u0303", "각"}},
		{"مرحبا بالعالم", ByCharacter, []string{"مرحبا", "بالعالم"}},
		{"नमस्ते दुनिया", ByCharacter, []string{"नमस्ते", "दुनिया"}},
		{"one two", ByLine, []string{"one two"}},
		{"bad \xff\xfe", ByWord, []string{"bad", "\xff\xfe"}},
		{" \t ", ByCharacter, nil},
		{"", ByWord, nil},
	} {
		if got := texts(SplitText(c.text, font, c.by)); !slices.Equal(got, c.want) {
			t.Errorf("SplitText(%q, %d) = %q, want %q", c.text, c.by, got, c.want)
		}
	}
}

func TestTextPiecePlaces(t *testing.T) {
	needRenderer(t)
	font := core.Font{Size: 20}
	split := SplitTextBox("one two\n\nthree", 0, font, ByCharacter)
	if split.Len() != 11 || split.Lines() != 2 {
		t.Fatalf("got %d pieces on %d lines, want 11 on 2", split.Len(), split.Lines())
	}
	for i, want := range []struct{ word, line int }{0: {}, 3: {1, 0}, 6: {2, 1}, 10: {2, 1}} {
		if p := split.Piece(i); want != (struct{ word, line int }{}) && (p.Index != i || p.Word != want.word || p.Line != want.line) {
			t.Errorf("piece %d is %+v, want word %d, line %d", i, p, want.word, want.line)
		}
	}
	d := newDrawing()
	if p, x := split.Piece(3), d.MeasureText("one ", font); p.Text != "t" || abs(int(100*(p.X-x))) > 1 {
		t.Errorf("the second word is %q at %v, want at %v", p.Text, p.X, x)
	}
	if split.Piece(6).Y <= split.Piece(0).Y+20 {
		t.Errorf("the second line's baseline is at %v, the first's at %v", split.Piece(6).Y, split.Piece(0).Y)
	}
	// Fill passes the places it draws at.
	d.SetTextAlign(core.TextAlignRight)
	one := SplitText("one two", font, ByWord)
	one.Fill(d, 300, 50, func(p TextPiece, _ *PieceStyle) {
		if end := p.X + p.Width; p.Y != 50 || p.Index == 1 && (end < 299.9 || end > 300.1) {
			t.Errorf("piece %q is at (%v, %v) and ends at %v", p.Text, p.X, p.Y, end)
		}
	})
}

func TestTextPieceSpace(t *testing.T) {
	needRenderer(t)
	font := core.Font{Size: 24}
	draw := func(align core.TextAlign, by TextUnit, text string, space float32) image.Rectangle {
		return ink(still(t, textComp(func(d *core.Drawing, _ Frame) {
			d.SetTextAlign(align)
			SplitText(text, font, by).Fill(d, 200, 60, func(_ TextPiece, s *PieceStyle) { s.Space = space })
		}), 0))
	}
	// Two pixels a point: 3 gaps of 10 points, two of them around the
	// space, add 60 pixels.
	for _, c := range []struct {
		align       core.TextAlign
		by          TextUnit
		left, right int
	}{
		{core.TextAlignLeft, ByCharacter, 0, 60},
		{core.TextAlignCenter, ByCharacter, -30, 30},
		{core.TextAlignRight, ByCharacter, -60, 0},
		{core.TextAlignCenter, ByWord, -10, 10},
	} {
		a, b := draw(c.align, c.by, "HH H", 0), draw(c.align, c.by, "HH H", 10)
		if abs(b.Min.X-a.Min.X-c.left) > 1 || abs(b.Max.X-a.Max.X-c.right) > 1 {
			t.Errorf("align %v by %d: %v spaced to %v, want its ends moved by %d and %d", c.align, c.by, a, b, c.left, c.right)
		}
	}
	// Right-to-left words spread as others do.
	a, b := draw(core.TextAlignLeft, ByWord, "שלום עולם", 0), draw(core.TextAlignLeft, ByWord, "שלום עולם", 10)
	if abs(b.Min.X-a.Min.X) > 1 || abs(b.Max.X-a.Max.X-20) > 1 {
		t.Errorf("right-to-left: %v spaced to %v, want 20 px wider", a, b)
	}
}

func TestTextPieceStyle(t *testing.T) {
	needRenderer(t)
	font := core.Font{Size: 40}
	draw := func(style func(p TextPiece, s *PieceStyle)) *image.RGBA {
		return still(t, textComp(func(d *core.Drawing, _ Frame) {
			SplitText("HH", font, ByCharacter).Fill(d, 20, 100, func(p TextPiece, s *PieceStyle) {
				if p.Index == 1 {
					s.Alpha = 0 // one letter alone
					return
				}
				style(p, s)
			})
		}), 0)
	}
	rest := ink(draw(atRest))
	near := func(name string, got, want image.Rectangle) {
		t.Helper()
		if abs(got.Min.X-want.Min.X) > 2 || abs(got.Min.Y-want.Min.Y) > 2 || abs(got.Max.X-want.Max.X) > 2 || abs(got.Max.Y-want.Max.Y) > 2 {
			t.Errorf("%s spans %v, want %v", name, got, want)
		}
	}
	near("moved", ink(draw(func(_ TextPiece, s *PieceStyle) { s.X, s.Y = 30, -10 })), rest.Add(image.Pt(60, -20)))
	near("turned half round its baseline's start", ink(draw(func(p TextPiece, s *PieceStyle) {
		s.Rotate, s.OriginX, s.OriginY = 3.14159265, 0, p.Ascent/(p.Ascent+p.Descent)
	})), image.Rect(max(80-rest.Max.X, 0), 400-rest.Max.Y, 80-rest.Min.X, 400-rest.Min.Y))
	half := ink(draw(func(p TextPiece, s *PieceStyle) {
		s.Scale, s.OriginX, s.OriginY = 0.5, 0, p.Ascent/(p.Ascent+p.Descent)
	}))
	near("halved", half, image.Rect(40+(rest.Min.X-40)/2, 200-rest.Dy()/2, 40+(rest.Max.X-40)/2, 200))
	// Risen halfway behind its baseline, it shows its top half there.
	near("masked", ink(draw(func(p TextPiece, s *PieceStyle) {
		s.Mask = p.Row()
		s.Mask.Size.Height = core.Points(p.Ascent) // down to the baseline
		s.Y = float32(rest.Dy()) / 4
	})), image.Rect(rest.Min.X, rest.Min.Y+rest.Dy()/2, rest.Max.X, rest.Max.Y))
	if box := ink(draw(func(p TextPiece, s *PieceStyle) {
		s.Mask = p.Bounds()
		s.Mask.Size.Width = 0
	})); !box.Empty() {
		t.Errorf("a mask of no width shows %v", box)
	}
	if box := ink(draw(func(_ TextPiece, s *PieceStyle) { s.Scale = 0 })); !box.Empty() {
		t.Errorf("a piece of no size shows %v", box)
	}
	mid := rest.Min.Add(image.Pt(3, rest.Dy()/4))
	if c := at(draw(func(_ TextPiece, s *PieceStyle) { s.Alpha, s.Color = 0.5, core.RGB(0xff0000) }), mid.X, mid.Y); c.R != 255 || abs(int(c.G)-128) > 2 {
		t.Errorf("half red over white is %v", c)
	}
}

// Alphas multiply: the drawing's, the piece's and a transition's.
func TestTextPieceAlpha(t *testing.T) {
	needRenderer(t)
	block := func(outer float32) func(d *core.Drawing, f Frame) {
		return func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0))
			if outer != 1 {
				d.SetAlpha(outer)
			}
			SplitText("█", core.Font{Size: 100}, ByCharacter).Fill(d, 20, 120, func(_ TextPiece, s *PieceStyle) { s.Alpha = 0.5 })
		}
	}
	comp := textComp(block(0.5))
	if c := at(still(t, comp, 0), 70, 200); abs(int(c.R)-191) > 2 {
		t.Errorf("half of half black over white is %v, want 191", c)
	}
	fade := func(d *core.Drawing, _ core.Size, _ float64, leaving, _ Layer) { leaving(d, 0.5) }
	for _, outer := range []float32{1, 0.5} {
		s := Series{
			Scenes:      []Scene{{Frames: 10, Draw: block(outer)}, {Frames: 10}},
			Transitions: []Transition{{Frames: 5, Present: fade}},
		}
		comp = Composition{Width: 800, Height: 400, Scale: 2, Frames: s.Frames(), Background: core.RGB(0xffffff), Draw: s.Draw}
		want := int(255 * (1 - 0.25*outer))
		if c := at(still(t, comp, 7), 70, 200); abs(int(c.R)-want) > 2 {
			t.Errorf("at %v in a scene at half alpha: %v, want %d", outer, c, want)
		}
	}
}

// rising is a title whose letters rise in from behind their line.
func rising(text string, by TextUnit) func(d *core.Drawing, f Frame) {
	return func(d *core.Drawing, f Frame) {
		d.SetFillColor(core.RGB(0)).SetTextAlign(core.TextAlignCenter)
		SplitText(text, core.Font{Size: 30}, by).Fill(d, 200, 100, func(p TextPiece, s *PieceStyle) {
			in := float32(f.Stagger(p.Index, 1).Interpolate([]float64{0, 6}, []float64{0, 1}))
			s.Y, s.Alpha, s.Mask = 40*(1-in), in, p.Row()
		})
	}
}

func TestTextPiecesInRenders(t *testing.T) {
	needRenderer(t)
	const text = "Rising Title"
	comp := textComp(rising(text, ByCharacter))
	comp.Frames = 60
	title := still(t, comp, 59)
	if ink(title).Empty() {
		t.Fatal("no title drawn")
	}

	// A picture holds the pieces as the frame draws them.
	pictured := comp
	pictured.Draw = func(d *core.Drawing, f Frame) {
		d.DrawImage(f.Picture(400, 200, func(d *core.Drawing) { rising(text, ByCharacter)(d, f) }), 0, 0)
	}
	for _, i := range []int{8, 59} {
		if most, count := differ(still(t, comp, i), still(t, pictured, i)); count > 0 {
			t.Errorf("frame %d in a picture differs by up to %d, %d px by more than slack", i, most, count)
		}
	}

	// Motion blur averages the pieces' own times and leaves them still at
	// rest.
	blurred := comp
	blurred.MotionBlur = MotionBlur{Samples: 4}
	if most, count := differ(title, still(t, blurred, 59)); count > 0 {
		t.Errorf("at rest, motion blur differs by up to %d", most)
	}
	if most, _ := differ(still(t, comp, 8), still(t, blurred, 8)); most < slack {
		t.Errorf("rising, motion blur differs by only %d", most)
	}

	// Transitions show the pieces, on the GPU's compositor or not.
	for name, present := range map[string]Presentation{"fade": Fade(), "slide": Slide(FromRight), "zoom": Zoom()} {
		s := Series{
			Scenes:      []Scene{{Frames: 40, Draw: rising(text, ByCharacter)}, {Frames: 40, Draw: rising("Next", ByWord)}},
			Transitions: []Transition{{Frames: 10, Timing: LinearTiming(), Present: present}},
		}
		c := Composition{Width: 800, Height: 400, Scale: 2, Frames: s.Frames(), Background: core.RGB(0xffffff), Draw: s.Draw}
		if most, count := differ(title, still(t, c, 25)); count > 0 {
			t.Errorf("%s: before the transition the title differs by up to %d", name, most)
		}
		if most, _ := differ(title, still(t, c, 35)); most < slack {
			t.Errorf("%s: the transition leaves the title as it was", name)
		}
	}
}

func TestStagger(t *testing.T) {
	f := Frame{Index: 10, Exact: 10, Count: 60, FPS: 30}
	if g := f.Stagger(3, 2.5); g.Exact != 2.5 || g.Index != 2 || g.Count != 52 {
		t.Errorf("item 3 sees %+v", g)
	}
	g := f.Stagger(8, 2)
	if g.Exact != -6 || g.Spring(core.SpringConfig{}) != 0 || g.Interpolate([]float64{0, 5}, []float64{7, 9}) != 7 {
		t.Errorf("before it starts, item 8 sees %+v", g)
	}
	if f.Stagger(0, 2) != f {
		t.Error("item 0 sees another frame")
	}
}

// BenchmarkTitle compares a 40-character title drawn whole and moving by
// character, over motion blur.
func BenchmarkTitle(b *testing.B) {
	const text = "Titles that move one character at a time!"
	font := core.Font{Size: 40, Weight: core.FontWeightBold}
	whole := func(d *core.Drawing, f Frame) {
		d.SetFillColor(core.RGB(0xffffff)).SetTextAlign(core.TextAlignCenter).
			SetAlpha(float32(f.Interpolate([]float64{0, 30}, []float64{0, 1}))).
			FillText(text, 480, 270-float32(f.Exact)/2, font)
	}
	pieces := func(d *core.Drawing, f Frame) {
		d.SetFillColor(core.RGB(0xffffff)).SetTextAlign(core.TextAlignCenter)
		SplitText(text, font, ByCharacter).Fill(d, 480, 270, func(p TextPiece, s *PieceStyle) {
			in := float32(f.Stagger(p.Index, 0.5).Spring(core.SpringConfig{Damping: 14}))
			s.Y, s.Alpha = 40*(1-in), min(in, 1)
		})
	}
	masked := func(d *core.Drawing, f Frame) {
		d.SetFillColor(core.RGB(0xffffff)).SetTextAlign(core.TextAlignCenter)
		SplitText(text, font, ByCharacter).Fill(d, 480, 270, func(p TextPiece, s *PieceStyle) {
			s.Y, s.Mask = 40*float32(1-f.Stagger(p.Index, 0.5).Spring(core.SpringConfig{Damping: 14})), p.Row()
		})
	}
	grow := func(f Frame) float32 { return 0.5 + float32(f.Exact)/60 }
	wholeScaled := func(d *core.Drawing, f Frame) {
		d.SetFillColor(core.RGB(0xffffff)).SetTextAlign(core.TextAlignCenter).
			Translate(480, 270).Scale(grow(f), grow(f)).FillText(text, 0, 0, font)
	}
	scaled := func(d *core.Drawing, f Frame) {
		d.SetFillColor(core.RGB(0xffffff)).SetTextAlign(core.TextAlignCenter)
		SplitText(text, font, ByCharacter).Fill(d, 480, 270, func(p TextPiece, s *PieceStyle) {
			s.Scale = grow(f.Stagger(p.Index, 0.5))
		})
	}
	for _, samples := range []int{1, 4} {
		for _, c := range []struct {
			name string
			draw func(*core.Drawing, Frame)
		}{{"empty", func(*core.Drawing, Frame) {}}, {"whole", whole}, {"pieces", pieces}, {"masked", masked}, {"whole scaled", wholeScaled}, {"scaled", scaled}} {
			b.Run(fmt.Sprintf("%s/%dx", c.name, samples), func(b *testing.B) {
				comp := Composition{Width: 1920, Height: 1080, Scale: 2, Frames: 30, FPS: 30,
					MotionBlur: MotionBlur{Samples: samples}, Draw: c.draw}
				for b.Loop() {
					if err := Frames(context.Background(), comp, Options{Workers: 1}, func(int, *image.RGBA) error { return nil }); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(b.Elapsed().Microseconds())/1000/float64(b.N*comp.Frames), "ms/frame")
			})
		}
	}
}
