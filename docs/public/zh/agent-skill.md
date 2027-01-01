---
title: 编码 Agent 技能
description: 让编码 Agent 学会用 NSGo Stage 制作视频、静态画面和配乐。
group: 指南
order: 23
---

安装 NSGo Stage 技能，让编码 Agent 掌握它的 API、确定性规则与创作流程：

```sh
bunx skills add nsgo-dev/nsgo-stage
```

技能位于 `skills/stage/`，包含 `SKILL.md` 及覆盖 `motion`、`audio`、`audio/theory`、`audio/synth`、`stage3d` 和常见配方的参考文档。

## 给编码 Agent 的提示词

打开你自己项目的工作区，将下面的提示词交给编码 Agent：

```text
用 NSGo Stage（github.com/nsgo-dev/nsgo-stage）作为工具，为当前工作区的项目（不是 NSGo Stage）制作一个宣传视频：5:7 竖版，30 秒左右，需要中文、英文两个版本。
- 先读这个项目。首页突出它是什么，中间展示它的主要功能，末尾展示它的官方网站。
- 配一段轻快的音乐，换场景的时机落在小节线上。
- 渲染整个视频前，先检查几张关键帧。
```

若只需单张静态画面（海报、OG 分享卡、横幅或幻灯片），请让 Agent 用 `motion.Image` 渲染单帧图片，跳过完整视频与配乐。

## 遵循创作流程

技能引导 Agent 按五个步骤推进：

1. 先锁定规格：画面比例、像素尺寸、`Scale: 2`、`FPS`、速度与小节数、配色、字体和语言。
2. 用整数个小节作为片段的 `Duration`（如 4/4 拍 120 BPM 时每小节 2 秒），让剪辑点落在小节线上；转场始终以剪辑点为中心。
3. 跑 `motion.Video` 前，先看 `motion.ContactSheet` 拼图和 `motion.Check` 的检查结果，并用 `motion.Image` 逐帧核对。
4. 用 `f.Picture` 缓存不变的卡片、阴影、图标和文字块，只光栅化一次并走 GPU 合成。
5. 用 `audio.Render` 渲染一次配乐，并在所有语言版本间复用同一份 `*audio.Sound`。

## 查看已安装模块的源码

NSGo Stage 跟随 NSGo 及周边模块的 `main` 分支。核对 API 细节时，先获取它最新的 `main`，再直接查看本地模块目录：

```sh
go get github.com/nsgo-dev/nsgo-stage/motion@main github.com/nsgo-dev/nsgo-stage/audio@main
go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo-stage/motion
go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo-stage/audio
```
