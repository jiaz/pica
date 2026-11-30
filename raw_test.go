package main

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/rawengine"
)

type fakeRawEngine struct {
	mu       sync.Mutex
	requests []rawengine.Request
	canceled []string
	evicted  []string
	block    chan struct{}
	blockOn  string // when non-empty, only block Render for this basename
	fullW    int
	fullH    int
}

func (f *fakeRawEngine) Available() bool { return true }
func (f *fakeRawEngine) Warmup()         {}
func (f *fakeRawEngine) Close()          {}

func (f *fakeRawEngine) Evict(keepPath string) {
	f.mu.Lock()
	f.evicted = append(f.evicted, keepPath)
	f.mu.Unlock()
}

func (f *fakeRawEngine) Render(ctx context.Context, req rawengine.Request) (rawengine.Frame, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	blk := f.block
	if f.blockOn != "" && filepath.Base(req.Path) != f.blockOn {
		blk = nil
	}
	fw, fh := f.fullW, f.fullH
	f.mu.Unlock()

	if blk != nil {
		select {
		case <-blk:
		case <-ctx.Done():
			f.mu.Lock()
			f.canceled = append(f.canceled, filepath.Base(req.Path))
			f.mu.Unlock()
			return rawengine.Frame{}, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return rawengine.Frame{}, err
	}

	w, h := fw, fh
	if req.MaxEdge > 0 && max(w, h) > req.MaxEdge {
		if w >= h {
			h = max(1, h*req.MaxEdge/w)
			w = req.MaxEdge
		} else {
			w = max(1, w*req.MaxEdge/h)
			h = req.MaxEdge
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.SetRGBA(0, 0, color.RGBA{R: 180, G: 120, B: 60, A: 255})
	return rawengine.Frame{
		Image:      img,
		FullWidth:  fw,
		FullHeight: fh,
		Full:       req.Full,
		Profile:    "RAWmakase Color",
		OnGPU:      true,
	}, nil
}

func (f *fakeRawEngine) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeRawEngine) last() rawengine.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

func TestProgressiveRawUpgradeAndZoom(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless progressive RAW state-machine test")
	}
	fake := &fakeRawEngine{
		block: make(chan struct{}),
		fullW: 4608,
		fullH: 3072,
	}
	origEngine := newRawEngine
	origDelay := rawSettleDelay
	newRawEngine = func() rawengine.Engine { return fake }
	rawSettleDelay = 0
	t.Cleanup(func() {
		newRawEngine = origEngine
		rawSettleDelay = origDelay
	})

	dir := t.TempDir()
	rawPath := filepath.Join(dir, "a.arw")
	if err := os.WriteFile(rawPath, []byte("fake raw"), 0o644); err != nil {
		t.Fatal(err)
	}
	pngPath := filepath.Join(dir, "b.png")
	if err := os.WriteFile(pngPath, []byte("fake png"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600))
	app.ImageSizes = map[string]core.Size{
		fileURL(rawPath): {Width: 1616, Height: 1080},
		fileURL(pngPath): {Width: 800, Height: 600},
	}
	app.DropFiles("id:stage", fileURL(rawPath))

	// Stage 0: embedded preview shows at 1616×1080.
	shown(t, app, "a.arw")

	// Wait for Stage 1 request to be dispatched.
	app.WaitUntil(2*time.Second, func() bool { return fake.count() == 1 })
	req1 := fake.last()
	if req1.Path != rawPath || req1.Full {
		t.Fatalf("Stage 1 request = %+v, want half-size fit for %s", req1, rawPath)
	}

	// Open Info panel, then release Stage 1 render: true full RAW dimensions
	// (4608 × 3072) should appear automatically once upgraded.
	app.Key("i")
	app.WaitFor("id:info", time.Second)
	close(fake.block)
	fake.mu.Lock()
	fake.block = nil
	fake.mu.Unlock()

	app.WaitUntil(2*time.Second, func() bool {
		return strings.Contains(strings.Join(app.Texts(), "\n"), "4608 × 3072 (14.2 MP)")
	})

	// Stage 2: zooming to 100% triggers a Full-resolution render.
	app.Key("1")
	app.WaitUntil(2*time.Second, func() bool { return fake.count() >= 2 })
	req2 := fake.last()
	if !req2.Full {
		t.Fatalf("Stage 2 request after 100%% zoom = %+v, want Full=true", req2)
	}

	// Moving to a non-RAW photo evicts the cached RAW handles.
	app.Key("right")
	shown(t, app, "b.png")
	app.WaitUntil(2*time.Second, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		for _, e := range fake.evicted {
			if e == "" {
				return true
			}
		}
		return false
	})
}

func (f *fakeRawEngine) countFor(base string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if filepath.Base(r.Path) == base {
			n++
		}
	}
	return n
}

func (f *fakeRawEngine) wasCanceled(base string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.canceled {
		if c == base {
			return true
		}
	}
	return false
}

func TestRawPrefetchLRUAndPromotion(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless progressive RAW prefetch/LRU test")
	}
	fake := &fakeRawEngine{
		block:   make(chan struct{}),
		blockOn: "b.arw",
		fullW:   4608,
		fullH:   3072,
	}
	origEngine := newRawEngine
	origDelay := rawSettleDelay
	newRawEngine = func() rawengine.Engine { return fake }
	rawSettleDelay = 0
	t.Cleanup(func() {
		newRawEngine = origEngine
		rawSettleDelay = origDelay
	})

	dir := t.TempDir()
	names := []string{"a.arw", "b.arw", "c.arw"}
	paths := make([]string, len(names))
	for i, n := range names {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("fake raw"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths[i] = p
	}

	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600))
	app.ImageSizes = map[string]core.Size{
		fileURL(paths[0]): {Width: 1616, Height: 1080},
		fileURL(paths[1]): {Width: 1616, Height: 1080},
		fileURL(paths[2]): {Width: 1616, Height: 1080},
	}
	app.DropFiles("id:stage", fileURL(paths[0]))
	shown(t, app, "a.arw")

	// Landing on a.arw develops a.arw and immediately starts prefetching b.arw.
	app.WaitUntil(2*time.Second, func() bool {
		return fake.countFor("a.arw") == 1 && fake.countFor("b.arw") == 1
	})

	// Step right onto b.arw while b.arw's prefetch is still in flight: it must
	// be promoted without cancelling or issuing a second Render call.
	app.Key("right")
	app.Settle()
	if fake.wasCanceled("b.arw") {
		t.Fatal("in-flight prefetch for b.arw was canceled instead of promoted")
	}
	if got := fake.countFor("b.arw"); got != 1 {
		t.Fatalf("b.arw Render calls after promotion = %d, want 1", got)
	}

	// Release b.arw; c.arw should then prefetch automatically.
	close(fake.block)
	fake.mu.Lock()
	fake.block = nil
	fake.blockOn = ""
	fake.mu.Unlock()

	app.WaitUntil(2*time.Second, func() bool {
		return fake.countFor("c.arw") == 1
	})

	// Step right to c.arw (already prefetched) and back left to b.arw and a.arw
	// (both in LRU): zero extra Render calls should occur.
	app.Key("right")
	app.Settle()
	app.Key("left")
	app.Settle()
	app.Key("left")
	app.Settle()

	for _, n := range names {
		if got := fake.countFor(n); got != 1 {
			t.Fatalf("%s Render calls after LRU/prefetch navigation = %d, want 1", n, got)
		}
	}
}

func TestRawZoomCancelsPrefetch(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless progressive RAW zoom-cancellation test")
	}
	fake := &fakeRawEngine{
		block:   make(chan struct{}),
		blockOn: "b.arw",
		fullW:   4608,
		fullH:   3072,
	}
	origEngine := newRawEngine
	origDelay := rawSettleDelay
	newRawEngine = func() rawengine.Engine { return fake }
	rawSettleDelay = 0
	t.Cleanup(func() {
		newRawEngine = origEngine
		rawSettleDelay = origDelay
	})

	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.arw")
	bPath := filepath.Join(dir, "b.arw")
	for _, p := range []string{aPath, bPath} {
		if err := os.WriteFile(p, []byte("fake raw"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600))
	app.ImageSizes = map[string]core.Size{
		fileURL(aPath): {Width: 1616, Height: 1080},
		fileURL(bPath): {Width: 1616, Height: 1080},
	}
	app.DropFiles("id:stage", fileURL(aPath))
	shown(t, app, "a.arw")

	// Wait for b.arw prefetch to start.
	app.WaitUntil(2*time.Second, func() bool { return fake.countFor("b.arw") == 1 })

	// Zooming a.arw to 100% must cancel b.arw's prefetch and render a.arw Full.
	app.Key("1")
	app.WaitUntil(2*time.Second, func() bool {
		return fake.wasCanceled("b.arw") && fake.countFor("a.arw") == 2
	})
	fake.mu.Lock()
	var sawFullA bool
	for _, r := range fake.requests {
		if filepath.Base(r.Path) == "a.arw" && r.Full {
			sawFullA = true
		}
	}
	fake.mu.Unlock()
	if !sawFullA {
		t.Fatalf("after zoom, never saw Full request for a.arw; requests = %+v", fake.requests)
	}
}

// TestRealRawProgressiveOnMac opens a real folder of camera RAW files in a
// native macOS window when PICA_RAW_TEST_DIR is set, verifying Stage 0 ->
// Stage 1 progressive RAW rendering and 100% zoom with libpica_raw.dylib.
func TestRealRawProgressiveOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("real RAW rendering test requires -target macos")
	}
	dir := os.Getenv("PICA_RAW_TEST_DIR")
	if dir == "" {
		t.Skip("PICA_RAW_TEST_DIR not set")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && rawengine.IsRAW(e.Name()) {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	if len(files) == 0 {
		t.Skip("no RAW files in PICA_RAW_TEST_DIR")
	}
	if err := rawengine.LoadError(); err != nil {
		t.Fatalf("rawengine failed to load (PICA_RAW_LIB=%q): %v", os.Getenv("PICA_RAW_LIB"), err)
	}
	t.Logf("rawengine loaded: %s", rawengine.LibraryPath())

	launchPath = files[0]
	t.Cleanup(func() { launchPath = "" })
	app := nsgotest.Start(t, Root, nsgotest.Size(1100, 740))
	app.Key("i")
	app.WaitFor("id:info", 2*time.Second)

	for idx, fpath := range files {
		tStart := time.Now()
		if idx > 0 {
			app.Key("right")
		}
		name := filepath.Base(fpath)
		shown(t, app, name)
		// Wait for progressive RAW upgrade to replace "(preview)" with full MP dimensions.
		app.WaitUntil(10*time.Second, func() bool {
			txt := strings.Join(app.Texts(), "\n")
			return strings.Contains(txt, name) && strings.Contains(txt, " MP)") && !strings.Contains(txt, "preview")
		})
		t.Logf("fit %s ready in %v", name, time.Since(tStart).Round(time.Millisecond))
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		app.Screenshot("raw-fit-" + stem)
		if idx == len(files)-1 {
			// Verify 100% zoom refinement on the last photo (e.g. Sony ARW).
			app.Key("1")
			app.Settle()
			time.Sleep(600 * time.Millisecond)
			app.Settle()
			app.Screenshot("raw-zoom100-" + stem)
		}
	}
	// Step back one photo and verify the LRU serves it instantaneously.
	if len(files) >= 2 {
		tBack := time.Now()
		prevName := filepath.Base(files[len(files)-2])
		app.Key("left")
		app.WaitUntil(time.Second, func() bool {
			txt := strings.Join(app.Texts(), "\n")
			return strings.Contains(txt, prevName) && strings.Contains(txt, " MP)") && !strings.Contains(txt, "preview")
		})
		t.Logf("back (LRU) %s ready in %v", prevName, time.Since(tBack).Round(time.Millisecond))
	}
}
