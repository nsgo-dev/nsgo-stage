<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/banner/en-dark.webp">
    <img src=".github/banner/en-light.webp" alt="NSGo Stage: videos, music, and 3D — written in Go" width="100%">
  </picture>
</p>

<p align="center">
  <strong>English</strong> |
  <a href="docs/readme/README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion"><img alt="Go Reference" src="https://pkg.go.dev/badge/github.com/nsgo-dev/nsgo-stage/motion.svg"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

<p align="center">
  <a href="https://nsgo.dev/stage/"><img alt="Website" src="https://img.shields.io/badge/Website-nsgo.dev%2Fstage-0969da"></a>
  <a href="https://nsgo.dev/sponsors/"><img alt="Sponsors" src="https://img.shields.io/badge/Sponsors-nsgo.dev-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  Videos and their sound made in Go with <a href="https://github.com/nsgo-dev/nsgo">NSGo</a>: a video draws each frame from its time, and a piece of music writes each bar from its place, both rendered without a window.
</p>

## Install

NSGo Stage has no release yet. It follows the `main` branches of NSGo and the modules around it, so get it from `main` too:

```sh
go get github.com/nsgo-dev/nsgo-stage/motion@main github.com/nsgo-dev/nsgo-stage/audio@main
go get github.com/nsgo-dev/nsgo-stage/stage3d@main # optional: headless 3D models & scenes via Kiln
```

`motion` renders video through NSGo's windowless canvas on macOS, Windows or Linux. It encodes video files with [nsgo-media](https://github.com/nsgo-dev/nsgo-media)'s FFmpeg libraries: `nsgo build` ships them, and during development they load from `NSGO_MEDIA_FFMPEG` or Homebrew (`brew install ffmpeg`). `audio` is pure Go and needs FFmpeg only to read audio files or write AAC or MP3.

## Video

A `motion.Timeline` is cut like a video in an editor: tracks of clips, each a source placed in time. A clip plays a drawing in Go, video footage, a photo, a sound or another timeline, trimmed, sped up or reversed, with its sound and the transition that joins it to the clip before. The timeline renders to a video, a single image, an image sequence, a GIF or a preview window. `Scale` is pixels per point, so this 1920×1080 video draws in 960×540 points.

```go
package main

import (
	"context"
	"log"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo-stage/motion"
)

func main() {
	fade := motion.Transition{Duration: 500 * time.Millisecond, Present: motion.Fade()}
	film := motion.Timeline{
		Width: 1920, Height: 1080, FPS: 30, Scale: 2,
		Background: core.RGB(0x101418),
		Tracks: []motion.Track{{Clips: motion.InOrder(
			motion.Clip{Source: title("Hello"), Duration: 2 * time.Second},
			motion.Clip{Source: title("Goodbye"), Duration: 2 * time.Second, Enter: fade, Exit: fade},
		)}},
	}
	if err := motion.Images(context.Background(), film, "frames/%04d.png", motion.Options{}); err != nil {
		log.Fatal(err)
	}
}

func title(text string) motion.Draw {
	return func(d *core.Drawing, f motion.Frame) {
		y := 270 + 80*(1-float32(f.Spring(core.SpringConfig{Damping: 12})))
		d.SetTextAlign(core.TextAlignCenter).
			SetFillColor(core.RGB(0xffffff)).
			FillText(text, 480, y, core.Font{Size: 64})
	}
}
```

Frames can show text animated by character, word or line, captions, shapes, noise, motion blur, backdrop blur, Liquid Glass, 3D transforms, and layers blurred, graded, lit, masked and blended as a whole or placed in depth before a camera; see the [package reference](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion). Never read `time.Now` in a frame, and load images, fonts and footage before rendering: a frame may be drawn several times and must come out the same.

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

`audio.Render` returns the piece as a `Sound`, which a clip plays on a timeline through `motion.Sound`; `audio.Mix` mixes the clips of all tracks. See the [package reference](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/audio) for music theory, sound effects, seamless loops and synthesis.

## Make your own video

Coding agents learn NSGo Stage from its skill, `bunx skills add nsgo-dev/nsgo-stage`. Open your project's workspace and give an Agent a prompt like this one:

```text
Use NSGo Stage (github.com/nsgo-dev/nsgo-stage) as the tool to make a promotional video for the project in this workspace, not for NSGo Stage: 5:7 portrait, about 30 seconds, in English and Chinese.
- Read this project first. Open on a cover that highlights what it is, show its main features in the middle, and end on its site.
- Write a light, upbeat soundtrack whose scene changes fall on its bar lines.
- Check a few key frames before rendering the whole video.
```

## Examples

From `examples`, each renders into `dist/`:

- `go run ./hello`: a title card whose letters rise one after another over a swelling chord.
- `go run ./cut`: an [edit](examples/cut/main.go) of one shot at normal speed, in slow motion, frozen and rewound, with a picture in picture, captions and music on tracks of their own.
- `go run ./layers`: a title blurring into focus, waves seen through letters, and cards uncovered by a soft edge, each a [layer](examples/layers/main.go).
- `go run ./grade`: a landscape before and after a warm film look, turning into night, by [grades](examples/grade/main.go) of a layer.
- `go run ./camera`: a slow push-in under the sea whose focus goes from a fish to a jellyfish, by a [camera](examples/camera/main.go) and layers in depth.
- `go run ./rain`: a piano piece in [sections](examples/rain/main.go) for a video.
- `go run ./lanterns`: a [chamber piece](examples/lanterns/main.go) for piano, harp, cello and strings, phrased as players would and slowing into its coda.
- `go run ./heartbreak`: a four-part [heartbreak piece](examples/heartbreak/main.go) in D minor for piano, cello, viola, violin and slow strings, rising from sparse solitude to a full-ensemble climax before fading out.
- `go run ./kites`: a [bright, bouncing piece](examples/kites/main.go) for piano and a small band that grows each time the tune comes round, at a steady tempo.
- `go run ./neon`: an [electronic dance piece](examples/neon/main.go) on [synthesizers built from `audio/synth`'s parts](examples/neon/synths.go) and the dance drum kit, from intro and build to two drops.
- `go run ./model3d`: a headless 3D scene rendered via `stage3d` and [Kiln](https://github.com/nsgo-dev/headless-kiln), composited with a transparent background over a gradient and Liquid Glass card.
- `go run ./launch`: NSGo Stage's launch film, [seven scenes](examples/launch/scenes.go) over a [soundtrack](examples/launch/music.go) of eight instruments, in each language of its [NSGo catalogs](examples/launch/locales).

## Development

A `go.work` joins the `motion`, `audio`, `stage3d` and `examples` modules, so from the repository root:

```sh
go build ./motion/... ./audio/... ./stage3d/... ./examples/...
go test ./motion/... ./audio/... ./stage3d/... ./examples/...
go vet ./motion/... ./audio/... ./stage3d/... ./examples/...
```

Video tests render frames without a window and need macOS, Windows or Linux. Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing code and [AGENTS.md](AGENTS.md) before working with an Agent.

## Sponsors

<a href="https://blacksmith.sh"><img src=".github/sponsors/blacksmith-powered-wob.png" alt="CI powered by Blacksmith" width="300"></a>

## License

Apache License, Version 2.0, see [LICENSE](LICENSE). The built-in SoundFont is GeneralUser GS by S. Christian Collins, free for any music, private or commercial, under [its own license](audio/internal/gm/LICENSE.txt).
