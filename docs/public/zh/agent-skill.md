---
title: 编码 Agent 技能
description: 让编码 Agent 学会用 NSGo Stage 制作视频、静态画面和配乐。
group: 指南
order: 23
---

NSGo Stage 在 `skills/stage/` 中随库附带了 Agent 技能，让编码 Agent 直接掌握它的 API、确定性约束、创作流程和常见模式，而无需凭空猜测。

## 安装技能

```sh
bunx skills add nsgo-dev/nsgo-stage
```

技能包含 `SKILL.md` 与三份参考文档（`video.md`、`audio.md`、`recipes.md`），覆盖 `motion`、`audio`、`audio/theory`、`audio/synth`、`stage3d` 以及常见排版和编曲技巧。

## 给 Agent 的提示词

打开你自己项目的工作区，把这样的提示词交给编码 Agent：

```text
用 NSGo Stage（github.com/nsgo-dev/nsgo-stage）作为工具，为当前工作区的项目（不是 NSGo Stage）制作一个宣传视频：5:7 竖版，30 秒左右，需要中文、英文两个版本。
- 先读这个项目。首页突出它是什么，中间展示它的主要功能，末尾展示它的官方网站。
- 配一段轻快的音乐，换场景的时机落在小节线上。
- 渲染整个视频前，先检查几张关键帧。
```

如果只需要单张静态画面（海报、OG 分享卡片、横幅或幻灯片），直接让 Agent 用 `motion.Image` 渲染单帧图片，跳过完整视频与配乐即可。

## 推荐创作流程

技能引导 Agent 按五个可复用的步骤推进：

1. **先锁定规格：** 画面比例、像素尺寸、`Scale: 2`、`FPS`（`30` 或 `60`）、速度与小节数、配色、字体和语言。
2. **让场景转场对齐小节线：** 选择单小节时长能整除帧数的速度（例如 4/4 拍 120 BPM = 2.0 秒 = 30 FPS 下的 60 帧），安排 `motion.Series` 各场景长度，使每个转场的中点落在小节线上。
3. **整片渲染前先查关键帧：** 用 `motion.Image`（`motion.Options{From: frame}`）或 `motion.Still` 导出 4–8 张代表帧，目视检查排版、换行、对比度和边距后再跑 `motion.Video`。
4. **用 `f.Picture` 缓存静态元素：** 把不变的卡片、阴影、标签、图标和文字块包进 `f.Picture`，只光栅化一次并走 GPU 合成。
5. **多语言共享同一份 `*audio.Sound`：** 用 `audio.Render` 渲染一次配乐，再让每个语言的 `motion.Composition` 复用同一份 `Sound`。

## 查看已安装模块的源码

NSGo Stage 仍在快速演进，技能会指导 Agent 固定最新版本并在核对细节时直接查看已安装的模块源码：

```sh
go get github.com/nsgo-dev/nsgo-stage/motion@latest
go get github.com/nsgo-dev/nsgo-stage/audio@latest
go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo-stage/motion
go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo-stage/audio
```
