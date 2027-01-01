# Video Reference (`motion`)

Import `"github.com/nsgo-dev/nsgo-stage/motion"` and `"github.com/nsgo-dev/nsgo/core"`.

## Cut a timeline

A `motion.Timeline` holds the video's format and its tracks. Tracks play at once, each drawn over the one before it, and each holds clips that play one at a time:

```go
footage, err := motion.OpenFootage("footage.mp4") // Before rendering
defer footage.Close()

film := motion.Timeline{
	Width:      1920,
	Height:     1080,
	FPS:        30, // 0 defaults to 30; 23.976, 29.97, 59.94 map to NTSC rates
	Scale:      2,  // Pixels per point (0 => 1); sources draw in 960x540 points
	Background: core.RGB(0x101418),
	MotionBlur: motion.MotionBlur{Samples: 2, Shutter: 180},
	Tracks: []motion.Track{
		{Clips: motion.InOrder(
			motion.Clip{Source: motion.Draw(drawCover), Duration: 4 * time.Second},
			motion.Clip{
				Source: footage, In: 10 * time.Second, Duration: 6 * time.Second, Speed: 1.5,
				Fit:   motion.FitCover,
				Enter: motion.Transition{Duration: 600 * time.Millisecond, Present: motion.Fade()},
			},
			motion.Clip{Source: motion.Draw(drawEnding), Duration: 3 * time.Second},
		)},
		{Clips: []motion.Clip{{Source: motion.Draw(drawLogo), At: 4 * time.Second, Duration: 6 * time.Second}}},
		{Volume: 0.6, Clips: []motion.Clip{{Source: motion.Sound(music), Duration: 13 * time.Second}}},
	},
}
```

| Source | Plays |
| --- | --- |
| `motion.Draw(func(d *core.Drawing, f motion.Frame) {...})` | Frames drawn in Go, text, graphics, effects, and 3D included |
| `motion.OpenFootage(path)` | A video file's pictures and its sound |
| `motion.Photo(img)` | A `core.ImageSource` |
| `motion.Sound(snd)` | An `*audio.Sound`: music, a voice, or an effect |
| Another `motion.Timeline` | Everything on it, as one clip |

| Clip field | Purpose |
| --- | --- |
| `At`, `Duration` | Where the clip is on the timeline and how long it plays. A zero `Duration` plays the source to its end, or a source without one to the timeline's |
| `In` | Where in the source it starts |
| `Speed`, `Loop`, `Freeze` | Faster or slower, or backward when negative; round again from `In`; or one held picture. Sound changes pitch with `Speed` |
| `KeepPitch` | Keeps the sound's own pitch at any `Speed`, for a voice; best from about 0.5 to 2, and on speech rather than drums |
| `Fit` | `FitContain`, `FitCover`, or `FitStretch` for footage, photos, and timelines |
| `Volume`, `Mute` | The clip's sound; tracks have them too |
| `Enter`, `Exit` | Transitions, which fade the sound as well |
| `Style` | How the clip is drawn |

- Times are `time.Duration`, and pictures cut on the nearest frame, so a new `FPS` needs no new cut.
- `motion.InOrder` places clips end to end, a clip's own `At` being a gap before it. Clips on one track cannot overlap: use another track.
- The video ends with its last clip, or at `Timeline.Duration`. `film.Frames()` and `film.FrameAt(t)` give its length and a time in frames.
- `film.Sound()` mixes all clips and holds the peaks under -1 dBTP. Lower the music's `Volume` under speech.
- `film.Validate()` returns `motion.ErrInvalidTimeline`, naming the track and clip that cannot play.

## Style clips and tracks

`Style` moves, fades, blends, grades, or masks a whole clip or track on each frame. It starts at rest; set only what changes:

```go
motion.Track{
	Clips: []motion.Clip{{Source: footage, At: 4 * time.Second, Duration: 5 * time.Second, Mute: true}},
	Style: func(f motion.Frame, s *motion.Style) {
		s.Scale, s.OriginX, s.OriginY = 0.3, 0.95, 0.05 // A picture in the corner
		s.Layer.Grade = motion.Grade{Contrast: 0.1}
	},
}
```

- `X`, `Y`, `Scale`, `Rotate`, `OriginX`, `OriginY`, and `Alpha` place it. `Composite` blends it with the tracks under it, and `Layer` takes the same options as `f.Layer`.
- A clip's `Style` counts frames from the clip's start, a track's from the timeline's.

## Frame and Time Helpers

`Frame` holds `Index int`, `Exact float64` (fractional frame during motion blur), `Count int`, `FPS float64`, `Size core.Size`.

- `f.Seconds() float64`, `f.Time() time.Duration`, `f.Progress() float64` (`0` to `1` across `Count`).
- `f.Interpolate(in, out []float64, opts ...motion.Interpolation) float64`: piecewise mapping using `f.Exact`.
  - `motion.Interpolation{Easing: core.Easing{Kind: core.EasingCubic, Mode: core.EaseModeOut}, Left: motion.Clamp, Right: motion.Clamp}`.
  - `Extrapolate` values: `motion.Clamp` (default), `motion.Extend`, `motion.Identity`.
  - Package-level `motion.Interpolate(x, in, out, opts...)` maps any `x`.
- `f.InterpolateColor(in []float64, out []core.Color, opts ...motion.Interpolation) core.Color` (and `motion.InterpolateColor`).
- `f.Spring(c core.SpringConfig) float64` (and `motion.Spring(t, c)`): physics spring from `0` toward `1` starting at frame `0` of `f`.
- `f.Sequence(from, count int, draw func(motion.Frame))`: runs `draw` only while `f` is inside `[from, from+count)` (`count == 0` runs to the end), passing a shifted `Frame` whose `Index` starts at `0`.
- `f.Shift(from, count int) (motion.Frame, bool)`: same shift without a callback.
- `f.Stagger(i int, gap float64) motion.Frame`: the frame item `i` sees when each item starts `gap` frames after the one before; use it for text pieces, cards and shapes alike.
- `f.Loop(n int) motion.Frame`: wraps `f` into a repeating cycle of `n` frames.
- `f.Rand(seed uint64) *rand.Rand`: deterministic PRNG per frame/seed.
- `motion.Random(seed uint64) float64` and `motion.NewNoise(seed uint64)` (`At2`, `At3`, `At4` returning `[-1, 1]`): deterministic simplex noise for organic motion.

## Join clips with transitions

`Enter` joins a clip to the one before it. The transition is centered on the cut, so the cut and the video's length stay as they are, and cuts on bar lines stay there:

```go
fade := motion.Transition{Duration: 600 * time.Millisecond, Timing: motion.SpringTiming(core.SpringConfig{Damping: 14}), Present: motion.Slide(motion.FromRight)}

motion.InOrder(
	motion.Clip{Source: motion.Draw(drawCover), Duration: 4 * time.Second},
	motion.Clip{Source: motion.Draw(drawFeatures), Duration: 4 * time.Second, In: fade.Duration / 2, Enter: fade},
)
```

- Each clip plays on past the cut for half the transition. A clip whose `In` leaves it nothing before the cut holds its first picture, so give a clip of `motion.Draw` an `In` of half the transition when it should move from the first frame. Its frame `0` is then where it comes in.
- Where no clip touches it, `Enter` brings a clip in from nothing and `Exit` takes it out the same way, backward. On a clip of sound they fade it in and out.

Built-in presentations:
- **Basic & color:** `motion.Fade()` (offscreen cross-fade of whole clips), `motion.DipTo(color)`
- **Wipes & geometry:** `motion.Slide(edge)`, `motion.Wipe(edge)`, `motion.SoftWipe(edge, feather)`, `motion.Iris(feather)`, `motion.Blinds(edge, count)`, `motion.Zoom()`, `motion.ClockWipe()` (`motion.FromLeft`, `motion.FromRight`, `motion.FromTop`, `motion.FromBottom`)
- **Motion & blur:** `motion.BlurFade(radius)`, `motion.WhipPan(edge)`, `motion.ZoomBlur()`
- **3D:** `motion.Flip(edge)`, `motion.Cube(edge)`, `motion.Doorway()`
- **Stylized:** `motion.Dissolve(scale)`, `motion.Ripple()`, `motion.Swirl()`, `motion.Glitch()`, `motion.Pixelate(maxBlock)`
- **Custom WGSL shader:** `motion.ShaderTransition(body, params...)` defining `fn transition(uv: vec2<f32>, p: f32) -> vec4<f32>` with `sampleFrom(uv)`, `sampleTo(uv)`, `u.size`, `u.params0`, `u.params1`
- **Custom 2D:** `motion.Presentation` (`func(d *core.Drawing, size core.Size, p float64, leaving, entering motion.Layer)`)
- A `Transition` without a `Duration` hard-cuts.

## Shapes and Path Morphing

All return `*core.Path` ready for `d.FillPath` / `d.StrokePath` (and NSGo path trimming/measurement):
- `motion.RectPath(x, y, w, h, corner float32)`
- `motion.CirclePath(cx, cy, r float32)`
- `motion.EllipsePath(cx, cy, rx, ry float32)`
- `motion.PolygonPath(cx, cy float32, sides int, radius, corner float32)`
- `motion.StarPath(cx, cy float32, points int, outer, inner, corner float32)`
- `motion.TrianglePath(cx, cy, side float32, dir motion.Direction, corner float32)` (`PointUp`, `PointRight`, `PointDown`, `PointLeft`)
- `motion.PiePath(cx, cy, radius, from, to, corner float32)`
- `motion.InterpolatePath(t float64, from, to *core.Path) *core.Path`: morph between any two paths.

## Caching and GPU Compositing (`Frame.Picture`)

```go
img := f.Picture(w, h, func(d *core.Drawing) {
    // Draw in [0, w] × [0, h] points; must depend only on what this closure draws.
})
d.DrawImage(img, x, y)
```

- Pictures are keyed by the recorded drawing ops, rasterized once, and composited on the GPU when placed with transform, alpha, and tint alone.
- A picture fades as one layer (alpha multiplies its pixels), preventing a translucent card from revealing its own drop shadow.
- Leave margin around shadowed shapes inside the `w × h` picture box so shadows are not clipped.
- A picture drawn inside a clip or outer shadow falls back to CPU rasterization with its surroundings.

## Backdrop Blur, Liquid Glass, and 3D Transforms

Composited on the GPU in draw order (falling back to `gpu.SoftwareRenderer` without a hardware GPU or memory on it); all follow `d`'s current transform, alpha, transitions and `MotionBlur`:

```go
// Frosted backdrop blur (Gaussian sigma in points, rounded corners, optional color filters & tint)
f.BackdropBlur(d, x, y, w, h, motion.BackdropBlur{
    Radius:       16,
    CornerRadius: 20,
    Tint:         core.RGBA(0xffffff, 0.18),
    Filters:      []core.Filter{core.Saturate(1.6)},
})

// Liquid Glass (matching NSGo's macOS NSGlassEffectView material)
f.Glass(d, x, y, w, h, motion.Glass{
    Effect:       core.GlassRegular, // or core.GlassClear
    Dark:         true,
    CornerRadius: 24,
    Tint:         core.RGBA(0xffffff, 0.08),
})

// 3D perspective transform of a Frame.Picture or any core.ImageSource
card := f.Picture(320, 200, func(d *core.Drawing) { ... })
f.Draw3D(d, card, x, y, 320, 200, motion.Draw3DOptions{
    Transform: core.Transform{
        Perspective: 800,
        RotateX:     12,
        RotateY:     -24,
    },
    BackfaceHidden: true,
})
```

## Layers (`Frame.Layer`)

Treat a group of drawings as one picture that may change every frame. `d`'s transform, alpha, clip, shadow and composite operator apply to it as a whole:

```go
d.Save().SetAlpha(a).SetShadow(core.RGBA(0x000000, 0.5), 0, 12, 32) // one shadow, fading with the group
f.Layer(d, motion.LayerOptions{
    Blur:    24 * (1 - in),                      // Gaussian sigma in points
    Filters: []core.Filter{core.Saturate(1.3)},  // color filters
    Grade:   motion.Grade{Contrast: 0.1},        // color grading, below
    Glow:    motion.Glow{Radius: 14, Strength: 0.8, Threshold: 0, Color: core.RGB(0x4d7dff)}, // zero Color: its own colors
    Mask:    func(d *core.Drawing) { ... },      // shows only where this draws
    MaskBy:  motion.MaskAlpha,                   // or motion.MaskLuminance: white shows, black hides
}, func(d *core.Drawing) { ... })
d.Restore()
```

- Options apply in the order above; for another order, nest layers.
- Blend a layer with what is behind by `d.SetComposite(core.CompositeScreen)` (or `Multiply`, `Overlay`, ...) before `f.Layer`; set inside, a blend mode mixes only with the layer's own drawing.
- Both functions draw in the surrounding points from a fresh state (set fill, font and alignment again) and may draw anywhere; blur, glow and shadow are never cut off.
- Use `f.Picture` for what never changes and `f.Layer` for what does. A layer may draw pictures, clips, glass and layers; a picture cannot hold a layer.
- Cost follows the pixels covered, hardly the radius. Without a hardware GPU, avoid full-frame blurs.

### Color grading (`Grade`)

Set `s.Layer.Grade` in the `Style` of a clip or a track, or of a clip whose source is the whole film, so that footage, 3D renders and drawings hold together under one grade. Inside a drawing, use a layer:

```go
lut, err := motion.ParseCube(cubeBytes) // before rendering; 1D or 3D, for sRGB in and out, not log

look := motion.Grade{ // applied in this order, all resting at 0
    Exposure: 0.2, Temperature: 18, Tint: 0,             // stops; mireds, + warm; thousandths of Duv, + magenta
    Lift: [3]float32{0, 0, 0.03}, Gamma: [3]float32{}, Gain: [3]float32{0.04, 0, -0.04}, // R, G, B of shadows, midtones, highlights
    Contrast: 0.1, Saturation: 0.1,                      // 0.1 is 1.1 times; -1 is flat, gray
    LUT: lut, LUTStrength: 0.8,                          // strength 0 is none
    Vignette: motion.Vignette{Strength: 0.4, Start: 0.3}, // share of light the corners lose
    Grain: motion.Grain{Strength: 0.02, Size: 1},        // deviation on middle gray, points
}
f.Layer(d, motion.LayerOptions{Grade: look}, func(d *core.Drawing) {
    d.SetFillColor(bg).FillRect(0, 0, w, h) // Timeline.Background is behind the tracks and is not graded
    film.Draw(d, f)
})
```

- A gamma or gain of 1.2 from another tool is `0.2` here. Start small: 0.1 to 0.3 stops, 10 to 25 mireds, 0.02 to 0.05 of lift or gain, 0.01 to 0.03 of grain.
- Animate the numbers, or blend looks with `motion.InterpolateGrade(t, day, night)`, LUTs included.
- Grade the film once, on the outside. Draw captions and logos that must keep their exact colors after that layer.
- Grain is the same in every render of a frame and is not blurred by `MotionBlur`. It needs bits: raise `opts.Quality` or `opts.Bitrate`.
- Without a hardware GPU a full-frame grade can take seconds a frame.

## Camera and Depth (`Frame.Space`)

Place layers in depth and move a camera through them for parallax, push-ins and focus pulls:

```go
cam := f.Camera()             // depth 0 looks exactly as f.Layer draws it
cam.Position.Z -= 90 * in     // push in; X right, Y down, Z toward the viewer, in points
cam.Position.X += 12 * in     // slide; change Target.X to pan, Roll to roll, FOV (vertical degrees) to zoom
cam.Aperture = 14             // lens diameter in points; 0 keeps everything sharp
cam.Focus = cam.Depth(motion.Point3{Z: -300}) // sharp depth; 0 is the target's

rest := f.Camera()
at := func(z float32) motion.Place { // looks as drawn from the camera at rest, at any depth
    k := rest.Depth(motion.Point3{Z: z}) / rest.Depth(motion.Point3{})
    return motion.Place{X: w / 2 * (1 - k), Y: h / 2 * (1 - k), Z: z, Scale: k}
}
f.Space(d, cam, func(d *core.Drawing, s *motion.Space) {
    s.Layer(d, at(-1500), motion.LayerOptions{}, func(d *core.Drawing) { ... }) // draw past the frame's edges: the camera moves
    s.Layer(d, motion.Place{X: 320, Y: 180, Z: -300, RotateY: 20}, motion.LayerOptions{}, func(d *core.Drawing) {
        d.FillRect(-100, -60, 200, 120) // around 0, 0, which it turns about
    })
})
```

- There are no named moves: animate the camera's numbers with `f.Interpolate`, springs or `motion.NewNoise`. Keep them restrained: 10 to 25% of the distance at rest (1.37 times the frame's height) over a scene, eased in and out. Keep `Position` off the layers.
- For an even focus pull, interpolate `1 / Focus` rather than `Focus`.
- Layers are drawn from far to near by the depth of their `X, Y, Z`, in the order placed when equal. Layers that cut through each other are not parted: split them.
- A tilted layer has one blur, by the depth of its place, and softens when very close. Split a long floor into strips to blur it by distance.
- For small text in a slow move, set a shadow on an `f.Layer` around the text, not on the text: text with a shadow, gradient or font features moves less evenly.
- Only `s.Layer` may draw in a space, or the frame fails. `LayerOptions`, and alpha, clip, shadow and blend modes set on the space's `d`, apply to each layer; blend modes mix with the space's layers only, so draw the background in the space or put none on it.
- Grade the whole view by drawing the space in an `f.Layer`.
- `motion.Check` judges texts where the camera shows them. Without a hardware GPU, each large layer out of focus takes seconds a frame.

## Canvas Shaders

NSGo's canvas shaders draw procedural fills (backgrounds, noise, light) inside a frame. Compile once, outside `Draw`:

```go
prog := core.MustCompileShader(`package main

var Time float

func Fragment(dst vec4, pos vec2) vec4 {
	v := 0.5 + 0.5*sin(pos.x/20+Time)
	return vec4(v, v, 1, 1) // premultiplied
}
`) // Kage (Go syntax); or core.CompileWGSL with fn shade(uv: vec2f) -> vec4f

// Inside Draw:
d.DrawShader(prog.Paint(core.Uniforms{"Time": f.Seconds()}), x, y, w, h)
```

- Pass time through uniforms from `Frame`: a WGSL program's `nsh.time` and `nsh.progress` read `0` in a render.
- The rectangle follows `d`'s transform, clip and alpha, but rasterizes natively instead of on the GPU compositor, so large shaded areas render slower.
- Inside `Frame.Picture`, a shader is cached by its source, uniforms and images: put shaders with steady uniforms there, and those that change every frame directly in `Draw`.
- For effects between clips, use `motion.ShaderTransition` instead.

## Text and Fonts

- Frames use NSGo's `PlatformTextEngine` with geometric glyph precision (no pixel snapping jitter during motion).
- Measure text inside `Draw` with `d.MeasureText(s, font)` and `d.TextMetrics(s, font)` (`Width`, `Ascent`, `Descent`).
- Load custom TTF/OTF fonts **before** rendering with `motion.RegisterFont(fontBytes)`. Calling it during a render returns `motion.ErrRendering`.

### Animated text

Animate titles by character, word or line instead of moving them as one block:

```go
title := motion.SplitText("Made in Go", font, motion.ByCharacter)

// Inside Draw:
d.SetTextAlign(core.TextAlignCenter).SetFillColor(core.RGB(0xffffff))
title.Fill(d, x, y, func(p motion.TextPiece, s *motion.PieceStyle) {
    in := float32(f.Stagger(p.Index, 1.5).Spring(core.SpringConfig{Damping: 14}))
    s.Y = 60 * (1 - in) // rises from below...
    s.Mask = p.Row()    // ...from behind its own line
})
```

- `motion.SplitText(text, font, by)` is one line placed as `FillText`; `motion.SplitTextBox(text, width, font, by)` is wrapped and placed as `FillTextBox`. `by` is `motion.ByCharacter`, `motion.ByWord` or `motion.ByLine`. Split after `RegisterFont`, before rendering or inside `Draw` (results are cached).
- The style function gets `p` (`Text`, `Index`, `Word`, `Line`, `X`, `Y`, `Width`, `Ascent`, `Descent`) and sets only what moves: `X`, `Y`, `Scale`, `Rotate`, `OriginX`, `OriginY`, `Alpha`, `Color`, `Space`, `Mask`. Untouched, the text looks as `FillText` draws it.
- Letter spacing: the same `s.Space` for every character. Reveal: `s.Mask = p.Row()` for vertical moves, `p.Bounds()` for sideways ones.
- Total stagger is `gap * float64(title.Len()-1)` frames; leave time for the last piece to settle.
- Arabic, Hebrew, Devanagari and other joined scripts split into words. Use `motion.ByWord` for connected script fonts.
- Scaling or rotating each character differently renders several times slower than moving and fading; prefer words for those, or fewer motion blur samples.

## Footage in a Drawing

Play footage in a clip of its own where you can: `Fit`, `Speed`, `Style` and its sound work there. To show it in a shape or a place a `Style` cannot, as on a tilted card, draw it:

```go
footage, err := motion.OpenFootage("footage.mp4") // Open before rendering
defer footage.Close()

// Inside a motion.Draw:
f.Footage(d, footage, x, y, w, h, motion.FootageOptions{
    Start: 5 * time.Second, // Offset into the file
    Loop:  true,            // Loop from Start when reaching the end
})
```

- `footage.Duration()`, `footage.Size() (width, height int)`, `footage.Sound() (*audio.Sound, error)`.
- Drawn so it is silent: play `footage.Sound()` in a clip of `motion.Sound` beside it.

## Captions and Subtitles

```go
cues, err := motion.ParseSRT(srtBytes) // or motion.ParseVTT(vttBytes)
// Or construct []motion.Caption{{Text: " Hello", Start: ..., End: ...}} from word timings.

pages := motion.PagesByWidth(cues, maxWidth, font) // Also PagesByCount(words, n), PagesByDuration(words, d)
// Inside Draw:
if idx := motion.PageAt(pages, f.Time()); idx >= 0 {
    page := pages[idx]
    activeWord := page.WordAt(f.Time())
    // Render page.Text() or highlight page.Words[activeWord]
}
```

- Parse and page captions **before** rendering. `PagesByWidth` uses the same text engine and registered fonts as frames.
- `motion.CaptionAt(captions, f.Time())` finds the active cue directly.

## Outputs and Preview

All file writers write atomically (temporary file renamed on completion).

- **Video:** `motion.Video(ctx, film, "dist/out.mp4", opts)` — format picked by extension (`.mp4`, `.mov`, `.webm`).
  - `opts.Codec`: `motion.H264` (default for MP4/MOV), `motion.HEVC`, `motion.ProRes`, `motion.ProRes4444` (alpha), `motion.VP9` (default for WebM, supports alpha).
  - `opts.Bitrate` or `opts.Quality` (1–100), `opts.AudioBitrate`.
  - Frames dither soft gradients, so never add noise against banding. The default `opts.Quality` (80) compresses the dither away: for smooth gradients set `85` for H.264 (1.6× the size) or `92` for HEVC (4×) on Apple's VideoToolbox, and `95` for either on Intel VAAPI (about 2.3×). Linux's libopenh264 leaves steps at any setting. Other encoders, such as those on Windows, map quality differently: check a gradient in the file, or use `motion.ProRes`.
- **Single static screen / key frame file:** `motion.Image(ctx, film, "dist/screen.png", opts)` — writes one frame atomically as `.png` or `.jpg`/`.jpeg` (`opts.Quality`, default `90`). Renders frame `opts.From` (default `0`), gives a timeline without a length, as a static screen is, one frame, and needs no FFmpeg.
- **Single key frame in memory:** `img, err := motion.Still(film, frameIndex, opts)` returns `*image.RGBA` (one frame too when the timeline has no length).
- **Contact sheet:** `motion.ContactSheet(ctx, film, "dist/sheet.png", motion.SheetOptions{Frames, Columns, Width})` — chosen frames (default: 12 spread over the video) in one image, each labeled with its index and time.
- **Text check:** `found, err := motion.Check(ctx, film, motion.CheckOptions{...})` returns `[]motion.Finding` (`Problem`, `Text`, `Frame`, `Box` in points, `Value`, `Limit`) for `TextOutside` (`SafeArea`; negative edges allow bleed), `TextFaint` (`MinContrast`, WCAG ratio, default `2`) and `TextBrief` (`WordsPerSecond`, default `5`; `CharactersPerSecond` for Chinese and Japanese, default `12`). Moving, fading, transitioning and covered text is not judged.
- **Image sequence:** `motion.Images(ctx, film, "frames/%04d.png", opts)` (`.png`, `.jpg`/`.jpeg` with `opts.Quality`).
- **Animated GIF:** `motion.GIF(ctx, film, "dist/out.gif", opts)` (`opts.Palette`, `opts.Plays`).
- **Custom consumer:** `motion.Frames(ctx, film, opts, func(index int, img *image.RGBA) error { ... })`.
- **Partial range:** `opts.From`, `opts.To` (exclusive; `0` = end), `opts.Workers` (`0` = CPU count).
- **Progress bar:** `opts.Progress = motion.ProgressBar(os.Stdout)`. It shows `N without GPU` when frames were drawn on the CPU, which is far slower; `Progress.Software` is that count.
- **Window preview (NSGo app):** `player := motion.NewPlayer(cx, film)` with `player.Canvas()`, `player.Play()`, `player.Pause()`, `player.Seek(i)`, `player.Frame()`, `player.Playing()`.
