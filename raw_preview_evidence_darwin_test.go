//go:build darwin

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/rawengine"
)

// heldEngine develops nothing until its test ends, so the stage keeps
// showing a RAW's embedded preview.
type heldEngine struct{ done chan struct{} }

func (heldEngine) Available() bool { return true }
func (heldEngine) Warmup()         {}
func (heldEngine) Evict(string)    {}
func (heldEngine) Close()          {}

func (e heldEngine) Render(ctx context.Context, _ rawengine.Request) (rawengine.Frame, error) {
	select {
	case <-ctx.Done():
		return rawengine.Frame{}, ctx.Err()
	case <-e.done:
		return rawengine.Frame{}, errors.New("held: the test ended")
	}
}

// TestRawPreviewEvidenceOnMac opens each RAW PICA_RAW_PREVIEW_PHOTOS lists
// (colon-separated) with an engine that develops nothing and saves the
// window as preview-<photo>.png in PICA_EVIDENCE_DIR: the embedded preview
// the stage shows while a RAW develops.
func TestRawPreviewEvidenceOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("decodes previews with ImageIO: -target macos")
	}
	list, out := os.Getenv("PICA_RAW_PREVIEW_PHOTOS"), os.Getenv("PICA_EVIDENCE_DIR")
	if list == "" || out == "" {
		t.Skip("PICA_RAW_PREVIEW_PHOTOS lists the RAWs, PICA_EVIDENCE_DIR where their shots go")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range strings.Split(list, ":") {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			held := heldEngine{done: make(chan struct{})}
			orig := newRawEngine
			newRawEngine = func() rawengine.Engine { return held }
			launchPath = path
			t.Cleanup(func() { close(held.done); newRawEngine, launchPath = orig, "" })
			app := nsgotest.Start(t, Root, nsgotest.Size(1280, 800))
			shown(t, app, name)
			// ImageIO decodes the preview at the size the stage shows it.
			time.Sleep(time.Second)
			app.Advance(100 * time.Millisecond)
			shot := filepath.Join(out, "preview-"+strings.ReplaceAll(name, ".", "-")+".png")
			if err := os.WriteFile(shot, app.CapturePNG(), 0o644); err != nil {
				t.Fatal(err)
			}
		})
	}
}
