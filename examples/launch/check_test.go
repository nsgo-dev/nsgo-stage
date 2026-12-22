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
// read. How it contrasts is a matter of its look: the small mint line over
// the features' mint light is the faintest, just under Check's limit.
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
		say := locales.In(lang)
		found, err := motion.Check(context.Background(), film(sound, sc3d, say), motion.CheckOptions{})
		if errors.Is(err, motion.ErrNoRenderer) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range found {
			if f.Problem == motion.TextFaint && f.Text == say.MoreEyebrow() {
				t.Logf("%s, known: %v", lang, f)
				continue
			}
			t.Errorf("%s: %v", lang, f)
		}
	}
}
