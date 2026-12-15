package audio

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/nsgo-dev/nsgo-media/mediafile"
	"github.com/nsgo-dev/nsgo-stage/audio/internal/engine"
	"github.com/nsgo-dev/nsgo-stage/audio/internal/gm"
	"github.com/nsgo-dev/nsgo-stage/audio/internal/score"
)

// Options set how a sound is written to a file.
type Options struct {
	// Bits is a WAV file's bits per sample, 16 or 24; 0 is 16.
	Bits int
	// Bitrate is an AAC or MP3 file's bits per second; 0 leaves it to the
	// encoder.
	Bitrate int
}

// SoundFont is a SoundFont (SF2) file's instruments, loaded before
// rendering.
type SoundFont struct {
	sf *engine.SoundFont
}

// OpenSoundFont loads the SoundFont file at path.
func OpenSoundFont(path string) (*SoundFont, error) {
	sf, err := engine.LoadSoundFont(path)
	if err != nil {
		return nil, err
	}
	return &SoundFont{sf: sf}, nil
}

// SoundFontOf loads a SoundFont from its file's bytes.
func SoundFontOf(data []byte) (*SoundFont, error) {
	sf, err := engine.ParseSoundFontBytes(data)
	if err != nil {
		return nil, err
	}
	return &SoundFont{sf: sf}, nil
}

// generalMIDI parses the built-in SoundFont once, the first time a
// composition plays it.
var generalMIDI = sync.OnceValues(func() (*engine.SoundFont, error) {
	sf, err := engine.ParseSoundFontBytes(gm.SoundFont)
	if err != nil {
		return nil, fmt.Errorf("audio: built-in SoundFont: %w", err)
	}
	return sf, nil
})

// Render writes the composition's bars and synthesizes them into a sound.
// The same composition always renders the same samples.
func Render(ctx context.Context, comp Composition) (*Sound, error) {
	sc, err := comp.score()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ro := engine.DefaultRenderOptions()
	ro.SampleRate = SampleRate
	ro.Effects.Loudness = comp.Loudness
	if comp.SoundFont != nil {
		ro.SoundFont = comp.SoundFont.sf
	} else if ro.SoundFont, err = generalMIDI(); err != nil {
		return nil, err
	}
	buf, err := engine.Render(sc, ro)
	if err != nil {
		return nil, fmt.Errorf("audio: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &Sound{samples: buf.Samples}, nil
}

// score writes every bar of the composition into a score.
func (c Composition) score() (*score.Score, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	beats := c.Meter.beats()
	sc := score.NewScore("", c.Tempo, int64(c.Seed))
	if c.Meter != (Meter{}) {
		sc.TimeSignature = score.TimeSignature{Numerator: c.Meter.Beats, Denominator: c.Meter.Unit}
	}
	sheet := &Sheet{score: sc, tracks: make(map[*Track]*score.Track, len(c.Tracks))}
	for _, t := range c.Tracks {
		tr := sc.AddTrack(t.Name, t.Instrument.Name, t.Instrument.Program)
		tr.Bank = t.Instrument.Bank
		tr.Synth = t.Instrument.Synth
		tr.Volume = t.Volume
		if tr.Volume == 0 {
			tr.Volume = 1
		}
		tr.Muted = t.Mute
		tr.Pan = t.Pan
		tr.ReverbSend = t.Reverb
		sheet.tracks[t] = tr
	}
	for i := range c.Bars {
		sheet.start = float64(i) * beats
		c.Compose(sheet, Bar{Index: i, Count: c.Bars, Beats: beats})
		if sheet.err != nil {
			return nil, fmt.Errorf("audio: bar %d: %w", i, sheet.err)
		}
	}

	end := float64(c.Bars) * beats
	switch {
	case c.Loop:
		sc.SetLoop(0, end)
	case c.Duration > 0:
		sc.TargetDuration = c.Duration.Seconds()
	default:
		sc.Length = end
	}
	sc.TailSeconds = c.Tail.Seconds()
	sc.FadeIn, sc.FadeOut = c.FadeIn.Seconds(), c.FadeOut.Seconds()

	// Phrasing shapes what the bars wrote, before players vary it.
	phrase := float64(c.Phrasing.bars()) * beats
	for _, tr := range sc.Tracks {
		score.SwellTrack(tr, phrase, end, c.Phrasing.Swell)
	}
	if err := sc.ApplyRubato(phrase, end, c.Phrasing.Rubato); err != nil {
		return nil, fmt.Errorf("audio: %w", err)
	}

	rng := score.NewRNG(int64(c.Seed))
	for i, t := range c.Tracks {
		h := t.Humanize
		if h == (Humanize{}) {
			continue
		}
		opts := score.HumanizeOptions{
			TimingJitter: h.Timing, DurationJitter: h.Length, VelocityJitter: h.Velocity,
			ChordRoll: h.Roll, Lead: h.Lead, BeatAccent: h.Accent, BeatsPerBar: beats,
		}
		if c.Loop {
			opts.MaxEnd = end
		}
		score.HumanizeTrack(sc.Tracks[i], rng.Fork(int64(i)+1), opts)
	}
	if err := sc.Validate(); err != nil {
		return nil, fmt.Errorf("audio: %w", err)
	}
	return sc, nil
}

// Audio renders the composition into an audio file at path, as
// WriteSound writes it.
func Audio(ctx context.Context, comp Composition, path string, opts Options) error {
	if err := checkAudio(path, opts); err != nil {
		return err
	}
	snd, err := Render(ctx, comp)
	if err != nil {
		return err
	}
	return WriteSound(ctx, snd, path, opts)
}

// WriteSound writes s into an audio file at path, its format picked by the
// extension: WAV (.wav) is written here, an AAC in MP4 (.m4a) or ADTS
// (.aac), or an MP3 (.mp3), is encoded through nsgo-media. The file
// appears at path only once it is whole; an error or the end of ctx
// leaves none.
func WriteSound(ctx context.Context, s *Sound, path string, opts Options) error {
	if err := checkAudio(path, opts); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.EqualFold(filepath.Ext(path), ".wav") {
		buf := &engine.PCMBuffer{SampleRate: SampleRate, Channels: 2, Samples: s.samples}
		return writeFile(ctx, path, func(w io.Writer) error { return engine.WriteWAV(w, buf, opts.bits()) })
	}
	return encodeAudio(ctx, path, s.samples, opts.Bitrate)
}

func (o Options) bits() int {
	if o.Bits == 0 {
		return 16
	}
	return o.Bits
}

// checkAudio reports what keeps a sound from being written to path.
func checkAudio(path string, opts Options) error {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav", ".m4a", ".aac", ".mp3":
	default:
		return fmt.Errorf("audio: %q is not a WAV, AAC or MP3 file", path)
	}
	if b := opts.bits(); b != 16 && b != 24 {
		return fmt.Errorf("audio: %d bits a sample", b)
	}
	return nil
}

// encodeAudio encodes stereo samples into the file at path through
// mediafile, a second of them at a time so that ctx can stop it.
func encodeAudio(ctx context.Context, path string, samples []float32, bitrate int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	w, err := mediafile.CreateAudio(path, mediafile.AudioConfig{SampleRate: SampleRate, Channels: 2, Bitrate: bitrate})
	if err != nil {
		return err
	}
	for len(samples) > 0 && err == nil {
		if err = ctx.Err(); err != nil {
			break
		}
		n := min(len(samples), 2*SampleRate)
		err = w.WriteAudio(samples[:n])
		samples = samples[n:]
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		w.Abort()
		return err
	}
	return w.Close()
}

// writeFile writes the file at path through write, under a temporary name
// beside it until it is whole, so that an error or the end of ctx leaves
// no file there.
func writeFile(ctx context.Context, path string, write func(io.Writer) error) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.part")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	if err := write(f); err != nil {
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
