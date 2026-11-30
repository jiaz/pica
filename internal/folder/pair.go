package folder

import (
	"path/filepath"
	"strings"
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

func pairStem(name string) string {
	ext := filepath.Ext(name)
	return strings.ToLower(strings.TrimSuffix(name, ext))
}

// Companion returns the paired RAW filename for the displayed photo name, or
// "" when name is not paired.
func (f Folder) Companion(name string) string {
	if f.Pairs == nil {
		return ""
	}
	return f.Pairs[name]
}

// GroupPairs returns a copy of f with same-stem RAW + JPEG/HEIF pairs
// collapsed into a single entry showing the JPEG/HEIF primary, with its
// companion RAW recorded in Pairs. It also returns the index of selected in
// the grouped folder (mapping a hidden paired RAW to its primary, or 0 when
// selected is empty or not found).
func (f Folder) GroupPairs(selected string) (Folder, int) {
	if len(f.Names) == 0 {
		return Folder{Dir: f.Dir, Subdirs: f.Subdirs}, 0
	}

	// First pass: find the first processed primary and first RAW for each
	// case-insensitive filename stem.
	type slot struct {
		primary string
		raw     string
	}
	byStem := make(map[string]*slot, len(f.Names))
	for _, name := range f.Names {
		isProc := IsProcessed(name)
		isRaw := !isProc && IsRAW(name)
		if !isProc && !isRaw {
			continue
		}
		stem := pairStem(name)
		if stem == "" {
			continue
		}
		s := byStem[stem]
		if s == nil {
			s = &slot{}
			byStem[stem] = s
		}
		if isProc && s.primary == "" {
			s.primary = name
		} else if isRaw && s.raw == "" {
			s.raw = name
		}
	}

	var pairs map[string]string
	var hiddenToPrimary map[string]string
	for _, s := range byStem {
		if s.primary != "" && s.raw != "" {
			if pairs == nil {
				pairs = make(map[string]string)
				hiddenToPrimary = make(map[string]string)
			}
			pairs[s.primary] = s.raw
			hiddenToPrimary[s.raw] = s.primary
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
