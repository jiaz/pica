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

// defaultUpgradeDelay is how long background 512px grid sharpening waits
// after the last fast-pass thumbnail finishes so the entire visible grid
// finishes loading before any cell upgrades.
const defaultUpgradeDelay = 500 * time.Millisecond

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

// sources resolves what each photo view displays: the file itself, a camera
// RAW's embedded JPEG preview, or a fast disk-cached thumbnail for the
// filmstrip and folder grid. Background thumbnail work runs on a bounded
// FIFO worker pool (matching core.List's visible-viewport-first mounting),
// yields to the currently loading hero photo, skips jobs whose views
// scrolled away before starting, and delays low-priority grid sharpening
// until all fast-pass jobs have settled.
type sources struct {
	cx           *core.Scope
	thumbs       *thumbcache.Cache
	upgradeDelay time.Duration

	// Engine-goroutine state.
	changed   *core.Signal[uint64]
	signals   map[sourceKey]*core.Signal[uint64] // per-key reactive signals so 1 thumb doesn't wake 60 cells
	kept      map[sourceKey]core.ImageSource
	previews  map[string]core.ImageSource // instant low-res grid previews awaiting 512px upgrade
	pending   map[sourceKey]bool
	persisted map[string]bool // RAW paths already persisted from in-memory sourceFull
	order     []sourceKey     // least recently used first (for kept)
	bytes     int

	// Worker-pool coordination (shared between engine and workers).
	mu           sync.Mutex
	cond         *sync.Cond
	activeDir    string
	heroBusy     bool
	scrubbing    bool
	openingBusy  bool
	closed       bool
	watched      map[sourceKey]int
	queued       map[thumbJob]bool
	diskTried    map[sourceKey]bool // strip keys already checked against local disk cache during heroBusy+scrubbing
	fastQueue    []thumbJob         // FIFO: visible viewport binds before overscan
	fastInFlight int                // fast-pass jobs currently running in workers
	upgradeQueue []thumbJob         // FIFO: low-priority 512px upgrades after fastQueue settles
	upgradeAfter time.Time
	upgradeTimer *time.Timer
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
		cx:           cx,
		thumbs:       defaultThumbCache(),
		upgradeDelay: defaultUpgradeDelay,
		changed:      core.NewSignal(cx, uint64(0)),
		signals:      map[sourceKey]*core.Signal[uint64]{},
		kept:         map[sourceKey]core.ImageSource{},
		previews:     map[string]core.ImageSource{},
		pending:      map[sourceKey]bool{},
		persisted:    map[string]bool{},
		watched:      map[sourceKey]int{},
		queued:       map[thumbJob]bool{},
		diskTried:    map[sourceKey]bool{},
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
	if s.upgradeTimer != nil {
		s.upgradeTimer.Stop()
		s.upgradeTimer = nil
	}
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
	s.scrubbing = false
	s.deferUpgradesLocked()
	s.cond.Broadcast()
	s.mu.Unlock()

	clear(s.kept)
	clear(s.previews)
	clear(s.pending)
	clear(s.persisted)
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
	s.scrubbing = false
	for k := range s.watched {
		if dir == "" || filepath.Clean(filepath.Dir(k.path)) != dir {
			delete(s.watched, k)
		}
	}
	s.deferUpgradesLocked()
	s.cond.Broadcast()
	s.mu.Unlock()
	for _, k := range dropped {
		delete(s.pending, k)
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

// setHeroBusy pauses starting new background thumbnail fetches while the
// main stage photo is still loading, giving the hero photo full NAS/SMB
// bandwidth.
func (s *sources) setHeroBusy(busy bool) {
	s.mu.Lock()
	if s.heroBusy != busy {
		s.heroBusy = busy
		if !busy {
			s.scrubbing = false
			clear(s.diskTried)
			s.scheduleUpgradeLocked()
			s.cond.Broadcast()
		}
	}
	s.mu.Unlock()
}

// setScrubbing reports whether the user is rapidly stepping through photos
// (holding an arrow key). While scrubbing and heroBusy are both true, workers
// still serve local-SSD disk-cached filmstrip thumbnails without touching cold
// NAS files so the filmstrip stays populated as it sweeps.
func (s *sources) setScrubbing(active bool) {
	s.mu.Lock()
	if s.scrubbing != active {
		s.scrubbing = active
		if active {
			s.cond.Broadcast()
		}
	}
	s.mu.Unlock()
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
		s.enqueueJob(thumbJob{key: k})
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
		go func() {
			data, err := rawpreview.Preview(path)
			s.cx.Post(func() { s.keepPreview(k, data, err) })
		}()
	}
	return core.ImageSource{}, false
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
	}
	return core.ImageSource{}, false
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
			// Any new fast-pass request pushes back low-priority upgrades so
			// visible cells always finish their first pass uninterrupted.
			s.deferUpgradesLocked()
		}
		s.cond.Signal()
	}
	s.mu.Unlock()
}

// deferUpgradesLocked pushes upgradeAfter forward and cancels any pending
// wakeup timer while fast-pass work is queued or running.
func (s *sources) deferUpgradesLocked() {
	s.upgradeAfter = time.Now().Add(s.upgradeDelay)
	if s.upgradeTimer != nil {
		s.upgradeTimer.Stop()
		s.upgradeTimer = nil
	}
}

// scheduleUpgradeLocked arms a one-shot wakeup timer once all fast-pass jobs
// are idle and upgradeQueue has pending work. Zero timers stay running while idle.
func (s *sources) scheduleUpgradeLocked() {
	if s.closed || s.heroBusy || s.openingBusy || len(s.upgradeQueue) == 0 || len(s.fastQueue) > 0 || s.fastInFlight > 0 {
		return
	}
	wait := time.Until(s.upgradeAfter)
	if wait <= 0 {
		s.cond.Broadcast()
		return
	}
	if s.upgradeTimer != nil {
		s.upgradeTimer.Stop()
	}
	s.upgradeTimer = time.AfterFunc(wait, func() {
		s.mu.Lock()
		s.upgradeTimer = nil
		if !s.closed {
			s.cond.Broadcast()
		}
		s.mu.Unlock()
	})
}

func (s *sources) finishFastJob() {
	s.mu.Lock()
	s.fastInFlight--
	if len(s.fastQueue) == 0 && s.fastInFlight == 0 {
		s.upgradeAfter = time.Now().Add(s.upgradeDelay)
		s.scheduleUpgradeLocked()
	}
	s.mu.Unlock()
}

func (s *sources) thumbWorker() {
	for {
		job, diskOnly, ok := s.nextThumbJob()
		if !ok {
			return
		}
		k := job.key
		if diskOnly {
			if data, hit := s.thumbs.ReadCached(k.path, thumbcache.TierStrip); hit {
				s.cx.Post(func() { s.keep(k, core.ImageSource{Data: data}) })
			} else {
				// Miss on local SSD: re-queue for full extraction once heroBusy clears.
				s.mu.Lock()
				if !s.closed && !s.queued[job] && s.watched[k] > 0 && s.matchesActiveDirLocked(k.path) {
					s.queued[job] = true
					s.fastQueue = append(s.fastQueue, job)
					if !s.heroBusy && !s.openingBusy {
						s.cond.Signal()
					}
				} else if !s.closed && !s.queued[job] {
					j := job
					s.cx.Post(func() { s.releaseOrRequeue(j) })
				}
				s.mu.Unlock()
			}
			continue
		}
		var res thumbcache.Result
		var err error
		if job.upgrade {
			res, err = s.thumbs.UpgradeGrid(k.path)
		} else {
			tier := thumbcache.TierStrip
			if k.kind == sourceGrid {
				tier = thumbcache.TierGrid
			}
			res, err = s.thumbs.GetFast(k.path, tier)
			s.finishFastJob()
		}
		s.cx.Post(func() {
			if err != nil {
				if job.upgrade && !errors.Is(err, thumbcache.ErrUseOriginal) {
					delete(s.pending, k)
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
					delete(s.pending, k)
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

func (s *sources) nextThumbJob() (thumbJob, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		if s.closed {
			return thumbJob{}, false, false
		}
		if s.openingBusy {
			s.cond.Wait()
			continue
		}
		if s.heroBusy {
			if s.scrubbing {
				if job, ok := s.popStripDiskJobLocked(); ok {
					return job, true, true
				}
			}
			s.cond.Wait()
			continue
		}
		if len(s.fastQueue) > 0 {
			job := s.fastQueue[0]
			s.fastQueue[0] = thumbJob{}
			s.fastQueue = s.fastQueue[1:]
			delete(s.queued, job)
			if s.watched[job.key] <= 0 || !s.matchesActiveDirLocked(job.key.path) {
				j := job
				s.cx.Post(func() { s.releaseOrRequeue(j) })
				if len(s.fastQueue) == 0 && s.fastInFlight == 0 {
					s.scheduleUpgradeLocked()
				}
				continue
			}
			s.fastInFlight++
			return job, false, true
		}
		if len(s.upgradeQueue) > 0 && s.fastInFlight == 0 {
			if time.Now().Before(s.upgradeAfter) {
				s.scheduleUpgradeLocked()
				s.cond.Wait()
				continue
			}
			job := s.upgradeQueue[0]
			s.upgradeQueue[0] = thumbJob{}
			s.upgradeQueue = s.upgradeQueue[1:]
			delete(s.queued, job)
			if s.watched[job.key] <= 0 || !s.matchesActiveDirLocked(job.key.path) {
				j := job
				s.cx.Post(func() { s.releaseOrRequeue(j) })
				continue
			}
			return job, false, true
		}
		s.cond.Wait()
	}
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
		delete(s.pending, job.key)
	}
}

// popStripDiskJobLocked pops the first queued sourceStrip job that has not yet
// been checked against local disk cache during the current heroBusy+scrubbing
// sweep. Caller holds s.mu.
func (s *sources) popStripDiskJobLocked() (thumbJob, bool) {
	for i, job := range s.fastQueue {
		if job.key.kind != sourceStrip || s.diskTried[job.key] {
			continue
		}
		s.fastQueue = slices.Delete(s.fastQueue, i, i+1)
		delete(s.queued, job)
		if s.watched[job.key] <= 0 || !s.matchesActiveDirLocked(job.key.path) {
			j := job
			s.cx.Post(func() { s.releaseOrRequeue(j) })
			return s.popStripDiskJobLocked()
		}
		s.diskTried[job.key] = true
		return job, true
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
