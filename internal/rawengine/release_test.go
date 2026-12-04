package rawengine

import (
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
