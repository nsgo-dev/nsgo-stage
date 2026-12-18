package main

import (
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
)

// At 120 beats a minute a bar of 4/4 lasts two seconds, so the scenes
// change on bar lines: each lasts two bars, the last three.
const (
	tempo = 120
	bars  = 15
)

var (
	musicBox = &audio.Track{Name: "music box", Instrument: audio.MusicBox, Volume: 0.54, Pan: 0.18, Reverb: 0.52,
		Humanize: audio.Humanize{Timing: 0.006, Velocity: 0.04}}
	piano = &audio.Track{Name: "piano", Instrument: audio.Piano, Volume: 0.85, Pan: 0.06, Reverb: 0.34,
		Humanize: audio.Humanize{Timing: 0.008, Velocity: 0.05}}
	keys = &audio.Track{Name: "piano chords", Instrument: audio.Piano, Volume: 0.50, Pan: -0.12, Reverb: 0.32,
		Humanize: audio.Humanize{Timing: 0.008, Velocity: 0.06, Accent: 0.08}}
	glock = &audio.Track{Name: "glockenspiel", Instrument: audio.Glockenspiel, Volume: 0.28, Pan: 0.26, Reverb: 0.54,
		Humanize: audio.Humanize{Timing: 0.006, Velocity: 0.04}}
	flute = &audio.Track{Name: "flute", Instrument: audio.Flute, Volume: 0.62, Pan: 0.14, Reverb: 0.44,
		Humanize: audio.Humanize{Timing: 0.008, Velocity: 0.04}}
	harp = &audio.Track{Name: "harp", Instrument: audio.Harp, Volume: 0.52, Pan: -0.24, Reverb: 0.45,
		Humanize: audio.Humanize{Timing: 0.006, Velocity: 0.05}}
	bowed = &audio.Track{Name: "strings", Instrument: audio.Strings, Volume: 0.44, Reverb: 0.48,
		Humanize: audio.Humanize{Timing: 0.006, Velocity: 0.04}}
	bass = &audio.Track{Name: "bass", Instrument: audio.Bass, Volume: 0.64, Reverb: 0.1,
		Humanize: audio.Humanize{Timing: 0.006, Velocity: 0.06, Accent: 0.06}}
	drums = &audio.Track{Name: "drums", Instrument: audio.Drums, Volume: 0.44, Reverb: 0.18,
		Humanize: audio.Humanize{Timing: 0.005, Velocity: 0.05}}
)

// harmony is the chords of each bar, two to a bar as anime songs move:
// the royal road, IV–V–iii–vi, under the title and again in the chorus.
var harmony = []string{
	"G A", "F#m7 Bm7", "G A", "F#m7 Bm7", "Em7 F#m7", "G A",
	"Em7 A", "G A", "Gmaj7 A", "F#m7 Bm7", "Em7 A7", "G A",
	"Gmaj7 A", "Em7 A7", "D",
}

// tune is the melody by bar, as pitch:beats, with - for a rest. The
// music box plays the hook of the first two bars, the flute bars 6 and
// 7, and the piano the rest, with the glockenspiel over the chorus; the
// music scene draws it as a piano roll.
var tune = []string{
	"F#6:.5 A6:.5 B6:.5 A6:.5 E6:.5 F#6:.5 A6:1",
	"C#6:.5 E6:.5 F#6:.5 A6:.5 B5:.5 D6:.5 F#6:1",
	"B4:.5 D5:.5 E5:.5 F#5:1 E5:.5 D5:.5 E5:.5",
	"C#5:.5 E5:.5 F#5:.75 E5:.25 D5:1 B4:1",
	"G5:.5 F#5:.5 E5:.5 B4:.5 A5:.5 F#5:.5 C#5:.5 E5:.5",
	"D5:.5 B4:.5 D5:.5 F#5:.5 E5:.5 C#5:.5 E5:.5 A5:.5",
	"B5:1.5 A5:.5 G5:.5 A5:.5 B5:.5 C#6:.5",
	"D6:1 B5:.5 G5:.5 A5:2",
	"D6:.5 C#6:.5 D6:.5 E6:1 A5:.5 C#6:.5 E6:.5",
	"F#6:1 E6:.5 C#6:.5 D6:.5 C#6:.5 B5:1",
	"G5:.5 B5:.5 E6:.5 D6:.5 C#6:.5 E6:.5 A6:1",
	"B6:.75 A6:.25 F#6:.5 D6:.5 E6:1 C#6:.5 A5:.5",
	"D6:.5 E6:.5 F#6:1 E6:.5 D6:.5 C#6:.5 A5:.5",
	"B5:.5 D6:.5 G6:.5 F#6:.5 E6:1 A6:1",
	"D6:4",
}

// tone is a melody note: its beat in the bar, its length in beats and
// its MIDI pitch.
type tone struct {
	beat, beats float64
	pitch       int
}

// melody returns the notes of bar i of the tune.
func melody(i int) []tone {
	var out []tone
	at := 0.0
	for _, step := range strings.Fields(tune[i]) {
		name, length, _ := strings.Cut(step, ":")
		beats, err := strconv.ParseFloat(length, 64)
		if err != nil {
			log.Fatalf("tune bar %d: %v", i, err)
		}
		if name != "-" {
			out = append(out, tone{at, beats, theory.Note(name)})
		}
		at += beats
	}
	return out
}

// chords returns the chords of each bar parsed in octave 3 and voiced
// to move smoothly between lo and hi.
func chords(lo, hi string) [][]theory.Chord {
	var flat []theory.Chord
	var counts []int
	for _, bar := range harmony {
		symbols := strings.Fields(bar)
		for _, s := range symbols {
			c, err := theory.ParseChord(s, 3)
			if err != nil {
				log.Fatal(err)
			}
			flat = append(flat, c)
		}
		counts = append(counts, len(symbols))
	}
	flat = theory.VoiceLeadProgression(flat, theory.Note(lo), theory.Note(hi))
	out := make([][]theory.Chord, len(counts))
	for i, n := range counts {
		out[i], flat = flat[:n], flat[n:]
	}
	return out
}

// The sections of the song, by bar.
func intro(b int) bool  { return b < 2 }
func verse(b int) bool  { return b >= 2 && b <= 5 }
func build(b int) bool  { return b == 6 || b == 7 }
func chorus(b int) bool { return b >= 8 && b <= 13 }

// soundtrack is the launch film's music, exactly d long, an anime opening
// in miniature: a music box hook over harp, a piano verse on a bouncing
// bass, the flute lifting into a snare roll and a string run, and a
// chorus with the glockenspiel over it before a last bright chord. A bell
// tree and a glockenspiel sparkle mark each new scene.
func soundtrack(d time.Duration) audio.Composition {
	mid := chords("D3", "A4")
	high := chords("F#4", "E5")
	return audio.Composition{
		Tempo: tempo, Bars: bars,
		Tracks:   []*audio.Track{musicBox, piano, keys, glock, flute, harp, bowed, bass, drums},
		Duration: d, FadeIn: 40 * time.Millisecond, FadeOut: 1800 * time.Millisecond,
		Loudness: -14,
		Phrasing: audio.Phrasing{Swell: 0.12},
		Seed:     11,
		Compose: func(s *audio.Sheet, b audio.Bar) {
			i := b.Index
			harmony := mid[i]
			half := b.Beats / float64(len(harmony))

			// The tune.
			for _, t := range melody(i) {
				switch {
				case intro(i):
					s.Note(musicBox, t.beat, t.beats, t.pitch, 0.78)
				case build(i):
					s.Note(flute, t.beat, t.beats*0.95, t.pitch, 0.78)
				case chorus(i):
					s.Chord(piano, t.beat, t.beats*0.9, []int{t.pitch, t.pitch - 12}, 0.84)
					s.Note(glock, t.beat, t.beats, t.pitch, 0.6)
				case i == bars-1:
					s.Chord(piano, t.beat, t.beats, []int{t.pitch, t.pitch - 12}, 0.72)
				default:
					s.Note(piano, t.beat, t.beats*0.9, t.pitch, 0.78)
				}
			}

			// Harp arpeggios in sixteenths under the hook, build, and chorus.
			if intro(i) || build(i) || chorus(i) {
				v := 0.5
				switch {
				case build(i):
					v = 0.34
				case chorus(i):
					v = 0.4
				}
				for k, c := range harmony {
					s.Accompany(harp, float64(k)*half, half, c, audio.Pattern{
						Style: audio.Arpeggio, Direction: audio.UpDown, Step: 0.25, Velocity: v, Gate: 1,
					})
				}
			}

			// Gentle music-box sparkle echoes and delicate rising glockenspiel
			// chimes during the build so all eight instruments lift into the chorus.
			if build(i) {
				boxNotes := notes("E6", "B6", "G6", "A6")
				glockNotes := notes("B6", "D7", "C#7", "E7")
				if i == 7 {
					boxNotes = notes("D6", "G6", "E6", "A6")
					glockNotes = notes("D7", "F#7", "E7")
				}
				for k, n := range boxNotes {
					s.Note(musicBox, 0.5+float64(k), 0.75, n, 0.42)
				}
				for k, n := range glockNotes {
					s.Note(glock, float64(k), 0.9, n, 0.36+0.03*float64(k))
				}
			}

			// Piano chords: offbeat in the verse, driving eighths after.
			for k, c := range high[i] {
				at := float64(k) * half
				switch {
				case verse(i):
					s.Chord(keys, at, 0.4, c.Notes, 0.5)
					s.Chord(keys, at+1, 0.4, c.Notes, 0.42)
					s.Chord(keys, at+1.5, 0.4, c.Notes, 0.46)
				case build(i) || chorus(i):
					for e := 0.0; e < half; e += 0.5 {
						s.Chord(keys, at+e, 0.35, c.Notes, 0.42+0.08*float64(int(e*2+1)%2))
					}
				}
			}

			// A bass bouncing between the root and its octave.
			if i >= 2 && i < bars-1 {
				for k, c := range harmony {
					root := c.BassNote(2)
					if root < theory.Note("C2") {
						root += 12
					}
					at := float64(k) * half
					for e, p := range []int{root, root, root + 12, root} {
						s.Note(bass, at+0.5*float64(e), 0.42, p, 0.74-0.08*float64(e%2))
					}
				}
			}

			// Strings: held chords from the music scene, a run up into the
			// chorus.
			if i >= 4 && i != 7 && i < bars-1 {
				v := 0.4
				if chorus(i) {
					v = 0.5
				}
				for k, c := range high[i] {
					s.Chord(bowed, float64(k)*half, half, c.Notes, v)
				}
			}
			if i == 7 {
				s.Chord(bowed, 0, 2, high[i][0].Notes, 0.45)
				for k, n := range notes("A4", "B4", "C#5", "D5", "E5", "F#5", "G5", "A5") {
					s.Note(bowed, 2+0.25*float64(k), 0.24, n, 0.5+0.04*float64(k))
				}
			}

			drumsFor(s, i)

			// A soft glockenspiel sparkle before each new scene.
			if i%2 == 1 && i < bars-2 {
				for k, n := range notes("A6", "D7", "F#7", "A7") {
					s.Note(glock, 3.25+0.18*float64(k), 1, n, 0.28+0.04*float64(k))
				}
			}

			if i == bars-1 {
				// A last bright chord, rolled up the harp.
				for k, n := range notes("D2", "A2", "D3", "F#3", "A3", "D4", "F#4", "A4", "D5", "F#5") {
					at := 0.06 * float64(k)
					s.Note(harp, at, 4-at, n, 0.6)
				}
				s.Chord(keys, 0, 4, notes("D4", "F#4", "A4", "D5"), 0.55)
				s.Pedal(keys, 0, 4)
				s.Pedal(piano, 0, 4)
				s.Chord(bowed, 0, 4, notes("D4", "F#4", "A4", "D5"), 0.42)
				s.Chord(musicBox, 0.5, 3, notes("D6", "F#6", "A6", "D7"), 0.6)
				s.Note(bass, 0, 3, theory.Note("D2"), 0.72)
			}
		},
	}
}

// drumsFor writes bar i's drums: a bell tree on each new scene, a light
// beat in the verse, a build with a snare roll, a full beat in the
// chorus and a crash on the last chord.
func drumsFor(s *audio.Sheet, i int) {
	if i%2 == 0 && i < bars-1 {
		s.Note(drums, 0, 2, audio.BellTree, 0.26)
	}
	switch {
	case verse(i):
		for e := 0.0; e < 4; e += 0.5 {
			s.Note(drums, e, 0.25, audio.ClosedHiHat, 0.24+0.09*float64(int(e*2+1)%2))
		}
		s.Note(drums, 0, 0.5, audio.Kick, 0.66)
		s.Note(drums, 2.5, 0.5, audio.Kick, 0.54)
		s.Note(drums, 1, 0.5, audio.SideStick, 0.42)
		s.Note(drums, 3, 0.5, audio.SideStick, 0.42)
	case i == 6:
		for e := 0.0; e < 4; e++ {
			s.Note(drums, e, 0.5, audio.Kick, 0.64)
			s.Note(drums, e+0.5, 0.25, audio.OpenHiHat, 0.24)
		}
		s.Note(drums, 1, 0.5, audio.Snare, 0.46)
		s.Note(drums, 3, 0.5, audio.Snare, 0.46)
	case i == 7:
		s.Note(drums, 0, 0.5, audio.Kick, 0.66)
		s.Note(drums, 1, 0.5, audio.Snare, 0.46)
		for k := range 8 {
			s.Note(drums, 2+0.25*float64(k), 0.25, audio.Snare, 0.28+0.045*float64(k))
		}
	case chorus(i):
		if i == 8 {
			s.Note(drums, 0, 2, audio.Crash, 0.46)
		}
		for e := 0.0; e < 4; e += 0.5 {
			hat := audio.ClosedHiHat
			if e == 3.5 {
				hat = audio.OpenHiHat
			}
			s.Note(drums, e, 0.25, hat, 0.24+0.09*float64(int(e*2+1)%2))
		}
		for _, k := range []float64{0, 1.5, 2.5} {
			s.Note(drums, k, 0.5, audio.Kick, 0.72)
		}
		for _, k := range []float64{1, 3} {
			s.Note(drums, k, 0.5, audio.Snare, 0.50)
			s.Note(drums, k, 0.5, audio.Clap, 0.28)
		}
	case i == bars-1:
		s.Note(drums, 0, 2, audio.Crash, 0.44)
		s.Note(drums, 0, 1, audio.Kick, 0.66)
	}
}

// notes returns the MIDI numbers of note names.
func notes(names ...string) []int {
	out := make([]int, len(names))
	for i, n := range names {
		out[i] = theory.Note(n)
	}
	return out
}
