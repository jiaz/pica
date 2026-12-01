package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestReleaseNotesOpensFromNavMenuAndFiltersVersions(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless menu and secondary window test")
	}
	dir := t.TempDir()
	helper := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} })
	writeTestPhoto(t, helper, dir, "a.png", image.Pt(400, 300))

	app := nsgotest.Start(t, Root,
		nsgotest.Size(900, 600),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(filepath.Join(dir, "a.png")): {Width: 400, Height: 300},
	}
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")

	// Never shown automatically on launch or photo open.
	if len(app.Surfaces()) != 1 {
		t.Fatalf("expected 1 surface on launch, got %d", len(app.Surfaces()))
	}

	// Open Release Notes from the navigation menu.
	app.Press("id:nav-menu")
	app.WaitFor("id:nav-release-notes", time.Second)
	app.Press("id:nav-release-notes")

	win := app.Surface("title:Release Notes")
	win.Find("id:release-notes-window")
	win.Find("id:release-notes-body")

	// All releases shown by default (includes both 0.1.5 and 0.1.0).
	win.Find("text:Pica 0.1.5")
	win.Find("text:Pica 0.1.0")

	// Filtering to a specific version shows only that version.
	win.Press("id:release-notes-filter-v0.1.4")
	win.WaitFor("text:Pica 0.1.4", time.Second)
	if win.Exists("text:Pica 0.1.0") {
		t.Fatal("filtering to v0.1.4 should hide v0.1.0")
	}

	// Clicking View on Web opens the matching version page.
	win.Press("id:release-notes-web")
	if len(app.OpenedURLs) != 1 || app.OpenedURLs[0] != "https://pica.flintwright.com/releases/v0.1.4/" {
		t.Fatalf("OpenedURLs = %v, want [https://pica.flintwright.com/releases/v0.1.4/]", app.OpenedURLs)
	}

	// Switching back to All restores the full release notes and opens the index URL.
	win.Press("id:release-notes-filter-all")
	win.WaitFor("text:Pica 0.1.0", time.Second)
	win.Press("id:release-notes-web")
	if len(app.OpenedURLs) != 2 || !strings.HasSuffix(app.OpenedURLs[1], "/releases/") {
		t.Fatalf("OpenedURLs after All = %v", app.OpenedURLs)
	}

	if !win.Close() {
		t.Fatal("Close() did not close Release Notes window")
	}
	if n := len(app.Surfaces()); n != 1 {
		t.Fatalf("after Close: got %d open surfaces, want 1", n)
	}
}

func TestReleaseNotesOpensFromSystemMenuOnEmptyWindow(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless system menu test")
	}
	app := nsgotest.Start(t, Root,
		nsgotest.Size(900, 600),
		nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}),
	)
	app.Press("id:win-menu")
	if len(app.PopupMenu) == 0 {
		t.Fatal("pressing win-menu did not open application popup menu")
	}
	app.ChoosePopup("Pica", "Release Notes…")
	app.WaitFor("id:release-notes-dialog", time.Second)
	app.Find("id:release-notes-body")
	app.Find("text:Pica 0.1.5")

	app.Press("role:button Done")
	app.WaitForGone("id:release-notes-dialog", time.Second)
}

func TestReleaseNotesWindowOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("real macOS Release Notes window test")
	}
	dir := t.TempDir()
	photo := filepath.Join(dir, "sample.png")
	f, err := os.Create(photo)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 640, 480))); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	launchPath = photo
	t.Cleanup(func() { launchPath = "" })

	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600))
	shown(t, app, "sample.png")

	// Wake the auto-hiding floating HUD, then open Release Notes from the nav menu.
	app.Hover("id:stage")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:nav-bar").Style.Opacity == 1
	})
	app.Press("id:nav-menu")
	app.WaitFor("id:nav-release-notes", 2*time.Second)
	app.Press("id:nav-release-notes")

	win := app.Surface("title:Release Notes")
	win.Find("id:release-notes-window")
	win.WaitFor("text:Pica 0.1.5", 2*time.Second)
	win.Screenshot("release-notes")

	win.Press("id:release-notes-filter-v0.1.4")
	win.WaitFor("text:Pica 0.1.4", 2*time.Second)
	win.Screenshot("release-notes-v0.1.4")

	win.Key("escape")
	app.WaitUntil(2*time.Second, func() bool { return len(app.Surfaces()) == 1 })
}
