//go:build darwin

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/folder"
)

// TestPerfBenchStressOnMac times what a hurried user does on large folders nothing has
// read yet: opening one, holding an arrow key through it, tapping through it, hopping
// across folders, switching views over and over, opening a photo while thumbnails are
// still coming, and flinging a grid to its end. Pica's caches start empty and the
// files are not held in the system cache; each run starts at another place in the
// folders (by its cold epoch), so the photos it reads are ones the last run didn't.
//
// The folders are the manifest's "stress" section when it has one (a large folder of
// mixed JPEGs and RAWs that scripts/perf-stress-corpus.py builds, a large real RAW
// folder, and a folder whose subfolders it hops across), else its largest real NAS
// folders and the siblings of paired_medium.
func TestPerfBenchStressOnMac(t *testing.T) {
	m, _, outDir := loadPerfEnv(t)
	resetAllPerfHooks(t)
	setupIsolatedCaches(t, stressTempDir(t, "thumbs"), stressTempDir(t, "renders"))

	epoch := 0
	_, _ = fmt.Sscanf(os.Getenv("PICA_PERF_EPOCH"), "%d", &epoch)

	largeDir, rawDir, hopParent := stressFolders(m)
	if largeDir == "" || rawDir == "" {
		t.Fatalf("manifest has no large NAS folders (stress, or nas_folders.jpeg_large and cr3_large)")
	}

	var vRef *viewer
	onViewerCreated = func(v *viewer) { vRef = v }
	ev := newStressEvents()
	tracker := newThumbTracker(sourceGrid)
	tracker.install()
	ev.install()

	var listMu sync.Mutex
	var gridRef *core.Ref
	onListRef = func(kind sourceKind, ref *core.Ref) {
		if kind == sourceGrid {
			listMu.Lock()
			gridRef = ref
			listMu.Unlock()
		}
	}
	getGridRef := func() *core.Ref {
		listMu.Lock()
		defer listMu.Unlock()
		return gridRef
	}

	launchPath = ""
	app := nsgotest.Start(t, Root, nsgotest.Size(1440, 900), nsgotest.Measure(), nsgotest.Storage(perfBaseStorage(nil)))
	app.WaitUntil(10*time.Second, func() bool { return vRef != nil })
	time.Sleep(250 * time.Millisecond)
	sampler := newFrameSampler(vRef.cx)

	res := stressResults{Tier: "cold", Epoch: epoch}

	// waitPhoto waits for path to show something (viewable) and to be complete
	// (full: the JPEG decoded, or the RAW developed), timed from t0.
	waitPhoto := func(path string, t0 time.Time, timeout time.Duration) (viewable, full float64) {
		raw := folder.IsRAW(filepath.Base(path))
		waitCond(t, timeout, "photo "+filepath.Base(path), func() bool {
			_, _, done := ev.pictureTimes(path, raw)
			return done
		})
		v, f, _ := ev.pictureTimes(path, raw)
		return sinceOrTimeout(v, t0, timeout), sinceOrTimeout(f, t0, timeout)
	}

	gridFill := func(visible []string, anchor time.Time, timeout time.Duration) (cells, previews, finals int, prevFill, finalFill float64) {
		tracker.waitVisible(visible, true, timeout)
		r := tracker.summarizeVisible("cold", "", "", visible, anchor)
		prevFill, finalFill = r.ViewportPreviewFillAll, r.ViewportFinalFillAll
		if r.PreviewLoaded < len(visible) {
			prevFill = durMs(timeout)
		}
		if r.FinalLoaded < len(visible) {
			finalFill = durMs(timeout)
		}
		return len(visible), r.PreviewLoaded, r.FinalLoaded, round2(prevFill), round2(finalFill)
	}

	waitFolder := func(dir string, grid bool) bool {
		return waitCond(t, 20*time.Second, "folder "+filepath.Base(dir), func() bool {
			f := vRef.folder.GetUntracked()
			if f == nil || f.Dir != dir {
				return false
			}
			return !grid || (vRef.gridShown.GetUntracked() && vRef.gridWidth > 0 && vRef.gridHeight > 0)
		})
	}

	// Photos are picked from a place in the folders that moves with the epoch, within
	// their first 70%: the fling lands at the end of a folder, which stays unread.
	region := func(n, span int) int {
		room := n*7/10 - span
		if room <= 0 {
			return 0
		}
		return (epoch * 97) % room
	}
	var largeN, rawN int

	// ---- Opening a large folder in the grid ----
	for _, dir := range []string{rawDir, largeDir} {
		ev.reset()
		t0 := postAt(vRef, func() {
			tracker.reset(sourceGrid)
			vRef.openDirInGrid(dir)
		})
		waitFolder(dir, true)
		listed := ev.listedAfter(dir, t0)
		vis := gridVisiblePaths(vRef, 0)
		cells, previews, finals, prevFill, finalFill := gridFill(vis, tracker.startTime(), 30*time.Second)
		tracker.stop()
		r := stressOpen{Folder: stressLabel(dir, rawDir), Files: vRef.folder.GetUntracked().Len(), ListedMs: listed, ReadMs: ev.readTime(dir),
			Cells: cells, Previews: previews, Finals: finals, PreviewFillMs: prevFill, FinalFillMs: finalFill}
		res.LargeOpen = append(res.LargeOpen, r)
		if dir == rawDir {
			rawN = r.Files
		} else {
			largeN = r.Files
		}
		t.Logf("[stress open %s, %d files] listed=%.0fms (read %.0fms) grid preview fill=%.0fms sharp=%.0fms (%d/%d/%d)",
			r.Folder, r.Files, r.ListedMs, r.ReadMs, r.PreviewFillMs, r.FinalFillMs, cells, previews, finals)
	}

	// ---- Flinging the grid of a large folder to its end ----
	{
		dir, n := largeDir, largeN
		if rawN > largeN {
			dir, n = rawDir, rawN
		}
		// Nothing has read the end of the folder yet: the scenarios after this one
		// stay in its first 70% until the last, which ends there.
		postNow(vRef, func() { vRef.openDirInGrid(dir) })
		waitFolder(dir, true)
		waitCond(t, 5*time.Second, "grid ref", func() bool { return getGridRef() != nil })
		time.Sleep(600 * time.Millisecond)
		cols := columns(vRef.gridWidth)
		side := core.Points((vRef.gridWidth-gridGap)/float64(cols) - gridGap - gridRing)
		gm := gridMetrics{cols: cols, count: n, rowHeight: side + gridRing, gap: gridGap, padTop: 64, padBottom: gridGap, viewport: core.Points(vRef.gridHeight)}
		maxY := gm.maxScroll()
		dur := 1500 * time.Millisecond
		tracker.reset(sourceGrid)
		app.Mark("stress_fling")
		sampler.start(func(_ int, elapsed time.Duration) {
			p := min(1, float64(elapsed)/float64(dur))
			// ease out, as a fling does
			p = 1 - (1-p)*(1-p)
			if ref := getGridRef(); ref != nil {
				ref.ScrollTo(core.Point{Y: core.Points(p * float64(maxY))}, false)
			}
		})
		time.Sleep(dur + 50*time.Millisecond)
		frames := sampler.stop()
		stopAt := time.Now()
		app.Mark("-")
		vis := gridVisiblePaths(vRef, maxY)
		cells, previews, finals, prevFill, finalFill := gridFill(vis, stopAt, 30*time.Second)
		tracker.stop()
		r := stressFling{Folder: stressLabel(dir, rawDir), Files: n, DurationMs: durMs(dur), Frame: frames,
			Cells: cells, Previews: previews, Finals: finals, LandingPreviewMs: prevFill, LandingFinalMs: finalFill}
		res.Fling = &r
		t.Logf("[stress fling %s, %d files] %.1f fps dropped %.1f%%; landing preview fill %.0fms sharp %.0fms (%d/%d/%d)",
			r.Folder, n, frames.EffectiveFPS, frames.DroppedFramePct, prevFill, finalFill, cells, previews, finals)
	}

	// ---- Holding the right arrow key through photos never read (30 steps a second) ----
	scrub := func(dir string, n int, label string, interval time.Duration, steps int, strip bool) stressScrub {
		start := region(n, steps+20)
		postNow(vRef, func() {
			vRef.gridShown.Set(false)
			_ = vRef.stripShown.Set(strip)
			if f := vRef.folder.GetUntracked(); f == nil || f.Dir != dir {
				vRef.openDir(dir)
			}
		})
		waitFolder(dir, false)
		start = stressPhotoAt(vRef.folder.GetUntracked(), start+steps, dir == rawDir) - steps
		t0 := postAt(vRef, func() { vRef.goTo(start) })
		waitCond(t, 15*time.Second, "scrub start", func() bool { return vRef.index.GetUntracked() == start })
		if startPath := vRef.folder.GetUntracked().Path(start); !folder.IsVideo(filepath.Base(startPath)) {
			waitPhoto(startPath, t0, 15*time.Second)
		}
		time.Sleep(1500 * time.Millisecond) // a moment on the first photo: its neighbors decode ahead

		ev.reset()
		var stateMu sync.Mutex
		counts := map[stageState]int{}
		sampler.start(func(int, time.Duration) {
			if folder.IsVideo(filepath.Base(vRef.currentUntracked())) {
				return // a clip's stage is the player's, timed by the clip suites
			}
			s := stageStateOf(vRef)
			stateMu.Lock()
			counts[s]++
			stateMu.Unlock()
		})
		// Steps are posted at the key repeat's pace without waiting for each, as
		// key events queue up.
		var stepMu sync.Mutex
		var stepsTaken []stressStep
		for i := 0; i < steps; i++ {
			postNow(vRef, func() {
				vRef.step(1)
				stepMu.Lock()
				stepsTaken = append(stepsTaken, stressStep{time.Now(), vRef.currentUntracked()})
				stepMu.Unlock()
			})
			time.Sleep(interval)
		}
		waitCond(t, 5*time.Second, "steps taken", func() bool {
			stepMu.Lock()
			defer stepMu.Unlock()
			return len(stepsTaken) == steps
		})
		stepMu.Lock()
		taken := append([]stressStep(nil), stepsTaken...)
		stepMu.Unlock()
		last := taken[len(taken)-1]
		raw := folder.IsRAW(filepath.Base(last.path))
		viewable, full := waitPhoto(last.path, last.at, 20*time.Second)
		frames := sampler.stop()

		// How many steps showed their own photo (any picture of it) before the next
		// step, clips left out.
		inTime, judged := 0, 0
		var stepToPicture []float64
		for i, s := range taken {
			name := filepath.Base(s.path)
			if folder.IsVideo(name) {
				continue
			}
			if i+1 < len(taken) {
				judged++
			}
			v, _, _ := ev.pictureTimes(s.path, folder.IsRAW(name))
			if v.IsZero() {
				continue
			}
			d := max(0, durMs(v.Sub(s.at)))
			stepToPicture = append(stepToPicture, d)
			if i+1 < len(taken) && v.Before(taken[i+1].at) {
				inTime++
			}
		}
		stateMu.Lock()
		total := 0
		for _, c := range counts {
			total += c
		}
		pct := func(s stageState) float64 {
			if total == 0 {
				return 0
			}
			return round2(float64(counts[s]) / float64(total) * 100)
		}
		r := stressScrub{
			Folder: label, Steps: len(taken), IntervalMs: durMs(interval), Filmstrip: strip,
			InTimePct:        round2(float64(inTime) / float64(max(1, judged)) * 100),
			StepToPictureMs:  summarizeMs(stepToPicture),
			OwnPhotoPct:      pct(stageOwn),
			ThumbnailPct:     pct(stageThumb),
			StalePct:         pct(stageStale),
			BlankPct:         pct(stageBlank),
			LandingViewMs:    viewable,
			LandingFullMs:    full,
			FullLoadsBehind:  ev.loadsAfterLeaving(taken),
			Frame:            frames,
			LandingNeedsFull: raw,
		}
		stateMu.Unlock()
		t.Logf("[stress %s %s every %.0fms] in time %.0f%%, stage own %.0f%% thumb %.0f%% stale %.0f%% blank %.0f%%; landing viewable %.0fms full %.0fms; %.1f fps",
			label, map[bool]string{true: "hold", false: "tap"}[interval < 100*time.Millisecond], durMs(interval),
			r.InTimePct, r.OwnPhotoPct, r.ThumbnailPct, r.StalePct, r.BlankPct, r.LandingViewMs, r.LandingFullMs, frames.EffectiveFPS)
		return r
	}
	res.HoldScrub = append(res.HoldScrub,
		scrub(largeDir, largeN, "large", 33*time.Millisecond, 60, true),
		scrub(rawDir, rawN, stressLabel(rawDir, rawDir), 33*time.Millisecond, 60, true),
	)
	res.Tap = append(res.Tap,
		scrub(largeDir, largeN, "large", 150*time.Millisecond, 20, false),
		scrub(rawDir, rawN, stressLabel(rawDir, rawDir), 150*time.Millisecond, 20, false),
	)

	// ---- Hopping across folders (a click every 150 ms in the sidebar) ----
	hops := stressSiblings(hopParent, epoch, 6)
	if len(hops) >= 3 {
		for _, grid := range []bool{true, false} {
			if !grid && len(hops) >= 6 {
				hops = stressSiblings(hopParent, epoch+1, 6)
			}
			ev.reset()
			var tLast time.Time
			for i, dir := range hops {
				last := i == len(hops)-1
				at := postAt(vRef, func() {
					if last {
						tracker.reset(sourceGrid)
					}
					if grid {
						vRef.openDirInGrid(dir)
					} else {
						vRef.gridShown.Set(false)
						vRef.openDir(dir)
					}
				})
				if last {
					tLast = at
				} else {
					time.Sleep(150*time.Millisecond - time.Since(at))
				}
			}
			final := hops[len(hops)-1]
			waitFolder(final, grid)
			r := stressHop{Mode: map[bool]string{true: "grid", false: "single"}[grid], Hops: len(hops), IntervalMs: 150}
			r.ListedMs = ev.listedAfter(final, tLast)
			r.ReadMs = ev.readTime(final)
			if grid {
				vis := gridVisiblePaths(vRef, 0)
				r.Cells, r.Previews, r.Finals, r.PreviewFillMs, r.FinalFillMs = gridFill(vis, tLast, 30*time.Second)
				tracker.stop()
			} else {
				first := vRef.folder.GetUntracked().Path(0)
				r.ViewableMs, r.FullMs = waitPhoto(first, tLast, 20*time.Second)
			}
			time.Sleep(300 * time.Millisecond)
			r.StaleThumbLoads, r.StalePhotoLoads = ev.staleAfter(final, tLast)
			res.FolderHop = append(res.FolderHop, r)
			t.Logf("[stress hop %s x%d] listed=%.0fms (read %.0fms) viewable=%.0fms full=%.0fms fill=%.0f/%.0fms stale thumbs=%d photos=%d",
				r.Mode, r.Hops, r.ListedMs, r.ReadMs, r.ViewableMs, r.FullMs, r.PreviewFillMs, r.FinalFillMs, r.StaleThumbLoads, r.StalePhotoLoads)
		}
	} else {
		t.Logf("[stress hop] skipped: fewer than 3 sibling folders with photos under %s", hopParent)
	}

	// ---- Switching views over and over while a folder never read loads ----
	{
		at := region(largeN, 40) + 20
		postNow(vRef, func() {
			vRef.gridShown.Set(false)
			_ = vRef.stripShown.Set(false)
			_ = vRef.infoShown.Set(false)
			vRef.openDir(largeDir)
		})
		waitFolder(largeDir, false)
		ev.reset()
		postNow(vRef, func() { vRef.goTo(at) })
		app.Mark("stress_view_toggle")
		sampler.start(nil)
		toggles := []func(){vRef.toggleGrid, vRef.toggleGrid, vRef.toggleStrip, vRef.toggleGrid, vRef.toggleGrid,
			vRef.toggleInfo, vRef.toggleGrid, vRef.toggleGrid, vRef.toggleStrip, vRef.toggleInfo,
			vRef.toggleGrid, vRef.toggleGrid, vRef.toggleStrip, vRef.toggleGrid, vRef.toggleGrid, vRef.toggleStrip}
		var tLast time.Time
		for _, fn := range toggles {
			tLast = postAt(vRef, fn)
			time.Sleep(150*time.Millisecond - time.Since(tLast))
		}
		target := vRef.folder.GetUntracked().Path(at)
		viewable, full := waitPhoto(target, tLast, 20*time.Second)
		frames := sampler.stop()
		app.Mark("-")
		r := stressToggle{Toggles: len(toggles), IntervalMs: 150, Frame: frames, ViewableMs: viewable, FullMs: full}
		res.ViewToggle = &r
		t.Logf("[stress view toggles x%d] %.1f fps, dropped %.1f%%, longest frame %.0fms; the photo after: viewable %.0fms full %.0fms",
			r.Toggles, frames.EffectiveFPS, frames.DroppedFramePct, frames.IntervalMaxMs, viewable, full)
	}

	// ---- Opening a photo while the grid's thumbnails are still coming ----
	for _, dir := range []string{largeDir, rawDir} {
		n := map[string]int{largeDir: largeN, rawDir: rawN}[dir]
		// A region of the folder the grid hasn't shown: scroll there, then press Enter
		// on its last visible cell 100 ms after the grid lands.
		postNow(vRef, func() {
			_ = vRef.stripShown.Set(false)
			_ = vRef.infoShown.Set(false)
			if f := vRef.folder.GetUntracked(); f == nil || f.Dir != dir {
				vRef.openDirInGrid(dir)
			} else {
				vRef.gridShown.Set(true)
			}
		})
		waitFolder(dir, true)
		waitCond(t, 5*time.Second, "grid ref", func() bool { return getGridRef() != nil })
		time.Sleep(300 * time.Millisecond)
		cols := columns(vRef.gridWidth)
		side := core.Points((vRef.gridWidth-gridGap)/float64(cols) - gridGap - gridRing)
		gm := gridMetrics{cols: cols, count: n, rowHeight: side + gridRing, gap: gridGap, padTop: 64, padBottom: gridGap, viewport: core.Points(vRef.gridHeight)}
		row := (region(n, 200) + 100) / cols
		y := min(gm.maxScroll(), core.Points(64)+core.Points(row)*(gm.rowHeight+gridGap))
		ev.reset()
		postNow(vRef, func() {
			if ref := getGridRef(); ref != nil {
				ref.ScrollTo(core.Point{Y: y}, false)
			}
		})
		time.Sleep(100 * time.Millisecond)
		vis := gridVisiblePaths(vRef, y)
		if len(vis) == 0 {
			continue
		}
		cur := vRef.folder.GetUntracked()
		idx := cur.Index(filepath.Base(vis[len(vis)-1]))
		for idx > 0 && !stressIsPhoto(cur.Names[idx], dir == rawDir) {
			idx-- // the last visible photo (a JPEG in the large folder)
		}
		target := cur.Path(idx)
		t0 := postAt(vRef, func() {
			vRef.index.Set(idx)
			vRef.toggleGrid()
		})
		viewable, full := waitPhoto(target, t0, 20*time.Second)
		r := stressPriority{Case: "grid_enter_busy", Folder: stressLabel(dir, rawDir), ViewableMs: viewable, FullMs: full,
			ThumbsBefore: ev.thumbLoadsBefore(t0)}
		res.Priority = append(res.Priority, r)
		t.Logf("[stress priority %s %s] viewable=%.0fms full=%.0fms (thumbnails landed in the 100 ms before: %d)",
			r.Case, r.Folder, viewable, full, r.ThumbsBefore)

		// End in the single view with the filmstrip on, while its thumbnails come.
		postNow(vRef, func() { _ = vRef.stripShown.Set(true) })
		time.Sleep(120 * time.Millisecond)
		ev.reset()
		endIdx := stressPhotoAt(vRef.folder.GetUntracked(), n-1, dir == rawDir)
		t1 := postAt(vRef, func() { vRef.goTo(endIdx) })
		lastPath := vRef.folder.GetUntracked().Path(endIdx)
		viewable, full = waitPhoto(lastPath, t1, 20*time.Second)
		r = stressPriority{Case: "strip_end_busy", Folder: stressLabel(dir, rawDir), ViewableMs: viewable, FullMs: full}
		res.Priority = append(res.Priority, r)
		t.Logf("[stress priority %s %s] viewable=%.0fms full=%.0fms", r.Case, r.Folder, viewable, full)
		postNow(vRef, func() { _ = vRef.stripShown.Set(false) })
	}

	writePerfJSON(t, outDir, "stress.json", map[string]any{"suite": "stress", "results": res})
}

// stressFolders picks the stress suite's folders from the manifest: its stress section
// (scripts/perf-stress-corpus.py), else the largest real NAS folders.
func stressFolders(m perfManifest) (largeDir, rawDir, hopParent string) {
	largeDir, rawDir, hopParent = m.Stress.LargeDir, m.Stress.RawDir, m.Stress.HopParent
	if f, ok := m.NASFolders["jpeg_large"]; ok && largeDir == "" {
		largeDir = f.Path
	}
	if f, ok := m.NASFolders["cr3_large"]; ok && rawDir == "" {
		rawDir = f.Path
	}
	if f, ok := m.NASFolders["paired_medium"]; ok && hopParent == "" {
		hopParent = filepath.Dir(f.Path)
	}
	return
}

func stressLabel(dir, rawDir string) string {
	if dir == rawDir {
		return "raw"
	}
	return "large"
}

// stressIsPhoto says whether a landing may be on name: never a clip, which loads no
// photo, and in the large folder never a RAW, so its landings are JPEGs and their
// targets stay the same whatever file an epoch lands on.
func stressIsPhoto(name string, rawFolder bool) bool {
	return !folder.IsVideo(name) && (rawFolder || !folder.IsRAW(name))
}

// stressPhotoAt is the first index from i on (or back from it, at the end) that
// stressIsPhoto allows.
func stressPhotoAt(f *folder.Folder, i int, rawFolder bool) int {
	if f == nil {
		return i
	}
	for j := i; j < f.Len(); j++ {
		if stressIsPhoto(f.Names[j], rawFolder) {
			return j
		}
	}
	for j := min(i, f.Len()-1); j >= 0; j-- {
		if stressIsPhoto(f.Names[j], rawFolder) {
			return j
		}
	}
	return i
}

// stressSiblings lists count sibling folders under parent from a place that moves
// with the epoch, reading only the parent's listing.
func stressSiblings(parent string, epoch, count int) []string {
	if parent == "" {
		return nil
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && e.Name()[0] != '.' && e.Name()[0] != '@' {
			dirs = append(dirs, filepath.Join(parent, e.Name()))
		}
	}
	sort.Strings(dirs)
	if len(dirs) < count {
		return dirs
	}
	start := (epoch * count) % (len(dirs) - count + 1)
	return dirs[start : start+count]
}

// stressTempDir is a cache directory removed after the test without failing it:
// thumbnail workers can still be writing into it as the window closes, which makes
// t.TempDir's cleanup fail.
func stressTempDir(t *testing.T, name string) string {
	dir, err := os.MkdirTemp("", "pica-stress-"+name+"-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for range 5 {
			if os.RemoveAll(dir) == nil {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
	})
	return dir
}

// postAt runs fn on the engine goroutine and returns when it ran, once it has.
func postAt(v *viewer, fn func()) time.Time {
	ch := make(chan time.Time, 1)
	v.cx.Post(func() {
		at := time.Now()
		fn()
		ch <- at
	})
	return <-ch
}

func sinceOrTimeout(at, t0 time.Time, timeout time.Duration) float64 {
	if at.IsZero() {
		return durMs(timeout)
	}
	return round2(max(0, durMs(at.Sub(t0))))
}

// stageState is what the stage shows at a frame while the user moves.
type stageState int

const (
	stageOwn   stageState = iota // the current photo itself
	stageThumb                   // the current photo's thumbnail standing in for it
	stageStale                   // a photo the user has already left
	stageBlank                   // nothing
)

func stageStateOf(v *viewer) stageState {
	p := v.currentUntracked()
	if p == "" {
		return stageBlank
	}
	if v.isLoaded(p) || v.broken[p] {
		return stageOwn
	}
	if _, ok := v.src.cachedThumb(p); ok && (v.previous == "" || !v.isLoaded(v.previous)) {
		return stageThumb
	}
	if v.previous != "" && v.isLoaded(v.previous) {
		return stageStale
	}
	return stageBlank
}

// stressEvents records when each photo first showed what, and every thumbnail
// and folder listing that landed, since the last reset.
type stressEvents struct {
	mu       sync.Mutex
	photoAt  map[string]time.Time
	placeAt  map[string]time.Time
	rawAt    map[string]time.Time
	listedAt map[string]time.Time
	readMs   map[string]float64
	thumbs   []stressThumb
	photos   []stressThumb
}

type stressThumb struct {
	path string
	at   time.Time
}

func newStressEvents() *stressEvents {
	e := &stressEvents{}
	e.reset()
	return e
}

func (e *stressEvents) reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.photoAt = map[string]time.Time{}
	e.placeAt = map[string]time.Time{}
	e.rawAt = map[string]time.Time{}
	e.listedAt = map[string]time.Time{}
	e.readMs = map[string]float64{}
	e.thumbs = nil
	e.photos = nil
}

func (e *stressEvents) install() {
	first := func(m map[string]time.Time, p string) {
		if _, ok := m[p]; !ok {
			m[p] = time.Now()
		}
	}
	onPhotoLoad = func(p string) {
		e.mu.Lock()
		first(e.photoAt, p)
		e.photos = append(e.photos, stressThumb{p, time.Now()})
		e.mu.Unlock()
	}
	onStagePlaceholder = func(p string) {
		e.mu.Lock()
		first(e.placeAt, p)
		e.mu.Unlock()
	}
	// A clip's picture is its player's first frame, which can show once the
	// player opens: a folder whose first item is a clip shows that.
	onClipLoad = func(p string) {
		e.mu.Lock()
		first(e.photoAt, p)
		e.mu.Unlock()
	}
	onRawFrame = func(p string) {
		e.mu.Lock()
		first(e.rawAt, p)
		e.mu.Unlock()
	}
	onFolderRead = func(dir string, _ int, d time.Duration) {
		e.mu.Lock()
		e.listedAt[filepath.Clean(dir)] = time.Now()
		e.readMs[filepath.Clean(dir)] = round2(durMs(d))
		e.mu.Unlock()
	}
	prev := onThumbLoad
	onThumbLoad = func(kind sourceKind, p string, final bool) {
		if prev != nil {
			prev(kind, p, final)
		}
		e.mu.Lock()
		e.thumbs = append(e.thumbs, stressThumb{p, time.Now()})
		e.mu.Unlock()
	}
}

// pictureTimes says when path first showed a picture (its own or its thumbnail on
// the stage) and when it was complete; done once it is complete.
func (e *stressEvents) pictureTimes(path string, raw bool) (viewable, full time.Time, done bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, t := range []time.Time{e.photoAt[path], e.placeAt[path], e.rawAt[path]} {
		if !t.IsZero() && (viewable.IsZero() || t.Before(viewable)) {
			viewable = t
		}
	}
	if raw {
		full = e.rawAt[path]
	} else {
		full = e.photoAt[path]
	}
	return viewable, full, !full.IsZero()
}

// readTime is how long reading dir's listing took, of the time until it was listed.
func (e *stressEvents) readTime(dir string) float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.readMs[filepath.Clean(dir)]
}

func (e *stressEvents) listedAfter(dir string, t0 time.Time) float64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	at, ok := e.listedAt[filepath.Clean(dir)]
	if !ok {
		return 0
	}
	return round2(max(0, durMs(at.Sub(t0))))
}

// staleAfter counts the thumbnails and photos of other folders that landed after t0.
func (e *stressEvents) staleAfter(dir string, t0 time.Time) (thumbs, photos int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	dir = filepath.Clean(dir)
	for _, th := range e.thumbs {
		if th.at.After(t0) && filepath.Dir(th.path) != dir {
			thumbs++
		}
	}
	for _, ph := range e.photos {
		if ph.at.After(t0) && filepath.Dir(ph.path) != dir {
			photos++
		}
	}
	return
}

func (e *stressEvents) thumbLoadsBefore(t0 time.Time) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, th := range e.thumbs {
		if th.at.Before(t0) {
			n++
		}
	}
	return n
}

type stressStep struct {
	at   time.Time
	path string
}

// loadsAfterLeaving counts photos that finished loading after the user had already
// stepped past them: work that delayed the photos still to come.
func (e *stressEvents) loadsAfterLeaving(steps []stressStep) int {
	left := map[string]time.Time{}
	for i := 0; i+1 < len(steps); i++ {
		if _, ok := left[steps[i].path]; !ok {
			left[steps[i].path] = steps[i+1].at
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, ph := range e.photos {
		if at, ok := left[ph.path]; ok && ph.at.After(at) {
			n++
		}
	}
	return n
}

type stressResults struct {
	Tier       string           `json:"cache_tier"`
	Epoch      int              `json:"epoch"`
	LargeOpen  []stressOpen     `json:"large_open"`
	HoldScrub  []stressScrub    `json:"hold_scrub"`
	Tap        []stressScrub    `json:"tap"`
	FolderHop  []stressHop      `json:"folder_hop"`
	ViewToggle *stressToggle    `json:"view_toggle,omitempty"`
	Priority   []stressPriority `json:"priority"`
	Fling      *stressFling     `json:"fling,omitempty"`
}

type stressOpen struct {
	Folder        string  `json:"folder"`
	Files         int     `json:"files"`
	ListedMs      float64 `json:"listed_ms"`
	ReadMs        float64 `json:"read_ms"`
	Cells         int     `json:"cells"`
	Previews      int     `json:"previews"`
	Finals        int     `json:"finals"`
	PreviewFillMs float64 `json:"preview_fill_100_ms"`
	FinalFillMs   float64 `json:"final_fill_100_ms"`
}

type stressScrub struct {
	Folder           string           `json:"folder"`
	Steps            int              `json:"steps"`
	IntervalMs       float64          `json:"interval_ms"`
	Filmstrip        bool             `json:"filmstrip"`
	InTimePct        float64          `json:"in_time_pct"`
	StepToPictureMs  perfStat         `json:"step_to_picture_ms"`
	OwnPhotoPct      float64          `json:"stage_own_pct"`
	ThumbnailPct     float64          `json:"stage_thumbnail_pct"`
	StalePct         float64          `json:"stage_stale_pct"`
	BlankPct         float64          `json:"stage_blank_pct"`
	LandingViewMs    float64          `json:"landing_viewable_ms"`
	LandingFullMs    float64          `json:"landing_full_ms"`
	LandingNeedsFull bool             `json:"landing_raw"`
	FullLoadsBehind  int              `json:"full_loads_behind"`
	Frame            perfFrameSummary `json:"frame"`
}

type stressHop struct {
	Mode            string  `json:"mode"`
	Hops            int     `json:"hops"`
	IntervalMs      float64 `json:"interval_ms"`
	ListedMs        float64 `json:"listed_ms"`
	ReadMs          float64 `json:"read_ms"`
	ViewableMs      float64 `json:"viewable_ms,omitempty"`
	FullMs          float64 `json:"full_ms,omitempty"`
	Cells           int     `json:"cells,omitempty"`
	Previews        int     `json:"previews,omitempty"`
	Finals          int     `json:"finals,omitempty"`
	PreviewFillMs   float64 `json:"preview_fill_100_ms,omitempty"`
	FinalFillMs     float64 `json:"final_fill_100_ms,omitempty"`
	StaleThumbLoads int     `json:"stale_thumb_loads"`
	StalePhotoLoads int     `json:"stale_photo_loads"`
}

type stressToggle struct {
	Toggles    int              `json:"toggles"`
	IntervalMs float64          `json:"interval_ms"`
	Frame      perfFrameSummary `json:"frame"`
	ViewableMs float64          `json:"viewable_ms"`
	FullMs     float64          `json:"full_ms"`
}

type stressPriority struct {
	Case         string  `json:"case"`
	Folder       string  `json:"folder"`
	ViewableMs   float64 `json:"viewable_ms"`
	FullMs       float64 `json:"full_ms"`
	ThumbsBefore int     `json:"thumbs_before,omitempty"`
}

type stressFling struct {
	Folder           string           `json:"folder"`
	Files            int              `json:"files"`
	DurationMs       float64          `json:"duration_ms"`
	Frame            perfFrameSummary `json:"frame"`
	Cells            int              `json:"cells"`
	Previews         int              `json:"previews"`
	Finals           int              `json:"finals"`
	LandingPreviewMs float64          `json:"landing_preview_fill_100_ms"`
	LandingFinalMs   float64          `json:"landing_final_fill_100_ms"`
}
