---
title: Get started
description: Install NSGo Stage modules, configure FFmpeg, and render your first video with music.
group: Get started
order: 10
---

Install the modules you need in your Go module:

```sh
go get github.com/nsgo-dev/nsgo-stage/motion
go get github.com/nsgo-dev/nsgo-stage/audio
go get github.com/nsgo-dev/nsgo-stage/stage3d # optional: headless 3D via Kiln
```

## Platform and FFmpeg requirements

- **Video rasterization (`motion`)** uses NSGo's windowless canvas player and runs on macOS, Windows, and Linux with desktop graphics libraries.
- **Video and compressed audio encoding** uses [nsgo-media](https://github.com/nsgo-dev/nsgo-media)'s FFmpeg shared libraries. They are required for `motion.Video` (`.mp4`, `.mov`, `.webm`), `motion.OpenClip`, `audio.OpenSound`, and writing `.m4a`/`.aac`/`.mp3`.
- **No FFmpeg needed** for pure-Go WAV (`audio.Audio` to `.wav`), `audio.Render`, single PNG/JPEG screens (`motion.Image`), image sequences (`motion.Images`), in-memory stills (`motion.Still`), and animated GIFs (`motion.GIF`).

When building an NSGo app, `nsgo build` bundles the FFmpeg libraries automatically. During development or when running standalone Go programs:

- **macOS:** install FFmpeg via Homebrew (`brew install ffmpeg`); `nsgo-media` locates Homebrew's libraries automatically.
- **Any platform / custom path:** point `NSGO_MEDIA_FFMPEG` to the directory containing the FFmpeg shared libraries.

```sh
export NSGO_MEDIA_FFMPEG=/path/to/ffmpeg/lib
```

## Render your first video with music

This program composes a four-bar piano progression at 120 BPM (8 seconds) in `audio`, then renders a 30 FPS portrait MP4 in `motion` with the soundtrack attached:

```go
package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	ctx := context.Background()

	// 1. Compose and render audio (120 BPM in 4/4 = 2 s per bar, 4 bars = 8 s).
	key, _ := theory.NewScale("D", theory.ScaleMajor)
	piano := &audio.Track{
		Name:       "piano",
		Instrument: audio.Piano,
		Reverb:     0.35,
		Humanize:   audio.Humanize{Timing: 0.012, Velocity: 0.04, Lead: 0.02},
	}
	chords := theory.VoiceLeadProgression([]theory.Chord{
		key.DiatonicChord(0, 3, false),
		key.DiatonicChord(4, 3, false),
		key.DiatonicChord(5, 3, true),
		key.DiatonicChord(3, 3, true),
	}, theory.Note("D3"), theory.Note("A4"))

	sound, err := audio.Render(ctx, audio.Composition{
		Tempo:    120,
		Bars:     4,
		Duration: 8 * time.Second,
		FadeOut:  800 * time.Millisecond,
		Tracks:   []*audio.Track{piano},
		Seed:     1,
		Phrasing: audio.Phrasing{Rubato: 0.04, Swell: 0.1},
		Compose: func(s *audio.Sheet, b audio.Bar) {
			s.Accompany(piano, 0, b.Beats, chords[b.Index%len(chords)], audio.Pattern{
				Style:    audio.Broken,
				Velocity: 0.65,
				Pedal:    true,
			})
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	// 2. Compose and render video (30 FPS * 8 s = 240 frames).
	comp := motion.Composition{
		Width:      1080,
		Height:     1512,
		FPS:        30,
		Frames:     240,
		Scale:      2, // Draw in 540x756 points
		Background: core.RGB(0x101418),
		MotionBlur: motion.MotionBlur{Samples: 2},
		Sound:      sound,
		Draw: func(d *core.Drawing, f motion.Frame) {
			w, h := float32(f.Size.Width), float32(f.Size.Height)
			s := float32(f.Spring(core.SpringConfig{Damping: 12}))
			d.SetAlpha(min(s, 1)).
				SetTextAlign(core.TextAlignCenter).
				SetFillColor(core.RGB(0xffffff)).
				FillText("Hello Stage", w/2, h/2+40*(1-s), core.Font{Size: 56, Weight: core.FontWeightBold})
		},
	}

	if err := os.MkdirAll("dist", 0o755); err != nil {
		log.Fatal(err)
	}
	if err := motion.Video(ctx, comp, "dist/out.mp4", motion.Options{
		Progress: motion.ProgressBar(os.Stdout),
	}); err != nil {
		log.Fatal(err)
	}
}
```

Run it:

```sh
go run .
```

`Width` and `Height` are output pixels while `Scale` is pixels per point (`0` means `1`). With `Width: 1080, Height: 1512, Scale: 2`, all drawing coordinates use `f.Size` (`540×756` points).

## Render a single static screen or key frame

To render a poster, cover, social card, or inspect a single frame of a video without FFmpeg, call `motion.Image`:

```go
comp := motion.Composition{
	Width:      1200,
	Height:     630,
	Scale:      2, // Draw in 600x315 points
	Background: core.RGB(0x101418),
	Draw: func(d *core.Drawing, f motion.Frame) {
		w, h := float32(f.Size.Width), float32(f.Size.Height)
		d.SetTextAlign(core.TextAlignCenter).
			SetFillColor(core.RGB(0xffffff)).
			FillText("NSGo Stage", w/2, h/2, core.Font{Size: 48, Weight: core.FontWeightBold})
	},
}
if err := motion.Image(context.Background(), comp, "dist/card.png", motion.Options{}); err != nil {
	log.Fatal(err)
}
```

- `motion.Image` treats a zero `Composition.Frames` as `1`, picks PNG or JPEG from the file extension, creates parent directories, and writes atomically.
- Pass `motion.Options{From: frameIndex}` to export any frame of a multi-frame video for quick visual inspection before running a full encode.

## Next steps

- Learn the full `motion` API in [Video and motion](video.md).
- Explore instruments, music theory, and synthesis in [Audio and music](audio.md).
- Add headless 3D assets with [Headless 3D](stage3d.md).
