// Command harbor renders "Quiet Harbor", an eight-bar piano loop for a
// game, to dist/harbor.wav, or the path given.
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
	path := "dist/harbor.wav"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := audio.Audio(context.Background(), harbor(), path, audio.Options{}); err != nil {
		log.Fatal(err)
	}
}

var (
	left  = &audio.Track{Name: "left", Instrument: audio.Piano, Volume: 0.75, Pan: -0.15, Reverb: 0.4, Humanize: audio.Humanize{Timing: 0.015, Velocity: 0.04, Accent: 0.05}}
	right = &audio.Track{Name: "right", Instrument: audio.Piano, Volume: 0.9, Pan: 0.1, Reverb: 0.45, Humanize: audio.Humanize{Timing: 0.02, Velocity: 0.04}}
	pad   = &audio.Track{Name: "pad", Instrument: audio.Pad, Volume: 0.35, Reverb: 0.6}
	bell  = &audio.Track{Name: "bell", Instrument: audio.Celesta, Volume: 0.3, Pan: 0.3, Reverb: 0.7}
)

// harbor is the composition: i–VI–III–VII in A minor twice, a melody the
// bars draw from their own random numbers, and bells over the second half.
func harbor() audio.Composition {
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

	return audio.Composition{
		Tempo: 80, Bars: 8,
		Tracks: []*audio.Track{left, right, pad, bell},
		Loop:   true, Tail: 4 * time.Second,
		Compose: func(s *audio.Sheet, b audio.Bar) {
			chord := chords[b.Loop(len(chords)).Index]
			s.Accompany(left, 0, b.Beats, chord, audio.Pattern{Style: audio.Broken, Pedal: true})
			s.Chord(pad, 0, b.Beats, chord.Notes, 0.4)

			r := b.Rand(1)
			s.Melody(right, 0,
				audio.Tone(1.5, key.Degree(2+r.IntN(5), 5)),
				audio.Tone(0.5, key.Degree(r.IntN(5), 5)),
				audio.Tone(1, key.Degree(r.IntN(5), 5)),
				audio.Rest(1),
			)

			b.Sequence(4, 4, func(b audio.Bar) {
				s.Melody(bell, 2, audio.Step{
					Pitches:  []int{key.Degree(4+b.Index%3, 6)},
					Beats:    2,
					Velocity: b.Interpolate([]float64{0, 3}, []float64{0.4, 0.7}),
				})
			})
		},
	}
}
