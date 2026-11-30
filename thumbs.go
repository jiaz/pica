package main

import (
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/locales"
)

const (
	// stripThumb is a filmstrip thumbnail's side, stripPad the room
	// around the strip's thumbnails.
	stripThumb = 56
	stripPad   = 8
	// gridThumb is a grid cell's side at the least; cells grow to fill
	// the row.
	gridThumb = 168
	gridGap   = 6
	// stripAnimateMinGap and stripAnimateMaxStep gate animated filmstrip
	// centering: deliberate single steps ease smoothly, while holding an
	// arrow key or jumping far snaps directly so the list's scroll offset
	// never outruns the visual animation and recycles trailing visible cells.
	stripAnimateMinGap  = 180 * time.Millisecond
	stripAnimateMaxStep = 4
)

func shouldAnimateStripScroll(sameFolder bool, dt time.Duration, delta int) bool {
	if !sameFolder || dt < stripAnimateMinGap {
		return false
	}
	if delta < 0 {
		delta = -delta
	}
	return delta <= stripAnimateMaxStep
}

// thumbnail is the picture of the folder's photo at index, cropped to a
// square of side points, using a fast disk-cached thumbnail when available
// and cancelling queued work when the cell recycles or unmounts.
func (v *viewer) thumbnail(cx *core.Scope, index func() int, side func() core.Points, kind sourceKind) core.Node {
	if kind == sourceGrid {
		return v.gridThumbnail(cx, index, side)
	}
	path := func() string {
		f := v.folder.Get()
		if f == nil || index() >= f.Len() {
			return ""
		}
		return f.Path(index())
	}
	var watched sourceKey
	cx.Cleanup(func() {
		if watched.path != "" {
			v.src.unwatch(watched)
			watched = sourceKey{}
		}
	})
	return core.Image{
		SourceFunc: func() core.ImageSource {
			p := path()
			next := sourceKey{path: p, kind: kind}
			if next != watched {
				if watched.path != "" {
					v.src.unwatch(watched)
				}
				watched = next
				if next.path != "" {
					v.src.watch(next)
				}
			}
			src, _ := v.src.of(p, kind)
			return src
		},
		ResizeMode:   core.Cover,
		FadeDuration: time.Nanosecond, // instant on scroll/recycle, no blank fade-in lag
		LabelFunc:    func() string { return validUTF8(filepath.Base(path())) },
		StyleFunc: func() core.Style {
			return core.Style{Width: core.Pt(side()), Height: core.Pt(side()), CornerRadius: 4,
				Background: ui.ColorsOf(v.cx).Surface()}
		},
	}
}

// gridThumbnail renders a grid cell with zero-flash progressive sharpening:
// when a fast 160px preview arrives first, the base image keeps showing it
// steadily while the crisp 512px image decodes hidden in an overlay and
// switches visible in one frame once loaded. When 512px arrives directly
// (disk cache hit, MPF preview, or RAW), only the base image is ever used.
func (v *viewer) gridThumbnail(cx *core.Scope, index func() int, side func() core.Points) core.Node {
	path := func() string {
		f := v.folder.Get()
		if f == nil || index() >= f.Len() {
			return ""
		}
		return f.Path(index())
	}
	var watched sourceKey
	var lockedPath string
	var lockedPreview core.ImageSource
	sharpPath := core.NewSignal(cx, "")
	cx.Cleanup(func() {
		if watched.path != "" {
			v.src.unwatch(watched)
			watched = sourceKey{}
		}
	})
	syncWatch := func(p string) {
		next := sourceKey{path: p, kind: sourceGrid}
		if next != watched {
			if watched.path != "" {
				v.src.unwatch(watched)
			}
			watched = next
			if next.path != "" {
				v.src.watch(next)
			}
		}
		if p != lockedPath {
			lockedPath = p
			lockedPreview = core.ImageSource{}
		}
	}
	return core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Width:        core.Pt(side()),
				Height:       core.Pt(side()),
				CornerRadius: 4,
				Overflow:     core.Hidden,
				Background:   ui.ColorsOf(v.cx).Surface(),
			}
		},
		Children: []core.Node{
			core.Image{
				SourceFunc: func() core.ImageSource {
					p := path()
					syncWatch(p)
					preview, final := v.src.gridSources(p)
					if !lockedPreview.Empty() {
						// Keep the base layer locked to the preview so NSGo
						// never clears the cell to blank while 512px decodes.
						return lockedPreview
					}
					if !final.Empty() {
						return final
					}
					if !preview.Empty() {
						lockedPreview = preview
						return preview
					}
					return core.ImageSource{}
				},
				ResizeMode:   core.Cover,
				FadeDuration: 150 * time.Millisecond,
				LabelFunc:    func() string { return validUTF8(filepath.Base(path())) },
				StyleFunc: func() core.Style {
					return core.Style{Width: core.Pt(side()), Height: core.Pt(side())}
				},
			},
			core.Image{
				ElementsHidden: true,
				SourceFunc: func() core.ImageSource {
					p := path()
					syncWatch(p)
					_, final := v.src.gridSources(p)
					if lockedPreview.Empty() || final.Empty() {
						return core.ImageSource{}
					}
					return final
				},
				ResizeMode:   core.Cover,
				FadeDuration: time.Nanosecond,
				OnLoad: func(core.Size) {
					if p := path(); p != "" {
						sharpPath.Set(p)
					}
				},
				StyleFunc: func() core.Style {
					p := path()
					op := core.Alpha(0)
					if p != "" && sharpPath.Get() == p && !lockedPreview.Empty() {
						op = core.Alpha(1)
					}
					return core.Style{
						Position: core.Absolute,
						Top:      core.Pt(0),
						Left:     core.Pt(0),
						Width:    core.Pt(side()),
						Height:   core.Pt(side()),
						Opacity:  op,
					}
				},
			},
		},
	}
}

// selectedRing outlines the cell of the current photo in the accent.
func (v *viewer) selectedRing(index func() int) core.Style {
	s := core.Style{Padding: core.All(2), CornerRadius: 6, BorderWidth: 2, BorderColor: core.Transparent}
	if index() == v.index.Get() {
		s.BorderColor = v.cx.Palette().Accent
	}
	return s
}

// toggleStrip shows or hides the filmstrip, kept between runs.
func (v *viewer) toggleStrip() { _ = v.stripShown.Set(!v.stripShown.Get()) }

// strip is the filmstrip: the folder's photos in a row under the photo,
// the current one outlined and kept in view.
func (v *viewer) strip(cx *core.Scope) core.Node {
	list := &core.Ref{}
	var lastScroll time.Time
	var lastFolder *folder.Folder
	var lastIndex int
	cx.Effect(func() {
		i := v.index.Get()
		f := v.folder.Get()
		now := time.Now()
		animated := false
		if !lastScroll.IsZero() {
			animated = shouldAnimateStripScroll(f == lastFolder, now.Sub(lastScroll), i-lastIndex)
		}
		lastFolder = f
		lastIndex = i
		lastScroll = now
		list.ScrollToIndexAt(i, 0.5, 0, animated)
	})
	return core.View{
		TestID: "filmstrip",
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			return core.Style{Height: core.Pt(stripThumb + 2*stripPad + 8), FlexShrink: 0, Background: c.Surface(),
				Borders: core.Edges{Top: 1}, BorderColor: c.Border()}
		},
		Children: []core.Node{core.List{
			Ref:           list,
			Horizontal:    true,
			Count:         v.photoCount,
			Key:           v.photoKey,
			EstimatedSize: stripThumb + 8,
			Gap:           2,
			Style:         core.Style{FlexGrow: 1, Padding: core.Edges{Left: stripPad, Right: stripPad, Top: stripPad, Bottom: stripPad}},
			Row: func(cx *core.Scope, r core.ListRow) core.Node {
				return core.View{
					Role:      core.RoleButton,
					OnPress:   func(core.PressEvent) { v.goTo(r.Index()) },
					StyleFunc: func() core.Style { return v.selectedRing(r.Index) },
					Children:  []core.Node{v.thumbnail(cx, r.Index, func() core.Points { return stripThumb }, sourceStrip)},
				}
			},
		}},
	}
}

// photoCount is the number of photos in the folder.
func (v *viewer) photoCount() int {
	if f := v.folder.Get(); f != nil {
		return f.Len()
	}
	return 0
}

// photoKey names row i by its full path, so cells stay uniquely keyed across
// folder switches and when rows come and go around them.
func (v *viewer) photoKey(i int) any {
	if f := v.folder.Get(); f != nil && i < f.Len() {
		return f.Path(i)
	}
	return i
}

// toggleGrid shows the folder as a grid, or the photo again.
func (v *viewer) toggleGrid() {
	if v.folder.GetUntracked() == nil {
		return
	}
	if v.gridShown.GetUntracked() {
		v.closeGrid()
		return
	}
	v.gridShown.Set(true)
}

// gridListKey rebuilds the grid's List when column count, active directory,
// or debug cache generation changes.
type gridListKey struct {
	cols     int
	dir      string
	cacheGen uint64
}

// columns is how many cells of at least gridThumb fit across width.
func columns(width float64) int {
	return max(1, int((width-gridGap)/(gridThumb+gridGap)))
}

// grid is the folder as a grid of thumbnails over the photo, which stays
// decoded under it. Arrows move the selection, which is the current photo:
// left and right through the folder as with the photo, up and down by a
// row. Return, Escape or a double-click shows the photo.
func (v *viewer) grid(cx *core.Scope) core.Node {
	list := &core.Ref{}
	window := core.NewSignal(cx, 0.0)
	cols := core.NewMemo(cx, func() int { return columns(window.Get()) })
	// A cell's thumbnail fills its share of the row, inside its ring.
	side := core.NewMemo(cx, func() core.Points {
		return core.Points((window.Get()-gridGap)/float64(cols.Get()) - gridGap - 8)
	})
	cx.Effect(func() {
		v.folder.Get()
		list.ScrollToIndexAt(v.index.Get(), 0.5, 0, false)
	})
	move := func(d func(cols int) int) func() {
		return func() { v.goTo(v.index.GetUntracked() + d(cols.Get())) }
	}
	for key, fn := range map[string]func(){
		"up":    move(func(c int) int { return -c }),
		"down":  move(func(c int) int { return c }),
		"enter": v.toggleGrid,
		"escape": func() {
			if v.closeMenus() {
				return
			}
			v.toggleGrid()
		},
	} {
		cx.OnKeyWith(key, core.KeyOptions{Repeat: true}, fn)
	}
	return core.View{
		TestID:   "grid",
		Label:    locales.GridLabel(cx),
		OnLayout: func(b core.Bounds) { window.Set(float64(b.Size.Width)) },
		StyleFunc: func() core.Style {
			return core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0),
				Background: ui.ColorsOf(cx).Background()}
		},
		Children: []core.Node{
			// Rebuild the list when the column count or active folder changes
			// so switching folders starts cleanly at scroll offset 0 and runs
			// cleanup on every cell of the previous folder.
			core.Each(
				func() []gridListKey {
					dir := ""
					if f := v.folder.Get(); f != nil {
						dir = f.Dir
					}
					return []gridListKey{{cols: cols.Get(), dir: dir, cacheGen: v.cacheGen.Get()}}
				},
				func(k gridListKey) gridListKey { return k },
				func(cx *core.Scope, k func() gridListKey, _ func() int) core.Node {
					return core.List{
						Ref:                list,
						NumColumns:         k().cols,
						Count:              v.photoCount,
						Key:                v.photoKey,
						EstimatedSize:      side.GetUntracked() + 8 + gridGap,
						Gap:                gridGap,
						ColumnGap:          gridGap,
						InitialScrollIndex: v.index.GetUntracked(),
						StyleFunc: func() core.Style {
							top := core.Points(64)
							if v.usesWindowsTitleBar(cx) {
								top = gridGap
							}
							return core.Style{FlexGrow: 1, FlexShrink: 1, Padding: core.Edges{Top: top, Right: gridGap, Bottom: gridGap, Left: gridGap}}
						},
						Row: func(cx *core.Scope, r core.ListRow) core.Node {
							return core.View{
								Role: core.RoleButton,
								OnPress: func(e core.PressEvent) {
									v.goTo(r.Index())
									if e.Clicks >= 2 {
										v.closeGrid()
									}
								},
								StyleFunc: func() core.Style { return v.selectedRing(r.Index) },
								Children:  []core.Node{v.thumbnail(cx, r.Index, side.Get, sourceGrid)},
							}
						},
					}
				}),
		},
	}
}
