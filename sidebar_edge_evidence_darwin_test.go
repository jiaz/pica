package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// sidebarEdgeSheet are the Navigation list's scroll offsets
// TestSidebarScrollEdgeEvidenceOnMac lays out on its contact sheet: at rest,
// through the first rows passing under the header, and well past it.
var sidebarEdgeSheet = []core.Points{0, 4, 8, 12, 16, 20, 24, 30, 36, 44, 52, 64}

// TestSidebarScrollEdgeEvidenceOnMac saves the Folders sidebar's Navigation
// header in a real window with the list scrolled under it by every 2 points
// from 0 to 64, cropped to the header and the rows below it: one PNG per
// offset (sidebar-edge-y<offset>.png, frames for a GIF) and a contact sheet
// of the offsets in sidebarEdgeSheet. It skips unless
// PICA_EVIDENCE_DIR names where to save them
// (./scripts/pr-evidence.sh capture --run).
func TestSidebarScrollEdgeEvidenceOnMac(t *testing.T) {
	out := os.Getenv("PICA_EVIDENCE_DIR")
	if nsgotest.Target() != "macos" || out == "" {
		t.Skip("saves sidebar scroll edge evidence in a real window: PICA_EVIDENCE_DIR with -target macos")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	year := filepath.Join(t.TempDir(), "2026")
	var dirs []string
	for m := 6; m <= 10; m++ {
		for _, d := range []int{3, 11, 17, 18, 24} {
			dirs = append(dirs, filepath.Join(year, fmt.Sprintf("2026-%02d-%02d", m, d)))
		}
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, 800, 540))
	for y := range 540 {
		for x := range 800 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(42 + 40*x/800), G: uint8(78 + 70*(540-y)/540), B: uint8(44 + 35*y/540), A: 255})
		}
	}
	photo := filepath.Join(dirs[0], "photo.png")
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
	app.WaitFor("id:sidebar-nav-header-overlay", 2*time.Second)
	app.WaitFor("id:sidebar-dir:2026-10-24", 2*time.Second)
	time.Sleep(400 * time.Millisecond)

	wrap := app.Find("id:sidebar-nav-scroll-wrap").WindowFrame()
	win := app.Find("id:sidebar").WindowFrame()
	var frames []image.Image
	for y := core.Points(0); y <= 64; y += 2 {
		// A real wheel scrolls by what it is told, from where it is.
		if d := y - app.Find("id:sidebar-nav-scroll").Offset.Y; d >= 0.5 || d <= -0.5 {
			app.Scroll("id:sidebar-nav-scroll", d)
		}
		time.Sleep(400 * time.Millisecond)
		app.Settle()
		if got := app.Find("id:sidebar-nav-scroll").Offset.Y; got != y {
			t.Logf("scrolled to %v, not %v", got, y)
		}
		shot, err := png.Decode(bytes.NewReader(app.CapturePNG()))
		if err != nil {
			t.Fatal(err)
		}
		// The capture is in pixels; the frames are in points from the
		// window's top left.
		scale := float64(shot.Bounds().Dx()) / 920
		px := func(p core.Points) int { return int(float64(p)*scale + 0.5) }
		r := image.Rect(px(win.Origin.X), px(wrap.Origin.Y), px(win.Origin.X+win.Size.Width), px(wrap.Origin.Y+120)).Add(shot.Bounds().Min)
		crop := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		draw.Draw(crop, crop.Bounds(), shot, r.Min, draw.Src)
		writePNG(t, filepath.Join(out, fmt.Sprintf("sidebar-edge-y%03d.png", int(y+0.5))), crop)
		if slices.Contains(sidebarEdgeSheet, y) {
			frames = append(frames, crop)
		}
	}

	// A contact sheet: the offsets in two columns, top to bottom.
	fw, fh := frames[0].Bounds().Dx(), frames[0].Bounds().Dy()
	const cols, gap = 2, 8
	rows := (len(frames) + cols - 1) / cols
	sheet := image.NewRGBA(image.Rect(0, 0, cols*fw+(cols+1)*gap, rows*fh+(rows+1)*gap))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(color.RGBA{R: 255, G: 0, B: 255, A: 255}), image.Point{}, draw.Src)
	for i, f := range frames {
		c, r := i/rows, i%rows
		at := image.Pt(gap+c*(fw+gap), gap+r*(fh+gap))
		draw.Draw(sheet, image.Rectangle{Min: at, Max: at.Add(image.Pt(fw, fh))}, f, f.Bounds().Min, draw.Src)
	}
	writePNG(t, filepath.Join(out, "sidebar-edge-sheet.png"), sheet)
}
