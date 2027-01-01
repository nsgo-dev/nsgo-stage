---
title: 简介
description: NSGo Stage 能渲染什么、三个 Go 模块如何分工，以及从哪里开始。
order: 1
---

NSGo Stage 用 Go 和 [NSGo](https://nsgo.dev/zh/) 渲染视频、静态画面和音乐，全程不开窗口。视频由时间轴上的片段剪辑而成，片段按时间把每一帧画进 `core.Drawing`，音乐按位置把每一小节写进 `Sheet`：

```go
title := motion.Draw(func(d *core.Drawing, f motion.Frame) {
	d.SetAlpha(float32(f.Interpolate([]float64{0, 20}, []float64{0, 1})))
	y := 270 + 80*(1-float32(f.Spring(core.SpringConfig{Damping: 12})))
	d.SetTextAlign(core.TextAlignCenter).
		SetFillColor(core.RGB(0xffffff)).
		FillText("Hello", 480, y, core.Font{Size: 64})
})
film := motion.Timeline{
	Width: 1920, Height: 1080, FPS: 30, Scale: 2,
	Background: core.RGB(0x101418),
	Tracks: []motion.Track{
		{Clips: []motion.Clip{{Source: title, Duration: 3 * time.Second}}},
		{Clips: []motion.Clip{{Source: motion.Sound(music), Duration: 3 * time.Second}}},
	},
}
```

## 选择模块

NSGo Stage 提供三个 Go 模块，程序只链接实际导入的部分：

| 模块 | 导入路径 | 用途 |
| --- | --- | --- |
| 视频与动效 | `github.com/nsgo-dev/nsgo-stage/motion` | 无窗口 2D/GPU 视频、静态画面、GIF、转场、特效、字幕与预览 |
| 音频与音乐 | `github.com/nsgo-dev/nsgo-stage/audio` | 纯 Go 乐谱、内置 GeneralUser GS 乐器、`audio/theory`、`audio/synth` 与母带处理 |
| 无窗口 3D | `github.com/nsgo-dev/nsgo-stage/stage3d` | 可选模块，通过 [Kiln](https://github.com/nsgo-dev/headless-kiln) 无窗口渲染 3D 场景、程序化资产、模型与过场动画 |

所有声音都归 `audio` 管理。音乐在那里渲染，录音在那里加载，都得到 `*audio.Sound`，再放进时间轴的片段播放；时间轴会把它们和视频素材的声音混在一起。

## 核心原则

- 保持每一帧与每一小节完全确定：时间和随机数只能来自 `motion.Frame` 或 `audio.Bar`，不要读 `time.Now` 或全局 `rand`。
- 在渲染开始前加载字体、图片、视频素材、音频文件、SoundFont 和 3D 场景。
- WAV 与 `*audio.Sound` 全程纯 Go 渲染且无需 cgo；只有编码视频、解码视频素材或写出 AAC/MP3 时才需要 FFmpeg。
- 同一份 `motion.Timeline` 可同时用于单张 PNG/JPEG 画面、图片序列、GIF、视频文件和 NSGo `Player` 实时预览。

## 从哪里开始

1. [快速开始](getting-started.md)：安装模块、配置 FFmpeg，并渲染第一个带配乐的视频。
2. [视频与动效](video.md)：绘制确定性帧、使用弹簧与转场，并导出视频或图片。
3. [音频与音乐](audio.md)：编写音轨、使用内置乐器或 `audio/synth`，以及母带处理与无缝循环。
4. [无窗口 3D](stage3d.md)：把 Kiln 3D 场景、模型和过场动画叠加到 2D 动效之上。
5. [编码 Agent 技能](agent-skill.md)：通过 `bunx skills add nsgo-dev/nsgo-stage` 让编码 Agent 掌握 NSGo Stage。
6. [示例](examples.md)：运行存储库中的十二个示例程序。

所有导出类型和函数见 Go 参考文档：[motion](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/motion)、[audio](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/audio) 和 [stage3d](https://pkg.go.dev/github.com/nsgo-dev/nsgo-stage/stage3d)。
