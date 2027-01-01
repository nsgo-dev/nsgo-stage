---
title: Video and motion
description: Cut clips on a motion.Timeline, draw deterministic frames, animate with interpolation and springs, and export video or images.
group: Guides
order: 20
---

Import `github.com/nsgo-dev/nsgo-stage/motion` and `github.com/nsgo-dev/nsgo/core` to draw frames into a `core.Drawing` and export video, images, or a live preview.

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
| `Enter`, `Exit` | [Transitions](#join-clips-with-transitions), which fade the sound as well |
| `Style` | [How the clip is drawn](#style-clips-and-tracks) |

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

- `X`, `Y`, `Scale`, `Rotate`, `OriginX`, `OriginY`, and `Alpha` place it. `Composite` blends it with the tracks under it, and `Layer` takes the same [options](#treat-drawings-as-one-layer) as `f.Layer`.
- A clip's `Style` counts frames from the clip's start, a track's from the timeline's.

## Keep frames deterministic

Frames can be recorded multiple times for motion blur or preview seeks, so every recording of a frame must match:

- Read time and randomness only from `f` (`f.Index`, `f.Exact`, `f.Seconds()`, `f.Time()`, `f.Progress()`, `f.Rand(seed)`).
- Never call `time.Now()` or global `math/rand` inside a `motion.Draw`.
- Load fonts (`motion.RegisterFont`), images, SVGs (`core.ParseSVG`), footage (`motion.OpenFootage`), audio (`audio.Render` / `audio.OpenSound`), and 3D scenes (`stage3d.Open`) before rendering.
- Never call `motion.RegisterFont` during a render; it returns `motion.ErrRendering`.

## Animate with Frame helpers

`motion.Frame` exposes `Index`, `Exact` (fractional frame for motion blur), `Count`, `FPS`, and `Size` in points:

| Helper | Purpose |
| --- | --- |
| `f.Seconds()`, `f.Time()`, `f.Progress()` | Elapsed seconds, `time.Duration`, and `0..1` progress |
| `f.Interpolate(in, out, opts...)` | Piecewise mapping from `f.Exact` with optional easing and `Clamp`, `Extend`, or `Identity` extrapolation |
| `f.InterpolateColor(in, out, opts...)` | Piecewise color interpolation across `[]core.Color` |
| `f.Spring(core.SpringConfig{...})` | Physics spring from `0` toward `1` starting at frame `0` of `f` |
| `f.Sequence(from, count, fn)` | Runs `fn` with a `0`-based shifted `Frame` inside `[from, from+count)` (`count == 0` runs to end) |
| `f.Shift(from, count)` | Returns `(shiftedFrame, ok)` without a callback |
| `f.Stagger(i, gap)` | The `Frame` item `i` of several sees, each starting `gap` frames after the one before |
| `f.Loop(n)` | Wraps `f` into a repeating cycle of `n` frames |
| `f.Rand(seed)` | Deterministic `*rand.Rand` for the frame and seed |
| `motion.Random(seed)`, `motion.NewNoise(seed)` | Deterministic hash random (`[0, 1)`) and simplex noise (`At2`, `At3`, `At4` in `[-1, 1]`) |

Package-level `motion.Interpolate`, `motion.InterpolateColor`, and `motion.Spring` work on arbitrary values or times.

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

| Category | Built-in presentations |
| --- | --- |
| Basic and color | `Fade()`, `DipTo(color)` |
| Wipes and geometry | `Slide(edge)`, `Wipe(edge)`, `SoftWipe(edge, feather)`, `Iris(feather)`, `Blinds(edge, count)`, `Zoom()`, `ClockWipe()` |
| Motion and blur | `BlurFade(radius)`, `WhipPan(edge)`, `ZoomBlur()` |
| 3D | `Flip(edge)`, `Cube(edge)`, `Doorway()` |
| Stylized | `Dissolve(scale)`, `Ripple()`, `Swirl()`, `Glitch()`, `Pixelate(maxBlock)` |
| Custom WGSL | `ShaderTransition(body, params...)` with `sampleFrom(uv)` and `sampleTo(uv)` |
| Custom 2D | `motion.Presentation` (`func(d *core.Drawing, size core.Size, p float64, leaving, entering motion.Layer)`) |

Edges are `FromLeft`, `FromRight`, `FromTop`, and `FromBottom`. A transition without a `Duration` hard-cuts.

## Animate text by character, word, or line

`motion.SplitText` splits a line and `motion.SplitTextBox` text wrapped at a width. `Fill` draws them where `FillText` and `FillTextBox` would, following the drawing's alignment, baseline, fill, and alpha, and asks your function how to draw each piece:

```go
title := motion.SplitText("Made in Go", font, motion.ByCharacter)

// Inside Draw:
d.SetTextAlign(core.TextAlignCenter).SetFillColor(core.RGB(0xffffff))
title.Fill(d, x, y, func(p motion.TextPiece, s *motion.PieceStyle) {
	in := float32(f.Stagger(p.Index, 1.5).Spring(core.SpringConfig{Damping: 14}))
	s.Y = 60 * (1 - in) // Rises from below...
	s.Mask = p.Row()    // ...and shows only inside its line
})
```

- A `PieceStyle` starts at rest, where the text looks as `FillText` draws it. Set only what moves: `X`, `Y`, `Scale`, `Rotate`, `OriginX`, `OriginY`, `Alpha`, `Color`, `Space`, or `Mask`.
- The same `Space` for every character is letter spacing; the line keeps its alignment.
- `p.Index`, `p.Word`, and `p.Line` are what to stagger by. `f.Stagger` works for cards and shapes as well.
- `Mask` is a box that stays at the piece's place: `p.Row()` for pieces that rise or fall, `p.Bounds()` for those that slide sideways.
- Emoji sequences, ligatures, and accented letters stay whole. Chinese and Japanese split into characters with their punctuation, also by word. Arabic, Hebrew, Devanagari, and other joined scripts split into words, and a line mixing directions may stay whole.
- Use `motion.ByWord` for script fonts whose letters connect.
- Moving and fading many characters costs about as much as drawing the text whole. Scaling or turning each differently costs several times more.

## Draw shapes and morph paths

Shape helpers return `*core.Path` ready for `d.FillPath`, `d.StrokePath`, and NSGo path measurement or trimming:

- `RectPath(x, y, w, h, corner)`
- `CirclePath(cx, cy, r)` and `EllipsePath(cx, cy, rx, ry)`
- `PolygonPath(cx, cy, sides, radius, corner)`
- `StarPath(cx, cy, points, outer, inner, corner)`
- `TrianglePath(cx, cy, side, dir, corner)` (`PointUp`, `PointRight`, `PointDown`, `PointLeft`)
- `PiePath(cx, cy, radius, from, to, corner)`
- `InterpolatePath(t, from, to)` to morph between any two paths

## Cache static layers with Frame.Picture

Wrap unchanging cards, icons, shadows, or text blocks in `f.Picture` so they rasterize once and composite on the GPU:

```go
card := f.Picture(320, 200, func(d *core.Drawing) {
	// Draw inside [0, 320] x [0, 200] points using only constant inputs.
})
d.Save().SetAlpha(alpha)
d.DrawImage(card, x, y)
d.Restore()
```

- Pictures are cached by their recorded drawing ops, never by frame index.
- A picture fades as one layer so a translucent card does not reveal its own shadow; leave margin inside the box for shadows.

## Add blur, Liquid Glass, and 3D transforms

GPU effects composite in draw order (falling back to `gpu.SoftwareRenderer` without a hardware GPU or memory on it) and follow transform, alpha, transitions, and `MotionBlur`:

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

## Treat a group of drawings as a layer

`f.Layer` draws a group as one picture and blurs, filters, grades, lights or masks it as a whole. It follows the drawing's transform, alpha, clip, shadow and composite operator the way an image does:

```go
d.Save().SetAlpha(in).SetShadow(core.RGBA(0x000000, 0.5), 0, 12, 32)
f.Layer(d, motion.LayerOptions{
	Blur: 24 * (1 - in),                          // Comes into focus as it fades in
	Glow: motion.Glow{Radius: 14, Strength: 0.8}, // Light in its own colors
	Mask: func(d *core.Drawing) { // Shows only where this draws
		d.SetFillGradient(core.CanvasLinear(0, 0, 0, 300,
			core.GradientStop{Offset: 0, Color: core.RGB(0xffffff)},
			core.GradientStop{Offset: 1, Color: core.RGBA(0xffffff, 0)})).FillRect(0, 0, 640, 300)
	},
}, func(d *core.Drawing) {
	drawCards(d) // Overlapping cards fade as one and share one shadow
})
d.Restore()
```

| Option | Effect |
| --- | --- |
| `Blur` | Gaussian blur, by its standard deviation in points of the layer |
| `Filters` | `core.Filter` color filters, as `BackdropBlur` takes them |
| `Grade` | [Color grading](#grade-color): exposure, color balance, LUTs, vignette and grain |
| `Glow` | Light around the layer: `Radius`, `Strength`, a luminance `Threshold` below which nothing glows, and `Color`, or the layer's own colors |
| `Mask`, `MaskBy` | A drawing the layer shows through, by its alpha (`motion.MaskAlpha`) or its brightness (`motion.MaskLuminance`) |

- Options apply in that order. For another order, draw a layer in a layer.
- Blend a layer with `d.SetComposite`, such as `core.CompositeScreen` or `core.CompositeMultiply`. A blend mode set inside a layer mixes only with what the layer has drawn.
- Both functions draw in the points around them, from a fresh state, and anywhere: nothing cuts off a blur, glow or shadow.
- Layers are composited anew in every frame, so what moves belongs in a layer and what never changes in a `Frame.Picture`. A layer may draw pictures; a picture cannot hold a layer.
- Blur and glow cost by the pixels they cover and little by their radius. Without a hardware GPU, a wide blur over a whole large frame can take seconds.

## Grade color

`Grade` in `motion.LayerOptions` changes a layer's color as a grading tool does. To grade a clip, a track, or a whole film, set it in the `Layer` of a `Style`; here, a whole film as one clip of another timeline:

```go
data, err := os.ReadFile("print.cube")
lut, err := motion.ParseCube(data) // Before rendering

look := motion.Grade{
	Exposure:    0.2, // Stops
	Temperature: 18,  // Mireds, warmer above 0
	Lift:        [3]float32{-0.02, 0, 0.03}, // Bluer shadows
	Gain:        [3]float32{0.04, 0, -0.04}, // Warmer highlights
	Contrast:    0.1,
	LUT:         lut,
	LUTStrength: 0.8,
	Vignette:    motion.Vignette{Strength: 0.4, Start: 0.3},
	Grain:       motion.Grain{Strength: 0.02},
}

graded := motion.Timeline{Width: film.Width, Height: film.Height, Scale: film.Scale, FPS: film.FPS, Tracks: []motion.Track{{
	Clips: []motion.Clip{{Source: film, Style: func(_ motion.Frame, s *motion.Style) { s.Layer.Grade = look }}},
}}}
```

| Control | Effect |
| --- | --- |
| `Exposure` | Light in stops: `1` doubles it |
| `Temperature`, `Tint` | Warmer or cooler light in mireds, and magenta or green light in thousandths of Duv |
| `Lift`, `Gamma`, `Gain` | Shadows, midtones and highlights, each for red, green and blue |
| `Contrast`, `Saturation` | `-1` leaves middle gray, or gray; `0.2` multiplies by 1.2 |
| `LUT`, `LUTStrength` | A 1D or 3D `.cube` table for sRGB colors, and how much of it applies, from `0` to `1` |
| `Vignette` | Light lost toward the frame's corners: its share in `Strength`, and where it begins in `Start` |
| `Grain` | Film grain: `Strength` as its standard deviation, and `Size` in points |

- Every control rests at `0`, so a zero `Grade` changes nothing and costs nothing. A gamma or gain of 1.2 in another tool is `0.2` here.
- Controls apply in the order of the table, after `Filters` and before `Glow` and the mask.
- Animate a grade by its numbers, or go from one look to another with `motion.InterpolateGrade(t, day, night)`, even between two LUTs.
- `Timeline.Background` lies behind the tracks and is not graded with them; that of a timeline in a clip is.
- Grain depends only on the frame's number and the place in the frame. It renders the same every time, stays put when the layer moves, and stays sharp under `MotionBlur`.
- Grain needs more bits than a clean picture: raise `opts.Quality` or `opts.Bitrate`, or the encoder smears it.
- To compare before and after, draw the scene plainly, clip to half the frame, and draw it again in a graded layer, as the `grade` [example](examples.md) does.

## Move a camera through layers in depth

`f.Space` shows layers placed in depth as a camera sees them, so near ones move faster than far ones:

```go
cam := f.Camera()                                                // Shows depth 0 as it is drawn
cam.Position.Z -= float32(f.Interpolate([]float64{0, 120}, []float64{0, 90})) // Push in
cam.Aperture = 14                                                // Blur what is out of focus
cam.Focus = cam.Depth(motion.Point3{Z: -300})                    // Focus on that depth

f.Space(d, cam, func(d *core.Drawing, s *motion.Space) {
	s.Layer(d, motion.Place{Z: -600}, motion.LayerOptions{}, drawHills)
	s.Layer(d, motion.Place{X: 320, Y: 180, Z: -300, RotateY: 20}, motion.LayerOptions{}, func(d *core.Drawing) {
		d.FillRect(-100, -60, 200, 120) // Around its place, about which it turns
	})
	s.Layer(d, motion.Place{Z: 150}, motion.LayerOptions{}, drawLeaves)
})
```

**Space.** Units are the frame's points. X goes right, Y down and Z toward the viewer, from the frame's top left at depth `0`. A `Place` scales a layer, turns it about Z, Y and X in that order, as `Draw3D` does, and puts its point `0, 0` at `X, Y, Z`.

**Camera.** `f.Camera()` stands in front of the middle of the frame with a vertical `FOV` of 40 degrees, and leaves a layer at depth `0` that faces it pixel for pixel as `f.Layer` draws it. Change its numbers for a move; nothing else keeps them:

| Move | How |
| --- | --- |
| Push in or pull out | Change `Position.Z` |
| Pan | Change `Target.X`, or `Position.X` too to slide along |
| Roll | Change `Roll`; clockwise turns the picture the other way |
| Closer and wider at once | Change `Position.Z`, and keep what lies `far` away as high as it was: `FOV = 2*atan(height/2/far)` in degrees |
| Focus pull | Change `Focus` between two depths from `cam.Depth` |
| Handheld | Add `motion.NewNoise` of `f.Seconds()` to `Position` and `Target` |

**Focus.** `Aperture` is the lens's diameter in points. The blur grows evenly from none at the depth `Focus`, and what is far away never spreads past the aperture. A tilted layer is blurred as a whole, by the depth of its place; to blur a floor by distance, place it in strips.

- Layers are drawn from the farthest to the nearest by the depth of their places, and in the order placed at one depth, tilted ones too. Layers that cut through each other are not parted: split them.
- A layer that faces the camera is as sharp close up as at rest. A tilted one is drawn flat and turned into perspective, with at most four times the frame's pixels, so it softens when it comes very close.
- Text moves evenly in a slow move, less so when it has a gradient, a shadow or font features: put its shadow on a layer around it.
- What comes closer than a hundredth of the distance at rest is cut off, and what lies behind the camera is not drawn.
- `LayerOptions`, and the alpha, clip, shadow and blend mode set in the space, work on every layer. A blend mode mixes with the layers of the space alone. Everything in a layer grows as it comes closer, shadows included; a shadow set around it in the space keeps its size.
- The vignette and grain of a layer's `Grade` stay on the frame. To treat the whole view, draw the space in a layer.
- To compose a scene flat and let the camera take it apart, scale each layer with its depth `z`, as the `camera` [example](examples.md) does: `k := rest.Depth(motion.Point3{Z: z}) / rest.Depth(motion.Point3{})` and `motion.Place{X: w / 2 * (1 - k), Y: h / 2 * (1 - k), Z: z, Scale: k}`.
- Only layers may be drawn in a space. Every layer out of focus costs a blur, so a frame full of them is slow without a hardware GPU.

## Draw with canvas shaders

Compile Kage (`core.MustCompileShader`) or WGSL (`core.CompileWGSL`) canvas shaders once before rendering, and pass frame time through uniforms:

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

For shader effects between two clips, use `motion.ShaderTransition` instead.

## Use fonts, footage, and captions

| Feature | Before rendering | Inside `Draw` |
| --- | --- | --- |
| Custom fonts | `motion.RegisterFont(ttfOrOtfBytes)` | `d.MeasureText`, `d.TextMetrics`, `d.FillText` |
| Footage inside a drawing | `footage, err := motion.OpenFootage("footage.mp4")` (`defer footage.Close()`) | `f.Footage(d, footage, x, y, w, h, motion.FootageOptions{Start, Loop})` |
| Captions | `ParseSRT` / `ParseVTT`, then `PagesByWidth`, `PagesByCount`, or `PagesByDuration` | `motion.PageAt(pages, f.Time())`, `page.WordAt(f.Time())`, or `motion.CaptionAt` |

Footage played by a clip brings its sound. Drawn by `f.Footage` it is silent, so play `footage.Sound()` on a track beside it.

## Check frames before rendering

Look a video over in one image, and measure the text a still does not show to be wrong:

```go
err := motion.ContactSheet(ctx, film, "dist/sheet.png", motion.SheetOptions{Frames: []int{0, 60, 185, 310}})

found, err := motion.Check(ctx, film, motion.CheckOptions{SafeArea: core.All(24), MinContrast: 3})
for _, f := range found {
	fmt.Println(f)
}
```

| Finding | Measured | Limit |
| --- | --- | --- |
| `TextOutside` | Points past the frame or safe area | `SafeArea`; a negative edge allows bleed |
| `TextFaint` | WCAG contrast of the glyphs' pixels with those around them | `MinContrast`, default `2`; WCAG asks `3` of large text and `4.5` of other text |
| `TextBrief` | Seconds the text shows | Seconds to read it at `WordsPerSecond` (default `5`), or `CharactersPerSecond` (default `12`) in Chinese and Japanese |

- Position and contrast are judged only at rest: text that moves, fades, is in a transition or is covered is not a finding.
- `Check` never fails a render for what it finds; decide from each finding's `Frame`, `Text` and `Box`.
- A slow image source of your own can skip its work while `f.Unseen()` reports that only the frame's text is wanted, as `stage3d` and `f.Footage` do.

## Export video, images, or preview

All file writers write atomically through a temporary file renamed on completion:

| Output | Function | Options and notes |
| --- | --- | --- |
| Video | `motion.Video(ctx, film, "dist/out.mp4", opts)` | `.mp4`, `.mov`, `.webm`; `Codec`: `H264`, `HEVC`, `ProRes`, `ProRes4444` (alpha), `VP9` (alpha); `Bitrate`, `Quality` (1–100), `AudioBitrate` |
| Single image | `motion.Image(ctx, film, "dist/screen.png", opts)` | `.png` or `.jpg`/`.jpeg` (`Quality`, default `90`); renders `From` (default `0`); a timeline without a length has one frame |
| Image sequence | `motion.Images(ctx, film, "frames/%04d.png", opts)` | Writes each frame as PNG or JPEG |
| Animated GIF | `motion.GIF(ctx, film, "dist/out.gif", opts)` | Pure Go (`Palette`, `Plays`) |
| In-memory still | `motion.Still(film, frameIndex, opts)` | Returns `*image.RGBA`; a timeline without a length has one frame |
| Custom sink | `motion.Frames(ctx, film, opts, fn)` | Calls `fn(index, *image.RGBA)` in frame order |
| Window preview | `motion.NewPlayer(cx, film)` | NSGo canvas preview: `Canvas()`, `Play()`, `Pause()`, `Seek(i)`, `Frame()`, `Playing()` |

`motion.Options` also accepts partial ranges (`From`, `To`), worker count (`Workers`), and progress reporting (`Progress: motion.ProgressBar(os.Stdout)`).

Frames dither soft gradients and blurs so that they show no steps, but videos lose the dither at the default `Quality` of 80. These are the lowest settings that kept gradients smooth, with the size of three seconds of the launch film against the default's:

| Encoder | `H264` | `HEVC` |
| --- | --- | --- |
| VideoToolbox (Apple M4) | `Quality: 85`, 1.6× | `Quality: 92`, 4× |
| VAAPI (Intel, Linux) | `Quality: 95`, 2.3× | `Quality: 95`, 2.2× |
| libopenh264 (Linux without VAAPI) | Steps remain at any `Quality` or `Bitrate` | Not available |

Every encoder reads `Quality` its own way, so check a gradient in the finished file with any other, such as those on Windows. `ProRes` keeps gradients smooth in a much larger file.
