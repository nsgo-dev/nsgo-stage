---
title: 无窗口 3D
description: 用 stage3d 和 Kiln 将 3D 场景、程序化资产、独立模型与过场动画渲染到 motion 帧中。
group: 指南
order: 22
---

安装可选模块 `stage3d`，将 [Kiln](https://github.com/nsgo-dev/headless-kiln) 的 3D 场景、程序化资产、模型和过场动画无窗口渲染到 `motion` 帧中：

```sh
go get github.com/nsgo-dev/nsgo-stage/stage3d@main
```

## 打开 3D 资产

在渲染前打开一次 `*stage3d.Scene`，用完关闭。支持 `*.scene.yaml`（可绑 `*.cutscene.yaml`）、程序化 `*.sculpt.yaml` / `*.cad.yaml` / `*.assembly.yaml`，以及独立 `.glb`、`.gltf`、`.obj` 和 `.stl` 模型：

```go
//go:embed *.yaml
var sceneFS embed.FS

sc, err := stage3d.OpenFS(sceneFS, "showcase.scene.yaml", stage3d.Options{
	Width:          720,
	Height:         720,
	MSAA:           4,
	StudioLighting: true,
	CutscenePath:   "showcase.cutscene.yaml", // 可选过场动画
	CutsceneLoop:   true,
})
if err != nil {
	log.Fatal(err)
}
defer sc.Close()
```

| 函数 | 用途 |
| --- | --- |
| `stage3d.Open(assetPath, opts)` / `OpenContext` | 从磁盘加载场景、程序化资产或模型 |
| `stage3d.OpenFS(fsys, assetPath, opts)` / `OpenFSContext` | 从 `fs.FS`（如 `embed.FS`）加载 |
| `stage3d.OpenBytes(scenePath, data, fsys, opts)` | 从内存中的场景 YAML 加载，可选 `fsys` 解析引用文件 |
| `stage3d.OpenModel(modelPath, opts)` / `OpenModelFS` | 直接加载独立 3D 模型 |
| `stage3d.New(sc, cs, opts, loop...)` | 包装已有的 `*kiln.Scene` 和 `*kiln.Cutscene` |

默认情况下，`stage3d` 使用硬件 GPU 渲染（不可用时自动回退到 Kiln 的 CPU 渲染器），并保留透明背景与天空 IBL 光照。

## 配置渲染与光照

`stage3d.Options` 控制输出分辨率、渲染设备、外观、程序化构建与过场动画：

| 分组 | 常用字段 |
| --- | --- |
| 输出与画质 | `Width`、`Height`、`Opaque`、`Device`（`kiln.DeviceAuto`、`DeviceGPU`、`DeviceCPU`）、`MSAA`（`0`、`1`、`4`）、`SS`（`1..3`）、`FXAA`、`ShadowRes`、`FogShadowSamples`、`Region` |
| 外观与光照 | `Shading`（`kiln.ShadingLit`、`clay`、`unlit`、`depth`、`normal`、`id`、`face-orientation`、`uv`、`matcap`、`ao`、`weights`）、`Matcap`、`ExposureSet`/`ExposureEV`、`ToneMap`、`Gamma`、`Camera`、`StudioLighting`、`Isolate`、`Hide`、`BakeProbes`、`ProbeCacheDir` |
| 非场景资产摆台 | `NoCenter`、`NoGround`、`Floor`、`NormalizeSize` |
| 程序化构建与缓存 | `Quality`（`kiln.QualityFull` 或 `QualityDraft`）、`Params`、`Seed`、`CacheDir`、`CacheMaxBytes` |
| 过场动画 | `CutscenePath`、`CutsceneLoop`、`CutsceneFPS` |

## 在 motion.Composition.Draw 中绘制

在 `motion.Composition.Draw` 里调用 `sc.Draw`；需要直接拿到 `core.ImageSource`（例如交给 `f.Draw3D`）时调用 `sc.Image`：

```go
Draw: func(d *core.Drawing, f motion.Frame) {
	w, h := float32(f.Size.Width), float32(f.Size.Height)

	// 在视频时长内平滑环绕资产旋转相机。
	az := float32(25 + f.Progress()*360)
	el := float32(18 + 6*math.Sin(f.Progress()*2*math.Pi))
	modelSize := h * 0.92

	sc.Draw(d, f, w*0.44, (h-modelSize)/2, modelSize, modelSize, stage3d.DrawOptions{
		Orbit: &stage3d.Orbit{
			AzimuthDeg:    az,
			ElevationDeg:  el,
			FocalLengthMM: 50, // 可选 35mm 焦距；或设置 Ortho: true 使用正交相机
		},
	})
}
```

`stage3d.DrawOptions` 按以下优先级选择相机：

1. `Camera`（`*kiln.Camera`）：直接指定相机。
2. `Orbit`（`*stage3d.Orbit`）：围绕 `Target`（或整个场景）的球面轨道相机，支持 `AzimuthDeg`、`ElevationDeg`、`Distance`、`FOVDeg`、`FocalLengthMM` 或 `Ortho`。
3. `View`：标准视角预设（`"front"`、`"back"`、`"right"`、`"left"`、`"top"`、`"bottom"`、`"iso"`），框选 `Target` 或可见场景。
4. 已绑定的过场动画相机，按 `Start` 偏移并在 `Loop` 为 true 时循环。
5. 场景默认的活动相机。

完整可运行的 2D 渐变、液态玻璃与 3D 合成示例见 [`examples/model3d`](examples.md#运行视频与-3d-示例)。
