---
title: 视频与动效
description: 用 motion.Composition 绘制确定性帧，使用插值、弹簧、场景转场、特效与着色器，并导出视频或图片。
group: 指南
order: 20
---

`motion` 包（`github.com/nsgo-dev/nsgo-stage/motion`）根据 `motion.Frame` 把每一帧绘制到 NSGo 的 `core.Drawing`，再在无窗口环境下光栅化并合成。

## Composition

通过 `motion.Composition` 配置输出像素尺寸、帧率、逻辑缩放、背景、运动模糊与可选音轨：

```go
comp := motion.Composition{
	Width:       1920,               // 输出像素宽
	Height:      1080,               // 输出像素高
	FPS:         30,                 // 0 默认为 30；23.976、29.97、59.94 自动映射到 NTSC 帧率
	Frames:      300,                // 总帧数
	Scale:       2,                  // 每点像素数（0 => 1）；Draw 看到 960x540 点
	Background:  core.RGB(0x101418), // 在 Draw 前填充（未设置且非透明时为黑色）
	Transparent: false,              // 在 PNG、ProRes4444、VP9 中保留透明通道
	MotionBlur:  motion.MotionBlur{Samples: 2, Shutter: 180}, // Samples < 2 时关闭；Shutter 0 => 180°
	Sound:       sound,              // 来自 audio.Render 或 audio.OpenSound 的 *audio.Sound
	Draw:        func(d *core.Drawing, f motion.Frame) { /* ... */ },
}
```

- `comp.Size()` 返回以点为单位的逻辑尺寸 `core.Size`（`Width/Scale × Height/Scale`）。
- `comp.Validate()` 校验尺寸、`FPS`、`Frames` 和 `Draw`，无效时返回 `motion.ErrInvalidComposition`。

## 确定性规则

同一帧可能会被绘制多次（例如运动模糊子采样或预览跳转），每次都必须得到完全一致的结果：

- 时间和随机数**只能**从 `f` 获取（`f.Index`、`f.Exact`、`f.Seconds()`、`f.Time()`、`f.Progress()`、`f.Rand(seed)`）。不要在 `Draw` 内调用 `time.Now()` 或全局 `math/rand`。
- 字体（`motion.RegisterFont`）、图片、SVG（`core.ParseSVG`）、视频片段（`motion.OpenClip`）、音频（`audio.Render` / `audio.OpenSound`）和 3D 场景（`stage3d.Open`）必须在渲染**前**加载完毕。在渲染过程中调用 `RegisterFont` 会返回 `motion.ErrRendering`。
- `Composition.Draw` 始终在发起渲染的 goroutine 上调用；只有光栅化和合成会在多个 worker 之间并行执行。

## Frame 与时间辅助函数

`motion.Frame` 提供 `Index`（整数帧号）、`Exact`（运动模糊时的浮点帧号）、`Count`、`FPS` 和 `Size`（点）：

| 辅助函数 | 用途 |
| --- | --- |
| `f.Seconds()`、`f.Time()`、`f.Progress()` | 已过秒数、`time.Duration` 与归一化进度（`0` 到 `1`） |
| `f.Interpolate(in, out, opts...)` | 基于 `f.Exact` 的分段插值，可选 `motion.Interpolation{Easing, Left, Right}`（`motion.Clamp`、`motion.Extend`、`motion.Identity`） |
| `f.InterpolateColor(in, out, opts...)` | 沿 `[]core.Color` 分段插值颜色 |
| `f.Spring(core.SpringConfig{...})` | 从当前 `f` 的第 `0` 帧起由 `0` 向 `1` 运动的物理弹簧 |
| `f.Sequence(from, count, fn)` | 仅在 `[from, from+count)` 区间内运行 `fn`（`count == 0` 直到结尾），传入从 `0` 开始计数的偏移 `Frame` |
| `f.Shift(from, count)` | 不带回调地返回 `(shiftedFrame, ok)` |
| `f.Loop(n)` | 将 `f` 循环映射到 `n` 帧的周期内 |
| `f.Rand(seed)` | 按帧和 `seed` 确定的 `*rand.Rand` |
| `motion.Random(seed)`、`motion.NewNoise(seed)` | 确定性哈希随机数（`[0, 1)`）与 Simplex 噪声（`At2`、`At3`、`At4`，范围 `[-1, 1]`） |

包级函数 `motion.Interpolate`、`motion.InterpolateColor` 和 `motion.Spring` 可对任意数值或时间调用。

## 场景与转场

`motion.Series` 用重叠转场串联多个场景：

```go
s := motion.Series{
	Scenes: []motion.Scene{
		{Frames: 130, Draw: drawCover},
		{Frames: 140, Draw: drawFeatures},
		{Frames: 190, Draw: drawEnding},
	},
	Transitions: []motion.Transition{
		{Frames: 20, Timing: motion.LinearTiming(), Present: motion.Fade()},
		{Frames: 20, Timing: motion.SpringTiming(core.SpringConfig{Damping: 14}), Present: motion.Slide(motion.FromRight)},
	},
}
// 把 s.Frames() 传给 Composition.Frames，在 Composition.Draw 里调用 s.Draw(d, f)。
```

内置转场效果：

| 分类 | 转场函数 |
| --- | --- |
| 基础与色彩 | `Fade()`、`DipTo(color)` |
| 擦除与几何 | `Slide(edge)`、`Wipe(edge)`、`SoftWipe(edge, feather)`、`Iris(feather)`、`Blinds(edge, count)`、`Zoom()`、`ClockWipe()` |
| 运动与模糊 | `BlurFade(radius)`、`WhipPan(edge)`、`ZoomBlur()` |
| 3D | `Flip(edge)`、`Cube(edge)`、`Doorway()` |
| 风格化 | `Dissolve(scale)`、`Ripple()`、`Swirl()`、`Glitch()`、`Pixelate(maxBlock)` |
| 自定义 WGSL | `ShaderTransition(body, params...)`，定义 `fn transition(uv: vec2<f32>, p: f32) -> vec4<f32>` 并使用 `sampleFrom(uv)` 和 `sampleTo(uv)` |
| 自定义 2D | `motion.Presentation`（`func(d *core.Drawing, size core.Size, p float64, leaving, entering motion.Layer)`） |

方向常量为 `motion.FromLeft`、`motion.FromRight`、`motion.FromTop`、`motion.FromBottom`。`Frames: 0`（或省略对应项）表示硬切。

## 图形与路径变形

内置图形构造函数返回 `*core.Path`，可直接用于 `d.FillPath`、`d.StrokePath` 以及 NSGo 的路径测量和裁剪：

- `RectPath(x, y, w, h, corner)`
- `CirclePath(cx, cy, r)` 与 `EllipsePath(cx, cy, rx, ry)`
- `PolygonPath(cx, cy, sides, radius, corner)`
- `StarPath(cx, cy, points, outer, inner, corner)`
- `TrianglePath(cx, cy, side, dir, corner)`（`PointUp`、`PointRight`、`PointDown`、`PointLeft`）
- `PiePath(cx, cy, radius, from, to, corner)`
- `InterpolatePath(t, from, to)`：在任意两条路径之间平滑变形

## 用 Frame.Picture 缓存与 GPU 合成

把内容不变的卡片、图标、阴影或文字块包进 `f.Picture`，每个 worker 只光栅化一次，随后直接由 GPU 合成：

```go
card := f.Picture(320, 200, func(d *core.Drawing) {
	// 在 [0, 320] x [0, 200] 点内绘制；
	// 结果必须只依赖此闭包内的绘制操作。
})
d.Save().SetAlpha(alpha)
d.DrawImage(card, x, y)
d.Restore()
```

- 缓存按记录下来的绘制指令内容做键，不按帧号做键。
- 整张 picture 作为一个图层整体淡入淡出（alpha 乘到像素上），避免半透明卡片透出自身阴影。请为阴影在 picture 边界内留出足够边距。

## 背景模糊、液态玻璃与 3D 变换

GPU 特效按绘制顺序合成（无硬件 GPU 时自动回退到 `gpu.SoftwareRenderer`），并完整跟随当前变换、透明度、转场和 `MotionBlur`：

```go
// 磨砂背景模糊
f.BackdropBlur(d, x, y, w, h, motion.BackdropBlur{
	Radius:       16,
	CornerRadius: 20,
	Tint:         core.RGBA(0xffffff, 0.18),
	Filters:      []core.Filter{core.Saturate(1.6)},
})

// 液态玻璃（匹配 NSGo 的 macOS NSGlassEffectView 材质）
f.Glass(d, x, y, w, h, motion.Glass{
	Effect:       core.GlassRegular, // 或 core.GlassClear
	Dark:         true,
	CornerRadius: 24,
	Tint:         core.RGBA(0xffffff, 0.08),
})

// 对 Frame.Picture 或任意 core.ImageSource 做 3D 透视变换
f.Draw3D(d, card, x, y, 320, 200, motion.Draw3DOptions{
	Transform: core.Transform{
		Perspective: 800,
		RotateX:     12,
		RotateY:     -24,
	},
	BackfaceHidden: true,
})
```

## 画布着色器

NSGo 画布着色器（Kage 使用 `core.MustCompileShader`，WGSL 使用 `core.CompileWGSL`）可在帧内绘制程序化填充。在渲染前编译一次，并通过 uniform 传入来自 `Frame` 的时间：

```go
prog := core.MustCompileShader(`package main

var Time float

func Fragment(dst vec4, pos vec2) vec4 {
	v := 0.5 + 0.5*sin(pos.x/20+Time)
	return vec4(v, v, 1, 1)
}
`)

// 在 Draw 中调用：
d.DrawShader(prog.Paint(core.Uniforms{"Time": f.Seconds()}), x, y, w, h)
```

两个场景之间的着色器过渡请改用 `motion.ShaderTransition`。

## 文本、视频片段与字幕

- **文本与字体：** 帧使用 NSGo 的 `PlatformTextEngine`，以几何精度排布字形（运动中不会像素对齐抖动）。用 `d.MeasureText(s, font)` 和 `d.TextMetrics(s, font)` 测量文字；在渲染前用 `motion.RegisterFont(fontBytes)` 注册自定义 TTF/OTF 字体。
- **视频片段：** 在渲染前用 `clip, err := motion.OpenClip("footage.mp4")` 打开视频文件（并 `defer clip.Close()`），在 `Draw` 中调用 `f.Clip(d, clip, x, y, w, h, motion.ClipOptions{Start: 2 * time.Second, Loop: true})`。片段自身的音轨不会自动播放，需用 `audio.OpenSound` 解码后放到 `audio.Sheet` 上。
- **字幕：** 在渲染前用 `motion.ParseSRT` 或 `motion.ParseVTT` 解析字幕，用 `motion.PagesByWidth`、`motion.PagesByCount` 或 `motion.PagesByDuration` 分页，在 `Draw` 中通过 `motion.PageAt(pages, f.Time())` 和 `page.WordAt(f.Time())`（或 `motion.CaptionAt`）查询当前页和当前词。

## 输出格式与预览

所有文件写出函数均采用原子写入（先写临时文件，完成后重命名）：

| 输出 | 函数 | 说明 |
| --- | --- | --- |
| 视频 | `motion.Video(ctx, comp, "dist/out.mp4", opts)` | 按扩展名选择容器（`.mp4`、`.mov`、`.webm`）。`opts.Codec` 支持 `H264`、`HEVC`、`ProRes`、`ProRes4444`（透明）、`VP9`（透明），支持 `Bitrate`、`Quality`（1–100）、`AudioBitrate`。 |
| 单张静图 | `motion.Image(ctx, comp, "dist/screen.png", opts)` | 支持 `.png` 或 `.jpg`/`.jpeg`（`opts.Quality` 默认 `90`）。渲染 `opts.From`（默认 `0`），零值 `Frames` 视为 `1`。无需 FFmpeg。 |
| 图片序列 | `motion.Images(ctx, comp, "frames/%04d.png", opts)` | 按帧写出 PNG 或 JPEG 序列。 |
| 动图 GIF | `motion.GIF(ctx, comp, "dist/out.gif", opts)` | 纯 Go 编码（支持 `opts.Palette`、`opts.Plays`）。 |
| 内存静帧 | `motion.Still(comp, frameIndex, opts)` | 返回 `*image.RGBA`（零值 `Frames` 视为 `1`）。 |
| 自定义消费 | `motion.Frames(ctx, comp, opts, fn)` | 按帧号顺序回调 `(index, *image.RGBA)`。 |
| 窗口预览 | `motion.NewPlayer(cx, comp)` | 在 NSGo 画布里实时预览，提供 `Canvas()`、`Play()`、`Pause()`、`Seek(i)`、`Frame()` 和 `Playing()`。 |

`motion.Options` 还支持局部帧范围（`From`、`To`）、并行 worker 数（`Workers`）以及进度条（`Progress: motion.ProgressBar(os.Stdout)`）。
