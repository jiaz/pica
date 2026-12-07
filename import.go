package main

import (
	"cmp"
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/importer"
	"github.com/jiaz/pica/internal/pick"
	"github.com/jiaz/pica/locales"
)

// The Import window lists what a camera card or a folder holds, by the
// day it was shot, for picking what to copy. It opens from File › Import…
// and from a card's row in the Devices section, as Settings does: its own
// window, or a dialog in the main window where the platform opens none.
// Nothing of it runs until it opens.

// importWindowKey finds the Import window when it is open already.
const importWindowKey = "import"

// maxImportFolders is how many chosen folders the source popup remembers.
const maxImportFolders = 5

// importScan reads a source into items; tests replace it to hold a read
// open or fail it.
var importScan = importer.Scan

// quickLook shows the system's preview panel on files; tests replace it,
// since a headless window has none.
var quickLook = desktop.QuickLook

// closeImportWindow asks the platform to close the Import window; tests
// replace it, since a headless second window records the request and stays.
var closeImportWindow = desktop.CloseWindow

// importPhase is what the Import window's browser shows.
type importPhase uint8

const (
	importNoSource importPhase = iota // nothing chosen: how to choose
	importReading                     // reading the source, with its progress
	importReady                       // the source's days and tiles
	importFailed                      // the source can't be read
	importGone                        // the source's volume was unmounted
)

// importWindow is the Import window's state. It lives in a scope of the
// viewer's own, which the viewer holds while the window is open and while
// an import runs, so closing the window during a run leaves the run going
// and opening it again shows the run.
type importWindow struct {
	v   *viewer
	cx  *core.Scope
	src *sources // the browser's thumbnails, apart from the viewer's
	// win is the open window's scope, for what shows in the window (a
	// folder picker, Quick Look); nil while the window is closed.
	win *core.Scope

	folders    *core.Persisted[[]string] // import.sources: chosen folders, newest first
	subfolders *core.Persisted[bool]     // import.subfolders
	tileSize   *core.Persisted[float64]  // import.tileSize

	photoDests *core.Persisted[[]string] // import.photoDestinations: chosen Photos folders, newest first
	videoDest  *core.Persisted[string]   // import.videoDestination: "" with the photos
	layoutName *core.Persisted[string]   // import.layout: importLayoutYearDate, …
	folderName *core.Persisted[string]   // import.folderName: the one folder's name

	// The popups' states, for Escape to close one before the browser's
	// binding of the key clears the highlight.
	sourceMenuOpen *core.Signal[bool]
	photosMenuOpen *core.Signal[bool]
	videosMenuOpen *core.Signal[bool]
	layoutMenuOpen *core.Signal[bool]

	// source is the folder or card root read; "" while none is chosen.
	source *core.Signal[string]
	// sourceVolume is the mount point under /Volumes the source is on,
	// or "" for a folder on the system's disk.
	sourceVolume string
	// existing are the remembered folders found on disk, checked off the
	// main thread as the window opens; checked says they were.
	existing *core.Signal[[]string]
	checked  *core.Signal[bool]
	resolved bool

	phase    *core.Signal[importPhase]
	progress *core.Signal[importer.ScanProgress]
	items    *core.Signal[[]importer.Item] // all the source holds: by day, then time, then name

	// planned is the items judged against the destinations and the
	// history, in the items' order: nil until a read's first plan lands.
	planned    *core.Signal[[]importer.PlannedItem]
	planGen    int // the plan in progress, so a late result of an earlier one is dropped
	planCancel context.CancelFunc
	planning   *core.Signal[bool]       // a plan is running, whose targets the next import takes
	history    func() *importer.History // loaded once, off the main thread
	free       *core.Signal[[]importFree]
	freeGen    int
	// set is what would be imported: the files ticked and listed, and not
	// already there; banner is what keeps it from being imported.
	set    *core.Memo[[]importer.PlannedFile]
	banner *core.Memo[importBanner]

	// listed is what the browser lists: the planned items the filter
	// lets through, in the items' order; ids are their main files.
	listed *core.Signal[[]importer.PlannedItem]
	ids    []string
	// filter is the filter bar's choices, for the window's life;
	// filterRev counts its changes.
	filter    *pick.Filter
	filterRev *core.Signal[uint64]
	// marks are the ticks, by main file's fingerprint: everything new
	// once a read's first plan lands (marked), reset by the next read.
	// marksRev counts their changes.
	marks    pick.Marks
	marked   bool
	marksRev *core.Signal[uint64]

	// hl is the highlighted tiles, by their main file; hlRev counts its
	// changes, for what shows it to follow.
	hl    pick.Highlight[string]
	hlRev *core.Signal[uint64]

	gen    int // the read in progress, so a late result of an earlier one is dropped
	cancel context.CancelFunc

	importRunState
}

// openImport opens the Import window, or brings it forward. A card's root
// in source makes the card the source; with none, an open window keeps
// its source and a new one takes the card that is in, else the folder
// chosen last.
func (v *viewer) openImport(source string) {
	v.closeMenus()
	v.dismissCardPill()
	v.startVolumeWatch()
	if w := v.imp; w != nil {
		if source != "" {
			w.choose(source)
		}
		if v.importModal.GetUntracked() {
			return
		}
	}
	v.importStart = source
	win := desktop.OpenWindow(v.cx, desktop.WindowOptions{
		Key:    importWindowKey,
		Title:  locales.ImportTitle(v.cx),
		Width:  1010,
		Height: 680,
		Parent: desktop.CurrentWindow(v.cx),
		Constraints: desktop.WindowConstraints{
			MinWidth:  720,
			MinHeight: 460,
		},
	}, v.importWindowView)
	if win == nil {
		v.importModal.Set(true)
	}
}

// newImportWindow builds the window's state in cx, a scope of the viewer's
// own, and starts on start or the source the window finds itself.
func (v *viewer) newImportWindow(cx *core.Scope, start string) *importWindow {
	w := &importWindow{
		v:          v,
		cx:         cx,
		src:        newSources(cx),
		folders:    core.NewPersisted[[]string](cx, "import.sources", nil, core.PersistOptions{}),
		subfolders: core.NewPersisted(cx, "import.subfolders", true, core.PersistOptions{}),
		tileSize:   core.NewPersisted(cx, "import.tileSize", importTileDefault, core.PersistOptions{}),
		photoDests: core.NewPersisted[[]string](cx, "import.photoDestinations", nil, core.PersistOptions{}),
		videoDest:  core.NewPersisted(cx, "import.videoDestination", "", core.PersistOptions{}),
		layoutName: core.NewPersisted(cx, "import.layout", importLayoutYearDate, core.PersistOptions{}),
		folderName: core.NewPersisted(cx, "import.folderName", "", core.PersistOptions{}),
		source:     core.NewSignal(cx, ""),
		existing:   core.NewSignalFunc(cx, []string(nil), slices.Equal[[]string]),
		checked:    core.NewSignal(cx, false),
		phase:      core.NewSignal(cx, importNoSource),
		progress:   core.NewSignal(cx, importer.ScanProgress{}),

		sourceMenuOpen: core.NewSignal(cx, false),
		photosMenuOpen: core.NewSignal(cx, false),
		videosMenuOpen: core.NewSignal(cx, false),
		layoutMenuOpen: core.NewSignal(cx, false),
		items:          core.NewSignalFunc(cx, []importer.Item(nil), func(a, b []importer.Item) bool { return len(a) == 0 && len(b) == 0 }),
		planned:        core.NewSignalFunc(cx, []importer.PlannedItem(nil), func(a, b []importer.PlannedItem) bool { return len(a) == 0 && len(b) == 0 }),
		planning:       core.NewSignal(cx, false),
		free:           core.NewSignalFunc(cx, []importFree(nil), slices.Equal[[]importFree]),
		listed:         core.NewSignalFunc(cx, []importer.PlannedItem(nil), func(a, b []importer.PlannedItem) bool { return len(a) == 0 && len(b) == 0 }),
		filter:         pick.DefaultFilter(),
		filterRev:      core.NewSignal(cx, uint64(0)),
		marksRev:       core.NewSignal(cx, uint64(0)),
		hlRev:          core.NewSignal(cx, uint64(0)),
	}
	v.imp = w
	cx.Cleanup(func() {
		w.stop()
		w.stopRun()
		if v.imp == w {
			v.imp = nil
		}
	})
	w.checkFolders()
	w.startTo()
	w.startOptions()
	if start != "" {
		w.choose(start)
	} else {
		// The card that is in, else the folder chosen last: once the
		// volumes are listed and the remembered folders checked.
		cx.Effect(func() {
			if w.resolved || !v.volumesListed.Get() || !w.checked.Get() {
				return
			}
			w.resolved = true
			core.Untracked(cx, func() struct{} {
				if cards := v.cards(); len(cards) > 0 {
					w.choose(cards[0].Path)
				} else if existing := w.existing.Get(); len(existing) > 0 {
					w.choose(existing[0])
				}
				return struct{}{}
			})
		})
	}
	// A card going out stops its read and says so; coming back, it is
	// read again.
	cx.Effect(func() {
		vols := v.volumes.Get()
		core.Untracked(cx, func() struct{} {
			w.followVolumes(vols)
			return struct{}{}
		})
	})
	return w
}

// checkFolders finds which remembered folders are still there, off the
// main thread, since a folder on a share that went away can keep a stat
// waiting.
func (w *importWindow) checkFolders() {
	folders := slices.Clone(w.folders.GetUntracked())
	go func() {
		var existing []string
		for _, f := range folders {
			if st, err := os.Stat(f); err == nil && st.IsDir() {
				existing = append(existing, f)
			}
		}
		w.cx.Post(func() {
			w.cx.Batch(func() {
				w.existing.Set(existing)
				w.checked.Set(true)
			})
		})
	}()
}

// choose makes path the source and reads it. A folder other than a card's
// root goes first among the remembered ones.
func (w *importWindow) choose(path string) {
	if w.locked() {
		return
	}
	path = filepath.Clean(path)
	w.resolved = true
	if !w.isCardRoot(path) {
		next := append([]string{path}, slices.DeleteFunc(slices.Clone(w.folders.GetUntracked()), func(f string) bool { return f == path })...)
		if len(next) > maxImportFolders {
			next = next[:maxImportFolders]
		}
		_ = w.folders.Set(next)
		existing := append([]string{path}, slices.DeleteFunc(slices.Clone(w.existing.GetUntracked()), func(f string) bool { return f == path })...)
		if len(existing) > maxImportFolders {
			existing = existing[:maxImportFolders]
		}
		w.existing.Set(existing)
	}
	w.sourceVolume = ""
	for _, vol := range w.v.volumes.GetUntracked() {
		if vol.On(path) {
			w.sourceVolume = vol.Path
		}
	}
	w.source.Set(path)
	w.read()
}

// isCardRoot reports whether path is the root of a card that is in.
func (w *importWindow) isCardRoot(path string) bool {
	return slices.ContainsFunc(w.v.volumes.GetUntracked(), func(vol cardwatch.Volume) bool {
		return vol.Card && vol.Path == path
	})
}

// setSubfolders switches reading below the source's own folder, and reads
// it again.
func (w *importWindow) setSubfolders(on bool) {
	if w.locked() || w.subfolders.GetUntracked() == on {
		return
	}
	_ = w.subfolders.Set(on)
	w.read()
}

// pickFolder asks for any folder to read, on a card or anywhere.
func (w *importWindow) pickFolder() {
	if w.win == nil || w.locked() {
		return
	}
	w.win.PickDirectories(core.PickDirectoriesOptions{
		Title: locales.ImportChooseFolderTitle(w.cx),
	}, func(dirs []core.Directory, err error) {
		if err == nil && len(dirs) > 0 && dirs[0].Path != "" {
			w.choose(dirs[0].Path)
		}
	})
}

// followVolumes takes the volumes mounted now: the source's going away
// stops its read and says so, and its coming back reads it again. While
// an import runs, or says how it ended, the browser stays as it is: the
// run notices a card pulled out itself, and a card ejected after it is
// gone as expected.
func (w *importWindow) followVolumes(vols []cardwatch.Volume) {
	if w.sourceVolume == "" || w.runPhase.GetUntracked() != importIdle {
		return
	}
	switch in := mounted(vols, w.sourceVolume); {
	case !in && w.phase.GetUntracked() != importGone:
		w.stop()
		w.gen++
		w.cx.Batch(func() {
			w.setItems(nil)
			w.phase.Set(importGone)
		})
	case in && w.phase.GetUntracked() == importGone:
		w.read()
	}
}

// read reads the source again from the start, dropping what an earlier
// read found or is still finding. Progress comes at most once a frame.
func (w *importWindow) read() {
	w.stop()
	w.gen++
	gen := w.gen
	root := w.source.GetUntracked()
	if root == "" {
		w.cx.Batch(func() {
			w.setItems(nil)
			w.phase.Set(importNoSource)
		})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	opts := importer.ScanOptions{Subfolders: w.subfolders.GetUntracked()}
	w.cx.Batch(func() {
		w.setItems(nil)
		w.progress.Set(importer.ScanProgress{})
		w.phase.Set(importReading)
	})
	var (
		mu      sync.Mutex
		latest  importer.ScanProgress
		pending atomic.Bool
	)
	progress := func(p importer.ScanProgress) {
		mu.Lock()
		latest = p
		mu.Unlock()
		if pending.Swap(true) {
			return
		}
		w.cx.Post(func() {
			pending.Store(false)
			mu.Lock()
			p := latest
			mu.Unlock()
			if gen == w.gen {
				w.progress.Set(p)
			}
		})
	}
	go func() {
		items, err := importScan(ctx, root, opts, progress)
		if err == nil {
			sortImportItems(items)
		}
		w.cx.Post(func() {
			if gen != w.gen {
				return
			}
			w.cancel = nil
			cancel()
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					log.Printf("cannot read %s for import: %v", root, err)
				}
				w.phase.Set(importFailed)
				return
			}
			// The browser shows once the items are judged, or at once
			// when there are none.
			w.cx.Batch(func() {
				w.setItems(items)
				if len(items) == 0 {
					w.phase.Set(importReady)
				}
			})
			w.plan()
		})
	}()
}

// setItems takes what a read found, unjudged, unticked and listing none
// of it until its first plan lands.
func (w *importWindow) setItems(items []importer.Item) {
	w.items.Set(items)
	w.planned.Set(nil)
	w.marks, w.marked = pick.Marks{}, false
	w.marksRev.Update(func(n uint64) uint64 { return n + 1 })
	w.relist()
}

// takePlan takes a plan of the items: a read's first ticks everything
// new, and a later one keeps every tick but those of items now wholly at
// their targets.
func (w *importWindow) takePlan(planned []importer.PlannedItem) {
	if !w.marked {
		w.marks, w.marked = pick.DefaultMarks(planned), true
	} else {
		// Files the same to the byte share a fingerprint, and so a mark.
		canCopy := make(map[importer.Fingerprint]bool, len(planned))
		for _, it := range planned {
			if it.CanCopy() {
				canCopy[it.Fingerprint()] = true
			}
		}
		for _, it := range planned {
			if !canCopy[it.Fingerprint()] {
				w.marks.SetTicked(it.Fingerprint(), false)
			}
		}
	}
	w.planned.Set(planned)
	w.marksRev.Update(func(n uint64) uint64 { return n + 1 })
	w.relist()
}

// relist lists what the filter lets through of the planned items, or
// while an import runs and says how it ended, until the filter changes,
// what was listed as it started; and keeps the highlight to it.
func (w *importWindow) relist() {
	planned := w.planned.GetUntracked()
	var listed []importer.PlannedItem
	if w.runList != nil {
		for _, i := range w.runList {
			if i >= 0 && i < len(planned) {
				listed = append(listed, planned[i])
			}
		}
	} else {
		listed = w.filter.List(planned)
	}
	w.ids = make([]string, len(listed))
	for i, it := range listed {
		w.ids[i] = it.Item.Main().Path
	}
	w.listed.Set(listed)
	w.highlight(func(h *pick.Highlight[string]) {
		if len(w.ids) == 0 {
			h.Clear()
		} else {
			h.Prune(w.ids)
		}
	})
}

// changeFilter changes the filter bar's choices and lists again. The
// ticks stay as they are. While an import runs the bar doesn't change.
func (w *importWindow) changeFilter(change func(f *pick.Filter)) {
	if w.running() {
		return
	}
	w.cx.Batch(func() {
		w.runList = nil
		change(w.filter)
		w.filterRev.Update(func(n uint64) uint64 { return n + 1 })
		w.relist()
	})
}

// changeMarks changes the ticks.
func (w *importWindow) changeMarks(change func(m *pick.Marks)) {
	change(&w.marks)
	w.marksRev.Update(func(n uint64) uint64 { return n + 1 })
}

// isTicked reports whether it is ticked, following the ticks: never an
// item wholly at its target.
func (w *importWindow) isTicked(it importer.PlannedItem) bool {
	w.marksRev.Get()
	return it.CanCopy() && w.marks.IsTicked(it.Fingerprint())
}

// tickAt ticks or unticks the listed item at index, as its box does: a
// highlighted one takes every highlighted item with it, to the opposite
// of its own state; any other only itself. An item wholly at its target
// has no tick to change.
func (w *importWindow) tickAt(index int) {
	listed := w.listed.GetUntracked()
	if w.locked() || index < 0 || index >= len(listed) || !listed[index].CanCopy() {
		return
	}
	target := listed[index]
	next := !w.marks.IsTicked(target.Fingerprint())
	items := []importer.PlannedItem{target}
	if w.hl.Has(target.Item.Main().Path) {
		items = items[:0]
		for i, id := range w.ids {
			if w.hl.Has(id) {
				items = append(items, listed[i])
			}
		}
	}
	w.changeMarks(func(m *pick.Marks) { m.SetTickedItems(items, next) })
}

// tickFocused ticks or unticks from the tile the highlight last moved to,
// as its box does.
func (w *importWindow) tickFocused() {
	w.tickAt(w.focused())
}

// tickAll ticks or unticks everything listed.
func (w *importWindow) tickAll(on bool) {
	if w.locked() {
		return
	}
	planned := w.planned.GetUntracked()
	w.changeMarks(func(m *pick.Marks) {
		if on {
			m.TickAll(planned, w.filter)
		} else {
			m.UntickAll(planned, w.filter)
		}
	})
}

// tickDay ticks or unticks what is listed of day.
func (w *importWindow) tickDay(day importer.Day, on bool) {
	if w.locked() {
		return
	}
	planned := w.planned.GetUntracked()
	w.changeMarks(func(m *pick.Marks) { m.TickDay(planned, w.filter, day, on) })
}

// highlight changes the highlight.
func (w *importWindow) highlight(change func(h *pick.Highlight[string])) {
	change(&w.hl)
	w.hlRev.Update(func(n uint64) uint64 { return n + 1 })
}

// highlighted reports whether the item whose main file is id is
// highlighted, following the highlight.
func (w *importWindow) highlighted(id string) bool {
	w.hlRev.Get()
	return w.hl.Has(id)
}

// highlightedCount is how many items are highlighted, following them.
func (w *importWindow) highlightedCount() int {
	w.hlRev.Get()
	return w.hl.Len()
}

// focused is the listed index of the item the highlight last moved to,
// or -1.
func (w *importWindow) focused() int {
	if id, ok := w.hl.Focus(); ok {
		return slices.Index(w.ids, id)
	}
	return -1
}

// press highlights the item at index as a click with mods does: alone,
// as the end of a range from the anchor with Shift, or in or out of the
// highlight with Command (Control off macOS).
func (w *importWindow) press(index int, mods core.Modifiers) {
	if index < 0 || index >= len(w.ids) {
		return
	}
	id := w.ids[index]
	toggle := mods.Platform
	if runtime.GOOS != "darwin" {
		toggle = mods.Control
	}
	w.highlight(func(h *pick.Highlight[string]) {
		switch {
		case mods.Shift:
			h.ShiftClick(w.ids, id)
		case toggle:
			h.CommandClick(w.ids, id)
		default:
			h.Click(w.ids, id)
		}
	})
}

// preview opens Quick Look on the listed items' main files, at the one
// highlighted last, or the first.
func (w *importWindow) preview() {
	if len(w.ids) == 0 || w.win == nil {
		return
	}
	quickLook(w.win, slices.Clone(w.ids), max(w.focused(), 0))
}

// stop cancels the read and the plan in progress.
func (w *importWindow) stop() {
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
	w.stopPlan()
}

// close closes the window, or its dialog.
func (w *importWindow) close() {
	if w.v.importModal.GetUntracked() {
		w.v.importModal.Set(false)
		return
	}
	if w.win != nil {
		closeImportWindow(w.win)
	}
}

// closeMenus closes the popup that is open, reporting whether one was.
func (w *importWindow) closeMenus() bool {
	for _, open := range []*core.Signal[bool]{w.sourceMenuOpen, w.photosMenuOpen, w.videosMenuOpen, w.layoutMenuOpen} {
		if open.GetUntracked() {
			open.Set(false)
			return true
		}
	}
	return false
}

// sortImportItems puts items in the order the browser lists them: by day
// shot, oldest first, then by time, then by name.
func sortImportItems(items []importer.Item) {
	slices.SortStableFunc(items, func(a, b importer.Item) int {
		if c := a.Day.Compare(b.Day); c != 0 {
			return c
		}
		if c := a.Taken.Compare(b.Taken); c != 0 {
			return c
		}
		return cmp.Compare(a.Main().Path, b.Main().Path)
	})
}

// importSourceName is how the window names its source: a card's volume
// name, or a folder's own name.
func (w *importWindow) sourceName(path string) string {
	for _, vol := range w.v.volumes.Get() {
		if vol.Path == path {
			return validUTF8(vol.Name)
		}
	}
	return validUTF8(filepath.Base(path))
}

// importPlace says where a folder is, as its parent's path: under the home
// folder from "~", on a volume from the volume's name, else from "/".
func importPlace(path, sep string) string {
	parent := filepath.Dir(filepath.Clean(path))
	var parts []string
	if home, err := os.UserHomeDir(); err == nil && home != "" && (parent == home || strings.HasPrefix(parent, home+string(filepath.Separator))) {
		rel, _ := filepath.Rel(home, parent)
		parts = append([]string{"~"}, splitPath(rel)...)
	} else if rel, ok := strings.CutPrefix(parent, "/Volumes/"); ok {
		parts = splitPath(rel)
	} else {
		parts = splitPath(strings.TrimPrefix(parent, "/"))
		if len(parts) == 0 {
			return "/"
		}
		parts[0] = "/" + parts[0]
	}
	return validUTF8(strings.Join(parts, sep))
}

func splitPath(rel string) []string {
	if rel == "" || rel == "." {
		return nil
	}
	return strings.Split(rel, string(filepath.Separator))
}

// importDialog is the Import window's content in a dialog over the main
// window, where the platform opens no windows of the app's.
func (v *viewer) importDialog(cx *core.Scope) core.Node {
	return ui.Dialog{
		TestID:       "import-dialog",
		Open:         v.importModal.Get,
		OnOpenChange: func(open bool, _ base.Reason) { v.importModal.Set(open) },
		TitleFunc:    func() string { return locales.ImportTitle(cx) },
		Style:        core.Style{Width: core.Pct(92), Height: core.Pct(88)},
		Children: []core.Node{core.Show{
			When: v.importModal.Get,
			Then: func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(360)}, Children: []core.Node{v.importContent(cx)}}
			},
		}},
	}
}
