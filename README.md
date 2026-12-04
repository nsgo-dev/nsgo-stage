<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/banner/en-dark.webp">
    <img src=".github/banner/en-light.webp" alt="NSGo Stage: videos and their music, written in Go" width="100%">
  </picture>
</p>

<p align="center">
  <strong>English</strong> |
  <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion"><img alt="Go Reference" src="https://pkg.go.dev/badge/github.com/nsgo-dev/nsgo-stage/motion.svg"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

<p align="center">
  <a href="https://github.com/oneo-me"><img alt="GitHub" src="https://img.shields.io/badge/GitHub-oneo--me-181717?logo=github&logoColor=white"></a>
  <a href="https://oneo.me"><img alt="Blog" src="https://img.shields.io/badge/Blog-oneo.me-0969da"></a>
  <a href="https://x.com/oneo666"><img alt="X" src="https://img.shields.io/badge/X-%40oneo666-000000?logo=x&logoColor=white"></a>
  <a href="https://github.com/sponsors/oneo-me"><img alt="GitHub Sponsors" src="https://img.shields.io/badge/GitHub%20Sponsors-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  Videos and their sound made in Go with <a href="https://github.com/nsgo-dev/nsgo">NSGo</a>: a video draws each frame from its time, and a piece of music writes each bar from its place, both rendered without a window.
</p>

## Install

The repository holds two Go modules: `motion` for video and `audio` for music and sound. Each is installed on its own.

```sh
go get github.com/nsgo-dev/nsgo-stage/motion
go get github.com/nsgo-dev/nsgo-stage/audio
```

Rendering video needs NSGo's windowless canvas player: macOS, Windows or Linux. Video files are encoded through [nsgo-media](https://github.com/nsgo-dev/nsgo-media)'s FFmpeg libraries, which `nsgo build` ships with an app; during development, it loads FFmpeg 9 from `NSGO_MEDIA_FFMPEG` or Homebrew (`brew install ffmpeg`). Audio is rendered in pure Go and needs FFmpeg only to read audio files or write AAC or MP3.

## Video

A `Composition` is the video: its size in pixels, `FPS`, length in `Frames`, and `Draw`, which draws one frame into a `core.Drawing`. `Scale` is pixels per point, so a 1920×1080 video at scale 2 draws in 960×540 points.

```go
package main

import (
	"context"
	"log"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo-stage/motion"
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
- `Composition.Sound` is the video's sound track, an `audio.Sound`: all sound, music, effects and recordings alike, is written with `audio`. `Sound.Waveform` and `Sound.Spectrum` at a frame's `Time` draw it.
- `Series` plays scenes one after another, neighbors overlapping through a `Transition`: `Fade`, `Slide`, `Wipe`, `Zoom`, `ClockWipe` or your own `Presentation`, timed by `LinearTiming` or `SpringTiming`. Its `Frames` and `Draw` fill a `Composition`'s.
- `Frame.Clip` draws a video file opened with `OpenClip` as it shows at the frame; `audio.OpenSound` reads its sound for a `Sheet` to play.
- Text is measured, aligned and wrapped by the platform's text engine, as in an NSGo canvas: `FillTextBox` wraps a paragraph at a width. `RegisterFont` adds a font file's families before rendering.
- `RectPath`, `CirclePath`, `EllipsePath`, `TrianglePath`, `PolygonPath`, `StarPath` and `PiePath` make shapes with rounded corners as `core.Path`s to fill or stroke.
- NSGo's `Path.Trim` draws a path on and `PointAt` and `TangentAt` move along it; `InterpolatePath` morphs one path into another.
- `NewNoise` gives 2D, 3D and 4D simplex noise from a seed, and `Random` and `Frame.Rand` seeded random numbers, so frames stay reproducible.
- `ParseSRT` and `ParseVTT` read subtitle files into `Caption`s, and a speech-to-text tool's word timings are `Caption`s too.
- `PagesByCount`, `PagesByDuration` and `PagesByWidth` group words into pages, and `CaptionAt`, `PageAt` and `Page.WordAt` find what shows at a frame's time, such as the word to highlight.
- `MotionBlur` averages several samples of each frame, as a camera's shutter does.
- `Frame.Picture` rasterizes what stays the same, such as a backdrop or a card with its shadow, once, and composites it on the GPU as it moves, scales, fades or takes a tint, so renders run many times faster.
- `NewPlayer` previews a composition in an NSGo window.

Draw everything a frame shows from its `Frame`: never read `time.Now`, and load images, fonts and clips before rendering. A frame may be drawn several times, and must come out the same each time.

## Audio

A piece of music, an audio `Composition`, is written as a video is: its `Tempo`, `Meter`, length in `Bars`, the `Tracks` that play it, and `Compose`, which writes one bar into a `Sheet` from a `Bar`.

```go
package main

import (
	"context"
	"log"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
)

func main() {
	key, _ := theory.NewScale("A", theory.ScaleNaturalMinor)
	piano := &audio.Track{Instrument: audio.Piano, Reverb: 0.4}
	song := audio.Composition{
		Tempo: 80, Bars: 8, Loop: true,
		Tracks: []*audio.Track{piano},
		Compose: func(s *audio.Sheet, b audio.Bar) {
			chord := key.DiatonicChord([]int{0, 5, 2, 6}[b.Index%4], 3, false)
			s.Accompany(piano, 0, b.Beats, chord, audio.Pattern{Style: audio.Broken, Pedal: true})
			r := b.Rand(1)
			s.Melody(piano, 0, audio.Tone(1.5, key.Degree(2+r.IntN(5), 5)), audio.Tone(2.5, key.Degree(r.IntN(5), 5)))
		},
	}
	if err := audio.Audio(context.Background(), song, "dist/song.wav", audio.Options{}); err != nil {
		log.Fatal(err)
	}
}
```

- `Bar` holds the bar's `Index` and `Progress`; `Interpolate` shapes dynamics across bars, `Sequence`, `Shift` and `Loop` give sections their own bars, and `Rand` seeded random numbers.
- `Sheet` writes `Note`, `Chord`, `Melody` of `Tone` and `Rest` steps, `Pedal`, `Tempo` changes and `Accompany`, which plays a chord as `Block`, `Alberti`, `Broken`, `Arpeggio` or `SustainedBass` piano.
- `theory` names notes, scales and modes, chord symbols, Roman-numeral and preset progressions, and voice-leads chords.
- A `Track` sets its instrument, volume, pan, reverb and `Humanize`.
- Instruments play recorded samples from the built-in General MIDI SoundFont, [GeneralUser GS](https://www.schristiancollins.com/generaluser) by S. Christian Collins: every General MIDI program, such as `Piano`, `Strings`, `Flute` or `Harp`, and the `Drums` kit with `Kick`, `Snare` and the rest.
- `Composition.SoundFont` plays an SF2 file of your own loaded with `OpenSoundFont`.
- Package `synth` synthesizes instruments instead: models of real ones to change a field of, `Stack` to layer instruments, and oscillators, envelopes, filters, noise, strings and resonators to build an `Instrument.Synth` of your own.
- `Loop` renders a seamless loop for games, with what rings past the end wrapped over its start; `Duration` cuts an exact length for a video, and `FadeIn`, `FadeOut` and `Tail` shape the ends.
- `Sheet.Play` plays a `Sound` on a track from a beat: an effect made with `SoundOf`, or a file or a video's sound read by `OpenSound`.
- `Render` returns the piece as a `Sound`, which a `motion.Composition` takes as its sound track; `Audio` and `WriteSound` write WAV, or AAC or MP3 through nsgo-media.

As a frame depends only on its `Frame`, a bar depends only on its `Bar`, so the same composition always sounds the same.

## Examples

From `examples`, each renders into `dist/`:

- `go run ./hello`: a title card with a chord swelling under it.
- `go run ./rain`: a piano piece in [sections](examples/rain/main.go) for a video.
- `go run ./launch`: NSGo Stage's launch film, [six scenes](examples/launch/scenes.go) in portrait over a [soundtrack](examples/launch/music.go) of eight instruments, one file for each language of its [NSGo catalogs](examples/launch/locales).

## Development

A `go.work` joins the `motion`, `audio` and `examples` modules, so from the repository root:

```sh
go build ./motion/... ./audio/... ./examples/...
go test ./motion/... ./audio/... ./examples/...
go vet ./motion/... ./audio/... ./examples/...
```

Video tests render frames without a window and need macOS, Windows or Linux. Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing code and [AGENTS.md](AGENTS.md) before working with an Agent.

## License

Apache License, Version 2.0, see [LICENSE](LICENSE). The built-in SoundFont is GeneralUser GS, free for any music, private or commercial, under [its own license](audio/internal/gm/LICENSE.txt).
