---
title: 快速开始
description: 安装 NSGo Stage 模块、配置 FFmpeg，并渲染第一个带配乐的视频。
group: 入门
order: 10
---

在你的 Go 项目里添加需要的模块。NSGo Stage 还没有发布版本，它跟随 NSGo 及周边模块的 `main` 分支，所以也请从 `main` 获取：

```sh
go get github.com/nsgo-dev/nsgo-stage/motion@main github.com/nsgo-dev/nsgo-stage/audio@main
go get github.com/nsgo-dev/nsgo-stage/stage3d@main # 可选：通过 Kiln 无窗口渲染 3D
```

## 检查平台与 FFmpeg 要求

视频光栅化使用 NSGo 的无窗口画布播放器，支持具备桌面图形库的 macOS、Windows 和 Linux。帧在 GPU 上合成；没有 GPU 或显存不足时改用软件合成，每帧可能需要数秒；`motion.ProgressBar` 和 `motion.Progress.Software` 会统计这些帧。仅在视频与压缩音频场景下通过 [nsgo-media](https://github.com/nsgo-dev/nsgo-media) 加载 FFmpeg 动态库：

| 输出或输入 | 是否需要 FFmpeg |
| --- | --- |
| `motion.Image`、`motion.Images`、`motion.Still`、`motion.GIF` | 否 |
| `audio.Render`、`audio.Audio`（`.wav`） | 否 |
| `motion.Video`（`.mp4`、`.mov`、`.webm`）、`motion.OpenFootage` | 是 |
| `audio.OpenSound`、`audio.Audio`（`.m4a`、`.aac`、`.mp3`） | 是 |

在 NSGo 应用中，`nsgo build` 会自动打包 FFmpeg。开发阶段运行独立 Go 程序时：

- 在 macOS 上运行 `brew install ffmpeg`，`nsgo-media` 会自动定位 Homebrew 的库。
- 在任意平台或自定义路径下，将 `NSGO_MEDIA_FFMPEG` 指向存放 FFmpeg 动态库的目录：

```sh
export NSGO_MEDIA_FFMPEG=/path/to/ffmpeg/lib
```

## 渲染带配乐的视频

先用 `audio` 编写一段 120 BPM 的四小节钢琴进行（8 秒），再用 `motion` 渲染带该配乐的 30 FPS 竖版 MP4：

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

	// 2. 剪辑并渲染视频：一段绘制和它的配乐。
	film := motion.Timeline{
		Width:      1080,
		Height:     1512,
		FPS:        30,
		Duration:   8 * time.Second,
		Scale:      2, // 在 540x756 点坐标系中绘制
		Background: core.RGB(0x101418),
		MotionBlur: motion.MotionBlur{Samples: 2},
		Tracks: []motion.Track{
			{Clips: []motion.Clip{{Source: motion.Draw(title)}}},
			{Clips: []motion.Clip{{Source: motion.Sound(sound)}}},
		},
	}

	if err := os.MkdirAll("dist", 0o755); err != nil {
		log.Fatal(err)
	}
	if err := motion.Video(ctx, film, "dist/out.mp4", motion.Options{
		Progress: motion.ProgressBar(os.Stdout),
	}); err != nil {
		log.Fatal(err)
	}
}

func title(d *core.Drawing, f motion.Frame) {
	w, h := float32(f.Size.Width), float32(f.Size.Height)
	s := float32(f.Spring(core.SpringConfig{Damping: 12}))
	d.SetAlpha(min(s, 1)).
		SetTextAlign(core.TextAlignCenter).
		SetFillColor(core.RGB(0xffffff)).
		FillText("Hello Stage", w/2, h/2+40*(1-s), core.Font{Size: 56, Weight: core.FontWeightBold})
}
```

在模块根目录运行：

```sh
go run .
```

`Width` 和 `Height` 是输出像素尺寸，`Scale` 是每点像素数（`0` 表示 `1`）。设置 `Scale: 2` 后，所有绘制坐标使用 `f.Size`（`540×756` 点）。

## 渲染静态画面或关键帧

调用 `motion.Image` 可在不依赖 FFmpeg 的情况下导出海报、封面、分享卡片或视频单帧：

```go
film := motion.Timeline{
	Width:      1200,
	Height:     630,
	Scale:      2, // 在 600x315 点坐标系中绘制
	Background: core.RGB(0x101418),
	Tracks: []motion.Track{{Clips: []motion.Clip{{Source: motion.Draw(func(d *core.Drawing, f motion.Frame) {
		w, h := float32(f.Size.Width), float32(f.Size.Height)
		d.SetTextAlign(core.TextAlignCenter).
			SetFillColor(core.RGB(0xffffff)).
			FillText("NSGo Stage", w/2, h/2, core.Font{Size: 48, Weight: core.FontWeightBold})
	})}}}},
}
if err := motion.Image(context.Background(), film, "dist/card.png", motion.Options{}); err != nil {
	log.Fatal(err)
}
```

- `motion.Image` 为没有长度的时间轴渲染一帧，按扩展名选择 PNG 或 JPEG，自动创建父目录并原子写入。
- 设置 `motion.Options{From: frameIndex}` 可在整片编码前抽查多帧视频的任意一帧。

## 下一步

- 在[视频与动效](video.md)中了解 `motion` API。
- 在[音频与音乐](audio.md)中了解乐器、乐理和合成器。
- 在[无窗口 3D](stage3d.md)中合成 3D 场景。
