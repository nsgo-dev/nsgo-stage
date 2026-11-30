<h1 align="center">NSGo Motion</h1>

<p align="center">
  <a href="README.md">English</a> |
  <strong>简体中文</strong>
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/oneo-me/nsgo-motion"><img alt="Go 文档" src="https://pkg.go.dev/badge/github.com/oneo-me/nsgo-motion.svg"></a>
  <a href="LICENSE"><img alt="许可证" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

<p align="center">
  <a href="https://github.com/oneo-me"><img alt="GitHub" src="https://img.shields.io/badge/GitHub-oneo--me-181717?logo=github&logoColor=white"></a>
  <a href="https://oneo.me"><img alt="博客" src="https://img.shields.io/badge/%E5%8D%9A%E5%AE%A2-oneo.me-0969da"></a>
  <a href="https://x.com/oneo666"><img alt="X" src="https://img.shields.io/badge/X-%40oneo666-000000?logo=x&logoColor=white"></a>
  <a href="https://github.com/sponsors/oneo-me"><img alt="GitHub 赞助" src="https://img.shields.io/badge/GitHub%20%E8%B5%9E%E5%8A%A9-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  用 Go 和 <a href="https://github.com/nsgo-dev/nsgo">NSGo</a> 做视频：合成的每一帧按它的时间绘制，不开窗口渲染，再编码成视频或图片序列。
</p>

## 安装

```sh
go get github.com/oneo-me/nsgo-motion
```

渲染需要 NSGo 的无窗口画布播放器：macOS、Windows 或 Linux。视频文件通过 [nsgo-media](https://github.com/nsgo-dev/nsgo-media) 的 FFmpeg 库编码，`nsgo build` 会把它们随应用一起打包；开发时从 `NSGO_MEDIA_FFMPEG` 或 Homebrew（`brew install ffmpeg`）加载 FFmpeg 9。

## 使用

`Composition` 就是视频：以像素计的尺寸、`FPS`、以 `Frames` 计的长度，以及把一帧画进 `core.Drawing` 的 `Draw`。`Scale` 是每点的像素数，所以 scale 为 2 的 1920×1080 视频在 960×540 点里绘制。

```go
package main

import (
	"context"
	"log"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/oneo-me/nsgo-motion"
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
- `GIF` 写出带调色板、可循环的 GIF，不需要 FFmpeg。`Audio` 把混好的音轨单独写成 WAV，或通过 nsgo-media 写成 AAC 或 MP3。
- `Options.Progress` 报告已耗时间和预计的剩余时间；`ProgressBar` 在终端里把渲染进度画成一行进度条，在日志里每 100 毫秒最多输出一行。
- `Frame.Audio` 在一帧里播放来自 `OpenSound` 或 `SoundOf` 的声音，各个声音混进视频的音轨。
- `AudioOptions` 可以裁剪声音、设置播放速率，并用 `VolumeAt` 让音量随帧变化；`Sound.Waveform` 和 `Sound.Spectrum` 给出某一帧附近的波形和频谱，用来做可视化。
- `Series` 把多个场景依次播放，相邻场景在 `Transition` 期间重叠：`Fade`、`Slide`、`Wipe`、`Zoom`、`ClockWipe` 或自定义的 `Presentation`，由 `LinearTiming` 或 `SpringTiming` 控制时间。它的 `Frames` 和 `Draw` 可直接填进 `Composition`。
- `Frame.Clip` 画出 `OpenClip` 打开的视频文件在这一帧的画面，并播放它的声音。
- 文字由平台的文字引擎测量、对齐和换行，和在 NSGo 画布里一样：`FillTextBox` 按宽度给段落换行。`RegisterFont` 在渲染前加入字体文件里的字体族。
- `RectPath`、`CirclePath`、`EllipsePath`、`TrianglePath`、`PolygonPath`、`StarPath` 和 `PiePath` 生成可带圆角的形状，返回可以填充或描边的 `core.Path`。NSGo 的 `Path.Trim` 用来做描线动画，`PointAt` 和 `TangentAt` 用来沿路径移动；`InterpolatePath` 让一条路径变形成另一条。
- `NewNoise` 根据种子生成 2D、3D 和 4D 单纯形噪声，`Random` 和 `Frame.Rand` 给出带种子的随机数，保证帧可以复现。
- `ParseSRT` 和 `ParseVTT` 把字幕文件读成 `Caption`，语音转文字工具给出的逐词时间也是 `Caption`。`PagesByCount`、`PagesByDuration` 和 `PagesByWidth` 把词分成页，`CaptionAt`、`PageAt` 和 `Page.WordAt` 找出某帧时间正在显示的字幕、页和词，比如要高亮的词。
- `MotionBlur` 像相机快门那样把每帧的多个采样取平均。
- `NewPlayer` 在 NSGo 窗口里预览合成。

一帧显示的一切都从它的 `Frame` 画出：不要读 `time.Now`，图片、字体和视频片段在渲染前加载好。同一帧可能被画多次，每次结果必须相同。

`go run ./examples/hello` 把一张带声音的标题卡渲染到 `dist/hello.mp4`，`go run ./examples/showcase` 用转场把[三个场景](examples/showcase/main.go)连成 `dist/showcase.mp4`。`go run ./examples/reel` 渲染一段三十秒的短片，带声波环和自带的配乐。`go tool nsgo dev examples/hello` 在每次改动后重新渲染一个示例。

## 开发

```sh
go build ./...
go test ./...
go vet ./...
```

测试不开窗口渲染帧，需要 macOS、Windows 或 Linux。改代码前读 [ARCHITECTURE.md](ARCHITECTURE.md)，和 Agent 协作前读 [AGENTS.md](AGENTS.md)。

## 许可证

Apache License 2.0，见 [LICENSE](LICENSE)。
