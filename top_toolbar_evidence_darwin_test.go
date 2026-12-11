package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestTopToolbarEvidenceOnMac saves the window's top bar in a real window
// with each mix of the Folders sidebar and the Inspector open, in the grid
// and with a photo zoomed past the stage's top. It skips unless PICA_EVIDENCE_DIR names where to save them
// (./scripts/pr-evidence.sh capture --run).
//
// A capture of the app's own window leaves out the desktop its sidebar
// material blends with. With PICA_SCREEN_CAPTURE naming a folder, each shot
// is instead taken off the screen by a process outside the app that may
// record it: the test writes shot.json there ({"window_id", "name"}) and
// waits for <name>.png to appear (./scripts/screen-shots.sh).
func TestTopToolbarEvidenceOnMac(t *testing.T) {
	out := os.Getenv("PICA_EVIDENCE_DIR")
	if nsgotest.Target() != "macos" || out == "" {
		t.Skip("saves top toolbar evidence in a real window: PICA_EVIDENCE_DIR with -target macos")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	screen := os.Getenv("PICA_SCREEN_CAPTURE")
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
	}{
		{"top-both", true, true, false, false},
		{"top-inspector", false, true, false, false},
		{"top-sidebar", true, false, false, false},
		{"top-none", false, false, false, false},
		{"top-grid", true, false, true, false},
		{"top-zoomed", true, false, false, true},
	}
	for _, s := range shots {
		t.Run(s.name, func(t *testing.T) { // each window closes before the next opens
			app := nsgotest.Start(t, Root, nsgotest.Size(1200, 760), nsgotest.Storage(map[string]string{
				"sidebar.shown": persistedJSON(t, s.sidebar),
				"info.shown":    persistedJSON(t, s.inspect),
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
			activateTestApp(t)
			app.Hover("id:stage")
			time.Sleep(600 * time.Millisecond)
			app.Settle()
			if screen == "" {
				if err := os.WriteFile(filepath.Join(out, s.name+".png"), app.CapturePNG(), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			id := onEngine(vRef, func() uintptr {
				h, _ := desktop.NativeWindow(vRef.cx)
				return h.Handle
			})
			req, _ := json.Marshal(map[string]any{"window_id": id, "name": s.name})
			if err := os.WriteFile(filepath.Join(screen, "shot.json"), req, 0o644); err != nil {
				t.Fatal(err)
			}
			shot := filepath.Join(screen, s.name+".png")
			if !waitCond(t, 30*time.Second, "the screen capture of "+s.name, func() bool {
				_, err := os.Stat(shot)
				return err == nil
			}) {
				t.Fatalf("no %s from the screen capture", shot)
			}
			b, err := os.ReadFile(shot)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(out, s.name+".png"), b, 0o644); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// activateTestApp brings the test process to the front, so its window looks
// as an app's does in use: a test window becomes key without its app being
// the active one, which leaves the window's surfaces in their inactive look.
// It asks System Events, as the test's terminal may (AppKit's own
// activation is the active app's to grant).
func activateTestApp(t *testing.T) {
	script := fmt.Sprintf(`tell application "System Events" to set frontmost of (first process whose unix id is %d) to true`, os.Getpid())
	if out, err := exec.Command("/usr/bin/osascript", "-e", script).CombinedOutput(); err != nil {
		t.Logf("bringing the test to the front: %v: %s", err, out)
	}
}
