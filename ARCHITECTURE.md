# NSGo Motion architecture

NSGo Motion turns compositions written in Go into video and music, as two Go modules, with their examples in a third, joined by `go.work`. A video composition (`motion`) draws each frame into a `core.Drawing` from a `Frame` that holds the frame's time; NSGo's windowless canvas player rasterizes the drawings and nsgo-media encodes them, and the same composition plays in a window through `Player`. A music composition (`music`) writes each bar into a `Sheet` from a `Bar` that holds the bar's place; a pure-Go synthesizer renders the score.

All sound is `music`'s: music, effects and recordings are written on its tracks and synthesized into one `music.Sound`, which a video takes as its sound track. So `motion` imports `music`, never the other way, and a sound has one mixer, one limiter and one timeline.

## Code map

Paths without a module are under `motion/`.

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
| `text.go` | The platform text engine frames are recorded with, and `RegisterFont` |
| `clip.go` | Video files a composition shows, their pictures read through `mediafile.VideoReader` |
| `video.go` | Video files through nsgo-media's `mediafile`, with the composition's `Sound` written beside each frame |
| `player.go` | `Player`, the preview on an NSGo canvas driven by display frames |
| `music/composition.go`, `music/bar.go` | The music `Composition`, its tracks and instruments, and `Bar`, the time a composition reads |
| `music/sheet.go`, `music/accompaniment.go` | What a bar writes: notes, melodies, pedal, tempo and piano accompaniment patterns |
| `music/sound.go` | `Sound`: made, decoded through `mediafile` or rendered, played by a `Sheet`, and the waveforms and spectra frames draw from |
| `music/render.go` | Records every bar into a score, humanizes it and synthesizes it; WAV here, AAC and MP3 through `mediafile` |
| `music/theory` | Notes, scales, chords, progressions and voice leading |
| `music/internal/score` | The event IR the synthesizer plays, the beat-to-sample timeline and humanizing |
| `music/internal/synth` | SF2 sampler, built-in voices, recorded sounds as voices, reverb, warmth filter and limiter, and the loop, timed and natural endings |
| `examples` | Its own module, so that the libraries carry none of the examples' code: three videos and two pieces of music |

## Boundaries

- `music` never imports `motion`, and depends on nsgo-media alone, only to decode and encode audio files. `motion` requires `music` through a `replace` of `../music`, so a release tags `music` before `motion`.
- Synthesis stays pure Go: no cgo and no audio libraries. A track is a Go program, never a script in an engine, and music has no UI; a program renders it and a person listens.
- A bar depends only on its `Bar`, as a frame does on its `Frame`. Bars are recorded once in order today, but a composition must not rely on that, so that a render may start at any bar. State that spans bars, such as voice-led chords, is computed before rendering.
- Humanizing is applied to the recorded score with `Composition.Seed`, after every bar, so a bar's own randomness comes from `Bar.Rand` and the same composition always renders the same samples.
- Import only NSGo's public packages and nsgo-media's public packages. Never import nsgo-game or an `internal` package of either.
- Never bind FFmpeg here. Encoding and muxing belong to nsgo-media; ask it for what is missing.
- Frames are drawn, never captured. NSGo's `ui` uses native views that cannot be captured on a virtual clock, so an app's existing views cannot become video.
- A frame depends only on its `Frame`. The renderer records a frame's drawing more than once (for motion blur, for preview seeks), so `Draw` must neither read the wall clock nor load anything.
- A clip is the exception: it is opened before rendering, and its picture at a time is the same however often or in whatever order it is read, as `mediafile` promises.
- Call `Composition.Draw` only from the goroutine that called the render. Only rasterizing runs in parallel, so a composition needs no locks.
- Text is laid out by NSGo, never here. Every recording is a `core.NewDrawing` with `nsgotest.PlatformTextEngine`, so frames measure, align and wrap text as a canvas does and as the rasterizer draws it. Rich runs wait for NSGo's `Drawing` to have them.
- Captions are parsed and paged before rendering. `PagesByWidth` measures with the same engine and fonts as the frames, so a page fits the width it is drawn at.
- Fonts change only between renders. A render holds them from its first recording to its last, and `RegisterFont` fails during one, so that every recording of a frame measures the same.
- A transition fades a scene by multiplying the alphas the scene records, since `core.Drawing` has no layers to fade as one: overlapping shapes of a fading scene show through each other.
- Frames reach writers in index order, whatever order the rasterizers finish in.
- A video, GIF or audio file appears only when it is whole. Each is written under a temporary name and renamed once done; what `mediafile` encodes it writes so itself, and the writer is aborted on an error or a canceled context.
- GIF and WAV are encoded in Go because they need no codec; AAC and MP3 go through `mediafile`. Each output picks its format from the path's extension, so a program chooses one by naming the file.

## Core flows

**Rendering.** `Frames` drives the other outputs. For each frame it records a fresh drawing: the background, then `Draw` with the frame's `Frame`. Frames and the preview draw text with geometric precision rather than snapped to pixels, since text in a video moves by fractions of a pixel and snapped glyphs jump and slip off their outlines. Workers rasterize the drawings with `nsgotest.Render` at the composition's scale, and a reorder buffer hands the images on in order.

With motion blur, each frame records several samples at fractional times before it, earliest first so that clips decode forward instead of seeking, and averages their pixels. An error a clip meets while a frame draws fails the render, since `Draw` returns none.

`Options.Progress` hears each frame once it is written, with the time since the render began; the clock read there never reaches a frame. `ProgressBar` replaces one line on a terminal and prints a complete line elsewhere, at most every 100ms.

**Sound.** A video's sound is rendered before the video, as a `music.Sound`; `Video` writes each frame's share of it to the writer right after the frame, for the muxer to interleave. Frames draw waveforms and spectra from the sound's samples in memory, by their own time, never from a file.

**Music.** `Render` calls `Compose` for each bar, each `Sheet` offsetting beats by the bar's start, and the tracks' events form a score. A sound a `Sheet` plays becomes a voice of its track, so it goes through the track's mix, the reverb and the limiter as notes do, and the natural ending waits for it.

A loop renders exactly its bars, then synthesizes release and reverb past the end and adds them over the start, so the seam is silent of clicks. A `Duration` renders exactly that long and fades out; otherwise the sound lasts the bars, or longer when notes ring past them, plus the tail. A soft limiter keeps every mix within full scale.

**Preview.** `Player` draws the current frame into an NSGo `Canvas`, fitted to the canvas's box. While it plays, it asks for display frames and picks the frame the elapsed time falls on, so preview speed does not depend on drawing speed.

## Open questions

None.

## Verification

Tests render frames without a window through `nsgotest.Render` and check their pixels, so they need macOS, Windows or Linux with a desktop session's libraries. They skip where `nsgotest.Render` reports `nsgotest.ErrNoPlayer`. Video tests check what `Video` gives its writer with a fake one, and encode real MP4, MOV and WebM files where FFmpeg 9's libraries load (`NSGO_MEDIA_FFMPEG`, or Homebrew's on macOS), reading them back with `ffprobe` when it is installed.

Music tests check lengths, endings, determinism, played sounds and the loop seam on samples, and encode AAC and MP3 where FFmpeg loads. Review a real render by eye, and music by ear, before a release.
