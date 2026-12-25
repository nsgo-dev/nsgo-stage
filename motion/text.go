package motion

import (
	"errors"
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// ErrRendering means a font was registered while a render was drawing.
var ErrRendering = errors.New("motion: register fonts before rendering, not during a render")

// rawTextEngine is the platform's text engine, which measures, aligns and
// wraps the text frames draw as a canvas does; nil approximates.
var rawTextEngine = sync.OnceValue(nsgotest.PlatformTextEngine)

// textEngine wraps the platform engine with a cache for repeated text
// measurements across frames, cleared whenever RegisterFont registers a font.
var textCache = &cachedTextEngine{}

func textEngine() core.TextEngine {
	if rawTextEngine() == nil {
		return nil
	}
	return textCache
}

type textCacheKey struct {
	text       string
	family     string
	language   string
	size       core.Points
	weight     core.FontWeight
	italic     bool
	variant    core.FontVariant
	align      core.TextAlign
	maxLines   int
	ellipsize  core.EllipsizeMode
	lineHeight core.Points
	letterSp   core.Points
}

type cachedTextEngine struct {
	mu      sync.RWMutex
	entries map[textCacheKey]*cachedPrepared
}

func (c *cachedTextEngine) clear() {
	c.mu.Lock()
	old := c.entries
	c.entries = nil
	c.mu.Unlock()
	for _, p := range old {
		p.mu.Lock()
		p.raw.Release()
		p.mu.Unlock()
	}
}

func (c *cachedTextEngine) Prepare(text *core.AttributedText) core.PreparedText {
	base := rawTextEngine()
	if text == nil || len(text.Spans) != 0 || len(text.Attachments) != 0 ||
		len(text.Style.Font.Axes) != 0 || len(text.Style.Font.Features) != 0 ||
		text.Style.RTL || text.Style.Decoration != 0 {
		return base.Prepare(text)
	}
	k := textCacheKey{
		text:       text.Text,
		family:     text.Style.Font.Family,
		language:   text.Style.Font.Language,
		size:       text.Style.Font.Size,
		weight:     text.Style.Font.Weight,
		italic:     text.Style.Font.Italic,
		variant:    text.Style.Font.Variant,
		align:      text.Style.Align,
		maxLines:   text.MaxLines,
		ellipsize:  text.Ellipsize,
		lineHeight: text.Style.LineHeight,
		letterSp:   text.Style.LetterSpacing,
	}
	c.mu.RLock()
	p := c.entries[k]
	c.mu.RUnlock()
	if p != nil {
		return p
	}
	raw := base.Prepare(text)
	p = &cachedPrepared{raw: raw}
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[textCacheKey]*cachedPrepared{}
	} else if len(c.entries) >= 4096 {
		c.entries = map[textCacheKey]*cachedPrepared{}
	}
	c.entries[k] = p
	c.mu.Unlock()
	return p
}

type cachedPrepared struct {
	mu      sync.Mutex
	raw     core.PreparedText
	m0Set   bool
	m0Width core.Points
	m0Size  core.Size
}

func (p *cachedPrepared) Measure(maxWidth core.Points) core.Size {
	p.mu.Lock()
	if p.m0Set && p.m0Width == maxWidth {
		sz := p.m0Size
		p.mu.Unlock()
		return sz
	}
	sz := p.raw.Measure(maxWidth)
	if !p.m0Set {
		p.m0Set, p.m0Width, p.m0Size = true, maxWidth, sz
	}
	p.mu.Unlock()
	return sz
}

func (p *cachedPrepared) Layout(bounds core.Size) core.TextLayout {
	p.mu.Lock()
	out := p.raw.Layout(bounds)
	p.mu.Unlock()
	return out
}

func (p *cachedPrepared) Release() {}

// fonts is read-locked by each render, so that the fonts cannot change
// between two recordings of a frame.
var fonts sync.RWMutex

// fontGeneration increments whenever RegisterFont registers a new font,
// invalidating cached GPU text textures.
var fontGeneration atomic.Uint64

// newDrawing returns an empty drawing that measures text with the
// platform's engine and dithers what the platform rasterizes in 8 bits, whose
// shadows would show their steps.
func newDrawing() *core.Drawing { return core.NewDrawing(textEngine()).SetDither(true) }

// RegisterFont makes the families of a font file's data (TrueType,
// OpenType or a collection) available to the text compositions draw.
// Register fonts before rendering, as a frame must measure the same on
// every recording; during a render it returns ErrRendering. Where no
// windowless canvas player renders, it returns ErrNoRenderer.
func RegisterFont(data []byte) error {
	if !fonts.TryLock() {
		return ErrRendering
	}
	defer fonts.Unlock()
	err := nsgotest.RegisterFont(data)
	if err == nil {
		textCache.clear()
		splits.clear()
		fontGeneration.Add(1)
	}
	return err
}
