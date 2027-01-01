# Audio Reference (`audio`, `audio/theory`, `audio/synth`)

Import:
- `"github.com/nsgo-dev/nsgo-stage/audio"`
- `"github.com/nsgo-dev/nsgo-stage/audio/theory"`
- `"github.com/nsgo-dev/nsgo-stage/audio/synth"` (only when customizing or building synthesizers)

## Composition and Tracks

```go
piano := &audio.Track{
    Name:       "piano",
    Instrument: audio.Piano,
    Volume:     0.85,  // 0 plays at 1
    Pan:        0.08,  // -1 left to +1 right
    Reverb:     0.35,  // 0 to 1 hall reverb send
    Mute:       false,
    Humanize:   audio.Humanize{Timing: 0.012, Length: 0.01, Velocity: 0.04, Roll: 0.02, Accent: 0.05, Lead: 0.02}, // Lead: melody plays ahead
}

comp := audio.Composition{
    Tempo:     120,                    // Quarter-note BPM
    Meter:     audio.Meter{Beats: 4, Unit: 4}, // Zero value is 4/4
    Bars:      16,                     // Total bars
    Tracks:    []*audio.Track{piano},
    Compose:   func(s *audio.Sheet, b audio.Bar) { ... },

    // Ending mode (pick one):
    // 1. Timed for video: exact length, cut + FadeOut.
    Duration:  32 * time.Second,
    FadeIn:    30 * time.Millisecond,
    FadeOut:   1500 * time.Millisecond,
    // 2. Seamless loop for games: exact Bars length, release/reverb wrapped over start.
    // Loop:   true,
    // 3. Natural ending: Bars + ringing notes + Tail (0 => 2.5s).
    // Tail:   3 * time.Second,

    Loudness:  -16, // Integrated LUFS the mix is mastered to, true peaks under -1 dBTP (0 => -16; -20 under speech)
    Phrasing:  audio.Phrasing{Bars: 4, Rubato: 0.04, Swell: 0.1}, // Push and broaden each phrase; louder mid-phrase (zero => off)
    Seed:      11,  // Deterministic Humanize & Synth seed
    SoundFont: nil, // Optional custom *audio.SoundFont
}
```

Render and export:
- `sound, err := audio.Render(ctx, comp)` -> `*audio.Sound` (48 kHz stereo `float32`, played in a clip of `motion.Sound(sound)`).
- `audio.Mix(length, audio.Part{Sound, At, Duration, From, Rate, KeepPitch, LoopStart, LoopEnd, Volume, FadeIn, FadeOut}, ...)` -> `*audio.Sound`: sounds placed in time, peaks under -1 dBTP. A timeline mixes its clips with it.
- `audio.Audio(ctx, comp, "dist/music.wav", audio.Options{Bits: 16})` -> `.wav` (pure Go, 16 or 24 bit), `.m4a`/`.aac` or `.mp3` (via `nsgo-media`, `Options.Bitrate`).
- `audio.WriteSound(ctx, sound, path, opts)` writes an already-rendered `*audio.Sound`.
- `audio.OpenSound(path)` decodes an audio or video file's audio into `*audio.Sound` (requires FFmpeg).
- `audio.SoundOf(samples, rate, channels)` wraps raw PCM samples into `*audio.Sound`.

## Built-in Instruments (GeneralUser GS)

All play recorded samples from the embedded ~31 MB General MIDI SoundFont (parsed once on first use):

- **Keys & pitched percussion:** `Piano`, `ElectricPiano`, `Celesta`, `Glockenspiel`, `MusicBox`, `Vibraphone`, `Marimba`, `Bell`
- **Plucked & bass:** `Guitar`, `SteelGuitar`, `Harp`, `Pizzicato`, `UprightBass`, `Bass`
- **Bowed strings:** `Violin`, `Viola`, `Cello`, `Strings`, `SlowStrings`
- **Winds & brass:** `Flute`, `Oboe`, `Clarinet`, `Trumpet`, `FrenchHorn`
- **Choir & pads:** `Choir`, `Humming`, `Pad`
- **Percussion:** `Timpani`, `Drums` (Bank 128, Program 0)
- **Any GM preset:** `audio.Instrument{Program: 68}` (0–127) or custom bank `audio.Instrument{Bank: b, Program: p}`.

Drum pitches for `audio.Drums`:
`Kick` (36), `SideStick` (37), `Snare` (38), `Clap` (39), `ClosedHiHat` (42), `LowTom` (45), `OpenHiHat` (46), `Crash` (49), `HighTom` (50), `Ride` (51), `Tambourine` (54), `Cowbell` (56), `MuteTriangle` (80), `Triangle` (81), `Shaker` (82), `BellTree` (84).

## Writing a Bar (`Bar` and `Sheet`)

`Bar` has `Index int`, `Count int`, `Beats float64` (quarter-note beats in this bar) and helpers mirroring `motion.Frame`:
- `b.Progress()`, `b.Interpolate(in, out)`
- `b.Sequence(from, count, func(b audio.Bar) { ... })` — arrange sections (intro, verse, chorus, coda) cleanly
- `b.Shift(from, count) (audio.Bar, bool)`
- `b.Loop(n)`
- `b.Rand(seed uint64) *rand.Rand`

`Sheet` methods (beats count in quarter notes from the bar's start; velocities in `[0, 1]`):
- `s.Note(track, beat, length, pitch, velocity)`
- `s.Chord(track, beat, length, pitches, velocity)`
- `s.Melody(track, beat, steps...) float64` — plays a sequence of `audio.Tone(beats, pitches...)`, `audio.Rest(beats)`, or `audio.Step{Pitches, Beats, Velocity, Gate}` and returns the ending beat.
- `s.Accompany(track, beat, length, chord, audio.Pattern{...})`:
  - `Style`: `audio.Block`, `audio.Alberti`, `audio.Broken`, `audio.Arpeggio` (`Direction`: `audio.Up`/`Down`/`UpDown`/`DownUp`, `Octaves`), `audio.SustainedBass`.
  - `Step` (beats per note), `Velocity`, `Gate` (0–1), `BassOctave` (default 2), `Pedal` (`true` holds sustain and lifts `PedalGap` beats before chord end).
- `s.Pedal(track, from, to)` — sustain pedal for a bar or phrase.
- `s.Play(track, snd, beat, audio.PlayOptions{Volume, Start, End, Rate})` — trigger recorded audio or sound effects through the track's volume, pan, reverb, and the master.
- `s.Tempo(beat, bpm)` — change tempo from `beat` onward.

## Music Theory (`audio/theory`)

Pitches are MIDI note numbers (`60` = C4).

- Notes: `theory.Note("F#5")` (panics on invalid), `theory.ParseNote("Bb3")`, `theory.FormatNote(60)`, `theory.ClampMIDI`, `theory.TransposeToRange`.
- Scales: `key, err := theory.NewScale("D", theory.ScaleMajor)`
  - Types: `ScaleMajor`, `ScaleNaturalMinor`, `ScaleHarmonicMinor`, `ScaleMelodicMinor`, `ScaleDorian`, `ScalePhrygian`, `ScaleLydian`, `ScaleMixolydian`, `ScaleLocrian`, `ScaleMajorPentatonic`, `ScaleMinorPentatonic`, `ScaleBlues`, `ScaleWholeTone`.
  - `key.Degree(degree, octave)` (0-indexed: `0` is tonic), `key.DiatonicChord(degree, octave, seventh)`, `key.Contains(midi)`, `key.Quantize(midi)`, `key.NotesInRange(lo, hi)`.
- Chords:
  - `theory.ParseChord("F#m7", 3)` or `theory.ParseChord("A/C#", 4)` (supports slash chords, `maj7`, `m7`, `add9`, `sus4`, `dim7`, etc.).
  - `theory.NewChord("G", theory.ChordMajor7, 3)`.
  - `chord.Invert(n)`, `chord.OpenVoicing()`, `chord.BassNote(octave)`.
- Progressions & voice leading (always compute **before** `Render`):
  - `voiced := theory.VoiceLeadProgression(chords, theory.Note("D3"), theory.Note("A4"))` — keeps chord transitions smooth and avoids awkward jumps.
  - `theory.BuildProgression(scale, preset, octave, beatsPerChord)` (`theory.ProgressionNames()` lists presets) and `theory.ParseRomanProgression(scale, []string{"I", "V", "vi", "IV"}, 3, 4)`.

## Audio Visualization in Video Frames

A rendered `*audio.Sound` is safe to read from a `motion.Draw` at the frame's time:
- `sound.Waveform(at, window time.Duration, n int) []float64`: `n` peak amplitudes in `[0, 1]` centered/spanning `window` around `at`.
- `sound.Spectrum(at time.Duration, n int) []float64`: `n` frequency-band magnitudes in `[0, 1]` at `at`.
- `sound.Duration() time.Duration`, `sound.Samples() []float32`.

## Custom SoundFonts and Synthesizers (`audio/synth`)

- Custom SF2: load once with `sf, err := audio.OpenSoundFont("path.sf2")` (or `audio.SoundFontOf(embeddedBytes)`) and assign `comp.SoundFont = sf`.
- Built-in synth presets (copy and tweak fields): `synth.GrandPiano`, `synth.SoftPiano`, `synth.Rhodes`, `synth.Guitar`, `synth.Strings`, `synth.Flute`, `synth.Marimba`, `synth.Voices`, `synth.WarmPad`.
  ```go
  warm := synth.Guitar
  warm.Brightness = 0.3
  track := &audio.Track{Instrument: audio.Instrument{Name: "warm", Synth: warm}}
  ```
- Custom synth voices: implement `synth.Synth` (or `synth.Func`) using `Osc`, `Envelope`, `Filter`, `EQ`, `Noise`, `Drift`, `Delay`, `String`, `Modes`, and layer with `synth.Stack`. Use `note.Seed` for deterministic randomness.
