// Command heartbreak renders "Ashes of Us", a four-part instrumental piece in
// D minor for piano, cello, viola, violin and slow strings, to
// dist/heartbreak.wav, or the path given: .m4a or .mp3 encode it through
// nsgo-media.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
)

func main() {
	path := "dist/heartbreak.wav"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := audio.Audio(context.Background(), Composition(), path, audio.Options{}); err != nil {
		log.Fatal(err)
	}
}

var (
	pianoLeft = &audio.Track{
		Name:       "piano left",
		Instrument: audio.Piano,
		Volume:     0.78,
		Pan:        -0.15,
		Reverb:     0.34,
		Humanize:   audio.Humanize{Timing: 0.016, Length: 0.014, Velocity: 0.038, Roll: 0.022, Accent: 0.045},
	}
	pianoRight = &audio.Track{
		Name:       "piano right",
		Instrument: audio.Piano,
		Volume:     0.92,
		Pan:        0.14,
		Reverb:     0.38,
		Humanize:   audio.Humanize{Timing: 0.018, Length: 0.016, Velocity: 0.042, Roll: 0.028, Accent: 0.035, Lead: 0.018},
	}
	cello = &audio.Track{
		Name:       "cello",
		Instrument: audio.Cello,
		Volume:     0.72,
		Pan:        0.14,
		Reverb:     0.40,
		Humanize:   audio.Humanize{Timing: 0.012, Length: 0.015, Velocity: 0.032, Lead: 0.012},
	}
	viola = &audio.Track{
		Name:       "viola",
		Instrument: audio.Viola,
		Volume:     0.56,
		Pan:        -0.22,
		Reverb:     0.45,
		Humanize:   audio.Humanize{Timing: 0.012, Length: 0.012, Velocity: 0.03},
	}
	violin = &audio.Track{
		Name:       "violin",
		Instrument: audio.Violin,
		Volume:     0.72,
		Pan:        -0.14,
		Reverb:     0.44,
		Humanize:   audio.Humanize{Timing: 0.012, Length: 0.014, Velocity: 0.035, Lead: 0.02},
	}
	slowStrings = &audio.Track{
		Name:       "slow strings",
		Instrument: audio.SlowStrings,
		Volume:     0.48,
		Pan:        0.04,
		Reverb:     0.50,
		Humanize:   audio.Humanize{Timing: 0.014, Velocity: 0.025},
	}
)

// lineNote is one expressive note or rest (empty pitch) in a vocal/melodic line.
type lineNote struct {
	pitch    string
	beats    float64
	velocity float64
	gate     float64
}

// chordSpec describes the harmony of one 4/4 bar, optionally splitting on beat 2.
type chordSpec struct {
	first, second string
	bass1, bass2  string
}

// barHarmony holds pre-voiced piano and string chords plus explicit bass pitches
// for one bar so Compose remains completely stateless and deterministic.
type barHarmony struct {
	piano1, piano2     theory.Chord
	strings1, strings2 theory.Chord
	bass1, bass2       int
	split              bool
}

// Section bar counts (40 bars total, aligned to 4-bar phrases).
const (
	introStart   = 0
	introBars    = 8
	verseStart   = 8
	verseBars    = 12
	climaxStart  = 20
	climaxBars   = 12
	codaStart    = 32
	codaBars     = 8
	totalBars    = 40
	baseTempoBPM = 61
)

var (
	introChords = []chordSpec{
		{first: "Dm9", bass1: "D2"},
		{first: "Bbmaj7", bass1: "Bb2"},
		{first: "Gm9", bass1: "G2"},
		{first: "Asus4", second: "A7b9", bass1: "A2", bass2: "A2"},
		{first: "Dm9", bass1: "D2"},
		{first: "Dm/C", bass1: "C2"},
		{first: "Bbmaj7", bass1: "Bb1"},
		{first: "Asus4", second: "A7b9", bass1: "A1", bass2: "A1"},
	}

	verseChords = []chordSpec{
		// Phrase 1: lament bass descent D -> C -> Bb -> A/C#.
		{first: "Dm", bass1: "D2"},
		{first: "Dm/C", bass1: "C2"},
		{first: "Bbmaj7", bass1: "Bb1"},
		{first: "A7", second: "A7/C#", bass1: "A1", bass2: "C#2"},
		// Phrase 2: sinking into subdominant and half-diminished suffocation.
		{first: "Dm", bass1: "D2"},
		{first: "Gm7", bass1: "G2"},
		{first: "Em7b5", bass1: "E2"},
		{first: "Asus4", second: "A7", bass1: "A1", bass2: "A1"},
		// Phrase 3: memories surging toward the breaking point.
		{first: "Bbmaj7", bass1: "Bb1"},
		{first: "Gm9", bass1: "G2"},
		{first: "Em7b5", second: "C#dim7", bass1: "E2", bass2: "C#2"},
		{first: "Asus4", second: "A7b9", bass1: "A1", bass2: "A1"},
	}

	climaxChords = []chordSpec{
		// Wave 1: floodgates open.
		{first: "Dm", bass1: "D2"},
		{first: "Bbmaj7", bass1: "Bb1"},
		{first: "Gm7", bass1: "G2"},
		{first: "A7/C#", second: "A7b9", bass1: "C#2", bass2: "A1"},
		// Wave 2: Neapolitan shock (Eb/G), cadential peak, and deceptive collapse.
		{first: "Dm9", bass1: "D2"},
		{first: "Eb/G", bass1: "G1"},
		{first: "Dm/A", second: "A7b9", bass1: "A1", bass2: "A1"},
		{first: "Bbmaj7", bass1: "Bb1"},
		// Wave 3: aftershock and sudden drop into void.
		{first: "Gm9", bass1: "G2"},
		{first: "Em7b5", second: "C#dim7", bass1: "E2", bass2: "C#2"},
		{first: "Asus4", bass1: "A1"},
		{first: "A7b9", bass1: "A1"},
	}

	codaChords = []chordSpec{
		{first: "Dm9", bass1: "D2"},
		{first: "Bbmaj7", bass1: "Bb1"},
		{first: "Gm9", bass1: "G2"},
		{first: "Asus4", second: "A7", bass1: "A1", bass2: "A1"},
		{first: "Bbmaj7", bass1: "Bb1"},
		{first: "Gm6", bass1: "G2"},
		{first: "Dmadd9", bass1: "D2"},
		{first: "Dmadd9", bass1: "D2"},
	}
)

// Through-composed melodic lines, one slice per bar (each bar sums to 4 beats).
var (
	introRightLine = [][]lineNote{
		{{"", 2.0, 0, 0}, {"A4", 0.5, 0.44, 0.90}, {"E5", 1.5, 0.50, 0.94}},
		{{"D5", 2.0, 0.50, 0.92}, {"", 1.0, 0, 0}, {"A4", 1.0, 0.44, 0.90}},
		{{"A4", 0.5, 0.46, 0.92}, {"Bb4", 1.5, 0.52, 0.94}, {"A4", 1.0, 0.46, 0.90}, {"", 1.0, 0, 0}},
		{{"", 0.5, 0, 0}, {"D5", 1.5, 0.52, 0.94}, {"C#5", 1.25, 0.46, 0.88}, {"", 0.75, 0, 0}},
		{{"", 0.5, 0, 0}, {"A5", 1.0, 0.56, 0.92}, {"Bb5", 0.5, 0.58, 0.92}, {"A5", 1.5, 0.52, 0.92}, {"F5", 0.5, 0.46, 0.90}},
		{{"E5", 2.0, 0.52, 0.94}, {"D5", 1.0, 0.46, 0.88}, {"", 1.0, 0, 0}},
		{{"", 0.5, 0, 0}, {"A5", 1.0, 0.54, 0.92}, {"F5", 1.5, 0.48, 0.92}, {"E5", 1.0, 0.44, 0.90}},
		{{"D5", 1.5, 0.48, 0.92}, {"C#5", 1.25, 0.42, 0.86}, {"", 1.25, 0, 0}},
	}

	verseCelloLine = [][]lineNote{
		// Phrase 1: chest-voice confession over descending lament bass.
		{{"D3", 1.5, 0.54, 0.99}, {"F3", 0.5, 0.58, 0.99}, {"A3", 1.5, 0.62, 0.99}, {"Bb3", 0.5, 0.60, 0.98}},
		{{"A3", 2.0, 0.58, 0.99}, {"G3", 1.0, 0.52, 0.98}, {"F3", 1.0, 0.50, 0.96}},
		{{"F3", 1.5, 0.56, 0.99}, {"E3", 0.5, 0.52, 0.98}, {"D3", 1.5, 0.54, 0.99}, {"F3", 0.5, 0.56, 0.98}},
		{{"E3", 2.0, 0.54, 0.98}, {"G3", 1.5, 0.58, 0.90}, {"", 0.5, 0, 0}},
		// Phrase 2: climbing in anguish, then choked down through Em7b5 -> A7.
		{{"F3", 1.5, 0.60, 0.99}, {"A3", 0.5, 0.62, 0.99}, {"D4", 1.5, 0.68, 0.99}, {"C4", 0.5, 0.62, 0.98}},
		{{"Bb3", 1.5, 0.64, 0.99}, {"A3", 0.5, 0.60, 0.98}, {"G3", 1.5, 0.58, 0.99}, {"Bb3", 0.5, 0.60, 0.98}},
		{{"A3", 0.5, 0.64, 0.99}, {"G3", 1.5, 0.60, 0.99}, {"F3", 1.0, 0.56, 0.98}, {"E3", 1.0, 0.52, 0.98}},
		{{"D3", 1.5, 0.56, 0.99}, {"C#3", 1.5, 0.58, 0.92}, {"", 0.5, 0, 0}, {"A3", 0.5, 0.60, 1.00}},
		// Phrase 3: memories flooding back, rising to F4 before the climax.
		{{"D4", 1.5, 0.68, 0.99}, {"C4", 0.5, 0.64, 0.98}, {"A3", 1.5, 0.66, 0.99}, {"D4", 0.5, 0.68, 0.99}},
		{{"F4", 1.5, 0.74, 0.99}, {"E4", 0.5, 0.70, 0.98}, {"D4", 1.5, 0.68, 0.99}, {"Bb3", 0.5, 0.64, 0.98}},
		{{"D4", 1.0, 0.70, 0.99}, {"Bb3", 1.0, 0.68, 0.99}, {"G3", 1.0, 0.70, 0.99}, {"Bb3", 1.0, 0.74, 0.99}},
		{{"A3", 1.5, 0.74, 0.99}, {"G3", 0.5, 0.72, 0.98}, {"E3", 1.0, 0.76, 0.99}, {"A3", 1.0, 0.80, 0.99}},
	}

	// Sparse high piano reflections answering the cello during the verse.
	verseRightEcho = [][]lineNote{
		{{"", 2.5, 0, 0}, {"E5", 1.5, 0.46, 0.94}},
		{{"", 2.5, 0, 0}, {"F5", 1.5, 0.46, 0.92}},
		{{"", 2.0, 0, 0}, {"A4", 0.5, 0.44, 0.90}, {"D5", 1.5, 0.48, 0.92}},
		{{"", 2.0, 0, 0}, {"E5", 1.0, 0.48, 0.90}, {"C#5", 1.0, 0.46, 0.88}},
		{{"", 2.5, 0, 0}, {"A5", 1.0, 0.50, 0.92}, {"F5", 0.5, 0.46, 0.90}},
		{{"", 2.5, 0, 0}, {"D5", 1.5, 0.48, 0.92}},
		{{"", 2.0, 0, 0}, {"Bb4", 1.0, 0.48, 0.92}, {"G4", 1.0, 0.46, 0.90}},
		{{"", 1.5, 0, 0}, {"E5", 1.5, 0.50, 0.90}, {"C#5", 1.0, 0.48, 0.88}},
		{{"", 1.0, 0, 0}, {"F5", 1.5, 0.54, 0.94}, {"E5", 0.5, 0.50, 0.92}, {"D5", 1.0, 0.52, 0.92}},
		{{"", 1.0, 0, 0}, {"A5", 1.5, 0.56, 0.94}, {"G5", 1.5, 0.54, 0.92}},
		{{"", 0.5, 0, 0}, {"Bb5", 1.5, 0.58, 0.94}, {"G5", 1.0, 0.56, 0.92}, {"E5", 1.0, 0.58, 0.92}},
		{{"A5", 1.5, 0.60, 0.94}, {"G5", 0.5, 0.58, 0.92}, {"E5", 1.0, 0.60, 0.92}, {"C#5", 1.0, 0.62, 0.92}},
	}

	// Viola enters on Verse bars 8..11 (global bars 16..19).
	verseViolaLine = [][]lineNote{
		{{"F3", 2.0, 0.44, 0.99}, {"A3", 2.0, 0.48, 0.99}},
		{{"Bb3", 2.0, 0.50, 0.99}, {"A3", 1.0, 0.48, 0.98}, {"G3", 1.0, 0.48, 0.98}},
		{{"G3", 2.0, 0.52, 0.99}, {"E3", 1.0, 0.54, 0.98}, {"G3", 1.0, 0.56, 0.99}},
		{{"D4", 2.0, 0.58, 0.99}, {"C#4", 1.0, 0.60, 0.99}, {"E4", 1.0, 0.64, 0.99}},
	}

	// Climax violin: high register weeping with appoggiaturas, minor-6th leaps,
	// Neapolitan flat-2 (Eb6), tritone tear (Bb5 -> E6), and sudden exhaustion.
	climaxViolinLine = [][]lineNote{
		// Wave 1: floodgates open (follows beat 3.5 A4 pickup from bar 19).
		{{"F5", 1.5, 0.74, 0.99}, {"E5", 0.5, 0.70, 0.98}, {"F5", 0.5, 0.74, 0.99}, {"A5", 1.5, 0.80, 0.99}},
		{{"Bb5", 0.5, 0.82, 0.99}, {"A5", 1.5, 0.76, 0.99}, {"F5", 1.0, 0.70, 0.98}, {"D5", 1.0, 0.68, 0.98}},
		{{"G5", 0.5, 0.72, 0.99}, {"Bb5", 1.0, 0.80, 0.99}, {"C6", 0.5, 0.82, 0.99}, {"D6", 1.5, 0.84, 0.99}, {"Bb5", 0.5, 0.76, 0.98}},
		{{"A5", 1.0, 0.80, 0.99}, {"G5", 0.5, 0.76, 0.98}, {"E5", 0.5, 0.74, 0.98}, {"Bb5", 1.25, 0.84, 0.98}, {"A5", 0.5, 0.78, 0.92}, {"", 0.25, 0, 0}},
		// Wave 2: peak breakdown — Dm9 -> Neapolitan Eb/G -> Dm/A - A7b9 -> deceptive Bbmaj7.
		{{"D6", 1.5, 0.84, 0.99}, {"E6", 0.5, 0.86, 0.99}, {"F6", 1.5, 0.88, 0.99}, {"E6", 0.5, 0.82, 0.98}},
		{{"G6", 1.5, 0.90, 0.99}, {"F6", 0.5, 0.84, 0.99}, {"Eb6", 1.5, 0.88, 0.99}, {"D6", 0.5, 0.82, 0.98}},
		{{"F6", 1.0, 0.90, 0.99}, {"E6", 0.5, 0.86, 0.99}, {"D6", 0.5, 0.84, 0.99}, {"Bb5", 0.5, 0.86, 0.99}, {"E6", 0.75, 0.90, 0.99}, {"D6", 0.25, 0.84, 0.99}, {"C#6", 0.5, 0.88, 1.00}},
		{{"D6", 2.0, 0.84, 0.99}, {"A5", 1.5, 0.74, 0.98}, {"F5", 0.5, 0.68, 0.96}},
		// Wave 3: aftershock and sudden drop.
		{{"A5", 0.5, 0.72, 0.99}, {"Bb5", 1.0, 0.76, 0.99}, {"A5", 0.5, 0.70, 0.98}, {"G5", 1.0, 0.66, 0.98}, {"F5", 1.0, 0.62, 0.98}},
		{{"G5", 1.0, 0.68, 0.99}, {"F5", 0.5, 0.64, 0.98}, {"E5", 0.5, 0.60, 0.98}, {"Bb5", 1.0, 0.70, 0.98}, {"G5", 1.0, 0.60, 0.94}},
		{{"E5", 1.0, 0.54, 0.98}, {"D5", 2.0, 0.46, 0.96}, {"A4", 1.0, 0.40, 0.96}},
		{{"Bb4", 1.0, 0.42, 0.96}, {"A4", 1.5, 0.34, 0.88}, {"", 1.5, 0, 0}},
	}

	// Climax cello: impassioned bass foundation and rising counter-voice (>= C2).
	climaxCelloLine = [][]lineNote{
		{{"D2", 2.0, 0.72, 0.99}, {"A2", 1.0, 0.70, 0.99}, {"D3", 1.0, 0.74, 0.99}},
		{{"Bb2", 2.0, 0.72, 0.99}, {"F2", 1.0, 0.68, 0.99}, {"D3", 1.0, 0.72, 0.99}},
		{{"G2", 2.0, 0.74, 0.99}, {"D3", 1.0, 0.74, 0.99}, {"F3", 1.0, 0.76, 0.99}},
		{{"C#3", 2.0, 0.76, 0.99}, {"A2", 1.0, 0.78, 0.99}, {"G2", 1.0, 0.80, 0.99}},
		{{"D2", 1.5, 0.80, 0.99}, {"A2", 0.5, 0.78, 0.99}, {"F3", 1.0, 0.82, 0.99}, {"E3", 1.0, 0.80, 0.99}},
		{{"G2", 2.0, 0.84, 0.99}, {"Eb3", 1.0, 0.86, 0.99}, {"Bb2", 1.0, 0.82, 0.99}},
		{{"A2", 2.0, 0.86, 0.99}, {"G2", 1.0, 0.86, 0.99}, {"E2", 1.0, 0.84, 0.99}},
		{{"Bb2", 2.0, 0.80, 0.99}, {"F2", 1.0, 0.74, 0.99}, {"D2", 1.0, 0.70, 0.98}},
		{{"G2", 2.0, 0.72, 0.99}, {"D3", 2.0, 0.68, 0.98}},
		{{"E2", 2.0, 0.68, 0.99}, {"C#3", 2.0, 0.66, 0.96}},
		{{"A2", 4.0, 0.50, 0.96}},
		{{"A2", 2.5, 0.40, 0.88}, {"", 1.5, 0, 0}},
	}

	// Climax viola: dark inner voice gluing cello and violin.
	climaxViolaLine = [][]lineNote{
		{{"A3", 2.0, 0.62, 0.99}, {"D4", 2.0, 0.66, 0.99}},
		{{"D4", 2.0, 0.64, 0.99}, {"C4", 1.0, 0.60, 0.98}, {"A3", 1.0, 0.58, 0.98}},
		{{"Bb3", 2.0, 0.66, 0.99}, {"A3", 1.0, 0.64, 0.98}, {"G3", 1.0, 0.64, 0.98}},
		{{"E4", 2.0, 0.68, 0.99}, {"C#4", 1.0, 0.70, 0.98}, {"E4", 1.0, 0.72, 0.99}},
		{{"F4", 2.0, 0.74, 0.99}, {"A4", 2.0, 0.76, 0.99}},
		{{"Bb4", 2.0, 0.78, 0.99}, {"G4", 2.0, 0.76, 0.99}},
		{{"A4", 2.0, 0.80, 0.99}, {"G4", 1.0, 0.78, 0.99}, {"E4", 1.0, 0.76, 0.99}},
		{{"F4", 2.0, 0.72, 0.99}, {"D4", 2.0, 0.66, 0.98}},
		{{"D4", 2.0, 0.64, 0.99}, {"C4", 2.0, 0.60, 0.98}},
		{{"Bb3", 2.0, 0.60, 0.99}, {"G3", 2.0, 0.56, 0.96}},
		{{"E4", 2.0, 0.44, 0.96}, {"D4", 2.0, 0.38, 0.94}},
		{{"C#4", 2.5, 0.34, 0.86}, {"", 1.5, 0, 0}},
	}

	// Coda right-hand fragments: recalling the intro sigh, increasingly hollow,
	// resting on the unresolved E5 over Dm(add9).
	codaRightLine = [][]lineNote{
		{{"", 1.0, 0, 0}, {"A5", 1.0, 0.50, 0.92}, {"Bb5", 0.5, 0.52, 0.92}, {"A5", 1.5, 0.46, 0.92}},
		{{"F5", 2.0, 0.46, 0.92}, {"E5", 1.0, 0.42, 0.90}, {"", 1.0, 0, 0}},
		{{"", 0.5, 0, 0}, {"A4", 1.0, 0.44, 0.92}, {"Bb4", 1.5, 0.46, 0.92}, {"A4", 1.0, 0.40, 0.90}},
		{{"D5", 1.5, 0.42, 0.92}, {"C#5", 1.5, 0.38, 0.88}, {"", 1.0, 0, 0}},
		{{"", 1.0, 0, 0}, {"A5", 1.5, 0.42, 0.94}, {"F5", 1.5, 0.38, 0.92}},
		{{"", 0.5, 0, 0}, {"E5", 2.0, 0.40, 0.94}, {"D5", 1.0, 0.36, 0.90}, {"", 0.5, 0, 0}},
		{{"", 1.5, 0, 0}, {"A4", 1.0, 0.34, 0.94}, {"E5", 1.5, 0.36, 0.96}},
		{{"", 1.5, 0, 0}, {"E5", 2.5, 0.28, 0.96}},
	}
)

// Composition builds the deterministic D minor heartbreak composition with all
// cross-bar harmony and voice leading precomputed before rendering.
func Composition() audio.Composition {
	intro := precomputeHarmony(introChords)
	verse := precomputeHarmony(verseChords)
	climax := precomputeHarmony(climaxChords)
	coda := precomputeHarmony(codaChords)

	return audio.Composition{
		Tempo:    baseTempoBPM,
		Meter:    audio.Meter{Beats: 4, Unit: 4},
		Bars:     totalBars,
		Tracks:   []*audio.Track{pianoLeft, pianoRight, cello, viola, violin, slowStrings},
		Phrasing: audio.Phrasing{Bars: 4, Rubato: 0.045, Swell: 0.10},
		FadeIn:   60 * time.Millisecond,
		Tail:     4 * time.Second,
		Loudness: -16,
		Seed:     42,
		Compose: func(s *audio.Sheet, b audio.Bar) {
			b.Sequence(introStart, introBars, func(b audio.Bar) {
				composeIntro(s, b, intro[b.Index])
			})
			b.Sequence(verseStart, verseBars, func(b audio.Bar) {
				composeVerse(s, b, verse[b.Index])
			})
			b.Sequence(climaxStart, climaxBars, func(b audio.Bar) {
				composeClimax(s, b, climax[b.Index])
			})
			b.Sequence(codaStart, codaBars, func(b audio.Bar) {
				composeCoda(s, b, coda[b.Index])
			})
		},
	}
}

// composeIntro writes sparse, breathless solo piano with unresolved harmonies.
func composeIntro(s *audio.Sheet, b audio.Bar, h barHarmony) {
	vel := b.Interpolate([]float64{0, 4, 7}, []float64{0.42, 0.49, 0.40})
	if h.split {
		playSparseHalf(s, 0, h.bass1, h.piano1, vel)
		if b.Index == introBars-1 {
			// Hold the final A7b9 briefly, then leave silence before the cello enters.
			playSparseHalfShort(s, 2, h.bass2, h.piano2, vel*0.92, 1.5)
			s.Pedal(pianoLeft, 0, 1.92)
			s.Pedal(pianoLeft, 2.0, 3.45)
			s.Pedal(pianoRight, 0, 1.92)
			s.Pedal(pianoRight, 2.0, 3.45)
			// Cello breathes in quietly on beat 3.5 as an anacrusis into the verse.
			s.Note(cello, 3.5, 0.52, theory.Note("A2"), 0.42)
		} else {
			playSparseHalf(s, 2, h.bass2, h.piano2, vel*0.95)
			s.Pedal(pianoLeft, 0, 1.92)
			s.Pedal(pianoLeft, 2.0, 3.92)
			s.Pedal(pianoRight, 0, 1.92)
			s.Pedal(pianoRight, 2.0, 3.92)
		}
	} else {
		playSparseBar(s, h.bass1, h.piano1, vel)
		s.Pedal(pianoLeft, 0, b.Beats-0.08)
		s.Pedal(pianoRight, 0, b.Beats-0.08)
	}
	playLine(s, pianoRight, 0, introRightLine[b.Index], 1.0)
}

// composeVerse brings in the chest-register cello over a descending lament bass,
// gradually adding viola and soft slow strings in its final four bars.
func composeVerse(s *audio.Sheet, b audio.Bar, h barHarmony) {
	if b.Index == 8 {
		s.Tempo(0, 63)
	}

	pianoVel := b.Interpolate([]float64{0, 7, 11}, []float64{0.48, 0.56, 0.68})
	if b.Index < 8 {
		// Gentle breathing arpeggio under solo cello.
		if h.split {
			playLamentHalf(s, 0, h.bass1, h.piano1, pianoVel)
			playLamentHalf(s, 2, h.bass2, h.piano2, pianoVel*1.03)
			s.Pedal(pianoLeft, 0, 1.92)
			s.Pedal(pianoLeft, 2.0, 3.92)
			s.Pedal(pianoRight, 0, 1.92)
			s.Pedal(pianoRight, 2.0, 3.92)
		} else {
			playLamentBar(s, h.bass1, h.piano1, pianoVel, false)
			s.Pedal(pianoLeft, 0, b.Beats-0.08)
			s.Pedal(pianoRight, 0, b.Beats-0.08)
		}
	} else {
		// Continuous eighth-note motion as memories swell toward the climax.
		if h.split {
			playFlowingHalf(s, 0, h.bass1, h.piano1, pianoVel, false)
			playFlowingHalf(s, 2, h.bass2, h.piano2, pianoVel*1.06, b.Index == 11)
			s.Pedal(pianoLeft, 0, 1.92)
			s.Pedal(pianoLeft, 2.0, 3.92)
			s.Pedal(pianoRight, 0, 1.92)
			s.Pedal(pianoRight, 2.0, 3.92)
		} else {
			playLamentBar(s, h.bass1, h.piano1, pianoVel, true)
			s.Pedal(pianoLeft, 0, b.Beats-0.08)
			s.Pedal(pianoRight, 0, b.Beats-0.08)
		}

		// Viola and subtle slow strings enter for bars 16..19.
		playLine(s, viola, 0, verseViolaLine[b.Index-8], 1.0)
		padVel := b.Interpolate([]float64{8, 11}, []float64{0.30, 0.52})
		playStringPad(s, b, h, padVel, b.Beats-0.04)

		// Violin pickup launching into the climax.
		if b.Index == verseBars-1 {
			s.Note(violin, 3.5, 0.52, theory.Note("A4"), 0.62)
		}
	}

	playLine(s, cello, 0, verseCelloLine[b.Index], 1.0)
	playLine(s, pianoRight, 0, verseRightEcho[b.Index], 1.0)
}

// composeClimax unleashes the full ensemble at 66 BPM, peaking on the Neapolitan
// Eb/G and cadential Dm/A -> A7b9 before collapsing suddenly on bars 30..31.
func composeClimax(s *audio.Sheet, b audio.Bar, h barHarmony) {
	switch b.Index {
	case 0:
		s.Tempo(0, 66)
	case 10:
		s.Tempo(0, 61)
	}

	playLine(s, violin, 0, climaxViolinLine[b.Index], 1.0)
	playLine(s, cello, 0, climaxCelloLine[b.Index], 1.0)
	playLine(s, viola, 0, climaxViolaLine[b.Index], 1.0)

	if b.Index < 10 {
		// Surging piano octaves + flowing arpeggio waves and dark string undertow.
		pianoVel := b.Interpolate([]float64{0, 5, 6, 9}, []float64{0.70, 0.84, 0.88, 0.66})
		padVel := b.Interpolate([]float64{0, 5, 6, 9}, []float64{0.54, 0.74, 0.78, 0.52})
		peak := b.Index >= 4 && b.Index <= 7

		if h.split {
			playFlowingHalf(s, 0, h.bass1, h.piano1, pianoVel, peak)
			playFlowingHalf(s, 2, h.bass2, h.piano2, pianoVel*1.04, peak)
			playClimaxRight(s, 0, 2, h.piano1, pianoVel*0.90)
			playClimaxRight(s, 2, 2, h.piano2, pianoVel*0.94)
			s.Pedal(pianoLeft, 0, 1.92)
			s.Pedal(pianoLeft, 2.0, 3.92)
			s.Pedal(pianoRight, 0, 1.92)
			s.Pedal(pianoRight, 2.0, 3.92)
		} else {
			playClimaxBar(s, h.bass1, h.piano1, pianoVel, peak)
			playClimaxRight(s, 0, 4, h.piano1, pianoVel*0.90)
			s.Pedal(pianoLeft, 0, b.Beats-0.08)
			s.Pedal(pianoRight, 0, b.Beats-0.08)
		}
		playStringPad(s, b, h, padVel, b.Beats-0.04)
		return
	}

	// Sudden collapse (bars 30 and 31): stripped back, stunned, then cut to silence.
	if b.Index == 10 {
		playStringPad(s, b, h, 0.30, b.Beats-0.05)
		s.Note(pianoLeft, 0, 3.8, h.bass1, 0.54)
		s.Note(pianoLeft, 0, 3.8, h.bass1+12, 0.48)
		s.Chord(pianoLeft, 1.0, 2.8, h.piano1.Notes, 0.46)
		s.Melody(pianoRight, 0,
			audio.Step{Pitches: []int{theory.Note("A4")}, Beats: 1.0, Velocity: 0.52, Gate: 0.94},
			audio.Step{Pitches: []int{theory.Note("E4")}, Beats: 1.5, Velocity: 0.46, Gate: 0.94},
			audio.Step{Pitches: []int{theory.Note("D4")}, Beats: 1.5, Velocity: 0.42, Gate: 0.92},
		)
		s.Pedal(pianoLeft, 0, b.Beats-0.08)
		s.Pedal(pianoRight, 0, b.Beats-0.08)
		return
	}

	// Bar 31: dying A7b9 cuts at beat 2.5, leaving one fragile E5 in the silence.
	playStringPad(s, b, h, 0.22, 2.45)
	s.Note(pianoLeft, 0, 2.3, h.bass1, 0.46)
	s.Chord(pianoLeft, 0, 2.3, h.piano1.Notes, 0.42)
	s.Pedal(pianoLeft, 0, 2.4)
	s.Pedal(pianoRight, 0, 3.85)
	s.Note(pianoRight, 2.5, 1.35, theory.Note("E5"), 0.42)
}

// composeCoda slows in stages (58 -> 52 -> 46 BPM), stripping away the strings
// until only sparse piano fragments and a whisper-soft cello pedal dissolve on
// an unresolved Dm(add9).
func composeCoda(s *audio.Sheet, b audio.Bar, h barHarmony) {
	switch b.Index {
	case 0:
		s.Tempo(0, 58)
	case 2:
		s.Tempo(0, 52)
	case 4:
		s.Tempo(0, 46)
	}

	// SlowStrings lingers barely audibly on bars 32..33, then disappears.
	if b.Index <= 1 {
		padVel := b.Interpolate([]float64{0, 1}, []float64{0.24, 0.16})
		playStringPad(s, b, h, padVel, b.Beats-0.06)
	}

	// Cello fades out across bars 32..35, rests in solitude on bars 36..37, and
	// breathes one final whisper-soft low D2 pedal across bars 38..39.
	switch b.Index {
	case 0:
		s.Note(cello, 0, 3.85, theory.Note("A2"), 0.30)
	case 1:
		s.Note(cello, 0, 3.85, theory.Note("F2"), 0.24)
	case 2:
		s.Note(cello, 0, 3.85, theory.Note("G2"), 0.20)
	case 3:
		s.Note(cello, 0, 3.55, theory.Note("A2"), 0.16)
	case 6:
		s.Note(cello, 0.25, 3.70, theory.Note("D2"), 0.11)
	case 7:
		s.Note(cello, 0, 3.50, theory.Note("D2"), 0.08)
	}

	// Final two bars settle on an open Dm(add9) left unresolved on E5.
	if b.Index == 6 {
		s.Note(pianoLeft, 0, 3.9, theory.Note("D2"), 0.30)
		s.Note(pianoLeft, 0.5, 3.4, theory.Note("A2"), 0.27)
		s.Note(pianoLeft, 1.25, 2.65, theory.Note("F3"), 0.24)
		s.Note(pianoRight, 1.5, 2.4, theory.Note("E4"), 0.25)
		s.Pedal(pianoLeft, 0, b.Beats-0.08)
		s.Pedal(pianoRight, 0, b.Beats-0.08)
		playLine(s, pianoRight, 0, codaRightLine[b.Index], 0.85)
		return
	}
	if b.Index == 7 {
		s.Chord(pianoLeft, 0, 3.9, notes("D2", "A2"), 0.25)
		s.Chord(pianoRight, 0, 3.9, notes("D4", "E4", "F4", "A4"), 0.24)
		s.Pedal(pianoLeft, 0, b.Beats-0.08)
		s.Pedal(pianoRight, 0, b.Beats-0.08)
		playLine(s, pianoRight, 0, codaRightLine[b.Index], 0.85)
		return
	}

	vel := b.Interpolate([]float64{0, 5}, []float64{0.44, 0.35})
	if h.split {
		playSparseHalf(s, 0, h.bass1, h.piano1, vel)
		playSparseHalf(s, 2, h.bass2, h.piano2, vel*0.92)
		s.Pedal(pianoLeft, 0, 1.92)
		s.Pedal(pianoLeft, 2.0, 3.92)
		s.Pedal(pianoRight, 0, 1.92)
		s.Pedal(pianoRight, 2.0, 3.92)
	} else {
		playSparseBar(s, h.bass1, h.piano1, vel)
		s.Pedal(pianoLeft, 0, b.Beats-0.08)
		s.Pedal(pianoRight, 0, b.Beats-0.08)
	}
	playLine(s, pianoRight, 0, codaRightLine[b.Index], 1.0)
}

// playLine writes a slice of lineNotes on track starting at beat.
func playLine(s *audio.Sheet, track *audio.Track, beat float64, line []lineNote, scale float64) {
	steps := make([]audio.Step, len(line))
	for i, n := range line {
		if n.pitch == "" {
			steps[i] = audio.Rest(n.beats)
			continue
		}
		steps[i] = audio.Step{
			Pitches:  []int{theory.Note(n.pitch)},
			Beats:    n.beats,
			Velocity: clamp01(n.velocity * scale),
			Gate:     n.gate,
		}
	}
	s.Melody(track, beat, steps...)
}

// playSparseBar writes a quiet, spacious three-attack piano texture with room to breathe.
func playSparseBar(s *audio.Sheet, bass int, ch theory.Chord, vel float64) {
	s.Note(pianoLeft, 0, 3.85, bass, vel)
	tones := upperTones(bass, ch.Notes)
	if len(tones) > 0 {
		s.Note(pianoLeft, 1.0, 2.8, tones[0], vel*0.86)
	}
	if len(tones) > 1 {
		s.Note(pianoLeft, 2.5, 1.35, tones[1], vel*0.80)
	}
	if len(tones) > 2 {
		s.Note(pianoLeft, 3.0, 0.9, tones[2], vel*0.72)
	}
}

// playSparseHalf writes a sparse two-beat piano chord for split bars.
func playSparseHalf(s *audio.Sheet, start float64, bass int, ch theory.Chord, vel float64) {
	playSparseHalfShort(s, start, bass, ch, vel, 1.9)
}

func playSparseHalfShort(s *audio.Sheet, start float64, bass int, ch theory.Chord, vel, length float64) {
	s.Note(pianoLeft, start, length, bass, vel)
	tones := upperTones(bass, ch.Notes)
	if len(tones) > 0 {
		s.Note(pianoLeft, start+0.5, max(0.4, length-0.5), tones[0], vel*0.84)
	}
	if len(tones) > 1 && length >= 1.2 {
		s.Chord(pianoLeft, start+1.0, max(0.35, length-1.0), tones[1:min(len(tones), 3)], vel*0.78)
	}
}

// playLamentBar writes a lyrical left-hand arpeggio anchored on the explicit lament bass.
// When continuous is false it leaves a subtle breath at beat 3.5 so the bar never feels mechanical.
func playLamentBar(s *audio.Sheet, bass int, ch theory.Chord, vel float64, continuous bool) {
	pool := arpeggioPool(bass, ch.Notes)
	s.Note(pianoLeft, 0, 3.85, bass, vel*1.04)
	steps := []float64{0.5, 1.0, 1.5, 2.0, 2.5, 3.0}
	if continuous {
		steps = append(steps, 3.5)
	}
	for i, beat := range steps {
		pitch := pool[(i+1)%len(pool)]
		v := vel * 0.84
		if beat == 2.0 {
			v = vel * 0.92
		}
		s.Note(pianoLeft, beat, 0.48, pitch, v)
	}
}

func playLamentHalf(s *audio.Sheet, start float64, bass int, ch theory.Chord, vel float64) {
	pool := arpeggioPool(bass, ch.Notes)
	s.Note(pianoLeft, start, 1.9, bass, vel*1.04)
	for i, off := range []float64{0.5, 1.0, 1.5} {
		s.Note(pianoLeft, start+off, 0.46, pool[(i+1)%len(pool)], vel*0.84)
	}
}

func playFlowingHalf(s *audio.Sheet, start float64, bass int, ch theory.Chord, vel float64, doubleOctave bool) {
	pool := arpeggioPool(bass, ch.Notes)
	s.Note(pianoLeft, start, 1.9, bass, vel*1.06)
	if doubleOctave && bass+12 <= theory.MaxMIDI {
		s.Note(pianoLeft, start, 1.9, bass+12, vel*0.92)
	}
	for i, off := range []float64{0.5, 1.0, 1.5} {
		s.Note(pianoLeft, start+off, 0.48, pool[(i+1)%len(pool)], vel*0.86)
	}
}

// playClimaxBar drives the left hand with resonant bass octaves and surging
// rolling eighth-note waves.
func playClimaxBar(s *audio.Sheet, bass int, ch theory.Chord, vel float64, peak bool) {
	pool := arpeggioPool(bass, ch.Notes)
	s.Note(pianoLeft, 0, 3.85, bass, vel*1.08)
	if peak && bass+12 <= theory.MaxMIDI {
		s.Note(pianoLeft, 0, 3.85, bass+12, vel*0.96)
	}
	for i := 1; i < 8; i++ {
		beat := float64(i) * 0.5
		pitch := pool[i%len(pool)]
		v := vel * 0.84
		if i == 4 {
			v = vel * 0.94
		}
		s.Note(pianoLeft, beat, 0.48, pitch, v)
	}
}

// playClimaxRight adds warm mid-high piano chord swells and off-beat currents
// without fighting the high violin register.
func playClimaxRight(s *audio.Sheet, start, length float64, ch theory.Chord, vel float64) {
	// Keep piano right voicings in C4..C5 so violin owns D5..G6 cleanly.
	voicing := make([]int, 0, len(ch.Notes))
	for _, n := range ch.Notes {
		p := theory.TransposeToRange(n, theory.Note("C4"), theory.Note("C5"))
		voicing = append(voicing, p)
	}
	s.Chord(pianoRight, start, min(1.85, length-0.1), voicing, vel*0.82)
	if length >= 4 && len(voicing) >= 3 {
		s.Note(pianoRight, start+1.5, 0.45, voicing[len(voicing)-1], vel*0.72)
		s.Chord(pianoRight, start+2.0, 1.85, voicing, vel*0.76)
		s.Note(pianoRight, start+3.5, 0.45, voicing[len(voicing)-2], vel*0.68)
	}
}

// playStringPad holds voice-led SlowStrings chords in [G3, D5] to stay clear of
// both the low bass and high solo violin.
func playStringPad(s *audio.Sheet, b audio.Bar, h barHarmony, vel, length float64) {
	if h.split && length > 2 {
		s.Chord(slowStrings, 0, 1.96, h.strings1.Notes, vel)
		s.Chord(slowStrings, 2, max(0.2, length-2), h.strings2.Notes, vel*1.04)
		return
	}
	s.Chord(slowStrings, 0, length, h.strings1.Notes, vel)
}

// precomputeHarmony parses every chord in a section and applies smooth voice
// leading for both the piano mid-register and the slow strings bed.
func precomputeHarmony(specs []chordSpec) []barHarmony {
	var flat []theory.Chord
	for _, sp := range specs {
		flat = append(flat, mustChord(sp.first))
		if sp.second != "" {
			flat = append(flat, mustChord(sp.second))
		}
	}
	pianoVoiced := theory.VoiceLeadProgression(flat, theory.Note("D3"), theory.Note("G4"))
	stringVoiced := theory.VoiceLeadProgression(flat, theory.Note("G3"), theory.Note("D5"))

	out := make([]barHarmony, len(specs))
	idx := 0
	for i, sp := range specs {
		h := barHarmony{
			piano1:   pianoVoiced[idx],
			strings1: stringVoiced[idx],
			bass1:    theory.Note(sp.bass1),
		}
		idx++
		if sp.second != "" {
			h.split = true
			h.piano2 = pianoVoiced[idx]
			h.strings2 = stringVoiced[idx]
			h.bass2 = theory.Note(sp.bass2)
			idx++
		}
		out[i] = h
	}
	return out
}

// mustChord parses a chord symbol, extending theory.ParseChord with altered
// dominant flat-9 chords such as "A7b9" voiced cleanly as dim7 over root bass.
func mustChord(symbol string) theory.Chord {
	if strings.HasSuffix(symbol, "7b9") {
		rootName := strings.TrimSuffix(symbol, "7b9")
		rootPC, err := theory.ParsePitchClass(rootName)
		if err != nil {
			panic(fmt.Errorf("invalid 7b9 chord %q: %w", symbol, err))
		}
		// Upper structure {3, 5, b7, b9} over the root bass avoids muddy minor-2nd
		// root/b9 clashes while preserving full dominant flat-9 tension.
		base := (4 + 1) * 12
		return theory.Chord{
			Root:    rootPC,
			Bass:    rootPC,
			Quality: theory.ChordDominant7,
			Notes: []int{
				base + rootPC + 4,  // major 3rd (C#)
				base + rootPC + 7,  // perfect 5th (E)
				base + rootPC + 10, // minor 7th (G)
				base + rootPC + 13, // flat 9th (Bb)
			},
		}
	}
	ch, err := theory.ParseChord(symbol, 4)
	if err != nil {
		panic(fmt.Errorf("invalid chord %q: %w", symbol, err))
	}
	return ch
}

// arpeggioPool builds a rising-and-falling pitch sequence from bass through
// the voiced chord tones.
func arpeggioPool(bass int, chordNotes []int) []int {
	upper := upperTones(bass, chordNotes)
	pool := make([]int, 0, len(upper)*2+2)
	pool = append(pool, bass)
	if fifth := bass + 7; len(upper) > 0 && fifth < upper[0] && hasPitchClass(chordNotes, fifth) {
		pool = append(pool, fifth)
	}
	pool = append(pool, upper...)
	for i := len(pool) - 2; i >= 1; i-- {
		pool = append(pool, pool[i])
	}
	return pool
}

func hasPitchClass(chordNotes []int, midi int) bool {
	pc := ((midi % 12) + 12) % 12
	for _, n := range chordNotes {
		if ((n%12)+12)%12 == pc {
			return true
		}
	}
	return false
}

// upperTones returns chord tones placed strictly above bass.
func upperTones(bass int, chordNotes []int) []int {
	out := make([]int, 0, len(chordNotes))
	for _, n := range chordNotes {
		p := n
		for p <= bass+2 && p+12 <= theory.MaxMIDI {
			p += 12
		}
		out = append(out, p)
	}
	return out
}

func notes(names ...string) []int {
	out := make([]int, len(names))
	for i, n := range names {
		out[i] = theory.Note(n)
	}
	return out
}

func clamp01(v float64) float64 {
	return min(max(v, 0.05), 1.0)
}
