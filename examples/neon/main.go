// Command neon renders "Neon", an electronic dance piece at 124 beats a
// minute, to dist/neon.wav, or the path given: .m4a or .mp3 encode it
// through nsgo-media. Its synthesizers are built from package synth's
// parts in synths.go, and its drums are the built-in SoundFont's dance
// kit.
package main

import (
	"context"
	"log"
	"os"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
)

func main() {
	path := "dist/neon.wav"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := audio.Audio(context.Background(), neon(), path, audio.Options{}); err != nil {
		log.Fatal(err)
	}
}

// Electronic music is played by machines: tracks are not humanized, and
// the tempo never moves.
var (
	drums = &audio.Track{Name: "drums", Instrument: audio.Instrument{Name: "Dance", Bank: 128, Program: 26},
		Volume: 0.9, Reverb: 0.08}
	bass   = &audio.Track{Name: "bass", Instrument: audio.Instrument{Name: "sub bass", Synth: SubBass}, Volume: 0.75}
	chords = &audio.Track{Name: "chords", Instrument: audio.Instrument{Name: "supersaw", Synth: Supersaw},
		Volume: 0.4, Reverb: 0.3}
	arp = &audio.Track{Name: "arp", Instrument: audio.Instrument{Name: "pluck", Synth: Pluck},
		Volume: 0.34, Pan: 0.15, Reverb: 0.4}
	lead = &audio.Track{Name: "lead", Instrument: audio.Instrument{Name: "lead", Synth: Lead},
		Volume: 0.5, Pan: -0.05, Reverb: 0.38}
)

// rest is the degree of a silent note.
const rest = -100

// note is a melody note: a degree of the key from A4, and its beats.
type note struct {
	degree int
	beats  float64
}

// hook is the lead's melody over two rounds of the chords, a bar to a
// row: dotted eighths that push across the beat.
var hook = [][]note{
	{{4, 0.75}, {3, 0.75}, {2, 0.5}, {0, 1}, {2, 1}},
	{{3, 0.75}, {2, 0.75}, {0, 0.5}, {2, 1}, {5, 1}},
	{{4, 0.75}, {3, 0.75}, {2, 0.5}, {4, 1}, {6, 1}},
	{{6, 0.75}, {5, 0.75}, {4, 0.5}, {3, 1.5}, {rest, 0.5}},
	{{7, 0.75}, {6, 0.75}, {4, 0.5}, {7, 1}, {4, 1}},
	{{5, 0.75}, {4, 0.75}, {2, 0.5}, {5, 1}, {7, 1}},
	{{4, 0.75}, {6, 0.75}, {4, 0.5}, {2, 1}, {4, 1}},
	{{3, 1.5}, {1, 0.5}, {-1, 2}},
}

// neon is the composition: an eight-bar intro on the arpeggio, a build
// that adds bass, clap and a snare roll, a sixteen-bar drop, a break for
// the chords and the hook alone, a second drop with the hook doubled an
// octave up, and an outro that strips back to the arpeggio.
func neon() audio.Composition {
	key, err := theory.NewScale("A", theory.ScaleNaturalMinor)
	if err != nil {
		log.Fatal(err)
	}
	progression := voiced("Am", "F", "C", "G")

	// sing plays a bar of the hook on the lead from octave.
	sing := func(s *audio.Sheet, row []note, octave int, velocity float64) {
		beat := 0.0
		for _, n := range row {
			if n.degree != rest {
				s.Melody(lead, beat, audio.Step{Pitches: []int{key.Degree(n.degree, octave)}, Beats: n.beats, Velocity: velocity, Gate: 0.9})
			}
			beat += n.beats
		}
	}
	// arpeggio runs the chord up and down in sixteenths.
	arpeggio := func(s *audio.Sheet, b audio.Bar, chord theory.Chord, velocity float64) {
		s.Accompany(arp, 0, b.Beats, chord, audio.Pattern{
			Style: audio.Arpeggio, Step: 0.25, Direction: audio.UpDown, Octaves: 2, Velocity: velocity, Gate: 0.7})
	}
	// pump strikes the chord on every beat; its attack swells after each
	// kick.
	pump := func(s *audio.Sheet, chord theory.Chord, velocity float64) {
		for beat := range 4 {
			s.Chord(chords, float64(beat), 0.92, chord.Notes, velocity)
		}
	}
	// offbeatBass plays the root between the beats, house style.
	offbeatBass := func(s *audio.Sheet, chord theory.Chord, velocity float64) {
		for beat := range 4 {
			s.Note(bass, float64(beat)+0.5, 0.42, chord.BassNote(1), velocity)
		}
	}
	// beat plays four on the floor, the clap on two and four, closed hats
	// in sixteenths and open hats between the beats, as many as full asks.
	beat := func(s *audio.Sheet, kick, clap, hats bool) {
		for i := range 16 {
			at := float64(i) / 4
			if kick && i%4 == 0 {
				s.Note(drums, at, 0.5, audio.Kick, 0.92)
			}
			if clap && (i == 4 || i == 12) {
				s.Note(drums, at, 0.5, audio.Clap, 0.72)
			}
			if hats {
				if i%4 == 2 {
					s.Note(drums, at, 0.25, audio.OpenHiHat, 0.5)
				} else {
					v := 0.3
					if i%2 == 0 {
						v = 0.42
					}
					s.Note(drums, at, 0.2, audio.ClosedHiHat, v)
				}
			}
		}
	}

	return audio.Composition{
		Tempo: 124, Bars: 64,
		Tracks: []*audio.Track{drums, bass, chords, arp, lead},
		Compose: func(s *audio.Sheet, b audio.Bar) {
			chord := progression[b.Index%4]
			// Intro: the arpeggio, then the kick and hats.
			b.Sequence(0, 8, func(b audio.Bar) {
				arpeggio(s, b, chord, b.Interpolate([]float64{0, 7}, []float64{0.45, 0.62}))
				s.Chord(chords, 0, b.Beats-0.1, chord.Notes, 0.32)
				if b.Index >= 4 {
					beat(s, true, false, true)
				}
			})
			// Build: bass and clap, the hook's first half, and a snare
			// roll that rises into the drop with the kick gone.
			b.Sequence(8, 8, func(b audio.Bar) {
				// Held back, so the drop hits harder.
				arpeggio(s, b, chord, 0.58)
				s.Note(bass, 0, b.Beats-0.1, chord.BassNote(1), 0.42)
				s.Chord(chords, 0, b.Beats-0.1, chord.Notes, 0.32)
				if b.Index < 6 {
					beat(s, true, true, true)
					sing(s, hook[b.Index%4], 4, 0.62)
					return
				}
				// Sixteenths, then thirty-seconds in the last beat.
				step := 0.25
				for at := 0.0; at < b.Beats; at += step {
					rise := (float64(b.Index-6)*b.Beats + at) / (2 * b.Beats)
					s.Note(drums, at, step, audio.Snare, 0.35+0.5*rise)
					if b.Index == 7 && at >= 3 {
						step = 0.125
					}
				}
			})
			// Drops: everything, pumping; the second doubles the hook an
			// octave up.
			drop := func(b audio.Bar, doubled bool) {
				if b.Index == 0 {
					s.Note(drums, 0, 2, audio.Crash, 0.7)
				}
				beat(s, true, true, true)
				offbeatBass(s, chord, 0.82)
				pump(s, chord, 0.56)
				arpeggio(s, b, chord, 0.5)
				sing(s, hook[b.Index%8], 4, 0.74)
				if doubled {
					sing(s, hook[b.Index%8], 5, 0.42)
				}
			}
			b.Sequence(16, 16, func(b audio.Bar) { drop(b, false) })
			// Break: the chords held and the hook alone, then the kick
			// pulsing back in.
			b.Sequence(32, 8, func(b audio.Bar) {
				s.Chord(chords, 0, b.Beats-0.05, chord.Notes, 0.46)
				sing(s, hook[b.Index], 4, 0.6)
				if b.Index >= 6 {
					for i := range 4 {
						s.Note(drums, float64(i), 0.5, audio.Kick, 0.5+0.1*float64(i))
					}
				}
			})
			b.Sequence(40, 16, func(b audio.Bar) { drop(b, true) })
			// Outro: back to the arpeggio and the kick, then to nothing.
			b.Sequence(56, 8, func(b audio.Bar) {
				fade := b.Interpolate([]float64{0, 7}, []float64{0.62, 0.3})
				arpeggio(s, b, chord, fade)
				if b.Index < 4 {
					beat(s, true, false, true)
					s.Note(bass, 0, b.Beats-0.1, chord.BassNote(1), 0.6)
				}
				if b.Index == 7 {
					s.Chord(chords, 0, b.Beats, progression[0].Notes, 0.36)
				}
			})
		},
	}
}

// voiced returns the chords named in octave 4, voiced to move smoothly
// between E3 and E4, under the hook.
func voiced(symbols ...string) []theory.Chord {
	chords := make([]theory.Chord, len(symbols))
	for i, s := range symbols {
		c, err := theory.ParseChord(s, 4)
		if err != nil {
			log.Fatal(err)
		}
		chords[i] = c
	}
	return theory.VoiceLeadProgression(chords, theory.Note("E3"), theory.Note("E4"))
}
