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

```sh
go get github.com/nsgo-dev/nsgo-stage/motion
go get github.com/nsgo-dev/nsgo-stage/audio
```

`motion` renders video through NSGo's windowless canvas on macOS, Windows or Linux. It encodes video files with [nsgo-media](https://github.com/nsgo-dev/nsgo-media)'s FFmpeg libraries: `nsgo build` ships them, and during development they load from `NSGO_MEDIA_FFMPEG` or Homebrew (`brew install ffmpeg`). `audio` is pure Go and needs FFmpeg only to read audio files or write AAC or MP3.

## Video

A `motion.Composition` draws each frame from its `Frame`, then renders to a video, an image sequence, a GIF, a still or a preview window. `Scale` is pixels per point, so this 1920×1080 video draws in 960×540 points.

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

Scenes join with transitions, and frames can show video clips, captions, shapes, noise and motion blur; see the [package reference](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion). Never read `time.Now` in a frame, and load images, fonts and clips before rendering: a frame may be drawn several times and must come out the same.

## Audio

An `audio.Composition` writes each bar of music into a `Sheet` from its `Bar`, played by built-in [GeneralUser GS](https://www.schristiancollins.com/generaluser) instruments, an SF2 file or synthesizers of your own.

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

`audio.Render` returns the piece as a `Sound` that a video takes as its `Sound` track; all sound, effects and recordings included, is written with `audio`. See the [package reference](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/audio) for music theory, sound effects, seamless loops and synthesis.

## Make your own video

Give an Agent this prompt, with your subject in place of the brackets. It follows how [examples/launch](examples/launch) is written.

```text
Make a [length, size] video about [subject] with NSGo Stage (github.com/nsgo-dev/nsgo-stage), modeled on examples/launch.
- Video: a motion.Composition whose Draw plays a motion.Series of scenes joined by a Transition. Each scene draws only from its Frame, animated with Interpolate and Spring, from one palette and one type scale.
- Music: an audio.Composition with a few audio.Tracks of instruments. Pick its tempo so each scene change falls on a bar line, write chords and melody as note names read by audio/theory, and shape sections, dynamics and drums in Compose.
- Join them: render the music with audio.Render, cut to the video's length with Duration and FadeOut, set it as Composition.Sound and write an MP4 with motion.Video to dist/.
- Keep every frame and bar deterministic: no time.Now, seeded noise and random numbers, images and fonts loaded before rendering. Wrap unchanging drawings in Frame.Picture.
- Check key frames with motion.Still before rendering the whole video.
```

## Examples

From `examples`, each renders into `dist/`:

- `go run ./hello`: a title card with a chord swelling under it.
- `go run ./rain`: a piano piece in [sections](examples/rain/main.go) for a video.
- `go run ./launch`: NSGo Stage's launch film, [six scenes](examples/launch/scenes.go) over a [soundtrack](examples/launch/music.go) of eight instruments, in each language of its [NSGo catalogs](examples/launch/locales).

## Development

A `go.work` joins the `motion`, `audio` and `examples` modules, so from the repository root:

```sh
go build ./motion/... ./audio/... ./examples/...
go test ./motion/... ./audio/... ./examples/...
go vet ./motion/... ./audio/... ./examples/...
```

Video tests render frames without a window and need macOS, Windows or Linux. Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing code and [AGENTS.md](AGENTS.md) before working with an Agent.

## License

Apache License, Version 2.0, see [LICENSE](LICENSE). The built-in SoundFont is GeneralUser GS by S. Christian Collins, free for any music, private or commercial, under [its own license](audio/internal/gm/LICENSE.txt).
