package score

import (
	"math"
	"testing"
)

func TestApplyRubatoShapesEachPhrase(t *testing.T) {
	s := NewScore("", 100, 1)
	s.AddTempoChange(16, 50)
	if err := s.ApplyRubato(8, 32, 0.05); err != nil {
		t.Fatal(err)
	}
	tl, err := s.Timeline()
	if err != nil {
		t.Fatal(err)
	}
	for _, phrase := range []struct{ start, base float64 }{{0, 100}, {8, 100}, {16, 50}, {24, 50}} {
		middle := tl.BPMAt(phrase.start + 3)
		last := tl.BPMAt(phrase.start + 7.9)
		if !(middle > phrase.base && last < phrase.base && last >= phrase.base*0.94) {
			t.Errorf("phrase at %v: tempo %v in its middle and %v at its end, base %v", phrase.start, middle, last, phrase.base)
		}
	}
	// Each phrase gives back the time it takes.
	for _, b := range []float64{8, 16, 24, 32} {
		want := min(b, 16)*0.6 + max(b-16, 0)*1.2
		if got := tl.BeatToSeconds(b); math.Abs(got-want) > 1e-9 {
			t.Errorf("beat %v at %v seconds, want %v", b, got, want)
		}
	}
	if got := tl.BPMAt(40); got != 50 {
		t.Errorf("tempo past the end = %v, want 50", got)
	}
}

func TestSwellAndLead(t *testing.T) {
	tr := NewTrack("t", "piano", 0)
	for b := range 8 {
		tr.AddNote(float64(b), 1, 60, 0.5)
	}
	SwellTrack(tr, 8, 8, 0.2)
	if !(tr.Notes[4].Velocity > tr.Notes[0].Velocity && tr.Notes[4].Velocity > tr.Notes[7].Velocity) {
		t.Errorf("swell velocities %v", tr.Notes)
	}
	notes := HumanizeNotes([]NoteEvent{{Start: 1, Duration: 1, MIDI: 60, Velocity: 0.5}}, nil, HumanizeOptions{Lead: 0.03})
	if math.Abs(notes[0].Start-0.97) > 1e-12 {
		t.Errorf("lead start = %v, want 0.97", notes[0].Start)
	}
}
