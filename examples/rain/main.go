// Command rain renders "After Rain", a lyrical solo piano piece to play
// under a video, to dist/rain.wav, or the path given: .m4a or .mp3 encode
// it through nsgo-media.
package main

import (
	"context"
	"iter"
	"log"
	"os"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
)

func main() {
	path := "dist/rain.wav"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := audio.Audio(context.Background(), rain(), path, audio.Options{}); err != nil {
		log.Fatal(err)
	}
}

var (
	left = &audio.Track{Name: "left", Instrument: audio.Piano, Volume: 0.76, Pan: -0.14, Reverb: 0.38,
		Humanize: audio.Humanize{Timing: 0.018, Length: 0.015, Velocity: 0.04, Roll: 0.025, Accent: 0.05}}
	right = &audio.Track{Name: "right", Instrument: audio.Piano, Volume: 0.94, Pan: 0.12, Reverb: 0.42,
		Humanize: audio.Humanize{Timing: 0.022, Length: 0.02, Velocity: 0.045, Roll: 0.032, Accent: 0.04, Lead: 0.02}}
)

// note is a melody note: a degree of the key in octave 5, its length in
// beats and its velocity.
type note struct {
	degree          int
	beats, velocity float64
}

// Four-bar phrases of the melody, two for each section.
var (
	phrasesA = [][]note{
		{{2, 1.5, 0.72}, {3, 0.5, 0.66}, {4, 1.5, 0.76}, {2, 0.5, 0.65}, {1, 1.5, 0.70}, {2, 0.5, 0.64}, {0, 2, 0.68},
			{4, 1.5, 0.78}, {5, 0.5, 0.72}, {6, 1, 0.75}, {4, 1, 0.70}, {3, 1.5, 0.74}, {2, 0.5, 0.66}, {2, 2, 0.68}},
		{{4, 1, 0.74}, {2, 0.5, 0.66}, {1, 0.5, 0.64}, {2, 2, 0.72}, {0, 1, 0.68}, {1, 0.5, 0.64}, {2, 0.5, 0.68}, {4, 2, 0.76},
			{6, 1.5, 0.80}, {5, 0.5, 0.72}, {4, 1, 0.74}, {2, 1, 0.68}, {1, 1.5, 0.72}, {0, 0.5, 0.65}, {1, 2, 0.66}},
	}
	phrasesB = [][]note{
		{{6, 1.5, 0.82}, {7, 0.5, 0.78}, {8, 1.5, 0.86}, {7, 0.5, 0.76}, {6, 1, 0.80}, {4, 1, 0.74}, {5, 2, 0.76},
			{4, 1, 0.76}, {6, 1, 0.82}, {7, 1.5, 0.85}, {6, 0.5, 0.75}, {4, 1.5, 0.78}, {2, 0.5, 0.70}, {4, 2, 0.74}},
		{{7, 1, 0.82}, {6, 0.5, 0.74}, {4, 0.5, 0.72}, {5, 2, 0.78}, {6, 1.5, 0.80}, {4, 0.5, 0.72}, {2, 2, 0.74},
			{3, 1, 0.76}, {4, 1, 0.80}, {6, 1, 0.82}, {5, 1, 0.76}, {4, 1.5, 0.75}, {2, 0.5, 0.68}, {1, 2, 0.66}},
	}
)

// rain is the composition: an eight-bar section A, a fuller section B and
// a four-bar coda, each written as a sequence the way a video joins scenes.
func rain() audio.Composition {
	key, err := theory.NewScale("D", theory.ScaleMajor)
	if err != nil {
		log.Fatal(err)
	}
	chordsA := voiced("Dadd9", "A/C#", "Bm7", "F#m7", "Gmaj7", "D/F#", "Em7", "A7")
	chordsB := voiced("Gmaj7", "A/G", "F#m7", "Bm7", "Em7", "A7", "Dadd9", "A7")
	coda := voiced("Gmaj7", "A7", "Dadd9")

	// section writes a bar of a section: its chord broken under the bar's
	// share of a melody phrase, swelling through the section.
	section := func(s *audio.Sheet, b audio.Bar, chords []theory.Chord, phrases [][]note, from, to float64) {
		velocity := b.Interpolate([]float64{0, float64(b.Count - 1)}, []float64{from, to})
		chord := chords[b.Index]
		s.Accompany(left, 0, b.Beats, chord, audio.Pattern{Style: audio.Broken, Velocity: velocity, Gate: 0.92, Pedal: true, PedalGap: 0.08})
		s.Pedal(right, 0, b.Beats-0.08)

		r := b.Rand(1)
		phrase := phrases[b.Index/4%len(phrases)]
		for beat, n := range bar(phrase, b.Index%4, b.Beats) {
			degree := n.degree
			// Now and then a passing tone a step away.
			if n.beats <= 1 && r.Float64() < 0.22 {
				degree += 1 - 2*r.IntN(2)
			}
			pitches := []int{key.Degree(degree, 5)}
			// Long notes sometimes sing with a third below.
			if n.beats >= 1.5 && r.Float64() < 0.45 {
				pitches = append(pitches, key.Degree(degree-2, 5))
			}
			v := n.velocity + velocity - from + 0.06*(r.Float64()-0.5)
			s.Melody(right, beat, audio.Step{Pitches: pitches, Beats: n.beats, Velocity: v, Gate: 0.95})
		}
	}

	return audio.Composition{
		Tempo: 74, Bars: 20,
		Tracks:   []*audio.Track{left, right},
		Phrasing: audio.Phrasing{Rubato: 0.04, Swell: 0.1},
		FadeIn:   150 * time.Millisecond, Tail: 3500 * time.Millisecond,
		Compose: func(s *audio.Sheet, b audio.Bar) {
			b.Sequence(0, 8, func(b audio.Bar) { section(s, b, chordsA, phrasesA, 0.54, 0.6) })
			b.Sequence(8, 8, func(b audio.Bar) { section(s, b, chordsB, phrasesB, 0.6, 0.68) })
			b.Sequence(16, 4, func(b audio.Bar) {
				if b.Index < len(coda) {
					s.Accompany(left, 0, b.Beats, coda[b.Index], audio.Pattern{Style: audio.Broken, Velocity: 0.5, Gate: 0.94, Pedal: true, PedalGap: 0.08})
					s.Melody(right, 0, audio.Tone(2, key.Degree(4-b.Index, 5)), audio.Tone(2, key.Degree(2-b.Index/2, 5)))
					return
				}
				// A last rolled tonic, held.
				s.Chord(left, 0, b.Beats, notes("D2", "A2", "F#3"), 0.52)
				s.Chord(right, 0, b.Beats, notes("D4", "E4", "F#4", "A4", "D5"), 0.54)
				s.Pedal(left, 0, b.Beats-0.1)
				s.Pedal(right, 0, b.Beats-0.1)
			})
		},
	}
}

// bar yields the notes of a phrase that start in its bar i, each with
// its beat in the bar.
func bar(phrase []note, i int, beats float64) iter.Seq2[float64, note] {
	return func(yield func(float64, note) bool) {
		at := -float64(i) * beats
		for _, n := range phrase {
			if at >= 0 && at < beats && !yield(at, n) {
				return
			}
			at += n.beats
		}
	}
}

// voiced returns the chords named in octave 4, voiced to move smoothly
// between D3 and A4.
func voiced(symbols ...string) []theory.Chord {
	chords := make([]theory.Chord, len(symbols))
	for i, s := range symbols {
		c, err := theory.ParseChord(s, 4)
		if err != nil {
			log.Fatal(err)
		}
		chords[i] = c
	}
	return theory.VoiceLeadProgression(chords, theory.Note("D3"), theory.Note("A4"))
}

// notes returns the MIDI numbers of note names.
func notes(names ...string) []int {
	out := make([]int, len(names))
	for i, n := range names {
		out[i] = theory.Note(n)
	}
	return out
}
