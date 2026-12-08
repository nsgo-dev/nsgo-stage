package stage3d

import (
	"errors"
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/nsgo-dev/game/pkg/math3d"
	"github.com/nsgo-dev/game/pkg/render3d"
	"github.com/nsgo-dev/game/pkg/scene3d"
	"github.com/nsgo-dev/game/pkg/scenemodel"
	"github.com/nsgo-dev/kiln-app/apps/kiln/pkg/kiln"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

const (
	maxSS           = 3
	maxInternalEdge = 8192
)

var defaultClearColor = core.RGB(0x10141c)

// renderer abstracts the hardware GPU session and the software kiln.Session fallback.
type renderer interface {
	Camera() (*kiln.Camera, bool)
	Render(cam *kiln.Camera) (*image.RGBA, error)
	Close() error
}

// kilnRenderer wraps kiln.Session as the software-GPU fallback.
type kilnRenderer struct {
	sess *kiln.Session
}

func (k *kilnRenderer) Camera() (*kiln.Camera, bool) {
	return k.sess.Camera()
}

func (k *kilnRenderer) Render(cam *kiln.Camera) (*image.RGBA, error) {
	rgba, _, err := k.sess.Render(cam)
	if err != nil && (!kiln.IsEmptyRender(err) || rgba == nil) {
		return nil, err
	}
	return rgba, nil
}

func (k *kilnRenderer) Close() error {
	return k.sess.Close()
}

// errHardwareUnsupported signals that the requested options or host cannot use
// the hardware GPU path and should fall back to kiln.Session.
var errHardwareUnsupported = errors.New("stage3d: hardware gpu unsupported for options")

// hwSession renders a kiln.Scene on NSGo's headless hardware GPU (Metal on
// macOS, Direct3D 11 on Windows, OpenGL on Linux), reusing the device,
// render targets, pipelines and shadow maps across frames.
type hwSession struct {
	built        *scenemodel.Built
	opts         kiln.SessionOptions
	outW, outH   int
	ss           int
	msaa         int
	fxaa         bool
	depthFormat  gpu.TextureFormat
	hr           *gpu.HardwareRenderer
	msaaRT       *gpu.RenderTarget // offscreen 4x MSAA target when !usePost && msaa > 1
	post         *scenemodel.PostTarget
	r            *scenemodel.Renderer
	restoreClay  func()
	restoreColor func()
	closed       bool
}

func newHardwareSession(sc *kiln.Scene, opts kiln.SessionOptions) (*hwSession, error) {
	built := sc.Built()
	if built == nil {
		return nil, kiln.ErrNotBuilt
	}
	// CPU-only lookdev shading modes and false-color exposure maps stay on kiln.Session.
	switch opts.Shading {
	case kiln.ShadingFaceOrientation, kiln.ShadingUV, kiln.ShadingMatcap, kiln.ShadingAO:
		return nil, errHardwareUnsupported
	}
	if strings.EqualFold(strings.TrimSpace(opts.ToneMap), kiln.ToneMapFalseColor) {
		return nil, errHardwareUnsupported
	}

	norm, shading, err := normalizeSessionOptions(opts)
	if err != nil {
		return nil, err
	}

	outW, outH := norm.Region.Dx(), norm.Region.Dy()
	w, h := outW*norm.SS, outH*norm.SS

	hasVolumes := len(built.FogVolumes) > 0 || len(built.SmokeDomains) > 0
	if norm.Transparent && hasVolumes {
		return nil, errors.New("stage3d: transparent cannot be used with local fog volumes or smoke domains")
	}
	isLit := shading == scenemodel.ShadingLit
	hasSSR := isLit && built.Environment.HasSSR
	hasDOF := isLit && anyCameraHasDOF(built)

	msaa, fromScene := norm.MSAA, norm.MSAA == 0
	if fromScene {
		msaa = 1
		if built.Environment.Antialiasing.IsMSAA() {
			msaa = 4
		}
	}
	needsSingleSample := hasVolumes || hasSSR || hasDOF
	if fromScene && msaa > 1 && needsSingleSample {
		msaa = 1
	}
	if hasSSR && msaa > 1 {
		return nil, errors.New("stage3d: environment.ssr requires msaa 1")
	}
	if hasDOF && msaa > 1 {
		return nil, errors.New("stage3d: camera.dof requires msaa 1")
	}

	depthFmt := gpu.FormatDepth24Plus
	if hasSSR || hasDOF || (isLit && hasVolumes) {
		depthFmt = gpu.FormatDepth32Float
	}

	s := &hwSession{
		built:       built,
		opts:        norm,
		outW:        outW,
		outH:        outH,
		ss:          norm.SS,
		msaa:        msaa,
		depthFormat: depthFmt,
	}
	s.restoreColor = applyColorManagementOverride(built, norm)
	if norm.Shading == kiln.ShadingClay {
		s.restoreClay = applyClayOverride(built)
	}
	cleanupOverrides := func() {
		if s.restoreClay != nil {
			s.restoreClay()
			s.restoreClay = nil
		}
		if s.restoreColor != nil {
			s.restoreColor()
			s.restoreColor = nil
		}
	}

	usePost := isLit && !norm.Transparent && (built.Environment.RequiresToneMapPass() || hasVolumes)

	// Size the hardware surface to what actually draws to it: when rendering
	// into an offscreen 4x MSAA target without post-processing, a 1x1 surface
	// avoids allocating an unused full-size swapchain texture.
	surfW, surfH := w, h
	surfDepth := depthFmt
	if usePost {
		surfDepth = gpu.FormatUndefined
	} else if msaa > 1 {
		surfW, surfH = 1, 1
		surfDepth = gpu.FormatUndefined
	}

	hr, err := gpu.NewHardwareRenderer(surfW, surfH, surfDepth)
	if err != nil {
		cleanupOverrides()
		return nil, errHardwareUnsupported
	}
	dev := hr.Device()

	if msaa > 1 && !dev.Features().MSAA4x {
		if fromScene {
			msaa = 1
			s.msaa = 1
			if !usePost {
				hr.Close()
				hr, err = gpu.NewHardwareRenderer(w, h, depthFmt)
				if err != nil {
					cleanupOverrides()
					return nil, errHardwareUnsupported
				}
				dev = hr.Device()
			}
		} else {
			hr.Close()
			cleanupOverrides()
			return nil, errHardwareUnsupported
		}
	}

	s.hr = hr
	if err := s.initPipeline(dev, w, h, msaa, depthFmt, shading, usePost); err != nil {
		_ = s.Close()
		return nil, err
	}

	switch norm.FXAA {
	case kiln.FXAAOn:
		s.fxaa = true
	case kiln.FXAAOff:
		s.fxaa = false
	default:
		if (norm.Shading == kiln.ShadingLit || norm.Shading == kiln.ShadingClay || norm.Shading == kiln.ShadingUnlit) &&
			built.Environment.Antialiasing.UsesFXAA() {
			s.fxaa = true
		}
	}
	return s, nil
}

func (s *hwSession) initPipeline(dev *gpu.Device, w, h, msaa int, depthFmt gpu.TextureFormat, shading scenemodel.Shading, usePost bool) error {
	if usePost {
		post, err := scenemodel.NewPostTarget(nil, dev, s.built, scenemodel.PostTargetOptions{
			Label:        "stage3d.post",
			Width:        w,
			Height:       h,
			SampleCount:  msaa,
			TargetFormat: gpu.FormatUndefined,
			DepthFormat:  depthFmt,
		})
		if err != nil {
			return fmt.Errorf("stage3d: post target: %w", err)
		}
		s.post = post
		r, err := scenemodel.NewRenderer(nil, dev, s.built, scenemodel.RendererOptions{
			Label:                  "stage3d",
			ColorFormat:            post.ColorFormat(),
			DepthFormat:            post.DepthFormat(),
			SampleCount:            post.SampleCount(),
			ShadowResolution:       uint32(s.opts.ShadowRes),
			FogVolumeShadowSamples: s.opts.FogShadowSamples,
			LinearOutput:           true,
		})
		if err != nil {
			return fmt.Errorf("stage3d: renderer: %w", err)
		}
		r.SetViewport(float32(w), float32(h))
		s.r = r
		return nil
	}

	var colorFmt gpu.TextureFormat
	if msaa > 1 {
		rt, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{
			Label:       "stage3d.msaa",
			Width:       uint32(w),
			Height:      uint32(h),
			ColorFormat: gpu.FormatRGBA8Unorm,
			DepthFormat: depthFmt,
			SampleCount: msaa,
		})
		if err != nil {
			return fmt.Errorf("stage3d: msaa target: %w", err)
		}
		s.msaaRT = rt
		colorFmt = gpu.FormatRGBA8Unorm
	}

	r, err := scenemodel.NewRenderer(nil, dev, s.built, scenemodel.RendererOptions{
		Label:                  "stage3d",
		ColorFormat:            colorFmt,
		DepthFormat:            depthFmt,
		SampleCount:            msaa,
		ShadowResolution:       uint32(s.opts.ShadowRes),
		FogVolumeShadowSamples: s.opts.FogShadowSamples,
	})
	if err != nil {
		return fmt.Errorf("stage3d: renderer: %w", err)
	}
	r.SetViewport(float32(w), float32(h))
	r.SetShading(shading)
	if s.opts.DepthFar > 0 {
		r.SetDepthRange(s.opts.DepthNear, s.opts.DepthFar)
	}
	s.r = r
	return nil
}

func (s *hwSession) Camera() (*kiln.Camera, bool) {
	if s.built == nil {
		return nil, false
	}
	return s.built.ActiveCamera(float32(s.opts.Width) / float32(s.opts.Height))
}

func (s *hwSession) regionCamera(cam *scene3d.Camera) *scene3d.Camera {
	if s.opts.Region == image.Rect(0, 0, s.opts.Width, s.opts.Height) {
		return cam
	}
	regional := *cam
	fw, fh := float32(s.opts.Width), float32(s.opts.Height)
	regional.Projection.Region = scene3d.ProjectionRegion{
		MinX: float32(s.opts.Region.Min.X) / fw,
		MinY: float32(s.opts.Region.Min.Y) / fh,
		MaxX: float32(s.opts.Region.Max.X) / fw,
		MaxY: float32(s.opts.Region.Max.Y) / fh,
	}
	return &regional
}

func (s *hwSession) dofFor(cam *scene3d.Camera) (render3d.DepthOfFieldConfig, bool) {
	if s.built == nil || cam == nil {
		return render3d.DepthOfFieldConfig{}, false
	}
	for _, c := range s.built.Cameras {
		if c == nil || c.Doc.DOF == nil || c.Doc.DOF.MaxBlur <= 0 || c.Node == nil {
			continue
		}
		if c.Node.WorldTransform().Pos == cam.Pos {
			return c.DepthOfField(cam, float32(s.ss))
		}
	}
	return render3d.DepthOfFieldConfig{}, false
}

func (s *hwSession) Render(cam *kiln.Camera) (*image.RGBA, error) {
	if s.closed {
		return nil, errors.New("stage3d: render on closed session")
	}
	if cam == nil {
		return nil, errors.New("stage3d: nil camera")
	}

	rcam := s.regionCamera(cam)
	if _, err := s.r.PrepareScene(rcam); err != nil {
		return nil, fmt.Errorf("stage3d: prepare: %w", err)
	}

	bg := s.r.ClearColor(defaultClearColor)
	if s.opts.Transparent {
		bg = core.Color(0)
	}

	dev := s.hr.Device()
	enc := dev.BeginEncoder()

	var closers []func() error
	defer func() {
		for _, c := range closers {
			_ = c()
		}
	}()

	var dof render3d.DepthOfFieldConfig
	var hasDOF bool
	if s.opts.Shading == kiln.ShadingLit || s.opts.Shading == kiln.ShadingClay {
		dof, hasDOF = s.dofFor(rcam)
	}

	var err error
	switch {
	case s.opts.Transparent:
		closers, err = s.recordTransparent(enc)
	case s.post != nil:
		closers, err = s.recordHDR(enc, bg, dof, hasDOF)
	default:
		closers, err = s.recordDirect(enc, bg, dof, hasDOF)
	}
	if err != nil {
		return nil, err
	}

	dev.Submit(enc.Finish())

	raw, err := s.readback()
	if err != nil {
		return nil, err
	}
	if err := s.hr.LastError(); err != nil {
		return nil, fmt.Errorf("stage3d: hardware gpu: %w", err)
	}

	img := downsampleRGBA(raw, s.ss)
	if (s.opts.Shading == kiln.ShadingLit || s.opts.Shading == kiln.ShadingClay) &&
		s.built.Environment.ScreenEffects != nil && s.built.Environment.ScreenEffects.Len() > 0 {
		if img, err = s.built.ApplyScreenEffects(img); err != nil {
			return nil, fmt.Errorf("stage3d: screen effects: %w", err)
		}
	}
	if s.fxaa {
		img = render3d.ApplyFXAA(img, render3d.DefaultFXAAOptions())
	}
	return img, nil
}

func (s *hwSession) readback() (*image.RGBA, error) {
	if s.msaaRT != nil {
		w, h := s.outW*s.ss, s.outH*s.ss
		var (
			img     *image.RGBA
			readErr error
		)
		s.hr.Device().ReadTexture(s.msaaRT.Resolve, gpu.TextureRegion{}, func(rgba []byte, err error) {
			if err != nil {
				readErr = err
				return
			}
			img = &image.RGBA{Pix: rgba, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
		})
		s.hr.WaitIdle()
		if readErr != nil {
			return nil, fmt.Errorf("stage3d: readback: %w", readErr)
		}
		if img == nil {
			return nil, errors.New("stage3d: readback returned no pixels")
		}
		return img, nil
	}
	img, err := s.hr.Image()
	if err != nil {
		return nil, fmt.Errorf("stage3d: readback: %w", err)
	}
	return img, nil
}

func (s *hwSession) mainPassDesc(label string, bg core.Color) gpu.RenderPassDesc {
	if s.msaaRT != nil {
		return gpu.RenderPassDesc{
			Label: label,
			ColorAttachments: []gpu.ColorAttachment{{
				Texture:       s.msaaRT.Color,
				ResolveTarget: s.msaaRT.Resolve,
				LoadOp:        gpu.LoadClear,
				StoreOp:       gpu.StoreDiscard,
				ClearColor:    bg,
			}},
			DepthStencil: &gpu.DepthStencilAttachment{
				Texture:      s.msaaRT.Depth,
				DepthLoadOp:  gpu.LoadClear,
				DepthStoreOp: gpu.StoreDiscard,
				ClearDepth:   1,
			},
		}
	}
	return gpu.RenderPassDesc{
		Label:            label,
		ColorAttachments: []gpu.ColorAttachment{{LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore, ClearColor: bg}},
		DepthStencil:     &gpu.DepthStencilAttachment{DepthLoadOp: gpu.LoadClear, DepthStoreOp: gpu.StoreDiscard, ClearDepth: 1},
	}
}

func (s *hwSession) recordTransparent(enc *gpu.Encoder) ([]func() error, error) {
	if err := s.r.RecordDepthPrepass(enc); err != nil {
		return nil, err
	}
	s.r.RecordShadows(enc)
	if s.r.HasTransmission() {
		if err := s.r.RecordTransmissionBackground(enc, core.Color(0), func(*gpu.RenderPass) {}); err != nil {
			return nil, err
		}
	}
	pass := enc.BeginRenderPass(s.mainPassDesc("stage3d.transparent", core.Color(0)))
	if pass == nil {
		return nil, errors.New("stage3d: failed to begin transparent render pass")
	}
	s.r.Draw(pass)
	pass.End()
	return nil, nil
}

func (s *hwSession) recordDirect(enc *gpu.Encoder, bg core.Color, dof render3d.DepthOfFieldConfig, hasDOF bool) (closers []func() error, err error) {
	dev := s.hr.Device()
	w, h := uint32(s.outW*s.ss), uint32(s.outH*s.ss)
	if err := s.r.RecordDepthPrepass(enc); err != nil {
		return nil, err
	}
	if s.r.HasSSR() {
		sceneRT, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{
			Label:       "stage3d.ssr.scene",
			Width:       w,
			Height:      h,
			ColorFormat: gpu.FormatUndefined,
			DepthFormat: s.depthFormat,
		})
		if err != nil {
			return closers, err
		}
		closers = append(closers, sceneRT.Close)
		s.r.RecordScene(enc, gpu.RenderPassDesc{
			Label:            "stage3d",
			ColorAttachments: []gpu.ColorAttachment{{Texture: sceneRT.Color, LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore, ClearColor: bg}},
			DepthStencil:     &gpu.DepthStencilAttachment{Texture: sceneRT.Depth, DepthLoadOp: gpu.LoadClear, DepthStoreOp: gpu.StoreStore, ClearDepth: 1},
		})
		if !hasDOF {
			return closers, s.r.RecordPost(enc, sceneRT.Color, sceneRT.Depth, nil)
		}
		ssrRT, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{
			Label:       "stage3d.ssr.out",
			Width:       w,
			Height:      h,
			ColorFormat: gpu.FormatUndefined,
		})
		if err != nil {
			return closers, err
		}
		closers = append(closers, ssrRT.Close)
		if err := s.r.RecordPost(enc, sceneRT.Color, sceneRT.Depth, ssrRT.Color); err != nil {
			return closers, err
		}
		dofPass, err := render3d.NewDepthOfFieldPass(nil, dev, render3d.DepthOfFieldPassOptions{
			Label:        "stage3d.dof",
			Width:        w,
			Height:       h,
			ColorFormat:  gpu.FormatUndefined,
			OutputFormat: gpu.FormatUndefined,
			Config:       dof,
		})
		if err != nil {
			return closers, err
		}
		closers = append(closers, dofPass.Close)
		return closers, dofPass.Apply(dev, enc, ssrRT.Color, sceneRT.Depth, nil)
	}
	if hasDOF {
		post, err := render3d.NewPostStack3D(nil, dev, render3d.PostStack3DOptions{
			Width: w, Height: h,
			ColorFormat: gpu.FormatUndefined, DepthFormat: gpu.FormatDepth32Float,
			OutputFormat: gpu.FormatUndefined, EnableDoF: true, DoF: dof,
		})
		if err != nil {
			return closers, err
		}
		closers = append(closers, post.Close)
		s.r.RecordShadows(enc)
		if err := s.r.RecordTransmissionBackground(enc, bg, nil); err != nil {
			return closers, err
		}
		pass := post.BeginScenePass(enc, bg)
		if pass == nil {
			return closers, errors.New("stage3d: failed to begin DOF scene pass")
		}
		s.r.DrawSky(pass)
		s.r.Draw(pass)
		pass.End()
		return closers, post.ApplyScene(dev, enc, nil)
	}
	s.r.RecordScene(enc, s.mainPassDesc("stage3d", bg))
	return nil, nil
}

func (s *hwSession) recordHDR(enc *gpu.Encoder, bg core.Color, dof render3d.DepthOfFieldConfig, hasDOF bool) (closers []func() error, err error) {
	dev := s.hr.Device()
	if err := s.r.RecordDepthPrepass(enc); err != nil {
		return nil, err
	}
	s.r.RecordScene(enc, s.post.RenderPassDesc(bg))
	colorTex := s.post.HDRTarget().ColorTexture()
	w, h := s.post.HDRTarget().Width(), s.post.HDRTarget().Height()
	if s.r.HasSSR() {
		ssrOut, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{
			Label: "stage3d.ssr.out", Width: w, Height: h, ColorFormat: s.post.ColorFormat(),
		})
		if err != nil {
			return closers, err
		}
		closers = append(closers, ssrOut.Close)
		if err := s.r.RecordPost(enc, colorTex, s.post.DepthTexture(), ssrOut.Color); err != nil {
			return closers, err
		}
		colorTex = ssrOut.Color
	}
	if hasDOF {
		dofPass, err := render3d.NewDepthOfFieldPass(nil, dev, render3d.DepthOfFieldPassOptions{
			Label: "stage3d.dof", Width: w, Height: h, ColorFormat: s.post.ColorFormat(), OutputFormat: s.post.ColorFormat(), Config: dof,
		})
		if err != nil {
			return closers, err
		}
		closers = append(closers, dofPass.Close)
		blurred, err := dev.CreateRenderTarget(nil, gpu.RenderTargetDesc{
			Label: "stage3d.dof.out", Width: w, Height: h, ColorFormat: s.post.ColorFormat(),
		})
		if err != nil {
			return closers, err
		}
		closers = append(closers, blurred.Close)
		if err := dofPass.Apply(dev, enc, colorTex, s.post.DepthTexture(), blurred.Color); err != nil {
			return closers, err
		}
		colorTex = blurred.Color
	}
	if s.post.HasBloom() {
		colorTex, err = s.post.ApplyBloom(enc, colorTex)
		if err != nil {
			return closers, err
		}
	}
	pass := enc.BeginRenderPass(gpu.RenderPassDesc{
		ColorAttachments: []gpu.ColorAttachment{{LoadOp: gpu.LoadClear, StoreOp: gpu.StoreStore}},
	})
	if pass == nil {
		return closers, errors.New("stage3d: failed to begin post tonemap pass")
	}
	if err := s.post.ResolveTexture(pass, colorTex); err != nil {
		pass.End()
		return closers, err
	}
	pass.End()
	return closers, nil
}

func (s *hwSession) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	var err error
	if s.r != nil {
		err = errors.Join(err, s.r.Close())
	}
	if s.post != nil {
		err = errors.Join(err, s.post.Close())
	}
	if s.msaaRT != nil {
		err = errors.Join(err, s.msaaRT.Close())
	}
	if s.hr != nil {
		s.hr.Close()
	}
	if s.restoreClay != nil {
		s.restoreClay()
		s.restoreClay = nil
	}
	if s.restoreColor != nil {
		s.restoreColor()
		s.restoreColor = nil
	}
	s.r, s.post, s.msaaRT, s.hr = nil, nil, nil, nil
	return err
}

func normalizeSessionOptions(o kiln.SessionOptions) (kiln.SessionOptions, scenemodel.Shading, error) {
	if o.SS == 0 {
		o.SS = 1
	}
	if o.MSAA != 0 && o.MSAA != 1 && o.MSAA != 4 {
		return o, 0, fmt.Errorf("stage3d: msaa %d is not 1 or 4", o.MSAA)
	}
	if o.FXAA != kiln.FXAAAuto && o.FXAA != kiln.FXAAOn && o.FXAA != kiln.FXAAOff {
		return o, 0, fmt.Errorf("stage3d: fxaa mode %d is invalid", o.FXAA)
	}
	if o.ShadowRes != 0 && (o.ShadowRes < int(render3d.MinShadowResolution) || o.ShadowRes > int(render3d.MaxShadowResolution) || o.ShadowRes&(o.ShadowRes-1) != 0) {
		return o, 0, fmt.Errorf("stage3d: shadow resolution %d is not a power of two in [%d, %d]", o.ShadowRes, render3d.MinShadowResolution, render3d.MaxShadowResolution)
	}
	if o.FogShadowSamples < 0 || o.FogShadowSamples > render3d.MaxFogVolumeShadowSamples {
		return o, 0, fmt.Errorf("stage3d: fog shadow samples %d is outside 0..%d", o.FogShadowSamples, render3d.MaxFogVolumeShadowSamples)
	}
	if o.Shading == "" {
		o.Shading = kiln.ShadingLit
	}
	shading, err := parseShading(o.Shading)
	if err != nil {
		return o, 0, err
	}
	if o.Width <= 0 || o.Height <= 0 {
		return o, 0, fmt.Errorf("stage3d: size %dx%d must be positive", o.Width, o.Height)
	}
	frame := image.Rect(0, 0, o.Width, o.Height)
	if o.Region == (image.Rectangle{}) {
		o.Region = frame
	} else if o.Region.Empty() || !o.Region.In(frame) {
		return o, 0, fmt.Errorf("stage3d: region %v must be non-empty and inside %dx%d", o.Region, o.Width, o.Height)
	}
	if o.DepthNear != 0 || o.DepthFar != 0 {
		if o.DepthNear <= 0 || o.DepthFar <= o.DepthNear {
			return o, 0, fmt.Errorf("stage3d: depth range [%g, %g] must satisfy 0 < near < far", o.DepthNear, o.DepthFar)
		}
	}
	if o.ToneMap != "" {
		if _, err := parseToneMap(o.ToneMap); err != nil {
			return o, 0, err
		}
	}
	if o.Gamma < 0 || math.IsNaN(float64(o.Gamma)) || math.IsInf(float64(o.Gamma), 0) {
		return o, 0, fmt.Errorf("stage3d: gamma %g must be positive", o.Gamma)
	}
	if o.SS < 1 || o.SS > maxSS {
		return o, 0, fmt.Errorf("stage3d: supersampling %d is outside 1..%d", o.SS, maxSS)
	}
	if o.Region.Dx()*o.SS > maxInternalEdge || o.Region.Dy()*o.SS > maxInternalEdge {
		return o, 0, fmt.Errorf("stage3d: internal size %dx%d exceeds %d pixels per edge", o.Region.Dx()*o.SS, o.Region.Dy()*o.SS, maxInternalEdge)
	}
	return o, shading, nil
}

func parseShading(s string) (scenemodel.Shading, error) {
	switch s {
	case "", kiln.ShadingLit, kiln.ShadingClay:
		return scenemodel.ShadingLit, nil
	case kiln.ShadingUnlit:
		return scenemodel.ShadingUnlit, nil
	case kiln.ShadingDepth:
		return scenemodel.ShadingDepth, nil
	case kiln.ShadingNormal:
		return scenemodel.ShadingNormal, nil
	case kiln.ShadingID:
		return scenemodel.ShadingObjectID, nil
	default:
		return scenemodel.ShadingLit, fmt.Errorf("stage3d: unsupported shading %q", s)
	}
}

func parseToneMap(s string) (render3d.ToneMapOperator, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "none", "standard":
		return render3d.ToneMapNone, nil
	case "reinhard":
		return render3d.ToneMapReinhard, nil
	case "aces":
		return render3d.ToneMapACES, nil
	case "neutral":
		return render3d.ToneMapNeutral, nil
	case "agx":
		return render3d.ToneMapAgX, nil
	default:
		return render3d.ToneMapNone, fmt.Errorf("stage3d: tonemap %q must be none, reinhard, aces, neutral, agx or falsecolor", s)
	}
}

func applyColorManagementOverride(b *scenemodel.Built, o kiln.SessionOptions) func() {
	if b == nil || (!o.ExposureSet && o.ToneMap == "" && o.Gamma <= 0) {
		return func() {}
	}
	orig := b.Environment.ToneMap
	tm := orig
	if o.ExposureSet {
		tm.Exposure = render3d.ExposureFromEV(o.ExposureEV)
	}
	if o.ToneMap != "" {
		if op, err := parseToneMap(o.ToneMap); err == nil {
			tm.Operator = op
		}
	}
	if o.Gamma > 0 {
		tm.Gamma = o.Gamma
	}
	b.Environment.ToneMap = tm
	return func() {
		b.Environment.ToneMap = orig
	}
}

func applyClayOverride(b *scenemodel.Built) func() {
	if b == nil {
		return func() {}
	}
	type savedPart struct {
		d   *scenemodel.Drawable
		idx int
		mat scenemodel.Material
		mid uint32
		vc  []math3d.Vec4
	}
	var saved []savedPart
	for _, d := range b.Drawables {
		if d == nil {
			continue
		}
		for i := range d.Parts {
			p := &d.Parts[i]
			saved = append(saved, savedPart{
				d: d, idx: i, mat: p.Material, mid: p.MaterialID, vc: p.VertexColors,
			})
			var mid uint32
			if p.Material.DoubleSided {
				mid |= 1
			}
			if p.Material.CullFront {
				mid |= 2
			}
			p.Material = scenemodel.Material{
				BaseColor:   math3d.Vec4{X: 0.45, Y: 0.45, Z: 0.45, W: 1},
				Roughness:   0.85,
				Metallic:    0,
				AlphaMode:   render3d.AlphaOpaque,
				DoubleSided: p.Material.DoubleSided,
				CullFront:   p.Material.CullFront,
			}
			p.MaterialID = mid
			p.VertexColors = nil
		}
	}
	return func() {
		for _, sp := range saved {
			sp.d.Parts[sp.idx].Material = sp.mat
			sp.d.Parts[sp.idx].MaterialID = sp.mid
			sp.d.Parts[sp.idx].VertexColors = sp.vc
		}
	}
}

func anyCameraHasDOF(b *scenemodel.Built) bool {
	for _, c := range b.Cameras {
		if _, ok := c.DepthOfField(nil, 1); ok {
			return true
		}
	}
	return false
}

func downsampleRGBA(src *image.RGBA, n int) *image.RGBA {
	if n <= 1 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx()/n, b.Dy()/n
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	area := uint32(n * n)
	for y := range h {
		for x := range w {
			var sum [4]uint32
			for sy := range n {
				off := src.PixOffset(b.Min.X+x*n, b.Min.Y+y*n+sy)
				for sx := range n {
					p := src.Pix[off+sx*4 : off+sx*4+4]
					sum[0] += uint32(p[0])
					sum[1] += uint32(p[1])
					sum[2] += uint32(p[2])
					sum[3] += uint32(p[3])
				}
			}
			d := dst.Pix[dst.PixOffset(x, y):]
			for c := range 4 {
				d[c] = uint8((sum[c] + area/2) / area)
			}
		}
	}
	return dst
}
