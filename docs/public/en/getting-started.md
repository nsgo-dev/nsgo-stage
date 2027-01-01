---
title: Get started
description: Install NSGo Stage modules, configure FFmpeg, and render your first video with music.
group: Get started
order: 10
---

Add the modules you need to your Go project. NSGo Stage has no release yet. It follows the `main` branches of NSGo and the modules around it, so get it from `main` too:

```sh
go get github.com/nsgo-dev/nsgo-stage/motion@main github.com/nsgo-dev/nsgo-stage/audio@main
go get github.com/nsgo-dev/nsgo-stage/stage3d@main # optional: headless 3D via Kiln
```

## Check platform and FFmpeg requirements

Video rasterization uses NSGo's windowless canvas player on macOS, Windows, and Linux with desktop graphics libraries. Frames composite on the GPU, or in software where there is none or its memory is full, which can take seconds a frame; `motion.ProgressBar` and `motion.Progress.Software` count those frames. FFmpeg shared libraries are loaded through [nsgo-media](https://github.com/nsgo-dev/nsgo-media) only for video and compressed audio:

| Output or input | Requires FFmpeg |
| --- | --- |
| `motion.Image`, `motion.Images`, `motion.Still`, `motion.GIF` | No |
| `audio.Render`, `audio.Audio` (`.wav`) | No |
| `motion.Video` (`.mp4`, `.mov`, `.webm`), `motion.OpenFootage` | Yes |
| `audio.OpenSound`, `audio.Audio` (`.m4a`, `.aac`, `.mp3`) | Yes |

In NSGo apps, `nsgo build` bundles FFmpeg automatically. For standalone Go programs during development:

- On macOS, run `brew install ffmpeg`; `nsgo-media` finds Homebrew's libraries automatically.
- On any platform or custom location, set `NSGO_MEDIA_FFMPEG` to the directory holding the FFmpeg shared libraries:

```sh
export NSGO_MEDIA_FFMPEG=/path/to/ffmpeg/lib
```

## Render a video with music

Compose a four-bar piano progression at 120 BPM (8 seconds) in `audio`, then render a 30 FPS portrait MP4 in `motion` with that soundtrack:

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

	// 2. Cut and render the video: a drawing and its music.
	film := motion.Timeline{
		Width:      1080,
		Height:     1512,
		FPS:        30,
		Duration:   8 * time.Second,
		Scale:      2, // Draw in 540x756 points
		Background: core.RGB(0x101418),
		MotionBlur: motion.MotionBlur{Samples: 2},
		Tracks: []motion.Track{
			{Clips: []motion.Clip{{Source: motion.Draw(title)}}},
			{Clips: []motion.Clip{{Source: motion.Sound(sound)}}},
		},
	}

	if err := os.MkdirAll("dist", 0o755); err != nil {
		log.Fatal(err)
	}
	if err := motion.Video(ctx, film, "dist/out.mp4", motion.Options{
		Progress: motion.ProgressBar(os.Stdout),
	}); err != nil {
		log.Fatal(err)
	}
}

func title(d *core.Drawing, f motion.Frame) {
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	s := float32(f.Spring(core.SpringConfig{Damping: 12}))
	d.SetAlpha(min(s, 1)).
		SetTextAlign(core.TextAlignCenter).
		SetFillColor(core.RGB(0xffffff)).
		FillText("Hello Stage", w/2, h/2+40*(1-s), core.Font{Size: 56, Weight: core.FontWeightBold})
}
```

Run it from your module root:

```sh
go run .
```

`Width` and `Height` are output pixels; `Scale` is pixels per point (`0` means `1`). With `Scale: 2`, draw in `f.Size` (`540×756` points).

## Render a static screen or key frame

Call `motion.Image` to export a poster, cover, social card, or a single video frame without FFmpeg:

```go
film := motion.Timeline{
	Width:      1200,
	Height:     630,
	Scale:      2, // Draw in 600x315 points
	Background: core.RGB(0x101418),
	Tracks: []motion.Track{{Clips: []motion.Clip{{Source: motion.Draw(func(d *core.Drawing, f motion.Frame) {
		w, h := float32(f.Size.Width), float32(f.Size.Height)
		d.SetTextAlign(core.TextAlignCenter).
			SetFillColor(core.RGB(0xffffff)).
			FillText("NSGo Stage", w/2, h/2, core.Font{Size: 48, Weight: core.FontWeightBold})
	})}}}},
}
if err := motion.Image(context.Background(), film, "dist/card.png", motion.Options{}); err != nil {
	log.Fatal(err)
}
```

- `motion.Image` gives a timeline without a length one frame, picks PNG or JPEG from the path extension, creates parent directories, and writes atomically.
- Set `motion.Options{From: frameIndex}` to inspect any frame of a multi-frame video before encoding the whole file.

## Next steps

- Learn the `motion` API in [Video and motion](video.md).
- Explore instruments, theory, and synthesis in [Audio and music](audio.md).
- Composite 3D scenes with [Headless 3D](stage3d.md).
