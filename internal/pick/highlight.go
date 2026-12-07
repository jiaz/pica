package pick

import (
	"maps"
	"slices"
)

// Direction identifies an arrow-key move inside a grid.
type Direction uint8

const (
	DirLeft Direction = iota
	DirRight
	DirUp
	DirDown
)

// Highlight tracks single- and multi-item grid highlight over an ordered slice
// of comparable item IDs with a column count. It has no dependency on import
// types so Pica's main photo grid can reuse it directly. Its zero value is an
// empty highlight ready for use.
type Highlight[T comparable] struct {
	selected  map[T]bool
	anchor    T
	hasAnchor bool
	focus     T
	hasFocus  bool
}

// Clone returns an independent copy of h.
func (h Highlight[T]) Clone() Highlight[T] {
	out := h
	if len(h.selected) > 0 {
		out.selected = maps.Clone(h.selected)
	} else {
		out.selected = nil
	}
	return out
}

// Has reports whether id is highlighted.
func (h Highlight[T]) Has(id T) bool {
	return h.selected[id]
}

// Len returns the number of highlighted IDs.
func (h Highlight[T]) Len() int {
	return len(h.selected)
}

// Empty reports whether no IDs are highlighted.
func (h Highlight[T]) Empty() bool {
	return len(h.selected) == 0
}

// Anchor returns the range-selection anchor ID, if any.
func (h Highlight[T]) Anchor() (T, bool) {
	return h.anchor, h.hasAnchor
}

// Focus returns the most recently targeted ID, if any.
func (h Highlight[T]) Focus() (T, bool) {
	return h.focus, h.hasFocus
}

// Ordered returns the highlighted IDs in the order they appear in ids.
func (h Highlight[T]) Ordered(ids []T) []T {
	if len(h.selected) == 0 || len(ids) == 0 {
		return nil
	}
	out := make([]T, 0, min(len(h.selected), len(ids)))
	for _, id := range ids {
		if h.selected[id] {
			out = append(out, id)
		}
	}
	return out
}

// Clear removes all highlighted IDs and resets anchor and focus.
func (h *Highlight[T]) Clear() {
	var zero T
	h.selected = nil
	h.anchor = zero
	h.hasAnchor = false
	h.focus = zero
	h.hasFocus = false
}

// SelectAll highlights every ID in ids. If ids is empty, h is cleared.
func (h *Highlight[T]) SelectAll(ids []T) {
	if len(ids) == 0 {
		h.Clear()
		return
	}
	sel := make(map[T]bool, len(ids))
	for _, id := range ids {
		sel[id] = true
	}
	h.selected = sel
	if !h.hasAnchor || !sel[h.anchor] {
		h.anchor = ids[0]
		h.hasAnchor = true
	}
	if !h.hasFocus || !sel[h.focus] {
		h.focus = ids[len(ids)-1]
		h.hasFocus = true
	}
}

// Click replaces the highlight with id alone and moves anchor and focus to it.
// Clicking an ID absent from ids clears the highlight.
func (h *Highlight[T]) Click(ids []T, id T) {
	if slices.Index(ids, id) < 0 {
		h.Clear()
		return
	}
	h.selected = map[T]bool{id: true}
	h.anchor = id
	h.hasAnchor = true
	h.focus = id
	h.hasFocus = true
}

// ShiftClick highlights the inclusive range from the current anchor to id in
// ids, keeping the anchor fixed and moving focus to id. When no valid anchor
// exists, it behaves like Click.
func (h *Highlight[T]) ShiftClick(ids []T, id T) {
	target := slices.Index(ids, id)
	if target < 0 {
		return
	}
	anchorIdx := -1
	if h.hasAnchor {
		anchorIdx = slices.Index(ids, h.anchor)
	}
	if anchorIdx < 0 && h.hasFocus {
		anchorIdx = slices.Index(ids, h.focus)
	}
	if anchorIdx < 0 {
		h.Click(ids, id)
		return
	}
	h.selectRange(ids, anchorIdx, target)
}

// CommandClick toggles id in or out of the highlight without clearing other
// highlighted items. Adding id moves anchor and focus to it; removing id moves
// anchor/focus to a remaining highlighted item nearest to id (or clears them
// when nothing remains).
func (h *Highlight[T]) CommandClick(ids []T, id T) {
	idx := slices.Index(ids, id)
	if idx < 0 {
		return
	}
	if h.selected[id] {
		delete(h.selected, id)
		if len(h.selected) == 0 {
			h.Clear()
			return
		}
		fallback, ok := nearestSelected(ids, idx, h.selected)
		if !ok {
			h.Clear()
			return
		}
		if h.focus == id {
			h.focus = fallback
			h.hasFocus = true
		}
		if h.anchor == id {
			h.anchor = fallback
			h.hasAnchor = true
		}
		return
	}
	if h.selected == nil {
		h.selected = make(map[T]bool)
	}
	h.selected[id] = true
	h.anchor = id
	h.hasAnchor = true
	h.focus = id
	h.hasFocus = true
}

// Arrow moves a single-item highlight by one step in dir inside a grid of cols
// columns. Vertical moves stop on the first and last rows without sliding
// horizontally, and stepping down into a shorter last row clamps to the last
// item. When nothing in ids is focused, Right/Down pick the first item and
// Left/Up pick the last item.
func (h *Highlight[T]) Arrow(ids []T, cols int, dir Direction) {
	if len(ids) == 0 {
		return
	}
	cur := h.focusIndex(ids)
	if cur < 0 {
		start := 0
		if dir == DirLeft || dir == DirUp {
			start = len(ids) - 1
		}
		h.Click(ids, ids[start])
		return
	}
	next := stepGrid(cur, max(1, cols), len(ids), dir)
	h.Click(ids, ids[next])
}

// ShiftArrow extends or shrinks the highlighted range from the anchor by one
// step in dir inside a grid of cols columns. When nothing in ids is focused,
// it initializes a single highlight like Arrow.
func (h *Highlight[T]) ShiftArrow(ids []T, cols int, dir Direction) {
	if len(ids) == 0 {
		return
	}
	cur := h.focusIndex(ids)
	if cur < 0 {
		h.Arrow(ids, cols, dir)
		return
	}
	anchorIdx := cur
	if h.hasAnchor {
		if ai := slices.Index(ids, h.anchor); ai >= 0 {
			anchorIdx = ai
		}
	}
	next := stepGrid(cur, max(1, cols), len(ids), dir)
	h.selectRange(ids, anchorIdx, next)
}

// Prune drops any highlighted IDs that are no longer present in ids and keeps
// anchor and focus pointing to surviving highlighted IDs when any remain.
func (h *Highlight[T]) Prune(ids []T) {
	if len(h.selected) == 0 {
		return
	}
	inList := make(map[T]bool, len(ids))
	for _, id := range ids {
		inList[id] = true
	}
	for id := range h.selected {
		if !inList[id] {
			delete(h.selected, id)
		}
	}
	if len(h.selected) == 0 {
		h.Clear()
		return
	}
	var first T
	for _, id := range ids {
		if h.selected[id] {
			first = id
			break
		}
	}
	if !h.hasAnchor || !h.selected[h.anchor] {
		h.anchor = first
		h.hasAnchor = true
	}
	if !h.hasFocus || !h.selected[h.focus] {
		h.focus = first
		h.hasFocus = true
	}
}

func (h *Highlight[T]) focusIndex(ids []T) int {
	if h.hasFocus {
		if i := slices.Index(ids, h.focus); i >= 0 {
			return i
		}
	}
	if h.hasAnchor {
		if i := slices.Index(ids, h.anchor); i >= 0 {
			return i
		}
	}
	return -1
}

func (h *Highlight[T]) selectRange(ids []T, anchorIdx, targetIdx int) {
	lo, hi := min(anchorIdx, targetIdx), max(anchorIdx, targetIdx)
	sel := make(map[T]bool, hi-lo+1)
	for i := lo; i <= hi; i++ {
		sel[ids[i]] = true
	}
	h.selected = sel
	h.anchor = ids[anchorIdx]
	h.hasAnchor = true
	h.focus = ids[targetIdx]
	h.hasFocus = true
}

func stepGrid(cur, cols, count int, dir Direction) int {
	switch dir {
	case DirLeft:
		return max(0, cur-1)
	case DirRight:
		return min(count-1, cur+1)
	case DirUp:
		if cur/cols == 0 {
			return cur
		}
		return max(0, cur-cols)
	case DirDown:
		lastRow := (count - 1) / cols
		if cur/cols >= lastRow {
			return cur
		}
		return min(count-1, cur+cols)
	default:
		return cur
	}
}

func nearestSelected[T comparable](ids []T, idx int, sel map[T]bool) (T, bool) {
	for d := 1; idx-d >= 0 || idx+d < len(ids); d++ {
		if idx-d >= 0 && sel[ids[idx-d]] {
			return ids[idx-d], true
		}
		if idx+d < len(ids) && sel[ids[idx+d]] {
			return ids[idx+d], true
		}
	}
	var zero T
	return zero, false
}
