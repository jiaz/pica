//go:build darwin

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/rawmaster"
	"github.com/jiaz/pica/internal/rendercache"
)

// TestProfileBrowserEvidenceOnMac records, in a real window, choosing the
// first RAW photo's camera profile in the sidebar: the Profile control
// closed (profiles-closed.png), its list open once its thumbnails are in
// (profiles-open.png), and the pointer moving down five profiles, the last
// one chosen and the list closed (profiles.mp4). It reaches the control by
// its test IDs only, so it records the same steps on a build with the
// Profile dropdown. It runs as TestRawMasterEvidenceOnMac does.
func TestProfileBrowserEvidenceOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("records a real window: -target macos")
	}
	out := os.Getenv("PICA_EVIDENCE_DIR")
	samples := os.Getenv("PICA_RAW_SAMPLES")
	if samples == "" && out != "" {
		samples = filepath.Join(filepath.Dir(out), filepath.Base(rawSamples))
	}
	entries, _ := os.ReadDir(samples)
	var files []string
	for _, e := range entries {
		if !e.IsDir() && rawengine.IsRAW(e.Name()) {
			files = append(files, filepath.Join(samples, e.Name()))
		}
	}
	slices.Sort(files)
	if out == "" || len(files) == 0 {
		t.Skip("set PICA_EVIDENCE_DIR and put a RAW file in " + rawSamples + " (or PICA_RAW_SAMPLES)")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	origEngine := newRawEngine
	newRawEngine = func() rawengine.Engine {
		return rawmaster.New(rawengine.NewNative(), rendercache.New(cache, 0), rawmaster.DefaultEnv)
	}
	launchPath = files[0]
	t.Cleanup(func() { newRawEngine, launchPath = origEngine, "" })

	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800))
	photo := "id:photo:" + filepath.Base(files[0])
	app.WaitUntil(60*time.Second, func() bool {
		return app.Exists(photo) && app.Find(photo).Image.Source.Pixels != nil
	})
	time.Sleep(3 * time.Second) // looking at the photo: its neighbours develop

	// rows names the profiles listed: the browser's rows, or the dropdown's
	// items.
	rows := func() []string {
		var names []string
		for _, role := range []string{"role:button", "role:menuitem", "role:menuitemcheckbox"} {
			for _, b := range app.Query(role) {
				if name, ok := strings.CutPrefix(b.Props.TestID, "profile:"); ok {
					names = append(names, name)
				}
			}
		}
		return names
	}
	// P opens the sidebar on the photo's profiles; Escape closes them.
	app.Key("p")
	app.WaitUntil(10*time.Second, func() bool { return len(rows()) > 0 })
	app.Key("escape")
	app.WaitUntil(5*time.Second, func() bool { return len(rows()) == 0 })
	chosen := app.Find("id:basic-profile-value").Text
	time.Sleep(500 * time.Millisecond)
	app.Settle()
	if err := os.WriteFile(filepath.Join(out, "profiles-closed.png"), app.CapturePNG(), 0o644); err != nil {
		t.Fatal(err)
	}

	field := "id:basic-profile-field"
	if !app.Exists(field) {
		field = "id:basic-profile-dropdown"
	}
	app.Press(field)
	app.WaitUntil(10*time.Second, func() bool { return len(rows()) > 0 })
	time.Sleep(2 * time.Second) // the thumbnails come in
	app.Settle()
	if err := os.WriteFile(filepath.Join(out, "profiles-open.png"), app.CapturePNG(), 0o644); err != nil {
		t.Fatal(err)
	}

	// The sweep moves down every other row after the chosen one, so that it
	// crosses more than one look.
	names := rows()
	var sweep []string
	for i := max(0, slices.Index(names, chosen)) + 1; i < len(names) && len(sweep) < 5; i += 2 {
		sweep = append(sweep, names[i])
	}
	if len(sweep) == 0 {
		t.Fatalf("no profile after %q in %q", chosen, names)
	}
	rec := newPreviewRecorder(t, app)
	rec.frame(700 * time.Millisecond)
	for _, name := range sweep {
		app.Hover("id:profile:" + name)
		rec.burst(8, 40*time.Millisecond)
		rec.frame(400 * time.Millisecond)
	}
	app.Press("id:profile:" + sweep[len(sweep)-1])
	rec.burst(25, 40*time.Millisecond)
	rec.frame(700 * time.Millisecond)
	if app.Exists("id:profile-browser-back") {
		app.Press("id:profile-browser-back")
	} else if len(rows()) > 0 {
		app.Key("escape")
	}
	rec.burst(10, 40*time.Millisecond)
	rec.frame(time.Second)
	rec.encodeMP4(filepath.Join(out, "profiles.mp4"))
}
