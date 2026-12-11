package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestPanelsToggleOnMac opens and closes the folder sidebar, the inspector
// and the filmstrip in a real window, one at a time and then all three, as
// their keys (b, i, t) do. With PICA_PANEL_RECORD naming a folder it writes
// window.json there for scripts/record-window.swift and holds each step for
// the video: ./scripts/panel-evidence.sh starts both, on the working tree or
// on a git ref, which this file is copied into.
func TestPanelsToggleOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("toggles panels in a real window: nsgo test -target macos")
	}
	dir := filepath.Join(t.TempDir(), "Coast")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 12 {
		writePNG(t, filepath.Join(dir, fmt.Sprintf("coast_%02d.png", i+1)), panelScene(i))
	}
	launchPath = filepath.Join(dir, "coast_01.png")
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

	const winW, winH = 1100, 700
	record := os.Getenv("PICA_PANEL_RECORD")
	opts := []nsgotest.Option{nsgotest.Size(winW, winH)}
	if record != "" {
		// The video shows the slides at the display's pace, on the system's
		// clock, rather than stepped on the test's.
		opts = append(opts, nsgotest.Measure())
	}
	app := nsgotest.Start(t, Root, opts...)
	app.WaitUntil(10*time.Second, func() bool {
		return vRef != nil && onEngine(vRef, func() bool { c := vRef.currentUntracked(); return c != "" && vRef.isLoaded(c) })
	})
	if !waitCond(t, 10*time.Second, "the folder", func() bool { return onEngine(vRef, vRef.photoCountUntracked) == 12 }) {
		t.Fatal("the folder did not list")
	}

	hold := func(d time.Duration) {
		if record != "" {
			time.Sleep(d)
		}
	}
	if record != "" {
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
		activateTestApp(t, vRef)
		hold(800 * time.Millisecond)
	}

	panels := []struct {
		id     string
		toggle func()
	}{
		{"sidebar", vRef.toggleSidebar},
		{"right-sidebar", vRef.toggleInspector},
		{"filmstrip", vRef.toggleStrip},
	}
	// toggle flips a panel as its key does, without waiting on the window,
	// and checks it shows or goes once the window has settled.
	toggle := func(i int, show bool) {
		t.Helper()
		postNow(vRef, panels[i].toggle)
		// The app's clock moves only as the test moves it (or, recording,
		// as the system's does): run the slide to its end.
		app.Advance(panelSlideDuration + 50*time.Millisecond)
		hold(900 * time.Millisecond)
		if show {
			app.WaitFor("id:"+panels[i].id, 3*time.Second)
		} else {
			app.WaitForGone("id:"+panels[i].id, 3*time.Second)
		}
	}
	for i := range panels {
		toggle(i, true)
		toggle(i, false)
	}
	for i := range panels {
		toggle(i, true)
	}
	hold(400 * time.Millisecond)
	for i := range panels {
		toggle(len(panels)-1-i, false)
	}
	hold(500 * time.Millisecond)
}

// panelScene is a 1800×1200 landscape for the panel videos: a sky, a sun and
// two ridges, its colors turning with i so neighbours differ.
func panelScene(i int) image.Image {
	const w, h = 1800, 1200
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	hue := float64(i) / 12
	mix := func(a, b color.RGBA, t float64) color.RGBA {
		l := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
		return color.RGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 255}
	}
	tint := func(base color.RGBA, shift float64) color.RGBA {
		s := math.Sin(2 * math.Pi * (hue + shift))
		c := func(v uint8, k float64) uint8 { return uint8(max(0, min(255, float64(v)+k*s))) }
		return color.RGBA{c(base.R, 50), c(base.G, -30), c(base.B, 40), 255}
	}
	skyTop, skyLow := tint(color.RGBA{40, 80, 160, 255}, 0), tint(color.RGBA{250, 180, 120, 255}, 0.3)
	far, near := tint(color.RGBA{70, 60, 110, 255}, 0.6), tint(color.RGBA{30, 35, 50, 255}, 0.1)
	sunX, sunY, sunR := float64(w)*(0.25+0.5*float64(i%5)/4), float64(h)*0.42, 110.0
	for y := range h {
		sky := mix(skyTop, skyLow, float64(y)/float64(h)*1.3)
		for x := range w {
			fx := float64(x)
			ridge1 := float64(h)*0.62 + 60*math.Sin(fx/170+float64(i)) + 30*math.Sin(fx/57)
			ridge2 := float64(h)*0.78 + 45*math.Sin(fx/240+2*float64(i)) + 18*math.Sin(fx/33)
			c := sky
			if d := math.Hypot(fx-sunX, float64(y)-sunY); d < sunR {
				c = color.RGBA{255, 236, 190, 255}
			}
			if float64(y) > ridge1 {
				c = far
			}
			if float64(y) > ridge2 {
				c = near
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// testAppActive reports whether v's window sees its app as the active one.
func testAppActive(v *viewer) bool {
	return onEngine(v, func() bool { return v.cx.Env().Lifecycle() == core.LifecycleActive })
}

// activateTestApp brings the test process to the front, so v's window looks
// as an app's does in use: a test window becomes key without its app being
// the active one, which leaves the window's surfaces in their inactive look.
// It asks System Events, as the test's terminal may (AppKit's own
// activation is the active app's to grant), and waits for v to see the app
// active. A window that opens while the app is already in front can miss
// that (no activation comes to tell it), so it then puts Finder in front and
// the test back.
func activateTestApp(t *testing.T, v *viewer) {
	t.Helper()
	run := func(script string) {
		if out, err := exec.Command("/usr/bin/osascript", "-e", script).CombinedOutput(); err != nil {
			t.Logf("%s: %v: %s", script, err, out)
		}
	}
	for attempt := range 3 {
		if attempt > 0 {
			run(`tell application "Finder" to activate`)
			time.Sleep(300 * time.Millisecond)
		}
		run(fmt.Sprintf(`tell application "System Events" to set frontmost of (first process whose unix id is %d) to true`, os.Getpid()))
		if waitCond(t, 2*time.Second, "the test app in front", func() bool { return testAppActive(v) }) {
			return
		}
	}
	t.Fatal("the test app's window never saw the app in front")
}
