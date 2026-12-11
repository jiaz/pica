package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestNavigationScrollingOnMac scrolls a long Navigation list (a photo's
// folder among 150 siblings) up and down in a real window with trackpad
// gestures, on the system's clock. With PICA_NAV_RECORD naming a folder it
// writes window.json there for scripts/record-window.swift and holds between
// gestures for the video: ./scripts/nav-scroll-evidence.sh starts both, on
// the working tree or on a git ref, which this file is copied into. Rows
// must stay drawn while they move, before the list's offset settles.
func TestNavigationScrollingOnMac(t *testing.T) {
	record := os.Getenv("PICA_NAV_RECORD")
	if nsgotest.Target() != "macos" || record == "" {
		t.Skip("records the Navigation list scrolling in a real window: PICA_NAV_RECORD with -target macos")
	}
	year := filepath.Join(t.TempDir(), "Trips")
	var dirs []string
	for i := range 150 {
		dirs = append(dirs, filepath.Join(year, fmt.Sprintf("Trip %03d", i+1)))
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
	writePNG(t, filepath.Join(dirs[0], "photo.png"), img)
	launchPath = filepath.Join(dirs[0], "photo.png")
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

	const winW, winH = 920, 620
	app := nsgotest.Start(t, Root, nsgotest.Size(winW, winH), nsgotest.Measure(), nsgotest.Storage(map[string]string{
		"sidebar.shown": persistedJSON(t, true),
	}))
	app.WaitUntil(10*time.Second, func() bool {
		vs := app.Query("id:photo:photo.png")
		return vRef != nil && len(vs) > 0 && vs[0].Style.Opacity == 1
	})
	app.WaitFor("id:sidebar-dir:Trip 150", 5*time.Second)

	f := onEngine(vRef, func() desktop.WindowFrame { return desktop.Frame(vRef.cx) })
	center := onEngine(vRef, func() core.Point {
		for _, d := range desktop.Monitors(vRef.cx) {
			if d.Main {
				v := d.VisibleFrame
				return core.Point{X: v.Origin.X + v.Size.Width/2, Y: v.Origin.Y + v.Size.Height/2}
			}
		}
		return core.Point{X: f.X + f.Width/2, Y: f.Y + f.Height/2}
	})
	x, y := center.X-winW/2, center.Y-winH/2
	postNow(vRef, func() {
		desktop.SetWindowFrame(vRef.cx, core.WindowFrame{X: x, Y: y, Move: true, Width: winW, Height: winH})
	})
	time.Sleep(time.Second)
	id := onEngine(vRef, func() uintptr {
		h, _ := desktop.NativeWindow(vRef.cx)
		return h.Handle
	})
	if id == 0 {
		t.Fatal("the window has no CGWindowID to record")
	}
	hs, _ := json.Marshal(map[string]any{
		"window_id": id,
		"region":    map[string]float64{"x": float64(x), "y": float64(y), "width": winW, "height": winH},
		"fps":       60,
	})
	if err := os.WriteFile(filepath.Join(record, "window.json"), hs, 0o644); err != nil {
		t.Fatal(err)
	}
	if !waitCond(t, 60*time.Second, "the recorder", func() bool {
		_, err := os.Stat(filepath.Join(record, "recording"))
		return err == nil
	}) {
		t.Fatal("the recorder did not start")
	}
	t.Cleanup(func() { _ = os.WriteFile(filepath.Join(record, "done"), nil, 0o644) })
	// The recorder captures the window alone, in front or not, and the
	// gestures go to the list directly.
	time.Sleep(800 * time.Millisecond)

	// Each gesture moves the list 20 points a frame; the list settles its
	// offset 140 ms after the last move, so the holds show it at rest.
	for _, d := range []core.Points{600, 600, 600, -900, -900, 300, 300, 300, -600} {
		app.Scroll("id:sidebar-nav-scroll", d)
		time.Sleep(700 * time.Millisecond)
	}
	// The gestures' steps round to whole points: about 300 down.
	if got := app.Find("id:sidebar-nav-scroll").Offset.Y; got < 250 || got > 350 {
		t.Errorf("the list ended at %v, not about 300", got)
	}
}
