---
title: 视频与动效
description: 用 motion.Composition 绘制确定性帧，使用插值、弹簧与场景转场，并导出视频或图片。
group: 指南
order: 20
---

导入 `github.com/nsgo-dev/nsgo-stage/motion` 和 `github.com/nsgo-dev/nsgo/core`，将每一帧画入 `core.Drawing` 并导出视频、图片或实时预览。

## 配置 Composition

`motion.Composition` 定义像素尺寸、帧率、逻辑缩放、背景、运动模糊与可选 `*audio.Sound`：

```go
comp := motion.Composition{
	Width:       1920,
	Height:      1080,
	FPS:         30, // 0 默认为 30；23.976、29.97、59.94 自动映射到 NTSC 帧率
	Frames:      300,
	Scale:       2, // 每点像素数（0 => 1）；Draw 看到 960x540 点
	Background:  core.RGB(0x101418),
	Transparent: false, // 在 PNG、ProRes4444、VP9 中保留透明通道
	MotionBlur:  motion.MotionBlur{Samples: 2, Shutter: 180},
	Sound:       sound,
	Draw:        func(d *core.Drawing, f motion.Frame) { /* ... */ },
}
```

- `comp.Size()` 返回以点为单位的逻辑尺寸 `core.Size`（`Width/Scale × Height/Scale`）。
- `comp.Validate()` 校验尺寸、`FPS`、`Frames` 和 `Draw`，出错时返回 `motion.ErrInvalidComposition`。

## 保持帧的确定性

同一帧可能因运动模糊或预览跳转被多次记录，每次结果必须一致：

- 时间和随机数只能来自 `f`（`f.Index`、`f.Exact`、`f.Seconds()`、`f.Time()`、`f.Progress()`、`f.Rand(seed)`）。
- 不要在 `Draw` 中调用 `time.Now()` 或全局 `math/rand`。
- 在渲染前加载字体（`motion.RegisterFont`）、图片、SVG（`core.ParseSVG`）、视频片段（`motion.OpenClip`）、音频（`audio.Render` / `audio.OpenSound`）和 3D 场景（`stage3d.Open`）。
- 不要在渲染期间调用 `motion.RegisterFont`，否则会返回 `motion.ErrRendering`。

## 使用 Frame 辅助函数做动效

`motion.Frame` 提供 `Index`、`Exact`（运动模糊时的浮点帧号）、`Count`、`FPS` 和点尺寸 `Size`：

| 辅助函数 | 用途 |
| --- | --- |
| `f.Seconds()`、`f.Time()`、`f.Progress()` | 已过秒数、`time.Duration` 与 `0..1` 进度 |
| `f.Interpolate(in, out, opts...)` | 基于 `f.Exact` 的分段插值，支持缓动与 `Clamp`、`Extend`、`Identity` 外推 |
| `f.InterpolateColor(in, out, opts...)` | 沿 `[]core.Color` 分段插值颜色 |
| `f.Spring(core.SpringConfig{...})` | 从当前 `f` 第 `0` 帧起由 `0` 向 `1` 运动的物理弹簧 |
| `f.Sequence(from, count, fn)` | 在 `[from, from+count)` 内以从 `0` 开始的偏移 `Frame` 运行 `fn`（`count == 0` 直到结尾） |
| `f.Shift(from, count)` | 不带回调地返回 `(shiftedFrame, ok)` |
| `f.Stagger(i, gap)` | 多个元素中第 `i` 个看到的 `Frame`，每个比前一个晚 `gap` 帧开始 |
| `f.Loop(n)` | 将 `f` 映射进 `n` 帧的循环周期 |
| `f.Rand(seed)` | 按帧与种子确定的 `*rand.Rand` |
| `motion.Random(seed)`、`motion.NewNoise(seed)` | 确定性哈希随机数（`[0, 1)`）与 Simplex 噪声（`At2`、`At3`、`At4`，范围 `[-1, 1]`） |

包级函数 `motion.Interpolate`、`motion.InterpolateColor` 和 `motion.Spring` 可对任意数值或时间调用。

## 用转场衔接场景

使用 `motion.Series` 串联重叠转场的多个场景，将 `s.Frames()` 传给 `Composition.Frames`，并在 `Draw` 中调用 `s.Draw(d, f)`：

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
```

| 分类 | 内置转场 |
| --- | --- |
| 基础与色彩 | `Fade()`、`DipTo(color)` |
| 擦除与几何 | `Slide(edge)`、`Wipe(edge)`、`SoftWipe(edge, feather)`、`Iris(feather)`、`Blinds(edge, count)`、`Zoom()`、`ClockWipe()` |
| 运动与模糊 | `BlurFade(radius)`、`WhipPan(edge)`、`ZoomBlur()` |
| 3D | `Flip(edge)`、`Cube(edge)`、`Doorway()` |
| 风格化 | `Dissolve(scale)`、`Ripple()`、`Swirl()`、`Glitch()`、`Pixelate(maxBlock)` |
| 自定义 WGSL | `ShaderTransition(body, params...)`，使用 `sampleFrom(uv)` 与 `sampleTo(uv)` |
| 自定义 2D | `motion.Presentation`（`func(d *core.Drawing, size core.Size, p float64, leaving, entering motion.Layer)`） |

方向常量为 `FromLeft`、`FromRight`、`FromTop` 和 `FromBottom`。`Frames: 0`（或省略对应项）为硬切。

## 按字、词或行为文字做动画

`motion.SplitText` 拆分一行文字，`motion.SplitTextBox` 拆分按宽度换行的文字。`Fill` 把它们画在 `FillText` 和 `FillTextBox` 会画的位置，沿用当前的对齐、基线、填充和透明度，并通过你的函数决定每一块怎么画：

```go
title := motion.SplitText("Made in Go", font, motion.ByCharacter)

// Inside Draw:
d.SetTextAlign(core.TextAlignCenter).SetFillColor(core.RGB(0xffffff))
title.Fill(d, x, y, func(p motion.TextPiece, s *motion.PieceStyle) {
	in := float32(f.Stagger(p.Index, 1.5).Spring(core.SpringConfig{Damping: 14}))
	s.Y = 60 * (1 - in) // 从下方升起……
	s.Mask = p.Row()    // ……只在所在行内显示
})
```

- `PieceStyle` 初始为静止状态，此时文字与 `FillText` 画出的一致。只需设置变化的部分：`X`、`Y`、`Scale`、`Rotate`、`OriginX`、`OriginY`、`Alpha`、`Color`、`Space` 或 `Mask`。
- 每个字符使用相同的 `Space` 就是字间距，整行保持原有对齐。
- 用 `p.Index`、`p.Word` 和 `p.Line` 错开时间。`f.Stagger` 也适用于卡片和图形。
- `Mask` 是停在原位的方框：上升或下落用 `p.Row()`，横向滑动用 `p.Bounds()`。
- Emoji 序列、连字和带音标的字母保持完整。中文和日文拆成单字并带上各自的标点，按词拆分时也是如此。阿拉伯文、希伯来文、天城文等文字按词拆分，混合书写方向的行可能保持整行。
- 字母相连的手写体字体请使用 `motion.ByWord`。在 Linux 上，中文与拉丁字母混排时请使用同时包含两者的字体，例如 `Noto Sans CJK SC`，否则部分文字可能偏离该行基线。
- 移动和淡入大量字符的开销与整行绘制相近。让每个字符以不同比例缩放或旋转的开销会高出数倍。

## 绘制图形与路径变形

图形构造函数返回 `*core.Path`，可直接用于 `d.FillPath`、`d.StrokePath` 及 NSGo 的路径测量与裁剪：

- `RectPath(x, y, w, h, corner)`
- `CirclePath(cx, cy, r)` 与 `EllipsePath(cx, cy, rx, ry)`
- `PolygonPath(cx, cy, sides, radius, corner)`
- `StarPath(cx, cy, points, outer, inner, corner)`
- `TrianglePath(cx, cy, side, dir, corner)`（`PointUp`、`PointRight`、`PointDown`、`PointLeft`）
- `PiePath(cx, cy, radius, from, to, corner)`
- `InterpolatePath(t, from, to)`：在任意两条路径之间变形

## 用 Frame.Picture 缓存静态图层

将内容不变的卡片、图标、阴影或文字块包进 `f.Picture`，每个 worker 只光栅化一次并走 GPU 合成：

```go
card := f.Picture(320, 200, func(d *core.Drawing) {
	// 仅用恒定输入在 [0, 320] x [0, 200] 点内绘制。
})
d.Save().SetAlpha(alpha)
d.DrawImage(card, x, y)
d.Restore()
```

- 缓存按记录的绘制指令内容做键，不按帧号做键。
- 整张 picture 作为单个图层整体淡入淡出，半透明卡片不会透出自身阴影；请为阴影在边界内留足边距。

## 添加模糊、液态玻璃与 3D 变换

GPU 特效按绘制顺序合成（无硬件 GPU 时回退到 `gpu.SoftwareRenderer`），跟随变换、透明度、转场和 `MotionBlur`：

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

## 把一组绘制当作一个图层

`f.Layer` 把一组绘制当作一张图片，整体模糊、加滤镜、调色、发光或加遮罩。它像图片一样跟随绘制的变换、透明度、裁剪、阴影和合成模式：

```go
d.Save().SetAlpha(in).SetShadow(core.RGBA(0x000000, 0.5), 0, 12, 32)
f.Layer(d, motion.LayerOptions{
	Blur: 24 * (1 - in),                          // 淡入的同时逐渐对焦
	Glow: motion.Glow{Radius: 14, Strength: 0.8}, // 以自身颜色发光
	Mask: func(d *core.Drawing) { // 只在这里画到的地方显示
		d.SetFillGradient(core.CanvasLinear(0, 0, 0, 300,
			core.GradientStop{Offset: 0, Color: core.RGB(0xffffff)},
			core.GradientStop{Offset: 1, Color: core.RGBA(0xffffff, 0)})).FillRect(0, 0, 640, 300)
	},
}, func(d *core.Drawing) {
	drawCards(d) // 重叠的卡片整体淡入，共用一个阴影
})
d.Restore()
```

| 选项 | 效果 |
| --- | --- |
| `Blur` | 高斯模糊，以图层的点为单位的标准差 |
| `Filters` | `core.Filter` 颜色滤镜，与 `BackdropBlur` 的相同 |
| `Grade` | [调色](#调色)：曝光、色彩平衡、LUT、暗角与颗粒 |
| `Glow` | 图层周围的光：`Radius`、`Strength`、亮度低于它就不发光的 `Threshold`，以及 `Color`（不设则用图层自身的颜色） |
| `Mask`、`MaskBy` | 图层透过它显示的绘制，按透明度（`motion.MaskAlpha`）或亮度（`motion.MaskLuminance`） |

- 选项按上表顺序生效。需要其他顺序时，在图层里再画图层。
- 用 `d.SetComposite` 混合图层，例如 `core.CompositeScreen` 或 `core.CompositeMultiply`。在图层内部设置的混合模式只与该图层已画的内容混合。
- 两个函数都使用外层的点坐标，从全新的绘制状态开始，可以画在任何位置：模糊、发光和阴影都不会被切掉。
- 图层每帧重新合成，所以会动的内容放进图层，不变的内容放进 `Frame.Picture`。图层里可以画 picture，picture 里不能有图层。
- 模糊和发光的开销取决于覆盖的像素数，几乎与半径无关。没有硬件 GPU 时，对整个大画面做大半径模糊可能需要数秒。

## 调色

`motion.LayerOptions` 的 `Grade` 像调色软件一样改变图层的颜色。要给一个场景或整部片子调色，把它画进图层即可：

```go
data, err := os.ReadFile("print.cube")
lut, err := motion.ParseCube(data) // 在渲染前解析

look := motion.Grade{
	Exposure:    0.2, // 档位
	Temperature: 18,  // 迈尔德，大于 0 更暖
	Lift:        [3]float32{-0.02, 0, 0.03}, // 阴影偏蓝
	Gain:        [3]float32{0.04, 0, -0.04}, // 高光偏暖
	Contrast:    0.1,
	LUT:         lut,
	LUTStrength: 0.8,
	Vignette:    motion.Vignette{Strength: 0.4, Start: 0.3},
	Grain:       motion.Grain{Strength: 0.02},
}

// 在 Draw 内：
f.Layer(d, motion.LayerOptions{Grade: look}, func(d *core.Drawing) {
	film.Draw(d, f) // motion.Series 或任意绘制
})
```

| 控件 | 效果 |
| --- | --- |
| `Exposure` | 以档为单位的光量：`1` 加倍 |
| `Temperature`、`Tint` | 以迈尔德为单位的冷暖，以及以千分之一 Duv 为单位的品红或绿色偏移 |
| `Lift`、`Gamma`、`Gain` | 阴影、中间调和高光，各分红、绿、蓝 |
| `Contrast`、`Saturation` | `-1` 只剩中灰或灰度；`0.2` 乘以 1.2 |
| `LUT`、`LUTStrength` | 用于 sRGB 颜色的 1D 或 3D `.cube` 查找表，以及应用多少，从 `0` 到 `1` |
| `Vignette` | 向画面四角减弱的光：`Strength` 是减弱的比例，`Start` 是开始的位置 |
| `Grain` | 胶片颗粒：`Strength` 是标准差，`Size` 以点为单位 |

- 所有控件都以 `0` 为静止值，所以零值 `Grade` 不改变任何像素，也没有开销。其他软件里的 gamma 或 gain 1.2，在这里是 `0.2`。
- 控件按上表顺序生效，在 `Filters` 之后，`Glow` 和遮罩之前。
- 可以让调色的数值动起来，也可以用 `motion.InterpolateGrade(t, day, night)` 从一种观感过渡到另一种，两个 LUT 之间也行。
- `Composition.Background` 在图层后面，不会被调色，所以请在图层内填充背景。
- 颗粒只取决于帧号和画面中的位置：每次渲染都相同，图层移动时它不动，在 `MotionBlur` 下依然清晰。
- 颗粒比干净的画面需要更多码率：调高 `opts.Quality` 或 `opts.Bitrate`，否则编码器会把它抹糊。
- 要对比调色前后，先直接画出场景，再裁剪到半个画面，在调色的图层里重画一次，参见 `grade` [示例](examples.md)。

## 让摄像机穿过有深度的图层

`f.Space` 以摄像机看到的样子显示放在不同深度的图层，近处的图层比远处的动得更快：

```go
cam := f.Camera()                                                // 深度 0 处与直接绘制一样
cam.Position.Z -= float32(f.Interpolate([]float64{0, 120}, []float64{0, 90})) // 推近
cam.Aperture = 14                                                // 虚化焦点以外的内容
cam.Focus = cam.Depth(motion.Point3{Z: -300})                    // 对焦到这个深度

f.Space(d, cam, func(d *core.Drawing, s *motion.Space) {
	s.Layer(d, motion.Place{Z: -600}, motion.LayerOptions{}, drawHills)
	s.Layer(d, motion.Place{X: 320, Y: 180, Z: -300, RotateY: 20}, motion.LayerOptions{}, func(d *core.Drawing) {
		d.FillRect(-100, -60, 200, 120) // 围绕放置点绘制，也以它为轴旋转
	})
	s.Layer(d, motion.Place{Z: 150}, motion.LayerOptions{}, drawLeaves)
})
```

**空间。** 单位是画面的点。X 向右，Y 向下，Z 朝向观众，原点是画面左上角，深度为 `0`。`Place` 先缩放图层，再依次绕 Z、Y、X 轴旋转（与 `Draw3D` 相同），然后把图层的 `0, 0` 点放到 `X, Y, Z`。

**摄像机。** `f.Camera()` 正对画面中心，垂直视角 `FOV` 为 40 度；深度为 `0` 且正对它的图层，每个像素都与 `f.Layer` 画的相同。改动它的数值就是运镜，没有别的地方保存这些数值：

| 运镜 | 做法 |
| --- | --- |
| 推近或拉远 | 改变 `Position.Z` |
| 摇摄 | 改变 `Target.X`；同时改变 `Position.X` 则是平移 |
| 滚转 | 改变 `Roll`；顺时针滚转时画面朝反方向转 |
| 靠近的同时变广 | 改变 `Position.Z`，并让距离 `far` 处的内容高度不变：`FOV = 2*atan(height/2/far)`，以度为单位 |
| 移焦 | 让 `Focus` 在 `cam.Depth` 给出的两个深度之间变化 |
| 手持感 | 把以 `f.Seconds()` 为输入的 `motion.NewNoise` 加到 `Position` 和 `Target` |

**对焦。** `Aperture` 是镜头的直径，以点为单位。在 `Focus` 深度处没有虚化，离开它后均匀增大；再远的内容也不会散开到超过光圈。倾斜的图层整体用同一个虚化，取决于放置点的深度；要让地面随距离虚化，请把它分成几条放置。

- 图层按放置点的深度从最远画到最近，深度相同时按放置的顺序，倾斜的图层也一样。互相穿插的图层不会被切开，请自行拆分。
- 正对摄像机的图层靠近后与静止时一样清晰。倾斜的图层先平着画好再转成透视，像素最多为画面的四倍，所以离得很近时会变软。
- 文字在缓慢运镜中平稳移动；带渐变、阴影或字体特性的文字会稍有抖动，阴影请加在包住文字的图层上。
- 比静止距离的百分之一还近的部分会被切掉，摄像机后面的内容不会画出来。
- `LayerOptions` 以及在空间里设置的透明度、裁剪、阴影和混合模式对每个图层都有效。混合模式只与空间里的图层混合。图层里的一切都随靠近而变大，包括阴影；在空间里为图层设置的阴影则保持大小。
- 图层 `Grade` 的暗角和颗粒固定在画面上。要处理整个视图，把空间画进一个图层。
- 想先平着构图、再由摄像机拉开层次，就按深度 `z` 缩放每个图层，如 `camera` [示例](examples.md)所示：`k := rest.Depth(motion.Point3{Z: z}) / rest.Depth(motion.Point3{})`，以及 `motion.Place{X: w / 2 * (1 - k), Y: h / 2 * (1 - k), Z: z, Scale: k}`。
- 空间里只能画图层。每个失焦的图层都要做一次模糊，所以没有硬件 GPU 时，满是失焦图层的画面会很慢。

## 使用画布着色器绘制

在渲染前编译一次 Kage（`core.MustCompileShader`）或 WGSL（`core.CompileWGSL`）画布着色器，并通过 uniform 传入帧时间：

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

## 使用字体、视频片段与字幕

| 功能 | 渲染前 | `Draw` 内 |
| --- | --- | --- |
| 自定义字体 | `motion.RegisterFont(ttfOrOtfBytes)` | `d.MeasureText`、`d.TextMetrics`、`d.FillText` |
| 视频片段 | `clip, err := motion.OpenClip("footage.mp4")`（`defer clip.Close()`） | `f.Clip(d, clip, x, y, w, h, motion.ClipOptions{Start, Loop})` |
| 字幕 | `ParseSRT` / `ParseVTT`，再调用 `PagesByWidth`、`PagesByCount` 或 `PagesByDuration` | `motion.PageAt(pages, f.Time())`、`page.WordAt(f.Time())` 或 `motion.CaptionAt` |

视频片段的音轨不会自动播放，需用 `audio.OpenSound` 解码后在 `audio.Sheet` 上触发。

## 渲染前检查画面

用一张图通览整段视频，并测量静帧看不出的文字问题：

```go
err := motion.ContactSheet(ctx, comp, "dist/sheet.png", motion.SheetOptions{Frames: []int{0, 60, 185, 310}})

found, err := motion.Check(ctx, comp, motion.CheckOptions{SafeArea: core.All(24), MinContrast: 3})
for _, f := range found {
	fmt.Println(f)
}
```

| 结果 | 测量值 | 限值 |
| --- | --- | --- |
| `TextOutside` | 超出画面或安全区的点数 | `SafeArea`；负值允许出血 |
| `TextFaint` | 字形像素与其周围像素的 WCAG 对比度 | `MinContrast`，默认 `2`；WCAG 对大字要求 `3`，其他文字 `4.5` |
| `TextBrief` | 文字显示的秒数 | 按 `WordsPerSecond`（默认 `5`）读完所需的秒数，中文和日文按 `CharactersPerSecond`（默认 `12`） |

- 位置和对比度只在文字静止时判断：移动、淡入淡出、转场中或被遮住的文字不会报告。
- `Check` 不会因检查结果让渲染失败，由你根据每条结果的 `Frame`、`Text` 和 `Box` 决定。
- 自己写的慢速图像源可在 `f.Unseen()` 为真（只需要这一帧的文字）时跳过绘制，`stage3d` 和 `f.Clip` 就是这样做的。

## 导出视频、图片或预览

所有文件写出函数都先写临时文件，完成后原子重命名：

| 输出 | 函数 | 选项与说明 |
| --- | --- | --- |
| 视频 | `motion.Video(ctx, comp, "dist/out.mp4", opts)` | `.mp4`、`.mov`、`.webm`；`Codec`：`H264`、`HEVC`、`ProRes`、`ProRes4444`（透明）、`VP9`（透明）；`Bitrate`、`Quality`（1–100）、`AudioBitrate` |
| 单张静图 | `motion.Image(ctx, comp, "dist/screen.png", opts)` | `.png` 或 `.jpg`/`.jpeg`（`Quality` 默认 `90`）；渲染 `From`（默认 `0`）；零值 `Frames` 视为 `1` |
| 图片序列 | `motion.Images(ctx, comp, "frames/%04d.png", opts)` | 按帧写出 PNG 或 JPEG |
| 动图 GIF | `motion.GIF(ctx, comp, "dist/out.gif", opts)` | 纯 Go 编码（`Palette`、`Plays`） |
| 内存静帧 | `motion.Still(comp, frameIndex, opts)` | 返回 `*image.RGBA`；零值 `Frames` 视为 `1` |
| 自定义消费 | `motion.Frames(ctx, comp, opts, fn)` | 按帧号顺序回调 `fn(index, *image.RGBA)` |
| 窗口预览 | `motion.NewPlayer(cx, comp)` | NSGo 画布预览：`Canvas()`、`Play()`、`Pause()`、`Seek(i)`、`Frame()`、`Playing()` |

`motion.Options` 还支持局部帧范围（`From`、`To`）、并行 worker 数（`Workers`）和进度条（`Progress: motion.ProgressBar(os.Stdout)`）。

柔和的渐变和模糊在画面里经过抖动，不会出现色带，但视频用默认的 `Quality`（80）编码时会丢掉抖动。下面是能让渐变保持平滑的最低设置，以及三秒发布影片相对默认设置的文件大小：

| 编码器 | `H264` | `HEVC` |
| --- | --- | --- |
| VideoToolbox（Apple M4） | `Quality: 85`，1.6 倍 | `Quality: 92`，4 倍 |
| VAAPI（Intel，Linux） | `Quality: 95`，2.3 倍 | `Quality: 95`，2.2 倍 |
| libopenh264（没有 VAAPI 的 Linux） | 任何 `Quality` 或 `Bitrate` 都会留下色带 | 不可用 |

各编码器对 `Quality` 的理解不同，所以用其他编码器时（例如 Windows 上的），请在成品文件里检查一段渐变。`ProRes` 能保持渐变平滑，但文件大得多。
