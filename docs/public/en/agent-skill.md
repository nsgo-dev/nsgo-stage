---
title: Coding agent skill
description: Teach coding agents how to create videos, static screens, and music with NSGo Stage.
group: Guides
order: 23
---

Install the NSGo Stage skill so coding agents learn its APIs, determinism rules, and creative workflow:

```sh
bunx skills add nsgo-dev/nsgo-stage
```

The skill lives in `skills/stage/` and bundles `SKILL.md` with references for `motion`, `audio`, `audio/theory`, `audio/synth`, `stage3d`, and production recipes.

## Prompt a coding agent

Open your own project's workspace and give your coding agent a prompt like this:

```text
Use NSGo Stage (github.com/nsgo-dev/nsgo-stage) as the tool to make a promotional video for the project in this workspace, not for NSGo Stage: 5:7 portrait, about 30 seconds, in English and Chinese.
- Read this project first. Open on a cover that highlights what it is, show its main features in the middle, and end on its site.
- Write a light, upbeat soundtrack whose scene changes fall on its bar lines.
- Check a few key frames before rendering the whole video.
```

For a single static screen (poster, OG card, banner, or slide), ask the agent to render one image with `motion.Image` instead of a full video and soundtrack.

## Follow the creative workflow

The skill guides agents through five steps:

1. Lock the spec first: aspect ratio, pixel size, `Scale: 2`, `FPS`, tempo and bar count, palette, fonts, and languages.
2. Cut clips on bar lines by giving them whole bars as their `Duration` (such as 2 seconds a bar at 120 BPM in 4/4); transitions stay centered on the cuts.
3. Look over a `motion.ContactSheet` and what `motion.Check` finds, frame by frame with `motion.Image`, before running `motion.Video`.
4. Cache unchanging cards, shadows, icons, and text blocks with `f.Picture` so they rasterize once and composite on the GPU.
5. Render the soundtrack once with `audio.Render` and reuse the same `*audio.Sound` across every language version.

## Inspect the installed modules

NSGo Stage follows the `main` branches of NSGo and the modules around it. Get its latest `main` and inspect their local source directories when checking API details:

```sh
go get github.com/nsgo-dev/nsgo-stage/motion@main github.com/nsgo-dev/nsgo-stage/audio@main
go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo-stage/motion
go list -m -f '{{.Dir}}' github.com/nsgo-dev/nsgo-stage/audio
```
