package engine

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/audio/internal/score"
)

func sine(sr int, seconds, freq, amp float64) []float32 {
	n := int(seconds * float64(sr))
	s := make([]float32, n*2)
	for i := range n {
		v := float32(amp * math.Sin(2*math.Pi*freq*float64(i)/float64(sr)))
		s[i*2], s[i*2+1] = v, v
	}
	return s
}

func TestLoudnessOfSine(t *testing.T) {
	// BS.1770 reads a 997 Hz sine at 0 dBFS in one channel as -3.01 LUFS,
	// so in both at -20 dBFS as about -20.
	for _, sr := range []int{44100, 48000} {
		got := loudness(sine(sr, 3, 997, 0.1), sr, nil)
		if math.Abs(got-(-20)) > 0.1 {
			t.Errorf("%d Hz: loudness = %.3f LUFS, want -20", sr, got)
		}
	}
	if got := loudness(make([]float32, 44100*2), 44100, nil); !math.IsInf(got, -1) {
		t.Errorf("silence loudness = %v, want -Inf", got)
	}
}

func TestMasterBringsLoudnessAndHoldsCeiling(t *testing.T) {
	const sr = 44100
	ceiling := math.Pow(10, DefaultCeiling/20)
	for _, amp := range []float64{0.01, 0.3, 3} {
		s := sine(sr, 4, 220, amp)
		// A sudden loud hit the limiter must catch.
		for i := sr; i < sr+200; i++ {
			s[i*2] *= 6
			s[i*2+1] *= 6
		}
		master(s, sr, DefaultLoudness, DefaultCeiling, false)
		if got := loudness(s, sr, nil); math.Abs(got-DefaultLoudness) > 0.5 {
			t.Errorf("amp %v: loudness = %.2f LUFS, want %v", amp, got, DefaultLoudness)
		}
		var peak float64
		for _, v := range truePeaks(s, false) {
			peak = max(peak, float64(v))
		}
		if peak > ceiling*1.02 {
			t.Errorf("amp %v: true peak %.4f over ceiling %.4f", amp, peak, ceiling)
		}
	}
}

func TestLimiterGainsAreSmoothAndLoop(t *testing.T) {
	const sr = 44100
	peaks := make([]float32, sr)
	for i := range peaks {
		peaks[i] = 0.5
	}
	peaks[10] = 2 // a peak right after the seam
	for _, loop := range []bool{false, true} {
		g := limiterGains(peaks, 1, 1, sr, loop)
		if g[10] > 0.5+1e-6 {
			t.Errorf("loop %v: gain at peak %v, want at most 0.5", loop, g[10])
		}
		for i := 1; i < len(g); i++ {
			if d := math.Abs(float64(g[i] - g[i-1])); d > 0.01 {
				t.Fatalf("loop %v: gain jumps %v at frame %d", loop, d, i)
			}
		}
		seam := math.Abs(float64(g[0] - g[len(g)-1]))
		if loop && seam > 0.01 {
			t.Errorf("loop gain jumps %v across the seam", seam)
		}
	}
}

func TestRenderIsMastered(t *testing.T) {
	ceiling := math.Pow(10, DefaultCeiling/20)
	for _, vol := range []float64{0.05, 4} {
		sc := score.NewScore("level", 120, 1)
		tr := sc.AddTrack("piano", "piano", 0)
		tr.Volume = vol
		for bar := range 4 {
			tr.AddChord(float64(bar*4), 3.5, []int{36, 43, 48, 52, 55, 60, 64, 67, 72}, 0.9)
		}
		buf, err := Render(sc, RenderOptions{SampleRate: 44100})
		if err != nil {
			t.Fatal(err)
		}
		if got := loudness(buf.Samples, 44100, nil); math.Abs(got-DefaultLoudness) > 0.5 {
			t.Errorf("volume %v: loudness = %.2f LUFS, want %v", vol, got, DefaultLoudness)
		}
		if peak := float64(buf.Peak()); peak > ceiling+1e-6 {
			t.Errorf("volume %v: peak %v over the ceiling %v", vol, peak, ceiling)
		}
	}
}
