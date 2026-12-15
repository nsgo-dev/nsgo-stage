// Package audio is the sound of NSGo Stage: music written in Go the way
// motion draws video, a composition writing each bar of a score from a Bar
// that holds the bar's place, and the effects and recordings played with
// it. Its instruments play recorded samples from a built-in General MIDI
// SoundFont, and package synth synthesizes more.
package audio

import (
	"errors"
	"fmt"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio/synth"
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
	// Loudness is the integrated loudness in LUFS the mix is brought to,
	// with a limiter holding its true peaks under -1 dBTP, so that every
	// piece plays as loud however densely it is written: 0 is -16, near
	// what streaming services play while leaving a piano's attacks
	// unsquashed. Lower it, such as to -20, for music under speech;
	// tracks' Volume only balance them against each other.
	Loudness float64
	// Phrasing shapes the whole piece in phrases, as a player would.
	Phrasing Phrasing
	// Seed seeds the tracks' Humanize, so the same seed plays the same.
	Seed uint64
	// SoundFont, when set, plays each track with its instrument's preset
	// in it; tracks without one, or without a SoundFont, play built-in
	// instruments.
	SoundFont *SoundFont
}

// Phrasing shapes a piece in phrases of a few bars, as a player would
// rather than at random: each phrase presses on and broadens into its
// end, and swells toward its middle. Small values sound best, such as
// 0.04 of Rubato and 0.1 of Swell.
type Phrasing struct {
	// Bars is each phrase's length, counted from the first bar; 0 is 4.
	Bars int
	// Rubato is how far the tempo moves through a phrase, as a fraction
	// of it: faster through its first part, slowest at its end. Each
	// phrase gives back the time it takes, so phrases start when they
	// would without it, but the beats inside one move: a video that cuts
	// on those beats should leave it 0.
	Rubato float64
	// Swell is how much louder a phrase's middle plays than its ends, as
	// a fraction of each note's velocity.
	Swell float64
}

func (p Phrasing) bars() int {
	if p.Bars == 0 {
		return 4
	}
	return p.Bars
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

// Instrument is what a track plays. Synth, when set, plays it; otherwise
// Bank and Program pick a preset of the composition's SoundFont, the
// built-in General MIDI one unless it sets its own: a preset named Name
// first, then the program in the bank, then the program in bank 0. When
// the SoundFont has none of them, a synthesized instrument plays it,
// picked by Name or else by Program's General MIDI family.
type Instrument struct {
	Name          string
	Program, Bank int
	// Synth is an instrument of your own, built with package synth or a
	// synthesized one with its fields changed.
	Synth synth.Synth
}

// Instruments of the built-in SoundFont, recorded from real ones, by their
// General MIDI programs. Any other program or bank of it plays too, such as
// Instrument{Program: 68} for an oboe.
var (
	Piano         = Instrument{Name: "piano", Program: 0}
	ElectricPiano = Instrument{Name: "electric_piano", Program: 4}
	Celesta       = Instrument{Name: "celesta", Program: 8}
	Glockenspiel  = Instrument{Name: "glockenspiel", Program: 9}
	MusicBox      = Instrument{Name: "music_box", Program: 10}
	Vibraphone    = Instrument{Name: "vibraphone", Program: 11}
	Marimba       = Instrument{Name: "marimba", Program: 12}
	Bell          = Instrument{Name: "bell", Program: 14}
	Guitar        = Instrument{Name: "guitar", Program: 24}
	SteelGuitar   = Instrument{Name: "steel_guitar", Program: 25}
	UprightBass   = Instrument{Name: "upright_bass", Program: 32}
	Bass          = Instrument{Name: "bass", Program: 33}
	Violin        = Instrument{Name: "violin", Program: 40}
	Viola         = Instrument{Name: "viola", Program: 41}
	Cello         = Instrument{Name: "cello", Program: 42}
	Pizzicato     = Instrument{Name: "pizzicato", Program: 45}
	Harp          = Instrument{Name: "harp", Program: 46}
	Timpani       = Instrument{Name: "timpani", Program: 47}
	Strings       = Instrument{Name: "strings", Program: 48}
	SlowStrings   = Instrument{Name: "slow_strings", Program: 49}
	Choir         = Instrument{Name: "choir", Program: 52}
	Humming       = Instrument{Name: "humming", Program: 53}
	Trumpet       = Instrument{Name: "trumpet", Program: 56}
	FrenchHorn    = Instrument{Name: "french_horn", Program: 60}
	Oboe          = Instrument{Name: "oboe", Program: 68}
	Clarinet      = Instrument{Name: "clarinet", Program: 71}
	Flute         = Instrument{Name: "flute", Program: 73}
	Pad           = Instrument{Name: "pad", Program: 89}
	// Drums is the General MIDI drum kit: each pitch is a drum, such as
	// Kick or Snare.
	Drums = Instrument{Name: "drums", Bank: 128, Program: 0}
)

// Drums of the Drums kit, by their General MIDI pitches.
const (
	Kick         = 36
	SideStick    = 37
	Snare        = 38
	Clap         = 39
	ClosedHiHat  = 42
	OpenHiHat    = 46
	LowTom       = 45
	HighTom      = 50
	Crash        = 49
	Ride         = 51
	Tambourine   = 54
	Cowbell      = 56
	Shaker       = 82
	Triangle     = 81
	MuteTriangle = 80
	BellTree     = 84
)

// Humanize varies a track's notes with small seeded amounts, in beats for
// times and from 0 to 1 for velocities. Small values sound best, such as
// 0.02 beats of Timing and 0.04 of Velocity.
type Humanize struct {
	// Timing, Length and Velocity are the most each moves a note.
	Timing, Length, Velocity float64
	// Roll spreads the notes of a chord upward, this many beats apart.
	Roll float64
	// Lead plays every note this many beats early, as a melody sings
	// ahead of its accompaniment, such as 0.02.
	Lead float64
	// Accent stresses each bar's downbeat and softens what falls between
	// beats.
	Accent float64
}

// Validate reports what makes the composition unplayable.
func (c Composition) Validate() error {
	switch {
	case !(c.Tempo > 0 && c.Tempo <= 1000):
		return fmt.Errorf("audio: tempo %v is not from 0 to 1000 beats a minute", c.Tempo)
	case c.Meter != (Meter{}) && (c.Meter.Beats <= 0 || c.Meter.Unit <= 0 || c.Meter.Unit&(c.Meter.Unit-1) != 0):
		return fmt.Errorf("audio: meter %d/%d is not a time signature", c.Meter.Beats, c.Meter.Unit)
	case c.Bars <= 0:
		return fmt.Errorf("audio: %d bars", c.Bars)
	case c.Compose == nil:
		return errors.New("audio: composition has no Compose")
	case c.Duration < 0 || c.Tail < 0 || c.FadeIn < 0 || c.FadeOut < 0:
		return errors.New("audio: negative duration")
	case c.Loudness != 0 && !(c.Loudness >= -60 && c.Loudness <= -6):
		return fmt.Errorf("audio: loudness %v LUFS is not from -60 to -6", c.Loudness)
	case c.Phrasing.Bars < 0:
		return fmt.Errorf("audio: phrases of %d bars", c.Phrasing.Bars)
	case !(c.Phrasing.Rubato >= 0 && c.Phrasing.Rubato < 0.5):
		return fmt.Errorf("audio: rubato %v is not from 0 to 0.5", c.Phrasing.Rubato)
	case !(c.Phrasing.Swell >= 0 && c.Phrasing.Swell < 1):
		return fmt.Errorf("audio: swell %v is not from 0 to 1", c.Phrasing.Swell)
	}
	for i, t := range c.Tracks {
		if t == nil {
			return fmt.Errorf("audio: track %d is nil", i)
		}
		if t.Instrument.Program < 0 || t.Instrument.Program > 127 || t.Instrument.Bank < 0 {
			return fmt.Errorf("audio: track %q plays program %d of bank %d", t.Name, t.Instrument.Program, t.Instrument.Bank)
		}
		for j := range i {
			if c.Tracks[j] == t {
				return fmt.Errorf("audio: track %q is listed twice", t.Name)
			}
		}
	}
	return nil
}
