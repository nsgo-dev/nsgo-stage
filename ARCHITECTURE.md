# NSGo Stage architecture

NSGo Stage turns compositions written in Go into video, its sound, and optional headless 3D renders, as three Go modules (`motion`, `audio`, `stage3d`), with their examples in a fourth, joined by `go.work`.

A video composition (`motion`) draws each frame into a `core.Drawing` from a `Frame` that holds the frame's time; NSGo's windowless canvas player rasterizes the drawings and nsgo-media encodes them, and the same composition plays in a window through `Player`. An audio composition (`audio`) writes each bar of music into a `Sheet` from a `Bar` that holds the bar's place; a pure-Go engine renders the score, playing a SoundFont's samples and synthesized voices.

All sound is `audio`'s: music, effects and recordings are written on its tracks and rendered into one `audio.Sound`, which a video takes as its sound track. So `motion` imports `audio`, never the other way, and a sound has one mixer, one limiter and one timeline.

## Code map

Paths without a module are under `motion/`.

| Path | Responsibility |
| --- | --- |
| `composition.go`, `frame.go`, `interpolate.go`, `spring.go` | `Composition` and `Frame`, with the time helpers a frame reads |
| `transition.go`, `transition_shaders.go` | `Series` of scenes and their 2D, 3D and WGSL transitions |
| `shapes.go`, `paths.go`, `noise.go`, `captions.go` | Shapes and path morphing, seeded noise, and captions paged before rendering |
| `render.go` | `Frames` and `Still`: records the drawings in order and rasterizes or composites them on several goroutines, with motion blur and the background |
| `picture.go` | `Frame.Picture`: drawings rasterized once, found again by their content |
| `effects.go` | `Frame.BackdropBlur`, `Frame.Glass` and `Frame.Draw3D`: backdrop blur, Liquid Glass and 3D transforms |
| `composite.go`, `gpu2d.go` | The GPU compositor and its 2D vector shaders |
| `walk.go` | Where a drawing's ops land, for the compositor and `Check` |
| `check.go`, `glyphs.go` | `Check`: texts followed over frames, measured in pixels |
| `images.go`, `sheet.go`, `gif.go` | Stills, image sequences, contact sheets and GIFs, written in Go |
| `text.go` | The platform text engine frames are recorded with, and `RegisterFont` |
| `textpieces.go`, `textsplit.go` | Text split into characters, words or lines, each drawn in a style of its own |
| `clip.go` | Video files a composition shows, their pictures read through `mediafile.VideoReader` |
| `video.go` | Video files through nsgo-media's `mediafile`, with the composition's `Sound` written beside each frame |
| `player.go` | `Player`, the preview on an NSGo canvas driven by display frames |
| `audio/composition.go`, `audio/bar.go` | The audio `Composition`, its tracks and instruments, and `Bar`, the time a composition reads |
| `audio/sheet.go`, `audio/accompaniment.go` | What a bar writes: notes, melodies, pedal, tempo and piano accompaniment patterns |
| `audio/sound.go` | `Sound`: made, decoded through `mediafile` or rendered, played by a `Sheet`, and the waveforms and spectra frames draw from |
| `audio/render.go` | Records every bar into a score, phrases and humanizes it and synthesizes it; WAV here, AAC and MP3 through `mediafile` |
| `audio/theory` | Notes, scales, chords, progressions and voice leading |
| `audio/internal/score` | The event IR the synthesizer plays, the beat-to-sample timeline, phrasing and humanizing |
| `audio/synth` | The synthesizer's public parts and its instruments' models |
| `audio/internal/gm` | GeneralUser GS, the General MIDI SoundFont instruments play by default, embedded with its license |
| `audio/internal/engine` | The SF2 sampler, `synth` and recorded voices, reverb, the master and the loop, timed and natural endings |
| `stage3d` | Optional module rendering [Kiln](https://github.com/nsgo-dev/headless-kiln) scenes, procedural assets, models and cutscenes into images `motion` frames draw |
| `examples` | Its own module, so that the libraries carry none of the examples' code |
| `skills/stage` | Agent skill and references for creating videos and music with NSGo Stage |

## Boundaries

- `audio` never imports `motion`, and depends on nsgo-media alone, only to decode and encode audio files. `motion` requires `audio` through a `replace` of `../audio`, so a release tags `audio` before `motion`.
- Rendering stays pure Go: no cgo and no audio libraries. A track is a Go program, never a script in an engine, and music has no UI; a program renders it and a person listens.
- Instruments play recordings, since synthesis alone sounds electronic: `audio` embeds one General MIDI SoundFont, about 31 MB, whose license allows any use and bundling, and parses it once, the first time a piece plays it.
- The sampler follows FluidSynth, which the SoundFont was tuned for: the default modulators and E-mu's 0.4 scaling of attenuation, with controllers at rest since a piece never moves them.
- A note's voice depends only on its `synth.Note`, whose seed comes from `Composition.Seed`, the track and the note, so a custom `Synth` stays as deterministic as a bar.
- A bar depends only on its `Bar`, as a frame does on its `Frame`. A composition must not rely on bars being recorded once and in order, so that a render may start at any bar. State that spans bars, such as voice-led chords, is computed before rendering.
- Phrasing and humanizing apply to the recorded score after every bar, humanizing with `Composition.Seed`, so a bar's randomness comes from `Bar.Rand` and a composition always renders the same samples. Phrasing follows a fixed curve, as a player does, not chance.
- Import only NSGo's and nsgo-media's public packages in `motion` and `audio`, never nsgo-game or an `internal` package.
- 3D lives in the separate `stage3d` module, so `motion` users never pull in Kiln. It uses only Kiln's public `pkg/kiln` and `pkg/kiln/gpu`, rendering on the hardware GPU and falling back to Kiln's CPU renderer.
- Never bind FFmpeg here. Encoding and muxing belong to nsgo-media; ask it for what is missing.
- Frames are drawn, never captured. NSGo's `ui` uses native views that cannot be captured on a virtual clock, so an app's existing views cannot become video.
- A frame depends only on its `Frame`. The renderer records a frame's drawing more than once (for motion blur, for preview seeks), so `Draw` must neither read the wall clock nor load anything.
- A clip is the exception: it is opened before rendering, and its picture at a time is the same however often or in whatever order it is read, as `mediafile` promises.
- Call `Composition.Draw` only from the goroutine that called the render. Only rasterizing and compositing run in parallel, so a composition needs no locks.
- A picture depends only on its drawing: a render finds it by the content of the ops its `draw` records, never by the frame, so frames reuse it in any order with the pixels drawing it again would give.
- A picture fades as one, its pixels times the alpha, so a card covers its own shadow while it fades.
- Frames render through NSGo's `gpu.HardwareRenderer`, one per worker, as a renderer belongs to one goroutine. Without a hardware GPU, effects use `gpu.SoftwareRenderer` and plain frames fall back to the CPU rasterizer.
- Text is laid out by NSGo, never here. Every recording is a `core.NewDrawing` with `nsgotest.PlatformTextEngine`, so frames lay text out as a canvas does and as the rasterizer draws it. Rich runs wait for NSGo's `Drawing` to have them.
- Split text takes its places from that engine too, and keeps whole what would draw differently apart.
- Captions are parsed and paged before rendering. `PagesByWidth` measures with the same engine and fonts as the frames, so a page fits the width it is drawn at.
- `Check` reports measurements, and its caller sets the limits. False alarms cost more than misses, so text is judged only at rest, at its best.
- Fonts change only between renders. A render holds them from its first recording to its last, and `RegisterFont` fails during one, so that every recording of a frame measures the same.
- Built-in GPU transitions composite each scene into its own offscreen target before blending, so a scene's overlapping shapes fade as one; custom 2D transitions still multiply alphas in `core.Drawing`.
- Frames reach writers in index order, whatever order the rasterizers finish in.
- A video, GIF or audio file appears only when it is whole. Each is written under a temporary name and renamed once done; what `mediafile` encodes it writes so itself, and the writer is aborted on an error or a canceled context.
- GIF and WAV are encoded in Go because they need no codec; AAC and MP3 go through `mediafile`. Each output picks its format from the path's extension, so a program chooses one by naming the file.

## Core flows

**Rendering.** `Frames` drives the other outputs. For each frame it records a fresh drawing: the background, then `Draw` with the frame's `Frame`. Text is drawn unsnapped to pixels, as snapped glyphs jump when they move slowly. Workers render the drawings on a hardware GPU (falling back to `nsgotest.Render` when none is available, or `gpu.SoftwareRenderer` when effects are used), and a reorder buffer hands the images on in order.

On the GPU, a worker plans each sample into SDF shapes, polygons, strokes, gradients, clips, blends, cached pictures, images and text runs, and effects. Only what needs native rasterization (shadows, complex clips, canvas shaders) rasterizes in the boxes it covers before compositing; samples average on the GPU before readback.

Each picture, versioned pixel image and text run uploads once per worker and is forgotten once no frame has drawn it for a while.

With motion blur, each frame records several samples at fractional times before it, earliest first so that clips decode forward instead of seeking, and averages their pixels. An error a clip meets while a frame draws fails the render, since `Draw` returns none.

`Options.Progress` reads a clock, which never reaches a frame.

**Sound.** A video's sound is rendered before the video, as an `audio.Sound`; `Video` writes each frame's share of it to the writer right after the frame, for the muxer to interleave. Frames draw waveforms and spectra from the sound's samples in memory, by their own time, never from a file.

**Music.** `Render` calls `Compose` for each bar, each `Sheet` offsetting beats by the bar's start, and the tracks' events form a score. A sound a `Sheet` plays becomes a voice of its track, so it goes through the track's mix, the reverb and the master as notes do, and the natural ending waits for it.

A loop renders exactly its bars, then synthesizes release and reverb past the end and adds them over the start, so the seam is silent of clicks. A `Duration` renders exactly that long and fades out; otherwise the sound lasts the bars, or longer when notes ring past them, plus the tail.

The master works on the whole rendered sound, a loop around its seam: it measures its integrated loudness as BS.1770 does, brings it to `Composition.Loudness` and holds its true peaks under -1 dBTP with a look-ahead limiter, so that every piece plays as loud however densely it is written, and a peak is lowered before it arrives rather than clipped.

**Preview.** `Player` draws the current frame into an NSGo `Canvas`, fitted to the canvas's box, its pictures rasterized as they are drawn. While it plays, it asks for display frames and picks the frame the elapsed time falls on, so preview speed does not depend on drawing speed.

## Verification

Tests render frames without a window through `nsgotest.Render` and check their pixels, so they need macOS, Windows or Linux with a desktop session's libraries. They skip where `nsgotest.Render` reports `nsgotest.ErrNoPlayer`.

Video tests check what `Video` gives its writer with a fake one, and encode real MP4, MOV and WebM files where FFmpeg 9's libraries load (`NSGO_MEDIA_FFMPEG`, or Homebrew's on macOS), reading them back with `ffprobe` when it is installed.

Picture tests compare composited frames with the same drawn directly, within what resampling moves at edges, and skip compositing without a hardware GPU; the launch film's `BenchmarkFilm` measures a whole render both ways.

Audio tests check lengths, endings, determinism, loudness, phrasing, played sounds and the loop seam on samples, and encode AAC and MP3 where FFmpeg loads. Review a real render by eye, and music by ear, before a release.
