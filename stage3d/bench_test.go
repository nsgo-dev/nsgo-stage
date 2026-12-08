package stage3d_test

import (
	"testing"
	"testing/fstest"

	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo-stage/stage3d"
)

func BenchmarkRender720MSAA4(b *testing.B) {
	fsys := fstest.MapFS{
		"box.scene.yaml": {Data: []byte(testBoxSceneYAML)},
	}
	sc, err := stage3d.OpenFS(fsys, "box.scene.yaml", stage3d.Options{
		Width:          720,
		Height:         720,
		MSAA:           4,
		StudioLighting: true,
	})
	if err != nil {
		b.Fatal(err)
	}
	defer sc.Close()

	// Warm up one frame so shader compilation / first-frame setup is excluded.
	f0 := motion.Frame{Index: 0, Exact: 0, Count: 120, FPS: 30}
	if _, err := sc.Image(f0, stage3d.DrawOptions{
		Orbit: &stage3d.Orbit{AzimuthDeg: 25, ElevationDeg: 18},
	}); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f := motion.Frame{Index: i, Exact: float64(i), Count: 120, FPS: 30}
		az := float32(25 + float64(i)*3)
		if _, err := sc.Image(f, stage3d.DrawOptions{
			Orbit: &stage3d.Orbit{AzimuthDeg: az, ElevationDeg: 18},
		}); err != nil {
			b.Fatal(err)
		}
	}
}
