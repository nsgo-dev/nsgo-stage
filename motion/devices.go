package motion

import (
	"errors"
	"image"
	"sync"

	"github.com/nsgo-dev/nsgo/gpu"
)

// maxDevices is how many GPU devices a render composites on at most. More
// than a few only wait for each other on the one GPU behind them, and each
// takes memory of its own.
const maxDevices = 3

// maxLosses is how many devices in a row a render loses, with no other left
// and no frame composited in between, before it goes on in software.
const maxLosses = 3

// retry is after how many frames composited in software a render asks for a
// device again: its memory may have been short for a moment only, and asking
// costs little next to those frames.
const retry = 16

// devices are the compositors a render's workers share, each used by one
// worker at a time.
//
// A device is opened when a frame finds none free, so there are as many as
// keep busy. One the GPU has no memory for, or takes back, is closed, and its
// frame is composited anew on those left, which from then on are all there
// are. With none left, frames are composited in software by the same shaders,
// so that they look like those around them, and a device is asked for again
// every so many of them.
type devices struct {
	comp    Composition
	samples int

	mu sync.Mutex
	// changed is signaled when a device is freed, opened or closed.
	changed sync.Cond
	// free are the open devices no worker holds, the last used at the end, as
	// it is likeliest to have what the next frame draws.
	free []*compositor
	// open counts the devices, held ones included, of at most limit.
	open, limit int
	// opening is set while a worker opens a device. Others wait for it rather
	// than compete with it for memory.
	opening bool
	// drawn is whether a device was ever opened, and losses how many were lost
	// with no other left since one last composited a frame.
	drawn  bool
	losses int
	// inSoftware counts the frames composited in software since a device was
	// last asked for.
	inSoftware int
	// absent is whether plain frames are left to the CPU, decided once, so
	// that they all look alike.
	absent func() (bool, error)
	// software are the software compositors no worker holds.
	software []*compositor
}

// newDevices returns the devices for frames of comp averaging samples samples,
// used by workers workers.
func newDevices(comp Composition, samples, workers int) *devices {
	ds := &devices{comp: comp, samples: samples, limit: min(max(workers, 1), maxDevices)}
	ds.changed.L = &ds.mu
	ds.absent = sync.OnceValues(ds.none)
	return ds
}

// close closes every device. No worker may hold one.
func (ds *devices) close() {
	for _, c := range append(ds.free, ds.software...) {
		c.close()
	}
	ds.free, ds.software, ds.open = nil, nil, 0
}

// none reports whether there is no device, trying to open one.
func (ds *devices) none() (bool, error) {
	if noGPU.Load() {
		return true, nil
	}
	c, err := ds.take()
	if c != nil {
		ds.put(c, false)
	}
	return c == nil, err
}

// take returns a device for one frame, or nil when none is to be had. It waits
// while all are held.
func (ds *devices) take() (*compositor, error) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	for {
		if n := len(ds.free); n > 0 {
			c := ds.free[n-1]
			ds.free = ds.free[:n-1]
			return c, nil
		}
		// A render whose first device does not open may have no GPU at all.
		if (ds.losses >= maxLosses || !ds.drawn && ds.losses > 0) && ds.inSoftware < retry {
			return nil, nil
		}
		if ds.opening || ds.open >= ds.limit {
			ds.changed.Wait()
			continue
		}
		ds.opening = true
		ds.inSoftware = 0
		ds.mu.Unlock()
		c, err := ds.comp.newCompositor(ds.samples, false)
		ds.mu.Lock()
		ds.opening = false
		ds.changed.Broadcast()
		switch {
		case err == nil:
			c.keep = max(keep/ds.limit, 1)
			ds.open++
			ds.drawn = true
			return c, nil
		case !gpuLost(err):
			return nil, err
		case ds.open == 0:
			ds.losses++
			return nil, nil
		}
		ds.limit = ds.open
	}
}

// put gives back a device, which composited a frame if it did.
func (ds *devices) put(c *compositor, did bool) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	ds.free = append(ds.free, c)
	if did {
		ds.losses = 0
	}
	ds.changed.Signal()
}

// drop closes a device that failed and reports whether others are open.
func (ds *devices) drop(c *compositor) bool {
	c.close()
	ds.mu.Lock()
	defer ds.mu.Unlock()
	ds.open--
	ds.limit = max(ds.open, 1)
	if ds.open == 0 {
		ds.losses++
	}
	ds.changed.Broadcast()
	return ds.open > 0
}

// composite composites a frame's samples on a device, or in software when none
// is to be had, which software reports.
func (ds *devices) composite(samples [][]step) (img *image.RGBA, software bool, err error) {
	for !noGPU.Load() {
		c, err := ds.take()
		if err != nil {
			return nil, false, err
		}
		if c == nil {
			break
		}
		img, err := c.composite(samples)
		if err == nil {
			ds.put(c, true)
			return img, false, nil
		}
		others := ds.drop(c)
		if !gpuLost(err) {
			return nil, false, err
		}
		if !others {
			break
		}
	}
	img, err = ds.compositeSoftware(samples)
	return img, true, err
}

func (ds *devices) compositeSoftware(samples [][]step) (*image.RGBA, error) {
	ds.mu.Lock()
	var c *compositor
	if n := len(ds.software); n > 0 {
		c, ds.software = ds.software[n-1], ds.software[:n-1]
	}
	ds.mu.Unlock()
	if c == nil {
		var err error
		if c, err = ds.comp.newCompositor(ds.samples, true); err != nil {
			return nil, err
		}
		// Each composites one frame in so many, so that together they would
		// soon hold the whole film, and an upload only copies memory.
		c.keep = 1
	}
	img, err := c.composite(samples)
	if err != nil {
		c.close()
		return nil, err
	}
	ds.mu.Lock()
	ds.inSoftware++
	ds.software = append(ds.software, c)
	ds.mu.Unlock()
	return img, nil
}

// newCompositor makes a compositor of c's frames averaging samples samples.
func (c Composition) newCompositor(samples int, software bool) (*compositor, error) {
	_, clear := c.clearColor()
	return newCompositor(c.Width, c.Height, samples, clear, software)
}

// gpuLost reports whether err says that there is no GPU to composite on, or no
// longer one: missing, out of memory or reset. Another error is a fault that
// software would only hide, such as a shader that does not compile.
func gpuLost(err error) bool {
	return errors.Is(err, gpu.ErrUnsupported) || errors.Is(err, gpu.ErrOutOfMemory) || errors.Is(err, gpu.ErrDeviceLost)
}
