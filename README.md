<h1 align="center">NSGo Motion</h1>

<p align="center">
  <strong>English</strong> |
  <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/oneo-me/nsgo-motion"><img alt="Go Reference" src="https://pkg.go.dev/badge/github.com/oneo-me/nsgo-motion.svg"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

<p align="center">
  <a href="https://github.com/oneo-me"><img alt="GitHub" src="https://img.shields.io/badge/GitHub-oneo--me-181717?logo=github&logoColor=white"></a>
  <a href="https://oneo.me"><img alt="Blog" src="https://img.shields.io/badge/Blog-oneo.me-0969da"></a>
  <a href="https://x.com/oneo666"><img alt="X" src="https://img.shields.io/badge/X-%40oneo666-000000?logo=x&logoColor=white"></a>
  <a href="https://github.com/sponsors/oneo-me"><img alt="GitHub Sponsors" src="https://img.shields.io/badge/GitHub%20Sponsors-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  Videos made in Go with <a href="https://github.com/nsgo-dev/nsgo">NSGo</a>: each frame of a composition is drawn from its time, rendered without a window, and encoded to a video or an image sequence.
</p>

## Install

```sh
go get github.com/oneo-me/nsgo-motion
```

Rendering needs NSGo's windowless canvas player: macOS, Windows or Linux. Video files are encoded through [nsgo-media](https://github.com/nsgo-dev/nsgo-media)'s FFmpeg libraries, which `nsgo build` ships with an app; during development, it loads FFmpeg 9 from `NSGO_MEDIA_FFMPEG` or Homebrew (`brew install ffmpeg`).

## Usage

A `Composition` is the video: its size in pixels, `FPS`, length in `Frames`, and `Draw`, which draws one frame into a `core.Drawing`. `Scale` is pixels per point, so a 1920×1080 video at scale 2 draws in 960×540 points.

```go
package main

import (
	"context"
	"log"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/oneo-me/nsgo-motion"
)

func main() {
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
	if err := motion.Images(context.Background(), comp, "frames/%04d.png", motion.Options{}); err != nil {
		log.Fatal(err)
	}
}
```

- `Frame` holds the frame's `Index`, `Time` and `Progress`. `Interpolate`, `InterpolateColor` and `Spring` animate from it, and `Sequence`, `Shift` and `Loop` give clips their own time.
- `Video` writes MP4, MOV or WebM in H.264, HEVC, ProRes, ProRes 4444 or VP9. `Images` writes PNG or JPEG sequences, `Still` returns one frame and `Frames` hands each frame to your own encoder.
- `GIF` writes a looping GIF with a palette, without FFmpeg. `Audio` writes the mixed sound track alone as WAV, or as AAC or MP3 through nsgo-media.
- `Options.Progress` reports each frame's `Elapsed` and estimated `Remaining` time, and `ProgressBar` draws a render's progress as a bar on a terminal or as a line at most every 100ms in a log.
- `Frame.Audio` plays a sound, from `OpenSound` or `SoundOf`, during a frame; the sounds are mixed into the video's sound track.
- `AudioOptions` trim it, set its rate and animate its volume with `VolumeAt`, and `Sound.Waveform` and `Sound.Spectrum` give its data around a frame for visualizations.
- `Series` plays scenes one after another, neighbors overlapping through a `Transition`: `Fade`, `Slide`, `Wipe`, `Zoom`, `ClockWipe` or your own `Presentation`, timed by `LinearTiming` or `SpringTiming`. Its `Frames` and `Draw` fill a `Composition`'s.
- `Frame.Clip` draws a video file opened with `OpenClip` as it shows at the frame, and plays its sound.
- Text is measured, aligned and wrapped by the platform's text engine, as in an NSGo canvas: `FillTextBox` wraps a paragraph at a width. `RegisterFont` adds a font file's families before rendering.
- `RectPath`, `CirclePath`, `EllipsePath`, `TrianglePath`, `PolygonPath`, `StarPath` and `PiePath` make shapes with rounded corners as `core.Path`s to fill or stroke. NSGo's `Path.Trim` draws a path on and `PointAt` and `TangentAt` move along it; `InterpolatePath` morphs one path into another.
- `NewNoise` gives 2D, 3D and 4D simplex noise from a seed, and `Random` and `Frame.Rand` seeded random numbers, so frames stay reproducible.
- `ParseSRT` and `ParseVTT` read subtitle files into `Caption`s, and a speech-to-text tool's word timings are `Caption`s too. `PagesByCount`, `PagesByDuration` and `PagesByWidth` group words into pages, and `CaptionAt`, `PageAt` and `Page.WordAt` find what shows at a frame's time, such as the word to highlight.
- `MotionBlur` averages several samples of each frame, as a camera's shutter does.
- `NewPlayer` previews a composition in an NSGo window.

Draw everything a frame shows from its `Frame`: never read `time.Now`, and load images, fonts and clips before rendering. A frame may be drawn several times, and must come out the same each time.

`go run ./examples/hello` renders a title card with sound into `dist/hello.mp4`, and `go run ./examples/showcase` joins [three scenes](examples/showcase/main.go) with transitions into `dist/showcase.mp4`. `go run ./examples/reel` renders a thirty-second reel with a waveform ring and its own soundtrack. `go tool nsgo dev examples/hello` renders an example again on each change.

## Development

```sh
go build ./...
go test ./...
go vet ./...
```

Tests render frames without a window and need macOS, Windows or Linux. Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing code and [AGENTS.md](AGENTS.md) before working with an Agent.

## License

Apache License, Version 2.0, see [LICENSE](LICENSE).
