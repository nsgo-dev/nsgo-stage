package audio

import (
	"fmt"

	"github.com/nsgo-dev/nsgo-stage/audio/internal/score"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
)

// Sheet is where a composition writes a bar. Beats count in quarter notes
// from the bar's start: a note may start before it, in an earlier bar, or
// ring past its end. Pitches are MIDI numbers, such as theory.Note("C4"),
// and velocities go from 0 to 1.
type Sheet struct {
	score  *score.Score
	tracks map[*Track]*score.Track
	// start is the beat the bar starts on.
	start float64
	err   error
}

// track returns the score's track t writes to, recording an error for a
// track the composition does not list.
func (s *Sheet) track(t *Track) *score.Track {
	if tr := s.tracks[t]; tr != nil {
		return tr
	}
	if s.err == nil {
		name := "<nil>"
		if t != nil {
			name = fmt.Sprintf("%q", t.Name)
		}
		s.err = fmt.Errorf("audio: track %s is not in the composition's Tracks", name)
	}
	return nil
}

// Note plays pitch on t from beat for length beats.
func (s *Sheet) Note(t *Track, beat, length float64, pitch int, velocity float64) {
	if tr := s.track(t); tr != nil {
		tr.AddNote(s.start+beat, length, pitch, velocity)
	}
}

// Chord plays pitches together on t from beat for length beats.
func (s *Sheet) Chord(t *Track, beat, length float64, pitches []int, velocity float64) {
	for _, p := range pitches {
		s.Note(t, beat, length, p, velocity)
	}
}

// Step is one step of a melody: Pitches sounding together for Beats, or a
// rest when there are none.
type Step struct {
	Pitches []int
	Beats   float64
	// Velocity is how hard the step is played; 0 is 0.75.
	Velocity float64
	// Gate is how much of the step sounds, from 0 to 1; 0 is 0.94.
	Gate float64
}

// Tone returns a step playing pitches together for beats.
func Tone(beats float64, pitches ...int) Step {
	return Step{Pitches: pitches, Beats: beats}
}

// Rest returns a silent step of beats.
func Rest(beats float64) Step { return Step{Beats: beats} }

// Melody plays steps one after another on t from beat, and returns the
// beat after the last.
func (s *Sheet) Melody(t *Track, beat float64, steps ...Step) float64 {
	for _, st := range steps {
		velocity, gate := st.Velocity, st.Gate
		if velocity == 0 {
			velocity = 0.75
		}
		if gate == 0 {
			gate = 0.94
		}
		for _, p := range st.Pitches {
			s.Note(t, beat, st.Beats*gate, p, velocity)
		}
		beat += st.Beats
	}
	return beat
}

// Pedal holds t's sustain pedal down from beat from to beat to.
func (s *Sheet) Pedal(t *Track, from, to float64) {
	if tr := s.track(t); tr != nil {
		tr.AddPedal(s.start+from, s.start+to)
	}
}

// Tempo changes the piece's tempo to bpm from beat on.
func (s *Sheet) Tempo(beat, bpm float64) {
	s.score.AddTempoChange(s.start+beat, bpm)
}

// Accompany plays chord on t from beat for length beats in the pattern p.
// It plays the chord's notes as voiced: theory.VoiceLeadProgression voices
// a progression so that it moves smoothly.
func (s *Sheet) Accompany(t *Track, beat, length float64, chord theory.Chord, p Pattern) {
	tr := s.track(t)
	if tr == nil {
		return
	}
	notes, pedals := accompany(s.start+beat, length, chord, p)
	tr.AddNotes(notes...)
	tr.Pedals = append(tr.Pedals, pedals...)
}
