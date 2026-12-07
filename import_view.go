package main

import (
	"fmt"
	"strconv"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/internal/importer"
	"github.com/jiaz/pica/locales"
)

// importSidebarWidth is the Import window's sidebar: where from, and (as
// it grows) where to and how.
const importSidebarWidth core.Points = 252

// importWindowView is the root view of the Import window.
func (v *viewer) importWindowView(cx *core.Scope) core.Node {
	cx.SetAppearance(core.AppearanceDark)
	cx.OnKey("mod+w", func() { desktop.CloseWindow(cx) })
	return core.View{
		TestID: "import-window",
		StyleFunc: func() core.Style {
			return core.Style{FlexGrow: 1, Background: ui.ColorsOf(cx).Background()}
		},
		Children: []core.Node{v.importContent(cx)},
	}
}

// importContent is the window's sidebar beside its browser, in the window
// or in its dialog.
func (v *viewer) importContent(cx *core.Scope) core.Node {
	start := v.importStart
	v.importStart = ""
	w := v.newImportWindow(cx, start)
	return core.View{
		Style: core.Style{FlexGrow: 1, Direction: core.Row, MinHeight: core.Pt(0)},
		Children: []core.Node{
			w.sidebar(cx),
			w.pane(cx),
		},
	}
}

// sidebar says where from (the source popup and whether to read its
// subfolders) and where to (the To section).
func (w *importWindow) sidebar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		TestID: "import-sidebar",
		StyleFunc: func() core.Style {
			return core.Style{
				Width:       core.Pt(importSidebarWidth),
				FlexShrink:  core.Shrink(0),
				Padding:     core.Edges{Top: 4, Right: 12, Bottom: 12, Left: 12},
				Background:  ui.Alpha(colors.Text(), 0.035),
				BorderColor: core.RGBA(0x000000, 0.4),
				Borders: core.Edges{
					Right: 1,
				},
			}
		},
		Children: []core.Node{core.Scroll{
			Style: core.Style{FlexGrow: 1},
			Children: append([]core.Node{
				importSectionLabel(cx, "import-from-label", func() string { return locales.ImportFrom(cx) }),
				importGroup(cx,
					w.sourcePopup(cx),
					importGroupLine(cx),
					w.subfoldersRow(cx),
				),
			}, w.toSection(cx)...),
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
		OnOpenChange: func(open bool, _ base.Reason) { w.sourceMenuOpen.Set(open) },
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
	return core.View{
		Style: core.Style{
			Direction:      core.Row,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifySpaceBetween,
			Padding:        core.Edges{Top: 8, Right: 10, Bottom: 8, Left: 12},
			MinHeight:      core.Pt(40),
		},
		Children: []core.Node{
			core.Text{ContentFunc: func() string { return locales.ImportSubfolders(cx) }, Style: core.Style{FontSize: 13}},
			ui.Switch{
				TestID:    "import-subfolders",
				LabelFunc: func() string { return locales.ImportSubfolders(cx) },
				Checked:   w.subfolders.Get,
				OnChange:  w.setSubfolders,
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
					Style:    core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
					Children: []core.Node{w.browser(cx), w.bottomBar(cx)},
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

// bottomBar holds the tile size and what the source holds.
func (w *importWindow) bottomBar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		TestID: "import-bottom-bar",
		StyleFunc: func() core.Style {
			return core.Style{
				Direction:   core.Row,
				AlignItems:  core.AlignCenter,
				Gap:         14,
				Height:      core.Pt(56),
				FlexShrink:  core.Shrink(0),
				Padding:     core.Edges{Left: 18, Right: 18},
				BorderColor: ui.Alpha(colors.Text(), 0.09),
				Borders:     core.Edges{Top: 1},
			}
		},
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
			core.Text{
				TestID:    "import-holds",
				MaxLines:  1,
				Style:     core.Style{FontSize: 13, FontVariant: core.FontTabularNums},
				StyleFunc: func() core.Style { return core.Style{Color: colors.Muted()} },
				ContentFunc: func() string {
					items := w.items.Get()
					photos, videos, size := importCounts(items)
					return locales.ImportHolds(cx, importCountsText(cx, photos, videos), fileSize(size))
				},
			},
		},
	}
}

// importCounts counts items' photos and videos and their files' bytes.
func importCounts(items []importer.Item) (photos, videos int, size int64) {
	for _, it := range items {
		if it.Kind == importer.KindVideo {
			videos++
		} else {
			photos++
		}
		size += it.Size()
	}
	return photos, videos, size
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
