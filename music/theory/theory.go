package theory

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

var (
	sharpNames = [12]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}
	flatNames  = [12]string{"C", "Db", "D", "Eb", "E", "F", "Gb", "G", "Ab", "A", "Bb", "B"}
)

var naturalPitchClass = map[byte]int{
	'C': 0, 'c': 0,
	'D': 2, 'd': 2,
	'E': 4, 'e': 4,
	'F': 5, 'f': 5,
	'G': 7, 'g': 7,
	'A': 9, 'a': 9,
	'B': 11, 'b': 11,
}

// ParsePitchClass parses a pitch class name such as "C", "F#", "Bb", or "D♭"
// into an integer in [0, 11].
func ParsePitchClass(name string) (int, error) {
	s := normalizeAccidentals(strings.TrimSpace(name))
	if len(s) == 0 {
		return 0, fmt.Errorf("empty pitch class")
	}
	base, ok := naturalPitchClass[s[0]]
	if !ok {
		return 0, fmt.Errorf("invalid pitch class %q", name)
	}
	acc, rest := consumeAccidentals(s[1:])
	if rest != "" {
		return 0, fmt.Errorf("invalid pitch class %q", name)
	}
	return mod12(base + acc), nil
}

// ParseNote parses scientific pitch notation (e.g., "C4" -> 60, "F#3" -> 54,
// "Bb2" -> 46, "C-1" -> 0) into a MIDI note number in [0, 127].
func ParseNote(name string) (int, error) {
	s := normalizeAccidentals(strings.TrimSpace(name))
	if len(s) < 2 {
		return 0, fmt.Errorf("invalid note name %q", name)
	}
	base, ok := naturalPitchClass[s[0]]
	if !ok {
		return 0, fmt.Errorf("invalid note name %q", name)
	}
	acc, rest := consumeAccidentals(s[1:])
	if rest == "" {
		return 0, fmt.Errorf("missing octave in note name %q", name)
	}
	octave, err := strconv.Atoi(rest)
	if err != nil {
		return 0, fmt.Errorf("invalid octave in note name %q: %w", name, err)
	}
	midi := (octave+1)*12 + base + acc
	if midi < MinMIDI || midi > MaxMIDI {
		return 0, fmt.Errorf("note %q (MIDI %d) out of range [%d, %d]", name, midi, MinMIDI, MaxMIDI)
	}
	return midi, nil
}

// Note returns the MIDI number of a note name such as "C4" or "F#3", and
// panics on a name ParseNote rejects: it is for names written in code.
func Note(name string) int {
	m, err := ParseNote(name)
	if err != nil {
		panic(err)
	}
	return m
}

// FormatNote formats a MIDI note number using sharp accidentals (e.g., 60 -> "C4").
func FormatNote(midi int) string {
	pc := mod12(midi)
	octave := floorDiv(midi, 12) - 1
	return fmt.Sprintf("%s%d", sharpNames[pc], octave)
}

// FormatNoteFlat formats a MIDI note number using flat accidentals (e.g., 61 -> "Db4").
func FormatNoteFlat(midi int) string {
	pc := mod12(midi)
	octave := floorDiv(midi, 12) - 1
	return fmt.Sprintf("%s%d", flatNames[pc], octave)
}

// MIDIToFreq converts a MIDI note number to frequency in Hz (A4 = 440 Hz).
func MIDIToFreq(midi int) float64 {
	return 440.0 * math.Pow(2.0, float64(midi-69)/12.0)
}

// FreqToMIDI converts a positive frequency in Hz into a fractional MIDI note number.
func FreqToMIDI(freq float64) float64 {
	if freq <= 0 {
		return 0
	}
	return 69.0 + 12.0*math.Log2(freq/440.0)
}

// ClampMIDI clamps midi into [low, high] (and global [0, 127]).
func ClampMIDI(midi, low, high int) int {
	if low < MinMIDI {
		low = MinMIDI
	}
	if high > MaxMIDI {
		high = MaxMIDI
	}
	if low > high {
		low, high = high, low
	}
	return clampInt(midi, low, high)
}

// TransposeToRange shifts midi by octaves until it lies within [low, high],
// clamping if the target span is narrower than one octave.
func TransposeToRange(midi, low, high int) int {
	if low > high {
		low, high = high, low
	}
	for midi < low {
		midi += 12
	}
	for midi > high {
		midi -= 12
	}
	return ClampMIDI(midi, low, high)
}

// ScaleType identifies a musical scale or church mode.
type ScaleType string

const (
	ScaleMajor           ScaleType = "major"
	ScaleNaturalMinor    ScaleType = "natural_minor"
	ScaleHarmonicMinor   ScaleType = "harmonic_minor"
	ScaleMelodicMinor    ScaleType = "melodic_minor"
	ScaleDorian          ScaleType = "dorian"
	ScalePhrygian        ScaleType = "phrygian"
	ScaleLydian          ScaleType = "lydian"
	ScaleMixolydian      ScaleType = "mixolydian"
	ScaleLocrian         ScaleType = "locrian"
	ScaleMajorPentatonic ScaleType = "major_pentatonic"
	ScaleMinorPentatonic ScaleType = "minor_pentatonic"
	ScaleBlues           ScaleType = "blues"
	ScaleWholeTone       ScaleType = "whole_tone"
)

var scaleDefinitions = map[ScaleType][]int{
	ScaleMajor:           {0, 2, 4, 5, 7, 9, 11},
	ScaleNaturalMinor:    {0, 2, 3, 5, 7, 8, 10},
	ScaleHarmonicMinor:   {0, 2, 3, 5, 7, 8, 11},
	ScaleMelodicMinor:    {0, 2, 3, 5, 7, 9, 11},
	ScaleDorian:          {0, 2, 3, 5, 7, 9, 10},
	ScalePhrygian:        {0, 1, 3, 5, 7, 8, 10},
	ScaleLydian:          {0, 2, 4, 6, 7, 9, 11},
	ScaleMixolydian:      {0, 2, 4, 5, 7, 9, 10},
	ScaleLocrian:         {0, 1, 3, 5, 6, 8, 10},
	ScaleMajorPentatonic: {0, 2, 4, 7, 9},
	ScaleMinorPentatonic: {0, 3, 5, 7, 10},
	ScaleBlues:           {0, 3, 5, 6, 7, 10},
	ScaleWholeTone:       {0, 2, 4, 6, 8, 10},
}

var scaleAliases = map[string]ScaleType{
	"major":            ScaleMajor,
	"ionian":           ScaleMajor,
	"minor":            ScaleNaturalMinor,
	"natural_minor":    ScaleNaturalMinor,
	"aeolian":          ScaleNaturalMinor,
	"harmonic_minor":   ScaleHarmonicMinor,
	"melodic_minor":    ScaleMelodicMinor,
	"dorian":           ScaleDorian,
	"phrygian":         ScalePhrygian,
	"lydian":           ScaleLydian,
	"mixolydian":       ScaleMixolydian,
	"locrian":          ScaleLocrian,
	"pentatonic":       ScaleMajorPentatonic,
	"major_pentatonic": ScaleMajorPentatonic,
	"minor_pentatonic": ScaleMinorPentatonic,
	"blues":            ScaleBlues,
	"whole_tone":       ScaleWholeTone,
}

// ScaleTypes returns the canonical list of supported scale types.
func ScaleTypes() []ScaleType {
	return []ScaleType{
		ScaleMajor,
		ScaleNaturalMinor,
		ScaleHarmonicMinor,
		ScaleMelodicMinor,
		ScaleDorian,
		ScalePhrygian,
		ScaleLydian,
		ScaleMixolydian,
		ScaleLocrian,
		ScaleMajorPentatonic,
		ScaleMinorPentatonic,
		ScaleBlues,
		ScaleWholeTone,
	}
}

// Scale represents a pitch-class root paired with its semitone intervals.
type Scale struct {
	Root      int       // Pitch class in [0, 11].
	Type      ScaleType // Canonical scale type.
	Intervals []int     // Ascending semitone offsets from Root.
}

// NewScale creates a Scale from a pitch-class name (e.g., "C", "F#", "Bb")
// and a scale or mode name.
func NewScale(root string, scaleType ScaleType) (Scale, error) {
	pc, err := ParsePitchClass(root)
	if err != nil {
		return Scale{}, err
	}
	return ScaleFromPitchClass(pc, scaleType)
}

// ScaleFromPitchClass creates a Scale from a pitch class in [0, 11] (or any MIDI note).
func ScaleFromPitchClass(rootPitch int, scaleType ScaleType) (Scale, error) {
	key := strings.ToLower(strings.TrimSpace(string(scaleType)))
	canonical, ok := scaleAliases[key]
	if !ok {
		return Scale{}, fmt.Errorf("unknown scale type %q", scaleType)
	}
	intervals := slices.Clone(scaleDefinitions[canonical])
	return Scale{
		Root:      mod12(rootPitch),
		Type:      canonical,
		Intervals: intervals,
	}, nil
}

// Degree returns the MIDI note for a 0-indexed scale degree anchored at octave.
// Negative degrees and degrees >= len(Intervals) wrap cleanly across octaves.
func (s Scale) Degree(degree int, octave int) int {
	n := len(s.Intervals)
	if n == 0 {
		return ClampMIDI((octave+1)*12+s.Root, MinMIDI, MaxMIDI)
	}
	octOffset := floorDiv(degree, n)
	idx := degree - octOffset*n
	midi := (octave+1+octOffset)*12 + s.Root + s.Intervals[idx]
	return ClampMIDI(midi, MinMIDI, MaxMIDI)
}

// Contains reports whether midi belongs to the scale.
func (s Scale) Contains(midi int) bool {
	pc := mod12(midi - s.Root)
	return slices.Contains(s.Intervals, pc)
}

// NotesInRange returns all MIDI notes belonging to the scale inside [lowMIDI, highMIDI].
func (s Scale) NotesInRange(lowMIDI, highMIDI int) []int {
	if lowMIDI < MinMIDI {
		lowMIDI = MinMIDI
	}
	if highMIDI > MaxMIDI {
		highMIDI = MaxMIDI
	}
	if lowMIDI > highMIDI || len(s.Intervals) == 0 {
		return nil
	}
	out := make([]int, 0, (highMIDI-lowMIDI)/2+2)
	for m := lowMIDI; m <= highMIDI; m++ {
		if s.Contains(m) {
			out = append(out, m)
		}
	}
	return out
}

// Quantize snaps midi to the nearest pitch in the scale. Ties prefer the lower note
// for deterministic behavior.
func (s Scale) Quantize(midi int) int {
	midi = ClampMIDI(midi, MinMIDI, MaxMIDI)
	if len(s.Intervals) == 0 || s.Contains(midi) {
		return midi
	}
	for dist := 1; dist <= 12; dist++ {
		if midi-dist >= MinMIDI && s.Contains(midi-dist) {
			return midi - dist
		}
		if midi+dist <= MaxMIDI && s.Contains(midi+dist) {
			return midi + dist
		}
	}
	return midi
}

// DiatonicChord builds a diatonic triad (seventh=false) or seventh chord
// (seventh=true) by stacking scale thirds starting at 0-indexed degree.
func (s Scale) DiatonicChord(degree int, octave int, seventh bool) Chord {
	count := 3
	if seventh {
		count = 4
	}
	notes := make([]int, count)
	for i := range count {
		notes[i] = s.Degree(degree+i*2, octave)
	}
	rootPC := mod12(notes[0])
	quality := identifyChordQuality(notes)
	return Chord{
		Root:    rootPC,
		Bass:    rootPC,
		Quality: quality,
		Notes:   notes,
	}
}

// ChordQuality identifies a chord formula.
type ChordQuality string

const (
	ChordMajor      ChordQuality = "maj"
	ChordMinor      ChordQuality = "min"
	ChordDiminished ChordQuality = "dim"
	ChordAugmented  ChordQuality = "aug"
	ChordSus2       ChordQuality = "sus2"
	ChordSus4       ChordQuality = "sus4"
	ChordMajor7     ChordQuality = "maj7"
	ChordMinor7     ChordQuality = "min7"
	ChordDominant7  ChordQuality = "dom7"
	ChordHalfDim7   ChordQuality = "m7b5"
	ChordDim7       ChordQuality = "dim7"
	ChordAdd9       ChordQuality = "add9"
	ChordMinorAdd9  ChordQuality = "madd9"
	ChordMajor9     ChordQuality = "maj9"
	ChordMinor9     ChordQuality = "min9"
	Chord6          ChordQuality = "6"
	ChordMinor6     ChordQuality = "min6"
	ChordPower      ChordQuality = "5"
)

var chordIntervals = map[ChordQuality][]int{
	ChordMajor:      {0, 4, 7},
	ChordMinor:      {0, 3, 7},
	ChordDiminished: {0, 3, 6},
	ChordAugmented:  {0, 4, 8},
	ChordSus2:       {0, 2, 7},
	ChordSus4:       {0, 5, 7},
	ChordMajor7:     {0, 4, 7, 11},
	ChordMinor7:     {0, 3, 7, 10},
	ChordDominant7:  {0, 4, 7, 10},
	ChordHalfDim7:   {0, 3, 6, 10},
	ChordDim7:       {0, 3, 6, 9},
	ChordAdd9:       {0, 4, 7, 14},
	ChordMinorAdd9:  {0, 3, 7, 14},
	ChordMajor9:     {0, 4, 7, 11, 14},
	ChordMinor9:     {0, 3, 7, 10, 14},
	Chord6:          {0, 4, 7, 9},
	ChordMinor6:     {0, 3, 7, 9},
	ChordPower:      {0, 7},
}

// Chord represents a musical harmony along with a concrete MIDI voicing.
type Chord struct {
	Root    int          // Root pitch class in [0, 11].
	Bass    int          // Bass pitch class in [0, 11] (equals Root unless slash chord).
	Quality ChordQuality // Canonical chord quality.
	Notes   []int        // Voiced MIDI notes in ascending order.
}

// NewChord builds a root-position Chord at octave.
func NewChord(root string, quality ChordQuality, octave int) (Chord, error) {
	pc, err := ParsePitchClass(root)
	if err != nil {
		return Chord{}, err
	}
	return ChordFromPitchClass(pc, quality, octave)
}

// ChordFromPitchClass builds a root-position Chord from a pitch class and quality.
func ChordFromPitchClass(rootPC int, quality ChordQuality, octave int) (Chord, error) {
	canonical, ok := resolveChordQuality(string(quality))
	if !ok {
		return Chord{}, fmt.Errorf("unknown chord quality %q", quality)
	}
	intervals := chordIntervals[canonical]
	base := (octave+1)*12 + mod12(rootPC)
	notes := make([]int, len(intervals))
	for i, iv := range intervals {
		notes[i] = ClampMIDI(base+iv, MinMIDI, MaxMIDI)
	}
	pc := mod12(rootPC)
	return Chord{
		Root:    pc,
		Bass:    pc,
		Quality: canonical,
		Notes:   notes,
	}, nil
}

// ParseChord parses a chord symbol (e.g., "C", "Am", "Fmaj7", "G7", "Dm9",
// "Cadd9", "F#m7b5", "G/B") into a Chord voiced at octave.
func ParseChord(symbol string, octave int) (Chord, error) {
	raw := normalizeAccidentals(strings.TrimSpace(symbol))
	if raw == "" {
		return Chord{}, fmt.Errorf("empty chord symbol")
	}

	mainPart := raw
	var bassPart string
	if idx := strings.IndexByte(raw, '/'); idx >= 0 {
		mainPart = raw[:idx]
		bassPart = raw[idx+1:]
	}
	if len(mainPart) == 0 {
		return Chord{}, fmt.Errorf("invalid chord symbol %q", symbol)
	}

	base, ok := naturalPitchClass[mainPart[0]]
	if !ok {
		return Chord{}, fmt.Errorf("invalid chord root in %q", symbol)
	}
	acc, qualStr := consumeAccidentals(mainPart[1:])
	rootPC := mod12(base + acc)

	quality, ok := resolveChordQuality(qualStr)
	if !ok {
		return Chord{}, fmt.Errorf("unsupported chord quality %q in %q", qualStr, symbol)
	}

	ch, err := ChordFromPitchClass(rootPC, quality, octave)
	if err != nil {
		return Chord{}, err
	}
	if bassPart != "" {
		bassPC, err := ParsePitchClass(bassPart)
		if err != nil {
			return Chord{}, fmt.Errorf("invalid slash bass %q in %q: %w", bassPart, symbol, err)
		}
		ch.Bass = bassPC
	}
	return ch, nil
}

// BassNote returns the chord's bass pitch class placed in octave.
func (c Chord) BassNote(octave int) int {
	return ClampMIDI((octave+1)*12+mod12(c.Bass), MinMIDI, MaxMIDI)
}

// Invert rotates the chord voicing by inversion steps (positive moves the lowest
// note up an octave; negative moves the highest note down an octave).
func (c Chord) Invert(inversion int) Chord {
	cp := c
	cp.Notes = slices.Clone(c.Notes)
	if len(cp.Notes) < 2 || inversion == 0 {
		return cp
	}
	slices.Sort(cp.Notes)
	if inversion > 0 {
		for range inversion {
			low := cp.Notes[0] + 12
			if low > MaxMIDI {
				break
			}
			copy(cp.Notes, cp.Notes[1:])
			cp.Notes[len(cp.Notes)-1] = low
			slices.Sort(cp.Notes)
		}
	} else {
		for range -inversion {
			high := cp.Notes[len(cp.Notes)-1] - 12
			if high < MinMIDI {
				break
			}
			copy(cp.Notes[1:], cp.Notes[:len(cp.Notes)-1])
			cp.Notes[0] = high
			slices.Sort(cp.Notes)
		}
	}
	return cp
}

// OpenVoicing spreads a close chord into a wider piano voicing (raising the inner
// second voice by an octave for triads, or applying drop-2 for 4+ note chords).
func (c Chord) OpenVoicing() Chord {
	cp := c
	cp.Notes = slices.Clone(c.Notes)
	slices.Sort(cp.Notes)
	switch len(cp.Notes) {
	case 0, 1, 2:
		return cp
	case 3:
		// Open triad: raise the middle tone by an octave (1 - 5 - 10).
		if cp.Notes[1]+12 <= MaxMIDI {
			cp.Notes[1] += 12
		}
	default:
		// Drop-2 voicing: lower the second-highest note by an octave.
		idx := len(cp.Notes) - 2
		if cp.Notes[idx]-12 >= MinMIDI {
			cp.Notes[idx] -= 12
		}
	}
	slices.Sort(cp.Notes)
	return cp
}

// VoiceLead selects an inversion and octave placement of next within
// [lowMIDI, highMIDI] that minimizes total semitone motion from prev.
func VoiceLead(prev []int, next Chord, lowMIDI, highMIDI int) []int {
	if len(next.Notes) == 0 {
		return nil
	}
	if lowMIDI < MinMIDI {
		lowMIDI = MinMIDI
	}
	if highMIDI > MaxMIDI {
		highMIDI = MaxMIDI
	}
	if lowMIDI > highMIDI {
		lowMIDI, highMIDI = highMIDI, lowMIDI
	}

	candidates := generateVoicingCandidates(next, lowMIDI, highMIDI)
	if len(candidates) == 0 {
		fallback := make([]int, len(next.Notes))
		for i, n := range next.Notes {
			fallback[i] = TransposeToRange(n, lowMIDI, highMIDI)
		}
		slices.Sort(fallback)
		return fallback
	}

	targetCenter := float64(lowMIDI+highMIDI) / 2.0
	if len(prev) == 0 {
		best := candidates[0]
		bestScore := math.MaxFloat64
		for _, cand := range candidates {
			s := math.Abs(meanMIDI(cand) - targetCenter)
			if s < bestScore {
				bestScore = s
				best = cand
			}
		}
		return slices.Clone(best)
	}

	prevSorted := slices.Clone(prev)
	slices.Sort(prevSorted)
	prevCenter := meanMIDI(prevSorted)

	best := candidates[0]
	bestCost := math.MaxFloat64
	for _, cand := range candidates {
		cost := voiceLeadCost(prevSorted, cand, prevCenter, targetCenter)
		if cost < bestCost {
			bestCost = cost
			best = cand
		}
	}
	return slices.Clone(best)
}

// VoiceLeadProgression applies smooth voice leading across a sequence of chords
// within [lowMIDI, highMIDI].
func VoiceLeadProgression(chords []Chord, lowMIDI, highMIDI int) []Chord {
	if len(chords) == 0 {
		return nil
	}
	out := make([]Chord, len(chords))
	var prev []int
	for i, ch := range chords {
		voiced := ch
		voiced.Notes = VoiceLead(prev, ch, lowMIDI, highMIDI)
		out[i] = voiced
		prev = voiced.Notes
	}
	return out
}

// ChordEvent places a Chord on the musical beat timeline.
type ChordEvent struct {
	Start    float64
	Duration float64
	Chord    Chord
}

// ProgressionStep defines one harmonic step in a scale-relative chord progression.
type ProgressionStep struct {
	Degree     int          // 0-indexed scale degree (0=I, 1=ii, ..., 5=vi, 6=vii).
	Semitone   int          // Optional chromatic offset in semitones (e.g., -1 for bVII).
	Quality    ChordQuality // Optional quality override; empty uses diatonic quality.
	Seventh    bool         // Build a diatonic seventh chord when Quality is empty.
	BassDegree int          // Optional 0-indexed scale degree for slash bass; < 0 uses root.
	Beats      float64      // Step length multiplier relative to beatsPerChord (0 means 1.0).
}

var progressionPresets = map[string][]ProgressionStep{
	// Classic uplifting pop/video progression: I - V - vi - IV.
	"pop": {
		{Degree: 0, BassDegree: -1},
		{Degree: 4, BassDegree: -1},
		{Degree: 5, BassDegree: -1},
		{Degree: 3, BassDegree: -1},
	},
	// Pachelbel canon / lyrical piano underscore: I - V - vi - iii - IV - I - IV - V.
	"canon": {
		{Degree: 0, BassDegree: -1},
		{Degree: 4, BassDegree: -1},
		{Degree: 5, BassDegree: -1},
		{Degree: 2, BassDegree: -1},
		{Degree: 3, BassDegree: -1},
		{Degree: 0, BassDegree: -1},
		{Degree: 3, BassDegree: -1},
		{Degree: 4, BassDegree: -1},
	},
	// Japanese RPG / emotional anime "royal road": IVmaj7 - V - iii7 - vi7.
	"royal_road": {
		{Degree: 3, Seventh: true, BassDegree: -1},
		{Degree: 4, BassDegree: -1},
		{Degree: 2, Seventh: true, BassDegree: -1},
		{Degree: 5, Seventh: true, BassDegree: -1},
	},
	// Warm reflective BGM: vi - IV - I - V.
	"nostalgic": {
		{Degree: 5, BassDegree: -1},
		{Degree: 3, BassDegree: -1},
		{Degree: 0, BassDegree: -1},
		{Degree: 4, BassDegree: -1},
	},
	// Cozy jazz / focus loop: ii7 - V7 - Imaj7 - vi7.
	"lofi": {
		{Degree: 1, Seventh: true, BassDegree: -1},
		{Degree: 4, Seventh: true, BassDegree: -1},
		{Degree: 0, Seventh: true, BassDegree: -1},
		{Degree: 5, Seventh: true, BassDegree: -1},
	},
	// Open atmospheric underscore: Imaj7 - IVmaj7 - vi7 - V.
	"ambient": {
		{Degree: 0, Seventh: true, BassDegree: -1},
		{Degree: 3, Seventh: true, BassDegree: -1},
		{Degree: 5, Seventh: true, BassDegree: -1},
		{Degree: 4, BassDegree: -1},
	},
	// Minor exploration / game adventure loop: i - VI - III - VII.
	"adventure": {
		{Degree: 0, BassDegree: -1},
		{Degree: 5, BassDegree: -1},
		{Degree: 2, BassDegree: -1},
		{Degree: 6, BassDegree: -1},
	},
	// Lyrical minor with harmonic dominant resolution: i - VII - VI - V.
	"melancholy": {
		{Degree: 0, BassDegree: -1},
		{Degree: 6, BassDegree: -1},
		{Degree: 5, BassDegree: -1},
		{Degree: 4, Quality: ChordMajor, BassDegree: -1},
	},
	// Peaceful modal game loop: i7 - IV - i7 - VII.
	"dorian_drift": {
		{Degree: 0, Seventh: true, BassDegree: -1},
		{Degree: 3, Quality: ChordMajor, BassDegree: -1},
		{Degree: 0, Seventh: true, BassDegree: -1},
		{Degree: 6, BassDegree: -1},
	},
	// Classic cadence: I - IV - V - I.
	"cadence": {
		{Degree: 0, BassDegree: -1},
		{Degree: 3, BassDegree: -1},
		{Degree: 4, BassDegree: -1},
		{Degree: 0, BassDegree: -1},
	},
}

// ProgressionNames returns the sorted list of built-in BGM progression preset names.
func ProgressionNames() []string {
	names := make([]string, 0, len(progressionPresets))
	for name := range progressionPresets {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// BuildProgression constructs timed ChordEvents from a named BGM progression preset.
func BuildProgression(scale Scale, preset string, octave int, beatsPerChord float64) ([]ChordEvent, error) {
	if beatsPerChord <= 0 {
		beatsPerChord = 4.0
	}
	key := strings.ToLower(strings.TrimSpace(preset))
	if key == "axis" {
		key = "pop"
	}
	steps, ok := progressionPresets[key]
	if !ok {
		return nil, fmt.Errorf("unknown progression preset %q", preset)
	}

	events := make([]ChordEvent, 0, len(steps))
	cursor := 0.0
	for _, step := range steps {
		dur := beatsPerChord
		if step.Beats > 0 {
			dur = beatsPerChord * step.Beats
		}
		ch, err := buildStepChord(scale, step, octave)
		if err != nil {
			return nil, err
		}
		events = append(events, ChordEvent{
			Start:    cursor,
			Duration: dur,
			Chord:    ch,
		})
		cursor += dur
	}
	return events, nil
}

// ParseRomanProgression parses a slice of Roman numeral chord symbols relative to
// scale (e.g., ["I", "V", "vi", "IV"], ["ii7", "V7", "Imaj7"], ["i", "bVII", "bVI", "V"]).
func ParseRomanProgression(scale Scale, numerals []string, octave int, beatsPerChord float64) ([]ChordEvent, error) {
	if beatsPerChord <= 0 {
		beatsPerChord = 4.0
	}
	events := make([]ChordEvent, 0, len(numerals))
	cursor := 0.0
	for _, raw := range numerals {
		ch, err := parseRomanChord(scale, raw, octave)
		if err != nil {
			return nil, err
		}
		events = append(events, ChordEvent{
			Start:    cursor,
			Duration: beatsPerChord,
			Chord:    ch,
		})
		cursor += beatsPerChord
	}
	return events, nil
}

func buildStepChord(scale Scale, step ProgressionStep, octave int) (Chord, error) {
	var ch Chord
	if step.Quality != "" || step.Semitone != 0 {
		rootMIDI := scale.Degree(step.Degree, octave) + step.Semitone
		q := step.Quality
		if q == "" {
			q = scale.DiatonicChord(step.Degree, octave, step.Seventh).Quality
		}
		var err error
		ch, err = ChordFromPitchClass(mod12(rootMIDI), q, octave)
		if err != nil {
			return Chord{}, err
		}
	} else {
		ch = scale.DiatonicChord(step.Degree, octave, step.Seventh)
	}
	if step.BassDegree >= 0 {
		ch.Bass = mod12(scale.Degree(step.BassDegree, octave))
	}
	return ch, nil
}

func parseRomanChord(scale Scale, raw string, octave int) (Chord, error) {
	s := normalizeAccidentals(strings.TrimSpace(raw))
	if s == "" {
		return Chord{}, fmt.Errorf("empty roman numeral")
	}

	mainPart := s
	var slashPart string
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		mainPart = s[:idx]
		slashPart = s[idx+1:]
	}

	acc, rest := consumeAccidentals(mainPart)
	numeralLen := 0
	for numeralLen < len(rest) {
		c := rest[numeralLen]
		if c == 'I' || c == 'V' || c == 'i' || c == 'v' {
			numeralLen++
		} else {
			break
		}
	}
	if numeralLen == 0 {
		return Chord{}, fmt.Errorf("invalid roman numeral %q", raw)
	}
	numeral := rest[:numeralLen]
	suffix := rest[numeralLen:]

	degree, ok := romanToDegree(strings.ToUpper(numeral))
	if !ok {
		return Chord{}, fmt.Errorf("invalid roman numeral %q", raw)
	}
	isUpper := numeral == strings.ToUpper(numeral)

	rootMIDI := scale.Degree(degree, octave) + acc
	rootPC := mod12(rootMIDI)
	quality, err := resolveRomanQuality(isUpper, suffix)
	if err != nil {
		return Chord{}, fmt.Errorf("invalid roman numeral %q: %w", raw, err)
	}

	ch, err := ChordFromPitchClass(rootPC, quality, octave)
	if err != nil {
		return Chord{}, err
	}
	if slashPart != "" {
		if degNum, err := strconv.Atoi(slashPart); err == nil && degNum >= 1 {
			ch.Bass = mod12(scale.Degree(degNum-1, octave))
		} else if bassPC, err := ParsePitchClass(slashPart); err == nil {
			ch.Bass = bassPC
		} else {
			return Chord{}, fmt.Errorf("invalid slash bass %q in %q", slashPart, raw)
		}
	}
	return ch, nil
}

func romanToDegree(numeral string) (int, bool) {
	switch numeral {
	case "I":
		return 0, true
	case "II":
		return 1, true
	case "III":
		return 2, true
	case "IV":
		return 3, true
	case "V":
		return 4, true
	case "VI":
		return 5, true
	case "VII":
		return 6, true
	default:
		return 0, false
	}
}

func resolveRomanQuality(isUpper bool, suffix string) (ChordQuality, error) {
	switch suffix {
	case "":
		if isUpper {
			return ChordMajor, nil
		}
		return ChordMinor, nil
	case "7":
		if isUpper {
			return ChordDominant7, nil
		}
		return ChordMinor7, nil
	case "maj7", "M7":
		return ChordMajor7, nil
	case "maj9", "M9":
		return ChordMajor9, nil
	case "9":
		if isUpper {
			return ChordMajor9, nil
		}
		return ChordMinor9, nil
	case "dim", "°", "o":
		return ChordDiminished, nil
	case "dim7", "°7", "o7":
		return ChordDim7, nil
	case "m7b5", "ø", "ø7":
		return ChordHalfDim7, nil
	case "aug", "+":
		return ChordAugmented, nil
	case "sus2":
		return ChordSus2, nil
	case "sus4":
		return ChordSus4, nil
	case "add9":
		if isUpper {
			return ChordAdd9, nil
		}
		return ChordMinorAdd9, nil
	case "6":
		if isUpper {
			return Chord6, nil
		}
		return ChordMinor6, nil
	default:
		if q, ok := resolveChordQuality(suffix); ok {
			return q, nil
		}
		return "", fmt.Errorf("unsupported quality suffix %q", suffix)
	}
}

func resolveChordQuality(q string) (ChordQuality, bool) {
	trimmed := strings.TrimSpace(q)
	switch trimmed {
	case "M":
		return ChordMajor, true
	case "M7":
		return ChordMajor7, true
	case "M9":
		return ChordMajor9, true
	}
	switch strings.ToLower(trimmed) {
	case "", "maj", "major":
		return ChordMajor, true
	case "m", "min", "minor", "-":
		return ChordMinor, true
	case "dim", "°", "o":
		return ChordDiminished, true
	case "aug", "+":
		return ChordAugmented, true
	case "sus2":
		return ChordSus2, true
	case "sus4", "sus":
		return ChordSus4, true
	case "maj7", "δ7", "δ":
		return ChordMajor7, true
	case "m7", "min7", "-7":
		return ChordMinor7, true
	case "7", "dom7":
		return ChordDominant7, true
	case "m7b5", "min7b5", "half_dim7", "ø", "ø7":
		return ChordHalfDim7, true
	case "dim7", "°7", "o7":
		return ChordDim7, true
	case "add9":
		return ChordAdd9, true
	case "madd9", "minadd9":
		return ChordMinorAdd9, true
	case "maj9":
		return ChordMajor9, true
	case "m9", "min9":
		return ChordMinor9, true
	case "6", "maj6":
		return Chord6, true
	case "m6", "min6":
		return ChordMinor6, true
	case "5", "power":
		return ChordPower, true
	default:
		return "", false
	}
}

func identifyChordQuality(notes []int) ChordQuality {
	if len(notes) < 2 {
		return ChordMajor
	}
	base := notes[0]
	rel := make([]int, len(notes))
	for i, n := range notes {
		rel[i] = n - base
	}
	for _, q := range []ChordQuality{
		ChordMajor, ChordMinor, ChordDiminished, ChordAugmented,
		ChordMajor7, ChordMinor7, ChordDominant7, ChordHalfDim7, ChordDim7,
		ChordSus2, ChordSus4, Chord6, ChordMinor6,
	} {
		if slices.Equal(rel, chordIntervals[q]) {
			return q
		}
	}
	return ChordMajor
}

func generateVoicingCandidates(ch Chord, lowMIDI, highMIDI int) [][]int {
	base := slices.Clone(ch.Notes)
	slices.Sort(base)
	n := len(base)
	if n == 0 {
		return nil
	}

	var candidates [][]int
	for inv := 0; inv < n; inv++ {
		invChord := ch.Invert(inv)
		for shift := -4; shift <= 4; shift++ {
			cand := make([]int, len(invChord.Notes))
			inBounds := true
			for i, note := range invChord.Notes {
				m := note + shift*12
				if m < lowMIDI || m > highMIDI {
					inBounds = false
					break
				}
				cand[i] = m
			}
			if inBounds {
				candidates = append(candidates, cand)
			}
		}
	}
	return candidates
}

func voiceLeadCost(prev, cand []int, prevCenter, targetCenter float64) float64 {
	// Compare sorted voices by nearest pairing when chord cardinalities differ.
	var move float64
	if len(prev) == len(cand) {
		for i := range prev {
			d := math.Abs(float64(cand[i] - prev[i]))
			move += d
			if d > 5 {
				move += (d - 5) * 0.5
			}
		}
	} else {
		for _, c := range cand {
			best := math.MaxFloat64
			for _, p := range prev {
				if d := math.Abs(float64(c - p)); d < best {
					best = d
				}
			}
			move += best
		}
		for _, p := range prev {
			best := math.MaxFloat64
			for _, c := range cand {
				if d := math.Abs(float64(c - p)); d < best {
					best = d
				}
			}
			move += best * 0.5
		}
	}
	// Small center-of-gravity regularization prevents voicings from drifting to range edges.
	candCenter := meanMIDI(cand)
	return move + math.Abs(candCenter-prevCenter)*0.25 + math.Abs(candCenter-targetCenter)*0.15
}

func meanMIDI(notes []int) float64 {
	if len(notes) == 0 {
		return 0
	}
	var sum float64
	for _, n := range notes {
		sum += float64(n)
	}
	return sum / float64(len(notes))
}

func normalizeAccidentals(s string) string {
	s = strings.ReplaceAll(s, "♯", "#")
	s = strings.ReplaceAll(s, "♭", "b")
	return s
}

func consumeAccidentals(s string) (offset int, rest string) {
	i := 0
	for i < len(s) {
		switch s[i] {
		case '#':
			offset++
			i++
		case 'b':
			offset--
			i++
		default:
			return offset, s[i:]
		}
	}
	return offset, ""
}

func mod12(n int) int {
	r := n % 12
	if r < 0 {
		r += 12
	}
	return r
}

func floorDiv(a, b int) int {
	q := a / b
	if (a^b) < 0 && a%b != 0 {
		q--
	}
	return q
}
