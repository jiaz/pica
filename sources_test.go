package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/exiftest"
	"github.com/jiaz/pica/internal/thumbcache"
)

func TestSourcesHeroBusyPausesThumbsAndUnwatchSkipsQueued(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 640, 480)), nil); err != nil {
		t.Fatal(err)
	}
	raw1 := filepath.Join(dir, "a.arw")
	raw2 := filepath.Join(dir, "b.arw")
	rawBytes := exiftest.TIFFWithJPEG(buf.Bytes(), 1)
	if err := os.WriteFile(raw1, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(raw2, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	k1 := sourceKey{raw1, sourceStrip}
	k2 := sourceKey{raw2, sourceStrip}
	var s *sources

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newSources(cx)
		s.thumbs = thumbcache.New(filepath.Join(dir, "cache"), thumbcache.DefaultMaxBytes)
		s.setHeroBusy(true)
		s.watch(k1)
		s.watch(k2)
		_, _ = s.of(raw1, sourceStrip)
		_, _ = s.of(raw2, sourceStrip)
		return core.Text{
			TestID: "state",
			ContentFunc: func() string {
				s.changed.Get()
				_, k1Kept := s.kept[k1]
				_, k2Kept := s.kept[k2]
				_, k2Full := s.kept[sourceKey{raw2, sourceFull}]
				return fmt.Sprintf("k1=%v k2=%v full=%v p1=%v", k1Kept, k2Kept, k2Full, s.pending[k1])
			},
		}
	})

	// While heroBusy is true, no thumbnail job should complete.
	time.Sleep(50 * time.Millisecond)
	app.Settle()
	if got := app.Find("id:state").Text; got != "k1=false k2=false full=false p1=true" {
		t.Fatalf("while heroBusy=true: state = %q, want all paused", got)
	}

	// Unwatch k1 before releasing heroBusy so k1 is skipped without reading.
	s.unwatch(k1)
	s.setHeroBusy(false)

	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:state").Text == "k1=false k2=true full=true p1=false"
	})
}

func makeJPEGWithExifThumb(t *testing.T) []byte {
	t.Helper()
	var mainBuf, thumbBuf bytes.Buffer
	if err := jpeg.Encode(&mainBuf, image.NewRGBA(image.Rect(0, 0, 1200, 800)), nil); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&thumbBuf, image.NewRGBA(image.Rect(0, 0, 160, 120)), nil); err != nil {
		t.Fatal(err)
	}
	thumb := thumbBuf.Bytes()
	const ifd0Off = uint32(8)
	const ifd1Off = ifd0Off + 2 + 12 + 4
	const thumbOff = ifd1Off + 2 + 24 + 4
	var tiff bytes.Buffer
	tiff.WriteString("II*\x00")
	_ = binary.Write(&tiff, binary.LittleEndian, ifd0Off)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0))
	_ = binary.Write(&tiff, binary.LittleEndian, ifd1Off)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0201))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(4))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, thumbOff)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0202))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(4))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(len(thumb)))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))
	tiff.Write(thumb)
	app1 := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write([]byte{0xff, 0xd8, 0xff, 0xe1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(app1)+2))
	out.Write(app1)
	out.Write(mainBuf.Bytes()[2:])
	// Pad beyond smallFileCutoff (256 KiB) so thumbcache runs.
	if pad := (300 << 10) - out.Len(); pad > 0 {
		out.Write(make([]byte, pad))
	}
	return out.Bytes()
}

func TestSourcesDelaysGridUpgradeAndKeepsPreviewSeparate(t *testing.T) {
	dir := t.TempDir()
	jpg := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(jpg, makeJPEGWithExifThumb(t), 0o644); err != nil {
		t.Fatal(err)
	}

	k := sourceKey{jpg, sourceGrid}
	var s *sources
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newSources(cx)
		s.thumbs = thumbcache.New(filepath.Join(dir, "cache"), thumbcache.DefaultMaxBytes)
		s.upgradeDelay = 250 * time.Millisecond
		s.setHeroBusy(true)
		s.watch(k)
		return core.Text{
			TestID: "state",
			ContentFunc: func() string {
				prev, final := s.gridSources(jpg)
				return fmt.Sprintf("prev=%v final=%v", !prev.Empty(), !final.Empty())
			},
		}
	})

	// Release heroBusy after the window is up so the upgradeDelay clock starts now.
	s.setHeroBusy(false)

	// Fast pass must deliver preview first while final waits for upgradeDelay.
	app.WaitUntil(time.Second, func() bool {
		return app.Find("id:state").Text == "prev=true final=false"
	})
	previewAt := time.Now()

	// After upgradeDelay, the crisp 512px final arrives and clears previews map.
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:state").Text == "prev=false final=true"
	})
	if waited := time.Since(previewAt); waited < 150*time.Millisecond {
		t.Fatalf("grid upgraded too soon after preview (%v, want >= 150ms for 250ms delay)", waited)
	}
}

func TestSourcesSetActiveDirPurgesStaleFolderJobs(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "folderA")
	dirB := filepath.Join(root, "folderB")
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 640, 480)), nil); err != nil {
		t.Fatal(err)
	}
	rawBytes := exiftest.TIFFWithJPEG(buf.Bytes(), 1)
	photoA := filepath.Join(dirA, "a.arw")
	photoB := filepath.Join(dirB, "b.arw")
	if err := os.WriteFile(photoA, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(photoB, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	kA := sourceKey{photoA, sourceGrid}
	kB := sourceKey{photoB, sourceGrid}
	var s *sources
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newSources(cx)
		s.thumbs = thumbcache.New(filepath.Join(root, "cache"), thumbcache.DefaultMaxBytes)
		s.setActiveDir(dirA)
		s.setHeroBusy(true)
		s.watch(kA)
		_, _ = s.gridSources(photoA)
		return core.View{Children: []core.Node{
			core.View{
				TestID: "switch",
				Role:   core.RoleButton,
				Style:  core.Style{Width: core.Pt(80), Height: core.Pt(32)},
				OnPress: func(core.PressEvent) {
					// Switch to dirB while kA is still watched and queued
					// (simulating parked list cells from the old folder),
					// then enqueue kB and release workers on the engine goroutine.
					s.setActiveDir(dirB)
					s.watch(kB)
					_, _ = s.gridSources(photoB)
					s.setHeroBusy(false)
				},
			},
			core.Text{
				TestID: "state",
				ContentFunc: func() string {
					s.changed.Get()
					_, aKept := s.kept[kA]
					_, bKept := s.kept[kB]
					return fmt.Sprintf("a=%v b=%v pA=%v", aKept, bKept, s.pending[kA])
				},
			},
		}}
	})

	app.Press("id:switch")

	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:state").Text == "a=false b=true pA=false"
	})
}

func TestSourcesPerKeySignalsIsolateUpdatesAndOpeningPausesWorkers(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 640, 480)), nil); err != nil {
		t.Fatal(err)
	}
	rawBytes := exiftest.TIFFWithJPEG(buf.Bytes(), 1)
	pA := filepath.Join(dir, "a.arw")
	pB := filepath.Join(dir, "b.arw")
	if err := os.WriteFile(pA, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pB, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	kA := sourceKey{pA, sourceGrid}
	kB := sourceKey{pB, sourceGrid}
	var s *sources
	var bRenders int

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newSources(cx)
		s.thumbs = thumbcache.New(filepath.Join(dir, "cache"), thumbcache.DefaultMaxBytes)
		s.setOpening(true)
		s.watch(kA)
		return core.View{Children: []core.Node{
			core.Text{
				TestID: "a",
				ContentFunc: func() string {
					_, final := s.gridSources(pA)
					return fmt.Sprintf("a=%v", !final.Empty())
				},
			},
			core.Text{
				TestID: "b",
				ContentFunc: func() string {
					bRenders++
					s.signalFor(kB).Get()
					return fmt.Sprintf("renders=%d", bRenders)
				},
			},
		}}
	})

	// While openingBusy=true, kA must remain paused.
	time.Sleep(50 * time.Millisecond)
	app.Settle()
	if got := app.Find("id:a").Text; got != "a=false" {
		t.Fatalf("worker ran while setOpening(true): %q", got)
	}
	beforeB := bRenders

	// Releasing openingBusy loads kA without re-running kB's subscriber.
	s.setOpening(false)
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:a").Text == "a=true"
	})
	if bRenders != beforeB {
		t.Fatalf("unrelated cell kB re-rendered %d times when kA loaded, want 0", bRenders-beforeB)
	}
}

func TestSourcesCachedThumbPriority(t *testing.T) {
	var s *sources
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newSources(cx)
		p := "/tmp/example.jpg"
		if _, ok := s.cachedThumb(p); ok {
			t.Fatalf("empty cache returned a thumbnail")
		}
		// File URLs without in-memory bytes must be ignored.
		s.kept[sourceKey{p, sourceGrid}] = core.Src("file:///tmp/example.jpg")
		if _, ok := s.cachedThumb(p); ok {
			t.Fatalf("file URL without bytes should not count as a cached thumbnail")
		}
		// Preview is used when neither grid nor strip bytes exist.
		s.previews[p] = core.ImageSource{Data: []byte("preview")}
		if src, ok := s.cachedThumb(p); !ok || string(src.Data) != "preview" {
			t.Fatalf("got (%q, %v), want preview", src.Data, ok)
		}
		// Strip thumbnail beats low-res preview.
		s.kept[sourceKey{p, sourceStrip}] = core.ImageSource{Data: []byte("strip")}
		if src, ok := s.cachedThumb(p); !ok || string(src.Data) != "strip" {
			t.Fatalf("got (%q, %v), want strip", src.Data, ok)
		}
		// 512px grid thumbnail has highest priority.
		s.kept[sourceKey{p, sourceGrid}] = core.ImageSource{Data: []byte("grid512")}
		if src, ok := s.cachedThumb(p); !ok || string(src.Data) != "grid512" {
			t.Fatalf("got (%q, %v), want grid512", src.Data, ok)
		}
		return core.View{}
	})
}

func TestSourcesServesDiskCachedThumbsDuringHeroBusy(t *testing.T) {
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 640, 480)), nil); err != nil {
		t.Fatal(err)
	}
	rawBytes := exiftest.TIFFWithJPEG(buf.Bytes(), 1)
	pCached := filepath.Join(dir, "cached.arw")
	pCold := filepath.Join(dir, "cold.arw")
	if err := os.WriteFile(pCached, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pCold, rawBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Pre-populate local disk cache for pCached only (both strip and grid tiers).
	tc := thumbcache.New(cacheDir, thumbcache.DefaultMaxBytes)
	if _, err := tc.Get(pCached, thumbcache.TierGrid); err != nil {
		t.Fatalf("warm cache for pCached: %v", err)
	}

	kCachedStrip := sourceKey{pCached, sourceStrip}
	kCachedGrid := sourceKey{pCached, sourceGrid}
	kColdStrip := sourceKey{pCold, sourceStrip}
	var s *sources

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newSources(cx)
		s.thumbs = tc
		s.setHeroBusy(true)
		s.watch(kCachedStrip)
		s.watch(kCachedGrid)
		s.watch(kColdStrip)
		return core.Text{
			TestID: "state",
			ContentFunc: func() string {
				_, okCachedStrip := s.of(pCached, sourceStrip)
				_, okCachedGrid := s.gridSources(pCached)
				_, okCold := s.of(pCold, sourceStrip)
				return fmt.Sprintf("strip=%v grid=%v cold=%v", okCachedStrip, !okCachedGrid.Empty(), okCold)
			},
		}
	})

	// While heroBusy=true, local-SSD cached strip & grid thumbnails serve
	// immediately even without scrubbing, while cold uncached files stay paused.
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:state").Text == "strip=true grid=true cold=false"
	})
	time.Sleep(50 * time.Millisecond)
	app.Settle()
	if got := app.Find("id:state").Text; got != "strip=true grid=true cold=false" {
		t.Fatalf("cold file should remain paused during heroBusy: %q", got)
	}

	// Once heroBusy clears, the cold thumbnail finishes loading too.
	s.setHeroBusy(false)
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:state").Text == "strip=true grid=true cold=true"
	})
}

func TestSourcesPersistsRAWFullPreviewToDiskCache(t *testing.T) {
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 800, 600)), nil); err != nil {
		t.Fatal(err)
	}
	rawPath := filepath.Join(dir, "shot.arw")
	if err := os.WriteFile(rawPath, exiftest.TIFFWithJPEG(buf.Bytes(), 1), 0o644); err != nil {
		t.Fatal(err)
	}

	tc := thumbcache.New(cacheDir, thumbcache.DefaultMaxBytes)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s := newSources(cx)
		s.thumbs = tc
		return core.Text{
			TestID: "state",
			ContentFunc: func() string {
				_, ok := s.of(rawPath, sourceFull)
				return fmt.Sprintf("full=%v", ok)
			},
		}
	})

	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:state").Text == "full=true"
	})
	// Background SaveFromBytes should persist a 512px thumbnail to local disk
	// so future sessions hit disk cache for both strip and grid tiers.
	app.WaitUntil(2*time.Second, func() bool {
		_, okStrip := tc.ReadCached(rawPath, thumbcache.TierStrip)
		_, okGrid := tc.ReadCached(rawPath, thumbcache.TierGrid)
		return okStrip && okGrid
	})
}

// rafWithPreview builds a Fujifilm RAF whose header points at preview.
func rafWithPreview(preview []byte) []byte {
	head := make([]byte, 92)
	copy(head, "FUJIFILMCCD-RAW 0201FF383501")
	binary.BigEndian.PutUint32(head[84:], uint32(len(head)))
	binary.BigEndian.PutUint32(head[88:], uint32(len(preview)))
	return append(head, preview...)
}

func TestSourcesShowSmallRAWPreviewsWhileTheEngineDevelops(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1920, 1280)), nil); err != nil {
		t.Fatal(err)
	}
	preview := buf.Bytes()
	path := filepath.Join(dir, "DSCF0001.RAF")
	if err := os.WriteFile(path, rafWithPreview(preview), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, engine := range []bool{false, true} {
		t.Run(fmt.Sprintf("engine=%v", engine), func(t *testing.T) { sourcesShowRAFPreview(t, path, preview, engine) })
	}
}

// sourcesShowRAFPreview checks the full source of the RAF at path, whose
// preview is smaller than rawpreview.MinSide, with and without a RAW engine.
func sourcesShowRAFPreview(t *testing.T, path string, preview []byte, engine bool) {
	tc := thumbcache.New(filepath.Join(t.TempDir(), "cache"), thumbcache.DefaultMaxBytes)
	var s *sources
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newSources(cx)
		s.thumbs = tc
		s.rawEngine = func() bool { return engine }
		return core.Text{
			TestID: "state",
			ContentFunc: func() string {
				src, ok := s.of(path, sourceFull)
				switch {
				case !ok:
					return "loading"
				case bytes.Equal(src.Data, preview):
					return "preview"
				case len(src.Data) == 0 && src.URI == fileURL(path):
					return "file"
				}
				return "other"
			},
		}
	})
	// Without the engine, ImageIO's reading of the RAF beats the small
	// preview; with it, the preview shows at once.
	want := map[bool]string{false: "file", true: "preview"}[engine]
	app.WaitUntil(2*time.Second, func() bool { return app.Find("id:state").Text == want })
	if engine {
		// Storing the RAW's full preview starts an asynchronous SaveFromBytes
		// write into tc. Wait for it to finish before t.TempDir removes the cache directory.
		t.Cleanup(func() {
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if _, ok := tc.ReadCached(path, thumbcache.TierGrid); ok {
					return
				}
				time.Sleep(time.Millisecond)
			}
			t.Errorf("background thumbnail save did not finish before temp dir cleanup")
		})
		// The engine failed on the RAF: the file itself shows.
		app.Post(func() { s.engineFailed(path) })
		app.WaitUntil(2*time.Second, func() bool { return app.Find("id:state").Text == "file" })
	}
}

// newQueueTestSources builds a sources instance without launching background
// thumbWorker goroutines so queue-order and scheduling unit tests inspect
// internal queues deterministically without racing workers.
func newQueueTestSources(cx *core.Scope) *sources {
	s := &sources{
		cx:                 cx,
		upgradeDelay:       defaultUpgradeDelay,
		scrollUpgradeDelay: defaultScrollUpgradeDelay,
		maxUpgradeWorkers:  defaultMaxUpgradeWorkers,
		changed:            core.NewSignal(cx, uint64(0)),
		signals:            map[sourceKey]*core.Signal[uint64]{},
		kept:               map[sourceKey]core.ImageSource{},
		previews:           map[string]core.ImageSource{},
		pending:            map[sourceKey]bool{},
		persisted:          map[string]bool{},
		engineOnly:         map[string]bool{},
		watched:            map[sourceKey]int{},
		queued:             map[thumbJob]bool{},
		diskTried:          map[sourceKey]bool{},
		gridVisible:        map[string]bool{},
	}
	s.cond = sync.NewCond(&s.mu)
	cx.Cleanup(s.close)
	return s
}

func TestSourcesGridFastQueuePrioritizesVisibleFIFOAndOffscreenLIFO(t *testing.T) {
	var s *sources
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newQueueTestSources(cx)
		off1 := sourceKey{"/tmp/off1.jpg", sourceGrid}
		off2 := sourceKey{"/tmp/off2.jpg", sourceGrid}
		vis1 := sourceKey{"/tmp/vis1.jpg", sourceGrid}
		vis2 := sourceKey{"/tmp/vis2.jpg", sourceGrid}
		strip := sourceKey{"/tmp/strip.jpg", sourceStrip}
		for _, k := range []sourceKey{off1, off2, vis1, vis2, strip} {
			s.watch(k)
		}
		s.beginGridVisible([]string{vis1.path, vis2.path})
		for _, k := range []sourceKey{off1, off2, vis1, vis2, strip} {
			s.enqueueJob(thumbJob{key: k})
		}

		s.mu.Lock()
		defer s.mu.Unlock()
		var gotHigh []string
		for {
			job, ok := s.popFastJobLocked(true)
			if !ok {
				break
			}
			gotHigh = append(gotHigh, job.key.path)
		}
		wantHigh := []string{vis1.path, vis2.path, strip.path}
		if fmt.Sprint(gotHigh) != fmt.Sprint(wantHigh) {
			t.Fatalf("high-priority pop order = %v, want %v", gotHigh, wantHigh)
		}

		var gotOff []string
		for {
			job, ok := s.popFastJobLocked(false)
			if !ok {
				break
			}
			gotOff = append(gotOff, job.key.path)
		}
		// Offscreen Grid overscan pops LIFO so freshly mounted leading overscan
		// beats stale trailing overscan behind the scroll direction.
		wantOff := []string{off2.path, off1.path}
		if fmt.Sprint(gotOff) != fmt.Sprint(wantOff) {
			t.Fatalf("offscreen pop order = %v, want %v", gotOff, wantOff)
		}
		return core.View{}
	})
}

func TestSourcesGridSkipsOffscreenUpgradesAndUpgradesWhenVisible(t *testing.T) {
	dir := t.TempDir()
	jpgBytes := makeJPEGWithExifThumb(t)
	visPath := filepath.Join(dir, "vis.jpg")
	offPath := filepath.Join(dir, "off.jpg")
	if err := os.WriteFile(visPath, jpgBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(offPath, jpgBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	kVis := sourceKey{visPath, sourceGrid}
	kOff := sourceKey{offPath, sourceGrid}
	var s *sources
	var visGen uint64

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newSources(cx)
		s.thumbs = thumbcache.New(filepath.Join(dir, "cache"), thumbcache.DefaultMaxBytes)
		s.upgradeDelay = 40 * time.Millisecond
		s.scrollUpgradeDelay = 120 * time.Millisecond
		s.setHeroBusy(true)
		visGen = s.beginGridVisible([]string{visPath})
		s.watch(kVis)
		s.watch(kOff)
		return core.Text{
			TestID: "state",
			ContentFunc: func() string {
				vp, vf := s.gridSources(visPath)
				op, of := s.gridSources(offPath)
				return fmt.Sprintf("vis=%v/%v off=%v/%v", !vp.Empty(), !vf.Empty(), !op.Empty(), !of.Empty())
			},
		}
	})

	s.setHeroBusy(false)

	// Visible cell upgrades to 512px final; offscreen cell gets its fast preview
	// after visible work completes, but must NOT upgrade while offscreen.
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:state").Text == "vis=false/true off=true/false"
	})
	time.Sleep(180 * time.Millisecond)
	app.Settle()
	if got := app.Find("id:state").Text; got != "vis=false/true off=true/false" {
		t.Fatalf("offscreen cell upgraded while not visible: %q", got)
	}

	// Scrolling offPath into the visible viewport triggers its 512px upgrade
	// once scrollUpgradeDelay settles.
	s.setGridVisible(visGen, []string{offPath})
	scrolledAt := time.Now()
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:state").Text == "vis=false/true off=false/true"
	})
	if waited := time.Since(scrolledAt); waited < 70*time.Millisecond {
		t.Fatalf("upgrade ran too soon after scroll (%v, want >= 70ms for 120ms scroll settle)", waited)
	}
}

func TestSourcesUpgradeCapPreservesFastWorkersDuringActiveUpgrades(t *testing.T) {
	var s *sources
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newQueueTestSources(cx)
		s.maxUpgradeWorkers = 2
		s.upgradeDelay = 0
		s.scrollUpgradeDelay = 0

		u1 := sourceKey{"/tmp/u1.jpg", sourceGrid}
		u2 := sourceKey{"/tmp/u2.jpg", sourceGrid}
		u3 := sourceKey{"/tmp/u3.jpg", sourceGrid}
		fast := sourceKey{"/tmp/new.jpg", sourceGrid}
		for _, k := range []sourceKey{u1, u2, u3, fast} {
			s.watch(k)
		}
		s.beginGridVisible([]string{u1.path, u2.path, u3.path, fast.path})
		for _, k := range []sourceKey{u1, u2, u3} {
			s.enqueueJob(thumbJob{key: k, upgrade: true})
		}

		s.mu.Lock()
		defer s.mu.Unlock()
		// Simulate maxUpgradeWorkers upgrades already in flight.
		s.upgradeInFlight = s.upgradeWorkerCapLocked()
		if s.upgradeInFlight != 2 {
			t.Fatalf("upgradeWorkerCapLocked() = %d, want 2", s.upgradeInFlight)
		}
		// Newly visible fast-pass job must still pop immediately even when
		// upgrades are at their concurrency cap.
		s.fastQueue = append(s.fastQueue, thumbJob{key: fast})
		s.queued[thumbJob{key: fast}] = true
		job, ok := s.popFastJobLocked(true)
		if !ok || job.key != fast {
			t.Fatalf("popFastJobLocked(true) = (%v, %v), want %v", job, ok, fast)
		}
		return core.View{}
	})
}

func TestSourcesOffscreenFastEnqueueDoesNotDeferVisibleUpgrades(t *testing.T) {
	var s *sources
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newQueueTestSources(cx)
		s.upgradeDelay = 500 * time.Millisecond

		vis := sourceKey{"/tmp/vis.jpg", sourceGrid}
		off := sourceKey{"/tmp/off.jpg", sourceGrid}
		s.watch(vis)
		s.watch(off)
		s.beginGridVisible([]string{vis.path})

		// Pretend visible upgrades are already past their delay.
		s.mu.Lock()
		past := time.Now().Add(-time.Second)
		s.upgradeAfter = past
		s.mu.Unlock()

		// Enqueuing an offscreen overscan fast job must NOT push upgradeAfter forward.
		s.enqueueJob(thumbJob{key: off})
		s.mu.Lock()
		afterOff := s.upgradeAfter
		s.mu.Unlock()
		if !afterOff.Equal(past) {
			t.Fatalf("offscreen fast enqueue deferred upgradeAfter from %v to %v", past, afterOff)
		}

		// Enqueuing a visible fast job MUST defer upgradeAfter.
		s.enqueueJob(thumbJob{key: vis})
		s.mu.Lock()
		afterVis := s.upgradeAfter
		s.mu.Unlock()
		if !afterVis.After(past) {
			t.Fatalf("visible fast enqueue did not defer upgradeAfter (%v <= %v)", afterVis, past)
		}
		return core.View{}
	})
}
