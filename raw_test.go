package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/rawengine"
)

type fakeRawEngine struct {
	mu          sync.Mutex
	requests    []rawengine.Request
	canceled    []string
	evicted     []string
	block       chan struct{}
	blockOn     string // when non-empty, only block Render for this basename
	fullW       int
	fullH       int
	camera      string
	profiles    []rawengine.ProfileOption
	lensProfile string
	lensSource  rawengine.LensSource
	renderImg   func(w, h int) *image.RGBA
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
	return f.frameFor(req), nil
}

// frameFor is the frame f develops for req.
func (f *fakeRawEngine) frameFor(req rawengine.Request) rawengine.Frame {
	f.mu.Lock()
	fw, fh := f.fullW, f.fullH
	cam := f.camera
	profs := append([]rawengine.ProfileOption(nil), f.profiles...)
	lensProf := f.lensProfile
	lensSrc := f.lensSource
	f.mu.Unlock()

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
	var img *image.RGBA
	if f.renderImg != nil {
		img = f.renderImg(w, h)
	} else {
		img = image.NewRGBA(image.Rect(0, 0, w, h))
		img.SetRGBA(0, 0, color.RGBA{R: 180, G: 120, B: 60, A: 255})
	}
	activeProfile := req.Profile
	if activeProfile == "" {
		if len(profs) > 0 {
			activeProfile = profs[0].Name
		} else {
			activeProfile = "RAWmakase Color"
		}
	}
	return rawengine.Frame{
		Image:          img,
		FullWidth:      fw,
		FullHeight:     fh,
		Full:           req.Full,
		Camera:         cam,
		Profile:        activeProfile,
		Profiles:       profs,
		LensCorrection: req.LensCorrection,
		LensAlignment:  req.LensAlignment,
		LensProfile:    lensProf,
		LensSource:     lensSrc,
		OnGPU:          true,
	}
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

func TestSmallRAWPreviewFillsTheStageWhileTheEngineDevelops(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless progressive RAW state-machine test")
	}
	fake := &fakeRawEngine{block: make(chan struct{}), fullW: 6000, fullH: 4000}
	var developed atomic.Bool
	origEngine, origFrame := newRawEngine, onRawFrame
	newRawEngine = func() rawengine.Engine { return fake }
	onRawFrame = func(string) { developed.Store(true) }
	t.Cleanup(func() { newRawEngine, onRawFrame = origEngine, origFrame })

	// A RAF whose camera preview, 1600x1066, is smaller than the window.
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1600, 1066)), nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "DSCF0001.RAF")
	if err := os.WriteFile(path, rafWithPreview(buf.Bytes()), 0o644); err != nil {
		t.Fatal(err)
	}

	app := nsgotest.Start(t, Root, nsgotest.Size(2400, 1600))
	app.DropFiles("id:stage", fileURL(path))
	const id = "id:photo:DSCF0001.RAF"
	// Wait for the async embedded preview extraction to populate the image
	// source (and mark it as a stand-in preview) before simulating OnLoad.
	app.WaitUntil(2*time.Second, func() bool {
		v := app.Query(id)
		return len(v) == 1 && len(v[0].Image.Source.Data) > 0
	})
	app.Load(id, core.Size{Width: 1600, Height: 1066})
	app.WaitUntil(2*time.Second, func() bool {
		v := app.Query(id)
		return len(v) == 1 && v[0].Style.Opacity == 1
	})
	stage := app.Find("id:stage").Frame.Size
	fills := func(when string) {
		t.Helper()
		f := app.Find(id).Frame.Size
		if fill := max(float64(f.Width/stage.Width), float64(f.Height/stage.Height)); math.Abs(fill-1) > 0.01 {
			t.Fatalf("%s: photo is %vx%v in a %vx%v stage, want it fitted to the stage", when, f.Width, f.Height, stage.Width, stage.Height)
		}
	}
	fills("showing the preview")

	// The engine develops it for the stage, not for the preview's size.
	app.WaitUntil(2*time.Second, func() bool { return fake.count() >= 1 })
	if req := fake.last(); req.MaxEdge < int(max(stage.Width, stage.Height)) {
		t.Fatalf("development edge = %d, want the stage's %v or more", req.MaxEdge, max(stage.Width, stage.Height))
	}
	close(fake.block)
	fake.mu.Lock()
	fake.block = nil
	fake.mu.Unlock()
	app.WaitUntil(2*time.Second, func() bool { return developed.Load() })
	fills("showing the development")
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

func TestRawProfileSwitchingAndPersistence(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless RAW profile switching test")
	}
	fake := &fakeRawEngine{
		fullW:  4608,
		fullH:  3072,
		camera: "Sony ILCE-7M4",
		profiles: []rawengine.ProfileOption{
			{Name: "RAWmakase Color", Group: rawengine.ProfileBuiltin},
			{Name: "Adobe Color", Group: rawengine.ProfileAdobe},
			{Name: "Camera FL", Group: rawengine.ProfileCamera},
		},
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
	cPath := filepath.Join(dir, "c.png")
	for _, p := range []string{aPath, bPath, cPath} {
		if err := os.WriteFile(p, []byte("fake"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 650))
	app.ImageSizes = map[string]core.Size{
		fileURL(aPath): {Width: 1616, Height: 1080},
		fileURL(bPath): {Width: 1616, Height: 1080},
		fileURL(cPath): {Width: 800, Height: 600},
	}
	app.DropFiles("id:stage", fileURL(aPath))
	shown(t, app, "a.arw")

	// Wait for Stage 1 RAW render, then press 'p' to open the right sidebar's
	// profile browser, choose "Camera FL" and close it.
	app.WaitUntil(2*time.Second, func() bool { return fake.count() >= 1 })
	app.Key("p")
	app.WaitFor("id:right-sidebar", time.Second)
	if app.Exists("id:toolbar-profile") || app.Exists("id:toolbar-info") {
		t.Fatal("floating toolbar must not render removed RAW profile or info buttons")
	}
	app.WaitFor("id:profile:Camera FL", 2*time.Second)
	app.Press("id:profile:Camera FL")
	app.Key("escape")

	// Current photo immediately re-renders with Camera FL and updates UI.
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:basic-profile-value").Text == "Camera FL"
	})

	// Stepping to b.arw (same camera) renders with the remembered Camera FL profile.
	app.Key("right")
	app.WaitUntil(2*time.Second, func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		for _, r := range fake.requests {
			if filepath.Base(r.Path) == "b.arw" && r.Profile == "Camera FL" {
				return true
			}
		}
		return false
	})

	// Stepping to non-RAW c.png omits the Profile option from Basic Adjustment.
	app.Key("right")
	shown(t, app, "c.png")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists("id:basic-adjustment-panel") && !app.Exists("id:basic-profile-row") && !app.Exists("id:basic-profile-field")
	})
}

func TestPairSwitchToRawShowsRawProfilePickerAndInfo(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless RAW+JPEG pair switch + profile test")
	}
	fake := &fakeRawEngine{
		fullW:  4608,
		fullH:  3072,
		camera: "Sony ILCE-7M4",
		profiles: []rawengine.ProfileOption{
			{Name: "RAWmakase Color", Group: rawengine.ProfileBuiltin},
			{Name: "Adobe Color", Group: rawengine.ProfileAdobe},
			{Name: "Camera FL", Group: rawengine.ProfileCamera},
		},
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
	jpgPath := filepath.Join(dir, "DSC0001.JPG")
	arwPath := filepath.Join(dir, "DSC0001.ARW")
	for _, p := range []string{jpgPath, arwPath} {
		if err := os.WriteFile(p, []byte("fake"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	app := nsgotest.Start(t, Root,
		nsgotest.Size(1100, 740),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Storage(map[string]string{
			"toolbar.pinned":    persistedJSON(t, true),
			"info.shown":        persistedJSON(t, true),
			"view.groupRawJpeg": persistedJSON(t, true),
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(jpgPath): {Width: 4608, Height: 3072},
		fileURL(arwPath): {Width: 1616, Height: 1080},
	}
	app.DropFiles("id:stage", fileURL(jpgPath))
	shown(t, app, "DSC0001.JPG")
	app.WaitFor("id:toolbar-pair", 2*time.Second)
	app.WaitFor("id:right-sidebar", time.Second)
	if app.Exists("id:toolbar-profile") || app.Exists("id:toolbar-info") {
		t.Fatal("toolbar-profile and toolbar-info must not mount in floating toolbar")
	}
	if app.Exists("id:basic-profile-row") {
		t.Fatal("Profile option should not show while viewing paired JPEG")
	}

	// Switch to RAW via floating pair menu: Stage 1 RAW develops and the
	// Profile field appears in Basic Adjustment.
	app.Press("id:toolbar-pair")
	app.WaitFor("id:pair-option-raw", time.Second)
	app.Press("id:pair-option-raw")
	app.WaitFor("id:basic-profile-field", 2*time.Second)
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:toolbar-pair-text").Text == "RAW" &&
			app.Find("id:basic-profile-value").Text == "RAWmakase Color" &&
			strings.Contains(strings.Join(app.Texts(), "\n"), "RAW profile")
	})

	// Switch RAW profile in the profile browser the Profile field opens.
	app.Press("id:basic-profile-field")
	app.WaitFor("id:profile:Camera FL", time.Second)
	app.Press("id:profile:Camera FL")
	app.Key("escape")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:basic-profile-value").Text == "Camera FL"
	})

	// Press R to switch back to JPEG: Profile option hides cleanly.
	app.Key("r")
	shown(t, app, "DSC0001.JPG")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:toolbar-pair-text").Text == "JPEG" && !app.Exists("id:basic-profile-row")
	})

	// Press R again to return to RAW from LRU: the Profile field reappears with Camera FL.
	app.Key("r")
	app.WaitFor("id:basic-profile-field", 2*time.Second)
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:toolbar-pair-text").Text == "RAW" &&
			app.Find("id:basic-profile-value").Text == "Camera FL"
	})
}

func TestRawProfileSelectAndLRURemountShowNewPhoto(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless RAW profile focus and LRU remount regression test")
	}
	fake := &fakeRawEngine{
		fullW:  4608,
		fullH:  3072,
		camera: "Sony ILCE-7M4",
		profiles: []rawengine.ProfileOption{
			{Name: "Adobe Color", Group: rawengine.ProfileAdobe},
			{Name: "Camera FL", Group: rawengine.ProfileCamera},
			{Name: "Camera VV", Group: rawengine.ProfileCamera},
		},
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
	names := []string{"a.arw", "b.arw", "c.arw", "d.arw", "e.arw"}
	paths := make([]string, len(names))
	for i, n := range names {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte("fake raw"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths[i] = p
	}

	app := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 650),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}),
	)
	app.ImageSizes = map[string]core.Size{}
	for _, p := range paths {
		app.ImageSizes[fileURL(p)] = core.Size{Width: 1616, Height: 1080}
	}
	app.DropFiles("id:stage", fileURL(paths[0]))
	shown(t, app, "a.arw")
	app.WaitUntil(2*time.Second, func() bool { return fake.countFor("a.arw") >= 1 })
	app.Key("p")
	app.WaitFor("id:profile:Camera FL", 2*time.Second)

	// Choose "Camera FL" in the profile browser and close it.
	app.Press("id:profile:Camera FL")
	app.Key("escape")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:basic-profile-value").Text == "Camera FL"
	})

	// Immediately pressing Right must step to b.arw and display b.arw visibly.
	app.Key("right")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists("id:photo:b.arw") && app.Find("id:photo:b.arw").Style.Opacity == 1
	})

	// Step right through c, d, e so a.arw unmounts from v.window() (deleting
	// v.loaded[a.arw]) while remaining in the 96 MiB rawFrames LRU.
	for _, n := range []string{"c.arw", "d.arw", "e.arw"} {
		app.Key("right")
		app.WaitUntil(2*time.Second, func() bool {
			return app.Exists("id:photo:"+n) && app.Find("id:photo:"+n).Style.Opacity == 1
		})
	}

	// Step all the way back to a.arw WITHOUT firing OnLoad (matching NSGo's
	// synchronous ImageSource{Pixels} path): a.arw must show immediately at
	// Opacity == 1 rather than staying stuck on the previous photo.
	for _, n := range []string{"d.arw", "c.arw", "b.arw", "a.arw"} {
		app.Key("left")
		app.WaitUntil(2*time.Second, func() bool {
			return app.Exists("id:photo:"+n) && app.Find("id:photo:"+n).Style.Opacity == 1
		})
	}
}

func TestSettingsLensAlignmentSwitchesAndPersists(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless Settings lens alignment test")
	}
	fake := &fakeRawEngine{
		fullW:       7008,
		fullH:       4672,
		camera:      "Sony ILCE-7M5",
		lensProfile: "Adobe (Sony FE 20-70mm F4 G)",
		lensSource:  rawengine.LensSourceAdobe,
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
	rawPath := filepath.Join(dir, "DSC00088.ARW")
	if err := os.WriteFile(rawPath, []byte("fake raw"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 650),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(rawPath): {Width: 1616, Height: 1080},
	}
	app.DropFiles("id:stage", fileURL(rawPath))
	shown(t, app, "DSC00088.ARW")
	app.WaitUntil(2*time.Second, func() bool { return fake.countFor("DSC00088.ARW") >= 1 })
	if got := fake.last().LensAlignment; got != rawengine.LensAlignmentLightroom {
		t.Fatalf("initial LensAlignment = %v, want Lightroom", got)
	}

	// Open Settings and switch Distortion alignment to Camera.
	app.Key("mod+,")
	settings := app.Surface("title:Settings")
	settings.WaitFor("id:settings-lens-align-camera", 2*time.Second)
	settings.Press("id:settings-lens-align-camera")
	app.WaitUntil(2*time.Second, func() bool {
		return fake.countFor("DSC00088.ARW") >= 2 && fake.last().LensAlignment == rawengine.LensAlignmentCamera
	})

	// Switch back to Lightroom and verify immediate re-render.
	settings.Press("id:settings-lens-align-lightroom")
	app.WaitUntil(2*time.Second, func() bool {
		return fake.countFor("DSC00088.ARW") >= 3 && fake.last().LensAlignment == rawengine.LensAlignmentLightroom
	})

	// Restoring persisted Camera alignment starts directly in Camera mode.
	fake2 := &fakeRawEngine{
		fullW:       7008,
		fullH:       4672,
		camera:      "Sony ILCE-7M5",
		lensProfile: "Adobe (Sony FE 20-70mm F4 G)",
		lensSource:  rawengine.LensSourceAdobe,
	}
	newRawEngine = func() rawengine.Engine { return fake2 }
	app2 := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 650),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Storage(map[string]string{
			"raw.lensAlignment": persistedJSON(t, lensAlignCamera),
		}),
	)
	app2.ImageSizes = map[string]core.Size{
		fileURL(rawPath): {Width: 1616, Height: 1080},
	}
	app2.DropFiles("id:stage", fileURL(rawPath))
	shown(t, app2, "DSC00088.ARW")
	app2.WaitUntil(2*time.Second, func() bool { return fake2.countFor("DSC00088.ARW") >= 1 })
	if got := fake2.last().LensAlignment; got != rawengine.LensAlignmentCamera {
		t.Fatalf("persisted LensAlignment = %v, want Camera", got)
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
			// Verify RAW profile switching works in the profile browser the
			// Basic Adjustment Profile field opens.
			if app.Exists("id:basic-profile-field") {
				app.Press("id:basic-profile-field")
				app.Settle()
				time.Sleep(150 * time.Millisecond)
				app.Settle()
				app.Screenshot("raw-profile-menu-" + stem)
				for _, candidate := range []string{"Camera FL", "Camera VV", "Adobe Vivid", "RAWmakase Standard"} {
					if app.Exists("id:profile:" + candidate) {
						tSwitch := time.Now()
						app.Press("id:profile:" + candidate)
						app.WaitUntil(3*time.Second, func() bool {
							return app.Exists("id:profile-check:" + candidate)
						})
						t.Logf("switched %s to %q in %v", name, candidate, time.Since(tSwitch).Round(time.Millisecond))
						app.Settle()
						app.Screenshot("raw-profile-switched-" + stem)
						app.Key("escape")
						break
					}
				}
			}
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

// Opening another folder stops developing the RAW shown, which would read the
// whole file while the new folder's first photo and filmstrip wait for
// theirs, and starts nothing until the folder is listed.
func TestOpeningAnotherFolderStopsDevelopingTheRAW(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("holds a RAW development and a folder's listing, as only a headless test can")
	}
	fake := &fakeRawEngine{block: make(chan struct{}), blockOn: "a.arw", fullW: 4608, fullH: 3072}
	origEngine, origDelay := newRawEngine, rawSettleDelay
	newRawEngine = func() rawengine.Engine { return fake }
	rawSettleDelay = 0
	var v *viewer
	onViewerCreated = func(nv *viewer) { v = nv }
	t.Cleanup(func() {
		close(fake.block)
		newRawEngine, rawSettleDelay, onViewerCreated = origEngine, origDelay, nil
	})

	raws, other := t.TempDir(), t.TempDir()
	raw := filepath.Join(raws, "a.arw")
	jpg := filepath.Join(other, "b.jpg")
	for _, p := range []string{raw, jpg} {
		if err := os.WriteFile(p, []byte("fake"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hold := holdFolderReads(t)
	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600))
	app.ImageSizes = map[string]core.Size{
		fileURL(raw): {Width: 1616, Height: 1080},
		fileURL(jpg): {Width: 1616, Height: 1080},
	}
	app.DropFiles("id:stage", fileURL(raw))
	shown(t, app, "a.arw")
	app.WaitUntil(2*time.Second, func() bool { return fake.countFor("a.arw") == 1 })

	release := hold(other)
	app.Post(func() { v.openDir(other) })
	app.WaitUntil(2*time.Second, func() bool { return fake.wasCanceled("a.arw") })
	app.Settle()
	if n := fake.countFor("a.arw"); n != 1 {
		t.Fatalf("a.arw developed %d times while another folder was listed, want 1", n)
	}
	release()
	shown(t, app, "b.jpg")
}
