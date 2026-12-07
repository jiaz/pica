//go:build darwin

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/fakecard"
	"github.com/jiaz/pica/internal/importer"
)

// TestImportFailuresOnMac imports a card in a real window with what keeps
// an import from starting and files that fail: a Photos folder on a share
// that isn't connected; then, in a window of its own, less room than the
// ticked items need until the clip is unticked; two photos that can't be
// read, the Failed chip listing them with no eject; and Try Again copying
// just those two, the card then ejected. Every photo ends in the Photos
// folder, byte for byte. It skips where disk images can't be built or
// attached. With PICA_EVIDENCE_DIR set, each file pauses a moment after it
// is copied, and it saves the window with each banner
// (import-not-connected.png, import-no-room.png), with files failed
// (import-failed.png) and after Try Again (import-tried-again.png), and a
// recording from the card going in to the card ejected
// (import-failures.mp4).
func TestImportFailuresOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("mounts a disk image in a real window: -target macos")
	}
	img := fakeCardImage(t, "-c", "8", "-d", "2", "-r", "1", "-v")
	useTempThumbs(t)
	recordPlans(t)
	out := os.Getenv("PICA_EVIDENCE_DIR")
	root := t.TempDir()
	if out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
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
	mnt := fakecard.Attach(t, img)
	name := filepath.Base(mnt)
	onCard := cardFiles(t, mnt)

	// A share that isn't mounted: Import stays off, so nothing is written
	// to it.
	t.Run("not connected", func(t *testing.T) {
		share := "/Volumes/Pica Share " + time.Now().Format("150405.000")
		app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800), nsgotest.Storage(map[string]string{
			"sidebar.shown":            persistedJSON(t, true),
			"import.photoDestinations": persistedJSON(t, []string{share + "/Photos"}),
			"import.videoDestination":  persistedJSON(t, videos),
		}))
		app.WaitFor("id:sidebar-places", 5*time.Second)
		app.Advance(volumeWatchDelay)
		app.WaitFor("id:sidebar-device:"+name, 10*time.Second)
		app.Press("id:sidebar-import:" + name)
		imp := app.Surface("title:Import")
		imp.WaitFor("id:import-banner", 15*time.Second)
		if got, want := textOf(imp, "id:import-banner-title"), "“"+filepath.Base(share)+"” is not connected"; got != want {
			t.Fatalf("the banner says %q, want %q", got, want)
		}
		imp.WaitUntil(15*time.Second, func() bool { return thumbsShown(imp, 8) })
		if !imp.Find("id:import-start").Props.Disabled {
			t.Fatal("Import is on with the Photos folder's share not connected")
		}
		if out != "" {
			imp.Settle()
			writePreviewPNG(t, out, "import-not-connected.png", imp.CapturePNG())
		}
	})

	// Room for the photos and half the clip, until the test lets go.
	clip := int64(0)
	if st, err := os.Stat(filepath.Join(mnt, "PRIVATE", "M4ROOT", "CLIP", "C0001.MP4")); err == nil {
		clip = st.Size()
	} else {
		t.Fatal(err)
	}
	var photoBytes int64
	_ = filepath.WalkDir(filepath.Join(mnt, "DCIM"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				photoBytes += info.Size()
			}
		}
		return nil
	})
	var tight atomic.Bool
	tight.Store(true)
	prevFree := importFreeBytes
	importFreeBytes = func(root string) (int64, error) {
		n, err := prevFree(root)
		if err != nil || !tight.Load() {
			return n, err
		}
		return photoBytes + clip/2, nil
	}
	t.Cleanup(func() { importFreeBytes = prevFree })

	// The first import can't read two photos; with evidence, each file
	// pauses a moment after it is copied.
	var runs atomic.Int32
	prevRun := importRun
	importRun = func(ctx context.Context, files []importer.PlannedFile, opts importer.RunOptions, progress func(importer.RunProgress)) (importer.RunResult, error) {
		moved := map[string]importer.PlannedFile{}
		if runs.Add(1) == 1 {
			var items []int
			for _, f := range files {
				if !slices.Contains(items, f.ItemIndex) {
					items = append(items, f.ItemIndex)
				}
			}
			files = slices.Clone(files)
			for i, f := range files {
				if f.ItemIndex == items[1] || f.ItemIndex == items[4] {
					gone := f
					gone.File.Path += ".gone"
					moved[gone.File.Path] = f
					files[i] = gone
				}
			}
		}
		res, err := prevRun(ctx, files, opts, func(p importer.RunProgress) {
			if f, ok := moved[p.File.File.Path]; ok {
				p.File, p.Source = f, f.File.Path
				var pe *fs.PathError
				if errors.As(p.Err, &pe) && pe.Path == f.File.Path+".gone" {
					p.Err = &fs.PathError{Op: pe.Op, Path: f.File.Path, Err: pe.Err}
				}
			}
			progress(p)
			if out != "" && p.Event == importer.EventFileFinished {
				time.Sleep(250 * time.Millisecond)
			}
		})
		for i, f := range res.Failed {
			if orig, ok := moved[f.File.File.Path]; ok {
				res.Failed[i].File = orig
			}
		}
		return res, err
	}
	t.Cleanup(func() { importRun = prevRun })

	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800), nsgotest.Storage(map[string]string{
		"sidebar.shown":            persistedJSON(t, true),
		"import.photoDestinations": persistedJSON(t, []string{photos}),
		"import.videoDestination":  persistedJSON(t, videos),
	}))
	app.WaitFor("id:sidebar-places", 5*time.Second)
	app.Advance(volumeWatchDelay)
	app.WaitFor("id:sidebar-device:"+name, 10*time.Second)

	var rec *previewRecorder
	var imp *nsgotest.Surface
	impOpen := false
	if out != "" {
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
		rec.frame(1200 * time.Millisecond)
	}
	frame := func(hold time.Duration) {
		if rec != nil {
			app.Settle()
			rec.frame(hold)
		}
	}
	picture := func(file string) {
		frame(1500 * time.Millisecond)
		if out != "" {
			writePreviewPNG(t, out, file, imp.CapturePNG())
		}
	}

	// Everything ticked needs more room than there is.
	app.Press("id:sidebar-import:" + name)
	imp = app.Surface("title:Import")
	impOpen = true
	imp.WaitFor("id:import-banner", 15*time.Second)
	imp.WaitUntil(15*time.Second, func() bool { return thumbsShown(imp, 8) })
	if got := textOf(imp, "id:import-banner-title"); !strings.HasSuffix(got, " ticked, "+importSize(photoBytes+clip/2)+" free") {
		t.Fatalf("the banner says %q", got)
	}
	if !imp.Find("id:import-start").Props.Disabled {
		t.Fatal("Import is on with too little room")
	}
	picture("import-no-room.png")

	// Without the clip, it fits.
	imp.Press("label:Import C0001.MP4")
	imp.WaitForGone("id:import-banner", 5*time.Second)
	imp.WaitUntil(5*time.Second, func() bool { return !imp.Find("id:import-start").Props.Disabled })
	tight.Store(false)
	frame(1500 * time.Millisecond)

	// The window's clock is the test's: with evidence, it follows the real
	// one while the import runs, for the speed and how long it took.
	last := time.Now()
	following := func(until func() bool) {
		t.Helper()
		for deadline := time.Now().Add(60 * time.Second); !until(); {
			if time.Now().After(deadline) {
				t.Fatalf("the import didn't get there in 60 s: %q", textOf(imp, "id:import-run-count"))
			}
			if rec != nil {
				frame(120 * time.Millisecond)
			} else {
				imp.Settle()
			}
			now := time.Now()
			app.FastForward(now.Sub(last))
			last = now
		}
	}

	// Two photos fail: the Failed chip lists them, Try Again offers to copy
	// them, and the card stays in.
	imp.Press("id:import-start")
	following(func() bool { return imp.Exists("id:import-try-again") })
	result := func() string { return textOf(imp, "id:import-result") }
	if got := result(); !strings.Contains(got, " failed, still on the card") {
		t.Fatalf("the result says %q", got)
	}
	if !imp.Find("id:import-failed").Props.Checked {
		t.Fatal("the Failed chip isn't chosen")
	}
	if got := tileNames(imp); len(got) != 2 {
		t.Fatalf("Failed lists %q", got)
	}
	imp.WaitUntil(5*time.Second, func() bool { return !imp.Find("id:import-try-again").Props.Disabled })
	if !app.Exists("id:sidebar-device:" + name) {
		t.Fatal("the card was ejected with files failed")
	}
	picture("import-failed.png")

	// Hovering a failed tile's mark says why it failed.
	imp.Hover("id:import-run-why >> nth=0")
	app.Advance(600 * time.Millisecond)
	imp.WaitFor("text:It's no longer where it was read.", 5*time.Second)
	picture("import-failed-why.png")
	imp.Hover("id:import-filter-bar")

	// Try Again copies just those two, and the card is ejected.
	imp.Press("id:import-try-again")
	following(func() bool { return imp.Exists("id:import-show-photos") })
	if got := result(); !strings.HasPrefix(got, "2 photos imported · ") {
		t.Fatalf("the result says %q", got)
	}
	app.WaitForGone("id:sidebar-device:"+name, 15*time.Second)
	imp.WaitUntil(5*time.Second, func() bool { return strings.HasSuffix(result(), " · card ejected") })
	if imp.Exists("id:import-failed") {
		t.Fatal("the Failed chip stays with nothing failed")
	}
	picture("import-tried-again.png")
	if rec != nil {
		rec.encodeMP4(filepath.Join(out, "import-failures.mp4"))
	}

	// Every photo is in Photos, byte for byte; the clip stayed on the card.
	copies := 0
	err := filepath.WalkDir(photos, func(path string, d fs.DirEntry, err error) error {
		if err != nil || strings.HasPrefix(d.Name(), ".") || !d.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if want, ok := onCard[d.Name()]; !ok || sha256.Sum256(data) != want {
			t.Errorf("%s isn't a copy of the card's %s", path, d.Name())
		}
		copies++
		delete(onCard, d.Name())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for n := range onCard {
		if strings.HasPrefix(n, "DSC") {
			t.Errorf("%s wasn't imported", n)
		}
	}
	if entries, _ := os.ReadDir(videos); len(entries) != 0 {
		t.Errorf("the unticked clip was imported: %v", entries)
	}
	if copies == 0 {
		t.Fatal("no photos imported")
	}
}
