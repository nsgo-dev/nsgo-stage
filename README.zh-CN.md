<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/banner/zh-dark.webp">
    <img src=".github/banner/zh-light.webp" alt="NSGo Stage：用 Go 写视频，也写它的音乐" width="100%">
  </picture>
</p>

<p align="center">
  <a href="README.md">English</a> |
  <strong>简体中文</strong>
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage"><img alt="Go 文档" src="https://pkg.go.dev/badge/github.com/nsgo-dev/nsgo-stage.svg"></a>
  <a href="LICENSE"><img alt="许可证" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

<p align="center">
  <a href="https://github.com/oneo-me"><img alt="GitHub" src="https://img.shields.io/badge/GitHub-oneo--me-181717?logo=github&logoColor=white"></a>
  <a href="https://oneo.me"><img alt="博客" src="https://img.shields.io/badge/%E5%8D%9A%E5%AE%A2-oneo.me-0969da"></a>
  <a href="https://x.com/oneo666"><img alt="X" src="https://img.shields.io/badge/X-%40oneo666-000000?logo=x&logoColor=white"></a>
  <a href="https://github.com/sponsors/oneo-me"><img alt="GitHub 赞助" src="https://img.shields.io/badge/GitHub%20%E8%B5%9E%E5%8A%A9-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  用 Go 和 <a href="https://github.com/nsgo-dev/nsgo">NSGo</a> 做视频和它的声音：视频按时间绘制每一帧，音乐按位置写下每一小节，都不开窗口渲染。
</p>

## 安装

存储库包含两个 Go 模块：做视频的 `motion` 和做音乐与声音的 `audio`，各自单独安装。

```sh
go get github.com/nsgo-dev/nsgo-stage/motion
go get github.com/nsgo-dev/nsgo-stage/audio
```

渲染视频需要 NSGo 的无窗口画布播放器：macOS、Windows 或 Linux。视频文件通过 [nsgo-media](https://github.com/nsgo-dev/nsgo-media) 的 FFmpeg 库编码，`nsgo build` 会把它们随应用一起打包；开发时从 `NSGO_MEDIA_FFMPEG` 或 Homebrew（`brew install ffmpeg`）加载 FFmpeg 9。音频用纯 Go 渲染，只有读取音频文件或写 AAC、MP3 时才需要 FFmpeg。

## 视频

`Composition` 就是视频：以像素计的尺寸、`FPS`、以 `Frames` 计的长度，以及把一帧画进 `core.Drawing` 的 `Draw`。`Scale` 是每点的像素数，所以 scale 为 2 的 1920×1080 视频在 960×540 点里绘制。

```go
package main

import (
	"context"
	"log"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo-stage/motion"
)

func main() {
	comp := motion.Composition{
		Width: 1920, Height: 1080, FPS: 30, Frames: 90, Scale: 2,
		Background: core.RGB(0x101418),
		Draw: func(d *core.Drawing, f motion.Frame) {
			d.SetAlpha(float32(f.Interpolate([]float64{0, 20}, []float64{0, 1})))
			y := 270 + 80*(1-float32(f.Spring(core.SpringConfig{Damping: 12})))
			d.SetTextAlign(core.TextAlignCenter).
				SetFillColor(core.RGB(0xffffff)).
				FillText("Hello", 480, y, core.Font{Size: 64})
		},
	}
	if err := motion.Images(context.Background(), comp, "frames/%04d.png", motion.Options{}); err != nil {
		log.Fatal(err)
	}
}
```

- `Frame` 带着帧的 `Index`、`Time` 和 `Progress`。`Interpolate`、`InterpolateColor` 和 `Spring` 由它驱动动画，`Sequence`、`Shift` 和 `Loop` 让片段有自己的时间。
- `Video` 写出 H.264、HEVC、ProRes、ProRes 4444 或 VP9 编码的 MP4、MOV 或 WebM。`Images` 写出 PNG 或 JPEG 序列，`Still` 返回单帧，`Frames` 把每一帧交给你自己的编码器。
- `GIF` 写出带调色板、可循环的 GIF，不需要 FFmpeg。
- `Options.Progress` 报告已耗时间和预计的剩余时间；`ProgressBar` 在终端里把渲染进度画成一行进度条，在日志里每 100 毫秒最多输出一行。
- `Composition.Sound` 是视频的音轨，类型为 `audio.Sound`：音乐、音效和录音等一切声音都用 `audio` 编写。`Sound.Waveform` 和 `Sound.Spectrum` 按帧的 `Time` 取出波形和频谱来绘制。
- `Series` 把多个场景依次播放，相邻场景在 `Transition` 期间重叠：`Fade`、`Slide`、`Wipe`、`Zoom`、`ClockWipe` 或自定义的 `Presentation`，由 `LinearTiming` 或 `SpringTiming` 控制时间。它的 `Frames` 和 `Draw` 可直接填进 `Composition`。
- `Frame.Clip` 画出 `OpenClip` 打开的视频文件在这一帧的画面；它的声音由 `audio.OpenSound` 读出，交给 `Sheet` 播放。
- 文字由平台的文字引擎测量、对齐和换行，和在 NSGo 画布里一样：`FillTextBox` 按宽度给段落换行。`RegisterFont` 在渲染前加入字体文件里的字体族。
- `RectPath`、`CirclePath`、`EllipsePath`、`TrianglePath`、`PolygonPath`、`StarPath` 和 `PiePath` 生成可带圆角的形状，返回可以填充或描边的 `core.Path`。
- NSGo 的 `Path.Trim` 用来做描线动画，`PointAt` 和 `TangentAt` 用来沿路径移动；`InterpolatePath` 让一条路径变形成另一条。
- `NewNoise` 根据种子生成 2D、3D 和 4D 单纯形噪声，`Random` 和 `Frame.Rand` 给出带种子的随机数，保证帧可以复现。
- `ParseSRT` 和 `ParseVTT` 把字幕文件读成 `Caption`，语音转文字工具给出的逐词时间也是 `Caption`。
- `PagesByCount`、`PagesByDuration` 和 `PagesByWidth` 把词分成页，`CaptionAt`、`PageAt` 和 `Page.WordAt` 找出某帧时间正在显示的字幕、页和词，比如要高亮的词。
- `MotionBlur` 像相机快门那样把每帧的多个采样取平均。
- `Frame.Picture` 把不变的内容（比如背景、带阴影的卡片）只光栅化一次，在它移动、缩放、淡入淡出或着色时放到 GPU 上合成，渲染因此快很多倍。
- `NewPlayer` 在 NSGo 窗口里预览合成。

一帧显示的一切都从它的 `Frame` 画出：不要读 `time.Now`，图片、字体和视频片段在渲染前加载好。同一帧可能被画多次，每次结果必须相同。

## 音频

一首音乐，即 audio 的 `Composition`，写法和视频一样：`Tempo`、`Meter`、以 `Bars` 计的长度、演奏它的 `Tracks`，以及根据 `Bar` 把一小节写进 `Sheet` 的 `Compose`。

```go
package main

import (
	"context"
	"log"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
)

func main() {
	key, _ := theory.NewScale("A", theory.ScaleNaturalMinor)
	piano := &audio.Track{Instrument: audio.Piano, Reverb: 0.4}
	song := audio.Composition{
		Tempo: 80, Bars: 8, Loop: true,
		Tracks: []*audio.Track{piano},
		Compose: func(s *audio.Sheet, b audio.Bar) {
			chord := key.DiatonicChord([]int{0, 5, 2, 6}[b.Index%4], 3, false)
			s.Accompany(piano, 0, b.Beats, chord, audio.Pattern{Style: audio.Broken, Pedal: true})
			r := b.Rand(1)
			s.Melody(piano, 0, audio.Tone(1.5, key.Degree(2+r.IntN(5), 5)), audio.Tone(2.5, key.Degree(r.IntN(5), 5)))
		},
	}
	if err := audio.Audio(context.Background(), song, "dist/song.wav", audio.Options{}); err != nil {
		log.Fatal(err)
	}
}
```

- `Bar` 带着小节的 `Index` 和 `Progress`；`Interpolate` 塑造跨小节的力度变化，`Sequence`、`Shift` 和 `Loop` 让段落有自己的小节，`Rand` 给出带种子的随机数。
- `Sheet` 写入 `Note`、`Chord`、由 `Tone` 和 `Rest` 组成的 `Melody`、`Pedal`、`Tempo` 变化，以及 `Accompany`：把和弦弹成 `Block`、`Alberti`、`Broken`、`Arpeggio` 或 `SustainedBass` 钢琴伴奏。
- `theory` 提供音名、音阶和调式、和弦记号、罗马数字和预设和弦进行，以及和弦的声部进行。
- `Track` 设置乐器、音量、声像、混响和 `Humanize`。
- 乐器播放内置通用 MIDI 音色库 [GeneralUser GS](https://www.schristiancollins.com/generaluser)（S. Christian Collins 制作）里录制的采样：每个通用 MIDI 音色，如 `Piano`、`Strings`、`Flute`、`Harp`，以及带 `Kick`、`Snare` 等鼓件的 `Drums` 鼓组。
- `Composition.SoundFont` 改用 `OpenSoundFont` 加载的自己的 SF2 文件。
- `synth` 包改用合成的乐器：可以改字段的真实乐器模型、用来叠加乐器的 `Stack`，以及用来搭出自己的 `Instrument.Synth` 的振荡器、包络、滤波器、噪声、弦和共振器。
- `Loop` 为游戏渲染无缝循环，超出结尾的余音绕回开头；`Duration` 为视频裁出精确时长，`FadeIn`、`FadeOut` 和 `Tail` 塑造首尾。
- `Sheet.Play` 从某一拍起在音轨上播放 `Sound`：用 `SoundOf` 生成的音效，或由 `OpenSound` 读出的音频文件、视频的声音。
- `Render` 把整首曲子返回为 `Sound`，`motion.Composition` 可直接把它当作音轨；`Audio` 和 `WriteSound` 写出 WAV，或通过 nsgo-media 写出 AAC 或 MP3。

就像一帧只取决于它的 `Frame`，一小节只取决于它的 `Bar`，所以同一首曲子每次听起来都一样。

## 示例

在 `examples` 目录下，每个示例都渲染到 `dist/`：

- `go run ./hello`：一张标题卡，下面有一个渐强的和弦。
- `go run ./rain`：一首分[段落](examples/rain/main.go)写成的视频钢琴配乐。
- `go run ./launch`：NSGo Stage 的首发宣传片，竖版的[六个场景](examples/launch/scenes.go)，配上八件乐器演奏的[配乐](examples/launch/music.go)，按 [NSGo 语言目录](examples/launch/locales)的每种语言各出一个文件。

## 开发

`go.work` 把 `motion`、`audio` 和 `examples` 三个模块连在一起，所以在存储库根目录：

```sh
go build ./motion/... ./audio/... ./examples/...
go test ./motion/... ./audio/... ./examples/...
go vet ./motion/... ./audio/... ./examples/...
```

视频测试不开窗口渲染帧，需要 macOS、Windows 或 Linux。改代码前读 [ARCHITECTURE.md](ARCHITECTURE.md)，和 Agent 协作前读 [AGENTS.md](AGENTS.md)。

## 许可证

Apache License 2.0，见 [LICENSE](LICENSE)。内置音色库 GeneralUser GS 可免费用于任何音乐创作，无论个人还是商业，适用[它自己的许可证](audio/internal/gm/LICENSE.txt)。
