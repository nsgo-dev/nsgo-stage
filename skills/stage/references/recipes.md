# Recipes & Pitfalls

Battle-tested patterns from `examples/launch`, `examples/rain`, `examples/lanterns`, `examples/kites`, `examples/neon`, and `examples/hello`.

## 1. Render static screens and inspect key frames with `motion.Image`

For standalone static screens (posters, covers, banners, OG cards, slides), omit `FPS` and `Duration` and call `motion.Image` directly. For videos, full rendering takes much longer than checking single frames — add a `-stills` flag (or helper test) that renders 4–8 representative frames to PNG and inspect them visually before running `motion.Video`:

```go
func saveStill(ctx context.Context, film motion.Timeline, frame int, path string) error {
	return motion.Image(ctx, film, path, motion.Options{From: frame})
}
```

Check:
- Frame `0`: does the opening cover look complete as a thumbnail/poster?
- Mid-scene frames: are titles, cards, code blocks, and captions well-margined with no overflow or clipping?
- Mid-transition frames: do leaving and entering text blocks avoid colliding?
- Final frame: does the CTA / URL / QR code read cleanly?

For a video, look at all of it at once and let `motion.Check` measure the text you cannot watch play:

```go
err := motion.ContactSheet(ctx, film, "dist/sheet.png", motion.SheetOptions{Frames: []int{0, 60, 185, 310, 425}})

found, err := motion.Check(ctx, film, motion.CheckOptions{SafeArea: core.All(24), MinContrast: 3})
for _, f := range found {
	fmt.Println(f) // frame 681: "AND MORE" at (234, 78) 71×18 has contrast 1.92, under 3.00
}
```

A finding is a measurement, not a verdict: open its frame before changing anything, and leave decoration that is meant to bleed or fade.

## 2. Cut on musical bar lines

Write times in bars and give every clip whole ones. A transition is centered on its cut and takes no time from the film, so cuts stay on the bar lines whatever joins them:

```go
const (
	tempo     = 120
	barLength = 4 * time.Minute / tempo // 4/4
	lead      = 300 * time.Millisecond  // half of a transition
)

scene := func(draw motion.Draw, bars time.Duration) motion.Clip {
	return motion.Clip{
		Source: draw, Duration: bars * barLength,
		// It moves from its first frame as it comes in, lead before the cut.
		In: lead, Enter: motion.Transition{Duration: 2 * lead, Present: motion.BlurFade(18)},
	}
}
```

Pass the sum of the bars to `audio.Composition{Duration: ...}`. What follows the music in a scene counts from `f.Time() - lead`, which is 0 on the cut; what runs under all scenes, as a backdrop, is a clip on a track of its own and reads the film's time.

Cut with the tools of the timeline rather than inside a drawing: a logo or captions over several scenes are tracks above them, and a speed change, freeze or rewind is a clip's `Speed` or `Freeze`, so that the sound follows.

## 3. Clean transitions without colliding text

`motion.Fade()` fades both scenes simultaneously all the way through, so words from the leaving and entering clips overlap at 50% opacity. Prefer a staggered custom `Presentation`:

```go
func drift() motion.Presentation {
	return func(d *core.Drawing, size core.Size, p float64, leaving, entering motion.Layer) {
		out := motion.Interpolate(p, []float64{0, 0.45}, []float64{1, 0})
		in := motion.Interpolate(p, []float64{0.3, 0.6}, []float64{0, 1})
		d.Save().Translate(0, -36*float32(p))
		leaving(d, out)
		d.Restore()
		d.Save().Translate(0, 36*float32(1-p))
		entering(d, in)
		d.Restore()
	}
}
```

And stagger each scene's inner elements starting near its `In`, so they enter right as the bar line hits.

## 4. Use `Frame.Picture` for cards, shadows, and crisp text

- **Shadows on fading cards:** Drawing a shadowed rounded rect directly with `d.SetAlpha(a)` lets the shadow bleed through the translucent card fill. Draw the card + shadow into `f.Picture` with generous padding (`m = 48` points for blur 32) and draw the picture at `d.SetAlpha(a)`:
  ```go
  const m = 48
  d.Save().SetAlpha(a)
  d.DrawImage(f.Picture(w+2*m, h+2*m+12, func(d *core.Drawing) {
      d.SetShadow(core.RGBA(0x2a2350, 0.09), 0, 12, 32).
          SetFillColor(core.RGB(0xffffff)).
          BeginPath().RoundRect(m, m, w, h, r).Fill()
  }), x-m, y-m+14*(1-a))
  d.Restore()
  ```
- **Groups that change while they fade:** draw them in `f.Layer`, which fades overlapping shapes and their shadow as one like a picture, without padding and without a new cache entry per frame.
- **Static text blocks:** Draw unchanging text into its own `f.Picture` (without background) snapped to whole pixels (`math.Floor(v*scale)/scale`), so glyphs rasterize once and composite fast during fades and slides.
- **Keep `f.Picture` pure:** Never vary what is drawn inside `f.Picture` on every frame (e.g., animated progress bars or waveforms), or every frame creates a new cache entry. Cache the static container and draw the moving part directly on top.

## 5. Typography, CJK text, and centered pills

- System fonts work out of the box, including CJK on macOS/Windows/Linux desktop installations. For brand fonts or portable builds, embed `.ttf`/`.otf` with `//go:embed` and call `motion.RegisterFont(data)` once in `main()` before rendering.
- Center a pill vertically using `d.TextMetrics(s, ft)`:
  ```go
  m := d.TextMetrics(s, ft)
  w := m.Width + 2*float32(ft.Size)
  h := 2.2 * float32(ft.Size)
  // Fill RoundRect(cx-w/2, cy-h/2, w, h, h/2), then draw text baseline at:
  baselineY := cy + (m.Ascent-m.Descent)/2
  ```
- Measure multi-weight inline lines by summing `d.MeasureText(part, font)` for each segment so mixed bold/regular taglines stay centered in any language.

## 6. Musical arrangement tips that sound natural

- **Always voice-lead chord progressions** with `theory.VoiceLeadProgression(chords, theory.Note("D3"), theory.Note("A4"))` before `Render`; unvoiced root-position triads sound blocky.
- **Keep `Humanize` subtle:** `Timing: 0.006–0.02`, `Velocity: 0.04–0.06`, `Roll: 0.02–0.03` on piano chords, `Accent: 0.05–0.08` on rhythm tracks, `Lead: 0.015–0.03` on a melody.
- **Phrase music by default:** `Phrasing{Rubato: 0.03–0.05, Swell: 0.08–0.12}` with `Bars` matching the melody's phrases; phrases keep their timing, but leave `Rubato` at 0 when video cuts land on beats inside a phrase, and for a groove, which keeps its tempo (see `examples/kites/main.go`).
- **Balance tracks with `Volume`, not the whole piece:** the master brings every piece to `Loudness`, so lower that instead, such as to `-20` under a voice-over.
- **Give each track its own pan and reverb:** keep bass and kick centered with low reverb (`0.1–0.16`), spread accompaniment slightly left/right (`Pan: -0.2` to `+0.25`), and give melody/bells more reverb (`0.35–0.5`).
- **Mark scene changes aurally:** trigger a subtle `audio.BellTree` or high `audio.Glockenspiel` note on the bar line where a new scene enters.
- **Split left and right hands on piano** into two tracks (slightly panned left/right, different volumes and `Humanize`) for a richer solo piano sound (see `examples/rain/main.go`); add harp, cello and a strings pad section by section for an ensemble that grows (see `examples/lanterns/main.go`).
- **Build electronic sounds from `audio/synth` parts** rather than General MIDI synth presets: detuned `Osc` saws through a `LowPass` an envelope sweeps make supersaws, plucks and basses; strike pads on every beat with a slow attack to pump like a sidechained mix; leave `Humanize` and `Rubato` off; and hold the build back so the drop lands (see `examples/neon`).
- **Use `s.Pedal` with a small gap** (`b.Beats - 0.08`) before chord changes so harmonies do not blur together.

## 7. Multi-language videos

Render the soundtrack once, then loop over languages (using NSGo's `locales` catalogs or a struct of localized strings) and render one MP4 per language:
- Check text widths in every language (especially English vs. Chinese/Japanese/German) with `motion.Still` so headlines and pills never clip.
- Keep `sound` shared across all language renders; `audio.Render` only needs to run once.

## 8. Common mistakes to avoid

- Overlapping clips on one track -> `motion.ErrInvalidTimeline`; what plays at the same time goes on another track.
- Leaving `In` at 0 on a drawing that enters by a transition -> it holds its first frame until the cut.
- Playing one `*motion.Footage` in two clips at once, or long stretches backward -> it seeks for every picture; open the file once more for the second clip.
- Reading `time.Now()` or global `rand` inside `Draw` or `Compose` -> causes flicker across motion-blur samples and non-deterministic output.
- Calling `motion.RegisterFont` inside `Draw` -> fails with `motion.ErrRendering`.
- Drawing in pixel coordinates when `Scale: 2` -> everything appears twice as large and clipped off the bottom-right. Always use `f.Size.Width` and `f.Size.Height`.
- Forgetting `os.MkdirAll(filepath.Dir(outPath), 0o755)` before `motion.Video` or `audio.Audio`.
- Setting `Duration` on a looping audio composition (`Loop: true`) -> `Loop` ignores `Duration` and renders exactly `Bars`.
- Putting large `MotionBlur.Samples` (e.g., 16) everywhere -> `Samples: 2` or `4` is usually smooth and much faster.
