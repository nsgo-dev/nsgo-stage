package score

import (
	"math"
	"slices"
)

// rubatoCell is the beat span over which the rubato holds one tempo.
const rubatoCell = 0.25

// PhrasePosition returns how far beat is through its phrase, from 0 at the
// phrase's start toward 1 at its end. Phrases last phraseBeats from beat 0,
// and the last one ends at end.
func PhrasePosition(beat, phraseBeats, end float64) float64 {
	if phraseBeats <= 0 {
		return 0
	}
	start := math.Floor(beat/phraseBeats) * phraseBeats
	until := start + phraseBeats
	if end > start && end < until {
		until = end
	}
	return clampFloat((beat-start)/(until-start), 0, 1)
}

// rubatoShape is a player's tempo through a phrase, from -1 to 1: pressing
// on through its first part and broadening into its end, never a random
// wobble.
func rubatoShape(x float64) float64 {
	const press = 0.8
	if x < press {
		return 0.6 * math.Sin(math.Pi*x/press)
	}
	u := (x - press) / (1 - press)
	return -u * u
}

// ApplyRubato reshapes the score's tempo in phrases of phraseBeats up to
// end, by up to amount of it, over any tempo changes it has. Each phrase
// gives back the time it takes, so it starts and ends when it would
// without rubato.
func (s *Score) ApplyRubato(phraseBeats, end, amount float64) error {
	if amount == 0 || phraseBeats <= 0 || end <= 0 {
		return nil
	}
	base, err := NewTimeline(s.BPM, s.TimeSignature, s.TempoChanges, LoopRange{})
	if err != nil {
		return err
	}
	cells := int(math.Ceil(end / rubatoCell))
	beats := make([]float64, 0, cells+len(s.TempoChanges)+1)
	for c := range cells {
		beats = append(beats, float64(c)*rubatoCell)
	}
	for _, tc := range s.TempoChanges {
		beats = append(beats, tc.Beat)
	}
	beats = append(beats, end)
	slices.Sort(beats)
	beats = slices.Compact(beats)

	// Each span between beats holds one tempo: its base times its cell's
	// shape, times its phrase's share that keeps the phrase's length.
	type span struct {
		beat, base, shape float64
		phrase            int
	}
	spans := make([]span, len(beats))
	taken := map[int][2]float64{}
	for i, b := range beats {
		sp := span{beat: b, base: base.BPMAt(b), shape: 1, phrase: -1}
		if b < end {
			mid := min((math.Floor(b/rubatoCell)+0.5)*rubatoCell, end)
			sp.shape = 1 + amount*rubatoShape(PhrasePosition(mid, phraseBeats, end))
			sp.phrase = int(math.Floor(b / phraseBeats))
			// Seconds it lasts without rubato, and with its shape alone.
			plain := (beats[i+1] - b) / sp.base
			t := taken[sp.phrase]
			taken[sp.phrase] = [2]float64{t[0] + plain, t[1] + plain/sp.shape}
		}
		spans[i] = sp
	}
	changes := make([]TempoEvent, len(spans))
	for i, sp := range spans {
		bpm := sp.base * sp.shape
		if t, ok := taken[sp.phrase]; ok && t[0] > 0 {
			bpm *= t[1] / t[0]
		}
		changes[i] = TempoEvent{Beat: sp.beat, BPM: bpm}
	}
	s.BPM = changes[0].BPM
	s.TempoChanges = changes[1:]
	return nil
}

// SwellTrack plays each note of track louder toward the middle of its
// phrase and softer at its ends, by up to amount of its velocity.
func SwellTrack(track *Track, phraseBeats, end, amount float64) {
	if track == nil || amount == 0 || phraseBeats <= 0 {
		return
	}
	for i := range track.Notes {
		n := &track.Notes[i]
		if n.Velocity <= 0 {
			continue
		}
		x := PhrasePosition(n.Start, phraseBeats, end)
		n.Velocity = clampFloat(n.Velocity*(1+amount*(math.Sin(math.Pi*x)-0.5)), 0.01, 1)
	}
}
