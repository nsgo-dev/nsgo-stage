package music

import (
	"slices"

	"github.com/oneo-me/nsgo-motion/music/internal/score"
	"github.com/oneo-me/nsgo-motion/music/theory"
)

// Style is a piano accompaniment texture.
type Style uint8

const (
	// Block strikes the whole chord on each step.
	Block Style = iota
	// Alberti plays low, high, middle, high.
	Alberti
	// Broken rolls up from the bass through the chord and back.
	Broken
	// Arpeggio runs through the chord in Pattern.Direction.
	Arpeggio
	// SustainedBass holds the bass under pulsing chords.
	SustainedBass
)

// Direction is the way an Arpeggio runs.
type Direction uint8

const (
	Up Direction = iota
	Down
	UpDown
)

// Pattern is how Sheet.Accompany plays a chord.
type Pattern struct {
	Style Style
	// Step is the beats between notes; 0 is 2 for Block, 1 for
	// SustainedBass and 0.5 for the others.
	Step float64
	// Velocity is how hard the pattern plays; 0 is 0.65.
	Velocity float64
	// Gate is how much of each step sounds, from 0 to 1; 0 is 0.9.
	Gate float64
	// BassOctave is the octave of Broken's and SustainedBass's bass; 0 is 2.
	BassOctave int
	// Direction and Octaves shape an Arpeggio; 0 octaves is 1.
	Direction Direction
	Octaves   int
	// Pedal holds the sustain pedal through the chord, lifting it PedalGap
	// beats before its end; 0 is 0.05.
	Pedal    bool
	PedalGap float64
}

// accompany returns the notes and pedal of chord played from start for
// length beats in the pattern p.
func accompany(start, length float64, chord theory.Chord, p Pattern) ([]score.NoteEvent, []score.PedalEvent) {
	if length <= 0 || len(chord.Notes) == 0 {
		return nil, nil
	}
	cfg := p.resolved()
	ev := theory.ChordEvent{Start: start, Duration: length, Chord: chord}
	ev.Chord.Notes = slices.Clone(chord.Notes)
	slices.Sort(ev.Chord.Notes)
	var notes []score.NoteEvent
	switch cfg.Style {
	case Alberti:
		notes = genAlbertiBass(ev, cfg)
	case Broken:
		notes = genBrokenChord(ev, cfg)
	case Arpeggio:
		notes = genArpeggio(ev, cfg)
	case SustainedBass:
		notes = genSustainedBass(ev, cfg)
	default:
		notes = genBlockChord(ev, cfg)
	}
	if !cfg.Pedal {
		return notes, nil
	}
	release := start + length - cfg.PedalGap
	if release <= start {
		release = start + length*0.9
	}
	return notes, []score.PedalEvent{score.PedalDown(start), score.PedalUp(release)}
}

func (p Pattern) resolved() Pattern {
	if p.Step <= 0 {
		switch p.Style {
		case Block:
			p.Step = 2.0
		case SustainedBass:
			p.Step = 1.0
		default:
			p.Step = 0.5
		}
	}
	if p.Velocity <= 0 {
		p.Velocity = 0.65
	}
	p.Velocity = clampFloat(p.Velocity, 0.05, 1.0)
	if p.Gate <= 0 {
		p.Gate = 0.9
	}
	p.Gate = clampFloat(p.Gate, 0.05, 1.0)
	if p.BassOctave <= 0 {
		p.BassOctave = 2
	}
	if p.Octaves <= 0 {
		p.Octaves = 1
	}
	if p.PedalGap <= 0 {
		p.PedalGap = 0.05
	}
	return p
}

func clampFloat(v, low, high float64) float64 { return min(max(v, low), high) }

func genBlockChord(ev theory.ChordEvent, cfg Pattern) []score.NoteEvent {
	var out []score.NoteEvent
	end := ev.Start + ev.Duration
	stepIdx := 0
	for beat := ev.Start; beat < end-1e-9; beat += cfg.Step {
		rem := end - beat
		stepDur := min(cfg.Step, rem)
		dur := stepDur * cfg.Gate
		vel := cfg.Velocity
		if stepIdx > 0 {
			vel = clampFloat(cfg.Velocity*0.92, 0.05, 1.0)
		}
		for _, m := range ev.Chord.Notes {
			out = append(out, score.NoteEvent{
				Start:    beat,
				Duration: dur,
				MIDI:     m,
				Velocity: vel,
			})
		}
		stepIdx++
	}
	return out
}

func genAlbertiBass(ev theory.ChordEvent, cfg Pattern) []score.NoteEvent {
	notes := ev.Chord.Notes
	var seq []int
	switch len(notes) {
	case 1:
		seq = []int{notes[0]}
	case 2:
		seq = []int{notes[0], notes[1]}
	case 3:
		// Classic Alberti figure: low - high - mid - high.
		seq = []int{notes[0], notes[2], notes[1], notes[2]}
	default:
		// Four+ note chord: low - top - mid1 - top.
		top := notes[len(notes)-1]
		mid := notes[len(notes)/2]
		seq = []int{notes[0], top, mid, top}
	}

	var out []score.NoteEvent
	end := ev.Start + ev.Duration
	stepIdx := 0
	for beat := ev.Start; beat < end-1e-9; beat += cfg.Step {
		rem := end - beat
		dur := min(cfg.Step, rem) * cfg.Gate
		vel := cfg.Velocity
		switch stepIdx % 4 {
		case 0:
			vel = clampFloat(cfg.Velocity*1.02, 0.05, 1.0)
		case 2:
			vel = clampFloat(cfg.Velocity*0.90, 0.05, 1.0)
		default:
			vel = clampFloat(cfg.Velocity*0.82, 0.05, 1.0)
		}
		out = append(out, score.NoteEvent{
			Start:    beat,
			Duration: dur,
			MIDI:     seq[stepIdx%len(seq)],
			Velocity: vel,
		})
		stepIdx++
	}
	return out
}

func genBrokenChord(ev theory.ChordEvent, cfg Pattern) []score.NoteEvent {
	// Piano ballad broken-chord pattern: bass, fifth/mid, upper, mid, ...
	bass := ev.Chord.BassNote(cfg.BassOctave)
	upper := ev.Chord.Notes
	for bass >= upper[0] && bass-12 >= theory.MinMIDI {
		bass -= 12
	}

	// Build a rolling pool starting from bass followed by chord tones above it.
	pool := make([]int, 0, len(upper)+2)
	pool = append(pool, bass)
	if fifth := bass + 7; fifth < upper[0] && fifth <= theory.MaxMIDI {
		pool = append(pool, fifth)
	}
	pool = append(pool, upper...)

	// Gentle up-and-back broken chord figure.
	seq := make([]int, 0, len(pool)*2)
	seq = append(seq, pool...)
	for i := len(pool) - 2; i >= 1; i-- {
		seq = append(seq, pool[i])
	}

	var out []score.NoteEvent
	end := ev.Start + ev.Duration
	stepIdx := 0
	for beat := ev.Start; beat < end-1e-9; beat += cfg.Step {
		rem := end - beat
		dur := min(cfg.Step, rem) * cfg.Gate
		if stepIdx == 0 {
			// Let the initial bass tone sustain warmly across the first half of the chord.
			dur = min(ev.Duration*cfg.Gate, max(dur, cfg.Step*2))
		}
		vel := cfg.Velocity
		if stepIdx > 0 {
			vel = clampFloat(cfg.Velocity*0.88, 0.05, 1.0)
		}
		out = append(out, score.NoteEvent{
			Start:    beat,
			Duration: dur,
			MIDI:     seq[stepIdx%len(seq)],
			Velocity: vel,
		})
		stepIdx++
	}
	return out
}

func genArpeggio(ev theory.ChordEvent, cfg Pattern) []score.NoteEvent {
	base := ev.Chord.Notes
	pool := make([]int, 0, len(base)*cfg.Octaves)
	for oct := 0; oct < cfg.Octaves; oct++ {
		for _, m := range base {
			p := m + oct*12
			if p <= theory.MaxMIDI {
				pool = append(pool, p)
			}
		}
	}
	if len(pool) == 0 {
		return nil
	}

	var seq []int
	switch cfg.Direction {
	case Down:
		seq = slices.Clone(pool)
		slices.Reverse(seq)
	case UpDown:
		seq = make([]int, 0, len(pool)*2)
		seq = append(seq, pool...)
		for i := len(pool) - 2; i >= 1; i-- {
			seq = append(seq, pool[i])
		}
	default:
		seq = pool
	}

	var out []score.NoteEvent
	end := ev.Start + ev.Duration
	stepIdx := 0
	for beat := ev.Start; beat < end-1e-9; beat += cfg.Step {
		rem := end - beat
		dur := min(cfg.Step, rem) * cfg.Gate
		vel := cfg.Velocity
		if stepIdx%len(seq) != 0 {
			vel = clampFloat(cfg.Velocity*0.92, 0.05, 1.0)
		}
		out = append(out, score.NoteEvent{
			Start:    beat,
			Duration: dur,
			MIDI:     seq[stepIdx%len(seq)],
			Velocity: vel,
		})
		stepIdx++
	}
	return out
}

func genSustainedBass(ev theory.ChordEvent, cfg Pattern) []score.NoteEvent {
	var out []score.NoteEvent
	bass := ev.Chord.BassNote(cfg.BassOctave)
	upper := ev.Chord.Notes
	for bass >= upper[0] && bass-12 >= theory.MinMIDI {
		bass -= 12
	}

	// Sustained bass foundation held across the chord duration.
	bassGate := max(cfg.Gate, 0.95)
	out = append(out, score.NoteEvent{
		Start:    ev.Start,
		Duration: ev.Duration * bassGate,
		MIDI:     bass,
		Velocity: clampFloat(cfg.Velocity*1.05, 0.05, 1.0),
	})

	// Pulsed upper voicings over the sustained bass.
	end := ev.Start + ev.Duration
	stepIdx := 0
	for beat := ev.Start; beat < end-1e-9; beat += cfg.Step {
		rem := end - beat
		dur := min(cfg.Step, rem) * cfg.Gate
		vel := cfg.Velocity * 0.9
		if stepIdx > 0 {
			vel = cfg.Velocity * 0.78
		}
		vel = clampFloat(vel, 0.05, 1.0)
		for _, m := range upper {
			out = append(out, score.NoteEvent{
				Start:    beat,
				Duration: dur,
				MIDI:     m,
				Velocity: vel,
			})
		}
		stepIdx++
	}
	return out
}
