<h1 align="center">NSGo Motion</h1>

<p align="center">
  <strong>English</strong> |
  <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/oneo-me/nsgo-motion/motion"><img alt="Go Reference" src="https://pkg.go.dev/badge/github.com/oneo-me/nsgo-motion/motion.svg"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

<p align="center">
  <a href="https://github.com/oneo-me"><img alt="GitHub" src="https://img.shields.io/badge/GitHub-oneo--me-181717?logo=github&logoColor=white"></a>
  <a href="https://oneo.me"><img alt="Blog" src="https://img.shields.io/badge/Blog-oneo.me-0969da"></a>
  <a href="https://x.com/oneo666"><img alt="X" src="https://img.shields.io/badge/X-%40oneo666-000000?logo=x&logoColor=white"></a>
  <a href="https://github.com/sponsors/oneo-me"><img alt="GitHub Sponsors" src="https://img.shields.io/badge/GitHub%20Sponsors-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  Videos and music made in Go with <a href="https://github.com/nsgo-dev/nsgo">NSGo</a>: a video draws each frame from its time, and a piece of music writes each bar from its place, both rendered without a window.
</p>

## Install

The repository holds two Go modules: `motion` for video and `music` for music. Each is installed on its own.

```sh
go get github.com/oneo-me/nsgo-motion/motion
go get github.com/oneo-me/nsgo-motion/music
```

Rendering video needs NSGo's windowless canvas player: macOS, Windows or Linux. Video files are encoded through [nsgo-media](https://github.com/nsgo-dev/nsgo-media)'s FFmpeg libraries, which `nsgo build` ships with an app; during development, it loads FFmpeg 9 from `NSGO_MEDIA_FFMPEG` or Homebrew (`brew install ffmpeg`). Music is synthesized in pure Go and needs FFmpeg only to read audio files or write AAC or MP3.

## Video

A `Composition` is the video: its size in pixels, `FPS`, length in `Frames`, and `Draw`, which draws one frame into a `core.Drawing`. `Scale` is pixels per point, so a 1920×1080 video at scale 2 draws in 960×540 points.

```go
package main

import (
	"context"
	"log"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/oneo-me/nsgo-motion/motion"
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
- `GIF` writes a looping GIF with a palette, without FFmpeg.
- `Options.Progress` reports each frame's `Elapsed` and estimated `Remaining` time, and `ProgressBar` draws a render's progress as a bar on a terminal or as a line at most every 100ms in a log.
- `Composition.Sound` is the video's sound track, a `music.Sound`: all sound, music, effects and recordings alike, is written with `music`. `Sound.Waveform` and `Sound.Spectrum` at a frame's `Time` draw it.
- `Series` plays scenes one after another, neighbors overlapping through a `Transition`: `Fade`, `Slide`, `Wipe`, `Zoom`, `ClockWipe` or your own `Presentation`, timed by `LinearTiming` or `SpringTiming`. Its `Frames` and `Draw` fill a `Composition`'s.
- `Frame.Clip` draws a video file opened with `OpenClip` as it shows at the frame; `music.OpenSound` reads its sound for a `Sheet` to play.
- Text is measured, aligned and wrapped by the platform's text engine, as in an NSGo canvas: `FillTextBox` wraps a paragraph at a width. `RegisterFont` adds a font file's families before rendering.
- `RectPath`, `CirclePath`, `EllipsePath`, `TrianglePath`, `PolygonPath`, `StarPath` and `PiePath` make shapes with rounded corners as `core.Path`s to fill or stroke.
- NSGo's `Path.Trim` draws a path on and `PointAt` and `TangentAt` move along it; `InterpolatePath` morphs one path into another.
- `NewNoise` gives 2D, 3D and 4D simplex noise from a seed, and `Random` and `Frame.Rand` seeded random numbers, so frames stay reproducible.
- `ParseSRT` and `ParseVTT` read subtitle files into `Caption`s, and a speech-to-text tool's word timings are `Caption`s too.
- `PagesByCount`, `PagesByDuration` and `PagesByWidth` group words into pages, and `CaptionAt`, `PageAt` and `Page.WordAt` find what shows at a frame's time, such as the word to highlight.
- `MotionBlur` averages several samples of each frame, as a camera's shutter does.
- `NewPlayer` previews a composition in an NSGo window.

Draw everything a frame shows from its `Frame`: never read `time.Now`, and load images, fonts and clips before rendering. A frame may be drawn several times, and must come out the same each time.

## Music

A music `Composition` is written as a video is: its `Tempo`, `Meter`, length in `Bars`, the `Tracks` that play it, and `Compose`, which writes one bar into a `Sheet` from a `Bar`.

```go
package main

import (
	"context"
	"log"

	"github.com/oneo-me/nsgo-motion/music"
	"github.com/oneo-me/nsgo-motion/music/theory"
)

func main() {
	key, _ := theory.NewScale("A", theory.ScaleNaturalMinor)
	piano := &music.Track{Instrument: music.Piano, Reverb: 0.4}
	song := music.Composition{
		Tempo: 80, Bars: 8, Loop: true,
		Tracks: []*music.Track{piano},
		Compose: func(s *music.Sheet, b music.Bar) {
			chord := key.DiatonicChord([]int{0, 5, 2, 6}[b.Index%4], 3, false)
			s.Accompany(piano, 0, b.Beats, chord, music.Pattern{Style: music.Broken, Pedal: true})
			r := b.Rand(1)
			s.Melody(piano, 0, music.Tone(1.5, key.Degree(2+r.IntN(5), 5)), music.Tone(2.5, key.Degree(r.IntN(5), 5)))
		},
	}
	if err := music.Audio(context.Background(), song, "dist/song.wav", music.Options{}); err != nil {
		log.Fatal(err)
	}
}
```

- `Bar` holds the bar's `Index` and `Progress`; `Interpolate` shapes dynamics across bars, `Sequence`, `Shift` and `Loop` give sections their own bars, and `Rand` seeded random numbers.
- `Sheet` writes `Note`, `Chord`, `Melody` of `Tone` and `Rest` steps, `Pedal`, `Tempo` changes and `Accompany`, which plays a chord as `Block`, `Alberti`, `Broken`, `Arpeggio` or `SustainedBass` piano.
- `theory` names notes, scales and modes, chord symbols, Roman-numeral and preset progressions, and voice-leads chords.
- A `Track` sets its instrument, volume, pan, reverb and `Humanize`. Built-in voices play `Piano`, `ElectricPiano`, `Pad`, `Bass` and `Bell`; `OpenSoundFont` loads an SF2 file whose presets play instead.
- `Loop` renders a seamless loop for games, with what rings past the end wrapped over its start; `Duration` cuts an exact length for a video, and `FadeIn`, `FadeOut` and `Tail` shape the ends.
- `Sheet.Play` plays a `Sound` on a track from a beat: an effect made with `SoundOf`, or a file or a video's sound read by `OpenSound`.
- `Render` returns the piece as a `Sound`, which a `motion.Composition` takes as its sound track; `Audio` and `WriteSound` write WAV, or AAC or MP3 through nsgo-media.

As a frame depends only on its `Frame`, a bar depends only on its `Bar`, so the same composition always sounds the same.

## Examples

From `examples`, each renders into `dist/`:

- `go run ./hello`: a title card with a chord swelling under it.
- `go run ./showcase`: [three scenes](examples/showcase/main.go) joined by transitions, over the waveform of their music.
- `go run ./reel`: a thirty-second reel with a waveform ring, its soundtrack written bar by bar with a kick played from samples.
- `go run ./harbor`: a seamless piano loop for a game.
- `go run ./rain`: a piano piece in [sections](examples/rain/main.go) for a video.

## Development

A `go.work` joins the `motion`, `music` and `examples` modules, so from the repository root:

```sh
go build ./motion/... ./music/... ./examples/...
go test ./motion/... ./music/... ./examples/...
go vet ./motion/... ./music/... ./examples/...
```

Video tests render frames without a window and need macOS, Windows or Linux. Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing code and [AGENTS.md](AGENTS.md) before working with an Agent.

## License

Apache License, Version 2.0, see [LICENSE](LICENSE).
