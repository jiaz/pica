package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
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

func TestSourcesScrubbingServesDiskCachedStripThumbsDuringHeroBusy(t *testing.T) {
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

	// Pre-populate local disk cache for pCached only.
	tc := thumbcache.New(cacheDir, thumbcache.DefaultMaxBytes)
	if _, err := tc.Get(pCached, thumbcache.TierStrip); err != nil {
		t.Fatalf("warm cache for pCached: %v", err)
	}

	kCached := sourceKey{pCached, sourceStrip}
	kCold := sourceKey{pCold, sourceStrip}
	var s *sources

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s = newSources(cx)
		s.thumbs = tc
		s.setHeroBusy(true)
		s.watch(kCached)
		s.watch(kCold)
		return core.Text{
			TestID: "state",
			ContentFunc: func() string {
				_, okCached := s.of(pCached, sourceStrip)
				_, okCold := s.of(pCold, sourceStrip)
				return fmt.Sprintf("cached=%v cold=%v", okCached, okCold)
			},
		}
	})

	// While heroBusy=true and scrubbing=false, neither thumbnail loads.
	time.Sleep(50 * time.Millisecond)
	app.Settle()
	if got := app.Find("id:state").Text; got != "cached=false cold=false" {
		t.Fatalf("without scrubbing, got %q, want cached=false cold=false", got)
	}

	// Enabling scrubbing serves the local-SSD cached thumbnail immediately
	// while keeping the cold uncached file paused behind heroBusy.
	s.setScrubbing(true)
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:state").Text == "cached=true cold=false"
	})
	time.Sleep(50 * time.Millisecond)
	app.Settle()
	if got := app.Find("id:state").Text; got != "cached=true cold=false" {
		t.Fatalf("cold file should remain paused during heroBusy: %q", got)
	}

	// Once heroBusy clears, the cold thumbnail finishes loading too.
	s.setHeroBusy(false)
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:state").Text == "cached=true cold=true"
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
