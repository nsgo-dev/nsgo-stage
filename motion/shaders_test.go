package motion

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// TestShadersCompile compiles every shader, as a frame does only for those it
// draws with and WGSL is checked no sooner.
func TestShadersCompile(t *testing.T) {
	compile := func(name, src string) {
		t.Helper()
		if _, err := compileWGSLCached(src); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, src := range map[string]string{
		"downsample": downsampleWGSL, "layer": layerWGSL, "blur": blurWGSL, "backdrop": backdropWGSL,
		"glass": glassWGSL, "limit": limitWGSL, "fine": fineWGSL, "sdf2d": sdf2dWGSL, "poly2d": poly2dWGSL,
		"sdf2dGrad": sdf2dGradWGSL, "poly2dGrad": poly2dGradWGSL, "output": outputWGSL(1), "output of samples": outputWGSL(4),
	} {
		compile(name, src)
	}
	for kind := transFade; kind < transCustomShader; kind++ {
		if body := builtinTransitionWGSL(kind); body != "" {
			compile("transition", wrapTransitionWGSL(body))
		}
	}
	for blend := range groupBlends {
		compile("group", groupShader{blend: blend}.wgsl())
	}
	compile("group", groupShader{filters: true, bright: true, light: true, shadow: true, mask: true, blend: core.CompositeSourceOver}.wgsl())
	compile("group", groupShader{mask: true, luminance: true}.wgsl())
	compile("grade", gradeShader{}.wgsl())
	for _, cube := range []bool{false, true} {
		k := gradeShader{filters: true, light: true, gamma: true, mix: true, luts: maxTables, vignette: true, grain: true, stretch: cube}
		for i := range k.cubes {
			k.cubes[i] = cube
		}
		compile("grade", k.wgsl())
	}
}
