---
title: Introduction
description: What NSGo Stage renders, how its three Go modules fit together, and where to start.
order: 1
---

NSGo Stage renders videos, static screens, and music in Go with [NSGo](https://nsgo.dev/), without opening a window. A video draws each frame from its time into a `core.Drawing`, and a piece of music writes each bar from its place into a `Sheet`:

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

NSGo Stage ships three Go modules so programs link only what they import:

| Module | Import | Purpose |
| --- | --- | --- |
| Motion | `github.com/nsgo-dev/nsgo-stage/motion` | Windowless 2D/GPU video, static screens, GIFs, transitions, effects, captions, and preview |
| Audio | `github.com/nsgo-dev/nsgo-stage/audio` | Pure-Go scores, built-in GeneralUser GS instruments, `audio/theory`, `audio/synth`, and mastering |
| Headless 3D | `github.com/nsgo-dev/nsgo-stage/stage3d` | Optional headless 3D scenes, procedural assets, models, and cutscenes via [Kiln](https://github.com/nsgo-dev/headless-kiln) |

All sound lives in `audio`. Render music, effects, and clips into one `*audio.Sound`, then pass it to `motion.Composition.Sound`.

## Core principles

- Keep every frame and bar deterministic: read time and randomness only from `motion.Frame` or `audio.Bar`, never from `time.Now` or global `rand`.
- Load fonts, images, video clips, audio files, SoundFonts, and 3D scenes before rendering starts.
- Render WAV and `*audio.Sound` in pure Go with no cgo; FFmpeg is needed only for video encoding, clip decoding, or AAC/MP3 audio.
- Reuse one `motion.Composition` across single PNG/JPEG screens, image sequences, GIFs, video files, and interactive NSGo `Player` previews.

## Where to start

1. [Get started](getting-started.md): install the modules, set up FFmpeg, and render your first video with music.
2. [Video and motion](video.md): draw deterministic frames, animate with springs and transitions, and export video or images.
3. [Audio and music](audio.md): compose tracks, use built-in instruments or `audio/synth`, and master or loop audio.
4. [Headless 3D](stage3d.md): composite Kiln 3D scenes, models, and cutscenes over 2D motion graphics.
5. [Coding agent skill](agent-skill.md): teach coding agents NSGo Stage with `bunx skills add nsgo-dev/nsgo-stage`.
6. [Examples](examples.md): run the eight example programs in the repository.

Every exported type and function is documented in the Go references for [motion](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion), [audio](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/audio), and [stage3d](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/stage3d).
