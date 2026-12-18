---
title: Video and motion
description: Draw deterministic frames with motion.Composition, animate with interpolation and springs, join scenes with transitions, and export video or images.
group: Guides
order: 20
---

Package `motion` (`github.com/nsgo-dev/nsgo-stage/motion`) draws each frame into an NSGo `core.Drawing` from a `motion.Frame`, then rasterizes and composites frames without a window.

## Composition

Configure pixel size, frame rate, logical scale, background, motion blur, and optional sound on `motion.Composition`:

```go
comp := motion.Composition{
	Width:       1920,               // Output pixels
	Height:      1080,               // Output pixels
	FPS:         30,                 // 0 defaults to 30; 23.976, 29.97, 59.94 map to NTSC rates
	Frames:      300,                // Total frame count
	Scale:       2,                  // Pixels per point (0 => 1); Draw sees 960x540 points
	Background:  core.RGB(0x101418), // Filled before Draw (black when unset unless Transparent)
	Transparent: false,              // Keep unpainted alpha in PNG, ProRes4444, VP9
	MotionBlur:  motion.MotionBlur{Samples: 2, Shutter: 180}, // Off when Samples < 2; Shutter 0 => 180°
	Sound:       sound,              // *audio.Sound from audio.Render or audio.OpenSound
	Draw:        func(d *core.Drawing, f motion.Frame) { /* ... */ },
}
```

- `comp.Size()` returns the logical `core.Size` in points (`Width/Scale × Height/Scale`).
- `comp.Validate()` verifies dimensions, `FPS`, `Frames`, and `Draw`, returning `motion.ErrInvalidComposition` on invalid fields.

## Determinism rules

A frame may be drawn multiple times (for motion blur sub-frames or preview seeks) and must always produce identical output:

- Read time and randomness **only** from `f` (`f.Index`, `f.Exact`, `f.Seconds()`, `f.Time()`, `f.Progress()`, `f.Rand(seed)`). Never call `time.Now()` or global `math/rand` inside `Draw`.
- Load fonts (`motion.RegisterFont`), images, SVGs (`core.ParseSVG`), video clips (`motion.OpenClip`), audio (`audio.Render` / `audio.OpenSound`), and 3D scenes (`stage3d.Open`) **before** rendering. `RegisterFont` returns `motion.ErrRendering` if called during a render.
- `Composition.Draw` is always called on the goroutine that started the render; only rasterizing and compositing run in parallel across workers.

## Frame and time helpers

`motion.Frame` provides `Index` (integer frame), `Exact` (fractional frame during motion blur), `Count`, `FPS`, and `Size` (in points):

| Helper | Purpose |
| --- | --- |
| `f.Seconds()`, `f.Time()`, `f.Progress()` | Elapsed seconds, `time.Duration`, and normalized progress (`0` to `1`) |
| `f.Interpolate(in, out, opts...)` | Piecewise mapping from `f.Exact` with optional `motion.Interpolation{Easing, Left, Right}` (`motion.Clamp`, `motion.Extend`, `motion.Identity`) |
| `f.InterpolateColor(in, out, opts...)` | Piecewise color interpolation across `[]core.Color` |
| `f.Spring(core.SpringConfig{...})` | Physics spring moving from `0` toward `1` starting at frame `0` of `f` |
| `f.Sequence(from, count, fn)` | Runs `fn` with a shifted `Frame` starting at `0` while inside `[from, from+count)` (`count == 0` runs to end) |
| `f.Shift(from, count)` | Returns `(shiftedFrame, ok)` without a callback |
| `f.Loop(n)` | Wraps `f` into a repeating cycle of `n` frames |
| `f.Rand(seed)` | Deterministic `*rand.Rand` seeded by frame and `seed` |
| `motion.Random(seed)`, `motion.NewNoise(seed)` | Deterministic hash random (`[0, 1)`) and simplex noise (`At2`, `At3`, `At4` in `[-1, 1]`) |

Package-level `motion.Interpolate`, `motion.InterpolateColor`, and `motion.Spring` work on any value or time.

## Scenes and transitions

`motion.Series` joins scenes with overlapping transitions:

```go
s := motion.Series{
	Scenes: []motion.Scene{
		{Frames: 130, Draw: drawCover},
		{Frames: 140, Draw: drawFeatures},
		{Frames: 190, Draw: drawEnding},
	},
	Transitions: []motion.Transition{
		{Frames: 20, Timing: motion.LinearTiming(), Present: motion.Fade()},
		{Frames: 20, Timing: motion.SpringTiming(core.SpringConfig{Damping: 14}), Present: motion.Slide(motion.FromRight)},
	},
}
// Use s.Frames() as Composition.Frames and call s.Draw(d, f) inside Composition.Draw.
```

Built-in transition presentations:

| Category | Presentations |
| --- | --- |
| Basic and color | `Fade()`, `DipTo(color)` |
| Wipes and geometry | `Slide(edge)`, `Wipe(edge)`, `SoftWipe(edge, feather)`, `Iris(feather)`, `Blinds(edge, count)`, `Zoom()`, `ClockWipe()` |
| Motion and blur | `BlurFade(radius)`, `WhipPan(edge)`, `ZoomBlur()` |
| 3D | `Flip(edge)`, `Cube(edge)`, `Doorway()` |
| Stylized | `Dissolve(scale)`, `Ripple()`, `Swirl()`, `Glitch()`, `Pixelate(maxBlock)` |
| Custom WGSL | `ShaderTransition(body, params...)` defining `fn transition(uv: vec2<f32>, p: f32) -> vec4<f32>` using `sampleFrom(uv)` and `sampleTo(uv)` |
| Custom 2D | `motion.Presentation` (`func(d *core.Drawing, size core.Size, p float64, leaving, entering motion.Layer)`) |

Edges are `motion.FromLeft`, `motion.FromRight`, `motion.FromTop`, and `motion.FromBottom`. A `Transition` with `Frames: 0` (or omitted) performs a hard cut.

## Shapes and path morphing

Helper constructors return `*core.Path` ready for `d.FillPath`, `d.StrokePath`, and NSGo path measurement or trimming:

- `RectPath(x, y, w, h, corner)`
- `CirclePath(cx, cy, r)` and `EllipsePath(cx, cy, rx, ry)`
- `PolygonPath(cx, cy, sides, radius, corner)`
- `StarPath(cx, cy, points, outer, inner, corner)`
- `TrianglePath(cx, cy, side, dir, corner)` (`PointUp`, `PointRight`, `PointDown`, `PointLeft`)
- `PiePath(cx, cy, radius, from, to, corner)`
- `InterpolatePath(t, from, to)` to morph smoothly between any two paths

## Caching with Frame.Picture

Wrap unchanging cards, icons, shadows, or text blocks in `f.Picture` so they rasterize once per worker and composite on the GPU:

```go
card := f.Picture(320, 200, func(d *core.Drawing) {
	// Draw inside [0, 320] x [0, 200] points.
	// Output must depend only on what this closure draws.
})
d.Save().SetAlpha(alpha)
d.DrawImage(card, x, y)
d.Restore()
```

- Pictures are keyed by their recorded drawing ops, never by the frame index.
- A picture fades as one layer (alpha multiplies its pixels), so a translucent card does not reveal its own drop shadow. Leave enough padding inside the picture bounds for shadows.

## Backdrop blur, Liquid Glass, and 3D transforms

GPU effects composite in draw order (falling back to `gpu.SoftwareRenderer` when no hardware GPU is available) and follow the current transform, alpha, transitions, and `MotionBlur`:

```go
// Frosted backdrop blur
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
f.Draw3D(d, card, x, y, 320, 200, motion.Draw3DOptions{
	Transform: core.Transform{
		Perspective: 800,
		RotateX:     12,
		RotateY:     -24,
	},
	BackfaceHidden: true,
})
```

## Canvas shaders

NSGo canvas shaders (Kage via `core.MustCompileShader` or WGSL via `core.CompileWGSL`) draw procedural fills inside a frame. Compile the shader once before rendering and pass time through uniforms from `Frame`:

```go
prog := core.MustCompileShader(`package main

var Time float

func Fragment(dst vec4, pos vec2) vec4 {
	v := 0.5 + 0.5*sin(pos.x/20+Time)
	return vec4(v, v, 1, 1)
}
`)

// Inside Draw:
d.DrawShader(prog.Paint(core.Uniforms{"Time": f.Seconds()}), x, y, w, h)
```

For transitions between two scenes, use `motion.ShaderTransition` instead.

## Text, video clips, and captions

- **Text and fonts:** Frames use NSGo's `PlatformTextEngine` with geometric glyph precision (no pixel-snapping jitter during motion). Measure text with `d.MeasureText(s, font)` and `d.TextMetrics(s, font)`. Register custom TTF/OTF fonts before rendering with `motion.RegisterFont(fontBytes)`.
- **Video clips:** Open a video file before rendering with `clip, err := motion.OpenClip("footage.mp4")` (and `defer clip.Close()`), then draw it in `Draw` with `f.Clip(d, clip, x, y, w, h, motion.ClipOptions{Start: 2 * time.Second, Loop: true})`. A clip's audio is not played automatically; decode it with `audio.OpenSound` and place it on an `audio.Sheet`.
- **Captions:** Parse subtitles before rendering with `motion.ParseSRT` or `motion.ParseVTT`, group them with `motion.PagesByWidth`, `motion.PagesByCount`, or `motion.PagesByDuration`, and query the active page and word inside `Draw` with `motion.PageAt(pages, f.Time())` and `page.WordAt(f.Time())` (or `motion.CaptionAt`).

## Outputs and preview

All file writers write atomically via a temporary file renamed on completion:

| Output | Function | Notes |
| --- | --- | --- |
| Video | `motion.Video(ctx, comp, "dist/out.mp4", opts)` | Format from extension (`.mp4`, `.mov`, `.webm`). `opts.Codec`: `H264`, `HEVC`, `ProRes`, `ProRes4444` (alpha), `VP9` (alpha). Supports `Bitrate`, `Quality` (1–100), `AudioBitrate`. |
| Single image | `motion.Image(ctx, comp, "dist/screen.png", opts)` | `.png` or `.jpg`/`.jpeg` (`opts.Quality`, default `90`). Renders `opts.From` (default `0`); treats zero `Frames` as `1`. No FFmpeg needed. |
| Image sequence | `motion.Images(ctx, comp, "frames/%04d.png", opts)` | Writes each frame as PNG or JPEG. |
| Animated GIF | `motion.GIF(ctx, comp, "dist/out.gif", opts)` | Pure Go (`opts.Palette`, `opts.Plays`). |
| In-memory still | `motion.Still(comp, frameIndex, opts)` | Returns `*image.RGBA` (treats zero `Frames` as `1`). |
| Custom sink | `motion.Frames(ctx, comp, opts, fn)` | Delivers `(index, *image.RGBA)` in frame order. |
| Window preview | `motion.NewPlayer(cx, comp)` | Interactive NSGo canvas preview with `Canvas()`, `Play()`, `Pause()`, `Seek(i)`, `Frame()`, and `Playing()`. |

`motion.Options` also supports partial ranges (`From`, `To`), worker count (`Workers`), and progress reporting (`Progress: motion.ProgressBar(os.Stdout)`).
