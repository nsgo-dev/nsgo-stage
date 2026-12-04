// Command harbor renders "Quiet Harbor", an eight-bar piano loop for a
// game, to dist/harbor.wav, or the path given.
package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/oneo-me/nsgo-motion/music"
	"github.com/oneo-me/nsgo-motion/music/theory"
)

func main() {
	path := "dist/harbor.wav"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := music.Audio(context.Background(), harbor(), path, music.Options{}); err != nil {
		log.Fatal(err)
	}
}

var (
	left  = &music.Track{Name: "left", Instrument: music.Piano, Volume: 0.75, Pan: -0.15, Reverb: 0.4, Humanize: music.Humanize{Timing: 0.015, Velocity: 0.04, Accent: 0.05}}
	right = &music.Track{Name: "right", Instrument: music.Piano, Volume: 0.9, Pan: 0.1, Reverb: 0.45, Humanize: music.Humanize{Timing: 0.02, Velocity: 0.04}}
	pad   = &music.Track{Name: "pad", Instrument: music.Pad, Volume: 0.35, Reverb: 0.6}
	bell  = &music.Track{Name: "bell", Instrument: music.Bell, Volume: 0.3, Pan: 0.3, Reverb: 0.7}
)

// harbor is the composition: i–VI–III–VII in A minor twice, a melody the
// bars draw from their own random numbers, and bells over the second half.
func harbor() music.Composition {
	key, err := theory.NewScale("A", theory.ScaleNaturalMinor)
	if err != nil {
		log.Fatal(err)
	}
	// Chords are voiced before composing, so each bar only looks its own up.
	var chords []theory.Chord
	for _, degree := range []int{0, 5, 2, 6} {
		chords = append(chords, key.DiatonicChord(degree, 3, false))
	}
	chords = theory.VoiceLeadProgression(chords, 48, 67)

	return music.Composition{
		Tempo: 80, Bars: 8,
		Tracks: []*music.Track{left, right, pad, bell},
		Loop:   true, Tail: 4 * time.Second,
		Compose: func(s *music.Sheet, b music.Bar) {
			chord := chords[b.Loop(len(chords)).Index]
			s.Accompany(left, 0, b.Beats, chord, music.Pattern{Style: music.Broken, Pedal: true})
			s.Chord(pad, 0, b.Beats, chord.Notes, 0.4)

			r := b.Rand(1)
			s.Melody(right, 0,
				music.Tone(1.5, key.Degree(2+r.IntN(5), 5)),
				music.Tone(0.5, key.Degree(r.IntN(5), 5)),
				music.Tone(1, key.Degree(r.IntN(5), 5)),
				music.Rest(1),
			)

			b.Sequence(4, 4, func(b music.Bar) {
				s.Melody(bell, 2, music.Step{
					Pitches:  []int{key.Degree(4+b.Index%3, 6)},
					Beats:    2,
					Velocity: b.Interpolate([]float64{0, 3}, []float64{0.4, 0.7}),
				})
			})
		},
	}
}
