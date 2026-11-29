package motion

import (
	"errors"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// ErrRendering means a font was registered while a render was drawing.
var ErrRendering = errors.New("motion: register fonts before rendering, not during a render")

// textEngine is the platform's text engine, which measures, aligns and
// wraps the text frames draw as a canvas does; nil approximates.
var textEngine = sync.OnceValue(nsgotest.PlatformTextEngine)

// fonts is read-locked by each render, so that the fonts cannot change
// between two recordings of a frame.
var fonts sync.RWMutex

// newDrawing returns an empty drawing that measures text with the
// platform's engine.
func newDrawing() *core.Drawing { return core.NewDrawing(textEngine()) }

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
	return nsgotest.RegisterFont(data)
}
