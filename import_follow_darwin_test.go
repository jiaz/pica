//go:build darwin

package main

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/fakecard"
	"github.com/jiaz/pica/internal/importer"
)

// TestImportFollowedFromTheMainWindowOnMac imports a card with the Import
// window closed, in a real window: it attaches a card image
// (scripts/fake-card.sh, hidden from Finder) of 12 photos over two days
// and a clip, starts importing everything from the card's row, closes the
// window, and sees the row count the import with its ring, quitting ask
// first and Keep Importing carry on, the card ejected at the end, the
// stage pill say what was imported, and Show open the newest day's folder
// in the grid. The import waits for the test after its first item and its
// sixth. It skips where disk images can't be built or attached. With PICA_EVIDENCE_DIR set, it saves the main window while
// importing (follow-row.png), asking to quit (follow-quit.png, the
// screen's), with the pill (follow-pill.png) and after Show
// (follow-show.png), and a recording of it all (follow.mp4), each file
// pausing a moment once copied so the row is seen counting.
func TestImportFollowedFromTheMainWindowOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("mounts a disk image in a real window: -target macos")
	}
	img := fakeCardImage(t, "-c", "12", "-d", "2", "-r", "2", "-v")
	useTempThumbs(t)
	recordPlans(t)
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
	photos, videos := filepath.Join(root, "Photos"), filepath.Join(root, "Videos")
	for _, dir := range []string{photos, videos} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// The import waits after its first item and its sixth until the test
	// lets it go on; with evidence, each file a moment once copied.
	holds := map[int]chan struct{}{1: make(chan struct{}), 6: make(chan struct{})}
	reached := make(chan int, len(holds))
	prev := importRun
	importRun = func(ctx context.Context, files []importer.PlannedFile, opts importer.RunOptions, progress func(importer.RunProgress)) (importer.RunResult, error) {
		left := map[int]int{}
		for _, f := range files {
			left[f.ItemIndex]++
		}
		items := 0
		return prev(ctx, files, opts, func(p importer.RunProgress) {
			progress(p)
			if p.Event != importer.EventFileFinished {
				return
			}
			if out != "" {
				time.Sleep(350 * time.Millisecond)
			}
			if left[p.File.ItemIndex]--; left[p.File.ItemIndex] > 0 {
				return
			}
			items++
			if hold, ok := holds[items]; ok {
				reached <- items
				select {
				case <-hold:
				case <-ctx.Done():
				}
			}
		})
	}
	t.Cleanup(func() {
		importRun = prev
		for _, hold := range holds {
			select {
			case <-hold:
			default:
				close(hold)
			}
		}
	})

	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800), nsgotest.PendingAlerts(), nsgotest.Storage(map[string]string{
		"sidebar.shown":            persistedJSON(t, true),
		"import.photoDestinations": persistedJSON(t, []string{photos}),
		"import.videoDestination":  persistedJSON(t, videos),
	}))
	app.WaitFor("id:sidebar-places", 5*time.Second)
	app.Advance(volumeWatchDelay)

	var rec *previewRecorder
	var imp *nsgotest.Surface
	impOpen := false
	if out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		app.Settle()
		mi, err := png.DecodeConfig(bytes.NewReader(app.CapturePNG()))
		if err != nil {
			t.Fatal(err)
		}
		rec = newPreviewRecorder(t, app)
		rec.capture = func() []byte {
			if impOpen {
				return padPNG(t, imp.CapturePNG(), mi.Width, mi.Height)
			}
			return app.CapturePNG()
		}
	}
	frame := func(hold time.Duration) {
		if rec != nil {
			app.Settle()
			rec.frame(hold)
		}
	}

	// The card goes in; its row's Import opens it.
	mnt := fakecard.Attach(t, img)
	name := filepath.Base(mnt)
	app.WaitFor("id:sidebar-device:"+name, 10*time.Second)
	app.Press("id:sidebar-import:" + name)
	imp = app.Surface("title:Import")
	impOpen = true
	imp.WaitFor("id:import-day >> nth=0", 15*time.Second)
	imp.WaitUntil(15*time.Second, func() bool { return thumbsShown(imp, 10) })
	imp.WaitUntil(5*time.Second, func() bool {
		return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled
	})
	frame(1200 * time.Millisecond)

	// waitFor waits for the import to reach hold, recording as it goes.
	waitFor := func(hold int) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); ; {
			select {
			case n := <-reached:
				if n != hold {
					t.Fatalf("the import held after item %d, want %d", n, hold)
				}
				app.Settle()
				return
			default:
			}
			if time.Now().After(deadline) {
				t.Fatalf("the import didn't get to item %d in 30 s", hold)
			}
			frame(150 * time.Millisecond)
			app.Settle()
		}
	}

	// Importing, the window is closed.
	imp.Press("id:import-start")
	waitFor(1)
	imp.WaitFor("id:import-stop", 5*time.Second)
	frame(900 * time.Millisecond)
	imp.Close()
	impOpen = false
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 1 })

	// The row counts the import, with its ring, in place of Import and
	// Eject.
	count := "id:sidebar-import-count:" + name
	rowSays := func() string {
		if !app.Exists(count) {
			return ""
		}
		return app.Find(count).Text
	}
	app.WaitUntil(5*time.Second, func() bool { return rowSays() == "1 / 13" })
	if !app.Exists("id:sidebar-import-progress:"+name) || app.Exists("id:sidebar-eject:"+name) || app.Exists("id:sidebar-import:"+name) {
		t.Fatal("the row offers Import or Eject, or no ring, while importing")
	}
	frame(900 * time.Millisecond)
	close(holds[1])
	waitFor(6)
	app.WaitUntil(5*time.Second, func() bool { return rowSays() == "6 / 13" })
	frame(900 * time.Millisecond)
	if out != "" {
		writePreviewPNG(t, out, "follow-row.png", app.CapturePNG())
	}

	// Quitting asks; Keep Importing carries on.
	app.RequestQuit(false)
	app.WaitUntil(5*time.Second, func() bool { return len(app.Alerts()) == 1 })
	if a := app.Alerts()[0]; a.Title != "An import is running" || a.Message != "6 of 13 items are copied. Stopping keeps them; the rest stay on the card." {
		t.Fatalf("quitting asks %q: %q", a.Title, a.Message)
	}
	if out != "" {
		frontForCapture(t)
		time.Sleep(time.Second)
		// The question is a sheet of the system's, outside the window's
		// capture: the screen's, where this Mac lets the test take it.
		if err := exec.Command("screencapture", "-x", filepath.Join(out, "follow-quit.png")).Run(); err != nil {
			t.Logf("no screen capture of the question: %v", err)
		}
	}
	app.Answer(0)
	if app.Quits != 0 {
		t.Fatal("Keep Importing quit")
	}
	frame(600 * time.Millisecond)

	// It ends: the card is ejected, its row goes, and the pill says what
	// was imported.
	close(holds[6])
	for deadline := time.Now().Add(30 * time.Second); app.Exists("id:sidebar-device:" + name); {
		if time.Now().After(deadline) {
			t.Fatalf("the card is still in 30 s on: the row says %q", rowSays())
		}
		frame(150 * time.Millisecond)
		app.Settle()
	}
	app.WaitFor("id:import-pill", 15*time.Second)
	if got := app.Find("id:import-pill-text").Text; got != "Imported 12 photos and 1 video" {
		t.Fatalf("the pill says %q", got)
	}
	frame(1800 * time.Millisecond)
	if out != "" {
		writePreviewPNG(t, out, "follow-pill.png", app.CapturePNG())
	}

	// The clip went to Videos, so the pill has a Show for each folder;
	// Show Photos opens the photos' newest day in the grid.
	if got := allText(app.Find("id:import-pill-show-videos")); got != "Show Videos" {
		t.Fatalf("the pill's first Show says %q", got)
	}
	app.Press("id:import-pill-show-photos")
	app.WaitFor("id:grid", 5*time.Second)
	app.WaitForGone("id:import-pill", 5*time.Second)
	days, err := filepath.Glob(filepath.Join(photos, "*", "*"))
	if err != nil || len(days) == 0 {
		t.Fatalf("no day folders in Photos: %v", err)
	}
	newest := ""
	for _, d := range days {
		newest = max(newest, filepath.Base(d))
	}
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:nav-folder").Text == newest })
	frame(1800 * time.Millisecond)
	if out != "" {
		writePreviewPNG(t, out, "follow-show.png", app.CapturePNG())
		rec.encodeMP4(filepath.Join(out, "follow.mp4"))
	}
}

// frontForCapture makes the test app the active app, as a click on it
// would, before a screen capture of its question: macOS draws the question
// of an app that isn't active with every button grey, its default button
// (Return) too. A test app isn't made active on its own, and NSGo's
// activation request isn't honored for it; open on its bundle asks Launch
// Services, which is. It takes the focus from the app in front, so only
// evidence runs, in the VM, call it.
func frontForCapture(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	i := strings.Index(exe, ".app/")
	if err != nil || i < 0 {
		t.Logf("the test app runs from no bundle (%s, %v): its question is captured as it is", exe, err)
		return
	}
	if out, err := exec.Command("open", exe[:i+len(".app")]).CombinedOutput(); err != nil {
		t.Logf("cannot make the test app active: %v %s", err, out)
	}
}
