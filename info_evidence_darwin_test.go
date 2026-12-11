package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestInfoPanelEvidenceOnMac shows each photo PICA_INFO_PHOTOS lists
// (colon-separated) with the info panel open and saves the window as
// info-<photo>.png in PICA_EVIDENCE_DIR: the evidence of what the panel reads
// from a file. The photos are copied into /tmp/Photos first, so the panel's
// folder row names no one's folders.
func TestInfoPanelEvidenceOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("decodes photos with ImageIO: -target macos")
	}
	list, out := os.Getenv("PICA_INFO_PHOTOS"), os.Getenv("PICA_EVIDENCE_DIR")
	if list == "" || out == "" {
		t.Skip("PICA_INFO_PHOTOS lists the photos, PICA_EVIDENCE_DIR where their shots go")
	}
	dir := filepath.Join("/tmp", "Photos")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	var names []string
	for _, src := range strings.Split(list, ":") {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(src)
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	// The folder lists them in Finder's order; step through it from the first.
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	launchPath = filepath.Join(dir, names[0])
	t.Cleanup(func() { launchPath = "" })
	app := nsgotest.Start(t, Root, nsgotest.Size(1280, 800))
	for i, name := range names {
		if i > 0 {
			app.Key("right")
		}
		app.WaitUntil(10*time.Second, func() bool {
			p := app.Query("id:photo:" + name)
			return len(p) == 1 && p[0].Style.Opacity == 1
		})
		if i == 0 {
			app.Key("i")
			slidePanels(app)
			app.WaitFor("id:info", 5*time.Second)
		}
		// The panel's EXIF is read off the main thread; the window's clock
		// is the test's.
		time.Sleep(1500 * time.Millisecond)
		app.Advance(100 * time.Millisecond)
		// Below a RAW's sections, the panel's rows end past the window's edge.
		app.ScrollIntoView("id:info")
		app.Advance(100 * time.Millisecond)
		shot := filepath.Join(out, "info-"+strings.ReplaceAll(name, ".", "-")+".png")
		if err := os.WriteFile(shot, app.CapturePNG(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
