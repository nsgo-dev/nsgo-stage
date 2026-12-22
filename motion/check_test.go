package motion

import (
	"context"
	"errors"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

var (
	checkWhite = core.RGB(0xffffff)
	checkFont  = core.Font{Size: 24, Weight: core.FontWeightBold}
)

// checked checks a 3 s composition of 320 by 180 points over dark gray.
func checked(t *testing.T, opts CheckOptions, draw func(d *core.Drawing, f Frame)) []Finding {
	t.Helper()
	needRenderer(t)
	comp := Composition{Width: 640, Height: 360, Scale: 2, Frames: 90, Background: core.RGB(0x202020), Draw: draw}
	found, err := Check(context.Background(), comp, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		t.Log(f)
	}
	return found
}

func title(d *core.Drawing, text string, x, y float32) {
	d.SetFillColor(checkWhite).FillText(text, x, y, checkFont)
}

// TestCheckKeepsQuiet draws what videos normally do, none of it a finding.
func TestCheckKeepsQuiet(t *testing.T) {
	scene := func(bg core.Color, text string) Scene {
		return Scene{Frames: 50, Draw: func(d *core.Drawing, f Frame) {
			d.SetFillColor(bg).FillRect(0, 0, 320, 180)
			title(d, text, 40, 90)
		}}
	}
	joined := func(p Presentation) func(d *core.Drawing, f Frame) {
		return Series{
			Scenes:      []Scene{scene(core.RGB(0x203050), "One scene"), scene(core.RGB(0x502030), "Another")},
			Transitions: []Transition{{Frames: 10, Present: p}},
		}.Draw
	}
	cases := map[string]func(d *core.Drawing, f Frame){
		"at rest": func(d *core.Drawing, f Frame) { title(d, "Hello there", 40, 90) },
		"slides in and out": func(d *core.Drawing, f Frame) {
			x := f.Interpolate([]float64{0, 20, 70, 89}, []float64{-300, 40, 40, 400})
			title(d, "Hello there", float32(x), 90)
		},
		"waits off screen": func(d *core.Drawing, f Frame) {
			title(d, "Hello there", float32(f.Interpolate([]float64{30, 40}, []float64{-300, 40})), 90)
		},
		"springs": func(d *core.Drawing, f Frame) {
			title(d, "Hello", 40, 90+200*(1-float32(f.Spring(core.SpringConfig{Damping: 12}))))
		},
		"fades": func(d *core.Drawing, f Frame) {
			d.SetAlpha(float32(f.Interpolate([]float64{0, 30, 60, 89}, []float64{0, 1, 1, 0})))
			title(d, "Hello there", 40, 90)
		},
		"ticker": func(d *core.Drawing, f Frame) {
			title(d, "A long line of news goes by on the screen", 320-8*float32(f.Exact), 170)
		},
		"typed": func(d *core.Drawing, f Frame) {
			const line = "typed on by hand"
			title(d, line[:min(1+f.Index/3, len(line))], 40, 90)
		},
		"letters one by one": func(d *core.Drawing, f Frame) {
			x := float32(20)
			for i, r := range "all the letters fly in" {
				f.Sequence(i, 0, func(f Frame) {
					d.SetAlpha(float32(f.Interpolate([]float64{0, 8}, []float64{0, 1})))
					title(d, string(r), x, 90+30*(1-float32(f.Spring(core.SpringConfig{Damping: 14}))))
				})
				x += d.MeasureText(string(r), checkFont)
			}
		},
		"counts": func(d *core.Drawing, f Frame) {
			d.SetTextAlign(core.TextAlignRight)
			title(d, strings.Repeat("9", 1+f.Index%3)+" users", 280, 90)
		},
		"captions": func(d *core.Drawing, f Frame) {
			title(d, []string{"two words", "then three more", "and the last"}[f.Index/30], 40, 90)
		},
		"dark copy as a shadow": func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0x101010)).FillText("Hello there", 41, 92, checkFont)
			title(d, "Hello there", 40, 90)
		},
		"highlight wiped over": func(d *core.Drawing, f Frame) {
			d.SetFillColor(core.RGB(0xb0b0b0)).FillText("Sing along", 40, 90, checkFont)
			d.Save().BeginPath().Rect(40, 60, float32(f.Exact)*2, 50).Clip()
			d.SetFillColor(core.RGB(0xffd040)).FillText("Sing along", 40, 90, checkFont).Restore()
		},
		"outlined on its own color": func(d *core.Drawing, f Frame) {
			d.SetFillColor(checkWhite).FillRect(0, 0, 320, 180)
			d.SetStrokeColor(core.RGB(0)).SetLineWidth(4).SetLineJoin(core.JoinRound).StrokeText("Hello there", 40, 90, checkFont)
			title(d, "Hello there", 40, 90)
		},
		"covered": func(d *core.Drawing, f Frame) {
			title(d, "Nobody sees this", 40, 90)
			d.SetFillColor(core.RGB(0x305080)).FillRect(0, 0, 320, 180)
			title(d, "Hello", 40, 60)
		},
		"clipped away past the edge": func(d *core.Drawing, f Frame) {
			d.Save().BeginPath().Rect(40, 60, 100, 50).Clip()
			title(d, "A list that goes on past the edge of the frame", 40, 90)
			d.Restore()
		},
		"invisible": func(d *core.Drawing, f Frame) {
			d.SetAlpha(0)
			title(d, "Not here yet", -50, 90)
		},
		"marks alone": func(d *core.Drawing, f Frame) { title(d, "→ ★ …", -10, 90) },
		"fade":        joined(Fade()),
		"slide":       joined(Slide(FromRight)),
		"wipe":        joined(Wipe(FromLeft)),
		"zoom":        joined(Zoom()),
		"cube":        joined(Cube(FromRight)),
	}
	for name, draw := range cases {
		t.Run(name, func(t *testing.T) {
			if found := checked(t, CheckOptions{}, draw); len(found) > 0 {
				t.Errorf("%d findings", len(found))
			}
		})
	}
}

// only returns the one finding there must be.
func only(t *testing.T, found []Finding, p Problem, text string) Finding {
	t.Helper()
	if len(found) != 1 || found[0].Problem != p || found[0].Text != text {
		t.Fatalf("found %v, want %q %s alone", found, text, p)
	}
	return found[0]
}

func TestCheckOutside(t *testing.T) {
	long := func(d *core.Drawing, f Frame) {
		title(d, "Cut", 300, 90)
	}
	f := only(t, checked(t, CheckOptions{}, long), TextOutside, "Cut")
	// The word reaches from 300 past the frame's 320 points.
	d := newDrawing()
	if past := 300 + float64(d.MeasureText("Cut", checkFont)) - 320; math.Abs(f.Value-past) > 2 {
		t.Errorf("outside by %v, want about %v", f.Value, past)
	}
	if x := float64(f.Box.Origin.X); math.Abs(x-300) > 0.5 || f.From != 0 || f.To != 89 {
		t.Errorf("finding %+v is not where the text is", f)
	}

	// Negative edges let decoration bleed; positive ones keep a margin.
	if found := checked(t, CheckOptions{SafeArea: core.Edges{Right: -60}}, long); len(found) > 0 {
		t.Error("text within a widened area is a finding")
	}
	margin := checked(t, CheckOptions{SafeArea: core.All(20)}, func(d *core.Drawing, f Frame) { title(d, "Low", 40, 172) })
	if f := only(t, margin, TextOutside, "Low"); f.Value < 10 || f.Value > 14 {
		t.Errorf("text 12 points into the margin is %v outside", f.Value)
	}

	// A text that never comes into the frame at all.
	only(t, checked(t, CheckOptions{}, func(d *core.Drawing, f Frame) { title(d, "Lost", 40, 400) }), TextOutside, "Lost")
}

func TestCheckFaint(t *testing.T) {
	gray := func(d *core.Drawing, f Frame) {
		d.SetFillColor(core.RGB(0x808080)).FillText("Hardly there", 40, 90, checkFont)
	}
	for _, bg := range []struct {
		color core.Color
		faint bool
	}{{core.RGB(0x707070), true}, {core.RGB(0x202020), false}} {
		found := checked(t, CheckOptions{}, func(d *core.Drawing, f Frame) {
			d.SetFillColor(bg.color).FillRect(0, 0, 320, 180)
			gray(d, f)
		})
		if !bg.faint {
			if len(found) > 0 {
				t.Errorf("gray on %x is a finding", uint32(bg.color))
			}
			continue
		}
		f := only(t, found, TextFaint, "Hardly there")
		c := func(v uint8) float64 {
			return rgb{float64(v) / 255, float64(v) / 255, float64(v) / 255}.luminance()
		}
		if want := contrastOf(c(0x80), c(0x70)); math.Abs(f.Value-want) > 0.05 {
			t.Errorf("contrast %v, want %v", f.Value, want)
		}
		if f.Limit != 2 {
			t.Errorf("limit %v", f.Limit)
		}
	}

	// The same color as its background, which only the drawing tells from
	// nothing.
	only(t, checked(t, CheckOptions{}, func(d *core.Drawing, f Frame) {
		d.SetFillColor(checkWhite).FillRect(0, 0, 320, 180)
		title(d, "White on white", 40, 90)
	}), TextFaint, "White on white")

	// Letters drawn one by one are one text.
	only(t, checked(t, CheckOptions{}, func(d *core.Drawing, f Frame) {
		x := float32(20)
		for _, r := range "faint by letters" {
			d.SetFillColor(core.RGB(0x303030)).FillText(string(r), x, 90, checkFont)
			x += d.MeasureText(string(r), checkFont)
		}
	}), TextFaint, "faint by letters")

	// Words of a line are one finding, without the word that is fine.
	only(t, checked(t, CheckOptions{}, func(d *core.Drawing, f Frame) {
		x := float32(20)
		for _, w := range []struct {
			s string
			c core.Color
		}{{"all ", core.RGB(0x303030)}, {"too ", core.RGB(0x303030)}, {"faint ", core.RGB(0x303030)}, {"but", checkWhite}} {
			d.SetFillColor(w.c).FillText(w.s, x, 90, checkFont)
			x += d.MeasureText(w.s, checkFont)
		}
	}), TextFaint, "all too faint")
}

func TestCheckBrief(t *testing.T) {
	flash := func(text string, frames int) func(d *core.Drawing, f Frame) {
		return func(d *core.Drawing, f Frame) {
			f.Sequence(20, frames, func(f Frame) {
				// Drifting a little stays the same text.
				d.SetFillColor(checkWhite).FillText(text, 10+float32(f.Exact)*0.3, 90, core.Font{Size: 14})
			})
		}
	}
	const words = "seven words are more than this allows"
	f := only(t, checked(t, CheckOptions{}, flash(words, 15)), TextBrief, words)
	if math.Abs(f.Limit-7.0/5) > 1e-9 || f.Value < 0.5 || f.Value > 0.7 {
		t.Errorf("shows %v s of %v s", f.Value, f.Limit)
	}
	if found := checked(t, CheckOptions{WordsPerSecond: 20}, flash(words, 15)); len(found) > 0 {
		t.Error("a faster reader has time")
	}
	if found := checked(t, CheckOptions{}, flash(words, 60)); len(found) > 0 {
		t.Error("two seconds are enough")
	}
	// Chinese and Japanese count by character.
	f = only(t, checked(t, CheckOptions{}, flash("十二个汉字需要一整秒读完", 15)), TextBrief, "十二个汉字需要一整秒读完")
	if math.Abs(f.Limit-1) > 1e-9 {
		t.Errorf("12 characters take %v s", f.Limit)
	}

	// The lines of a paragraph are read one after another.
	only(t, checked(t, CheckOptions{}, func(d *core.Drawing, f Frame) {
		if f.Index < 45 {
			d.SetFillColor(checkWhite).FillTextBox("a paragraph has many words so it takes a while to read", 20, 40, 260, checkFont)
		}
	}), TextBrief, "a paragraph has many words so it takes a while to read")
}

func TestReadingTime(t *testing.T) {
	c := checker{opts: CheckOptions{WordsPerSecond: 1, CharactersPerSecond: 1}}
	for text, want := range map[string]float64{
		"Hello, world": 2, "你好，世界": 4, "NSGo 舞台": 3, "カメラで撮る": 6, "안녕 세계": 2, "— … !": 0, "it's 3.5x": 2,
	} {
		if got := c.reading(text); got != want {
			t.Errorf("%q takes %v, want %v", text, got, want)
		}
	}
}

// TestCheckFindsText checks where text is found inside pictures, transforms,
// 3D and transitions, against the pixels the frame draws it in.
func TestCheckFindsText(t *testing.T) {
	needRenderer(t)
	word := func(d *core.Drawing, x, y float32) { title(d, "Hum", x, y) }
	spin := core.Transform{Perspective: 500, RotateY: 40, RotateX: -20}
	cases := map[string]func(d *core.Drawing, f Frame){
		"picture": func(d *core.Drawing, f Frame) {
			d.DrawImageIn(f.Picture(100, 50, func(d *core.Drawing) { word(d, 10, 30) }), 60, 40, 200, 100)
		},
		"part of a picture": func(d *core.Drawing, f Frame) {
			d.DrawImageFrom(f.Picture(200, 100, func(d *core.Drawing) { word(d, 110, 70) }), 100, 40, 80, 40, 60, 40, 160, 80)
		},
		"picture in a picture": func(d *core.Drawing, f Frame) {
			d.DrawImage(f.Picture(200, 100, func(d *core.Drawing) {
				d.Scale(1.5, 1.5).DrawImage(f.Picture(100, 50, func(d *core.Drawing) { word(d, 10, 30) }), 5, 5)
			}), 70, 40)
		},
		"transform": func(d *core.Drawing, f Frame) {
			d.Translate(100, 60).Rotate(0.4).Scale(1.4, 1.4)
			word(d, 10, 10)
		},
		"3D": func(d *core.Drawing, f Frame) {
			f.Draw3D(d, f.Picture(160, 80, func(d *core.Drawing) { word(d, 40, 50) }), 80, 50, 160, 80, Draw3DOptions{Transform: spin})
		},
		"fade": Series{
			Scenes: []Scene{{Frames: 2, Draw: func(d *core.Drawing, f Frame) { word(d, 100, 90) }}, {Frames: 2}}, Transitions: []Transition{{Frames: 2, Timing: func(Frame) float64 { return 0.1 }}},
		}.Draw,
		"slide": Series{
			Scenes:      []Scene{{Frames: 2, Draw: func(d *core.Drawing, f Frame) { word(d, 100, 90) }}, {Frames: 2}},
			Transitions: []Transition{{Frames: 2, Timing: func(Frame) float64 { return 0.2 }, Present: Slide(FromLeft)}},
		}.Draw,
	}
	for name, draw := range cases {
		t.Run(name, func(t *testing.T) {
			comp := Composition{Width: 640, Height: 360, Scale: 2, Frames: 2, Draw: draw}
			c := &checker{comp: comp, opts: CheckOptions{Every: 1}, frames: []int{0}, shapes: map[glyphsKey]*glyphs{}}
			if err := c.follow(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(c.tracks) != 1 {
				t.Fatalf("%d texts", len(c.tracks))
			}
			r := c.tracks[0].seen[0].run
			g, err := c.glyphs(r)
			if err != nil {
				t.Fatal(err)
			}
			got := g.bounds(r)
			img, err := Still(comp, 0, Options{})
			if err != nil {
				t.Fatal(err)
			}
			want := nothing
			for y := range comp.Height {
				for x := range comp.Width {
					if c := img.RGBAAt(x, y); c != (color.RGBA{A: 255}) && c.R >= 64 {
						want = want.add(float64(x), float64(y)).add(float64(x+1), float64(y+1))
					}
				}
			}
			if off := max(math.Abs(got.x0-want.x0), math.Abs(got.y0-want.y0), math.Abs(got.x1-want.x1), math.Abs(got.y1-want.y1)); off > 2 {
				t.Errorf("glyphs at %v, drawn at %v", got, want)
			}
			if joins := name == "fade" || name == "slide"; r.joining != joins {
				t.Errorf("joining = %v", r.joining)
			}
		})
	}
}

func TestCheckStill(t *testing.T) {
	needRenderer(t)
	// A poster rests, and nobody hurries its reader.
	comp := Composition{Width: 320, Height: 180, Background: core.RGB(0x202020), Draw: func(d *core.Drawing, f Frame) {
		title(d, "A poster with a good many words on it", -20, 90)
	}}
	found, err := Check(context.Background(), comp, CheckOptions{})
	if err != nil {
		t.Fatal(err)
	}
	only(t, found, TextOutside, "A poster with a good many words on it")
}

// TestCheckUnseen checks that following text draws unseen frames, and that
// the frames measured are seen.
func TestCheckUnseen(t *testing.T) {
	needRenderer(t)
	var unseen, seen int
	checked(t, CheckOptions{}, func(d *core.Drawing, f Frame) {
		if f.Unseen() {
			unseen++
		} else {
			seen++
		}
		title(d, "Hello there", 40, 90)
	})
	if unseen != 31 || seen == 0 || seen > 3 {
		t.Errorf("%d frames unseen and %d seen, want 31 and a few", unseen, seen)
	}
}

func TestCheckErrors(t *testing.T) {
	needRenderer(t)
	draw := func(d *core.Drawing, f Frame) { title(d, "Hello", 40, 90) }
	comp := Composition{Width: 64, Height: 64, Frames: 10, Draw: draw}
	if _, err := Check(context.Background(), comp, CheckOptions{From: 5, To: 11}); err == nil {
		t.Error("frames past the end check")
	}
	if _, err := Check(context.Background(), Composition{}, CheckOptions{}); !errors.Is(err, ErrInvalidComposition) {
		t.Errorf("error %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Check(ctx, comp, CheckOptions{}); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want canceled", err)
	}
	broken := errors.New("broken")
	comp.Draw = func(d *core.Drawing, f Frame) { f.Fail(broken) }
	if _, err := Check(context.Background(), comp, CheckOptions{}); !errors.Is(err, broken) {
		t.Errorf("error %v, want what Draw failed with", err)
	}
}
