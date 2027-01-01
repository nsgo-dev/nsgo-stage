package stage3d_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kiln"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo-stage/stage3d"
	"github.com/nsgo-dev/nsgo/core"
)

const testBoxSceneYAML = `version: 4
name: TestBox
environment:
  sky:
    kind: gradient
layers:
  - name: main
    objects:
      - id: cam
        posZ: 3.5
        camera:
          fov: 40
          current: true
      - id: sun
        rotX: -0.7
        rotY: 0.4
        light:
          kind: directional
          intensity: 3
      - id: box
        mesh: box
`

const testAnimSceneYAML = `version: 4
name: AnimatedBox
environment:
  sky:
    kind: color
    color: "#182030"
  ambientIntensity: 0.4
layers:
  - name: main
    objects:
      - id: cam
        posZ: 4
        camera:
          fov: 40
          current: true
      - id: sun
        rotX: -0.7
        rotY: 0.5
        light:
          kind: directional
          intensity: 2.5
      - id: mover
        x: -0.8
        mesh: box
`

const testCutsceneYAML = `version: 2
kind: timeline
scene: anim.scene.yaml
length: 1s
tracks:
  - id: move_box
    kind: animation
    target: mover
    clips:
      - start: 0s
        duration: 1s
        animation: slide.animation.yaml
`

const testAnimationYAML = `type: animation
version: 1
name: Slide
length: 1
tracks:
  - property: x
    keys:
      - time: 0
        value: -0.8
      - time: 1
        value: 0.8
`

const minimalCubeOBJ = `v -0.5 0 -0.5
v 0.5 0 -0.5
v 0.5 1 -0.5
v -0.5 1 -0.5
v -0.5 0 0.5
v 0.5 0 0.5
v 0.5 1 0.5
v -0.5 1 0.5
f 1 2 3 4
f 5 8 7 6
f 1 5 6 2
f 2 6 7 3
f 3 7 8 4
f 4 8 5 1
`

const testSculptYAML = `version: 1
name: test_blob
resolution: 16
materials:
  - name: clay
    color: "#c87a58"
    roughness: 0.6
primitives:
  - shape: sphere
    pos: [0, 0.5, 0]
    radius: 0.45
    material: clay
`

const testCADYAML = `version: 1
name: test_block
units: m
params:
  w: 0.6
  h: 0.4
parts:
  - name: body
    primitive: box
    size: [w, h, 0.5]
`

const testAssemblyYAML = `version: 1
name: hybrid_test
parts:
  - id: organic
    sculpt: blob.sculpt.yaml
  - id: plate
    cad: block.cad.yaml
    pos: [0, 0.5, 0]
  - id: prop
    model: cube.obj
    pos: [1.2, 0, 0]
    scale: [0.3, 0.3, 0.3]
`

func TestOpenFSAndCompositeTransparent(t *testing.T) {
	fsys := fstest.MapFS{
		"box.scene.yaml": {Data: []byte(testBoxSceneYAML)},
	}
	sc, err := stage3d.OpenFS(fsys, "box.scene.yaml", stage3d.Options{
		Width: 64, Height: 64,
		StudioLighting: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()

	if sc.Kind() != kiln.AssetScene {
		t.Errorf("Kind() = %q, want %q", sc.Kind(), kiln.AssetScene)
	}
	if dev := sc.Device(); dev.Device != kiln.DeviceGPU && dev.Device != kiln.DeviceCPU {
		t.Errorf("unexpected DeviceInfo: %+v", dev)
	}

	bg := core.RGB(0x204080)
	tl := motion.Timeline{
		Width: 64, Height: 64, FPS: 30,
		Background: bg,
		Tracks: drawn(func(d *core.Drawing, f motion.Frame) {
			sc.Draw(d, f, 0, 0, float32(f.Size.Width), float32(f.Size.Height))
		}),
	}
	img, err := motion.Still(tl, 0, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}

	// Corner should show the 2D timeline's background through the transparent 3D sky.
	corner := img.RGBAAt(1, 1)
	wantBG := color.RGBA{R: 0x20, G: 0x40, B: 0x80, A: 0xff}
	if diffRGBA(corner, wantBG) > 3 {
		t.Errorf("corner pixel = %v, want background ~%v", corner, wantBG)
	}

	// Center should show the rendered 3D box (distinct from background).
	center := img.RGBAAt(32, 32)
	if diffRGBA(center, wantBG) < 10 {
		t.Errorf("center pixel = %v, expected 3D model distinct from background %v", center, wantBG)
	}
}

func TestOpenModelFSAndOrbitDeterminism(t *testing.T) {
	fsys := fstest.MapFS{
		"cube.obj": {Data: []byte(minimalCubeOBJ)},
	}
	sc, err := stage3d.OpenModelFS(fsys, "cube.obj", stage3d.Options{
		Width: 64, Height: 64,
		StudioLighting: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()

	if sc.Kind() != kiln.AssetModel {
		t.Errorf("Kind() = %q, want %q", sc.Kind(), kiln.AssetModel)
	}

	f := motion.Frame{Index: 0, Exact: 0, Count: 30, FPS: 30}
	optA := stage3d.DrawOptions{Orbit: &stage3d.Orbit{AzimuthDeg: 20, ElevationDeg: 18}}
	optB := stage3d.DrawOptions{Orbit: &stage3d.Orbit{AzimuthDeg: 110, ElevationDeg: 35}}

	imgA1, err := sc.Image(f, optA)
	if err != nil {
		t.Fatal(err)
	}
	imgB, err := sc.Image(f, optB)
	if err != nil {
		t.Fatal(err)
	}
	// Render optA again after a different angle to test determinism without cache hit.
	imgA2, err := sc.Image(f, optA)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(imgA1.Pixels.Pix, imgA2.Pixels.Pix) {
		t.Fatal("rendering the same orbit twice produced different pixels")
	}
	if bytes.Equal(imgA1.Pixels.Pix, imgB.Pixels.Pix) {
		t.Fatal("different orbit angles produced identical pixels")
	}
}

func TestOpenAllAssetFormats(t *testing.T) {
	fsys := fstest.MapFS{
		"box.scene.yaml":       {Data: []byte(testBoxSceneYAML)},
		"cube.obj":             {Data: []byte(minimalCubeOBJ)},
		"blob.sculpt.yaml":     {Data: []byte(testSculptYAML)},
		"block.cad.yaml":       {Data: []byte(testCADYAML)},
		"hybrid.assembly.yaml": {Data: []byte(testAssemblyYAML)},
	}

	cases := []struct {
		name     string
		path     string
		wantKind kiln.AssetKind
		opts     stage3d.Options
	}{
		{
			name:     "scene",
			path:     "box.scene.yaml",
			wantKind: kiln.AssetScene,
			opts:     stage3d.Options{Width: 48, Height: 48, StudioLighting: true},
		},
		{
			name:     "obj_via_openfs",
			path:     "cube.obj",
			wantKind: kiln.AssetModel,
			opts:     stage3d.Options{Width: 48, Height: 48, NormalizeSize: 1.5, StudioLighting: true},
		},
		{
			name:     "sculpt_draft",
			path:     "blob.sculpt.yaml",
			wantKind: kiln.AssetSculpt,
			opts:     stage3d.Options{Width: 48, Height: 48, Quality: kiln.QualityDraft, StudioLighting: true},
		},
		{
			name:     "cad_with_params",
			path:     "block.cad.yaml",
			wantKind: kiln.AssetCAD,
			opts: stage3d.Options{
				Width:          48,
				Height:         48,
				Params:         map[string]float64{"w": 1.2, "h": 0.8},
				StudioLighting: true,
			},
		},
		{
			name:     "assembly",
			path:     "hybrid.assembly.yaml",
			wantKind: kiln.AssetAssembly,
			opts:     stage3d.Options{Width: 48, Height: 48, Quality: kiln.QualityDraft, StudioLighting: true},
		},
	}

	f := motion.Frame{Index: 0, Count: 1, FPS: 30}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc, err := stage3d.OpenFS(fsys, tc.path, tc.opts)
			if err != nil {
				t.Fatalf("OpenFS(%s): %v", tc.path, err)
			}
			defer sc.Close()

			if sc.Kind() != tc.wantKind {
				t.Errorf("Kind() = %q, want %q", sc.Kind(), tc.wantKind)
			}
			if len(sc.Dependencies()) == 0 {
				t.Error("Dependencies() is empty")
			}
			img, err := sc.Image(f)
			if err != nil {
				t.Fatalf("Image: %v", err)
			}
			if !hasNonZeroAlpha(img.Pixels) {
				t.Errorf("rendered %s has no visible opaque pixels", tc.path)
			}
		})
	}

	// Verify CAD Params actually affect geometry bounds.
	scSmall, err := stage3d.OpenFS(fsys, "block.cad.yaml", stage3d.Options{
		Width: 32, Height: 32,
		Params: map[string]float64{"w": 0.4, "h": 0.4},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer scSmall.Close()
	scWide, err := stage3d.OpenFS(fsys, "block.cad.yaml", stage3d.Options{
		Width: 32, Height: 32,
		Params: map[string]float64{"w": 1.6, "h": 0.4},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer scWide.Close()
	bSmall, ok1, err1 := scSmall.Bounds("")
	bWide, ok2, err2 := scWide.Bounds("")
	if err1 != nil || err2 != nil || !ok1 || !ok2 {
		t.Fatalf("Bounds: small=(%v,%v) wide=(%v,%v)", ok1, err1, ok2, err2)
	}
	if bWide.Max.X-bWide.Min.X <= bSmall.Max.X-bSmall.Min.X {
		t.Errorf("wide CAD bounds X=%v not larger than small CAD bounds X=%v", bWide.Max.X-bWide.Min.X, bSmall.Max.X-bSmall.Min.X)
	}
}

func TestOpenCacheDirAndContextCancel(t *testing.T) {
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	sculptPath := filepath.Join(dir, "blob.sculpt.yaml")
	if err := os.WriteFile(sculptPath, []byte(testSculptYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	opts := stage3d.Options{
		Width:          48,
		Height:         48,
		Quality:        kiln.QualityDraft,
		CacheDir:       cacheDir,
		Device:         kiln.DeviceCPU,
		StudioLighting: true,
	}

	sc1, err := stage3d.Open(sculptPath, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer sc1.Close()
	if sc1.CacheHit() {
		t.Error("first build unexpectedly reported CacheHit() == true")
	}

	sc2, err := stage3d.Open(sculptPath, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer sc2.Close()
	if !sc2.CacheHit() {
		t.Error("second build with same CacheDir expected CacheHit() == true")
	}

	f := motion.Frame{Index: 0, Count: 1, FPS: 30}
	img1, err := sc1.Image(f)
	if err != nil {
		t.Fatal(err)
	}
	img2, err := sc2.Image(f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(img1.Pixels.Pix, img2.Pixels.Pix) {
		t.Error("cached build produced different pixels from fresh build")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := stage3d.OpenContext(ctx, sculptPath, opts); !errors.Is(err, context.Canceled) {
		t.Errorf("OpenContext with cancelled context = %v, want context.Canceled", err)
	}
}

func TestOpenBytes(t *testing.T) {
	sc, err := stage3d.OpenBytes("inline.scene.yaml", []byte(testBoxSceneYAML), nil, stage3d.Options{
		Width: 48, Height: 48, StudioLighting: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()

	if sc.Kind() != kiln.AssetScene {
		t.Errorf("Kind() = %q, want %q", sc.Kind(), kiln.AssetScene)
	}
	img, err := sc.Image(motion.Frame{Index: 0, Count: 1, FPS: 30})
	if err != nil {
		t.Fatal(err)
	}
	if !hasNonZeroAlpha(img.Pixels) {
		t.Error("OpenBytes rendered no visible pixels")
	}
}

// TestUnseenFrames checks that a frame drawn only for its text costs no 3D
// render and gets an image of the same size.
func TestUnseenFrames(t *testing.T) {
	sc, err := stage3d.OpenBytes("inline.scene.yaml", []byte(testBoxSceneYAML), nil, stage3d.Options{Width: 48, Height: 48})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()
	size := core.Size{Width: 48, Height: 48}
	var unseen, seen int
	tl := motion.Timeline{Width: 64, Height: 64, Duration: 400 * time.Millisecond, Tracks: drawn(func(d *core.Drawing, f motion.Frame) {
		img, err := sc.Image(f)
		if err != nil {
			f.Fail(err)
			return
		}
		b := img.Pixels.Bounds()
		if f.Unseen() {
			unseen++
			if b.Dx() != 1 || b.Dy() != 1 {
				t.Errorf("unseen frame %d rendered %v", f.Index, b)
			}
		} else {
			seen++
			if b.Dx() == 1 {
				t.Errorf("frame %d was not rendered", f.Index)
			}
		}
		if img.Size != size {
			t.Errorf("frame %d is %v, want %v", f.Index, img.Size, size)
		}
		d.DrawImageIn(img, 0, 0, 64, 64)
		d.SetFillColor(core.RGB(0xffffff)).FillText("Text", 8, 40, core.Font{Size: 16})
	})}
	if _, err := motion.Check(context.Background(), tl, motion.CheckOptions{}); errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	} else if err != nil {
		t.Fatal(err)
	}
	if unseen == 0 || seen == 0 {
		t.Errorf("%d frames unseen and %d seen", unseen, seen)
	}
}

func TestOrbitOrthoFocalLengthAndView(t *testing.T) {
	fsys := fstest.MapFS{
		"box.scene.yaml": {Data: []byte(testBoxSceneYAML)},
	}
	sc, err := stage3d.OpenFS(fsys, "box.scene.yaml", stage3d.Options{
		Width: 64, Height: 64, StudioLighting: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()

	f := motion.Frame{Index: 0, Count: 1, FPS: 30}

	ortho, err := sc.Image(f, stage3d.DrawOptions{
		Orbit: &stage3d.Orbit{AzimuthDeg: 35, ElevationDeg: 25, Ortho: true},
	})
	if err != nil {
		t.Fatalf("ortho orbit: %v", err)
	}
	if !hasNonZeroAlpha(ortho.Pixels) {
		t.Error("ortho orbit rendered no visible pixels")
	}

	wide, err := sc.Image(f, stage3d.DrawOptions{
		Orbit: &stage3d.Orbit{AzimuthDeg: 35, ElevationDeg: 20, Distance: 3.5, FocalLengthMM: 24},
	})
	if err != nil {
		t.Fatalf("24mm orbit: %v", err)
	}
	tele, err := sc.Image(f, stage3d.DrawOptions{
		Orbit: &stage3d.Orbit{AzimuthDeg: 35, ElevationDeg: 20, Distance: 3.5, FocalLengthMM: 85},
	})
	if err != nil {
		t.Fatalf("85mm orbit: %v", err)
	}
	if bytes.Equal(wide.Pixels.Pix, tele.Pixels.Pix) {
		t.Error("24mm and 85mm focal lengths produced identical pixels")
	}

	viewFront, err := sc.Image(f, stage3d.DrawOptions{View: kiln.ViewFront})
	if err != nil {
		t.Fatalf("ViewFront: %v", err)
	}
	viewIso, err := sc.Image(f, stage3d.DrawOptions{View: kiln.ViewIso})
	if err != nil {
		t.Fatalf("ViewIso: %v", err)
	}
	if !hasNonZeroAlpha(viewFront.Pixels) || !hasNonZeroAlpha(viewIso.Pixels) {
		t.Error("preset views rendered no visible pixels")
	}
	if bytes.Equal(viewFront.Pixels.Pix, viewIso.Pixels.Pix) {
		t.Error("ViewFront and ViewIso produced identical pixels")
	}

	if _, err := sc.Image(f, stage3d.DrawOptions{View: "invalid_view"}); err == nil {
		t.Error("expected error for invalid View preset, got nil")
	}
}

func TestRegionCropAndInspection(t *testing.T) {
	fsys := fstest.MapFS{
		"box.scene.yaml": {Data: []byte(testBoxSceneYAML)},
	}
	region := image.Rect(16, 16, 48, 48)
	sc, err := stage3d.OpenFS(fsys, "box.scene.yaml", stage3d.Options{
		Width:          64,
		Height:         64,
		Region:         region,
		StudioLighting: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()

	w, h := sc.Size()
	if w != 32 || h != 32 {
		t.Fatalf("Size() = %dx%d, want 32x32", w, h)
	}
	if len(sc.ObjectIDs()) == 0 {
		t.Error("ObjectIDs() is empty")
	}
	if len(sc.CameraIDs()) == 0 {
		t.Error("CameraIDs() is empty")
	}

	img, err := sc.Image(motion.Frame{Index: 0, Count: 1, FPS: 30})
	if err != nil {
		t.Fatal(err)
	}
	if img.Pixels.Bounds().Dx() != 32 || img.Pixels.Bounds().Dy() != 32 {
		t.Fatalf("cropped image bounds = %v, want 32x32", img.Pixels.Bounds())
	}
	if !sc.Visible("box") {
		t.Error("expected box to be visible in center region")
	}
	st := sc.Stats()
	if st.Width != 32 || st.Height != 32 || st.Triangles == 0 {
		t.Errorf("unexpected Stats(): %+v", st)
	}
}

func TestCutsceneSeekAndLoop(t *testing.T) {
	fsys := fstest.MapFS{
		"anim.scene.yaml":      {Data: []byte(testAnimSceneYAML)},
		"anim.cutscene.yaml":   {Data: []byte(testCutsceneYAML)},
		"slide.animation.yaml": {Data: []byte(testAnimationYAML)},
	}
	sc, err := stage3d.OpenFS(fsys, "anim.scene.yaml", stage3d.Options{
		Width: 64, Height: 36,
		CutscenePath: "anim.cutscene.yaml",
		CutsceneLoop: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()

	if sc.Duration() != time.Second {
		t.Fatalf("Duration() = %v, want 1s", sc.Duration())
	}

	f0 := motion.Frame{Index: 0, Exact: 0, Count: 60, FPS: 30}
	fMid := motion.Frame{Index: 15, Exact: 15, Count: 60, FPS: 30}
	fLoop := motion.Frame{Index: 30, Exact: 30, Count: 60, FPS: 30}

	img0, err := sc.Image(f0)
	if err != nil {
		t.Fatal(err)
	}
	imgMid, err := sc.Image(fMid)
	if err != nil {
		t.Fatal(err)
	}
	imgLoop, err := sc.Image(fLoop)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Equal(img0.Pixels.Pix, imgMid.Pixels.Pix) {
		t.Fatal("cutscene frame at 0s and 0.5s are identical")
	}
	if !bytes.Equal(img0.Pixels.Pix, imgLoop.Pixels.Pix) {
		t.Fatal("looped cutscene frame at 1.0s does not match 0s")
	}
}

func TestClosedSceneFailsMotionRender(t *testing.T) {
	fsys := fstest.MapFS{
		"box.scene.yaml": {Data: []byte(testBoxSceneYAML)},
	}
	sc, err := stage3d.OpenFS(fsys, "box.scene.yaml", stage3d.Options{Width: 32, Height: 32})
	if err != nil {
		t.Fatal(err)
	}
	if err := sc.Close(); err != nil {
		t.Fatal(err)
	}

	tl := motion.Timeline{
		Width: 32, Height: 32, FPS: 30,
		Tracks: drawn(func(d *core.Drawing, f motion.Frame) {
			sc.Draw(d, f, 0, 0, 32, 32)
		}),
	}
	_, err = motion.Still(tl, 0, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err == nil {
		t.Fatal("expected error when drawing closed scene, got nil")
	}
}

func TestHardwareParityWithSoftware(t *testing.T) {
	fsys := fstest.MapFS{
		"box.scene.yaml": {Data: []byte(testBoxSceneYAML)},
	}
	cases := []struct {
		name string
		opts stage3d.Options
		sess kiln.SessionOptions
	}{
		{
			name: "transparent_msaa1",
			opts: stage3d.Options{Width: 64, Height: 64, MSAA: 1, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 64, Height: 64, Transparent: true, MSAA: 1, Device: kiln.DeviceCPU},
		},
		{
			name: "transparent_msaa4",
			opts: stage3d.Options{Width: 64, Height: 64, MSAA: 4, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 64, Height: 64, Transparent: true, MSAA: 4, Device: kiln.DeviceCPU},
		},
		{
			name: "opaque_msaa1",
			opts: stage3d.Options{Width: 64, Height: 64, Opaque: true, MSAA: 1, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 64, Height: 64, Transparent: false, MSAA: 1, Device: kiln.DeviceCPU},
		},
		{
			name: "opaque_ss2",
			opts: stage3d.Options{Width: 48, Height: 48, Opaque: true, MSAA: 1, SS: 2, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 48, Height: 48, Transparent: false, MSAA: 1, SS: 2, Device: kiln.DeviceCPU},
		},
		{
			name: "opaque_ss3",
			opts: stage3d.Options{Width: 32, Height: 32, Opaque: true, MSAA: 1, SS: 3, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 32, Height: 32, Transparent: false, MSAA: 1, SS: 3, Device: kiln.DeviceCPU},
		},
		{
			name: "opaque_fxaa",
			opts: stage3d.Options{Width: 64, Height: 64, Opaque: true, MSAA: 1, FXAA: kiln.FXAAOn, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 64, Height: 64, Transparent: false, MSAA: 1, FXAA: kiln.FXAAOn, Device: kiln.DeviceCPU},
		},
		{
			name: "transparent_ss2_fxaa",
			opts: stage3d.Options{Width: 48, Height: 48, MSAA: 1, SS: 2, FXAA: kiln.FXAAOn, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 48, Height: 48, Transparent: true, MSAA: 1, SS: 2, FXAA: kiln.FXAAOn, Device: kiln.DeviceCPU},
		},
		{
			name: "clay",
			opts: stage3d.Options{Width: 64, Height: 64, Shading: kiln.ShadingClay, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 64, Height: 64, Transparent: true, Shading: kiln.ShadingClay, Device: kiln.DeviceCPU},
		},
	}

	f := motion.Frame{Index: 0, Exact: 0, Count: 30, FPS: 30}
	orbit := stage3d.DrawOptions{Orbit: &stage3d.Orbit{AzimuthDeg: 35, ElevationDeg: 22}}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc, err := stage3d.OpenFS(fsys, "box.scene.yaml", tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			defer sc.Close()

			hwImg, err := sc.Image(f, orbit)
			if err != nil {
				t.Fatal(err)
			}

			// Render the exact same scene via Kiln's CPU software renderer.
			ksc, _, err := kiln.LoadSceneFS(fsys, "box.scene.yaml", kiln.SceneOptions{StudioLighting: true})
			if err != nil {
				t.Fatal(err)
			}
			ksess, err := kiln.NewSession(ksc, tc.sess)
			if err != nil {
				t.Fatal(err)
			}
			defer ksess.Close()

			bounds, ok, err := ksc.Bounds("")
			if err != nil || !ok {
				t.Fatalf("bounds: ok=%v err=%v", ok, err)
			}
			cam := kiln.OrbitCamera(bounds, 35, 22, 0, 40, float32(tc.opts.Width)/float32(tc.opts.Height))
			swImg, _, err := ksess.Render(cam)
			if err != nil {
				t.Fatal(err)
			}

			if hwImg.Pixels.Bounds() != swImg.Bounds() {
				t.Fatalf("bounds mismatch: hw=%v sw=%v", hwImg.Pixels.Bounds(), swImg.Bounds())
			}

			var sumDiff, total int64
			var bigDiff int
			b := swImg.Bounds()
			for y := b.Min.Y; y < b.Max.Y; y++ {
				for x := b.Min.X; x < b.Max.X; x++ {
					d := diffRGBA(hwImg.Pixels.RGBAAt(x, y), swImg.RGBAAt(x, y))
					sumDiff += int64(d)
					total++
					if d > 16 {
						bigDiff++
					}
				}
			}
			meanDiff := float64(sumDiff) / float64(total)
			// Hardware and software rasterizers can differ slightly along silhouette edges.
			if meanDiff > 3.0 {
				t.Errorf("mean pixel channel diff = %.2f (bigDiff=%d/%d), want <= 3.0", meanDiff, bigDiff, total)
			}
			if float64(bigDiff)/float64(total) > 0.05 {
				t.Errorf("too many divergent pixels: %d/%d (%.1f%%)", bigDiff, total, 100*float64(bigDiff)/float64(total))
			}
		})
	}
}

func TestFallbackLookdevShading(t *testing.T) {
	fsys := fstest.MapFS{
		"box.scene.yaml": {Data: []byte(testBoxSceneYAML)},
	}
	cases := []struct {
		name string
		opts stage3d.Options
	}{
		{
			name: "matcap",
			opts: stage3d.Options{Width: 48, Height: 48, Shading: kiln.ShadingMatcap, Matcap: kiln.MatcapClay},
		},
		{
			name: "weights",
			opts: stage3d.Options{Width: 48, Height: 48, Shading: kiln.ShadingWeights},
		},
		{
			name: "falsecolor",
			opts: stage3d.Options{Width: 48, Height: 48, Opaque: true, ToneMap: kiln.ToneMapFalseColor},
		},
		{
			name: "depth_range",
			opts: stage3d.Options{Width: 48, Height: 48, Shading: kiln.ShadingDepth, DepthNear: 1, DepthFar: 8},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc, err := stage3d.OpenFS(fsys, "box.scene.yaml", tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			defer sc.Close()

			img, err := sc.Image(motion.Frame{Index: 0, Count: 1, FPS: 30})
			if err != nil {
				t.Fatal(err)
			}
			if img.Pixels == nil || img.Pixels.Bounds().Dx() != 48 || img.Pixels.Bounds().Dy() != 48 {
				t.Fatalf("unexpected image bounds: %v", img.Pixels)
			}
		})
	}
}

func TestDeviceCPUSelection(t *testing.T) {
	fsys := fstest.MapFS{
		"box.scene.yaml": {Data: []byte(testBoxSceneYAML)},
	}
	sc, err := stage3d.OpenFS(fsys, "box.scene.yaml", stage3d.Options{
		Width: 32, Height: 32, Device: kiln.DeviceCPU,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()

	if dev := sc.Device(); dev.Device != kiln.DeviceCPU || dev.Backend != "software" {
		t.Fatalf("Device() = %+v, want cpu/software", dev)
	}
}

func hasNonZeroAlpha(img *image.RGBA) bool {
	if img == nil {
		return false
	}
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 0 {
			return true
		}
	}
	return false
}

func diffRGBA(a, b color.RGBA) int {
	d := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return max(d(a.R, b.R), d(a.G, b.G), d(a.B, b.B), d(a.A, b.A))
}

// drawn is one track drawn by draw from the first frame to the last.
func drawn(draw motion.Draw) []motion.Track {
	return []motion.Track{{Clips: []motion.Clip{{Source: draw}}}}
}
