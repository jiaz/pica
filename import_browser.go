package main

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/internal/importer"
	"github.com/jiaz/pica/internal/pick"
	"github.com/jiaz/pica/locales"
)

// The tiles' side in points: the slider's range and where it starts.
const (
	importTileMin     = 80.0
	importTileMax     = 240.0
	importTileDefault = 128.0
)

// The browser's spacing: between tiles, around them, a day header's
// height, and the file name under a tile.
const (
	importTileGap    core.Points = 8
	importGridPad    core.Points = 16
	importHeaderH    core.Points = 36
	importNameH      core.Points = 16
	importRowSpacing core.Points = 10
)

// clampTile keeps a tile size in the slider's range.
func clampTile(size float64) float64 {
	if math.IsNaN(size) {
		return importTileDefault
	}
	return min(max(size, importTileMin), importTileMax)
}

// importRow is one row of the browser's list: a day's header, or a row
// of tiles of one day.
type importRow struct {
	header bool
	day    importer.Day
	first  int // the first item of the row, or of the day for a header
	n      int // the items in the row, or in the day for a header
}

// importColumns is how many tiles of side fit across a browser width wide.
func importColumns(width, side core.Points) int {
	avail := width - 2*importGridPad
	if avail <= 0 || side <= 0 {
		return 1
	}
	return max(1, int((avail+importTileGap)/(side+importTileGap)))
}

// buildImportRows lays items, in listed order, out as a header per day and
// rows of cols tiles under it, and returns the headers' row indices.
func buildImportRows(items []importer.PlannedItem, cols int) (rows []importRow, headers []int) {
	cols = max(cols, 1)
	for start := 0; start < len(items); {
		day := items[start].Item.Day
		end := start
		h := importRow{header: true, day: day, first: start}
		for end < len(items) && items[end].Item.Day == day {
			end++
		}
		h.n = end - start
		headers = append(headers, len(rows))
		rows = append(rows, h)
		for i := start; i < end; i += cols {
			rows = append(rows, importRow{day: day, first: i, n: min(cols, end-i)})
		}
		start = end
	}
	return rows, headers
}

// importTileRow is the row of tiles holding the item at index, or -1.
func importTileRow(rows []importRow, index int) int {
	return slices.IndexFunc(rows, func(r importRow) bool {
		return !r.header && index >= r.first && index < r.first+r.n
	})
}

// importStep is the item an arrow moves to from the item at cur, in rows
// of n items: the one before or after it, or the one in its column of the
// row of tiles above or below, across a day's header (the last of a
// shorter row). It stays at the first and last items and rows.
func importStep(rows []importRow, n, cur int, dir pick.Direction) int {
	switch dir {
	case pick.DirLeft:
		return max(cur-1, 0)
	case pick.DirRight:
		return min(cur+1, n-1)
	}
	r := importTileRow(rows, cur)
	if r < 0 {
		return cur
	}
	col, step := cur-rows[r].first, 1
	if dir == pick.DirUp {
		step = -1
	}
	for i := r + step; i >= 0 && i < len(rows); i += step {
		if t := rows[i]; !t.header {
			return t.first + min(col, t.n-1)
		}
	}
	return cur
}

// importRowKey names a row by what it shows, so rows keep their cells as
// columns change around them.
func importRowKey(items []importer.PlannedItem, r importRow) any {
	if r.header {
		return "d:" + r.day.String()
	}
	if r.first < len(items) {
		return "t:" + items[r.first].Item.Main().Path
	}
	return r.first
}

// browser lists the source's items by day, oldest first, under headers
// that stay pinned while their day scrolls; its tiles are as wide as the
// slider says, as many across as fit.
func (w *importWindow) browser(cx *core.Scope) core.Node {
	days := w.dayTicks(cx)
	runDays := w.runDays(cx)
	width := core.NewSignal(cx, core.Points(0))
	cols := core.NewMemo(cx, func() int { return importColumns(width.Get(), core.Points(clampTile(w.tileSize.Get()))) })
	type layout struct {
		rows    []importRow
		headers []int
	}
	lay := core.NewSignalFunc(cx, layout{}, func(a, b layout) bool {
		return slices.Equal(a.rows, b.rows) && slices.Equal(a.headers, b.headers)
	})
	cx.Effect(func() {
		rows, headers := buildImportRows(w.listed.Get(), cols.Get())
		lay.Set(layout{rows, headers})
	})
	rowAt := func(i int) importRow {
		if rows := lay.Get().rows; i >= 0 && i < len(rows) {
			return rows[i]
		}
		return importRow{}
	}
	visGen := w.src.beginGridVisible(nil)
	cx.Cleanup(func() { w.src.clearGridVisible(visGen) })
	list := &core.Ref{}
	listed := false
	// The rows shown, first to last, for keeping the highlight in view.
	viewFirst, viewLast := -1, -1
	rowsNow := func() []importRow { return core.Untracked(cx, func() []importRow { return lay.Get().rows }) }
	reveal := func() {
		r := importTileRow(rowsNow(), w.focused())
		switch {
		case r < 0:
		case r <= viewFirst:
			list.ScrollToIndexAt(r, 0, importHeaderH, false)
		case r >= viewLast:
			list.ScrollToIndexAt(r, 1, 0, false)
		}
	}
	arrow := func(dir pick.Direction, extend bool) {
		rows, cur := rowsNow(), w.focused()
		w.highlight(func(h *pick.Highlight[string]) {
			if cur < 0 {
				h.Arrow(w.ids, 1, dir)
				return
			}
			next := w.ids[importStep(rows, len(w.ids), cur, dir)]
			if extend {
				h.ShiftClick(w.ids, next)
			} else {
				h.Click(w.ids, next)
			}
		})
		reveal()
	}
	for _, k := range []struct {
		key string
		dir pick.Direction
	}{{"left", pick.DirLeft}, {"right", pick.DirRight}, {"up", pick.DirUp}, {"down", pick.DirDown}} {
		cx.OnKey(k.key, func() { arrow(k.dir, false) })
		cx.OnKey("shift+"+k.key, func() { arrow(k.dir, true) })
	}
	cx.OnKey("mod+a", func() { w.highlight(func(h *pick.Highlight[string]) { h.SelectAll(w.ids) }) })
	cx.OnKey("escape", func() {
		// The binding takes Escape before an open menu does.
		if w.closeMenus() {
			return
		}
		w.highlight(func(h *pick.Highlight[string]) { h.Clear() })
	})
	cx.OnKey("mod+y", w.preview)
	cx.OnKey("space", w.tickFocused)
	return core.View{
		Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
		Children: []core.Node{core.List{
			TestID: "import-list",
			Ref:    list,
			Count:  func() int { return len(lay.Get().rows) },
			Key: func(i int) any {
				return importRowKey(w.listed.GetUntracked(), core.Untracked(cx, func() importRow { return rowAt(i) }))
			},
			StickyHeaderIndicesFunc: func() []int { return lay.Get().headers },
			EstimatedSize:           core.Points(importTileDefault) + importNameH + importRowSpacing,
			Style:                   core.Style{FlexGrow: 1, Padding: core.Edges{Left: importGridPad, Right: importGridPad, Bottom: importGridPad}},
			OnLayout:                func(b core.Bounds) { width.Set(b.Size.Width) },
			OnViewableItemsChange: func(vi core.ViewableItems) {
				if !listed {
					listed = true
					if onImportListed != nil {
						onImportListed(len(w.listed.GetUntracked()))
					}
				}
				items := w.listed.GetUntracked()
				var paths []string
				viewFirst, viewLast = -1, -1
				for _, tok := range vi.Viewable {
					if viewFirst < 0 || tok.Index < viewFirst {
						viewFirst = tok.Index
					}
					viewLast = max(viewLast, tok.Index)
					r := core.Untracked(cx, func() importRow { return rowAt(tok.Index) })
					if r.header {
						continue
					}
					for i := r.first; i < r.first+r.n && i < len(items); i++ {
						if p := importThumbPath(items[i].Item); p != "" {
							paths = append(paths, p)
						}
					}
				}
				w.src.setGridVisible(visGen, paths)
			},
			Row: func(cx *core.Scope, r core.ListRow) core.Node {
				row := func() importRow { return rowAt(r.Index()) }
				return core.Show{
					When: func() bool { return row().header },
					Then: func(cx *core.Scope) core.Node { return w.dayHeader(cx, row, days, runDays) },
					Else: func(cx *core.Scope) core.Node { return w.tileRow(cx, row) },
				}
			},
		}},
	}
}

// dayHeader is a day's header: its box, which ticks or unticks what is
// listed of it, the day, what it holds and how much of it is ticked (or
// while an import runs, how far it got with the day), and where it goes.
func (w *importWindow) dayHeader(cx *core.Scope, row func() importRow, days *core.Memo[map[importer.Day]importDayTicks], runDays *core.Memo[map[importer.Day]importDayRun]) core.Node {
	colors := ui.ColorsOf(cx)
	lang := i18n.Language(cx)
	ticks := func() importDayTicks { return days.Get()[row().day] }
	title := func() string { return i18n.FormatDate(lang, row().day.Time(), i18n.DateOptions{Skeleton: "MMMEd"}) }
	return core.View{
		TestID: "import-day",
		StyleFunc: func() core.Style {
			return core.Style{
				Direction:  core.Row,
				AlignItems: core.AlignCenter,
				Gap:        10,
				Height:     core.Pt(importHeaderH),
				Background: ui.ColorsOf(cx).Background(),
			}
		},
		Children: []core.Node{
			ui.Checkbox{
				TestID:        "import-day-tick",
				LabelFunc:     title,
				Checked:       func() bool { return ticks().state == pick.TickAll },
				Indeterminate: func() bool { return ticks().state == pick.TickSome },
				Disabled:      func() bool { return ticks().tickable == 0 || w.lockedTracked() },
				OnChange: func(bool) {
					d := core.Untracked(cx, ticks)
					w.tickDay(core.Untracked(cx, row).day, d.state != pick.TickAll)
				},
			},
			core.Text{
				TestID:      "import-day-title",
				ContentFunc: title,
				Style:       core.Style{FontSize: 13.5, FontWeight: core.FontWeightSemibold},
			},
			core.Text{
				TestID: "import-day-counts",
				ContentFunc: func() string {
					if text := w.dayRunText(cx, runDays, row().day); text != "" {
						return text
					}
					return importDayCountsText(cx, ticks())
				},
				Style:     core.Style{FontSize: 13},
				StyleFunc: func() core.Style { return core.Style{Color: colors.Muted()} },
			},
			core.View{Style: core.Style{FlexGrow: 1}},
			core.Show{
				When: func() bool { return w.dayTarget(row().day) != "" },
				Then: func(cx *core.Scope) core.Node {
					return core.Text{
						TestID:      "import-day-target",
						ContentFunc: func() string { return "→ " + w.dayTarget(row().day) },
						MaxLines:    1,
						Style:       core.Style{FontSize: 12, FontFamily: core.FontMonospace, FlexShrink: core.Shrink(1)},
						StyleFunc:   func() core.Style { return core.Style{Color: colors.Muted()} },
					}
				},
			},
		},
	}
}

// tileRow is a row of a day's tiles.
func (w *importWindow) tileRow(cx *core.Scope, row func() importRow) core.Node {
	slots := func() []int {
		n := row().n
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	}
	return core.View{
		Style: core.Style{Direction: core.Row, Gap: importTileGap, Padding: core.Edges{Bottom: importRowSpacing}},
		Children: []core.Node{core.Each(slots, func(i int) int { return i }, func(cx *core.Scope, slot func() int, _ func() int) core.Node {
			return w.tile(cx, func() int { return row().first + slot() })
		})},
	}
}

// tile is an item: its thumbnail in a square, a RAW+JPEG pair's badge or
// a clip's play mark and length, its box, and its file name under it.
func (w *importWindow) tile(cx *core.Scope, index func() int) core.Node {
	colors := ui.ColorsOf(cx)
	planned := func() importer.PlannedItem {
		items := w.listed.Get()
		if i := index(); i >= 0 && i < len(items) {
			return items[i]
		}
		return importer.PlannedItem{}
	}
	item := func() importer.Item { return planned().Item }
	// An unticked tile's picture is dim, and one with nothing new also
	// says it is imported; a tile in an import has the import's mark
	// instead.
	marked := func() bool { return w.runMark(planned()) != importMarkNone }
	dim := func() bool { return !marked() && !w.isTicked(planned()) }
	imported := func() bool { return !marked() && !planned().HasNew() }
	side := func() core.Points { return core.Points(clampTile(w.tileSize.Get())) }
	isVideo := func() bool { return item().Kind == importer.KindVideo }
	badge := func() string {
		it := item()
		switch {
		case it.Kind == importer.KindVideo && it.Duration > 0:
			return clipLength(it.Duration)
		case it.Kind == importer.KindVideo:
			return fileSize(it.Size())
		case it.IsPair():
			return locales.ImportPairBadge(cx)
		}
		return ""
	}
	lit := func() bool { return w.highlighted(item().Main().Path) }
	return core.View{
		TestID:    "import-tile",
		Role:      core.RoleButton,
		LabelFunc: func() string { return validUTF8(item().Name) },
		// A failed tile says why, as its mark's tooltip does.
		AccessibilityDescriptionFunc: func() string { return w.failReason(cx, planned()) },
		Selected:                     lit,
		OnPress: func(e core.PressEvent) {
			i := core.Untracked(cx, index)
			if e.Clicks >= 2 {
				w.press(i, core.Modifiers{})
				w.preview()
				return
			}
			w.press(i, e.Modifiers)
		},
		StyleFunc: func() core.Style {
			return core.Style{Width: core.Pt(side()), Gap: 4, AlignItems: core.AlignCenter}
		},
		Children: []core.Node{
			core.View{
				StyleFunc: func() core.Style {
					s := side()
					bg, line := ui.Alpha(colors.Text(), 0.04), core.Transparent
					if lit() {
						bg, line = ui.Alpha(colors.Accent(), 0.16), colors.Accent()
					}
					return core.Style{
						Width:          core.Pt(s),
						Height:         core.Pt(s),
						CornerRadius:   7,
						BorderCurve:    core.BorderCurveContinuous,
						Background:     bg,
						BorderWidth:    2,
						BorderColor:    line,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
						Position:       core.Relative,
					}
				},
				Children: []core.Node{
					core.Show{
						When: func() bool { return importThumbPath(item()) != "" },
						Then: func(cx *core.Scope) core.Node { return w.tileImage(cx, item, dim) },
						Else: func(cx *core.Scope) core.Node {
							return iconView(icons.Film, 28, func() core.Color {
								if dim() {
									return ui.Alpha(colors.Text(), 0.12)
								}
								return ui.Alpha(colors.Text(), 0.35)
							})
						},
					},
					core.Show{When: isVideo, Then: importPlayMark},
					core.Show{
						When: func() bool { return badge() != "" },
						Then: func(cx *core.Scope) core.Node {
							return core.Text{
								TestID:      "import-tile-badge",
								ContentFunc: badge,
								Style:       clipBadgeStyle(10, 5),
							}
						},
					},
					core.Show{
						When: marked,
						Then: func(cx *core.Scope) core.Node { return w.runMarkView(cx, planned) },
						Else: func(cx *core.Scope) core.Node { return w.tickBox(cx, planned, index) },
					},
					core.Show{When: imported, Then: importedBadge},
				},
			},
			core.Text{
				TestID:      "import-tile-name",
				ContentFunc: func() string { return validUTF8(item().Name) },
				MaxLines:    1,
				Style:       core.Style{FontSize: 11, Height: core.Pt(importNameH - 4)},
				StyleFunc:   func() core.Style { return core.Style{Color: colors.Muted(), MaxWidth: core.Pt(side())} },
			},
		},
	}
}

// tileImage is an item's thumbnail, inset in its square and whole, from
// the browser's own thumbnail sources.
func (w *importWindow) tileImage(cx *core.Scope, item func() importer.Item, dim func() bool) core.Node {
	path := func() string { return importThumbPath(item()) }
	var watched sourceKey
	cx.Cleanup(func() {
		if watched.path != "" {
			w.src.unwatch(watched)
		}
	})
	return core.Image{
		SourceFunc: func() core.ImageSource {
			p := path()
			if next := (sourceKey{path: p, kind: sourceGrid}); next != watched {
				if watched.path != "" {
					w.src.unwatch(watched)
				}
				watched = next
				if p != "" {
					w.src.watch(next)
				}
			}
			preview, final := w.src.gridSources(p)
			if !final.Empty() {
				return final
			}
			return preview
		},
		TestID:       "import-thumb",
		ResizeMode:   core.Contain,
		FadeDuration: 120 * time.Millisecond,
		Style: core.Style{
			Position: core.Absolute,
			Top:      core.Pt(6),
			Right:    core.Pt(6),
			Bottom:   core.Pt(6),
			Left:     core.Pt(6),
		},
		StyleFunc: func() core.Style {
			if dim() {
				return core.Style{Opacity: core.Alpha(0.32)}
			}
			return core.Style{Opacity: core.Alpha(1)}
		},
	}
}

// importPlayMark is the play mark over a clip's tile.
func importPlayMark(*core.Scope) core.Node { return playMark(30) }

// playMark is the play mark over a clip's tile, side points across: a
// white play sign in a dark ring.
func playMark(side core.Points) core.Node {
	return core.View{
		Style: core.Style{
			Position:       core.Absolute,
			Width:          core.Pt(side),
			Height:         core.Pt(side),
			CornerRadius:   side / 2,
			Background:     core.RGBA(0x000000, 0.55),
			BorderWidth:    side / 20,
			BorderColor:    core.RGBA(0xffffff, 0.85),
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
		},
		Children: []core.Node{core.Icon{
			SVG:   icons.Play(),
			Style: core.Style{Width: core.Pt(side * 0.4), Height: core.Pt(side * 0.4), Color: core.RGBA(0xffffff, 1), Margin: core.Edges{Left: side / 15}},
		}},
	}
}

// clipBadgeStyle is the style of a clip tile's length (or a pair's badge)
// in its bottom right corner, font points high and inset from the corner.
func clipBadgeStyle(font, inset core.Points) core.Style {
	return core.Style{
		Position:      core.Absolute,
		Bottom:        core.Pt(inset),
		Right:         core.Pt(inset + 1),
		FontSize:      font,
		FontWeight:    core.FontWeightSemibold,
		LetterSpacing: 0.2,
		FontVariant:   core.FontTabularNums,
		Color:         core.RGBA(0xe8e8ec, 1),
		Background:    core.RGBA(0x000000, 0.55),
		CornerRadius:  4,
		Padding:       core.Edges{Top: 1, Right: 4, Bottom: 1, Left: 4},
	}
}

// importThumbPath is the file a tile's thumbnail comes from: a pair's JPEG
// or HEIF, a photo itself, or the thumbnail the camera wrote for a clip
// ("" when it wrote none).
func importThumbPath(it importer.Item) string {
	if it.Kind == importer.KindVideo {
		return it.ThumbPath
	}
	for _, f := range it.Files {
		if f.Role == importer.RoleProcessed {
			return f.Path
		}
	}
	return it.Main().Path
}

// clipLength writes a clip's length as m:ss, or h:mm:ss from an hour.
func clipLength(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// baseName is a path's last element.
func baseName(p string) string { return filepath.Base(p) }
