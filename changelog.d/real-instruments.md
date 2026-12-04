### Added

- Play every instrument from recorded samples of GeneralUser GS, a General MIDI SoundFont built into `audio`, with `Drums` and new instruments such as `Guitar`, `Harp`, `Strings`, `Violin`, `Cello`, `Flute`, `Choir` and `Marimba`. (#26 by @oneo-me)
- Add package `synth` and `Instrument.Synth` to synthesize instruments: models of real ones, `Stack` to layer them, or voices built from oscillators, envelopes, filters, noise, strings and resonators. (#26 by @oneo-me)
- Play SoundFonts' vibrato, modulation envelopes and modulators, so soft notes sound darker and strings and winds sway as FluidSynth plays them. (#26 by @oneo-me)

### Changed

- **Breaking:** rename the repository to NSGo Stage and the `music` module to `audio`, at `github.com/nsgo-dev/nsgo-stage/motion` and `github.com/nsgo-dev/nsgo-stage/audio`. (#26 by @oneo-me)
- **Breaking:** `Bell` is now tubular bells; play `Celesta` or `MusicBox` for the soft bell it was. (#26 by @oneo-me)
- Reverberate every track in a smoother concert hall. (#26 by @oneo-me)
