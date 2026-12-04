// Package music writes music in Go the way nsgo-motion writes video: a
// composition writes each bar of a score from a Bar that holds the bar's
// place, and a pure-Go synthesizer renders the score to sound.
package music

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// Composition is a piece of music: its tempo, meter, length in bars, the
// tracks that play it and Compose, which writes one bar.
type Composition struct {
	// Tempo is quarter-note beats per minute. A Sheet changes it from a
	// beat on with Tempo.
	Tempo float64
	// Meter is the time signature; the zero Meter is 4/4.
	Meter Meter
	// Bars is the number of bars Compose writes.
	Bars int
	// Tracks are the instruments a Sheet writes notes for.
	Tracks []*Track
	// Compose writes the notes of bar b into s. It is called once for
	// each bar, and must depend only on b: never on another call, the
	// wall clock or data it loads.
	Compose func(s *Sheet, b Bar)

	// Loop makes the piece loop seamlessly, for games: the sound lasts
	// exactly Bars, and what rings past the end, notes and reverb, plays
	// over its start.
	Loop bool
	// Duration, when not 0 and not looping, is the exact length of the
	// sound, for a video: music past it is cut and FadeOut ends it.
	Duration time.Duration
	// Tail is how long the sound rings on after the last bar when neither
	// looping nor timed: 0 is 2.5 seconds.
	Tail time.Duration
	// FadeIn and FadeOut fade the start and the end of the sound.
	FadeIn, FadeOut time.Duration
	// Volume multiplies the whole mix before its limiter; 0 plays at 1.
	Volume float64
	// Seed seeds the tracks' Humanize, so the same seed plays the same.
	Seed uint64
	// SoundFont, when set, plays each track with its instrument's preset
	// in it; tracks without one, or without a SoundFont, play built-in
	// voices.
	SoundFont *SoundFont
}

// Meter is a time signature: Beats of 1/Unit notes in each bar.
type Meter struct {
	Beats, Unit int
}

// beats returns the meter's bar length in quarter-note beats.
func (m Meter) beats() float64 {
	if m == (Meter{}) {
		return 4
	}
	return float64(m.Beats) * 4 / float64(m.Unit)
}

// Track is one instrument of a composition, mixed with the others.
type Track struct {
	// Name names the track in errors.
	Name string
	// Instrument is the voice the track plays.
	Instrument Instrument
	// Volume multiplies the track's sound; 0 plays at 1. Mute silences it.
	Volume float64
	Mute   bool
	// Pan places the track from -1, left, to 1, right.
	Pan float64
	// Reverb is how much of the track goes to the reverb, from 0 to 1.
	Reverb float64
	// Humanize varies the track's notes as a player would.
	Humanize Humanize
}

// Instrument is a voice. With a SoundFont, Bank and Program pick its preset;
// otherwise Name picks a built-in voice, and Program's General MIDI family
// when Name is none of them.
type Instrument struct {
	Name          string
	Program, Bank int
}

// The built-in voices, and General MIDI programs for a SoundFont.
var (
	Piano         = Instrument{Name: "piano", Program: 0}
	ElectricPiano = Instrument{Name: "electric_piano", Program: 4}
	Bell          = Instrument{Name: "bell", Program: 10}
	Bass          = Instrument{Name: "bass", Program: 32}
	Pad           = Instrument{Name: "pad", Program: 89}
)

// Humanize varies a track's notes with small seeded amounts, in beats for
// times and from 0 to 1 for velocities. Small values sound best, such as
// 0.02 beats of Timing and 0.04 of Velocity.
type Humanize struct {
	// Timing, Length and Velocity are the most each moves a note.
	Timing, Length, Velocity float64
	// Roll spreads the notes of a chord upward, this many beats apart.
	Roll float64
	// Accent stresses each bar's downbeat and softens what falls between
	// beats.
	Accent float64
}

// Validate reports what makes the composition unplayable.
func (c Composition) Validate() error {
	switch {
	case !(c.Tempo > 0 && c.Tempo <= 1000):
		return fmt.Errorf("music: tempo %v is not from 0 to 1000 beats a minute", c.Tempo)
	case c.Meter != (Meter{}) && (c.Meter.Beats <= 0 || c.Meter.Unit <= 0 || c.Meter.Unit&(c.Meter.Unit-1) != 0):
		return fmt.Errorf("music: meter %d/%d is not a time signature", c.Meter.Beats, c.Meter.Unit)
	case c.Bars <= 0:
		return fmt.Errorf("music: %d bars", c.Bars)
	case c.Compose == nil:
		return errors.New("music: composition has no Compose")
	case c.Duration < 0 || c.Tail < 0 || c.FadeIn < 0 || c.FadeOut < 0:
		return errors.New("music: negative duration")
	case c.Volume < 0 || math.IsNaN(c.Volume) || math.IsInf(c.Volume, 0):
		return fmt.Errorf("music: volume %v", c.Volume)
	}
	for i, t := range c.Tracks {
		if t == nil {
			return fmt.Errorf("music: track %d is nil", i)
		}
		if t.Instrument.Program < 0 || t.Instrument.Program > 127 || t.Instrument.Bank < 0 {
			return fmt.Errorf("music: track %q plays program %d of bank %d", t.Name, t.Instrument.Program, t.Instrument.Bank)
		}
		for j := range i {
			if c.Tracks[j] == t {
				return fmt.Errorf("music: track %q is listed twice", t.Name)
			}
		}
	}
	return nil
}
