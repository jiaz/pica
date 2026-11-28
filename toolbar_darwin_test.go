//go:build darwin

package main

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/exiftest"
)

// TestToolbarScreenshotsOnMac renders the top-left navigation/view pill,
// streamlined bottom photo toolbar, both menus and grid mode in a real
// macOS window for visual inspection.
func TestToolbarScreenshotsOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("visual verification on macOS")
	}
	dir := filepath.Join(t.TempDir(), "Kyoto Trip")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Write colorful sample photos so the glass pills' translucency shows clearly.
	palette := [][2]color.RGBA{
		{{220, 95, 70, 255}, {40, 110, 180, 255}},
		{{50, 155, 110, 255}, {235, 175, 60, 255}},
		{{130, 80, 195, 255}, {65, 165, 200, 255}},
	}
	var first string
	for i, cols := range palette {
		p := filepath.Join(dir, string(rune('a'+i))+".png")
		if i == 0 {
			first = p
		}
		img := image.NewRGBA(image.Rect(0, 0, 1600, 1000))
		for y := range 1000 {
			for x := range 1600 {
				t0 := float64(x) / 1600
				t1 := float64(y) / 1000
				c := color.RGBA{
					R: uint8(float64(cols[0].R)*(1-t0) + float64(cols[1].R)*t0),
					G: uint8(float64(cols[0].G)*(1-t1) + float64(cols[1].G)*t1),
					B: uint8(float64(cols[0].B)*(1-t0*0.5) + float64(cols[1].B)*(t0*0.5)),
					A: 255,
				}
				img.SetRGBA(x, y, c)
			}
		}
		writePNG(t, p, img)
	}
	app, ok := showLoaded(t, first, 1000, 680)
	if !ok {
		t.Fatalf("photo didn't load:\n%s", app.Dump())
	}
	app.Hover("id:stage")
	app.WaitUntil(time.Second, func() bool {
		return app.Find("id:toolbar").Style.Opacity == 1 && app.Find("id:nav-bar").Style.Opacity == 1
	})
	app.Screenshot("toolbar-stage")

	app.Press("id:nav-menu")
	app.WaitFor("role:menuitem Open Folder…", time.Second)
	app.Screenshot("toolbar-nav-menu")
	app.Key("escape")

	app.Press("id:toolbar-filmstrip")
	app.Press("id:toolbar-info")
	app.WaitFor("id:filmstrip", time.Second)
	app.WaitFor("id:info", time.Second)
	app.Press("id:toolbar-more")
	app.WaitFor("role:menuitem Move to Trash", time.Second)
	app.Screenshot("toolbar-menu-and-panels")
	app.Key("escape")

	app.Press("id:nav-mode-grid")
	app.WaitFor("id:grid", time.Second)
	app.Screenshot("toolbar-grid")
}

// TestInfoPanelInvalidUTF8OnMac verifies that malformed non-UTF-8 EXIF
// strings never reach CoreText and crash NSGo's apple.utf16Offsets.
func TestInfoPanelInvalidUTF8OnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("exercises Apple CoreText on macOS")
	}
	path, err := exiftest.PhoneJPEG(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// 7-byte non-UTF-8 model ("Cam123\xff") mirrors the crash in apple.utf16Offsets.
	patched := bytes.Replace(raw, []byte("Apple\x00"), []byte("\x00\x00\x00\x00\x00\x00"), 1)
	patched = bytes.Replace(patched, []byte("iPhone 15 Pro\x00"), []byte("Cam123\xff\x00\x00\x00\x00\x00\x00\x00"), 1)
	if err := os.WriteFile(path, patched, 0o644); err != nil {
		t.Fatal(err)
	}
	app, ok := showLoaded(t, path, 800, 600)
	if !ok {
		t.Fatalf("photo didn't load:\n%s", app.Dump())
	}
	app.Key("i")
	app.WaitFor("text:Cam123", 2*time.Second)
}
