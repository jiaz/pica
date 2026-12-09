//go:build darwin

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/fakecard"
	"github.com/jiaz/pica/internal/importer"
)

// cardFiles hashes every file under root but the system's dot files, by
// name.
func cardFiles(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	files := map[string][32]byte{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files[d.Name()] = sha256.Sum256(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// TestImportFromCardOnMac imports a card in a real window: it attaches a
// card image (scripts/fake-card.sh, hidden from Finder) of 12 photos over
// two days, two of them RAW+JPEG pairs, and a clip; opens it from the
// card's row; imports everything with Verify copies and Eject card when
// done on; and sees each copy in the Photos and Videos folders, byte for
// byte, the card ejected, and Show Photos open the newest day's folder in
// the grid. It skips where disk images can't be built or attached. With
// PICA_EVIDENCE_DIR set, each file pauses a moment after it is copied, so
// that the recording shows the import going, and it saves the window
// importing (import-run.png) and done (import-done.png), and a recording
// from the card going in to Show Photos (import-run.mp4).
func TestImportFromCardOnMac(t *testing.T) {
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

	// With evidence, the run waits a moment after each file, and after the
	// fifth item until the picture of it is taken.
	pictured := make(chan struct{})
	if out != "" {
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
				time.Sleep(300 * time.Millisecond)
				if left[p.File.ItemIndex]--; left[p.File.ItemIndex] == 0 {
					// Held, it goes on reporting where it is, as a run
					// does between a file's chunks.
					if items++; items == 5 {
						tick := time.NewTicker(100 * time.Millisecond)
						defer tick.Stop()
						p.Event = importer.EventFileProgress
						for held := true; held; {
							select {
							case <-pictured:
								held = false
							case <-ctx.Done():
								held = false
							case <-tick.C:
								progress(p)
							}
						}
					}
				}
			})
		}
		t.Cleanup(func() { importRun = prev })
	}

	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800), nsgotest.Storage(map[string]string{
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
		rec.frame(900 * time.Millisecond)
	}
	frame := func(hold time.Duration) {
		if rec != nil {
			app.Settle()
			rec.frame(hold)
		}
	}

	// The card goes in.
	mnt := fakecard.Attach(t, img)
	name := filepath.Base(mnt)
	onCard := cardFiles(t, mnt)
	app.WaitFor("id:sidebar-device:"+name, 10*time.Second)
	frame(1200 * time.Millisecond)

	// Its row's Import opens it, everything new ticked.
	app.Press("id:sidebar-import:" + name)
	imp = app.Surface("title:Import")
	impOpen = true
	imp.WaitFor("id:import-day >> nth=0", 15*time.Second)
	imp.WaitUntil(15*time.Second, func() bool { return thumbsShown(imp, 10) })
	imp.WaitUntil(5*time.Second, func() bool {
		return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled
	})
	if got := allText(imp.Find("id:import-start")); got != "Import 13 Items" {
		t.Fatalf("the Import button says %q", got)
	}
	if !imp.Find("id:import-verify").Props.Checked || !imp.Find("id:import-eject").Props.Checked {
		t.Fatal("Verify copies or Eject card when done is off")
	}
	frame(1500 * time.Millisecond)

	// The window's clock is the test's: with evidence, it follows the real
	// one while the import runs, for the speed and how long it took.
	last := time.Now()
	following := func(until func() bool) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); !until(); {
			if time.Now().After(deadline) {
				t.Fatalf("the import didn't get there in 30 s: %q, %q", textOf(imp, "id:import-run-count"), textOf(imp, "id:import-run-rate"))
			}
			frame(120 * time.Millisecond)
			now := time.Now()
			app.FastForward(now.Sub(last))
			last = now
		}
	}
	imp.Press("id:import-start")
	if out != "" {
		following(func() bool {
			return strings.HasPrefix(textOf(imp, "id:import-run-count"), "5 of 13 · ") && textOf(imp, "id:import-run-rate") != ""
		})
		frame(1200 * time.Millisecond)
		writePreviewPNG(t, out, "import-run.png", imp.CapturePNG())
		close(pictured)
		following(func() bool { return imp.Exists("id:import-result") })
	} else {
		close(pictured)
	}

	// Done, it says what it imported, verified, and ejects the card.
	imp.WaitFor("id:import-result", 60*time.Second)
	result := func() string { return textOf(imp, "id:import-result") }
	if got := result(); !strings.HasPrefix(got, "12 photos and 1 video imported · ") || !strings.Contains(got, " · every copy verified") {
		t.Fatalf("the result says %q", got)
	}
	app.WaitForGone("id:sidebar-device:"+name, 15*time.Second)
	app.WaitUntil(15*time.Second, func() bool {
		_, err := os.Stat(mnt)
		return os.IsNotExist(err)
	})
	imp.WaitUntil(5*time.Second, func() bool { return strings.HasSuffix(result(), " · card ejected") })
	frame(1800 * time.Millisecond)
	if out != "" {
		writePreviewPNG(t, out, "import-done.png", imp.CapturePNG())
	}

	// Every copy is the card's file, byte for byte, photos in Photos and
	// the clip in Videos.
	var days []string
	for _, dest := range []string{photos, videos} {
		err := filepath.WalkDir(dest, func(path string, d fs.DirEntry, err error) error {
			if err != nil || strings.HasPrefix(d.Name(), ".") || !d.Type().IsRegular() {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			want, ok := onCard[d.Name()]
			if !ok || sha256.Sum256(data) != want {
				t.Errorf("%s isn't a copy of the card's %s", path, d.Name())
			}
			// The clip and its sidecars are C0001's.
			if video := strings.HasPrefix(d.Name(), "C0001"); video != (dest == videos) {
				t.Errorf("%s is in the wrong folder", path)
			}
			if dest == photos {
				days = append(days, filepath.Base(filepath.Dir(path)))
			}
			delete(onCard, d.Name())
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for n := range onCard {
		if strings.HasPrefix(n, "DSC") || n == "C0001.MP4" {
			t.Errorf("%s wasn't imported", n)
		}
	}
	if len(days) == 0 {
		t.Fatal("no photos imported")
	}

	// The clip went to Videos: Show Videos and Show Photos. Show Photos
	// opens the photos' newest day in the grid and closes the window.
	newest := slices.Max(days)
	if got := allText(imp.Find("id:import-show-videos")); got != "Show Videos" {
		t.Fatalf("the first Show says %q", got)
	}
	imp.Press("id:import-show-photos")
	app.WaitUntil(5*time.Second, func() bool { return len(app.Surfaces()) == 1 })
	impOpen = false
	app.WaitFor("id:grid", 5*time.Second)
	app.WaitUntil(5*time.Second, func() bool { return app.Find("id:nav-folder").Text == newest })
	frame(1800 * time.Millisecond)
	if out != "" {
		writePreviewPNG(t, out, "import-show-photos.png", app.CapturePNG())
		rec.encodeMP4(filepath.Join(out, "import-run.mp4"))
	}
}
