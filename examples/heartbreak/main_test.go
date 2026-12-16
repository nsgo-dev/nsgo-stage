package main

import (
	"context"
	"math"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/audio"
)

func TestHeartbreakRendersDeterministicallyAndInTime(t *testing.T) {
	sound1, err := audio.Render(context.Background(), Composition())
	if err != nil {
		t.Fatal(err)
	}
	sound2, err := audio.Render(context.Background(), Composition())
	if err != nil {
		t.Fatal(err)
	}

	s1 := sound1.Samples()
	s2 := sound2.Samples()
	if !slices.Equal(s1, s2) {
		t.Fatal("rendering Composition() twice produced different samples")
	}

	// Expected timeline:
	// - Bars 0..15 (16 bars) @ 61 BPM
	// - Bars 16..19 (4 bars) @ 63 BPM
	// - Bars 20..29 (10 bars) @ 66 BPM
	// - Bars 30..31 (2 bars) @ 61 BPM
	// - Bars 32..33 (2 bars) @ 58 BPM
	// - Bars 34..35 (2 bars) @ 52 BPM
	// - Bars 36..39 (4 bars) @ 46 BPM
	// plus 4.0s natural tail.
	want := 16*4*60.0/61 +
		4*4*60.0/63 +
		10*4*60.0/66 +
		2*4*60.0/61 +
		2*4*60.0/58 +
		2*4*60.0/52 +
		4*4*60.0/46 +
		4.0
	seconds := float64(len(s1)) / 2 / audio.SampleRate
	if seconds < want || seconds > want+0.35 {
		t.Fatalf("%.3f seconds, want %.3f..%.3f", seconds, want, want+0.35)
	}
	if seconds < 140 || seconds > 170 {
		t.Fatalf("duration %.2fs outside target 140..170s window", seconds)
	}
}

func TestHeartbreakDynamicsAndPeakHeadroom(t *testing.T) {
	sound, err := audio.Render(context.Background(), Composition())
	if err != nil {
		t.Fatal(err)
	}
	samples := sound.Samples()

	// Check peak ceiling (no clipping).
	var peak float64
	for _, v := range samples {
		if a := math.Abs(float64(v)); a > peak {
			peak = a
		}
	}
	if peak == 0 || peak > 0.92 {
		t.Fatalf("peak %.4f out of expected clean mastered range (0, 0.92]", peak)
	}

	// Compute section time boundaries from the piece's tempo map.
	introEnd := 8 * 4 * 60.0 / 61
	verseEnd := introEnd + 8*4*60.0/61 + 4*4*60.0/63
	climaxEnd := verseEnd + 10*4*60.0/66 + 2*4*60.0/61
	codaEnd := climaxEnd + 2*4*60.0/58 + 2*4*60.0/52 + 4*4*60.0/46

	introDB := rmsDB(samples, 0, introEnd)
	verseDB := rmsDB(samples, introEnd, verseEnd)
	climaxDB := rmsDB(samples, verseEnd, climaxEnd)
	codaDB := rmsDB(samples, climaxEnd, codaEnd)

	t.Logf("peak=%.4f (%.2f dBFS) | RMS dBFS: Intro=%.2f, Verse=%.2f, Climax=%.2f, Coda=%.2f",
		peak, 20*math.Log10(peak), introDB, verseDB, climaxDB, codaDB)

	if !(introDB < verseDB && verseDB < climaxDB) {
		t.Fatalf("expected rising arc Intro < Verse < Climax, got %.2f, %.2f, %.2f dBFS", introDB, verseDB, climaxDB)
	}
	if !(codaDB < verseDB && codaDB < climaxDB) {
		t.Fatalf("expected Coda to recede below Verse and Climax, got Coda=%.2f, Verse=%.2f, Climax=%.2f dBFS", codaDB, verseDB, climaxDB)
	}
	if climaxDB-introDB < 6.0 {
		t.Fatalf("dynamic contrast Climax-Intro is only %.2f dB, want at least 6 dB", climaxDB-introDB)
	}
}

func TestLinesSumToFourBeats(t *testing.T) {
	tables := []struct {
		name  string
		lines [][]lineNote
		bars  int
	}{
		{"introRightLine", introRightLine, introBars},
		{"verseCelloLine", verseCelloLine, verseBars},
		{"verseRightEcho", verseRightEcho, verseBars},
		{"verseViolaLine", verseViolaLine, 4},
		{"climaxViolinLine", climaxViolinLine, climaxBars},
		{"climaxCelloLine", climaxCelloLine, climaxBars},
		{"climaxViolaLine", climaxViolaLine, climaxBars},
		{"codaRightLine", codaRightLine, codaBars},
	}
	for _, tbl := range tables {
		if len(tbl.lines) != tbl.bars {
			t.Errorf("%s has %d bars, want %d", tbl.name, len(tbl.lines), tbl.bars)
		}
		for i, row := range tbl.lines {
			var sum float64
			for _, n := range row {
				sum += n.beats
			}
			if math.Abs(sum-4.0) > 1e-9 {
				t.Errorf("%s bar %d sums to %.3f beats, want 4.0", tbl.name, i, sum)
			}
		}
	}
}

func rmsDB(samples []float32, fromSec, toSec float64) float64 {
	start := max(0, int(fromSec*audio.SampleRate)*2)
	end := min(len(samples), int(toSec*audio.SampleRate)*2)
	if end <= start {
		return math.Inf(-1)
	}
	var sum float64
	for i := start; i < end; i++ {
		v := float64(samples[i])
		sum += v * v
	}
	rms := math.Sqrt(sum / float64(end-start))
	if rms == 0 {
		return math.Inf(-1)
	}
	return 20 * math.Log10(rms)
}
