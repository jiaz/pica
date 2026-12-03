package main

import (
	"path/filepath"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/locales"
)

const (
	// windowsTitleBarHeight is the dedicated Windows 11 title bar height in
	// points, matching full-height system caption buttons (46×40 pt) with
	// comfortable breathing room for 28 pt Fluent controls.
	windowsTitleBarHeight core.Points = 40
	// linuxHeaderBarHeight is the dedicated GTK4 / Libadwaita style header bar
	// height on Linux.
	linuxHeaderBarHeight core.Points = 46
	// winControlHeight is the height of Fluent toolbar buttons in the
	// Windows title bar.
	winControlHeight core.Points = 28
	// winControlRadius is the Fluent / Adwaita corner radius for title bar
	// controls and sidebar rows.
	winControlRadius core.Points = 6
	// linuxControlHeight is the height of GTK4 / Adwaita header bar buttons.
	linuxControlHeight core.Points = 32
	// linuxWindowBtnSize is the diameter of circular Adwaita window control
	// buttons (Minimize, Maximize, Close) on Linux.
	linuxWindowBtnSize core.Points = 24
)

// windowsChrome reports whether the window uses the Windows 11 title bar and
// sidebar layout.
func windowsChrome(cx *core.Scope) bool {
	return effectiveOS(cx) == core.OSWindows
}

// linuxChrome reports whether the window uses the GNOME / Libadwaita style
// header bar and circular window controls on Linux.
func linuxChrome(cx *core.Scope) bool {
	return effectiveOS(cx) == core.OSLinux
}

// dedicatedTitleBar reports whether the platform uses a dedicated full-width
// top title/header bar above the sidebar and stage (Windows and Linux). macOS
// keeps its unified hidden-title-bar layout intact.
func dedicatedTitleBar(cx *core.Scope) bool {
	return windowsChrome(cx) || linuxChrome(cx)
}

// usesWindowsTitleBar reports whether a dedicated top title/header bar is
// currently mounted (windowed/maximized on Windows and Linux; hidden in full
// screen).
func (v *viewer) usesWindowsTitleBar(cx *core.Scope) bool {
	return dedicatedTitleBar(cx) && !cx.Env().FullScreen()
}

// topTitleBar renders the platform-appropriate dedicated top bar: Windows 11
// title bar on Windows, GNOME / Libadwaita header bar on Linux.
func (v *viewer) topTitleBar(cx *core.Scope) core.Node {
	if linuxChrome(cx) {
		return v.linuxHeaderBar(cx)
	}
	return v.winTitleBar(cx)
}

// openAppMenu opens the native Windows application menu as a dark popup right
// beneath the menu button, offering the same items Alt / F10 opens.
func (v *viewer) openAppMenu(cx *core.Scope, at core.Point) {
	v.closeMenus()
	v.appMenuOpen.Set(true)
	desktop.PopupMenu(cx, v.menu(locales.For(cx)), at, func() {
		v.appMenuOpen.Set(false)
	})
}

// winAppMenuButton is the hamburger menu button at the top-left of the Windows
// title bar (and full-screen sidebar header) that reveals the system menu.
func (v *viewer) winAppMenuButton(cx *core.Scope, popupAt func() core.Point) core.Node {
	colors := ui.ColorsOf(cx)
	return ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return locales.MenuAppMenuHint(cx) },
		Trigger: base.Button{
			TestID:    "win-menu",
			LabelFunc: func() string { return locales.MenuAppMenu(cx) },
			OnPress: func(core.PressEvent) {
				v.openAppMenu(cx, popupAt())
			},
			Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
			Style: core.Style{
				Width:          core.Pt(32),
				Height:         core.Pt(winControlHeight),
				CornerRadius:   winControlRadius,
				BorderCurve:    core.BorderCurveContinuous,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				if v.appMenuOpen.Get() {
					return core.Style{
						Background:   ui.Alpha(colors.Text(), 0.14),
						FocusVisible: ui.FocusRing(cx, -2),
					}
				}
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{ui.Icon(icons.Menu, 15, colors.Text)},
		},
	}
}

// winSidebarToggle is the Fluent sidebar toggle button in the Windows title
// bar (and full-screen sidebar header).
func (v *viewer) winSidebarToggle(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	tints := ui.TintsOf(cx)
	ink := func() core.Color {
		if v.sidebarShown.Get() {
			return colors.Accent()
		}
		return colors.Text()
	}
	return ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return shortcutHint(cx, locales.MenuFoldersSidebar(cx), "b") },
		Trigger: base.Toggle{
			TestID:   "sidebar-toggle",
			Label:    locales.MenuFoldersSidebar(cx),
			Pressed:  v.sidebarShown.Get,
			OnChange: func(bool) { v.toggleSidebar() },
			Style: core.Style{
				Width:          core.Pt(32),
				Height:         core.Pt(winControlHeight),
				CornerRadius:   winControlRadius,
				BorderCurve:    core.BorderCurveContinuous,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				if v.sidebarShown.Get() {
					return core.Style{
						Background:   tints.Accent(),
						Hover:        &core.Style{Background: ui.Alpha(colors.Accent(), 0.24)},
						Active:       &core.Style{Background: ui.Alpha(colors.Accent(), 0.30)},
						FocusVisible: ui.FocusRing(cx, -2),
					}
				}
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{ui.IconOf(func() *core.SVG {
				if v.sidebarShown.Get() {
					return icons.PanelLeftFill()
				}
				return icons.PanelLeft()
			}, 15, ink)},
		},
	}
}

// winRightSidebarToggle is the Fluent right-sidebar toggle button in the
// Windows title bar.
func (v *viewer) winRightSidebarToggle(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	tints := ui.TintsOf(cx)
	ink := func() core.Color {
		if v.infoShown.Get() {
			return colors.Accent()
		}
		return colors.Text()
	}
	return ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return shortcutHint(cx, locales.MenuInspector(cx), "i") },
		Trigger: base.Toggle{
			TestID:   "right-sidebar-toggle",
			Label:    locales.MenuInspector(cx),
			Pressed:  v.infoShown.Get,
			OnChange: func(bool) { v.toggleInspector() },
			Style: core.Style{
				Width:          core.Pt(32),
				Height:         core.Pt(winControlHeight),
				CornerRadius:   winControlRadius,
				BorderCurve:    core.BorderCurveContinuous,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				if v.infoShown.Get() {
					return core.Style{
						Background:   tints.Accent(),
						Hover:        &core.Style{Background: ui.Alpha(colors.Accent(), 0.24)},
						Active:       &core.Style{Background: ui.Alpha(colors.Accent(), 0.30)},
						FocusVisible: ui.FocusRing(cx, -2),
					}
				}
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{ui.IconOf(func() *core.SVG {
				if v.infoShown.Get() {
					return icons.PanelRightFill()
				}
				return icons.PanelRight()
			}, 15, ink)},
		},
	}
}

// winModeSegment is one half of the Windows title bar's Single Photo / All
// Photos segmented switcher.
func winModeSegment(cx *core.Scope, testID string, icon func() *core.SVG, label func() string, shortcut string, active func() bool, onPress func()) core.Node {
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
			Width:          core.Pt(28),
			Height:         core.Pt(24),
			CornerRadius:   4,
			BorderCurve:    core.BorderCurveContinuous,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
		},
		StyleFunc: func() core.Style {
			if active() {
				return core.Style{
					Background:   ui.Alpha(colors.Text(), 0.14),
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

// winTitleBar is the dedicated Windows 11 title bar running across the full
// top edge of the window: system menu button, sidebar toggle, inline view and
// folder navigation controls, current file title / drag area, and clearance
// for the native full-height Windows 11 caption buttons on the right.
func (v *viewer) winTitleBar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	inPhoto := func() bool { return !v.gridShown.Get() }
	inGrid := func() bool { return v.gridShown.Get() }
	hasContent := func() bool { return v.current() != "" || v.dir.Get() != "" }
	barHeight := func() core.Points { return max(windowsTitleBarHeight, desktop.TitleBar(cx).Top) }
	compactNav := func() bool {
		w := cx.Env().Window().Width
		return w > 0 && w < 560
	}
	showTitle := func() bool {
		if !hasContent() {
			return true
		}
		w := cx.Env().Window().Width
		return (w == 0 || w >= 640) && v.current() != ""
	}

	modeSwitch := core.View{
		TestID: "nav-mode-switch",
		StyleFunc: func() core.Style {
			return core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          2,
				Padding:      core.All(2),
				CornerRadius: winControlRadius,
				BorderCurve:  core.BorderCurveContinuous,
				Background:   ui.Alpha(colors.Text(), 0.06),
			}
		},
		Children: []core.Node{
			winModeSegment(cx, "nav-mode-photo", icons.Image, func() string { return locales.MenuSinglePhoto(cx) }, "g", inPhoto, v.closeGrid),
			winModeSegment(cx, "nav-mode-grid", icons.LayoutGrid, func() string { return locales.MenuGrid(cx) }, "g", inGrid, func() {
				if v.folder.GetUntracked() != nil {
					v.gridShown.Set(true)
				}
			}),
		},
	}

	navMenu := ui.Menu{
		TestID:       "nav-menu",
		Open:         v.navMenuOpen.Get,
		OnOpenChange: func(open bool, _ base.Reason) { v.setNavMenuOpen(open) },
		Placement:    core.PlaceBottom,
		Align:        core.AlignStart,
		LabelFunc:    func() string { return locales.NavLabel(cx) },
		Trigger:      ui.Button{Style: core.Style{CornerRadius: winControlRadius}},
		Face: core.View{
			Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
			Style: core.Style{
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				Gap:            6,
				Height:         core.Pt(winControlHeight),
				Padding:        core.Symmetric(0, 8),
				CornerRadius:   winControlRadius,
				BorderCurve:    core.BorderCurveContinuous,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				if v.navMenuOpen.Get() {
					return core.Style{Background: ui.Alpha(colors.Text(), 0.14)}
				}
				return core.Style{
					GroupStyle: &core.GroupStyle{
						Hover:  &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
						Active: &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					},
				}
			},
			Children: []core.Node{
				core.Show{
					When: func() bool { return !compactNav() },
					Then: func(cx *core.Scope) core.Node {
						return core.Text{
							TestID:        "nav-folder",
							ContentFunc:   v.navFolderName,
							MaxLines:      1,
							EllipsizeMode: core.EllipsizeTail,
							StyleFunc: func() core.Style {
								return core.Style{
									MaxWidth:   core.Pt(140),
									FontSize:   12.5,
									FontWeight: core.FontWeightMedium,
									Color:      colors.Text(),
								}
							},
						}
					},
				},
				core.Show{
					When: func() bool { return !compactNav() },
					Then: func(cx *core.Scope) core.Node {
						return core.Text{
							Content: "·",
							StyleFunc: func() core.Style {
								return core.Style{FontSize: 12, Color: colors.Muted()}
							},
						}
					},
				},
				core.Text{
					TestID:      "nav-position",
					ContentFunc: func() string { return v.navPositionText(cx) },
					MaxLines:    1,
					StyleFunc: func() core.Style {
						return core.Style{
							FontSize:    12,
							FontVariant: core.FontTabularNums,
							Color:       colors.Muted(),
						}
					},
				},
				ui.Icon(icons.ChevronDown, 12, colors.Muted),
			},
		},
		Children: v.navMenuItems(cx),
	}

	leftControls := core.View{
		TestID:  "win-titlebar-controls",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: core.Style{
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			Gap:        2,
			FlexShrink: core.NoShrink,
		},
		Children: []core.Node{
			v.winAppMenuButton(cx, func() core.Point { return core.Point{X: 6, Y: barHeight()} }),
			v.winSidebarToggle(cx),
			core.Show{
				When: hasContent,
				Then: func(cx *core.Scope) core.Node {
					return core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 2},
						Children: []core.Node{
							toolbarDivider(cx),
							modeSwitch,
							core.View{Style: core.Style{Margin: core.Edges{Left: 2}}, Children: []core.Node{navMenu}},
						},
					}
				},
			},
		},
	}

	titleArea := core.View{
		TestID:  "win-titlebar-drag",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
		Style: core.Style{
			FlexGrow:   1,
			MinWidth:   core.Pt(0),
			Height:     core.Pct(100),
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			Padding:    core.Edges{Left: 10, Right: 12},
		},
		Children: []core.Node{
			core.Show{
				When: showTitle,
				Then: func(cx *core.Scope) core.Node {
					return core.Text{
						TestID: "win-title",
						ContentFunc: func() string {
							if p := v.current(); p != "" {
								return validUTF8(filepath.Base(p))
							}
							return locales.AppName(cx)
						},
						MaxLines:      1,
						EllipsizeMode: core.EllipsizeTail,
						StyleFunc: func() core.Style {
							c := colors.Muted()
							w := core.FontWeightNormal
							sz := core.Points(12)
							if !hasContent() {
								c = colors.Text()
								w = core.FontWeightMedium
								sz = 12.5
							}
							return core.Style{
								FlexShrink: core.Shrink(1),
								MinWidth:   core.Pt(0),
								FontSize:   sz,
								FontWeight: w,
								Color:      c,
							}
						},
					}
				},
			},
		},
	}

	return core.View{
		TestID:     "win-titlebar",
		Desktop:    core.DesktopViewProps{WindowDrag: core.WindowDragOn},
		OnFileDrop: v.handleFileDrop,
		StyleFunc: func() core.Style {
			return core.Style{
				Direction:   core.Row,
				AlignItems:  core.AlignCenter,
				FlexShrink:  core.NoShrink,
				Height:      core.Pt(barHeight()),
				Padding:     core.Edges{Left: 6, Right: winCaptionRight(cx)},
				Background:  ui.Chrome(cx),
				Borders:     core.Edges{Bottom: 1},
				BorderColor: colors.Border(),
			}
		},
		Children: []core.Node{
			leftControls,
			titleArea,
			core.Show{
				When: func() bool { return v.current() != "" },
				Then: func(cx *core.Scope) core.Node {
					return core.View{
						Desktop:  core.DesktopViewProps{WindowDrag: core.WindowDragOff},
						Style:    core.Style{Margin: core.Edges{Right: 6}, FlexShrink: core.NoShrink},
						Children: []core.Node{v.winRightSidebarToggle(cx)},
					}
				},
			},
			core.Show{When: func() bool { return simulatingWindows(cx) }, Then: v.winCaptionButtons},
		},
	}
}

// linuxHeaderBar renders a GNOME / Libadwaita-inspired 46 pt HeaderBar for
// Linux: left navigation controls (sidebar toggle, view switcher, folder
// dropdown), centered filename title in the draggable middle region, and
// right-aligned primary menu button beside circular Adwaita window controls
// (Minimize, Maximize, Close) in a single Flex row with no absolute overlays.
func (v *viewer) linuxHeaderBar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	tints := ui.TintsOf(cx)
	inPhoto := func() bool { return !v.gridShown.Get() }
	inGrid := func() bool { return v.gridShown.Get() }
	hasContent := func() bool { return v.current() != "" || v.dir.Get() != "" }
	barHeight := func() core.Points { return max(linuxHeaderBarHeight, desktop.TitleBar(cx).Top) }
	compactNav := func() bool {
		w := cx.Env().Window().Width
		return w > 0 && w < 620
	}
	showTitle := func() bool {
		if !hasContent() {
			return true
		}
		w := cx.Env().Window().Width
		return (w == 0 || w >= 540) && v.current() != ""
	}

	sidebarInk := func() core.Color {
		if v.sidebarShown.Get() {
			return colors.Accent()
		}
		return colors.Text()
	}
	sidebarToggle := ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return shortcutHint(cx, locales.MenuFoldersSidebar(cx), "b") },
		Trigger: base.Toggle{
			TestID:   "sidebar-toggle",
			Label:    locales.MenuFoldersSidebar(cx),
			Pressed:  v.sidebarShown.Get,
			OnChange: func(bool) { v.toggleSidebar() },
			Style: core.Style{
				Width:          core.Pt(linuxControlHeight),
				Height:         core.Pt(linuxControlHeight),
				CornerRadius:   winControlRadius,
				BorderCurve:    core.BorderCurveContinuous,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				if v.sidebarShown.Get() {
					return core.Style{
						Background:   tints.Accent(),
						Hover:        &core.Style{Background: ui.Alpha(colors.Accent(), 0.24)},
						Active:       &core.Style{Background: ui.Alpha(colors.Accent(), 0.30)},
						FocusVisible: ui.FocusRing(cx, -2),
					}
				}
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{ui.IconOf(func() *core.SVG {
				if v.sidebarShown.Get() {
					return icons.PanelLeftFill()
				}
				return icons.PanelLeft()
			}, 16, sidebarInk)},
		},
	}

	modeSeg := func(testID string, icon func() *core.SVG, label func() string, active func() bool, onPress func()) core.Node {
		ink := func() core.Color {
			if active() {
				return colors.Text()
			}
			return colors.Muted()
		}
		return ui.Tooltip{
			Placement: core.PlaceBottom,
			TextFunc:  func() string { return shortcutHint(cx, label(), "g") },
			Trigger: base.Button{
				TestID:    testID,
				LabelFunc: label,
				Selected:  active,
				OnPress:   func(core.PressEvent) { onPress() },
				Desktop:   core.DesktopViewProps{WindowDrag: core.WindowDragOff},
				Style: core.Style{
					Width:          core.Pt(30),
					Height:         core.Pt(26),
					CornerRadius:   5,
					BorderCurve:    core.BorderCurveContinuous,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				StyleFunc: func() core.Style {
					if active() {
						return core.Style{
							Background:   ui.Alpha(colors.Text(), 0.14),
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
			},
		}
	}

	modeSwitch := core.View{
		TestID: "nav-mode-switch",
		StyleFunc: func() core.Style {
			return core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          2,
				Padding:      core.All(3),
				CornerRadius: 7,
				BorderCurve:  core.BorderCurveContinuous,
				Background:   ui.Alpha(colors.Text(), 0.06),
			}
		},
		Children: []core.Node{
			modeSeg("nav-mode-photo", icons.Image, func() string { return locales.MenuSinglePhoto(cx) }, inPhoto, v.closeGrid),
			modeSeg("nav-mode-grid", icons.LayoutGrid, func() string { return locales.MenuGrid(cx) }, inGrid, func() {
				if v.folder.GetUntracked() != nil {
					v.gridShown.Set(true)
				}
			}),
		},
	}

	navMenu := ui.Menu{
		TestID:       "nav-menu",
		Open:         v.navMenuOpen.Get,
		OnOpenChange: func(open bool, _ base.Reason) { v.setNavMenuOpen(open) },
		Placement:    core.PlaceBottom,
		Align:        core.AlignStart,
		LabelFunc:    func() string { return locales.NavLabel(cx) },
		Trigger:      ui.Button{Style: core.Style{CornerRadius: winControlRadius}},
		Face: core.View{
			Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
			Style: core.Style{
				Direction:      core.Row,
				AlignItems:     core.AlignCenter,
				Gap:            6,
				Height:         core.Pt(linuxControlHeight),
				Padding:        core.Symmetric(0, 8),
				CornerRadius:   winControlRadius,
				BorderCurve:    core.BorderCurveContinuous,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				if v.navMenuOpen.Get() {
					return core.Style{Background: ui.Alpha(colors.Text(), 0.14)}
				}
				return core.Style{
					GroupStyle: &core.GroupStyle{
						Hover:  &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
						Active: &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					},
				}
			},
			Children: []core.Node{
				core.Show{
					When: func() bool { return !compactNav() },
					Then: func(cx *core.Scope) core.Node {
						return core.Text{
							TestID:        "nav-folder",
							ContentFunc:   v.navFolderName,
							MaxLines:      1,
							EllipsizeMode: core.EllipsizeTail,
							StyleFunc: func() core.Style {
								return core.Style{
									MaxWidth:   core.Pt(130),
									FontSize:   12.5,
									FontWeight: core.FontWeightMedium,
									Color:      colors.Text(),
								}
							},
						}
					},
				},
				core.Show{
					When: func() bool { return !compactNav() },
					Then: func(cx *core.Scope) core.Node {
						return core.Text{
							Content: "·",
							StyleFunc: func() core.Style {
								return core.Style{FontSize: 12, Color: colors.Muted()}
							},
						}
					},
				},
				core.Text{
					TestID:      "nav-position",
					ContentFunc: func() string { return v.navPositionText(cx) },
					MaxLines:    1,
					StyleFunc: func() core.Style {
						return core.Style{
							FontSize:    12,
							FontVariant: core.FontTabularNums,
							Color:       colors.Muted(),
						}
					},
				},
				ui.Icon(icons.ChevronDown, 12, colors.Muted),
			},
		},
		Children: v.navMenuItems(cx),
	}

	leftControls := core.View{
		TestID:  "linux-headerbar-left",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: core.Style{
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			Gap:        6,
			FlexShrink: core.NoShrink,
		},
		Children: []core.Node{
			sidebarToggle,
			core.Show{
				When: hasContent,
				Then: func(cx *core.Scope) core.Node {
					return core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							modeSwitch,
							navMenu,
						},
					}
				},
			},
		},
	}

	centerTitle := core.View{
		TestID:  "linux-headerbar-drag",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
		Style: core.Style{
			FlexGrow:       1,
			MinWidth:       core.Pt(0),
			Height:         core.Pct(100),
			Direction:      core.Row,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			Padding:        core.Symmetric(0, 12),
		},
		Children: []core.Node{
			core.Show{
				When: showTitle,
				Then: func(cx *core.Scope) core.Node {
					return core.Text{
						TestID: "linux-title",
						ContentFunc: func() string {
							if p := v.current(); p != "" {
								return validUTF8(filepath.Base(p))
							}
							return locales.AppName(cx)
						},
						MaxLines:      1,
						EllipsizeMode: core.EllipsizeTail,
						StyleFunc: func() core.Style {
							return core.Style{
								FlexShrink: core.Shrink(1),
								MinWidth:   core.Pt(0),
								FontSize:   13,
								FontWeight: core.FontWeightSemibold,
								Color:      colors.Text(),
							}
						},
					}
				},
			},
		},
	}

	menuBtn := ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return locales.MenuAppMenuHint(cx) },
		Trigger: base.Button{
			TestID:    "linux-menu",
			LabelFunc: func() string { return locales.MenuAppMenu(cx) },
			OnPress: func(core.PressEvent) {
				x := max(core.Points(8), cx.Env().Window().Width-142)
				v.openAppMenu(cx, core.Point{X: x, Y: barHeight()})
			},
			Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
			Style: core.Style{
				Width:          core.Pt(linuxControlHeight),
				Height:         core.Pt(linuxControlHeight),
				CornerRadius:   winControlRadius,
				BorderCurve:    core.BorderCurveContinuous,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				if v.appMenuOpen.Get() {
					return core.Style{
						Background:   ui.Alpha(colors.Text(), 0.14),
						FocusVisible: ui.FocusRing(cx, -2),
					}
				}
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{ui.Icon(icons.Menu, 16, colors.Text)},
		},
	}

	// Adwaita-style circular window control button (24×24 pt circle, subtle
	// translucent surface fill, calm neutral hover with no Windows red box).
	winCircleBtn := func(testID string, label func() string, onPress func(), glyph core.Node) core.Node {
		return ui.Tooltip{
			Placement: core.PlaceBottom,
			TextFunc:  label,
			Trigger: base.Button{
				TestID:    testID,
				LabelFunc: label,
				OnPress:   func(core.PressEvent) { onPress() },
				Desktop:   core.DesktopViewProps{WindowDrag: core.WindowDragOff},
				StyleFunc: func() core.Style {
					return core.Style{
						Width:          core.Pt(linuxWindowBtnSize),
						Height:         core.Pt(linuxWindowBtnSize),
						CornerRadius:   linuxWindowBtnSize / 2,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
						Background:     ui.Alpha(colors.Text(), 0.08),
						Hover:          &core.Style{Background: ui.Alpha(colors.Text(), 0.15)},
						Active:         &core.Style{Background: ui.Alpha(colors.Text(), 0.22)},
						FocusVisible:   ui.FocusRing(cx, -2),
					}
				},
				Children: []core.Node{glyph},
			},
		}
	}

	maxIcon := core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Width:        core.Pt(9),
				Height:       core.Pt(9),
				CornerRadius: 1.5,
				BorderWidth:  1.5,
				BorderColor:  colors.Text(),
			}
		},
	}

	windowControls := core.View{
		TestID:  "linux-window-controls",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: core.Style{
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			Gap:        8,
			Margin:     core.Edges{Left: 4},
		},
		Children: []core.Node{
			winCircleBtn("linux-window-min", func() string { return locales.WindowMinimize(cx) }, func() { desktop.MinimizeWindow(cx) }, ui.Icon(icons.Minus, 13, colors.Text)),
			winCircleBtn("linux-window-max", func() string { return locales.WindowMaximize(cx) }, func() { desktop.ToggleMaximize(cx) }, maxIcon),
			winCircleBtn("linux-window-close", func() string { return locales.WindowClose(cx) }, func() { desktop.CloseWindow(cx) }, ui.Icon(icons.X, 13, colors.Text)),
		},
	}

	inspectorInk := func() core.Color {
		if v.infoShown.Get() {
			return colors.Accent()
		}
		return colors.Text()
	}
	rightSidebarToggle := ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return shortcutHint(cx, locales.MenuInspector(cx), "i") },
		Trigger: base.Toggle{
			TestID:   "right-sidebar-toggle",
			Label:    locales.MenuInspector(cx),
			Pressed:  v.infoShown.Get,
			OnChange: func(bool) { v.toggleInspector() },
			Style: core.Style{
				Width:          core.Pt(linuxControlHeight),
				Height:         core.Pt(linuxControlHeight),
				CornerRadius:   winControlRadius,
				BorderCurve:    core.BorderCurveContinuous,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				if v.infoShown.Get() {
					return core.Style{
						Background:   tints.Accent(),
						Hover:        &core.Style{Background: ui.Alpha(colors.Accent(), 0.24)},
						Active:       &core.Style{Background: ui.Alpha(colors.Accent(), 0.30)},
						FocusVisible: ui.FocusRing(cx, -2),
					}
				}
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{ui.IconOf(func() *core.SVG {
				if v.infoShown.Get() {
					return icons.PanelRightFill()
				}
				return icons.PanelRight()
			}, 16, inspectorInk)},
		},
	}

	rightControls := core.View{
		TestID:  "linux-headerbar-right",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: core.Style{
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			Gap:        6,
			FlexShrink: core.NoShrink,
		},
		Children: []core.Node{
			core.Show{
				When: func() bool { return v.current() != "" },
				Then: func(*core.Scope) core.Node { return rightSidebarToggle },
			},
			menuBtn,
			windowControls,
		},
	}

	return core.View{
		TestID:     "linux-headerbar",
		Desktop:    core.DesktopViewProps{WindowDrag: core.WindowDragOn},
		OnFileDrop: v.handleFileDrop,
		StyleFunc: func() core.Style {
			return core.Style{
				Direction:   core.Row,
				AlignItems:  core.AlignCenter,
				FlexShrink:  core.NoShrink,
				Height:      core.Pt(barHeight()),
				Padding:     core.Edges{Left: 8, Right: 10},
				Background:  ui.Chrome(cx),
				Borders:     core.Edges{Bottom: 1},
				BorderColor: colors.Border(),
			}
		},
		Children: []core.Node{
			leftControls,
			centerTitle,
			rightControls,
		},
	}
}

// winCaptionButtons renders interactive full-height Windows 11 caption buttons
// (46×40 pt: Minimize, Maximize, Close) flush at the top-right of winTitleBar
// when previewing Windows chrome on a non-Windows host. Never mounted on real
// Windows (which draws native system caption buttons), Linux, or macOS.
func (v *viewer) winCaptionButtons(cx *core.Scope) core.Node {
	fg := core.RGB(0xd0d0d0)
	white := core.RGB(0xffffff)
	barHeight := func() core.Points { return max(windowsTitleBarHeight, desktop.TitleBar(cx).Top) }

	captionBtn := func(testID string, label func() string, closeBtn bool, onPress func(), glyph func(core.Color) core.Node) core.Node {
		hoverBg := ui.Alpha(white, 0.08)
		activeBg := ui.Alpha(white, 0.14)
		if closeBtn {
			hoverBg = core.RGB(0xe81123)
			activeBg = core.RGB(0xc42b1c)
		}
		return ui.Tooltip{
			Placement: core.PlaceBottom,
			TextFunc:  label,
			Trigger: base.Button{
				TestID:    testID,
				LabelFunc: label,
				OnPress:   func(core.PressEvent) { onPress() },
				Desktop:   core.DesktopViewProps{WindowDrag: core.WindowDragOff},
				StyleFunc: func() core.Style {
					return core.Style{
						Width:          core.Pt(46),
						Height:         core.Pt(barHeight()),
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
						Hover:          &core.Style{Background: hoverBg},
						Active:         &core.Style{Background: activeBg},
						FocusVisible:   ui.FocusRing(cx, -2),
					}
				},
				Children: []core.Node{glyph(fg)},
			},
		}
	}

	minGlyph := func(c core.Color) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(10), Height: core.Pt(1), Background: c}}
	}
	maxGlyph := func(c core.Color) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), BorderWidth: 1, BorderColor: c}}
	}
	closeGlyph := func(c core.Color) core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			Children: []core.Node{
				core.View{Style: core.Style{Position: core.Absolute, Width: core.Pt(13), Height: core.Pt(1), Background: c, Transform: core.Transform{Rotate: 45}}},
				core.View{Style: core.Style{Position: core.Absolute, Width: core.Pt(13), Height: core.Pt(1), Background: c, Transform: core.Transform{Rotate: -45}}},
			},
		}
	}

	return core.View{
		TestID:  "win-caption-buttons",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		StyleFunc: func() core.Style {
			return core.Style{
				Position:  core.Absolute,
				Top:       core.Pt(0),
				Right:     core.Pt(0),
				Width:     core.Pt(winCaptionButtonsWidth),
				Height:    core.Pt(barHeight()),
				Direction: core.Row,
			}
		},
		Children: []core.Node{
			captionBtn("win-caption-min", func() string { return locales.WindowMinimize(cx) }, false, func() { desktop.MinimizeWindow(cx) }, minGlyph),
			captionBtn("win-caption-max", func() string { return locales.WindowMaximize(cx) }, false, func() { desktop.ToggleMaximize(cx) }, maxGlyph),
			captionBtn("win-caption-close", func() string { return locales.WindowClose(cx) }, true, func() { desktop.CloseWindow(cx) }, closeGlyph),
		},
	}
}
