package pick

import (
	"maps"
	"slices"

	"github.com/jiaz/pica/internal/importer"
)

// FacetID uniquely identifies a filter facet.
type FacetID string

// OptionID uniquely identifies one option inside a facet.
type OptionID string

const (
	// FacetStatus is the built-in single-choice New / All facet.
	FacetStatus FacetID = "status"
	// FacetKind is the built-in multi-choice RAW / JPEG / Video facet.
	FacetKind FacetID = "kind"

	StatusNew OptionID = "new"
	StatusAll OptionID = "all"

	KindRAW   OptionID = "raw"
	KindJPEG  OptionID = "jpeg" // matches every processed still image
	KindVideo OptionID = "video"
)

// FacetMode specifies whether a facet holds one option or any subset.
type FacetMode uint8

const (
	ModeSingle FacetMode = iota
	ModeMulti
)

// Chosen is the set of selected options for a single facet.
type Chosen map[OptionID]bool

// OptionCount pairs one facet option with its item count computed under all
// other facets' current choices and whether the option is currently chosen.
type OptionCount struct {
	ID     OptionID
	Count  int
	Chosen bool
}

// Facet defines one pluggable filter dimension on the browser bar.
type Facet struct {
	ID         FacetID
	Mode       FacetMode
	Options    []OptionID                                    // fixed display order when OptionsFor is nil
	OptionsFor func(items []importer.PlannedItem) []OptionID // optional dynamic options (e.g. camera)
	Default    []OptionID                                    // initial selection when registered
	Match      func(item importer.PlannedItem, file importer.PlannedFile, chosen Chosen) bool
}

func (fc Facet) options(items []importer.PlannedItem) []OptionID {
	if fc.OptionsFor != nil {
		return fc.OptionsFor(items)
	}
	return fc.Options
}

// StatusFacet returns the built-in single-choice Status facet (New or All,
// defaulting to New).
func StatusFacet() Facet {
	return Facet{
		ID:      FacetStatus,
		Mode:    ModeSingle,
		Options: []OptionID{StatusNew, StatusAll},
		Default: []OptionID{StatusNew},
		Match: func(_ importer.PlannedItem, file importer.PlannedFile, chosen Chosen) bool {
			if chosen[StatusAll] {
				return true
			}
			if chosen[StatusNew] {
				return file.Status == importer.StatusNew
			}
			return false
		},
	}
}

// KindFacet returns the built-in multi-choice Kind facet (RAW, JPEG, Video,
// all selected by default). KindJPEG stands for every processed still.
func KindFacet() Facet {
	return Facet{
		ID:      FacetKind,
		Mode:    ModeMulti,
		Options: []OptionID{KindRAW, KindJPEG, KindVideo},
		Default: []OptionID{KindRAW, KindJPEG, KindVideo},
		Match: func(_ importer.PlannedItem, file importer.PlannedFile, chosen Chosen) bool {
			switch file.File.Role {
			case importer.RoleRAW:
				return chosen[KindRAW]
			case importer.RoleProcessed:
				return chosen[KindJPEG]
			case importer.RoleVideo:
				return chosen[KindVideo]
			default:
				return false
			}
		},
	}
}

// Filter holds an ordered list of facets and their current option choices.
// Filtering never alters any Mark. A nil *Filter matches every non-sidecar file.
type Filter struct {
	facets []Facet
	chosen map[FacetID]Chosen
}

// NewFilter creates a Filter with facets registered in order and initialized
// to each facet's Default options.
func NewFilter(facets ...Facet) *Filter {
	f := &Filter{
		chosen: make(map[FacetID]Chosen, len(facets)),
	}
	for _, fc := range facets {
		f.AddFacet(fc)
	}
	return f
}

// DefaultFilter creates a Filter with the built-in Status (New) and Kind
// (RAW, JPEG, Video) facets.
func DefaultFilter() *Filter {
	return NewFilter(StatusFacet(), KindFacet())
}

// Clone returns an independent deep copy of f.
func (f *Filter) Clone() *Filter {
	if f == nil {
		return nil
	}
	out := &Filter{
		facets: slices.Clone(f.facets),
		chosen: make(map[FacetID]Chosen, len(f.chosen)),
	}
	for id, ch := range f.chosen {
		out.chosen[id] = maps.Clone(ch)
	}
	return out
}

// AddFacet registers fc in display order (replacing any existing facet with the
// same ID) and initializes its selection from fc.Default. Existing facets and
// their choices are untouched.
func (f *Filter) AddFacet(fc Facet) {
	if f.chosen == nil {
		f.chosen = make(map[FacetID]Chosen)
	}
	fcCopy := fc
	fcCopy.Options = slices.Clone(fc.Options)
	fcCopy.Default = slices.Clone(fc.Default)

	replaced := false
	for i := range f.facets {
		if f.facets[i].ID == fc.ID {
			f.facets[i] = fcCopy
			replaced = true
			break
		}
	}
	if !replaced {
		f.facets = append(f.facets, fcCopy)
	}
	f.Set(fc.ID, fc.Default...)
}

// RemoveFacet removes the facet identified by id if present.
func (f *Filter) RemoveFacet(id FacetID) {
	if f == nil {
		return
	}
	f.facets = slices.DeleteFunc(f.facets, func(fc Facet) bool { return fc.ID == id })
	delete(f.chosen, id)
}

// Facets returns a copy of the registered facets in display order.
func (f *Filter) Facets() []Facet {
	if f == nil {
		return nil
	}
	return slices.Clone(f.facets)
}

// Chosen returns a copy of the currently chosen options for facet id.
func (f *Filter) Chosen(id FacetID) Chosen {
	if f == nil {
		return nil
	}
	return maps.Clone(f.chosen[id])
}

// IsChosen reports whether opt is currently chosen in facet id.
func (f *Filter) IsChosen(id FacetID, opt OptionID) bool {
	if f == nil {
		return false
	}
	return f.chosen[id][opt]
}

// Set replaces the chosen options for facet id. For ModeSingle facets, only the
// first option in opts is stored. Unknown facet IDs are ignored.
func (f *Filter) Set(id FacetID, opts ...OptionID) {
	if f == nil {
		return
	}
	fc, ok := f.find(id)
	if !ok {
		return
	}
	next := make(Chosen, len(opts))
	if fc.Mode == ModeSingle {
		if len(opts) > 0 {
			next[opts[0]] = true
		}
	} else {
		for _, o := range opts {
			next[o] = true
		}
	}
	if f.chosen == nil {
		f.chosen = make(map[FacetID]Chosen)
	}
	f.chosen[id] = next
}

// Toggle updates opt in facet id: for ModeSingle it selects opt; for ModeMulti
// it flips opt on or off. Unknown facet IDs are ignored.
func (f *Filter) Toggle(id FacetID, opt OptionID) {
	if f == nil {
		return
	}
	fc, ok := f.find(id)
	if !ok {
		return
	}
	if fc.Mode == ModeSingle {
		f.Set(id, opt)
		return
	}
	if f.chosen == nil {
		f.chosen = make(map[FacetID]Chosen)
	}
	ch := f.chosen[id]
	if ch == nil {
		ch = make(Chosen)
		f.chosen[id] = ch
	}
	if ch[opt] {
		delete(ch, opt)
	} else {
		ch[opt] = true
	}
}

func (f *Filter) find(id FacetID) (Facet, bool) {
	for _, fc := range f.facets {
		if fc.ID == id {
			return fc, true
		}
	}
	return Facet{}, false
}

// MatchFile reports whether a non-sidecar file passes every registered facet.
// Sidecar files return false because they travel with their main file rather
// than being matched independently.
func (f *Filter) MatchFile(item importer.PlannedItem, file importer.PlannedFile) bool {
	if file.File.Role.IsSidecar() {
		return false
	}
	if f == nil {
		return true
	}
	for _, fc := range f.facets {
		if fc.Match != nil && !fc.Match(item, file, f.chosen[fc.ID]) {
			return false
		}
	}
	return true
}

// MatchItem reports whether item is listed under f (any non-sidecar file of
// item passes every registered facet).
func (f *Filter) MatchItem(item importer.PlannedItem) bool {
	for _, file := range item.Files {
		if f.MatchFile(item, file) {
			return true
		}
	}
	return false
}

// List returns the subset of items that match f, preserving input order.
func (f *Filter) List(items []importer.PlannedItem) []importer.PlannedItem {
	if len(items) == 0 {
		return nil
	}
	var out []importer.PlannedItem
	for _, it := range items {
		if f.MatchItem(it) {
			out = append(out, it)
		}
	}
	return out
}

// Counts returns each option of facet id with the count of items matching that
// option under every OTHER facet's current choices.
func (f *Filter) Counts(items []importer.PlannedItem, id FacetID) []OptionCount {
	if f == nil {
		return nil
	}
	target, ok := f.find(id)
	if !ok {
		return nil
	}
	opts := target.options(items)
	out := make([]OptionCount, len(opts))
	cur := f.chosen[id]
	probe := make(Chosen, 1)
	for i, opt := range opts {
		clear(probe)
		probe[opt] = true
		count := 0
		for _, it := range items {
			if f.matchItemWithOverride(it, target, probe) {
				count++
			}
		}
		out[i] = OptionCount{
			ID:     opt,
			Count:  count,
			Chosen: cur[opt],
		}
	}
	return out
}

func (f *Filter) matchItemWithOverride(item importer.PlannedItem, target Facet, override Chosen) bool {
	for _, file := range item.Files {
		if file.File.Role.IsSidecar() {
			continue
		}
		if target.Match != nil && !target.Match(item, file, override) {
			continue
		}
		ok := true
		for _, fc := range f.facets {
			if fc.ID == target.ID || fc.Match == nil {
				continue
			}
			if !fc.Match(item, file, f.chosen[fc.ID]) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// ImportSet is the single pure function deciding which planned files will be
// copied: every file passing filter inside a ticked item that is not already at
// its target (new, or imported before and missing from its target now), plus
// the item's sidecars not already at their targets whenever at least one of
// its main files is returned. Files already at their targets are never
// returned. Under the New status only new files pass the filter, so a file
// imported before is returned only when All is chosen and its item is ticked.
func ImportSet(items []importer.PlannedItem, marks Marks, filter *Filter) []importer.PlannedFile {
	var out []importer.PlannedFile
	for _, it := range items {
		if !marks.IsTicked(it.Fingerprint()) {
			continue
		}
		matchedMain := false
		for _, file := range it.Files {
			if file.Status != importer.StatusAlreadyThere && filter.MatchFile(it, file) {
				matchedMain = true
				break
			}
		}
		if !matchedMain {
			continue
		}
		for _, file := range it.Files {
			if file.Status == importer.StatusAlreadyThere {
				continue
			}
			if file.File.Role.IsSidecar() || filter.MatchFile(it, file) {
				out = append(out, file)
			}
		}
	}
	return out
}

// Summary holds aggregate counts for a slice of planned files (typically the
// output of ImportSet) for display in the Import button and bottom bar.
type Summary struct {
	Items  int
	Photos int
	Videos int
	Files  int
	Bytes  int64
}

// Summarize counts distinct items (by ItemIndex), photo and video item counts,
// total files, and total bytes in files.
func Summarize(files []importer.PlannedFile) Summary {
	if len(files) == 0 {
		return Summary{}
	}
	seen := make(map[int]struct{}, len(files))
	var s Summary
	s.Files = len(files)
	for _, pf := range files {
		s.Bytes += pf.File.Size
		if _, ok := seen[pf.ItemIndex]; ok {
			continue
		}
		seen[pf.ItemIndex] = struct{}{}
		s.Items++
		if pf.Kind == importer.KindVideo {
			s.Videos++
		} else {
			s.Photos++
		}
	}
	return s
}
