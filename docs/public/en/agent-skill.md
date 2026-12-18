---
title: Coding agent skill
description: Teach coding agents how to create videos, static screens, and music with NSGo Stage.
group: Guides
order: 23
---

NSGo Stage ships an agent skill in `skills/stage/` so coding agents learn its APIs, determinism rules, creative workflow, and production patterns without guessing.

## Install the skill

```sh
bunx skills add nsgo-dev/nsgo-stage
```

The skill includes `SKILL.md` and three reference guides (`video.md`, `audio.md`, `recipes.md`) covering `motion`, `audio`, `audio/theory`, `audio/synth`, `stage3d`, and common layout and arrangement patterns.

## Prompt an agent

Open your own project's workspace and give your coding agent a prompt like this:

```text
Use NSGo Stage (github.com/nsgo-dev/nsgo-stage) as the tool to make a promotional video for the project in this workspace, not for NSGo Stage: 5:7 portrait, about 30 seconds, in English and Chinese.
- Read this project first. Open on a cover that highlights what it is, show its main features in the middle, and end on its site.
- Write a light, upbeat soundtrack whose scene changes fall on its bar lines.
- Check a few key frames before rendering the whole video.
```

For a standalone static screen (poster, OG card, banner, or slide), tell the agent to render a single image with `motion.Image` instead of a full video and soundtrack.

## Recommended workflow

The skill guides agents through a repeatable five-step workflow:

1. **Lock the spec first:** aspect ratio, pixel dimensions, `Scale: 2`, `FPS` (`30` or `60`), tempo and bar count, palette, fonts, and languages.
2. **Align scene transitions to bar lines:** pick a tempo whose bar duration divides cleanly into frames (for example, 120 BPM in 4/4 = 2.0 s = 60 frames at 30 FPS) and size `motion.Series` scenes so each transition midpoint lands on a bar line.
3. **Check key frames before full renders:** export 4–8 representative frames with `motion.Image` (`motion.Options{From: frame}`) or `motion.Still` and inspect layout, text wrapping, contrast, and margins before running `motion.Video`.
4. **Cache static elements with `f.Picture`:** wrap unchanging cards, shadows, pills, icons, and text blocks so they rasterize once and composite fast on the GPU.
5. **Reuse one `*audio.Sound` across languages:** render the soundtrack once with `audio.Render`, then render each localized `motion.Composition` with the same `Sound`.

## Inspect the installed modules

Because NSGo Stage is evolving, agents are instructed to pin the latest version and inspect the actual module source when checking details:

```sh
go get github.com/nsgo-dev/nsgo-stage/motion@latest
go get github.com/nsgo-dev/nsgo-stage/audio@latest
go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo-stage/motion
go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo-stage/audio
```
