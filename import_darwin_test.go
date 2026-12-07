//go:build darwin

package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/importer"
)

// importGradients are the colors of the pictures the Import window's
// tests put on a fake card.
var importGradients = [][2]color.RGBA{
	{{46, 84, 128, 255}, {214, 160, 96, 255}},
	{{52, 112, 86, 255}, {200, 196, 120, 255}},
	{{108, 64, 120, 255}, {232, 150, 110, 255}},
	{{150, 70, 80, 255}, {240, 200, 150, 255}},
	{{40, 100, 120, 255}, {150, 220, 200, 255}},
	{{90, 80, 140, 255}, {210, 170, 220, 255}},
	{{120, 110, 60, 255}, {230, 220, 160, 255}},
	{{60, 70, 90, 255}, {190, 200, 220, 255}},
}

// fakeCardImage builds a card image with scripts/fake-card.sh from
// generated pictures, with args before the image's path, and returns the
// image; the test skips where disk images can't be built.
func fakeCardImage(t *testing.T, args ...string) string {
	t.Helper()
	pics := t.TempDir()
	for i, c := range importGradients {
		writeGradientJPEG(t, filepath.Join(pics, fmt.Sprintf("%d.jpg", i+1)), c[0], c[1])
	}
	img := filepath.Join(t.TempDir(), "card.dmg")
	args = append(append([]string{"create", "-p", pics}, args...), img)
	if out, err := exec.Command(repoFile(t, "scripts/fake-card.sh"), args...).CombinedOutput(); err != nil {
		t.Skipf("cannot build a card image: %v\n%s", err, out)
	}
	return img
}

// attachFakeCard attaches img hidden from Finder and returns its mount
// point, detached when the test ends; the test skips where it can't be.
func attachFakeCard(t *testing.T, img string) string {
	t.Helper()
	script := repoFile(t, "scripts/fake-card.sh")
	attached, err := exec.Command(script, "attach", img).Output()
	mnt := strings.TrimSpace(string(attached))
	if err != nil || mnt == "" {
		t.Skipf("cannot attach a card image: %v", err)
	}
	t.Cleanup(func() {
		if _, err := os.Stat(mnt); err == nil {
			_ = exec.Command(script, "detach", img).Run()
		}
	})
	return mnt
}

// thumbsShown reports whether every tile image s has mounted, and at
// least min of them, has its thumbnail.
func thumbsShown(s *nsgotest.Surface, min int) bool {
	thumbs := s.Query("id:import-thumb")
	if len(thumbs) < min {
		return false
	}
	for _, v := range thumbs {
		if v.Image.Source.URI == "" && len(v.Image.Source.Data) == 0 {
			return false
		}
	}
	return true
}

// dayHeader is the header of the day titled title.
func dayHeader(t *testing.T, s *nsgotest.Surface, title string) *nsgotest.View {
	t.Helper()
	for _, v := range s.Query("id:import-day") {
		for _, c := range v.Children {
			if c.Props.TestID == "import-day-title" && c.Text == title {
				return v
			}
		}
	}
	t.Fatalf("no day titled %q", title)
	return nil
}

// scrollToTop scrolls a list back to its top. A test gesture on macOS
// moves each of its events by whole points, so a long one can stop a few
// points short of where it was aimed, the pinned day header then covering
// the top of the row under it.
func scrollToTop(s *nsgotest.Surface, sel string) {
	for range 5 {
		off := s.Find(sel).Offset.Y
		if off < 0.5 {
			return
		}
		s.Scroll(sel, -off)
		s.Settle()
	}
}

// padPNG draws a PNG frame centered on a dark canvas w by h pixels, so
// frames of windows of other sizes make one recording.
func padPNG(t *testing.T, frame []byte, w, h int) []byte {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(frame))
	if err != nil {
		t.Fatal(err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.RGBA{24, 24, 27, 255}), image.Point{}, draw.Src)
	b := img.Bounds()
	at := image.Pt((w-b.Dx())/2, (h-b.Dy())/2)
	draw.Draw(canvas, image.Rectangle{Min: at, Max: at.Add(b.Size())}, img, b.Min, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, canvas); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// TestImportWindowOnMac opens the Import window in a real window from a
// fake card's row: three days of photos, two of them RAW+JPEG pairs, and a
// clip with the thumbnail its camera wrote. It sees the thumbnails show,
// the first day's header stay pinned as its day scrolls under it, the
// highlight follow command-A in a real window, and Quick Look asked to
// open, and the days say where they land in the Photos folder chosen. It
// skips where this Mac can't attach disk images. With PICA_EVIDENCE_DIR set
// it saves the ready window (import-ready.png), the source popup open
// (import-popup.png), the Photos, Videos and Organize popups open
// (import-photos.png, import-videos.png, import-layout.png), the read in
// progress (import-reading.png), highlighted tiles
// (import-highlighted.png) and a recording of it all (import.mp4).
func TestImportWindowOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("mounts a disk image in a real window: -target macos")
	}
	img := fakeCardImage(t, "-c", "24", "-d", "3", "-r", "2", "-v")
	useTempThumbs(t)
	out := os.Getenv("PICA_EVIDENCE_DIR")
	storage := map[string]string{"sidebar.shown": persistedJSON(t, true)}
	// Where photos and videos go, chosen before: in the home folder for
	// the evidence, so the popups say where as a person would see it.
	root := t.TempDir()
	if out != "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		if root, err = os.MkdirTemp(filepath.Join(home, "Pictures"), "Pica evidence "); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(root) })
	}
	photos, archive, videos := filepath.Join(root, "Photos"), filepath.Join(root, "Archive", "Photos"), filepath.Join(root, "Videos")
	for _, dir := range []string{photos, archive, videos} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	storage["import.photoDestinations"] = persistedJSON(t, []string{photos, archive})
	storage["import.videoDestination"] = persistedJSON(t, videos)
	if out != "" {
		// Two folders chosen before, for the source popup.
		var folders []string
		for _, name := range []string{"Trips", "Family"} {
			dir := filepath.Join(root, name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			folders = append(folders, dir)
		}
		storage["import.sources"] = persistedJSON(t, folders)

		// Hold the read at a third, for its picture.
		prev := importScan
		importScan = func(ctx context.Context, root string, opts importer.ScanOptions, progress func(importer.ScanProgress)) ([]importer.Item, error) {
			var last importer.ScanProgress
			var mu sync.Mutex
			items, err := prev(ctx, root, opts, func(p importer.ScanProgress) {
				mu.Lock()
				last = p
				mu.Unlock()
			})
			progress(importer.ScanProgress{Done: last.Total / 3, Total: last.Total})
			select {
			case <-time.After(3 * time.Second):
			case <-ctx.Done():
			}
			progress(last)
			return items, err
		}
		t.Cleanup(func() { importScan = prev })
	}

	var looks []bool
	var lookMu sync.Mutex
	prevLook := quickLook
	quickLook = func(cx *core.Scope, paths []string, index int) bool {
		ok := prevLook(cx, paths, index)
		lookMu.Lock()
		looks = append(looks, ok)
		lookMu.Unlock()
		return ok
	}
	t.Cleanup(func() { quickLook = prevLook })
	asked := func() []bool {
		lookMu.Lock()
		defer lookMu.Unlock()
		return append([]bool(nil), looks...)
	}

	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800), nsgotest.Storage(storage))
	app.WaitFor("id:sidebar-places", 5*time.Second)
	app.Advance(volumeWatchDelay)
	mnt := attachFakeCard(t, img)
	name := filepath.Base(mnt)
	app.WaitFor("id:sidebar-device:"+name, 10*time.Second)

	var rec *previewRecorder
	var imp *nsgotest.Surface
	if out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		app.Settle()
		main := app.CapturePNG()
		mi, err := png.DecodeConfig(bytes.NewReader(main))
		if err != nil {
			t.Fatal(err)
		}
		rec = newPreviewRecorder(t, app)
		rec.capture = func() []byte {
			if imp != nil {
				return padPNG(t, imp.CapturePNG(), mi.Width, mi.Height)
			}
			return app.CapturePNG()
		}
		rec.frame(time.Second)
		app.Hover("id:sidebar-import:" + name)
		rec.frame(900 * time.Millisecond)
	}

	app.Press("id:sidebar-import:" + name)
	imp = app.Surface("title:Import")
	if out != "" {
		imp.WaitFor("id:import-reading-count", 5*time.Second)
		imp.WaitUntil(5*time.Second, func() bool { return strings.Contains(imp.Find("id:import-reading-count").Text, " of ") })
		// The bar animates to its value; the read is held for 3 s.
		time.Sleep(600 * time.Millisecond)
		imp.Settle()
		writePreviewPNG(t, out, "import-reading.png", imp.CapturePNG())
		rec.frame(1200 * time.Millisecond)
	}
	imp.WaitFor("id:import-day >> nth=0", 15*time.Second)

	// The thumbnails show, a pair's from its JPEG and the clip's from the
	// one its camera wrote.
	imp.WaitUntil(15*time.Second, func() bool { return thumbsShown(imp, 10) })
	if got := imp.Find("id:import-summary").Text; !strings.HasPrefix(got, "24 photos, 1 video · ") {
		t.Fatalf("bottom bar = %q, want 24 photos, 1 video · …", got)
	}
	if rec != nil {
		rec.burst(6, 60*time.Millisecond)
		rec.frame(1500 * time.Millisecond)
		writePreviewPNG(t, out, "import-ready.png", imp.CapturePNG())
		imp.Press("id:import-source")
		imp.WaitFor("id:import-source-choose", 2*time.Second)
		imp.Settle()
		writePreviewPNG(t, out, "import-popup.png", imp.CapturePNG())
		rec.frame(1500 * time.Millisecond)
		imp.Key("escape")
		imp.WaitForGone("id:import-source-choose", 2*time.Second)
		rec.frame(400 * time.Millisecond)
		for _, pop := range []struct{ id, last, file string }{
			{"import-photos", "import-photos-choose", "import-photos.png"},
			{"import-videos", "import-videos-choose", "import-videos.png"},
			{"import-layout", "import-layout:folder", "import-layout.png"},
		} {
			imp.Press("id:" + pop.id)
			imp.WaitFor("id:"+pop.last, 2*time.Second)
			imp.Settle()
			writePreviewPNG(t, out, pop.file, imp.CapturePNG())
			rec.frame(1200 * time.Millisecond)
			imp.Key("escape")
			imp.WaitForGone("id:"+pop.last, 2*time.Second)
			rec.frame(300 * time.Millisecond)
		}
	}

	// The days say where they land, and the room left shows.
	imp.WaitUntil(5*time.Second, func() bool {
		got := texts(imp, "id:import-day-target")
		return len(got) > 0 && got[0] == "→ 2026/2026-12-05"
	})
	imp.WaitFor("id:import-free", 5*time.Second)
	if out != "" {
		// By date, and back.
		for _, layout := range []string{importLayoutDate, importLayoutYearDate} {
			imp.Press("id:import-layout")
			imp.WaitFor("id:import-layout:"+layout, 2*time.Second)
			rec.frame(600 * time.Millisecond)
			imp.Press("id:import-layout:" + layout)
			imp.Settle()
			rec.frame(900 * time.Millisecond)
		}
	}

	// Scrolling into the first day keeps its header at the top.
	for range 3 {
		imp.Scroll("id:import-list", 80)
		if rec != nil {
			rec.frame(500 * time.Millisecond)
		}
	}
	imp.WaitUntil(2*time.Second, func() bool {
		return stickyShift(imp.Find("id:import-list"), dayHeader(t, imp, "Sat, Dec 5")) > 200
	})
	if rec != nil {
		// On across the days to the end.
		for range 2 {
			imp.Scroll("id:import-list", 100)
			rec.frame(600 * time.Millisecond)
		}
	}
	// And back to the top, where the first day's first row sits whole
	// under its header.
	scrollToTop(imp, "id:import-list")
	if rec != nil {
		rec.frame(800 * time.Millisecond)
	}

	// Highlighting, in a real window: a click, a range, and command-A
	// past the Edit menu's Select All.
	imp.Press("label:DSC00003.JPG")
	imp.PressWith("label:DSC00007.JPG", core.Modifiers{Shift: true})
	imp.WaitUntil(2*time.Second, func() bool { return imp.Find("id:import-highlighted").Text == "5 highlighted" })
	// The ring around a first-row tile shows whole, below the pinned header.
	list := imp.Find("id:import-list")
	if top, at := onScreen(list).Y+list.Offset.Y+importHeaderH, onScreen(imp.Find("label:DSC00003.JPG")).Y; at < top {
		t.Errorf("DSC00003.JPG's tile starts at %v, under the pinned header, which ends at %v", at, top)
	}
	if rec != nil {
		imp.Settle()
		rec.frame(1500 * time.Millisecond)
		writePreviewPNG(t, out, "import-highlighted.png", imp.CapturePNG())
	}
	imp.Key("mod+a")
	imp.WaitUntil(2*time.Second, func() bool { return imp.Find("id:import-highlighted").Text == "25 highlighted" })
	if rec != nil {
		rec.frame(1200 * time.Millisecond)
	}
	imp.Key("escape")
	imp.WaitForGone("id:import-highlighted", 2*time.Second)

	// Quick Look opens on the highlighted tile.
	imp.Press("label:DSC00003.JPG")
	imp.Key("mod+y")
	imp.WaitUntil(2*time.Second, func() bool { return len(asked()) == 1 })
	if !asked()[0] {
		t.Fatal("Quick Look did not open from command-Y")
	}
	if rec != nil {
		rec.frame(1500 * time.Millisecond)
		// The panel is a window of the system's, outside the window's
		// capture: the screen's, where this Mac lets the test take it.
		if err := exec.Command("screencapture", "-x", filepath.Join(out, "import-quicklook.png")).Run(); err != nil {
			t.Logf("no screen capture of Quick Look: %v", err)
		}
	}
	imp.DoublePress("label:DSC00004.JPG")
	imp.WaitUntil(2*time.Second, func() bool { return len(asked()) == 2 })
	if !asked()[1] {
		t.Fatal("Quick Look did not open from a double-click")
	}
	if rec != nil {
		rec.frame(1500 * time.Millisecond)
		rec.encodeMP4(filepath.Join(out, "import.mp4"))
	}
}

// reportImportSpeed logs a measurement, and adds it to the file
// PICA_IMPORT_PERF_OUT names, since a run on a target shows no logs of
// tests that pass.
func reportImportSpeed(t *testing.T, format string, args ...any) {
	t.Helper()
	line := fmt.Sprintf(format, args...)
	t.Log(line)
	if out := os.Getenv("PICA_IMPORT_PERF_OUT"); out != "" {
		f, err := os.OpenFile(out, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		fmt.Fprintf(f, "%s: %s\n", t.Name(), line)
	}
}

// writeImportPhotos writes n small JPEGs named DSC00001.JPG on into dir,
// dated over days days from December 1st, 2026, a minute apart.
func writeImportPhotos(t *testing.T, dir string, n, days int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var pics [][]byte
	for _, c := range importGradients {
		img := image.NewRGBA(image.Rect(0, 0, 480, 320))
		for y := range 320 {
			for x := range 480 {
				f := float64(x+y) / 800
				img.SetRGBA(x, y, color.RGBA{
					R: uint8(float64(c[0].R)*(1-f) + float64(c[1].R)*f),
					G: uint8(float64(c[0].G)*(1-f) + float64(c[1].G)*f),
					B: uint8(float64(c[0].B)*(1-f) + float64(c[1].B)*f),
					A: 255,
				})
			}
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
			t.Fatal(err)
		}
		pics = append(pics, buf.Bytes())
	}
	for i := range n {
		p := filepath.Join(dir, fmt.Sprintf("DSC%05d.JPG", i+1))
		if err := os.WriteFile(p, pics[i%len(pics)], 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 12, 1+i*days/n, 9, 0, 0, 0, time.Local).Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

// TestImportPickingOnMac picks what to import from a fake card in a real
// window, four of its first day's photos already in the Photos folder:
// unticking a day by its box, ticking and unticking a highlighted range by
// a tile's box and by Space, and turning a kind off, the bottom bar's
// count following each; All listing the four greyed; and, once all of it
// is in the folder, the browser saying so. It skips where this Mac can't
// attach disk images. With PICA_EVIDENCE_DIR set it saves the window as it
// opens (import-pick.png), All (import-pick-all.png), nothing new
// (import-pick-nothing-new.png) and a recording (import-pick.mp4).
func TestImportPickingOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("mounts a disk image in a real window: -target macos")
	}
	img := fakeCardImage(t, "-c", "24", "-d", "3", "-r", "2", "-v")
	useTempThumbs(t)
	plans := recordPlans(t)
	out := os.Getenv("PICA_EVIDENCE_DIR")
	root := t.TempDir()
	if out != "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		if root, err = os.MkdirTemp(filepath.Join(home, "Pictures"), "Pica evidence "); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(root) })
	}
	photos := filepath.Join(root, "Photos")
	storage := map[string]string{
		"sidebar.shown":            persistedJSON(t, true),
		"import.photoDestinations": persistedJSON(t, []string{photos}),
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800), nsgotest.Storage(storage))
	app.WaitFor("id:sidebar-places", 5*time.Second)
	app.Advance(volumeWatchDelay)
	mnt := attachFakeCard(t, img)
	name := filepath.Base(mnt)
	app.WaitFor("id:sidebar-device:"+name, 10*time.Second)

	// Four of the first day's photos are in the Photos folder already.
	copyFile := func(src, dst string) {
		t.Helper()
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	there := []string{"DSC00003.JPG", "DSC00004.JPG", "DSC00005.JPG", "DSC00006.JPG"}
	for _, f := range there {
		copyFile(filepath.Join(mnt, "DCIM", "100MSDCF", f), filepath.Join(photos, "2026", "2026-12-05", f))
	}

	var rec *previewRecorder
	var imp *nsgotest.Surface
	frame := func(hold time.Duration) {
		if rec != nil {
			imp.Settle()
			rec.frame(hold)
		}
	}
	if out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		rec = newPreviewRecorder(t, app)
		rec.capture = func() []byte { return imp.CapturePNG() }
	}
	app.Press("id:sidebar-import:" + name)
	imp = app.Surface("title:Import")
	imp.WaitFor("id:import-day >> nth=0", 15*time.Second)
	imp.WaitUntil(15*time.Second, func() bool { return thumbsShown(imp, 10) })
	summary := func(step, want string) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			imp.Settle()
			got := imp.Find("id:import-summary").Text
			if strings.HasPrefix(got, want) {
				return
			}
			if time.Now().After(deadline) {
				var days []string
				for i := range inReadingOrder(imp, "id:import-day") {
					days = append(days, dayBox(imp, i))
				}
				t.Fatalf("%s: bottom bar says %q, want %q…; days %q", step, got, want, days)
			}
		}
	}
	// New lists the rest, ticked.
	summary("at first", "20 photos, 1 video · ")
	if got := dayBox(imp, 0); got != "all 4 photos" {
		t.Fatalf("first day: %q, want all 4 photos", got)
	}
	frame(1500 * time.Millisecond)
	if out != "" {
		writePreviewPNG(t, out, "import-pick.png", imp.CapturePNG())
	}

	// Its box unticks the first day.
	pressDayBox(imp, 0)
	summary("first day unticked", "16 photos, 1 video · ")
	if got := dayBox(imp, 0); got != "none 0 of 4 photos" {
		t.Fatalf("first day unticked: %q", got)
	}
	frame(1200 * time.Millisecond)

	// A range highlighted, a tile's box ticks it all; Space unticks it and
	// ticks it again.
	imp.Press("label:DSC00001.ARW")
	imp.PressWith("label:DSC00007.JPG", core.Modifiers{Shift: true})
	imp.WaitUntil(2*time.Second, func() bool { return imp.Find("id:import-highlighted").Text == "3 highlighted" })
	frame(900 * time.Millisecond)
	imp.Press("label:Import DSC00002.ARW")
	summary("range ticked", "19 photos, 1 video · ")
	if got := dayBox(imp, 0); got != "some 3 of 4 photos" {
		t.Fatalf("range ticked: %q", got)
	}
	frame(1200 * time.Millisecond)
	imp.Key("space")
	summary("range unticked by Space", "16 photos, 1 video · ")
	frame(900 * time.Millisecond)
	imp.Key("space")
	summary("range ticked by Space", "19 photos, 1 video · ")
	frame(1200 * time.Millisecond)

	// Without JPEG, the pairs' RAWs and the clip are left.
	imp.Key("escape")
	imp.Press("id:import-kind:jpeg")
	summary("JPEG off", "2 photos, 1 video · ")
	frame(1500 * time.Millisecond)
	imp.Press("id:import-kind:jpeg")
	summary("JPEG on", "19 photos, 1 video · ")
	frame(900 * time.Millisecond)

	// All lists the four already there, greyed.
	imp.Press("id:import-status:all")
	imp.WaitUntil(2*time.Second, func() bool { return len(imp.Query("id:import-tile-imported")) == 4 })
	for _, f := range there {
		if box := imp.Find("label:Import " + f); !box.Props.Disabled || box.Props.Checked {
			t.Fatalf("%s under All: box checked %v, disabled %v; want greyed", f, box.Props.Checked, box.Props.Disabled)
		}
	}
	summary("All", "19 photos, 1 video · ")
	frame(1800 * time.Millisecond)
	if out != "" {
		writePreviewPNG(t, out, "import-pick-all.png", imp.CapturePNG())
	}

	// Everything in the folder, New says so.
	for _, it := range plans.last().planned {
		for _, f := range it.Files {
			if f.Status == importer.StatusNew && f.Target != "" {
				copyFile(f.File.Path, f.Target)
			}
		}
	}
	imp.Press("id:import-status:new")
	n := plans.count()
	for _, layout := range []string{importLayoutDate, importLayoutYearDate} {
		imp.Press("id:import-layout")
		imp.WaitFor("id:import-layout:"+layout, 2*time.Second)
		imp.Press("id:import-layout:" + layout)
	}
	imp.WaitUntil(5*time.Second, func() bool { return plans.count() >= n+2 })
	imp.WaitFor("id:import-nothing-new", 5*time.Second)
	summary("nothing new", "Nothing to import")
	frame(1800 * time.Millisecond)
	if out != "" {
		writePreviewPNG(t, out, "import-pick-nothing-new.png", imp.CapturePNG())
		rec.encodeMP4(filepath.Join(out, "import-pick.mp4"))
	}
}

// TestImportReadingSpeedOnMac times reading a fake card of 1,000 files
// (900 JPEGs, 100 of them with a RAW beside) from a press on its row to
// its days in the browser, and the read alone, against 3 s per 1,000
// files. It skips with -short.
func TestImportReadingSpeedOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("reads a disk image in a real window: -target macos")
	}
	if testing.Short() {
		t.Skip("a speed measurement")
	}
	img := fakeCardImage(t, "-c", "900", "-d", "9", "-r", "100", "-s", "600m")
	useTempThumbs(t)
	var scanMu sync.Mutex
	var scans []time.Duration
	var starts, ends []time.Time
	var files int
	prev := importScan
	importScan = func(ctx context.Context, root string, opts importer.ScanOptions, progress func(importer.ScanProgress)) ([]importer.Item, error) {
		start := time.Now()
		items, err := prev(ctx, root, opts, progress)
		scanMu.Lock()
		starts, ends = append(starts, start), append(ends, time.Now())
		scans = append(scans, time.Since(start))
		files = 0
		for _, it := range items {
			files += len(it.Files)
		}
		scanMu.Unlock()
		return items, err
	}
	t.Cleanup(func() { importScan = prev })

	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800),
		nsgotest.Storage(map[string]string{"sidebar.shown": persistedJSON(t, true)}))
	app.WaitFor("id:sidebar-places", 5*time.Second)
	app.Advance(volumeWatchDelay)
	mnt := attachFakeCard(t, img)
	name := filepath.Base(mnt)
	app.WaitFor("id:sidebar-device:"+name, 10*time.Second)

	var listedMu sync.Mutex
	var listed []time.Time
	onImportListed = func(int) {
		listedMu.Lock()
		listed = append(listed, time.Now())
		listedMu.Unlock()
	}
	t.Cleanup(func() { onImportListed = nil })
	listedAt := func(i int) time.Time {
		listedMu.Lock()
		defer listedMu.Unlock()
		return listed[i]
	}

	start := time.Now()
	app.Press("id:sidebar-import:" + name)
	imp := app.Surface("title:Import")
	imp.WaitFor("id:import-day >> nth=0", 30*time.Second)
	shownAt := listedAt(0)
	shown := shownAt.Sub(start)

	// Again, from the system's cache: Include subfolders off and on.
	imp.Press("id:import-subfolders")
	imp.WaitFor("id:import-message", 10*time.Second)
	againStart := time.Now()
	imp.Press("id:import-subfolders")
	imp.WaitFor("id:import-day >> nth=0", 30*time.Second)
	again := listedAt(1).Sub(againStart)

	scanMu.Lock()
	defer scanMu.Unlock()
	if files != 1000 || len(scans) != 3 {
		t.Fatalf("read %d files in %d reads, want 1,000 in 3", files, len(scans))
	}
	per := func(d time.Duration) float64 { return d.Seconds() * 1000 / float64(files) }
	ms := func(d time.Duration) time.Duration { return d.Round(time.Millisecond) }
	reportImportSpeed(t, "reading %d files: %v from the press to the browser (%.2f s per 1,000): the window and the read's start %v, the read %v, the browser after it %v; again %v (the read %v)",
		files, ms(shown), per(shown), ms(starts[0].Sub(start)), ms(scans[0]), ms(shownAt.Sub(ends[0])),
		ms(again), ms(scans[2]))
	if per(shown) > 3 {
		t.Errorf("reading took %.2f s per 1,000 files, want at most 3", per(shown))
	}
}

// TestImportScrollingOnMac scrolls the browser over 2,000 tiles in 20 days
// as their thumbnails come in, and samples its frames against the
// display's rate. It skips with -short.
func TestImportScrollingOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("scrolls a real window: -target macos")
	}
	if testing.Short() {
		t.Skip("a speed measurement")
	}
	dir := filepath.Join(t.TempDir(), "Trips")
	writeImportPhotos(t, dir, 2000, 20)
	useTempThumbs(t)
	var vRef *viewer
	onViewerCreated = func(v *viewer) { vRef = v }
	t.Cleanup(func() { onViewerCreated = nil })

	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800),
		nsgotest.Storage(map[string]string{"import.sources": persistedJSON(t, []string{dir})}))
	app.WaitUntil(5*time.Second, func() bool { return vRef != nil })
	app.Post(func() { vRef.openImport("") })
	imp := app.Surface("title:Import")
	imp.WaitFor("id:import-day >> nth=0", 30*time.Second)
	imp.WaitUntil(10*time.Second, func() bool { return thumbsShown(imp, 10) })
	if got := imp.Find("id:import-summary").Text; !strings.HasPrefix(got, "2,000 photos · ") {
		t.Fatalf("bottom bar = %q, want 2,000 photos", got)
	}
	var cx *core.Scope
	app.WaitUntil(2*time.Second, func() bool {
		if w := vRef.imp; w != nil {
			cx = w.cx
		}
		return cx != nil
	})

	sampler := newFrameSampler(cx)
	sampler.start(nil)
	for range 2 {
		imp.Scroll("id:import-list", 6000)
	}
	for range 2 {
		imp.Scroll("id:import-list", -6000)
	}
	res := sampler.stop()
	reportImportSpeed(t, "scrolling 2,000 tiles: fps=%.1f/%.0fHz frames=%d p50=%.2f p95=%.2f p99=%.2f max=%.2fms dropped=%.1f%% hitch=%.1fms/s",
		res.EffectiveFPS, res.RefreshHz, res.Frames, res.IntervalP50Ms, res.IntervalP95Ms, res.IntervalP99Ms,
		res.IntervalMaxMs, res.DroppedFramePct, res.HitchMsPerSec)
	if res.EffectiveFPS < 0.9*res.RefreshHz {
		t.Errorf("scrolled at %.1f frames a second, want the display's %.0f", res.EffectiveFPS, res.RefreshHz)
	}
}

// TestImportPlanningSpeedOnMac times judging 2,000 photos read from a
// local folder against a local Photos folder that holds the first 1,000 of
// them already: the first plan after the read, a new layout whose folders
// don't exist, and back, from the choice to the plan landing. It skips
// with -short.
func TestImportPlanningSpeedOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("plans in a real window: -target macos")
	}
	if testing.Short() {
		t.Skip("a speed measurement")
	}
	root := t.TempDir()
	src, photos := filepath.Join(root, "Trips"), filepath.Join(root, "Photos")
	writeImportPhotos(t, src, 2000, 10)
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries[:1000] {
		from := filepath.Join(src, e.Name())
		st, err := os.Stat(from)
		if err != nil {
			t.Fatal(err)
		}
		day := importer.DayOf(st.ModTime())
		to := filepath.Join(photos, day.YearString(), day.String(), e.Name())
		data, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	useTempThumbs(t)
	prevHistory := importHistoryPath
	importHistoryPath = func(*core.Scope) string { return filepath.Join(root, importHistoryFile) }
	t.Cleanup(func() { importHistoryPath = prevHistory })

	type planned struct {
		took   time.Duration
		at     time.Time
		status map[importer.Status]int
	}
	var mu sync.Mutex
	var plans []planned
	prev := importPlan
	importPlan = func(ctx context.Context, items []importer.Item, dest importer.Destinations, layout importer.Layout, h *importer.History) ([]importer.PlannedItem, error) {
		start := time.Now()
		out, err := prev(ctx, items, dest, layout, h)
		p := planned{took: time.Since(start), status: map[importer.Status]int{}}
		for _, it := range out {
			p.status[it.Status()]++
		}
		mu.Lock()
		plans = append(plans, p)
		mu.Unlock()
		return out, err
	}
	t.Cleanup(func() { importPlan = prev })
	var landedMu sync.Mutex
	var landed []time.Time
	onImportPlanned = func(int) {
		landedMu.Lock()
		landed = append(landed, time.Now())
		landedMu.Unlock()
	}
	t.Cleanup(func() { onImportPlanned = nil })
	landings := func() int {
		landedMu.Lock()
		defer landedMu.Unlock()
		return len(landed)
	}
	var vRef *viewer
	onViewerCreated = func(v *viewer) { vRef = v }
	t.Cleanup(func() { onViewerCreated = nil })

	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800),
		nsgotest.Storage(map[string]string{
			"import.sources":           persistedJSON(t, []string{src}),
			"import.photoDestinations": persistedJSON(t, []string{photos}),
		}))
	app.WaitUntil(5*time.Second, func() bool { return vRef != nil })
	app.Post(func() { vRef.openImport("") })
	imp := app.Surface("title:Import")
	imp.WaitFor("id:import-day >> nth=0", 30*time.Second)
	app.WaitUntil(5*time.Second, func() bool { return landings() == 1 })

	choose := func(layout string) time.Duration {
		t.Helper()
		n := landings()
		imp.Press("id:import-layout")
		imp.WaitFor("id:import-layout:"+layout, 2*time.Second)
		start := time.Now()
		imp.Press("id:import-layout:" + layout)
		app.WaitUntil(10*time.Second, func() bool { return landings() > n })
		landedMu.Lock()
		defer landedMu.Unlock()
		return landed[len(landed)-1].Sub(start)
	}
	byDate := choose(importLayoutDate)
	back := choose(importLayoutYearDate)

	mu.Lock()
	defer mu.Unlock()
	if len(plans) != 3 {
		t.Fatalf("%d plans, want 3", len(plans))
	}
	first, last := plans[0], plans[2]
	if first.status[importer.StatusNew] != 1000 || first.status[importer.StatusAlreadyThere] != 1000 {
		t.Fatalf("first plan found %v, want 1,000 new and 1,000 already there", first.status)
	}
	if plans[1].status[importer.StatusNew] != 2000 || last.status[importer.StatusAlreadyThere] != 1000 {
		t.Fatalf("plans found %v by date and %v back, want 2,000 new and then 1,000 already there", plans[1].status, last.status)
	}
	ms := func(d time.Duration) time.Duration { return d.Round(time.Millisecond) }
	reportImportSpeed(t, "planning 2,000 photos against a local folder holding 1,000 of them: first %v; by date (no folders) %v, the plan %v; back by year and date %v, the plan %v",
		ms(first.took), ms(byDate), ms(plans[1].took), ms(back), ms(last.took))
	if back > time.Second {
		t.Errorf("planning again took %v, want at most 1 s", ms(back))
	}
}
