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
  <a href="https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion"><img alt="Go 文档" src="https://pkg.go.dev/badge/github.com/nsgo-dev/nsgo-stage/motion.svg"></a>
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

```sh
go get github.com/nsgo-dev/nsgo-stage/motion
go get github.com/nsgo-dev/nsgo-stage/audio
```

`motion` 通过 NSGo 的无窗口画布渲染视频，支持 macOS、Windows 和 Linux。它用 [nsgo-media](https://github.com/nsgo-dev/nsgo-media) 的 FFmpeg 库编码视频文件：`nsgo build` 会随应用附带这些库，开发时从 `NSGO_MEDIA_FFMPEG` 或 Homebrew（`brew install ffmpeg`）加载。`audio` 是纯 Go 实现，只有读取音频文件或写出 AAC、MP3 时才需要 FFmpeg。

## 视频

`motion.Composition` 按 `Frame` 绘制每一帧，再渲染成视频、图片序列、GIF、单帧或预览窗口。`Scale` 是每点的像素数，所以这个 1920×1080 的视频在 960×540 点里绘制。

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

场景之间可以加转场，帧里可以显示视频片段、字幕、图形、噪声和运动模糊，详见[包文档](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion)。帧里不要读 `time.Now`，图片、字体和视频片段要在渲染前加载：一帧可能被绘制多次，每次都必须一样。

## 音频

`audio.Composition` 按 `Bar` 把每一小节音乐写进 `Sheet`，由内置的 [GeneralUser GS](https://www.schristiancollins.com/generaluser) 乐器、SF2 文件或自己的合成器演奏。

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

`audio.Render` 把乐曲渲染成 `Sound`，视频把它作为 `Sound` 音轨；所有声音，包括音效和录音，都用 `audio` 写。乐理、音效、无缝循环和合成器见[包文档](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/audio)。

## 制作自己的视频

把下面的提示词交给 Agent，把方括号换成你的主题。它总结了 [examples/launch](examples/launch) 的写法。

```text
参照 examples/launch，用 NSGo Stage（github.com/nsgo-dev/nsgo-stage）做一个关于[主题]的[时长、尺寸]视频。
- 视频：一个 motion.Composition，它的 Draw 播放一个 motion.Series，场景之间用 Transition 连接。每个场景只按自己的 Frame 绘制，用 Interpolate 和 Spring 做动画，全片用同一套配色和字号。
- 音乐：一个 audio.Composition，由几个不同乐器的 audio.Track 演奏。选好速度让每次换场景都落在小节线上，和弦与旋律写成音名交给 audio/theory 解析，在 Compose 里按段落安排力度和鼓点。
- 合成：用 audio.Render 渲染音乐，用 Duration 和 FadeOut 裁到视频的长度，设为 Composition.Sound，再用 motion.Video 把 MP4 写到 dist/。
- 每一帧和每一小节都要确定：不读 time.Now，噪声和随机数用固定种子，图片和字体在渲染前加载。不变的绘制用 Frame.Picture 包起来。
- 渲染整个视频前，先用 motion.Still 检查关键帧。
```

## 示例

在 `examples` 目录下，每个示例都渲染到 `dist/`：

- `go run ./hello`：一张标题卡，下面有一个渐强的和弦。
- `go run ./rain`：一首分[段落](examples/rain/main.go)写成的视频钢琴配乐。
- `go run ./launch`：NSGo Stage 的首发宣传片，[六个场景](examples/launch/scenes.go)配上八件乐器演奏的[配乐](examples/launch/music.go)，按 [NSGo 语言目录](examples/launch/locales)的每种语言各出一个文件。

## 开发

`go.work` 把 `motion`、`audio` 和 `examples` 三个模块连在一起，所以在存储库根目录：

```sh
go build ./motion/... ./audio/... ./examples/...
go test ./motion/... ./audio/... ./examples/...
go vet ./motion/... ./audio/... ./examples/...
```

视频测试不开窗口渲染帧，需要 macOS、Windows 或 Linux。改代码前读 [ARCHITECTURE.md](ARCHITECTURE.md)，和 Agent 协作前读 [AGENTS.md](AGENTS.md)。

## 许可证

Apache License 2.0，见 [LICENSE](LICENSE)。内置音色库是 S. Christian Collins 的 GeneralUser GS，可免费用于任何音乐创作，无论个人还是商业，适用[它自己的许可证](audio/internal/gm/LICENSE.txt)。
