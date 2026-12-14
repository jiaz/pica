package main

import (
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/jiaz/pica/internal/rawpreview"
	"github.com/jiaz/pica/internal/thumbcache"
)

// previewBudget bounds the bytes of RAW previews and thumbnails kept in
// memory for views; a view retains the bytes it was given after eviction.
const previewBudget = 192 << 20

// thumbWorkers bounds concurrent background thumbnail fetches: enough to hide
// per-file SMB open/seek latency (~15-20 ms on NAS) without flooding the link.
const thumbWorkers = 8

// defaultMaxUpgradeWorkers caps concurrent heavy 512px Grid upgrades so
// fast-pass workers stay immediately available for newly visible previews if
// the user starts scrolling while upgrades are in flight.
const defaultMaxUpgradeWorkers = 4

// defaultUpgradeDelay is how long background 512px grid sharpening waits
// after the last visible fast-pass thumbnail finishes so the visible grid
// finishes loading its instant previews before any cell upgrades.
const defaultUpgradeDelay = 100 * time.Millisecond

// defaultScrollUpgradeDelay is how long 512px grid sharpening waits after
// Grid viewport motion so active scrolling never launches heavy full-file
// upgrades for cells that are about to scroll offscreen.
const defaultScrollUpgradeDelay = 220 * time.Millisecond

// sourceKind distinguishes the main stage image from filmstrip and grid
// thumbnails so each surface uses the smallest suitable data path.
type sourceKind uint8

const (
	sourceFull sourceKind = iota
	sourceStrip
	sourceGrid
)

type thumbJob struct {
	key     sourceKey
	upgrade bool // low-priority pass upgrading a low-res grid preview to 512px
}

type thumbDispatch struct {
	job      thumbJob
	diskOnly bool
	highPrio bool // counted in visibleFastInFlight
}

// sources resolves what each photo view displays: the file itself, a camera
// RAW's embedded JPEG preview, or a fast disk-cached thumbnail for the
// filmstrip and folder grid. Background thumbnail work runs on a bounded
// worker pool that strictly prioritizes currently visible Grid cells and
// filmstrip cells ahead of offscreen overscan cells, yields to the currently
// loading hero photo, skips unwatched jobs without I/O, never runs 512px
// upgrades for offscreen cells, and caps concurrent upgrades so fast-pass
// capacity stays free when scrolling resumes.
type sources struct {
	cx                 *core.Scope
	thumbs             *thumbcache.Cache
	upgradeDelay       time.Duration
	scrollUpgradeDelay time.Duration
	maxUpgradeWorkers  int

	// Engine-goroutine state.
	changed  *core.Signal[uint64]
	signals  map[sourceKey]*core.Signal[uint64] // per-key reactive signals so 1 thumb doesn't wake 60 cells
	kept     map[sourceKey]core.ImageSource
	previews map[string]core.ImageSource // instant low-res grid previews awaiting 512px upgrade
	pending  map[sourceKey]bool
	// stripAsked counts filmstrip cells starting to wait for a thumbnail,
	// a post after they ask (a cell asks while it builds), so stripWaiting's
	// callers see new waiting cells; stripAskPosted coalesces those posts.
	stripAsked     *core.Signal[uint64]
	stripAskPosted bool
	persisted      map[string]bool      // RAW paths already persisted from in-memory sourceFull
	clips          map[string]clipThumb // clips' lengths and sizes, once their thumbnails are read
	order          []sourceKey          // least recently used first (for kept)
	bytes          int

	// rawEngine says whether a RAW engine develops RAWs after their previews
	// show (set by the viewer). engineOnly holds the RAWs whose full source
	// is a preview that stands in for them only while the engine develops
	// them (rawpreview.EnginePreview).
	rawEngine  func() bool
	engineOnly map[string]bool

	// Worker-pool coordination (shared between engine and workers).
	mu                  sync.Mutex
	cond                *sync.Cond
	activeDir           string
	heroBusy            bool
	openingBusy         bool
	closed              bool
	watched             map[sourceKey]int
	queued              map[thumbJob]bool
	diskTried           map[sourceKey]bool // keys already checked against local disk cache during heroBusy
	gridVisGen          uint64
	gridVisActive       bool
	gridVisible         map[string]bool // photo paths currently overlapping the visible Grid viewport
	fastQueue           []thumbJob      // visible/strip popped FIFO; offscreen Grid overscan popped LIFO
	fastInFlight        int             // all fast-pass jobs currently running in workers
	visibleFastInFlight int             // high-priority (visible Grid / strip) fast-pass jobs currently running
	upgradeQueue        []thumbJob      // low-priority 512px upgrades; only currently visible Grid cells run
	upgradeInFlight     int             // 512px upgrade jobs currently running in workers
	upgradeAfter        time.Time
	scrollSettleAfter   time.Time
	upgradeTimer        *time.Timer
	upgradeTimerAt      time.Time
}

type sourceKey struct {
	path string
	kind sourceKind
}

// defaultThumbCache returns the thumbnail cache used by newSources; tests may
// override it to point at a temporary directory.
var defaultThumbCache = thumbcache.Default

func newSources(cx *core.Scope) *sources {
	s := &sources{
		cx:                 cx,
		thumbs:             defaultThumbCache(),
		upgradeDelay:       defaultUpgradeDelay,
		scrollUpgradeDelay: defaultScrollUpgradeDelay,
		maxUpgradeWorkers:  defaultMaxUpgradeWorkers,
		changed:            core.NewSignal(cx, uint64(0)),
		stripAsked:         core.NewSignal(cx, uint64(0)),
		signals:            map[sourceKey]*core.Signal[uint64]{},
		kept:               map[sourceKey]core.ImageSource{},
		previews:           map[string]core.ImageSource{},
		pending:            map[sourceKey]bool{},
		persisted:          map[string]bool{},
		clips:              map[string]clipThumb{},
		engineOnly:         map[string]bool{},
		watched:            map[sourceKey]int{},
		queued:             map[thumbJob]bool{},
		diskTried:          map[sourceKey]bool{},
		gridVisible:        map[string]bool{},
	}
	s.cond = sync.NewCond(&s.mu)
	for range thumbWorkers {
		go s.thumbWorker()
	}
	cx.Cleanup(s.close)
	return s
}

func (s *sources) signalFor(k sourceKey) *core.Signal[uint64] {
	sig, ok := s.signals[k]
	if !ok {
		sig = core.NewSignal(s.cx, uint64(0))
		s.signals[k] = sig
	}
	return sig
}

func (s *sources) notify(k sourceKey) {
	if sig, ok := s.signals[k]; ok {
		sig.Update(func(n uint64) uint64 { return n + 1 })
	}
	s.changed.Update(func(n uint64) uint64 { return n + 1 })
}

func (s *sources) close() {
	s.mu.Lock()
	s.closed = true
	s.fastQueue = nil
	s.upgradeQueue = nil
	s.queued = nil
	s.gridVisActive = false
	clear(s.gridVisible)
	s.stopUpgradeTimerLocked()
	s.cond.Broadcast()
	s.mu.Unlock()
}

// clear drops all in-memory thumbnails, previews, and pending jobs so the
// next views reload cold from disk/NAS. Runs on the engine goroutine.
func (s *sources) clear() {
	s.mu.Lock()
	s.fastQueue = nil
	s.upgradeQueue = nil
	clear(s.queued)
	clear(s.watched)
	clear(s.diskTried)
	s.resetUpgradeScheduleLocked()
	s.cond.Broadcast()
	s.mu.Unlock()

	clear(s.kept)
	clear(s.previews)
	clear(s.pending)
	clear(s.persisted)
	clear(s.clips)
	clear(s.engineOnly)
	s.order = nil
	s.bytes = 0
	for _, sig := range s.signals {
		sig.Update(func(n uint64) uint64 { return n + 1 })
	}
	s.changed.Update(func(n uint64) uint64 { return n + 1 })
}

// cachedThumb returns an in-memory thumbnail or preview already loaded for
// path (512px grid thumbnail preferred, then filmstrip thumbnail, then fast
// grid preview) without triggering any disk or network I/O.
func (s *sources) cachedThumb(path string) (core.ImageSource, bool) {
	if path == "" {
		return core.ImageSource{}, false
	}
	for _, kind := range []sourceKind{sourceGrid, sourceStrip} {
		if src, ok := s.kept[sourceKey{path, kind}]; ok && len(src.Data) > 0 {
			return src, true
		}
	}
	if src, ok := s.previews[path]; ok && len(src.Data) > 0 {
		return src, true
	}
	return core.ImageSource{}, false
}

// setActiveDir focuses background thumbnail work on dir, immediately
// dropping any queued or parked-cell work from previously viewed folders so
// switching folders in grid or filmstrip view never waits behind stale jobs.
// Runs on the engine goroutine.
func (s *sources) setActiveDir(dir string) {
	if dir != "" {
		dir = filepath.Clean(dir)
	}
	var dropped []sourceKey
	s.mu.Lock()
	if s.activeDir == dir {
		s.mu.Unlock()
		return
	}
	s.activeDir = dir
	keepQueue := func(q []thumbJob) []thumbJob {
		out := q[:0]
		for _, job := range q {
			if dir != "" && filepath.Clean(filepath.Dir(job.key.path)) == dir {
				out = append(out, job)
			} else {
				delete(s.queued, job)
				dropped = append(dropped, job.key)
			}
		}
		clear(q[len(out):])
		return out
	}
	s.fastQueue = keepQueue(s.fastQueue)
	s.upgradeQueue = keepQueue(s.upgradeQueue)
	clear(s.diskTried)
	for k := range s.watched {
		if dir == "" || filepath.Clean(filepath.Dir(k.path)) != dir {
			delete(s.watched, k)
		}
	}
	for p := range s.gridVisible {
		if dir == "" || filepath.Clean(filepath.Dir(p)) != dir {
			delete(s.gridVisible, p)
		}
	}
	s.resetUpgradeScheduleLocked()
	s.cond.Broadcast()
	s.mu.Unlock()
	for _, k := range dropped {
		delete(s.pending, k) // another folder's: the window follows the folder itself
	}
	for k := range s.signals {
		if dir == "" || filepath.Clean(filepath.Dir(k.path)) != dir {
			delete(s.signals, k)
		}
	}
}

func (s *sources) matchesActiveDirLocked(path string) bool {
	return s.activeDir == "" || filepath.Clean(filepath.Dir(path)) == s.activeDir
}

// setOpening pauses background thumbnail workers while a folder switch is
// running os.Stat/os.ReadDir so directory listing gets uncontested SMB access.
func (s *sources) setOpening(busy bool) {
	s.mu.Lock()
	if s.openingBusy != busy {
		s.openingBusy = busy
		if !busy {
			s.scheduleUpgradeLocked()
			s.cond.Broadcast()
		}
	}
	s.mu.Unlock()
}

// setHeroBusy pauses cold NAS/source thumbnail extractions while the main
// stage photo is still loading or developing, giving the hero photo
// uncontested NAS/SMB bandwidth. Thumbnails already cached on local SSD
// continue to be served immediately while heroBusy is true.
func (s *sources) setHeroBusy(busy bool) {
	s.mu.Lock()
	if s.heroBusy != busy {
		s.heroBusy = busy
		if !busy {
			clear(s.diskTried)
			s.scheduleUpgradeLocked()
			s.cond.Broadcast()
		}
	}
	s.mu.Unlock()
}

// beginGridVisible registers a mounted Grid List's initial visible paths and
// returns a generation token for subsequent updates and cleanup.
func (s *sources) beginGridVisible(paths []string) uint64 {
	s.mu.Lock()
	s.gridVisGen++
	gen := s.gridVisGen
	s.gridVisActive = true
	s.replaceGridVisibleLocked(paths)
	s.scrollSettleAfter = time.Time{}
	s.scheduleUpgradeLocked()
	s.cond.Broadcast()
	s.mu.Unlock()
	return gen
}

// setGridVisible updates the set of currently visible Grid photo paths from
// core.List.OnViewableItemsChange. When the visible set changes (scrolling or
// jumping), it defers new 512px upgrades until scroll settles and wakes
// workers for newly visible cells.
func (s *sources) setGridVisible(gen uint64, paths []string) {
	s.mu.Lock()
	if !s.gridVisActive || gen != s.gridVisGen {
		s.mu.Unlock()
		return
	}
	if s.sameGridVisibleLocked(paths) {
		s.mu.Unlock()
		return
	}
	s.replaceGridVisibleLocked(paths)
	s.markGridScrollingLocked()
	s.cond.Broadcast()
	s.mu.Unlock()
}

// refreshGridVisible updates visible Grid paths when folder contents change
// in place (e.g. Trash or RAW+JPEG grouping) without treating it as a scroll.
func (s *sources) refreshGridVisible(gen uint64, paths []string) {
	s.mu.Lock()
	if !s.gridVisActive || gen != s.gridVisGen {
		s.mu.Unlock()
		return
	}
	if s.sameGridVisibleLocked(paths) {
		s.mu.Unlock()
		return
	}
	s.replaceGridVisibleLocked(paths)
	s.scheduleUpgradeLocked()
	s.cond.Broadcast()
	s.mu.Unlock()
}

// noteGridScroll records active Grid scroll motion so pending 512px upgrades
// wait until scrolling settles.
func (s *sources) noteGridScroll(gen uint64) {
	s.mu.Lock()
	if !s.gridVisActive || gen != s.gridVisGen {
		s.mu.Unlock()
		return
	}
	s.markGridScrollingLocked()
	s.cond.Broadcast()
	s.mu.Unlock()
}

// clearGridVisible disables Grid viewport filtering when the Grid List for
// gen unmounts.
func (s *sources) clearGridVisible(gen uint64) {
	s.mu.Lock()
	if gen == s.gridVisGen {
		s.gridVisActive = false
		clear(s.gridVisible)
		s.scrollSettleAfter = time.Time{}
		s.scheduleUpgradeLocked()
		s.cond.Broadcast()
	}
	s.mu.Unlock()
}

func (s *sources) sameGridVisibleLocked(paths []string) bool {
	if len(paths) != len(s.gridVisible) {
		return false
	}
	for _, p := range paths {
		if !s.gridVisible[p] {
			return false
		}
	}
	return true
}

func (s *sources) replaceGridVisibleLocked(paths []string) {
	clear(s.gridVisible)
	for _, p := range paths {
		if p != "" {
			s.gridVisible[p] = true
		}
	}
}

func (s *sources) isGridVisibleLocked(path string) bool {
	if !s.gridVisActive {
		return true
	}
	return s.gridVisible[path]
}

func (s *sources) isHighPriorityFastLocked(job thumbJob) bool {
	return job.key.kind != sourceGrid || s.isGridVisibleLocked(job.key.path)
}

func (s *sources) upgradeWorkerCapLocked() int {
	if s.maxUpgradeWorkers <= 0 {
		return thumbWorkers
	}
	return min(s.maxUpgradeWorkers, thumbWorkers)
}

func (s *sources) markGridScrollingLocked() {
	if s.scrollUpgradeDelay <= 0 {
		return
	}
	until := time.Now().Add(s.scrollUpgradeDelay)
	if until.After(s.scrollSettleAfter) {
		s.scrollSettleAfter = until
	}
	if until.After(s.upgradeAfter) {
		s.upgradeAfter = until
	}
	s.scheduleUpgradeLocked()
}

// watch registers an active thumbnail view for k so queued work stays valid.
func (s *sources) watch(k sourceKey) {
	if k.path == "" || k.kind == sourceFull {
		return
	}
	s.mu.Lock()
	s.watched[k]++
	s.mu.Unlock()
}

// unwatch unregisters a thumbnail view for k when it recycles or unmounts;
// queued entries with zero watchers are skipped by workers without I/O.
func (s *sources) unwatch(k sourceKey) {
	if k.path == "" || k.kind == sourceFull {
		return
	}
	s.mu.Lock()
	if n := s.watched[k] - 1; n <= 0 {
		delete(s.watched, k)
	} else {
		s.watched[k] = n
	}
	s.mu.Unlock()
}

// of returns what to show for path at kind, and false while a RAW preview or
// thumbnail is still being prepared; it follows completion reactively.
func (s *sources) of(path string, kind sourceKind) (core.ImageSource, bool) {
	if path == "" {
		return core.ImageSource{}, false
	}
	if kind == sourceFull {
		return s.ofFull(path)
	}
	return s.ofThumb(path, kind)
}

// gridSources returns the instant preview (if one arrived before 512px) and
// the final crisp 512px source for a grid cell so the view can sharpen in
// place without clearing to a blank frame.
func (s *sources) gridSources(path string) (preview, final core.ImageSource) {
	if path == "" {
		return core.ImageSource{}, core.ImageSource{}
	}
	k := sourceKey{path, sourceGrid}
	s.signalFor(k).Get()
	if src, ok := s.kept[k]; ok {
		s.touch(k)
		return s.previews[path], src
	}
	// If a RAW's full preview is already in memory, use it directly as final.
	if rawpreview.Is(path) {
		if src, ok := s.kept[sourceKey{path, sourceFull}]; ok && len(src.Data) > 0 {
			s.touch(sourceKey{path, sourceFull})
			return core.ImageSource{}, src
		}
	}
	if !s.pending[k] {
		s.pending[k] = true
		_, hasPreview := s.previews[path]
		s.enqueueJob(thumbJob{key: k, upgrade: hasPreview})
	}
	return s.previews[path], core.ImageSource{}
}

func (s *sources) ofFull(path string) (core.ImageSource, bool) {
	if !rawpreview.Is(path) {
		return core.Src(fileURL(path)), true
	}
	k := sourceKey{path, sourceFull}
	s.signalFor(k).Get()
	if src, ok := s.kept[k]; ok {
		s.touch(k)
		return src, true
	}
	if !s.pending[k] {
		s.pending[k] = true
		engine := s.rawEngine
		go func() {
			var data []byte
			var err error
			alone := true
			if engine != nil && engine() {
				data, alone, err = rawpreview.EnginePreview(path)
			} else {
				data, err = rawpreview.Preview(path)
			}
			s.cx.Post(func() {
				if err == nil && !alone {
					s.engineOnly[path] = true
				}
				s.keepPreview(k, data, err)
			})
		}()
	}
	return core.ImageSource{}, false
}

// engineFailed shows the file itself for path, a RAW the engine could not
// develop, when its full source is a preview that stood in for it only while
// the engine developed it.
func (s *sources) engineFailed(path string) {
	if s.engineOnly[path] {
		delete(s.engineOnly, path)
		s.keep(sourceKey{path, sourceFull}, core.Src(fileURL(path)))
	}
}

func (s *sources) ofThumb(path string, kind sourceKind) (core.ImageSource, bool) {
	k := sourceKey{path, kind}
	s.signalFor(k).Get()
	// Prefer a higher-resolution grid thumbnail already in memory for strip cells.
	if kind == sourceStrip {
		if src, ok := s.kept[sourceKey{path, sourceGrid}]; ok {
			s.touch(sourceKey{path, sourceGrid})
			return src, true
		}
	}
	if src, ok := s.kept[k]; ok {
		s.touch(k)
		return src, true
	}
	// If a RAW's full preview is already in memory, reuse it immediately
	// instead of hitting the file again.
	if rawpreview.Is(path) {
		if src, ok := s.kept[sourceKey{path, sourceFull}]; ok && len(src.Data) > 0 {
			s.touch(sourceKey{path, sourceFull})
			return src, true
		}
	}
	if !s.pending[k] {
		s.pending[k] = true
		s.enqueueJob(thumbJob{key: k})
		if kind == sourceStrip && !s.stripAskPosted {
			s.stripAskPosted = true
			s.cx.Post(func() {
				s.stripAskPosted = false
				s.stripAsked.Update(func(n uint64) uint64 { return n + 1 })
			})
		}
	}
	return core.ImageSource{}, false
}

// dropPending forgets that k's thumbnail is on its way, waking what waits on
// it (its cell, stripWaiting's callers) as keep does when it lands.
func (s *sources) dropPending(k sourceKey) {
	if s.pending[k] {
		delete(s.pending, k)
		s.notify(k)
	}
}

// stripWaiting reports whether a filmstrip cell still waits for its
// thumbnail. It tracks each waiting cell's signal and stripAsked, so a
// caller runs again when a cell starts waiting and when the last of them
// lands or is dropped.
func (s *sources) stripWaiting() bool {
	s.stripAsked.Get()
	waiting := false
	for k := range s.pending {
		if k.kind == sourceStrip {
			s.signalFor(k).Get()
			waiting = true
		}
	}
	return waiting
}

func (s *sources) enqueueJob(job thumbJob) {
	s.mu.Lock()
	if !s.closed && !s.queued[job] {
		s.queued[job] = true
		if job.upgrade {
			s.upgradeQueue = append(s.upgradeQueue, job)
			s.scheduleUpgradeLocked()
		} else {
			s.fastQueue = append(s.fastQueue, job)
			if s.isHighPriorityFastLocked(job) {
				// Only visible Grid / strip fast-pass requests push back
				// visible upgrades; offscreen overscan cells must never delay
				// visible Grid sharpening.
				s.deferUpgradesLocked(s.upgradeDelay)
			}
		}
		s.cond.Signal()
	}
	s.mu.Unlock()
}

func (s *sources) stopUpgradeTimerLocked() {
	if s.upgradeTimer != nil {
		s.upgradeTimer.Stop()
		s.upgradeTimer = nil
		s.upgradeTimerAt = time.Time{}
	}
}

func (s *sources) resetUpgradeScheduleLocked() {
	s.upgradeAfter = time.Time{}
	s.scrollSettleAfter = time.Time{}
	s.stopUpgradeTimerLocked()
}

func (s *sources) bumpUpgradeAfterLocked(d time.Duration) {
	if d <= 0 {
		return
	}
	target := time.Now().Add(d)
	if target.After(s.upgradeAfter) {
		s.upgradeAfter = target
	}
}

// deferUpgradesLocked pushes upgradeAfter forward and cancels any pending
// wakeup timer while high-priority fast-pass work is queued or running.
func (s *sources) deferUpgradesLocked(d time.Duration) {
	s.bumpUpgradeAfterLocked(d)
	s.stopUpgradeTimerLocked()
}

func (s *sources) hasHighPriorityFastLocked() bool {
	for _, job := range s.fastQueue {
		if s.watched[job.key] > 0 && s.matchesActiveDirLocked(job.key.path) && s.isHighPriorityFastLocked(job) {
			return true
		}
	}
	return false
}

func (s *sources) hasVisibleUpgradeLocked() bool {
	for _, job := range s.upgradeQueue {
		if s.watched[job.key] > 0 && s.matchesActiveDirLocked(job.key.path) && s.isGridVisibleLocked(job.key.path) {
			return true
		}
	}
	return false
}

// scheduleUpgradeLocked arms a one-shot wakeup timer once high-priority
// fast-pass jobs are idle and a currently visible Grid cell has a pending
// upgrade. Zero timers stay running while idle.
func (s *sources) scheduleUpgradeLocked() {
	if s.closed || s.heroBusy || s.openingBusy || s.visibleFastInFlight > 0 || s.upgradeInFlight >= s.upgradeWorkerCapLocked() || s.hasHighPriorityFastLocked() || !s.hasVisibleUpgradeLocked() {
		return
	}
	wait := time.Until(s.upgradeAfter)
	if wait <= 0 {
		s.cond.Broadcast()
		return
	}
	if s.upgradeTimer != nil {
		if !s.upgradeTimerAt.IsZero() && !s.upgradeTimerAt.After(s.upgradeAfter) {
			// Existing timer wakes at or before upgradeAfter and re-arms if
			// scrolling pushed upgradeAfter further out.
			return
		}
		s.upgradeTimer.Stop()
	}
	s.upgradeTimerAt = s.upgradeAfter
	s.upgradeTimer = time.AfterFunc(wait, func() {
		s.mu.Lock()
		s.upgradeTimer = nil
		s.upgradeTimerAt = time.Time{}
		if !s.closed {
			if time.Now().Before(s.upgradeAfter) {
				s.scheduleUpgradeLocked()
			} else {
				s.cond.Broadcast()
			}
		}
		s.mu.Unlock()
	})
}

func (s *sources) finishFastJob(highPrio bool) {
	s.mu.Lock()
	s.fastInFlight--
	if highPrio {
		s.visibleFastInFlight--
		if s.visibleFastInFlight == 0 && !s.hasHighPriorityFastLocked() {
			s.bumpUpgradeAfterLocked(s.upgradeDelay)
			s.scheduleUpgradeLocked()
			s.cond.Broadcast()
		}
	}
	s.mu.Unlock()
}

func (s *sources) finishUpgradeJob() {
	s.mu.Lock()
	s.upgradeInFlight--
	if s.upgradeInFlight == 0 {
		// Wake sleeping workers so offscreen overscan fast jobs can resume
		// once visible upgrades finish (or another upgrade can start).
		s.cond.Broadcast()
	} else {
		s.cond.Signal()
	}
	s.mu.Unlock()
}

func (s *sources) thumbWorker() {
	for {
		d, ok := s.nextThumbJob()
		if !ok {
			return
		}
		job := d.job
		k := job.key
		if isClip(k.path) {
			s.clipJob(d)
			continue
		}
		if d.diskOnly {
			tier := thumbcache.TierStrip
			if k.kind == sourceGrid {
				tier = thumbcache.TierGrid
			}
			if data, hit := s.thumbs.ReadCached(k.path, tier); hit {
				s.cx.Post(func() { s.keep(k, core.ImageSource{Data: data}) })
			} else {
				s.requeueDiskMiss(job)
			}
			continue
		}
		var res thumbcache.Result
		var err error
		if job.upgrade {
			res, err = s.thumbs.UpgradeGrid(k.path)
			s.finishUpgradeJob()
		} else {
			tier := thumbcache.TierStrip
			if k.kind == sourceGrid {
				tier = thumbcache.TierGrid
			}
			res, err = s.thumbs.GetFast(k.path, tier)
			s.finishFastJob(d.highPrio)
		}
		s.cx.Post(func() {
			if err != nil {
				if job.upgrade && !errors.Is(err, thumbcache.ErrUseOriginal) {
					s.dropPending(k)
				} else {
					s.keep(k, core.Src(fileURL(k.path)))
				}
				return
			}
			if res.PreviewOnly && !job.upgrade && k.kind == sourceGrid {
				// Keep the fast preview separate from kept[sourceGrid] so the
				// grid cell can paint immediately and sharpen in place later
				// without flashing blank.
				s.previews[k.path] = core.ImageSource{Data: res.Data}
				s.notify(k)
				s.mu.Lock()
				stillWanted := !s.closed && s.watched[k] > 0 && s.matchesActiveDirLocked(k.path)
				s.mu.Unlock()
				if stillWanted {
					s.enqueueJob(thumbJob{key: k, upgrade: true})
				} else {
					s.dropPending(k)
				}
				return
			}
			s.keep(k, core.ImageSource{Data: res.Data})
			if len(res.FullPreview) > 0 {
				fk := sourceKey{k.path, sourceFull}
				if _, exists := s.kept[fk]; !exists {
					s.keep(fk, core.ImageSource{Data: res.FullPreview})
				}
			}
		})
	}
}

// requeueDiskMiss queues job, which found nothing on local disk while the
// hero photo loaded, for full extraction once it has.
func (s *sources) requeueDiskMiss(job thumbJob) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := job.key
	if !s.closed && !s.queued[job] && s.watched[k] > 0 && s.matchesActiveDirLocked(k.path) {
		s.queued[job] = true
		s.fastQueue = append(s.fastQueue, job)
		if !s.heroBusy && !s.openingBusy {
			s.cond.Signal()
		}
	} else if !s.closed && !s.queued[job] {
		s.cx.Post(func() { s.releaseOrRequeue(job) })
	}
}

// clipJob makes a clip's cell picture on a worker: its first frame from
// the disk cache, or from the clip with AVFoundation (thumbcache.Clip),
// and its length and size for the cell's badge. A clip with no frame
// keeps an empty picture, so its cell shows the placeholder and the clip
// isn't read again this session.
func (s *sources) clipJob(d thumbDispatch) {
	k := d.job.key
	clip, err := s.thumbs.Clip(k.path, d.diskOnly)
	if d.diskOnly && errors.Is(err, thumbcache.ErrNotCached) {
		s.requeueDiskMiss(d.job)
		return
	}
	if !d.diskOnly {
		if d.job.upgrade {
			s.finishUpgradeJob()
		} else {
			s.finishFastJob(d.highPrio)
		}
	}
	s.cx.Post(func() {
		s.clips[k.path] = clipThumb{length: clip.Length, size: clip.Size, read: true}
		s.keep(k, core.ImageSource{Data: clip.Frame})
	})
}

// clipThumb is what a clip's cell shows besides its frame: its length, or
// its file's size when it has none.
type clipThumb struct {
	length time.Duration
	size   int64
	read   bool // the clip's thumbnail was read
}

// clipBadge is the badge of the clip at path's cell, for a cell of kind:
// its length, or its size when it has none, and "" until its thumbnail
// is read.
func (s *sources) clipBadge(path string, kind sourceKind) string {
	if path == "" {
		return ""
	}
	s.signalFor(sourceKey{path, kind}).Get()
	c := s.clips[path]
	switch {
	case !c.read:
		return ""
	case c.length > 0:
		return clipLength(c.length)
	default:
		return fileSize(c.size)
	}
}

func (s *sources) nextThumbJob() (thumbDispatch, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		if s.closed {
			return thumbDispatch{}, false
		}
		if s.openingBusy {
			s.cond.Wait()
			continue
		}
		if s.heroBusy {
			if job, ok := s.popDiskJobLocked(); ok {
				return thumbDispatch{job: job, diskOnly: true}, true
			}
			s.cond.Wait()
			continue
		}

		// Priority 1: Currently visible Grid cells and filmstrip cells (FIFO).
		if job, ok := s.popFastJobLocked(true); ok {
			s.fastInFlight++
			s.visibleFastInFlight++
			return thumbDispatch{job: job, highPrio: true}, true
		}

		// Priority 2: Visible Grid 512px upgrades once visible fast-pass work
		// has drained and the settle/scroll delay has elapsed, bounded so
		// fast-pass workers stay free if scrolling resumes mid-upgrade.
		hasVisUpgrade := s.pruneUpgradeQueueLocked()
		now := time.Now()
		scrolling := now.Before(s.scrollSettleAfter)
		if hasVisUpgrade && s.visibleFastInFlight == 0 && !scrolling {
			if !now.Before(s.upgradeAfter) && s.upgradeInFlight < s.upgradeWorkerCapLocked() {
				if job, ok := s.popVisibleUpgradeLocked(); ok {
					s.upgradeInFlight++
					return thumbDispatch{job: job}, true
				}
			}
		}

		// Priority 3: Offscreen Grid overscan fast-pass jobs (LIFO so newly
		// mounted leading overscan beats stale trailing overscan). While not
		// scrolling, yield to visible upgrades so visible cells get uncontested
		// bandwidth until they finish sharpening.
		if scrolling || (!hasVisUpgrade && s.upgradeInFlight == 0) {
			if job, ok := s.popFastJobLocked(false); ok {
				s.fastInFlight++
				return thumbDispatch{job: job}, true
			}
		}

		if hasVisUpgrade && s.visibleFastInFlight == 0 && s.upgradeInFlight < s.upgradeWorkerCapLocked() {
			s.scheduleUpgradeLocked()
		}
		s.cond.Wait()
	}
}

// popFastJobLocked pops the next valid fast-pass job matching highPriority.
// High-priority jobs (visible Grid and filmstrip) pop FIFO; offscreen Grid
// overscan jobs pop LIFO so leading overscan beats stale trailing overscan.
// Caller holds s.mu.
func (s *sources) popFastJobLocked(highPriority bool) (thumbJob, bool) {
	if highPriority {
		for i := 0; i < len(s.fastQueue); {
			job := s.fastQueue[i]
			if s.watched[job.key] <= 0 || !s.matchesActiveDirLocked(job.key.path) {
				s.fastQueue = slices.Delete(s.fastQueue, i, i+1)
				delete(s.queued, job)
				j := job
				s.cx.Post(func() { s.releaseOrRequeue(j) })
				continue
			}
			if !s.isHighPriorityFastLocked(job) {
				i++
				continue
			}
			s.fastQueue = slices.Delete(s.fastQueue, i, i+1)
			delete(s.queued, job)
			return job, true
		}
		return thumbJob{}, false
	}
	for i := len(s.fastQueue) - 1; i >= 0; i-- {
		job := s.fastQueue[i]
		if s.watched[job.key] <= 0 || !s.matchesActiveDirLocked(job.key.path) {
			s.fastQueue = slices.Delete(s.fastQueue, i, i+1)
			delete(s.queued, job)
			j := job
			s.cx.Post(func() { s.releaseOrRequeue(j) })
			continue
		}
		if s.isHighPriorityFastLocked(job) {
			continue
		}
		s.fastQueue = slices.Delete(s.fastQueue, i, i+1)
		delete(s.queued, job)
		return job, true
	}
	return thumbJob{}, false
}

// pruneUpgradeQueueLocked drops queued upgrades for unwatched or non-active-dir
// cells and reports whether any currently visible Grid cell has a pending
// upgrade. Offscreen watched cells stay parked in upgradeQueue (never started
// while offscreen) so scrolling back to them upgrades without re-reading fast.
// Caller holds s.mu.
func (s *sources) pruneUpgradeQueueLocked() bool {
	out := s.upgradeQueue[:0]
	hasVisible := false
	for _, job := range s.upgradeQueue {
		if s.watched[job.key] <= 0 || !s.matchesActiveDirLocked(job.key.path) {
			delete(s.queued, job)
			j := job
			s.cx.Post(func() { s.releaseOrRequeue(j) })
			continue
		}
		if s.isGridVisibleLocked(job.key.path) {
			hasVisible = true
		}
		out = append(out, job)
	}
	clear(s.upgradeQueue[len(out):])
	s.upgradeQueue = out
	return hasVisible
}

// popVisibleUpgradeLocked pops the first queued upgrade whose cell is
// currently visible in the Grid viewport. Caller holds s.mu.
func (s *sources) popVisibleUpgradeLocked() (thumbJob, bool) {
	for i, job := range s.upgradeQueue {
		if s.watched[job.key] <= 0 || !s.matchesActiveDirLocked(job.key.path) {
			continue
		}
		if !s.isGridVisibleLocked(job.key.path) {
			continue
		}
		s.upgradeQueue = slices.Delete(s.upgradeQueue, i, i+1)
		delete(s.queued, job)
		return job, true
	}
	return thumbJob{}, false
}

// releaseOrRequeue runs on the engine goroutine when a worker skipped a
// momentarily unwatched job: if a cell re-watched the key before this callback
// ran, re-enqueue it instead of leaving the cell permanently blank.
func (s *sources) releaseOrRequeue(job thumbJob) {
	s.mu.Lock()
	stillWanted := !s.closed && s.watched[job.key] > 0 && s.matchesActiveDirLocked(job.key.path)
	s.mu.Unlock()
	if stillWanted {
		s.enqueueJob(job)
	} else {
		s.dropPending(job.key)
	}
}

// popDiskJobLocked pops the first queued thumbnail job that has not yet been
// checked against the local SSD disk cache during the current heroBusy period,
// checking visible Grid and filmstrip jobs before offscreen Grid overscan.
// Caller holds s.mu.
func (s *sources) popDiskJobLocked() (thumbJob, bool) {
	for _, wantHigh := range []bool{true, false} {
		for i := 0; i < len(s.fastQueue); {
			job := s.fastQueue[i]
			if s.watched[job.key] <= 0 || !s.matchesActiveDirLocked(job.key.path) {
				s.fastQueue = slices.Delete(s.fastQueue, i, i+1)
				delete(s.queued, job)
				j := job
				s.cx.Post(func() { s.releaseOrRequeue(j) })
				continue
			}
			if (job.key.kind != sourceStrip && job.key.kind != sourceGrid) || s.diskTried[job.key] || s.isHighPriorityFastLocked(job) != wantHigh {
				i++
				continue
			}
			s.fastQueue = slices.Delete(s.fastQueue, i, i+1)
			delete(s.queued, job)
			s.diskTried[job.key] = true
			return job, true
		}
	}
	return thumbJob{}, false
}

func (s *sources) keepPreview(k sourceKey, data []byte, err error) {
	src := core.Src(fileURL(k.path))
	if err == nil && len(data) > 0 {
		src = core.ImageSource{Data: data}
	}
	s.keep(k, src)
}

// keep stores src for k, updating the LRU budget and waking waiting views.
func (s *sources) keep(k sourceKey, src core.ImageSource) {
	delete(s.pending, k)
	if k.kind == sourceGrid {
		delete(s.previews, k.path)
	}
	if old, existed := s.kept[k]; existed {
		s.bytes -= len(old.Data)
		if i := slices.Index(s.order, k); i >= 0 {
			s.order = slices.Delete(s.order, i, i+1)
		}
	}
	s.kept[k] = src
	s.order = append(s.order, k)
	s.bytes += len(src.Data)
	for s.bytes > previewBudget && len(s.order) > 1 {
		old := s.order[0]
		s.order = s.order[1:]
		s.bytes -= len(s.kept[old].Data)
		delete(s.kept, old)
	}
	s.notify(k)
	// When a RAW's full preview finishes loading, wake any filmstrip cell
	// waiting on the same path and persist a 512px thumbnail to local disk
	// (using the bytes already in RAM) so future sessions hit SSD cache for
	// RAW files just like JPEGs.
	if k.kind == sourceFull && len(src.Data) > 0 {
		sk := sourceKey{k.path, sourceStrip}
		if sig, ok := s.signals[sk]; ok {
			sig.Update(func(n uint64) uint64 { return n + 1 })
		}
		if rawpreview.Is(k.path) && !s.persisted[k.path] {
			s.persisted[k.path] = true
			data := src.Data
			path := k.path
			thumbs := s.thumbs
			go thumbs.SaveFromBytes(path, data)
		}
	}
}

// touch marks k used now.
func (s *sources) touch(k sourceKey) {
	if i := slices.Index(s.order, k); i >= 0 && i < len(s.order)-1 {
		s.order = append(slices.Delete(s.order, i, i+1), k)
	}
}
