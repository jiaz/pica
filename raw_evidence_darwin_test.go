//go:build darwin

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

// TestProfileSwitchEvidenceOnMac records, in a real window, a camera profile
// picked in the Profile menu, open for a second first: as before the photo
// was held ready (switch-before.mp4) and with that (switch-after.mp4), each
// frame shown for as long as it stayed on screen, with the time from the
// pick to the developed frame in switch-times.txt. Before, the photo keeps
// its old look for the half second its RAW takes to open and decode again.
// It runs as TestRawMasterEvidenceOnMac does.
func TestProfileSwitchEvidenceOnMac(t *testing.T) {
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
	if out == "" || len(files) < 3 {
		t.Skip("set PICA_EVIDENCE_DIR and put three or more RAW files in " + rawSamples + " (or PICA_RAW_SAMPLES)")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var picked string
	var pickedAt, shownAt time.Time
	var vRef *viewer
	origEngine := newRawEngine
	onViewerCreated = func(v *viewer) { vRef = v }
	onRawFrameInfo = func(p string, _ bool, profile string) {
		mu.Lock()
		if p == files[0] && profile == picked && shownAt.IsZero() {
			shownAt = time.Now()
		}
		mu.Unlock()
	}
	t.Cleanup(func() { onRawFrameInfo, onViewerCreated, newRawEngine, launchPath = nil, nil, origEngine, "" })

	var times strings.Builder
	for _, mode := range []string{"before", "after"} {
		t.Run(mode, func(t *testing.T) {
			cache := t.TempDir()
			newRawEngine = func() rawengine.Engine {
				if mode == "before" {
					return unreadied{rawmaster.New(plainEngine{rawengine.NewNative()}, rendercache.New(cache, 0), rawmaster.DefaultEnv)}
				}
				return rawmaster.New(rawengine.NewNative(), rendercache.New(cache, 0), rawmaster.DefaultEnv)
			}
			mu.Lock()
			picked, pickedAt, shownAt = "", time.Time{}, time.Time{}
			mu.Unlock()
			launchPath = files[0]
			app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800))
			id := "id:photo:" + filepath.Base(files[0])
			app.WaitUntil(60*time.Second, func() bool {
				return app.Exists(id) && app.Find(id).Image.Source.Pixels != nil
			})
			time.Sleep(4 * time.Second) // looking at the photo: its neighbours develop
			app.Settle()

			app.Key("p")
			name := ""
			app.WaitUntil(10*time.Second, func() bool {
				for _, n := range []string{"Monochrome-ish", "Acros-ish", "Adobe Monochrome", "Velvia-ish"} {
					if app.Exists("id:profile:" + n) {
						name = n
						return true
					}
				}
				return false
			})
			time.Sleep(time.Second) // reading the menu
			rec := newPreviewRecorder(t, app)
			rec.frame(700 * time.Millisecond)
			v := vRef
			v.cx.Post(func() {
				mu.Lock()
				picked, pickedAt = name, time.Now()
				mu.Unlock()
				v.setRawProfile(name)
				v.rawStyleMenuOpen.Set(false) // as the menu does on a pick
			})
			// Every frame from the pick on, each for as long as it showed.
			start := time.Now()
			last := start
			for time.Since(start) < 1500*time.Millisecond {
				rec.frame(0)
				now := time.Now()
				rec.frames[len(rec.frames)-1].duration = now.Sub(last)
				last = now
			}
			rec.frame(time.Second)
			rec.encodeMP4(filepath.Join(out, "switch-"+mode+".mp4"))
			mu.Lock()
			defer mu.Unlock()
			if shownAt.IsZero() {
				t.Fatalf("%s never showed with %s", filepath.Base(files[0]), name)
			}
			fmt.Fprintf(&times, "%s\t%s\t%d ms from the pick to its developed frame\n", mode, name, shownAt.Sub(pickedAt).Milliseconds())
		})
	}
	if err := os.WriteFile(filepath.Join(out, "switch-times.txt"), []byte(times.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
