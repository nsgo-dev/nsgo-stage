---
title: 简介
description: NSGo Stage 能渲染什么、三个 Go 模块如何分工，以及从哪里开始。
order: 1
---

NSGo Stage 用 Go 和 [NSGo](https://nsgo.dev/zh/) 渲染程序化视频、静态画面以及配套音乐，全程不开窗口。视频按时间把每一帧画进 `core.Drawing`，音乐按位置把每一小节写进 `Sheet`。

```go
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
```

## 选择模块

NSGo Stage 拆分为三个 Go 模块，程序只链接实际用到的部分：

| 模块 | 导入路径 | 用途 |
| --- | --- | --- |
| 视频与动效 | `github.com/nsgo-dev/nsgo-stage/motion` | 无窗口 2D/GPU 视频、静态画面、GIF、转场、特效、字幕与预览 |
| 音频与音乐 | `github.com/nsgo-dev/nsgo-stage/audio` | 纯 Go 乐谱渲染、内置 GeneralUser GS 乐器、`audio/theory`、`audio/synth` 与母带处理 |
| 无窗口 3D | `github.com/nsgo-dev/nsgo-stage/stage3d` | 可选模块，通过 [Kiln](https://github.com/nsgo-dev/kiln-app) 无窗口渲染 3D 场景、程序化资产、模型与过场动画 |

所有声音都归 `audio` 管理：音乐、音效和录音写在 `audio.Track` 上，渲染为单个 `*audio.Sound` 后交给 `motion.Composition.Sound`。`motion` 导入 `audio`，反之则不会。

## 核心原则

- **帧和小节完全确定。** 每一帧只依赖它的 `motion.Frame`，每一小节只依赖它的 `audio.Bar`。不要在 `Draw` 或 `Compose` 里读取 `time.Now`、全局随机数或加载文件。
- **纯 Go 音频。** `audio` 用纯 Go 渲染 WAV 和内存中的 `*audio.Sound`，不需要 cgo；只有在解码音频文件或编码 AAC、MP3 时才需要 FFmpeg。
- **同一份代码出静帧也出视频。** 同一个 `motion.Composition` 可以渲染单张 PNG/JPEG 画面、关键帧静图、GIF、图片序列、视频文件，或在 NSGo 的 `Player` 窗口里实时预览。

## 从哪里开始

1. [快速开始](getting-started.md)：安装模块、配置 FFmpeg，渲染第一个带配乐的视频。
2. [视频与动效](video.md)：`Composition`、`Frame` 时间辅助函数、场景与转场、特效、着色器、字幕和输出格式。
3. [音频与音乐](audio.md)：音轨、GeneralUser GS 内置乐器、`audio/theory`、`audio/synth`、母带响度与无缝循环。
4. [无窗口 3D](stage3d.md)：把 Kiln 3D 场景、模型和过场动画叠加到 2D 动效中。
5. [编码 Agent 技能](agent-skill.md)：用 `bunx skills add nsgo-dev/nsgo-stage` 让编码 Agent 掌握 NSGo Stage。
6. [示例](examples.md)：运行并参考存储库中的八个示例程序。

完整的导出类型和函数见 Go 参考文档：[motion](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion)、[audio](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/audio) 和 [stage3d](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/stage3d)。
