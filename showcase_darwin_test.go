//go:build darwin

package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/viewport"
)

// showcaseManifest names the folders TestShowcaseOnMac plays, as
// scripts/showcase.sh writes them. Their names show in the window.
type showcaseManifest struct {
	// Photos is the folder the window opens on: shown and flung through as
	// a grid, then swept through and jumped across.
	Photos string `json:"photos"`
	// Hero is the file in Photos the window opens on, its first if empty.
	Hero string `json:"hero"`
	// Reflow is opened as a grid while the window resizes.
	Reflow string `json:"reflow"`
	// RAW holds camera RAW files to open, zoom into and inspect.
	RAW string `json:"raw"`
}

// showcaseScene is one scene of the run, as scenes.json records it: when it
// started and ended in seconds from the start of the recording (or of the
// first scene without one), and how evenly the window drew its frames.
type showcaseScene struct {
	Name   string           `json:"name"`
	Start  float64          `json:"start_s"`
	End    float64          `json:"end_s"`
	Frames perfFrameSummary `json:"frames"`
	// JumpWaits is how long each jump took to show its photo, in ms; -1
	// when it had not shown in 3 s.
	JumpWaits []float64 `json:"jump_waits_ms,omitempty"`
}

// Showcase window geometry: the region scripts/record-window.swift records,
// in points, and the window centered in it. The reflow scene resizes the
// window between showcaseSmall and showcaseLarge around the same center.
var (
	showcaseRegion = core.Size{Width: 1760, Height: 990}
	showcaseWindow = core.Size{Width: 1350, Height: 900} // 3:2, as most photos are
	showcaseSmall  = core.Size{Width: 1040, Height: 585}
	showcaseLarge  = core.Size{Width: 1700, Height: 956}
)

// TestShowcaseOnMac plays Pica's showcase in a real window, for a video:
// opening a folder as a grid and flinging through it while its thumbnails
// load, sweeping through it with the filmstrip and jumping across it,
// reflowing a grid that is still loading as the window resizes, and opening,
// zooming into and inspecting camera RAW files. scripts/showcase.sh runs it
// with a recorder; docs/showcase.md lists the scenes.
//
// Pictures are read once into the system cache first (holdInSystemCache),
// and thumbnails and RAW developments start from empty caches, so every grid
// and RAW in the video loads as it would the first time a folder is opened
// from a disk.
//
// With PICA_SHOWCASE_RECORD=1 it writes window.json to PICA_SHOWCASE_OUT and
// waits for the recorder's recording file before the first scene, and writes
// done after the last. scenes.json there has each scene's times and frame
// pacing, with or without a recorder.
func TestShowcaseOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("the showcase plays in a real window: run with -target macos")
	}
	manifestPath := os.Getenv("PICA_SHOWCASE")
	if manifestPath == "" {
		t.Skip("set PICA_SHOWCASE to a showcase manifest (scripts/showcase.sh writes one)")
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read %s: %v", manifestPath, err)
	}
	var sm showcaseManifest
	if err := json.Unmarshal(raw, &sm); err != nil {
		t.Fatalf("parse %s: %v", manifestPath, err)
	}
	outDir := os.Getenv("PICA_SHOWCASE_OUT")
	if outDir == "" {
		outDir = t.TempDir()
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	record := os.Getenv("PICA_SHOWCASE_RECORD") == "1"

	resetAllPerfHooks(t)
	holdInSystemCache(t, sm.Photos, sm.Reflow, sm.RAW)
	setupIsolatedCaches(t, t.TempDir(), t.TempDir())

	var vRef *viewer
	onViewerCreated = func(v *viewer) { vRef = v }
	var listMu sync.Mutex
	var gridRef *core.Ref
	onListRef = func(kind sourceKind, ref *core.Ref) {
		if kind == sourceGrid {
			listMu.Lock()
			gridRef = ref
			listMu.Unlock()
		}
	}
	grid := func() *core.Ref {
		listMu.Lock()
		defer listMu.Unlock()
		return gridRef
	}

	launchPath = filepath.Join(sm.Photos, sm.Hero)
	if sm.Hero == "" {
		launchPath = firstFileInDir(t, sm.Photos)
	}
	photos, err := folder.Read(sm.Photos)
	if err != nil {
		t.Fatalf("read the photos folder: %v", err)
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(showcaseWindow.Width, showcaseWindow.Height), nsgotest.Measure(), nsgotest.Storage(perfBaseStorage(nil)))
	app.WaitUntil(20*time.Second, func() bool {
		return vRef != nil && onEngine(vRef, func() bool { c := vRef.currentUntracked(); return c != "" && vRef.isLoaded(c) })
	})
	// The window opens on its first photo before it has read the folder; the
	// scenes move through all of it.
	if !waitCond(t, 30*time.Second, "the photos folder", func() bool {
		return onEngine(vRef, vRef.photoCountUntracked) == photos.Len()
	}) {
		t.Fatalf("the window has %d of the folder's %d photos", onEngine(vRef, vRef.photoCountUntracked), photos.Len())
	}

	// Center the region on the main display, inside its visible frame.
	center := onEngine(vRef, func() core.Point {
		for _, d := range desktop.Monitors(vRef.cx) {
			if d.Main {
				f := d.VisibleFrame
				return core.Point{X: f.Origin.X + f.Size.Width/2, Y: f.Origin.Y + f.Size.Height/2}
			}
		}
		return core.Point{X: showcaseRegion.Width / 2, Y: showcaseRegion.Height / 2}
	})
	setFrame := func(size core.Size) {
		desktop.SetWindowFrame(vRef.cx, core.WindowFrame{
			X: center.X - size.Width/2, Y: center.Y - size.Height/2, Move: true,
			Width: size.Width, Height: size.Height,
		})
	}
	postNow(vRef, func() { setFrame(showcaseWindow) })
	time.Sleep(time.Second)

	recordStart := time.Now()
	if record {
		id := onEngine(vRef, func() uintptr {
			h, _ := desktop.NativeWindow(vRef.cx)
			return h.Handle
		})
		if id == 0 {
			t.Fatal("the window has no CGWindowID to record")
		}
		hs := map[string]any{
			"window_id": id,
			"region": map[string]float64{
				"x": float64(center.X - showcaseRegion.Width/2), "y": float64(center.Y - showcaseRegion.Height/2),
				"width": float64(showcaseRegion.Width), "height": float64(showcaseRegion.Height),
			},
			"fps": 60,
		}
		b, _ := json.Marshal(hs)
		if err := os.WriteFile(filepath.Join(outDir, "window.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		if !waitCond(t, 60*time.Second, "recorder", func() bool {
			_, err := os.Stat(filepath.Join(outDir, "recording"))
			return err == nil
		}) {
			t.Fatal("the recorder did not start")
		}
		recordStart = time.Now()
		defer func() { _ = os.WriteFile(filepath.Join(outDir, "done"), nil, 0o644) }()
		time.Sleep(500 * time.Millisecond) // a still first frame to cut on
	}

	var scenes []showcaseScene
	// play runs one scene: body acts on the window while a sampler of its own
	// times its frames; onTick, if set, runs on the engine every frame.
	play := func(name string, onTick func(elapsed time.Duration), body func()) {
		start := time.Since(recordStart)
		var tick func(int, time.Duration)
		if onTick != nil {
			tick = func(_ int, elapsed time.Duration) { onTick(elapsed) }
		}
		sampler := newFrameSampler(vRef.cx)
		sampler.start(tick)
		body()
		res := sampler.stop()
		sc := showcaseScene{Name: name, Start: round2(start.Seconds()), End: round2(time.Since(recordStart).Seconds()), Frames: res}
		scenes = append(scenes, sc)
		t.Logf("[showcase %-12s] %5.1f–%5.1f s  fps=%.1f/%.0fHz p95=%.1fms max=%.1fms dropped=%.1f%%",
			name, sc.Start, sc.End, res.EffectiveFPS, res.RefreshHz, res.IntervalP95Ms, res.IntervalMaxMs, res.DroppedFramePct)
	}
	ease := func(p float64) float64 { // ease in and out
		p = min(max(p, 0), 1)
		return p * p * (3 - 2*p)
	}
	n := onEngine(vRef, vRef.photoCountUntracked)

	// 1. The photo the window opened on; the toolbar comes and goes.
	play("open", nil, func() {
		time.Sleep(700 * time.Millisecond)
		postNow(vRef, func() { vRef.toolbarActive.Set(true) })
		time.Sleep(1400 * time.Millisecond)
		postNow(vRef, func() { vRef.toolbarActive.Set(false) })
		time.Sleep(600 * time.Millisecond)
	})

	// 2. The folder as a grid, its thumbnails loading; the selection moves.
	play("grid", nil, func() {
		postNow(vRef, func() {
			vRef.goTo(0)
			vRef.gridShown.Set(true)
		})
		time.Sleep(2200 * time.Millisecond)
		for range 5 {
			postNow(vRef, func() { vRef.step(1) })
			time.Sleep(180 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond)
	})

	// 3. Glide to the bottom of the grid as its thumbnails load, then fling
	// back to the top over the loaded grid.
	maxY := onEngine(vRef, func() core.Points {
		cols := columns(vRef.gridWidth)
		return gridMetrics{
			cols: cols, count: vRef.photoCountUntracked(),
			rowHeight: gridCellSide(vRef.gridWidth, cols) + gridRing, gap: gridGap,
			padTop: 64, padBottom: gridGap, // 64: the grid's top padding on macOS
			viewport: core.Points(vRef.gridHeight),
		}.maxScroll()
	})
	const glideDur, holdDur, flingDur = 4800 * time.Millisecond, 500 * time.Millisecond, 1600 * time.Millisecond
	play("grid_fling", func(elapsed time.Duration) {
		var pos float64
		switch {
		case elapsed < glideDur:
			pos = ease(float64(elapsed) / float64(glideDur))
		case elapsed < glideDur+holdDur:
			pos = 1
		default:
			pos = 1 - ease(float64(elapsed-glideDur-holdDur)/float64(flingDur))
		}
		if ref := grid(); ref != nil {
			ref.ScrollTo(core.Point{Y: core.Points(pos * float64(maxY))}, false)
		}
	}, func() { time.Sleep(glideDur + holdDur + flingDur + 500*time.Millisecond) })

	// 4. Open a photo from the grid and step through it with the filmstrip.
	play("filmstrip", nil, func() {
		postNow(vRef, func() {
			vRef.goTo(12)
			_ = vRef.stripShown.Set(true)
		})
		time.Sleep(400 * time.Millisecond)
		postNow(vRef, vRef.closeGrid)
		time.Sleep(900 * time.Millisecond)
		for range 6 {
			postNow(vRef, func() { vRef.step(1) })
			time.Sleep(260 * time.Millisecond)
		}
		time.Sleep(400 * time.Millisecond)
	})

	// 5. Sweep: speeding up through 150 photos and slowing to land. Photos
	// passed too fast to open show their thumbnails.
	from := onEngine(vRef, vRef.index.GetUntracked)
	sweep := min(150, n-1-from)
	// The sweep shows each photo it passes by its thumbnail, from memory.
	ready := onEngine(vRef, func() int {
		f, c := vRef.folder.GetUntracked(), 0
		for i := from; i <= from+sweep; i++ {
			if _, ok := vRef.src.cachedThumb(f.Path(i)); ok {
				c++
			}
		}
		return c
	})
	t.Logf("[showcase sweep] %d of %d photos have a thumbnail in memory", ready, sweep+1)
	const sweepDur = 6 * time.Second
	play("sweep", func(elapsed time.Duration) {
		i := from + int(math.Round(ease(float64(elapsed)/float64(sweepDur))*float64(sweep)))
		if i != vRef.index.GetUntracked() {
			vRef.goTo(i)
		}
	}, func() { time.Sleep(sweepDur + 900*time.Millisecond) })

	// 6. Jumps across the folder, then back and forth a step at a time.
	jumps := []int{n - 1, 0, n / 2, n - 1, n / 4, 3 * n / 4, from + sweep}
	var waits []float64
	play("jumps", nil, func() {
		// Each jump comes once the one before shows its photo, and a moment
		// after, as a person jumps on.
		for _, i := range jumps {
			target := onEngine(vRef, func() string {
				f := vRef.folder.GetUntracked()
				return f.Path(min(max(i, 0), f.Len()-1))
			})
			start := time.Now()
			postNow(vRef, func() { vRef.goTo(i) })
			wait := -1.0
			for time.Since(start) < 3*time.Second {
				if onEngine(vRef, func() bool { return vRef.isLoaded(target) }) {
					wait = round2(float64(time.Since(start).Microseconds()) / 1000)
					break
				}
				time.Sleep(4 * time.Millisecond)
			}
			waits = append(waits, wait)
			time.Sleep(400 * time.Millisecond)
		}
		for k := range 16 {
			d := 1
			if k%2 == 1 {
				d = -1
			}
			postNow(vRef, func() { vRef.step(d) })
			time.Sleep(110 * time.Millisecond)
		}
		time.Sleep(500 * time.Millisecond)
	})
	scenes[len(scenes)-1].JumpWaits = waits

	// 7. Another folder as a grid, reflowing while it loads and the window
	// resizes.
	postNow(vRef, func() {
		_ = vRef.stripShown.Set(false)
		vRef.gridShown.Set(true)
		vRef.openDir(sm.Reflow)
	})
	const reflowDur = 5200 * time.Millisecond
	// The window's size through the scene: its own, small, large, small,
	// its own again, easing between them.
	keys := []struct {
		at   float64
		size core.Size
	}{{0, showcaseWindow}, {0.2, showcaseSmall}, {0.55, showcaseLarge}, {0.8, showcaseSmall}, {1, showcaseWindow}}
	play("reflow", func(elapsed time.Duration) {
		p := min(float64(elapsed)/float64(reflowDur), 1)
		k := 1
		for k < len(keys)-1 && p > keys[k].at {
			k++
		}
		a, b := keys[k-1], keys[k]
		e := core.Points(ease((p - a.at) / (b.at - a.at)))
		setFrame(core.Size{
			Width:  a.size.Width + e*(b.size.Width-a.size.Width),
			Height: a.size.Height + e*(b.size.Height-a.size.Height),
		})
	}, func() { time.Sleep(reflowDur + 700*time.Millisecond) })
	postNow(vRef, func() { setFrame(showcaseWindow) })

	// 8. RAW files: each shows at once, then develops.
	postNow(vRef, func() {
		vRef.gridShown.Set(false)
		vRef.openDir(sm.RAW)
	})
	waitCond(t, 15*time.Second, "first RAW", func() bool {
		p := vRef.currentUntracked()
		return filepath.Dir(p) == filepath.Clean(sm.RAW) && vRef.isLoaded(p)
	})
	play("raw", nil, func() {
		time.Sleep(2200 * time.Millisecond)
		for range 3 {
			postNow(vRef, func() { vRef.step(1) })
			time.Sleep(1300 * time.Millisecond)
		}
	})

	// 9. Into the RAW's actual pixels, waiting there for its full-resolution
	// development, then a slow arc across the detail and back out.
	var full atomic.Bool
	onRawFrameInfo = func(path string, isFull bool, _ string) {
		if isFull && path == vRef.currentUntracked() {
			full.Store(true)
		}
	}
	const zoomIn, arc, zoomOut = 1200 * time.Millisecond, 2800 * time.Millisecond, 1000 * time.Millisecond
	var sharpAt time.Duration // when the scene saw the full-resolution frame, 0 before
	play("zoom", func(elapsed time.Duration) {
		s, ok := vRef.shownStage()
		if !ok {
			return
		}
		fitScale := s.Scale(viewport.View{})
		actual := s.ActualSize()
		cx, cy := s.View.W/2, s.View.H/2
		if sharpAt == 0 && elapsed > zoomIn && (full.Load() || elapsed > zoomIn+5*time.Second) {
			sharpAt = elapsed + 400*time.Millisecond // a moment to see it sharpen
		}
		switch {
		case elapsed < zoomIn:
			sc := fitScale + (actual-fitScale)*ease(float64(elapsed)/float64(zoomIn))
			vRef.zoom.Set(s.ZoomTo(viewport.View{}, sc, cx, cy))
		case sharpAt == 0 || elapsed < sharpAt:
			vRef.zoom.Set(s.ZoomTo(viewport.View{}, actual, cx, cy))
		case elapsed < sharpAt+arc:
			base := s.ZoomTo(viewport.View{}, actual, cx, cy)
			angle := ease(float64(elapsed-sharpAt)/float64(arc)) * 2 * math.Pi
			vRef.zoom.Set(s.Pan(base, math.Sin(angle)*260, (1-math.Cos(angle))*-90))
		default:
			sc := actual + (fitScale-actual)*ease(float64(elapsed-sharpAt-arc)/float64(zoomOut))
			vRef.zoom.Set(s.ZoomTo(viewport.View{}, sc, cx, cy))
		}
	}, func() {
		waitCond(t, zoomIn+8*time.Second, "full-resolution RAW", func() bool { return full.Load() })
		time.Sleep(400*time.Millisecond + arc + zoomOut + 300*time.Millisecond)
	})
	onRawFrameInfo = nil
	postNow(vRef, vRef.fit)

	// 10. The inspector and its histogram follow each photo.
	play("inspector", nil, func() {
		postNow(vRef, func() { _ = vRef.infoShown.Set(true) })
		time.Sleep(900 * time.Millisecond)
		for range 4 {
			postNow(vRef, func() { vRef.step(1) })
			time.Sleep(900 * time.Millisecond)
		}
		postNow(vRef, func() { _ = vRef.infoShown.Set(false) })
		time.Sleep(700 * time.Millisecond)
	})

	// 11. One more photo to rest on.
	play("end", nil, func() {
		postNow(vRef, func() { vRef.step(1) })
		time.Sleep(2 * time.Second)
	})

	b, _ := json.MarshalIndent(map[string]any{"recorded": record, "scenes": scenes}, "", "  ")
	if err := os.WriteFile(filepath.Join(outDir, "scenes.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// onEngine runs fn on the viewer's engine goroutine and returns its result.
func onEngine[T any](v *viewer, fn func() T) T {
	ch := make(chan T, 1)
	v.cx.Post(func() { ch <- fn() })
	return <-ch
}
