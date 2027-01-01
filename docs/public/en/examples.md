---
title: Examples
description: Run and explore the twelve NSGo Stage example programs covering editing, layer effects, color grading, camera moves, music, synthesis, headless 3D, and multi-language films.
group: Reference
order: 30
---

Run any example from the `examples/` directory; each writes to `dist/` by default or to an optional output path argument:

```sh
cd examples
go run ./hello
```

## Run video and 3D examples

| Example | Command | Default output | What it demonstrates |
| --- | --- | --- | --- |
| `hello` | `go run ./hello [out.mp4]` | `dist/hello.mp4` | Three-second title card whose letters rise on staggered springs (`motion.SplitText`) over a swelling chord |
| `cut` | `go run ./cut [out.mp4 [footage]]` | `dist/cut.mp4` | One shot cut into normal speed, slow motion, a freeze, and a rewind that keep its sound, with a picture in picture, captions, and music on tracks of their own; give a video file to cut that instead |
| `layers` | `go run ./layers [out.mp4]` | `dist/layers.mp4` | Three clips of `f.Layer`: a glowing title blurring into focus, waves masked by a word, and cards uncovered by a soft edge under a screened light |
| `grade` | `go run ./grade [out.mp4]` | `dist/grade.mp4` | One landscape before and after a `motion.Grade` with a LUT, vignette and grain, turned into night by `motion.InterpolateGrade` |
| `camera` | `go run ./camera [out.mp4]` | `dist/camera.mp4` | An underwater scene of layers in depth (`f.Space`): a slow push-in with parallax over a tilted sea floor, and a focus pull from a fish to a jellyfish and the title. Takes a hardware GPU to render quickly |
| `model3d` | `go run ./model3d [out.mp4\|out.png]` | `dist/model3d.mp4` | Transparent Kiln 3D scene via `stage3d` orbiting over a 2D gradient and Liquid Glass card (`f.Glass`); `.png` renders a single still |
| `launch` | `go run ./launch [outDir]` | `dist/launch-<lang>.mp4` | Seven-scene launch film with bar-aligned transitions, eight-instrument soundtrack, embedded `stage3d` cutscene, and NSGo `locales` catalogs |

## Run audio and music examples

Each audio example writes `.wav` in pure Go by default, or encodes `.m4a`/`.mp3` via `nsgo-media` when given that extension:

| Example | Command | Default output | What it demonstrates |
| --- | --- | --- | --- |
| `rain` | `go run ./rain [out.wav]` | `dist/rain.wav` | "After Rain": solo piano in sections with split left/right tracks and subtle `Humanize` |
| `lanterns` | `go run ./lanterns [out.wav]` | `dist/lanterns.wav` | "Lanterns": piano, harp, cello, and strings with four-bar `Phrasing` slowing into its coda |
| `heartbreak` | `go run ./heartbreak [out.wav]` | `dist/heartbreak.wav` | "Ashes of Us": four-part D minor piece for piano, cello, viola, violin, and slow strings |
| `kites` | `go run ./kites [out.wav]` | `dist/kites.wav` | "Paper Kites": upbeat band piece for piano, glockenspiel, pizzicato, flute, strings, and light percussion |
| `neon` | `go run ./neon [out.wav]` | `dist/neon.wav` | "Neon": 124 BPM electronic dance piece using custom `audio/synth` voices and the GeneralUser GS dance drum kit (`Bank: 128, Program: 26`) |

## Build and test the workspace

`go.work` joins `motion`, `audio`, `stage3d`, and `examples`. From the repository root:

```sh
go build ./motion/... ./audio/... ./stage3d/... ./examples/...
go test ./motion/... ./audio/... ./stage3d/... ./examples/...
go vet ./motion/... ./audio/... ./stage3d/... ./examples/...
```

Video tests render frames without a window and need macOS, Windows, or Linux with desktop graphics libraries.
