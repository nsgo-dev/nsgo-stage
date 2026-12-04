package theory

import (
	"math"
	"slices"
	"testing"
)

func TestNoteParsingFormattingAndFreq(t *testing.T) {
	cases := []struct {
		name string
		midi int
	}{
		{"C-1", 0},
		{"C4", 60},
		{"c4", 60},
		{"F#3", 54},
		{"F♯3", 54},
		{"Gb3", 54},
		{"G♭3", 54},
		{"Bb2", 46},
		{"A4", 69},
		{"E#4", 65},
		{"Cb4", 59},
		{"G9", 127},
	}
	for _, tc := range cases {
		got, err := ParseNote(tc.name)
		if err != nil {
			t.Fatalf("ParseNote(%q) error: %v", tc.name, err)
		}
		if got != tc.midi {
			t.Errorf("ParseNote(%q) = %d, want %d", tc.name, got, tc.midi)
		}
	}

	for _, bad := range []string{"", "H4", "C", "C10", "C-2", "C4x"} {
		if _, err := ParseNote(bad); err == nil {
			t.Errorf("ParseNote(%q) expected error", bad)
		}
	}

	if got := FormatNote(60); got != "C4" {
		t.Errorf("FormatNote(60) = %q, want C4", got)
	}
	if got := FormatNote(54); got != "F#3" {
		t.Errorf("FormatNote(54) = %q, want F#3", got)
	}
	if got := FormatNoteFlat(54); got != "Gb3" {
		t.Errorf("FormatNoteFlat(54) = %q, want Gb3", got)
	}
	if got := MIDIToFreq(69); math.Abs(got-440.0) > 1e-9 {
		t.Errorf("MIDIToFreq(69) = %v, want 440", got)
	}
	if got := FreqToMIDI(440.0); math.Abs(got-69.0) > 1e-9 {
		t.Errorf("FreqToMIDI(440) = %v, want 69", got)
	}
	if got := TransposeToRange(36, 60, 72); got != 60 {
		t.Errorf("TransposeToRange(36, 60, 72) = %d, want 60", got)
	}
}

func TestScalesModesAndDiatonicChords(t *testing.T) {
	// Ensure every advertised scale type constructs cleanly.
	for _, st := range ScaleTypes() {
		sc, err := NewScale("C", st)
		if err != nil {
			t.Fatalf("NewScale(C, %q): %v", st, err)
		}
		if len(sc.Intervals) == 0 || sc.Intervals[0] != 0 {
			t.Fatalf("invalid intervals for %q: %v", st, sc.Intervals)
		}
	}

	cMaj, err := NewScale("C", ScaleMajor)
	if err != nil {
		t.Fatalf("NewScale: %v", err)
	}
	if got := cMaj.Degree(0, 4); got != 60 {
		t.Errorf("C major degree 0 oct 4 = %d, want 60", got)
	}
	if got := cMaj.Degree(7, 4); got != 72 {
		t.Errorf("C major degree 7 oct 4 = %d, want 72", got)
	}
	if got := cMaj.Degree(-1, 4); got != 59 {
		t.Errorf("C major degree -1 oct 4 = %d, want 59 (B3)", got)
	}
	if !cMaj.Contains(64) || cMaj.Contains(61) {
		t.Error("C major Contains check failed")
	}
	if got := cMaj.Quantize(61); got != 60 {
		t.Errorf("Quantize(61) = %d, want 60 (C4 tie-break down)", got)
	}

	notes := cMaj.NotesInRange(60, 72)
	want := []int{60, 62, 64, 65, 67, 69, 71, 72}
	if !slices.Equal(notes, want) {
		t.Errorf("NotesInRange(60, 72) = %v, want %v", notes, want)
	}

	// Alias resolution ("minor", "dorian", "pentatonic").
	aMin, err := NewScale("A", "minor")
	if err != nil {
		t.Fatalf("NewScale(A, minor): %v", err)
	}
	if aMin.Type != ScaleNaturalMinor {
		t.Errorf("alias minor resolved to %q, want %q", aMin.Type, ScaleNaturalMinor)
	}

	// Diatonic chord quality checks in C major.
	diatonicWant := []struct {
		deg     int
		seventh bool
		quality ChordQuality
		notes   []int
	}{
		{0, false, ChordMajor, []int{60, 64, 67}},
		{1, true, ChordMinor7, []int{62, 65, 69, 72}},
		{4, true, ChordDominant7, []int{67, 71, 74, 77}},
		{6, false, ChordDiminished, []int{71, 74, 77}},
		{6, true, ChordHalfDim7, []int{71, 74, 77, 81}},
	}
	for _, tc := range diatonicWant {
		ch := cMaj.DiatonicChord(tc.deg, 4, tc.seventh)
		if ch.Quality != tc.quality || !slices.Equal(ch.Notes, tc.notes) {
			t.Errorf("DiatonicChord(%d, %v) = (%q, %v), want (%q, %v)",
				tc.deg, tc.seventh, ch.Quality, ch.Notes, tc.quality, tc.notes)
		}
	}
}

func TestChordParsingVoicingAndVoiceLeading(t *testing.T) {
	ch, err := ParseChord("Fmaj7", 3)
	if err != nil {
		t.Fatalf("ParseChord(Fmaj7): %v", err)
	}
	wantFmaj7 := []int{53, 57, 60, 64}
	if ch.Quality != ChordMajor7 || !slices.Equal(ch.Notes, wantFmaj7) {
		t.Fatalf("Fmaj7 = (%q, %v), want (%q, %v)", ch.Quality, ch.Notes, ChordMajor7, wantFmaj7)
	}

	slash, err := ParseChord("G/B", 3)
	if err != nil {
		t.Fatalf("ParseChord(G/B): %v", err)
	}
	if slash.Root != 7 || slash.Bass != 11 {
		t.Fatalf("G/B root/bass = (%d, %d), want (7, 11)", slash.Root, slash.Bass)
	}
	if got := slash.BassNote(2); got != 47 { // B2
		t.Fatalf("G/B BassNote(2) = %d, want 47", got)
	}

	// Case distinction between CM7 (maj7) and Cm7 (min7).
	cmaj7, err := ParseChord("CM7", 4)
	if err != nil || cmaj7.Quality != ChordMajor7 {
		t.Fatalf("CM7 = (%q, %v), want maj7", cmaj7.Quality, err)
	}
	cmin7, err := ParseChord("Cm7", 4)
	if err != nil || cmin7.Quality != ChordMinor7 {
		t.Fatalf("Cm7 = (%q, %v), want min7", cmin7.Quality, err)
	}

	// Inversion & open voicing.
	cTriad, _ := ParseChord("C", 4) // [60, 64, 67]
	inv1 := cTriad.Invert(1)
	if !slices.Equal(inv1.Notes, []int{64, 67, 72}) {
		t.Errorf("Invert(1) = %v, want [64 67 72]", inv1.Notes)
	}
	open := cTriad.OpenVoicing()
	if !slices.Equal(open.Notes, []int{60, 67, 76}) {
		t.Errorf("OpenVoicing = %v, want [60 67 76]", open.Notes)
	}

	// Smooth voice leading from C4 [60, 64, 67] to G major inside [55, 72]
	// should pick first/second inversion [59, 62, 67] (total motion 3 semitones)
	// rather than jumping up to root-position [67, 71, 74].
	gMaj, _ := ParseChord("G", 4)
	led := VoiceLead(cTriad.Notes, gMaj, 55, 72)
	if !slices.Equal(led, []int{59, 62, 67}) {
		t.Errorf("VoiceLead(C -> G) = %v, want [59 62 67]", led)
	}

	// VoiceLeadProgression keeps every note inside bounds.
	fMaj, _ := ParseChord("F", 4)
	aMin, _ := ParseChord("Am", 4)
	prog := VoiceLeadProgression([]Chord{cTriad, gMaj, aMin, fMaj}, 48, 72)
	if len(prog) != 4 {
		t.Fatalf("VoiceLeadProgression len = %d, want 4", len(prog))
	}
	for i, c := range prog {
		for _, m := range c.Notes {
			if m < 48 || m > 72 {
				t.Errorf("chord %d note %d outside [48, 72]", i, m)
			}
		}
	}
}

func TestProgressionsAndRomanNumerals(t *testing.T) {
	cMaj, _ := NewScale("C", ScaleMajor)
	for _, name := range ProgressionNames() {
		ev, err := BuildProgression(cMaj, name, 3, 4.0)
		if err != nil {
			t.Fatalf("BuildProgression(%q): %v", name, err)
		}
		if len(ev) < 4 {
			t.Fatalf("preset %q returned %d chords, want >= 4", name, len(ev))
		}
		if ev[0].Start != 0 || ev[1].Start != 4.0 {
			t.Fatalf("preset %q unexpected beat offsets: %+v", name, ev[:2])
		}
	}

	if _, err := BuildProgression(cMaj, "nonexistent", 3, 4.0); err == nil {
		t.Fatal("expected error for unknown preset")
	}

	roman, err := ParseRomanProgression(cMaj, []string{"I", "V/3", "vi", "bVII", "IVmaj7"}, 3, 2.0)
	if err != nil {
		t.Fatalf("ParseRomanProgression: %v", err)
	}
	if len(roman) != 5 {
		t.Fatalf("got %d chords, want 5", len(roman))
	}
	// I = C major
	if roman[0].Chord.Root != 0 || roman[0].Chord.Quality != ChordMajor {
		t.Errorf("roman[0] = %+v, want C major", roman[0].Chord)
	}
	// V/3 in C major: G major over E (3rd scale degree)
	if roman[1].Chord.Root != 7 || roman[1].Chord.Bass != 4 {
		t.Errorf("roman[1] = %+v, want G/E", roman[1].Chord)
	}
	// vi = A minor
	if roman[2].Chord.Root != 9 || roman[2].Chord.Quality != ChordMinor {
		t.Errorf("roman[2] = %+v, want A minor", roman[2].Chord)
	}
	// bVII = Bb major (root 10)
	if roman[3].Chord.Root != 10 || roman[3].Chord.Quality != ChordMajor {
		t.Errorf("roman[3] = %+v, want Bb major", roman[3].Chord)
	}
	// IVmaj7 = Fmaj7 (root 5)
	if roman[4].Chord.Root != 5 || roman[4].Chord.Quality != ChordMajor7 {
		t.Errorf("roman[4] = %+v, want Fmaj7", roman[4].Chord)
	}
}
