package main

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/internal/importer"
	"github.com/jiaz/pica/internal/pick"
	"github.com/jiaz/pica/internal/thumbcache"
	"github.com/jiaz/pica/locales"
)

// Importing what is ticked: the Options section (verifying each copy,
// ejecting the card after), Cancel and Import in the bottom bar, and the
// import itself: importer.Run off the main thread on the import set,
// holding off sleep, with each tile's mark, the day headers' and the
// bottom bar's progress, Stop, and how it ended, with Show Photos and the
// card ejected. The window can close while it runs: the import goes on
// with the window's state, which the viewer keeps, and opening the window
// again shows it.

// importRun copies files; tests replace it to hold an import open, fail
// files or time it.
var importRun = importer.Run

// importRunPhase is where an import is.
type importRunPhase uint8

const (
	importIdle     importRunPhase = iota // picking what to import
	importRunning                        // copying
	importStopping                       // Stop was pressed: removing the file it was on
	importEnded                          // how it ended
)

// importMark is a tile's mark in an import.
type importMark uint8

const (
	importMarkNone    importMark = iota // not in the import, or not copied whole when it stopped
	importMarkWaiting                   // to be copied
	importMarkCopying                   // being copied
	importMarkDone                      // copied, and verified when that is on
	importMarkFailed                    // a file of it failed
)

// importRunItem is an item in an import: its files in it, and how far
// they got.
type importRunItem struct {
	day                 importer.Day
	kind                importer.ItemKind
	pos                 int // its place among its day's items in the import, from 1
	files, done, failed int
	bytes, doneBytes    int64
	mark                importMark
	err                 error  // the first of its files' failures
	errPath             string // the source of the file err is about
}

// importProgress is what the bottom bar shows of an import.
type importProgress struct {
	items, itemsDone int   // items in it, and those whose files are all copied or failed
	bytes, bytesDone int64 // bytes in it, and those copied
	finished         int64 // bytes of the files copied whole
	current          int   // the item being copied, or -1
	currentFile      string
	currentBytes     int64   // of the item being copied, the bytes copied
	rate             float64 // bytes a second; 0 until it can be told
}

// importOutcome is how an import ended.
type importOutcome struct {
	items          int // items in it
	photos, videos int // items copied whole
	failed         int // items a file of which failed
	bytes          int64
	took           time.Duration
	verified       bool
	// err is what stopped it early: context.Canceled for Stop, or
	// importer.ErrSourceGone, ErrDestGone or ErrNoSpace; nil when it ran
	// through.
	err   error
	where string // the card, folder or volume err is about
	card  bool   // the source is on a card
	// shown are where Show opens (see shows): the folder of the newest
	// day of photos or videos copied, or one of each; none when nothing
	// was copied. An array, so an outcome compares.
	shown   [2]importShow
	ejected bool
}

// shows are the places the outcome's Show opens, in the bar's order.
func (o importOutcome) shows() []importShow {
	var out []importShow
	for _, s := range o.shown {
		if s.dir != "" {
			out = append(out, s)
		}
	}
	return out
}

// importShowWhat is what a Show opens: photos, videos, or both.
type importShowWhat int

const (
	showPhotos importShowWhat = iota
	showVideos
	showBoth
)

// importShow is a folder an import's Show opens in the main window's grid,
// and what of the import it holds.
type importShow struct {
	what importShowWhat
	dir  string
}

// importNewest is the folder of the newest day an import copied a kind of
// item to.
type importNewest struct {
	dir string
	day importer.Day
}

// importShows are where Show goes after an import that copied photos to
// the folder photos names and videos to videos's, the newest of each
// (zero when it copied none): one Show for each kind copied, and a single
// one when videos went with the photos, to the newer of the two, so a
// clip is a step away wherever it went.
func importShows(photos, videos importNewest, together bool) [2]importShow {
	switch {
	case photos.dir == "" && videos.dir == "":
		return [2]importShow{}
	case videos.dir == "":
		return [2]importShow{{showPhotos, photos.dir}}
	case photos.dir == "":
		return [2]importShow{{showVideos, videos.dir}}
	case together:
		dir := photos.dir
		if videos.day.Compare(photos.day) > 0 {
			dir = videos.dir
		}
		return [2]importShow{{showBoth, dir}}
	}
	// Show Photos last, at the bar's end, as the one that matters most.
	return [2]importShow{{showVideos, videos.dir}, {showPhotos, photos.dir}}
}

// importDayRun is a day's items in an import.
type importDayRun struct {
	items, photos, videos, done, failed int
}

// importRunState is an Import window's import.
type importRunState struct {
	verify *core.Persisted[bool] // import.verify
	eject  *core.Persisted[bool] // import.eject

	runPhase *core.Signal[importRunPhase]
	// runItems are the items in the import, by item index; runRev counts
	// changes of their marks.
	runItems map[int]*importRunItem
	runRev   *core.Signal[uint64]
	runProg  *core.Signal[importProgress]
	outcome  *core.Signal[importOutcome]
	// runList is what was listed as the import started, by item index:
	// the browser lists it until the filter changes.
	runList   []int
	runVerify bool
	// runCard is the card the import reads, if it reads one: the window
	// shows it as the source after it is ejected.
	runCard cardwatch.Volume
	// runPaths are the files the import was asked to copy, by source
	// path: Try Again copies those of them that failed.
	runPaths map[string]bool
	// failedItems are the items whose files failed in the last import, by
	// item index, while the Failed chip lists them; nil otherwise.
	failedItems map[int]bool
	runGen      int
	runCancel   context.CancelFunc
	// runDone is closed once the import running last has returned.
	runDone  chan struct{}
	runStart time.Time
	awake    func()
}

// startOptions builds the options and the import's state.
func (w *importWindow) startOptions() {
	w.verify = core.NewPersisted(w.cx, "import.verify", true, core.PersistOptions{})
	w.eject = core.NewPersisted(w.cx, "import.eject", true, core.PersistOptions{})
	w.runPhase = core.NewSignal(w.cx, importIdle)
	w.runRev = core.NewSignal(w.cx, uint64(0))
	w.runProg = core.NewSignal(w.cx, importProgress{current: -1})
	w.outcome = core.NewSignal(w.cx, importOutcome{})
	w.set = w.importSet(w.cx)
	w.startBanner()
}

// locked reports whether the sidebar and the ticks are locked: while an
// import runs and says how it ended.
func (w *importWindow) locked() bool { return w.runPhase.GetUntracked() != importIdle }

// lockedTracked is locked, following the import.
func (w *importWindow) lockedTracked() bool { return w.runPhase.Get() != importIdle }

// running reports whether an import runs.
func (w *importWindow) running() bool {
	p := w.runPhase.GetUntracked()
	return p == importRunning || p == importStopping
}

// runningTracked is running, following the import.
func (w *importWindow) runningTracked() bool {
	p := w.runPhase.Get()
	return p == importRunning || p == importStopping
}

// sourceCard is the card the source is on, following the volumes; while
// an import or its result stands, the card it reads, ejected or not.
func (w *importWindow) sourceCard() (cardwatch.Volume, bool) {
	src := w.source.Get()
	for _, vol := range w.v.volumes.Get() {
		if vol.Card && vol.On(src) {
			return vol, true
		}
	}
	if w.runPhase.Get() != importIdle && w.runCard.Path != "" {
		return w.runCard, true
	}
	return cardwatch.Volume{}, false
}

// optionsSection is the sidebar's Options section: verifying each copy,
// and ejecting the card once imported, while the source is on a card.
func (w *importWindow) optionsSection(cx *core.Scope) []core.Node {
	onCard := func() bool { _, ok := w.sourceCard(); return ok }
	set := func(p *core.Persisted[bool]) func(bool) {
		return func(on bool) {
			if !w.locked() {
				_ = p.Set(on)
			}
		}
	}
	return []core.Node{
		importSectionLabel(cx, "import-options-label", func() string { return locales.ImportOptions(cx) }),
		importGroup(cx,
			importSwitchRow(cx, "import-verify", func() string { return locales.ImportVerify(cx) }, w.verify.Get, set(w.verify), w.lockedTracked),
			core.Show{When: onCard, Then: func(cx *core.Scope) core.Node {
				return core.View{Children: []core.Node{
					importGroupLine(cx),
					importSwitchRow(cx, "import-eject", func() string { return locales.ImportEject(cx) }, w.eject.Get, set(w.eject), w.lockedTracked),
				}}
			}},
		),
	}
}

// canImport reports whether an import of set can start, following what
// it depends on: nothing runs, the source is read, a Photos folder is
// chosen, something is ticked, every file has its target, and no plan
// runs, whose targets the import would take.
func (w *importWindow) canImport(set []importer.PlannedFile) bool {
	if w.runPhase.Get() != importIdle || w.phase.Get() != importReady || w.planning.Get() ||
		w.importDests().Photos == "" || len(set) == 0 || w.banner.Get() != (importBanner{}) {
		return false
	}
	for _, f := range set {
		if f.Target == "" {
			return false
		}
	}
	return true
}

// importButtons are Cancel, which closes the window, and Import, the
// default button, which imports what is ticked.
func (w *importWindow) importButtons(cx *core.Scope, set *core.Memo[[]importer.PlannedFile]) core.Node {
	can := func() bool { return w.canImport(set.Get()) }
	items := core.NewMemo(cx, func() int { return pick.Summarize(set.Get()).Items })
	start := func() {
		if core.Untracked(cx, can) {
			w.startRun(core.Untracked(cx, set.Get))
		}
	}
	cx.OnKey("enter", start)
	return core.View{
		Style: core.Style{Direction: core.Row, Gap: 8, FlexShrink: core.Shrink(0)},
		Children: []core.Node{
			ui.Button{
				TestID:   "import-cancel",
				TextFunc: func() string { return locales.ImportCancel(cx) },
				Variant:  ui.ButtonSecondary,
				OnPress:  w.close,
			},
			ui.Button{
				TestID: "import-start",
				TextFunc: func() string {
					if n := items.Get(); n > 0 {
						return locales.ImportStart(cx, n)
					}
					return locales.ImportStartNothing(cx)
				},
				Variant:  ui.ButtonPrimary,
				Disabled: func() bool { return !can() },
				OnPress:  start,
			},
		},
	}
}

// startRun imports files off the main thread: what is ticked, with the
// options chosen, the history, and the source and destinations to tell a
// card pulled out or a share gone. It holds off sleep while it runs; the
// marks and the progress follow it at most once a frame.
func (w *importWindow) startRun(files []importer.PlannedFile) {
	if w.running() || len(files) == 0 {
		return
	}
	w.runGen++
	gen := w.runGen
	items := make(map[int]*importRunItem)
	perDay := make(map[importer.Day]int)
	var bytes int64
	for _, f := range files {
		it := items[f.ItemIndex]
		if it == nil {
			perDay[f.Day]++
			it = &importRunItem{day: f.Day, kind: f.Kind, pos: perDay[f.Day], mark: importMarkWaiting}
			items[f.ItemIndex] = it
		}
		it.files++
		it.bytes += f.File.Size
		bytes += f.File.Size
	}
	w.runItems = items
	// The clips' camera thumbnails and lengths, for the thumbnails their
	// copies take.
	clips := make(map[int]importClip)
	if scanned := w.items.GetUntracked(); len(scanned) > 0 {
		for _, f := range files {
			if f.File.Role == importer.RoleVideo && f.ItemIndex >= 0 && f.ItemIndex < len(scanned) {
				it := scanned[f.ItemIndex]
				clips[f.ItemIndex] = importClip{thumb: it.ThumbPath, length: it.Duration}
			}
		}
	}
	w.runPaths = make(map[string]bool, len(files))
	for _, f := range files {
		w.runPaths[f.File.Path] = true
	}
	w.runList = w.runList[:0]
	for _, it := range w.listed.GetUntracked() {
		w.runList = append(w.runList, it.Main().ItemIndex)
	}
	w.runVerify = w.verify.GetUntracked()
	w.runCard = cardwatch.Volume{}
	for _, vol := range w.v.volumes.GetUntracked() {
		if vol.Card && vol.On(w.source.GetUntracked()) {
			w.runCard = vol
		}
	}
	dest := core.Untracked(w.cx, w.importDests)
	opts := importer.RunOptions{Verify: w.runVerify, SourceRoot: w.source.GetUntracked()}
	for _, root := range []string{dest.Photos, dest.Videos} {
		if root != "" {
			opts.DestRoots = append(opts.DestRoots, root)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.runCancel = cancel
	runDone := make(chan struct{})
	w.runDone = runDone
	w.runStart = w.cx.Now()
	// The hold is the state's, not the button's that pressed Import, so
	// it lasts while the window is closed.
	w.cx.Run(func() {
		w.awake = w.cx.KeepAwake(locales.ImportKeepAwake(w.cx), core.KeepAwakeOptions{})
	})
	w.closeMenus()
	w.cx.Batch(func() {
		w.runProg.Set(importProgress{items: len(items), bytes: bytes, current: -1})
		w.runPhase.Set(importRunning)
		w.runRev.Update(func(n uint64) uint64 { return n + 1 })
		w.v.followRun(w)
	})

	var (
		mu      sync.Mutex
		events  []importer.RunProgress // files started, finished and failed, in order
		latest  importer.RunProgress
		fresh   bool
		pending atomic.Bool
		ended   bool // the run returned, and carry is closed
	)
	// Each photo copied takes the thumbnails Pica holds for its original,
	// and each clip the one Pica holds for it or else the camera's, a file
	// at a time on a goroutine of its own, so the copy never waits for
	// them and the grid of where it went needn't make them again. A carry
	// that falls behind skips files rather than hold the copy.
	carry := make(chan importer.RunProgress, importCarryQueue)
	carried := make(chan struct{})
	go func(thumbs *thumbcache.Cache) {
		defer close(carried)
		for p := range carry {
			if p.File.File.Role == importer.RoleVideo {
				importCarryClip(thumbs, p.Source, p.Target, clips[p.File.ItemIndex])
				continue
			}
			importCarryThumbs(thumbs, p.Source, p.Target)
		}
	}(w.src.thumbs)
	take := func() {
		mu.Lock()
		evs, p, ok := events, latest, fresh
		events, fresh = nil, false
		mu.Unlock()
		if ok && gen == w.runGen {
			w.takeRunProgress(evs, p)
		}
	}
	progress := func(p importer.RunProgress) {
		mu.Lock()
		if p.Event != importer.EventFileProgress {
			events = append(events, p)
		}
		if p.Event == importer.EventFileFinished && !ended && hasThumbnail(p.File.File.Role) {
			select {
			case carry <- p:
			default:
			}
		}
		latest, fresh = p, true
		mu.Unlock()
		if pending.Swap(true) {
			return
		}
		w.cx.Post(func() {
			pending.Store(false)
			take()
		})
	}
	history := w.history
	go func() {
		opts.History = history()
		res, err := importRun(ctx, files, opts, progress)
		cancel()
		// The result waits for the thumbnails being carried, so Show
		// Photos finds them.
		mu.Lock()
		ended = true
		close(carry)
		mu.Unlock()
		<-carried
		close(runDone)
		w.cx.Post(func() {
			take()
			if gen == w.runGen {
				w.endRun(res, err)
			}
		})
	}()
}

// importCarryQueue is how many copied photos may wait for their
// thumbnails to be carried before more are skipped.
const importCarryQueue = 512

// importCarryThumbs gives the copy at to the thumbnails cached for its
// original at from (a hook, so tests can make it fail or count it). A
// failure carries nothing, and the import goes on as it would.
var importCarryThumbs = func(thumbs *thumbcache.Cache, from, to string) {
	thumbs.Carry(from, to)
}

// importClip is what an import knows of a clip it copies besides its
// file: the thumbnail its camera wrote beside it ("" when none) and its
// length (0 when it read none).
type importClip struct {
	thumb  string
	length time.Duration
}

// importCarryClip gives the clip copied to to a thumbnail: the one cached
// for its original at from, as a photo's, or else the camera's thumbnail
// with the clip's length. Without either, the grid makes one from the
// copy when it shows it. A hook, as importCarryThumbs is.
var importCarryClip = func(thumbs *thumbcache.Cache, from, to string, clip importClip) {
	if thumbs.Carry(from, to) || clip.thumb == "" {
		return
	}
	if data, err := os.ReadFile(clip.thumb); err == nil {
		thumbs.SaveClip(to, data, clip.length)
	}
}

// hasThumbnail says whether a file of role shows in the grid, with a
// thumbnail: a RAW, a processed photo or a clip, not a sidecar.
func hasThumbnail(role importer.FileRole) bool {
	return role == importer.RoleRAW || role == importer.RoleProcessed || role == importer.RoleVideo
}

// takeRunProgress takes what an import reported since it was last taken:
// files started, finished and failed, in order, and where it is now.
func (w *importWindow) takeRunProgress(evs []importer.RunProgress, p importer.RunProgress) {
	prog := w.runProg.GetUntracked()
	marked := false
	for _, e := range evs {
		i := e.File.ItemIndex
		it := w.runItems[i]
		if it == nil {
			continue
		}
		switch e.Event {
		case importer.EventFileStarted:
			prog.current, prog.currentFile = i, e.File.File.Name
			if it.mark == importMarkWaiting {
				it.mark, marked = importMarkCopying, true
			}
			continue
		case importer.EventFileFinished:
			it.done++
			it.doneBytes += e.File.File.Size
			prog.finished += e.File.File.Size
		case importer.EventFileFailed:
			it.failed++
			if it.err == nil {
				it.err, it.errPath = e.Err, e.File.File.Path
			}
		}
		if it.done+it.failed == it.files {
			prog.itemsDone++
			it.mark, marked = importMarkDone, true
			if it.failed > 0 {
				it.mark = importMarkFailed
			}
			if prog.current == i {
				prog.current, prog.currentFile = -1, ""
			}
		}
	}
	prog.bytesDone = p.BytesDone
	prog.currentBytes = 0
	if it := w.runItems[prog.current]; it != nil {
		prog.currentBytes = it.doneBytes + max(0, p.BytesDone-prog.finished)
	}
	if elapsed := w.cx.Now().Sub(w.runStart); elapsed >= time.Second && prog.bytesDone > 0 {
		prog.rate = float64(prog.bytesDone) / elapsed.Seconds()
	}
	w.cx.Batch(func() {
		w.runProg.Set(prog)
		if marked {
			w.runRev.Update(func(n uint64) uint64 { return n + 1 })
			w.v.followRun(w)
		}
	})
}

// pressStop stops the import: the file it is on is removed, and what it
// copied stays.
func (w *importWindow) pressStop() {
	if w.runPhase.GetUntracked() != importRunning {
		return
	}
	w.stopRun()
	w.runPhase.Set(importStopping)
}

// stopRun cancels the import running, if one is.
func (w *importWindow) stopRun() {
	if w.runCancel != nil {
		w.runCancel()
		w.runCancel = nil
	}
}

// endRun takes how an import ended: the marks of what it copied and what
// failed, what to say, the plan made again so what was imported reads as
// imported, the room left, and the card ejected when it ran through with
// nothing failed and the switch is on.
func (w *importWindow) endRun(res importer.RunResult, err error) {
	w.runCancel = nil
	if w.awake != nil {
		w.awake()
		w.awake = nil
	}
	if res.HistoryErr != nil {
		log.Printf("cannot add to the import history: %v", res.HistoryErr)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("import stopped: %v", err)
	}
	out := importOutcome{
		items:    len(w.runItems),
		bytes:    res.BytesDone,
		took:     w.cx.Now().Sub(w.runStart),
		verified: w.runVerify,
		err:      err,
	}
	var card cardwatch.Volume
	onCard := false
	for _, vol := range w.v.volumes.GetUntracked() {
		if vol.Card && vol.On(w.source.GetUntracked()) {
			card, onCard = vol, true
		}
	}
	out.card = onCard
	for _, it := range w.runItems {
		switch {
		case it.failed > 0:
			out.failed++
			it.mark = importMarkFailed
		case it.done == it.files:
			if it.kind == importer.KindVideo {
				out.videos++
			} else {
				out.photos++
			}
			it.mark = importMarkDone
		default:
			it.mark = importMarkNone
		}
	}
	var newest [2]importNewest // photos', videos'
	for _, c := range res.Copied {
		k := 0
		if c.File.Kind == importer.KindVideo {
			k = 1
		}
		if newest[k].dir == "" || c.File.Day.Compare(newest[k].day) >= 0 {
			newest[k] = importNewest{filepath.Dir(c.Target), c.File.Day}
		}
	}
	dest := core.Untracked(w.cx, w.importDests)
	together := dest.Videos == "" || filepath.Clean(dest.Videos) == filepath.Clean(dest.Photos)
	out.shown = importShows(newest[0], newest[1], together)
	switch {
	case errors.Is(err, importer.ErrSourceGone):
		out.where = w.sourceName(w.source.GetUntracked())
	case errors.Is(err, importer.ErrDestGone), errors.Is(err, importer.ErrNoSpace):
		out.where = w.destName(res)
	}
	w.cx.Batch(func() {
		prog := w.runProg.GetUntracked()
		prog.current, prog.currentFile = -1, ""
		w.runProg.Set(prog)
		w.outcome.Set(out)
		w.runPhase.Set(importEnded)
		w.runRev.Update(func(n uint64) uint64 { return n + 1 })
	})
	w.v.importEnded(w)
	if err == nil && out.failed > 0 {
		failed := make(map[int]bool, out.failed)
		for i, it := range w.runItems {
			if it.failed > 0 {
				failed[i] = true
			}
		}
		w.showFailed(failed)
	} else {
		w.dropFailed()
	}
	w.plan()
	w.measureFree(core.Untracked(w.cx, w.importDests), w.v.volumes.GetUntracked())
	if err == nil && out.failed == 0 && onCard && w.eject.GetUntracked() {
		w.v.ejectCardThen(card, func(ejected bool) {
			if ejected && !w.cx.Disposed() {
				o := w.outcome.GetUntracked()
				o.ejected = true
				w.outcome.Set(o)
			}
		})
	}
	if len(res.Copied) > 0 {
		w.v.invalidateNeighbors()
	}
}

// importFacetFailed is the filter's Failed facet: while an import's result
// has failures, its chip, chosen at first, lists only what failed.
const (
	importFacetFailed pick.FacetID  = "failed"
	importFailedOpt   pick.OptionID = "failed"
)

// importFailedFacet lists the items in failed while chosen, and every item
// otherwise.
func importFailedFacet(failed map[int]bool) pick.Facet {
	return pick.Facet{
		ID:      importFacetFailed,
		Mode:    pick.ModeMulti,
		Options: []pick.OptionID{importFailedOpt},
		Default: []pick.OptionID{importFailedOpt},
		Match: func(item importer.PlannedItem, _ importer.PlannedFile, chosen pick.Chosen) bool {
			return !chosen[importFailedOpt] || failed[item.Main().ItemIndex]
		},
	}
}

// showFailed lists what failed under the Failed chip. An item imported
// before and ticked to copy again is listed under All only, so the
// browser lists All when one of those failed.
func (w *importWindow) showFailed(failed map[int]bool) {
	w.failedItems = failed
	all := false
	for _, it := range w.planned.GetUntracked() {
		if failed[it.Main().ItemIndex] && !it.HasNew() {
			all = true
		}
	}
	w.changeFilter(func(f *pick.Filter) {
		f.AddFacet(importFailedFacet(failed))
		if all {
			f.Set(pick.FacetStatus, pick.StatusAll)
		}
	})
}

// dropFailed takes the Failed chip away; the browser goes on listing what
// it listed.
func (w *importWindow) dropFailed() {
	if w.failedItems == nil {
		return
	}
	w.failedItems = nil
	w.filter.RemoveFacet(importFacetFailed)
	w.filterRev.Update(func(n uint64) uint64 { return n + 1 })
}

// hasFailed reports, tracked, whether the Failed chip shows.
func (w *importWindow) hasFailed() bool {
	w.filterRev.Get()
	return w.failedItems != nil
}

// canTryAgain reports, tracked, whether Try Again can copy what failed:
// once the plan made after the import has landed.
func (w *importWindow) canTryAgain() bool {
	return w.runPhase.Get() == importEnded && w.hasFailed() && !w.planning.Get()
}

// tryAgain copies again the files that failed, as the plan made after the
// import has them: those still to be copied.
func (w *importWindow) tryAgain() {
	if !core.Untracked(w.cx, w.canTryAgain) {
		return
	}
	var files []importer.PlannedFile
	for _, it := range w.planned.GetUntracked() {
		if !w.failedItems[it.Main().ItemIndex] {
			continue
		}
		for _, f := range it.Files {
			if w.runPaths[f.File.Path] && f.Status != importer.StatusAlreadyThere && f.Target != "" {
				files = append(files, f)
			}
		}
	}
	w.startRun(files)
}

// destName names the destination an import's last failure was in: its
// volume's name, or its folder's.
func (w *importWindow) destName(res importer.RunResult) string {
	dest := core.Untracked(w.cx, w.importDests)
	target := dest.Photos
	if n := len(res.Failed); n > 0 && res.Failed[n-1].File.Target != "" {
		target = res.Failed[n-1].File.Target
	}
	for _, vol := range w.v.volumes.GetUntracked() {
		if vol.On(target) {
			return validUTF8(vol.Name)
		}
	}
	root := dest.Photos
	if dest.Videos != "" && (target == dest.Videos || strings.HasPrefix(target, dest.Videos+string(filepath.Separator))) {
		root = dest.Videos
	}
	return validUTF8(filepath.Base(root))
}

// show opens the folder of the import's i-th Show in the main window's
// grid, and closes the window.
func (w *importWindow) show(i int) {
	shows := w.outcome.GetUntracked().shows()
	if i >= len(shows) {
		return
	}
	w.v.openDirInGrid(shows[i].dir)
	w.close()
}

// importShowText is the words on a Show that opens what.
func importShowText(cx *core.Scope, what importShowWhat) string {
	switch what {
	case showVideos:
		return locales.ImportShowVideos(cx)
	case showBoth:
		return locales.ImportShowBoth(cx)
	}
	return locales.ImportShowPhotos(cx)
}

// importShowID is the test ID of a Show that opens what, after prefix.
func importShowID(prefix string, what importShowWhat) string {
	switch what {
	case showVideos:
		return prefix + "-videos"
	case showBoth:
		return prefix + "-both"
	}
	return prefix + "-photos"
}

// runMark is the mark of a tile in the import, following it.
func (w *importWindow) runMark(it importer.PlannedItem) importMark {
	w.runRev.Get()
	if w.runPhase.Get() == importIdle || len(it.Files) == 0 {
		return importMarkNone
	}
	if r := w.runItems[it.Main().ItemIndex]; r != nil {
		return r.mark
	}
	return importMarkNone
}

// failReason says why a tile's item failed in the import, following it,
// or "" when it didn't.
func (w *importWindow) failReason(cx *core.Scope, it importer.PlannedItem) string {
	if w.runMark(it) != importMarkFailed {
		return ""
	}
	if r := w.runItems[it.Main().ItemIndex]; r != nil {
		return importFailReason(cx, r.err, r.errPath)
	}
	return importFailReason(cx, nil, "")
}

// importFailReason says in a sentence why a file failed: err, which is
// about the file read from source when it names that path.
func importFailReason(cx *core.Scope, err error, source string) string {
	var pe *fs.PathError
	switch {
	case errors.Is(err, importer.ErrVerifyMismatch):
		return locales.ImportFailVerify(cx)
	case errors.Is(err, importer.ErrNoSpace):
		return locales.ImportFailNoRoom(cx)
	case errors.Is(err, importer.ErrSourceGone):
		return locales.ImportFailSourceGone(cx)
	case errors.Is(err, importer.ErrDestGone):
		return locales.ImportFailDestGone(cx)
	case errors.As(err, &pe) && source != "" && pe.Path == source:
		switch {
		case errors.Is(err, fs.ErrPermission):
			return locales.ImportFailReadDenied(cx)
		case errors.Is(err, fs.ErrNotExist):
			return locales.ImportFailMissing(cx)
		}
		return locales.ImportFailRead(cx)
	case errors.As(err, &pe):
		if errors.Is(err, fs.ErrPermission) {
			return locales.ImportFailWriteDenied(cx)
		}
		return locales.ImportFailWrite(cx)
	}
	return locales.ImportFailCopy(cx)
}

// runMarkView is a tile's mark in the import, over its top left corner,
// where its box is otherwise: a ring while waiting, filling as its files
// are copied, a tick once copied and an exclamation mark when a file of
// it failed.
func (w *importWindow) runMarkView(cx *core.Scope, item func() importer.PlannedItem) core.Node {
	// A failed tile's mark says why on hover, and to the keyboard's focus.
	at := core.Style{Position: core.Absolute, Top: core.Pt(5), Left: core.Pt(5)}
	return core.Show{
		When: func() bool { return w.runMark(item()) == importMarkFailed },
		Then: func(cx *core.Scope) core.Node {
			return ui.Tooltip{
				TestID:   "import-run-why",
				Style:    at,
				TextFunc: func() string { return w.failReason(cx, item()) },
				Trigger:  w.runMarkDot(cx, item),
			}
		},
		Else: func(cx *core.Scope) core.Node {
			return core.View{Style: at, Children: []core.Node{w.runMarkDot(cx, item)}}
		},
	}
}

// runMarkDot is runMarkView's mark itself.
func (w *importWindow) runMarkDot(cx *core.Scope, item func() importer.PlannedItem) core.Node {
	colors := ui.ColorsOf(cx)
	mark := func() importMark { return w.runMark(item()) }
	is := func(m importMark) func() bool { return func() bool { return mark() == m } }
	filled := func() float32 {
		p := w.runProg.Get()
		i := item().Main().ItemIndex
		r := w.runItems[i]
		if r == nil || r.bytes == 0 {
			return 0
		}
		b := r.doneBytes
		if p.current == i {
			b = p.currentBytes
		}
		return min(100, 100*float32(b)/float32(r.bytes))
	}
	return core.View{
		TestID: "import-run-mark",
		Role:   core.RoleImage,
		LabelFunc: func() string {
			switch mark() {
			case importMarkWaiting:
				return locales.ImportMarkWaiting(cx)
			case importMarkCopying:
				return locales.ImportMarkCopying(cx)
			case importMarkDone:
				return locales.ImportMarkDone(cx)
			case importMarkFailed:
				return locales.ImportMarkFailed(cx)
			}
			return ""
		},
		StyleFunc: func() core.Style {
			s := core.Style{
				Width:          core.Pt(18),
				Height:         core.Pt(18),
				CornerRadius:   9,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				Shadows:        []core.BoxShadow{{Offset: core.Point{Y: 1}, Blur: 3, Color: core.RGBA(0x000000, 0.5)}},
			}
			switch mark() {
			case importMarkWaiting:
				s.Background, s.BorderWidth, s.BorderColor = core.RGBA(0x000000, 0.35), 1.5, core.RGBA(0xffffff, 0.6)
			case importMarkCopying:
				s.Background = core.RGBA(0x000000, 0.5)
			case importMarkDone:
				s.Background = colors.Up()
			case importMarkFailed:
				s.Background = colors.Danger()
			}
			return s
		},
		Children: []core.Node{
			core.Show{When: is(importMarkCopying), Then: func(*core.Scope) core.Node {
				// A ring as thick as its radius is a pie.
				return ui.ProgressRing{Value: filled, Size: 14, LineWidth: 7, Tint: func() core.Color { return colors.Accent() }}
			}},
			core.Show{When: is(importMarkDone), Then: func(*core.Scope) core.Node {
				return core.Icon{SVG: icons.Check(), Style: core.Style{Width: core.Pt(12), Height: core.Pt(12), Color: core.RGBA(0xffffff, 1)}}
			}},
			core.Show{When: is(importMarkFailed), Then: func(*core.Scope) core.Node {
				return core.Text{Content: "!", Style: core.Style{FontSize: 12, FontWeight: core.FontWeightBold, Color: core.RGBA(0xffffff, 1)}}
			}},
		},
	}
}

// runDays is each day's items in the import, following its marks.
func (w *importWindow) runDays(cx *core.Scope) *core.Memo[map[importer.Day]importDayRun] {
	return core.NewMemoFunc(cx, func() map[importer.Day]importDayRun {
		w.runRev.Get()
		if w.runPhase.Get() == importIdle {
			return nil
		}
		out := make(map[importer.Day]importDayRun)
		for _, it := range w.runItems {
			d := out[it.day]
			d.items++
			if it.kind == importer.KindVideo {
				d.videos++
			} else {
				d.photos++
			}
			switch it.mark {
			case importMarkDone:
				d.done++
			case importMarkFailed:
				d.failed++
			}
			out[it.day] = d
		}
		return out
	}, maps.Equal[map[importer.Day]importDayRun])
}

// dayRunText is what a day's header says of its items in the import: the
// file being copied and where it is among them, or once they are all
// done, that they were copied (and verified), or how many failed; "" for
// a day the import hasn't reached.
func (w *importWindow) dayRunText(cx *core.Scope, days *core.Memo[map[importer.Day]importDayRun], day importer.Day) string {
	d := days.Get()[day]
	if d.items == 0 {
		return ""
	}
	lang := i18n.Language(cx)
	if p := w.runProg.Get(); p.current >= 0 {
		if it := w.runItems[p.current]; it != nil && it.day == day {
			return locales.ImportDayCopying(cx, validUTF8(p.currentFile), i18n.FormatInteger(lang, float64(it.pos)), i18n.FormatInteger(lang, float64(d.items)))
		}
	}
	counts := importCountsText(cx, d.photos, d.videos)
	switch {
	case d.failed > 0:
		return locales.ImportDayFailed(cx, counts, i18n.FormatInteger(lang, float64(d.failed)))
	case d.done == d.items && w.runVerify:
		return locales.ImportDayVerified(cx, counts)
	case d.done == d.items:
		return locales.ImportDayCopied(cx, counts)
	case d.done > 0:
		return locales.ImportDaySomeCopied(cx, counts, i18n.FormatInteger(lang, float64(d.done)), i18n.FormatInteger(lang, float64(d.items)))
	}
	return ""
}

// progressBar is the bottom bar while an import runs: the items and bytes
// copied of all, a bar, the speed and the time left, and Stop.
func (w *importWindow) progressBar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	lang := i18n.Language(cx)
	stopping := func() bool { return w.runPhase.Get() == importStopping }
	return core.View{
		Style: importBarRow,
		Children: []core.Node{
			core.Text{
				TestID:   "import-run-count",
				MaxLines: 1,
				ContentFunc: func() string {
					p := w.runProg.Get()
					done, total := importSizes(p.bytesDone, p.bytes)
					return locales.ImportRunCount(cx, i18n.FormatInteger(lang, float64(p.itemsDone)), i18n.FormatInteger(lang, float64(p.items)), done, total)
				},
				Style: core.Style{FontSize: 13, FontVariant: core.FontTabularNums, FlexShrink: core.Shrink(0)},
			},
			ui.Progress{
				TestID: "import-run-progress",
				// Value is a percentage.
				Value: func() float32 {
					p := w.runProg.Get()
					if p.bytes == 0 {
						return 0
					}
					return 100 * float32(p.bytesDone) / float32(p.bytes)
				},
				LabelFunc: func() string { return locales.ImportKeepAwake(cx) },
				Style:     core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(40)},
			},
			core.Text{
				TestID:      "import-run-rate",
				MaxLines:    1,
				ContentFunc: func() string { return importRateText(cx, w.runProg.Get()) },
				Style:       core.Style{FontSize: 13, FontVariant: core.FontTabularNums, FlexShrink: core.Shrink(1)},
				StyleFunc:   func() core.Style { return core.Style{Color: colors.Muted()} },
			},
			ui.Button{
				TestID: "import-stop",
				TextFunc: func() string {
					if stopping() {
						return locales.ImportStopping(cx)
					}
					return locales.ImportStop(cx)
				},
				Variant:  ui.ButtonSecondary,
				Disabled: stopping,
				OnPress:  w.pressStop,
			},
		},
	}
}

// importRateText is an import's speed and the time it has left, once
// they can be told.
func importRateText(cx *core.Scope, p importProgress) string {
	if p.rate <= 0 {
		return ""
	}
	rate := locales.ImportRate(cx, importSize(int64(p.rate)))
	secs := float64(p.bytes-p.bytesDone) / p.rate
	var left string
	switch {
	case secs < 60:
		left = locales.ImportLeftSoon(cx)
	case secs < 90*60:
		left = locales.ImportLeftMinutes(cx, strconv.Itoa(int(math.Ceil(secs/60))))
	default:
		left = locales.ImportLeftHours(cx, int(math.Round(secs/3600)))
	}
	return locales.ImportRateLeft(cx, rate, left)
}

// resultBar is the bottom bar once an import ends: what it imported, or
// what stopped it, and Done and a Show for each place it went.
func (w *importWindow) resultBar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	whole := func() bool { o := w.outcome.Get(); return o.err == nil && o.failed == 0 }
	return core.View{
		Style: importBarRow,
		Children: []core.Node{
			core.View{
				TestID: "import-result-mark",
				StyleFunc: func() core.Style {
					bg := colors.Up()
					if !whole() {
						bg = colors.Warn()
					}
					return core.Style{Width: core.Pt(20), Height: core.Pt(20), CornerRadius: 10, Background: bg, AlignItems: core.AlignCenter,
						JustifyContent: core.JustifyCenter, FlexShrink: core.Shrink(0), Margin: core.Edges{Right: -6}}
				},
				Children: []core.Node{core.Show{
					When: whole,
					Then: func(*core.Scope) core.Node {
						return core.Icon{SVG: icons.Check(), Style: core.Style{Width: core.Pt(13), Height: core.Pt(13), Color: core.RGBA(0xffffff, 1)}}
					},
					Else: func(*core.Scope) core.Node {
						return core.Text{Content: "!", Style: core.Style{FontSize: 13, FontWeight: core.FontWeightBold, Color: core.RGBA(0xffffff, 1)}}
					},
				}},
			},
			core.Text{
				TestID:    "import-result",
				MaxLines:  2,
				Style:     core.Style{FontSize: 13, FontVariant: core.FontTabularNums, FlexShrink: core.Shrink(1)},
				SpansFunc: func() []core.Span { return w.resultSpans(cx, colors) },
			},
			core.View{Style: core.Style{FlexGrow: 1}},
			ui.Button{
				TestID:   "import-done",
				TextFunc: func() string { return locales.ImportDone(cx) },
				Variant:  ui.ButtonSecondary,
				OnPress:  w.close,
			},
			core.Show{
				When: w.hasFailed,
				Then: func(cx *core.Scope) core.Node {
					return ui.Button{
						TestID:   "import-try-again",
						TextFunc: func() string { return locales.ImportTryAgain(cx) },
						Variant:  ui.ButtonPrimary,
						Disabled: func() bool { return !w.canTryAgain() },
						OnPress:  w.tryAgain,
					}
				},
				Else: func(cx *core.Scope) core.Node {
					// A Show for each place the import went, the last
					// primary.
					return core.Dynamic(func(cx *core.Scope) core.Node {
						shows := w.outcome.Get().shows()
						nodes := make(core.Group, 0, len(shows))
						for i, s := range shows {
							variant := ui.ButtonPrimary
							if i < len(shows)-1 {
								variant = ui.ButtonSecondary
							}
							nodes = append(nodes, ui.Button{
								TestID:   importShowID("import-show", s.what),
								TextFunc: func() string { return importShowText(cx, s.what) },
								Variant:  variant,
								OnPress:  func() { w.show(i) },
							})
						}
						return nodes
					})
				},
			},
		},
	}
}

// resultSpans say how an import ended: what it imported, how much in how
// long, verified, and the card ejected; or how much of it was imported
// and what went wrong.
func (w *importWindow) resultSpans(cx *core.Scope, colors ui.Colors) []core.Span {
	return importResultSpans(cx, colors, w.outcome.Get(), w.sourceName(w.source.Get()))
}

// importCounts says how many photos and videos: "5 photos and 1 video".
func importCounts(cx *core.Scope, photos, videos int) string {
	switch {
	case photos > 0 && videos > 0:
		return locales.ImportCountsAnd(cx, locales.ImportPhotos(cx, photos), locales.ImportVideos(cx, videos))
	case videos > 0:
		return locales.ImportVideos(cx, videos)
	}
	return locales.ImportPhotos(cx, photos)
}

// importResultSpans say how the import o ended, from the card or folder
// named source.
func importResultSpans(cx *core.Scope, colors ui.Colors, o importOutcome, source string) []core.Span {
	lang := i18n.Language(cx)
	strong := core.Style{Color: colors.Text(), FontWeight: core.FontWeightSemibold}
	muted := core.Style{Color: colors.Muted()}
	some := locales.ImportResultSome(cx, i18n.FormatInteger(lang, float64(o.photos+o.videos)), i18n.FormatInteger(lang, float64(o.items)))
	someImported := locales.ImportResultImported(cx, some)
	switch {
	case errors.Is(o.err, context.Canceled):
		return []core.Span{{Content: locales.ImportResultStopped(cx), Style: strong}, {Content: someImported, Style: muted}}
	case errors.Is(o.err, importer.ErrSourceGone), errors.Is(o.err, importer.ErrDestGone):
		return []core.Span{{Content: locales.ImportResultGone(cx, o.where), Style: strong}, {Content: someImported, Style: muted}}
	case errors.Is(o.err, importer.ErrNoSpace):
		return []core.Span{{Content: locales.ImportResultFull(cx, o.where), Style: strong}, {Content: someImported, Style: muted}}
	case o.err != nil:
		return []core.Span{{Content: locales.ImportResultFailedRun(cx), Style: strong}, {Content: someImported, Style: muted}}
	case o.failed > 0:
		failed := locales.ImportResultFailedIn(cx, i18n.FormatInteger(lang, float64(o.failed)), source)
		if o.card {
			failed = locales.ImportResultFailedOnCard(cx, i18n.FormatInteger(lang, float64(o.failed)))
		}
		return []core.Span{
			{Content: someImported, Style: strong},
			{Content: failed, Style: muted},
		}
	}
	spans := []core.Span{
		{Content: locales.ImportResultImported(cx, importCounts(cx, o.photos, o.videos)), Style: strong},
		{Content: locales.ImportResultSize(cx, importSize(o.bytes), importDuration(cx, o.took)), Style: muted},
	}
	if o.verified {
		spans = append(spans, core.Span{Content: locales.ImportResultVerified(cx), Style: muted})
	}
	if o.ejected {
		spans = append(spans, core.Span{Content: locales.ImportResultEjected(cx), Style: muted})
	}
	return spans
}

// importSize writes a size to a tenth of its unit, "15.9 GB", and whole
// past a hundred, "629 MB".
func importSize(n int64) string {
	num, unit := importSizeIn(n, importUnit(n))
	return num + " " + unit
}

// importSizes writes a part of a size and the size, the part in the
// size's unit: "6.1", "15.9 GB".
func importSizes(part, whole int64) (string, string) {
	u := importUnit(whole)
	p, _ := importSizeIn(part, u)
	return p, importSize(whole)
}

// importUnit is the unit n is written in: 1000 to the power of it.
func importUnit(n int64) int {
	u := 0
	for f := float64(n); f >= 1000 && u < 4; f /= 1000 {
		u++
	}
	return u
}

// importSizeIn writes n in unit u.
func importSizeIn(n int64, u int) (string, string) {
	units := [...]string{"bytes", "KB", "MB", "GB", "TB"}
	f := float64(n) / math.Pow(1000, float64(u))
	if u == 0 || n == 0 || f >= 100 {
		return strconv.FormatFloat(math.Round(f), 'f', 0, 64), units[u]
	}
	return strconv.FormatFloat(f, 'f', 1, 64), units[u]
}

// importDuration writes how long an import took: "12 s", "5 min 20 s",
// "1 h 5 min"; under a second is "1 s".
func importDuration(cx *core.Scope, d time.Duration) string {
	s := max(int(d.Round(time.Second)/time.Second), 1)
	switch {
	case s < 60:
		return locales.ImportSeconds(cx, strconv.Itoa(s))
	case s < 3600:
		return locales.ImportMinutes(cx, strconv.Itoa(s/60), strconv.Itoa(s%60))
	}
	return locales.ImportHours(cx, strconv.Itoa(s/3600), strconv.Itoa(s%3600/60))
}
