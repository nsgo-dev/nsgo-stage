package engine

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strings"
)

// SF2LoopMode describes how a SoundFont sample loops during playback.
type SF2LoopMode uint16

const (
	// SF2LoopNone plays the sample once from Start to End.
	SF2LoopNone SF2LoopMode = 0
	// SF2LoopContinuous loops between StartLoop and EndLoop until the envelope finishes.
	SF2LoopContinuous SF2LoopMode = 1
	// SF2LoopUntilRelease loops while held/sustained, then plays through to End after release.
	SF2LoopUntilRelease SF2LoopMode = 3
)

// SF2 sample type flags from the SoundFont 2.01 specification.
const (
	sf2SampleMono   uint16 = 1
	sf2SampleRight  uint16 = 2
	sf2SampleLeft   uint16 = 4
	sf2SampleLinked uint16 = 8
	sf2SampleROM    uint16 = 0x8000
)

// SF2 generator operator indices from the SoundFont 2.01 specification.
const (
	genStartAddrsOffset           uint16 = 0
	genEndAddrsOffset             uint16 = 1
	genStartloopAddrsOffset       uint16 = 2
	genEndloopAddrsOffset         uint16 = 3
	genStartAddrsCoarseOffset     uint16 = 4
	genModLfoToPitch              uint16 = 5
	genVibLfoToPitch              uint16 = 6
	genModEnvToPitch              uint16 = 7
	genInitialFilterFc            uint16 = 8
	genInitialFilterQ             uint16 = 9
	genModLfoToFilterFc           uint16 = 10
	genModEnvToFilterFc           uint16 = 11
	genEndAddrsCoarseOffset       uint16 = 12
	genModLfoToVolume             uint16 = 13
	genChorusEffectsSend          uint16 = 15
	genReverbEffectsSend          uint16 = 16
	genPan                        uint16 = 17
	genDelayModLFO                uint16 = 21
	genFreqModLFO                 uint16 = 22
	genDelayVibLFO                uint16 = 23
	genFreqVibLFO                 uint16 = 24
	genDelayModEnv                uint16 = 25
	genAttackModEnv               uint16 = 26
	genHoldModEnv                 uint16 = 27
	genDecayModEnv                uint16 = 28
	genSustainModEnv              uint16 = 29
	genReleaseModEnv              uint16 = 30
	genKeynumToModEnvHold         uint16 = 31
	genKeynumToModEnvDecay        uint16 = 32
	genDelayVolEnv                uint16 = 33
	genAttackVolEnv               uint16 = 34
	genHoldVolEnv                 uint16 = 35
	genDecayVolEnv                uint16 = 36
	genSustainVolEnv              uint16 = 37
	genReleaseVolEnv              uint16 = 38
	genKeynumToVolEnvHold         uint16 = 39
	genKeynumToVolEnvDecay        uint16 = 40
	genInstrument                 uint16 = 41
	genKeyRange                   uint16 = 43
	genVelRange                   uint16 = 44
	genStartloopAddrsCoarseOffset uint16 = 45
	genKeynum                     uint16 = 46
	genVelocity                   uint16 = 47
	genInitialAttenuation         uint16 = 48
	genEndloopAddrsCoarseOffset   uint16 = 50
	genCoarseTune                 uint16 = 51
	genFineTune                   uint16 = 52
	genSampleID                   uint16 = 53
	genSampleModes                uint16 = 54
	genScaleTuning                uint16 = 56
	genExclusiveClass             uint16 = 57
	genOverridingRootKey          uint16 = 58
)

// SoundFont holds parsed SoundFont 2 (.sf2) metadata, sample data, and presets.
type SoundFont struct {
	Name    string
	Engine  string
	Samples []SF2Sample
	Presets []SF2Preset
	// SampleData holds the normalized mono 16/24-bit PCM sample pool in [-1, 1].
	SampleData []float32
}

// SF2Sample describes one sample header within the SoundFont's sample pool.
type SF2Sample struct {
	Name            string
	Start           uint32
	End             uint32
	StartLoop       uint32
	EndLoop         uint32
	SampleRate      uint32
	OriginalPitch   uint8
	PitchCorrection int8
	SampleLink      uint16
	SampleType      uint16
}

// SF2Preset describes a playable SoundFont preset mapped to a MIDI bank/program.
type SF2Preset struct {
	Name    string
	Bank    int
	Program int
	Zones   []SF2Zone
}

// SF2Zone is a fully resolved preset+instrument zone ready for polyphonic voice lookup.
type SF2Zone struct {
	KeyLow  int
	KeyHigh int
	VelLow  int
	VelHigh int

	SampleIndex int
	Start       int
	End         int
	StartLoop   int
	EndLoop     int
	LoopMode    SF2LoopMode

	RootKey          int
	CoarseTune       int // semitones
	FineTune         int // cents
	ScaleTuning      int // cents per semitone (default 100)
	OverrideKey      int // -1 = use played MIDI key
	OverrideVelocity int // -1 = use played MIDI velocity
	ExclusiveClass   int
	InitialFilterFc  float64 // Hz
	FilterFcCents    float64 // The cutoff in absolute cents, which modulation moves.
	InitialFilterQ   float64 // dB
	Pan              float64 // [-1, 1]
	ReverbSend       float64 // [0, 1]
	ChorusSend       float64 // [0, 1]
	AttenuationCB    float64 // centibels (0..1440)
	DelayVolEnvTC    int     // timecents
	AttackVolEnvTC   int     // timecents
	HoldVolEnvTC     int     // timecents
	DecayVolEnvTC    int     // timecents
	SustainVolEnvCB  float64 // centibels attenuation (0..1440)
	ReleaseVolEnvTC  int     // timecents
	KeyToVolEnvHold  int     // timecents per key relative to 60
	KeyToVolEnvDecay int     // timecents per key relative to 60

	// The modulation envelope, and how far it moves the pitch and the
	// filter, in cents.
	DelayModEnvTC, AttackModEnvTC, HoldModEnvTC, DecayModEnvTC, ReleaseModEnvTC int
	SustainModEnv                                                               float64 // level in [0, 1]
	KeyToModEnvHold, KeyToModEnvDecay                                           int
	ModEnvToPitch, ModEnvToFilterFc                                             int

	// The modulation LFO moves pitch and filter in cents and volume in
	// centibels; the vibrato LFO moves pitch alone.
	DelayModLFOTC, DelayVibLFOTC                   int
	FreqModLFO, FreqVibLFO                         float64 // Hz
	ModLfoToPitch, ModLfoToFilterFc, ModLfoToVolCB int
	VibLfoToPitch                                  int

	// Mods are the zone's modulators over the default ones, and PresetMods
	// its preset's, which add to them.
	Mods, PresetMods []sf2Mod
}

// absCentsToHz converts SF2 absolute cents to hertz.
func absCentsToHz(c float64) float64 { return 8.176 * math.Pow(2.0, c/1200.0) }

// Matches reports whether this zone covers the given MIDI key (0..127) and velocity (0..127).
func (z *SF2Zone) Matches(key, velocity int) bool {
	return key >= z.KeyLow && key <= z.KeyHigh && velocity >= z.VelLow && velocity <= z.VelHigh
}

// MatchZones appends all zones in p matching key and MIDI velocity (0..127) into dst.
func (p *SF2Preset) MatchZones(key, velocity int, dst []*SF2Zone) []*SF2Zone {
	for i := range p.Zones {
		if p.Zones[i].Matches(key, velocity) {
			dst = append(dst, &p.Zones[i])
		}
	}
	return dst
}

// FindPreset returns the preset matching (bank, program), falling back to bank 0
// when bank != 0 and no exact bank match exists.
func (sf *SoundFont) FindPreset(bank, program int) *SF2Preset {
	if sf == nil {
		return nil
	}
	for i := range sf.Presets {
		if sf.Presets[i].Bank == bank && sf.Presets[i].Program == program {
			return &sf.Presets[i]
		}
	}
	if bank != 0 {
		for i := range sf.Presets {
			if sf.Presets[i].Bank == 0 && sf.Presets[i].Program == program {
				return &sf.Presets[i]
			}
		}
	}
	return nil
}

// FindPresetByName returns the first preset whose name matches case-insensitively.
func (sf *SoundFont) FindPresetByName(name string) *SF2Preset {
	if sf == nil || strings.TrimSpace(name) == "" {
		return nil
	}
	target := strings.TrimSpace(name)
	for i := range sf.Presets {
		if strings.EqualFold(strings.TrimSpace(sf.Presets[i].Name), target) {
			return &sf.Presets[i]
		}
	}
	return nil
}

// LoadSoundFont reads and parses a SoundFont 2 (.sf2) file from disk.
func LoadSoundFont(path string) (*SoundFont, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read soundfont %q: %w", path, err)
	}
	return ParseSoundFontBytes(data)
}

// ParseSoundFont reads and parses a SoundFont 2 (.sf2) stream.
func ParseSoundFont(r io.Reader) (*SoundFont, error) {
	if r == nil {
		return nil, errors.New("soundfont reader is nil")
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read soundfont stream: %w", err)
	}
	return ParseSoundFontBytes(data)
}

// ParseSoundFontBytes parses a SoundFont 2 (.sf2) byte slice.
func ParseSoundFontBytes(data []byte) (*SoundFont, error) {
	if len(data) < 12 {
		return nil, errors.New("sf2 data too short for RIFF header")
	}
	if string(data[0:4]) != "RIFF" {
		return nil, fmt.Errorf("invalid sf2 header %q: expected RIFF", string(data[0:4]))
	}
	riffSize := int(binary.LittleEndian.Uint32(data[4:8]))
	if string(data[8:12]) != "sfbk" {
		return nil, fmt.Errorf("invalid sf2 form type %q: expected sfbk", string(data[8:12]))
	}

	endPos := 8 + riffSize
	if endPos > len(data) {
		endPos = len(data)
	}

	var (
		sf       = &SoundFont{}
		smplRaw  []byte
		sm24Raw  []byte
		phdrRaw  []byte
		pbagRaw  []byte
		pgenRaw  []byte
		pmodRaw  []byte
		imodRaw  []byte
		instRaw  []byte
		ibagRaw  []byte
		igenRaw  []byte
		shdrRaw  []byte
		havePDTA bool
		haveSDTA bool
	)

	pos := 12
	for pos+8 <= endPos {
		chunkID := string(data[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		payloadStart := pos + 8
		payloadEnd := payloadStart + chunkSize
		if payloadEnd > endPos {
			return nil, fmt.Errorf("sf2 chunk %q exceeds file bounds", chunkID)
		}

		if chunkID == "LIST" && chunkSize >= 4 {
			listType := string(data[payloadStart : payloadStart+4])
			sub := data[payloadStart+4 : payloadEnd]
			switch listType {
			case "INFO":
				parseInfoChunks(sub, sf)
			case "sdta":
				haveSDTA = true
				if err := walkSubchunks(sub, func(id string, body []byte) error {
					switch id {
					case "smpl":
						smplRaw = body
					case "sm24":
						sm24Raw = body
					}
					return nil
				}); err != nil {
					return nil, err
				}
			case "pdta":
				havePDTA = true
				if err := walkSubchunks(sub, func(id string, body []byte) error {
					switch id {
					case "phdr":
						phdrRaw = body
					case "pbag":
						pbagRaw = body
					case "pgen":
						pgenRaw = body
					case "pmod":
						pmodRaw = body
					case "imod":
						imodRaw = body
					case "inst":
						instRaw = body
					case "ibag":
						ibagRaw = body
					case "igen":
						igenRaw = body
					case "shdr":
						shdrRaw = body
					}
					return nil
				}); err != nil {
					return nil, err
				}
			}
		}

		pos = payloadEnd
		if chunkSize%2 == 1 {
			pos++
		}
	}

	if !haveSDTA {
		return nil, errors.New("sf2 missing sdta chunk")
	}
	if !havePDTA {
		return nil, errors.New("sf2 missing pdta chunk")
	}
	if len(smplRaw) < 2 || len(smplRaw)%2 != 0 {
		return nil, errors.New("sf2 missing or malformed smpl data")
	}

	// Decode 16-bit (and optional 24-bit sm24) PCM sample pool to float32 in [-1, 1].
	numSamples := len(smplRaw) / 2
	sf.SampleData = make([]float32, numSamples)
	hasSM24 := len(sm24Raw) == numSamples
	for i := 0; i < numSamples; i++ {
		hi := int16(binary.LittleEndian.Uint16(smplRaw[i*2 : i*2+2]))
		if hasSM24 {
			lo := int32(sm24Raw[i])
			v24 := (int32(hi) << 8) | lo
			sf.SampleData[i] = float32(float64(v24) / 8388608.0)
		} else {
			sf.SampleData[i] = float32(float64(hi) / 32768.0)
		}
	}

	phdrs, err := parsePresetHeaders(phdrRaw)
	if err != nil {
		return nil, err
	}
	pbags, err := parseBags(pbagRaw, "pbag")
	if err != nil {
		return nil, err
	}
	pgens, err := parseGenerators(pgenRaw, "pgen")
	if err != nil {
		return nil, err
	}
	insts, err := parseInstruments(instRaw)
	if err != nil {
		return nil, err
	}
	ibags, err := parseBags(ibagRaw, "ibag")
	if err != nil {
		return nil, err
	}
	igens, err := parseGenerators(igenRaw, "igen")
	if err != nil {
		return nil, err
	}
	samples, err := parseSampleHeaders(shdrRaw)
	if err != nil {
		return nil, err
	}
	sf.Samples = samples

	pmods, err := parseMods(pmodRaw)
	if err != nil {
		return nil, err
	}
	imods, err := parseMods(imodRaw)
	if err != nil {
		return nil, err
	}
	if err := resolvePresets(sf, phdrs, pbags, pgens, pmods, insts, ibags, igens, imods); err != nil {
		return nil, err
	}
	return sf, nil
}

func walkSubchunks(buf []byte, fn func(id string, body []byte) error) error {
	pos := 0
	for pos+8 <= len(buf) {
		id := string(buf[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(buf[pos+4 : pos+8]))
		start := pos + 8
		end := start + size
		if end > len(buf) {
			return fmt.Errorf("sf2 subchunk %q exceeds parent bounds", id)
		}
		if err := fn(id, buf[start:end]); err != nil {
			return err
		}
		pos = end
		if size%2 == 1 {
			pos++
		}
	}
	return nil
}

func parseInfoChunks(buf []byte, sf *SoundFont) {
	_ = walkSubchunks(buf, func(id string, body []byte) error {
		switch id {
		case "INAM":
			sf.Name = trimCString(body)
		case "isng":
			sf.Engine = trimCString(body)
		}
		return nil
	})
}

func trimCString(b []byte) string {
	if idx := bytes.IndexByte(b, 0); idx >= 0 {
		b = b[:idx]
	}
	return strings.TrimSpace(string(b))
}

type rawPresetHeader struct {
	name    string
	program int
	bank    int
	bagIdx  int
}

type rawBag struct {
	genIdx int
	modIdx int
}

type rawGenerator struct {
	oper   uint16
	amount uint16
}

func (g rawGenerator) asInt16() int {
	return int(int16(g.amount))
}

func (g rawGenerator) rangeLoHi() (int, int) {
	lo := int(g.amount & 0xFF)
	hi := int((g.amount >> 8) & 0xFF)
	return lo, hi
}

type rawInstrument struct {
	name   string
	bagIdx int
}

func parsePresetHeaders(raw []byte) ([]rawPresetHeader, error) {
	const recSize = 38
	if len(raw) < recSize || len(raw)%recSize != 0 {
		return nil, fmt.Errorf("invalid phdr chunk size: %d", len(raw))
	}
	count := len(raw) / recSize
	out := make([]rawPresetHeader, count)
	for i := 0; i < count; i++ {
		rec := raw[i*recSize : (i+1)*recSize]
		out[i] = rawPresetHeader{
			name:    trimCString(rec[0:20]),
			program: int(binary.LittleEndian.Uint16(rec[20:22])),
			bank:    int(binary.LittleEndian.Uint16(rec[22:24])),
			bagIdx:  int(binary.LittleEndian.Uint16(rec[24:26])),
		}
	}
	return out, nil
}

func parseBags(raw []byte, label string) ([]rawBag, error) {
	const recSize = 4
	if len(raw) < recSize || len(raw)%recSize != 0 {
		return nil, fmt.Errorf("invalid %s chunk size: %d", label, len(raw))
	}
	count := len(raw) / recSize
	out := make([]rawBag, count)
	for i := 0; i < count; i++ {
		rec := raw[i*recSize : (i+1)*recSize]
		out[i] = rawBag{
			genIdx: int(binary.LittleEndian.Uint16(rec[0:2])),
			modIdx: int(binary.LittleEndian.Uint16(rec[2:4])),
		}
	}
	return out, nil
}

func parseGenerators(raw []byte, label string) ([]rawGenerator, error) {
	const recSize = 4
	if len(raw)%recSize != 0 {
		return nil, fmt.Errorf("invalid %s chunk size: %d", label, len(raw))
	}
	count := len(raw) / recSize
	out := make([]rawGenerator, count)
	for i := 0; i < count; i++ {
		rec := raw[i*recSize : (i+1)*recSize]
		out[i] = rawGenerator{
			oper:   binary.LittleEndian.Uint16(rec[0:2]),
			amount: binary.LittleEndian.Uint16(rec[2:4]),
		}
	}
	return out, nil
}

func parseInstruments(raw []byte) ([]rawInstrument, error) {
	const recSize = 22
	if len(raw) < recSize || len(raw)%recSize != 0 {
		return nil, fmt.Errorf("invalid inst chunk size: %d", len(raw))
	}
	count := len(raw) / recSize
	out := make([]rawInstrument, count)
	for i := 0; i < count; i++ {
		rec := raw[i*recSize : (i+1)*recSize]
		out[i] = rawInstrument{
			name:   trimCString(rec[0:20]),
			bagIdx: int(binary.LittleEndian.Uint16(rec[20:22])),
		}
	}
	return out, nil
}

func parseSampleHeaders(raw []byte) ([]SF2Sample, error) {
	const recSize = 46
	if len(raw) < recSize || len(raw)%recSize != 0 {
		return nil, fmt.Errorf("invalid shdr chunk size: %d", len(raw))
	}
	count := len(raw) / recSize
	// The last shdr record is the EOS sentinel.
	out := make([]SF2Sample, 0, count-1)
	for i := 0; i < count-1; i++ {
		rec := raw[i*recSize : (i+1)*recSize]
		out = append(out, SF2Sample{
			Name:            trimCString(rec[0:20]),
			Start:           binary.LittleEndian.Uint32(rec[20:24]),
			End:             binary.LittleEndian.Uint32(rec[24:28]),
			StartLoop:       binary.LittleEndian.Uint32(rec[28:32]),
			EndLoop:         binary.LittleEndian.Uint32(rec[32:36]),
			SampleRate:      binary.LittleEndian.Uint32(rec[36:40]),
			OriginalPitch:   rec[40],
			PitchCorrection: int8(rec[41]),
			SampleLink:      binary.LittleEndian.Uint16(rec[42:44]),
			SampleType:      binary.LittleEndian.Uint16(rec[44:46]),
		})
	}
	return out, nil
}

type genValues struct {
	keyLow, keyHigh int
	velLow, velHigh int
	vals            map[uint16]int
	hasTarget       bool
	targetIdx       int
	mods            []sf2Mod
}

func newGenValues() genValues {
	return genValues{
		keyLow:  0,
		keyHigh: 127,
		velLow:  0,
		velHigh: 127,
		vals:    make(map[uint16]int),
	}
}

func cloneGenValues(src genValues) genValues {
	cp := src
	cp.mods = slices.Clone(src.mods)
	cp.vals = make(map[uint16]int, len(src.vals))
	for k, v := range src.vals {
		cp.vals[k] = v
	}
	return cp
}

func applyBagGenerators(dst *genValues, gens []rawGenerator, targetOper uint16) {
	for _, g := range gens {
		switch g.oper {
		case genKeyRange:
			dst.keyLow, dst.keyHigh = g.rangeLoHi()
		case genVelRange:
			dst.velLow, dst.velHigh = g.rangeLoHi()
		case targetOper:
			dst.hasTarget = true
			dst.targetIdx = int(g.amount)
		case genSampleModes, genExclusiveClass:
			dst.vals[g.oper] = int(g.amount)
		default:
			dst.vals[g.oper] = g.asInt16()
		}
	}
}

func bagHasOper(gens []rawGenerator, oper uint16) bool {
	for _, g := range gens {
		if g.oper == oper {
			return true
		}
	}
	return false
}

func bagGenSlice(bags []rawBag, gens []rawGenerator, bagIdx int) ([]rawGenerator, error) {
	if bagIdx < 0 || bagIdx+1 >= len(bags) {
		return nil, fmt.Errorf("sf2 bag index %d out of range", bagIdx)
	}
	start := bags[bagIdx].genIdx
	end := bags[bagIdx+1].genIdx
	if start < 0 || end < start || end > len(gens) {
		return nil, fmt.Errorf("sf2 generator range [%d, %d) out of range", start, end)
	}
	return gens[start:end], nil
}

type resolvedInstZone struct {
	gens genValues
}

func resolvePresets(
	sf *SoundFont,
	phdrs []rawPresetHeader,
	pbags []rawBag,
	pgens []rawGenerator,
	pmods []sf2Mod,
	insts []rawInstrument,
	ibags []rawBag,
	igens []rawGenerator,
	imods []sf2Mod,
) error {
	// Pre-resolve instrument zones for every instrument (excluding terminal EOI).
	instZones := make([][]resolvedInstZone, max(0, len(insts)-1))
	for ii := 0; ii < len(insts)-1; ii++ {
		bStart := insts[ii].bagIdx
		bEnd := insts[ii+1].bagIdx
		if bStart < 0 || bEnd < bStart || bEnd > len(ibags)-1 {
			return fmt.Errorf("sf2 instrument %q bag range [%d, %d) invalid", insts[ii].name, bStart, bEnd)
		}
		if bStart == bEnd {
			continue
		}

		global := newGenValues()
		firstZone := bStart
		firstGens, err := bagGenSlice(ibags, igens, bStart)
		if err != nil {
			return err
		}
		if !bagHasOper(firstGens, genSampleID) {
			applyBagGenerators(&global, firstGens, genSampleID)
			global.mods = overlay(nil, bagMods(ibags, imods, bStart))
			firstZone++
		}

		for bi := firstZone; bi < bEnd; bi++ {
			zGens, err := bagGenSlice(ibags, igens, bi)
			if err != nil {
				return err
			}
			merged := cloneGenValues(global)
			applyBagGenerators(&merged, zGens, genSampleID)
			merged.mods = overlay(merged.mods, bagMods(ibags, imods, bi))
			if !merged.hasTarget {
				continue
			}
			instZones[ii] = append(instZones[ii], resolvedInstZone{gens: merged})
		}
	}

	// Resolve presets (excluding terminal EOP).
	sf.Presets = make([]SF2Preset, 0, max(0, len(phdrs)-1))
	for pi := 0; pi < len(phdrs)-1; pi++ {
		ph := phdrs[pi]
		bStart := ph.bagIdx
		bEnd := phdrs[pi+1].bagIdx
		if bStart < 0 || bEnd < bStart || bEnd > len(pbags)-1 {
			return fmt.Errorf("sf2 preset %q bag range [%d, %d) invalid", ph.name, bStart, bEnd)
		}

		preset := SF2Preset{
			Name:    ph.name,
			Bank:    ph.bank,
			Program: ph.program,
		}
		if bStart == bEnd {
			sf.Presets = append(sf.Presets, preset)
			continue
		}

		pGlobal := newGenValues()
		firstZone := bStart
		firstGens, err := bagGenSlice(pbags, pgens, bStart)
		if err != nil {
			return err
		}
		if !bagHasOper(firstGens, genInstrument) {
			applyBagGenerators(&pGlobal, firstGens, genInstrument)
			pGlobal.mods = overlay(nil, bagMods(pbags, pmods, bStart))
			firstZone++
		}

		for bi := firstZone; bi < bEnd; bi++ {
			zGens, err := bagGenSlice(pbags, pgens, bi)
			if err != nil {
				return err
			}
			pZone := cloneGenValues(pGlobal)
			applyBagGenerators(&pZone, zGens, genInstrument)
			pZone.mods = overlay(pZone.mods, bagMods(pbags, pmods, bi))
			if !pZone.hasTarget || pZone.targetIdx < 0 || pZone.targetIdx >= len(instZones) {
				continue
			}

			for _, iz := range instZones[pZone.targetIdx] {
				zone, ok := combineZone(sf, pZone, iz.gens)
				if ok {
					preset.Zones = append(preset.Zones, zone)
				}
			}
		}

		sf.Presets = append(sf.Presets, preset)
	}
	return nil
}

func combineZone(sf *SoundFont, pZone, iZone genValues) (SF2Zone, bool) {
	sampleIdx := iZone.targetIdx
	if sampleIdx < 0 || sampleIdx >= len(sf.Samples) {
		return SF2Zone{}, false
	}
	sample := sf.Samples[sampleIdx]
	if sample.SampleType&sf2SampleROM != 0 {
		return SF2Zone{}, false
	}

	keyLow := max(pZone.keyLow, iZone.keyLow)
	keyHigh := min(pZone.keyHigh, iZone.keyHigh)
	velLow := max(pZone.velLow, iZone.velLow)
	velHigh := min(pZone.velHigh, iZone.velHigh)
	if keyLow > keyHigh || velLow > velHigh {
		return SF2Zone{}, false
	}

	// Instrument zone provides absolute values; preset zone adds relative offsets.
	getAbs := func(op uint16, def int) int {
		if v, ok := iZone.vals[op]; ok {
			return v
		}
		return def
	}
	getCombined := func(op uint16, def int) int {
		v := getAbs(op, def)
		if delta, ok := pZone.vals[op]; ok {
			v += delta
		}
		return v
	}

	start := int(sample.Start) + getAbs(genStartAddrsOffset, 0) + getAbs(genStartAddrsCoarseOffset, 0)*32768
	end := int(sample.End) + getAbs(genEndAddrsOffset, 0) + getAbs(genEndAddrsCoarseOffset, 0)*32768
	startLoop := int(sample.StartLoop) + getAbs(genStartloopAddrsOffset, 0) + getAbs(genStartloopAddrsCoarseOffset, 0)*32768
	endLoop := int(sample.EndLoop) + getAbs(genEndloopAddrsOffset, 0) + getAbs(genEndloopAddrsCoarseOffset, 0)*32768

	poolLen := len(sf.SampleData)
	start = clampIntVal(start, 0, poolLen)
	end = clampIntVal(end, 0, poolLen)
	if end <= start {
		return SF2Zone{}, false
	}

	loopMode := SF2LoopMode(getAbs(genSampleModes, 0) & 0x3)
	if loopMode == SF2LoopContinuous || loopMode == SF2LoopUntilRelease {
		startLoop = clampIntVal(startLoop, start, end)
		endLoop = clampIntVal(endLoop, start, end)
		if endLoop <= startLoop {
			loopMode = SF2LoopNone
		}
	} else {
		loopMode = SF2LoopNone
	}

	rootKey := getAbs(genOverridingRootKey, -1)
	if rootKey < 0 || rootKey > 127 {
		if sample.OriginalPitch <= 127 {
			rootKey = int(sample.OriginalPitch)
		} else {
			rootKey = 60
		}
	}

	fcCents := clampFloatVal(float64(getCombined(genInitialFilterFc, 13500)), 1500, 13500)
	fcHz := 8.176 * math.Pow(2.0, fcCents/1200.0)
	qCB := clampFloatVal(float64(getCombined(genInitialFilterQ, 0)), 0, 960)
	panUnits := clampFloatVal(float64(getCombined(genPan, 0)), -500, 500)
	reverbUnits := clampFloatVal(float64(getCombined(genReverbEffectsSend, 0)), 0, 1000)
	chorusUnits := clampFloatVal(float64(getCombined(genChorusEffectsSend, 0)), 0, 1000)
	// FluidSynth, and the SoundFonts made for it, scale the attenuation
	// generator by 0.4, as E-mu's hardware did.
	attCB := clampFloatVal(float64(getCombined(genInitialAttenuation, 0)), 0, 1440) * 0.4
	sustainCB := clampFloatVal(float64(getCombined(genSustainVolEnv, 0)), 0, 1440)

	return SF2Zone{
		KeyLow:           keyLow,
		KeyHigh:          keyHigh,
		VelLow:           velLow,
		VelHigh:          velHigh,
		SampleIndex:      sampleIdx,
		Start:            start,
		End:              end,
		StartLoop:        startLoop,
		EndLoop:          endLoop,
		LoopMode:         loopMode,
		RootKey:          rootKey,
		CoarseTune:       getCombined(genCoarseTune, 0),
		FineTune:         getCombined(genFineTune, 0),
		ScaleTuning:      getCombined(genScaleTuning, 100),
		OverrideKey:      getAbs(genKeynum, -1),
		OverrideVelocity: getAbs(genVelocity, -1),
		ExclusiveClass:   getAbs(genExclusiveClass, 0),
		InitialFilterFc:  fcHz,
		FilterFcCents:    fcCents,
		InitialFilterQ:   qCB / 10.0,
		Pan:              panUnits / 500.0,
		ReverbSend:       reverbUnits / 1000.0,
		ChorusSend:       chorusUnits / 1000.0,
		AttenuationCB:    attCB,
		DelayVolEnvTC:    getCombined(genDelayVolEnv, -12000),
		AttackVolEnvTC:   getCombined(genAttackVolEnv, -12000),
		HoldVolEnvTC:     getCombined(genHoldVolEnv, -12000),
		DecayVolEnvTC:    getCombined(genDecayVolEnv, -12000),
		SustainVolEnvCB:  sustainCB,
		ReleaseVolEnvTC:  getCombined(genReleaseVolEnv, -12000),
		KeyToVolEnvHold:  getCombined(genKeynumToVolEnvHold, 0),
		KeyToVolEnvDecay: getCombined(genKeynumToVolEnvDecay, 0),

		DelayModEnvTC:    getCombined(genDelayModEnv, -12000),
		AttackModEnvTC:   getCombined(genAttackModEnv, -12000),
		HoldModEnvTC:     getCombined(genHoldModEnv, -12000),
		DecayModEnvTC:    getCombined(genDecayModEnv, -12000),
		ReleaseModEnvTC:  getCombined(genReleaseModEnv, -12000),
		SustainModEnv:    1 - clampFloatVal(float64(getCombined(genSustainModEnv, 0)), 0, 1000)/1000,
		KeyToModEnvHold:  getCombined(genKeynumToModEnvHold, 0),
		KeyToModEnvDecay: getCombined(genKeynumToModEnvDecay, 0),
		ModEnvToPitch:    clampIntVal(getCombined(genModEnvToPitch, 0), -12000, 12000),
		ModEnvToFilterFc: clampIntVal(getCombined(genModEnvToFilterFc, 0), -12000, 12000),
		DelayModLFOTC:    getCombined(genDelayModLFO, -12000),
		DelayVibLFOTC:    getCombined(genDelayVibLFO, -12000),
		FreqModLFO:       absCentsToHz(clampFloatVal(float64(getCombined(genFreqModLFO, 0)), -16000, 4500)),
		FreqVibLFO:       absCentsToHz(clampFloatVal(float64(getCombined(genFreqVibLFO, 0)), -16000, 4500)),
		ModLfoToPitch:    clampIntVal(getCombined(genModLfoToPitch, 0), -12000, 12000),
		ModLfoToFilterFc: clampIntVal(getCombined(genModLfoToFilterFc, 0), -12000, 12000),
		ModLfoToVolCB:    clampIntVal(getCombined(genModLfoToVolume, 0), -960, 960),
		VibLfoToPitch:    clampIntVal(getCombined(genVibLfoToPitch, 0), -12000, 12000),
		Mods:             overlay(defaultMods, iZone.mods),
		PresetMods:       pZone.mods,
	}, true
}

// timecentsToSeconds converts an SF2 timecents value to seconds.
func timecentsToSeconds(tc int) float64 {
	if tc <= -12000 {
		return 0
	}
	if tc > 8000 {
		tc = 8000
	}
	return math.Pow(2.0, float64(tc)/1200.0)
}

// centibelsToGain converts an attenuation in centibels (0.1 dB) into linear gain.
func centibelsToGain(cb float64) float64 {
	if cb <= 0 {
		return 1.0
	}
	if cb >= 1440 {
		return 0.0
	}
	return math.Pow(10.0, -cb/200.0)
}

func clampIntVal(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampFloatVal(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
