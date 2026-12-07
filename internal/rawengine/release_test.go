package rawengine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// fakeLib stands in for libpica_raw while the test runs.
func fakeLib(t *testing.T, f *ffiFuncs) {
	_, _ = loadNativeLib() // load the real one first, so it can't replace f later
	saved, savedErr := lib, libErr
	lib, libErr = f, nil
	t.Cleanup(func() { lib, libErr = saved, savedErr })
}

// shortIdle makes the engine let go of its renderer after d while the test runs.
func shortIdle(t *testing.T, d time.Duration) {
	saved := rendererIdle
	rendererIdle = d
	t.Cleanup(func() { rendererIdle = saved })
}

func TestRendererReleasedOnceIdle(t *testing.T) {
	var freed atomic.Int32
	fakeLib(t, &ffiFuncs{rendererFree: func(uintptr) { freed.Add(1) }})
	shortIdle(t, 10*time.Millisecond)

	e := &NativeEngine{renderer: 1}
	e.mu.Lock()
	e.renders++
	e.releaseRendererLater() // as a render ends
	e.mu.Unlock()

	deadline := time.Now().Add(2 * time.Second)
	for freed.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := freed.Load(); n != 1 {
		t.Fatalf("renderer freed %d times, want 1", n)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.renderer != 0 {
		t.Fatal("renderer still held once idle")
	}
}

func TestRendererKeptWhileRendering(t *testing.T) {
	var freed atomic.Int32
	fakeLib(t, &ffiFuncs{rendererFree: func(uintptr) { freed.Add(1) }})
	shortIdle(t, 10*time.Millisecond)

	e := &NativeEngine{renderer: 1}
	e.mu.Lock()
	e.renders++
	e.releaseRendererLater()
	e.renders++ // another render starts before the engine is idle
	e.mu.Unlock()

	time.Sleep(10 * rendererIdle)
	if n := freed.Load(); n != 0 {
		t.Fatalf("renderer freed %d times during a render, want 0", n)
	}
}

func TestEvictReleasesRenderer(t *testing.T) {
	var renderers, photos atomic.Int32
	fakeLib(t, &ffiFuncs{
		rendererFree: func(uintptr) { renderers.Add(1) },
		photoFree:    func(uintptr) { photos.Add(1) },
		imageFree:    func(uintptr) {},
	})
	e := &NativeEngine{renderer: 1, activePath: "a.arw", activePhoto: 2, activeFull: 3}

	e.Evict("a.arw")
	if renderers.Load() != 0 || photos.Load() != 0 || e.renderer == 0 {
		t.Fatal("Evict of another photo let go of the one kept")
	}
	e.Evict("")
	if renderers.Load() != 1 || photos.Load() != 1 || e.renderer != 0 || e.activePath != "" {
		t.Fatalf("Evict freed %d renderers and %d photos, want 1 and 1", renderers.Load(), photos.Load())
	}
}

// freedWithin reports whether the renderer was freed before d passes.
func freedWithin(freed *atomic.Int32, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for freed.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	return freed.Load() != 0
}

func TestAKeptPhotosRendererOutlastsIdle(t *testing.T) {
	var freed atomic.Int32
	fakeLib(t, &ffiFuncs{rendererFree: func(uintptr) { freed.Add(1) }})
	shortIdle(t, 10*time.Millisecond)

	e := &NativeEngine{renderer: 1, activePath: "a.arw"}
	e.Keep("a.arw", 300*time.Millisecond)
	e.mu.Lock()
	e.renders++
	e.releaseRendererLater() // as a render ends
	e.mu.Unlock()

	if freedWithin(&freed, 150*time.Millisecond) {
		t.Fatal("renderer freed while its photo was kept")
	}
	if !freedWithin(&freed, 2*time.Second) {
		t.Fatal("renderer still held after the keep passed")
	}
}

func TestKeepMovesAPendingRelease(t *testing.T) {
	var freed atomic.Int32
	fakeLib(t, &ffiFuncs{rendererFree: func(uintptr) { freed.Add(1) }})
	shortIdle(t, 40*time.Millisecond)

	// Kept after its render ended: the release already waiting moves out.
	e := &NativeEngine{renderer: 1, activePath: "a.arw"}
	e.mu.Lock()
	e.renders++
	e.releaseRendererLater()
	e.mu.Unlock()
	e.Keep("a.arw", time.Minute)
	if freedWithin(&freed, 200*time.Millisecond) {
		t.Fatal("renderer freed though its photo was kept before it went idle")
	}

	// Let go: the minute is not waited out.
	e.Keep("", 0)
	if !freedWithin(&freed, 2*time.Second) {
		t.Fatal("renderer still held after its keep ended")
	}
}

func TestKeepingAnotherPhotoHoldsNothing(t *testing.T) {
	var freed atomic.Int32
	fakeLib(t, &ffiFuncs{rendererFree: func(uintptr) { freed.Add(1) }})
	shortIdle(t, 10*time.Millisecond)

	e := &NativeEngine{renderer: 1, activePath: "b.arw"}
	e.Keep("a.arw", time.Minute)
	e.mu.Lock()
	e.renders++
	e.releaseRendererLater()
	e.mu.Unlock()
	if !freedWithin(&freed, 2*time.Second) {
		t.Fatal("renderer held for a photo it does not hold")
	}
}

// renderLib is a libpica_raw that opens, decodes and renders any photo as
// one pixel.
func renderLib(t *testing.T) {
	pixel := []byte{1, 2, 3, 255}
	var handles atomic.Uintptr
	next := func() uintptr { return handles.Add(1) }
	fakeLib(t, &ffiFuncs{
		lastError:         func(*byte, uintptr) uintptr { return 0 },
		cancelNew:         next,
		cancelTrigger:     func(uintptr) {},
		cancelFree:        func(uintptr) {},
		open:              func(uintptr, string, uintptr, *cPhotoInfo) uintptr { return next() },
		photoCamera:       func(uintptr, *byte, uintptr) uintptr { return 0 },
		photoProfile:      func(uintptr, *byte, uintptr) uintptr { return 0 },
		photoProfileCount: func(uintptr) uint32 { return 0 },
		photoFree:         func(uintptr) {},
		decode:            func(uintptr, uint8, uintptr) uintptr { return next() },
		imageFree:         func(uintptr) {},
		rendererFree:      func(uintptr) {},
		renderFit: func(_, _, _ uintptr, _ uint32, _ uintptr, out *cFrame) int32 {
			*out = cFrame{Ptr: &pixel[0], Len: 4, Cap: 4, Width: 1, Height: 1, FullWidth: 1, FullHeight: 1}
			return 0
		},
		frameFree: func(*cFrame) {},
	})
}

func TestReadyAfterAFullSizeRenderUntilTheRendererGoes(t *testing.T) {
	renderLib(t)
	shortIdle(t, time.Minute)
	e := &NativeEngine{ctx: 1, renderer: 1}
	render := func(path string, full bool) {
		t.Helper()
		if _, err := e.Render(context.Background(), Request{Path: path, MaxEdge: 2560, Full: full}); err != nil {
			t.Fatal(err)
		}
	}

	render("a.arw", false)
	if e.Ready("a.arw") {
		t.Fatal("ready after a half-size render: a master would decode again")
	}
	render("a.arw", true)
	if !e.Ready("a.arw") || e.Ready("b.arw") {
		t.Fatal("not ready after a full-size render, or ready for another photo")
	}
	render("b.arw", false)
	if e.Ready("a.arw") || e.Ready("b.arw") {
		t.Fatal("ready after another photo took the engine")
	}
	render("b.arw", true)
	e.mu.Lock()
	e.releaseRendererLocked() // as once idle
	e.mu.Unlock()
	if e.Ready("b.arw") {
		t.Fatal("ready without a renderer")
	}
	e.mu.Lock()
	e.renderer = 1
	e.mu.Unlock()
	render("b.arw", true)
	e.Evict("")
	if e.Ready("b.arw") {
		t.Fatal("ready after Evict")
	}
}
