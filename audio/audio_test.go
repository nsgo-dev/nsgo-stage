package audio

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio/synth"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
)

// song returns a four-bar piece at 120 beats a minute, two seconds a bar,
// with a broken-chord accompaniment and a melody drawn from each bar's Rand.
func song() Composition {
	left := &Track{Name: "left", Instrument: Piano, Pan: -0.2, Reverb: 0.3}
	right := &Track{Name: "right", Instrument: Piano, Reverb: 0.4, Humanize: Humanize{Timing: 0.02, Velocity: 0.05}}
	key, _ := theory.NewScale("C", theory.ScaleMajor)
	chords, _ := theory.BuildProgression(key, "pop", 3, 4)
	voiced := make([]theory.Chord, len(chords))
	for i, c := range chords {
		voiced[i] = c.Chord
	}
	voiced = theory.VoiceLeadProgression(voiced, 48, 67)
	return Composition{
		Tempo: 120, Bars: 4,
		Tracks: []*Track{left, right},
		Compose: func(s *Sheet, b Bar) {
			s.Accompany(left, 0, b.Beats, voiced[b.Index%len(voiced)], Pattern{Style: Broken, Pedal: true})
			r := b.Rand(7)
			beat := 0.0
			for beat < b.Beats {
				beat = s.Melody(right, beat, Tone(1, key.Degree(r.IntN(7), 5)))
			}
		},
	}
}

func render(t *testing.T, c Composition) []float32 {
	t.Helper()
	snd, err := Render(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return snd.Samples()
}

func peak(samples []float32) float64 {
	var p float64
	for _, s := range samples {
		p = max(p, math.Abs(float64(s)))
	}
	return p
}

func TestRenderIsDeterministicAndAudible(t *testing.T) {
	a, b := render(t, song()), render(t, song())
	if !slices.Equal(a, b) {
		t.Fatal("the same composition rendered different samples")
	}
	if p := peak(a); p < 0.01 || p > 1 {
		t.Fatalf("peak %v, want audible and within full scale", p)
	}
	// Eight seconds of bars and the default 2.5-second tail.
	if got, want := len(a), 2*int(10.5*SampleRate); got != want {
		t.Fatalf("%d samples, want %d", got, want)
	}

	c := song()
	c.Seed = 1
	if slices.Equal(a, render(t, c)) {
		t.Fatal("another seed humanized the same")
	}
}

// rms returns the samples' root mean square.
func rms(samples []float32) float64 {
	var sum float64
	for _, s := range samples {
		sum += float64(s) * float64(s)
	}
	return math.Sqrt(sum / float64(max(1, len(samples))))
}

func TestLoudness(t *testing.T) {
	loud, quiet := song(), song()
	quiet.Loudness = -24
	if got := 20 * math.Log10(rms(render(t, quiet))/rms(render(t, loud))); math.Abs(got-(-8)) > 1 {
		t.Errorf("-24 LUFS plays %.2f dB from -16, want -8", got)
	}
	// Tracks' volumes balance them, but the piece plays as loud.
	soft := song()
	for _, tr := range soft.Tracks {
		tr.Volume = 0.1
	}
	if got := 20 * math.Log10(rms(render(t, soft))/rms(render(t, loud))); math.Abs(got) > 1 {
		t.Errorf("quieter tracks play %.2f dB from the same piece, want 0", got)
	}
	for _, l := range []float64{-3, -80} {
		c := song()
		c.Loudness = l
		if c.Validate() == nil {
			t.Errorf("loudness %v is valid", l)
		}
	}
}

func TestPhrasing(t *testing.T) {
	plain := render(t, song())
	c := song()
	c.Phrasing = Phrasing{Bars: 2, Rubato: 0.05, Swell: 0.1}
	c.Tracks[1].Humanize.Lead = 0.02
	shaped := render(t, c)
	if slices.Equal(plain, shaped) || !slices.Equal(shaped, render(t, c)) {
		t.Fatal("phrasing played the same as none, or differently twice")
	}
	for _, p := range []Phrasing{{Bars: -1}, {Rubato: 0.6}, {Swell: -0.1}} {
		c := song()
		c.Phrasing = p
		if c.Validate() == nil {
			t.Errorf("phrasing %+v is valid", p)
		}
	}
}

func TestEndings(t *testing.T) {
	loop := song()
	loop.Loop = true
	if got, want := len(render(t, loop)), 2*8*SampleRate; got != want {
		t.Fatalf("loop: %d samples, want exactly the bars' %d", got, want)
	}

	timed := song()
	timed.Duration = 3 * time.Second
	timed.FadeOut = time.Second
	samples := render(t, timed)
	if got, want := len(samples), 2*3*SampleRate; got != want {
		t.Fatalf("timed: %d samples, want %d", got, want)
	}
	if last := samples[len(samples)-2:]; last[0] != 0 || last[1] != 0 {
		t.Fatalf("timed: the fade-out ends on %v", last)
	}

	slower := song()
	slower.Compose = func(s *Sheet, b Bar) {
		if b.Index == 2 {
			s.Tempo(0, 60)
		}
		s.Note(slower.Tracks[0], 0, 1, 60, 0.7)
	}
	// Two bars of two seconds, two of four, and the tail.
	if got, want := len(render(t, slower)), 2*int(14.5*SampleRate); got != want {
		t.Fatalf("tempo change: %d samples, want %d", got, want)
	}
}

func TestSheetErrors(t *testing.T) {
	stray := &Track{Name: "stray"}
	c := song()
	c.Compose = func(s *Sheet, b Bar) { s.Note(stray, 0, 1, 60, 0.5) }
	if _, err := Render(context.Background(), c); err == nil || !strings.Contains(err.Error(), `"stray"`) {
		t.Fatalf("a track not in Tracks: %v", err)
	}
	c = song()
	c.Compose = func(s *Sheet, b Bar) { s.Note(c.Tracks[0], -1, 1, 60, 0.5) }
	if _, err := Render(context.Background(), c); err == nil {
		t.Fatal("a note before the first bar rendered")
	}
	for _, bad := range []func(*Composition){
		func(c *Composition) { c.Tempo = 0 },
		func(c *Composition) { c.Bars = 0 },
		func(c *Composition) { c.Meter = Meter{3, 3} },
		func(c *Composition) { c.Compose = nil },
		func(c *Composition) { c.Tracks = append(c.Tracks, c.Tracks[0]) },
	} {
		c := song()
		bad(&c)
		if c.Validate() == nil {
			t.Errorf("%+v validated", c)
		}
	}
}

func TestBar(t *testing.T) {
	b := Bar{Index: 5, Count: 8, Beats: 4}
	if g, ok := b.Shift(4, 2); !ok || g.Index != 1 || g.Count != 2 {
		t.Fatalf("Shift(4, 2) = %+v, %v", g, ok)
	}
	if _, ok := b.Shift(6, 0); ok {
		t.Fatal("a section starting later played")
	}
	if g := b.Loop(2); g.Index != 1 || g.Count != 2 {
		t.Fatalf("Loop(2) = %+v", g)
	}
	if b.Loop(2).Rand(1).Uint64() != (Bar{Index: 1}).Rand(1).Uint64() {
		t.Fatal("rounds of a loop drew different numbers")
	}
	if b.Rand(1).Uint64() == b.Rand(2).Uint64() {
		t.Fatal("seeds drew the same numbers")
	}
	if got := b.Interpolate([]float64{4, 6}, []float64{0, 1}); got != 0.5 {
		t.Fatalf("Interpolate = %v", got)
	}
	if got := (Bar{Index: 7, Count: 8}).Progress(); got != 1 {
		t.Fatalf("Progress = %v", got)
	}
}

func TestPatterns(t *testing.T) {
	c, _ := theory.ParseChord("C", 3) // C3 E3 G3: 48 52 55
	pitches := func(p Pattern, length float64) []int {
		notes, _ := accompany(0, length, c, p)
		var out []int
		for _, n := range notes {
			out = append(out, n.MIDI)
		}
		return out
	}
	if got := pitches(Pattern{Style: Alberti, Step: 0.5}, 2); !slices.Equal(got, []int{48, 55, 52, 55}) {
		t.Errorf("Alberti = %v", got)
	}
	if got := pitches(Pattern{Style: Arpeggio, Direction: UpDown, Step: 0.5}, 2.5); !slices.Equal(got, []int{48, 52, 55, 52, 48}) {
		t.Errorf("Arpeggio up and down = %v", got)
	}
	if got := pitches(Pattern{Style: SustainedBass, Step: 1}, 4); got[0] != theory.Note("C2") {
		t.Errorf("SustainedBass starts on %v", got)
	}
	for _, style := range []Style{Block, Alberti, Broken, Arpeggio, SustainedBass} {
		notes, pedals := accompany(4, 4, c, Pattern{Style: style, Pedal: true})
		if len(notes) == 0 || len(pedals) != 2 {
			t.Errorf("style %d: %d notes, %d pedals", style, len(notes), len(pedals))
		}
		for _, n := range notes {
			if n.Start < 4 || n.End() > 8+1e-9 || n.Velocity <= 0 || n.Velocity > 1 {
				t.Errorf("style %d: note %+v", style, n)
			}
		}
	}
}

func TestAudioWAV(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "song.wav")
	c := song()
	c.Loop = true
	if err := Audio(context.Background(), c, path, Options{Bits: 24}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data[:4]) != "RIFF" || binary.LittleEndian.Uint32(data[24:]) != SampleRate || binary.LittleEndian.Uint16(data[34:]) != 24 {
		t.Fatalf("header % x", data[:44])
	}
	if got, want := len(data)-44, 8*SampleRate*2*3; got != want {
		t.Fatalf("%d bytes of samples, want %d", got, want)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("left %d files", len(entries))
	}

	if err := Audio(context.Background(), c, filepath.Join(dir, "song.ogg"), Options{}); err == nil {
		t.Fatal("wrote an OGG")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Audio(ctx, c, filepath.Join(dir, "canceled.wav"), Options{}); err == nil {
		t.Fatal("a canceled render wrote")
	}
	if _, err := os.Stat(filepath.Join(dir, "canceled.wav")); !os.IsNotExist(err) {
		t.Fatal("a canceled render left a file")
	}
}

// TestAudioEncodes writes AAC and MP3 files through nsgo-media where
// FFmpeg's libraries load.
func TestAudioEncodes(t *testing.T) {
	dir := t.TempDir()
	c := song()
	c.Duration = time.Second
	for _, f := range []struct{ name, codec string }{{"a.m4a", "aac"}, {"a.aac", "aac"}, {"a.mp3", "mp3"}} {
		path := filepath.Join(dir, f.name)
		err := Audio(context.Background(), c, path, Options{Bitrate: 128_000})
		if err != nil && strings.Contains(err.Error(), "no FFmpeg") {
			t.Skip(err)
		}
		if err != nil {
			t.Fatalf("%s: %v", f.name, err)
		}
		if _, err := exec.LookPath("ffprobe"); err != nil {
			continue
		}
		out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0",
			"-show_entries", "stream=codec_name,sample_rate,channels", "-of", "csv=p=0", path).Output()
		if err != nil {
			t.Fatalf("%s: ffprobe: %v", f.name, err)
		}
		if got, want := strings.TrimSpace(string(out)), f.codec+",48000,2"; got != want {
			t.Errorf("%s: ffprobe = %q, want %q", f.name, got, want)
		}
	}
}

// sine is a Synth of a plain sine, and counts the notes it is asked for.
type sine struct{ notes *int }

func (s sine) Voice(n synth.Note) synth.Voice {
	*s.notes++
	return &toneVoice{step: n.Freq() / float64(n.Rate), left: n.Rate / 4}
}

type toneVoice struct {
	phase, step float64
	left        int
}

func (v *toneVoice) Next() (float64, float64) {
	v.left--
	y := 0.3 * math.Sin(2*math.Pi*v.phase)
	v.phase += v.step
	return y, y
}
func (v *toneVoice) Release()   {}
func (v *toneVoice) Done() bool { return v.left <= 0 }

func TestInstrumentSynthPlaysNotes(t *testing.T) {
	var notes int
	tr := &Track{Name: "tone", Instrument: Instrument{Name: "piano", Synth: sine{&notes}}}
	c := Composition{Tempo: 120, Bars: 1, Tracks: []*Track{tr}, Tail: time.Second,
		Compose: func(s *Sheet, b Bar) { s.Chord(tr, 0, 1, []int{60, 64, 67}, 0.8) }}
	samples := render(t, c)
	if notes != 3 {
		t.Fatalf("the synth played %d notes, want 3", notes)
	}
	if p := peak(samples); p < 0.1 {
		t.Fatalf("peak %v: the synth's voices were not heard", p)
	}
}

func TestBuiltInInstrumentsRender(t *testing.T) {
	for _, in := range []Instrument{Piano, ElectricPiano, Celesta, Glockenspiel, MusicBox, Vibraphone,
		Marimba, Bell, Guitar, UprightBass, Bass, Violin, Cello, Pizzicato, Harp, Strings, Choir, Humming,
		Clarinet, Flute, Pad, Viola, Timpani, SlowStrings, Trumpet, FrenchHorn, Oboe, SteelGuitar} {
		tr := &Track{Name: in.Name, Instrument: in, Reverb: 0.3}
		c := Composition{Tempo: 120, Bars: 1, Tracks: []*Track{tr}, Duration: 2 * time.Second,
			Compose: func(s *Sheet, b Bar) { s.Chord(tr, 0, 2, []int{55, 60, 64}, 0.7) }}
		a, b := render(t, c), render(t, c)
		if p := peak(a); p < 0.02 || p > 1 {
			t.Errorf("%s: peak %v", in.Name, p)
		}
		if !slices.Equal(a, b) {
			t.Errorf("%s: renders differ", in.Name)
		}
	}
}
