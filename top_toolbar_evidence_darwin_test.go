package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestTopToolbarEvidenceOnMac saves the window's top bar in a real window
// with each mix of the Folders sidebar and the Inspector open, in the grid,
// with a photo zoomed past the stage's top and with the photo toolbar in
// the top bar, and the Settings window choosing where the toolbar goes. It skips unless PICA_EVIDENCE_DIR names where to save them
// (./scripts/pr-evidence.sh capture --run).
//
// A capture of the app's own window leaves out the desktop its sidebar
// material blends with. With PICA_SCREEN_CAPTURE naming a folder, each shot
// is instead taken off the screen by a process outside the app that may
// record it: the test writes shot.json there ({"window_id", "name"}, and
// with the menu open "region", the window's frame on the screen, since the
// menu shows in a window of its own) and waits for <name>.png to appear
// (./scripts/screen-shots.sh).
func TestTopToolbarEvidenceOnMac(t *testing.T) {
	out := os.Getenv("PICA_EVIDENCE_DIR")
	if nsgotest.Target() != "macos" || out == "" {
		t.Skip("saves top toolbar evidence in a real window: PICA_EVIDENCE_DIR with -target macos")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "Pacific Northwest")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tints := []color.RGBA{{56, 134, 196, 255}, {196, 120, 64, 255}, {72, 160, 96, 255}}
	for i, c := range tints {
		img := image.NewRGBA(image.Rect(0, 0, 1500, 1000))
		for y := range 1000 {
			for x := range 1500 {
				img.SetRGBA(x, y, color.RGBA{R: uint8(int(c.R) * (1500 - x/3) / 1500), G: uint8(int(c.G) * (1000 - y/3) / 1000), B: c.B, A: 255})
			}
		}
		writePNG(t, filepath.Join(dir, []string{"cascades.png", "coast.png", "forest.png"}[i]), img)
	}
	launchPath = filepath.Join(dir, "cascades.png")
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

	shots := []struct {
		name             string
		sidebar, inspect bool
		grid, zoom       bool
		topBar           bool // the photo toolbar in the top bar
		menu             bool // the top bar's menu open
	}{
		{"top-both", true, true, false, false, false, false},
		{"top-inspector", false, true, false, false, false, false},
		{"top-sidebar", true, false, false, false, false, false},
		{"top-none", false, false, false, false, false, false},
		{"top-grid", true, false, true, false, false, false},
		{"top-zoomed", true, false, false, true, false, false},
		{"top-toolbar-none", false, false, false, false, true, false},
		{"top-toolbar-both", true, true, false, false, true, false},
		{"top-toolbar-zoomed", false, true, false, true, true, false},
		{"top-toolbar-grid", true, false, true, false, true, false},
		{"top-toolbar-menu", false, false, false, false, true, true},
		{"top-menu", true, false, false, false, false, true},
		{"top-grid-menu", true, false, true, false, false, true},
	}
	for _, s := range shots {
		t.Run(s.name, func(t *testing.T) { // each window closes before the next opens
			place := toolbarFloating
			if s.topBar {
				place = toolbarTopBar
			}
			app := nsgotest.Start(t, Root, nsgotest.Size(1200, 760), nsgotest.Storage(map[string]string{
				"sidebar.shown":     persistedJSON(t, s.sidebar),
				"info.shown":        persistedJSON(t, s.inspect),
				"toolbar.placement": persistedJSON(t, place),
			}))
			shown(t, app, "cascades.png")
			if s.grid {
				app.Key("g")
				app.WaitFor("id:grid", 5*time.Second)
			}
			if s.zoom {
				for range 4 {
					app.Key("=") // past the stage's edges
				}
			}
			wake := func() { app.Hover("id:stage") }
			if s.menu {
				wake = func() {
					app.Hover("id:stage")
					if !onEngine(vRef, func() bool { return vRef.navMenuOpen.GetUntracked() }) {
						app.Press("id:nav-menu")
					}
				}
			}
			saveShot(t, app, vRef, filepath.Join(out, s.name+".png"), wake, s.menu)
		})
	}
	t.Run("settings-toolbar", func(t *testing.T) {
		app := nsgotest.Start(t, Root, nsgotest.Size(1200, 760), nsgotest.Storage(map[string]string{
			"toolbar.placement": persistedJSON(t, toolbarTopBar),
		}))
		shown(t, app, "cascades.png")
		app.Key("mod+,")
		settings := app.Surface("title:Settings")
		settings.WaitFor("id:settings-toolbar-row", 5*time.Second)
		time.Sleep(600 * time.Millisecond)
		if err := os.WriteFile(filepath.Join(out, "settings-toolbar.png"), settings.CapturePNG(), 0o644); err != nil {
			t.Fatal(err)
		}
	})
}

// saveWindowShot saves v's window to path with the app in front, after
// wake (what brings the window's controls up, or nil), 600 ms and a settle:
// taken off the screen when PICA_SCREEN_CAPTURE names a folder
// (./scripts/screen-shots.sh), so the sidebar material shows what is behind
// the window, and otherwise the app's own capture of the window. A shot the
// app left the front during (another app taking it, on a Mac in use) is
// taken again.
func saveWindowShot(t *testing.T, app *nsgotest.App, v *viewer, path string, wake func()) {
	t.Helper()
	saveShot(t, app, v, path, wake, false)
}

// saveShot is saveWindowShot, and with overlays, taken off the screen, the
// window's area with what shows over it: a menu, which shows in a window of
// its own.
func saveShot(t *testing.T, app *nsgotest.App, v *viewer, path string, wake func(), overlays bool) {
	t.Helper()
	screen := os.Getenv("PICA_SCREEN_CAPTURE")
	name := strings.TrimSuffix(filepath.Base(path), ".png")
	capture := func() []byte {
		if screen == "" {
			return app.CapturePNG()
		}
		id := onEngine(v, func() uintptr {
			h, _ := desktop.NativeWindow(v.cx)
			return h.Handle
		})
		ask := map[string]any{"window_id": id, "name": name}
		if overlays {
			f := onEngine(v, func() desktop.WindowFrame { return desktop.Frame(v.cx) })
			ask["region"] = fmt.Sprintf("%g,%g,%g,%g", f.X, f.Y, f.Width, f.Height)
		}
		req, _ := json.Marshal(ask)
		if err := os.WriteFile(filepath.Join(screen, "shot.json"), req, 0o644); err != nil {
			t.Fatal(err)
		}
		shot := filepath.Join(screen, name+".png")
		if !waitCond(t, 30*time.Second, "the screen capture of "+name, func() bool {
			_, err := os.Stat(shot)
			return err == nil
		}) {
			t.Fatalf("no %s from the screen capture", shot)
		}
		b, err := os.ReadFile(shot)
		if err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(shot)
		return b
	}
	for range 5 {
		activateTestApp(t, v)
		if wake != nil {
			wake()
		}
		time.Sleep(600 * time.Millisecond)
		app.Settle()
		b := capture()
		if testAppActive(v) {
			if err := os.WriteFile(path, b, 0o644); err != nil {
				t.Fatal(err)
			}
			return
		}
		t.Logf("taking %s again: the app left the front", name)
	}
	t.Fatalf("no shot of %s with the app in front", name)
}
