package main

import (
	"maps"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/internal/importer"
	"github.com/jiaz/pica/internal/pick"
	"github.com/jiaz/pica/locales"
)

// Picking what to import: the filter bar over the browser (New or All,
// and the kinds listed), the ticks on the tiles and the days, and what
// the ticks add up to in the bottom bar. What is imported is what is
// ticked and listed.

// importFilterBarH is the filter bar's height.
const importFilterBarH core.Points = 44

// importDayTicks is what a day's header shows of it: what is listed, and
// how much of it is ticked.
type importDayTicks struct {
	photos, videos             int
	tickedPhotos, tickedVideos int
	tickable                   int // items that can be copied
	state                      pick.TickState
}

// dayTicks is each listed day's ticks, following the plan, the filter and
// the ticks.
func (w *importWindow) dayTicks(cx *core.Scope) *core.Memo[map[importer.Day]importDayTicks] {
	return core.NewMemoFunc(cx, func() map[importer.Day]importDayTicks {
		planned := w.planned.Get()
		w.filterRev.Get()
		w.marksRev.Get()
		groups := pick.GroupByDay(planned, w.marks, w.filter)
		out := make(map[importer.Day]importDayTicks, len(groups))
		for _, g := range groups {
			d := importDayTicks{photos: g.Photos, videos: g.Videos, tickedPhotos: g.TickedPhotos, tickedVideos: g.TickedVideos, state: g.State}
			for _, it := range g.Items {
				if it.CanCopy() {
					d.tickable++
				}
			}
			out[g.Day] = d
		}
		return out
	}, maps.Equal[map[importer.Day]importDayTicks])
}

// importDayCountsText says what a day holds, and how much of each kind is
// ticked where not all of it is.
func importDayCountsText(cx *core.Scope, d importDayTicks) string {
	lang := i18n.Language(cx)
	part := func(n, ticked int, all func(*core.Scope, int) string, some func(*core.Scope, string, int) string) string {
		if d.tickable > 0 && ticked < n {
			return some(cx, i18n.FormatInteger(lang, float64(ticked)), n)
		}
		return all(cx, n)
	}
	photos := part(d.photos, d.tickedPhotos, locales.ImportPhotos, locales.ImportSomePhotos)
	videos := part(d.videos, d.tickedVideos, locales.ImportVideos, locales.ImportSomeVideos)
	switch {
	case d.photos > 0 && d.videos > 0:
		return locales.ImportCountsBoth(cx, photos, videos)
	case d.videos > 0:
		return videos
	}
	return photos
}

// filterBar is the bar over the browser: New or All, the kinds listed,
// each with how many it would list, and ticking or unticking everything
// listed.
func (w *importWindow) filterBar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	counts := func(id pick.FacetID) func() map[pick.OptionID]int {
		memo := core.NewMemoFunc(cx, func() map[pick.OptionID]int {
			planned := w.planned.Get()
			w.filterRev.Get()
			out := map[pick.OptionID]int{}
			for _, c := range w.filter.Counts(planned, id) {
				out[c.ID] = c.Count
			}
			return out
		}, maps.Equal[map[pick.OptionID]int])
		return memo.Get
	}
	status, kinds := counts(pick.FacetStatus), counts(pick.FacetKind)
	chosen := func(id pick.FacetID, opt pick.OptionID) func() bool {
		return func() bool {
			w.filterRev.Get()
			return w.filter.IsChosen(id, opt)
		}
	}
	seg := func(opt pick.OptionID, text func(*core.Scope) string) core.Node {
		on := chosen(pick.FacetStatus, opt)
		return core.View{
			TestID:    "import-status:" + string(opt),
			Role:      core.RoleRadio,
			LabelFunc: func() string { return text(cx) },
			Checked:   on,
			OnPress: func(core.PressEvent) {
				w.changeFilter(func(f *pick.Filter) { f.Set(pick.FacetStatus, opt) })
			},
			StyleFunc: func() core.Style {
				s := core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5, Height: core.Pt(22), Padding: core.Edges{Left: 10, Right: 10}, CornerRadius: 5}
				if on() {
					s.Background = ui.Alpha(colors.Text(), 0.16)
				}
				return s
			},
			Children: importFilterLabel(cx, on, func() string { return text(cx) }, func() int { return status()[opt] }, colors.Text),
		}
	}
	chip := func(opt pick.OptionID, text func(*core.Scope) string) core.Node {
		on := chosen(pick.FacetKind, opt)
		return core.View{
			TestID:    "import-kind:" + string(opt),
			Role:      core.RoleCheckbox,
			LabelFunc: func() string { return text(cx) },
			Checked:   on,
			OnPress: func(core.PressEvent) {
				w.changeFilter(func(f *pick.Filter) { f.Toggle(pick.FacetKind, opt) })
			},
			StyleFunc: func() core.Style {
				s := core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5, Height: core.Pt(24), Padding: core.Edges{Left: 9, Right: 9}, CornerRadius: 12,
					BorderWidth: 1, BorderColor: ui.Alpha(colors.Text(), 0.16)}
				if on() {
					s.Background, s.BorderColor = ui.Alpha(colors.Accent(), 0.2), ui.Alpha(colors.Accent(), 0.55)
				}
				return s
			},
			Children: importFilterLabel(cx, on, func() string { return text(cx) }, func() int { return kinds()[opt] }, func() core.Color { return core.RGBA(0xcfe5ff, 1) }),
		}
	}
	listedTickable := func() bool {
		return !w.lockedTracked() && slices.ContainsFunc(w.listed.Get(), importer.PlannedItem.CanCopy)
	}
	return core.View{
		TestID: "import-filter-bar",
		StyleFunc: func() core.Style {
			s := core.Style{
				Direction:   core.Row,
				AlignItems:  core.AlignCenter,
				Gap:         8,
				Height:      core.Pt(importFilterBarH),
				FlexShrink:  core.Shrink(0),
				Padding:     core.Edges{Left: 14, Right: 14},
				BorderColor: ui.Alpha(colors.Text(), 0.09),
				Borders:     core.Edges{Bottom: 1},
			}
			// It is locked while an import runs.
			if w.runningTracked() {
				s.PointerEvents = core.PointerEventsNone
				s.Opacity = core.Alpha(0.45)
			}
			return s
		},
		Children: []core.Node{
			core.View{
				TestID: "import-status",
				Role:   core.RoleRadioGroup,
				StyleFunc: func() core.Style {
					return core.Style{Direction: core.Row, Padding: core.Edges{Top: 2, Right: 2, Bottom: 2, Left: 2}, CornerRadius: 7, Background: ui.Alpha(colors.Text(), 0.08)}
				},
				Children: []core.Node{
					seg(pick.StatusNew, locales.ImportNew),
					seg(pick.StatusAll, locales.ImportAll),
				},
			},
			chip(pick.KindRAW, locales.ImportRAW),
			chip(pick.KindJPEG, locales.ImportJPEG),
			chip(pick.KindVideo, locales.ImportVideo),
			core.Show{When: w.hasFailed, Then: w.failedChip},
			core.View{Style: core.Style{FlexGrow: 1}},
			importLink(cx, "import-tick-all", func() string { return locales.ImportTickAll(cx) }, listedTickable, func() { w.tickAll(true) }),
			importLink(cx, "import-untick-all", func() string { return locales.ImportUntickAll(cx) }, listedTickable, func() { w.tickAll(false) }),
		},
	}
}

// failedChip lists only what failed in the last import, while chosen; it
// shows while the import's result has failures.
func (w *importWindow) failedChip(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	count := core.NewMemo(cx, func() int {
		planned := w.planned.Get()
		w.filterRev.Get()
		for _, c := range w.filter.Counts(planned, importFacetFailed) {
			return c.Count
		}
		return 0
	})
	on := func() bool {
		w.filterRev.Get()
		return w.filter.IsChosen(importFacetFailed, importFailedOpt)
	}
	return core.View{
		TestID:    "import-failed",
		Role:      core.RoleCheckbox,
		LabelFunc: func() string { return locales.ImportFailed(cx) },
		Checked:   on,
		OnPress: func(core.PressEvent) {
			w.changeFilter(func(f *pick.Filter) { f.Toggle(importFacetFailed, importFailedOpt) })
		},
		StyleFunc: func() core.Style {
			s := core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 5, Height: core.Pt(24), Padding: core.Edges{Left: 9, Right: 9}, CornerRadius: 12,
				BorderWidth: 1, BorderColor: ui.Alpha(colors.Danger(), 0.35)}
			if on() {
				s.Background, s.BorderColor = ui.Alpha(colors.Danger(), 0.18), ui.Alpha(colors.Danger(), 0.5)
			}
			return s
		},
		Children: importFilterLabel(cx, on, func() string { return locales.ImportFailed(cx) }, count.Get, func() core.Color { return core.RGBA(0xffd2cf, 1) }),
	}
}

// importFilterLabel is a filter's name and, fainter, how many it lists:
// in on's color while chosen, else muted.
func importFilterLabel(cx *core.Scope, on func() bool, text func() string, count func() int, onColor func() core.Color) []core.Node {
	colors := ui.ColorsOf(cx)
	lang := i18n.Language(cx)
	color := func() core.Color {
		if on() {
			return onColor()
		}
		return colors.Muted()
	}
	return []core.Node{
		core.Text{
			ContentFunc: text,
			MaxLines:    1,
			StyleFunc: func() core.Style {
				s := core.Style{FontSize: 12, Color: color()}
				if on() {
					s.FontWeight = core.FontWeightSemibold
				}
				return s
			},
		},
		core.Text{
			TestID:      "import-filter-count",
			ContentFunc: func() string { return i18n.FormatInteger(lang, float64(count())) },
			MaxLines:    1,
			StyleFunc: func() core.Style {
				return core.Style{FontSize: 12, FontVariant: core.FontTabularNums, Color: ui.Alpha(color(), 0.7)}
			},
		},
	}
}

// importLink is a press in the accent's text, as the filter bar's Tick
// All and the nothing-new state's Show All.
func importLink(cx *core.Scope, testID string, text func() string, enabled func() bool, press func()) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		TestID:    testID,
		Role:      core.RoleButton,
		LabelFunc: text,
		Disabled:  func() bool { return !enabled() },
		OnPress:   func(core.PressEvent) { press() },
		Style:     core.Style{Group: "import-link", Padding: core.Edges{Top: 2, Right: 2, Bottom: 2, Left: 2}, CornerRadius: 4},
		StyleFunc: func() core.Style { return core.Style{FocusVisible: ui.FocusRing(cx, 2)} },
		Children: []core.Node{core.Text{
			ContentFunc: text,
			MaxLines:    1,
			StyleFunc: func() core.Style {
				s := core.Style{FontSize: 12, FontWeight: core.FontWeightMedium, Color: colors.Accent(),
					GroupStyle: &core.GroupStyle{Name: "import-link", Hover: &core.Style{TextDecoration: core.TextDecorationUnderline}}}
				if !enabled() {
					s.Color = colors.Muted()
				}
				return s
			},
		}},
	}
}

// tickBox is a tile's box, over its top left corner: filled with a tick
// while ticked, and faint where the item is wholly at its target, with
// nothing to copy.
func (w *importWindow) tickBox(cx *core.Scope, item func() importer.PlannedItem, index func() int) core.Node {
	colors := ui.ColorsOf(cx)
	ticked := func() bool { return w.isTicked(item()) }
	off := func() bool { return !item().CanCopy() || w.lockedTracked() }
	return core.View{
		TestID:    "import-tick",
		Role:      core.RoleCheckbox,
		LabelFunc: func() string { return locales.ImportTickLabel(cx, validUTF8(item().Item.Name)) },
		Checked:   ticked,
		Disabled:  off,
		OnPress:   func(core.PressEvent) { w.tickAt(core.Untracked(cx, index)) },
		StyleFunc: func() core.Style {
			bg := core.RGBA(0x000000, 0.35)
			if ticked() {
				bg = colors.Accent()
			}
			s := core.Style{
				Position:       core.Absolute,
				Top:            core.Pt(5),
				Left:           core.Pt(5),
				Width:          core.Pt(17),
				Height:         core.Pt(17),
				CornerRadius:   5,
				Background:     bg,
				BorderWidth:    1.5,
				BorderColor:    core.RGBA(0xffffff, 0.9),
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				Shadows:        []core.BoxShadow{{Offset: core.Point{Y: 1}, Blur: 3, Color: core.RGBA(0x000000, 0.5)}},
			}
			if off() {
				s.Opacity = core.Alpha(0.35)
			}
			return s
		},
		Children: []core.Node{core.Show{When: ticked, Then: func(*core.Scope) core.Node {
			return core.Icon{SVG: icons.Check(), Style: core.Style{Width: core.Pt(12), Height: core.Pt(12), Color: core.RGBA(0xffffff, 1)}}
		}}},
	}
}

// importedBadge marks a tile with nothing new, over its top right corner:
// imported before, whether or not it is still at its target.
func importedBadge(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Text{
		TestID:      "import-tile-imported",
		ContentFunc: func() string { return locales.ImportAlreadyImported(cx) },
		Style: core.Style{
			Position:     core.Absolute,
			Top:          core.Pt(5),
			Right:        core.Pt(5),
			FontSize:     9.5,
			FontWeight:   core.FontWeightSemibold,
			Background:   core.RGBA(0x000000, 0.55),
			CornerRadius: 4,
			Padding:      core.Edges{Top: 1, Right: 4, Bottom: 1, Left: 4},
		},
		StyleFunc: func() core.Style { return core.Style{Color: colors.Muted()} },
	}
}

// nothingNew is the browser when everything the source holds is imported
// already, listing New: Show All lists it. It takes the browser's room,
// between the filter bar and the bottom bar.
func (w *importWindow) nothingNew(cx *core.Scope) core.Node {
	return importPaneLine(cx, "import-nothing-new", func() string { return locales.ImportNothingNew(cx) },
		importLink(cx, "import-show-all", func() string { return locales.ImportShowAll(cx) }, func() bool { return true }, func() {
			w.changeFilter(func(f *pick.Filter) { f.Set(pick.FacetStatus, pick.StatusAll) })
		}),
	)
}

// nothingListed is the browser when the filter bar lets nothing through
// of a source that holds something.
func (w *importWindow) nothingListed(cx *core.Scope) core.Node {
	return importPaneLine(cx, "import-nothing-listed", func() string { return locales.ImportNothingListed(cx) })
}

// importPaneLine is a line of text in the middle of the browser's room,
// between the filter bar and the bottom bar, with what goes under it.
func importPaneLine(cx *core.Scope, testID string, text func() string, under ...core.Node) core.Node {
	return core.View{
		Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
		Children: []core.Node{core.View{
			TestID: testID,
			Style:  center,
			Children: append([]core.Node{core.Text{
				ContentFunc: text,
				Style:       core.Style{FontSize: 15, FontWeight: core.FontWeightSemibold, TextAlign: core.TextAlignCenter},
			}}, under...),
		}},
	}
}

// listing is the browser's room: the browser, or why it lists nothing.
func (w *importWindow) listing(cx *core.Scope) core.Node {
	return core.Show{When: w.showsNothingNew, Then: w.nothingNew, Else: func(cx *core.Scope) core.Node {
		return core.Show{When: func() bool { return len(w.listed.Get()) == 0 }, Then: w.nothingListed, Else: w.browser}
	}}
}

// showsNothingNew reports whether the browser says everything is
// imported already: New is listed, and nothing is new.
func (w *importWindow) showsNothingNew() bool {
	w.filterRev.Get()
	if w.runPhase.Get() != importIdle && w.runList != nil {
		return false
	}
	planned := w.planned.Get()
	return len(planned) > 0 && w.filter.IsChosen(pick.FacetStatus, pick.StatusNew) && !slices.ContainsFunc(planned, importer.PlannedItem.HasNew)
}

// importSet is what would be imported, following the plan, the filter
// and the ticks: the files ticked and listed that are not at their
// targets already.
func (w *importWindow) importSet(cx *core.Scope) *core.Memo[[]importer.PlannedFile] {
	return core.NewMemoFunc(cx, func() []importer.PlannedFile {
		planned := w.planned.Get()
		w.filterRev.Get()
		w.marksRev.Get()
		return pick.ImportSet(planned, w.marks, w.filter)
	}, slices.Equal[[]importer.PlannedFile])
}

// importSummary is what would be imported: the files ticked and listed,
// as photos, videos and their size.
func (w *importWindow) importSummary(cx *core.Scope, set *core.Memo[[]importer.PlannedFile]) core.Node {
	colors := ui.ColorsOf(cx)
	sum := core.NewMemo(cx, func() pick.Summary { return pick.Summarize(set.Get()) })
	return core.Text{
		TestID:   "import-summary",
		MaxLines: 1,
		Style:    core.Style{FontSize: 13, FontVariant: core.FontTabularNums},
		SpansFunc: func() []core.Span {
			s := sum.Get()
			if s.Items == 0 {
				return []core.Span{{Content: locales.ImportNothingToImport(cx), Style: core.Style{Color: colors.Muted()}}}
			}
			return []core.Span{
				{Content: importCountsText(cx, s.Photos, s.Videos), Style: core.Style{Color: colors.Text(), FontWeight: core.FontWeightSemibold}},
				{Content: locales.ImportSummarySize(cx, fileSize(s.Bytes)), Style: core.Style{Color: colors.Muted()}},
			}
		},
	}
}
