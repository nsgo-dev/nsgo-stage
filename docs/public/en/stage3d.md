---
title: Headless 3D
description: Render 3D scenes, procedural Kiln assets, standalone models, and cutscenes into motion frames with stage3d.
group: Guides
order: 22
---

Install the optional `stage3d` module to render [Kiln](https://github.com/nsgo-dev/headless-kiln) 3D scenes, procedural assets, models, and cutscenes headlessly into `motion` frames:

```sh
go get github.com/nsgo-dev/nsgo-stage/stage3d@main
```

## Open a 3D asset

Open a `*stage3d.Scene` once before rendering and close it when finished. Supported formats are `*.scene.yaml` (with optional `*.cutscene.yaml`), procedural `*.sculpt.yaml` / `*.cad.yaml` / `*.assembly.yaml`, and standalone `.glb`, `.gltf`, `.obj`, and `.stl` models:

```go
//go:embed *.yaml
var sceneFS embed.FS

sc, err := stage3d.OpenFS(sceneFS, "showcase.scene.yaml", stage3d.Options{
	Width:          720,
	Height:         720,
	MSAA:           4,
	StudioLighting: true,
	CutscenePath:   "showcase.cutscene.yaml", // optional animation
	CutsceneLoop:   true,
})
if err != nil {
	log.Fatal(err)
}
defer sc.Close()
```

| Function | Purpose |
| --- | --- |
| `stage3d.Open(assetPath, opts)` / `OpenContext` | Load any scene, procedural asset, or model from disk |
| `stage3d.OpenFS(fsys, assetPath, opts)` / `OpenFSContext` | Load from an `fs.FS` such as `embed.FS` |
| `stage3d.OpenBytes(scenePath, data, fsys, opts)` | Load in-memory scene YAML with optional `fsys` for referenced files |
| `stage3d.OpenModel(modelPath, opts)` / `OpenModelFS` | Load a standalone 3D model directly |
| `stage3d.New(sc, cs, opts, loop...)` | Wrap an existing `*kiln.Scene` and `*kiln.Cutscene` |

By default, `stage3d` renders on the hardware GPU (falling back to Kiln's CPU renderer when unavailable) with a transparent background while keeping sky IBL lighting.

## Configure rendering and lighting

`stage3d.Options` controls output resolution, render device, look, procedural builds, and cutscenes:

| Group | Key fields |
| --- | --- |
| Output and quality | `Width`, `Height`, `Opaque`, `Device` (`kiln.DeviceAuto`, `DeviceGPU`, `DeviceCPU`), `MSAA` (`0`, `1`, `4`), `SS` (`1..3`), `FXAA`, `ShadowRes`, `FogShadowSamples`, `Region` |
| Look and lighting | `Shading` (`kiln.ShadingLit`, `clay`, `unlit`, `depth`, `normal`, `id`, `face-orientation`, `uv`, `matcap`, `ao`, `weights`), `Matcap`, `ExposureSet`/`ExposureEV`, `ToneMap`, `Gamma`, `Camera`, `StudioLighting`, `Isolate`, `Hide`, `BakeProbes`, `ProbeCacheDir` |
| Non-scene staging | `NoCenter`, `NoGround`, `Floor`, `NormalizeSize` |
| Procedural build and cache | `Quality` (`kiln.QualityFull` or `QualityDraft`), `Params`, `Seed`, `CacheDir`, `CacheMaxBytes` |
| Cutscenes | `CutscenePath`, `CutsceneLoop`, `CutsceneFPS` |

## Draw in motion.Composition.Draw

Call `sc.Draw` inside `motion.Composition.Draw`, or `sc.Image` when you need a `core.ImageSource` directly (for example to pass into `f.Draw3D`):

```go
Draw: func(d *core.Drawing, f motion.Frame) {
	w, h := float32(f.Size.Width), float32(f.Size.Height)

	// Orbit smoothly around the asset over the video duration.
	az := float32(25 + f.Progress()*360)
	el := float32(18 + 6*math.Sin(f.Progress()*2*math.Pi))
	modelSize := h * 0.92

	sc.Draw(d, f, w*0.44, (h-modelSize)/2, modelSize, modelSize, stage3d.DrawOptions{
		Orbit: &stage3d.Orbit{
			AzimuthDeg:    az,
			ElevationDeg:  el,
			FocalLengthMM: 50, // Optional 35mm focal length; or set Ortho: true
		},
	})
}
```

`stage3d.DrawOptions` selects the camera in this order:

1. `Camera` (`*kiln.Camera`): direct camera control.
2. `Orbit` (`*stage3d.Orbit`): spherical orbit around `Target` (or the whole scene) with `AzimuthDeg`, `ElevationDeg`, `Distance`, `FOVDeg`, `FocalLengthMM`, or `Ortho`.
3. `View`: preset viewpoint (`"front"`, `"back"`, `"right"`, `"left"`, `"top"`, `"bottom"`, `"iso"`) framing `Target` or the visible scene.
4. Bound cutscene camera, offset by `Start` and repeated when `Loop` is set.
5. The scene's active camera.

See [`examples/model3d`](examples.md#run-video-and-3d-examples) for a complete runnable example compositing 3D over a 2D gradient and Liquid Glass card.
