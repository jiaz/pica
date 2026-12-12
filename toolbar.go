package main

import (
	"path/filepath"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/locales"
)

const (
	// toolbarIdleDelay is how long the floating HUD pills stay visible
	// after pointer movement stops on the stage.
	toolbarIdleDelay = 2 * time.Second
	// toolbarLeaveDelay is how quickly the HUD fades after the pointer
	// leaves the stage.
	toolbarLeaveDelay = 300 * time.Millisecond
	// toolbarCompactWidth is the stage width below which secondary items
	// fold into menus so the pills never overflow.
	toolbarCompactWidth = 440
	// toolbarButtonSize is the circular hit target of each toolbar icon.
	toolbarButtonSize core.Points = 28
	// navTitleWide is the most room the top bar's title takes, its padding
	// included, and navTitleNarrow the most while it is compact.
	navTitleWide   core.Points = 180
	navTitleNarrow core.Points = 90
	// navPillWide is the room the title and the view switch's pill take in
	// the top bar at the title's widest, and navPillNarrow while it is
	// compact; topBarPillGap is the room between the title and the pills
	// after it, and between those pills.
	navPillWide   core.Points = 262
	navPillNarrow core.Points = 172
	topBarPillGap core.Points = 8
	// topBarToolbarWide is the photo toolbar's width in the top bar with
	// rotate and the RAW + JPEG switcher showing, the "•••" pill after it
	// included, and topBarToolbarNarrow with rotate folded into the menu;
	// topBarClipRest is what it takes on a clip beside the scrubber.
	topBarToolbarWide   core.Points = 420
	topBarToolbarNarrow core.Points = 350
	topBarClipRest      core.Points = 270
)

var toolbarFade = core.Transition{
	Duration: 160 * time.Millisecond,
	Easing:   core.EaseOut,
}

// hudVisible reports whether the photo-mode floating HUD (the top bar's
// title, view switch and "•••", and the bottom photo toolbar) is currently
// shown: also while
// a clip is paused, so its controls show how to play it.
func (v *viewer) hudVisible() bool {
	return v.toolbarPinned.Get() ||
		v.clipHoldsHUD() ||
		v.toolbarActive.Get() ||
		v.toolbarHover.Get() ||
		v.navHover.Get() ||
		v.toolbarMenuOpen.Get() ||
		v.pairMenuOpen.Get() ||
		(!v.usesWindowsTitleBar(v.cx) && v.navMenuOpen.Get()) ||
		v.toolbarFocused.Get() ||
		v.navFocused.Get()
}

// toolbarVisible reports whether the bottom photo toolbar is visible.
func (v *viewer) toolbarVisible() bool { return v.hudVisible() }

// navVisible reports whether the top-left navigation/view pill is visible:
// always shown in grid mode or on an empty browsed folder, and sharing the
// HUD auto-hide in photo mode.
func (v *viewer) navVisible() bool { return v.gridShown.Get() || v.current() == "" || v.hudVisible() }

// toolbarHeld reports, untracked, whether interaction keeps the HUD from
// auto-hiding.
func (v *viewer) toolbarHeld() bool {
	return core.Untracked(v.cx, v.toolbarPinned.Get) ||
		core.Untracked(v.cx, v.clipHoldsHUD) ||
		v.toolbarHover.GetUntracked() ||
		v.navHover.GetUntracked() ||
		v.toolbarMenuOpen.GetUntracked() ||
		v.pairMenuOpen.GetUntracked() ||
		(!core.Untracked(v.cx, func() bool { return v.usesWindowsTitleBar(v.cx) }) && v.navMenuOpen.GetUntracked()) ||
		v.toolbarFocused.GetUntracked() ||
		v.navFocused.GetUntracked()
}

// cancelToolbarHide stops any pending auto-hide timer so idle CPU stays ~0.
func (v *viewer) cancelToolbarHide() {
	if v.toolbarHideStop != nil {
		v.toolbarHideStop()
		v.toolbarHideStop = nil
	}
}

// scheduleToolbarHide arms a single one-shot timer to fade out the HUD
// unless something holds it visible.
func (v *viewer) scheduleToolbarHide(d time.Duration) {
	v.cancelToolbarHide()
	if v.toolbarHeld() {
		return
	}
	v.toolbarHideStop = v.cx.AfterFunc(d, func() {
		v.toolbarHideStop = nil
		if !v.toolbarHeld() {
			v.toolbarActive.Set(false)
		}
	})
}

// wakeToolbar reveals the floating HUD when the pointer enters or moves
// across the photo stage without dragging.
func (v *viewer) wakeToolbar(e core.MouseEvent) {
	if v.stageDragging || e.PressedButton != core.MouseButtonNone || v.shownPath() == "" {
		return
	}
	v.toolbarActive.Set(true)
	v.scheduleToolbarHide(toolbarIdleDelay)
}

// stageMouseLeave fades the floating HUD out shortly after the pointer
// leaves the stage, unless a pill is hovered or pinned.
func (v *viewer) stageMouseLeave(core.MouseEvent) {
	if v.toolbarActive.GetUntracked() && !v.toolbarHeld() {
		v.scheduleToolbarHide(toolbarLeaveDelay)
	}
}

func (v *viewer) setHoldSignal(sig *core.Signal[bool], on bool) {
	sig.Set(on)
	if on {
		v.cancelToolbarHide()
	} else if v.toolbarActive.GetUntracked() {
		v.scheduleToolbarHide(toolbarIdleDelay)
	}
}

func (v *viewer) setToolbarHover(on bool)    { v.setHoldSignal(v.toolbarHover, on) }
func (v *viewer) setNavHover(on bool)        { v.setHoldSignal(v.navHover, on) }
func (v *viewer) setToolbarMenuOpen(on bool) { v.setHoldSignal(v.toolbarMenuOpen, on) }
func (v *viewer) setPairMenuOpen(on bool)    { v.setHoldSignal(v.pairMenuOpen, on) }
func (v *viewer) setNavMenuOpen(on bool)     { v.setHoldSignal(v.navMenuOpen, on) }
func (v *viewer) setToolbarFocused(on bool)  { v.setHoldSignal(v.toolbarFocused, on) }
func (v *viewer) setNavFocused(on bool)      { v.setHoldSignal(v.navFocused, on) }

// toggleToolbarPinned switches whether the floating HUD stays visible
// without pointer movement, persisted between runs.
func (v *viewer) toggleToolbarPinned() {
	pinned := !core.Untracked(v.cx, v.toolbarPinned.Get)
	_ = v.toolbarPinned.Set(pinned)
	if pinned {
		v.cancelToolbarHide()
	} else if v.toolbarActive.GetUntracked() {
		v.scheduleToolbarHide(toolbarIdleDelay)
	}
}

// closeMenus closes any open toolbar, navigation or context menu,
// returning whether one was open.
func (v *viewer) closeMenus() bool {
	closed := false
	if v.toolbarMenuOpen.GetUntracked() {
		v.setToolbarMenuOpen(false)
		closed = true
	}
	if v.pairMenuOpen.GetUntracked() {
		v.setPairMenuOpen(false)
		closed = true
	}
	if v.navMenuOpen.GetUntracked() {
		v.setNavMenuOpen(false)
		closed = true
	}
	if v.contextMenuOpen.GetUntracked() {
		v.contextMenuOpen.Set(false)
		closed = true
	}
	return closed
}

// clipHoldsHUD says whether the current clip is paused, which keeps the HUD
// up.
func (v *viewer) clipHoldsHUD() bool {
	p := v.currentClip()
	if p == "" || v.gridShown.Get() {
		return false
	}
	v.changes.Get()
	return !v.broken[p] && !v.clipIsPlaying()
}

// toolbarCompact reports whether the stage is narrow enough that secondary
// controls should fold into menus; with the toolbar in the top bar, whether
// the bar is too narrow for the title, the view switch and the toolbar side
// by side.
func (v *viewer) toolbarCompact() bool {
	w := v.stage.Get().W
	if w <= 0 {
		return false
	}
	if v.toolbarInTopBar() && v.current() != "" && !v.gridShown.Get() {
		return v.topBarToolbarRoom() < navPillWide+topBarToolbarWide
	}
	return w < toolbarCompactWidth
}

// toolbarInTopBar reports whether the photo toolbar sits in the macOS top
// bar, as Settings can put it, rather than floating over the stage: not
// where the bar is too narrow for it beside the title and the view switch,
// even with all compact, nor in Windows' and Linux's own title bars.
func (v *viewer) toolbarInTopBar() bool {
	return v.toolbarPlace.Get() == toolbarTopBar && !v.usesWindowsTitleBar(v.cx) &&
		(v.stage.Get().W <= 0 || v.topBarToolbarRoom() >= navPillNarrow+topBarToolbarNarrow)
}

// setToolbarPlacement puts the photo toolbar over the stage
// (toolbarFloating) or in the top bar (toolbarTopBar), remembered between
// runs.
func (v *viewer) setToolbarPlacement(place string) {
	if place != toolbarTopBar {
		place = toolbarFloating
	}
	_ = v.toolbarPlace.Set(place)
}

// topBarToolbarRoom is the room the top bar leaves the title, the view
// switch, the photo toolbar and the "•••" pill: the bar's width (the stage's and the open Inspector's)
// less the sidebar toggle beside the window controls while the sidebar is
// closed, the Inspector toggle and the gaps between them.
func (v *viewer) topBarToolbarRoom() core.Points {
	bar := core.Points(v.stage.Get().W)
	if v.infoShown.Get() {
		bar += rightSidebarWidth
	}
	var left core.Points = 14
	if !v.sidebarPanel.open.Get() {
		left = closedSidebarToggleLeft(v.cx) + sidebarToggleSize + 10
	}
	right := inspectorToggleRight(v.cx) + sidebarToggleSize + 8
	return bar - left - topBarPillGap - right
}

// topBarScrubberWidth is a clip's scrubber's length in the top bar: what the
// bar leaves it beside the title, the view switch and the rest of the
// clip's toolbar, up to clipScrubberMin, and never under 80 pt.
func (v *viewer) topBarScrubberWidth() core.Points {
	nav := navPillWide
	if v.toolbarCompact() {
		nav = navPillNarrow
	}
	return max(80, min(clipScrubberMin, v.topBarToolbarRoom()-nav-topBarClipRest))
}

// glassPillStyle styles a floating glass capsule: Liquid Glass on macOS
// 26+ with frosted dark glass blur fallback elsewhere.
func glassPillStyle(cx *core.Scope) core.Style {
	c := ui.ColorsOf(cx)
	return ui.FinOf(cx).Glass().Over(core.Style{
		Direction:    core.Row,
		AlignItems:   core.AlignCenter,
		Gap:          2,
		Padding:      core.Symmetric(5, 8),
		CornerRadius: 22,
		BorderCurve:  core.BorderCurveContinuous,
		BorderWidth:  1,
		BorderColor:  ui.Alpha(c.Text(), 0.14),
		Background:   ui.Alpha(c.Surface(), 0.78),
		GlassEffect:  core.GlassRegular,
	})
}

// shortcutHint formats a localized action label with its platform key label
// for toolbar tooltips, e.g. "Rotate Left  [".
func shortcutHint(cx *core.Scope, label, key string) string {
	if key == "" {
		return label
	}
	return locales.ToolbarShortcut(cx, label, cx.KeyLabel(key))
}

// toolbarDivider is a subtle vertical hairline between groups in a pill.
func toolbarDivider(cx *core.Scope) core.Node {
	return base.ToolbarSeparator{
		Style: core.Style{Width: core.Pt(1), Height: core.Pt(16), Margin: core.Symmetric(0, 4)},
		StyleFunc: func() core.Style {
			return core.Style{Background: ui.Alpha(ui.ColorsOf(cx).Text(), 0.14)}
		},
	}
}

// toolbarAction is a circular ghost icon button inside a floating pill,
// with a tooltip on the tip side showing its name and keyboard shortcut.
func toolbarAction(cx *core.Scope, tip core.Placement, testID string, icon func() *core.SVG, label func() string, shortcut string, disabled func() bool, onPress func()) core.Node {
	colors := ui.ColorsOf(cx)
	btn := base.Button{
		TestID:    testID,
		LabelFunc: label,
		Disabled:  disabled,
		OnPress:   func(core.PressEvent) { onPress() },
		Desktop:   core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: core.Style{
			Width:          core.Pt(toolbarButtonSize),
			Height:         core.Pt(toolbarButtonSize),
			CornerRadius:   toolbarButtonSize / 2,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			Disabled:       ui.Dimmed(),
		},
		StyleFunc: func() core.Style {
			return core.Style{
				Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.10)},
				Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.18)},
				FocusVisible: ui.FocusRing(cx, -2),
			}
		},
		Children: []core.Node{ui.IconOf(icon, 16, colors.Text)},
	}
	return ui.Tooltip{
		Placement: tip,
		TextFunc:  func() string { return shortcutHint(cx, label(), shortcut) },
		Trigger:   btn,
	}
}

// toolbarToggle is a circular toggle icon button inside a floating pill,
// tinted in the accent color while on, with its tooltip on the tip side.
// When activeIcon is non-nil it replaces icon while the toggle is on.
func toolbarToggle(cx *core.Scope, tip core.Placement, testID string, icon, activeIcon func() *core.SVG, label func() string, shortcut string, on func() bool, disabled func() bool, onToggle func()) core.Node {
	colors := ui.ColorsOf(cx)
	tints := ui.TintsOf(cx)
	ink := func() core.Color {
		if on() {
			return colors.Accent()
		}
		return colors.Text()
	}
	glyph := ui.Icon(icon, 16, ink)
	if activeIcon != nil {
		glyph = ui.IconOf(func() *core.SVG {
			if on() {
				return activeIcon()
			}
			return icon()
		}, 16, ink)
	}
	btn := base.Toggle{
		TestID:   testID,
		Label:    label(),
		Pressed:  on,
		Disabled: disabled,
		OnChange: func(bool) { onToggle() },
		Style: core.Style{
			Width:          core.Pt(toolbarButtonSize),
			Height:         core.Pt(toolbarButtonSize),
			CornerRadius:   toolbarButtonSize / 2,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			Disabled:       ui.Dimmed(),
		},
		StyleFunc: func() core.Style {
			if on() {
				return core.Style{
					Background:   tints.Accent(),
					Hover:        &core.Style{Background: ui.Alpha(colors.Accent(), 0.24)},
					Active:       &core.Style{Background: ui.Alpha(colors.Accent(), 0.30)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			}
			return core.Style{
				Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.10)},
				Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.18)},
				FocusVisible: ui.FocusRing(cx, -2),
			}
		},
		Children: []core.Node{glyph},
	}
	return ui.Tooltip{
		Placement: tip,
		TextFunc:  func() string { return shortcutHint(cx, label(), shortcut) },
		Trigger:   btn,
	}
}

// navModeSegment is one half of the top-left Single Photo / All Photos
// segmented view switcher.
func navModeSegment(cx *core.Scope, testID string, icon func() *core.SVG, label func() string, shortcut string, active func() bool, onPress func()) core.Node {
	colors := ui.ColorsOf(cx)
	ink := func() core.Color {
		if active() {
			return colors.Text()
		}
		return colors.Muted()
	}
	btn := base.Button{
		TestID:    testID,
		LabelFunc: label,
		Selected:  active,
		OnPress:   func(core.PressEvent) { onPress() },
		Desktop:   core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: core.Style{
			Width:          core.Pt(30),
			Height:         core.Pt(24),
			CornerRadius:   12,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
		},
		StyleFunc: func() core.Style {
			if active() {
				return core.Style{
					Background:   ui.Alpha(colors.Text(), 0.16),
					FocusVisible: ui.FocusRing(cx, -2),
				}
			}
			return core.Style{
				Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
				Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
				FocusVisible: ui.FocusRing(cx, -2),
			}
		},
		Children: []core.Node{ui.Icon(icon, 14, ink)},
	}
	return ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return shortcutHint(cx, label(), shortcut) },
		Trigger:   btn,
	}
}

// navFolderName returns the display name of the currently browsed folder.
func (v *viewer) navFolderName() string {
	d := v.dir.Get()
	if d == "" {
		if f := v.folder.Get(); f != nil {
			d = f.Dir
		}
	}
	if d == "" {
		return ""
	}
	name := filepath.Base(d)
	if name == "" || name == string(filepath.Separator) {
		return validUTF8(d)
	}
	return validUTF8(name)
}

// navPositionText formats the current photo position ("1 / 24") or folder
// count ("24 photos", or "20 photos, 4 videos" with clips, in grid mode or
// on an empty folder).
func (v *viewer) navPositionText(cx *core.Scope) string {
	f := v.folder.Get()
	if f == nil || f.Len() == 0 {
		if v.dir.Get() != "" {
			return locales.GridCount(cx, 0)
		}
		return ""
	}
	if v.gridShown.Get() {
		return v.navCountText(cx, f)
	}
	return locales.ToolbarPosition(cx, strconv.Itoa(v.index.Get()+1), strconv.Itoa(f.Len()))
}

// navCountText is the folder's count: "24 photos", or "20 photos, 4
// videos" with clips.
func (v *viewer) navCountText(cx *core.Scope, f *folder.Folder) string {
	clips := 0
	for i := range f.Len() {
		if isClip(f.Path(i)) {
			clips++
		}
	}
	if clips == 0 {
		return locales.GridCount(cx, f.Len())
	}
	return cardCountsText(cx, f.Len()-clips, clips)
}

// navSubtitleWidest is what the title's second line says at its widest in
// either view, the count and the last photo's position, which the title
// keeps room for, so switching views or stepping never moves what follows
// it.
func (v *viewer) navSubtitleWidest(cx *core.Scope) (count, position string) {
	f := v.folder.Get()
	if f == nil || f.Len() == 0 {
		return "", ""
	}
	n := strconv.Itoa(f.Len())
	return v.navCountText(cx, f), locales.ToolbarPosition(cx, n, n)
}

// navReserve is an unseen line of the title's second line's type, of no
// height, holding the title as wide as text says.
func navReserve(text func() string) core.Node {
	return core.Text{
		ContentFunc: text,
		MaxLines:    1,
		Style: core.Style{
			Height:      core.Pt(0),
			FontSize:    11,
			FontVariant: core.FontTabularNums,
			Visibility:  core.VisibilityHidden,
		},
	}
}

// navBar is the top bar's row after the sidebar toggle, anchored in the same
// spot across single-photo and grid modes so switching views never jumps:
// the folder's name over the position, plain text as a document's title is
// in Preview; the Single Photo / All Photos switch; the photo toolbar where
// Settings puts it in the top bar; and the "•••" menu last.
func (v *viewer) navBar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	inPhoto := func() bool { return !v.gridShown.Get() }
	inGrid := func() bool { return v.gridShown.Get() }

	modeSwitch := core.View{
		TestID: "nav-mode-switch",
		StyleFunc: func() core.Style {
			return core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          2,
				Padding:      core.All(2),
				CornerRadius: 14,
				Background:   ui.Alpha(colors.Text(), 0.06),
			}
		},
		Children: []core.Node{
			navModeSegment(cx, "nav-mode-photo", icons.Image, func() string { return locales.MenuSinglePhoto(cx) }, "g", inPhoto, v.closeGrid),
			navModeSegment(cx, "nav-mode-grid", icons.LayoutGrid, func() string { return locales.MenuGrid(cx) }, "g", inGrid, func() {
				if v.folder.GetUntracked() != nil {
					v.gridShown.Set(true)
				}
			}),
		},
	}

	// The title: text in the bar, not a control, so the bar under it still
	// drags and zooms the window.
	title := core.View{
		TestID: "nav-title",
		StyleFunc: func() core.Style {
			w := navTitleWide
			if v.toolbarCompact() {
				w = navTitleNarrow
			}
			return core.Style{
				Direction:      core.Column,
				JustifyContent: core.JustifyCenter,
				MaxWidth:       core.Pt(w),
				Padding:        core.Edges{Left: 4, Right: 4},
				PointerEvents:  core.PointerEventsNone,
			}
		},
		Children: []core.Node{
			core.Text{
				TestID:        "nav-folder",
				ContentFunc:   v.navFolderName,
				MaxLines:      1,
				EllipsizeMode: core.EllipsizeTail,
				StyleFunc: func() core.Style {
					return core.Style{
						FontSize:   13,
						FontWeight: core.FontWeightSemibold,
						Color:      colors.Text(),
					}
				},
			},
			core.Text{
				TestID:        "nav-position",
				ContentFunc:   func() string { return v.navPositionText(cx) },
				MaxLines:      1,
				EllipsizeMode: core.EllipsizeTail,
				StyleFunc: func() core.Style {
					return core.Style{
						FontSize:    11,
						FontVariant: core.FontTabularNums,
						Color:       colors.Muted(),
					}
				},
			},
			// Room for the second line at its widest, unseen.
			navReserve(func() string { c, _ := v.navSubtitleWidest(cx); return c }),
			navReserve(func() string { _, p := v.navSubtitleWidest(cx); return p }),
		},
	}

	moreMenu := ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return locales.NavMore(cx) },
		Trigger: ui.Menu{
			TestID:       "nav-menu",
			Open:         v.navMenuOpen.Get,
			OnOpenChange: func(open bool, _ base.Reason) { v.setNavMenuOpen(open) },
			Placement:    core.PlaceBottom,
			Align:        core.AlignStart,
			LabelFunc:    func() string { return locales.NavMore(cx) },
			Trigger:      ui.Button{Style: core.Style{CornerRadius: toolbarButtonSize / 2}},
			Face: core.View{
				Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
				Style: core.Style{
					Width:          core.Pt(toolbarButtonSize),
					Height:         core.Pt(toolbarButtonSize),
					CornerRadius:   toolbarButtonSize / 2,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				StyleFunc: func() core.Style {
					if v.navMenuOpen.Get() {
						return core.Style{Background: ui.Alpha(colors.Text(), 0.16)}
					}
					return core.Style{
						GroupStyle: &core.GroupStyle{
							Hover:  &core.Style{Background: ui.Alpha(colors.Text(), 0.10)},
							Active: &core.Style{Background: ui.Alpha(colors.Text(), 0.18)},
						},
					}
				},
				Children: []core.Node{ui.Icon(icons.Ellipsis, 16, colors.Text)},
			},
			Children: v.moreMenuItems(cx),
		},
	}

	// navPill is a glass pill of the bar's controls holding the HUD while
	// the pointer or the focus is in it.
	navPill := func(testID string, child core.Node) core.Node {
		return core.View{
			TestID:       testID,
			OnMouseEnter: func(core.MouseEvent) { v.setNavHover(true) },
			OnMouseLeave: func(core.MouseEvent) { v.setNavHover(false) },
			OnFocusIn:    func() { v.setNavFocused(true) },
			OnFocusOut:   func() { v.setNavFocused(false) },
			Desktop:      core.DesktopViewProps{WindowDrag: core.WindowDragOff},
			StyleFunc: func() core.Style {
				s := glassPillStyle(cx)
				s.Height = core.Pt(sidebarToggleSize)
				s.Padding = core.Symmetric(0, (sidebarToggleSize-toolbarButtonSize)/2)
				s.CornerRadius = sidebarToggleSize / 2
				if v.navVisible() {
					s.PointerEvents = core.PointerEventsOn
				} else {
					s.PointerEvents = core.PointerEventsNone
				}
				return s
			},
			Children: []core.Node{child},
		}
	}

	return core.View{
		TestID: "nav-bar",
		StyleFunc: func() core.Style {
			visible := v.navVisible()
			var left core.Points = 14
			if !v.sidebarPanel.open.Get() {
				left = closedSidebarToggleLeft(cx) + sidebarToggleSize + 10
			}
			s := core.Style{
				Position:   core.Absolute,
				Top:        core.Pt((titleBarTop(cx) - sidebarToggleSize) / 2),
				Left:       core.Pt(left),
				Height:     core.Pt(sidebarToggleSize),
				Direction:  core.Row,
				AlignItems: core.AlignCenter,
				Gap:        topBarPillGap,
				Transition: toolbarFade,
			}
			if visible {
				s.Opacity = core.Alpha(1)
				s.Transform = core.Transform{TranslateY: 0}
				s.PointerEvents = core.PointerEventsBoxNone
			} else {
				s.Opacity = core.Alpha(0)
				s.Transform = core.Transform{TranslateY: -6}
				s.PointerEvents = core.PointerEventsNone
			}
			return s
		},
		Children: []core.Node{
			title,
			navPill("nav-pill", base.Toolbar{
				Axis:     base.Horizontal,
				Label:    locales.NavLabel(cx),
				TestID:   "nav-controls",
				Style:    core.Style{AlignItems: core.AlignCenter},
				Children: []core.Node{modeSwitch},
			}),
			// The photo toolbar, where Settings puts it in the top bar.
			core.Show{When: func() bool { return v.current() != "" && !v.gridShown.Get() && v.toolbarInTopBar() }, Then: v.topBarToolbar},
			navPill("nav-more", moreMenu),
		},
	}
}

// navMenuItems are the view and folder-navigation actions inside the
// navigation menu of Windows' and Linux's title bar.
func (v *viewer) navMenuItems(cx *core.Scope) []core.Node {
	items := v.folderMenuItems(cx)
	items = append(items, ui.MenuSeparator{})
	items = append(items, v.modeMenuItems(cx)...)
	items = append(items, ui.MenuSeparator{})
	return append(items, v.windowMenuItems(cx)...)
}

// moreMenuItems are the top bar's "•••" menu on macOS: the photo's actions
// while one shows, then the folder-navigation, view and app actions.
func (v *viewer) moreMenuItems(cx *core.Scope) []core.Node {
	noPhoto := func() bool { return v.current() == "" }
	items := []core.Node{
		core.Show{
			When: func() bool { return v.current() != "" && !v.gridShown.Get() },
			Then: func(cx *core.Scope) core.Node {
				return core.Group{
					core.Show{
						When: func() bool { return v.toolbarCompact() && !v.onClip() },
						Then: func(cx *core.Scope) core.Node {
							return core.Group{
								ui.MenuItem{TextFunc: func() string { return locales.MenuRotateLeft(cx) }, Icon: icons.RotateCcw, Shortcut: "[", Disabled: noPhoto, OnSelect: func() { v.rotate(-1) }},
								ui.MenuItem{TextFunc: func() string { return locales.MenuRotateRight(cx) }, Icon: icons.RotateCw, Shortcut: "]", Disabled: noPhoto, OnSelect: func() { v.rotate(1) }},
								ui.MenuSeparator{},
							}
						},
					},
					ui.MenuItem{TestID: "more-copy", TextFunc: func() string { return locales.MenuCopy(cx) }, Icon: icons.Copy, Shortcut: "mod+c", Disabled: noPhoto, OnSelect: v.copyPhoto},
					ui.MenuItem{TestID: "toolbar-copy-path", TextFunc: func() string { return locales.MenuCopyPath(cx) }, Icon: icons.Copy, Shortcut: "mod+alt+c", Disabled: noPhoto, OnSelect: v.copyPath},
					ui.MenuItem{TestID: "more-reveal", TextFunc: func() string { return v.revealLabel(locales.For(cx)) }, Icon: icons.ExternalLink, Disabled: noPhoto, OnSelect: v.reveal},
					ui.MenuItem{TestID: "more-trash", TextFunc: func() string { return locales.MenuTrash(cx) }, Icon: icons.Trash, Shortcut: "mod+backspace", Variant: ui.MenuItemDanger, Disabled: noPhoto, OnSelect: v.trash},
					ui.MenuSeparator{},
				}
			},
		},
	}
	items = append(items, v.folderMenuItems(cx)...)
	items = append(items, ui.MenuSeparator{})
	return append(items, v.windowMenuItems(cx)...)
}

// folderMenuItems are the folder-navigation actions of the "•••" and
// navigation menus.
func (v *viewer) folderMenuItems(cx *core.Scope) []core.Node {
	noParent := func() bool { return v.parentDir() == "" }
	noPrevSibling := func() bool {
		_, ok := v.siblingTarget(-1)
		return !ok
	}
	noNextSibling := func() bool {
		_, ok := v.siblingTarget(1)
		return !ok
	}
	return []core.Node{
		ui.MenuItem{
			TestID:   "nav-parent",
			TextFunc: func() string { return locales.MenuParentFolder(cx) },
			Icon:     icons.FolderUp,
			Shortcut: "mod+up",
			Disabled: noParent,
			OnSelect: v.openParent,
		},
		ui.MenuItem{
			TestID:   "nav-prev-folder",
			TextFunc: func() string { return locales.MenuPrevFolder(cx) },
			Icon:     icons.ChevronLeft,
			Shortcut: "mod+alt+left",
			Disabled: noPrevSibling,
			OnSelect: func() { v.stepSibling(-1) },
		},
		ui.MenuItem{
			TestID:   "nav-next-folder",
			TextFunc: func() string { return locales.MenuNextFolder(cx) },
			Icon:     icons.ChevronRight,
			Shortcut: "mod+alt+right",
			Disabled: noNextSibling,
			OnSelect: func() { v.stepSibling(1) },
		},
		core.Show{
			When: func() bool { return len(v.neighbors.Get().Siblings) > 1 },
			Then: func(cx *core.Scope) core.Node {
				return ui.Submenu{
					TestID: "nav-siblings-submenu",
					Text:   locales.SidebarSiblings(cx),
					Icon:   icons.Folders,
					Back:   locales.SidebarBack(cx),
					Children: []core.Node{
						core.Each(
							func() []folder.Entry { return v.neighbors.Get().Siblings },
							func(e folder.Entry) string { return e.Path },
							func(cx *core.Scope, item func() folder.Entry, _ func() int) core.Node {
								e := item()
								return ui.MenuItem{
									TestID: "nav-sibling:" + e.Name,
									Text:   validUTF8(e.Name),
									Checked: func() bool {
										d := v.dir.Get()
										return d != "" && filepath.Clean(d) == filepath.Clean(e.Path)
									},
									OnSelect: func() { v.openDir(e.Path) },
								}
							},
						),
					},
				}
			},
		},
		core.Show{
			When: func() bool { return len(v.neighbors.Get().Children) > 0 },
			Then: func(cx *core.Scope) core.Node {
				return ui.Submenu{
					TestID: "nav-subfolders-submenu",
					Text:   locales.SidebarSubfolders(cx),
					Icon:   icons.FolderTree,
					Back:   locales.SidebarBack(cx),
					Children: []core.Node{
						core.Each(
							func() []folder.Entry { return v.neighbors.Get().Children },
							func(e folder.Entry) string { return e.Path },
							func(cx *core.Scope, item func() folder.Entry, _ func() int) core.Node {
								e := item()
								return ui.MenuItem{
									TestID:   "nav-subfolder:" + e.Name,
									Text:     validUTF8(e.Name),
									Icon:     icons.Folder,
									OnSelect: func() { v.openDir(e.Path) },
								}
							},
						),
					},
				}
			},
		},
	}
}

// modeMenuItems are Single Photo and All Photos, in the navigation menu of
// Windows' and Linux's title bar.
func (v *viewer) modeMenuItems(cx *core.Scope) []core.Node {
	noFolder := func() bool { return v.folder.Get() == nil }
	return []core.Node{
		ui.MenuItem{
			TextFunc: func() string { return locales.MenuSinglePhoto(cx) },
			Shortcut: "g",
			Checked:  func() bool { return !v.gridShown.Get() },
			OnSelect: v.closeGrid,
		},
		ui.MenuItem{
			TextFunc: func() string { return locales.MenuGrid(cx) },
			Shortcut: "g",
			Checked:  v.gridShown.Get,
			Disabled: noFolder,
			OnSelect: func() {
				if v.folder.GetUntracked() != nil {
					v.gridShown.Set(true)
				}
			},
		},
	}
}

// windowMenuItems are the panels', grouping, first and last, opening and
// app actions of the "•••" and navigation menus.
func (v *viewer) windowMenuItems(cx *core.Scope) []core.Node {
	noFolder := func() bool { return v.folder.Get() == nil }
	noPhoto := func() bool { return v.current() == "" }
	return []core.Node{
		ui.MenuItem{TextFunc: func() string { return locales.MenuFoldersSidebar(cx) }, Shortcut: "b", Checked: v.sidebarShown.Get, OnSelect: v.toggleSidebar},
		ui.MenuItem{TextFunc: func() string { return locales.MenuInspector(cx) }, Shortcut: "i", Checked: v.infoShown.Get, Disabled: noPhoto, OnSelect: v.toggleInspector},
		ui.MenuItem{TextFunc: func() string { return locales.MenuFilmstrip(cx) }, Shortcut: "t", Checked: v.stripShown.Get, Disabled: noFolder, OnSelect: v.toggleStrip},
		ui.MenuItem{
			TextFunc: func() string {
				if cx.Env().FullScreen() {
					return locales.MenuExitFullScreen(cx)
				}
				return locales.MenuFullScreen(cx)
			},
			Icon: func() *core.SVG {
				if cx.Env().FullScreen() {
					return icons.Minimize2()
				}
				return icons.Maximize2()
			},
			Shortcut: "f",
			OnSelect: v.toggleFullScreen,
		},
		ui.MenuItem{TextFunc: func() string { return locales.MenuKeepToolbar(cx) }, Checked: v.toolbarPinned.Get, OnSelect: v.toggleToolbarPinned},
		ui.MenuItem{TestID: "nav-group-pairs", TextFunc: func() string { return locales.MenuGroupPairs(cx) }, Checked: v.groupPairs.Get, OnSelect: v.toggleGroupPairs},
		core.Show{
			When: v.groupPairs.Get,
			Then: func(cx *core.Scope) core.Node {
				return ui.Submenu{
					TestID: "nav-pair-prefer-submenu",
					Text:   locales.MenuPairPrefer(cx),
					Back:   locales.SidebarBack(cx),
					Children: []core.Node{
						ui.MenuItem{
							TestID:   "nav-pair-prefer-jpeg",
							TextFunc: func() string { return locales.PairFormatJpeg(cx) },
							Checked:  func() bool { return normalizePairPrefer(v.pairPrefer.Get()) == pairPreferJPEG },
							OnSelect: func() { v.setPairPrefer(pairPreferJPEG) },
						},
						ui.MenuItem{
							TestID:   "nav-pair-prefer-raw",
							TextFunc: func() string { return locales.PairFormatRaw(cx) },
							Checked:  func() bool { return normalizePairPrefer(v.pairPrefer.Get()) == pairPreferRAW },
							OnSelect: func() { v.setPairPrefer(pairPreferRAW) },
						},
					},
				}
			},
		},
		ui.MenuSeparator{},
		ui.MenuItem{TextFunc: func() string { return locales.MenuFirst(cx) }, Icon: icons.ChevronFirst, Shortcut: "home", Disabled: noFolder, OnSelect: v.first},
		ui.MenuItem{TextFunc: func() string { return locales.MenuLast(cx) }, Icon: icons.ChevronLast, Shortcut: "end", Disabled: noFolder, OnSelect: v.last},
		ui.MenuSeparator{},
		ui.MenuItem{TextFunc: func() string { return locales.MenuOpen(cx) }, Icon: icons.FolderOpen, Shortcut: "mod+o", OnSelect: func() { v.gridShown.Set(false); v.pick() }},
		ui.MenuItem{TextFunc: func() string { return locales.MenuOpenFolder(cx) }, Icon: icons.Folder, Shortcut: "mod+shift+o", OnSelect: func() { v.gridShown.Set(false); v.pickFolder() }},
		ui.MenuSeparator{},
		ui.MenuItem{TextFunc: func() string { return locales.MenuSettings(cx) }, Icon: icons.Settings, Shortcut: "mod+,", OnSelect: v.openSettings},
		ui.MenuItem{TestID: "nav-release-notes", TextFunc: func() string { return locales.MenuReleaseNotes(cx) }, Icon: icons.ScrollText, OnSelect: v.openReleaseNotes},
	}
}

// toolbar is the streamlined floating photo-action toolbar centered near
// the bottom of the photo stage.
func (v *viewer) toolbar(cx *core.Scope) core.Node {
	pill := v.toolbarPill(cx, false)
	return core.View{
		TestID: "toolbar",
		StyleFunc: func() core.Style {
			visible := v.toolbarVisible()
			s := core.Style{
				Position:       core.Absolute,
				Left:           core.Pt(0),
				Right:          core.Pt(0),
				Bottom:         core.Pt(16),
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				Transition:     toolbarFade,
			}
			if visible {
				s.Opacity = core.Alpha(1)
				s.Transform = core.Transform{TranslateY: 0}
				s.PointerEvents = core.PointerEventsBoxNone
			} else {
				s.Opacity = core.Alpha(0)
				s.Transform = core.Transform{TranslateY: 6}
				s.PointerEvents = core.PointerEventsNone
			}
			return s
		},
		Children: []core.Node{pill},
	}
}

// topBarToolbar is the same toolbar in the macOS top bar, as Settings can
// put it: in the top bar's row between the view switch and "•••", fading
// with them.
func (v *viewer) topBarToolbar(cx *core.Scope) core.Node {
	return core.View{
		TestID:   "toolbar",
		Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter},
		Children: []core.Node{v.toolbarPill(cx, true)},
	}
}

// toolbarPill is the photo toolbar: over the stage, one pill whose tips and
// menus open above it; in the top bar (top), a pill for each run of its
// controls, whose tips and menus open below them.
func (v *viewer) toolbarPill(cx *core.Scope, top bool) core.Node {
	colors := ui.ColorsOf(cx)
	tip := core.PlaceTop
	if top {
		tip = core.PlaceBottom
	}
	atFirst := func() bool { return v.folder.Get() == nil || v.index.Get() <= 0 }
	atLast := func() bool {
		f := v.folder.Get()
		return f == nil || v.index.Get() >= f.Len()-1
	}
	noPhoto := func() bool { return v.current() == "" }

	// Zoom readout button: displays "Fit" or "100%", toggling Fit ↔ 100%.
	zoomReadout := ui.Tooltip{
		Placement: tip,
		TextFunc: func() string {
			_, fitted := v.zoomStatus()
			if fitted {
				return shortcutHint(cx, locales.MenuActualSize(cx), "1")
			}
			return shortcutHint(cx, locales.MenuFit(cx), "0")
		},
		Trigger: base.Button{
			TestID: "toolbar-zoom",
			LabelFunc: func() string {
				_, fitted := v.zoomStatus()
				if fitted {
					return locales.MenuActualSize(cx)
				}
				return locales.MenuFit(cx)
			},
			Disabled: noPhoto,
			OnPress:  func(core.PressEvent) { v.toggleZoom() },
			Desktop:  core.DesktopViewProps{WindowDrag: core.WindowDragOff},
			Style: core.Style{
				MinWidth:       core.Pt(44),
				Height:         core.Pt(toolbarButtonSize),
				Padding:        core.Symmetric(0, 8),
				CornerRadius:   toolbarButtonSize / 2,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				Disabled:       ui.Dimmed(),
			},
			StyleFunc: func() core.Style {
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.10)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.18)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{
				core.Text{
					TestID: "toolbar-zoom-text",
					ContentFunc: func() string {
						pct, fitted := v.zoomStatus()
						if fitted {
							return locales.ToolbarFit(cx)
						}
						return locales.ToolbarPercent(cx, strconv.Itoa(pct))
					},
					MaxLines: 1,
					StyleFunc: func() core.Style {
						return core.Style{
							FontSize:    12,
							FontWeight:  core.FontWeightMedium,
							FontVariant: core.FontTabularNums,
							Color:       colors.Text(),
						}
					},
				},
			},
		},
	}

	// segment is one run of the toolbar's controls after the first: over
	// the stage, after a divider in the one pill; in the top bar, a pill of
	// its own.
	segment := func(cx *core.Scope, testID string, run core.Node) core.Node {
		if top {
			return v.topBarSegment(cx, testID, run)
		}
		return core.Group{toolbarDivider(cx), run}
	}

	// Rotate group, folded into the overflow menu on narrow windows.
	rotateGroup := core.Show{
		When: func() bool { return !v.toolbarCompact() && !v.onClip() },
		Then: func(cx *core.Scope) core.Node {
			return segment(cx, "toolbar-group-rotate",
				base.ToolbarGroup{
					Style: core.Style{AlignItems: core.AlignCenter, Gap: 2},
					Children: []core.Node{
						toolbarAction(cx, tip, "toolbar-rotate-left", icons.RotateCcw, func() string { return locales.MenuRotateLeft(cx) }, "[", noPhoto, func() { v.rotate(-1) }),
						toolbarAction(cx, tip, "toolbar-rotate-right", icons.RotateCw, func() string { return locales.MenuRotateRight(cx) }, "]", noPhoto, func() { v.rotate(1) }),
					},
				},
			)
		},
	}

	// RAW + JPEG pair switcher: shown only when Group RAW + JPEG is enabled
	// and the current photo has a paired companion file.
	pairGroup := core.Show{
		When: func() bool { return v.canSwitchPair(v.current()) },
		Then: func(cx *core.Scope) core.Node {
			cx.Cleanup(func() {
				if v.pairMenuOpen.GetUntracked() {
					v.setPairMenuOpen(false)
				}
			})
			return segment(cx, "toolbar-group-pair",
				ui.Tooltip{
					Placement: tip,
					TextFunc:  func() string { return shortcutHint(cx, locales.ToolbarPair(cx), "r") },
					Trigger: ui.Menu{
						TestID: "toolbar-pair",
						Open:   v.pairMenuOpen.Get,
						OnOpenChange: func(open bool, _ base.Reason) {
							v.setPairMenuOpen(open)
							if !open {
								v.cx.Post(func() {
									if ref := core.FocusedRef(v.cx); ref != nil {
										ref.Blur()
									}
								})
							}
						},
						Placement: tip,
						Align:     core.AlignCenter,
						LabelFunc: func() string { return locales.ToolbarPair(cx) },
						Trigger:   ui.Button{Style: core.Style{CornerRadius: toolbarButtonSize / 2}},
						Face: core.View{
							Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
							Style: core.Style{
								Direction:      core.Row,
								AlignItems:     core.AlignCenter,
								Gap:            5,
								Height:         core.Pt(toolbarButtonSize),
								Padding:        core.Symmetric(0, 8),
								CornerRadius:   toolbarButtonSize / 2,
								JustifyContent: core.JustifyCenter,
							},
							StyleFunc: func() core.Style {
								if v.pairMenuOpen.Get() {
									return core.Style{Background: ui.Alpha(colors.Text(), 0.16)}
								}
								return core.Style{
									GroupStyle: &core.GroupStyle{
										Hover:  &core.Style{Background: ui.Alpha(colors.Text(), 0.10)},
										Active: &core.Style{Background: ui.Alpha(colors.Text(), 0.18)},
									},
								}
							},
							Children: []core.Node{
								core.Show{
									When: func() bool { return !v.toolbarCompact() },
									Then: func(cx *core.Scope) core.Node {
										return ui.Icon(icons.Layers, 15, colors.Text)
									},
								},
								core.Text{
									TestID: "toolbar-pair-text",
									ContentFunc: func() string {
										return pairFormatLabelMsg(locales.For(cx), filepath.Base(v.current()))
									},
									MaxLines: 1,
									StyleFunc: func() core.Style {
										return core.Style{
											FontSize:   12,
											FontWeight: core.FontWeightMedium,
											Color:      colors.Text(),
										}
									},
								},
								ui.Icon(icons.ChevronDown, 12, colors.Muted),
							},
						},
						Children: []core.Node{
							ui.MenuItem{
								TestID: "pair-option-processed",
								TextFunc: func() string {
									proc, _, _, ok := v.pairFiles(v.current())
									if !ok {
										return locales.PairFormatJpeg(cx)
									}
									return pairFormatLabelMsg(locales.For(cx), proc)
								},
								Trailing: core.Text{
									ContentFunc: func() string {
										proc, _, _, _ := v.pairFiles(v.current())
										return validUTF8(proc)
									},
									MaxLines:      1,
									EllipsizeMode: core.EllipsizeTail,
									StyleFunc: func() core.Style {
										return core.Style{
											MaxWidth: core.Pt(180),
											Margin:   core.Edges{Left: 14},
											FontSize: 11.5,
											Color:    colors.Muted(),
										}
									},
								},
								Checked: func() bool {
									_, _, isRAW, ok := v.pairFiles(v.current())
									return ok && !isRAW
								},
								OnSelect: func() { v.selectPairRAW(false) },
							},
							ui.MenuItem{
								TestID:   "pair-option-raw",
								TextFunc: func() string { return locales.PairFormatRaw(cx) },
								Trailing: core.Text{
									ContentFunc: func() string {
										_, raw, _, _ := v.pairFiles(v.current())
										return validUTF8(raw)
									},
									MaxLines:      1,
									EllipsizeMode: core.EllipsizeTail,
									StyleFunc: func() core.Style {
										return core.Style{
											MaxWidth: core.Pt(180),
											Margin:   core.Edges{Left: 14},
											FontSize: 11.5,
											Color:    colors.Muted(),
										}
									},
								},
								Checked: func() bool {
									_, _, isRAW, ok := v.pairFiles(v.current())
									return ok && isRAW
								},
								OnSelect: func() { v.selectPairRAW(true) },
							},
						},
					},
				},
			)
		},
	}

	// Overflow photo-actions menu ("•••") anchored above the pill.
	moreMenu := ui.Tooltip{
		Placement: tip,
		TextFunc:  func() string { return locales.ToolbarMore(cx) },
		Trigger: ui.Menu{
			TestID:       "toolbar-more",
			Open:         v.toolbarMenuOpen.Get,
			OnOpenChange: func(open bool, _ base.Reason) { v.setToolbarMenuOpen(open) },
			Placement:    tip,
			Align:        core.AlignEnd,
			LabelFunc:    func() string { return locales.ToolbarMore(cx) },
			Trigger:      ui.Button{Style: core.Style{CornerRadius: toolbarButtonSize / 2}},
			Face: core.View{
				Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
				Style: core.Style{
					Width:          core.Pt(toolbarButtonSize),
					Height:         core.Pt(toolbarButtonSize),
					CornerRadius:   toolbarButtonSize / 2,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				StyleFunc: func() core.Style {
					if v.toolbarMenuOpen.Get() {
						return core.Style{Background: ui.Alpha(colors.Text(), 0.16)}
					}
					return core.Style{
						GroupStyle: &core.GroupStyle{
							Hover:  &core.Style{Background: ui.Alpha(colors.Text(), 0.10)},
							Active: &core.Style{Background: ui.Alpha(colors.Text(), 0.18)},
						},
					}
				},
				Children: []core.Node{ui.Icon(icons.Ellipsis, 16, colors.Text)},
			},
			Children: v.overflowMenuItems(cx),
		},
	}

	prevNext := base.ToolbarGroup{
		Style: core.Style{AlignItems: core.AlignCenter, Gap: 2},
		Children: []core.Node{
			toolbarAction(cx, tip, "toolbar-prev", icons.ChevronLeft, func() string { return locales.MenuPrevious(cx) }, "left", atFirst, func() { v.step(-1) }),
			toolbarAction(cx, tip, "toolbar-next", icons.ChevronRight, func() string { return locales.MenuNext(cx) }, "right", atLast, func() { v.step(1) }),
		},
	}
	// Zoom on a photo; on a clip, play, the time and mute
	zoomOrClip := core.Show{
		When: v.onClip,
		Then: func(cx *core.Scope) core.Node { return v.clipControls(cx, top) },
		Else: func(cx *core.Scope) core.Node {
			return base.ToolbarGroup{
				Style: core.Style{AlignItems: core.AlignCenter, Gap: 2},
				Children: []core.Node{
					toolbarAction(cx, tip, "toolbar-zoom-out", icons.Minus, func() string { return locales.MenuZoomOut(cx) }, "-", noPhoto, v.zoomOut),
					zoomReadout,
					toolbarAction(cx, tip, "toolbar-zoom-in", icons.Plus, func() string { return locales.MenuZoomIn(cx) }, "=", noPhoto, v.zoomIn),
				},
			}
		},
	}
	if top {
		// In the top bar, each run is a pill of its own, the bar's "•••"
		// after them.
		return base.Toolbar{
			Axis:   base.Horizontal,
			Label:  locales.ToolbarLabel(cx),
			TestID: "toolbar-controls",
			Style:  core.Style{AlignItems: core.AlignCenter, Gap: topBarPillGap},
			Children: []core.Node{
				v.topBarSegment(cx, "toolbar-group-step", prevNext),
				v.topBarSegment(cx, "toolbar-group-zoom", zoomOrClip),
				rotateGroup,
				pairGroup,
			},
		}
	}

	return core.View{
		TestID:       "toolbar-pill",
		OnMouseEnter: func(core.MouseEvent) { v.setToolbarHover(true) },
		OnMouseLeave: func(core.MouseEvent) { v.setToolbarHover(false) },
		OnFocusIn:    func() { v.setToolbarFocused(true) },
		OnFocusOut:   func() { v.setToolbarFocused(false) },
		Desktop:      core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		StyleFunc: func() core.Style {
			s := glassPillStyle(cx)
			if v.toolbarVisible() {
				s.PointerEvents = core.PointerEventsOn
			} else {
				s.PointerEvents = core.PointerEventsNone
			}
			return s
		},
		Children: []core.Node{
			base.Toolbar{
				Axis:   base.Horizontal,
				Label:  locales.ToolbarLabel(cx),
				TestID: "toolbar-controls",
				Style:  core.Style{AlignItems: core.AlignCenter, Gap: 2},
				Children: []core.Node{
					prevNext,
					toolbarDivider(cx),
					zoomOrClip,
					// Rotate (folds into overflow menu when narrow)
					rotateGroup,
					// RAW + JPEG pair switcher (shown only on grouped pairs)
					pairGroup,
					// Photo actions menu, where no top bar's "•••" holds them
					core.Show{
						When: func() bool { return v.usesWindowsTitleBar(cx) },
						Then: func(cx *core.Scope) core.Node { return core.Group{toolbarDivider(cx), moreMenu} },
					},
				},
			},
		},
	}
}

// topBarSegment is one run of the photo toolbar in the top bar: a glass
// pill of the view switch's height and shape, holding the HUD while the
// pointer or the focus is in it.
func (v *viewer) topBarSegment(cx *core.Scope, testID string, run core.Node) core.Node {
	return core.View{
		TestID:       testID,
		OnMouseEnter: func(core.MouseEvent) { v.setToolbarHover(true) },
		OnMouseLeave: func(core.MouseEvent) { v.setToolbarHover(false) },
		OnFocusIn:    func() { v.setToolbarFocused(true) },
		OnFocusOut:   func() { v.setToolbarFocused(false) },
		Desktop:      core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		StyleFunc: func() core.Style {
			s := glassPillStyle(cx)
			s.Height = core.Pt(sidebarToggleSize)
			s.Padding = core.Symmetric(0, (sidebarToggleSize-toolbarButtonSize)/2)
			s.CornerRadius = sidebarToggleSize / 2
			if v.toolbarVisible() {
				s.PointerEvents = core.PointerEventsOn
			} else {
				s.PointerEvents = core.PointerEventsNone
			}
			return s
		},
		Children: []core.Node{run},
	}
}

// overflowMenuItems are the photo-scoped actions inside the bottom
// toolbar's "•••" menu.
func (v *viewer) overflowMenuItems(cx *core.Scope) []core.Node {
	noPhoto := func() bool { return v.current() == "" }
	return []core.Node{
		core.Show{
			When: func() bool { return v.toolbarCompact() && !v.onClip() },
			Then: func(cx *core.Scope) core.Node {
				return core.Group{
					ui.MenuItem{TextFunc: func() string { return locales.MenuRotateLeft(cx) }, Icon: icons.RotateCcw, Shortcut: "[", Disabled: noPhoto, OnSelect: func() { v.rotate(-1) }},
					ui.MenuItem{TextFunc: func() string { return locales.MenuRotateRight(cx) }, Icon: icons.RotateCw, Shortcut: "]", Disabled: noPhoto, OnSelect: func() { v.rotate(1) }},
					ui.MenuSeparator{},
				}
			},
		},
		ui.MenuItem{TextFunc: func() string { return locales.MenuCopy(cx) }, Icon: icons.Copy, Shortcut: "mod+c", Disabled: noPhoto, OnSelect: v.copyPhoto},
		ui.MenuItem{TestID: "toolbar-copy-path", TextFunc: func() string { return locales.MenuCopyPath(cx) }, Icon: icons.Copy, Shortcut: "mod+alt+c", Disabled: noPhoto, OnSelect: v.copyPath},
		ui.MenuItem{TextFunc: func() string { return v.revealLabel(locales.For(cx)) }, Icon: icons.ExternalLink, Disabled: noPhoto, OnSelect: v.reveal},
		ui.MenuSeparator{},
		ui.MenuItem{TextFunc: func() string { return locales.MenuKeepToolbar(cx) }, Checked: v.toolbarPinned.Get, OnSelect: v.toggleToolbarPinned},
		ui.MenuSeparator{},
		ui.MenuItem{TextFunc: func() string { return locales.MenuTrash(cx) }, Icon: icons.Trash, Shortcut: "mod+backspace", Variant: ui.MenuItemDanger, Disabled: noPhoto, OnSelect: v.trash},
	}
}

// stageContextMenu wraps the photo stage with a right-click menu of the
// current photo's actions, or Open / Open Folder when the window is empty.
func (v *viewer) stageContextMenu(cx *core.Scope, stage core.Node) core.Node {
	noFolder := func() bool { return v.folder.Get() == nil }
	noPhoto := func() bool { return v.current() == "" }
	return ui.ContextMenu{
		TestID:       "stage-menu",
		Open:         v.contextMenuOpen.Get,
		OnOpenChange: func(open bool, _ base.Reason) { v.contextMenuOpen.Set(open) },
		Style:        core.Style{FlexGrow: 1},
		Trigger:      stage,
		Children: []core.Node{
			core.Show{
				When: func() bool { return v.current() != "" },
				Then: func(cx *core.Scope) core.Node {
					return core.Group{
						core.Show{
							When: v.onClip,
							Then: v.clipMenuItems,
							Else: func(cx *core.Scope) core.Node {
								return core.Group{
									ui.MenuItem{TextFunc: func() string { return locales.MenuFit(cx) }, Shortcut: "0", Disabled: noPhoto, OnSelect: v.fit},
									ui.MenuItem{TextFunc: func() string { return locales.MenuActualSize(cx) }, Shortcut: "1", Disabled: noPhoto, OnSelect: v.actualSize},
									ui.MenuSeparator{},
									ui.MenuItem{TextFunc: func() string { return locales.MenuRotateLeft(cx) }, Icon: icons.RotateCcw, Shortcut: "[", Disabled: noPhoto, OnSelect: func() { v.rotate(-1) }},
									ui.MenuItem{TextFunc: func() string { return locales.MenuRotateRight(cx) }, Icon: icons.RotateCw, Shortcut: "]", Disabled: noPhoto, OnSelect: func() { v.rotate(1) }},
								}
							},
						},
						core.Show{
							When: func() bool { return v.canSwitchPair(v.current()) },
							Then: func(cx *core.Scope) core.Node {
								return core.Group{
									ui.MenuSeparator{},
									ui.MenuItem{
										TestID:   "stage-switch-pair",
										TextFunc: func() string { return v.pairSwitchLabelMsg(locales.For(cx), v.current()) },
										Icon:     icons.Layers,
										Shortcut: "r",
										OnSelect: func() { v.togglePairFile() },
									},
								}
							},
						},
						ui.MenuSeparator{},
						ui.MenuItem{TextFunc: func() string { return locales.MenuFoldersSidebar(cx) }, Shortcut: "b", Checked: v.sidebarShown.Get, OnSelect: v.toggleSidebar},
						ui.MenuItem{TextFunc: func() string { return locales.MenuInspector(cx) }, Shortcut: "i", Checked: v.infoShown.Get, Disabled: noPhoto, OnSelect: v.toggleInspector},
						ui.MenuItem{TextFunc: func() string { return locales.MenuGrid(cx) }, Shortcut: "g", Checked: v.gridShown.Get, Disabled: noFolder, OnSelect: v.toggleGrid},
						ui.MenuItem{TextFunc: func() string { return locales.MenuFilmstrip(cx) }, Shortcut: "t", Checked: v.stripShown.Get, Disabled: noFolder, OnSelect: v.toggleStrip},
						ui.MenuItem{TextFunc: func() string { return locales.MenuKeepToolbar(cx) }, Checked: v.toolbarPinned.Get, OnSelect: v.toggleToolbarPinned},
						ui.MenuItem{TextFunc: func() string { return locales.MenuGroupPairs(cx) }, Checked: v.groupPairs.Get, OnSelect: v.toggleGroupPairs},
						ui.MenuSeparator{},
						ui.MenuItem{TextFunc: func() string { return locales.MenuCopy(cx) }, Icon: icons.Copy, Shortcut: "mod+c", Disabled: noPhoto, OnSelect: v.copyPhoto},
						ui.MenuItem{TestID: "stage-copy-path", TextFunc: func() string { return locales.MenuCopyPath(cx) }, Icon: icons.Copy, Shortcut: "mod+alt+c", Disabled: noPhoto, OnSelect: v.copyPath},
						ui.MenuItem{TextFunc: func() string { return v.revealLabel(locales.For(cx)) }, Icon: icons.ExternalLink, Disabled: noPhoto, OnSelect: v.reveal},
						ui.MenuSeparator{},
						ui.MenuItem{TextFunc: func() string { return locales.MenuSettings(cx) }, Icon: icons.Settings, Shortcut: "mod+,", OnSelect: v.openSettings},
						ui.MenuSeparator{},
						ui.MenuItem{TextFunc: func() string { return locales.MenuTrash(cx) }, Icon: icons.Trash, Shortcut: "mod+backspace", Variant: ui.MenuItemDanger, Disabled: noPhoto, OnSelect: v.trash},
					}
				},
				Else: func(cx *core.Scope) core.Node {
					return core.Group{
						ui.MenuItem{TextFunc: func() string { return locales.MenuOpen(cx) }, Icon: icons.FolderOpen, Shortcut: "mod+o", OnSelect: v.pick},
						ui.MenuItem{TextFunc: func() string { return locales.MenuOpenFolder(cx) }, Icon: icons.Folder, Shortcut: "mod+shift+o", OnSelect: v.pickFolder},
						ui.MenuSeparator{},
						ui.MenuItem{TextFunc: func() string { return locales.MenuFoldersSidebar(cx) }, Shortcut: "b", Checked: v.sidebarShown.Get, OnSelect: v.toggleSidebar},
						ui.MenuItem{TextFunc: func() string { return locales.MenuSettings(cx) }, Icon: icons.Settings, Shortcut: "mod+,", OnSelect: v.openSettings},
					}
				},
			},
		},
	}
}

// copyFeedback renders a subtle, non-interactive floating glass pill briefly
// after copying a file or folder path, or when a card wasn't ejected.
func (v *viewer) copyFeedback(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	pill := core.View{
		TestID: "copy-toast-pill",
		StyleFunc: func() core.Style {
			s := glassPillStyle(cx)
			s.Height = core.Pt(30)
			s.Padding = core.Symmetric(0, 12)
			s.CornerRadius = 15
			s.Gap = 6
			s.PointerEvents = core.PointerEventsNone
			return s
		},
		Children: []core.Node{
			ui.IconOf(func() *core.SVG {
				if v.copyNoticeKind.Get().failed() {
					return icons.Eject()
				}
				return icons.Check()
			}, 13, func() core.Color {
				if v.copyNoticeKind.Get().failed() {
					return colors.Muted()
				}
				return colors.Accent()
			}),
			core.Text{
				TestID: "copy-toast-text",
				ContentFunc: func() string {
					switch v.copyNoticeKind.Get() {
					case copyNoticeFolderPath:
						return locales.ToastFolderPathCopied(cx)
					case copyNoticeEjectBusy:
						return locales.ToastEjectBusy(cx, validUTF8(v.copyNoticeName.Get()))
					case copyNoticeEjectFailed:
						return locales.ToastEjectFailed(cx, validUTF8(v.copyNoticeName.Get()))
					}
					return locales.ToastPathCopied(cx)
				},
				MaxLines: 1,
				StyleFunc: func() core.Style {
					return core.Style{
						FontSize:   12,
						FontWeight: core.FontWeightMedium,
						Color:      colors.Text(),
					}
				},
			},
		},
	}

	return core.View{
		TestID: "copy-toast",
		StyleFunc: func() core.Style {
			visible := v.copyNoticeVisible.Get()
			var bottom core.Points = 20
			if v.stripPanel.open.Get() {
				bottom += stripHeight
			}
			if v.current() != "" && !v.gridShown.Get() && v.toolbarVisible() && !v.toolbarInTopBar() {
				bottom += 52 // above the toolbar
			}
			s := core.Style{
				Position:       core.Absolute,
				Left:           core.Pt(0),
				Right:          core.Pt(0),
				Bottom:         core.Pt(bottom),
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				PointerEvents:  core.PointerEventsNone,
				Transition:     toolbarFade,
			}
			if visible {
				s.Opacity = core.Alpha(1)
				s.Transform = core.Transform{TranslateY: 0}
			} else {
				s.Opacity = core.Alpha(0)
				s.Transform = core.Transform{TranslateY: 6}
			}
			return s
		},
		Children: []core.Node{pill},
	}
}
