// Command lanterns renders "Lanterns", a short chamber piece for piano,
// harp, cello and strings, to dist/lanterns.wav, or the path given: .m4a
// or .mp3 encode it through nsgo-media. It is phrased in four-bar
// phrases, mastered to the default loudness, and slows into its coda.
package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
)

func main() {
	path := "dist/lanterns.wav"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := audio.Audio(context.Background(), lanterns(), path, audio.Options{}); err != nil {
		log.Fatal(err)
	}
}

var (
	left = &audio.Track{Name: "piano left", Instrument: audio.Piano, Volume: 0.72, Pan: -0.12, Reverb: 0.36,
		Humanize: audio.Humanize{Timing: 0.015, Length: 0.015, Velocity: 0.04, Roll: 0.02, Accent: 0.05}}
	right = &audio.Track{Name: "piano right", Instrument: audio.Piano, Volume: 0.92, Pan: 0.1, Reverb: 0.4,
		Humanize: audio.Humanize{Timing: 0.015, Velocity: 0.04, Roll: 0.03, Lead: 0.02}}
	harp = &audio.Track{Name: "harp", Instrument: audio.Harp, Volume: 0.5, Pan: -0.35, Reverb: 0.5,
		Humanize: audio.Humanize{Timing: 0.01, Velocity: 0.05}}
	cello = &audio.Track{Name: "cello", Instrument: audio.Cello, Volume: 0.5, Pan: 0.25, Reverb: 0.42,
		Humanize: audio.Humanize{Timing: 0.01, Velocity: 0.03}}
	strings = &audio.Track{Name: "strings", Instrument: audio.SlowStrings, Volume: 0.34, Reverb: 0.55,
		Humanize: audio.Humanize{Timing: 0.01, Velocity: 0.03}}
)

// rest is the degree of a silent note.
const rest = -100

// note is a melody note: a degree of the key from F4, and its beats.
type note struct {
	degree int
	beats  float64
}

// The melody, a bar to a row, each row four beats.
var (
	melodyIntro = [][]note{
		{{rest, 4}},
		{{rest, 4}},
		{{rest, 2}, {4, 1}, {5, 1}},
		{{7, 3}, {rest, 1}},
	}
	melodyA = [][]note{
		{{4, 1.5}, {5, 0.5}, {4, 1}, {2, 1}},
		{{1, 1.5}, {2, 0.5}, {4, 2}},
		{{5, 1.5}, {4, 0.5}, {2, 1}, {3, 1}},
		{{2, 2}, {4, 1}, {1, 1}},
		{{3, 1.5}, {4, 0.5}, {5, 1}, {7, 1}},
		{{6, 1}, {7, 1}, {4, 2}},
		{{5, 1.5}, {4, 0.5}, {3, 1}, {2, 1}},
		{{1, 3}, {rest, 1}},
	}
	melodyB = [][]note{
		{{5, 1}, {6, 1}, {7, 2}},
		{{7, 1.5}, {8, 0.5}, {7, 1}, {5, 1}},
		{{7, 1}, {6, 0.5}, {5, 0.5}, {4, 2}},
		{{4, 1.5}, {3, 0.5}, {1, 2}},
		{{5, 1}, {6, 1}, {7, 1}, {9, 1}},
		{{9, 1.5}, {8, 0.5}, {7, 1}, {5, 1}},
		{{7, 1.5}, {6, 0.5}, {5, 1}, {3, 1}},
		{{4, 3}, {rest, 1}},
	}
	melodyCoda = [][]note{
		{{5, 2}, {4, 2}},
		{{3, 2}, {1, 2}},
		{{7, 4}},
	}
)

// lanterns is the composition: a four-bar introduction on the harp, a
// theme on the piano, a fuller middle with strings and harp, the theme
// again with a second voice, and a coda that slows to rest.
func lanterns() audio.Composition {
	key, err := theory.NewScale("F", theory.ScaleMajor)
	if err != nil {
		log.Fatal(err)
	}
	intro := voiced("F", "Dm7", "Bbmaj7", "Csus4")
	chordsA := voiced("F", "C/E", "Dm7", "Am7", "Bbmaj7", "F/A", "Gm7", "C7")
	chordsA2 := voiced("F", "C/E", "Dm7", "Am7", "Bbmaj7", "F/A", "Gm7", "F")
	chordsB := voiced("Dm", "Bb", "F", "C", "Dm", "Bbmaj7", "Gm7", "C")
	coda := voiced("Bbmaj7", "C7", "F", "F")

	// sing plays a bar of melody on the right hand. With a chord, its long
	// notes sing over the chord's nearest tone a third to a sixth below.
	sing := func(s *audio.Sheet, row []note, velocity float64, chord *theory.Chord) {
		beat := 0.0
		for _, n := range row {
			if n.degree != rest {
				top := key.Degree(n.degree, 4)
				pitches := []int{top}
				if chord != nil && n.beats >= 1.5 {
					if below, ok := under(top, *chord); ok {
						pitches = append(pitches, below)
					}
				}
				s.Melody(right, beat, audio.Step{Pitches: pitches, Beats: n.beats, Velocity: velocity})
			}
			beat += n.beats
		}
	}
	// accompany plays a bar's chord broken on the left hand.
	accompany := func(s *audio.Sheet, b audio.Bar, chord theory.Chord, velocity float64) {
		s.Accompany(left, 0, b.Beats, chord, audio.Pattern{Style: audio.Broken, Velocity: velocity, Gate: 0.92, Pedal: true, PedalGap: 0.08})
		s.Pedal(right, 0, b.Beats-0.08)
	}
	// bass holds the chord's bass on the cello through the bar.
	bass := func(s *audio.Sheet, b audio.Bar, chord theory.Chord, velocity float64) {
		s.Note(cello, 0, b.Beats-0.05, chord.BassNote(2), velocity)
	}
	// pad holds the chord on the strings through the bar.
	pad := func(s *audio.Sheet, b audio.Bar, chord theory.Chord, velocity float64) {
		s.Chord(strings, 0, b.Beats-0.05, chord.Notes, velocity)
	}

	return audio.Composition{
		Tempo: 72, Bars: 32,
		Tracks:   []*audio.Track{left, right, harp, cello, strings},
		Phrasing: audio.Phrasing{Bars: 4, Rubato: 0.04, Swell: 0.1},
		Tail:     4 * time.Second,
		Compose: func(s *audio.Sheet, b audio.Bar) {
			b.Sequence(0, 4, func(b audio.Bar) {
				s.Accompany(harp, 0, b.Beats, up(intro[b.Index]), audio.Pattern{
					Style: audio.Arpeggio, Direction: audio.UpDown, Octaves: 2, Velocity: 0.48, Gate: 1})
				if b.Index >= 2 {
					bass(s, b, intro[b.Index], 0.36)
				}
				sing(s, melodyIntro[b.Index], 0.58, nil)
				s.Pedal(right, 0, b.Beats-0.08)
			})
			b.Sequence(4, 8, func(b audio.Bar) {
				chord := chordsA[b.Index]
				accompany(s, b, chord, b.Interpolate([]float64{0, 7}, []float64{0.48, 0.54}))
				bass(s, b, chord, 0.42)
				sing(s, melodyA[b.Index], 0.64, nil)
			})
			b.Sequence(12, 8, func(b audio.Bar) {
				chord := chordsB[b.Index]
				accompany(s, b, chord, 0.56)
				bass(s, b, chord, 0.5)
				pad(s, b, chord, b.Interpolate([]float64{0, 4, 7}, []float64{0.38, 0.5, 0.44}))
				s.Accompany(harp, 0, b.Beats, up(chord), audio.Pattern{
					Style: audio.Arpeggio, Step: 1, Octaves: 2, Velocity: 0.36, Gate: 1})
				sing(s, melodyB[b.Index], 0.72, nil)
			})
			b.Sequence(20, 8, func(b audio.Bar) {
				chord := chordsA2[b.Index]
				accompany(s, b, chord, 0.56)
				bass(s, b, chord, 0.48)
				pad(s, b, chord, b.Interpolate([]float64{0, 7}, []float64{0.46, 0.36}))
				row := melodyA[b.Index]
				if b.Index == 7 {
					row = []note{{0, 4}}
				}
				sing(s, row, 0.7, &chord)
			})
			b.Sequence(28, 4, func(b audio.Bar) {
				switch b.Index {
				case 0:
					s.Tempo(0, 66)
				case 2:
					s.Tempo(0, 60)
				}
				chord := coda[b.Index]
				bass(s, b, chord, 0.4)
				pad(s, b, chord, 0.34)
				if b.Index < len(melodyCoda) {
					accompany(s, b, chord, 0.46)
					sing(s, melodyCoda[b.Index], 0.56, &chord)
					return
				}
				// A last chord, rolled up the harp and held.
				s.Chord(left, 0, b.Beats, notes("F2", "C3", "A3"), 0.42)
				s.Chord(right, 0, b.Beats, notes("C4", "F4", "A4", "C5"), 0.44)
				s.Pedal(left, 0, b.Beats-0.1)
				s.Pedal(right, 0, b.Beats-0.1)
				s.Accompany(harp, 0, 2, up(chord), audio.Pattern{
					Style: audio.Arpeggio, Step: 0.25, Octaves: 2, Velocity: 0.34, Gate: 1})
			})
		},
	}
}

// voiced returns the chords named in octave 4, voiced to move smoothly
// between D3 and G4, under the melody.
func voiced(symbols ...string) []theory.Chord {
	chords := make([]theory.Chord, len(symbols))
	for i, s := range symbols {
		c, err := theory.ParseChord(s, 4)
		if err != nil {
			log.Fatal(err)
		}
		chords[i] = c
	}
	return theory.VoiceLeadProgression(chords, theory.Note("D3"), theory.Note("G4"))
}

// under returns the highest tone of chord from a minor third to a major
// sixth below pitch, to sing beneath it.
func under(pitch int, chord theory.Chord) (int, bool) {
	for p := pitch - 3; p >= pitch-9; p-- {
		for _, n := range chord.Notes {
			if (n-p)%12 == 0 {
				return p, true
			}
		}
	}
	return 0, false
}

// up returns chord an octave higher, for the harp.
func up(chord theory.Chord) theory.Chord {
	chord.Notes = append([]int(nil), chord.Notes...)
	for i := range chord.Notes {
		chord.Notes[i] += 12
	}
	return chord
}

// notes returns the MIDI numbers of note names.
func notes(names ...string) []int {
	out := make([]int, len(names))
	for i, n := range names {
		out[i] = theory.Note(n)
	}
	return out
}
