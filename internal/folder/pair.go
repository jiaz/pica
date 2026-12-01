package folder

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// PairPrefer selects which file of a grouped RAW + JPEG/HEIF pair is shown by
// default.
type PairPrefer uint8

const (
	// PreferProcessed shows the JPEG/HEIF file and hides its companion RAW.
	PreferProcessed PairPrefer = iota
	// PreferRAW shows the RAW file and hides its companion JPEG/HEIF.
	PreferRAW
)

// rawExtensions are camera RAW file extensions across the formats Pica opens.
var rawExtensions = set([]string{
	"dng", "cr2", "cr3", "crw", "nef", "nrw", "arw", "srf", "sr2", "raf",
	"orf", "rw2", "rwl", "pef", "srw", "3fr", "fff", "iiq", "erf", "kdc",
	"dcr", "mos", "mrw", "x3f",
})

// processedExtensions are camera-developed formats that commonly sit beside a
// same-name RAW capture (RAW+JPEG / RAW+HEIF).
var processedExtensions = set([]string{
	"jpg", "jpeg", "jpe", "jfif", "heic", "heif", "hif",
})

// IsRAW reports whether name has a camera RAW file extension.
func IsRAW(name string) bool {
	return rawExtensions[strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))]
}

// IsProcessed reports whether name has a JPEG or HEIF extension that can pair
// with a same-stem RAW file.
func IsProcessed(name string) bool {
	return processedExtensions[strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))]
}

// PairStem returns the case-folded filename stem used to match RAW + JPEG/HEIF
// pairs.
func PairStem(name string) string {
	ext := filepath.Ext(name)
	return strings.ToLower(strings.TrimSuffix(name, ext))
}

// Companion returns the paired companion filename (RAW or JPEG/HEIF) for the
// displayed photo name, or "" when name is not paired.
func (f Folder) Companion(name string) string {
	if f.Pairs == nil {
		return ""
	}
	return f.Pairs[name]
}

// SwapPair replaces the i-th photo in place with its paired companion,
// updating Pairs so the previous file becomes the companion. It returns the
// updated Folder, the newly active filename, and true when the i-th photo had
// a companion.
func (f Folder) SwapPair(i int) (Folder, string, bool) {
	if i < 0 || i >= len(f.Names) {
		return f, "", false
	}
	cur := f.Names[i]
	comp := f.Companion(cur)
	if comp == "" {
		return f, "", false
	}
	names := slices.Clone(f.Names)
	names[i] = comp
	pairs := maps.Clone(f.Pairs)
	delete(pairs, cur)
	pairs[comp] = cur
	return Folder{
		Dir:     f.Dir,
		Names:   names,
		Subdirs: f.Subdirs,
		Pairs:   pairs,
	}, comp, true
}

// GroupPairs returns a copy of f with same-stem RAW + JPEG/HEIF pairs
// collapsed into a single entry showing the preferred primary (JPEG/HEIF or
// RAW, flipped for any stem in swapped), with its companion recorded in Pairs.
// It also returns the index of selected in the grouped folder (mapping a
// hidden companion to its primary, or 0 when selected is empty or not found).
func (f Folder) GroupPairs(selected string, prefer PairPrefer, swapped map[string]bool) (Folder, int) {
	if len(f.Names) == 0 {
		return Folder{Dir: f.Dir, Subdirs: f.Subdirs}, 0
	}

	// First pass: find the first processed file and first RAW for each
	// case-insensitive filename stem.
	type slot struct {
		processed string
		raw       string
	}
	byStem := make(map[string]*slot, len(f.Names))
	for _, name := range f.Names {
		isProc := IsProcessed(name)
		isRaw := !isProc && IsRAW(name)
		if !isProc && !isRaw {
			continue
		}
		stem := PairStem(name)
		if stem == "" {
			continue
		}
		s := byStem[stem]
		if s == nil {
			s = &slot{}
			byStem[stem] = s
		}
		if isProc && s.processed == "" {
			s.processed = name
		} else if isRaw && s.raw == "" {
			s.raw = name
		}
	}

	var pairs map[string]string
	var hiddenToPrimary map[string]string
	for stem, s := range byStem {
		if s.processed != "" && s.raw != "" {
			if pairs == nil {
				pairs = make(map[string]string)
				hiddenToPrimary = make(map[string]string)
			}
			showRAW := prefer == PreferRAW
			if swapped[stem] {
				showRAW = !showRAW
			}
			primary, companion := s.processed, s.raw
			if showRAW {
				primary, companion = s.raw, s.processed
			}
			pairs[primary] = companion
			hiddenToPrimary[companion] = primary
		}
	}

	if pairs == nil {
		idx := 0
		if selected != "" {
			if i := f.Index(selected); i >= 0 {
				idx = i
			}
		}
		return Folder{Dir: f.Dir, Names: f.Names, Subdirs: f.Subdirs}, idx
	}

	names := make([]string, 0, len(f.Names)-len(hiddenToPrimary))
	for _, name := range f.Names {
		if _, hidden := hiddenToPrimary[name]; hidden {
			continue
		}
		names = append(names, name)
	}

	out := Folder{
		Dir:     f.Dir,
		Names:   names,
		Subdirs: f.Subdirs,
		Pairs:   pairs,
	}

	target := selected
	if primary, ok := hiddenToPrimary[target]; ok {
		target = primary
	}
	idx := 0
	if target != "" {
		if i := out.Index(target); i >= 0 {
			idx = i
		}
	}
	return out, idx
}
