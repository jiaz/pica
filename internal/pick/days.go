package pick

import (
	"fmt"
	"slices"

	"github.com/jiaz/pica/internal/importer"
)

// TickState reports whether none, some, or all listed items in a day are ticked.
type TickState uint8

const (
	TickNone TickState = iota
	TickSome
	TickAll
)

// String returns "none", "some", or "all".
func (s TickState) String() string {
	switch s {
	case TickNone:
		return "none"
	case TickSome:
		return "some"
	case TickAll:
		return "all"
	default:
		return fmt.Sprintf("TickState(%d)", s)
	}
}

// DayGroup holds the listed items for one calendar day along with their counts
// and tick state.
type DayGroup struct {
	Day          importer.Day
	Items        []importer.PlannedItem
	Photos       int
	Videos       int
	Ticked       int
	TickedPhotos int
	TickedVideos int
	State        TickState
}

// NextTick returns the ticked value clicking the day's header checkbox should
// apply: false when every listed item in the day is already ticked, true otherwise.
func (d DayGroup) NextTick() bool {
	return d.State != TickAll
}

// SetTicked updates Ticked for every listed item in d without altering unlisted
// items on the same day or other fields on Mark.
func (d DayGroup) SetTicked(marks *Marks, ticked bool) {
	marks.SetTickedItems(d.Items, ticked)
}

// GroupByDay groups items listed by filter into oldest-first DayGroups, with
// photo/video counts and tick state computed against marks. Ticked counts and
// State consider only items that can be copied (see
// importer.PlannedItem.CanCopy), so a day whose items are all at their targets
// reports TickNone. It never mutates marks or filter.
func GroupByDay(items []importer.PlannedItem, marks Marks, filter *Filter) []DayGroup {
	if len(items) == 0 {
		return nil
	}
	byDay := make(map[importer.Day]int)
	var groups []DayGroup
	var tickable []int
	for _, it := range items {
		if !filter.MatchItem(it) {
			continue
		}
		idx, ok := byDay[it.Item.Day]
		if !ok {
			idx = len(groups)
			byDay[it.Item.Day] = idx
			groups = append(groups, DayGroup{Day: it.Item.Day})
			tickable = append(tickable, 0)
		}
		g := &groups[idx]
		g.Items = append(g.Items, it)
		canCopy := it.CanCopy()
		if canCopy {
			tickable[idx]++
		}
		ticked := canCopy && marks.IsTicked(it.Fingerprint())
		if it.Item.Kind == importer.KindVideo {
			g.Videos++
			if ticked {
				g.TickedVideos++
			}
		} else {
			g.Photos++
			if ticked {
				g.TickedPhotos++
			}
		}
		if ticked {
			g.Ticked++
		}
	}
	for i := range groups {
		g := &groups[i]
		switch {
		case g.Ticked == 0:
			g.State = TickNone
		case g.Ticked == tickable[i]:
			g.State = TickAll
		default:
			g.State = TickSome
		}
	}
	slices.SortStableFunc(groups, func(a, b DayGroup) int {
		return a.Day.Compare(b.Day)
	})
	return groups
}
