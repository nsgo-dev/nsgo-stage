// Package stage3d renders 3D scenes and models into NSGo Stage video frames
// using Kiln's scene loader and NSGo's headless hardware GPU renderer (with
// automatic fallback to Kiln's software renderer when no hardware GPU is
// available).
//
// Open a scene (*.scene.yaml) or standalone 3D model (.glb, .gltf, .obj, .stl)
// before rendering, call Draw or Image inside motion.Composition.Draw, and
// Close when done. By default, frames render with a transparent background
// (preserving sky IBL lighting) as premultiplied sRGB RGBA images ready to
// composite over 2D motion graphics, gradients, and Liquid Glass.
package stage3d

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/kiln-app/apps/kiln/pkg/kiln"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

// Options configures Open, OpenFS, OpenModel, and OpenModelFS.
type Options struct {
	// Width and Height are the rendered 3D image dimensions in pixels.
	// Both must be positive.
	Width, Height int

	// Opaque keeps the scene's sky and clear color in the output image.
	// By default (false), the background is left at alpha 0 while sky IBL
	// still lights surfaces, ready for compositing over 2D layers.
	Opaque bool

	// MSAA is the multisample count: 0 follows the scene, or 1 / 4.
	MSAA int
	// SS is the integer supersampling factor in 1..3 (0 means 1).
	SS int
	// FXAA controls the CPU FXAA pass (Auto, On, or Off).
	FXAA kiln.FXAAMode
	// ShadowRes overrides directional/spot shadow map resolution (power of
	// two; 0 uses Kiln's default).
	ShadowRes int
	// FogShadowSamples sets light-shaft shadow samples per local fog volume
	// ray (0..8).
	FogShadowSamples int

	// Shading selects the shading mode (default kiln.ShadingLit).
	Shading string
	// Matcap selects the MatCap preset when Shading is kiln.ShadingMatcap.
	Matcap string
	// ExposureSet enables ExposureEV as a color-management override.
	ExposureSet bool
	// ExposureEV overrides scene exposure in EV when ExposureSet is true.
	ExposureEV float32
	// ToneMap overrides scene tone mapping ("none", "reinhard", "aces",
	// "neutral", "agx", or "falsecolor").
	ToneMap string
	// Gamma overrides output display gamma when > 0.
	Gamma float32

	// Camera selects the named camera object in a *.scene.yaml file.
	Camera string
	// StudioLighting replaces scene lights with Kiln's 3-point studio rig.
	StudioLighting bool
	// Isolate restricts visible drawables to these object IDs and subtrees.
	Isolate []string
	// Hide excludes these object IDs and their subtrees.
	Hide []string
	// BakeProbes bakes unbaked reflection probes and light probe grids.
	BakeProbes bool
	// ProbeCacheDir overrides the disk cache directory when BakeProbes is
	// true ("-" disables disk caching).
	ProbeCacheDir string

	// Model-loading options (used by OpenModel and OpenModelFS):

	// NoCenter disables horizontal centering of an imported standalone model.
	NoCenter bool
	// NoGround disables grounding the bottom of an imported model at Y=0.
	NoGround bool
	// Floor adds a neutral ground plane under an imported standalone model.
	Floor bool
	// NormalizeSize, when > 0, uniformly scales an imported model so its
	// largest dimension equals NormalizeSize metres.
	NormalizeSize float64

	// CutscenePath optionally loads a *.cutscene.yaml animation bound to the
	// scene (resolved from fsys in OpenFS).
	CutscenePath string
	// CutsceneLoop repeats the cutscene seamlessly when played past its end.
	CutsceneLoop bool
	// CutsceneFPS sets the cutscene frame rate (0 means kiln.DefaultFPS).
	CutsceneFPS int
}

// Orbit positions a perspective camera around Target (or the whole scene when
// Target is empty) in spherical coordinates.
type Orbit struct {
	// Target is an optional object ID to orbit around; empty orbits the
	// entire scene.
	Target string
	// AzimuthDeg is the horizontal angle in degrees (0 = +Z front, 90 = +X right).
	AzimuthDeg float32
	// ElevationDeg is the vertical angle in degrees (-89..89).
	ElevationDeg float32
	// Distance is the orbit radius in metres; 0 auto-frames the target bounds.
	Distance float32
	// FOVDeg is the vertical field of view in degrees; 0 uses 40 degrees.
	FOVDeg float32
}

// DrawOptions configures how Scene.Image and Scene.Draw render a frame.
type DrawOptions struct {
	// Camera overrides the camera for this frame. When nil, Orbit is used if
	// non-nil, then the cutscene camera (if active), then the scene's active
	// camera.
	Camera *kiln.Camera
	// Orbit builds a perspective orbit camera for this frame when Camera is nil.
	Orbit *Orbit
	// Start offsets cutscene playback time.
	Start time.Duration
	// Loop repeats the cutscene from Start when true (also enabled if the
	// Scene was opened with CutsceneLoop).
	Loop bool
}

type cacheKey struct {
	pose     time.Duration
	hasOrbit bool
	orbit    Orbit
}

type cachedBounds struct {
	aabb kiln.AABB
	ok   bool
}

// Scene is a loaded 3D scene or model with a reusable headless renderer.
// Open scenes before rendering and close them after.
type Scene struct {
	sc     *kiln.Scene
	cs     *kiln.Cutscene
	rend   renderer
	width  int
	height int
	loop   bool

	mu          sync.Mutex
	hasCache    bool
	lastKey     cacheKey
	lastImg     core.ImageSource
	boundsCache map[string]cachedBounds
}

var imageVersion atomic.Uint64

// Open loads a *.scene.yaml file from disk, optionally binds Options.CutscenePath,
// and opens a reusable headless rendering session.
func Open(scenePath string, opts Options) (*Scene, error) {
	sc, ds, err := kiln.LoadScene(scenePath, opts.sceneOptions())
	if err := checkLoad("scene", scenePath, ds, err); err != nil {
		return nil, err
	}
	var cs *kiln.Cutscene
	if opts.CutscenePath != "" {
		cs, ds, err = kiln.LoadCutscene(opts.CutscenePath, sc, opts.cutsceneOptions())
		if err := checkLoad("cutscene", opts.CutscenePath, ds, err); err != nil {
			return nil, err
		}
	}
	return New(sc, cs, opts.sessionOptions(), opts.CutsceneLoop)
}

// OpenFS loads a *.scene.yaml file (and optional Options.CutscenePath) from fsys
// and opens a reusable headless rendering session.
func OpenFS(fsys fs.FS, scenePath string, opts Options) (*Scene, error) {
	sc, ds, err := kiln.LoadSceneFS(fsys, scenePath, opts.sceneOptions())
	if err := checkLoad("scene", scenePath, ds, err); err != nil {
		return nil, err
	}
	var cs *kiln.Cutscene
	if opts.CutscenePath != "" {
		cs, ds, err = kiln.LoadCutsceneFS(fsys, opts.CutscenePath, sc, opts.cutsceneOptions())
		if err := checkLoad("cutscene", opts.CutscenePath, ds, err); err != nil {
			return nil, err
		}
	}
	return New(sc, cs, opts.sessionOptions(), opts.CutsceneLoop)
}

// OpenModel loads a standalone .glb, .gltf, .obj, or .stl model from disk with
// automatic framing, grounding, and optional scale normalization, and opens a
// reusable headless rendering session.
func OpenModel(modelPath string, opts Options) (*Scene, error) {
	sc, ds, err := kiln.LoadModel(modelPath, opts.modelOptions())
	if err := checkLoad("model", modelPath, ds, err); err != nil {
		return nil, err
	}
	return New(sc, nil, opts.sessionOptions(), false)
}

// OpenModelFS loads a standalone .glb, .gltf, .obj, or .stl model from fsys
// and opens a reusable headless rendering session.
func OpenModelFS(fsys fs.FS, modelPath string, opts Options) (*Scene, error) {
	sc, ds, err := kiln.LoadModelFS(fsys, modelPath, opts.modelOptions())
	if err := checkLoad("model", modelPath, ds, err); err != nil {
		return nil, err
	}
	return New(sc, nil, opts.sessionOptions(), false)
}

// New wraps an already-loaded kiln.Scene and optional kiln.Cutscene in a
// reusable rendering session. It uses NSGo's hardware GPU renderer when
// available and falls back to Kiln's software renderer otherwise.
func New(sc *kiln.Scene, cs *kiln.Cutscene, opts kiln.SessionOptions, loop ...bool) (*Scene, error) {
	if sc == nil {
		return nil, errors.New("stage3d: nil scene")
	}
	var rend renderer
	if hw, err := newHardwareSession(sc, opts); err == nil {
		rend = hw
	} else if errors.Is(err, errHardwareUnsupported) {
		sess, err := kiln.NewSession(sc, opts)
		if err != nil {
			return nil, fmt.Errorf("stage3d: %w", err)
		}
		rend = &kilnRenderer{sess: sess}
	} else {
		return nil, err
	}
	var doLoop bool
	if len(loop) > 0 {
		doLoop = loop[0]
	} else if cs != nil {
		doLoop = cs.Loop()
	}
	return &Scene{
		sc:     sc,
		cs:     cs,
		rend:   rend,
		width:  opts.Width,
		height: opts.Height,
		loop:   doLoop,
	}, nil
}

// Close releases the underlying headless rendering session.
func (s *Scene) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rend == nil {
		return nil
	}
	err := s.rend.Close()
	s.rend = nil
	return err
}

// Size returns the rendered 3D image dimensions in pixels.
func (s *Scene) Size() (width, height int) {
	if s == nil {
		return 0, 0
	}
	return s.width, s.height
}

// Duration returns the bound cutscene's length, or 0 when no cutscene is bound.
func (s *Scene) Duration() time.Duration {
	if s == nil || s.cs == nil {
		return 0
	}
	return s.cs.Length()
}

// Scene returns the underlying kiln.Scene for advanced inspection or camera setup.
func (s *Scene) Scene() *kiln.Scene {
	if s == nil {
		return nil
	}
	return s.sc
}

// Cutscene returns the bound kiln.Cutscene, or nil when none is bound.
func (s *Scene) Cutscene() *kiln.Cutscene {
	if s == nil {
		return nil
	}
	return s.cs
}

// Bounds returns the world-space AABB of objectID (or the entire visible scene
// when objectID is "").
func (s *Scene) Bounds(objectID string) (kiln.AABB, bool, error) {
	if s == nil || s.sc == nil {
		return kiln.AABB{}, false, errors.New("stage3d: nil scene")
	}
	return s.sc.Bounds(objectID)
}

// Image renders the 3D scene at f's time and returns it as a premultiplied
// core.ImageSource suitable for core.Drawing.DrawImageIn or motion.Frame.Draw3D.
func (s *Scene) Image(f motion.Frame, opts ...DrawOptions) (core.ImageSource, error) {
	if s == nil {
		return core.ImageSource{}, errors.New("stage3d: nil scene")
	}
	var o DrawOptions
	if len(opts) > 0 {
		o = opts[0]
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rend == nil {
		return core.ImageSource{}, errors.New("stage3d: scene is closed")
	}

	var poseTime time.Duration
	if s.cs != nil {
		poseTime = s.cutsceneAt(seconds(f.Seconds()), o)
	}

	var key cacheKey
	cacheable := o.Camera == nil
	if cacheable {
		key.pose = poseTime
		if o.Orbit != nil {
			key.hasOrbit = true
			key.orbit = *o.Orbit
		}
		if s.hasCache && s.lastKey == key && s.lastImg.Pixels != nil {
			return s.lastImg, nil
		}
	}

	if s.cs != nil {
		s.cs.Seek(poseTime)
	}

	cam, err := s.resolveCamera(poseTime, o)
	if err != nil {
		return core.ImageSource{}, err
	}

	rgba, err := s.rend.Render(cam)
	if err != nil {
		return core.ImageSource{}, fmt.Errorf("stage3d: render: %w", err)
	}

	src := core.ImageSource{
		Pixels:  rgba,
		Version: imageVersion.Add(1),
		Size:    core.Size{Width: core.Points(s.width), Height: core.Points(s.height)},
	}
	if cacheable {
		s.lastKey = key
		s.lastImg = src
		s.hasCache = true
	}
	return src, nil
}

// Draw renders the 3D scene at f's time and draws it into d in the rectangle
// (x, y, w, h) in points. A render failure fails the motion render via f.Fail.
func (s *Scene) Draw(d *core.Drawing, f motion.Frame, x, y, w, h float32, opts ...DrawOptions) {
	if s == nil || d == nil {
		return
	}
	img, err := s.Image(f, opts...)
	if err != nil {
		f.Fail(fmt.Errorf("stage3d: at %v: %w", f.Time(), err))
		return
	}
	d.DrawImageIn(img, x, y, w, h)
}

func (s *Scene) cutsceneAt(t time.Duration, o DrawOptions) time.Duration {
	t = max(t, 0) + o.Start
	length := s.cs.Length()
	if length <= 0 {
		return 0
	}
	if (o.Loop || s.loop) && length > o.Start {
		span := length - o.Start
		return o.Start + (t-o.Start)%span
	}
	if t > length {
		return length
	}
	return t
}

func (s *Scene) resolveCamera(poseTime time.Duration, o DrawOptions) (*kiln.Camera, error) {
	if o.Camera != nil {
		return o.Camera, nil
	}
	aspect := float32(s.width) / float32(s.height)
	if o.Orbit != nil {
		bounds, ok, err := s.targetBoundsLocked(o.Orbit.Target)
		if err != nil {
			return nil, fmt.Errorf("stage3d: bounds %q: %w", o.Orbit.Target, err)
		}
		if !ok {
			return nil, fmt.Errorf("stage3d: no visible geometry for target %q", o.Orbit.Target)
		}
		fov := o.Orbit.FOVDeg
		if fov <= 0 {
			fov = 40
		}
		return kiln.OrbitCamera(bounds, o.Orbit.AzimuthDeg, o.Orbit.ElevationDeg, o.Orbit.Distance, fov, aspect), nil
	}
	if s.cs != nil {
		if cam, ok := s.cs.Camera(poseTime); ok {
			return cam, nil
		}
	}
	cam, ok := s.rend.Camera()
	if !ok {
		return nil, errors.New("stage3d: scene has no active camera")
	}
	return cam, nil
}

func (s *Scene) targetBoundsLocked(target string) (kiln.AABB, bool, error) {
	if s.cs == nil {
		if cb, hit := s.boundsCache[target]; hit {
			return cb.aabb, cb.ok, nil
		}
	}
	bounds, ok, err := s.sc.Bounds(target)
	if err != nil {
		return kiln.AABB{}, false, err
	}
	if s.cs == nil {
		if s.boundsCache == nil {
			s.boundsCache = make(map[string]cachedBounds)
		}
		s.boundsCache[target] = cachedBounds{aabb: bounds, ok: ok}
	}
	return bounds, ok, nil
}

func (o Options) sceneOptions() kiln.SceneOptions {
	return kiln.SceneOptions{
		Camera:         o.Camera,
		StudioLighting: o.StudioLighting,
		Isolate:        o.Isolate,
		Hide:           o.Hide,
		BakeProbes:     o.BakeProbes,
		ProbeCacheDir:  o.ProbeCacheDir,
	}
}

func (o Options) modelOptions() kiln.ModelOptions {
	return kiln.ModelOptions{
		NoCenter:       o.NoCenter,
		NoGround:       o.NoGround,
		Floor:          o.Floor,
		NormalizeSize:  o.NormalizeSize,
		StudioLighting: o.StudioLighting,
	}
}

func (o Options) cutsceneOptions() kiln.CutsceneOptions {
	var aspect float32
	if o.Width > 0 && o.Height > 0 {
		aspect = float32(o.Width) / float32(o.Height)
	}
	return kiln.CutsceneOptions{
		FPS:    o.CutsceneFPS,
		Loop:   o.CutsceneLoop,
		Aspect: aspect,
	}
}

func (o Options) sessionOptions() kiln.SessionOptions {
	return kiln.SessionOptions{
		Width:            o.Width,
		Height:           o.Height,
		Transparent:      !o.Opaque,
		MSAA:             o.MSAA,
		SS:               o.SS,
		FXAA:             o.FXAA,
		ShadowRes:        o.ShadowRes,
		FogShadowSamples: o.FogShadowSamples,
		Shading:          o.Shading,
		Matcap:           o.Matcap,
		ExposureSet:      o.ExposureSet,
		ExposureEV:       o.ExposureEV,
		ToneMap:          o.ToneMap,
		Gamma:            o.Gamma,
	}
}

func checkLoad(kind, path string, ds []kiln.Diagnostic, err error) error {
	if err != nil {
		if msg := formatErrorDiags(ds); msg != "" {
			return fmt.Errorf("stage3d: load %s %q: %w (%s)", kind, path, err, msg)
		}
		return fmt.Errorf("stage3d: load %s %q: %w", kind, path, err)
	}
	if kiln.HasErrors(ds) {
		return fmt.Errorf("stage3d: load %s %q: %s", kind, path, formatErrorDiags(ds))
	}
	return nil
}

func formatErrorDiags(ds []kiln.Diagnostic) string {
	var parts []string
	for _, d := range ds {
		if d.Severity == kiln.SeverityError {
			parts = append(parts, d.String())
		}
	}
	return strings.Join(parts, "; ")
}

func seconds(s float64) time.Duration {
	return time.Duration(math.Round(s * float64(time.Second)))
}
