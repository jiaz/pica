package main

import (
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/locales"
)

const (
	// stripThumb is a filmstrip thumbnail's side, stripPad the room
	// around the strip's thumbnails.
	stripThumb = 56
	stripPad   = 8
	// stripHeight is the filmstrip's height: a thumbnail, its padding and
	// its selection ring.
	stripHeight = stripThumb + 2*stripPad + 8
	// gridThumb is a grid cell's side at the least; cells grow to fill
	// the row. gridRing is the total vertical/horizontal chrome added by
	// selectedRing (2pt padding + 2pt border on each side).
	gridThumb = 168
	gridGap   = 6
	gridRing  = 8
	// stripAnimateMinGap and stripAnimateMaxStep gate animated filmstrip
	// centering: deliberate single steps ease smoothly, while holding an
	// arrow key or jumping far snaps directly so the list's scroll offset
	// never outruns the visual animation and recycles trailing visible cells.
	stripAnimateMinGap  = 180 * time.Millisecond
	stripAnimateMaxStep = 4
	// gridAnimateMinGap and gridAnimateMaxRowStep gate animated minimal
	// grid scrolling on keyboard navigation.
	gridAnimateMinGap     = 180 * time.Millisecond
	gridAnimateMaxRowStep = 2
	// gridResizeSettleDelay is how long window width changes must pause before
	// remounting the grid's List at a new column count. While actively resizing,
	// cells remain in the mounted List and scale smoothly across the row; once
	// resizing settles, the List transitions to the final column count.
	gridResizeSettleDelay = 100 * time.Millisecond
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

func shouldAnimateGridScroll(sameFolder bool, dt time.Duration, rowDelta int) bool {
	if !sameFolder || dt < gridAnimateMinGap {
		return false
	}
	if rowDelta < 0 {
		rowDelta = -rowDelta
	}
	return rowDelta <= gridAnimateMaxRowStep
}

// gridVerticalTarget returns the destination index for an up (-1) or down (+1)
// row step in a grid of cols columns and count photos. Stepping up from the
// first row or down from the last row returns ok=false so the selection does
// not slide horizontally to the start or end of that row.
func gridVerticalTarget(cur, cols, count, rowDelta int) (int, bool) {
	if cols <= 0 || count <= 0 || cur < 0 || cur >= count {
		return cur, false
	}
	row := cur / cols
	lastRow := (count - 1) / cols
	switch {
	case rowDelta < 0:
		if row == 0 {
			return cur, false
		}
		return max(cur+rowDelta*cols, 0), true
	case rowDelta > 0:
		if row >= lastRow {
			return cur, false
		}
		return min(cur+rowDelta*cols, count-1), true
	default:
		return cur, false
	}
}

func absPoints(p core.Points) core.Points {
	if p < 0 {
		return -p
	}
	return p
}

// gridScrollState remembers where the grid was scrolled for a folder so
// returning from single-photo mode or resizing columns restores the view
// without jumping unnecessarily.
type gridScrollState struct {
	dir      string
	cols     int
	offset   core.Points
	topIndex int
	index    int
	valid    bool
}

// gridMetrics computes row and scroll bounds for the grid's uniform-row List.
type gridMetrics struct {
	cols      int
	count     int
	rowHeight core.Points
	gap       core.Points
	padTop    core.Points
	padBottom core.Points
	viewport  core.Points
}

func (m gridMetrics) rows() int {
	if m.cols <= 0 || m.count <= 0 {
		return 0
	}
	return (m.count + m.cols - 1) / m.cols
}

func (m gridMetrics) contentHeight() core.Points {
	r := m.rows()
	if r == 0 {
		return m.padTop + m.padBottom
	}
	return m.padTop + core.Points(r)*m.rowHeight + core.Points(r-1)*m.gap + m.padBottom
}

func (m gridMetrics) maxScroll() core.Points {
	return max(m.contentHeight()-m.viewport, 0)
}

func (m gridMetrics) clamp(y core.Points) core.Points {
	return min(max(y, 0), m.maxScroll())
}

func (m gridMetrics) rowBounds(index int) (top, bottom core.Points) {
	if m.cols <= 0 || m.count <= 0 {
		return m.padTop, m.padTop
	}
	idx := min(max(index, 0), m.count-1)
	row := idx / m.cols
	top = m.padTop + core.Points(row)*(m.rowHeight+m.gap)
	return top, top + m.rowHeight
}

// topIndex returns the first photo index in the row aligned with the top safe edge.
func (m gridMetrics) topIndex(scrollY core.Points) int {
	if m.cols <= 0 || m.count <= 0 {
		return 0
	}
	stride := m.rowHeight + m.gap
	if stride <= 0 {
		return 0
	}
	row := int(max(scrollY, 0) / stride)
	return min(row*m.cols, m.count-1)
}

// topIndexFromListPosition converts a List's live viewport-start position into
// the first photo index of the row aligned with the grid's top safe edge
// (scrollY + padTop). Using ListPosition avoids cumulative drift when rows
// above the viewport still hold pre-resize measured heights during live drag.
func (m gridMetrics) topIndexFromListPosition(pos core.ListPosition) int {
	if m.cols <= 0 || m.count <= 0 {
		return 0
	}
	baseRow := min(max(pos.Index, 0), m.count-1) / m.cols
	stride := m.rowHeight + m.gap
	if stride <= 0 {
		return min(baseRow*m.cols, m.count-1)
	}
	extraRows := int(max(pos.Offset+m.padTop, 0) / stride)
	return min((baseRow+extraRows)*m.cols, m.count-1)
}

// offsetForTopIndex maps a previously visible top photo index into this layout.
func (m gridMetrics) offsetForTopIndex(idx int) core.Points {
	if m.cols <= 0 || m.count <= 0 {
		return 0
	}
	clamped := min(max(idx, 0), m.count-1)
	row := clamped / m.cols
	return m.clamp(core.Points(row) * (m.rowHeight + m.gap))
}

// initialOffset picks the starting scroll offset for a folder with no saved
// grid scroll position: stay at the top when the selected photo fits there,
// otherwise center its row in the safe viewport.
func (m gridMetrics) initialOffset(index int) core.Points {
	if m.viewport <= 0 || m.rowHeight <= 0 || m.cols <= 0 || m.count <= 0 {
		return 0
	}
	top, bottom := m.rowBounds(index)
	if top >= m.padTop && bottom <= m.viewport-m.padBottom {
		return 0
	}
	usable := max(m.viewport-m.padTop-m.padBottom, m.rowHeight)
	return m.clamp(top - m.padTop - (usable-m.rowHeight)/2)
}

// revealOffset returns the minimal scroll offset that keeps index's row fully
// inside the safe viewport [cur+padTop, cur+viewport-padBottom], reporting
// whether scrolling is needed.
func (m gridMetrics) revealOffset(currentY core.Points, index int) (target core.Points, scroll bool) {
	if m.viewport <= 0 || m.rowHeight <= 0 || m.cols <= 0 || m.count <= 0 {
		return currentY, false
	}
	cur := m.clamp(currentY)
	top, bottom := m.rowBounds(index)
	visTop := cur + m.padTop
	visBottom := cur + m.viewport - m.padBottom
	if visBottom < visTop+m.rowHeight {
		target := m.clamp(top - max((m.viewport-m.rowHeight)/2, 0))
		return target, absPoints(target-cur) > 0.5
	}
	if top < visTop {
		target := m.clamp(top - m.padTop)
		return target, absPoints(target-cur) > 0.5
	}
	if bottom > visBottom {
		target := m.clamp(bottom + m.padBottom - m.viewport)
		return target, absPoints(target-cur) > 0.5
	}
	return cur, false
}

// visibleRange returns the inclusive photo index range whose rows overlap the
// visible viewport [scrollY, scrollY+viewport).
func (m gridMetrics) visibleRange(scrollY core.Points) (first, last int, ok bool) {
	if m.cols <= 0 || m.count <= 0 || m.viewport <= 0 {
		return 0, 0, false
	}
	stride := m.rowHeight + m.gap
	if stride <= 0 {
		return 0, 0, false
	}
	totalRows := m.rows()
	viewTop := scrollY
	viewBottom := scrollY + m.viewport
	firstRow, lastRow := -1, -1
	for r := range totalRows {
		rowTop := m.padTop + core.Points(r)*stride
		rowBottom := rowTop + m.rowHeight
		if rowBottom <= viewTop {
			continue
		}
		if rowTop >= viewBottom {
			break
		}
		if firstRow < 0 {
			firstRow = r
		}
		lastRow = r
	}
	if firstRow < 0 {
		return 0, 0, false
	}
	return firstRow * m.cols, min((lastRow+1)*m.cols-1, m.count-1), true
}

func gridVisiblePathsFor(f *folder.Folder, m gridMetrics, scrollY core.Points) []string {
	if f == nil || f.Len() == 0 {
		return nil
	}
	first, last, ok := m.visibleRange(scrollY)
	if !ok {
		return nil
	}
	last = min(last, f.Len()-1)
	paths := make([]string, 0, last-first+1)
	for i := first; i <= last; i++ {
		paths = append(paths, f.Path(i))
	}
	return paths
}

// thumbnail is the picture of the folder's photo at index, cropped to a
// square of side points, using a fast disk-cached thumbnail when available
// and cancelling queued work when the cell recycles or unmounts.
func (v *viewer) thumbnail(cx *core.Scope, index func() int, side func() core.Points, kind sourceKind) core.Node {
	path := func() string {
		f := v.folder.Get()
		if f == nil || index() >= f.Len() {
			return ""
		}
		return f.Path(index())
	}
	clip := func() bool { return isClip(path()) }
	badge := func() string { return v.src.clipBadge(path(), kind) }
	if kind == sourceGrid {
		return core.Group{v.gridThumbnail(cx, index), clipMarks(cx, clip, badge, false)}
	}
	return core.Group{v.stripThumbnail(cx, path, side, kind), clipMarks(cx, clip, badge, true)}
}

// clipMarks is what shows over a clip's cell, on its first frame or, when
// it has none, on the cell's empty surface: the Import window's play mark,
// and its length (its size when it has none) in the corner. small is a
// filmstrip cell's, too small for both: its play mark sits in the badge,
// beside the length (stripClipBadge).
func clipMarks(cx *core.Scope, clip func() bool, badge func() string, small bool) core.Node {
	if small {
		return core.Show{When: clip, Then: func(cx *core.Scope) core.Node { return stripClipBadge(badge) }}
	}
	mark, font, inset := core.Points(30), core.Points(10), core.Points(5)
	return core.Show{When: clip, Then: func(cx *core.Scope) core.Node {
		return core.View{
			TestID: "clip-tile",
			Style: core.Style{Position: core.Absolute, Top: core.Pt(2), Right: core.Pt(2), Bottom: core.Pt(2), Left: core.Pt(2),
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, PointerEvents: core.PointerEventsNone},
			Children: []core.Node{
				playMark(mark),
				core.Show{
					When: func() bool { return badge() != "" },
					Then: func(cx *core.Scope) core.Node {
						return core.Text{
							TestID:      "clip-tile-badge",
							ContentFunc: badge,
							MaxLines:    1,
							Style:       clipBadgeStyle(font, inset),
						}
					},
				},
			},
		}
	}}
}

// stripClipBadge is a filmstrip clip cell's one mark: a small play glyph and
// the clip's length (its size when it has none, the glyph alone until its
// thumbnail is read) in a badge in the bottom right corner, leaving the
// frame clear.
func stripClipBadge(badge func() string) core.Node {
	ink := core.RGBA(0xe8e8ec, 1)
	// The glyph's own box has room on its left, so the pill's is narrower there.
	pill := core.Style{Position: core.Absolute, Bottom: core.Pt(3), Right: core.Pt(4), Direction: core.Row,
		AlignItems: core.AlignCenter, Gap: 1, Background: core.RGBA(0x000000, 0.55), CornerRadius: 4,
		Padding: core.Edges{Top: 1, Right: 4, Bottom: 1, Left: 1}}
	return core.View{
		TestID: "clip-tile",
		Style: core.Style{Position: core.Absolute, Top: core.Pt(2), Right: core.Pt(2), Bottom: core.Pt(2), Left: core.Pt(2),
			PointerEvents: core.PointerEventsNone},
		Children: []core.Node{core.View{
			Style: pill,
			Children: []core.Node{
				core.Icon{SVG: icons.Play(), Style: core.Style{Width: core.Pt(9), Height: core.Pt(9), Color: ink}},
				core.Show{
					When: func() bool { return badge() != "" },
					Then: func(cx *core.Scope) core.Node {
						return core.Text{
							TestID:      "clip-tile-badge",
							ContentFunc: badge,
							MaxLines:    1,
							Style: core.Style{FontSize: 8.5, FontWeight: core.FontWeightSemibold, LetterSpacing: 0.2,
								FontVariant: core.FontTabularNums, Color: ink},
						}
					},
				},
			},
		}},
	}
}

// stripThumbnail is a filmstrip cell's picture.
func (v *viewer) stripThumbnail(cx *core.Scope, path func() string, side func() core.Points, kind sourceKind) core.Node {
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
					if onThumbEnter != nil {
						onThumbEnter(kind, next.path)
					}
				}
			}
			src, _ := v.src.of(p, kind)
			return src
		},
		ResizeMode:   core.Cover,
		FadeDuration: time.Nanosecond, // instant on scroll/recycle, no blank fade-in lag
		OnLoad: func(core.Size) {
			if onThumbLoad != nil {
				if p := path(); p != "" {
					onThumbLoad(kind, p, true)
				}
			}
		},
		LabelFunc: func() string { return validUTF8(filepath.Base(path())) },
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
//
// Sizing uses Width: 100% + AspectRatio: 1 so every cell adapts smoothly to
// core.List's column width during live window resize in a single layout pass
// with zero per-cell reactive StyleFunc updates.
func (v *viewer) gridThumbnail(cx *core.Scope, index func() int) core.Node {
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
	hasOverlay := core.NewSignal(cx, false)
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
				if onThumbEnter != nil {
					onThumbEnter(sourceGrid, next.path)
				}
			}
		}
		if p != lockedPath {
			lockedPath = p
			lockedPreview = core.ImageSource{}
			hasOverlay.Set(false)
		}
	}
	return core.Group{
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
					hasOverlay.Set(true)
					return preview
				}
				return core.ImageSource{}
			},
			ResizeMode:   core.Cover,
			FadeDuration: 150 * time.Millisecond,
			OnLoad: func(core.Size) {
				if onThumbLoad != nil {
					if p := path(); p != "" {
						onThumbLoad(sourceGrid, p, lockedPreview.Empty())
					}
				}
			},
			LabelFunc: func() string { return validUTF8(filepath.Base(path())) },
			StyleFunc: func() core.Style {
				return core.Style{
					Width:        core.Pct(100),
					AspectRatio:  1,
					CornerRadius: 4,
					Background:   ui.ColorsOf(v.cx).Surface(),
				}
			},
		},
		// Only mount the sharpening overlay when a fast 160px preview arrived
		// first; warm cache hits, MPF previews, and RAWs render directly in
		// the base image without paying for extra native views per cell.
		core.Show{
			When: hasOverlay.Get,
			Then: func(*core.Scope) core.Node {
				return core.Image{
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
							if onThumbLoad != nil {
								onThumbLoad(sourceGrid, p, true)
							}
						}
					},
					StyleFunc: func() core.Style {
						p := path()
						op := core.Alpha(0)
						if p != "" && sharpPath.Get() == p && !lockedPreview.Empty() {
							op = core.Alpha(1)
						}
						return core.Style{
							Position:     core.Absolute,
							Top:          core.Pt(2),
							Right:        core.Pt(2),
							Bottom:       core.Pt(2),
							Left:         core.Pt(2),
							CornerRadius: 4,
							Opacity:      op,
						}
					},
				}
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
func (v *viewer) toggleStrip() { _ = v.stripShown.Set(!core.Untracked(v.cx, v.stripShown.Get)) }

// strip is the filmstrip: the folder's photos in a row under the photo,
// the current one outlined and kept in view.
func (v *viewer) strip(cx *core.Scope) core.Node {
	list := &core.Ref{}
	if onListRef != nil {
		onListRef(sourceStrip, list)
	}
	var lastScroll time.Time
	var lastFolder *folder.Folder
	var lastIndex int
	cx.Effect(func() {
		i := v.index.Get()
		f := v.folder.Get()
		if v.stripPanel.hidden.Get() {
			// Closed, it scrolls nothing, which would build cells and load
			// their thumbnails for no one; it jumps to the photo as it shows.
			lastScroll = time.Time{}
			return
		}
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
			return core.Style{Height: core.Pt(stripHeight), FlexShrink: core.NoShrink, Background: c.Surface(),
				Borders: core.Edges{Top: 1}, BorderColor: c.Border()}
		},
		Children: []core.Node{core.List{
			TestID:        "filmstrip-list",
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

func (v *viewer) photoCountUntracked() int {
	if f := v.folder.GetUntracked(); f != nil {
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

// gridMounted says whether the grid is built: while it shows, and after that,
// hidden, while the folder it showed stays open. Showing it again then shows
// the views it has, which the window server draws far sooner than views made
// anew. Opening another folder takes it down, so a hidden grid never builds a
// folder's cells.
func (v *viewer) gridMounted() bool {
	f := v.folder.Get()
	return f != nil && (v.gridShown.Get() || f.Dir == v.gridKept.Get())
}

// keepGrid keeps the folder the grid shows in gridKept, and forgets it once
// another folder opens.
func (v *viewer) keepGrid() {
	f := v.folder.Get()
	switch {
	case f == nil:
		v.gridKept.Set("")
	case v.gridShown.Get():
		v.gridKept.Set(f.Dir)
	case f.Dir != v.gridKept.GetUntracked():
		v.gridKept.Set("")
	}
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

// gridCellSide returns the thumbnail square side inside a cell ring for a grid
// of width points split into cols columns.
func gridCellSide(width float64, cols int) core.Points {
	if cols <= 0 {
		return gridThumb
	}
	return max(core.Points((width-gridGap)/float64(cols)-gridGap-gridRing), 1)
}

// grid is the folder as a grid of thumbnails over the photo, which stays
// decoded under it. Arrows move the selection, which is the current photo:
// left and right through the folder as with the photo, up and down by a
// row, scrolling minimally only when the selection would leave the viewport.
// Clicking a thumbnail selects it in place without scrolling; Return, Escape
// or a double-click shows the photo, and returning to the grid restores its
// scroll position.
func (v *viewer) grid(cx *core.Scope) core.Node {
	list := &core.Ref{}
	if onListRef != nil {
		onListRef(sourceGrid, list)
	}
	initialCols := 0
	if v.gridWidth > 0 && v.gridHeight > 0 {
		initialCols = columns(v.gridWidth)
	}
	// activeCols is the column count currently mounted in core.List. Because
	// core.List.NumColumns is static in NSGo, changing activeCols remounts the
	// list; during live window resize we keep activeCols stable while cells
	// adapt their square size in place, then transition once width settles.
	activeCols := core.NewSignal(cx, initialCols)
	gridTopPad := func() core.Points {
		if core.Untracked(cx, func() bool { return v.usesWindowsTitleBar(cx) }) {
			return gridGap
		}
		return 64
	}
	metricsFor := func(c int) gridMetrics {
		s := gridCellSide(v.gridWidth, c)
		return gridMetrics{
			cols:      c,
			count:     v.photoCountUntracked(),
			rowHeight: s + gridRing,
			gap:       gridGap,
			padTop:    gridTopPad(),
			padBottom: gridGap,
			viewport:  core.Points(v.gridHeight),
		}
	}

	var listCols int
	var listDir string
	var listGen uint64
	var scrollY core.Points
	var animFrom core.Points
	var animating bool
	var skipReveal bool
	var pendingRevealOnLayout bool
	var initialized bool
	var hasLaidOut bool
	var lastDir string
	var lastIndex int
	var lastNav time.Time
	var resizeSettleStop func() bool

	cancelResizeSettle := func() {
		if resizeSettleStop != nil {
			resizeSettleStop()
			resizeSettleStop = nil
		}
	}
	cx.Cleanup(cancelResizeSettle)

	topIndexFor := func(m gridMetrics, y core.Points) int {
		if pos, ok := list.ListPosition(); ok && listCols == m.cols {
			// Guard against reading ListPosition before a newly mounted List
			// has applied its initial ContentOffset.
			if y <= 0.5 || pos.Index > 0 || pos.Offset > -m.padTop+0.5 {
				return m.topIndexFromListPosition(pos)
			}
		}
		return m.topIndex(y)
	}

	saveScrollState := func(cols int, dir string) {
		if cols <= 0 {
			return
		}
		curM := metricsFor(cols)
		v.gridScroll = gridScrollState{
			dir:      dir,
			cols:     cols,
			offset:   curM.clamp(scrollY),
			topIndex: topIndexFor(curM, scrollY),
			index:    v.index.GetUntracked(),
			valid:    true,
		}
	}

	cx.Effect(func() {
		f := v.folder.Get()
		idx := v.index.Get()
		dir := ""
		if f != nil {
			dir = f.Dir
		}
		if !initialized {
			initialized = true
			lastDir = dir
			lastIndex = idx
			return
		}
		if dir != lastDir {
			lastDir = dir
			lastIndex = idx
			skipReveal = false
			lastNav = time.Time{}
			return
		}
		if skipReveal || !v.gridShown.GetUntracked() {
			// While the grid is hidden it stays where it was; showing it
			// again reveals the photo then (below).
			skipReveal = false
			lastIndex = idx
			return
		}
		if idx == lastIndex {
			return
		}
		prevIndex := lastIndex
		lastIndex = idx
		now := time.Now()
		dt := now.Sub(lastNav)
		if lastNav.IsZero() {
			dt = gridAnimateMinGap
		}
		lastNav = now
		if listCols <= 0 {
			return
		}
		m := metricsFor(listCols)
		target, shouldScroll := m.revealOffset(scrollY, idx)
		if !shouldScroll {
			return
		}
		rowDelta := idx/m.cols - prevIndex/m.cols
		animated := shouldAnimateGridScroll(true, dt, rowDelta)
		animFrom = scrollY
		scrollY = target
		animating = animated
		list.ScrollTo(core.Point{Y: target}, animated)
	})
	// Hidden (VisibilityHidden), the grid keeps its cells, its list's scroll
	// offset and the size it last showed at, so resizing the window or
	// toggling a panel meanwhile lays none of it out, and showing it again
	// draws what is there. Shown at another size, it takes that size and its
	// column count at once, as a grid built anew would; shown, it scrolls
	// back to where it was, revealing the photo if another one was chosen
	// meanwhile.
	shown := core.Untracked(cx, v.gridShown.Get)
	hiddenIndex := 0
	cx.Effect(func() {
		now := v.gridShown.Get()
		if now == shown {
			return
		}
		shown = now
		if !now {
			hiddenIndex = v.index.GetUntracked()
			animating = false
			return
		}
		if w, h := v.gridAreaW, v.gridAreaH; w > 0 && h > 0 && (w != v.gridWidth || h != v.gridHeight) {
			v.gridWidth, v.gridHeight = w, h
			cancelResizeSettle()
			if c := columns(w); c != activeCols.GetUntracked() {
				activeCols.Set(c) // the list built for it scrolls where this one was
				return
			}
		}
		if listCols <= 0 {
			return
		}
		m := metricsFor(listCols)
		target := m.clamp(scrollY)
		if idx := v.index.GetUntracked(); idx != hiddenIndex {
			target, _ = m.revealOffset(target, idx)
		}
		scrollY = target
		list.ScrollTo(core.Point{Y: target}, false)
	})
	moveRow := func(rowDelta int) func() {
		return func() {
			c := activeCols.GetUntracked()
			if c <= 0 {
				c = columns(v.gridWidth)
			}
			if next, ok := gridVerticalTarget(v.index.GetUntracked(), c, v.photoCountUntracked(), rowDelta); ok {
				v.goTo(next)
			}
		}
	}
	// The grid's keys are bound while it shows and again each time it
	// shows, after the stage's, so they win over the stage's as they did
	// when each showing built the grid anew; hidden, it leaves them to the
	// stage.
	gridKeys := core.Show{When: v.gridShown.Get, Then: func(cx *core.Scope) core.Node {
		for key, fn := range map[string]func(){
			"up":    moveRow(-1),
			"down":  moveRow(1),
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
		return nil
	}}
	return core.View{
		TestID: "grid",
		Label:  locales.GridLabel(cx),
		OnLayout: func(b core.Bounds) {
			w, h := float64(b.Size.Width), float64(b.Size.Height)
			if w <= 0 || h <= 0 {
				return
			}
			prevW, prevH := v.gridWidth, v.gridHeight
			v.gridWidth, v.gridHeight = w, h

			targetCols := columns(w)
			curCols := activeCols.GetUntracked()
			if !hasLaidOut {
				hasLaidOut = true
				if curCols != targetCols {
					cancelResizeSettle()
					activeCols.Set(targetCols)
				}
			} else if w != prevW {
				if targetCols == curCols {
					cancelResizeSettle()
				} else {
					cancelResizeSettle()
					resizeSettleStop = cx.AfterFunc(gridResizeSettleDelay, func() {
						resizeSettleStop = nil
						if next := columns(v.gridWidth); next != activeCols.GetUntracked() {
							activeCols.Set(next)
						}
					})
				}
			}

			if pendingRevealOnLayout && h != prevH && listCols > 0 && activeCols.GetUntracked() == listCols {
				pendingRevealOnLayout = false
				m := metricsFor(listCols)
				if target, ok := m.revealOffset(scrollY, v.index.GetUntracked()); ok {
					animating = false
					scrollY = target
					list.ScrollTo(core.Point{Y: target}, false)
				}
			}
		},
		StyleFunc: func() core.Style {
			st := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Background: ui.ColorsOf(cx).Background()}
			if !v.gridShown.Get() {
				st.Visibility = core.VisibilityHidden
				if v.gridWidth > 0 && v.gridHeight > 0 {
					st.Width, st.Height = core.Pt(core.Points(v.gridWidth)), core.Pt(core.Points(v.gridHeight))
					return st
				}
			}
			st.Right, st.Bottom = core.Pt(0), core.Pt(0)
			return st
		},
		Children: []core.Node{
			gridKeys,
			// Rebuild the list when the settled column count or active folder
			// changes so switching folders starts cleanly at scroll offset 0
			// and runs cleanup on every cell of the previous folder. Wait until
			// the grid has a layout size so the first mount uses the real column
			// count and initial scroll offset without a throwaway 1-column pass.
			core.Each(
				func() []gridListKey {
					c := activeCols.Get()
					if c <= 0 {
						return nil
					}
					dir := ""
					if f := v.folder.Get(); f != nil {
						dir = f.Dir
					}
					return []gridListKey{{cols: c, dir: dir, cacheGen: v.cacheGen.Get()}}
				},
				func(k gridListKey) gridListKey { return k },
				func(cx *core.Scope, k func() gridListKey, _ func() int) core.Node {
					key := core.Untracked(cx, k)
					// core.Each mounts the replacement key before disposing the
					// previous one; snapshot the still-live list's scroll state
					// here so column transitions (and cache refreshes) preserve
					// the current viewport anchor and selection.
					if listCols > 0 && listDir == key.dir {
						saveScrollState(listCols, listDir)
					}
					m := metricsFor(key.cols)
					curIdx := v.index.GetUntracked()
					startY := m.initialOffset(curIdx)
					needsRevealOnResize := true
					if v.gridScroll.valid && v.gridScroll.dir == key.dir {
						baseY := m.clamp(v.gridScroll.offset)
						if v.gridScroll.cols != key.cols {
							baseY = m.offsetForTopIndex(v.gridScroll.topIndex)
						}
						if curIdx != v.gridScroll.index {
							startY, _ = m.revealOffset(baseY, curIdx)
						} else {
							startY = baseY
							needsRevealOnResize = false
						}
					}
					listGen++
					myGen := listGen
					listCols = key.cols
					listDir = key.dir
					if onGridListMount != nil {
						onGridListMount(key.cols)
					}
					scrollY = startY
					if onGridScroll != nil {
						onGridScroll(scrollY)
					}
					animating = false
					pendingRevealOnLayout = needsRevealOnResize
					visGen := v.src.beginGridVisible(gridVisiblePathsFor(v.folder.GetUntracked(), m, startY))
					// A hidden grid shows no cells: its thumbnails wait behind
					// every other one, and its sharper ones until it shows.
					cx.Effect(func() {
						f := v.folder.Get()
						if f == nil || f.Dir != key.dir {
							return
						}
						var paths []string
						if v.gridShown.Get() {
							paths = gridVisiblePathsFor(f, metricsFor(key.cols), scrollY)
						}
						v.src.refreshGridVisible(visGen, paths)
					})
					cx.Cleanup(func() {
						v.src.clearGridVisible(visGen)
						// Only save scroll state on actual grid teardown; if a
						// newer key already replaced us, it already snapshotted
						// our scroll state before mounting.
						if myGen == listGen {
							saveScrollState(key.cols, key.dir)
							listCols = 0
							listDir = ""
						}
					})
					return core.List{
						TestID:        "grid-list",
						Ref:           list,
						NumColumns:    key.cols,
						Count:         v.photoCount,
						Key:           v.photoKey,
						EstimatedSize: m.rowHeight,
						Gap:           gridGap,
						ColumnGap:     gridGap,
						ContentOffset: core.Point{Y: startY},
						OnViewableItemsChange: func(vi core.ViewableItems) {
							if !v.gridShown.GetUntracked() {
								return
							}
							paths := make([]string, 0, len(vi.Viewable))
							for _, tok := range vi.Viewable {
								if p, ok := tok.Key.(string); ok && p != "" {
									paths = append(paths, p)
								}
							}
							v.src.setGridVisible(visGen, paths)
						},
						OnScroll: func(e core.ScrollEvent) {
							if e.Stale || !v.gridShown.GetUntracked() {
								return
							}
							prevY := scrollY
							if animating {
								lo, hi := min(animFrom, scrollY)-1, max(animFrom, scrollY)+1
								if absPoints(e.Offset.Y-scrollY) <= 1 || e.Offset.Y < lo || e.Offset.Y > hi {
									animating = false
									scrollY = e.Offset.Y
								}
							} else {
								scrollY = e.Offset.Y
							}
							if absPoints(scrollY-prevY) > 0.5 {
								v.src.noteGridScroll(visGen)
							}
							if onGridScroll != nil {
								onGridScroll(scrollY)
							}
						},
						OnScrollDragStart: func(e core.ScrollEvent) {
							animating = false
							scrollY = e.Offset.Y
							v.src.noteGridScroll(visGen)
						},
						OnScrollEnd: func(e core.ScrollEvent) {
							animating = false
							if !e.Stale && v.gridShown.GetUntracked() {
								scrollY = e.Offset.Y
							}
						},
						StyleFunc: func() core.Style {
							top := core.Points(64)
							if v.usesWindowsTitleBar(cx) {
								top = gridGap
							}
							return core.Style{FlexGrow: 1, Padding: core.Edges{Top: top, Right: gridGap, Bottom: gridGap, Left: gridGap}}
						},
						Row: func(cx *core.Scope, r core.ListRow) core.Node {
							return core.View{
								Role: core.RoleButton,
								OnPress: func(e core.PressEvent) {
									idx := r.Index()
									if idx != v.index.GetUntracked() {
										skipReveal = true
										v.goTo(idx)
									}
									if e.Clicks >= 2 {
										v.closeGrid()
									}
								},
								StyleFunc: func() core.Style { return v.selectedRing(r.Index) },
								Children:  []core.Node{v.thumbnail(cx, r.Index, nil, sourceGrid)},
							}
						},
					}
				}),
		},
	}
}
