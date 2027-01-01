# NSGo Stage architecture

NSGo Stage turns timelines and music written in Go into video, its sound, and optional headless 3D renders, as three Go modules (`motion`, `audio`, `stage3d`), with their examples in a fourth, joined by `go.work`.

A video (`motion`) is a `Timeline` of tracks and clips, as an editor cuts one. A clip plays a stretch of a source: a drawing, footage, a photo, a sound or another timeline. Drawings write each frame into a `core.Drawing` from a `Frame` that holds its time; NSGo's windowless canvas player rasterizes the drawings and nsgo-media encodes them, and `Player` plays the same timeline in a window. An audio composition (`audio`) writes each bar of music into a `Sheet` from a `Bar` that holds the bar's place; a pure-Go engine renders the score from a SoundFont's samples and synthesized voices.

All sound is `audio`'s: it renders music and decodes recordings into `audio.Sound`s, and mixes those a timeline places. So `motion` imports `audio`, never the reverse, and only says what plays when.

## Code map

Paths without a module are in `motion/`.

| Path | Responsibility |
| --- | --- |
| `timeline.go`, `clip.go` | `Timeline`, `Track` and `Clip`: where clips fall on frames, and how they are styled and joined |
| `source.go`, `footage.go` | What clips play: drawings, photos, video files read through `mediafile.VideoReader`, sounds and timelines, and the mix of their sounds |
| `frame.go`, `interpolate.go`, `spring.go` | `Frame`, with the time helpers a drawing reads |
| `transition.go`, `transition_shaders.go` | `Transition` and its 2D, 3D and WGSL presentations |
| `shapes.go`, `paths.go`, `noise.go`, `captions.go` | Shapes and path morphing, seeded noise, and captions |
| `render.go` | `Frames` and `Still`: drawings recorded in order, then rendered on several goroutines |
| `picture.go` | `Frame.Picture`: drawings rasterized once |
| `effects.go` | `Frame.BackdropBlur`, `Frame.Glass` (Liquid Glass) and `Frame.Draw3D` |
| `layer.go`, `layer_gpu.go` | `Frame.Layer`: drawings blurred, lit, masked and blended as one |
| `grade.go`, `grade_gpu.go`, `lut.go` | `Grade`: a layer's color, `.cube` LUTs, vignette and grain |
| `camera.go`, `camera_gpu.go` | `Frame.Space`: a `Camera` over layers placed in depth |
| `composite.go`, `gpu2d.go`, `offscreen.go` | The GPU compositor, its 2D vector shaders, offscreen targets and blur |
| `devices.go` | GPU devices workers share |
| `dither.go`, `soft.go` | Frames dithered to 8 bits, and soft paints for native rasterizers |
| `walk.go` | Where a drawing's ops land, for the compositor and `Check` |
| `check.go`, `glyphs.go` | `Check`: texts followed over frames, measured in pixels |
| `images.go`, `sheet.go`, `gif.go` | Stills, image sequences, contact sheets and GIFs |
| `text.go` | The platform text engine frames are recorded with, and `RegisterFont` |
| `textpieces.go`, `textsplit.go` | Text split into characters, words or lines, each drawn in a style of its own |
| `video.go` | Video files and their sound, through nsgo-media's `mediafile` |
| `player.go` | `Player`, the preview on an NSGo canvas |
| `audio/composition.go`, `audio/bar.go` | The audio `Composition`, its tracks and instruments, and `Bar`, the time a composition reads |
| `audio/sheet.go`, `audio/accompaniment.go` | What a bar writes: notes, melodies, pedal, tempo and piano accompaniment patterns |
| `audio/sound.go` | `Sound`: made, decoded through `mediafile` or rendered, played by a `Sheet`, and the waveforms and spectra frames draw from |
| `audio/render.go` | Records every bar into a score, phrases, humanizes and synthesizes it; WAV here, AAC and MP3 through `mediafile` |
| `audio/mix.go` | `Mix`: sounds placed in time, for a timeline |
| `audio/theory` | Notes, scales, chords, progressions and voice leading |
| `audio/internal/score` | The event IR the synthesizer plays, the beat-to-sample timeline, phrasing and humanizing |
| `audio/synth` | The synthesizer's public parts and its instruments' models |
| `audio/internal/gm` | GeneralUser GS, the General MIDI SoundFont instruments play by default, embedded with its license |
| `audio/internal/engine` | The SF2 sampler, `synth` and recorded voices, reverb, the master and the loop, timed and natural endings |
| `stage3d` | [Kiln](https://github.com/nsgo-dev/headless-kiln) scenes, procedural assets, models and cutscenes rendered into images `motion` frames draw |
| `examples` | Its own module, so the libraries carry none of its code |
| `skills/stage` | Agent skill and references for creating videos and music with NSGo Stage |

## Boundaries

- `audio` depends on nsgo-media alone, only to decode and encode audio files. `motion` requires `audio` through a `replace` of `../audio`, so a release tags `audio` before `motion`.
- Rendering stays pure Go: no cgo, no audio libraries. A track is a Go program, never an engine's script, and music has no UI: a person listens to the render.
- Instruments play recordings, since synthesis alone sounds electronic: `audio` embeds one General MIDI SoundFont, about 31 MB, whose license allows any use and bundling, and parses it once, when a piece first plays it.
- The sampler follows FluidSynth, which the SoundFont was tuned for: the default modulators and E-mu's 0.4 scaling of attenuation, with controllers at rest since a piece never moves them.
- A note's voice depends only on its `synth.Note`, whose seed comes from `Composition.Seed`, the track and the note, so a custom `Synth` stays as deterministic as a bar.
- A bar depends only on its `Bar`, as a frame does on its `Frame`. Renders may start at any bar and record one twice, so state that spans bars, such as voice-led chords, is computed before.
- Phrasing, a fixed curve, and humanizing, by `Composition.Seed`, apply to the recorded score after every bar, so a bar's randomness comes from `Bar.Rand` and a composition always renders the same samples.
- The modules build on the `main` of NSGo and those around it, not on releases: what they need lands there.
- `motion` and `audio` import only public packages of NSGo and nsgo-media, never nsgo-game.
- 3D lives in the separate `stage3d` module, so `motion` users never pull in Kiln. It uses only Kiln's public `pkg/kiln` and `pkg/kiln/gpu`.
- Never bind FFmpeg here: encoding and muxing belong to nsgo-media; ask it for what is missing.
- Frames are drawn, never captured. No virtual clock captures the native views of NSGo's `ui`, so an app cannot become video.
- Clips are placed in time and land on the nearest frames, so the frame rate never changes the cut. A transition takes the frames between its own rounded ends, not a rounded length, so transitions that fill a clip fit it.
- A transition is centered on its cut, with what the sources have on each side, so it changes neither the film's length nor where later clips start, and cuts stay on the music. Overlapping the clips instead would move all that follows.
- Every source holds its first and last picture outside its range, drawings at their start too, so a drawing never gets a frame below 0.
- Clips on a track may not overlap. What a nested timeline plays is cut, sped up and styled as one clip, and its sounds are mixed before the clip's own changes.
- A timeline is data and functions in Go, without a project file or an editor: drawings are code, which neither could hold.
- Speed changes pitch, as a tape does, unless a clip keeps it: stretching time leaves traces on music and drums, so it is asked for, as a voice needs.
- A frame depends only on its `Frame`. It is recorded more than once, for motion blur and seeks, so a source must neither read the wall clock nor load anything as it draws.
- Footage is the exception: opened before rendering, its picture at a time is the same in whatever order it is read, as `mediafile` promises. Its sound is decoded before the first frame, and only when a clip plays it.
- Only the goroutine that called the render draws sources, so they need no locks. Only rasterizing and compositing run in parallel.
- A picture depends only on its drawing: a render finds it by the ops its `draw` records, never by the frame, so frames reuse it in any order. It fades as one, so a card covers its own shadow.
- A layer is composited anew each frame, so it may change without filling a cache, and a picture cannot hold one. `LayerOptions` has only what `core.Drawing` lacks, without presets, in the layer's points.
- Clips and tracks are styled through layers, and films graded as a clip of another timeline, with nothing of their own. Grain depends on the frame's number and the place in it alone, so moving layers, transitions and motion blur leave it whole.
- A camera only places and blurs layers. One that faces it is a plain transform, drawn at the size it is seen; a tilted one is drawn flat, finer, and averaged through a projection. Layers sort whole and have one blur each, by the depth of their places.
- LUTs are 2D textures of differences from their input, read by texel, so devices agree and an identity is exact.
- A render's workers share a few GPU devices, as all wait for one GPU and each takes memory. A frame whose device is lost or out of memory is composited again on another, or in software by the same shaders until one opens; any other GPU error fails the render.
- Text is laid out by NSGo, never here. Recordings use `nsgotest.PlatformTextEngine`, so frames lay text out as canvases do. Rich runs wait for NSGo's `Drawing` to have them.
- Split text takes its places from that engine too, and keeps whole what would draw differently apart.
- Captions are parsed and paged before rendering. `PagesByWidth` measures with the same engine and fonts as the frames, so a page fits its width.
- `Check` reports measurements, and its caller sets the limits. False alarms cost more than misses, so text is judged only at rest, at its best.
- Fonts change only between renders: `RegisterFont` fails during one, so every recording of a frame measures the same.
- Frames composite in half floats and turn to 8 bits once, dithered: dithering in each shader left steps under translucent layers and blotches in blurs. Only soft areas dither, by pixel position alone, so flat colors stay exact and nothing shimmers.
- Native rasterizers composite in 8 bits: NSGo dithers the shadows and shaders, and Go the gradient fills, which NSGo does not on Windows.
- Built-in GPU transitions composite each clip offscreen before blending, so its overlapping shapes fade as one; custom 2D transitions still multiply alphas in `core.Drawing`.
- A video, GIF or audio file appears only when whole: written under a temporary name and renamed once done, by `mediafile` itself for what it encodes.
- GIF and WAV are encoded in Go, as they need no codec. A path's extension sets its format.

## Core flows

**Rendering.** `Frames` drives the other outputs. For each frame it records a fresh drawing: the background, then each track's clips at that frame. Text is not snapped to pixels, as slow snapped glyphs jump; under a camera it is averaged down from few sizes. Workers render them on a hardware GPU (without one, by `nsgotest.Render`, or `gpu.SoftwareRenderer` for effects), and a reorder buffer hands the images on in order.

On the GPU, a worker plans each sample into shapes, gradients, clips, blends, images, text runs, layers and effects. Only shadows, complex clips and canvas shaders rasterize natively, in the boxes they cover.

Each picture, versioned pixel image and text run uploads once per device, and stays while frames draw it.

With motion blur, each frame records samples at fractional times before it, earliest first so that footage decodes forward. An error footage meets while a frame draws fails the render, since a drawing returns none.

`Options.Progress` reads a clock, which never reaches a frame.

**Sound.** A timeline's sounds are mixed first, and their peaks limited; what stays under the ceiling is not changed, as music comes mastered. `Video` writes each frame's share of it to the writer right after the frame, for interleaving. Frames draw waveforms and spectra from the samples of sounds in memory, by their own time.

**Music.** `Render` calls `Compose` for each bar, and the tracks' events form a score. A sound a `Sheet` plays becomes a voice of its track, mixed, reverberated and mastered as notes are, and the ending waits for it.

A loop renders exactly its bars, then adds what rings past the end over the start, so the seam does not click. A `Duration` renders exactly that long and fades out; otherwise the sound lasts the bars, or while notes ring, plus the tail.

The master works on the whole rendered sound, a loop around its seam: it measures its integrated loudness as BS.1770 does, brings it to `Composition.Loudness` and holds its true peaks under -1 dBTP with a look-ahead limiter, so every piece plays as loud however dense.

**Preview.** `Player` draws the current frame into an NSGo `Canvas`, fitted to its box, rasterizing pictures as they are drawn. While it plays, it picks the frame of the elapsed time, so its speed does not depend on drawing speed.

## Verification

Tests check the pixels of frames rendered through `nsgotest.Render`, so they need macOS, Windows or Linux with a desktop session's libraries, and skip where it reports `nsgotest.ErrNoPlayer`.

Video tests check what a fake writer gets from `Video`, and encode real MP4, MOV and WebM files where FFmpeg 9's libraries load (`NSGO_MEDIA_FFMPEG`, or Homebrew's on macOS), read back with `ffprobe` when installed.

Picture tests compare composited frames with the same drawn directly, within what resampling moves at edges, and skip compositing without a hardware GPU.

Audio tests check lengths, endings, determinism, loudness, phrasing, played sounds and the loop seam on samples, and AAC and MP3 where FFmpeg loads. Before a release, review video by eye and music by ear.
