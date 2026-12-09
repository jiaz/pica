package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// finderOrder sorts names as Finder sorts files by name: NSString's
// localizedStandardCompare:, which Apple documents as Finder's sort.
func finderOrder(names []string) []string {
	str := objc.GetClass("NSString")
	withUTF8 := objc.RegisterName("stringWithUTF8String:")
	compare := objc.RegisterName("localizedStandardCompare:")
	ns := func(s string) objc.ID {
		b := append([]byte(s), 0)
		return objc.ID(str).Send(withUTF8, unsafe.Pointer(&b[0]))
	}
	out := slices.Clone(names)
	slices.SortStableFunc(out, func(a, b string) int {
		return int(objc.Send[int64](ns(a), compare, ns(b)))
	})
	return out
}

// clipBadges are the clip cells' badges showing, sorted.
func clipBadges(app *nsgotest.App) []string {
	var got []string
	for _, b := range app.Query("id:clip-tile-badge") {
		got = append(got, b.Text)
	}
	slices.Sort(got)
	return got
}

// cellPicture says whether the cell picture labelled name shows data.
func cellPicture(app *nsgotest.App, name string) bool {
	for _, v := range app.Query("label:" + name) {
		if v.Kind == nsgotest.KindImage && len(v.Image.Source.Data) > 0 {
			return true
		}
	}
	return false
}

// TestClipThumbnailsOnMac shows the folder ./scripts/gen-clips.sh writes
// (PICA_CLIPS) in the grid and the filmstrip of a real window, its
// thumbnails cold: each clip macOS plays shows its first frame, every clip
// its play mark and its length (the text file named .mp4, which has none,
// its size), the ones it can't play the placeholder, all in Finder's
// order. With PICA_EVIDENCE_DIR it saves clip-grid.png and
// clip-filmstrip.png there.
func TestClipThumbnailsOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("reads clips with AVFoundation: -target macos")
	}
	dir := clipSamples(t)
	useTempThumbs(t)
	var v *viewer
	onViewerCreated = func(nv *viewer) { v = nv }
	launchPath = filepath.Join(dir, "IMG_0001.jpg")
	t.Cleanup(func() { onViewerCreated, launchPath = nil, "" })
	app := nsgotest.Start(t, Root, nsgotest.Size(1280, 800), nsgotest.Measure())
	shown(t, app, "IMG_0001.jpg")

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := finderOrder(names)
	got := onEngine(v, func() []string {
		f := v.folder.GetUntracked()
		var out []string
		for i := range f.Len() {
			out = append(out, filepath.Base(f.Path(i)))
		}
		return out
	})
	if !slices.Equal(got, want) {
		t.Fatalf("folder order %v, Finder's %v", got, want)
	}

	plays := []string{"IMG_0002.mp4", "IMG_0004.MOV", "IMG_0010.m4v", "IMG_0011.MTS"}
	cannot := []string{"IMG_0006.mp4", "IMG_0007.mov", "IMG_0008.mp4", "IMG_0012.avi"}
	text, err := os.Stat(filepath.Join(dir, "IMG_0006.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	badges := []string{"0:03", "0:03", "0:03", "0:03", "0:04", "0:08", "0:10", fileSize(text.Size())}
	slices.Sort(badges)

	out := os.Getenv("PICA_EVIDENCE_DIR")
	check := func(where string, start time.Time) {
		t.Helper()
		ready := func() bool {
			for _, n := range plays {
				if !cellPicture(app, n) {
					return false
				}
			}
			return slices.Equal(clipBadges(app), badges)
		}
		for !ready() {
			if time.Since(start) > 10*time.Second {
				var missing []string
				for _, n := range plays {
					if !cellPicture(app, n) {
						missing = append(missing, n)
					}
				}
				t.Fatalf("%s: after 10s no frame for %v; badges %q, want %q", where, missing, clipBadges(app), badges)
			}
			time.Sleep(50 * time.Millisecond)
		}
		clipReport(t, "%s: the 8 clips' cells all showed %v after it opened", where, time.Since(start).Round(time.Millisecond))
		if n := len(app.Query("id:clip-tile")); n != 8 {
			t.Errorf("%s: %d cells have clip marks, want 8", where, n)
		}
		for _, n := range cannot {
			if cellPicture(app, n) {
				t.Errorf("%s: %s shows a picture, want the placeholder", where, n)
			}
		}
		for _, n := range []string{"IMG_0001.jpg", "IMG_0003.jpg", "IMG_0005.jpg", "IMG_0009.jpg"} {
			if !app.Exists("label:" + n) {
				t.Errorf("%s: no cell for %s", where, n)
			}
		}
		time.Sleep(400 * time.Millisecond) // the pictures fade in
		name, _, _ := strings.Cut(where, ",")
		shot := "clip-" + name
		app.Screenshot(shot)
		if out != "" {
			if err := os.MkdirAll(out, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(out, shot+".png"), app.CapturePNG(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	start := time.Now()
	app.Key("g")
	app.WaitFor("id:grid", 2*time.Second)
	check("grid, cold cache", start)
	app.Key("g")
	app.WaitForGone("id:grid", 2*time.Second)
	start = time.Now()
	app.Key("t")
	app.WaitFor("id:filmstrip", 2*time.Second)
	check("filmstrip, after the grid", start)
}

// TestGridScrollingWithClipsOnMac scrolls the grid of a folder of 2,000
// photos with 100 clips among them, copies of PICA_CLIPS's M4V and MTS:
// down through cells never shown (cold, each clip read with
// AVFoundation as it comes into view), and back up over the same cells
// with every clip's thumbnail on disk (warm). Each holds the display's frame
// rate. It skips with -short; its measurements go to PICA_CLIP_PERF_OUT.
// With PICA_EVIDENCE_DIR it records a cold scroll down
// (clip-grid-scroll.mp4) in place of timing it.
func TestGridScrollingWithClipsOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("scrolls a real window: -target macos")
	}
	if testing.Short() {
		t.Skip("a speed measurement")
	}
	src := os.Getenv("PICA_CLIPS")
	if src == "" {
		t.Skip("set PICA_CLIPS to a folder ./scripts/gen-clips.sh wrote")
	}
	var clips [][]byte
	for _, n := range []string{"IMG_0010.m4v", "IMG_0011.MTS"} {
		b, err := os.ReadFile(filepath.Join(src, n))
		if err != nil {
			t.Fatal(err)
		}
		clips = append(clips, b)
	}
	dir := filepath.Join(t.TempDir(), "Trip")
	writeImportPhotos(t, dir, 2000, 20)
	for k := range 100 {
		name := fmt.Sprintf("DSC%05d.m4v", 20*k+10)
		if k%2 == 1 {
			name = fmt.Sprintf("DSC%05d.MTS", 20*k+10)
		}
		if err := os.WriteFile(filepath.Join(dir, name), clips[k%2], 0o644); err != nil {
			t.Fatal(err)
		}
	}
	useTempThumbs(t)
	var v *viewer
	onViewerCreated = func(nv *viewer) { v = nv }
	launchPath = filepath.Join(dir, "DSC00001.JPG")
	t.Cleanup(func() { onViewerCreated, launchPath = nil, "" })
	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800), nsgotest.Measure())
	shown(t, app, "DSC00001.JPG")
	app.WaitUntil(5*time.Second, func() bool {
		return onEngine(v, func() int {
			if f := v.folder.GetUntracked(); f != nil {
				return f.Len()
			}
			return 0
		}) == 2100
	})
	app.Key("g")
	app.WaitFor("id:grid", 2*time.Second)
	until(t, 10*time.Second, "the first clip's frame", func() bool { return cellPicture(app, "DSC00010.m4v") })

	scroll := func(pass string, by core.Points) {
		t.Helper()
		sampler := newFrameSampler(v.cx)
		sampler.start(nil)
		for range 4 {
			app.Scroll("id:grid-list", by)
		}
		res := sampler.stop()
		clipReport(t, "grid of 2,000 photos and 100 clips, %s: fps=%.1f/%.0fHz frames=%d p50=%.2f p95=%.2f p99=%.2f max=%.2fms dropped=%.1f%% hitch=%.1fms/s",
			pass, res.EffectiveFPS, res.RefreshHz, res.Frames, res.IntervalP50Ms, res.IntervalP95Ms, res.IntervalP99Ms,
			res.IntervalMaxMs, res.DroppedFramePct, res.HitchMsPerSec)
		if res.EffectiveFPS < 0.9*res.RefreshHz {
			t.Errorf("%s: scrolled at %.1f frames a second, want the display's %.0f", pass, res.EffectiveFPS, res.RefreshHz)
		}
	}
	if out := os.Getenv("PICA_EVIDENCE_DIR"); out != "" {
		// Recorded instead of timed: each capture holds the window up.
		rec := newPreviewRecorder(t, app)
		rec.frame(800 * time.Millisecond)
		for range 24 {
			app.Scroll("id:grid-list", 500)
			rec.frame(120 * time.Millisecond)
			time.Sleep(60 * time.Millisecond)
			rec.frame(500 * time.Millisecond)
		}
		if !rec.encodeMP4(filepath.Join(out, "clip-grid-scroll.mp4")) {
			t.Error("no ffmpeg to encode clip-grid-scroll.mp4: ./scripts/test-vm.sh setup")
		}
		return
	}
	scroll("cold, down", 6000)
	// Warm: every clip's thumbnail on disk, as on a later visit, and the
	// photos' already decoded once.
	cache := defaultThumbCache()
	for k := range 100 {
		name := fmt.Sprintf("DSC%05d.m4v", 20*k+10)
		if k%2 == 1 {
			name = fmt.Sprintf("DSC%05d.MTS", 20*k+10)
		}
		if _, err := cache.Clip(filepath.Join(dir, name), false); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	time.Sleep(time.Second)
	scroll("warm, up", -6000)
}
