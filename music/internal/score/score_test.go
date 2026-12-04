package score

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScoreConstructionNormalizeAndValidate(t *testing.T) {
	s := NewScore("Morning Piano", 96, 42)
	s.TimeSignature = TimeSignature{Numerator: 3, Denominator: 4}
	s.SetLoopBars(0, 8)
	s.FadeIn = 0.5
	s.FadeOut = 2.0
	s.TailSeconds = 3.0

	if got := s.TimeSignature.BeatsPerBar(); got != 3.0 {
		t.Fatalf("BeatsPerBar = %v, want 3.0", got)
	}
	if !s.Loop.Valid() || s.Loop.StartBeat != 0 || s.Loop.EndBeat != 24 {
		t.Fatalf("unexpected loop range: %+v", s.Loop)
	}

	piano := s.AddTrack("piano", "piano", 0)
	piano.AddNote(2.0, 1.0, 64, 0.8)
	piano.AddNote(0.0, 2.0, 60, 0.7)
	piano.AddChord(0.0, 2.0, []int{67, 64}, 0.75)
	piano.AddPedal(0.0, 3.95)
	piano.AddPedal(4.0, 7.95)

	if s.Track("piano") != piano {
		t.Fatal("Track lookup failed")
	}
	if s.Track("missing") != nil {
		t.Fatal("expected nil for missing track")
	}

	s.Normalize()
	if err := s.Validate(); err != nil {
		t.Fatalf("Validate failed on valid score: %v", err)
	}

	// Verify deterministic note ordering by Start then MIDI.
	if len(piano.Notes) != 4 {
		t.Fatalf("got %d notes, want 4", len(piano.Notes))
	}
	wantMIDIOrder := []int{60, 64, 67, 64}
	for i, want := range wantMIDIOrder {
		if piano.Notes[i].MIDI != want {
			t.Fatalf("note[%d].MIDI = %d, want %d", i, piano.Notes[i].MIDI, want)
		}
	}
	if got := s.ContentEndBeat(); got != 7.95 {
		t.Fatalf("ContentEndBeat = %v, want 7.95", got)
	}

	// Verify pedal release sorts before press at the exact same beat.
	piano.AddPedalEvent(4.0, 1.0)
	piano.AddPedalEvent(4.0, 0.0)
	piano.SortEvents()
	var atFour []PedalEvent
	for _, p := range piano.Pedals {
		if p.Beat == 4.0 {
			atFour = append(atFour, p)
		}
	}
	if len(atFour) < 2 || atFour[0].IsDown() {
		t.Fatalf("expected pedal up before pedal down at beat 4.0, got %+v", atFour)
	}

	// Verify Clone deep-copies slices.
	cp := s.Clone()
	cp.Tracks[0].Notes[0].MIDI = 72
	if s.Tracks[0].Notes[0].MIDI == 72 {
		t.Fatal("Clone shared Notes backing array")
	}
}

func TestScoreNormalizeClampsAndValidateRejectsBadData(t *testing.T) {
	s := NewScore("Clamp", 0, 1)
	if s.BPM != DefaultBPM {
		t.Fatalf("default BPM = %v, want %v", s.BPM, DefaultBPM)
	}
	tr := s.AddTrack("keys", "piano", 200)
	tr.Pan = 5.0
	tr.ReverbSend = -2.0
	tr.AddNote(-1.0, 1.0, 200, 1.5)
	tr.AddPedalEvent(-0.5, 2.0)

	s.Normalize()
	if err := s.Validate(); err != nil {
		t.Fatalf("Validate after Normalize failed: %v", err)
	}
	if tr.Program != 127 || tr.Pan != 1.0 || tr.ReverbSend != 0.0 {
		t.Fatalf("track clamping failed: %+v", tr)
	}
	if tr.Notes[0].Start != 0 || tr.Notes[0].MIDI != 127 || tr.Notes[0].Velocity != 1.0 {
		t.Fatalf("note clamping failed: %+v", tr.Notes[0])
	}
	if tr.Notes[0].MIDIVelocity() != 127 {
		t.Fatalf("MIDIVelocity = %d, want 127", tr.Notes[0].MIDIVelocity())
	}
	if tr.Pedals[0].Beat != 0 || tr.Pedals[0].Value != 1.0 || !tr.Pedals[0].IsDown() {
		t.Fatalf("pedal clamping failed: %+v", tr.Pedals[0])
	}

	cases := []struct {
		name   string
		mutate func(*Score)
	}{
		{"bad_bpm", func(s *Score) { s.BPM = -10 }},
		{"bad_ts", func(s *Score) { s.TimeSignature = TimeSignature{4, 3} }},
		{"bad_loop", func(s *Score) { s.Loop = LoopRange{Enabled: true, StartBeat: 8, EndBeat: 4} }},
		{"bad_fade", func(s *Score) { s.FadeOut = -1 }},
		{"bad_tempo_change", func(s *Score) { s.AddTempoChange(4, 0) }},
		{"bad_note_duration", func(s *Score) { s.Tracks[0].AddNote(0, 0, 60, 0.5) }},
		{"bad_note_midi", func(s *Score) { s.Tracks[0].AddNote(0, 1, 128, 0.5) }},
		{"bad_note_velocity", func(s *Score) { s.Tracks[0].AddNote(0, 1, 60, 1.5) }},
		{"bad_pedal_value", func(s *Score) { s.Tracks[0].AddPedalEvent(1, -0.1) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := s.Clone()
			tc.mutate(bad)
			if err := bad.Validate(); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
}

func TestPackageHasNoUIOrIOImports(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	fset := token.NewFileSet()
	forbiddenPrefixes := []string{
		"github.com/nsgo-dev/",
		"github.com/MoeForge/",
		"os",
		"io",
		"net",
		"time",
		"syscall",
		"math/rand",
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("ParseFile(%s): %v", name, err)
		}
		for _, imp := range file.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range forbiddenPrefixes {
				if path == bad || strings.HasPrefix(path, bad+"/") {
					t.Errorf("%s imports forbidden package %q", name, path)
				}
			}
		}
	}
}
