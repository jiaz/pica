package main

import (
	"os"
	"path/filepath"

	"github.com/nsgo-dev/nsgo/base"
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

// closedSidebarToggleLeft returns the X offset for the floating sidebar toggle
// button when the sidebar is closed: right beside the macOS traffic lights when
// windowed, or aligned with the stage's left margin in full screen / headless.
func closedSidebarToggleLeft(cx *core.Scope) core.Points {
	if left := desktop.TitleBar(cx).Left; left > 0 {
		return left + 4
	}
	return 14
}

// sidebarToggleButton renders the circular Liquid Glass sidebar toggle button,
// used both at the top-right of the open sidebar (like macOS Photos) and beside
// the window controls when the sidebar is closed.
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

// closedSidebarToggle floats the circular sidebar toggle button beside the
// window controls whenever the sidebar is closed. In windowed mode it stays
// visible alongside the traffic lights (including on an empty window); in full
// screen it follows the floating HUD auto-hide so the photo stays unobstructed.
func (v *viewer) closedSidebarToggle(cx *core.Scope) core.Node {
	return core.View{
		TestID:  "sidebar-toggle-bar",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		StyleFunc: func() core.Style {
			top := (titleBarTop(cx) - sidebarToggleSize) / 2
			visible := !cx.Env().FullScreen() || v.navVisible()
			s := core.Style{
				Position:   core.Absolute,
				Top:        core.Pt(top),
				Left:       core.Pt(closedSidebarToggleLeft(cx)),
				Transition: toolbarFade,
			}
			if visible {
				s.Opacity = core.Alpha(1)
				s.Transform = core.Transform{TranslateY: 0}
				s.PointerEvents = core.PointerEventsOn
			} else {
				s.Opacity = core.Alpha(0)
				s.Transform = core.Transform{TranslateY: -6}
				s.PointerEvents = core.PointerEventsNone
			}
			return s
		},
		Children: []core.Node{v.sidebarToggleButton(cx)},
	}
}

// topDragBar is a transparent window-drag handle spanning the top title-bar
// height across the stage/grid so a window with no separate title bar can
// always be dragged (and double-clicked to zoom) from its top edge.
func (v *viewer) topDragBar(cx *core.Scope) core.Node {
	return core.View{
		TestID:       "window-drag-bar",
		Desktop:      core.DesktopViewProps{WindowDrag: core.WindowDragOn},
		OnMouseEnter: v.wakeToolbar,
		OnMouseMove:  v.wakeToolbar,
		OnMouseLeave: v.stageMouseLeave,
		OnFileDrop:   v.handleFileDrop,
		StyleFunc: func() core.Style {
			var right core.Points
			if v.infoShown.Get() && v.current() != "" && !v.gridShown.Get() {
				right = infoWidth
			}
			return core.Style{
				Position: core.Absolute,
				Top:      core.Pt(0),
				Left:     core.Pt(0),
				Right:    core.Pt(right),
				Height:   core.Pt(titleBarTop(cx)),
			}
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
// current directory. If siblings haven't been loaded yet (e.g. sidebar closed),
// it reads them off the engine goroutine and jumps directly.
func (v *viewer) stepSibling(delta int) {
	dir := v.dir.GetUntracked()
	if dir == "" {
		return
	}
	nb := v.neighbors.GetUntracked()
	if filepath.Clean(nb.Dir) == filepath.Clean(dir) {
		if target, ok := folder.SiblingStep(dir, nb.Siblings, delta); ok {
			v.openDir(target)
		}
		return
	}
	go func() {
		loaded := folder.ReadNeighbors(dir)
		v.cx.Post(func() {
			if filepath.Clean(v.dir.GetUntracked()) != filepath.Clean(dir) {
				return
			}
			v.neighbors.Set(loaded)
			if target, ok := folder.SiblingStep(dir, loaded.Siblings, delta); ok {
				v.openDir(target)
			}
		})
	}()
}

// syncNeighbors lazily reads the current directory's parent, siblings and
// subfolders off the engine goroutine whenever folder browsing UI needs them,
// keeping cold double-click launches free of extra filesystem I/O.
func (v *viewer) syncNeighbors() {
	dir := v.dir.Get()
	if dir == "" {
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
	prev := v.neighbors.GetUntracked()
	if filepath.Clean(prev.Dir) == clean {
		return
	}
	// While openDir is already listing clean off the engine, avoid launching a
	// competing ReadDir(clean); openDir will re-call syncNeighbors once done.
	if v.openingDir == clean {
		return
	}
	v.neighborsGen++
	gen := v.neighborsGen
	haveChildren := v.openedDir == clean
	children := v.openedSubdirs
	parent, hasParent := folder.Parent(clean)
	// Navigating between siblings under the same parent can reuse the already
	// listed sibling slice alongside the opened folder's subdirectories with
	// zero extra ReadDir round-trips.
	if haveChildren && (!hasParent || (prev.Parent == parent && len(prev.Siblings) > 0)) {
		v.neighbors.Set(folder.Neighbors{
			Dir:      clean,
			Parent:   parent,
			Siblings: prev.Siblings,
			Children: children,
		})
		return
	}
	go func() {
		var nb folder.Neighbors
		if haveChildren {
			nb = folder.ReadNeighborsWithChildren(clean, children)
		} else {
			nb = folder.ReadNeighbors(clean)
		}
		v.cx.Post(func() {
			if gen != v.neighborsGen || filepath.Clean(v.dir.GetUntracked()) != clean {
				return
			}
			v.neighbors.Set(nb)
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

// sidebar is the collapsible left folder browser: fixed Places at the top
// (Pictures, Desktop, Downloads), followed by Navigation with an Open Folder
// action, a pinned parent row, and a scrollable sibling/subfolder tree.
func (v *viewer) sidebar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	places := core.NewSignalFunc[[]place](cx, nil, nil)
	go func() {
		found := v.userPlaces(cx)
		cx.Post(func() { places.Set(found) })
	}()

	sectionHeadingStyle := func() core.Style {
		return core.Style{
			FontSize:   11,
			FontWeight: core.FontWeightSemibold,
			Color:      colors.Muted(),
		}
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
				Children: []core.Node{
					core.View{Style: core.Style{FlexGrow: 1}},
					v.sidebarToggleButton(cx),
				},
			}
		},
	}

	placesSection := core.Show{
		When: func() bool { return len(places.Get()) > 0 },
		Then: func(cx *core.Scope) core.Node {
			return core.View{
				TestID: "sidebar-places",
				StyleFunc: func() core.Style {
					top := core.Points(4)
					if v.usesWindowsTitleBar(cx) {
						top = 10
					}
					return core.Style{
						FlexShrink:  core.NoShrink,
						Padding:     core.Edges{Top: top, Right: 10, Bottom: 8, Left: 10},
						Gap:         2,
						Borders:     core.Edges{Bottom: 1},
						BorderColor: colors.Border(),
					}
				},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string { return locales.SidebarPlaces(cx) },
						StyleFunc: func() core.Style {
							s := sectionHeadingStyle()
							s.Padding = core.Edges{Left: 8, Right: 8, Bottom: 4}
							return s
						},
					},
					core.Each(
						places.Get,
						func(p place) string { return p.id },
						func(cx *core.Scope, item func() place, _ func() int) core.Node {
							p := item()
							isCurrent := func() bool {
								d := v.dir.Get()
								return d != "" && filepath.Clean(d) == p.path
							}
							return v.sidebarRow(cx, "sidebar-place-"+p.id, p.name(cx), p.path, 0, p.icon, isCurrent)
						},
					),
				},
			}
		},
	}

	navHeader := core.View{
		TestID: "sidebar-navigation",
		Style: core.Style{
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			FlexShrink: core.NoShrink,
			Padding:    core.Edges{Top: 10, Right: 10, Bottom: 4, Left: 18},
			Gap:        6,
		},
		Children: []core.Node{
			core.Text{
				ContentFunc: func() string { return locales.SidebarNavigation(cx) },
				StyleFunc: func() core.Style {
					s := sectionHeadingStyle()
					s.FlexGrow = 1
					return s
				},
			},
			openBtn,
		},
	}

	// Parent row pinned above the scrollable sibling list so it stays visible
	// even in directories with dozens of siblings.
	pinnedParent := core.Show{
		When: func() bool { return v.dir.Get() != "" && v.neighbors.Get().Parent != "" },
		Then: func(cx *core.Scope) core.Node {
			return core.View{
				Style: core.Style{FlexShrink: core.NoShrink, Padding: core.Edges{Left: 10, Right: 10, Bottom: 2}},
				Children: []core.Node{
					base.Button{
						TestID: "sidebar-parent",
						LabelFunc: func() string {
							p := v.neighbors.Get().Parent
							name := filepath.Base(p)
							if name == "" || name == string(filepath.Separator) {
								name = p
							}
							return locales.SidebarParentName(cx, validUTF8(name))
						},
						OnPress: func(core.PressEvent) { v.openParent() },
						Style: core.Style{
							Direction:    core.Row,
							AlignItems:   core.AlignCenter,
							Gap:          7,
							Height:       core.Pt(28),
							Padding:      core.Symmetric(0, 8),
							CornerRadius: sidebarRowRadius(cx),
							BorderCurve:  core.BorderCurveContinuous,
						},
						StyleFunc: func() core.Style {
							return core.Style{
								Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
								Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
								FocusVisible: ui.FocusRing(cx, -2),
							}
						},
						Children: []core.Node{
							ui.Icon(icons.FolderUp, 14, colors.Muted),
							core.Text{
								TestID: "sidebar-parent-name",
								ContentFunc: func() string {
									p := v.neighbors.Get().Parent
									name := filepath.Base(p)
									if name == "" || name == string(filepath.Separator) {
										return validUTF8(p)
									}
									return validUTF8(name)
								},
								MaxLines:      1,
								EllipsizeMode: core.EllipsizeTail,
								StyleFunc: func() core.Style {
									return core.Style{
										FlexGrow:   1,
										MinWidth:   core.Pt(0),
										FontSize:   12.5,
										FontWeight: core.FontWeightMedium,
										Color:      colors.Text(),
									}
								},
							},
						},
					},
				},
			}
		},
	}

	folderTree := core.Show{
		When: func() bool { return v.dir.Get() != "" },
		Then: func(cx *core.Scope) core.Node {
			return core.Show{
				When: func() bool { return len(v.neighbors.Get().Siblings) > 0 },
				Then: func(cx *core.Scope) core.Node {
					return core.Each(
						func() []folder.Entry { return v.neighbors.Get().Siblings },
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
									v.sidebarRow(cx, "sidebar-dir:"+entry.Name, entry.Name, entry.Path, 14, icons.Folder, isCurrent),
									core.Show{
										When: func() bool { return isCurrent() && len(v.neighbors.Get().Children) > 0 },
										Then: func(cx *core.Scope) core.Node {
											return core.Each(
												func() []folder.Entry { return v.neighbors.Get().Children },
												func(e folder.Entry) string { return e.Path },
												func(cx *core.Scope, child func() folder.Entry, _ func() int) core.Node {
													c := child()
													return v.sidebarRow(cx, "sidebar-child:"+c.Name, c.Name, c.Path, 28, icons.Folder, func() bool { return false })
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
						func() []folder.Entry { return v.neighbors.Get().Children },
						func(e folder.Entry) string { return e.Path },
						func(cx *core.Scope, child func() folder.Entry, _ func() int) core.Node {
							c := child()
							return v.sidebarRow(cx, "sidebar-child:"+c.Name, c.Name, c.Path, 14, icons.Folder, func() bool { return false })
						},
					)
				},
			}
		},
	}

	return core.View{
		TestID: "sidebar",
		StyleFunc: func() core.Style {
			return core.Style{
				Width:       core.Pt(sidebarWidth),
				FlexShrink:  core.NoShrink,
				Background:  ui.Chrome(cx),
				Borders:     core.Edges{Right: 1},
				BorderColor: colors.Border(),
			}
		},
		Children: []core.Node{
			header,
			placesSection,
			navHeader,
			pinnedParent,
			core.Scroll{
				Style: core.Style{FlexGrow: 1},
				Children: []core.Node{
					core.View{
						Style:    core.Style{Padding: core.Edges{Top: 2, Right: 10, Bottom: 10, Left: 10}, Gap: 2},
						Children: []core.Node{folderTree},
					},
				},
			},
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
func (v *viewer) sidebarRow(cx *core.Scope, testID, name, path string, indent core.Points, icon func() *core.SVG, selected func() bool) core.Node {
	colors := ui.ColorsOf(cx)
	display := validUTF8(name)
	var svg *core.SVG
	if icon != nil {
		svg = icon()
	}
	return base.Button{
		TestID:   testID,
		Label:    display,
		Selected: selected,
		OnPress:  func(core.PressEvent) { v.openDir(path) },
		Style: core.Style{
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			Gap:          7,
			Height:       core.Pt(28),
			Padding:      core.Edges{Left: 7 + indent, Right: 7},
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
					FocusVisible: ui.FocusRing(cx, -2),
				}
			}
			return core.Style{
				BorderColor:  core.Transparent,
				Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
				Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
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
				Content:       display,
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
