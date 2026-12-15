// Command kites renders "Paper Kites", a bright, bouncing piece for piano
// with glockenspiel, pizzicato, flute, strings and light percussion, to
// dist/kites.wav, or the path given: .m4a or .mp3 encode it through
// nsgo-media. It keeps a steady tempo for its groove and phrases only its
// dynamics.
package main

import (
	"context"
	"log"
	"os"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
)

func main() {
	path := "dist/kites.wav"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := audio.Audio(context.Background(), kites(), path, audio.Options{}); err != nil {
		log.Fatal(err)
	}
}

var (
	left = &audio.Track{Name: "piano left", Instrument: audio.Piano, Volume: 0.66, Pan: -0.12, Reverb: 0.22,
		Humanize: audio.Humanize{Timing: 0.008, Velocity: 0.05, Accent: 0.08}}
	right = &audio.Track{Name: "piano right", Instrument: audio.Piano, Volume: 0.9, Pan: 0.1, Reverb: 0.26,
		Humanize: audio.Humanize{Timing: 0.008, Velocity: 0.05, Lead: 0.01, Accent: 0.05}}
	glock = &audio.Track{Name: "glockenspiel", Instrument: audio.Glockenspiel, Volume: 0.32, Pan: 0.3, Reverb: 0.4,
		Humanize: audio.Humanize{Timing: 0.006, Velocity: 0.05}}
	pizz = &audio.Track{Name: "pizzicato", Instrument: audio.Pizzicato, Volume: 0.5, Pan: -0.3, Reverb: 0.3,
		Humanize: audio.Humanize{Timing: 0.008, Velocity: 0.05}}
	flute = &audio.Track{Name: "flute", Instrument: audio.Flute, Volume: 0.42, Pan: 0.22, Reverb: 0.38,
		Humanize: audio.Humanize{Timing: 0.008, Velocity: 0.04}}
	strings = &audio.Track{Name: "strings", Instrument: audio.Strings, Volume: 0.28, Reverb: 0.45,
		Humanize: audio.Humanize{Timing: 0.01, Velocity: 0.03}}
	drums = &audio.Track{Name: "drums", Instrument: audio.Drums, Volume: 0.36, Reverb: 0.12,
		Humanize: audio.Humanize{Timing: 0.005, Velocity: 0.08}}
)

// rest is the degree of a silent note.
const rest = -100

// note is a melody note: a degree of the key from D4, and its beats.
type note struct {
	degree int
	beats  float64
}

// The melodies, a bar to a row, each row four beats.
var (
	// motif is the glockenspiel's call over the introduction, from D5.
	motif = [][]note{
		{{rest, 2}, {4, 0.5}, {2, 0.5}, {0, 1}},
		{{rest, 2}, {2, 0.5}, {0, 0.5}, {-2, 1}},
		{{rest, 2}, {0, 0.5}, {-2, 0.5}, {-4, 1}},
		{{1, 0.5}, {2, 0.5}, {4, 1}, {6, 1}, {rest, 1}},
	}
	tune = [][]note{
		{{rest, 0.5}, {7, 0.5}, {8, 0.5}, {9, 1}, {7, 0.5}, {4, 1}},
		{{9, 0.5}, {8, 0.5}, {7, 0.5}, {8, 1.5}, {rest, 1}},
		{{rest, 0.5}, {7, 0.5}, {8, 0.5}, {10, 1}, {9, 0.5}, {7, 1}},
		{{8, 1.5}, {6, 0.5}, {4, 2}},
		{{rest, 0.5}, {9, 0.5}, {9, 0.5}, {11, 1}, {9, 0.5}, {7, 1}},
		{{8, 0.5}, {7, 0.5}, {5, 0.5}, {7, 1.5}, {rest, 1}},
		{{rest, 0.5}, {8, 0.5}, {8, 0.5}, {7, 0.5}, {8, 1}, {5, 1}},
		{{6, 0.5}, {4, 0.5}, {6, 0.5}, {8, 1.5}, {rest, 1}},
	}
	// home ends the tune on the tonic.
	home   = []note{{7, 2}, {rest, 2}}
	bridge = [][]note{
		{{7, 1.5}, {5, 0.5}, {7, 1}, {10, 1}},
		{{8, 2}, {9, 1}, {8, 1}},
		{{6, 1.5}, {4, 0.5}, {6, 1}, {9, 1}},
		{{7, 2}, {5, 1}, {9, 1}},
		{{8, 1.5}, {7, 0.5}, {5, 1}, {3, 1}},
		{{4, 1}, {6, 1}, {8, 2}},
		{{9, 1.5}, {10, 0.5}, {9, 1}, {7, 1}},
		{{8, 2}, {4, 0.5}, {6, 0.5}, {8, 1}},
	}
)

// kites is the composition: a four-bar introduction, the tune three
// times around a legato bridge, each time with more of the band, and a
// short tag that ends on one bright chord.
func kites() audio.Composition {
	key, err := theory.NewScale("D", theory.ScaleMajor)
	if err != nil {
		log.Fatal(err)
	}
	intro := voiced("D", "Bm", "G", "A")
	verse := voiced("D", "D", "G", "A", "Bm", "G", "E7", "A7")
	verseEnd := voiced("D", "D", "G", "A", "Bm", "G", "A7", "D")
	bridgeChords := voiced("G", "A", "F#m", "Bm", "Em7", "A", "Gmaj7", "A7")
	tag := voiced("G", "A7", "D")

	// play writes a bar of melody on t from octave, as short or as long
	// as gate holds each note.
	play := func(s *audio.Sheet, t *audio.Track, row []note, octave int, velocity, gate float64) {
		beat := 0.0
		for _, n := range row {
			if n.degree != rest {
				s.Melody(t, beat, audio.Step{Pitches: []int{key.Degree(n.degree, octave)}, Beats: n.beats, Velocity: velocity, Gate: gate})
			}
			beat += n.beats
		}
	}
	// stride bounces the left hand: bass, chord, fifth, chord.
	stride := func(s *audio.Sheet, chord theory.Chord, velocity float64) {
		bass := chord.BassNote(2)
		s.Note(left, 0, 0.5, bass, velocity)
		s.Chord(left, 1, 0.4, chord.Notes, velocity*0.8)
		s.Note(left, 2, 0.5, bass+7, velocity*0.9)
		s.Chord(left, 3, 0.4, chord.Notes, velocity*0.8)
	}
	// plucks doubles the bass on the pizzicato strings.
	plucks := func(s *audio.Sheet, chord theory.Chord, velocity float64) {
		bass := chord.BassNote(3)
		s.Note(pizz, 0, 0.5, bass, velocity)
		s.Note(pizz, 2, 0.5, bass+7, velocity*0.9)
		s.Note(pizz, 3.5, 0.4, bass+12, velocity*0.8)
	}
	// groove plays shaker eighths, with tambourine on two and four and a
	// soft kick on one and three when full.
	groove := func(s *audio.Sheet, b audio.Bar, full bool) {
		for i := range 8 {
			v := 0.3
			if i%2 == 1 {
				v = 0.22
			}
			s.Note(drums, float64(i)*0.5, 0.25, audio.Shaker, v)
		}
		if full {
			s.Note(drums, 1, 0.5, audio.Tambourine, 0.4)
			s.Note(drums, 3, 0.5, audio.Tambourine, 0.4)
			s.Note(drums, 0, 0.5, audio.Kick, 0.45)
			s.Note(drums, 2, 0.5, audio.Kick, 0.38)
		}
	}

	return audio.Composition{
		Tempo: 152, Bars: 39,
		Tracks: []*audio.Track{left, right, glock, pizz, flute, strings, drums},
		// A groove keeps its tempo: only the dynamics are phrased.
		Phrasing: audio.Phrasing{Bars: 4, Swell: 0.08},
		Compose: func(s *audio.Sheet, b audio.Bar) {
			b.Sequence(0, 4, func(b audio.Bar) {
				stride(s, intro[b.Index], 0.6)
				play(s, glock, motif[b.Index], 5, 0.6, 0.9)
			})
			// The tune on the piano alone, then with glockenspiel and
			// pizzicato.
			b.Sequence(4, 8, func(b audio.Bar) {
				stride(s, verse[b.Index], 0.62)
				play(s, right, tune[b.Index], 4, 0.74, 0.8)
				groove(s, b, false)
			})
			b.Sequence(12, 8, func(b audio.Bar) {
				stride(s, verse[b.Index], 0.64)
				plucks(s, verse[b.Index], 0.52)
				play(s, right, tune[b.Index], 4, 0.76, 0.8)
				play(s, glock, tune[b.Index], 4, 0.5, 0.8)
				groove(s, b, false)
			})
			// The bridge sings legato on flute and piano over strings.
			b.Sequence(20, 8, func(b audio.Bar) {
				chord := bridgeChords[b.Index]
				stride(s, chord, 0.6)
				plucks(s, chord, 0.48)
				s.Chord(strings, 0, b.Beats-0.05, chord.Notes, 0.42)
				play(s, right, bridge[b.Index], 4, 0.7, 0.95)
				play(s, flute, bridge[b.Index], 4, 0.62, 0.95)
				groove(s, b, true)
			})
			// The whole band, the tune in octaves, home at last.
			b.Sequence(28, 8, func(b audio.Bar) {
				chord := verseEnd[b.Index]
				row := tune[b.Index]
				if b.Index == 7 {
					row = home
				}
				stride(s, chord, 0.68)
				plucks(s, chord, 0.56)
				s.Chord(strings, 0, b.Beats-0.05, chord.Notes, 0.36)
				play(s, right, row, 4, 0.8, 0.8)
				play(s, right, row, 3, 0.62, 0.8)
				play(s, glock, row, 4, 0.48, 0.8)
				groove(s, b, true)
				if b.Index == 0 {
					s.Note(drums, 0, 1, audio.Crash, 0.45)
				}
			})
			b.Sequence(36, 3, func(b audio.Bar) {
				if b.Index < len(tag)-1 {
					stride(s, tag[b.Index], 0.62)
					plucks(s, tag[b.Index], 0.5)
					play(s, glock, motif[b.Index+2], 5, 0.55, 0.9)
					groove(s, b, false)
					return
				}
				// One bright chord, and the glockenspiel's last word.
				chord := tag[2]
				s.Chord(left, 0, 1.5, append([]int{chord.BassNote(2)}, chord.Notes...), 0.7)
				s.Chord(right, 0, 1.5, notes("D5", "F#5", "A5", "D6"), 0.72)
				s.Note(pizz, 0, 0.5, chord.BassNote(3), 0.6)
				s.Chord(strings, 0, 1.5, chord.Notes, 0.4)
				s.Note(drums, 0, 1, audio.Crash, 0.42)
				s.Note(drums, 0, 0.5, audio.Kick, 0.5)
				s.Note(glock, 1, 2, theory.Note("D6"), 0.55)
				s.Pedal(left, 0, 2)
				s.Pedal(right, 0, 2)
			})
		},
	}
}

// voiced returns the chords named in octave 4, voiced to move smoothly
// between E3 and A4, under the tune.
func voiced(symbols ...string) []theory.Chord {
	chords := make([]theory.Chord, len(symbols))
	for i, s := range symbols {
		c, err := theory.ParseChord(s, 4)
		if err != nil {
			log.Fatal(err)
		}
		chords[i] = c
	}
	return theory.VoiceLeadProgression(chords, theory.Note("E3"), theory.Note("A4"))
}

// notes returns the MIDI numbers of note names.
func notes(names ...string) []int {
	out := make([]int, len(names))
	for i, n := range names {
		out[i] = theory.Note(n)
	}
	return out
}
