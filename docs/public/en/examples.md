---
title: Examples
description: Run and explore the eight NSGo Stage example programs covering video, music, synthesis, headless 3D, and multi-language films.
group: Reference
order: 30
---

The `examples/` directory is its own Go module joined to `motion`, `audio`, and `stage3d` by the repository's `go.work`. Run any example from the `examples/` directory; each writes to `dist/` by default or to an optional output path argument.

```sh
cd examples
go run ./hello
```

## Video and 3D examples

| Example | Command | Default output | What it demonstrates |
| --- | --- | --- | --- |
| `hello` | `go run ./hello [out.mp4]` | `dist/hello.mp4` | Minimal three-second title card with spring motion and a swelling chord rendered with `audio.Render` and `motion.Video`. |
| `model3d` | `go run ./model3d [out.mp4\|out.png]` | `dist/model3d.mp4` | Headless 3D scene rendered via `stage3d` and Kiln with a transparent background, orbiting over a 2D gradient and a Liquid Glass card (`f.Glass`). Passing a `.png` path renders a single still frame. |
| `launch` | `go run ./launch [outDir]` | `dist/launch-<lang>.mp4` | NSGo Stage's full launch film: seven scenes joined by transitions on musical bar lines, an eight-instrument soundtrack, an embedded `stage3d` orbital sculpture with a looping cutscene, and localized output for every language in its NSGo `locales` catalog. |

## Audio and music examples

Each audio example writes `.wav` in pure Go by default, or encodes `.m4a`/`.mp3` through `nsgo-media` when you pass a path with that extension:

| Example | Command | Default output | What it demonstrates |
| --- | --- | --- | --- |
| `rain` | `go run ./rain [out.wav]` | `dist/rain.wav` | "After Rain": lyrical solo piano arranged in sections with split left/right hand tracks and subtle `Humanize`. |
| `lanterns` | `go run ./lanterns [out.wav]` | `dist/lanterns.wav` | "Lanterns": chamber piece for piano, harp, cello, and strings with four-bar `Phrasing` (rubato and swell) slowing into its coda. |
| `heartbreak` | `go run ./heartbreak [out.wav]` | `dist/heartbreak.wav` | "Ashes of Us": four-part D minor piece for piano, cello, viola, violin, and slow strings rising from sparse solitude to a full-ensemble climax before fading out. |
| `kites` | `go run ./kites [out.wav]` | `dist/kites.wav` | "Paper Kites": bright, bouncing piece for piano, glockenspiel, pizzicato, flute, strings, and light percussion keeping a steady groove while growing each cycle. |
| `neon` | `go run ./neon [out.wav]` | `dist/neon.wav` | "Neon": 124 BPM electronic dance piece built from custom `audio/synth` synthesizers (`SubBass`, `Supersaw`, `Pluck`, pads) and the GeneralUser GS dance drum kit (`Bank: 128, Program: 26`), from intro and build to two drops. |

## Build and test from the workspace

From the repository root:

```sh
go build ./motion/... ./audio/... ./stage3d/... ./examples/...
go test ./motion/... ./audio/... ./stage3d/... ./examples/...
go vet ./motion/... ./audio/... ./stage3d/... ./examples/...
```

Video tests render frames without a window and require macOS, Windows, or Linux with desktop graphics libraries.
