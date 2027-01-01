---
title: Audio and music
description: Write deterministic bars of music in pure Go with GeneralUser GS instruments, audio/theory, audio/synth, mastering, and seamless loops.
group: Guides
order: 21
---

Import `github.com/nsgo-dev/nsgo-stage/audio` to write bars of music into an `audio.Sheet` and render them in pure Go to a 48 kHz stereo `*audio.Sound` or an audio file.

## Define tracks and bars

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

`audio.Bar` mirrors `motion.Frame` with `Index`, `Count`, `Beats` (quarter-note beats in the bar), `Progress()`, `Interpolate(in, out)`, `Sequence(from, count, fn)`, `Shift(from, count)`, `Loop(n)`, and `Rand(seed)`. Precompute cross-bar state such as voice-led chords before rendering.

## Write notes on a Sheet

Beat positions count in quarter notes from the start of the bar, with velocities in `[0, 1]`:

| Method | Purpose |
| --- | --- |
| `s.Note(track, beat, length, pitch, velocity)` | Write a single MIDI note |
| `s.Chord(track, beat, length, pitches, velocity)` | Write simultaneous pitches |
| `s.Melody(track, beat, steps...)` | Play `audio.Tone(beats, pitches...)`, `audio.Rest(beats)`, or `audio.Step{...}` and return the ending beat |
| `s.Accompany(track, beat, length, chord, pattern)` | Generate accompaniment (`Block`, `Alberti`, `Broken`, `Arpeggio`, `SustainedBass`) with optional `Pedal` |
| `s.Pedal(track, from, to)` | Hold sustain pedal across beats |
| `s.Play(track, snd, beat, opts)` | Trigger a recorded `*audio.Sound` or effect through the track's mix and reverb |
| `s.Tempo(beat, bpm)` | Change tempo from `beat` onward |

## Pick built-in instruments or a SoundFont

`audio` embeds GeneralUser GS (~31 MB, parsed once on first use) so built-in instruments play recorded samples out of the box:

| Family | Built-in `audio.Instrument` variables |
| --- | --- |
| Keys and pitched percussion | `Piano`, `ElectricPiano`, `Celesta`, `Glockenspiel`, `MusicBox`, `Vibraphone`, `Marimba`, `Bell` |
| Plucked and bass | `Guitar`, `SteelGuitar`, `Harp`, `Pizzicato`, `UprightBass`, `Bass` |
| Bowed strings | `Violin`, `Viola`, `Cello`, `Strings`, `SlowStrings` |
| Winds and brass | `Flute`, `Oboe`, `Clarinet`, `Trumpet`, `FrenchHorn` |
| Choir and pads | `Choir`, `Humming`, `Pad` |
| Percussion | `Timpani`, `Drums` (Bank 128, Program 0) |

Select any other General MIDI preset with `audio.Instrument{Program: p}` or `audio.Instrument{Bank: b, Program: p}` (for example, `Bank: 128, Program: 26` for the dance drum kit).

Drum pitch constants for `audio.Drums`: `Kick` (36), `SideStick` (37), `Snare` (38), `Clap` (39), `ClosedHiHat` (42), `LowTom` (45), `OpenHiHat` (46), `Crash` (49), `HighTom` (50), `Ride` (51), `Tambourine` (54), `Cowbell` (56), `MuteTriangle` (80), `Triangle` (81), `Shaker` (82), `BellTree` (84).

To use a custom SF2 SoundFont, load it before rendering with `audio.OpenSoundFont("path.sf2")` or `audio.SoundFontOf(embeddedBytes)` and assign `Composition.SoundFont`.

## Use music theory and voice leading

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

- Notes: `Note("F#5")`, `ParseNote("Bb3")`, `FormatNote(60)`, `ClampMIDI`, `TransposeToRange`.
- Scales: `ScaleMajor`, `ScaleNaturalMinor`, `ScaleHarmonicMinor`, `ScaleMelodicMinor`, `ScaleDorian`, `ScalePhrygian`, `ScaleLydian`, `ScaleMixolydian`, `ScaleLocrian`, `ScaleMajorPentatonic`, `ScaleMinorPentatonic`, `ScaleBlues`, `ScaleWholeTone`, with `Degree`, `DiatonicChord`, `Contains`, `Quantize`, and `NotesInRange`.
- Chords and progressions: `ParseChord("F#m7", 3)` (including slash chords like `"A/C#"`), `NewChord`, `Invert`, `OpenVoicing`, `BassNote`, `BuildProgression` (`ProgressionNames()`), and `ParseRomanProgression`.

## Customize or build synthesizers

Import `github.com/nsgo-dev/nsgo-stage/audio/synth` to tweak built-in presets or build custom deterministic synthesizers:

```go
warm := synth.Guitar
warm.Brightness = 0.3
track := &audio.Track{Instrument: audio.Instrument{Name: "warm", Synth: warm}}
```

- Built-in presets: `GrandPiano`, `SoftPiano`, `Rhodes`, `Guitar`, `Strings`, `Flute`, `Marimba`, `Voices`, `WarmPad`.
- Building blocks: implement `synth.Synth` (or `synth.Func`) using `Osc`, `Envelope`, `Filter`, `EQ`, `OnePole`, `Noise`, `Drift`, `Delay`, `String`, `Modes`, and `synth.Stack`.
- Seed any randomness from `note.Seed` so synthesis stays deterministic.

## Choose an ending and loudness

Pick one ending mode on `audio.Composition`:

1. Timed for video: set `Duration` (and optional `FadeIn` / `FadeOut`) to render an exact length and fade out.
2. Seamless loop: set `Loop: true` to render `Bars` exactly and wrap note releases and reverb over the start with no click.
3. Natural ending: leave `Loop` false and `Duration` zero to render `Bars` plus ringing notes and `Tail` (`0` defaults to `2.5s`).

The master stage measures integrated loudness (BS.1770), targets `Composition.Loudness` (`0` defaults to `-16` LUFS; use `-20` under speech), and holds true peaks under `-1 dBTP`. Use `Track.Volume` to balance tracks against each other, not to set overall loudness.

## Export audio or sync with video

| Task | Function |
| --- | --- |
| Render for video | `sound, err := audio.Render(ctx, comp)` -> play it in a clip: `motion.Clip{Source: motion.Sound(sound)}` |
| Write audio file | `audio.Audio(ctx, comp, "dist/song.wav", audio.Options{Bits: 16})` (pure-Go `.wav`; `.m4a`/`.aac`/`.mp3` via `nsgo-media`) |
| Write rendered sound | `audio.WriteSound(ctx, sound, path, opts)` |
| Mix sounds placed in time | `audio.Mix(length, audio.Part{Sound: voice, At: 2 * time.Second, Duration: 5 * time.Second}, ...)`, as a timeline does for its clips |
| Load sound effects or clips | `audio.OpenSound(path)` (requires FFmpeg) or `audio.SoundOf(samples, rate, channels)` |
| Draw audio-reactive visuals | Read `sound.Waveform(f.Time(), window, n)` and `sound.Spectrum(f.Time(), n)` inside a `motion.Draw` |
