package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/importer"
)

// startCardImport starts the app with the card in and its Import window
// open and ready to import into photos; the card stays in after the
// import unless eject is on.
func startCardImport(t *testing.T, photos string, eject bool, opts ...nsgotest.Option) (*nsgotest.App, *fakeVolumes, cardwatch.Volume, *nsgotest.Surface) {
	t.Helper()
	storage := photosStorage(t, photos)
	storage["import.eject"] = persistedJSON(t, eject)
	app, f := startImport(t, storage, opts...)
	card := importCard(t, app)
	insertCard(t, app, f, card)
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitUntil(time.Second, func() bool { return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled })
	return app, f, card, imp
}

// closeImport closes the Import window as its close button does.
func closeImport(t *testing.T, app *nsgotest.App, imp *nsgotest.Surface) {
	t.Helper()
	imp.Close()
	app.WaitUntil(time.Second, func() bool { return len(app.Surfaces()) == 1 })
}

// copiedOnDisk copies the files named to their targets, as a real import
// leaves them, and reports them copied.
func (r *heldRun) copiedOnDisk(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		f := r.file(t, name)
		data, err := os.ReadFile(f.File.Path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(f.Target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.Target, data, 0o644); err != nil {
			t.Fatal(err)
		}
		r.copied(t, name)
	}
}

func TestImportFailedTileSaysWhy(t *testing.T) {
	runs := holdRuns(t)
	app, _, _, imp := startCardImport(t, newDir(t, "Photos"), false)
	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()
	r.failed(t, "DSC00001.png", &fs.PathError{Op: "read", Path: r.file(t, "DSC00001.png").File.Path, Err: syscall.EIO})
	r.failed(t, "DSC00002.png", importer.ErrVerifyMismatch)
	r.failed(t, "DSC00003.png", &fs.PathError{Op: "open", Path: r.file(t, "DSC00003.png").Target + ".part", Err: syscall.EACCES})
	r.failed(t, "DSC00004.png", &fs.PathError{Op: "open", Path: r.file(t, "DSC00004.png").File.Path, Err: syscall.ENOENT})
	r.failed(t, "C0001.MP4", errors.New("short write"))
	r.copied(t, "DSC00005.ARW")
	r.failed(t, "DSC00005.JPG", &fs.PathError{Op: "write", Path: r.file(t, "DSC00005.JPG").Target + ".part", Err: syscall.EIO})
	r.finish(nil)
	imp.WaitFor("id:import-try-again", time.Second)

	// Each failed tile says why, to assistive technology.
	want := map[string]string{
		"DSC00001.png": "Pica couldn't read it.",
		"DSC00002.png": "The copy didn't match the original when it was checked.",
		"DSC00003.png": "Pica isn't allowed to write to its folder.",
		"DSC00004.png": "It's no longer where it was read.",
		"DSC00005.ARW": "Pica couldn't write it to its folder.",
		"C0001.MP4":    "Pica couldn't copy it.",
	}
	tiles := inReadingOrder(imp, "id:import-tile")
	if len(tiles) != len(want) {
		t.Fatalf("Failed lists %d tiles, want %d", len(tiles), len(want))
	}
	for _, v := range tiles {
		if got := v.Props.Description; got != want[v.Props.Label] {
			t.Errorf("%s says %q, want %q", v.Props.Label, got, want[v.Props.Label])
		}
	}

	// Its mark says it on hover.
	imp.Hover("id:import-run-why >> nth=0")
	app.Advance(600 * time.Millisecond)
	imp.WaitFor("text:Pica couldn't read it.", time.Second)

	// A tile that didn't fail says nothing more.
	imp.Press("id:import-failed")
	imp.WaitUntil(time.Second, func() bool { return len(tileNames(imp)) == 6 })
	for _, v := range inReadingOrder(imp, "id:import-tile") {
		if v.Props.Label == "DSC00005.ARW" {
			continue
		}
		if got, ok := want[v.Props.Label]; ok && v.Props.Description != got {
			t.Errorf("%s says %q with every tile listed", v.Props.Label, v.Props.Description)
		}
	}
}

func TestCardRowFollowsAnImport(t *testing.T) {
	runs := holdRuns(t)
	photos := newDir(t, "Photos")
	app, f, card, imp := startCardImport(t, photos, true)
	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()

	// The card's row counts the import in place of Import and Eject.
	app.WaitFor("id:sidebar-import-count:UNTITLED", time.Second)
	if got := app.Find("id:sidebar-import-count:UNTITLED").Text; got != "0 / 6" {
		t.Fatalf("the row counts %q", got)
	}
	if got := app.Find("id:sidebar-import-progress:UNTITLED").Props.Label; got != "Importing 0 of 6" {
		t.Fatalf("the row's progress reads %q", got)
	}
	if app.Exists("id:sidebar-import:UNTITLED") || app.Exists("id:sidebar-eject:UNTITLED") {
		t.Fatal("the row offers Import or Eject while importing")
	}

	// With the window closed, the row goes on counting.
	closeImport(t, app, imp)
	r.copied(t, "DSC00001.png")
	r.failed(t, "DSC00002.png", errors.New("input/output error"))
	app.WaitUntil(time.Second, func() bool { return app.Find("id:sidebar-import-count:UNTITLED").Text == "2 / 6" })

	// The card can't be ejected from its context menu.
	app.RightClick("id:sidebar-device:UNTITLED")
	app.WaitFor("id:sidebar-ctx-eject", time.Second)
	if !app.Find("id:sidebar-ctx-eject").Props.Disabled {
		t.Fatal("Eject is on in the context menu while importing")
	}
	app.Key("escape")
	app.Settle()
	if got := f.ejects(); len(got) != 0 {
		t.Fatalf("ejected %q while importing", got)
	}

	// Clicking the row brings back the window, where the import is, and
	// doesn't browse the card.
	app.Press("id:sidebar-device:UNTITLED")
	imp = importWindowOf(t, app)
	imp.WaitFor("id:import-stop", time.Second)
	app.Settle()
	if app.Exists("id:nav-folder") {
		t.Fatal("clicking the row browsed the card while importing")
	}
	closeImport(t, app, imp)

	// It ends: the row goes back to Import and Eject.
	r.copied(t, "DSC00003.png", "DSC00004.png", "DSC00005.ARW", "DSC00005.JPG", "C0001.MP4")
	r.finish(nil)
	app.WaitFor("id:sidebar-eject:UNTITLED", time.Second)
	if app.Exists("id:sidebar-import-count:UNTITLED") {
		t.Fatal("the row still counts after the import")
	}
	app.Press("id:sidebar-device:UNTITLED")
	app.WaitFor("id:nav-folder", time.Second)
	_ = card
}

func TestCardRowGoesWithTheCardEjectedAfterTheImport(t *testing.T) {
	runs := holdRuns(t)
	photos := newDir(t, "Photos")
	app, f, card, imp := startCardImport(t, photos, true)
	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()
	closeImport(t, app, imp)
	app.WaitFor("id:sidebar-import-count:UNTITLED", time.Second)

	r.copiedOnDisk(t, importCardFiles...)
	r.finish(nil)
	app.WaitForGone("id:sidebar-device:UNTITLED", time.Second)
	if got := f.ejects(); !slices.Equal(got, []string{card.Path}) {
		t.Fatalf("ejected %q", got)
	}

	// The pill says what was imported; Show opens the newest day's folder
	// in the grid, as Show Photos and Videos does: the clip's.
	app.WaitFor("id:import-pill", time.Second)
	if got := app.Find("id:import-pill-text").Text; got != "Imported 5 photos and 1 video" {
		t.Fatalf("the pill says %q", got)
	}
	if app.Exists("id:import-pill-open") {
		t.Fatal("the pill offers the Import window for an import that ran through")
	}
	if got := app.Find("id:import-pill-show").Props.Label; got != "Show the imported photos and videos" {
		t.Fatalf("Show reads %q to accessibility", got)
	}
	app.Press("id:import-pill-show")
	app.WaitForGone("id:import-pill", time.Second)
	app.WaitFor("id:grid", time.Second)
	app.WaitFor("label:C0001.MP4", time.Second)
	if got := app.Find("id:nav-folder").Text; got != "2026-12-04" {
		t.Fatalf("Show opened %q", got)
	}

	// Its result went with it: the window starts over.
	app.ChooseMenu("File", "Import…")
	imp = importWindowOf(t, app)
	imp.Settle()
	if imp.Exists("id:import-result") {
		t.Fatal("the import's result shows after Show")
	}
}

func TestImportPillSaysHowItEnded(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(t *testing.T, r *heldRun)
		want string
	}{
		{"stopped", func(t *testing.T, r *heldRun) { r.finish(context.Canceled) }, "Stopped · 1 of 6 imported"},
		{"card pulled", func(t *testing.T, r *heldRun) { r.finish(importer.ErrSourceGone) }, "“UNTITLED” was disconnected · 1 of 6 imported"},
		{"full", func(t *testing.T, r *heldRun) { r.finish(importer.ErrNoSpace) }, "“Photos” is full · 1 of 6 imported"},
		{"failures", func(t *testing.T, r *heldRun) {
			r.failed(t, "DSC00002.png", errors.New("input/output error"))
			r.copied(t, "DSC00003.png", "DSC00004.png", "DSC00005.ARW", "DSC00005.JPG", "C0001.MP4")
			r.finish(nil)
		}, "5 of 6 imported · 1 failed, still on the card"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runs := holdRuns(t)
			app, _, _, imp := startCardImport(t, newDir(t, "Photos"), true)
			imp.Press("id:import-start")
			imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
			r := runs.last()
			r.copied(t, "DSC00001.png")
			closeImport(t, app, imp)
			tc.end(t, r)

			// The pill says it as the window does, and offers the window.
			app.WaitFor("id:import-pill", time.Second)
			if got := app.Find("id:import-pill-text").Text; got != tc.want {
				t.Fatalf("the pill says %q, want %q", got, tc.want)
			}
			if app.Exists("id:import-pill-show") {
				t.Fatal("the pill offers Show for an import that didn't run through")
			}
			app.Press("id:import-pill-open")
			app.WaitForGone("id:import-pill", time.Second)
			imp = importWindowOf(t, app)
			imp.WaitFor("id:import-result", time.Second)
			if got := imp.Find("id:import-result").Text; got != tc.want {
				t.Fatalf("the window says %q, the pill %q", got, tc.want)
			}
		})
	}

	t.Run("window open", func(t *testing.T) {
		runs := holdRuns(t)
		app, _, _, imp := startCardImport(t, newDir(t, "Photos"), false)
		imp.Press("id:import-start")
		imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
		r := runs.last()
		r.copied(t, importCardFiles...)
		r.finish(nil)
		imp.WaitFor("id:import-result", time.Second)
		app.Settle()
		if app.Exists("id:import-pill") {
			t.Fatal("the pill shows with the Import window open")
		}
	})

	t.Run("for 8 s", func(t *testing.T) {
		runs := holdRuns(t)
		app, _, _, imp := startCardImport(t, newDir(t, "Photos"), false)
		imp.Press("id:import-start")
		imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
		r := runs.last()
		closeImport(t, app, imp)
		r.copied(t, importCardFiles...)
		r.finish(nil)
		app.WaitFor("id:import-pill", time.Second)

		// Hovered, it stays; left, it goes.
		app.Hover("id:import-pill")
		app.Advance(cardPillDuration + time.Second)
		app.Settle()
		if app.Find("id:card-pill-wrap").Style.Opacity != 1 {
			t.Fatal("the pill hid while hovered")
		}
		app.HoverOut()
		app.Advance(cardPillDuration)
		app.Advance(toolbarFade.Duration)
		app.WaitForGone("id:import-pill", time.Second)

		// The window opened after keeps the import's result.
		app.ChooseMenu("File", "Import…")
		imp = importWindowOf(t, app)
		imp.WaitFor("id:import-result", time.Second)
	})

	t.Run("one pill at a time", func(t *testing.T) {
		runs := holdRuns(t)
		app, f, card, imp := startCardImport(t, newDir(t, "Photos"), false)
		imp.Press("id:import-start")
		imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
		r := runs.last()
		closeImport(t, app, imp)
		r.copied(t, importCardFiles...)
		r.finish(nil)
		app.WaitFor("id:import-pill", time.Second)

		// A card put in takes the stage pill's place.
		other := namedFakeCard(t, "CAM_B", "DCIM/100MSDCF/DSC00001.JPG")
		f.set(card, other)
		app.WaitFor("id:card-pill-name", time.Second)
		if app.Exists("id:import-pill") || app.Find("id:card-pill-name").Text != "CAM_B" {
			t.Fatal("two pills, or the card's isn't shown")
		}
	})
}

func TestQuitAsksWhileAnImportRuns(t *testing.T) {
	runs := holdRuns(t)
	app, _, _, imp := startCardImport(t, newDir(t, "Photos"), false, nsgotest.PendingAlerts())

	// With no import running, quitting doesn't ask.
	app.RequestQuit(false)
	if app.Quits != 1 || len(app.Alerts()) != 0 {
		t.Fatalf("quit %d times, asking %d", app.Quits, len(app.Alerts()))
	}

	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()
	r.copied(t, "DSC00001.png", "DSC00002.png")
	r.failed(t, "DSC00003.png", errors.New("input/output error"))
	app.WaitUntil(time.Second, func() bool { return app.Find("id:sidebar-import-count:UNTITLED").Text == "3 / 6" })

	// Quitting asks first.
	app.RequestQuit(false)
	alerts := app.Alerts()
	if len(alerts) != 1 {
		t.Fatalf("%d alerts quitting while importing", len(alerts))
	}
	a := alerts[0]
	if a.Title != "An import is running" || a.Message != "2 of 6 items are copied. Stopping keeps them; the rest stay on the card." {
		t.Fatalf("it asks %q: %q", a.Title, a.Message)
	}
	if len(a.Actions) != 2 || a.Actions[0].Label != "Keep Importing" || a.Actions[1].Label != "Stop and Quit" || !a.Cancelable {
		t.Fatalf("it offers %+v", a.Actions)
	}

	// Keep Importing, or Escape, carries on.
	app.Answer(0)
	app.Settle()
	if app.Quits != 1 || r.ctx.Err() != nil {
		t.Fatalf("Keep Importing quit (%d) or stopped the import (%v)", app.Quits, r.ctx.Err())
	}
	app.ChooseMenu("Pica", "Quit")
	if len(app.Alerts()) != 1 {
		t.Fatal("the Quit menu item doesn't ask")
	}
	app.Answer(-1)
	app.Settle()
	if app.Quits != 1 || r.ctx.Err() != nil {
		t.Fatal("Escape quit or stopped the import")
	}

	// Closing the last window asks too; Stop and Quit stops the import,
	// waits for it to end, and quits.
	closeImport(t, app, imp)
	app.CloseWindow()
	if len(app.Alerts()) != 1 {
		t.Fatal("closing the last window doesn't ask")
	}
	app.Answer(1)
	app.WaitUntil(time.Second, func() bool { return app.Quits == 2 })
	if r.ctx.Err() == nil {
		t.Fatal("Stop and Quit didn't stop the import")
	}
}

func TestQuitAsksAboutAFolderImport(t *testing.T) {
	runs := holdRuns(t)
	photos := newDir(t, "Photos")
	app, _ := startImport(t, photosStorage(t, photos), nsgotest.PendingAlerts())
	dir := importFolder(t, app, "Trips", 2)
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: dir}} }
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.Press("id:import-empty-choose")
	imp.WaitUntil(time.Second, func() bool { return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled })
	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	runs.last().copied(t, "Trips1.png")
	app.Settle()

	app.RequestQuit(false)
	if got := app.Alerts(); len(got) != 1 || !strings.HasSuffix(got[0].Message, "the rest stay in “Trips”.") || !strings.HasPrefix(got[0].Message, "1 of 2 items are copied.") {
		t.Fatalf("it asks %+v", got)
	}
	app.Answer(0)
}
