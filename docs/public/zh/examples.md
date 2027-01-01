---
title: 示例
description: 运行并浏览 NSGo Stage 的十二个示例程序，涵盖剪辑、图层特效、调色、运镜、配乐、合成器、无窗口 3D 和多语言成片。
group: 参考
order: 30
---

在 `examples/` 目录下运行任意示例；默认写出到 `dist/`，也可传入自定义输出路径参数：

```sh
cd examples
go run ./hello
```

## 运行视频与 3D 示例

| 示例 | 命令 | 默认输出 | 展示内容 |
| --- | --- | --- | --- |
| `hello` | `go run ./hello [out.mp4]` | `dist/hello.mp4` | 3 秒标题卡：字母以弹簧动效依次升起（`motion.SplitText`），伴随渐强和弦 |
| `cut` | `go run ./cut [out.mp4 [素材]]` | `dist/cut.mp4` | 同一个镜头剪成原速、慢动作、定格和倒放，声音始终跟随；画中画、字幕和音乐各占一条轨道。给出视频文件时改为剪辑它 |
| `layers` | `go run ./layers [out.mp4]` | `dist/layers.mp4` | 三个 `f.Layer` 片段：逐渐对焦并发光的标题、透过单词显示的波浪，以及在滤色光线下被柔边揭开的卡片 |
| `grade` | `go run ./grade [out.mp4]` | `dist/grade.mp4` | 同一幅风景在 `motion.Grade` 调色（含 LUT、暗角与颗粒）前后的对比，再用 `motion.InterpolateGrade` 转为夜晚 |
| `camera` | `go run ./camera [out.mp4]` | `dist/camera.mp4` | 由不同深度的图层（`f.Space`）组成的海底场景：在倾斜的海床上缓慢推近并产生视差，焦点从一条鱼移到水母和标题。有硬件 GPU 才能快速渲染 |
| `model3d` | `go run ./model3d [out.mp4\|out.png]` | `dist/model3d.mp4` | 用 `stage3d` 渲染透明背景 Kiln 3D 场景，叠加在 2D 渐变与液态玻璃卡片（`f.Glass`）上；`.png` 仅出单帧静图 |
| `launch` | `go run ./launch [outDir]` | `dist/launch-<lang>.mp4` | 七场景首发宣传片：小节线转场、八乐器配乐、内嵌 `stage3d` 过场动画及 NSGo `locales` 多语言目录 |

## 运行音频与音乐示例

音频示例默认用纯 Go 写出 `.wav`，传入 `.m4a` 或 `.mp3` 扩展名时通过 `nsgo-media` 编码：

| 示例 | 命令 | 默认输出 | 展示内容 |
| --- | --- | --- | --- |
| `rain` | `go run ./rain [out.wav]` | `dist/rain.wav` | 《After Rain》：分段独奏钢琴曲，拆分左右手音轨并配合克制的 `Humanize` |
| `lanterns` | `go run ./lanterns [out.wav]` | `dist/lanterns.wav` | 《Lanterns》：钢琴、竖琴、大提琴与弦乐，四小节 `Phrasing` 并在尾声渐慢 |
| `heartbreak` | `go run ./heartbreak [out.wav]` | `dist/heartbreak.wav` | 《Ashes of Us》：D 小调四段式乐曲，由钢琴、大提琴、中提琴、小提琴与慢弦乐演奏 |
| `kites` | `go run ./kites [out.wav]` | `dist/kites.wav` | 《Paper Kites》：轻快乐队小品，包含钢琴、钟琴、拨弦、长笛、弦乐与轻打击乐 |
| `neon` | `go run ./neon [out.wav]` | `dist/neon.wav` | 《Neon》：124 BPM 电子舞曲，使用自定义 `audio/synth` 音色与 GeneralUser GS 舞曲鼓组（`Bank: 128, Program: 26`） |

## 构建与测试工作区

`go.work` 连接 `motion`、`audio`、`stage3d` 和 `examples`。在存储库根目录运行：

```sh
go build ./motion/... ./audio/... ./stage3d/... ./examples/...
go test ./motion/... ./audio/... ./stage3d/... ./examples/...
go vet ./motion/... ./audio/... ./stage3d/... ./examples/...
```

视频测试不开窗口渲染帧，需要具备桌面图形库的 macOS、Windows 或 Linux 环境。
