---
title: 音频与音乐
description: 用纯 Go 编写确定性的音乐小节，支持 GeneralUser GS 乐器、audio/theory、audio/synth、母带响度与无缝循环。
group: 指南
order: 21
---

导入 `github.com/nsgo-dev/nsgo-stage/audio`，把每一小节音乐写进 `audio.Sheet`，再用纯 Go 渲染为 48 kHz 立体声 `*audio.Sound` 或音频文件。

## 定义音轨与小节

`audio.Composition` 声明速度、拍号、小节数、音轨、结尾模式与确定性的 `Compose` 函数：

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

`audio.Bar` 与 `motion.Frame` 对应，提供 `Index`、`Count`、`Beats`（当前小节的四分音符拍数）、`Progress()`、`Interpolate(in, out)`、`Sequence(from, count, fn)`、`Shift(from, count)`、`Loop(n)` 和 `Rand(seed)`。跨小节状态（如声部导进后的和弦）应在渲染前先算好。

## 在 Sheet 上写音符

拍位从当前小节起点起按四分音符计数，力度范围 `[0, 1]`：

| 方法 | 用途 |
| --- | --- |
| `s.Note(track, beat, length, pitch, velocity)` | 写入单个 MIDI 音符 |
| `s.Chord(track, beat, length, pitches, velocity)` | 同时写入多个音高 |
| `s.Melody(track, beat, steps...)` | 依次演奏 `audio.Tone(beats, pitches...)`、`audio.Rest(beats)` 或 `audio.Step{...}` 并返回结束拍位 |
| `s.Accompany(track, beat, length, chord, pattern)` | 生成伴奏（`Block`、`Alberti`、`Broken`、`Arpeggio`、`SustainedBass`），支持 `Pedal` |
| `s.Pedal(track, from, to)` | 在指定拍区间内踩下延音踏板 |
| `s.Play(track, snd, beat, opts)` | 通过音轨的混音与混响触发录制的 `*audio.Sound` 或音效 |
| `s.Tempo(beat, bpm)` | 从 `beat` 起改变速度 |

## 选择内置乐器或 SoundFont

`audio` 内置约 31 MB 的 GeneralUser GS 音色库（首次使用时解析一次），内置乐器开箱即演奏真实采样：

| 乐器组 | 内置 `audio.Instrument` 变量 |
| --- | --- |
| 键盘与音高打击乐 | `Piano`、`ElectricPiano`、`Celesta`、`Glockenspiel`、`MusicBox`、`Vibraphone`、`Marimba`、`Bell` |
| 弹拨与贝斯 | `Guitar`、`SteelGuitar`、`Harp`、`Pizzicato`、`UprightBass`、`Bass` |
| 弓弦乐器 | `Violin`、`Viola`、`Cello`、`Strings`、`SlowStrings` |
| 木管与铜管 | `Flute`、`Oboe`、`Clarinet`、`Trumpet`、`FrenchHorn` |
| 合唱与铺底 | `Choir`、`Humming`、`Pad` |
| 打击乐 | `Timpani`、`Drums`（Bank 128，Program 0） |

可用 `audio.Instrument{Program: p}` 或 `audio.Instrument{Bank: b, Program: p}` 选择其他任意 General MIDI 预设（例如 `Bank: 128, Program: 26` 为舞曲鼓组）。

`audio.Drums` 鼓组音高常量：`Kick`（36）、`SideStick`（37）、`Snare`（38）、`Clap`（39）、`ClosedHiHat`（42）、`LowTom`（45）、`OpenHiHat`（46）、`Crash`（49）、`HighTom`（50）、`Ride`（51）、`Tambourine`（54）、`Cowbell`（56）、`MuteTriangle`（80）、`Triangle`（81）、`Shaker`（82）、`BellTree`（84）。

如需使用自定义 SF2 音色库，在渲染前用 `audio.OpenSoundFont("path.sf2")` 或 `audio.SoundFontOf(embeddedBytes)` 加载，再赋给 `Composition.SoundFont`。

## 使用乐理与声部导进

导入 `github.com/nsgo-dev/nsgo-stage/audio/theory` 处理音阶、和弦、进行与声部导进（MIDI 音高，`60` = C4）：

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

- 音符：`Note("F#5")`、`ParseNote("Bb3")`、`FormatNote(60)`、`ClampMIDI`、`TransposeToRange`。
- 音阶：`ScaleMajor`、`ScaleNaturalMinor`、`ScaleHarmonicMinor`、`ScaleMelodicMinor`、`ScaleDorian`、`ScalePhrygian`、`ScaleLydian`、`ScaleMixolydian`、`ScaleLocrian`、`ScaleMajorPentatonic`、`ScaleMinorPentatonic`、`ScaleBlues`、`ScaleWholeTone`，配合 `Degree`、`DiatonicChord`、`Contains`、`Quantize` 和 `NotesInRange`。
- 和弦与进行：`ParseChord("F#m7", 3)`（支持 `"A/C#"` 等斜杠和弦）、`NewChord`、`Invert`、`OpenVoicing`、`BassNote`、`BuildProgression`（`ProgressionNames()`）和 `ParseRomanProgression`。

## 调整或构建合成器

导入 `github.com/nsgo-dev/nsgo-stage/audio/synth` 调整内置预设，或搭建自定义确定性合成器：

```go
warm := synth.Guitar
warm.Brightness = 0.3
track := &audio.Track{Instrument: audio.Instrument{Name: "warm", Synth: warm}}
```

- 内置预设：`GrandPiano`、`SoftPiano`、`Rhodes`、`Guitar`、`Strings`、`Flute`、`Marimba`、`Voices`、`WarmPad`。
- 基础元件：用 `Osc`、`Envelope`、`Filter`、`EQ`、`OnePole`、`Noise`、`Drift`、`Delay`、`String`、`Modes` 和 `synth.Stack` 实现 `synth.Synth`（或 `synth.Func`）。
- 所有随机性请取自 `note.Seed`，保持合成结果确定。

## 选择结尾模式与响度

在 `audio.Composition` 上选择一种结尾模式：

1. 按视频定长：设置 `Duration`（及可选 `FadeIn` / `FadeOut`），精确渲染该时长并淡出。
2. 无缝循环：设置 `Loop: true`，精确渲染 `Bars` 长度并把余音和混响折回叠加到开头，接缝无爆音。
3. 自然收尾：`Loop` 为 false 且 `Duration` 为零，渲染 `Bars` 加上延音与 `Tail`（`0` 默认 `2.5s`）。

母带阶段按 BS.1770 测量综合响度，将混音调至 `Composition.Loudness`（`0` 默认 `-16` LUFS；配旁白可用 `-20`），并把真峰值限制在 `-1 dBTP` 以下。请用 `Track.Volume` 平衡各轨比例，而非调整整体响度。

## 导出音频或与视频同步

| 任务 | 函数 |
| --- | --- |
| 渲染给视频 | `sound, err := audio.Render(ctx, comp)`，放进片段播放：`motion.Clip{Source: motion.Sound(sound)}` |
| 写出音频文件 | `audio.Audio(ctx, comp, "dist/song.wav", audio.Options{Bits: 16})`（纯 Go `.wav`；`.m4a`/`.aac`/`.mp3` 走 `nsgo-media`） |
| 写出已渲染的音频 | `audio.WriteSound(ctx, sound, path, opts)` |
| 按时间混合多段声音 | `audio.Mix(length, audio.Part{Sound: voice, At: 2 * time.Second, Duration: 5 * time.Second}, ...)`，时间轴就是这样混合片段的 |
| 加载音效或录音 | `audio.OpenSound(path)`（需 FFmpeg）或 `audio.SoundOf(samples, rate, channels)` |
| 绘制音画联动画面 | 在 `motion.Draw` 中读取 `sound.Waveform(f.Time(), window, n)` 和 `sound.Spectrum(f.Time(), n)` |
