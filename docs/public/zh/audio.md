---
title: 音频与音乐
description: 用纯 Go 编写确定性的音乐小节，支持 GeneralUser GS 乐器、audio/theory、audio/synth、母带响度与无缝循环。
group: 指南
order: 21
---

`audio` 包（`github.com/nsgo-dev/nsgo-stage/audio`）根据 `audio.Bar` 把每一小节音乐写进 `audio.Sheet`，再用纯 Go 引擎渲染为 48 kHz 立体声 `*audio.Sound` 或音频文件。

## Composition、音轨与小节

`audio.Composition` 定义速度、拍号、小节数、音轨、结尾模式以及确定性的 `Compose` 函数：

```go
piano := &audio.Track{
	Name:       "piano",
	Instrument: audio.Piano,
	Volume:     0.85, // 0 表示按 1 播放
	Pan:        0.08, // -1 最左到 +1 最右
	Reverb:     0.35, // 0 到 1 厅堂混响发送量
	Humanize:   audio.Humanize{Timing: 0.012, Length: 0.01, Velocity: 0.04, Roll: 0.02, Accent: 0.05, Lead: 0.02},
}

comp := audio.Composition{
	Tempo:    120,
	Meter:    audio.Meter{Beats: 4, Unit: 4}, // 零值为 4/4
	Bars:     16,
	Tracks:   []*audio.Track{piano},
	Duration: 32 * time.Second,
	FadeOut:  1500 * time.Millisecond,
	Loudness: -16, // 综合响度 LUFS（0 => -16；人声旁白下可用 -20）
	Phrasing: audio.Phrasing{Bars: 4, Rubato: 0.04, Swell: 0.1},
	Seed:     11,
	Compose: func(s *audio.Sheet, b audio.Bar) {
		// 仅根据 b 和预先算好的数据写下当前小节的音符。
	},
}
```

`Bar` 与 `motion.Frame` 对应，提供 `Index`、`Count`、`Beats`（当前小节的四分音符拍数）、`Progress()`、`Interpolate(in, out)`、`Sequence(from, count, fn)`、`Shift(from, count)`、`Loop(n)` 和 `Rand(seed)`。跨小节的状态（如声部导进后的和弦进行）应在渲染前先算好。

## 编写乐谱（Sheet）

`audio.Sheet` 上所有拍位都以当前小节起点为 0、以四分音符为单位计数，力度范围 `[0, 1]`：

- `s.Note(track, beat, length, pitch, velocity)`：写入单个 MIDI 音符。
- `s.Chord(track, beat, length, pitches, velocity)`：同时写入多个音高。
- `s.Melody(track, beat, steps...)`：依次演奏 `audio.Tone(beats, pitches...)`、`audio.Rest(beats)` 或 `audio.Step{Pitches, Beats, Velocity, Gate}`，并返回结束拍位。
- `s.Accompany(track, beat, length, chord, audio.Pattern{...})`：按伴奏织体生成伴奏，支持 `Style`（`Block`、`Alberti`、`Broken`、`Arpeggio` 配合 `Direction` `Up`/`Down`/`UpDown`/`DownUp` 与 `Octaves`，以及 `SustainedBass`）、`Step`、`Velocity`、`Gate`、`BassOctave` 和 `Pedal`。
- `s.Pedal(track, from, to)`：在指定拍区间内踩下延音踏板。
- `s.Play(track, snd, beat, audio.PlayOptions{Volume, Start, End, Rate})`：在音轨上触发录制的 `*audio.Sound` 或音效，同样经过音轨的音量、声像、混响与母带。
- `s.Tempo(beat, bpm)`：从 `beat` 起改变速度。

## 内置乐器与自定义 SoundFont

`audio` 内置约 31 MB 的 GeneralUser GS 音色库（首次使用时解析一次），内置乐器开箱即演奏真实采样：

| 乐器组 | 内置 `audio.Instrument` 变量 |
| --- | --- |
| 键盘与音高打击乐 | `Piano`、`ElectricPiano`、`Celesta`、`Glockenspiel`、`MusicBox`、`Vibraphone`、`Marimba`、`Bell` |
| 弹拨与贝斯 | `Guitar`、`SteelGuitar`、`Harp`、`Pizzicato`、`UprightBass`、`Bass` |
| 弓弦乐器 | `Violin`、`Viola`、`Cello`、`Strings`、`SlowStrings` |
| 木管与铜管 | `Flute`、`Oboe`、`Clarinet`、`Trumpet`、`FrenchHorn` |
| 合唱与铺底 | `Choir`、`Humming`、`Pad` |
| 打击乐 | `Timpani`、`Drums`（Bank 128，Program 0） |

其他任意 General MIDI 音色库和程序号都可直接指定，例如 `audio.Instrument{Program: 68}` 或 `audio.Instrument{Bank: 128, Program: 26}`（舞曲鼓组）。

`audio.Drums` 鼓组音高常量：`Kick`（36）、`SideStick`（37）、`Snare`（38）、`Clap`（39）、`ClosedHiHat`（42）、`LowTom`（45）、`OpenHiHat`（46）、`Crash`（49）、`HighTom`（50）、`Ride`（51）、`Tambourine`（54）、`Cowbell`（56）、`MuteTriangle`（80）、`Triangle`（81）、`Shaker`（82）、`BellTree`（84）。

如需使用自定义 SF2 音色库，在渲染前调用 `audio.OpenSoundFont("path.sf2")` 或 `audio.SoundFontOf(embeddedBytes)` 加载一次，再赋值给 `Composition.SoundFont`。

## 乐理（`audio/theory`）

导入 `github.com/nsgo-dev/nsgo-stage/audio/theory` 使用音阶、和弦、进行与声部导进（MIDI 音高，`60` = 中央 C / C4）：

```go
key, _ := theory.NewScale("D", theory.ScaleMajor)
chords := []theory.Chord{
	key.DiatonicChord(0, 3, false),
	key.DiatonicChord(4, 3, false),
	key.DiatonicChord(5, 3, true),
	key.DiatonicChord(3, 3, true),
}
// 在渲染前预先计算平滑的声部导进。
voiced := theory.VoiceLeadProgression(chords, theory.Note("D3"), theory.Note("A4"))
```

- **音符：** `theory.Note("F#5")`、`theory.ParseNote("Bb3")`、`theory.FormatNote(60)`、`theory.ClampMIDI`、`theory.TransposeToRange`。
- **音阶：** `ScaleMajor`、`ScaleNaturalMinor`、`ScaleHarmonicMinor`、`ScaleMelodicMinor`、`ScaleDorian`、`ScalePhrygian`、`ScaleLydian`、`ScaleMixolydian`、`ScaleLocrian`、`ScaleMajorPentatonic`、`ScaleMinorPentatonic`、`ScaleBlues`、`ScaleWholeTone`，配合 `Degree`、`DiatonicChord`、`Contains`、`Quantize` 和 `NotesInRange`。
- **和弦与进行：** `ParseChord("F#m7", 3)`（支持 `"A/C#"` 等斜杠和弦）、`NewChord`、`Invert`、`OpenVoicing`、`BassNote`、`BuildProgression`（`ProgressionNames()` 列出内置进行）和 `ParseRomanProgression`。

## 合成器（`audio/synth`）

导入 `github.com/nsgo-dev/nsgo-stage/audio/synth` 调整内置物理建模预设，或搭建自己的确定性合成器：

```go
warm := synth.Guitar
warm.Brightness = 0.3
track := &audio.Track{Instrument: audio.Instrument{Name: "warm", Synth: warm}}
```

- **内置预设：** `synth.GrandPiano`、`synth.SoftPiano`、`synth.Rhodes`、`synth.Guitar`、`synth.Strings`、`synth.Flute`、`synth.Marimba`、`synth.Voices`、`synth.WarmPad`。
- **基础元件：** 用 `Osc`、`Envelope`、`Filter`（`LowPass`、`HighPass`、`BandPass`、`Peak`、`LowShelf`、`HighShelf`）、`EQ`、`OnePole`、`Noise`、`Drift`、`Delay`、`String`、`Modes` 实现 `synth.Synth`（或 `synth.Func`），并用 `synth.Stack` 叠层。所有随机性请来自 `note.Seed` 以保持确定性。

## 结尾模式、无缝循环与母带

在 `audio.Composition` 上选择一种结尾模式：

1. **按视频时长定长：** 设置 `Duration`（及可选的 `FadeIn` / `FadeOut`），渲染到精确时长并平滑淡出。
2. **无缝循环：** 设置 `Loop: true`。精确渲染 `Bars` 的长度，再把超出末尾的余音和混响折回叠加到开头，接缝处无爆音。
3. **自然收尾：** `Loop` 为 false 且 `Duration` 为零。渲染 `Bars` 加上延音与 `Tail`（`0` 默认为 `2.5s`）。

母带阶段会按 BS.1770 测量综合响度，把整首混音调整到 `Composition.Loudness`（`0` 默认 `-16` LUFS；配旁白时可用 `-20`），并用前瞻限幅器把真峰值压在 `-1 dBTP` 以下。请用 `Track.Volume` 平衡各音轨相对比例，而不是用它改变整曲响度。

## 音效、导出与视频联动

- **渲染到内存：** `sound, err := audio.Render(ctx, comp)` 返回 `*audio.Sound`，直接传给 `motion.Composition.Sound`。
- **导出为文件：** `audio.Audio(ctx, comp, "dist/song.wav", audio.Options{Bits: 16})` 纯 Go 写出 16/24 位 WAV，或通过 `nsgo-media` 写出 `.m4a`/`.aac`/`.mp3`（`Options.Bitrate`）。已渲染的 `*audio.Sound` 可用 `audio.WriteSound` 写出。
- **音效与录音：** 用 `audio.OpenSound(path)`（需 FFmpeg）解码音频或视频里的声音，或用 `audio.SoundOf(samples, rate, channels)` 包装原始 PCM，再用 `s.Play` 在任意音轨上触发。
- **音画联动：** 在 `motion.Composition.Draw` 中可安全地从内存读取 `sound.Waveform(f.Time(), window, n)` 和 `sound.Spectrum(f.Time(), n)`。
