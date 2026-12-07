//go:build darwin

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/memtest"
	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/rawmaster"
	"github.com/jiaz/pica/internal/rendercache"
)

// countingEngine is a rawmaster.Engine that counts the requests it has at
// once: the one developing and those waiting behind it.
type countingEngine struct {
	*rawmaster.Engine
	mu         sync.Mutex
	now, most  int
	developed  int
	countingOn bool
	// took is how long each Develop of more than a thumbnail took.
	took []time.Duration
}

func (c *countingEngine) enter() func() {
	c.mu.Lock()
	c.now++
	if c.countingOn {
		c.most = max(c.most, c.now)
	}
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		c.now--
		c.mu.Unlock()
	}
}

// count starts counting the most requests at once, from 0.
func (c *countingEngine) count() {
	c.mu.Lock()
	c.countingOn, c.most = true, c.now
	c.mu.Unlock()
}

// mostWaiting is the most requests that waited behind the one developing
// since count.
func (c *countingEngine) mostWaiting() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return max(c.most-1, 0)
}

func (c *countingEngine) developments() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.developed
}

func (c *countingEngine) Render(ctx context.Context, req rawengine.Request) (rawengine.Frame, error) {
	defer c.enter()()
	return c.Engine.Render(ctx, req)
}

func (c *countingEngine) Develop(ctx context.Context, req rawengine.Request) (rawengine.Frame, error) {
	defer c.enter()()
	c.mu.Lock()
	c.developed++
	c.mu.Unlock()
	t0 := time.Now()
	frame, err := c.Engine.Develop(ctx, req)
	if err == nil && (req.MaxEdge == 0 || req.MaxEdge > 512) {
		c.mu.Lock()
		c.took = append(c.took, time.Since(t0))
		c.mu.Unlock()
	}
	return frame, err
}

// developTimes are how long the Develops of more than a thumbnail took, from
// the i-th.
func (c *countingEngine) developTimes(i int) []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.took[min(i, len(c.took)):])
}

func (c *countingEngine) StoreMaster(ctx context.Context, req rawengine.Request) error {
	defer c.enter()()
	return c.Engine.StoreMaster(ctx, req)
}

func (c *countingEngine) Prime(ctx context.Context, req rawengine.Request, keep time.Duration) error {
	defer c.enter()()
	return c.Engine.Prime(ctx, req, keep)
}

// TestProfileBrowserSpeedOnRAWs times the profile browser on a real RAW
// photo, headless (no window): opening it, a highlight's frame, going back to
// a frame shown a moment ago, choosing, all thumbnails, and a sweep across ten
// rows; and reads the process's memory before opening it, open with its
// thumbnails, after 20 highlights, and once closed and the photo let go. It
// runs when
// PICA_RAW_BROWSE lists a RAW file (and, separated as in PATH, its
// neighbours), whose camera has 21 or more profiles. It writes its report to
// PICA_RAW_BROWSE_OUT and finds the RAW engine at PICA_RAW_LIB.
func TestProfileBrowserSpeedOnRAWs(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless speed test")
	}
	files := filepath.SplitList(os.Getenv("PICA_RAW_BROWSE"))
	out := os.Getenv("PICA_RAW_BROWSE_OUT")
	if len(files) < 1 || out == "" {
		t.Skip("set PICA_RAW_BROWSE to a RAW file and PICA_RAW_BROWSE_OUT to a report path")
	}
	if err := rawengine.LoadError(); err != nil {
		t.Fatalf("RAW engine: %v", err)
	}
	report, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer report.Close()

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
	var eng *countingEngine
	var vRef *viewer
	origEngine := newRawEngine
	newRawEngine = func() rawengine.Engine {
		eng = &countingEngine{Engine: rawmaster.New(rawengine.NewNative(), rendercache.New(cacheDir, 0), rawmaster.DefaultEnv)}
		return eng
	}
	onViewerCreated = func(v *viewer) { vRef = v }

	var mu sync.Mutex
	type event struct {
		profile string
		at      time.Time
	}
	var frames, shown, thumbs []event
	record := func(list *[]event, p, profile string) {
		if p != photo {
			return
		}
		mu.Lock()
		*list = append(*list, event{profile, time.Now()})
		mu.Unlock()
	}
	onRawFrameInfo = func(p string, _ bool, profile string) { record(&frames, p, profile) }
	onHighlightShown = func(p, profile string) { record(&shown, p, profile) }
	onProfileThumb = func(p, profile string) { record(&thumbs, p, profile) }
	t.Cleanup(func() {
		onRawFrameInfo, onHighlightShown, onProfileThumb, onViewerCreated = nil, nil, nil, nil
		newRawEngine, launchPath = origEngine, ""
	})
	count := func(list *[]event) int {
		mu.Lock()
		defer mu.Unlock()
		return len(*list)
	}
	at := func(list *[]event, i int) event {
		mu.Lock()
		defer mu.Unlock()
		return (*list)[i]
	}

	launchPath = photo
	app := nsgotest.Start(t, Root, nsgotest.Size(1512, 900), nsgotest.Environment(core.Environment{PixelRatio: 2}))
	pump := func(d time.Duration) {
		until := time.Now().Add(d)
		app.WaitUntil(d+5*time.Second, func() bool { return time.Now().After(until) })
	}
	app.WaitUntil(30*time.Second, func() bool { return count(&frames) > 0 })
	v := vRef
	// Looking at the photo: its neighbours are developed meanwhile.
	pump(3 * time.Second)

	rr := v.rawFrames[photo]
	chosen := rr.profile
	var names []string
	for _, o := range rr.profiles {
		names = append(names, o.Name)
	}
	if len(names) < 21 {
		t.Skipf("%s has %d profiles, want 21", filepath.Base(photo), len(names))
	}
	others := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return strings.EqualFold(n, chosen) })
	ms := func(d time.Duration) string { return fmt.Sprintf("%.1f", float64(d.Microseconds())/1000) }
	fmt.Fprintf(report, "photo\t%s, %d × %d (%.1f MP), %d profiles, frame %d pixels\n", filepath.Base(files[0]),
		rr.fullWidth, rr.fullHeight, float64(rr.fullWidth*rr.fullHeight)/1e6, len(names), rr.edge)
	row := func(what, value string) { fmt.Fprintf(report, "%s\t%s\n", what, value) }
	// onUI runs fn on the UI thread and returns how long it took there.
	onUI := func(fn func()) time.Duration {
		var d time.Duration
		done := false
		v.cx.Post(func() {
			t0 := time.Now()
			fn()
			d = time.Since(t0)
			done = true
		})
		app.WaitUntil(5*time.Second, func() bool { return done })
		return d
	}

	// memory reads the process's physical footprint and Go heap, with what
	// the browser keeps, then again after a collection, which tells Go's
	// garbage from what is kept.
	memory := func(phase string) {
		var frameBytes, thumbBytes int
		onUI(func() {
			for _, f := range v.pb.frames {
				frameBytes += f.bytes
			}
			for _, src := range v.pb.thumbs {
				if src.Pixels != nil {
					thumbBytes += len(src.Pixels.Pix)
				}
			}
		})
		mb := func(n uint64) string { return fmt.Sprintf("%.0f", float64(n)/(1<<20)) }
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		row("memory "+phase+": footprint, Go heap in use, highlight frames, thumbnails (MB)",
			fmt.Sprintf("%.0f, %s, %s, %s", footprint(t), mb(m.HeapInuse), mb(uint64(frameBytes)), mb(uint64(thumbBytes))))
		debug.FreeOSMemory()
		runtime.ReadMemStats(&m)
		row("memory "+phase+", after a collection: footprint, Go heap in use (MB)", fmt.Sprintf("%.0f, %s", footprint(t), mb(m.HeapInuse)))
	}
	memory("before opening")

	// Open: the UI thread's work, the header and every name on screen, then
	// the photo readied and every thumbnail, as when it opens on a photo the
	// engine let go of.
	onUI(func() { _ = v.infoShown.Set(true) })
	pump(time.Second)
	developed := eng.developments()
	t0 := time.Now()
	row("open: time on the UI thread (ms)", ms(onUI(v.openProfileBrowser)))
	row("open: engine developments on the UI thread", fmt.Sprint(eng.developments()-developed))
	app.WaitUntil(5*time.Second, func() bool {
		return app.Exists("id:profile-browser-back") && app.Exists("id:profile:"+names[len(names)-1])
	})
	row("open: header and every name on screen (ms)", ms(time.Since(t0)))
	app.WaitUntil(30*time.Second, func() bool { return count(&thumbs) >= len(names) })
	row("open: all thumbnails, readying the photo first (ms)", ms(at(&thumbs, len(names)-1).at.Sub(t0)))

	// All thumbnails again, the engine holding the photo.
	pump(time.Second)
	n := count(&thumbs)
	var t1 time.Time
	onUI(func() {
		t1 = time.Now()
		clear(v.pb.thumbs)
		v.pb.thumbTick.Update(func(n uint64) uint64 { return n + 1 })
		v.pumpBrowser()
	})
	app.WaitUntil(30*time.Second, func() bool { return count(&thumbs) >= n+len(names) })
	row(fmt.Sprintf("all %d thumbnails, the engine holding the photo (ms)", len(names)), ms(at(&thumbs, n+len(names)-1).at.Sub(t1)))
	pump(time.Second)
	memory("open, every thumbnail in, nothing highlighted")

	// Highlights: 20 profiles not shown before, one every 300 ms.
	pump(time.Second)
	var times []time.Duration
	took := len(eng.developTimes(0))
	for _, name := range others[:20] {
		n := count(&shown)
		var t0 time.Time
		onUI(func() {
			t0 = time.Now()
			v.highlightProfile(name, false)
		})
		app.WaitUntil(10*time.Second, func() bool { return count(&shown) > n })
		e := at(&shown, n)
		if e.profile != name {
			t.Fatalf("highlighting %s showed %s", name, e.profile)
		}
		times = append(times, e.at.Sub(t0))
		pump(300 * time.Millisecond)
	}
	s := slices.Clone(times)
	slices.Sort(s)
	row("highlight to its frame, 20 profiles (ms): median, slowest", ms(s[len(s)/2])+", "+ms(s[len(s)-1]))
	parts := make([]string, len(times))
	for i, d := range times {
		parts[i] = ms(d)
	}
	row("highlight to its frame, each (ms)", strings.Join(parts, " "))
	e := eng.developTimes(took)
	slices.Sort(e)
	if len(e) > 0 {
		row("highlight: the engine's part (ms): median, slowest", ms(e[len(e)/2])+", "+ms(e[len(e)-1]))
	}
	memory("after 20 highlights")

	// Back to the frame shown a moment ago, and to the chosen one.
	developed = eng.developments()
	back := onUI(func() { v.highlightProfile(others[18], false) })
	row("back to the last highlight but one: time on the UI thread (ms)", ms(back))
	toChosen := onUI(func() { v.highlightProfile(chosen, false) })
	row("back to the chosen profile: time on the UI thread (ms)", ms(toChosen))
	pump(300 * time.Millisecond)
	row("back: developments", fmt.Sprint(eng.developments()-developed))

	// Choosing the highlighted profile: no new frame.
	pick := others[19]
	n = count(&shown)
	onUI(func() { v.highlightProfile(pick, false) })
	app.WaitUntil(10*time.Second, func() bool { return count(&shown) > n })
	before := core.Untracked(v.cx, func() uint64 { s, _ := v.rawSource(photo); return s.Version })
	nf := count(&frames)
	choose := onUI(v.chooseHighlightedProfile)
	pump(time.Second)
	after := core.Untracked(v.cx, func() uint64 { s, _ := v.rawSource(photo); return s.Version })
	row("choose: time on the UI thread (ms)", ms(choose))
	row("choose: new frames on the stage", fmt.Sprint(count(&frames)-nf+map[bool]int{true: 0, false: 1}[before == after]))
	row("choose: the photo's profile", core.Untracked(v.cx, func() string { return v.rawProfileName(photo) }))

	// A sweep across ten rows in 500 ms, from the first profile.
	pump(time.Second)
	sweep := others[:10]
	onUI(func() { v.clearProfileHighlight(false); v.pb.frames = nil })
	pump(500 * time.Millisecond)
	eng.count()
	developed = eng.developments()
	n = count(&shown)
	var stop time.Time
	for _, name := range sweep {
		onUI(func() {
			stop = time.Now()
			v.highlightProfile(name, false)
		})
		pump(50 * time.Millisecond)
	}
	last := sweep[len(sweep)-1]
	app.WaitUntil(10*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(shown) > n && shown[len(shown)-1].profile == last
	})
	row("sweep over 10 rows in 500 ms: the last row's frame after the pointer stopped (ms)", ms(at(&shown, count(&shown)-1).at.Sub(stop)))
	row("sweep: most requests waiting behind the one developing", fmt.Sprint(eng.mostWaiting()))
	row("sweep: developments", fmt.Sprint(eng.developments()-developed))

	pump(time.Second)
	memory("after the sweep")
	row("peak physical footprint while open (MB)", fmt.Sprintf("%.0f", memtest.PeakFootprintMB(t)))

	// Closed, once the photo is let go and the engine's renderer freed.
	onUI(v.closeProfileBrowser)
	pump(rawReadyAfterSwitch + 3*time.Second)
	memory("closed, the photo let go")
	row("peak physical footprint overall (MB)", fmt.Sprintf("%.0f", memtest.PeakFootprintMB(t)))
}
