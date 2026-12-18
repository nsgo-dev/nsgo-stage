---
title: Headless 3D
description: Render 3D scenes, procedural Kiln assets, standalone models, and cutscenes into motion frames with stage3d.
group: Guides
order: 22
---

Package `stage3d` (`github.com/nsgo-dev/nsgo-stage/stage3d`) is an optional module that wraps [Kiln](https://github.com/nsgo-dev/kiln-app)'s public Go APIs (`pkg/kiln` and `pkg/kiln/gpu`) to render deterministic 3D scenes and models headlessly into `motion` frames.

```sh
go get github.com/nsgo-dev/nsgo-stage/stage3d
```

## Supported assets

`stage3d` opens any Kiln-supported asset from disk, an `fs.FS` (such as `embed.FS`), or in-memory bytes:

- **Scenes:** `*.scene.yaml` (with optional `*.cutscene.yaml` animation)
- **Procedural assets:** `*.sculpt.yaml`, `*.cad.yaml`, `*.assembly.yaml`
- **Standalone 3D models:** `.glb`, `.gltf`, `.obj`, `.stl`

## Open a scene before rendering

Open a `*stage3d.Scene` once before rendering and close it when finished (`defer sc.Close()`). By default, `stage3d` renders on the hardware GPU (falling back to Kiln's CPU renderer automatically when no hardware GPU is available) with a transparent background while preserving sky IBL lighting, ready to composite over 2D gradients, typography, and Liquid Glass:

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

Entry points:

| Function | Purpose |
| --- | --- |
| `stage3d.Open(assetPath, opts)` / `OpenContext` | Load any scene, procedural asset, or model from disk |
| `stage3d.OpenFS(fsys, assetPath, opts)` / `OpenFSContext` | Load from an `fs.FS` (such as `embed.FS`) |
| `stage3d.OpenBytes(scenePath, data, fsys, opts)` | Load in-memory scene YAML with optional `fsys` for referenced files |
| `stage3d.OpenModel(modelPath, opts)` / `OpenModelFS` | Load a standalone model directly |
| `stage3d.New(sc, cs, opts, loop...)` | Wrap an existing `*kiln.Scene` and `*kiln.Cutscene` |

Key `stage3d.Options` fields:

- **Output and quality:** `Width`, `Height`, `Opaque` (`false` keeps transparent alpha), `Device` (`kiln.DeviceAuto`, `kiln.DeviceGPU`, or `kiln.DeviceCPU`), `MSAA` (`0`, `1`, `4`), `SS` (`1..3`), `FXAA`, `ShadowRes`, `FogShadowSamples`, `Region` (sub-rectangle crop preserving full-frame projection).
- **Look and lighting:** `Shading` (`kiln.ShadingLit`, `clay`, `unlit`, `depth`, `normal`, `id`, `face-orientation`, `uv`, `matcap`, `ao`, `weights`), `Matcap`, `ExposureSet`/`ExposureEV`, `ToneMap`, `Gamma`, `Camera`, `StudioLighting`, `Isolate`, `Hide`, `BakeProbes`, `ProbeCacheDir`.
- **Staging (non-scene assets):** `NoCenter`, `NoGround`, `Floor`, `NormalizeSize`.
- **Procedural build and cache:** `Quality` (`kiln.QualityFull` or `kiln.QualityDraft`), `Params`, `Seed`, `CacheDir`, `CacheMaxBytes`.
- **Cutscenes:** `CutscenePath`, `CutsceneLoop`, `CutsceneFPS`.

## Draw inside motion.Composition.Draw

Call `sc.Draw` (or `sc.Image` when you want the `core.ImageSource` directly, for example to pass to `f.Draw3D`) inside `motion.Composition.Draw`. `stage3d` caches the last rendered pose and drives cutscene playback deterministically from `f`:

```go
Draw: func(d *core.Drawing, f motion.Frame) {
	w, h := float32(f.Size.Width), float32(f.Size.Height)

	// Orbit the camera smoothly around the asset over the video duration.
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

Camera precedence in `stage3d.DrawOptions`:

1. `Camera` (`*kiln.Camera`): direct camera control.
2. `Orbit` (`*stage3d.Orbit`): spherical orbit around `Target` (or the whole scene) with `AzimuthDeg`, `ElevationDeg`, `Distance` (`0` auto-frames bounds), `FOVDeg`, `FocalLengthMM`, or `Ortho`.
3. `View`: standard preset (`"front"`, `"back"`, `"right"`, `"left"`, `"top"`, `"bottom"`, `"iso"`) framing `Target` or the visible scene.
4. Active cutscene camera, if a cutscene is bound (`Start` and `Loop` control playback offset and looping).
5. The scene's default active camera.

See [`examples/model3d`](examples.md) for a complete runnable example that composites a Kiln 3D scene over a 2D gradient and a Liquid Glass card.
