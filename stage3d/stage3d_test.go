package stage3d_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nsgo-dev/kiln-app/apps/kiln/pkg/kiln"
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

	bg := core.RGB(0x204080)
	comp := motion.Composition{
		Width: 64, Height: 64, FPS: 30, Frames: 1,
		Background: bg,
		Draw: func(d *core.Drawing, f motion.Frame) {
			sc.Draw(d, f, 0, 0, float32(f.Size.Width), float32(f.Size.Height))
		},
	}
	img, err := motion.Still(comp, 0, motion.Options{})
	if errors.Is(err, motion.ErrNoRenderer) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}

	// Corner should show the 2D composition's background through the transparent 3D sky.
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

	comp := motion.Composition{
		Width: 32, Height: 32, FPS: 30, Frames: 1,
		Draw: func(d *core.Drawing, f motion.Frame) {
			sc.Draw(d, f, 0, 0, 32, 32)
		},
	}
	_, err = motion.Still(comp, 0, motion.Options{})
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
			sess: kiln.SessionOptions{Width: 64, Height: 64, Transparent: true, MSAA: 1},
		},
		{
			name: "transparent_msaa4",
			opts: stage3d.Options{Width: 64, Height: 64, MSAA: 4, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 64, Height: 64, Transparent: true, MSAA: 4},
		},
		{
			name: "opaque_msaa1",
			opts: stage3d.Options{Width: 64, Height: 64, Opaque: true, MSAA: 1, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 64, Height: 64, Transparent: false, MSAA: 1},
		},
		{
			name: "opaque_ss2",
			opts: stage3d.Options{Width: 48, Height: 48, Opaque: true, MSAA: 1, SS: 2, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 48, Height: 48, Transparent: false, MSAA: 1, SS: 2},
		},
		{
			name: "opaque_ss3",
			opts: stage3d.Options{Width: 32, Height: 32, Opaque: true, MSAA: 1, SS: 3, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 32, Height: 32, Transparent: false, MSAA: 1, SS: 3},
		},
		{
			name: "opaque_fxaa",
			opts: stage3d.Options{Width: 64, Height: 64, Opaque: true, MSAA: 1, FXAA: kiln.FXAAOn, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 64, Height: 64, Transparent: false, MSAA: 1, FXAA: kiln.FXAAOn},
		},
		{
			name: "transparent_ss2_fxaa",
			opts: stage3d.Options{Width: 48, Height: 48, MSAA: 1, SS: 2, FXAA: kiln.FXAAOn, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 48, Height: 48, Transparent: true, MSAA: 1, SS: 2, FXAA: kiln.FXAAOn},
		},
		{
			name: "clay",
			opts: stage3d.Options{Width: 64, Height: 64, Shading: kiln.ShadingClay, StudioLighting: true},
			sess: kiln.SessionOptions{Width: 64, Height: 64, Transparent: true, Shading: kiln.ShadingClay},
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

			// Render the exact same scene via Kiln's software renderer.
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
	sc, err := stage3d.OpenFS(fsys, "box.scene.yaml", stage3d.Options{
		Width:   48,
		Height:  48,
		Shading: kiln.ShadingMatcap,
		Matcap:  kiln.MatcapClay,
	})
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

var _ = image.Rect
