---
title: 示例
description: 运行并浏览 NSGo Stage 的八个示例程序，涵盖视频、配乐、合成器、无窗口 3D 和多语言成片。
group: 参考
order: 30
---

`examples/` 目录是独立的 Go 模块，通过存储库根目录的 `go.work` 与 `motion`、`audio`、`stage3d` 连接。在 `examples/` 目录下运行任意示例，默认输出到 `dist/`，也可传入自定义输出路径参数。

```sh
cd examples
go run ./hello
```

## 视频与 3D 示例

| 示例 | 命令 | 默认输出 | 展示内容 |
| --- | --- | --- | --- |
| `hello` | `go run ./hello [out.mp4]` | `dist/hello.mp4` | 最小 3 秒标题卡：用 `audio.Render` 和 `motion.Video` 渲染弹簧动效与渐强和弦。 |
| `model3d` | `go run ./model3d [out.mp4\|out.png]` | `dist/model3d.mp4` | 用 `stage3d` 和 Kiln 无窗口渲染透明背景 3D 场景，环绕叠加在 2D 渐变与液态玻璃卡片（`f.Glass`）上；传入 `.png` 路径可只出单帧静图。 |
| `launch` | `go run ./launch [outDir]` | `dist/launch-<lang>.mp4` | NSGo Stage 首发宣传片：七个场景在小节线上通过转场衔接、八件乐器配乐、内嵌循环过场动画的 `stage3d` 轨道雕塑，以及按 NSGo `locales` 目录生成的多语言版本。 |

## 音频与音乐示例

每个音频示例默认用纯 Go 写出 `.wav`，传入 `.m4a` 或 `.mp3` 扩展名路径时会通过 `nsgo-media` 编码：

| 示例 | 命令 | 默认输出 | 展示内容 |
| --- | --- | --- | --- |
| `rain` | `go run ./rain [out.wav]` | `dist/rain.wav` | 《After Rain》：分段编排的抒情独奏钢琴曲，拆分为左右手音轨并配合克制的 `Humanize`。 |
| `lanterns` | `go run ./lanterns [out.wav]` | `dist/lanterns.wav` | 《Lanterns》：钢琴、竖琴、大提琴和弦乐室内乐小品，使用四小节 `Phrasing`（弹性速度与强弱起伏）并在尾声渐慢。 |
| `heartbreak` | `go run ./heartbreak [out.wav]` | `dist/heartbreak.wav` | 《Ashes of Us》：D 小调四段式乐曲，由钢琴、大提琴、中提琴、小提琴和慢弦乐从稀疏独白推向全编制高潮后渐散。 |
| `kites` | `go run ./kites [out.wav]` | `dist/kites.wav` | 《Paper Kites》：轻快跳跃的乐曲，钢琴配钟琴、拨弦、长笛、弦乐与轻打击乐，保持稳定律动并在每次反复中丰富编制。 |
| `neon` | `go run ./neon [out.wav]` | `dist/neon.wav` | 《Neon》：124 BPM 电子舞曲，基于 `audio/synth` 自定义合成器（`SubBass`、`Supersaw`、`Pluck`、铺底）和 GeneralUser GS 舞曲鼓组（`Bank: 128, Program: 26`），包含前奏、铺垫与两次落拍。 |

## 在工作区中构建与测试

在存储库根目录运行：

```sh
go build ./motion/... ./audio/... ./stage3d/... ./examples/...
go test ./motion/... ./audio/... ./stage3d/... ./examples/...
go vet ./motion/... ./audio/... ./stage3d/... ./examples/...
```

视频测试不开窗口渲染帧，需要具备桌面图形库的 macOS、Windows 或 Linux 环境。
