package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestSidebarNavigationEvidenceOnMac saves the Navigation section of the
// folder sidebar in a real window: a folder among dated siblings, with
// subfolders of its own, and then after going up into the folder they are
// in. It skips unless PICA_EVIDENCE_DIR names where to save them
// (./scripts/pr-evidence.sh capture --run).
func TestSidebarNavigationEvidenceOnMac(t *testing.T) {
	out := os.Getenv("PICA_EVIDENCE_DIR")
	if nsgotest.Target() != "macos" || out == "" {
		t.Skip("saves sidebar evidence in a real window: PICA_EVIDENCE_DIR with -target macos")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	year := filepath.Join(t.TempDir(), "2026")
	for _, d := range []string{"2026-02-16", "2026-02-17", "2026-02-28", "2026-03-01", "2026-04-01", "2026-04-07", "2026-04-08", "2026-05-02"} {
		if err := os.MkdirAll(filepath.Join(year, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	current := filepath.Join(year, "2026-03-01")
	for _, d := range []string{"Edits", "Picks"} {
		if err := os.MkdirAll(filepath.Join(current, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, 800, 540))
	for y := range 540 {
		for x := range 800 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(42 + 40*x/800), G: uint8(78 + 70*(540-y)/540), B: uint8(44 + 35*y/540), A: 255})
		}
	}
	photo := filepath.Join(current, "photo.png")
	writePNG(t, photo, img)
	launchPath = photo
	t.Cleanup(func() { launchPath = "" })

	app := nsgotest.Start(t, Root, nsgotest.Size(920, 620), nsgotest.Storage(map[string]string{
		"sidebar.shown": persistedJSON(t, true),
	}))
	app.WaitUntil(5*time.Second, func() bool {
		vs := app.Query("id:photo:photo.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})
	app.WaitFor("id:sidebar-parent", 2*time.Second)
	app.WaitFor("id:sidebar-child:Picks", 2*time.Second)
	save := func(name string) {
		t.Helper()
		app.Settle()
		if err := os.WriteFile(filepath.Join(out, name), app.CapturePNG(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	save("sidebar-nav.png")

	app.Press("id:sidebar-parent")
	app.WaitUntil(2*time.Second, func() bool { return app.Find("id:nav-folder").Text == "2026" })
	app.WaitFor("id:sidebar-child:2026-05-02", 2*time.Second)
	app.Hover("id:stage")
	time.Sleep(400 * time.Millisecond)
	save("sidebar-nav-up.png")
}
