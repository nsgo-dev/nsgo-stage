// Command instruments plays the built-in SoundFont's instruments in turn,
// then three synthesized ones, to dist/instruments.wav, or the path given:
// a phrase and a chord each, to hear them side by side.
package main

import (
	"context"
	"log"
	"math"
	"os"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/synth"
)

func main() {
	path := "dist/instruments.wav"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	if err := audio.Audio(context.Background(), audition(), path, audio.Options{}); err != nil {
		log.Fatal(err)
	}
}

// voice is an instrument and the C it plays its phrase from.
type voice struct {
	instrument audio.Instrument
	low        int
}

var voices = []voice{
	{audio.Piano, 60}, {audio.ElectricPiano, 60}, {audio.Guitar, 52}, {audio.SteelGuitar, 52},
	{audio.Harp, 60}, {audio.Pizzicato, 55}, {audio.UprightBass, 36}, {audio.Bass, 36},
	{audio.Strings, 60}, {audio.SlowStrings, 60}, {audio.Violin, 67}, {audio.Viola, 60}, {audio.Cello, 48},
	{audio.Flute, 72}, {audio.Oboe, 67}, {audio.Clarinet, 60}, {audio.FrenchHorn, 53}, {audio.Trumpet, 60},
	{audio.Choir, 60}, {audio.Humming, 60}, {audio.Pad, 60}, {audio.Timpani, 41},
	{audio.Marimba, 60}, {audio.Vibraphone, 67}, {audio.Celesta, 72}, {audio.Glockenspiel, 84},
	{audio.MusicBox, 79}, {audio.Bell, 67},
	// A synthesized piano, and a softer, darker synthesized guitar: models
	// of package synth, the second with its fields changed.
	{audio.Instrument{Synth: synth.GrandPiano}, 60},
	{audio.Instrument{Synth: mellowGuitar()}, 52},
	// A kalimba built from the parts.
	{audio.Instrument{Synth: synth.Func(kalimba)}, 67},
}

func mellowGuitar() synth.Synth {
	g := synth.Guitar
	g.Brightness = 0.3
	g.Position = 0.3
	return g
}

// kalimba is a thumb piano: a metal tine of a few inharmonic modes, plucked
// by a thumb, with a soft click, on a wooden box.
func kalimba(n synth.Note) synth.Voice {
	modes := synth.NewModes(n.Rate, n.Freq(), []synth.Mode{
		{Ratio: 1, Decay: 2.2, Gain: 1}, {Ratio: 5.4, Decay: 0.35, Gain: 0.18}, {Ratio: 13.1, Decay: 0.08, Gain: 0.06},
	})
	return &tine{
		modes: modes,
		box:   synth.NewEQ(n.Rate, synth.Band{Freq: 350, Q: 1.5, Gain: 4}, synth.Band{Kind: synth.LowCut, Freq: 120}),
		noise: synth.NewNoise(n.Seed),
		click: 0.05 * n.Velocity,
		gain:  0.35 * n.Velocity,
		pan:   float64(n.Pitch%5-2) * 0.15,
	}
}

type tine struct {
	modes  *synth.Modes
	box    synth.EQ
	noise  synth.Noise
	click  float64
	gain   float64
	pan    float64
	struck bool
	quiet  int
}

func (t *tine) Next() (float64, float64) {
	in := 0.0
	if !t.struck {
		in, t.struck = 1, true
	}
	y := t.box.Process(t.modes.Next(in) + t.noise.Next()*t.click)
	t.click *= 0.995
	if math.Abs(y) < 1e-5 {
		t.quiet++
	} else {
		t.quiet = 0
	}
	y *= t.gain
	return y * (1 - t.pan), y * (1 + t.pan)
}

func (t *tine) Release()   {}
func (t *tine) Done() bool { return t.quiet > 4800 }

// audition gives each instrument two bars: a rising and falling phrase,
// then a chord.
func audition() audio.Composition {
	tracks := make([]*audio.Track, len(voices))
	for i, v := range voices {
		tracks[i] = &audio.Track{Name: v.instrument.Name, Instrument: v.instrument, Reverb: 0.35}
	}
	return audio.Composition{
		Tempo: 100, Bars: 2 * len(voices), Tracks: tracks,
		Compose: func(s *audio.Sheet, b audio.Bar) {
			v, t := voices[b.Index/2], tracks[b.Index/2]
			if b.Index%2 == 0 {
				steps := []int{0, 4, 7, 12, 11, 7, 5, 2}
				for i, d := range steps {
					s.Note(t, float64(i)/2, 0.48, v.low+d, 0.55+0.04*float64(i%4))
				}
				return
			}
			s.Chord(t, 0, 3, []int{v.low, v.low + 4, v.low + 7, v.low + 12}, 0.6)
		},
	}
}
