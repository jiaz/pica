package main

import (
	"slices"
	"sync"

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
	upgrade bool // low-priority pass upgrading an EXIF grid preview to 512px
}

// sources resolves what each photo view displays: the file itself, a camera
// RAW's embedded JPEG preview, or a fast disk-cached thumbnail for the
// filmstrip and folder grid. Background thumbnail work runs on a bounded
// FIFO worker pool (matching core.List's visible-viewport-first mounting),
// yields to the currently loading hero photo, and skips jobs whose views
// scrolled away before starting.
type sources struct {
	cx     *core.Scope
	thumbs *thumbcache.Cache

	// Engine-goroutine state.
	changed *core.Signal[uint64]
	kept    map[sourceKey]core.ImageSource
	pending map[sourceKey]bool
	order   []sourceKey // least recently used first
	bytes   int

	// Worker-pool coordination (shared between engine and workers).
	mu           sync.Mutex
	cond         *sync.Cond
	heroBusy     bool
	closed       bool
	watched      map[sourceKey]int
	queued       map[thumbJob]bool
	fastQueue    []thumbJob // FIFO: visible viewport binds before overscan
	upgradeQueue []thumbJob // FIFO: low-priority 512px upgrades after fastQueue empties
}

type sourceKey struct {
	path string
	kind sourceKind
}

func newSources(cx *core.Scope) *sources {
	s := &sources{
		cx:      cx,
		thumbs:  thumbcache.Default(),
		changed: core.NewSignal(cx, uint64(0)),
		kept:    map[sourceKey]core.ImageSource{},
		pending: map[sourceKey]bool{},
		watched: map[sourceKey]int{},
		queued:  map[thumbJob]bool{},
	}
	s.cond = sync.NewCond(&s.mu)
	for range thumbWorkers {
		go s.thumbWorker()
	}
	cx.Cleanup(s.close)
	return s
}

func (s *sources) close() {
	s.mu.Lock()
	s.closed = true
	s.fastQueue = nil
	s.upgradeQueue = nil
	s.queued = nil
	s.cond.Broadcast()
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

func (s *sources) ofFull(path string) (core.ImageSource, bool) {
	if !rawpreview.Is(path) {
		return core.Src(fileURL(path)), true
	}
	s.changed.Get()
	k := sourceKey{path, sourceFull}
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
	s.changed.Get()
	// Prefer a higher-resolution grid thumbnail already in memory for strip cells.
	if kind == sourceStrip {
		if src, ok := s.kept[sourceKey{path, sourceGrid}]; ok {
			s.touch(sourceKey{path, sourceGrid})
			return src, true
		}
	}
	k := sourceKey{path, kind}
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
		} else {
			s.fastQueue = append(s.fastQueue, job)
		}
		s.cond.Signal()
	}
	s.mu.Unlock()
}

func (s *sources) thumbWorker() {
	for {
		job, ok := s.nextThumbJob()
		if !ok {
			return
		}
		k := job.key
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
		}
		s.cx.Post(func() {
			if err != nil {
				if !job.upgrade {
					s.keep(k, core.Src(fileURL(k.path)))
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
			if res.PreviewOnly && !job.upgrade {
				s.mu.Lock()
				stillWanted := !s.closed && s.watched[k] > 0
				s.mu.Unlock()
				if stillWanted {
					s.enqueueJob(thumbJob{key: k, upgrade: true})
				}
			}
		})
	}
}

func (s *sources) nextThumbJob() (thumbJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		if s.closed {
			return thumbJob{}, false
		}
		if (len(s.fastQueue) == 0 && len(s.upgradeQueue) == 0) || s.heroBusy {
			s.cond.Wait()
			continue
		}
		var job thumbJob
		if len(s.fastQueue) > 0 {
			job = s.fastQueue[0]
			s.fastQueue[0] = thumbJob{}
			s.fastQueue = s.fastQueue[1:]
		} else {
			job = s.upgradeQueue[0]
			s.upgradeQueue[0] = thumbJob{}
			s.upgradeQueue = s.upgradeQueue[1:]
		}
		delete(s.queued, job)
		if s.watched[job.key] <= 0 {
			if !job.upgrade {
				// The cell scrolled away before a worker picked it up: clear pending
				// on the engine goroutine, or re-enqueue if another view started
				// watching it before this post ran.
				j := job
				s.cx.Post(func() {
					s.mu.Lock()
					stillWanted := !s.closed && s.watched[j.key] > 0
					s.mu.Unlock()
					if stillWanted {
						s.enqueueJob(j)
					} else {
						delete(s.pending, j.key)
					}
				})
			}
			continue
		}
		return job, true
	}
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
	s.changed.Update(func(n uint64) uint64 { return n + 1 })
}

// touch marks k used now.
func (s *sources) touch(k sourceKey) {
	if i := slices.Index(s.order, k); i >= 0 && i < len(s.order)-1 {
		s.order = append(slices.Delete(s.order, i, i+1), k)
	}
}
