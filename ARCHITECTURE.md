# NSGo Stage architecture

NSGo Stage turns compositions written in Go into video, its sound, and optional headless 3D renders, as three Go modules (`motion`, `audio`, `stage3d`), with their examples in a fourth, joined by `go.work`.

A video composition (`motion`) draws each frame into a `core.Drawing` from a `Frame` that holds the frame's time; NSGo's windowless canvas player rasterizes the drawings and nsgo-media encodes them, and the same composition plays in a window through `Player`. An audio composition (`audio`) writes each bar of music into a `Sheet` from a `Bar` that holds the bar's place; a pure-Go engine renders the score, playing a SoundFont's samples and synthesized voices.

All sound is `audio`'s: music, effects and recordings are written on its tracks and rendered into one `audio.Sound`, which a video takes as its sound track. So `motion` imports `audio`, never the other way, and a sound has one mixer, one limiter and one timeline.

## Code map

Paths without a module are under `motion/`.

| Path | Responsibility |
| --- | --- |
| `composition.go` | `Composition`, its validation and its size in points |
| `frame.go`, `interpolate.go`, `spring.go` | `Frame` and the time helpers a composition reads: interpolation, springs, sequences, loops |
| `transition.go`, `transition_shaders.go` | `Series` of scenes, their timings, 2D/3D and WGSL transitions |
| `shapes.go`, `paths.go` | Shapes as `core.Path`s, and morphing between paths; NSGo measures and trims them |
| `noise.go` | Seeded noise and random numbers |
| `captions.go` | Captions from SRT, WebVTT or word timings, grouped into pages, and what shows at a time |
| `render.go` | `Frames` and `Still`: records the drawings in order and rasterizes or composites them on several goroutines, with motion blur and the background |
| `picture.go` | `Frame.Picture`: drawings rasterized once, found again by their content |
| `effects.go` | `Frame.BackdropBlur`, `Frame.Glass` and `Frame.Draw3D`: backdrop blur, Liquid Glass and 3D transforms |
| `composite.go`, `gpu2d.go` | GPU compositor and 2D vector shaders: shapes, gradients, strokes, clips, blends, cached pictures/images/text, effects and transitions on a worker's GPU |
| `progress.go` | The progress bar a render draws on a terminal or a log |
| `images.go` | Single static images and image sequences in PNG or JPEG, and writing a file whole or not at all |
| `gif.go` | Animated GIFs through Go's `image/gif`, dithered to a palette |
| `text.go` | The platform text engine frames are recorded with, and `RegisterFont` |
| `clip.go` | Video files a composition shows, their pictures read through `mediafile.VideoReader` |
| `video.go` | Video files through nsgo-media's `mediafile`, with the composition's `Sound` written beside each frame |
| `player.go` | `Player`, the preview on an NSGo canvas driven by display frames |
| `audio/composition.go`, `audio/bar.go` | The audio `Composition`, its tracks and instruments, and `Bar`, the time a composition reads |
| `audio/sheet.go`, `audio/accompaniment.go` | What a bar writes: notes, melodies, pedal, tempo and piano accompaniment patterns |
| `audio/sound.go` | `Sound`: made, decoded through `mediafile` or rendered, played by a `Sheet`, and the waveforms and spectra frames draw from |
| `audio/render.go` | Records every bar into a score, phrases and humanizes it and synthesizes it; WAV here, AAC and MP3 through `mediafile` |
| `audio/theory` | Notes, scales, chords, progressions and voice leading |
| `audio/internal/score` | The event IR the synthesizer plays, the beat-to-sample timeline, phrasing and humanizing |
| `audio/synth` | The synthesizer's public parts and its instruments' models: hammered, plucked and bowed strings, winds, choirs and struck modes |
| `audio/internal/gm` | GeneralUser GS, the General MIDI SoundFont instruments play by default, embedded with its license |
| `audio/internal/engine` | SF2 sampler with its modulators, LFOs and envelopes, `synth` voices and recorded sounds as voices, the hall reverb and warmth filter, the master that brings a mix to a loudness under a true-peak ceiling, and the loop, timed and natural endings |
| `stage3d` | Optional module wrapping [Kiln](https://github.com/nsgo-dev/kiln-app)'s public Go API (`pkg/kiln` and `pkg/kiln/gpu`) to build and render scenes (`*.scene.yaml`), procedural sculpt/CAD/assembly assets (`*.sculpt.yaml`, `*.cad.yaml`, `*.assembly.yaml`), standalone 3D models (`.glb`, `.gltf`, `.obj`, `.stl`), and `*.cutscene.yaml` animations into `motion` frames |
| `examples` | Its own module, so that the libraries carry none of the examples' code: a title card, a piano piece, a chamber piece, a bright band piece, an electronic dance piece, a 3D showcase and the launch film |
| `skills/stage` | Agent skill and references for creating videos and music with NSGo Stage |

## Boundaries

- `audio` never imports `motion`, and depends on nsgo-media alone, only to decode and encode audio files. `motion` requires `audio` through a `replace` of `../audio`, so a release tags `audio` before `motion`.
- Rendering stays pure Go: no cgo and no audio libraries. A track is a Go program, never a script in an engine, and music has no UI; a program renders it and a person listens.
- Instruments sound real because they play recordings: synthesis alone, which we tried first, kept sounding electronic. So `audio` embeds one General MIDI SoundFont, about 31 MB, whose license allows any use and bundling, and parses it once, the first time a piece plays it.
- The sampler follows FluidSynth, which the SoundFont was tuned for: the default modulators and E-mu's 0.4 scaling of attenuation, with controllers at rest since a piece never moves them.
- A note's voice depends only on its `synth.Note`, whose seed comes from `Composition.Seed`, the track and the note, so a custom `Synth` stays as deterministic as a bar.
- A bar depends only on its `Bar`, as a frame does on its `Frame`. Bars are recorded once in order today, but a composition must not rely on that, so that a render may start at any bar. State that spans bars, such as voice-led chords, is computed before rendering.
- Phrasing and humanizing are applied to the recorded score, after every bar, humanizing with `Composition.Seed`, so a bar's own randomness comes from `Bar.Rand` and the same composition always renders the same samples. Phrasing shapes tempo and dynamics by a fixed curve, as a player does, rather than by chance.
- Import only NSGo's public packages and nsgo-media's public packages in `motion` and `audio`. Never import nsgo-game or an `internal` package of either there; headless 3D rendering lives in the separate `stage3d` module, which builds and renders assets solely through Kiln's public `pkg/kiln` and `pkg/kiln/gpu` APIs (using the hardware GPU by default and falling back to Kiln's CPU renderer when no hardware GPU is available or `DeviceCPU`/CPU lookdev modes are requested).
- Never bind FFmpeg here. Encoding and muxing belong to nsgo-media; ask it for what is missing.
- Frames are drawn, never captured. NSGo's `ui` uses native views that cannot be captured on a virtual clock, so an app's existing views cannot become video.
- A frame depends only on its `Frame`. The renderer records a frame's drawing more than once (for motion blur, for preview seeks), so `Draw` must neither read the wall clock nor load anything.
- A clip is the exception: it is opened before rendering, and its picture at a time is the same however often or in whatever order it is read, as `mediafile` promises.
- Call `Composition.Draw` only from the goroutine that called the render. Only rasterizing and compositing run in parallel, so a composition needs no locks.
- A picture depends only on its drawing: a render finds it by the content of the ops its `draw` records, never by the frame, so frames reuse it in any order with the pixels drawing it again would give.
- A picture fades as one, its pixels times the alpha, so a card covers its own shadow while it fades.
- Frames render through NSGo's `gpu.HardwareRenderer`, one per worker, as a renderer belongs to one goroutine. Without a hardware GPU, effects use `gpu.SoftwareRenderer` and plain frames fall back to the CPU rasterizer.
- Text is laid out by NSGo, never here. Every recording is a `core.NewDrawing` with `nsgotest.PlatformTextEngine`, so frames measure, align and wrap text as a canvas does and as the rasterizer draws it. Rich runs wait for NSGo's `Drawing` to have them.
- Captions are parsed and paged before rendering. `PagesByWidth` measures with the same engine and fonts as the frames, so a page fits the width it is drawn at.
- Fonts change only between renders. A render holds them from its first recording to its last, and `RegisterFont` fails during one, so that every recording of a frame measures the same.
- Built-in GPU transitions (including `Fade`, blur, 3D and WGSL transitions) composite each scene into its own transparent offscreen target before blending, so overlapping shapes within a scene fade as one; custom 2D `Layer` calls still multiply alphas recorded in `core.Drawing`.
- Frames reach writers in index order, whatever order the rasterizers finish in.
- A video, GIF or audio file appears only when it is whole. Each is written under a temporary name and renamed once done; what `mediafile` encodes it writes so itself, and the writer is aborted on an error or a canceled context.
- GIF and WAV are encoded in Go because they need no codec; AAC and MP3 go through `mediafile`. Each output picks its format from the path's extension, so a program chooses one by naming the file.

## Core flows

**Rendering.** `Frames` drives the other outputs. For each frame it records a fresh drawing: the background, then `Draw` with the frame's `Frame`. Frames and the preview draw text with geometric precision rather than snapped to pixels, since text in a video moves by fractions of a pixel and snapped glyphs jump and slip off their outlines. Workers render the drawings on a hardware GPU (falling back to `nsgotest.Render` when none is available, or `gpu.SoftwareRenderer` when effects are used), and a reorder buffer hands the images on in order.

On the GPU, a worker plans each sample into analytic SDF shapes, triangulated polygons and strokes (with solid or multi-stop linear, radial and conic gradients), hardware scissor clips, supported blend modes, cached pictures, raw pixel images, cached text runs, backdrop blur, Liquid Glass, 3D transforms and offscreen scene transitions. Only operations requiring native rasterization (such as shadows, complex clips or custom canvas shaders) rasterize tightly in the boxes they cover before compositing; samples average on the GPU before readback.

Each picture, versioned pixel image and text run uploads once per worker and is forgotten once no frame has drawn it for a while.

With motion blur, each frame records several samples at fractional times before it, earliest first so that clips decode forward instead of seeking, and averages their pixels. An error a clip meets while a frame draws fails the render, since `Draw` returns none.

`Options.Progress` hears each frame once it is written, with the time since the render began; the clock read there never reaches a frame.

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
