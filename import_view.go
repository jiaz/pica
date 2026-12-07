package main

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/locales"
)

// importSidebarWidth is the Import window's sidebar: where from, and (as
// it grows) where to and how.
const importSidebarWidth core.Points = 252

// importWindowView is the root view of the Import window.
func (v *viewer) importWindowView(cx *core.Scope) core.Node {
	cx.SetAppearance(core.AppearanceDark)
	cx.OnKey("mod+w", func() { closeImportWindow(cx) })
	return core.View{
		TestID: "import-window",
		StyleFunc: func() core.Style {
			return core.Style{FlexGrow: 1, Background: ui.ColorsOf(cx).Background()}
		},
		Children: []core.Node{v.importContent(cx)},
	}
}

// importContent is the window's sidebar beside its browser, in the window
// or in its dialog. Its state is the one kept while an import runs, or a
// new one in a scope of the viewer's own: built under the viewer, not
// under the window rendering it.
func (v *viewer) importContent(cx *core.Scope) core.Node {
	start := v.importStart
	v.importStart = ""
	w := v.imp
	if w == nil {
		var state *core.Scope
		v.cx.Run(func() { state = v.cx.Child() })
		state.Run(func() { w = v.newImportWindow(state, start) })
	}
	w.attach(cx)
	return core.View{
		Style: core.Style{FlexGrow: 1, Direction: core.Row, MinHeight: core.Pt(0)},
		Children: []core.Node{
			w.sidebar(cx),
			w.pane(cx),
		},
	}
}

// attach shows the state in cx, the window's scope or its dialog's. As
// the window closes, the state goes with it, unless an import runs.
func (w *importWindow) attach(cx *core.Scope) {
	w.win = cx
	cx.Cleanup(func() {
		if w.win == cx {
			w.win = nil
		}
		if !w.running() {
			w.cx.Dispose()
		}
	})
}

// sidebar says where from (the source popup and whether to read its
// subfolders), where to (the To section) and how (the Options section).
// It is locked while an import runs and says how it ended.
func (w *importWindow) sidebar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	sections := append([]core.Node{
		importSectionLabel(cx, "import-from-label", func() string { return locales.ImportFrom(cx) }),
		importGroup(cx,
			w.sourcePopup(cx),
			importGroupLine(cx),
			w.subfoldersRow(cx),
		),
	}, w.toSection(cx)...)
	sections = append(sections, w.optionsSection(cx)...)
	return core.View{
		TestID: "import-sidebar",
		StyleFunc: func() core.Style {
			s := core.Style{
				Width:       core.Pt(importSidebarWidth),
				FlexShrink:  core.Shrink(0),
				Padding:     core.Edges{Top: 4, Right: 12, Bottom: 12, Left: 12},
				Background:  ui.Alpha(colors.Text(), 0.035),
				BorderColor: core.RGBA(0x000000, 0.4),
				Borders: core.Edges{
					Right: 1,
				},
			}
			if w.lockedTracked() {
				s.PointerEvents = core.PointerEventsNone
			}
			return s
		},
		Children: []core.Node{core.Scroll{
			StyleFunc: func() core.Style {
				s := core.Style{FlexGrow: 1}
				if w.lockedTracked() {
					s.Opacity = core.Alpha(0.45)
				}
				return s
			},
			Children: sections,
		}},
	}
}

// importSectionLabel is a sidebar section's heading.
func importSectionLabel(cx *core.Scope, testID string, text func() string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Text{
		TestID:      testID,
		ContentFunc: text,
		Style: core.Style{
			FontSize:      11,
			FontWeight:    core.FontWeightSemibold,
			LetterSpacing: 0.6,
			Margin:        core.Edges{Top: 12, Right: 4, Bottom: 6, Left: 4},
		},
		StyleFunc: func() core.Style { return core.Style{Color: colors.Muted()} },
	}
}

// importGroup is a rounded box of sidebar rows.
func importGroup(cx *core.Scope, children ...core.Node) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				CornerRadius: 10,
				BorderCurve:  core.BorderCurveContinuous,
				Background:   ui.Alpha(colors.Text(), 0.07),
				Overflow:     core.Hidden,
			}
		},
		Children: children,
	}
}

// importGroupLine separates two rows of a group.
func importGroupLine(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{StyleFunc: func() core.Style {
		return core.Style{Height: core.Pt(1), Margin: core.Edges{Left: 10, Right: 10}, Background: ui.Alpha(colors.Text(), 0.08)}
	}}
}

// sourcePopup is the source and its popup: the cards that are in, the
// folders chosen last, and Choose Folder… for any folder.
func (w *importWindow) sourcePopup(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	v := w.v
	isCard := func() bool { return w.isCardRootTracked(w.source.Get()) }
	face := core.View{
		Style: core.Style{
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			Gap:        10,
			Padding:    core.Edges{Top: 9, Right: 10, Bottom: 9, Left: 12},
			MinHeight:  core.Pt(52),
		},
		StyleFunc: func() core.Style {
			return core.Style{Hover: &core.Style{Background: ui.Alpha(colors.Text(), 0.05)}}
		},
		Children: []core.Node{
			core.Icon{
				SVGFunc: func() *core.SVG {
					switch {
					case w.source.Get() == "":
						return icons.FolderOpen()
					case isCard():
						return icons.SDCard()
					}
					return icons.Folder()
				},
				Style:     core.Style{Width: core.Pt(18), Height: core.Pt(18), FlexShrink: core.Shrink(0)},
				StyleFunc: func() core.Style { return core.Style{Color: colors.Text()} },
			},
			core.View{
				Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 2},
				Children: []core.Node{
					core.Text{
						TestID: "import-source-name",
						ContentFunc: func() string {
							if p := w.source.Get(); p != "" {
								return w.sourceName(p)
							}
							return locales.ImportNoSource(cx)
						},
						MaxLines: 1,
						Style:    core.Style{FontSize: 14, FontWeight: core.FontWeightSemibold},
					},
					core.Show{
						When: func() bool { return w.source.Get() != "" },
						Then: func(cx *core.Scope) core.Node {
							return core.Text{
								TestID: "import-source-place",
								ContentFunc: func() string {
									p := w.source.Get()
									for _, vol := range v.volumes.Get() {
										if vol.Card && vol.Path == p {
											return locales.ImportCardSize(cx, volumeSize(vol.Total))
										}
									}
									return importPlace(p, " › ")
								},
								MaxLines:  1,
								Style:     core.Style{FontSize: 12},
								StyleFunc: func() core.Style { return core.Style{Color: colors.Muted()} },
							}
						},
					},
				},
			},
			ui.Icon(icons.ChevronDown, 14, colors.Muted),
		},
	}
	return ui.Menu{
		TestID:       "import-source",
		Open:         w.sourceMenuOpen.Get,
		OnOpenChange: func(open bool, _ base.Reason) { w.sourceMenuOpen.Set(open && !w.locked()) },
		LabelFunc:    func() string { return locales.ImportSourceLabel(cx) },
		Face:         face,
		Trigger:      ui.Button{Style: core.Style{Width: core.Pct(100)}},
		Placement:    core.PlaceBottom,
		Align:        core.AlignStart,
		Children: []core.Node{
			core.Each(v.cards, func(vol cardwatch.Volume) string { return vol.Path }, func(cx *core.Scope, vol func() cardwatch.Volume, _ func() int) core.Node {
				first := vol()
				name := validUTF8(first.Name)
				return ui.MenuItem{
					TestID:   "import-source-card:" + name,
					Text:     name,
					Icon:     icons.SDCard,
					Checked:  func() bool { return w.source.Get() == vol().Path },
					Trailing: importMenuNote(cx, func() string { return locales.ImportCardNote(cx) }),
					OnSelect: func() { w.choose(core.Untracked(cx, vol).Path) },
				}
			}),
			core.Show{
				When: func() bool { return len(v.cards()) > 0 && len(w.folderChoices()) > 0 },
				Then: func(*core.Scope) core.Node { return ui.MenuSeparator{} },
			},
			core.Each(w.folderChoices, func(p string) string { return p }, func(cx *core.Scope, path func() string, _ func() int) core.Node {
				p := path()
				return ui.MenuItem{
					TestID:   "import-source-folder:" + validUTF8(p),
					Text:     validUTF8(baseName(p)),
					Icon:     icons.Folder,
					Checked:  func() bool { return w.source.Get() == p },
					Trailing: importMenuNote(cx, func() string { return importPlace(p, "/") }),
					OnSelect: func() { w.choose(p) },
				}
			}),
			core.Show{
				When: func() bool { return len(v.cards()) > 0 || len(w.folderChoices()) > 0 },
				Then: func(*core.Scope) core.Node { return ui.MenuSeparator{} },
			},
			ui.MenuItem{
				TestID:   "import-source-choose",
				TextFunc: func() string { return locales.ImportChooseFolder(cx) },
				Icon:     icons.Folder,
				OnSelect: w.pickFolder,
			},
		},
	}
}

// folderChoices are the remembered folders the popup lists: those still
// there, other than a card that is in.
func (w *importWindow) folderChoices() []string {
	var out []string
	for _, f := range w.existing.Get() {
		if !w.isCardRootTracked(f) {
			out = append(out, f)
		}
	}
	return out
}

// isCardRootTracked is isCardRoot, following the volumes.
func (w *importWindow) isCardRootTracked(path string) bool {
	for _, vol := range w.v.volumes.Get() {
		if vol.Card && vol.Path == path {
			return true
		}
	}
	return false
}

// importMenuNote is the muted note at the end of a popup item.
func importMenuNote(cx *core.Scope, text func() string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Text{
		ContentFunc: text,
		MaxLines:    1,
		Style:       core.Style{FontSize: 11, Margin: core.Edges{Left: 16}},
		StyleFunc:   func() core.Style { return core.Style{Color: colors.Muted()} },
	}
}

// subfoldersRow switches reading the files below the source's own folder.
func (w *importWindow) subfoldersRow(cx *core.Scope) core.Node {
	return importSwitchRow(cx, "import-subfolders", func() string { return locales.ImportSubfolders(cx) }, w.subfolders.Get, w.setSubfolders, w.lockedTracked)
}

// importSwitchRow is a sidebar row of a switch: its name, and the switch
// at the end.
func importSwitchRow(cx *core.Scope, testID string, text func() string, checked func() bool, change func(bool), disabled func() bool) core.Node {
	return core.View{
		Style: core.Style{
			Direction:      core.Row,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifySpaceBetween,
			Padding:        core.Edges{Top: 8, Right: 10, Bottom: 8, Left: 12},
			MinHeight:      core.Pt(40),
		},
		Children: []core.Node{
			core.Text{ContentFunc: text, Style: core.Style{FontSize: 13}},
			ui.Switch{
				TestID:    testID,
				LabelFunc: text,
				Checked:   checked,
				OnChange:  change,
				Disabled:  disabled,
				Size:      ui.SizeSmall,
			},
		},
	}
}

// pane is the browser beside the sidebar: how to choose a source, the
// read's progress, what it found, or why there is nothing.
func (w *importWindow) pane(cx *core.Scope) core.Node {
	is := func(p importPhase) func() bool { return func() bool { return w.phase.Get() == p } }
	return core.View{
		TestID: "import-pane",
		Style:  core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
		Children: []core.Node{
			core.Show{When: is(importNoSource), Then: w.noSource},
			core.Show{When: is(importReading), Then: w.reading},
			core.Show{When: is(importFailed), Then: func(cx *core.Scope) core.Node {
				return importMessage(cx, "import-message", func() string { return locales.ImportCannotRead(cx, w.sourceName(w.source.Get())) })
			}},
			core.Show{When: is(importGone), Then: func(cx *core.Scope) core.Node {
				return importMessage(cx, "import-message", func() string { return locales.ImportGone(cx, w.sourceName(w.source.Get())) })
			}},
			core.Show{When: func() bool { return w.phase.Get() == importReady && len(w.items.Get()) == 0 }, Then: func(cx *core.Scope) core.Node {
				return importMessage(cx, "import-message", func() string { return locales.ImportNothing(cx, w.sourceName(w.source.Get())) })
			}},
			core.Show{When: func() bool { return w.phase.Get() == importReady && len(w.items.Get()) > 0 }, Then: func(cx *core.Scope) core.Node {
				return core.View{
					Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
					Children: []core.Node{
						w.filterBar(cx),
						w.listing(cx),
						w.bottomBar(cx),
					},
				}
			}},
		},
	}
}

// noSource is the browser with no source: how to choose one, in the main
// window's empty state's way.
func (w *importWindow) noSource(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		TestID: "import-empty",
		Style:  center,
		Children: []core.Node{
			core.Text{ContentFunc: func() string { return locales.ImportEmptyTitle(cx) }, Style: core.Style{FontSize: 20, FontWeight: core.FontWeightSemibold}},
			core.Text{ContentFunc: func() string { return locales.ImportEmptyHint(cx) }, StyleFunc: func() core.Style {
				return core.Style{Color: colors.Muted()}
			}},
			core.View{Style: core.Style{Margin: core.Edges{Top: 8}}, Children: []core.Node{
				ui.Button{TestID: "import-empty-choose", TextFunc: func() string { return locales.ImportChooseFolder(cx) }, OnPress: w.pickFolder},
			}},
		},
	}
}

// reading is the read's progress: files looked at of those found.
func (w *importWindow) reading(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	lang := i18n.Language(cx)
	return core.View{
		TestID: "import-reading",
		Style:  center,
		Children: []core.Node{
			core.Text{
				ContentFunc: func() string { return locales.ImportReading(cx, w.sourceName(w.source.Get())) },
				Style:       core.Style{FontSize: 15},
				StyleFunc:   func() core.Style { return core.Style{Color: colors.Muted()} },
			},
			ui.Progress{
				TestID: "import-reading-progress",
				// Value is a percentage.
				Value: func() float32 {
					p := w.progress.Get()
					if p.Total == 0 {
						return 0
					}
					return 100 * float32(p.Done) / float32(p.Total)
				},
				Indeterminate: func() bool { return w.progress.Get().Total == 0 },
				LabelFunc:     func() string { return locales.ImportReading(cx, w.sourceName(w.source.Get())) },
				Style:         core.Style{Width: core.Pt(280), Margin: core.Edges{Top: 6, Bottom: 6}},
			},
			core.Text{
				TestID: "import-reading-count",
				ContentFunc: func() string {
					p := w.progress.Get()
					if p.Total == 0 {
						return ""
					}
					return locales.ImportReadingCount(cx, i18n.FormatInteger(lang, float64(p.Done)), i18n.FormatInteger(lang, float64(p.Total)))
				},
				Style:     core.Style{FontSize: 13, FontVariant: core.FontTabularNums},
				StyleFunc: func() core.Style { return core.Style{Color: colors.Muted()} },
			},
		},
	}
}

// importMessage says why the browser lists nothing.
func importMessage(cx *core.Scope, testID string, text func() string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: center,
		Children: []core.Node{
			core.Text{
				TestID:      testID,
				ContentFunc: text,
				Style:       core.Style{FontSize: 15, FontWeight: core.FontWeightMedium, TextAlign: core.TextAlignCenter, Margin: core.Edges{Left: 24, Right: 24}},
				StyleFunc:   func() core.Style { return core.Style{Color: colors.Muted()} },
			},
		},
	}
}

// bottomBar holds the tile size, how many tiles are highlighted, what
// would be imported, Cancel and Import; while an import runs, its
// progress and Stop; and once it ends, how it ended.
func (w *importWindow) bottomBar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	phase := func(p ...importRunPhase) func() bool {
		return func() bool { return slices.Contains(p, w.runPhase.Get()) }
	}
	return core.View{
		TestID: "import-bottom-bar",
		StyleFunc: func() core.Style {
			return core.Style{
				Direction:   core.Row,
				AlignItems:  core.AlignCenter,
				Height:      core.Pt(56),
				FlexShrink:  core.Shrink(0),
				Padding:     core.Edges{Left: 18, Right: 18},
				BorderColor: ui.Alpha(colors.Text(), 0.09),
				Borders:     core.Edges{Top: 1},
			}
		},
		Children: []core.Node{
			core.Show{When: phase(importIdle), Then: w.pickingBar},
			core.Show{When: phase(importRunning, importStopping), Then: w.progressBar},
			core.Show{When: phase(importEnded), Then: w.resultBar},
		},
	}
}

// importBarRow is the bottom bar's row, filling it.
var importBarRow = core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 14, FlexGrow: 1, MinWidth: core.Pt(0)}

// pickingBar is the bottom bar while picking: the tile size, how many
// tiles are highlighted, what would be imported, Cancel and Import.
func (w *importWindow) pickingBar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	set := w.importSet(cx)
	return core.View{
		Style: importBarRow,
		Children: []core.Node{
			ui.Slider{
				TestID:    "import-tile-size",
				LabelFunc: func() string { return locales.ImportTileSize(cx) },
				Value:     w.tileSize.Get,
				OnChange:  func(size float64) { _ = w.tileSize.Set(clampTile(size)) },
				Min:       importTileMin,
				Max:       importTileMax,
				Step:      2,
				Style:     core.Style{Width: core.Pt(110)},
			},
			core.Text{
				TestID:   "import-highlighted",
				MaxLines: 1,
				ContentFunc: func() string {
					if n := w.highlightedCount(); n > 0 {
						return locales.ImportHighlighted(cx, n)
					}
					return ""
				},
				Style:     core.Style{FontSize: 13, FontVariant: core.FontTabularNums},
				StyleFunc: func() core.Style { return core.Style{Color: colors.Muted()} },
			},
			core.View{Style: core.Style{FlexGrow: 1}},
			w.importSummary(cx, set),
			w.importButtons(cx, set),
		},
	}
}

// importCountsText says how many photos and videos, leaving out a kind
// there are none of.
func importCountsText(cx *core.Scope, photos, videos int) string {
	switch {
	case photos > 0 && videos > 0:
		return locales.ImportCountsBoth(cx, locales.ImportPhotos(cx, photos), locales.ImportVideos(cx, videos))
	case videos > 0:
		return locales.ImportVideos(cx, videos)
	}
	return locales.ImportPhotos(cx, photos)
}

// volumeSize writes a volume's size as Finder does, to a tenth.
func volumeSize(n uint64) string {
	switch {
	case n >= 1e12:
		return fmt.Sprintf("%.1f TB", float64(n)/1e12)
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	}
	return strconv.FormatUint(n/1e6, 10) + " MB"
}
