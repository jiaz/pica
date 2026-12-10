package main

import (
	"image"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/importer"
)

func TestImportShowsGoWhereTheImportWent(t *testing.T) {
	day := func(d int) importer.Day { return importer.DayOf(importDay(d, 0)) }
	photos := importNewest{"/P/2026-12-03", day(3)}
	videos := importNewest{"/V/2026-12-04", day(4)}
	older := importNewest{"/P/2026-12-01", day(1)}
	for _, c := range []struct {
		name           string
		photos, videos importNewest
		together       bool
		want           []importShow
	}{
		{"nothing", importNewest{}, importNewest{}, true, nil},
		{"photos alone", photos, importNewest{}, true, []importShow{{showPhotos, photos.dir}}},
		{"videos alone", importNewest{}, videos, true, []importShow{{showVideos, videos.dir}}},
		{"videos with the photos, a clip the newest", photos, videos, true, []importShow{{showBoth, videos.dir}}},
		{"videos with the photos, a photo the newest", photos, older, true, []importShow{{showBoth, photos.dir}}},
		{"videos in a folder of their own", photos, videos, false, []importShow{{showVideos, videos.dir}, {showPhotos, photos.dir}}},
	} {
		got := importOutcome{shown: importShows(c.photos, c.videos, c.together)}.shows()
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: shows %v, want %v", c.name, got, c.want)
		}
	}
}

// importToTheResult imports the card the app holds into the folders its
// storage names and returns the Import window at its result.
func importToTheResult(t *testing.T, app *nsgotest.App) *nsgotest.Surface {
	t.Helper()
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitUntil(time.Second, func() bool { return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled })
	imp.Press("id:import-start")
	imp.WaitFor("id:import-result", 5*time.Second)
	return imp
}

func TestShowOpensTheVideosFolderTheClipsWentTo(t *testing.T) {
	photos, videos := newDir(t, "Photos"), newDir(t, "Videos")
	storage := photosStorage(t, photos)
	storage["import.videoDestination"] = persistedJSON(t, videos)
	storage["import.eject"] = persistedJSON(t, false)
	app, f := startImport(t, storage)
	insertCard(t, app, f, importCard(t, app))
	imp := importToTheResult(t, app)
	if got := imp.Find("id:import-result").Text; !strings.HasPrefix(got, "5 photos and 1 video imported · ") {
		t.Fatalf("result says %q", got)
	}
	// A Show for each folder, Show Photos at the end.
	if got := allText(imp.Find("id:import-show-videos")); got != "Show Videos" {
		t.Fatalf("the first Show says %q", got)
	}
	if got := allText(imp.Find("id:import-show-photos")); got != "Show Photos" {
		t.Fatalf("the second Show says %q", got)
	}
	if imp.Exists("id:import-show-both") {
		t.Fatal("one Show for photos and videos in folders of their own")
	}
	if v, p := imp.Find("id:import-show-videos").Frame, imp.Find("id:import-show-photos").Frame; v.Origin.X >= p.Origin.X {
		t.Fatalf("Show Videos at %v, after Show Photos at %v", v.Origin.X, p.Origin.X)
	}
	imp.Press("id:import-show-videos")
	app.WaitFor("id:grid", time.Second)
	app.WaitFor("label:C0001.MP4", time.Second)
	if got := app.Find("id:nav-folder").Text; got != "2026-12-04" {
		t.Fatalf("Show Videos opened %q", got)
	}
	if got := app.Find("id:nav-position").Text; got != "1 video" {
		t.Fatalf("the grid counts %q", got)
	}
}

// clipCard builds a card named CLIPS holding only a clip, on December 4th,
// with the thumbnail its camera wrote.
func clipCard(t *testing.T) cardwatch.Volume {
	t.Helper()
	root := filepath.Join(t.TempDir(), "CLIPS")
	m4 := filepath.Join(root, "PRIVATE", "M4ROOT")
	clip := filepath.Join(m4, "CLIP", "C0001.MP4")
	writeBytes(t, clip, 2_500_000)
	stamp(t, clip, importDay(4, 0))
	writeTestJPEG(t, filepath.Join(m4, "THMBNL", "C0001T01.JPG"))
	return cardwatch.Volume{Path: root, Name: "CLIPS", FSType: "exfat", Local: true, Total: 64e9, Free: 32e9, Card: true}
}

func TestShowAfterACardOfClipsOnly(t *testing.T) {
	photos := newDir(t, "Photos")
	storage := photosStorage(t, photos)
	storage["import.eject"] = persistedJSON(t, false)
	app, f := startImport(t, storage)
	insertCard(t, app, f, clipCard(t))
	imp := importToTheResult(t, app)
	if got := imp.Find("id:import-result").Text; !strings.HasPrefix(got, "1 video imported · ") {
		t.Fatalf("result says %q", got)
	}
	if got := allText(imp.Find("id:import-show-videos")); got != "Show Videos" {
		t.Fatalf("the Show says %q", got)
	}
	if imp.Exists("id:import-show-photos") || imp.Exists("id:import-show-both") {
		t.Fatal("Show Photos after importing only a clip")
	}
	imp.Press("id:import-show-videos")
	app.WaitFor("id:grid", time.Second)
	app.WaitFor("label:C0001.MP4", time.Second)
	if got := app.Find("id:nav-folder").Text; got != "2026-12-04" {
		t.Fatalf("Show Videos opened %q", got)
	}
}

func TestThePillShowsBothFoldersTheImportWentTo(t *testing.T) {
	runs := holdRuns(t)
	photos, videos := newDir(t, "Photos"), newDir(t, "Videos")
	storage := photosStorage(t, photos)
	storage["import.videoDestination"] = persistedJSON(t, videos)
	storage["import.eject"] = persistedJSON(t, false)
	app, f := startImport(t, storage)
	insertCard(t, app, f, importCard(t, app))
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitUntil(time.Second, func() bool { return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled })
	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()
	closeImport(t, app, imp)
	r.copiedOnDisk(t, importCardFiles...)
	r.finish(nil)

	app.WaitFor("id:import-pill", time.Second)
	if app.Exists("id:import-pill-show") {
		t.Fatal("the pill has one Show for photos and videos in folders of their own")
	}
	for id, want := range map[string]string{"import-pill-show-videos": "Show Videos", "import-pill-show-photos": "Show Photos"} {
		if got := allText(app.Find("id:" + id)); got != want {
			t.Errorf("%s says %q, want %q", id, got, want)
		}
	}
	if got := app.Find("id:import-pill-show-videos").Props.Label; got != "Show the imported videos" {
		t.Errorf("Show Videos reads %q to accessibility", got)
	}
	app.Press("id:import-pill-show-videos")
	app.WaitForGone("id:import-pill", time.Second)
	app.WaitFor("id:grid", time.Second)
	app.WaitFor("label:C0001.MP4", time.Second)
	if got := app.Find("id:nav-folder").Text; got != "2026-12-04" {
		t.Fatalf("Show Videos opened %q", got)
	}
}

func TestImportRefreshesSidebarWhenShowingNewSibling(t *testing.T) {
	photos := newDir(t, "Photos")
	existing := filepath.Join(photos, "2026", "2026-11-30")
	storage := photosStorage(t, photos)
	storage["import.eject"] = persistedJSON(t, false)
	storage["sidebar.shown"] = persistedJSON(t, true)
	app, f := startImport(t, storage)
	p := writeTestPhoto(t, app, existing, "old.png", image.Pt(400, 300))
	app.DropFiles("id:stage", fileURL(p))
	shown(t, app, "old.png")
	app.WaitFor("id:sidebar-dir:2026-11-30", time.Second)

	insertCard(t, app, f, importCard(t, app))
	imp := importToTheResult(t, app)
	// Even before clicking Show, the newly imported sibling days appear.
	for _, day := range []string{"2026-12-01", "2026-12-03", "2026-12-04"} {
		app.WaitFor("id:sidebar-dir:"+day, 2*time.Second)
	}

	imp.Press("id:import-show-both")
	app.WaitFor("id:grid", 2*time.Second)
	app.WaitUntil(2*time.Second, func() bool { return app.Find("id:nav-folder").Text == "2026-12-04" })
	for _, day := range []string{"2026-11-30", "2026-12-01", "2026-12-03", "2026-12-04"} {
		app.WaitFor("id:sidebar-dir:"+day, 2*time.Second)
	}
}

func TestImportRefreshesSidebarForOpenParentAndSibling(t *testing.T) {
	t.Run("parent year folder", func(t *testing.T) {
		photos := newDir(t, "Photos")
		existing := filepath.Join(photos, "2026", "2026-11-30")
		storage := photosStorage(t, photos)
		storage["import.eject"] = persistedJSON(t, false)
		storage["sidebar.shown"] = persistedJSON(t, true)
		app, f := startImport(t, storage)
		p := writeTestPhoto(t, app, existing, "old.png", image.Pt(400, 300))
		app.DropFiles("id:stage", fileURL(p))
		shown(t, app, "old.png")
		app.WaitFor("id:sidebar-parent", time.Second)
		app.Press("id:sidebar-parent")
		app.WaitFor("id:sidebar-child:2026-11-30", time.Second)

		insertCard(t, app, f, importCard(t, app))
		imp := importToTheResult(t, app)
		imp.Press("id:import-done")
		for _, day := range []string{"2026-12-01", "2026-12-03", "2026-12-04"} {
			app.WaitFor("id:sidebar-child:"+day, 2*time.Second)
		}
	})

	t.Run("destination root gaining new year folder", func(t *testing.T) {
		photos := newDir(t, "Photos")
		storage := photosStorage(t, photos)
		storage["import.eject"] = persistedJSON(t, false)
		storage["sidebar.shown"] = persistedJSON(t, true)
		app, f := startImport(t, storage)
		p := writeTestPhoto(t, app, photos, "root.png", image.Pt(400, 300))
		app.DropFiles("id:stage", fileURL(p))
		shown(t, app, "root.png")
		app.WaitFor("id:sidebar-dir:Photos", time.Second)

		insertCard(t, app, f, importCard(t, app))
		imp := importToTheResult(t, app)
		imp.Press("id:import-done")
		app.WaitFor("id:sidebar-child:2026", 2*time.Second)
	})

	t.Run("sibling folder without clicking Show", func(t *testing.T) {
		photos := newDir(t, "Photos")
		existing := filepath.Join(photos, "2026", "2026-11-30")
		storage := photosStorage(t, photos)
		storage["import.eject"] = persistedJSON(t, false)
		storage["sidebar.shown"] = persistedJSON(t, true)
		app, f := startImport(t, storage)
		p := writeTestPhoto(t, app, existing, "old.png", image.Pt(400, 300))
		app.DropFiles("id:stage", fileURL(p))
		shown(t, app, "old.png")
		app.WaitFor("id:sidebar-dir:2026-11-30", time.Second)

		insertCard(t, app, f, importCard(t, app))
		imp := importToTheResult(t, app)
		imp.Press("id:import-done")
		for _, day := range []string{"2026-12-01", "2026-12-03", "2026-12-04"} {
			app.WaitFor("id:sidebar-dir:"+day, 2*time.Second)
		}
	})
}

func TestImportInvalidatesClosedSidebarAndSiblingStep(t *testing.T) {
	photos := newDir(t, "Photos")
	existing := filepath.Join(photos, "2026", "2026-11-30")
	storage := photosStorage(t, photos)
	storage["import.eject"] = persistedJSON(t, false)
	storage["sidebar.shown"] = persistedJSON(t, true)
	app, f := startImport(t, storage)
	p := writeTestPhoto(t, app, existing, "old.png", image.Pt(400, 300))
	app.DropFiles("id:stage", fileURL(p))
	shown(t, app, "old.png")
	app.WaitFor("id:sidebar-dir:2026-11-30", time.Second)

	insertCard(t, app, f, importCard(t, app))

	// Hide the sidebar after it has cached [2026-11-30], then import.
	app.Key("b")
	app.WaitForGone("id:sidebar", time.Second)

	imp := importToTheResult(t, app)
	imp.Press("id:import-done")

	// Stepping to the next sibling with the sidebar closed still sees the
	// newly imported 2026-12-01 folder instead of reusing stale siblings.
	app.Key("mod+alt+right")
	app.WaitUntil(2*time.Second, func() bool { return app.Find("id:nav-folder").Text == "2026-12-01" })

	// Reopening the sidebar shows every newly imported sibling folder.
	app.Key("b")
	for _, day := range []string{"2026-11-30", "2026-12-01", "2026-12-03", "2026-12-04"} {
		app.WaitFor("id:sidebar-dir:"+day, 2*time.Second)
	}
}
