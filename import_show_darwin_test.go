package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/fakecard"
)

// TestShowAfterImportingClipsOnMac imports from a fake card in a real
// window three ways and follows Show to the newest clip, which plays: a
// card of 24 photos over 3 days, 2 RAW+JPEG pairs and a clip, its clip
// with the photos (Show Photos and Videos) and in a Videos folder of its
// own (Show Videos beside Show Photos); and a card holding only a clip
// (Show Videos). With PICA_EVIDENCE_DIR it records each, from the card
// going in to the clip playing (show-<case>.mp4).
func TestShowAfterImportingClipsOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("mounts a disk image in a real window: -target macos")
	}
	for _, c := range []struct {
		name      string
		card      []string
		videos    bool   // a Videos folder of their own
		show      string // the Show pressed
		shows     []string
		result    string
		newestDay string
	}{
		{"together", []string{"-c", "24", "-d", "3", "-r", "2", "-v"}, false, "import-show-both",
			[]string{"Show Photos and Videos"}, "24 photos and 1 video imported", "2026-12-07"},
		{"videos-folder", []string{"-c", "24", "-d", "3", "-r", "2", "-v"}, true, "import-show-videos",
			[]string{"Show Videos", "Show Photos"}, "24 photos and 1 video imported", "2026-12-07"},
		{"clips-only", []string{"-c", "0", "-v"}, false, "import-show-videos",
			[]string{"Show Videos"}, "1 video imported", "2026-12-05"},
	} {
		t.Run(c.name, func(t *testing.T) { showAfterImportOnMac(t, c.card, c.videos, c.show, c.shows, c.result, c.newestDay) })
	}
}

func showAfterImportOnMac(t *testing.T, card []string, ownVideos bool, show string, shows []string, result, newestDay string) {
	img := fakeCardImage(t, card...)
	useTempThumbs(t)
	root := t.TempDir()
	photos, videos := filepath.Join(root, "Photos"), filepath.Join(root, "Videos")
	for _, dir := range []string{photos, videos} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	storage := map[string]string{
		"sidebar.shown":            persistedJSON(t, true),
		"import.photoDestinations": persistedJSON(t, []string{photos}),
		"import.eject":             persistedJSON(t, false),
	}
	if ownVideos {
		storage["import.videoDestination"] = persistedJSON(t, videos)
	}
	var v *viewer
	onViewerCreated = func(nv *viewer) { v = nv }
	t.Cleanup(func() { onViewerCreated = nil })
	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800), nsgotest.Storage(storage), nsgotest.Measure())
	app.WaitFor("id:sidebar-places", 5*time.Second)

	out := os.Getenv("PICA_EVIDENCE_DIR")
	var rec *previewRecorder
	var imp *nsgotest.Surface
	if out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		mi, err := png.DecodeConfig(bytes.NewReader(app.CapturePNG()))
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
	}
	frame := func(hold time.Duration) {
		if rec != nil {
			rec.frame(hold)
		}
	}

	// The card goes in; its row's Import opens it.
	mnt := fakecard.Attach(t, img)
	name := filepath.Base(mnt)
	app.WaitFor("id:sidebar-device:"+name, 10*time.Second)
	frame(900 * time.Millisecond)
	app.Press("id:sidebar-import:" + name)
	imp = app.Surface("title:Import")
	imp.WaitFor("id:import-day >> nth=0", 15*time.Second)
	imp.WaitUntil(10*time.Second, func() bool {
		return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled
	})
	time.Sleep(500 * time.Millisecond) // thumbnails
	frame(1500 * time.Millisecond)

	// It imports; the result offers a Show for each place it went.
	imp.Press("id:import-start")
	imp.WaitFor("id:import-result", 60*time.Second)
	if got := textOf(imp, "id:import-result"); !strings.HasPrefix(got, result+" · ") {
		t.Fatalf("the result says %q", got)
	}
	var got []string
	for _, id := range []string{"import-show-videos", "import-show-photos", "import-show-both"} {
		if imp.Exists("id:" + id) {
			got = append(got, allText(imp.Find("id:"+id)))
		}
	}
	if strings.Join(got, ", ") != strings.Join(shows, ", ") {
		t.Fatalf("the result offers %q, want %q", got, shows)
	}
	frame(1800 * time.Millisecond)

	// Show opens the newest clip's day in the grid.
	imp.Press("id:" + show)
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 1 })
	imp = nil
	app.WaitFor("id:grid", 5*time.Second)
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:nav-folder").Text == newestDay })
	app.WaitFor("label:C0001.MP4", 5*time.Second)
	until(t, 10*time.Second, "the clip's thumbnail", func() bool { return cellPicture(app, "C0001.MP4") })
	dir := onEngine(v, v.dir.GetUntracked)
	wantRoot := photos
	if ownVideos {
		wantRoot = videos
	}
	if !strings.HasPrefix(dir, wantRoot+string(filepath.Separator)) {
		t.Fatalf("Show opened %s, not under %s", dir, wantRoot)
	}
	frame(1500 * time.Millisecond)

	// The clip opens from the grid and plays.
	loads := hearClipLoads(t)
	openAt := time.Now()
	app.Press("label:C0001.MP4")
	app.Key("enter")
	app.WaitForGone("id:grid", 5*time.Second)
	loads.wait(t, "C0001.MP4", openAt, 10*time.Second)
	app.WaitUntil(2*time.Second, func() bool {
		c := app.Query("id:clip:C0001.MP4")
		return len(c) == 1 && c[0].Style.Opacity == 1
	})
	frame(1000 * time.Millisecond)
	// Play, the pointer kept on the bar so its time shows moving.
	app.Hover("id:toolbar-play")
	app.Press("id:toolbar-play")
	until(t, 5*time.Second, "the clip to play", func() bool { return onEngine(v, v.clipIsPlaying) })
	until(t, 5*time.Second, "the clip's time to move", func() bool {
		return onEngine(v, func() time.Duration { return v.clipTime.GetUntracked().pos }) >= time.Second
	})
	for range 12 {
		frame(250 * time.Millisecond)
		time.Sleep(150 * time.Millisecond)
	}
	if rec != nil {
		rec.encodeMP4(filepath.Join(out, "show-"+filepath.Base(t.Name())+".mp4"))
	}
}

// TestImportRefreshesSidebarOnMac verifies in a real macOS window that
// importing new days under the currently browsed year folder immediately adds
// the new day folders to the sidebar—both before clicking Show Photos and
// after Show Photos switches into the newest imported day.
func TestImportRefreshesSidebarOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("mounts a disk image in a real window: -target macos")
	}
	img := fakeCardImage(t, "-c", "6", "-d", "2")
	useTempThumbs(t)
	root := t.TempDir()
	photos := filepath.Join(root, "Photos")
	existing := filepath.Join(photos, "2026", "2026-12-04")
	oldPhoto := filepath.Join(existing, "DSC00001.JPG")
	writeTestJPEG(t, oldPhoto)

	launchPath = oldPhoto
	t.Cleanup(func() { launchPath = "" })

	storage := map[string]string{
		"sidebar.shown":            persistedJSON(t, true),
		"import.photoDestinations": persistedJSON(t, []string{photos}),
		"import.eject":             persistedJSON(t, false),
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800), nsgotest.Storage(storage))
	app.WaitFor("id:sidebar-places", 5*time.Second)
	app.WaitFor("id:sidebar-dir:2026-12-04", 5*time.Second)

	mnt := fakecard.Attach(t, img)
	name := filepath.Base(mnt)
	app.WaitFor("id:sidebar-device:"+name, 10*time.Second)

	app.Press("id:sidebar-import:" + name)
	imp := app.Surface("title:Import")
	imp.WaitFor("id:import-day >> nth=0", 15*time.Second)
	imp.WaitUntil(10*time.Second, func() bool {
		return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled
	})

	imp.Press("id:import-start")
	imp.WaitFor("id:import-result", 60*time.Second)

	// New day folders appear in the main window's sidebar immediately after
	// import finishes, even before pressing Show Photos.
	app.WaitFor("id:sidebar-dir:2026-12-05", 5*time.Second)
	app.WaitFor("id:sidebar-dir:2026-12-06", 5*time.Second)

	imp.Press("id:import-show-photos")
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 1 })
	app.WaitFor("id:grid", 5*time.Second)
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:nav-folder").Text == "2026-12-06" })
	app.WaitFor("id:sidebar-dir:2026-12-04", 5*time.Second)
	app.WaitFor("id:sidebar-dir:2026-12-05", 5*time.Second)
	app.WaitFor("id:sidebar-dir:2026-12-06", 5*time.Second)
	if out := os.Getenv("PICA_EVIDENCE_DIR"); out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		time.Sleep(500 * time.Millisecond)
		app.Settle()
		writePreviewPNG(t, out, "import-sidebar-after.png", app.CapturePNG())
	}
}
