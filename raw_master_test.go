package main

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/rendercache"
)

// fakeMasterEngine is a fakeRawEngine serving masters: Probe says a master
// is cached for the photos named in cached.
type fakeMasterEngine struct {
	*fakeRawEngine
	pmu         sync.Mutex
	cached      map[string]bool
	invalidated int
}

func (f *fakeMasterEngine) Masters() bool { return true }

func (f *fakeMasterEngine) Probe(path, _ string, _ bool, _ rawengine.LensAlignment) bool {
	f.pmu.Lock()
	defer f.pmu.Unlock()
	return f.cached[filepath.Base(path)]
}

func (f *fakeMasterEngine) InvalidateEnv() {
	f.pmu.Lock()
	f.invalidated++
	f.pmu.Unlock()
}

// rawFolder is the six RAW photos startRawFolder opens: far from a.arw,
// f.arw is not decoded ahead, so reaching it with End is a jump.
var rawFolder = []string{"a.arw", "b.arw", "c.arw", "d.arw", "e.arw", "f.arw"}

// startRawFolder opens a.arw among rawFolder with eng developing them, and
// waits for a.arw's developed frame.
func startRawFolder(t *testing.T, eng rawengine.Engine) *nsgotest.App {
	t.Helper()
	if nsgotest.Target() != "" {
		t.Skip("headless RAW master test")
	}
	origEngine, origDelay := newRawEngine, rawSettleDelay
	newRawEngine = func() rawengine.Engine { return eng }
	rawSettleDelay = 0
	t.Cleanup(func() { newRawEngine, rawSettleDelay = origEngine, origDelay })

	dir := t.TempDir()
	sizes := map[string]core.Size{}
	for _, n := range rawFolder {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("fake raw "+n), 0o644); err != nil {
			t.Fatal(err)
		}
		sizes[fileURL(p)] = core.Size{Width: 1616, Height: 1080}
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600))
	app.ImageSizes = sizes
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.arw")))
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists("id:photo:a.arw") && app.Find("id:photo:a.arw").Image.Source.Pixels != nil
	})
	return app
}

func photoSource(app *nsgotest.App, name string) core.ImageSource {
	if !app.Exists("id:photo:" + name) {
		return core.ImageSource{}
	}
	return app.Find("id:photo:" + name).Image.Source
}

func held(src core.ImageSource) bool {
	return src.URI == "" && src.Data == nil && src.Pixels == nil
}

func TestACachedMasterShowsWithoutThePreviewFirst(t *testing.T) {
	fake := &fakeMasterEngine{
		fakeRawEngine: &fakeRawEngine{block: make(chan struct{}), blockOn: "f.arw", fullW: 6000, fullH: 4000},
		cached:        map[string]bool{"f.arw": true},
	}
	app := startRawFolder(t, fake)

	app.Key("end")
	// While f.arw's master decodes, its preview waits and a.arw stays on screen.
	app.WaitUntil(2*time.Second, func() bool { return app.Exists("id:photo:f.arw") })
	app.Settle()
	if src := photoSource(app, "f.arw"); !held(src) {
		t.Fatalf("f.arw shows %+v while its cached master decodes, want nothing yet", src)
	}
	if op := app.Find("id:photo:a.arw").Style.Opacity; op != 1 {
		t.Fatalf("a.arw opacity %v while f.arw's master decodes, want it still shown", op)
	}

	// The master arrives: f.arw shows it, never having shown its preview.
	close(fake.block)
	app.WaitUntil(2*time.Second, func() bool { return photoSource(app, "f.arw").Pixels != nil })
	app.WaitUntil(2*time.Second, func() bool { return app.Find("id:photo:f.arw").Style.Opacity == 1 })
}

func TestAHeldPreviewShowsWhenTheMasterIsLate(t *testing.T) {
	fake := &fakeMasterEngine{
		fakeRawEngine: &fakeRawEngine{block: make(chan struct{}), blockOn: "f.arw", fullW: 6000, fullH: 4000},
		cached:        map[string]bool{"f.arw": true},
	}
	app := startRawFolder(t, fake)
	t.Cleanup(func() { close(fake.block) })

	app.Key("end")
	app.WaitUntil(2*time.Second, func() bool { return app.Exists("id:photo:f.arw") })
	app.Settle()
	if src := photoSource(app, "f.arw"); !held(src) {
		t.Fatalf("f.arw shows %+v right after the jump, want its preview held", src)
	}
	start := time.Now()
	app.WaitUntil(2*time.Second, func() bool {
		src := photoSource(app, "f.arw")
		return !held(src) && src.Pixels == nil
	})
	if waited := time.Since(start); waited > rawHoldMax+500*time.Millisecond {
		t.Fatalf("the preview waited %v for a late master, want about %v", waited, rawHoldMax)
	}
}

func TestThePreviewShowsAtOnceWithoutACachedMaster(t *testing.T) {
	origCreated := onViewerCreated
	var vRef atomic.Pointer[viewer]
	onViewerCreated = func(v *viewer) { vRef.Store(v) }
	t.Cleanup(func() { onViewerCreated = origCreated })

	fake := &fakeMasterEngine{
		fakeRawEngine: &fakeRawEngine{block: make(chan struct{}), blockOn: "f.arw", fullW: 6000, fullH: 4000},
		cached:        map[string]bool{},
	}
	app := startRawFolder(t, fake)
	t.Cleanup(func() { close(fake.block) })

	app.Key("end")
	app.WaitUntil(2*time.Second, func() bool { return app.Exists("id:photo:f.arw") })
	// Without a cached master, rawPreviewHeld must not arm a hold timer.
	var checked, wasHeld atomic.Bool
	app.Post(func() {
		v := vRef.Load()
		wasHeld.Store(v == nil || filepath.Base(v.rawHeld) != "f.arw" || !v.rawHoldUntil.IsZero())
		checked.Store(true)
	})
	app.WaitUntil(time.Second, checked.Load)
	if wasHeld.Load() {
		t.Fatal("f.arw without a cached master should not hold its embedded preview")
	}
	// Wait for the async source loader to finish probing the file instead of
	// expecting a single Settle() to outrace the preview worker goroutine.
	app.WaitUntil(2*time.Second, func() bool {
		src := photoSource(app, "f.arw")
		return !held(src) && src.Pixels == nil
	})
}

func TestFitFramesFromMastersGrowPastTheEngineCap(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless RAW master test")
	}
	for _, tc := range []struct {
		name    string
		masters bool
		wantMax int
	}{
		{"engine", false, rawMaxFitEdge},
		{"masters", true, rendercache.MasterEdge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plain := &fakeRawEngine{fullW: 8000, fullH: 5000}
			var eng rawengine.Engine = plain
			if tc.masters {
				eng = &fakeMasterEngine{fakeRawEngine: plain, cached: map[string]bool{}}
			}
			origEngine, origDelay := newRawEngine, rawSettleDelay
			newRawEngine = func() rawengine.Engine { return eng }
			rawSettleDelay = 0
			t.Cleanup(func() { newRawEngine, rawSettleDelay = origEngine, origDelay })

			path := filepath.Join(t.TempDir(), "wide.arw")
			if err := os.WriteFile(path, []byte("fake raw"), 0o644); err != nil {
				t.Fatal(err)
			}
			app := nsgotest.Start(t, Root, nsgotest.Size(3400, 2200))
			app.ImageSizes = map[string]core.Size{fileURL(path): {Width: 1600, Height: 1000}}
			app.DropFiles("id:stage", fileURL(path))
			app.WaitUntil(2*time.Second, func() bool { return plain.count() >= 1 })
			req := plain.requests[0]
			if req.MaxEdge > tc.wantMax || (tc.masters && req.MaxEdge <= rawMaxFitEdge) {
				t.Fatalf("fit request edge %d, want above %d and at most %d with masters=%v", req.MaxEdge, rawMaxFitEdge, tc.wantMax, tc.masters)
			}
		})
	}
}
