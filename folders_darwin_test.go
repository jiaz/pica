//go:build darwin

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

// TestFoldersAndSettingsScreenshotsOnMac renders the left folder sidebar
// (single-photo and grid modes) and the standalone Settings window in real
// macOS windows for visual verification.
func TestFoldersAndSettingsScreenshotsOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("visual verification on macOS")
	}
	root := filepath.Join(t.TempDir(), "2026 Japan")
	hokkaido := filepath.Join(root, "Hokkaido")
	kyoto := filepath.Join(root, "Kyoto")
	day1 := filepath.Join(kyoto, "Day 1 - Arashiyama")
	day2 := filepath.Join(kyoto, "Day 2 - Fushimi Inari")
	osaka := filepath.Join(root, "Osaka")
	for _, d := range []string{hokkaido, kyoto, day1, day2, osaka} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	makeGradient := func(p string, c0, c1 color.RGBA) {
		img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
		for y := range 800 {
			for x := range 1200 {
				t0 := float64(x) / 1200
				t1 := float64(y) / 800
				img.SetRGBA(x, y, color.RGBA{
					R: uint8(float64(c0.R)*(1-t0) + float64(c1.R)*t0),
					G: uint8(float64(c0.G)*(1-t1) + float64(c1.G)*t1),
					B: uint8(float64(c0.B)*(1-t0*0.5) + float64(c1.B)*(t0*0.5)),
					A: 255,
				})
			}
		}
		writePNG(t, p, img)
	}
	first := filepath.Join(kyoto, "temple.png")
	makeGradient(first, color.RGBA{220, 95, 70, 255}, color.RGBA{45, 110, 185, 255})
	makeGradient(filepath.Join(kyoto, "bamboo.png"), color.RGBA{55, 155, 105, 255}, color.RGBA{225, 175, 65, 255})
	makeGradient(filepath.Join(kyoto, "lantern.png"), color.RGBA{135, 85, 195, 255}, color.RGBA{65, 165, 200, 255})
	makeGradient(filepath.Join(osaka, "castle.png"), color.RGBA{75, 130, 210, 255}, color.RGBA{230, 140, 80, 255})

	app, ok := showLoaded(t, first, 1060, 680)
	if !ok {
		t.Fatalf("photo didn't load:\n%s", app.Dump())
	}
	app.Key("b")
	app.WaitFor("id:sidebar-child:Day 1 - Arashiyama", 2*time.Second)
	app.Hover("id:stage")
	app.WaitUntil(time.Second, func() bool {
		return app.Find("id:toolbar").Style.Opacity == 1 && app.Find("id:nav-bar").Style.Opacity == 1
	})
	app.Screenshot("folders-sidebar-photo")

	app.Press("id:nav-mode-grid")
	app.WaitFor("id:grid", time.Second)
	app.Screenshot("folders-sidebar-grid")

	app.Press("id:sidebar-parent")
	app.WaitFor("id:message-icon", 2*time.Second)
	app.Screenshot("folders-empty-parent")

	app.Key("mod+,")
	settings := app.Surface("title:Settings")
	settings.WaitFor("id:settings-window", 2*time.Second)
	settings.Screenshot("settings-window")
}
