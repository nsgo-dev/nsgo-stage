---
title: 快速开始
description: 安装 NSGo Stage 模块、配置 FFmpeg，并渲染第一个带配乐的视频。
group: 入门
order: 10
---

在你的 Go 模块里安装需要的包：

```sh
go get github.com/nsgo-dev/nsgo-stage/motion
go get github.com/nsgo-dev/nsgo-stage/audio
go get github.com/nsgo-dev/nsgo-stage/stage3d # 可选：通过 Kiln 无窗口渲染 3D
```

## 平台与 FFmpeg 要求

- **视频光栅化（`motion`）** 使用 NSGo 的无窗口画布播放器，支持具备桌面图形库的 macOS、Windows 和 Linux。
- **视频与压缩音频编码** 使用 [nsgo-media](https://github.com/nsgo-dev/nsgo-media) 加载的 FFmpeg 动态库。调用 `motion.Video`（`.mp4`、`.mov`、`.webm`）、`motion.OpenClip`、`audio.OpenSound` 以及写出 `.m4a`/`.aac`/`.mp3` 时需要它们。
- **无需 FFmpeg** 即可使用纯 Go WAV（`audio.Audio` 输出 `.wav`）、`audio.Render`、单张 PNG/JPEG 画面（`motion.Image`）、图片序列（`motion.Images`）、内存静帧（`motion.Still`）以及动图 GIF（`motion.GIF`）。

构建 NSGo 应用时，`nsgo build` 会自动打包 FFmpeg 库。开发阶段或运行独立 Go 程序时：

- **macOS：** 通过 Homebrew 安装 FFmpeg（`brew install ffmpeg`），`nsgo-media` 会自动定位 Homebrew 的库。
- **任意平台 / 自定义路径：** 将 `NSGO_MEDIA_FFMPEG` 指向存放 FFmpeg 动态库的目录。

```sh
export NSGO_MEDIA_FFMPEG=/path/to/ffmpeg/lib
```

## 渲染第一个带配乐的视频

下面的程序先用 `audio` 写一段 120 BPM 的四小节钢琴进行（8 秒），再用 `motion` 渲染带配乐的 30 FPS 竖版 MP4：

```go
package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/audio/theory"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

func main() {
	ctx := context.Background()

	// 1. 编曲并渲染音频（4/4 拍 120 BPM = 每小节 2 秒，4 小节 = 8 秒）。
	key, _ := theory.NewScale("D", theory.ScaleMajor)
	piano := &audio.Track{
		Name:       "piano",
		Instrument: audio.Piano,
		Reverb:     0.35,
		Humanize:   audio.Humanize{Timing: 0.012, Velocity: 0.04, Lead: 0.02},
	}
	chords := theory.VoiceLeadProgression([]theory.Chord{
		key.DiatonicChord(0, 3, false),
		key.DiatonicChord(4, 3, false),
		key.DiatonicChord(5, 3, true),
		key.DiatonicChord(3, 3, true),
	}, theory.Note("D3"), theory.Note("A4"))

	sound, err := audio.Render(ctx, audio.Composition{
		Tempo:    120,
		Bars:     4,
		Duration: 8 * time.Second,
		FadeOut:  800 * time.Millisecond,
		Tracks:   []*audio.Track{piano},
		Seed:     1,
		Phrasing: audio.Phrasing{Rubato: 0.04, Swell: 0.1},
		Compose: func(s *audio.Sheet, b audio.Bar) {
			s.Accompany(piano, 0, b.Beats, chords[b.Index%len(chords)], audio.Pattern{
				Style:    audio.Broken,
				Velocity: 0.65,
				Pedal:    true,
			})
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	// 2. 编排并渲染视频（30 FPS * 8 秒 = 240 帧）。
	comp := motion.Composition{
		Width:      1080,
		Height:     1512,
		FPS:        30,
		Frames:     240,
		Scale:      2, // 在 540x756 点坐标系中绘制
		Background: core.RGB(0x101418),
		MotionBlur: motion.MotionBlur{Samples: 2},
		Sound:      sound,
		Draw: func(d *core.Drawing, f motion.Frame) {
			w, h := float32(f.Size.Width), float32(f.Size.Height)
			s := float32(f.Spring(core.SpringConfig{Damping: 12}))
			d.SetAlpha(min(s, 1)).
				SetTextAlign(core.TextAlignCenter).
				SetFillColor(core.RGB(0xffffff)).
				FillText("Hello Stage", w/2, h/2+40*(1-s), core.Font{Size: 56, Weight: core.FontWeightBold})
		},
	}

	if err := os.MkdirAll("dist", 0o755); err != nil {
		log.Fatal(err)
	}
	if err := motion.Video(ctx, comp, "dist/out.mp4", motion.Options{
		Progress: motion.ProgressBar(os.Stdout),
	}); err != nil {
		log.Fatal(err)
	}
}
```

运行程序：

```sh
go run .
```

`Width` 和 `Height` 是输出像素尺寸，`Scale` 是每点对应的像素数（`0` 表示 `1`）。设置 `Width: 1080, Height: 1512, Scale: 2` 后，所有绘制坐标都使用 `f.Size`（`540×756` 点）。

## 渲染单张静态画面或关键帧

想渲染海报、封面、分享卡片，或在不依赖 FFmpeg 的情况下抽查视频单帧，直接调用 `motion.Image`：

```go
comp := motion.Composition{
	Width:      1200,
	Height:     630,
	Scale:      2, // 在 600x315 点坐标系中绘制
	Background: core.RGB(0x101418),
	Draw: func(d *core.Drawing, f motion.Frame) {
		w, h := float32(f.Size.Width), float32(f.Size.Height)
		d.SetTextAlign(core.TextAlignCenter).
			SetFillColor(core.RGB(0xffffff)).
			FillText("NSGo Stage", w/2, h/2, core.Font{Size: 48, Weight: core.FontWeightBold})
	},
}
if err := motion.Image(context.Background(), comp, "dist/card.png", motion.Options{}); err != nil {
	log.Fatal(err)
}
```

- `motion.Image` 会把零值 `Composition.Frames` 当作 `1`，按文件扩展名选择 PNG 或 JPEG，自动创建父目录并原子写入。
- 传入 `motion.Options{From: frameIndex}` 可以导出多帧视频里的任意一帧，在完整编码前快速检查排版。

## 下一步

- 在[视频与动效](video.md)里了解完整的 `motion` API。
- 在[音频与音乐](audio.md)里了解乐器、乐理和合成器。
- 在[无窗口 3D](stage3d.md)里叠加 Kiln 3D 资产。
