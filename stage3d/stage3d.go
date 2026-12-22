// Package stage3d renders 3D scenes, procedural assets, and models into NSGo
// Stage video frames using Kiln's headless 3D builder, deterministic cutscene
// player, and hardware-accelerated renderer.
//
// Open any Kiln-supported asset (*.scene.yaml, *.sculpt.yaml, *.cad.yaml,
// *.assembly.yaml, .glb, .gltf, .obj, or .stl) before rendering, call Draw or
// Image inside motion.Composition.Draw, and Close when done. By default,
// frames render on the hardware GPU (falling back to the CPU automatically
// when no hardware GPU is available) with a transparent background (preserving
// sky IBL lighting) as premultiplied sRGB RGBA images ready to composite over
// 2D motion graphics, gradients, and Liquid Glass.
package stage3d

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kiln"
	_ "github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kiln/gpu"
	"github.com/nsgo-dev/nsgo-stage/motion"
	"github.com/nsgo-dev/nsgo/core"
)

// Options configures Open, OpenContext, OpenFS, OpenFSContext, OpenBytes,
// OpenModel, and OpenModelFS.
type Options struct {
	// Width and Height are the rendered 3D image dimensions in pixels.
	// Both must be positive.
	Width, Height int

	// Opaque keeps the scene's sky and clear color in the output image.
	// By default (false), the background is left at alpha 0 while sky IBL
	// still lights surfaces, ready for compositing over 2D layers.
	Opaque bool

	// Device selects the render device: kiln.DeviceAuto (default when empty,
	// using the hardware GPU when available and falling back to the CPU),
	// kiln.DeviceGPU (hardware GPU required; fails with kiln.ErrNoHardwareGPU
	// when unavailable), or kiln.DeviceCPU (software GPU, bit-exact within one
	// GOARCH).
	Device string

	// MSAA is the multisample count: 0 follows the scene, or 1 / 4.
	MSAA int
	// SS is the integer supersampling factor in 1..3 (0 means 1).
	SS int
	// FXAA controls the FXAA post pass (FXAAAuto, FXAAOn, or FXAAOff).
	FXAA kiln.FXAAMode
	// ShadowRes overrides directional/spot shadow map resolution (power of
	// two; 0 uses Kiln's default).
	ShadowRes int
	// FogShadowSamples sets light-shaft shadow samples per local fog volume
	// ray (0..8).
	FogShadowSamples int

	// Region optionally crops rendering to a sub-rectangle of Width x Height
	// while preserving full-frame projection, LOD, and shadows.
	Region image.Rectangle
	// DepthNear and DepthFar optionally override the linear depth range when
	// Shading is kiln.ShadingDepth.
	DepthNear, DepthFar float32

	// Shading selects the shading mode (default kiln.ShadingLit). Supports
	// lit, clay, unlit, depth, normal, id, face-orientation, uv, matcap, ao,
	// and weights (kiln.Shading*).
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

	// Camera selects the named camera ID in a *.scene.yaml file (including
	// embedded glTF cameras as "<object>/<name>" or "<object>/#<index>").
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

	// Staging options for non-scene assets (models, sculpts, CAD, assemblies):

	// NoCenter disables horizontal centering of a non-scene asset.
	NoCenter bool
	// NoGround disables grounding the bottom of a non-scene asset at Y=0.
	NoGround bool
	// Floor adds a neutral ground plane under a non-scene asset.
	Floor bool
	// NormalizeSize, when > 0, uniformly scales a non-scene asset so its
	// largest dimension equals NormalizeSize metres.
	NormalizeSize float64

	// Asset build & cache options (for sculpts, CAD, assemblies, and models):

	// Quality selects full fidelity (default, kiln.QualityFull) or fast coarse
	// previews (kiln.QualityDraft) for procedural assets.
	Quality kiln.BuildQuality
	// Params overrides top-level parameters of a *.cad.yaml, *.sculpt.yaml, or
	// *.assembly.yaml file, in the file's units.
	Params map[string]float64
	// Seed overrides the top-level seed of a *.sculpt.yaml or *.assembly.yaml
	// file.
	Seed *int64
	// CacheDir enables a content-addressed on-disk build cache in this
	// directory for procedural assets and models.
	CacheDir string
	// CacheMaxBytes bounds CacheDir via LRU eviction (<= 0 uses
	// kiln.DefaultCacheMaxBytes).
	CacheMaxBytes int64

	// CutscenePath optionally loads a *.cutscene.yaml animation bound to the
	// scene (resolved from fsys in OpenFS / OpenFSContext / OpenBytes).
	CutscenePath string
	// CutsceneLoop repeats the cutscene seamlessly when played past its end.
	CutsceneLoop bool
	// CutsceneFPS sets the cutscene frame rate (0 means kiln.DefaultFPS).
	CutsceneFPS int
}

// Orbit positions a perspective or orthographic camera around Target (or the
// whole scene when Target is empty) in spherical coordinates.
type Orbit struct {
	// Target is an optional object ID to orbit around; empty orbits the
	// entire scene.
	Target string
	// AzimuthDeg is the horizontal angle in degrees (0 = +Z front, 90 = +X right).
	AzimuthDeg float32
	// ElevationDeg is the vertical angle in degrees (-89..89).
	ElevationDeg float32
	// Distance is the orbit radius in metres; 0 auto-frames the target bounds.
	// Ignored when Ortho is true.
	Distance float32
	// FOVDeg is the vertical field of view in degrees; 0 uses 40 degrees.
	// Overridden by FocalLengthMM when FocalLengthMM > 0; ignored when Ortho
	// is true.
	FOVDeg float32
	// Ortho uses an orthographic camera with a constant bounding-sphere height
	// across directions so scale stays identical as the camera orbits.
	Ortho bool
	// FocalLengthMM, when > 0, sets the vertical field of view from a 35mm
	// full-frame focal length in millimetres (e.g. 35, 50, 85). Ignored when
	// Ortho is true.
	FocalLengthMM float64
}

// DrawOptions configures how Scene.Image and Scene.Draw render a frame.
type DrawOptions struct {
	// Camera overrides the camera for this frame. When nil, Orbit is used if
	// non-nil, then View if non-empty, then the cutscene camera (if active),
	// then the scene's active camera.
	Camera *kiln.Camera
	// Orbit builds a perspective or orthographic orbit camera for this frame
	// when Camera is nil.
	Orbit *Orbit
	// View selects a standard viewpoint preset ("front", "back", "right",
	// "left", "top", "bottom", or "iso", matching kiln.View*) framing Target
	// (or the whole scene) when Camera and Orbit are nil.
	View string
	// Target is an optional object ID framed by View; empty frames the entire
	// visible scene.
	Target string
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
	view     string
	target   string
}

type cachedBounds struct {
	aabb kiln.AABB
	ok   bool
}

type sceneMeta struct {
	kind     kiln.AssetKind
	diags    []kiln.Diagnostic
	deps     []string
	cacheHit bool
}

// Scene is a loaded 3D scene, procedural asset, or model with a reusable
// headless renderer. Open scenes before rendering and close them after.
type Scene struct {
	sc         *kiln.Scene
	cs         *kiln.Cutscene
	sess       *kiln.Session
	device     kiln.DeviceInfo
	width      int
	height     int
	fullWidth  int
	fullHeight int
	loop       bool
	kind       kiln.AssetKind
	diags      []kiln.Diagnostic
	deps       []string
	cacheHit   bool

	mu          sync.Mutex
	hasCache    bool
	lastKey     cacheKey
	lastImg     core.ImageSource
	lastStats   kiln.FrameStats
	boundsCache map[string]cachedBounds
}

var imageVersion atomic.Uint64

// Open loads any Kiln-supported asset from disk (*.scene.yaml, *.sculpt.yaml,
// *.cad.yaml, *.assembly.yaml, .glb, .gltf, .obj, or .stl), optionally binds
// Options.CutscenePath, and opens a reusable headless rendering session.
func Open(assetPath string, opts Options) (*Scene, error) {
	return OpenContext(context.Background(), assetPath, opts)
}

// OpenContext is like Open with context cancellation during asset building.
func OpenContext(ctx context.Context, assetPath string, opts Options) (*Scene, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var (
		sc   *kiln.Scene
		meta sceneMeta
	)
	if _, known := kiln.DetectAssetKind(assetPath); known {
		res, err := kiln.Build(ctx, assetPath, opts.buildOptions())
		var ds []kiln.Diagnostic
		if res != nil {
			ds = res.Diagnostics
		}
		if err := checkLoad("asset", assetPath, ds, err); err != nil {
			return nil, err
		}
		sc = res.Scene
		meta = sceneMeta{
			kind:     res.Kind,
			diags:    res.Diagnostics,
			deps:     res.Dependencies,
			cacheHit: res.CacheHit,
		}
	} else {
		var (
			ds  []kiln.Diagnostic
			err error
		)
		sc, ds, err = kiln.LoadScene(assetPath, opts.sceneOptions())
		if err := checkLoad("scene", assetPath, ds, err); err != nil {
			return nil, err
		}
		meta = sceneMeta{kind: kiln.AssetScene, diags: ds}
	}
	var cs *kiln.Cutscene
	if opts.CutscenePath != "" {
		var (
			ds  []kiln.Diagnostic
			err error
		)
		cs, ds, err = kiln.LoadCutscene(opts.CutscenePath, sc, opts.cutsceneOptions())
		if err := checkLoad("cutscene", opts.CutscenePath, ds, err); err != nil {
			return nil, err
		}
		meta.diags = append(meta.diags, ds...)
	}
	return newScene(sc, cs, opts.sessionOptions(), opts.CutsceneLoop, meta)
}

// OpenFS loads any Kiln-supported asset (and optional Options.CutscenePath)
// strictly confined to fsys and opens a reusable headless rendering session.
func OpenFS(fsys fs.FS, assetPath string, opts Options) (*Scene, error) {
	return OpenFSContext(context.Background(), fsys, assetPath, opts)
}

// OpenFSContext is like OpenFS with context cancellation during asset building.
func OpenFSContext(ctx context.Context, fsys fs.FS, assetPath string, opts Options) (*Scene, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var (
		sc   *kiln.Scene
		meta sceneMeta
	)
	if _, known := kiln.DetectAssetKind(assetPath); known {
		res, err := kiln.BuildFS(ctx, fsys, assetPath, opts.buildOptions())
		var ds []kiln.Diagnostic
		if res != nil {
			ds = res.Diagnostics
		}
		if err := checkLoad("asset", assetPath, ds, err); err != nil {
			return nil, err
		}
		sc = res.Scene
		meta = sceneMeta{
			kind:     res.Kind,
			diags:    res.Diagnostics,
			deps:     res.Dependencies,
			cacheHit: res.CacheHit,
		}
	} else {
		var (
			ds  []kiln.Diagnostic
			err error
		)
		sc, ds, err = kiln.LoadSceneFS(fsys, assetPath, opts.sceneOptions())
		if err := checkLoad("scene", assetPath, ds, err); err != nil {
			return nil, err
		}
		meta = sceneMeta{kind: kiln.AssetScene, diags: ds}
	}
	var cs *kiln.Cutscene
	if opts.CutscenePath != "" {
		var (
			ds  []kiln.Diagnostic
			err error
		)
		cs, ds, err = kiln.LoadCutsceneFS(fsys, opts.CutscenePath, sc, opts.cutsceneOptions())
		if err := checkLoad("cutscene", opts.CutscenePath, ds, err); err != nil {
			return nil, err
		}
		meta.diags = append(meta.diags, ds...)
	}
	return newScene(sc, cs, opts.sessionOptions(), opts.CutsceneLoop, meta)
}

// OpenBytes parses and opens an in-memory *.scene.yaml document whose logical
// path is scenePath. When fsys is non-nil, relative assets (and optional
// Options.CutscenePath) resolve from fsys; otherwise they resolve from the
// directory of scenePath on disk.
func OpenBytes(scenePath string, data []byte, fsys fs.FS, opts Options) (*Scene, error) {
	sc, ds, err := kiln.LoadSceneBytes(scenePath, data, fsys, opts.sceneOptions())
	if err := checkLoad("scene", scenePath, ds, err); err != nil {
		return nil, err
	}
	meta := sceneMeta{kind: kiln.AssetScene, diags: ds}
	var cs *kiln.Cutscene
	if opts.CutscenePath != "" {
		var (
			cds []kiln.Diagnostic
			err error
		)
		if fsys != nil {
			cs, cds, err = kiln.LoadCutsceneFS(fsys, opts.CutscenePath, sc, opts.cutsceneOptions())
		} else {
			cs, cds, err = kiln.LoadCutscene(opts.CutscenePath, sc, opts.cutsceneOptions())
		}
		if err := checkLoad("cutscene", opts.CutscenePath, cds, err); err != nil {
			return nil, err
		}
		meta.diags = append(meta.diags, cds...)
	}
	return newScene(sc, cs, opts.sessionOptions(), opts.CutsceneLoop, meta)
}

// OpenModel loads a standalone .glb, .gltf, .obj, or .stl model from disk with
// automatic framing, grounding, and optional scale normalization, and opens a
// reusable headless rendering session.
func OpenModel(modelPath string, opts Options) (*Scene, error) {
	if kind, ok := kiln.DetectAssetKind(modelPath); ok && kind == kiln.AssetModel {
		res, err := kiln.Build(context.Background(), modelPath, opts.buildOptions())
		var ds []kiln.Diagnostic
		if res != nil {
			ds = res.Diagnostics
		}
		if err := checkLoad("model", modelPath, ds, err); err != nil {
			return nil, err
		}
		meta := sceneMeta{
			kind:     res.Kind,
			diags:    res.Diagnostics,
			deps:     res.Dependencies,
			cacheHit: res.CacheHit,
		}
		return newScene(res.Scene, nil, opts.sessionOptions(), false, meta)
	}
	sc, ds, err := kiln.LoadModel(modelPath, opts.modelOptions())
	if err := checkLoad("model", modelPath, ds, err); err != nil {
		return nil, err
	}
	return newScene(sc, nil, opts.sessionOptions(), false, sceneMeta{kind: kiln.AssetModel, diags: ds})
}

// OpenModelFS loads a standalone .glb, .gltf, .obj, or .stl model from fsys
// and opens a reusable headless rendering session.
func OpenModelFS(fsys fs.FS, modelPath string, opts Options) (*Scene, error) {
	if kind, ok := kiln.DetectAssetKind(modelPath); ok && kind == kiln.AssetModel {
		res, err := kiln.BuildFS(context.Background(), fsys, modelPath, opts.buildOptions())
		var ds []kiln.Diagnostic
		if res != nil {
			ds = res.Diagnostics
		}
		if err := checkLoad("model", modelPath, ds, err); err != nil {
			return nil, err
		}
		meta := sceneMeta{
			kind:     res.Kind,
			diags:    res.Diagnostics,
			deps:     res.Dependencies,
			cacheHit: res.CacheHit,
		}
		return newScene(res.Scene, nil, opts.sessionOptions(), false, meta)
	}
	sc, ds, err := kiln.LoadModelFS(fsys, modelPath, opts.modelOptions())
	if err := checkLoad("model", modelPath, ds, err); err != nil {
		return nil, err
	}
	return newScene(sc, nil, opts.sessionOptions(), false, sceneMeta{kind: kiln.AssetModel, diags: ds})
}

// New wraps an already-loaded kiln.Scene and optional kiln.Cutscene in a
// reusable rendering session. By default (opts.Device == "" or
// kiln.DeviceAuto), it renders on the hardware GPU when available and falls
// back to the CPU otherwise.
func New(sc *kiln.Scene, cs *kiln.Cutscene, opts kiln.SessionOptions, loop ...bool) (*Scene, error) {
	var doLoop bool
	if len(loop) > 0 {
		doLoop = loop[0]
	} else if cs != nil {
		doLoop = cs.Loop()
	}
	return newScene(sc, cs, opts, doLoop, sceneMeta{})
}

func newScene(sc *kiln.Scene, cs *kiln.Cutscene, opts kiln.SessionOptions, doLoop bool, meta sceneMeta) (*Scene, error) {
	if sc == nil {
		return nil, errors.New("stage3d: nil scene")
	}
	sess, err := kiln.NewSession(sc, opts)
	if err != nil {
		return nil, fmt.Errorf("stage3d: %w", err)
	}
	resolved := sess.Options()
	outW, outH := resolved.Region.Dx(), resolved.Region.Dy()
	if outW <= 0 || outH <= 0 {
		outW, outH = resolved.Width, resolved.Height
	}
	return &Scene{
		sc:         sc,
		cs:         cs,
		sess:       sess,
		device:     sess.Device(),
		width:      outW,
		height:     outH,
		fullWidth:  resolved.Width,
		fullHeight: resolved.Height,
		loop:       doLoop,
		kind:       meta.kind,
		diags:      slices.Clone(meta.diags),
		deps:       slices.Clone(meta.deps),
		cacheHit:   meta.cacheHit,
	}, nil
}

// Close releases the underlying headless rendering session.
func (s *Scene) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		return nil
	}
	err := s.sess.Close()
	s.sess = nil
	return err
}

// Size returns the rendered 3D image dimensions in pixels (the cropped Region
// dimensions when Options.Region is set).
func (s *Scene) Size() (width, height int) {
	if s == nil {
		return 0, 0
	}
	return s.width, s.height
}

// Device reports which device (gpu or cpu), graphics backend, adapter, and any
// fallback reason the rendering session uses.
func (s *Scene) Device() kiln.DeviceInfo {
	if s == nil {
		return kiln.DeviceInfo{}
	}
	return s.device
}

// Kind returns the detected Kiln asset kind (scene, model, sculpt, cad, or
// assembly), or empty when constructed via New.
func (s *Scene) Kind() kiln.AssetKind {
	if s == nil {
		return ""
	}
	return s.kind
}

// Diagnostics returns any non-fatal diagnostics collected while loading or
// building the asset and cutscene.
func (s *Scene) Diagnostics() []kiln.Diagnostic {
	if s == nil || len(s.diags) == 0 {
		return nil
	}
	return slices.Clone(s.diags)
}

// Dependencies returns the sorted, deduplicated list of files read or looked
// for when building the asset.
func (s *Scene) Dependencies() []string {
	if s == nil || len(s.deps) == 0 {
		return nil
	}
	return slices.Clone(s.deps)
}

// CacheHit reports whether the asset was loaded from Options.CacheDir rather
// than built fresh.
func (s *Scene) CacheHit() bool {
	if s == nil {
		return false
	}
	return s.cacheHit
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

// ObjectIDs returns the scene's object IDs in depth-first document order.
func (s *Scene) ObjectIDs() []string {
	if s == nil || s.sc == nil {
		return nil
	}
	return s.sc.ObjectIDs()
}

// CameraIDs returns the IDs of all cameras in the built scene, including
// cameras embedded in glTF models.
func (s *Scene) CameraIDs() []string {
	if s == nil || s.sc == nil {
		return nil
	}
	return s.sc.CameraIDs()
}

// Visible reports whether any part of objectID survived culling in the most
// recently rendered frame.
func (s *Scene) Visible(objectID string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		return false
	}
	return s.sess.Visible(objectID)
}

// Stats returns the render metrics of the most recently rendered frame.
func (s *Scene) Stats() kiln.FrameStats {
	if s == nil {
		return kiln.FrameStats{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastStats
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
	if s.sess == nil {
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
		} else {
			key.view = o.View
			key.target = o.Target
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

	size := core.Size{Width: core.Points(s.width), Height: core.Points(s.height)}
	if f.Unseen() {
		return core.ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, 1, 1)), Version: imageVersion.Add(1), Size: size}, nil
	}

	rgba, st, err := s.sess.Render(cam)
	if err != nil && (!kiln.IsEmptyRender(err) || rgba == nil) {
		return core.ImageSource{}, fmt.Errorf("stage3d: render: %w", err)
	}
	s.lastStats = st

	src := core.ImageSource{
		Pixels:  rgba,
		Version: imageVersion.Add(1),
		Size:    size,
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
	aspect := float32(s.fullWidth) / float32(s.fullHeight)
	if o.Orbit != nil {
		bounds, ok, err := s.targetBoundsLocked(o.Orbit.Target)
		if err != nil {
			return nil, fmt.Errorf("stage3d: bounds %q: %w", o.Orbit.Target, err)
		}
		if !ok {
			return nil, fmt.Errorf("stage3d: no visible geometry for target %q", o.Orbit.Target)
		}
		if o.Orbit.Ortho {
			return kiln.OrbitOrthoCamera(bounds, o.Orbit.AzimuthDeg, o.Orbit.ElevationDeg, aspect), nil
		}
		fov := o.Orbit.FOVDeg
		if o.Orbit.FocalLengthMM > 0 {
			fov = kiln.FocalLengthToFOVDeg(o.Orbit.FocalLengthMM)
		}
		if fov <= 0 {
			fov = 40
		}
		return kiln.OrbitCamera(bounds, o.Orbit.AzimuthDeg, o.Orbit.ElevationDeg, o.Orbit.Distance, fov, aspect), nil
	}
	if o.View != "" {
		bounds, ok, err := s.targetBoundsLocked(o.Target)
		if err != nil {
			return nil, fmt.Errorf("stage3d: bounds %q: %w", o.Target, err)
		}
		if !ok {
			return nil, fmt.Errorf("stage3d: no visible geometry for target %q", o.Target)
		}
		cam, err := kiln.ViewCamera(bounds, o.View, aspect)
		if err != nil {
			return nil, fmt.Errorf("stage3d: %w", err)
		}
		return cam, nil
	}
	if s.cs != nil {
		if cam, ok := s.cs.Camera(poseTime); ok {
			return cam, nil
		}
	}
	cam, ok := s.sess.Camera()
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

func (o Options) assetOptions() kiln.AssetOptions {
	return kiln.AssetOptions{
		Camera:         o.Camera,
		StudioLighting: o.StudioLighting,
		Isolate:        o.Isolate,
		Hide:           o.Hide,
		BakeProbes:     o.BakeProbes,
		ProbeCacheDir:  o.ProbeCacheDir,
		NoCenter:       o.NoCenter,
		NoGround:       o.NoGround,
		Floor:          o.Floor,
		NormalizeSize:  o.NormalizeSize,
	}
}

func (o Options) buildOptions() kiln.BuildOptions {
	return kiln.BuildOptions{
		AssetOptions:  o.assetOptions(),
		Quality:       o.Quality,
		Params:        o.Params,
		Seed:          o.Seed,
		CacheDir:      o.CacheDir,
		CacheMaxBytes: o.CacheMaxBytes,
	}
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
		Region:           o.Region,
		DepthNear:        o.DepthNear,
		DepthFar:         o.DepthFar,
		ExposureSet:      o.ExposureSet,
		ExposureEV:       o.ExposureEV,
		ToneMap:          o.ToneMap,
		Gamma:            o.Gamma,
		Device:           o.Device,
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
