package main

import (
	"context"
	"errors"
	"testing"

	"github.com/nsgo-dev/nsgo-stage/audio"
	"github.com/nsgo-dev/nsgo-stage/examples/launch/locales"
	"github.com/nsgo-dev/nsgo-stage/motion"
)

// TestText checks that the film's text stays in the frame, long enough to
// read, and stands out from what is behind it.
func TestText(t *testing.T) {
	sound, err := audio.Render(context.Background(), soundtrack(length()))
	if err != nil {
		t.Fatal(err)
	}
	sc3d, err := openStage3D()
	if err != nil {
		t.Fatal(err)
	}
	defer sc3d.Close()
	for _, lang := range locales.Catalog.Languages() {
		found, err := motion.Check(context.Background(), film(sound, sc3d, locales.In(lang)), motion.CheckOptions{})
		if errors.Is(err, motion.ErrNoRenderer) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range found {
			t.Errorf("%s: %v", lang, f)
		}
	}
}
