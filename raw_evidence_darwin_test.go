//go:build darwin

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/rawmaster"
	"github.com/jiaz/pica/internal/rendercache"
)

// rawSamples is where TestRawMasterEvidenceOnMac finds its RAW files: put
// three or more there, such as CC0 samples from raw.pixls.us.
const rawSamples = ".nsgo/raw-samples"

// TestRawMasterEvidenceOnMac records, in a real window, what cached masters
// change, as before them (frames straight from the engine) and with them:
// the first photo at fit (fit-before.png, fit-after.png), and, in a new
// session after every photo was developed once, a jump to the last photo
// (revisit-before.mp4, revisit-after.mp4): before, its camera preview shows,
// then its development; with masters, its master shows at once. It runs when
// PICA_EVIDENCE_DIR is set (./scripts/pr-evidence.sh capture --run) and
// rawSamples, or PICA_RAW_SAMPLES, holds RAW files.
func TestRawMasterEvidenceOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("records a real window: -target macos")
	}
	out := os.Getenv("PICA_EVIDENCE_DIR")
	// A -target macos test runs inside the app, not in the repository: find
	// the samples beside pr-evidence.sh's .nsgo/evidence-stage, or at
	// PICA_RAW_SAMPLES.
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
	if out == "" || len(files) < 3 {
		t.Skip("set PICA_EVIDENCE_DIR and put three or more RAW files in " + rawSamples + " (or PICA_RAW_SAMPLES)")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	developed := func(app *nsgotest.App, path string) func() bool {
		return func() bool {
			id := "id:photo:" + filepath.Base(path)
			return app.Exists(id) && app.Find(id).Image.Source.Pixels != nil
		}
	}
	session := func(t *testing.T, mode string, run func(app *nsgotest.App)) {
		cache := filepath.Join(os.TempDir(), "pica-evidence-masters")
		origEngine := newRawEngine
		newRawEngine = func() rawengine.Engine { return rawengine.NewNative() }
		if mode == "after" {
			newRawEngine = func() rawengine.Engine {
				return rawmaster.New(rawengine.NewNative(), rendercache.New(cache, 0), rawmaster.DefaultEnv)
			}
		}
		launchPath = files[0]
		t.Cleanup(func() { newRawEngine, launchPath = origEngine, "" })
		app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800))
		app.WaitUntil(60*time.Second, developed(app, files[0]))
		run(app)
	}
	_ = os.RemoveAll(filepath.Join(os.TempDir(), "pica-evidence-masters"))
	for _, mode := range []string{"before", "after"} {
		t.Run(mode+"/develop every photo", func(t *testing.T) {
			session(t, mode, func(app *nsgotest.App) {
				time.Sleep(time.Second)
				app.Settle()
				if err := os.WriteFile(filepath.Join(out, "fit-"+mode+".png"), app.CapturePNG(), 0o644); err != nil {
					t.Fatal(err)
				}
				for _, f := range files[1:] {
					app.Key("right")
					app.WaitUntil(60*time.Second, developed(app, f))
				}
				time.Sleep(time.Second) // masters finish storing
			})
		})
		t.Run(mode+"/jump to a photo seen before", func(t *testing.T) {
			session(t, mode, func(app *nsgotest.App) {
				time.Sleep(time.Second) // neighbors develop, the cache's environment is known
				app.Settle()
				rec := newPreviewRecorder(t, app)
				rec.frame(500 * time.Millisecond)
				app.Key("end")
				rec.burst(40, 25*time.Millisecond)
				app.WaitUntil(60*time.Second, developed(app, files[len(files)-1]))
				rec.frame(time.Second)
				rec.encodeMP4(filepath.Join(out, "revisit-"+mode+".mp4"))
			})
		})
	}
}
