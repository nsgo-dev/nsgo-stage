package motion

import (
	"bufio"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Image renders one frame of the timeline into a PNG or JPEG file at
// path, picking the format from its extension. It renders frame opts.From
// (0 by default), gives a timeline without a length, as a static
// screen is, one frame, keeps a transparent timeline's alpha in a .png, and encodes
// a .jpg or .jpeg at Options.Quality.
func Image(ctx context.Context, tl Timeline, path string, opts Options) error {
	encode, err := fileImageEncoder(path, opts.Quality, png.DefaultCompression)
	if err != nil {
		return err
	}
	tl = tl.orStill()
	opts.To, opts.Workers = opts.From+1, 1
	var img *image.RGBA
	if err := Frames(ctx, tl, opts, func(_ int, frame *image.RGBA) error {
		img = frame
		return nil
	}); err != nil {
		return err
	}
	return writeFile(ctx, path, func(w io.Writer) error {
		return encode(w, img)
	})
}

// Images renders the timeline's frames into image files named by
// pattern, a path with a verb for the frame's index such as
// "frames/%04d.png". A .png keeps a transparent timeline's alpha;
// a .jpg or .jpeg is encoded at Options.Quality. The images encode on
// all workers while the next frames draw.
func Images(ctx context.Context, tl Timeline, pattern string, opts Options) error {
	encode, err := imageEncoder(pattern, opts.Quality)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(fmt.Sprintf(pattern, 0)), 0o755); err != nil {
		return err
	}
	return framesOnWorkers(ctx, tl, opts, func(index int, img *image.RGBA) error {
		return writeImage(fmt.Sprintf(pattern, index), img, encode)
	})
}

// framesOnWorkers renders like Frames and runs fn on each frame on up to
// opts.workers() goroutines at once, while the next frames draw. It
// returns once every fn has, with the first error.
func framesOnWorkers(ctx context.Context, tl Timeline, opts Options, fn func(index int, img *image.RGBA) error) error {
	return eachOnWorkers(opts.workers(), func(run func(int, *image.RGBA) error) error {
		return Frames(ctx, tl, opts, run)
	}, fn)
}

// eachOnWorkers calls render with a function that runs fn on up to workers
// goroutines at once, and returns once every fn has, with the first error.
func eachOnWorkers(workers int, render func(run func(int, *image.RGBA) error) error, fn func(index int, img *image.RGBA) error) error {
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
		slots = make(chan struct{}, workers)
	)
	failed := func() error {
		mu.Lock()
		defer mu.Unlock()
		return first
	}
	err := render(func(index int, img *image.RGBA) error {
		if err := failed(); err != nil {
			return err
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if err := fn(index, img); err != nil {
				mu.Lock()
				first = cmpErr(first, err)
				mu.Unlock()
			}
		})
		return nil
	})
	wg.Wait()
	return cmpErr(err, first)
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func imageEncoder(pattern string, quality int) (func(io.Writer, image.Image) error, error) {
	if !strings.Contains(pattern, "%") {
		return nil, fmt.Errorf("motion: pattern %q has no verb for the frame's index", pattern)
	}
	return fileImageEncoder(pattern, quality, png.BestSpeed)
}

func fileImageEncoder(path string, quality int, pngLevel png.CompressionLevel) (func(io.Writer, image.Image) error, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		enc := png.Encoder{CompressionLevel: pngLevel}
		return enc.Encode, nil
	case ".jpg", ".jpeg":
		if quality <= 0 {
			quality = 90
		}
		q := min(quality, 100)
		return func(w io.Writer, img image.Image) error {
			return jpeg.Encode(w, img, &jpeg.Options{Quality: q})
		}, nil
	}
	return nil, fmt.Errorf("motion: %q is neither a PNG nor a JPEG", path)
}

func writeImage(path string, img image.Image, encode func(io.Writer, image.Image) error) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := encode(f, img); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}

// writeFile writes the file at path through write, under a temporary name
// beside it until it is whole, so that an error or the end of ctx leaves
// no file there.
func writeFile(ctx context.Context, path string, write func(io.Writer) error) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.part")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	b := bufio.NewWriter(f)
	if err := write(b); err != nil {
		return err
	}
	if err := b.Flush(); err != nil {
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
