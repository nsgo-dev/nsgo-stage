---
title: Audio and music
description: Write deterministic bars of music in pure Go with GeneralUser GS instruments, audio/theory, audio/synth, mastering, and seamless loops.
group: Guides
order: 21
---

Package `audio` (`github.com/nsgo-dev/nsgo-stage/audio`) writes each bar of music into an `audio.Sheet` from an `audio.Bar`, then renders the score in pure Go to a 48 kHz stereo `*audio.Sound` or an audio file.

## Composition, tracks, and bars

An `audio.Composition` declares tempo, meter, bar count, tracks, ending mode, and a deterministic `Compose` function:

```go
piano := &audio.Track{
	Name:       "piano",
	Instrument: audio.Piano,
	Volume:     0.85, // 0 plays at 1
	Pan:        0.08, // -1 left to +1 right
	Reverb:     0.35, // 0 to 1 hall reverb send
	Humanize:   audio.Humanize{Timing: 0.012, Length: 0.01, Velocity: 0.04, Roll: 0.02, Accent: 0.05, Lead: 0.02},
}

comp := audio.Composition{
	Tempo:    120,
	Meter:    audio.Meter{Beats: 4, Unit: 4}, // Zero value is 4/4
	Bars:     16,
	Tracks:   []*audio.Track{piano},
	Duration: 32 * time.Second,
	FadeOut:  1500 * time.Millisecond,
	Loudness: -16, // Integrated LUFS (0 => -16; -20 under speech)
	Phrasing: audio.Phrasing{Bars: 4, Rubato: 0.04, Swell: 0.1},
	Seed:     11,
	Compose: func(s *audio.Sheet, b audio.Bar) {
		// Write notes for bar b using only b and precomputed data.
	},
}
```

`Bar` mirrors `motion.Frame` with `Index`, `Count`, `Beats` (quarter-note beats in the bar), `Progress()`, `Interpolate(in, out)`, `Sequence(from, count, fn)`, `Shift(from, count)`, `Loop(n)`, and `Rand(seed)`. Precompute cross-bar state such as voice-led chord progressions before rendering.

## Writing a sheet

All beat positions on `audio.Sheet` count in quarter notes from the start of the bar, with velocities in `[0, 1]`:

- `s.Note(track, beat, length, pitch, velocity)`: write a single MIDI note.
- `s.Chord(track, beat, length, pitches, velocity)`: write simultaneous pitches.
- `s.Melody(track, beat, steps...)`: play a sequence of `audio.Tone(beats, pitches...)`, `audio.Rest(beats)`, or `audio.Step{Pitches, Beats, Velocity, Gate}` and return the ending beat.
- `s.Accompany(track, beat, length, chord, audio.Pattern{...})`: generate accompaniment using `Style` (`Block`, `Alberti`, `Broken`, `Arpeggio` with `Direction` `Up`/`Down`/`UpDown`/`DownUp` and `Octaves`, or `SustainedBass`), `Step`, `Velocity`, `Gate`, `BassOctave`, and `Pedal`.
- `s.Pedal(track, from, to)`: hold sustain pedal across beats.
- `s.Play(track, snd, beat, audio.PlayOptions{Volume, Start, End, Rate})`: trigger a recorded `*audio.Sound` or sound effect through the track's volume, pan, reverb, and master.
- `s.Tempo(beat, bpm)`: change tempo from `beat` onward.

## Built-in instruments and custom SoundFonts

`audio` embeds GeneralUser GS (~31 MB, parsed once on first use) so built-in instruments play recorded samples out of the box:

| Family | Built-in `audio.Instrument` variables |
| --- | --- |
| Keys and pitched percussion | `Piano`, `ElectricPiano`, `Celesta`, `Glockenspiel`, `MusicBox`, `Vibraphone`, `Marimba`, `Bell` |
| Plucked and bass | `Guitar`, `SteelGuitar`, `Harp`, `Pizzicato`, `UprightBass`, `Bass` |
| Bowed strings | `Violin`, `Viola`, `Cello`, `Strings`, `SlowStrings` |
| Winds and brass | `Flute`, `Oboe`, `Clarinet`, `Trumpet`, `FrenchHorn` |
| Choir and pads | `Choir`, `Humming`, `Pad` |
| Percussion | `Timpani`, `Drums` (Bank 128, Program 0) |

Any other General MIDI program or bank can be selected directly, such as `audio.Instrument{Program: 68}` or `audio.Instrument{Bank: 128, Program: 26}` (dance kit).

Drum pitch constants for `audio.Drums`: `Kick` (36), `SideStick` (37), `Snare` (38), `Clap` (39), `ClosedHiHat` (42), `LowTom` (45), `OpenHiHat` (46), `Crash` (49), `HighTom` (50), `Ride` (51), `Tambourine` (54), `Cowbell` (56), `MuteTriangle` (80), `Triangle` (81), `Shaker` (82), `BellTree` (84).

To use a custom SF2 SoundFont, load it once before rendering with `audio.OpenSoundFont("path.sf2")` or `audio.SoundFontOf(embeddedBytes)` and assign it to `Composition.SoundFont`.

## Music theory (`audio/theory`)

Import `github.com/nsgo-dev/nsgo-stage/audio/theory` for scales, chords, progressions, and voice leading (MIDI pitches, `60` = C4):

```go
key, _ := theory.NewScale("D", theory.ScaleMajor)
chords := []theory.Chord{
	key.DiatonicChord(0, 3, false),
	key.DiatonicChord(4, 3, false),
	key.DiatonicChord(5, 3, true),
	key.DiatonicChord(3, 3, true),
}
// Precompute smooth voice leading before rendering.
voiced := theory.VoiceLeadProgression(chords, theory.Note("D3"), theory.Note("A4"))
```

- **Notes:** `theory.Note("F#5")`, `theory.ParseNote("Bb3")`, `theory.FormatNote(60)`, `theory.ClampMIDI`, `theory.TransposeToRange`.
- **Scales:** `ScaleMajor`, `ScaleNaturalMinor`, `ScaleHarmonicMinor`, `ScaleMelodicMinor`, `ScaleDorian`, `ScalePhrygian`, `ScaleLydian`, `ScaleMixolydian`, `ScaleLocrian`, `ScaleMajorPentatonic`, `ScaleMinorPentatonic`, `ScaleBlues`, `ScaleWholeTone`, with `Degree`, `DiatonicChord`, `Contains`, `Quantize`, and `NotesInRange`.
- **Chords and progressions:** `ParseChord("F#m7", 3)` (including slash chords like `"A/C#"`), `NewChord`, `Invert`, `OpenVoicing`, `BassNote`, `BuildProgression` (`ProgressionNames()`), and `ParseRomanProgression`.

## Synthesizers (`audio/synth`)

Import `github.com/nsgo-dev/nsgo-stage/audio/synth` to customize built-in physical-model presets or build your own deterministic synthesizers:

```go
warm := synth.Guitar
warm.Brightness = 0.3
track := &audio.Track{Instrument: audio.Instrument{Name: "warm", Synth: warm}}
```

- **Presets:** `synth.GrandPiano`, `synth.SoftPiano`, `synth.Rhodes`, `synth.Guitar`, `synth.Strings`, `synth.Flute`, `synth.Marimba`, `synth.Voices`, `synth.WarmPad`.
- **Building blocks:** implement `synth.Synth` (or `synth.Func`) using `Osc`, `Envelope`, `Filter` (`LowPass`, `HighPass`, `BandPass`, `Peak`, `LowShelf`, `HighShelf`), `EQ`, `OnePole`, `Noise`, `Drift`, `Delay`, `String`, `Modes`, and layer instruments with `synth.Stack`. Derive randomness from `note.Seed` to keep synthesis deterministic.

## Endings, seamless loops, and mastering

Pick one ending mode on `audio.Composition`:

1. **Timed for video:** set `Duration` (and optional `FadeIn` / `FadeOut`). Audio renders to that exact duration and fades out cleanly.
2. **Seamless loop:** set `Loop: true`. Renders the exact length of `Bars`, then synthesizes note releases and reverb past the end and wraps them over the start for a click-free loop.
3. **Natural ending:** leave `Loop` false and `Duration` zero. Renders `Bars` plus ringing notes and `Tail` (`0` defaults to `2.5s`).

The master stage measures integrated loudness (BS.1770), brings the whole mix to `Composition.Loudness` (`0` defaults to `-16` LUFS; use `-20` under speech), and holds true peaks under `-1 dBTP` with a look-ahead limiter. Use `Track.Volume` to balance tracks against each other, not to change overall loudness.

## Sound effects, exports, and video sync

- **Render to memory:** `sound, err := audio.Render(ctx, comp)` returns a `*audio.Sound` ready for `motion.Composition.Sound`.
- **Export to file:** `audio.Audio(ctx, comp, "dist/song.wav", audio.Options{Bits: 16})` writes WAV in pure Go (16 or 24 bit), or `.m4a`/`.aac`/`.mp3` via `nsgo-media` (`Options.Bitrate`). Use `audio.WriteSound` to write an already-rendered `*audio.Sound`.
- **Sound effects and recordings:** decode audio or video files with `audio.OpenSound(path)` (requires FFmpeg) or wrap raw PCM with `audio.SoundOf(samples, rate, channels)`, then trigger them on any track with `s.Play`.
- **Audio-reactive visuals:** inside `motion.Composition.Draw`, read `sound.Waveform(f.Time(), window, n)` and `sound.Spectrum(f.Time(), n)` safely from memory.
