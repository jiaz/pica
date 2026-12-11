package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestSidebarNavigationEvidenceOnMac saves the Navigation section of the
// folder sidebar in a real window: with no folder open, then a photo opened
// on its own in a folder among dated siblings, with subfolders of its own,
// and then after going up into the folder they are in. It skips unless PICA_EVIDENCE_DIR names where to save them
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

	empty := nsgotest.Start(t, Root, nsgotest.Size(920, 620), nsgotest.Storage(map[string]string{
		"sidebar.shown": persistedJSON(t, true),
	}))
	empty.WaitFor("id:sidebar-navigation", 2*time.Second)
	empty.Settle()
	if err := os.WriteFile(filepath.Join(out, "sidebar-nav-empty.png"), empty.CapturePNG(), 0o644); err != nil {
		t.Fatal(err)
	}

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

// manualPhotos holds the photos TestManualSidebarGridOnMac shows: people-free
// pictures approved for the published manual, never committed.
const manualPhotos = ".nsgo/manual-photos"

// TestManualSidebarGridOnMac saves the manual's picture of the Folders
// sidebar beside the grid (docs/manual/images/browsing-sidebar-grid.webp): the
// photos in manualPhotos (or PICA_MANUAL_PHOTOS) in "Field Notes/Yellowstone",
// among sibling folders, one of them pinned to Places, and a subfolder of its
// own, the second photo highlighted, with the window in front. It runs when
// PICA_EVIDENCE_DIR is set and the folder holds JPEGs:
// `./scripts/screen-shots.sh --run TestManualSidebarGridOnMac .nsgo/<dir>`
// takes it off the screen, so the sidebar's glass shows what is behind the
// window, and ./scripts/pr-evidence.sh capture --run with the app's own
// capture.
func TestManualSidebarGridOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("records a real window: -target macos")
	}
	out := os.Getenv("PICA_EVIDENCE_DIR")
	// A -target macos test runs inside the app, not in the repository: find
	// the photos beside pr-evidence.sh's .nsgo/evidence-stage, or at
	// PICA_MANUAL_PHOTOS.
	src := os.Getenv("PICA_MANUAL_PHOTOS")
	if src == "" && out != "" {
		src = filepath.Join(filepath.Dir(out), filepath.Base(manualPhotos))
	}
	entries, _ := os.ReadDir(src)
	var photos []string
	for _, e := range entries {
		if n := strings.ToLower(e.Name()); !e.IsDir() && (strings.HasSuffix(n, ".jpg") || strings.HasSuffix(n, ".jpeg")) {
			photos = append(photos, e.Name())
		}
	}
	slices.Sort(photos)
	if out == "" || len(photos) < 2 {
		t.Skip("set PICA_EVIDENCE_DIR and put two or more JPEGs in " + manualPhotos + " (or PICA_MANUAL_PHOTOS)")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "Field Notes")
	album := filepath.Join(root, "Yellowstone")
	for _, d := range []string{"Canyons", "Grand Teton", "Sunflowers", filepath.Join("Yellowstone", "Favorites")} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range photos {
		b, err := os.ReadFile(filepath.Join(src, p))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(album, p), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	launchPath = filepath.Join(album, photos[0])
	t.Cleanup(func() { launchPath = "" })
	var vRef *viewer
	prev := onViewerCreated
	onViewerCreated = func(v *viewer) {
		vRef = v
		if prev != nil {
			prev(v)
		}
	}
	t.Cleanup(func() { onViewerCreated = prev })

	app := nsgotest.Start(t, Root, nsgotest.Size(784, 523), nsgotest.Storage(map[string]string{
		"sidebar.shown":         persistedJSON(t, true),
		"sidebar.pinnedFolders": persistedJSON(t, []string{filepath.Join(root, "Sunflowers")}),
	}))
	shown(t, app, photos[0])
	app.WaitFor("id:sidebar-child:Favorites", 5*time.Second)
	app.WaitFor("id:sidebar-pinned:Sunflowers", 5*time.Second)
	app.Key("g")
	app.WaitFor("id:grid", 5*time.Second)
	app.Key("right")
	app.Hover("id:sidebar-navigation")
	time.Sleep(3 * time.Second)
	saveWindowShot(t, app, vRef, filepath.Join(out, "manual-sidebar-grid.png"), func() { app.Hover("id:sidebar-navigation") })
}

// TestNavigationWhileReadingEvidenceOnMac saves the folder sidebar in a real
// window as it goes from a folder of no photos, "2026" among its fellow years
// in "Photos", into one of its dated subfolders: before, while the subfolder's
// read is held (the frames a slow read shows), and once it is read. It skips
// unless PICA_EVIDENCE_DIR names where to save them
// (./scripts/pr-evidence.sh capture --run).
func TestNavigationWhileReadingEvidenceOnMac(t *testing.T) {
	out := os.Getenv("PICA_EVIDENCE_DIR")
	if nsgotest.Target() != "macos" || out == "" {
		t.Skip("saves sidebar evidence in a real window: PICA_EVIDENCE_DIR with -target macos")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	photos := filepath.Join(t.TempDir(), "Lightroom", "Photos")
	for _, y := range []string{"2021", "2022", "2023", "2024", "2025"} {
		if err := os.MkdirAll(filepath.Join(photos, y), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	year := filepath.Join(photos, "2026")
	for _, d := range []string{"2026-09-27", "2026-10-04", "2026-10-13", "2026-11-02"} {
		if err := os.MkdirAll(filepath.Join(year, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	day := filepath.Join(year, "2026-10-13")
	img := image.NewRGBA(image.Rect(0, 0, 800, 540))
	for y := range 540 {
		for x := range 800 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(42 + 40*x/800), G: uint8(78 + 70*(540-y)/540), B: uint8(44 + 35*y/540), A: 255})
		}
	}
	writePNG(t, filepath.Join(day, "photo.png"), img)

	hold := holdFolderReads(t)
	launchPath = year
	t.Cleanup(func() { launchPath = "" })
	app := nsgotest.Start(t, Root, nsgotest.Size(920, 620), nsgotest.Storage(map[string]string{
		"sidebar.shown": persistedJSON(t, true),
	}))
	app.WaitFor("id:sidebar-child:2026-10-13", 5*time.Second)
	save := func(name string) {
		t.Helper()
		app.Hover("id:stage")
		app.Settle()
		if err := os.WriteFile(filepath.Join(out, name), app.CapturePNG(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	save("nav-reading-1-before.png")

	release := hold(day)
	app.Press("id:sidebar-child:2026-10-13")
	save("nav-reading-2-while-read.png")
	release()
	app.WaitUntil(5*time.Second, func() bool {
		vs := app.Query("id:photo:photo.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})
	app.WaitFor("id:sidebar-dir:2026-10-13", 2*time.Second)
	time.Sleep(400 * time.Millisecond)
	save("nav-reading-3-after.png")
}
