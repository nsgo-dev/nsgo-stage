---
title: Introduction
description: What NSGo Stage renders, how its three Go modules fit together, and where to start.
order: 1
---

NSGo Stage renders programmatic videos, static screens, and their music in Go with [NSGo](https://nsgo.dev/), without opening a window. A video draws each frame from its time into a `core.Drawing`, and a piece of music writes each bar from its place into a `Sheet`.

```go
comp := motion.Composition{
	Width: 1920, Height: 1080, FPS: 30, Frames: 90, Scale: 2,
	Background: core.RGB(0x101418),
	Draw: func(d *core.Drawing, f motion.Frame) {
		d.SetAlpha(float32(f.Interpolate([]float64{0, 20}, []float64{0, 1})))
		y := 270 + 80*(1-float32(f.Spring(core.SpringConfig{Damping: 12})))
		d.SetTextAlign(core.TextAlignCenter).
			SetFillColor(core.RGB(0xffffff)).
			FillText("Hello", 480, y, core.Font{Size: 64})
	},
}
```

## Choose a module

NSGo Stage is split into three Go modules so programs only link what they use:

| Module | Import | Purpose |
| --- | --- | --- |
| Motion | `github.com/nsgo-dev/nsgo-stage/motion` | Windowless 2D/GPU video, static screens, GIFs, transitions, effects, captions, and preview |
| Audio | `github.com/nsgo-dev/nsgo-stage/audio` | Pure-Go musical scores, built-in GeneralUser GS instruments, `audio/theory`, `audio/synth`, and mastering |
| Headless 3D | `github.com/nsgo-dev/nsgo-stage/stage3d` | Optional headless 3D scenes, procedural assets, models, and cutscenes via [Kiln](https://github.com/nsgo-dev/kiln-app) |

All sound lives in `audio`: music, sound effects, and recorded clips are written on `audio.Track`s and rendered into one `*audio.Sound`, which `motion.Composition.Sound` accepts. `motion` imports `audio`, never the other way around.

## Core principles

- **Deterministic frames and bars.** Every frame depends only on its `motion.Frame`, and every bar depends only on its `audio.Bar`. Never read `time.Now`, global randomness, or load files inside `Draw` or `Compose`.
- **Pure-Go audio.** `audio` renders WAV and in-memory `*audio.Sound` in pure Go with no cgo; FFmpeg is needed only to decode audio files or encode AAC and MP3.
- **Same code for stills and video.** Render a single PNG/JPEG screen, a key-frame still, a GIF, an image sequence, a video file, or an interactive NSGo `Player` preview from the same `motion.Composition`.

## Where to start

1. [Get started](getting-started.md): install the modules, set up FFmpeg, and render your first video with music.
2. [Video and motion](video.md): `Composition`, `Frame` timing, scenes and transitions, effects, shaders, captions, and outputs.
3. [Audio and music](audio.md): tracks, GeneralUser GS instruments, `audio/theory`, `audio/synth`, mastering, and seamless loops.
4. [Headless 3D](stage3d.md): composite Kiln 3D scenes, models, and cutscenes over 2D motion graphics.
5. [Coding agent skill](agent-skill.md): teach coding agents NSGo Stage with `bunx skills add nsgo-dev/nsgo-stage`.
6. [Examples](examples.md): run and study the eight example programs in the repository.

The Go package references list every exported type and function: [motion](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion), [audio](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/audio), and [stage3d](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/stage3d).
