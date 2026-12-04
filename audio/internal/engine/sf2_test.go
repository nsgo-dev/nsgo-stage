package engine

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/audio/internal/score"
)

// sf2FixtureSample describes one sample to pack into a synthetic test .sf2 fixture.
type sf2FixtureSample struct {
	name          string
	pcm           []int16
	startLoop     uint32
	endLoop       uint32
	sampleRate    uint32
	originalPitch uint8
}

type sf2FixtureGen struct {
	oper   uint16
	amount uint16
}

type sf2FixtureInst struct {
	name      string
	globalGen []sf2FixtureGen
	zones     [][]sf2FixtureGen
}

type sf2FixturePreset struct {
	name      string
	program   uint16
	bank      uint16
	globalGen []sf2FixtureGen
	zones     [][]sf2FixtureGen
}

func makeRangeAmount(lo, hi uint8) uint16 {
	return uint16(lo) | (uint16(hi) << 8)
}

func makeInt16Amount(v int16) uint16 {
	return uint16(v)
}

func appendRIFFChunk(dst *bytes.Buffer, id string, body []byte) {
	dst.WriteString(id)
	_ = binary.Write(dst, binary.LittleEndian, uint32(len(body)))
	dst.Write(body)
	if len(body)%2 == 1 {
		dst.WriteByte(0)
	}
}

func appendLISTChunk(dst *bytes.Buffer, listType string, body []byte) {
	var payload bytes.Buffer
	payload.WriteString(listType)
	payload.Write(body)
	appendRIFFChunk(dst, "LIST", payload.Bytes())
}

func writeFixedString(dst *bytes.Buffer, s string, width int) {
	b := make([]byte, width)
	copy(b, s)
	dst.Write(b)
}

// buildTestSF2 generates a valid SoundFont 2.01 RIFF binary in memory for testing.
func buildTestSF2(bankName string, samples []sf2FixtureSample, insts []sf2FixtureInst, presets []sf2FixturePreset) []byte {
	// 1. INFO list
	var infoBody bytes.Buffer
	var ifil bytes.Buffer
	_ = binary.Write(&ifil, binary.LittleEndian, uint16(2))
	_ = binary.Write(&ifil, binary.LittleEndian, uint16(1))
	appendRIFFChunk(&infoBody, "ifil", ifil.Bytes())
	appendRIFFChunk(&infoBody, "isng", []byte("EMU8000\x00"))
	appendRIFFChunk(&infoBody, "INAM", append([]byte(bankName), 0))

	// 2. sdta list (concatenated 16-bit PCM sample pool with 46-sample trailing zero pads)
	var smplBuf bytes.Buffer
	type sampleOffsets struct {
		start, end, startLoop, endLoop uint32
	}
	offsets := make([]sampleOffsets, len(samples))
	var cursor uint32
	for i, s := range samples {
		start := cursor
		for _, v := range s.pcm {
			_ = binary.Write(&smplBuf, binary.LittleEndian, v)
		}
		end := start + uint32(len(s.pcm))
		// SF2 requires 46 zero samples after each sample.
		for p := 0; p < 46; p++ {
			_ = binary.Write(&smplBuf, binary.LittleEndian, int16(0))
		}
		cursor = end + 46
		offsets[i] = sampleOffsets{
			start:     start,
			end:       end,
			startLoop: start + s.startLoop,
			endLoop:   start + s.endLoop,
		}
	}
	var sdtaBody bytes.Buffer
	appendRIFFChunk(&sdtaBody, "smpl", smplBuf.Bytes())

	// 3. pdta list
	var phdrBuf, pbagBuf, pmodBuf, pgenBuf bytes.Buffer
	var instBuf, ibagBuf, imodBuf, igenBuf bytes.Buffer
	var shdrBuf bytes.Buffer

	// Preset headers, bags, and generators.
	var pbagCount, pgenCount uint16
	for _, p := range presets {
		writeFixedString(&phdrBuf, p.name, 20)
		_ = binary.Write(&phdrBuf, binary.LittleEndian, p.program)
		_ = binary.Write(&phdrBuf, binary.LittleEndian, p.bank)
		_ = binary.Write(&phdrBuf, binary.LittleEndian, pbagCount)
		_ = binary.Write(&phdrBuf, binary.LittleEndian, uint32(0)) // library
		_ = binary.Write(&phdrBuf, binary.LittleEndian, uint32(0)) // genre
		_ = binary.Write(&phdrBuf, binary.LittleEndian, uint32(0)) // morphology

		if len(p.globalGen) > 0 {
			_ = binary.Write(&pbagBuf, binary.LittleEndian, pgenCount)
			_ = binary.Write(&pbagBuf, binary.LittleEndian, uint16(0))
			pbagCount++
			for _, g := range p.globalGen {
				_ = binary.Write(&pgenBuf, binary.LittleEndian, g.oper)
				_ = binary.Write(&pgenBuf, binary.LittleEndian, g.amount)
				pgenCount++
			}
		}
		for _, z := range p.zones {
			_ = binary.Write(&pbagBuf, binary.LittleEndian, pgenCount)
			_ = binary.Write(&pbagBuf, binary.LittleEndian, uint16(0))
			pbagCount++
			for _, g := range z {
				_ = binary.Write(&pgenBuf, binary.LittleEndian, g.oper)
				_ = binary.Write(&pgenBuf, binary.LittleEndian, g.amount)
				pgenCount++
			}
		}
	}
	// Terminal EOP, pbag, pmod, pgen sentinels.
	writeFixedString(&phdrBuf, "EOP", 20)
	_ = binary.Write(&phdrBuf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&phdrBuf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&phdrBuf, binary.LittleEndian, pbagCount)
	_ = binary.Write(&phdrBuf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&phdrBuf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&phdrBuf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&pbagBuf, binary.LittleEndian, pgenCount)
	_ = binary.Write(&pbagBuf, binary.LittleEndian, uint16(0))
	pmodBuf.Write(make([]byte, 10))
	pgenBuf.Write(make([]byte, 4))

	// Instrument headers, bags, and generators.
	var ibagCount, igenCount uint16
	for _, inst := range insts {
		writeFixedString(&instBuf, inst.name, 20)
		_ = binary.Write(&instBuf, binary.LittleEndian, ibagCount)

		if len(inst.globalGen) > 0 {
			_ = binary.Write(&ibagBuf, binary.LittleEndian, igenCount)
			_ = binary.Write(&ibagBuf, binary.LittleEndian, uint16(0))
			ibagCount++
			for _, g := range inst.globalGen {
				_ = binary.Write(&igenBuf, binary.LittleEndian, g.oper)
				_ = binary.Write(&igenBuf, binary.LittleEndian, g.amount)
				igenCount++
			}
		}
		for _, z := range inst.zones {
			_ = binary.Write(&ibagBuf, binary.LittleEndian, igenCount)
			_ = binary.Write(&ibagBuf, binary.LittleEndian, uint16(0))
			ibagCount++
			for _, g := range z {
				_ = binary.Write(&igenBuf, binary.LittleEndian, g.oper)
				_ = binary.Write(&igenBuf, binary.LittleEndian, g.amount)
				igenCount++
			}
		}
	}
	writeFixedString(&instBuf, "EOI", 20)
	_ = binary.Write(&instBuf, binary.LittleEndian, ibagCount)
	_ = binary.Write(&ibagBuf, binary.LittleEndian, igenCount)
	_ = binary.Write(&ibagBuf, binary.LittleEndian, uint16(0))
	imodBuf.Write(make([]byte, 10))
	igenBuf.Write(make([]byte, 4))

	// Sample headers.
	for i, s := range samples {
		off := offsets[i]
		writeFixedString(&shdrBuf, s.name, 20)
		_ = binary.Write(&shdrBuf, binary.LittleEndian, off.start)
		_ = binary.Write(&shdrBuf, binary.LittleEndian, off.end)
		_ = binary.Write(&shdrBuf, binary.LittleEndian, off.startLoop)
		_ = binary.Write(&shdrBuf, binary.LittleEndian, off.endLoop)
		_ = binary.Write(&shdrBuf, binary.LittleEndian, s.sampleRate)
		shdrBuf.WriteByte(s.originalPitch)
		shdrBuf.WriteByte(0) // pitch correction
		_ = binary.Write(&shdrBuf, binary.LittleEndian, uint16(0))
		_ = binary.Write(&shdrBuf, binary.LittleEndian, sf2SampleMono)
	}
	writeFixedString(&shdrBuf, "EOS", 20)
	shdrBuf.Write(make([]byte, 26))

	var pdtaBody bytes.Buffer
	appendRIFFChunk(&pdtaBody, "phdr", phdrBuf.Bytes())
	appendRIFFChunk(&pdtaBody, "pbag", pbagBuf.Bytes())
	appendRIFFChunk(&pdtaBody, "pmod", pmodBuf.Bytes())
	appendRIFFChunk(&pdtaBody, "pgen", pgenBuf.Bytes())
	appendRIFFChunk(&pdtaBody, "inst", instBuf.Bytes())
	appendRIFFChunk(&pdtaBody, "ibag", ibagBuf.Bytes())
	appendRIFFChunk(&pdtaBody, "imod", imodBuf.Bytes())
	appendRIFFChunk(&pdtaBody, "igen", igenBuf.Bytes())
	appendRIFFChunk(&pdtaBody, "shdr", shdrBuf.Bytes())

	var sfbkBody bytes.Buffer
	sfbkBody.WriteString("sfbk")
	appendLISTChunk(&sfbkBody, "INFO", infoBody.Bytes())
	appendLISTChunk(&sfbkBody, "sdta", sdtaBody.Bytes())
	appendLISTChunk(&sfbkBody, "pdta", pdtaBody.Bytes())

	var out bytes.Buffer
	appendRIFFChunk(&out, "RIFF", sfbkBody.Bytes())
	return out.Bytes()
}

// generateSinePCM creates an exact integer-cycle sine wave for click-free SF2 looping.
func generateSinePCM(freq float64, sampleRate int, cycles int, amp float64) []int16 {
	samplesPerCycle := float64(sampleRate) / freq
	n := int(math.Round(samplesPerCycle * float64(cycles)))
	out := make([]int16, n)
	for i := 0; i < n; i++ {
		phase := 2.0 * math.Pi * float64(cycles) * float64(i) / float64(n)
		out[i] = int16(math.Round(math.Sin(phase) * amp * 32767.0))
	}
	return out
}

// buildMultiZoneTestSF2 constructs a fixture with:
//   - Preset 0 ("Test Piano", bank 0, prog 0):
//   - Key split: low keys 0..59 (sample 0, continuous loop), high keys 60..127 split by velocity:
//   - vel 1..63 (sample 0, soft, panned left -500)
//   - vel 64..127 (sample 1, loud, panned right +500)
//   - Preset 1 ("Loop Release", bank 0, prog 1):
//   - Sample 2 with SF2LoopUntilRelease
func buildMultiZoneTestSF2() []byte {
	const sr = 44100
	// Exact 100-sample period at 441 Hz (near A4=440 Hz) for crisp loop boundaries.
	sineA4 := generateSinePCM(441.0, sr, 4, 0.8) // 400 samples, loop [0, 400)
	sineA5 := generateSinePCM(882.0, sr, 8, 0.8) // 400 samples, loop [0, 400)
	// Sample with a looped body [0, 400) followed by a quiet decaying tail [400, 1200).
	loopRel := make([]int16, 1200)
	copy(loopRel[:400], sineA4)
	for i := 400; i < 1200; i++ {
		env := 1.0 - float64(i-400)/800.0
		phase := 2.0 * math.Pi * 4.0 * float64(i%400) / 400.0
		loopRel[i] = int16(math.Round(math.Sin(phase) * 0.8 * env * 32767.0))
	}

	samples := []sf2FixtureSample{
		{name: "SineLow", pcm: sineA4, startLoop: 0, endLoop: 400, sampleRate: sr, originalPitch: 69},
		{name: "SineHigh", pcm: sineA5, startLoop: 0, endLoop: 400, sampleRate: sr, originalPitch: 81},
		{name: "SineLoopRel", pcm: loopRel, startLoop: 0, endLoop: 400, sampleRate: sr, originalPitch: 69},
	}

	insts := []sf2FixtureInst{
		{
			name: "SplitInst",
			globalGen: []sf2FixtureGen{
				{oper: genAttackVolEnv, amount: makeInt16Amount(-7973)},  // ~10 ms
				{oper: genReleaseVolEnv, amount: makeInt16Amount(-2786)}, // ~200 ms
				{oper: genSampleModes, amount: uint16(SF2LoopContinuous)},
			},
			zones: [][]sf2FixtureGen{
				// Low keys 0..59
				{
					{oper: genKeyRange, amount: makeRangeAmount(0, 59)},
					{oper: genSampleID, amount: 0},
				},
				// High keys 60..127, soft velocity 1..63, panned left
				{
					{oper: genKeyRange, amount: makeRangeAmount(60, 127)},
					{oper: genVelRange, amount: makeRangeAmount(1, 63)},
					{oper: genPan, amount: makeInt16Amount(-500)},
					{oper: genSampleID, amount: 0},
				},
				// High keys 60..127, loud velocity 64..127, panned right
				{
					{oper: genKeyRange, amount: makeRangeAmount(60, 127)},
					{oper: genVelRange, amount: makeRangeAmount(64, 127)},
					{oper: genPan, amount: makeInt16Amount(500)},
					{oper: genSampleID, amount: 1},
				},
			},
		},
		{
			name: "LoopReleaseInst",
			zones: [][]sf2FixtureGen{
				{
					{oper: genSampleModes, amount: uint16(SF2LoopUntilRelease)},
					{oper: genReleaseVolEnv, amount: makeInt16Amount(0)}, // 1.0s release so tail finishes sample
					{oper: genSampleID, amount: 2},
				},
			},
		},
	}

	presets := []sf2FixturePreset{
		{
			name:    "Test Piano",
			program: 0,
			bank:    0,
			zones: [][]sf2FixtureGen{
				{{oper: genInstrument, amount: 0}},
			},
		},
		{
			name:    "Loop Release",
			program: 1,
			bank:    0,
			zones: [][]sf2FixtureGen{
				{{oper: genInstrument, amount: 1}},
			},
		},
	}
	return buildTestSF2("NSGo Test Bank", samples, insts, presets)
}

func TestParseSoundFontAndZoneLookup(t *testing.T) {
	data := buildMultiZoneTestSF2()

	sf, err := ParseSoundFontBytes(data)
	if err != nil {
		t.Fatalf("ParseSoundFontBytes failed: %v", err)
	}
	if sf.Name != "NSGo Test Bank" {
		t.Fatalf("Name = %q, want %q", sf.Name, "NSGo Test Bank")
	}
	if len(sf.Samples) != 3 {
		t.Fatalf("len(Samples) = %d, want 3", len(sf.Samples))
	}
	if len(sf.Presets) != 2 {
		t.Fatalf("len(Presets) = %d, want 2", len(sf.Presets))
	}

	// Verify LoadSoundFont from disk and ParseSoundFont from io.Reader.
	path := filepath.Join(t.TempDir(), "test.sf2")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write temp sf2: %v", err)
	}
	sfDisk, err := LoadSoundFont(path)
	if err != nil {
		t.Fatalf("LoadSoundFont failed: %v", err)
	}
	if sfDisk.Name != sf.Name || len(sfDisk.Presets) != len(sf.Presets) {
		t.Fatalf("LoadSoundFont mismatch with ParseSoundFontBytes")
	}
	sfReader, err := ParseSoundFont(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ParseSoundFont failed: %v", err)
	}
	if len(sfReader.SampleData) != len(sf.SampleData) {
		t.Fatalf("ParseSoundFont sample data length mismatch")
	}

	// Preset lookup by (bank, program), bank fallback, and name.
	p0 := sf.FindPreset(0, 0)
	if p0 == nil || p0.Name != "Test Piano" {
		t.Fatalf("FindPreset(0, 0) = %v, want Test Piano", p0)
	}
	if fallback := sf.FindPreset(3, 0); fallback != p0 {
		t.Fatalf("FindPreset(3, 0) should fall back to bank 0 preset")
	}
	if byName := sf.FindPresetByName("loop release"); byName == nil || byName.Program != 1 {
		t.Fatalf("FindPresetByName(\"loop release\") = %v, want program 1", byName)
	}
	if missing := sf.FindPreset(0, 99); missing != nil {
		t.Fatalf("FindPreset(0, 99) = %v, want nil", missing)
	}

	// Verify key & velocity zone matching.
	lowZones := p0.MatchZones(48, 100, nil)
	if len(lowZones) != 1 || lowZones[0].SampleIndex != 0 || lowZones[0].Pan != 0 {
		t.Fatalf("low zone match unexpected: %+v", lowZones)
	}
	softHigh := p0.MatchZones(69, 40, nil)
	if len(softHigh) != 1 || softHigh[0].SampleIndex != 0 || math.Abs(softHigh[0].Pan+1.0) > 1e-6 {
		t.Fatalf("soft high zone match unexpected: %+v", softHigh)
	}
	loudHigh := p0.MatchZones(69, 100, nil)
	if len(loudHigh) != 1 || loudHigh[0].SampleIndex != 1 || math.Abs(loudHigh[0].Pan-1.0) > 1e-6 {
		t.Fatalf("loud high zone match unexpected: %+v", loudHigh)
	}
}

func TestParseSoundFontErrors(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"too short", []byte("RIFF")},
		{"wrong magic", []byte("WAVE\x04\x00\x00\x00sfbk")},
		{"wrong form", []byte("RIFF\x04\x00\x00\x00WAVE")},
		{"missing sdta and pdta", []byte("RIFF\x04\x00\x00\x00sfbk")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseSoundFontBytes(tc.data); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
	if _, err := ParseSoundFont(nil); err == nil {
		t.Fatalf("expected error for nil reader")
	}
}

func TestSF2SamplerLoopPitchAndPan(t *testing.T) {
	sf, err := ParseSoundFontBytes(buildMultiZoneTestSF2())
	if err != nil {
		t.Fatalf("parse sf2: %v", err)
	}

	// 1. Verify continuous looping sustains for 0.6s even though raw sample is only 400 samples (~9 ms),
	//    and verify zone pan (-500 left on soft velocity vs +500 right on loud velocity).
	renderSingle := func(midi int, vel float64) *PCMBuffer {
		sc := score.NewScore("sf2-test", 120, 1)
		tr := sc.AddTrack("lead", "Test Piano", 0)
		tr.ReverbSend = 0
		tr.AddNote(0, 1.2, midi, vel) // 0.6 s at 120 BPM
		buf, err := Render(sc, RenderOptions{
			SampleRate:     44100,
			SoundFont:      sf,
			TailSeconds:    0.3,
			DisableEffects: true,
			Effects:        EffectsConfig{LimiterCeiling: -1},
		})
		if err != nil {
			t.Fatalf("Render failed: %v", err)
		}
		return buf
	}

	softBuf := renderSingle(69, 0.30) // MIDI vel ~38 -> soft zone (pan -1.0, sample 0 @ 441 Hz)
	loudBuf := renderSingle(69, 0.85) // MIDI vel ~108 -> loud zone (pan +1.0, sample 1 @ 882 Hz root 81 -> 441 Hz at midi 69)

	// Check audio is still active deep inside the loop (~0.4 s = frame 17640, far beyond 400-sample source).
	lRMS, rRMS := channelRMS(softBuf, 15000, 20000)
	if lRMS < 0.01 {
		t.Fatalf("expected sustained loop signal on left channel, got L RMS=%f", lRMS)
	}
	if rRMS > 1e-6 {
		t.Fatalf("expected soft zone hard-panned left (R~0), got R RMS=%f", rRMS)
	}

	lRMS2, rRMS2 := channelRMS(loudBuf, 15000, 20000)
	if rRMS2 < 0.05 {
		t.Fatalf("expected sustained loop signal on right channel, got R RMS=%f", rRMS2)
	}
	if lRMS2 > 1e-6 {
		t.Fatalf("expected loud zone hard-panned right (L~0), got L RMS=%f", lRMS2)
	}

	// 2. Verify pitch interpolation: MIDI 81 (one octave above 69) should measure twice the frequency of MIDI 69.
	bufLow := renderSingle(69, 0.30)  // A4 -> ~441 Hz
	bufHigh := renderSingle(81, 0.30) // A5 -> ~882 Hz
	freqLow := estimateZeroCrossFreq(bufLow, 0, 8000, 16000)
	freqHigh := estimateZeroCrossFreq(bufHigh, 0, 8000, 16000)
	ratio := freqHigh / freqLow
	if math.Abs(ratio-2.0) > 0.03 {
		t.Fatalf("octave pitch ratio = %.4f (low=%.1f Hz, high=%.1f Hz), want ~2.0", ratio, freqLow, freqHigh)
	}

	// 3. Verify SF2LoopUntilRelease plays continuously while held and ends cleanly after release.
	scRel := score.NewScore("loop-rel", 120, 1)
	trRel := scRel.AddTrack("rel", "Loop Release", 1)
	trRel.ReverbSend = 0
	trRel.AddNote(0, 0.4, 69, 0.8) // held 0.2 s
	bufRel, err := Render(scRel, RenderOptions{
		SampleRate:     44100,
		SoundFont:      sf,
		TailSeconds:    0.5,
		DisableEffects: true,
		Effects:        EffectsConfig{LimiterCeiling: -1},
	})
	if err != nil {
		t.Fatalf("Render loop-until-release failed: %v", err)
	}
	midL, _ := channelRMS(bufRel, 4000, 7000)
	endL, _ := channelRMS(bufRel, bufRel.Frames()-4000, bufRel.Frames())
	if midL < 0.05 {
		t.Fatalf("loop-until-release should be active while held, got RMS=%f", midL)
	}
	if endL > 1e-4 {
		t.Fatalf("loop-until-release should terminate after post-loop tail finishes, got end RMS=%f", endL)
	}
}

func TestSF2FallbackForMissingProgram(t *testing.T) {
	sf, err := ParseSoundFontBytes(buildMultiZoneTestSF2())
	if err != nil {
		t.Fatalf("parse sf2: %v", err)
	}

	// Program 88 (Warm Pad) does not exist in our minimal test SF2; renderer must fall back cleanly.
	sc := score.NewScore("mixed", 120, 42)
	pTrack := sc.AddTrack("piano", "piano", 0)
	pTrack.AddNote(0, 1.0, 60, 0.8)
	padTrack := sc.AddTrack("pad", "pad", 88)
	padTrack.AddChord(0, 2.0, []int{48, 55, 60}, 0.7)

	buf, err := Render(sc, RenderOptions{
		SampleRate: 44100,
		SoundFont:  sf,
	})
	if err != nil {
		t.Fatalf("Render mixed SF2+fallback failed: %v", err)
	}
	if buf.Peak() < 0.05 {
		t.Fatalf("expected audible mixed output, got peak=%f", buf.Peak())
	}

	// Verify pad-only track with SF2 loaded still renders via fallback pad voice.
	scPadOnly := score.NewScore("pad-only", 120, 42)
	tr := scPadOnly.AddTrack("pad", "pad", 88)
	tr.AddNote(0, 2.0, 60, 0.8)
	padBuf, err := Render(scPadOnly, RenderOptions{
		SampleRate: 44100,
		SoundFont:  sf,
	})
	if err != nil {
		t.Fatalf("Render fallback-only with SF2 loaded failed: %v", err)
	}
	if padBuf.Peak() < 0.02 {
		t.Fatalf("expected audible fallback pad when program absent from SF2, got peak=%f", padBuf.Peak())
	}
}

func channelRMS(buf *PCMBuffer, startFrame, endFrame int) (left, right float64) {
	if startFrame < 0 {
		startFrame = 0
	}
	if endFrame > buf.Frames() {
		endFrame = buf.Frames()
	}
	n := endFrame - startFrame
	if n <= 0 {
		return 0, 0
	}
	var sumL, sumR float64
	for f := startFrame; f < endFrame; f++ {
		l := float64(buf.Samples[f*2])
		r := float64(buf.Samples[f*2+1])
		sumL += l * l
		sumR += r * r
	}
	return math.Sqrt(sumL / float64(n)), math.Sqrt(sumR / float64(n))
}

func estimateZeroCrossFreq(buf *PCMBuffer, channel, startFrame, endFrame int) float64 {
	crossings := 0
	prev := buf.Samples[startFrame*2+channel]
	for f := startFrame + 1; f < endFrame; f++ {
		cur := buf.Samples[f*2+channel]
		if prev <= 0 && cur > 0 {
			crossings++
		}
		prev = cur
	}
	dur := float64(endFrame-startFrame) / float64(buf.SampleRate)
	return float64(crossings) / dur
}

func TestModulatorSources(t *testing.T) {
	vel2att := defaultMods[0]
	for _, v := range []int{32, 64, 100, 127} {
		// The default velocity curve is about the square of the velocity.
		got := centibelsToGain(float64(vel2att.amount) * sourceValue(vel2att.src, 60, v))
		want := math.Pow(float64(v)/128, 2)
		if math.Abs(20*math.Log10(got/want)) > 0.5 {
			t.Errorf("velocity %d: gain %v, want about %v", v, got, want)
		}
	}
	if x := sourceValue(modSrcCC|10|modPolarBipolar, 60, 100); x != 0 {
		t.Errorf("centered pan is %v, want 0", x)
	}
	vel2fc := defaultMods[1]
	if d := float64(vel2fc.amount) * sourceValue(vel2fc.src, 60, 40) * sourceValue(vel2fc.amtSrc, 60, 40); d != 0 {
		t.Errorf("a soft note's filter moves %v cents, want 0", d)
	}
	mine := sf2Mod{src: vel2att.src, dest: vel2att.dest, amount: 480}
	if got := overlay(defaultMods, []sf2Mod{mine}); len(got) != len(defaultMods) || got[0].amount != 480 {
		t.Errorf("a zone's modulator did not replace the default one")
	}
}
