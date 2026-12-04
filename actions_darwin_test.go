//go:build darwin

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestCopyFilePathVisualOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("real macOS window test")
	}

	root := t.TempDir()
	shoot := filepath.Join(root, "Kyoto")
	sub := filepath.Join(shoot, "Arashiyama")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	makePhoto := func(path string, c0, c1 color.RGBA) {
		img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
		for y := range 800 {
			for x := range 1200 {
				f := float64(x+y) / 2000.0
				img.SetRGBA(x, y, color.RGBA{
					R: uint8(float64(c0.R)*(1-f) + float64(c1.R)*f),
					G: uint8(float64(c0.G)*(1-f) + float64(c1.G)*f),
					B: uint8(float64(c0.B)*(1-f) + float64(c1.B)*f),
					A: 255,
				})
			}
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	photo1 := filepath.Join(shoot, "DSC0042.JPG")
	photo2 := filepath.Join(shoot, "DSC0043.JPG")
	makePhoto(photo1, color.RGBA{38, 92, 146, 255}, color.RGBA{226, 134, 72, 255})
	makePhoto(photo2, color.RGBA{56, 138, 102, 255}, color.RGBA{214, 178, 86, 255})
	makePhoto(filepath.Join(sub, "DSC0044.JPG"), color.RGBA{128, 72, 148, 255}, color.RGBA{220, 148, 96, 255})

	launchPath = photo1
	t.Cleanup(func() { launchPath = "" })

	app := nsgotest.Start(t, Root,
		nsgotest.Size(1160, 760),
		nsgotest.Storage(map[string]string{
			"toolbar.pinned": persistedJSON(t, true),
			"info.shown":     persistedJSON(t, true),
			"sidebar.shown":  persistedJSON(t, true),
		}),
	)
	app.WaitFor("id:info-copy-path", 3*time.Second)
	app.WaitFor("id:sidebar-child:Arashiyama", 3*time.Second)
	app.Settle()

	// 1. Capture stage right-click context menu showing Copy File Path (⌥⌘C).
	app.RightClick("id:stage")
	app.WaitFor("id:stage-copy-path", 2*time.Second)
	app.Settle()
	app.Screenshot("copy-path-context-menu")
	app.Key("escape")
	app.Settle()

	// 2. Capture bottom toolbar overflow menu ("•••") showing Copy File Path + Inspector button.
	app.Press("id:toolbar-more")
	app.WaitFor("id:toolbar-copy-path", 2*time.Second)
	app.Settle()
	app.Screenshot("copy-path-toolbar-menu")

	// 3. Click Copy File Path from the menu, verify clipboard, and capture
	//    the floating glass "Copied File Path" confirmation pill + Inspector checkmark.
	app.Press("id:toolbar-copy-path")
	app.WaitFor("id:copy-toast-pill", 2*time.Second)
	app.Settle()
	app.Screenshot("copy-path-toast")
	if app.Clipboard != photo1 {
		t.Fatalf("clipboard after toolbar Copy File Path = %q, want %q", app.Clipboard, photo1)
	}

	// 4. Step to photo2 and verify real macOS Option+Command+C shortcut dispatches copyPath.
	app.Key("right")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:info-name").Text == "DSC0043.JPG"
	})
	app.Key("mod+alt+c")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Clipboard == photo2
	})

	// 5. Step back to photo1 and verify clicking the Inspector FILE Copy File Path button works.
	app.Key("left")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:info-name").Text == "DSC0042.JPG"
	})
	app.Press("id:info-copy-path")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Clipboard == photo1
	})

	// 6. Right-click subfolder in left Folders sidebar, capture Copy Path menu item,
	//    and verify selecting it copies the folder path.
	app.RightClick("id:sidebar-child:Arashiyama")
	app.WaitFor("id:sidebar-ctx-copy-path", 2*time.Second)
	app.Settle()
	app.Screenshot("copy-path-sidebar-menu")

	app.Press("id:sidebar-ctx-copy-path")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Clipboard == sub && app.Find("id:copy-toast-text").Text == "Copied Folder Path"
	})
	app.Settle()
	app.Screenshot("copy-path-folder-toast")
}
