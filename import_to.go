package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/internal/importer"
	"github.com/jiaz/pica/locales"
)

// Where an import goes: the Import window's To section (the Photos and
// Videos folders, how they are organized, and the room left on them), and
// the plan that judges every item read against them and the import
// history, made off the main thread.

// maxImportDestinations is how many chosen Photos folders the popup
// remembers.
const maxImportDestinations = 5

// importHistoryFile is the import history, in the app's data folder: the
// fingerprint of every file imported, so a file deleted after it was
// imported doesn't come back as new.
const importHistoryFile = "import-history.txt"

// The layouts, as import.layout names them.
const (
	importLayoutYearDate = "yearDate" // 2026/2026-12-06, the default
	importLayoutDate     = "date"     // 2026-12-06
	importLayoutFolder   = "folder"   // one folder, named in import.folderName
)

// importPlan plans items against destinations; tests replace it to hold a
// plan open or time it.
var importPlan = importer.Plan

// importHistoryPath is where the import history is kept; tests move it.
var importHistoryPath = func(cx *core.Scope) string {
	if dir := cx.DataDir(); dir != "" {
		return filepath.Join(dir, importHistoryFile)
	}
	return ""
}

// importToday is the day the Organize popup's examples show; tests fix it.
var importToday = func() importer.Day { return importer.DayOf(time.Now()) }

// importFreeBytes reads the room left on the volume a folder is on; tests
// replace it.
var importFreeBytes = importer.FreeBytes

// importFree is the room left on one volume a destination is on.
type importFree struct {
	mount  string // its mount point, "/" for the startup disk
	volume string // its name; "" when it can't be told
	bytes  int64
}

// importDests is where photos and videos go, following the choices.
func (w *importWindow) importDests() importer.Destinations {
	var d importer.Destinations
	if dests := w.photoDests.Get(); len(dests) > 0 {
		d.Photos = dests[0]
	}
	d.Videos = w.videoDest.Get()
	return d
}

// importLayout is how photos and videos are organized under their
// folders, following the choice. A folder's name is one folder: a
// separator in it is taken as a dash, and "." or ".." as no name.
func (w *importWindow) importLayout() importer.Layout {
	switch w.layoutName.Get() {
	case importLayoutDate:
		return importer.Layout{Kind: importer.LayoutDate}
	case importLayoutFolder:
		name := strings.TrimSpace(strings.NewReplacer("/", "-", `\`, "-").Replace(w.folderName.Get()))
		if name == "." || name == ".." {
			name = ""
		}
		return importer.Layout{Kind: importer.LayoutFolder, FolderName: name}
	}
	return importer.Layout{Kind: importer.LayoutYearDate}
}

// startTo loads the history and follows the destinations and the layout:
// planning again when one changes, and reading the room left on them.
func (w *importWindow) startTo() {
	path := importHistoryPath(w.cx)
	w.history = sync.OnceValue(func() *importer.History {
		h, err := importer.LoadHistory(path)
		if err != nil {
			log.Printf("cannot read the import history %s: %v", path, err)
			return nil
		}
		return h
	})
	type inputs struct {
		dest   importer.Destinations
		layout importer.Layout
	}
	planned := core.NewMemo(w.cx, func() inputs { return inputs{w.importDests(), w.importLayout()} })
	first := true
	w.cx.Effect(func() {
		planned.Get()
		if first {
			first = false
			return
		}
		core.Untracked(w.cx, func() struct{} {
			w.plan()
			return struct{}{}
		})
	})
	w.cx.Effect(func() {
		dest := w.importDests()
		vols := w.v.volumes.Get()
		core.Untracked(w.cx, func() struct{} {
			w.measureFree(dest, vols)
			return struct{}{}
		})
	})
}

// plan judges the items read against the destinations, the layout and the
// history, off the main thread, cancelling a plan still running. A folder
// that can't be read leaves the items judged by the history alone. The
// first plan after a read ticks what is new and shows the browser; while
// a later one runs, the list and the ticks stay as they are.
func (w *importWindow) plan() {
	w.stopPlan()
	items := w.items.GetUntracked()
	if len(items) == 0 {
		w.planning.Set(false)
		return
	}
	w.planning.Set(true)
	gen := w.planGen
	ctx, cancel := context.WithCancel(context.Background())
	w.planCancel = cancel
	dest := core.Untracked(w.cx, w.importDests)
	layout := core.Untracked(w.cx, w.importLayout)
	history := w.history
	go func() {
		hist := history()
		planned, err := importPlan(ctx, items, dest, layout, hist)
		if err != nil && ctx.Err() == nil {
			log.Printf("cannot plan an import into %s: %v", dest.Photos, err)
			planned, err = importPlan(ctx, items, importer.Destinations{}, layout, hist)
		}
		w.cx.Post(func() {
			if gen != w.planGen {
				return
			}
			w.planCancel = nil
			cancel()
			w.planning.Set(false)
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					log.Printf("cannot plan an import: %v", err)
				}
				return
			}
			w.cx.Batch(func() {
				w.takePlan(planned)
				if w.phase.GetUntracked() == importReading {
					w.phase.Set(importReady)
				}
			})
			if onImportPlanned != nil {
				onImportPlanned(len(planned))
			}
		})
	}()
}

// stopPlan cancels the plan running, and drops its result.
func (w *importWindow) stopPlan() {
	w.planGen++
	if w.planCancel != nil {
		w.planCancel()
		w.planCancel = nil
	}
}

// measureFree reads the room left where photos and videos go, off the main
// thread, since a share that stopped answering can keep a statfs waiting:
// one line a volume, none for a folder that isn't there.
func (w *importWindow) measureFree(dest importer.Destinations, vols []cardwatch.Volume) {
	w.freeGen++
	gen := w.freeGen
	roots := []string{dest.Photos, dest.Videos}
	go func() {
		var lines []importFree
		var seen []string
		for _, root := range roots {
			if root == "" {
				continue
			}
			mount, name := importVolumeOf(root, vols)
			if slices.Contains(seen, mount) {
				continue
			}
			n, err := importFreeBytes(root)
			if err != nil {
				continue
			}
			seen = append(seen, mount)
			lines = append(lines, importFree{mount: mount, volume: name, bytes: n})
		}
		w.cx.Post(func() {
			if gen == w.freeGen {
				w.free.Set(lines)
			}
		})
	}()
}

// importVolumeOf is the mount point and name of the volume path is on: a
// volume under /Volumes, or the startup disk.
func importVolumeOf(path string, vols []cardwatch.Volume) (mount, name string) {
	for _, vol := range vols {
		if vol.On(path) {
			return vol.Path, validUTF8(vol.Name)
		}
	}
	return "/", startupDiskName()
}

// startupDiskName is the startup disk's name, as Finder shows it: macOS
// links /Volumes/<name> to "/". It is "" where there is no such link.
var startupDiskName = sync.OnceValue(func() string {
	entries, err := os.ReadDir("/Volumes")
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.Type()&os.ModeSymlink == 0 {
			continue
		}
		if to, err := os.Readlink(filepath.Join("/Volumes", e.Name())); err == nil && to == "/" {
			return validUTF8(e.Name())
		}
	}
	return ""
})

// setPhotos makes path the Photos folder, first among the remembered ones.
func (w *importWindow) setPhotos(path string) {
	if w.locked() {
		return
	}
	path = filepath.Clean(path)
	next := append([]string{path}, slices.DeleteFunc(slices.Clone(w.photoDests.GetUntracked()), func(p string) bool { return p == path })...)
	if len(next) > maxImportDestinations {
		next = next[:maxImportDestinations]
	}
	_ = w.photoDests.Set(next)
}

// pickPhotos asks for a Photos folder.
func (w *importWindow) pickPhotos() {
	if w.win == nil || w.locked() {
		return
	}
	w.win.PickDirectories(core.PickDirectoriesOptions{
		Title: locales.ImportChoosePhotosTitle(w.cx),
	}, func(dirs []core.Directory, err error) {
		if err == nil && len(dirs) > 0 && dirs[0].Path != "" {
			w.setPhotos(dirs[0].Path)
		}
	})
}

// pickVideos asks for a Videos folder.
func (w *importWindow) pickVideos() {
	if w.win == nil || w.locked() {
		return
	}
	w.win.PickDirectories(core.PickDirectoriesOptions{
		Title: locales.ImportChooseVideosTitle(w.cx),
	}, func(dirs []core.Directory, err error) {
		if err == nil && len(dirs) > 0 && dirs[0].Path != "" {
			w.setVideos(filepath.Clean(dirs[0].Path))
		}
	})
}

// setVideos makes path the Videos folder; "" puts videos with the photos.
func (w *importWindow) setVideos(path string) {
	if !w.locked() {
		_ = w.videoDest.Set(path)
	}
}

// setLayout makes name how photos and videos are organized.
func (w *importWindow) setLayout(name string) {
	if !w.locked() {
		_ = w.layoutName.Set(name)
	}
}

// hasVideos reports whether the source holds a video, following its read.
func (w *importWindow) hasVideos() bool {
	return slices.ContainsFunc(w.items.Get(), func(it importer.Item) bool { return it.Kind == importer.KindVideo })
}

// dayTarget is where a day's files land, as a header shows it: the folder
// under the destination, or the destination's own name when they land in
// it; "" while no Photos folder is chosen.
func (w *importWindow) dayTarget(day importer.Day) string {
	dest := w.importDests()
	if dest.Photos == "" {
		return ""
	}
	if sub := w.importLayout().Subdir(day); sub != "" {
		return validUTF8(filepath.ToSlash(sub))
	}
	return validUTF8(filepath.Base(dest.Photos))
}

// importDestLabel names a destination folder in its popup: its path under
// the home folder, a volume or "/", as "Pictures › Camera", shortened to
// "Assets › … › Photos" past two folders.
func importDestLabel(path string) string {
	p := filepath.Clean(path)
	var parts []string
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home+string(filepath.Separator)) {
		rel, _ := filepath.Rel(home, p)
		parts = splitPath(rel)
	} else if rel, ok := strings.CutPrefix(p, "/Volumes/"); ok {
		parts = splitPath(rel)
	} else {
		parts = splitPath(strings.TrimPrefix(p, string(filepath.Separator)))
	}
	switch len(parts) {
	case 0:
		return validUTF8(filepath.Base(p))
	case 1, 2:
		return validUTF8(strings.Join(parts, " › "))
	}
	return validUTF8(parts[0] + " › … › " + parts[len(parts)-1])
}

// toSection is the sidebar's To section: the Photos folder, the Videos
// folder when the source holds a video, how both are organized, and the
// room left on them.
func (w *importWindow) toSection(cx *core.Scope) []core.Node {
	colors := ui.ColorsOf(cx)
	return []core.Node{
		importSectionLabel(cx, "import-to-label", func() string { return locales.ImportTo(cx) }),
		w.bannerView(cx),
		importGroup(cx,
			importField(cx, func() string { return locales.ImportPhotosFolder(cx) }, w.photosPopup(cx)),
			core.Show{When: w.hasVideos, Then: func(cx *core.Scope) core.Node {
				return core.View{Children: []core.Node{
					importGroupLine(cx),
					importField(cx, func() string { return locales.ImportVideosFolder(cx) }, w.videosPopup(cx)),
				}}
			}},
			importGroupLine(cx),
			importField(cx, func() string { return locales.ImportOrganize(cx) }, w.layoutPopup(cx), core.Show{
				When: func() bool { return w.layoutName.Get() == importLayoutFolder },
				Then: func(cx *core.Scope) core.Node {
					return ui.Input{
						TestID: "import-folder-name",
						Value:  w.folderName.Get,
						OnChange: func(s string) {
							if !w.locked() {
								_ = w.folderName.Set(s)
							}
						},
						PlaceholderFunc: func() string { return locales.ImportFolderNamePlaceholder(cx) },
						LabelFunc:       func() string { return locales.ImportFolderName(cx) },
						Style:           core.Style{Margin: core.Edges{Top: 6}, Height: core.Pt(26), FontSize: 12.5},
					}
				},
			}),
		),
		core.Each(w.free.Get, func(f importFree) string { return f.volume }, func(cx *core.Scope, f func() importFree, _ func() int) core.Node {
			return core.Text{
				TestID: "import-free",
				ContentFunc: func() string {
					if v := f().volume; v != "" {
						return locales.ImportFreeOn(cx, fileSize(f().bytes), v)
					}
					return locales.ImportFree(cx, fileSize(f().bytes))
				},
				MaxLines:  1,
				Style:     core.Style{FontSize: 11.5, FontVariant: core.FontTabularNums, Margin: core.Edges{Top: 6, Left: 4, Right: 4}},
				StyleFunc: func() core.Style { return core.Style{Color: colors.Muted()} },
			}
		}),
	}
}

// importField is a To row: its name over its control.
func importField(cx *core.Scope, name func() string, children ...core.Node) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{Padding: core.Edges{Top: 8, Right: 10, Bottom: 10, Left: 10}},
		Children: append([]core.Node{core.Text{
			ContentFunc: name,
			Style:       core.Style{FontSize: 11.5, Margin: core.Edges{Bottom: 5, Left: 2}},
			StyleFunc:   func() core.Style { return core.Style{Color: colors.Muted()} },
		}}, children...),
	}
}

// importPopFace is a To popup's face: an icon, its choice and a chevron.
// With no icon the choice starts at the edge; with a note, the note shows
// after it, in fixed-pitch digits.
func importPopFace(cx *core.Scope, icon func() *core.SVG, text, note func() string, accent bool) core.Node {
	colors := ui.ColorsOf(cx)
	children := []core.Node{
		core.Show{When: func() bool { return icon != nil && icon() != nil }, Then: func(cx *core.Scope) core.Node {
			return core.Icon{
				SVGFunc:   icon,
				Style:     core.Style{Width: core.Pt(14), Height: core.Pt(14), FlexShrink: core.Shrink(0)},
				StyleFunc: func() core.Style { return core.Style{Color: colors.Muted()} },
			}
		}},
		core.Text{
			ContentFunc: text,
			MaxLines:    1,
			Style:       core.Style{FontSize: 12.5, FlexShrink: core.Shrink(1)},
			StyleFunc: func() core.Style {
				if accent {
					return core.Style{Color: colors.Accent(), FontWeight: core.FontWeightMedium}
				}
				return core.Style{Color: colors.Text()}
			},
		},
	}
	if note != nil {
		children = append(children, core.Text{
			ContentFunc: note,
			MaxLines:    1,
			Style:       core.Style{FontSize: 12, FontFamily: core.FontMonospace, FlexShrink: core.Shrink(1)},
			StyleFunc:   func() core.Style { return core.Style{Color: colors.Muted()} },
		})
	}
	children = append(children, core.View{Style: core.Style{FlexGrow: 1}}, iconView(icons.ChevronDown, 12, colors.Muted))
	return core.View{
		Style: core.Style{
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			Gap:          6,
			Height:       core.Pt(28),
			Padding:      core.Edges{Left: 8, Right: 8},
			CornerRadius: 6,
			MinWidth:     core.Pt(0),
		},
		StyleFunc: func() core.Style {
			return core.Style{
				Background: ui.Alpha(colors.Text(), 0.07),
				Hover:      &core.Style{Background: ui.Alpha(colors.Text(), 0.11)},
			}
		},
		Children: children,
	}
}

// destIcon is a destination's icon: a server for a folder on a network
// share, a folder otherwise.
func (w *importWindow) destIcon(path string) *core.SVG {
	for _, vol := range w.v.volumes.Get() {
		if vol.On(path) && !vol.Local {
			return icons.Server()
		}
	}
	return icons.Folder()
}

// photosPopup is the Photos folder and the folders chosen last. With none
// chosen yet, it is a button that asks for one.
func (w *importWindow) photosPopup(cx *core.Scope) core.Node {
	current := func() string {
		if d := w.photoDests.Get(); len(d) > 0 {
			return d[0]
		}
		return ""
	}
	return core.Show{
		When: func() bool { return current() == "" },
		Then: func(cx *core.Scope) core.Node {
			return core.View{
				TestID:    "import-photos",
				Role:      core.RoleButton,
				LabelFunc: func() string { return locales.ImportPhotosFolder(cx) },
				Disabled:  w.lockedTracked,
				OnPress:   func(core.PressEvent) { w.pickPhotos() },
				Children:  []core.Node{importPopFace(cx, icons.FolderOpen, func() string { return locales.ImportChooseFolder(cx) }, nil, true)},
			}
		},
		Else: func(cx *core.Scope) core.Node {
			return ui.Menu{
				TestID:       "import-photos",
				Open:         w.photosMenuOpen.Get,
				OnOpenChange: func(open bool, _ base.Reason) { w.photosMenuOpen.Set(open && !w.locked()) },
				LabelFunc:    func() string { return locales.ImportPhotosFolder(cx) },
				Face: importPopFace(cx, func() *core.SVG { return w.destIcon(current()) },
					func() string { return importDestLabel(current()) }, nil, false),
				Trigger:   ui.Button{Style: core.Style{Width: core.Pct(100)}},
				Placement: core.PlaceBottom,
				Align:     core.AlignStart,
				Children: []core.Node{
					core.Each(w.photoDests.Get, func(p string) string { return p }, func(cx *core.Scope, path func() string, _ func() int) core.Node {
						p := path()
						return ui.MenuItem{
							TestID:   "import-photos-folder:" + validUTF8(p),
							Text:     validUTF8(baseName(p)),
							Icon:     func() *core.SVG { return w.destIcon(p) },
							Checked:  func() bool { return current() == p },
							Trailing: importMenuNote(cx, func() string { return importPlace(p, "/") }),
							OnSelect: func() { w.setPhotos(p) },
						}
					}),
					ui.MenuSeparator{},
					ui.MenuItem{
						TestID:   "import-photos-choose",
						TextFunc: func() string { return locales.ImportChooseFolder(cx) },
						Icon:     icons.Folder,
						OnSelect: w.pickPhotos,
					},
				},
			}
		},
	}
}

// videosPopup is where videos go: with the photos, until a folder of
// their own is chosen.
func (w *importWindow) videosPopup(cx *core.Scope) core.Node {
	return ui.Menu{
		TestID:       "import-videos",
		Open:         w.videosMenuOpen.Get,
		OnOpenChange: func(open bool, _ base.Reason) { w.videosMenuOpen.Set(open && !w.locked()) },
		LabelFunc:    func() string { return locales.ImportVideosFolder(cx) },
		Face: importPopFace(cx,
			func() *core.SVG {
				if p := w.videoDest.Get(); p != "" {
					return w.destIcon(p)
				}
				return nil
			},
			func() string {
				if p := w.videoDest.Get(); p != "" {
					return importDestLabel(p)
				}
				return locales.ImportWithThePhotos(cx)
			}, nil, false),
		Trigger:   ui.Button{Style: core.Style{Width: core.Pct(100)}},
		Placement: core.PlaceBottom,
		Align:     core.AlignStart,
		Children: []core.Node{
			ui.MenuItem{
				TestID:   "import-videos-with-photos",
				TextFunc: func() string { return locales.ImportWithThePhotos(cx) },
				Checked:  func() bool { return w.videoDest.Get() == "" },
				OnSelect: func() { w.setVideos("") },
			},
			core.Show{When: func() bool { return w.videoDest.Get() != "" }, Then: func(cx *core.Scope) core.Node {
				p := w.videoDest.GetUntracked()
				return ui.MenuItem{
					TestID:   "import-videos-folder:" + validUTF8(p),
					Text:     validUTF8(baseName(p)),
					Icon:     func() *core.SVG { return w.destIcon(p) },
					Checked:  func() bool { return true },
					Trailing: importMenuNote(cx, func() string { return importPlace(p, "/") }),
				}
			}},
			ui.MenuSeparator{},
			ui.MenuItem{
				TestID:   "import-videos-choose",
				TextFunc: func() string { return locales.ImportChooseFolder(cx) },
				Icon:     icons.Folder,
				OnSelect: w.pickVideos,
			},
		},
	}
}

// layoutPopup is how photos and videos are organized: by year and date,
// by date, or in one named folder, each with the folder today lands in.
// Its face names both dated layouts "By date", the example telling them
// apart, so the face fits the sidebar.
func (w *importWindow) layoutPopup(cx *core.Scope) core.Node {
	type choice struct {
		name string
		text func() string
		face func() string
		note func() string
	}
	today := importToday()
	byDate := func() string { return locales.ImportLayoutDate(cx) }
	choices := []choice{
		{importLayoutYearDate, func() string { return locales.ImportLayoutYearDate(cx) }, byDate, func() string {
			return filepath.ToSlash(importer.Layout{Kind: importer.LayoutYearDate}.Subdir(today))
		}},
		{importLayoutDate, byDate, byDate, func() string { return today.String() }},
		{importLayoutFolder, func() string { return locales.ImportLayoutFolder(cx) }, func() string { return locales.ImportLayoutFolder(cx) }, func() string { return "" }},
	}
	current := func() choice {
		name := w.layoutName.Get()
		for _, c := range choices {
			if c.name == name {
				return c
			}
		}
		return choices[0]
	}
	items := make([]core.Node, len(choices))
	for i, c := range choices {
		items[i] = ui.MenuItem{
			TestID:   "import-layout:" + c.name,
			TextFunc: c.text,
			Checked:  func() bool { return current().name == c.name },
			Trailing: importMenuNote(cx, c.note),
			OnSelect: func() { w.setLayout(c.name) },
		}
	}
	return ui.Menu{
		TestID:       "import-layout",
		Open:         w.layoutMenuOpen.Get,
		OnOpenChange: func(open bool, _ base.Reason) { w.layoutMenuOpen.Set(open && !w.locked()) },
		LabelFunc:    func() string { return locales.ImportOrganize(cx) },
		Face:         importPopFace(cx, nil, func() string { return current().face() }, func() string { return current().note() }, false),
		Trigger:      ui.Button{Style: core.Style{Width: core.Pct(100)}},
		Placement:    core.PlaceBottom,
		Align:        core.AlignStart,
		Children:     items,
	}
}
