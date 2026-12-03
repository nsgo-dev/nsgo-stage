# NSGo Motion architecture

NSGo Motion turns a composition written in Go into video. A composition draws each frame into a `core.Drawing` from a `Frame` that holds the frame's time. NSGo's windowless canvas player rasterizes the drawings and nsgo-media encodes them. The same composition plays in a window through `Player`.

## Code map

| Path | Responsibility |
| --- | --- |
| `composition.go` | `Composition`, its validation and its size in points |
| `frame.go`, `interpolate.go`, `spring.go` | `Frame` and the time helpers a composition reads: interpolation, springs, sequences, loops |
| `transition.go` | `Series` of scenes, the transitions between them and their timings |
| `shapes.go`, `paths.go` | Shapes as `core.Path`s, and morphing between paths; NSGo measures and trims them |
| `noise.go` | Seeded noise and random numbers |
| `captions.go` | Captions from SRT, WebVTT or word timings, grouped into pages, and what shows at a time |
| `render.go` | `Frames` and `Still`: records the drawings in order and rasterizes them on several goroutines, with motion blur and the background |
| `progress.go` | The progress bar a render draws on a terminal or a log |
| `images.go` | Image sequences in PNG or JPEG, and writing a file whole or not at all |
| `gif.go` | Animated GIFs through Go's `image/gif`, dithered to a palette |
| `audiofile.go` | The mixed sound track alone: WAV written here, AAC and MP3 through `mediafile` |
| `audio.go` | Sounds, the cues `Frame.Audio` records, mixing them into one 48 kHz stereo track, and the waveforms and spectra frames draw from |
| `text.go` | The platform text engine frames are recorded with, and `RegisterFont` |
| `clip.go` | Video files a composition shows, their pictures read through `mediafile.VideoReader` |
| `video.go` | Video files through nsgo-media's `mediafile`, with the sound track written beside each frame |
| `player.go` | `Player`, the preview on an NSGo canvas driven by display frames |
| `examples/hello` | A title card with sound rendered to MP4 |
| `examples/showcase` | Scenes joined by transitions, with the sound's waveform drawn under them |
| `examples/reel` | A thirty-second reel with a waveform ring and its own soundtrack |

## Boundaries

- Import only NSGo's public packages and nsgo-media's public packages. Never import nsgo-game or an `internal` package of either.
- Never bind FFmpeg here. Encoding and muxing belong to nsgo-media; ask it for what is missing.
- Frames are drawn, never captured. NSGo's `ui` uses native views that cannot be captured on a virtual clock, so an app's existing views cannot become video.
- A frame depends only on its `Frame`. The renderer records a frame's drawing more than once (for sound, for motion blur, for preview seeks), so `Draw` must neither read the wall clock nor load anything.
- A clip is the exception: it is opened before rendering, and its picture at a time is the same however often or in whatever order it is read, as `mediafile` promises.
- Call `Composition.Draw` only from the goroutine that called the render. Only rasterizing runs in parallel, so a composition needs no locks.
- Text is laid out by NSGo, never here. Every recording, sound pass included, is a `core.NewDrawing` with `nsgotest.PlatformTextEngine`, so frames measure, align and wrap text as a canvas does and as the rasterizer draws it. Rich runs wait for NSGo's `Drawing` to have them.
- Captions are parsed and paged before rendering. `PagesByWidth` measures with the same engine and fonts as the frames, so a page fits the width it is drawn at.
- Fonts change only between renders. A render holds them from its first recording to its last, and `RegisterFont` fails during one, so that every recording of a frame measures the same.
- A transition fades a scene by multiplying the alphas the scene records, since `core.Drawing` has no layers to fade as one: overlapping shapes of a fading scene show through each other.
- Frames reach writers in index order, whatever order the rasterizers finish in.
- A video, GIF or audio file appears only when it is whole. Each is written under a temporary name and renamed once done; what `mediafile` encodes it writes so itself, and the writer is aborted on an error or a canceled context.
- GIF and WAV are encoded here because they need no codec; AAC and MP3 go through `mediafile`. Each output picks its format from the path's extension, so a program chooses one by naming the file.

## Core flows

**Rendering.** `Frames` drives the other outputs. For each frame it records a fresh drawing: the background, then `Draw` with the frame's `Frame`. Frames and the preview draw text with geometric precision rather than snapped to pixels, since text in a video moves by fractions of a pixel and snapped glyphs jump and slip off their outlines. Workers rasterize the drawings with `nsgotest.Render` at the composition's scale, and a reorder buffer hands the images on in order. With motion blur, each frame records several samples at fractional times before it, earliest first so that clips decode forward instead of seeking, and averages their pixels. An error a clip meets while a frame draws fails the render, since `Draw` returns none.

`Options.Progress` hears each frame once it is written, with the time since the render began; the clock read there never reaches a frame. `ProgressBar` replaces one line on a terminal and prints a complete line elsewhere, at most every 100ms.

**Sound.** `Video` first records every frame into a discarding drawing so that `Frame.Audio` collects its cues. The cues are then mixed into one track, and each frame's share of it goes to the writer right after the frame, for the muxer to interleave. A sequence's sound starts with the sequence because a shifted `Frame` keeps its own origin, and so does each scene of a `Series`: a presentation draws both scenes on every frame of a transition, so both play through the overlap.

A volume function runs while mixing, once for each sample, so it too must depend only on its `Frame`. Waveforms and spectra read the sound's decoded samples in memory, never the file, so a frame can draw them. Motion blur samples never record cues, and the sound pass decodes no clip pictures.

**Preview.** `Player` draws the current frame into an NSGo `Canvas`, fitted to the canvas's box. While it plays, it asks for display frames and picks the frame the elapsed time falls on, so preview speed does not depend on drawing speed.

## Open questions

None.

## Verification

Tests render frames without a window through `nsgotest.Render` and check their pixels, so they need macOS, Windows or Linux with a desktop session's libraries. They skip where `nsgotest.Render` reports `nsgotest.ErrNoPlayer`. Video tests check what `Video` gives its writer with a fake one, and encode real MP4, MOV and WebM files and AAC and MP3 tracks where FFmpeg 9's libraries load (`NSGO_MEDIA_FFMPEG`, or Homebrew's on macOS), reading them back with `ffprobe` when it is installed. Review a real render by eye before a release.
