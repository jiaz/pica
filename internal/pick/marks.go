// Package pick implements the import browser's pure selection model:
// per-item user marks, pluggable filter facets with cross-facet counts,
// ImportSet (the single pure rule deciding which planned files are copied),
// day grouping, and a generic grid multi-select Highlight usable outside import.
package pick

import (
	"maps"

	"github.com/jiaz/pica/internal/importer"
)

// Mark records the user's decisions for one item, keyed by the fingerprint of
// the item's main file. Future culling fields (such as pick/reject flags or
// star ratings) can be added here without breaking existing callers because
// tick helpers update only Ticked.
type Mark struct {
	Ticked bool
}

// Marks holds per-item user marks keyed by main-file fingerprint. Its zero
// value is an empty mark set ready for reads and writes.
type Marks struct {
	byID map[importer.Fingerprint]Mark
}

// DefaultMarks builds the initial mark set for items: every item with at least
// one new file starts ticked, and all other items start unticked.
func DefaultMarks(items []importer.PlannedItem) Marks {
	byID := make(map[importer.Fingerprint]Mark, len(items))
	for _, it := range items {
		if it.HasNew() {
			byID[it.Fingerprint()] = Mark{Ticked: true}
		}
	}
	return Marks{byID: byID}
}

// Clone returns an independent shallow copy of m.
func (m Marks) Clone() Marks {
	if len(m.byID) == 0 {
		return Marks{}
	}
	return Marks{byID: maps.Clone(m.byID)}
}

// Get returns the Mark for id, or the zero Mark if none is stored.
func (m Marks) Get(id importer.Fingerprint) Mark {
	if m.byID == nil {
		return Mark{}
	}
	return m.byID[id]
}

// IsTicked reports whether id is currently ticked.
func (m Marks) IsTicked(id importer.Fingerprint) bool {
	return m.Get(id).Ticked
}

// Set replaces the full Mark for id.
func (m *Marks) Set(id importer.Fingerprint, mark Mark) {
	if m.byID == nil {
		if mark == (Mark{}) {
			return
		}
		m.byID = make(map[importer.Fingerprint]Mark)
	}
	if mark == (Mark{}) {
		delete(m.byID, id)
		return
	}
	m.byID[id] = mark
}

// Update modifies the Mark for id in place, preserving all untouched fields.
func (m *Marks) Update(id importer.Fingerprint, fn func(*Mark)) {
	mk := m.Get(id)
	fn(&mk)
	m.Set(id, mk)
}

// SetTicked updates Ticked for id while preserving any other fields on Mark.
func (m *Marks) SetTicked(id importer.Fingerprint, ticked bool) {
	m.Update(id, func(mk *Mark) { mk.Ticked = ticked })
}

// SetTickedItems updates Ticked for every item in items. Items wholly at
// their targets (see importer.PlannedItem.CanCopy) cannot be ticked through
// this helper.
func (m *Marks) SetTickedItems(items []importer.PlannedItem, ticked bool) {
	for _, it := range items {
		if ticked && !it.CanCopy() {
			continue
		}
		m.SetTicked(it.Fingerprint(), ticked)
	}
}

// TickAll ticks every item in items that can be copied and is currently
// listed by filter, without changing marks on unlisted items or items wholly
// at their targets.
func (m *Marks) TickAll(items []importer.PlannedItem, filter *Filter) {
	for _, it := range items {
		if it.CanCopy() && filter.MatchItem(it) {
			m.SetTicked(it.Fingerprint(), true)
		}
	}
}

// UntickAll unticks every item in items currently listed by filter, without
// changing marks on unlisted items.
func (m *Marks) UntickAll(items []importer.PlannedItem, filter *Filter) {
	for _, it := range items {
		if filter.MatchItem(it) {
			m.SetTicked(it.Fingerprint(), false)
		}
	}
}

// TickDay sets Ticked on every item in items on day that is currently listed
// by filter, leaving other days and unlisted items unchanged. Items wholly at
// their targets cannot be ticked.
func (m *Marks) TickDay(items []importer.PlannedItem, filter *Filter, day importer.Day, ticked bool) {
	for _, it := range items {
		if it.Item.Day == day && filter.MatchItem(it) {
			if ticked && !it.CanCopy() {
				continue
			}
			m.SetTicked(it.Fingerprint(), ticked)
		}
	}
}

// ToggleAt toggles ticking at target and returns the new ticked state. When
// target is highlighted in hl, every highlighted item is set to the opposite
// of target's current state; otherwise only target changes.
func (m *Marks) ToggleAt(target importer.Fingerprint, hl Highlight[importer.Fingerprint]) bool {
	next := !m.IsTicked(target)
	if hl.Has(target) {
		for id := range hl.selected {
			m.SetTicked(id, next)
		}
		return next
	}
	m.SetTicked(target, next)
	return next
}
