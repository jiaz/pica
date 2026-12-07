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
	photos int // a header's day's photos
	videos int // and videos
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
func buildImportRows(items []importer.Item, cols int) (rows []importRow, headers []int) {
	cols = max(cols, 1)
	for start := 0; start < len(items); {
		day := items[start].Day
		end := start
		h := importRow{header: true, day: day, first: start}
		for end < len(items) && items[end].Day == day {
			if items[end].Kind == importer.KindVideo {
				h.videos++
			} else {
				h.photos++
			}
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

// importRowKey names a row by what it shows, so rows keep their cells as
// columns change around them.
func importRowKey(items []importer.Item, r importRow) any {
	if r.header {
		return "d:" + r.day.String()
	}
	if r.first < len(items) {
		return "t:" + items[r.first].Main().Path
	}
	return r.first
}

// browser lists the source's items by day, oldest first, under headers
// that stay pinned while their day scrolls; its tiles are as wide as the
// slider says, as many across as fit.
func (w *importWindow) browser(cx *core.Scope) core.Node {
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
		rows, headers := buildImportRows(w.items.Get(), cols.Get())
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
	listed := false
	return core.View{
		Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
		Children: []core.Node{core.List{
			TestID: "import-list",
			Count:  func() int { return len(lay.Get().rows) },
			Key: func(i int) any {
				return importRowKey(w.items.GetUntracked(), core.Untracked(cx, func() importRow { return rowAt(i) }))
			},
			StickyHeaderIndicesFunc: func() []int { return lay.Get().headers },
			EstimatedSize:           core.Points(importTileDefault) + importNameH + importRowSpacing,
			Style:                   core.Style{FlexGrow: 1, Padding: core.Edges{Left: importGridPad, Right: importGridPad, Bottom: importGridPad}},
			OnLayout:                func(b core.Bounds) { width.Set(b.Size.Width) },
			OnViewableItemsChange: func(vi core.ViewableItems) {
				if !listed {
					listed = true
					if onImportListed != nil {
						onImportListed(len(w.items.GetUntracked()))
					}
				}
				items := w.items.GetUntracked()
				var paths []string
				for _, tok := range vi.Viewable {
					r := core.Untracked(cx, func() importRow { return rowAt(tok.Index) })
					if r.header {
						continue
					}
					for i := r.first; i < r.first+r.n && i < len(items); i++ {
						if p := importThumbPath(items[i]); p != "" {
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
					Then: func(cx *core.Scope) core.Node { return w.dayHeader(cx, row) },
					Else: func(cx *core.Scope) core.Node { return w.tileRow(cx, row) },
				}
			},
		}},
	}
}

// dayHeader is a day's header: the day and what it holds.
func (w *importWindow) dayHeader(cx *core.Scope, row func() importRow) core.Node {
	colors := ui.ColorsOf(cx)
	lang := i18n.Language(cx)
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
			core.Text{
				TestID: "import-day-title",
				ContentFunc: func() string {
					return i18n.FormatDate(lang, row().day.Time(), i18n.DateOptions{Skeleton: "MMMEd"})
				},
				Style: core.Style{FontSize: 13.5, FontWeight: core.FontWeightSemibold},
			},
			core.Text{
				TestID: "import-day-counts",
				ContentFunc: func() string {
					r := row()
					return importCountsText(cx, r.photos, r.videos)
				},
				Style:     core.Style{FontSize: 13},
				StyleFunc: func() core.Style { return core.Style{Color: colors.Muted()} },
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
// a clip's play mark and length, and its file name under it.
func (w *importWindow) tile(cx *core.Scope, index func() int) core.Node {
	colors := ui.ColorsOf(cx)
	item := func() importer.Item {
		items := w.items.Get()
		if i := index(); i >= 0 && i < len(items) {
			return items[i]
		}
		return importer.Item{}
	}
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
	return core.View{
		TestID:    "import-tile",
		LabelFunc: func() string { return validUTF8(item().Name) },
		StyleFunc: func() core.Style {
			return core.Style{Width: core.Pt(side()), Gap: 4, AlignItems: core.AlignCenter}
		},
		Children: []core.Node{
			core.View{
				StyleFunc: func() core.Style {
					s := side()
					return core.Style{
						Width:          core.Pt(s),
						Height:         core.Pt(s),
						CornerRadius:   7,
						BorderCurve:    core.BorderCurveContinuous,
						Background:     ui.Alpha(colors.Text(), 0.04),
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
						Position:       core.Relative,
					}
				},
				Children: []core.Node{
					core.Show{
						When: func() bool { return importThumbPath(item()) != "" },
						Then: func(cx *core.Scope) core.Node { return w.tileImage(cx, item) },
						Else: func(cx *core.Scope) core.Node {
							return ui.Icon(icons.Film, 28, func() core.Color { return ui.Alpha(colors.Text(), 0.35) })
						},
					},
					core.Show{When: isVideo, Then: importPlayMark},
					core.Show{
						When: func() bool { return badge() != "" },
						Then: func(cx *core.Scope) core.Node {
							return core.Text{
								TestID:      "import-tile-badge",
								ContentFunc: badge,
								Style: core.Style{
									Position:      core.Absolute,
									Bottom:        core.Pt(5),
									Right:         core.Pt(6),
									FontSize:      10,
									FontWeight:    core.FontWeightSemibold,
									LetterSpacing: 0.2,
									FontVariant:   core.FontTabularNums,
									Color:         core.RGBA(0xe8e8ec, 1),
									Background:    core.RGBA(0x000000, 0.55),
									CornerRadius:  4,
									Padding:       core.Edges{Top: 1, Right: 4, Bottom: 1, Left: 4},
								},
							}
						},
					},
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
func (w *importWindow) tileImage(cx *core.Scope, item func() importer.Item) core.Node {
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
	}
}

// importPlayMark is the play mark over a clip's tile.
func importPlayMark(*core.Scope) core.Node {
	return core.View{
		Style: core.Style{
			Position:       core.Absolute,
			Width:          core.Pt(30),
			Height:         core.Pt(30),
			CornerRadius:   15,
			Background:     core.RGBA(0x000000, 0.55),
			BorderWidth:    1.5,
			BorderColor:    core.RGBA(0xffffff, 0.85),
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
		},
		Children: []core.Node{core.Icon{
			SVG:   icons.Play(),
			Style: core.Style{Width: core.Pt(12), Height: core.Pt(12), Color: core.RGBA(0xffffff, 1), Margin: core.Edges{Left: 2}},
		}},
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
