<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="../../.github/banner/zh-dark.webp">
    <img src="../../.github/banner/zh-light.webp" alt="NSGo Stage：用 Go 写视频、音乐与 3D 场景" width="100%">
  </picture>
</p>

<p align="center">
  <a href="../../README.md">English</a> |
  <strong>简体中文</strong>
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion"><img alt="Go 文档" src="https://pkg.go.dev/badge/github.com/nsgo-dev/nsgo-stage/motion.svg"></a>
  <a href="../../LICENSE"><img alt="许可证" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
</p>

<p align="center">
  <a href="https://nsgo.dev/zh/stage/"><img alt="官网" src="https://img.shields.io/badge/%E5%AE%98%E7%BD%91-nsgo.dev%2Fzh%2Fstage-0969da"></a>
  <a href="https://nsgo.dev/sponsors/"><img alt="赞助" src="https://img.shields.io/badge/%E8%B5%9E%E5%8A%A9-nsgo.dev-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  用 Go 和 <a href="https://github.com/nsgo-dev/nsgo">NSGo</a> 做视频和它的声音：视频按时间绘制每一帧，音乐按位置写下每一小节，都不开窗口渲染。
</p>

## 安装

NSGo Stage 还没有发布版本，它跟随 NSGo 及周边模块的 `main` 分支，所以也请从 `main` 获取：

```sh
go get github.com/nsgo-dev/nsgo-stage/motion@main github.com/nsgo-dev/nsgo-stage/audio@main
go get github.com/nsgo-dev/nsgo-stage/stage3d@main # 可选：通过 Kiln 无窗口渲染 3D 模型与场景
```

`motion` 通过 NSGo 的无窗口画布渲染视频，支持 macOS、Windows 和 Linux。它用 [nsgo-media](https://github.com/nsgo-dev/nsgo-media) 的 FFmpeg 库编码视频文件：`nsgo build` 会随应用附带这些库，开发时从 `NSGO_MEDIA_FFMPEG` 或 Homebrew（`brew install ffmpeg`）加载。`audio` 是纯 Go 实现，只有读取音频文件或写出 AAC、MP3 时才需要 FFmpeg。

## 视频

`motion.Timeline` 像剪辑软件那样组织视频：多条轨道，轨道上是按时间摆放的片段。片段可以播放 Go 绘制的画面、视频素材、图片、声音或另一条时间轴，能裁剪、变速、倒放，声音和衔接上一个片段的转场都跟着它走。时间轴可以渲染成视频、单张图片、图片序列、GIF 或预览窗口。`Scale` 是每点的像素数，所以这个 1920×1080 的视频在 960×540 点里绘制。

```go
package main

import (
	"context"
	"log"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo-stage/motion"
)

func main() {
	fade := motion.Transition{Duration: 500 * time.Millisecond, Present: motion.Fade()}
	film := motion.Timeline{
		Width: 1920, Height: 1080, FPS: 30, Scale: 2,
		Background: core.RGB(0x101418),
		Tracks: []motion.Track{{Clips: motion.InOrder(
			motion.Clip{Source: title("Hello"), Duration: 2 * time.Second},
			motion.Clip{Source: title("Goodbye"), Duration: 2 * time.Second, Enter: fade, Exit: fade},
		)}},
	}
	if err := motion.Images(context.Background(), film, "frames/%04d.png", motion.Options{}); err != nil {
		log.Fatal(err)
	}
}

func title(text string) motion.Draw {
	return func(d *core.Drawing, f motion.Frame) {
		y := 270 + 80*(1-float32(f.Spring(core.SpringConfig{Damping: 12})))
		d.SetTextAlign(core.TextAlignCenter).
			SetFillColor(core.RGB(0xffffff)).
			FillText(text, 480, y, core.Font{Size: 64})
	}
}
```

帧里可以显示按字、词或行做动画的文字、字幕、图形、噪声、运动模糊、背景模糊、液态玻璃、3D 变换，以及整体模糊、调色、发光、加遮罩和混合，或放在摄像机前不同深度的图层，详见[包文档](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion)。帧里不要读 `time.Now`，图片、字体和视频素材要在渲染前加载：一帧可能被绘制多次，每次都必须一样。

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

`audio.Render` 把乐曲渲染成 `Sound`，时间轴上的片段用 `motion.Sound` 播放它，`audio.Mix` 负责混合所有轨道上的声音。乐理、音效、无缝循环和合成器见[包文档](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/audio)。

## 制作自己的视频

编码 Agent 可以通过技能学习 NSGo Stage：`bunx skills add nsgo-dev/nsgo-stage`。在你的项目工作区里，把这样的提示词交给 Agent：

```text
用 NSGo Stage（github.com/nsgo-dev/nsgo-stage）作为工具，为当前工作区的项目（不是 NSGo Stage）制作一个宣传视频：5:7 竖版，30 秒左右，需要中文、英文两个版本。
- 先读这个项目。首页突出它是什么，中间展示它的主要功能，末尾展示它的官方网站。
- 配一段轻快的音乐，换场景的时机落在小节线上。
- 渲染整个视频前，先检查几张关键帧。
```

## 示例

在 `examples` 目录下，每个示例都渲染到 `dist/`：

- `go run ./hello`：一张标题卡，字母伴着渐强的和弦依次升起。
- `go run ./cut`：一段[剪辑](../../examples/cut/main.go)，同一个镜头先后以原速、慢动作、定格和倒放出现，画中画、字幕和音乐各占一条轨道。
- `go run ./layers`：逐渐对焦的标题、透过字母看到的波浪和被柔边揭开的卡片，每个都是一个[图层](../../examples/layers/main.go)。
- `go run ./grade`：一幅风景调成暖色胶片观感前后的对比，再转为夜晚，全靠图层的[调色](../../examples/grade/main.go)。
- `go run ./camera`：在海底缓慢推近，焦点从一条鱼移到水母，全靠[摄像机](../../examples/camera/main.go)和有深度的图层。
- `go run ./rain`：一首分[段落](../../examples/rain/main.go)写成的视频钢琴配乐。
- `go run ./lanterns`：一首钢琴、竖琴、大提琴和弦乐的[室内乐小品](../../examples/lanterns/main.go)，像演奏者一样按乐句起伏，在尾声渐慢。
- `go run ./heartbreak`：一首 D 小调四段式[失恋主题乐曲](../../examples/heartbreak/main.go)，由钢琴、大提琴、中提琴、小提琴和慢弦乐演奏，从稀疏独白推向全编制爆发后再渐慢消散。
- `go run ./kites`：一首[轻快跳跃的乐曲](../../examples/kites/main.go)，钢琴配一支小乐队，主题每回来一次乐队就多几件乐器，速度始终稳定。
- `go run ./neon`：一首[电子舞曲](../../examples/neon/main.go)，用 [`audio/synth` 的零件搭的合成器](../../examples/neon/synths.go)和舞曲鼓组演奏，从前奏、铺垫到两次落拍。
- `go run ./model3d`：用 `stage3d` 和 [Kiln](https://github.com/nsgo-dev/headless-kiln) 无窗口渲染的 3D 场景，以透明背景叠加在渐变和液态玻璃卡片之上。
- `go run ./launch`：NSGo Stage 的首发宣传片，[七个场景](../../examples/launch/scenes.go)配上八件乐器演奏的[配乐](../../examples/launch/music.go)，按 [NSGo 语言目录](../../examples/launch/locales)的每种语言各出一个文件。

## 开发

`go.work` 把 `motion`、`audio`、`stage3d` 和 `examples` 四个模块连在一起，所以在存储库根目录：

```sh
go build ./motion/... ./audio/... ./stage3d/... ./examples/...
go test ./motion/... ./audio/... ./stage3d/... ./examples/...
go vet ./motion/... ./audio/... ./stage3d/... ./examples/...
```

视频测试不开窗口渲染帧，需要 macOS、Windows 或 Linux。改代码前读 [ARCHITECTURE.md](../../ARCHITECTURE.md)，和 Agent 协作前读 [AGENTS.md](../../AGENTS.md)。

## 赞助

<a href="https://blacksmith.sh"><img src="../../.github/sponsors/blacksmith-powered-wob.png" alt="CI powered by Blacksmith" width="300"></a>

## 许可证

Apache License 2.0，见 [LICENSE](../../LICENSE)。内置音色库是 S. Christian Collins 的 GeneralUser GS，可免费用于任何音乐创作，无论个人还是商业，适用[它自己的许可证](../../audio/internal/gm/LICENSE.txt)。
