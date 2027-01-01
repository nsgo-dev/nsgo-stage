---
name: stage
description: Create programmatic videos, static screens (posters, covers, banners, cards, slides), motion graphics, promotional films, soundtracks, sound effects and seamless music loops in Go with NSGo Stage (github.com/nsgo-dev/nsgo-stage/motion and github.com/nsgo-dev/nsgo-stage/audio). Use when writing or reviewing Go programs that cut clips on a timeline or compose static images, video frames, transitions, captions, footage, waveforms, musical scores, MIDI/SoundFont arrangements or custom synthesizers with NSGo Stage. Excludes changes to NSGo Stage itself.
---

# NSGo Stage

NSGo Stage turns timelines written in Go into video (`motion`) and its sound (`audio`), both rendered without a window.

- `motion` cuts clips of drawings, footage, photos, sounds and other timelines on the tracks of a `motion.Timeline`, each drawing making a frame of an NSGo `core.Drawing` from a `motion.Frame`, then renders to MP4/MOV/WebM, PNG/JPEG sequences, a single PNG/JPEG screen (`motion.Image`), GIF, an in-memory `*image.RGBA` still (`motion.Still`), or an NSGo `Player` preview.
- `audio` writes each bar of music into an `audio.Sheet` from an `audio.Bar`, rendered in pure Go using the built-in GeneralUser GS SoundFont, a custom SF2 file, or `audio/synth` instruments, to WAV/AAC/MP3 or an in-memory `*audio.Sound`.
- `stage3d` (optional module, `github.com/nsgo-dev/nsgo-stage/stage3d`) wraps Kiln (`github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kiln` + `pkg/kiln/gpu`) to build and load any Kiln asset (`*.scene.yaml`, `*.sculpt.yaml`, `*.cad.yaml`, `*.assembly.yaml`, `.glb`, `.gltf`, `.obj`, `.stl`, or in-memory scene YAML via `OpenBytes`) with optional `QualityDraft`, `Params`/`Seed`, `CacheDir`, and `*.cutscene.yaml` animations before rendering, and draws deterministic, hardware-GPU-accelerated transparent-background 3D frames into a `motion.Draw` (with perspective/orthographic `Orbit`, `FocalLengthMM`, standard `View` presets, `Region` cropping, `DeviceAuto`/`DeviceGPU`/`DeviceCPU`, or direct `kiln.Camera` control).

## Install and inspect source

NSGo Stage has no release yet and follows the `main` of NSGo, nsgo-media and Kiln: get its latest `main`, leave their versions to its `go.mod`, and check the module source and `examples/` (`hello`, `cut`, `layers`, `grade`, `camera`, `rain`, `lanterns`, `kites`, `neon`, `launch`) rather than guessing:

```sh
go get github.com/nsgo-dev/nsgo-stage/motion@main github.com/nsgo-dev/nsgo-stage/audio@main
go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo-stage/motion
go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo-stage/audio
```

Requirements:
- Video rasterization uses NSGo's windowless canvas player and needs macOS, Windows, or Linux with desktop graphics libraries.
- Encoding video (`motion.Video`), reading footage (`motion.OpenFootage`), decoding audio files (`audio.OpenSound`), or writing AAC/MP3 requires FFmpeg libraries loaded by `nsgo-media` (via `NSGO_MEDIA_FFMPEG` or Homebrew `brew install ffmpeg` on macOS). Pure-Go WAV (`audio.Audio` to `.wav`), GIF (`motion.GIF`), and PNG/JPEG (`motion.Image`, `motion.Images`, `motion.Still`) need no FFmpeg.

## Non-negotiable rules

1. **Pure determinism.**
   - A `motion.Draw`, `func(d *core.Drawing, f motion.Frame)`, and a `Style` must read time and randomness **only** from `f` (`f.Index`, `f.Exact`, `f.Seconds()`, `f.Time()`, `f.Progress()`, `f.Rand(seed)`). Frames are drawn multiple times (motion blur, seeks). Never call `time.Now`, global `math/rand`, or perform I/O inside them.
   - `audio.Composition.Compose(s *audio.Sheet, b audio.Bar)` must depend **only** on `b` (`b.Index`, `b.Count`, `b.Beats`, `b.Rand(seed)`). Precompute cross-bar state (such as voice-led chord progressions) before rendering.
   - Preload fonts (`motion.RegisterFont`), images, SVGs (`core.ParseSVG`), footage (`motion.OpenFootage`), audio clips (`audio.OpenSound`), and SoundFonts (`audio.OpenSoundFont`) **before** rendering. `RegisterFont` fails during a render.
2. **All sound belongs in `audio`.**
   - Write music and sound effects on `audio.Track`s and render them once with `audio.Render`, or load recordings with `audio.OpenSound`. Play each `*audio.Sound` in a clip of `motion.Sound(snd)`, on a track of its own, at the time it belongs to. Footage brings its own sound. The timeline mixes them through `audio.Mix`.
3. **Points vs. pixels.**
   - `Width` and `Height` are output pixels. `Scale` is pixels per point (`0` means `1`). With `Width: 1920, Height: 1080, Scale: 2`, draw in `960×540` points (`f.Size.Width`, `f.Size.Height`).

## Recommended creative workflow

When asked to make a video or music piece with NSGo Stage:

1. **Lock the spec first**: aspect ratio, pixel dimensions, `Scale: 2`, `FPS` (typically `30` or `60`), tempo & bar count, palette, fonts, and languages.
2. **Cut on musical bars**: give each clip whole bars as its `Duration` (e.g., 120 BPM in 4/4 = 2 s a bar). Transitions are centered on the cuts and never move them.
3. **Look before rendering the full video**: write one `motion.ContactSheet` of 8–12 frames (opening cover, mid-scene peaks, transitions, ending) and inspect it, then run `motion.Check` for text outside the frame, too faint, or gone too soon. Look at each finding's frame with `motion.Image`, fix what is real, and repeat for every language before spending time on `motion.Video`.
4. **Cache static elements with `f.Picture`**: wrap unchanging cards, shadows, pills, icons, and text blocks in `f.Picture` so they rasterize once and composite on the GPU across frames and motion-blur samples.
5. **Reuse one `*audio.Sound` across languages**: render the soundtrack once, then play it in the timeline of each language.

## Single static screen (no video or audio)

When asked to render a single static screen — such as a poster, cover, social/OG card, banner, thumbnail, slide, or UI showcase — skip `FPS`, `Duration`, `MotionBlur`, `audio`, and FFmpeg. Render directly with `motion.Image`:

```go
package main

import (
	"context"
	"log"

	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	card := motion.Timeline{
		Width: 1200, Height: 630, Scale: 2, // Draw in 600×315 points
		Background: core.RGB(0x101418),
		Tracks: []motion.Track{{Clips: []motion.Clip{{Source: motion.Draw(func(d *core.Drawing, f motion.Frame) {
			w, h := float32(f.Size.Width), float32(f.Size.Height)
			d.SetTextAlign(core.TextAlignCenter).
				SetFillColor(core.RGB(0xffffff)).
				FillText("Static Screen", w/2, h/2, core.Font{Size: 48, Weight: core.FontWeightBold})
		})}}}},
	}
	if err := motion.Image(context.Background(), card, "dist/screen.png", motion.Options{}); err != nil {
		log.Fatal(err)
	}
}
```

- `motion.Image` gives a timeline without a length one frame, picks PNG or JPEG from the file extension (`.png`, `.jpg`, `.jpeg`), creates parent directories, and writes atomically.
- All drawing and GPU features work identically on a single screen: `core.Drawing`, `motion.RegisterFont`, `f.Layer`, `f.BackdropBlur`, `f.Glass`, `f.Draw3D`, `stage3d`, and `Transparent: true` (in `.png`).
- Visually inspect the rendered image right after generating it and iterate on margins, typography, contrast, and alignment before finishing.

## Minimal video + music skeleton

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

	// 1. Compose and render audio (120 BPM, 4/4 => 2s per bar, 4 bars = 8s).
	key, _ := theory.NewScale("D", theory.ScaleMajor)
	piano := &audio.Track{Name: "piano", Instrument: audio.Piano, Reverb: 0.35,
		Humanize: audio.Humanize{Timing: 0.012, Velocity: 0.04, Lead: 0.02}}
	chords := []theory.Chord{
		key.DiatonicChord(0, 3, false),
		key.DiatonicChord(4, 3, false),
		key.DiatonicChord(5, 3, true),
		key.DiatonicChord(3, 3, true),
	}
	chords = theory.VoiceLeadProgression(chords, theory.Note("D3"), theory.Note("A4"))

	sound, err := audio.Render(ctx, audio.Composition{
		Tempo: 120, Bars: 4, Duration: 8 * time.Second, FadeOut: 800 * time.Millisecond,
		Tracks: []*audio.Track{piano}, Seed: 1,
		// Phrases breathe as a player's do; phrase starts keep their time.
		Phrasing: audio.Phrasing{Rubato: 0.04, Swell: 0.1},
		Compose: func(s *audio.Sheet, b audio.Bar) {
			s.Accompany(piano, 0, b.Beats, chords[b.Index%len(chords)], audio.Pattern{
				Style: audio.Broken, Velocity: 0.65, Pedal: true,
			})
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	// 2. Cut and render the video: two clips joined on a bar line, over the music.
	fade := motion.Transition{Duration: 500 * time.Millisecond, Present: motion.BlurFade(18)}
	film := motion.Timeline{
		Width: 1080, Height: 1512, FPS: 30, Scale: 2,
		Background: core.RGB(0x101418),
		MotionBlur: motion.MotionBlur{Samples: 2},
		Tracks: []motion.Track{
			{Clips: motion.InOrder(
				motion.Clip{Source: title("Hello"), Duration: 4 * time.Second},
				motion.Clip{Source: title("Stage"), Duration: 4 * time.Second, In: fade.Duration / 2, Enter: fade},
			)},
			{Clips: []motion.Clip{{Source: motion.Sound(sound)}}},
		},
	}

	if err := motion.Video(ctx, film, "dist/out.mp4", motion.Options{
		Progress: motion.ProgressBar(os.Stdout),
	}); err != nil {
		log.Fatal(err)
	}
}

func title(text string) motion.Draw {
	return func(d *core.Drawing, f motion.Frame) {
		w, h := float32(f.Size.Width), float32(f.Size.Height)
		s := float32(f.Spring(core.SpringConfig{Damping: 12}))
		d.SetAlpha(min(s, 1)).
			SetTextAlign(core.TextAlignCenter).
			SetFillColor(core.RGB(0xffffff)).
			FillText(text, w/2, h/2+40*(1-s), core.Font{Size: 56, Weight: core.FontWeightBold})
	}
}
```

## References

Read these as needed:
- [references/video.md](references/video.md): `motion` API — `Timeline`, tracks, clips, styles & transitions, `Frame`, interpolation, springs, shapes & path morphing, `Frame.Picture`, `Frame.Layer` (blur, glow, masks, blending) and its color `Grade` (LUTs, vignette, grain), effects & canvas shaders, text animated by character, word or line, footage, captions, waveforms/spectra, fonts, outputs & preview `Player`.
- [references/audio.md](references/audio.md): `audio`, `audio/theory`, and `audio/synth` — tracks, built-in instruments & drum pitches, `Sheet` methods, `Pattern`, `Humanize`, chords & voice leading, loops vs. timed soundtracks, custom SoundFonts & synthesizers.
- [references/recipes.md](references/recipes.md): Production patterns & pitfalls — key-frame inspection with `Still`, cuts on bar lines, `Frame.Picture` for crisp text and clean card fades, CJK/custom font handling, audio-reactive visuals, and multi-language rendering.
