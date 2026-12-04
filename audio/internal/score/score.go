package score

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo-stage/audio/synth"
)

const (
	// DefaultBPM is the default tempo in quarter-note beats per minute.
	DefaultBPM = 120.0
	// MinMIDI is the lowest valid MIDI note number (C-1).
	MinMIDI = 0
	// MaxMIDI is the highest valid MIDI note number (G9).
	MaxMIDI = 127
)

// TimeSignature describes the meter of a score.
type TimeSignature struct {
	Numerator   int
	Denominator int
}

// DefaultTimeSignature returns standard 4/4 time.
func DefaultTimeSignature() TimeSignature {
	return TimeSignature{Numerator: 4, Denominator: 4}
}

// Valid reports whether the time signature has a positive numerator and a
// power-of-two denominator.
func (ts TimeSignature) Valid() bool {
	if ts.Numerator <= 0 || ts.Denominator <= 0 {
		return false
	}
	return ts.Denominator&(ts.Denominator-1) == 0
}

// BeatsPerBar returns the number of quarter-note beats in a single bar.
func (ts TimeSignature) BeatsPerBar() float64 {
	if !ts.Valid() {
		return 4.0
	}
	return float64(ts.Numerator) * (4.0 / float64(ts.Denominator))
}

// LoopRange specifies an optional seamless loop region in beats.
type LoopRange struct {
	Enabled   bool
	StartBeat float64
	EndBeat   float64
}

// Valid reports whether the loop range is enabled with well-ordered bounds.
func (l LoopRange) Valid() bool {
	return l.Enabled && l.StartBeat >= 0 && l.EndBeat > l.StartBeat
}

// DurationBeats returns the length of the loop region in beats, or 0 if invalid.
func (l LoopRange) DurationBeats() float64 {
	if !l.Valid() {
		return 0
	}
	return l.EndBeat - l.StartBeat
}

// TempoEvent changes the score tempo starting at Beat.
type TempoEvent struct {
	Beat float64
	BPM  float64
}

// NoteEvent represents a single musical note on a track timeline.
type NoteEvent struct {
	Start    float64 // Start position in quarter-note beats (>= 0).
	Duration float64 // Note length in quarter-note beats (> 0).
	MIDI     int     // MIDI note number in [0, 127].
	Velocity float64 // Normalized note velocity in [0.0, 1.0].
	Channel  int     // Optional MIDI channel in [0, 15].
}

// End returns the beat position where the note finishes.
func (n NoteEvent) End() float64 {
	return n.Start + n.Duration
}

// MIDIVelocity converts the normalized Velocity into a 7-bit MIDI velocity (0..127).
func (n NoteEvent) MIDIVelocity() uint8 {
	v := clampFloat(n.Velocity, 0, 1)
	return uint8(math.Round(v * 127))
}

// PedalEvent represents a sustain pedal (MIDI CC64) change at Beat.
type PedalEvent struct {
	Beat  float64 // Beat position (>= 0).
	Value float64 // Normalized pedal depth in [0.0, 1.0]; >= 0.5 holds sustain.
}

// PedalDown returns a full sustain-on pedal event at beat.
func PedalDown(beat float64) PedalEvent {
	return PedalEvent{Beat: beat, Value: 1.0}
}

// PedalUp returns a sustain-off pedal event at beat.
func PedalUp(beat float64) PedalEvent {
	return PedalEvent{Beat: beat, Value: 0.0}
}

// IsDown reports whether the sustain pedal is engaged.
func (p PedalEvent) IsDown() bool {
	return p.Value >= 0.5
}

// Track holds timed note and sustain pedal events for a single instrument voice.
type Track struct {
	Name       string
	Instrument string      // Voice or preset name (e.g., "piano", "electric_piano", "pad").
	Program    int         // General MIDI program number in [0, 127].
	Bank       int         // SoundFont bank number (>= 0).
	Synth      synth.Synth // Plays the notes when set, before a SoundFont preset or a built-in voice.
	Volume     float64
	Pan        float64 // Stereo pan in [-1.0, 1.0].
	ReverbSend float64 // Aux reverb send level in [0.0, 1.0].
	Muted      bool
	Notes      []NoteEvent
	Pedals     []PedalEvent
	Sounds     []SoundEvent
}

// SoundEvent plays recorded audio on a track from Beat, through the track's
// volume, pan and reverb, until the audio ends.
type SoundEvent struct {
	Beat    float64
	Samples []float32 // Interleaved stereo.
	Rate    int       // Samples per second of Samples.
	Speed   float64   // How fast it plays: 2 is twice as fast and an octave higher.
	Start   int       // First stereo frame of Samples played.
	End     int       // Stereo frame Samples stop at.
	Volume  float64
}

// Frames returns how many output frames at sampleRate the sound lasts.
func (e SoundEvent) Frames(sampleRate int) int64 {
	return int64(math.Ceil(float64(e.End-e.Start) * float64(sampleRate) / float64(e.Rate) / e.Speed))
}

// NewTrack creates a track with sensible default mixing parameters.
func NewTrack(name, instrument string, program int) *Track {
	return &Track{
		Name:       name,
		Instrument: instrument,
		Program:    clampInt(program, 0, 127),
		Volume:     1.0,
		Pan:        0.0,
		ReverbSend: 0.25,
	}
}

// AddNote appends a single note event to the track.
func (t *Track) AddNote(start, duration float64, midi int, velocity float64) {
	t.Notes = append(t.Notes, NoteEvent{
		Start:    start,
		Duration: duration,
		MIDI:     midi,
		Velocity: velocity,
	})
}

// AddNotes appends one or more note events to the track.
func (t *Track) AddNotes(notes ...NoteEvent) {
	t.Notes = append(t.Notes, notes...)
}

// AddChord appends simultaneous notes for each MIDI pitch in midis.
func (t *Track) AddChord(start, duration float64, midis []int, velocity float64) {
	for _, m := range midis {
		t.AddNote(start, duration, m, velocity)
	}
}

// AddPedal appends a sustain-down event at startBeat and a sustain-up event at endBeat.
func (t *Track) AddPedal(startBeat, endBeat float64) {
	if endBeat <= startBeat {
		return
	}
	t.Pedals = append(t.Pedals, PedalDown(startBeat), PedalUp(endBeat))
}

// AddPedalEvent appends a raw pedal event at beat with normalized value in [0, 1].
func (t *Track) AddPedalEvent(beat, value float64) {
	t.Pedals = append(t.Pedals, PedalEvent{Beat: beat, Value: value})
}

// SortEvents orders notes and pedal events deterministically by timeline position.
func (t *Track) SortEvents() {
	slices.SortStableFunc(t.Notes, compareNoteEvents)
	slices.SortStableFunc(t.Pedals, comparePedalEvents)
}

// EndBeat returns the furthest beat reached by any note or pedal event on the track.
func (t *Track) EndBeat() float64 {
	var maxBeat float64
	for _, n := range t.Notes {
		if end := n.End(); end > maxBeat {
			maxBeat = end
		}
	}
	for _, p := range t.Pedals {
		if p.Beat > maxBeat {
			maxBeat = p.Beat
		}
	}
	return maxBeat
}

// Clone returns a deep copy of the track.
func (t *Track) Clone() *Track {
	if t == nil {
		return nil
	}
	cp := *t
	cp.Notes = slices.Clone(t.Notes)
	cp.Pedals = slices.Clone(t.Pedals)
	cp.Sounds = slices.Clone(t.Sounds)
	return &cp
}

// Score is the top-level musical intermediate representation produced by scripts
// and consumed by the synthesizer.
type Score struct {
	Title          string
	Seed           int64
	BPM            float64
	TimeSignature  TimeSignature
	TempoChanges   []TempoEvent
	Loop           LoopRange
	TargetDuration float64 // Optional target duration in seconds for timed video export.
	FadeIn         float64 // Optional fade-in duration in seconds.
	FadeOut        float64 // Optional fade-out duration in seconds.
	TailSeconds    float64 // Optional release/reverb tail duration in seconds.
	Length         float64 // Optional length in beats the natural ending lasts at least, before its tail.
	MasterVolume   float64
	Tracks         []*Track
}

// NewScore initializes a score with default 4/4 meter and unity master volume.
func NewScore(title string, bpm float64, seed int64) *Score {
	if bpm <= 0 {
		bpm = DefaultBPM
	}
	return &Score{
		Title:         title,
		Seed:          seed,
		BPM:           bpm,
		TimeSignature: DefaultTimeSignature(),
		MasterVolume:  1.0,
	}
}

// AddTrack creates, appends, and returns a new track on the score.
func (s *Score) AddTrack(name, instrument string, program int) *Track {
	tr := NewTrack(name, instrument, program)
	s.Tracks = append(s.Tracks, tr)
	return tr
}

// Track returns the first track matching name, or nil if none exists.
func (s *Score) Track(name string) *Track {
	for _, tr := range s.Tracks {
		if tr != nil && tr.Name == name {
			return tr
		}
	}
	return nil
}

// AddTempoChange registers a tempo change at beat.
func (s *Score) AddTempoChange(beat, bpm float64) {
	s.TempoChanges = append(s.TempoChanges, TempoEvent{Beat: beat, BPM: bpm})
}

// SetLoop enables looping over [startBeat, endBeat).
func (s *Score) SetLoop(startBeat, endBeat float64) {
	s.Loop = LoopRange{
		Enabled:   true,
		StartBeat: startBeat,
		EndBeat:   endBeat,
	}
}

// SetLoopBars enables looping over 0-indexed bars [startBar, endBar).
func (s *Score) SetLoopBars(startBar, endBar int) {
	bpb := s.TimeSignature.BeatsPerBar()
	s.SetLoop(float64(startBar)*bpb, float64(endBar)*bpb)
}

// Normalize clamps out-of-range musical values and deterministically sorts all
// tempo, note, and pedal events across the score.
func (s *Score) Normalize() {
	if s.BPM <= 0 {
		s.BPM = DefaultBPM
	}
	if !s.TimeSignature.Valid() {
		s.TimeSignature = DefaultTimeSignature()
	}
	if s.MasterVolume < 0 {
		s.MasterVolume = 0
	}
	if s.FadeIn < 0 {
		s.FadeIn = 0
	}
	if s.FadeOut < 0 {
		s.FadeOut = 0
	}
	if s.TailSeconds < 0 {
		s.TailSeconds = 0
	}
	if s.TargetDuration < 0 {
		s.TargetDuration = 0
	}
	if len(s.TempoChanges) > 0 {
		slices.SortStableFunc(s.TempoChanges, func(a, b TempoEvent) int {
			return cmp.Compare(a.Beat, b.Beat)
		})
	}
	for _, tr := range s.Tracks {
		if tr == nil {
			continue
		}
		tr.Program = clampInt(tr.Program, 0, 127)
		if tr.Bank < 0 {
			tr.Bank = 0
		}
		if tr.Volume < 0 {
			tr.Volume = 0
		}
		tr.Pan = clampFloat(tr.Pan, -1, 1)
		tr.ReverbSend = clampFloat(tr.ReverbSend, 0, 1)
		for i := range tr.Notes {
			n := &tr.Notes[i]
			if n.Start < 0 {
				n.Start = 0
			}
			n.MIDI = clampInt(n.MIDI, MinMIDI, MaxMIDI)
			n.Velocity = clampFloat(n.Velocity, 0, 1)
			n.Channel = clampInt(n.Channel, 0, 15)
		}
		for i := range tr.Sounds {
			if tr.Sounds[i].Beat < 0 {
				tr.Sounds[i].Beat = 0
			}
		}
		for i := range tr.Pedals {
			p := &tr.Pedals[i]
			if p.Beat < 0 {
				p.Beat = 0
			}
			p.Value = clampFloat(p.Value, 0, 1)
		}
		tr.SortEvents()
	}
}

// Validate checks that the score IR is structurally sound for rendering.
func (s *Score) Validate() error {
	if s == nil {
		return errors.New("score is nil")
	}
	if s.BPM <= 0 || math.IsNaN(s.BPM) || math.IsInf(s.BPM, 0) {
		return fmt.Errorf("invalid score BPM: %v", s.BPM)
	}
	if !s.TimeSignature.Valid() {
		return fmt.Errorf("invalid time signature: %d/%d", s.TimeSignature.Numerator, s.TimeSignature.Denominator)
	}
	if s.TargetDuration < 0 || math.IsNaN(s.TargetDuration) || math.IsInf(s.TargetDuration, 0) {
		return fmt.Errorf("invalid target duration: %v", s.TargetDuration)
	}
	if s.FadeIn < 0 || math.IsNaN(s.FadeIn) || math.IsInf(s.FadeIn, 0) {
		return fmt.Errorf("invalid fade-in duration: %v", s.FadeIn)
	}
	if s.FadeOut < 0 || math.IsNaN(s.FadeOut) || math.IsInf(s.FadeOut, 0) {
		return fmt.Errorf("invalid fade-out duration: %v", s.FadeOut)
	}
	if s.TailSeconds < 0 || math.IsNaN(s.TailSeconds) || math.IsInf(s.TailSeconds, 0) {
		return fmt.Errorf("invalid tail duration: %v", s.TailSeconds)
	}
	if s.Length < 0 || math.IsNaN(s.Length) || math.IsInf(s.Length, 0) {
		return fmt.Errorf("invalid length: %v", s.Length)
	}
	if s.MasterVolume < 0 || math.IsNaN(s.MasterVolume) || math.IsInf(s.MasterVolume, 0) {
		return fmt.Errorf("invalid master volume: %v", s.MasterVolume)
	}
	if s.Loop.Enabled && !s.Loop.Valid() {
		return fmt.Errorf("invalid loop range: [%v, %v)", s.Loop.StartBeat, s.Loop.EndBeat)
	}
	for i, tc := range s.TempoChanges {
		if tc.Beat < 0 || math.IsNaN(tc.Beat) || math.IsInf(tc.Beat, 0) {
			return fmt.Errorf("tempo change %d has invalid beat: %v", i, tc.Beat)
		}
		if tc.BPM <= 0 || math.IsNaN(tc.BPM) || math.IsInf(tc.BPM, 0) {
			return fmt.Errorf("tempo change %d has invalid BPM: %v", i, tc.BPM)
		}
	}
	for ti, tr := range s.Tracks {
		if tr == nil {
			return fmt.Errorf("track %d is nil", ti)
		}
		if tr.Program < 0 || tr.Program > 127 {
			return fmt.Errorf("track %q has invalid program: %d", tr.Name, tr.Program)
		}
		if tr.Bank < 0 {
			return fmt.Errorf("track %q has negative bank: %d", tr.Name, tr.Bank)
		}
		for ni, n := range tr.Notes {
			if n.Start < 0 || math.IsNaN(n.Start) || math.IsInf(n.Start, 0) {
				return fmt.Errorf("track %q note %d has invalid start: %v", tr.Name, ni, n.Start)
			}
			if n.Duration <= 0 || math.IsNaN(n.Duration) || math.IsInf(n.Duration, 0) {
				return fmt.Errorf("track %q note %d has invalid duration: %v", tr.Name, ni, n.Duration)
			}
			if n.MIDI < MinMIDI || n.MIDI > MaxMIDI {
				return fmt.Errorf("track %q note %d has out-of-range MIDI: %d", tr.Name, ni, n.MIDI)
			}
			if n.Velocity < 0 || n.Velocity > 1 || math.IsNaN(n.Velocity) {
				return fmt.Errorf("track %q note %d has invalid velocity: %v", tr.Name, ni, n.Velocity)
			}
			if n.Channel < 0 || n.Channel > 15 {
				return fmt.Errorf("track %q note %d has invalid channel: %d", tr.Name, ni, n.Channel)
			}
		}
		for si, e := range tr.Sounds {
			if e.Beat < 0 || math.IsNaN(e.Beat) || math.IsInf(e.Beat, 0) {
				return fmt.Errorf("track %q sound %d has invalid beat: %v", tr.Name, si, e.Beat)
			}
			if e.Rate <= 0 || !(e.Speed > 0) || math.IsInf(e.Speed, 0) || e.Start < 0 || e.End > len(e.Samples)/2 || e.Start > e.End {
				return fmt.Errorf("track %q sound %d is not playable", tr.Name, si)
			}
			if e.Volume < 0 || math.IsNaN(e.Volume) || math.IsInf(e.Volume, 0) {
				return fmt.Errorf("track %q sound %d has invalid volume: %v", tr.Name, si, e.Volume)
			}
		}
		for pi, p := range tr.Pedals {
			if p.Beat < 0 || math.IsNaN(p.Beat) || math.IsInf(p.Beat, 0) {
				return fmt.Errorf("track %q pedal %d has invalid beat: %v", tr.Name, pi, p.Beat)
			}
			if p.Value < 0 || p.Value > 1 || math.IsNaN(p.Value) {
				return fmt.Errorf("track %q pedal %d has invalid value: %v", tr.Name, pi, p.Value)
			}
		}
	}
	return nil
}

// ContentEndBeat returns the maximum beat across all non-nil tracks.
func (s *Score) ContentEndBeat() float64 {
	var maxBeat float64
	for _, tr := range s.Tracks {
		if tr == nil {
			continue
		}
		if end := tr.EndBeat(); end > maxBeat {
			maxBeat = end
		}
	}
	return maxBeat
}

// Timeline constructs a Timeline from the score's tempo, meter, and loop metadata.
func (s *Score) Timeline() (*Timeline, error) {
	if s == nil {
		return nil, errors.New("score is nil")
	}
	return NewTimeline(s.BPM, s.TimeSignature, s.TempoChanges, s.Loop)
}

// Clone returns a deep copy of the score.
func (s *Score) Clone() *Score {
	if s == nil {
		return nil
	}
	cp := *s
	cp.TempoChanges = slices.Clone(s.TempoChanges)
	if len(s.Tracks) > 0 {
		cp.Tracks = make([]*Track, len(s.Tracks))
		for i, tr := range s.Tracks {
			cp.Tracks[i] = tr.Clone()
		}
	}
	return &cp
}

func compareNoteEvents(a, b NoteEvent) int {
	if c := cmp.Compare(a.Start, b.Start); c != 0 {
		return c
	}
	if c := cmp.Compare(a.MIDI, b.MIDI); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Duration, b.Duration); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Velocity, b.Velocity); c != 0 {
		return c
	}
	return cmp.Compare(a.Channel, b.Channel)
}

func comparePedalEvents(a, b PedalEvent) int {
	if c := cmp.Compare(a.Beat, b.Beat); c != 0 {
		return c
	}
	// Release before press at the exact same beat so re-pedaling clears cleanly.
	return cmp.Compare(a.Value, b.Value)
}

func clampInt(v, low, high int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

func clampFloat(v, low, high float64) float64 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}
