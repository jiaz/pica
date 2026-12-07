//go:build darwin

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/rawmaster"
	"github.com/jiaz/pica/internal/rendercache"
)

// TestRawMasterSpeedOnRAWs times RAW photos in the viewer with cached
// masters, headless (no window), on real files: opening the first photo,
// browsing (a pause on each photo, so prefetching can work), and stepping
// continuously, each with an empty cache and again with a warm one. It runs
// when PICA_RAW_PERF lists at least 9 RAW files in order (separated as in
// PATH): a third for browsing, a third for a step every 300 ms and a third
// for a step every 100 ms, so each cold run reads files no other run has. It
// writes its report to PICA_RAW_PERF_OUT and finds the RAW engine at
// PICA_RAW_LIB.
func TestRawMasterSpeedOnRAWs(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless speed test")
	}
	files := filepath.SplitList(os.Getenv("PICA_RAW_PERF"))
	out := os.Getenv("PICA_RAW_PERF_OUT")
	if len(files) < 9 || out == "" {
		t.Skip("set PICA_RAW_PERF to 9 or more RAW files and PICA_RAW_PERF_OUT to a report path")
	}
	if err := rawengine.LoadError(); err != nil {
		t.Fatalf("RAW engine: %v", err)
	}
	report, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer report.Close()

	// Folders of links to the files, so the viewer steps through exactly them.
	folder := func(paths []string) []string {
		dir := t.TempDir()
		var links []string
		for i, p := range paths {
			l := filepath.Join(dir, fmt.Sprintf("%02d-%s", i, filepath.Base(p)))
			if err := os.Symlink(p, l); err != nil {
				t.Fatal(err)
			}
			links = append(links, l)
		}
		return links
	}
	third := len(files) / 3
	browse := folder(files[:third])
	rapid := map[time.Duration][]string{
		300 * time.Millisecond: folder(files[third : 2*third]),
		100 * time.Millisecond: folder(files[2*third:]),
	}
	cacheDir := t.TempDir()

	var mu sync.Mutex
	framed := map[string]time.Time{}
	onRawFrame = func(p string) {
		mu.Lock()
		if _, ok := framed[p]; !ok {
			framed[p] = time.Now()
		}
		mu.Unlock()
	}
	origEngine := newRawEngine
	newRawEngine = func() rawengine.Engine {
		return rawmaster.New(rawengine.NewNative(), rendercache.New(cacheDir, 0), rawmaster.DefaultEnv)
	}
	if os.Getenv("PICA_RAW_PERF_BASELINE") != "" {
		// Without masters, as before them, for comparison.
		newRawEngine = func() rawengine.Engine { return rawengine.NewNative() }
	}
	t.Cleanup(func() { onRawFrame, newRawEngine, launchPath = nil, origEngine, "" })

	frameAt := func(p string) (time.Time, bool) {
		mu.Lock()
		defer mu.Unlock()
		at, ok := framed[p]
		return at, ok
	}
	// since is how long after from p's first frame came (0 when it was
	// there already).
	since := func(p string, from time.Time) time.Duration {
		at, _ := frameAt(p)
		return max(0, at.Sub(from))
	}
	pump := func(app *nsgotest.App, d time.Duration) {
		until := time.Now().Add(d)
		app.WaitUntil(d+5*time.Second, func() bool { return time.Now().After(until) })
	}
	waitFrame := func(app *nsgotest.App, p string) {
		app.WaitUntil(30*time.Second, func() bool { _, ok := frameAt(p); return ok })
	}
	ms := func(d time.Duration) string { return fmt.Sprintf("%.0f", float64(d.Microseconds())/1000) }

	type result struct {
		session string
		times   []time.Duration
	}
	var results []result
	row := func(session, what, photo string, d time.Duration) {
		fmt.Fprintf(report, "%s\t%s\t%s\t%s\n", session, what, filepath.Base(photo), ms(d))
	}
	settled := func(t *testing.T, app *nsgotest.App, session string) {
		// Past the engine letting go of its renderer once idle (a second),
		// and Metal giving the GPU's memory back a second or two after that.
		pump(app, 4*time.Second)
		fmt.Fprintf(report, "%s\tmemory once settled (physical footprint)\t\t%.0f MB\n", session, footprint(t))
	}
	start := func(t *testing.T, paths []string) (*nsgotest.App, time.Duration) {
		mu.Lock()
		clear(framed)
		mu.Unlock()
		launchPath = paths[0]
		t0 := time.Now()
		app := nsgotest.Start(t, Root, nsgotest.Size(1512, 900), nsgotest.Environment(core.Environment{PixelRatio: 2}))
		waitFrame(app, paths[0])
		return app, since(paths[0], t0)
	}

	fmt.Fprintln(report, "session\tmeasure\tphoto\tms")
	// Browsing: a pause on each photo, as when looking at them.
	for _, warm := range []bool{false, true} {
		name := map[bool]string{false: "browse, empty cache", true: "browse, warm cache"}[warm]
		t.Run(name, func(t *testing.T) {
			app, first := start(t, browse)
			row(name, "first photo from launch", browse[0], first)
			var steps []time.Duration
			for _, p := range browse[1:] {
				pump(app, 1500*time.Millisecond)
				t0 := time.Now()
				app.Key("right")
				waitFrame(app, p)
				d := since(p, t0)
				steps = append(steps, d)
				row(name, "step after 1.5 s on the photo", p, d)
			}
			settled(t, app, name)
			results = append(results, result{name + ": step after 1.5 s", steps})
			results = append(results, result{name + ": first photo from launch", []time.Duration{first}})
		})
	}
	// Stepping on at once: the next photo as soon as this one shows.
	t.Run("step on at once, warm cache", func(t *testing.T) {
		name := "step on at once, warm cache"
		app, _ := start(t, browse)
		var steps []time.Duration
		for _, p := range browse[1:] {
			t0 := time.Now()
			app.Key("right")
			waitFrame(app, p)
			d := since(p, t0)
			steps = append(steps, d)
			row(name, "step as soon as the last showed", p, d)
		}
		results = append(results, result{name, steps})
	})
	// Stepping continuously: a step every interval, then waiting on the last.
	burst := func(name string, every time.Duration) {
		t.Run(name, func(t *testing.T) {
			paths := rapid[every]
			app, _ := start(t, paths)
			developed := 0
			var lastStep time.Time
			for _, p := range paths[1:] {
				lastStep = time.Now()
				app.Key("right")
				pump(app, every)
				if _, ok := frameAt(p); ok {
					developed++
				}
			}
			last := paths[len(paths)-1]
			waitFrame(app, last)
			d := since(last, lastStep)
			fmt.Fprintf(report, "%s\tdeveloped before the next step\t%d of %d\t\n", name, developed, len(paths)-1)
			row(name, "last photo after the last step", last, d)
			results = append(results, result{name + ": last photo after the last step", []time.Duration{d}})
			settled(t, app, name) // and let the last master finish storing
		})
	}
	for _, every := range []time.Duration{300 * time.Millisecond, 100 * time.Millisecond} {
		burst(fmt.Sprintf("a step every %v, empty cache", every), every)
	}
	// Develop every master of those folders, one photo at a time.
	for _, every := range []time.Duration{300 * time.Millisecond, 100 * time.Millisecond} {
		paths := rapid[every]
		t.Run(fmt.Sprintf("warming the cache for %v", every), func(t *testing.T) {
			app, _ := start(t, paths)
			for _, p := range paths[1:] {
				app.Key("right")
				waitFrame(app, p)
			}
			pump(app, 500*time.Millisecond)
		})
	}
	for _, every := range []time.Duration{300 * time.Millisecond, 100 * time.Millisecond} {
		burst(fmt.Sprintf("a step every %v, warm cache", every), every)
	}

	fmt.Fprintln(report, "\n# summary (ms): median, slowest")
	for _, r := range results {
		s := slices.Clone(r.times)
		slices.Sort(s)
		fmt.Fprintf(report, "# %s: %s, %s\n", r.session, ms(s[len(s)/2]), ms(s[len(s)-1]))
	}
	st := rendercache.New(cacheDir, 0).Stats()
	fmt.Fprintf(report, "# cache: %d masters, %d MB\n", st.Files, st.Bytes>>20)
}

// unreadied is a rawmaster.Engine that holds no photo ready, as before
// readiness: for comparison.
type unreadied struct{ e *rawmaster.Engine }

// plainEngine hides the native engine's Keep and Ready.
type plainEngine struct{ rawengine.Engine }

func (u unreadied) Available() bool { return u.e.Available() }
func (u unreadied) Warmup()         { u.e.Warmup() }
func (u unreadied) Evict(p string)  { u.e.Evict(p) }
func (u unreadied) Close()          { u.e.Close() }
func (u unreadied) Masters() bool   { return u.e.Masters() }
func (u unreadied) InvalidateEnv()  { u.e.InvalidateEnv() }
func (u unreadied) Render(ctx context.Context, req rawengine.Request) (rawengine.Frame, error) {
	return u.e.Render(ctx, req)
}
func (u unreadied) Probe(path, profile string, lens bool, align rawengine.LensAlignment) bool {
	return u.e.Probe(path, profile, lens, align)
}

// TestProfileSwitchSpeedOnRAWs times changing a RAW photo's camera profile
// and lens correction in the viewer, headless (no window), on real files:
// from the pick to the developed frame, with the photo held ready as the
// viewer does and again without, as before readiness. It runs when
// PICA_RAW_SWITCH lists at least 3 RAW files in order (separated as in PATH;
// the first is the photo changed, the others its neighbours), whose camera
// has 7 or more profiles. It writes its report to PICA_RAW_SWITCH_OUT and
// finds the RAW engine at PICA_RAW_LIB.
func TestProfileSwitchSpeedOnRAWs(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless speed test")
	}
	files := filepath.SplitList(os.Getenv("PICA_RAW_SWITCH"))
	out := os.Getenv("PICA_RAW_SWITCH_OUT")
	if len(files) < 3 || out == "" {
		t.Skip("set PICA_RAW_SWITCH to 3 or more RAW files and PICA_RAW_SWITCH_OUT to a report path")
	}
	if err := rawengine.LoadError(); err != nil {
		t.Fatalf("RAW engine: %v", err)
	}
	report, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer report.Close()

	type shown struct {
		profile string
		at      time.Time
	}
	var mu sync.Mutex
	var frames []shown
	var vRef *viewer
	origEngine := newRawEngine
	onViewerCreated = func(v *viewer) { vRef = v }
	t.Cleanup(func() { onRawFrameInfo, onViewerCreated, newRawEngine, launchPath = nil, nil, origEngine, "" })

	ms := func(d time.Duration) string { return fmt.Sprintf("%.0f", float64(d.Microseconds())/1000) }
	fmt.Fprintln(report, "engine\tmeasure\tms")
	summary := map[string][]string{}
	var measures []string

	for _, mode := range []string{"as before", "held ready"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			var links []string
			for i, p := range files {
				l := filepath.Join(dir, fmt.Sprintf("%02d-%s", i, filepath.Base(p)))
				if err := os.Symlink(p, l); err != nil {
					t.Fatal(err)
				}
				links = append(links, l)
			}
			photo := links[0]
			cacheDir := t.TempDir()
			newRawEngine = func() rawengine.Engine {
				if mode != "held ready" {
					return unreadied{rawmaster.New(plainEngine{rawengine.NewNative()}, rendercache.New(cacheDir, 0), rawmaster.DefaultEnv)}
				}
				return rawmaster.New(rawengine.NewNative(), rendercache.New(cacheDir, 0), rawmaster.DefaultEnv)
			}
			mu.Lock()
			frames = nil
			mu.Unlock()
			onRawFrameInfo = func(p string, _ bool, profile string) {
				if p != photo {
					return
				}
				mu.Lock()
				frames = append(frames, shown{profile, time.Now()})
				mu.Unlock()
			}
			count := func() int {
				mu.Lock()
				defer mu.Unlock()
				return len(frames)
			}
			launchPath = photo
			app := nsgotest.Start(t, Root, nsgotest.Size(1512, 900), nsgotest.Environment(core.Environment{PixelRatio: 2}))
			pump := func(d time.Duration) {
				until := time.Now().Add(d)
				app.WaitUntil(d+5*time.Second, func() bool { return time.Now().After(until) })
			}
			app.WaitUntil(30*time.Second, func() bool { return count() > 0 })
			v := vRef
			// Looking at the photo: its neighbours are developed meanwhile.
			pump(3 * time.Second)

			var names []string
			current := ""
			if rr, ok := v.rawFrames[photo]; ok {
				current = rr.profile
				for _, o := range rr.profiles {
					if o.Name != rr.profile {
						names = append(names, o.Name)
					}
				}
			}
			if len(names) < 6 {
				t.Skipf("%s has %d other profiles, want 6", filepath.Base(photo), len(names))
			}
			row := func(measure string, d time.Duration) {
				fmt.Fprintf(report, "%s\t%s\t%s\n", mode, measure, ms(d))
				if _, ok := summary[measure]; !ok {
					measures = append(measures, measure)
				}
				summary[measure] = append(summary[measure], ms(d))
			}
			// change times act, on the UI thread, until the frame it asks for.
			change := func(measure string, act func()) {
				n := count()
				var t0 time.Time
				v.cx.Post(func() {
					t0 = time.Now()
					act()
				})
				app.WaitUntil(30*time.Second, func() bool { return count() > n })
				mu.Lock()
				at := frames[n].at
				mu.Unlock()
				row(measure, at.Sub(t0))
			}
			// pick chooses name as the Photo menu does, the profile browser
			// open for a while first, as when reading it, and closed on the
			// pick.
			pick := func(measure, name string, open time.Duration) {
				if open > 0 {
					v.cx.Post(v.openProfileBrowser)
					pump(open)
				}
				change(measure, func() {
					v.setRawProfile(name)
					v.closeProfileBrowser()
				})
			}

			pick("first pick, the browser open for 1 s", names[0], time.Second)
			for i, name := range names[1:4] {
				pump(1500 * time.Millisecond)
				pick(fmt.Sprintf("pick %d, 1.5 s later, the browser open for 0.7 s", i+2), name, 700*time.Millisecond)
			}
			pump(1500 * time.Millisecond)
			pick("back to the first pick (its master cached)", names[0], 700*time.Millisecond)
			pump(1500 * time.Millisecond)
			pick("back to the photo's own profile, by its name", current, 700*time.Millisecond)
			pump(time.Second)
			fmt.Fprintf(report, "%s\tmemory 1 s after a pick (physical footprint)\t%.0f MB\n", mode, footprint(t))

			// Long enough that the photo is let go and its neighbours follow
			// the change, then a pick with no browser open first, as from the
			// menu bar.
			pump(8 * time.Second)
			pick("pick from the menu bar, 9.5 s later", names[4], 0)
			pump(1500 * time.Millisecond)
			pick("another from the menu bar, 1.5 s later", names[5], 0)
			pump(1500 * time.Millisecond)
			change("lens correction off, 1.5 s later", func() { v.setRawLensCorrection(false) })
			pump(1500 * time.Millisecond)
			change("lens correction on again, 1.5 s later", func() { v.setRawLensCorrection(true) })

			// Past the hold, the engine letting go of its renderer, and Metal
			// giving the GPU's memory back.
			pump(10 * time.Second)
			fmt.Fprintf(report, "%s\tmemory once settled (physical footprint)\t%.0f MB\n", mode, footprint(t))
		})
	}

	fmt.Fprintln(report, "\n# summary (ms): as before -> held ready, when both ran")
	for _, m := range measures {
		fmt.Fprintf(report, "# %s: %s\n", m, strings.Join(summary[m], " -> "))
	}
}
