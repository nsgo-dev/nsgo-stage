package motion

import (
	"context"
	"errors"
	"image"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gpu"
)

// fakeGPU stands in for the hardware GPU: devices that draw in software and
// fail as told.
type fakeGPU struct {
	// room is how many devices fit at once, all when 0.
	room int
	// fail returns the error, or nil, of a device's nth wait, the first of
	// which ends its making; both count from 0.
	fail func(device, wait int) error

	mu                sync.Mutex
	made, alive, most int
}

type fakeDevice struct {
	*gpu.SoftwareRenderer
	of      *fakeGPU
	n, wait int
	err     error
	once    sync.Once
}

// use has renders take their devices from f until t ends.
func (f *fakeGPU) use(t *testing.T) {
	t.Helper()
	needRenderer(t)
	was, no := hardware, noGPU.Swap(false)
	t.Cleanup(func() {
		hardware = was
		noGPU.Store(no)
		if f.alive != 0 {
			t.Errorf("%d devices were left open", f.alive)
		}
	})
	hardware = func() (gpuRenderer, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.room > 0 && f.alive >= f.room {
			return nil, gpu.Error{Code: gpu.ErrUnsupported, Message: "no hardware GPU device: out of memory"}
		}
		d := &fakeDevice{SoftwareRenderer: gpu.NewSoftwareRenderer(1, 1, gpu.FormatUndefined), of: f, n: f.made}
		f.made++
		f.alive++
		f.most = max(f.most, f.alive)
		return d, nil
	}
}

func (d *fakeDevice) WaitIdle() {
	d.SoftwareRenderer.WaitIdle()
	if d.of.fail != nil && d.err == nil {
		d.err = d.of.fail(d.n, d.wait)
	}
	d.wait++
}

func (d *fakeDevice) LastError() error { return errors.Join(d.err, d.SoftwareRenderer.LastError()) }

func (d *fakeDevice) Close() {
	d.once.Do(func() {
		d.SoftwareRenderer.Close()
		d.of.mu.Lock()
		d.of.alive--
		d.of.mu.Unlock()
	})
}

// movingLayer is a timeline whose frames differ and need a compositor.
func movingLayer(frames int) Timeline {
	return Timeline{Width: 48, Height: 32, Duration: lasting(frames), Background: core.RGB(0x203040), Tracks: drawn(func(d *core.Drawing, f Frame) {
		f.Layer(d, LayerOptions{Blur: 1}, func(d *core.Drawing) {
			d.SetFillColor(core.RGB(0xffc040)).FillRect(float32(f.Index), 8, 12, 12)
		})
	})}
}

func TestLostDevices(t *testing.T) {
	lost := gpu.Error{Code: gpu.ErrDeviceLost, Message: "reset"}
	memory := gpu.Error{Code: gpu.ErrOutOfMemory, Message: "OpenGL ran out of memory"}
	const frames = 24
	tl := movingLayer(frames)
	was := noGPU.Swap(true)
	want := renderAll(t, tl, Options{})
	noGPU.Store(was)

	for _, test := range []struct {
		name string
		gpu  *fakeGPU
		// least and made bound the devices the render makes, 0 for any number.
		least, made int
	}{
		{name: "none lost", gpu: &fakeGPU{}, made: maxDevices},
		{name: "room for one", gpu: &fakeGPU{room: 1}, made: 1},
		{name: "no memory at the start", gpu: &fakeGPU{fail: func(int, int) error { return memory }}, made: 1 + frames/retry},
		{name: "memory after a while", gpu: &fakeGPU{fail: func(device, _ int) error {
			if device == 0 {
				return memory
			}
			return nil
		}}, least: 2},
		{name: "no memory for the second", gpu: &fakeGPU{fail: func(device, _ int) error {
			if device == 1 {
				return memory
			}
			return nil
		}}, made: 2},
		{name: "one lost in the middle", gpu: &fakeGPU{fail: func(device, wait int) error {
			if device == 0 && wait == 4 {
				return memory
			}
			return nil
		}}},
		{name: "each lost after a few frames", gpu: &fakeGPU{fail: func(_, wait int) error {
			if wait == 4 {
				return lost
			}
			return nil
		}}},
		{name: "none after the first frames", gpu: &fakeGPU{fail: func(device, wait int) error {
			if device >= maxDevices || wait == 3 {
				return lost
			}
			return nil
		}}, made: maxDevices + maxLosses + frames/retry},
		{name: "none draws", gpu: &fakeGPU{fail: func(_, wait int) error {
			if wait > 0 {
				return memory
			}
			return nil
		}}, made: maxDevices + maxLosses + frames/retry},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := test.gpu
			f.use(t)
			got := renderAll(t, tl, Options{Workers: 8})
			if len(got) != frames {
				t.Fatalf("rendered %d frames, want %d", len(got), frames)
			}
			for i := range got {
				// The software device rounds an average the GPU's shader does.
				if over, most := diff(got[i], want[i], 1); over > 0 {
					t.Errorf("frame %d: %d pixels differ, most by %d", i, over, most)
				}
			}
			if f.most > maxDevices || f.room > 0 && f.most > f.room {
				t.Errorf("%d devices were open at once", f.most)
			}
			if f.made < test.least || test.made > 0 && f.made > test.made {
				t.Errorf("made %d devices, want %d to %d", f.made, test.least, test.made)
			}
			t.Logf("made %d devices, %d at once", f.made, f.most)
		})
	}
}

// TestNoDevice checks that a render without a GPU asks for one once, and
// rasterizes what has no effects as the CPU does.
func TestNoDevice(t *testing.T) {
	var asked atomic.Int32
	(&fakeGPU{}).use(t)
	hardware = func() (gpuRenderer, error) {
		asked.Add(1)
		return nil, gpu.Error{Code: gpu.ErrUnsupported}
	}
	tl := sceneComp(true)
	got := renderAll(t, tl, Options{To: 4, Workers: 4})
	if n := asked.Load(); n != 1 {
		t.Errorf("asked for a device %d times", n)
	}
	noGPU.Store(true)
	for i, want := range renderAll(t, tl, Options{To: 4}) {
		if over, most := diff(got[i], want, 0); over > 0 {
			t.Errorf("frame %d: %d pixels differ from the CPU's, most by %d", i, over, most)
		}
	}
}

// TestProgressCountsSoftware checks that a render tells how many of its frames
// the CPU drew.
func TestProgressCountsSoftware(t *testing.T) {
	const frames = retry + 4
	memory := gpu.Error{Code: gpu.ErrOutOfMemory}
	for _, test := range []struct {
		name string
		tl   Timeline
		fail func(device, wait int) error
		// from and to are the frames the CPU draws.
		from, to int
	}{
		{"on the GPU", movingLayer(frames), nil, 0, 0},
		{"no memory", movingLayer(frames), func(int, int) error { return memory }, 0, frames},
		{"no memory without effects", opsComp(frames), func(int, int) error { return memory }, 0, frames},
		{"memory after a while", movingLayer(frames), func(device, _ int) error {
			if device == 0 {
				return memory
			}
			return nil
		}, 0, retry},
		{"memory gone at the end", movingLayer(frames), func(device, wait int) error {
			// A device waits once when it is made.
			if device > 0 || wait > 5 {
				return memory
			}
			return nil
		}, 5, frames},
	} {
		t.Run(test.name, func(t *testing.T) {
			(&fakeGPU{fail: test.fail}).use(t)
			err := Frames(context.Background(), test.tl, Options{Workers: 1, Progress: func(p Progress) {
				if want := max(min(p.Done, test.to)-test.from, 0); p.Software != want {
					t.Errorf("%d of the first %d frames in software, want %d", p.Software, p.Done, want)
				}
			}}, func(int, *image.RGBA) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestDeviceFault checks that a fault other than a lost device fails the
// render rather than hiding in software.
func TestDeviceFault(t *testing.T) {
	(&fakeGPU{fail: func(_, wait int) error {
		if wait == 3 {
			return gpu.Error{Code: gpu.ErrShaderCompile, Message: "bad shader"}
		}
		return nil
	}}).use(t)
	err := Frames(context.Background(), movingLayer(12), Options{Workers: 4}, func(int, *image.RGBA) error { return nil })
	if !errors.Is(err, gpu.ErrShaderCompile) || !strings.Contains(err.Error(), "motion: frame ") {
		t.Errorf("the render ended with %v, want the frame's shader error", err)
	}
}

// TestSoftwareTextures checks that software compositors sharing a render let
// go of its pictures as the frames pass them, not after as many frames each.
func TestSoftwareTextures(t *testing.T) {
	const frames, shared = 80, 4
	tl := Timeline{Width: 32, Height: 32, Duration: lasting(frames), Tracks: drawn(func(d *core.Drawing, f Frame) {
		pic := f.Picture(16, 16, func(d *core.Drawing) {
			d.SetFillColor(core.RGB(uint32(f.Index)*0x030201)).FillRect(0, 0, 16, 16)
		})
		f.Layer(d, LayerOptions{Blur: 1}, func(d *core.Drawing) { d.DrawImage(pic, 8, 8) })
	})}
	needRenderer(t)
	ds := newDevices(tl, 1, 24)
	defer ds.close()
	pics, fx := newPictures(tl.scale(), false), newEffects()
	held := make([]*compositor, shared)
	for i := range frames {
		drawings, err := tl.record(i, pics, fx)
		if err != nil {
			t.Fatal(err)
		}
		steps, err := tl.plan(drawings[0], pics.take(i+1), fx.take())
		if err != nil {
			t.Fatal(err)
		}
		ds.software = nil
		if c := held[i%shared]; c != nil {
			ds.software = []*compositor{c}
		}
		if _, err := ds.compositeSoftware([][]step{steps}); err != nil {
			t.Fatal(err)
		}
		held[i%shared] = ds.software[0]
	}
	ds.software = held
	n := 0
	for _, c := range held {
		n += len(c.textures)
	}
	if n == 0 || n > frames/2 {
		t.Errorf("%d textures of pictures are left of %d", n, frames)
	}
}
