package main

import (
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/dragdrop"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/locales"
)

const (
	// sidebarWidth is the folder browser sidebar's width in points.
	sidebarWidth core.Points = 240
	// titleBarHeight is the unified top chrome height in points when the
	// system title bar is hidden, matching macOS Photos's sidebar header.
	titleBarHeight core.Points = 52
	// topScrimHeight is the height of the soft top gradient over photos when
	// caption buttons sit on the right over the stage without a dedicated
	// title bar.
	topScrimHeight core.Points = 72
	// sidebarToggleSize is the diameter of the circular glass sidebar
	// toggle button, matching the top-left navigation pill's height so
	// every top-row control shares the same centerline as the traffic lights.
	sidebarToggleSize core.Points = 36
)

// titleBarTop returns the unified top chrome height: at least titleBarHeight,
// or taller if the platform's window controls need more room.
func titleBarTop(cx *core.Scope) core.Points {
	return max(titleBarHeight, desktop.TitleBar(cx).Top)
}

// panelShowsGlass reports whether the folder sidebar and the Inspector are
// Liquid Glass: on macOS, over the window's material.
func panelShowsGlass(cx *core.Scope) bool {
	return !dedicatedTitleBar(cx) && desktop.ShowsMaterial(cx)
}

// panelGlass gives the folder sidebar and the Inspector their surface: on
// macOS, Liquid Glass, which AppKit draws flat while the window is in the
// back (nsgo.WindowNativeInactiveAppearance), and a blur where the system
// has none, over panelBehind; elsewhere the platform's chrome with a
// hairline on the edge it shares with the stage.
func panelGlass(cx *core.Scope, s core.Style, edge core.Edges) core.Style {
	if panelShowsGlass(cx) {
		s.GlassEffect = core.GlassRegular
		s.BackdropFilters = []core.Filter{core.Blur(30)}
		return s
	}
	s.Background = ui.Chrome(cx)
	s.Borders = edge
	s.BorderColor = ui.ColorsOf(cx).Border()
	return s
}

// panelBehind puts what lies under a panel's glass behind panel, width wide:
// the stage's color, darkened in dark mode, where the glass lightens what it
// covers, and slightly translucent, so the panels sit close to the stage as
// other Mac apps' sidebars do, with a little of what is behind the window
// showing through. It is a view behind the panel rather than the panel's
// background, as a scroll edge in the panel takes its tint from the nearest
// background around it, which would darken the top of the Navigation list.
func panelBehind(cx *core.Scope, width core.Points, panel core.Node) core.Node {
	return core.View{
		Style: core.Style{Width: core.Pt(width), FlexShrink: core.NoShrink},
		Children: []core.Node{
			core.View{StyleFunc: func() core.Style {
				s := core.Style{
					Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0),
					PointerEvents: core.PointerEventsNone,
				}
				if panelShowsGlass(cx) {
					under := ui.ColorsOf(cx).Background()
					if cx.Dark() {
						under = ui.Mix(under, core.RGB(0), 0.5)
					}
					s.Background = ui.Alpha(under, 0.8)
				}
				return s
			}},
			panel,
		},
	}
}

// topBarTint is the macOS top bar's tint over the blur of what scrolls or
// zooms under it: the stage's color, translucent while the window is in
// front, so over the bare stage the bar is the stage, and solid and a shade
// lighter while it is in the back, as AppKit's toolbars are.
func topBarTint(cx *core.Scope) core.Color {
	c := ui.ColorsOf(cx)
	if cx.Env().Lifecycle() != core.LifecycleActive {
		return ui.Mix(c.Background(), c.Text(), 0.07)
	}
	return ui.Alpha(c.Background(), 0.65)
}

// topBarReserved reports whether the macOS top bar takes its own room above
// the stage. In full screen it floats over the photo and fades with the HUD.
func (v *viewer) topBarReserved(cx *core.Scope) bool {
	return !dedicatedTitleBar(cx) && !cx.Env().FullScreen()
}

// closedSidebarToggleLeft returns the X offset of the sidebar toggle while
// the sidebar is closed: right beside the macOS traffic lights when
// windowed, or aligned with the stage's left margin in full screen and
// headless.
func closedSidebarToggleLeft(cx *core.Scope) core.Points {
	if left := desktop.TitleBar(cx).Left; left > 0 {
		return left + 4
	}
	return 14
}

// openSidebarToggleLeft is the sidebar toggle's X offset while the sidebar
// is open: at the sidebar's top-right corner.
const openSidebarToggleLeft = sidebarWidth - 10 - sidebarToggleSize

// sidebarToggleButton renders the circular Liquid Glass sidebar toggle
// button.
func (v *viewer) sidebarToggleButton(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return shortcutHint(cx, locales.MenuFoldersSidebar(cx), "b") },
		Trigger: base.Toggle{
			TestID:   "sidebar-toggle",
			Label:    locales.MenuFoldersSidebar(cx),
			Pressed:  v.sidebarShown.Get,
			OnChange: func(bool) { v.toggleSidebar() },
			StyleFunc: func() core.Style {
				return ui.FinOf(cx).Glass().Over(core.Style{
					Width:            core.Pt(sidebarToggleSize),
					Height:           core.Pt(sidebarToggleSize),
					CornerRadius:     sidebarToggleSize / 2,
					BorderCurve:      core.BorderCurveContinuous,
					BorderWidth:      1,
					BorderColor:      ui.Alpha(colors.Text(), 0.14),
					Background:       ui.Alpha(colors.Surface(), 0.58),
					GlassEffect:      core.GlassRegular,
					GlassInteractive: true,
					AlignItems:       core.AlignCenter,
					JustifyContent:   core.JustifyCenter,
					Hover:            &core.Style{Background: ui.Alpha(colors.Text(), 0.12)},
					Active:           &core.Style{Background: ui.Alpha(colors.Text(), 0.20)},
					FocusVisible:     ui.FocusRing(cx, -2),
				})
			},
			Children: []core.Node{ui.IconOf(func() *core.SVG {
				if v.sidebarShown.Get() {
					return icons.PanelLeftFill()
				}
				return icons.PanelLeft()
			}, 16, colors.Text)},
		},
	}
}

// sidebarToggleBar floats the one sidebar toggle at the top of the window:
// at the open sidebar's top-right corner, like macOS Photos, and beside the
// window controls while it is closed, sliding between the two with the
// sidebar at the same height. With the sidebar closed in full screen it
// follows the floating HUD's auto-hide so the photo stays unobstructed.
func (v *viewer) sidebarToggleBar(cx *core.Scope) core.Node {
	return core.View{
		TestID:  "sidebar-toggle-bar",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		StyleFunc: func() core.Style {
			open := v.sidebarPanel.open.Get()
			left := closedSidebarToggleLeft(cx)
			if open {
				left = openSidebarToggleLeft
			}
			s := core.Style{
				Position:   core.Absolute,
				Top:        core.Pt((titleBarTop(cx) - sidebarToggleSize) / 2),
				Left:       core.Pt(left),
				Transition: toolbarFade,
			}
			if open || !cx.Env().FullScreen() || v.navVisible() {
				s.Opacity = core.Alpha(1)
				s.PointerEvents = core.PointerEventsOn
			} else {
				s.Opacity = core.Alpha(0)
				s.PointerEvents = core.PointerEventsNone
			}
			return s
		},
		Children: []core.Node{v.sidebarToggleButton(cx)},
	}
}

// topDragBar is the top bar's surface, spanning the stage and the Inspector
// at the title-bar height: a window-drag handle, so a window with no separate
// title bar can always be dragged (and double-clicked to zoom) from its top
// edge. On macOS it blurs and tints what is under it, a zoomed photo or the
// grid scrolling up; in full screen it fades with the HUD.
func (v *viewer) topDragBar(cx *core.Scope) core.Node {
	return core.View{
		TestID:       "window-drag-bar",
		Desktop:      core.DesktopViewProps{WindowDrag: core.WindowDragOn},
		OnMouseEnter: v.wakeToolbar,
		OnMouseMove:  v.wakeToolbar,
		OnMouseLeave: v.stageMouseLeave,
		OnFileDrop:   v.handleFileDrop,
		StyleFunc: func() core.Style {
			s := core.Style{
				Position: core.Absolute,
				Top:      core.Pt(0),
				Left:     core.Pt(0),
				Right:    core.Pt(0),
				Height:   core.Pt(titleBarTop(cx)),
			}
			if !dedicatedTitleBar(cx) {
				s.BackdropFilters = []core.Filter{core.Blur(24)}
				s.Background = topBarTint(cx)
				s.Transition = toolbarFade
				s.Opacity = core.Alpha(1)
				if cx.Env().FullScreen() && !v.navVisible() {
					s.Opacity = core.Alpha(0)
				}
			}
			return s
		},
	}
}

// topScrim overlays a soft linear gradient along the top edge of the photo
// stage when right-side window controls (Windows) sit over a photo, keeping
// the flush caption glyphs legible over light images while leaving the photo
// full-bleed. On macOS (TitleBar.Right == 0), in grid view, on empty stages
// and in full screen, nothing is drawn.
func (v *viewer) topScrim(cx *core.Scope) core.Node {
	return core.Show{
		When: func() bool {
			return !v.usesWindowsTitleBar(cx) &&
				desktop.TitleBar(cx).Right > 0 &&
				!cx.Env().FullScreen() &&
				!v.gridShown.Get() &&
				v.current() != ""
		},
		Then: func(cx *core.Scope) core.Node {
			return core.View{
				TestID: "top-scrim",
				Style: core.Style{
					Position:      core.Absolute,
					Top:           core.Pt(0),
					Left:          core.Pt(0),
					Right:         core.Pt(0),
					Height:        core.Pt(topScrimHeight),
					PointerEvents: core.PointerEventsNone,
					Gradients: []core.Gradient{{
						Kind:  core.GradientLinear,
						Angle: 180,
						Stops: []core.ColorStop{
							{Color: core.RGBA(0x000000, 0.50), At: core.Pct(0)},
							{Color: core.RGBA(0x000000, 0.20), At: core.Pct(50)},
							{Color: core.RGBA(0x000000, 0), At: core.Pct(100)},
						},
					}},
				},
			}
		},
	}
}

// place is a quick-access user folder shown in the sidebar's Places section.
type place struct {
	id   string
	name func(*core.Scope) string
	path string
	icon func() *core.SVG
}

// sidebarFolderDrag is the payload carried by in-app drags from sidebar folder
// rows into Places (to pin) or between pinned rows (to reorder).
type sidebarFolderDrag struct {
	path   string
	name   string
	pinned bool
}

// normalizeFolderPath returns a cleaned, absolute folder path when possible.
func normalizeFolderPath(path string) string {
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(path)
}

// folderDisplayName returns the human-readable basename of a folder path.
func folderDisplayName(path string) string {
	name := filepath.Base(path)
	if name == "" || name == string(filepath.Separator) {
		return validUTF8(path)
	}
	return validUTF8(name)
}

// pinnedRowKey returns a stable TestID suffix for a pinned folder path: its
// basename when unique among pinned folders, or "parent/basename" when another
// pinned folder shares the same basename.
func pinnedRowKey(all []string, path string) string {
	base := folderDisplayName(path)
	dups := 0
	for _, p := range all {
		if folderDisplayName(p) == base {
			dups++
		}
	}
	if dups <= 1 {
		return base
	}
	parent := filepath.Base(filepath.Dir(path))
	if parent == "" || parent == string(filepath.Separator) || parent == "." {
		return base
	}
	return validUTF8(parent) + "/" + base
}

// pinnedRowDisplay returns the label shown for a pinned folder in Places,
// appending the parent folder name only when two pinned folders share a name.
func pinnedRowDisplay(all []string, path string) string {
	base := folderDisplayName(path)
	dups := 0
	for _, p := range all {
		if folderDisplayName(p) == base {
			dups++
		}
	}
	if dups <= 1 {
		return base
	}
	parent := filepath.Base(filepath.Dir(path))
	if parent == "" || parent == string(filepath.Separator) || parent == "." {
		return base
	}
	return base + " — " + validUTF8(parent)
}

// loadStandardPlaces populates standardPlaces once off the engine goroutine.
func (v *viewer) loadStandardPlaces(cx *core.Scope) {
	if v.standardPlacesLoaded {
		return
	}
	v.standardPlacesLoaded = true
	go func() {
		found := v.userPlaces(cx)
		v.cx.Post(func() { v.standardPlaces.Set(found) })
	}()
}

// isStandardPlace reports whether path matches a built-in Places folder.
func (v *viewer) isStandardPlace(path string) bool {
	clean := normalizeFolderPath(path)
	if clean == "" {
		return false
	}
	for _, p := range v.standardPlaces.Get() {
		if normalizeFolderPath(p.path) == clean {
			return true
		}
	}
	return false
}

// isStandardPlaceUntracked reports whether path matches a built-in Places
// folder without subscribing the current reactive scope.
func (v *viewer) isStandardPlaceUntracked(path string) bool {
	clean := normalizeFolderPath(path)
	if clean == "" {
		return false
	}
	for _, p := range v.standardPlaces.GetUntracked() {
		if normalizeFolderPath(p.path) == clean {
			return true
		}
	}
	return false
}

// isPinnedFolder reports whether path is pinned in Places.
func (v *viewer) isPinnedFolder(path string) bool {
	clean := normalizeFolderPath(path)
	if clean == "" {
		return false
	}
	for _, p := range v.pinnedFolders.Get() {
		if normalizeFolderPath(p) == clean {
			return true
		}
	}
	return false
}

// isPinnedFolderUntracked reports whether path is pinned without subscribing.
func (v *viewer) isPinnedFolderUntracked(path string) bool {
	clean := normalizeFolderPath(path)
	if clean == "" {
		return false
	}
	for _, p := range core.Untracked(v.cx, v.pinnedFolders.Get) {
		if normalizeFolderPath(p) == clean {
			return true
		}
	}
	return false
}

// pinFolder adds path to the persisted pinned Places list unless it is empty,
// already pinned, or already a built-in standard Place.
func (v *viewer) pinFolder(path string) bool {
	clean := normalizeFolderPath(path)
	if clean == "" || v.isStandardPlaceUntracked(clean) || v.isPinnedFolderUntracked(clean) {
		return false
	}
	cur := core.Untracked(v.cx, v.pinnedFolders.Get)
	next := append(slices.Clone(cur), clean)
	_ = v.pinnedFolders.Set(next)
	return true
}

// dropEdge identifies where an insertion indicator appears relative to a
// hovered pinned row during drag-and-drop.
type dropEdge uint8

const (
	dropEdgeNone dropEdge = iota
	dropEdgeBefore
	dropEdgeAfter
)

// pinFolderRelative pins path immediately before or after anchorPath in Places
// (or appends when anchorPath is not found).
func (v *viewer) pinFolderRelative(path, anchorPath string, after bool) bool {
	clean := normalizeFolderPath(path)
	if clean == "" || v.isStandardPlaceUntracked(clean) {
		return false
	}
	if v.isPinnedFolderUntracked(clean) {
		v.movePinnedFolderRelative(clean, anchorPath, after)
		return true
	}
	cur := slices.Clone(core.Untracked(v.cx, v.pinnedFolders.Get))
	target := normalizeFolderPath(anchorPath)
	idx := slices.IndexFunc(cur, func(p string) bool { return normalizeFolderPath(p) == target })
	if idx < 0 {
		cur = append(cur, clean)
	} else {
		if after {
			idx++
		}
		cur = slices.Insert(cur, idx, clean)
	}
	_ = v.pinnedFolders.Set(cur)
	return true
}

// unpinFolder removes path from the persisted pinned Places list.
func (v *viewer) unpinFolder(path string) bool {
	clean := normalizeFolderPath(path)
	if clean == "" {
		return false
	}
	cur := core.Untracked(v.cx, v.pinnedFolders.Get)
	idx := slices.IndexFunc(cur, func(p string) bool { return normalizeFolderPath(p) == clean })
	if idx < 0 {
		return false
	}
	next := slices.Delete(slices.Clone(cur), idx, idx+1)
	_ = v.pinnedFolders.Set(next)
	return true
}

// togglePinFolder pins or unpins path in Places.
func (v *viewer) togglePinFolder(path string) {
	if v.isPinnedFolderUntracked(path) {
		v.unpinFolder(path)
		return
	}
	v.pinFolder(path)
}

// isNoOpPinnedDrop reports whether dropping an already-pinned folder at the
// given edge of anchorPath would leave the pinned order unchanged.
func (v *viewer) isNoOpPinnedDrop(fromPath, anchorPath string, after bool) bool {
	from := normalizeFolderPath(fromPath)
	anchor := normalizeFolderPath(anchorPath)
	if from == "" || anchor == "" || from == anchor {
		return true
	}
	cur := core.Untracked(v.cx, v.pinnedFolders.Get)
	fromIdx := slices.IndexFunc(cur, func(p string) bool { return normalizeFolderPath(p) == from })
	anchorIdx := slices.IndexFunc(cur, func(p string) bool { return normalizeFolderPath(p) == anchor })
	if fromIdx < 0 || anchorIdx < 0 {
		return false
	}
	if !after && fromIdx == anchorIdx-1 {
		return true
	}
	if after && fromIdx == anchorIdx+1 {
		return true
	}
	return false
}

// movePinnedFolderRelative reorders fromPath to appear before or after
// anchorPath in Places.
func (v *viewer) movePinnedFolderRelative(fromPath, anchorPath string, after bool) {
	from := normalizeFolderPath(fromPath)
	anchor := normalizeFolderPath(anchorPath)
	if from == "" || anchor == "" || from == anchor {
		return
	}
	cur := slices.Clone(core.Untracked(v.cx, v.pinnedFolders.Get))
	fromIdx := slices.IndexFunc(cur, func(p string) bool { return normalizeFolderPath(p) == from })
	if fromIdx < 0 {
		return
	}
	item := cur[fromIdx]
	cur = slices.Delete(cur, fromIdx, fromIdx+1)
	toIdx := slices.IndexFunc(cur, func(p string) bool { return normalizeFolderPath(p) == anchor })
	if toIdx < 0 {
		cur = append(cur, item)
	} else {
		if after {
			toIdx++
		}
		cur = slices.Insert(cur, toIdx, item)
	}
	_ = v.pinnedFolders.Set(cur)
}

// movePinnedFolderToStart moves an already-pinned folder to the start of Places.
func (v *viewer) movePinnedFolderToStart(fromPath string) {
	from := normalizeFolderPath(fromPath)
	if from == "" {
		return
	}
	cur := slices.Clone(core.Untracked(v.cx, v.pinnedFolders.Get))
	fromIdx := slices.IndexFunc(cur, func(p string) bool { return normalizeFolderPath(p) == from })
	if fromIdx <= 0 {
		return
	}
	item := cur[fromIdx]
	cur = slices.Insert(slices.Delete(cur, fromIdx, fromIdx+1), 0, item)
	_ = v.pinnedFolders.Set(cur)
}

// movePinnedFolderToEnd moves an already-pinned folder to the end of Places.
func (v *viewer) movePinnedFolderToEnd(fromPath string) {
	from := normalizeFolderPath(fromPath)
	if from == "" {
		return
	}
	cur := slices.Clone(core.Untracked(v.cx, v.pinnedFolders.Get))
	fromIdx := slices.IndexFunc(cur, func(p string) bool { return normalizeFolderPath(p) == from })
	if fromIdx < 0 || fromIdx == len(cur)-1 {
		return
	}
	item := cur[fromIdx]
	cur = append(slices.Delete(cur, fromIdx, fromIdx+1), item)
	_ = v.pinnedFolders.Set(cur)
}

// handlePlacesFileDrop pins any local directories dropped onto Places from
// Finder or another file manager, ignoring non-directory files.
func (v *viewer) handlePlacesFileDrop(uris []string) {
	v.placesFileDropOver.Set(false)
	for _, raw := range uris {
		p := pathOf(raw)
		if p != "" && isExistingDir(p) {
			v.pinFolder(p)
		}
	}
}

// pickPinFolder asks the user to choose a folder to pin to Places.
func (v *viewer) pickPinFolder() {
	v.cx.PickDirectories(core.PickDirectoriesOptions{
		Title: locales.SidebarPinPickerTitle(v.cx),
	}, func(dirs []core.Directory, err error) {
		if err == nil && len(dirs) > 0 && dirs[0].Path != "" {
			v.pinFolder(dirs[0].Path)
		}
	})
}

// markSidebarDragEnded suppresses any trailing press event synthesized by the
// same mouseUp that finished an in-app sidebar drag.
func (v *viewer) markSidebarDragEnded() {
	v.sidebarDragEnded = true
	v.cx.Post(func() { v.sidebarDragEnded = false })
}

// openSidebarDir opens path unless a sidebar drag just finished on this click.
func (v *viewer) openSidebarDir(path string) {
	if v.sidebarDragEnded {
		return
	}
	v.openDir(path)
}

// toggleSidebar shows or hides the folder sidebar, persisted between runs.
func (v *viewer) toggleSidebar() {
	_ = v.sidebarShown.Set(!core.Untracked(v.cx, v.sidebarShown.Get))
}

// parentDir returns the current directory's parent, or "" at root or when
// no folder is open.
func (v *viewer) parentDir() string {
	p, _ := folder.Parent(v.dir.Get())
	return p
}

// openParent opens the current directory's parent folder, if any.
func (v *viewer) openParent() {
	if p, ok := folder.Parent(v.dir.GetUntracked()); ok {
		v.openDir(p)
	}
}

// siblingTarget returns the sibling folder delta steps away from the current
// directory when neighbors have been loaded for it.
func (v *viewer) siblingTarget(delta int) (string, bool) {
	dir := v.dir.Get()
	nb := v.neighbors.Get()
	if dir == "" || filepath.Clean(nb.Dir) != filepath.Clean(dir) {
		return "", false
	}
	return folder.SiblingStep(dir, nb.Siblings, delta)
}

// stepSibling opens the previous (-1) or next (+1) sibling folder of the
// current directory. If siblings haven't been loaded yet (e.g. sidebar closed)
// or were marked stale (e.g. after an import), it reads them off the engine
// goroutine and jumps directly.
func (v *viewer) stepSibling(delta int) {
	dir := v.dir.GetUntracked()
	if dir == "" {
		return
	}
	clean := filepath.Clean(dir)
	nb := v.neighbors.GetUntracked()
	if !v.neighborsStale && filepath.Clean(nb.Dir) == clean {
		if target, ok := folder.SiblingStep(clean, nb.Siblings, delta); ok {
			v.openDir(target)
		}
		return
	}
	v.neighborsGen++
	gen := v.neighborsGen
	v.neighborsLoading = clean
	go func() {
		loaded := folder.ReadNeighbors(clean)
		v.cx.Post(func() {
			if gen != v.neighborsGen {
				return
			}
			v.neighborsLoading = ""
			if filepath.Clean(v.dir.GetUntracked()) != clean {
				return
			}
			v.neighborsStale = false
			v.neighbors.Set(loaded)
			if target, ok := folder.SiblingStep(clean, loaded.Siblings, delta); ok {
				v.openDir(target)
			}
		})
	}()
}

// hasFolderEntry reports whether entries contains cleanPath.
func hasFolderEntry(entries []folder.Entry, cleanPath string) bool {
	for _, e := range entries {
		if filepath.Clean(e.Path) == cleanPath {
			return true
		}
	}
	return false
}

// knownSiblings returns the folders beside clean, whose parent is parent,
// when nb, the neighbors read for another folder, lists them already: the
// same siblings for a sibling of nb's folder, and its subfolders for one of
// them.
func knownSiblings(nb folder.Neighbors, clean, parent string) ([]folder.Entry, bool) {
	switch {
	case nb.Dir == "":
		return nil, false
	case nb.Parent == parent && hasFolderEntry(nb.Siblings, clean):
		return nb.Siblings, true
	case nb.Dir == parent && hasFolderEntry(nb.Children, clean):
		return nb.Children, true
	}
	return nil, false
}

// listedNeighbors is what Navigation lists for the open folder dir: nb when
// nb was read for dir. While dir's own are read, it is what nb, read for the
// folder open before, already says: dir's siblings when nb lists them, or dir
// alone, and nb's siblings as dir's subfolders when dir is nb's parent. So the
// list never shows the folder open before under the header naming dir's parent.
func listedNeighbors(dir string, nb folder.Neighbors) folder.Neighbors {
	if dir == "" {
		return folder.Neighbors{}
	}
	clean := filepath.Clean(dir)
	if nb.Dir == clean {
		return nb
	}
	parent, hasParent := folder.Parent(clean)
	out := folder.Neighbors{Dir: clean, Parent: parent}
	if hasParent {
		if sibs, ok := knownSiblings(nb, clean, parent); ok {
			out.Siblings = sibs
		} else {
			out.Siblings = []folder.Entry{{Name: filepath.Base(clean), Path: clean}}
		}
	}
	if nb.Dir != "" && nb.Parent == clean {
		out.Children = nb.Siblings
	}
	return out
}

// sameNeighbors reports whether a and b list the same folders.
func sameNeighbors(a, b folder.Neighbors) bool {
	return a.Dir == b.Dir && a.Parent == b.Parent &&
		slices.Equal(a.Siblings, b.Siblings) && slices.Equal(a.Children, b.Children)
}

// invalidateNeighbors marks cached sidebar/navigation folder listings stale
// and, while browsing UI is open, refreshes them off the engine without
// clearing the currently shown rows first.
func (v *viewer) invalidateNeighbors() {
	v.neighborsGen++
	v.neighborsLoading = ""
	v.neighborsStale = true
	v.openedDir, v.openedSubdirs = "", nil
	v.syncNeighbors()
}

// syncNeighbors lazily reads the current directory's parent, siblings and
// subfolders off the engine goroutine whenever folder browsing UI needs them,
// keeping cold double-click launches free of extra filesystem I/O.
func (v *viewer) syncNeighbors() {
	dir := v.dir.Get()
	if dir == "" {
		v.neighborsGen++
		v.neighborsLoading = ""
		v.neighborsStale = false
		if v.neighbors.GetUntracked().Dir != "" {
			v.neighbors.Set(folder.Neighbors{})
		}
		return
	}
	needed := v.sidebarShown.Get() || v.navMenuOpen.Get()
	if !needed {
		return
	}
	clean := filepath.Clean(dir)
	// While openDir is already listing clean off the engine, avoid launching a
	// competing ReadDir(clean); openDir will re-call syncNeighbors once done.
	if v.openingDir == clean {
		return
	}
	prev := v.neighbors.GetUntracked()
	if !v.neighborsStale && filepath.Clean(prev.Dir) == clean {
		if v.openedDir == clean && !slices.Equal(prev.Children, v.openedSubdirs) {
			prev.Children = v.openedSubdirs
			v.neighbors.Set(prev)
		}
		return
	}
	if v.neighborsLoading == clean {
		return
	}
	v.neighborsGen++
	gen := v.neighborsGen
	v.neighborsLoading = clean
	stale := v.neighborsStale
	haveChildren := !stale && v.openedDir == clean
	children := v.openedSubdirs
	parent, hasParent := folder.Parent(clean)
	// Moving to a sibling, or into a subfolder, of the folder whose neighbors
	// are cached reuses the siblings they list alongside the opened folder's
	// subdirectories, with no extra ReadDir, unless they were invalidated.
	sibs, known := knownSiblings(prev, clean, parent)
	if haveChildren && (!hasParent || known) {
		v.neighborsLoading = ""
		if !hasParent {
			sibs = nil
		}
		v.neighbors.Set(folder.Neighbors{
			Dir:      clean,
			Parent:   parent,
			Siblings: sibs,
			Children: children,
		})
		return
	}
	go func() {
		t0 := time.Now()
		var nb folder.Neighbors
		if haveChildren {
			nb = folder.ReadNeighborsWithChildren(clean, children)
		} else {
			nb = folder.ReadNeighbors(clean)
		}
		dur := time.Since(t0)
		v.cx.Post(func() {
			if gen != v.neighborsGen {
				return
			}
			v.neighborsLoading = ""
			if filepath.Clean(v.dir.GetUntracked()) != clean {
				return
			}
			v.neighborsStale = false
			v.neighbors.Set(nb)
			if onNeighborsReady != nil {
				onNeighborsReady(clean, len(nb.Siblings), dur)
			}
		})
	}()
}

// userPlaces resolves the user's standard folders (Pictures, Desktop,
// Downloads) that exist on disk.
func (v *viewer) userPlaces(cx *core.Scope) []place {
	specs := []struct {
		id   string
		dir  desktop.StandardDir
		name func(*core.Scope) string
		icon func() *core.SVG
	}{
		{"pictures", desktop.PicturesDir, locales.SidebarPlacePictures, icons.Image},
		{"desktop", desktop.DesktopDir, locales.SidebarPlaceDesktop, icons.Desktop},
		{"downloads", desktop.DownloadsDir, locales.SidebarPlaceDownloads, icons.FolderDown},
	}
	var out []place
	for _, s := range specs {
		p, err := desktop.UserDir(cx, s.dir)
		if err != nil || p == "" {
			continue
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			out = append(out, place{id: s.id, name: s.name, path: filepath.Clean(p), icon: s.icon})
		}
	}
	return out
}

// sidebar is the collapsible left folder browser: the camera cards in
// Devices while any is in (devices.go), fixed Places (Pictures, Desktop,
// Downloads, plus user-pinned folders), followed by Navigation: a header
// naming the folder the list is in, with buttons going up into it and opening
// a folder, over a scrollable list of the open folder, its siblings and its
// subfolders.
func (v *viewer) sidebar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	v.loadStandardPlaces(cx)

	// Section headings (Places, Navigation, and the listed folder's name in
	// its place) share one style: title case, as in Finder's sidebar.
	sectionHeadingStyle := func() core.Style {
		return core.Style{
			FontSize:   12,
			FontWeight: core.FontWeightSemibold,
			Color:      colors.Muted(),
		}
	}

	pinPickBtn := ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return locales.SidebarPinFolder(cx) },
		Trigger: base.Button{
			TestID:    "sidebar-pin-pick",
			LabelFunc: func() string { return locales.SidebarPinFolder(cx) },
			OnPress:   func(core.PressEvent) { v.pickPinFolder() },
			Style: core.Style{
				Width:          core.Pt(24),
				Height:         core.Pt(24),
				CornerRadius:   6,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				FlexShrink:     core.NoShrink,
			},
			StyleFunc: func() core.Style {
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{ui.Icon(icons.Plus, 14, colors.Muted)},
		},
	}

	openBtn := ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return shortcutHint(cx, locales.MenuOpenFolder(cx), "mod+shift+o") },
		Trigger: base.Button{
			TestID:    "sidebar-open",
			LabelFunc: func() string { return locales.MenuOpenFolder(cx) },
			OnPress:   func(core.PressEvent) { v.pickFolder() },
			Style: core.Style{
				Width:          core.Pt(24),
				Height:         core.Pt(24),
				CornerRadius:   6,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				FlexShrink:     core.NoShrink,
			},
			StyleFunc: func() core.Style {
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{ui.Icon(icons.FolderOpen, 14, colors.Muted)},
		},
	}

	header := core.Show{
		When: func() bool { return !v.usesWindowsTitleBar(cx) },
		Then: func(cx *core.Scope) core.Node {
			if windowsChrome(cx) {
				return core.View{
					TestID: "sidebar-header",
					Style: core.Style{
						Direction:  core.Row,
						AlignItems: core.AlignCenter,
						FlexShrink: core.NoShrink,
						Height:     core.Pt(windowsTitleBarHeight),
						Padding:    core.Symmetric(0, 6),
						Gap:        2,
					},
					Children: []core.Node{
						v.winAppMenuButton(cx, func() core.Point { return core.Point{X: 6, Y: windowsTitleBarHeight} }),
						v.winSidebarToggle(cx),
					},
				}
			}
			if linuxChrome(cx) {
				return core.View{
					TestID: "sidebar-header",
					Style: core.Style{
						Direction:  core.Row,
						AlignItems: core.AlignCenter,
						FlexShrink: core.NoShrink,
						Height:     core.Pt(linuxHeaderBarHeight),
						Padding:    core.Symmetric(0, 8),
						Gap:        6,
					},
					Children: []core.Node{
						v.winSidebarToggle(cx),
						core.View{Style: core.Style{FlexGrow: 1}},
						v.winAppMenuButton(cx, func() core.Point { return core.Point{X: sidebarWidth - 40, Y: linuxHeaderBarHeight} }),
					},
				}
			}
			return core.View{
				TestID:  "sidebar-header",
				Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
				StyleFunc: func() core.Style {
					return core.Style{
						Direction:  core.Row,
						AlignItems: core.AlignCenter,
						FlexShrink: core.NoShrink,
						Height:     core.Pt(titleBarTop(cx)),
						Padding:    core.Edges{Left: 12 + desktop.TitleBar(cx).Left, Right: 10},
					}
				},
			}
		},
	}

	placesOuterEdge := core.NewSignal(cx, dropEdgeNone)
	computePlacesOuterEdge := func(e dragdrop.Event) dropEdge {
		d, ok := e.Data.(sidebarFolderDrag)
		if !ok || d.path == "" {
			return dropEdgeNone
		}
		if !d.pinned {
			return dropEdgeAfter
		}
		pinned := core.Untracked(v.cx, v.pinnedFolders.Get)
		if len(pinned) < 2 {
			return dropEdgeNone
		}
		pinnedTopY := core.Points(28 + 30*len(v.standardPlaces.GetUntracked()))
		if e.Position.Y < pinnedTopY {
			if normalizeFolderPath(pinned[0]) == normalizeFolderPath(d.path) {
				return dropEdgeNone
			}
			return dropEdgeBefore
		}
		if normalizeFolderPath(pinned[len(pinned)-1]) == normalizeFolderPath(d.path) {
			return dropEdgeNone
		}
		return dropEdgeAfter
	}

	pinningOverPlaces := func() bool {
		if v.placesFileDropOver.Get() {
			return true
		}
		d := v.sidebarDrag.Get()
		return d.path != "" && !d.pinned && (v.placesInAppDropOver.Get() || v.placesRowDropOver.Get())
	}

	placesScrollY := core.NewSignal(cx, core.Points(0))
	var placesViewH, placesContentH core.Points
	syncPlacesFade := func() {
		if placesContentH <= placesViewH && placesScrollY.GetUntracked() != 0 {
			placesScrollY.Set(0)
		}
	}
	placesList := core.View{
		TestID: "sidebar-places-scroll-wrap",
		Style:  core.Style{MinHeight: core.Pt(0)},
		StyleFunc: func() core.Style {
			return core.Style{Mask: topScrollFadeMask(placesScrollY.Get())}
		},
		Children: []core.Node{
			core.Scroll{
				TestID: "sidebar-places-scroll",
				Style:  core.Style{MaxHeight: core.Pt(249), MinHeight: core.Pt(0)},
				OnLayout: func(b core.Bounds) {
					placesViewH = b.Size.Height
					syncPlacesFade()
				},
				OnScroll: func(e core.ScrollEvent) {
					var y core.Points
					if e.ContentSize.Height > e.Size.Height {
						y = min(max(e.Offset.Y, 0), sidebarScrollFadeMax)
					}
					if y != placesScrollY.GetUntracked() {
						placesScrollY.Set(y)
					}
				},
				Children: []core.Node{
					core.View{
						OnLayout: func(b core.Bounds) {
							placesContentH = b.Size.Height
							syncPlacesFade()
						},
						Style: core.Style{Position: core.Relative, Padding: core.Edges{Top: 3, Bottom: 7}, Gap: 2},
						Children: []core.Node{
							core.Each(
								v.standardPlaces.Get,
								func(p place) string { return p.id },
								func(cx *core.Scope, item func() place, _ func() int) core.Node {
									return v.sidebarPlaceRow(cx, item())
								},
							),
							core.View{
								Style: core.Style{Position: core.Relative, Gap: 2},
								Children: []core.Node{
									core.Each(
										v.pinnedFolders.Get,
										func(p string) string { return p },
										func(cx *core.Scope, item func() string, _ func() int) core.Node {
											return v.sidebarPinnedRow(cx, item())
										},
									),
									core.Show{
										When: func() bool {
											return placesOuterEdge.Get() == dropEdgeBefore && len(v.pinnedFolders.Get()) > 0
										},
										Then: func(cx *core.Scope) core.Node {
											return placesInsertionBar(cx, true)
										},
									},
								},
							},
							core.Show{
								When: func() bool {
									return len(v.standardPlaces.Get()) == 0 && len(v.pinnedFolders.Get()) == 0
								},
								Then: func(cx *core.Scope) core.Node {
									return core.View{
										TestID: "sidebar-places-empty",
										Style: core.Style{
											Height:         core.Pt(26),
											Padding:        core.Symmetric(0, 8),
											JustifyContent: core.JustifyCenter,
										},
										Children: []core.Node{
											core.Text{
												ContentFunc: func() string { return locales.SidebarDropToPin(cx) },
												MaxLines:    1,
												StyleFunc: func() core.Style {
													return core.Style{
														FontSize: 11.5,
														Color:    colors.Muted(),
													}
												},
											},
										},
									}
								},
							},
							core.Show{
								When: func() bool {
									hasRows := len(v.standardPlaces.Get()) > 0 || len(v.pinnedFolders.Get()) > 0
									if !hasRows {
										return false
									}
									return placesOuterEdge.Get() == dropEdgeAfter || v.placesFileDropOver.Get()
								},
								Then: func(cx *core.Scope) core.Node {
									return placesInsertionBarAt(cx, false, 0)
								},
							},
						},
					},
				},
			},
		},
	}

	placesSection := dragdrop.Target{
		Accept: func(data any) bool {
			d, ok := data.(sidebarFolderDrag)
			return ok && d.path != "" && !v.isStandardPlaceUntracked(d.path)
		},
		OnEnter: func(e dragdrop.Event) {
			v.placesInAppDropOver.Set(true)
			placesOuterEdge.Set(computePlacesOuterEdge(e))
		},
		OnMove: func(e dragdrop.Event) {
			placesOuterEdge.Set(computePlacesOuterEdge(e))
		},
		OnLeave: func(dragdrop.Event) {
			v.placesInAppDropOver.Set(false)
			placesOuterEdge.Set(dropEdgeNone)
		},
		OnDrop: func(e dragdrop.Event) {
			edge := computePlacesOuterEdge(e)
			v.placesInAppDropOver.Set(false)
			placesOuterEdge.Set(dropEdgeNone)
			if d, ok := e.Data.(sidebarFolderDrag); ok {
				if d.pinned {
					if edge == dropEdgeBefore {
						v.movePinnedFolderToStart(d.path)
					} else if edge == dropEdgeAfter {
						v.movePinnedFolderToEnd(d.path)
					}
				} else {
					v.pinFolder(d.path)
				}
			}
		},
		View: core.View{
			TestID:          "sidebar-places",
			OnFileDragEnter: func() { v.placesFileDropOver.Set(true) },
			OnFileDragLeave: func() { v.placesFileDropOver.Set(false) },
			OnFileDrop:      v.handlePlacesFileDrop,
			StyleFunc: func() core.Style {
				top := core.Points(4)
				if v.usesWindowsTitleBar(cx) && !v.hasCards() {
					top = 10
				}
				return core.Style{
					Position:    core.Relative,
					FlexShrink:  core.NoShrink,
					Padding:     core.Edges{Top: top, Right: 10, Bottom: 2, Left: 10},
					Gap:         2,
					Borders:     core.Edges{Bottom: 1},
					BorderColor: colors.Border(),
				}
			},
			Children: []core.Node{
				core.Show{
					When: pinningOverPlaces,
					Then: func(cx *core.Scope) core.Node {
						return core.View{
							TestID: "sidebar-places-drop-tint",
							StyleFunc: func() core.Style {
								return core.Style{
									Position:      core.Absolute,
									Top:           core.Pt(2),
									Left:          core.Pt(6),
									Right:         core.Pt(6),
									Bottom:        core.Pt(4),
									CornerRadius:  10,
									BorderCurve:   core.BorderCurveContinuous,
									Background:    ui.Alpha(colors.Accent(), 0.06),
									PointerEvents: core.PointerEventsNone,
								}
							},
						}
					},
				},
				core.View{
					Style: core.Style{
						Direction:  core.Row,
						AlignItems: core.AlignCenter,
						FlexShrink: core.NoShrink,
						Padding:    core.Edges{Left: 8, Right: 0, Bottom: 2},
						Gap:        6,
					},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string { return locales.SidebarPlaces(cx) },
							StyleFunc: func() core.Style {
								s := sectionHeadingStyle()
								s.FlexGrow = 1
								return s
							},
						},
						pinPickBtn,
					},
				},
				placesList,
			},
		},
	}

	// listedDir is the folder whose subfolders the Navigation list shows: the
	// open folder's parent, or the open folder itself at the top of a volume.
	// It comes from the open folder's path alone, so it names the right folder
	// the moment a folder or a lone photo opens, before its siblings are read.
	listedDir := func() string {
		d := v.dir.Get()
		if p, ok := folder.Parent(d); ok {
			return p
		}
		return d
	}
	listedDirUntracked := func() string { return core.Untracked(v.cx, listedDir) }
	upLabel := func() string { return locales.SidebarParentName(cx, folderDisplayName(listedDir())) }
	upBtn := core.Show{
		When: func() bool { return v.parentDir() != "" },
		Then: func(cx *core.Scope) core.Node {
			return ui.Tooltip{
				Placement: core.PlaceBottom,
				TextFunc:  func() string { return shortcutHint(cx, upLabel(), "mod+up") },
				Trigger: base.Button{
					TestID:    "sidebar-parent",
					LabelFunc: upLabel,
					OnPress:   func(core.PressEvent) { v.openParent() },
					Style: core.Style{
						Width:          core.Pt(24),
						Height:         core.Pt(24),
						CornerRadius:   6,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
						FlexShrink:     core.NoShrink,
					},
					StyleFunc: func() core.Style {
						return core.Style{
							Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
							Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
							FocusVisible: ui.FocusRing(cx, -2),
						}
					},
					Children: []core.Node{ui.Icon(icons.ArrowUp, 14, colors.Muted)},
				},
			}
		},
	}

	// The listed folder's name heads the list in place of the Navigation
	// heading, which shows while no folder is open. The name opens nothing;
	// it keeps a folder's context menu and drags into Places like the rows
	// below it.
	listedName := func(cx *core.Scope) core.Node {
		name := core.Text{
			TestID:        "sidebar-parent-name",
			ContentFunc:   func() string { return folderDisplayName(listedDir()) },
			MaxLines:      1,
			EllipsizeMode: core.EllipsizeTail,
			StyleFunc:     sectionHeadingStyle,
		}
		draggable := dragdrop.Source{
			Threshold: 6,
			Data: func() any {
				p := normalizeFolderPath(listedDirUntracked())
				return sidebarFolderDrag{path: p, name: folderDisplayName(p)}
			},
			Preview: func(data any) core.Node {
				if d, ok := data.(sidebarFolderDrag); ok {
					return v.dragFolderPreview(cx, d.name)
				}
				return nil
			},
			OnStart: func(data any) {
				if d, ok := data.(sidebarFolderDrag); ok {
					v.sidebarDrag.Set(d)
				}
			},
			OnEnd: func(dragdrop.Result) {
				v.sidebarDrag.Set(sidebarFolderDrag{})
				v.placesInAppDropOver.Set(false)
				v.placesRowDropOver.Set(false)
				v.markSidebarDragEnded()
			},
			View: core.View{Style: core.Style{MinWidth: core.Pt(0)}, Children: []core.Node{name}},
		}
		return v.sidebarFolderContextMenu(cx, listedDir, false, draggable)
	}

	navHeader := core.View{
		TestID: "sidebar-navigation",
		Style: core.Style{
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			FlexShrink: core.NoShrink,
			Padding:    core.Edges{Top: 10, Right: 10, Bottom: 4, Left: 18},
			Gap:        2,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{FlexGrow: 1, MinWidth: core.Pt(0), AlignItems: core.AlignStart, Padding: core.Edges{Right: 4}},
				Children: []core.Node{
					core.Show{
						When: func() bool { return v.dir.Get() != "" },
						Then: listedName,
						Else: func(cx *core.Scope) core.Node {
							return core.Text{
								ContentFunc: func() string { return locales.SidebarNavigation(cx) },
								StyleFunc:   sectionHeadingStyle,
							}
						},
					},
				},
			},
			upBtn,
			openBtn,
		},
	}

	// The list follows the open folder at once, as its header does, from what
	// is known of its neighbors until they are read (listedNeighbors).
	listed := core.NewMemoFunc(cx, func() folder.Neighbors {
		return listedNeighbors(v.dir.Get(), v.neighbors.Get())
	}, sameNeighbors)
	folderTree := core.Show{
		When: func() bool { return v.dir.Get() != "" },
		Then: func(cx *core.Scope) core.Node {
			return core.Show{
				When: func() bool { return len(listed.Get().Siblings) > 0 },
				Then: func(cx *core.Scope) core.Node {
					return core.Each(
						func() []folder.Entry { return listed.Get().Siblings },
						func(e folder.Entry) string { return e.Path },
						func(cx *core.Scope, item func() folder.Entry, _ func() int) core.Node {
							entry := item()
							isCurrent := func() bool {
								d := v.dir.Get()
								return d != "" && filepath.Clean(d) == filepath.Clean(entry.Path)
							}
							return core.View{
								Style: core.Style{Gap: 2},
								Children: []core.Node{
									v.sidebarNavRow(cx, "sidebar-dir:"+entry.Name, "sidebar-pin:"+entry.Name, entry.Name, entry.Path, 0, isCurrent),
									core.Show{
										When: func() bool { return isCurrent() && len(listed.Get().Children) > 0 },
										Then: func(cx *core.Scope) core.Node {
											return core.Each(
												func() []folder.Entry { return listed.Get().Children },
												func(e folder.Entry) string { return e.Path },
												func(cx *core.Scope, child func() folder.Entry, _ func() int) core.Node {
													c := child()
													return v.sidebarNavRow(cx, "sidebar-child:"+c.Name, "sidebar-pin-child:"+c.Name, c.Name, c.Path, 14, func() bool { return false })
												},
											)
										},
									},
								},
							}
						},
					)
				},
				Else: func(cx *core.Scope) core.Node {
					// At filesystem root (no siblings): show immediate subfolders directly.
					return core.Each(
						func() []folder.Entry { return listed.Get().Children },
						func(e folder.Entry) string { return e.Path },
						func(cx *core.Scope, child func() folder.Entry, _ func() int) core.Node {
							c := child()
							return v.sidebarNavRow(cx, "sidebar-child:"+c.Name, "sidebar-pin-child:"+c.Name, c.Name, c.Path, 0, func() bool { return false })
						},
					)
				},
			}
		},
	}

	navScrollRef := &core.Ref{}
	navScrollY := core.NewSignal(cx, core.Points(0))
	var navViewH, navContentH core.Points
	syncNavFade := func() {
		if navContentH <= navViewH && navScrollY.GetUntracked() != 0 {
			navScrollY.Set(0)
		}
	}

	var navBody []core.Node
	if effectiveOS(cx) == core.OSMacOS {
		// On macOS, sibling rows glide under the Navigation header and soften
		// as AppKit's soft scroll edge softens them: NSGo's soft edge blurs
		// them more toward the top, and a mask fades them into the sidebar's
		// material over the same band. Both come in as rows scroll under the
		// header, so the first row is sharp at rest.
		navBarHeight := core.NewSignal(cx, core.Points(38))
		navScroll := core.Scroll{
			TestID:      "sidebar-nav-scroll",
			Ref:         navScrollRef,
			EdgeEffects: core.EdgeEffects{Top: core.EdgeEffectSoft},
			Style:       core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
			OnLayout: func(b core.Bounds) {
				navViewH = b.Size.Height
				syncNavFade()
			},
			OnScroll: func(e core.ScrollEvent) {
				var y core.Points
				if e.ContentSize.Height > e.Size.Height {
					y = min(max(e.Offset.Y, 0), sidebarSoftEdgeTail)
				}
				if y != navScrollY.GetUntracked() {
					navScrollY.Set(y)
				}
			},
			Children: []core.Node{
				core.View{
					OnLayout: func(b core.Bounds) {
						navContentH = b.Size.Height
						syncNavFade()
					},
					Style: core.Style{Gap: 2},
					StyleFunc: func() core.Style {
						return core.Style{Padding: core.Edges{Top: navBarHeight.Get() + 2, Right: 10, Bottom: 10, Left: 10}}
					},
					Children: []core.Node{folderTree},
				},
			},
		}
		// edgeEnd is where the soft edge's blur and fade end: the header's
		// lower edge at rest, so the first row is sharp, moving down to half
		// NSGo's soft edge tail below it as rows scroll a tail's length under
		// the header, so rows soften a little before they reach it.
		edgeEnd := func() core.Points { return navBarHeight.Get() + 2 + navScrollY.Get()/2 }
		edgeBar := core.View{
			EdgeBar:       core.EdgeBar{Scroll: navScrollRef, Side: core.SideTop},
			PointerEvents: core.PointerEventsNone,
			Style:         core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0)},
			StyleFunc: func() core.Style {
				return core.Style{Height: core.Pt(max(0, edgeEnd()-sidebarSoftEdgeTail))}
			},
		}
		overlayHeader := core.View{
			TestID:       "sidebar-nav-header-overlay",
			ScrollTarget: func() *core.Ref { return navScrollRef },
			OnLayout: func(b core.Bounds) {
				if b.Size.Height > 0 && b.Size.Height != navBarHeight.GetUntracked() {
					navBarHeight.Set(b.Size.Height)
				}
			},
			Style: core.Style{
				Position: core.Absolute,
				Top:      core.Pt(0),
				Left:     core.Pt(0),
				Right:    core.Pt(0),
			},
			Children: []core.Node{
				navHeader,
			},
		}
		scrollWrap := core.View{
			TestID: "sidebar-nav-scroll-wrap",
			Style:  core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
			StyleFunc: func() core.Style {
				if navScrollY.Get() <= 0.5 {
					return core.Style{}
				}
				return core.Style{Mask: scrollUnderFadeMask(edgeEnd(), float32(navScrollY.Get()/sidebarSoftEdgeTail))}
			},
			Children: []core.Node{navScroll},
		}
		navBody = []core.Node{
			core.View{
				Style:    core.Style{Position: core.Relative, FlexGrow: 1, MinHeight: core.Pt(0)},
				Children: []core.Node{scrollWrap, edgeBar, overlayHeader},
			},
		}
	} else {
		// On Windows and Linux, keep the header above the scroll view and
		// soften the top edge with a scroll-triggered alpha mask fade.
		navScroll := core.Scroll{
			TestID: "sidebar-nav-scroll",
			Ref:    navScrollRef,
			Style:  core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
			OnLayout: func(b core.Bounds) {
				navViewH = b.Size.Height
				syncNavFade()
			},
			OnScroll: func(e core.ScrollEvent) {
				var y core.Points
				if e.ContentSize.Height > e.Size.Height {
					y = min(max(e.Offset.Y, 0), sidebarScrollFadeMax)
				}
				if y != navScrollY.GetUntracked() {
					navScrollY.Set(y)
				}
			},
			Children: []core.Node{
				core.View{
					OnLayout: func(b core.Bounds) {
						navContentH = b.Size.Height
						syncNavFade()
					},
					Style:    core.Style{Padding: core.Edges{Top: 2, Right: 10, Bottom: 10, Left: 10}, Gap: 2},
					Children: []core.Node{folderTree},
				},
			},
		}
		navBody = []core.Node{
			navHeader,
			core.View{
				TestID: "sidebar-nav-scroll-wrap",
				Style:  core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
				StyleFunc: func() core.Style {
					return core.Style{Mask: topScrollFadeMask(navScrollY.Get())}
				},
				Children: []core.Node{navScroll},
			},
		}
	}

	sidebarChildren := append([]core.Node{
		header,
		v.devicesSection(cx),
		placesSection,
	}, navBody...)

	return dragdrop.Area{
		Children: []core.Node{
			panelBehind(cx, sidebarWidth, core.View{
				TestID: "sidebar",
				StyleFunc: func() core.Style {
					return panelGlass(cx, core.Style{Width: core.Pt(sidebarWidth), FlexGrow: 1}, core.Edges{Right: 1})
				},
				Children: sidebarChildren,
			}),
		},
	}
}

// sidebarPlaceRow renders one built-in Place (Pictures, Desktop, Downloads).
func (v *viewer) sidebarPlaceRow(cx *core.Scope, p place) core.Node {
	isCurrent := func() bool {
		d := v.dir.Get()
		return d != "" && filepath.Clean(d) == p.path
	}
	row := v.sidebarRow(cx, "sidebar-place-"+p.id, func() string { return p.name(cx) }, p.path, 0, p.icon, isCurrent)
	return v.sidebarFolderContextMenu(cx, func() string { return p.path }, true, row)
}

// placesInsertionBar renders a macOS Finder-style horizontal drop insertion
// line with a circular left cap centered in the 2pt gap above or below a row.
func placesInsertionBar(cx *core.Scope, atTop bool) core.Node {
	return placesInsertionBarAt(cx, atTop, -4)
}

// placesInsertionBarAt renders the insertion bar positioned absolutely at the
// given top or bottom edge offset so it never resizes or shifts sidebar rows.
func placesInsertionBarAt(cx *core.Scope, atTop bool, edgeOffset core.Points) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		TestID: "sidebar-places-insertion-bar",
		StyleFunc: func() core.Style {
			s := core.Style{
				Position:      core.Absolute,
				Left:          core.Pt(4),
				Right:         core.Pt(4),
				Height:        core.Pt(6),
				PointerEvents: core.PointerEventsNone,
			}
			if atTop {
				s.Top = core.Pt(edgeOffset)
			} else {
				s.Bottom = core.Pt(edgeOffset)
			}
			return s
		},
		Children: []core.Node{
			core.View{
				StyleFunc: func() core.Style {
					return core.Style{
						Position:     core.Absolute,
						Left:         core.Pt(0),
						Top:          core.Pt(0),
						Width:        core.Pt(6),
						Height:       core.Pt(6),
						CornerRadius: 3,
						BorderWidth:  1.5,
						BorderColor:  colors.Accent(),
						Background:   ui.Chrome(cx),
					}
				},
			},
			core.View{
				StyleFunc: func() core.Style {
					return core.Style{
						Position:     core.Absolute,
						Left:         core.Pt(5),
						Right:        core.Pt(2),
						Top:          core.Pt(2),
						Height:       core.Pt(2),
						CornerRadius: 1,
						Background:   colors.Accent(),
					}
				},
			},
		},
	}
}

// sidebarPinnedRow renders one user-pinned folder inside Places, with hover
// unpin, context menu, drag-to-reorder, and zero-shift top/bottom insertion.
func (v *viewer) sidebarPinnedRow(cx *core.Scope, path string) core.Node {
	clean := normalizeFolderPath(path)
	key := pinnedRowKey(core.Untracked(cx, v.pinnedFolders.Get), clean)
	nameFn := func() string { return pinnedRowDisplay(v.pinnedFolders.Get(), clean) }
	isCurrent := func() bool {
		d := v.dir.Get()
		return d != "" && normalizeFolderPath(d) == clean
	}
	isDragged := func() bool {
		d := v.sidebarDrag.Get()
		return d.pinned && normalizeFolderPath(d.path) == clean
	}
	edge := core.NewSignal(cx, dropEdgeNone)
	computeEdge := func(e dragdrop.Event) dropEdge {
		d, ok := e.Data.(sidebarFolderDrag)
		if !ok || d.path == "" || normalizeFolderPath(d.path) == clean {
			return dropEdgeNone
		}
		after := e.Position.Y > 14
		if d.pinned && v.isNoOpPinnedDrop(d.path, clean, after) {
			return dropEdgeNone
		}
		if after {
			return dropEdgeAfter
		}
		return dropEdgeBefore
	}
	row := core.View{
		Style: core.Style{
			Group:    "sidebar-row",
			Position: core.Relative,
		},
		StyleFunc: func() core.Style {
			if isDragged() {
				return core.Style{Opacity: core.Alpha(0.35)}
			}
			return core.Style{Opacity: core.Alpha(1)}
		},
		Children: []core.Node{
			ui.Tooltip{
				Placement: core.PlaceRight,
				Text:      validUTF8(homeAbbreviated(clean)),
				Trigger:   v.sidebarRow(cx, "sidebar-pinned:"+key, nameFn, clean, 0, icons.Folder, isCurrent),
			},
			v.sidebarPinAction(cx, "sidebar-unpin:"+key, func() string { return clean }, true, isCurrent),
			core.Show{
				When: func() bool { return edge.Get() == dropEdgeBefore },
				Then: func(cx *core.Scope) core.Node { return placesInsertionBar(cx, true) },
			},
			core.Show{
				When: func() bool { return edge.Get() == dropEdgeAfter },
				Then: func(cx *core.Scope) core.Node { return placesInsertionBar(cx, false) },
			},
		},
	}
	draggable := dragdrop.Source{
		Threshold: 6,
		Data: func() any {
			return sidebarFolderDrag{path: clean, name: folderDisplayName(clean), pinned: true}
		},
		Preview: func(data any) core.Node {
			if d, ok := data.(sidebarFolderDrag); ok {
				return v.dragFolderPreview(cx, d.name)
			}
			return nil
		},
		OnStart: func(data any) {
			if d, ok := data.(sidebarFolderDrag); ok {
				v.sidebarDrag.Set(d)
			}
		},
		OnEnd: func(dragdrop.Result) {
			v.sidebarDrag.Set(sidebarFolderDrag{})
			v.placesInAppDropOver.Set(false)
			v.placesRowDropOver.Set(false)
			v.markSidebarDragEnded()
		},
		View: core.View{Children: []core.Node{row}},
	}
	target := dragdrop.Target{
		Accept: func(data any) bool {
			d, ok := data.(sidebarFolderDrag)
			return ok && d.path != "" && normalizeFolderPath(d.path) != clean && !v.isStandardPlaceUntracked(d.path)
		},
		OnEnter: func(e dragdrop.Event) {
			if d, ok := e.Data.(sidebarFolderDrag); ok && !d.pinned {
				v.placesRowDropOver.Set(true)
			}
			edge.Set(computeEdge(e))
		},
		OnMove: func(e dragdrop.Event) {
			edge.Set(computeEdge(e))
		},
		OnLeave: func(dragdrop.Event) {
			edge.Set(dropEdgeNone)
			v.placesRowDropOver.Set(false)
		},
		OnDrop: func(e dragdrop.Event) {
			curEdge := computeEdge(e)
			edge.Set(dropEdgeNone)
			v.placesRowDropOver.Set(false)
			if curEdge == dropEdgeNone {
				return
			}
			after := curEdge == dropEdgeAfter
			if d, ok := e.Data.(sidebarFolderDrag); ok {
				if d.pinned {
					v.movePinnedFolderRelative(d.path, clean, after)
				} else {
					v.pinFolderRelative(d.path, clean, after)
				}
			}
		},
		View: core.View{Children: []core.Node{draggable}},
	}
	return v.sidebarFolderContextMenu(cx, func() string { return clean }, true, target)
}

// sidebarNavRow renders one folder row in Navigation (sibling or subfolder)
// with hover pin/unpin button, context menu, and drag-to-Places support.
func (v *viewer) sidebarNavRow(cx *core.Scope, testID, pinTestID, name, path string, indent core.Points, selected func() bool) core.Node {
	clean := normalizeFolderPath(path)
	display := validUTF8(name)
	isDragged := func() bool {
		d := v.sidebarDrag.Get()
		return !d.pinned && normalizeFolderPath(d.path) == clean
	}
	row := core.View{
		Style: core.Style{
			Group:    "sidebar-row",
			Position: core.Relative,
		},
		StyleFunc: func() core.Style {
			if isDragged() {
				return core.Style{Opacity: core.Alpha(0.45)}
			}
			return core.Style{Opacity: core.Alpha(1)}
		},
		Children: []core.Node{
			v.sidebarRow(cx, testID, func() string { return display }, clean, indent, icons.Folder, selected),
			core.Show{
				When: func() bool { return !v.isStandardPlace(clean) },
				Then: func(cx *core.Scope) core.Node {
					return v.sidebarPinAction(cx, pinTestID, func() string { return clean }, false, selected)
				},
			},
		},
	}
	draggable := dragdrop.Source{
		Threshold: 6,
		Data: func() any {
			return sidebarFolderDrag{path: clean, name: display}
		},
		Preview: func(data any) core.Node {
			if d, ok := data.(sidebarFolderDrag); ok {
				return v.dragFolderPreview(cx, d.name)
			}
			return nil
		},
		OnStart: func(data any) {
			if d, ok := data.(sidebarFolderDrag); ok {
				v.sidebarDrag.Set(d)
			}
		},
		OnEnd: func(dragdrop.Result) {
			v.sidebarDrag.Set(sidebarFolderDrag{})
			v.placesInAppDropOver.Set(false)
			v.placesRowDropOver.Set(false)
			v.markSidebarDragEnded()
		},
		View: core.View{Children: []core.Node{row}},
	}
	return v.sidebarFolderContextMenu(cx, func() string { return clean }, false, draggable)
}

// dragFolderPreview renders the compact floating frosted pill following the
// pointer while dragging a folder row in the sidebar.
func (v *viewer) dragFolderPreview(cx *core.Scope, name string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		TestID: "sidebar-drag-preview",
		StyleFunc: func() core.Style {
			return ui.FinOf(cx).Glass().Over(core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          6,
				Height:       core.Pt(28),
				Padding:      core.Symmetric(0, 10),
				CornerRadius: 8,
				BorderCurve:  core.BorderCurveContinuous,
				BorderWidth:  1,
				BorderColor:  ui.Alpha(colors.Text(), 0.18),
				Background:   ui.Alpha(colors.Surface(), 0.88),
				GlassEffect:  core.GlassRegular,
				Shadows:      []core.BoxShadow{{Offset: core.Point{Y: 4}, Blur: 12, Color: core.RGBA(0x000000, 0.35)}},
			})
		},
		Children: []core.Node{
			ui.Icon(icons.Folder, 14, colors.Text),
			core.Text{
				Content:       validUTF8(name),
				MaxLines:      1,
				EllipsizeMode: core.EllipsizeTail,
				StyleFunc: func() core.Style {
					return core.Style{
						MaxWidth:   core.Pt(180),
						FontSize:   12.5,
						FontWeight: core.FontWeightMedium,
						Color:      colors.Text(),
					}
				},
			},
		},
	}
}

// sidebarPinAction renders the trailing pin/unpin icon button overlaid on the
// right edge of a sidebar row. It stays invisible until row hover/focus (or
// softly visible when already pinned in Navigation) without shifting the row's
// icon or label geometry.
func (v *viewer) sidebarPinAction(cx *core.Scope, testID string, pathFn func() string, unpinOnly bool, selected func() bool) core.Node {
	colors := ui.ColorsOf(cx)
	isPinned := func() bool {
		if unpinOnly {
			return true
		}
		return v.isPinnedFolder(pathFn())
	}
	labelFn := func() string {
		if isPinned() {
			return locales.SidebarUnpin(cx)
		}
		return locales.SidebarPin(cx)
	}
	iconFn := func() *core.SVG {
		if unpinOnly {
			return icons.X()
		}
		return icons.Pin()
	}
	return core.View{
		Style: core.Style{
			Position: core.Absolute,
			Top:      core.Pt(3),
			Right:    core.Pt(3),
		},
		Children: []core.Node{
			ui.Tooltip{
				Placement: core.PlaceRight,
				TextFunc:  labelFn,
				Trigger: base.Button{
					TestID:    testID,
					LabelFunc: labelFn,
					NoFocus:   true,
					OnPress: func(core.PressEvent) {
						p := core.Untracked(v.cx, pathFn)
						if unpinOnly {
							v.unpinFolder(p)
						} else {
							v.togglePinFolder(p)
						}
					},
					Style: core.Style{
						Width:          core.Pt(22),
						Height:         core.Pt(22),
						CornerRadius:   6,
						BorderCurve:    core.BorderCurveContinuous,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
						Transition:     core.Transition{Duration: 120 * time.Millisecond, Easing: core.EaseOut},
					},
					StyleFunc: func() core.Style {
						idleOpacity := core.Alpha(0)
						if !unpinOnly && isPinned() {
							idleOpacity = core.Alpha(0.72)
						}
						return core.Style{
							Opacity: idleOpacity,
							GroupStyle: &core.GroupStyle{
								Hover: &core.Style{
									Opacity: core.Alpha(1),
								},
								FocusWithin: &core.Style{
									Opacity: core.Alpha(1),
								},
							},
							Hover: &core.Style{
								Opacity:    core.Alpha(1),
								Background: ui.Alpha(colors.Text(), 0.14),
							},
							Active: &core.Style{
								Opacity:    core.Alpha(1),
								Background: ui.Alpha(colors.Text(), 0.22),
							},
							FocusVisible: ui.FocusRing(cx, -2),
						}
					},
					Children: []core.Node{
						core.Icon{
							SVGFunc: iconFn,
							Style: core.Style{
								Width:  core.Pt(12),
								Height: core.Pt(12),
							},
							StyleFunc: func() core.Style {
								if selected != nil && selected() {
									return core.Style{Color: ui.Alpha(colors.OnAccent(), 0.88)}
								}
								if !unpinOnly && isPinned() {
									return core.Style{Color: ui.Alpha(colors.Text(), 0.72)}
								}
								return core.Style{Color: colors.Muted()}
							},
						},
					},
				},
			},
		},
	}
}

// sidebarFolderContextMenu wraps a sidebar folder row with right-click Pin /
// Remove from Places, Copy Path, and Show in Finder actions.
func (v *viewer) sidebarFolderContextMenu(cx *core.Scope, pathFn func() string, inPlaces bool, trigger core.Node) core.Node {
	return ui.ContextMenu{
		Trigger: trigger,
		Children: []core.Node{
			core.Show{
				When: func() bool {
					p := pathFn()
					return p != "" && !v.isStandardPlace(p)
				},
				Then: func(cx *core.Scope) core.Node {
					pinned := func() bool { return inPlaces || v.isPinnedFolder(pathFn()) }
					return core.Group{
						ui.MenuItem{
							TestID: "sidebar-ctx-pin-toggle",
							TextFunc: func() string {
								if pinned() {
									return locales.SidebarUnpin(cx)
								}
								return locales.SidebarPin(cx)
							},
							Icon: func() *core.SVG {
								if pinned() {
									return icons.X()
								}
								return icons.Pin()
							},
							OnSelect: func() {
								p := core.Untracked(v.cx, pathFn)
								if inPlaces {
									v.unpinFolder(p)
								} else {
									v.togglePinFolder(p)
								}
							},
						},
						ui.MenuSeparator{},
					}
				},
			},
			ui.MenuItem{
				TestID:   "sidebar-ctx-copy-path",
				TextFunc: func() string { return locales.MenuCopyFolderPath(cx) },
				Icon:     icons.Copy,
				OnSelect: func() {
					if p := core.Untracked(v.cx, pathFn); p != "" {
						v.copyFolderPath(p)
					}
				},
			},
			v.revealMenuItem(cx, pathFn),
		},
	}
}

// revealMenuItem is the Show in Finder item of a sidebar row's context
// menu, revealing the folder pathFn names.
func (v *viewer) revealMenuItem(cx *core.Scope, pathFn func() string) core.Node {
	return ui.MenuItem{
		TestID:   "sidebar-ctx-reveal",
		TextFunc: func() string { return v.revealLabel(locales.For(cx)) },
		Icon:     icons.ExternalLink,
		OnSelect: func() {
			if p := core.Untracked(v.cx, pathFn); p != "" {
				desktop.RevealFile(v.cx, p, nil)
			}
		},
	}
}

// sidebarRowRadius returns the corner radius of sidebar items: 6 pt on
// Windows and Linux, 8 pt on macOS.
func sidebarRowRadius(cx *core.Scope) core.Points {
	if dedicatedTitleBar(cx) {
		return winControlRadius
	}
	return 8
}

// sidebarRow renders one clickable folder row in the sidebar.
// Typography, icon geometry and box dimensions stay identical between idle and
// selected states so highlighting a row never shifts its label or icon; the
// selected state uses a color-neutral frosted pill with crisp white ink so it
// stays legible over both bright and dark macOS sidebar vibrancy without
// casting blue light next to photographs.
func (v *viewer) sidebarRow(cx *core.Scope, testID string, nameFn func() string, path string, indent core.Points, icon func() *core.SVG, selected func() bool) core.Node {
	return v.sidebarRowButton(cx, testID, nameFn, func() { v.openSidebarDir(path) }, indent, 0, icon, selected)
}

// sidebarRowButton is sidebarRow pressing onPress, with trailing points
// kept clear on its right for buttons laid over it.
func (v *viewer) sidebarRowButton(cx *core.Scope, testID string, nameFn func() string, onPress func(), indent, trailing core.Points, icon func() *core.SVG, selected func() bool) core.Node {
	colors := ui.ColorsOf(cx)
	var svg *core.SVG
	if icon != nil {
		svg = icon()
	}
	return base.Button{
		TestID:    testID,
		LabelFunc: func() string { return validUTF8(nameFn()) },
		Selected:  selected,
		OnPress:   func(core.PressEvent) { onPress() },
		Style: core.Style{
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			Gap:          7,
			Height:       core.Pt(28),
			Padding:      core.Edges{Left: 7 + indent, Right: 7 + trailing},
			BorderWidth:  1,
			CornerRadius: sidebarRowRadius(cx),
			BorderCurve:  core.BorderCurveContinuous,
		},
		StyleFunc: func() core.Style {
			if selected() {
				return core.Style{
					Background:   core.RGBA(0xffffff, 0.16),
					BorderColor:  core.RGBA(0xffffff, 0.14),
					Shadows:      []core.BoxShadow{{Offset: core.Point{Y: 0.5}, Blur: 1.5, Color: core.RGBA(0x000000, 0.18)}},
					Hover:        &core.Style{Background: core.RGBA(0xffffff, 0.21)},
					Active:       &core.Style{Background: core.RGBA(0xffffff, 0.26)},
					GroupStyle:   &core.GroupStyle{Hover: &core.Style{Background: core.RGBA(0xffffff, 0.21)}},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			}
			return core.Style{
				BorderColor:  core.Transparent,
				Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
				Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
				GroupStyle:   &core.GroupStyle{Hover: &core.Style{Background: ui.Alpha(colors.Text(), 0.08)}},
				FocusVisible: ui.FocusRing(cx, -2),
			}
		},
		Children: []core.Node{
			core.Icon{
				SVG: svg,
				Style: core.Style{
					Width:      core.Pt(14),
					Height:     core.Pt(14),
					FlexShrink: core.NoShrink,
				},
				StyleFunc: func() core.Style {
					if selected() {
						return core.Style{Color: colors.OnAccent()}
					}
					return core.Style{Color: colors.Muted()}
				},
			},
			core.Text{
				ContentFunc:   func() string { return validUTF8(nameFn()) },
				MaxLines:      1,
				EllipsizeMode: core.EllipsizeTail,
				Style: core.Style{
					FlexGrow:   1,
					MinWidth:   core.Pt(0),
					FontSize:   12.5,
					FontWeight: core.FontWeightNormal,
				},
				StyleFunc: func() core.Style {
					if selected() {
						return core.Style{Color: colors.OnAccent()}
					}
					return core.Style{Color: ui.Alpha(colors.Text(), 0.86)}
				},
			},
		},
	}
}

const (
	// sidebarScrollFadeMax is the scroll distance and mask height used to
	// feather the top scroll edge on non-macOS Navigation lists and overflowing
	// Places lists.
	sidebarScrollFadeMax core.Points = 26
	// sidebarSoftEdgeTail is how far NSGo's soft edge blurs past its bars
	// (driver.SoftEdgeTail), and the scroll over which the Navigation
	// header's soft edge comes in.
	sidebarSoftEdgeTail core.Points = 24
)

// topScrollFadeMask builds a smooth ease-in vertical alpha mask that softens a
// list's top scroll edge proportionally to its scroll offset, returning nil at
// rest so the first visible row stays crisp.
func topScrollFadeMask(scrollY core.Points) *core.Gradient {
	fade := min(max(scrollY, 0), sidebarScrollFadeMax)
	if fade <= 0.5 {
		return nil
	}
	return &core.Gradient{
		Kind:  core.GradientLinear,
		Angle: 180,
		Space: core.ColorSpaceSRGB,
		Stops: []core.ColorStop{
			{Color: core.RGBA(0xffffff, 0.00), At: core.Pt(0)},
			{Color: core.RGBA(0xffffff, 0.03), At: core.Pt(fade * 0.20)},
			{Color: core.RGBA(0xffffff, 0.16), At: core.Pt(fade * 0.40)},
			{Color: core.RGBA(0xffffff, 0.46), At: core.Pt(fade * 0.60)},
			{Color: core.RGBA(0xffffff, 0.80), At: core.Pt(fade * 0.80)},
			{Color: core.RGBA(0xffffff, 1.00), At: core.Pt(fade)},
			{Color: core.RGBA(0xffffff, 1.00), At: core.Pct(100)},
		},
	}
}

// scrollUnderFadeMask fades the Navigation list into the sidebar's material
// over its soft edge's band, from clear at the top to opaque at end, where the
// blur ends too, as AppKit's soft scroll edge fades content into its bar. It
// eases in so the header's name stays legible over what passes under it, and
// strength (0 to 1) brings it in as rows scroll under the header.
func scrollUnderFadeMask(end core.Points, strength float32) *core.Gradient {
	k := min(max(strength, 0), 1)
	if k <= 0.01 || end <= 0 {
		return nil
	}
	const steps = 8
	stops := make([]core.ColorStop, 0, steps+2)
	for i := range steps + 1 {
		t := float32(i) / steps
		stops = append(stops, core.ColorStop{Color: core.RGBA(0xffffff, 1-(1-sidebarEdgeAlpha(t))*k), At: core.Pt(end * core.Points(t))})
	}
	stops = append(stops, core.ColorStop{Color: core.RGBA(0xffffff, 1), At: core.Pct(100)})
	return &core.Gradient{Kind: core.GradientLinear, Angle: 180, Space: core.ColorSpaceSRGB, Stops: stops}
}

// sidebarEdgeAlpha is the Navigation list's opacity t of the way down its soft
// edge's band.
func sidebarEdgeAlpha(t float32) float32 { return t * t * (3 - 2*t) }
