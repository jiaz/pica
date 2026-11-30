package folder

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Entry is a directory in a folder listing or path trail.
type Entry struct {
	Name string
	Path string
}

// Neighbors holds the folders directly reachable from Dir: its parent
// directory (empty at the filesystem root), its sibling directories
// (including Dir itself, in Finder order), and its immediate child
// directories (in Finder order).
type Neighbors struct {
	Dir      string
	Parent   string
	Siblings []Entry
	Children []Entry
}

// Parent returns dir's parent directory, or false when dir is already a
// filesystem root.
func Parent(dir string) (string, bool) {
	if dir == "" {
		return "", false
	}
	clean := filepath.Clean(dir)
	parent := filepath.Dir(clean)
	if parent == clean {
		return "", false
	}
	return parent, true
}

// Subdirs lists the non-hidden subdirectories of dir in Finder's natural
// order (Less). Symlinks pointing to directories are included.
func Subdirs(dir string) ([]Entry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var dirs []Entry
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !isDir(dir, e) {
			continue
		}
		dirs = append(dirs, Entry{
			Name: name,
			Path: filepath.Join(dir, name),
		})
	}
	slices.SortFunc(dirs, func(a, b Entry) int { return compare(a.Name, b.Name) })
	return dirs, nil
}

// isDir reports whether e is a directory, or a symlink pointing to one.
func isDir(dir string, e fs.DirEntry) bool {
	switch t := e.Type(); {
	case t.IsDir():
		return true
	case t&fs.ModeSymlink != 0:
		info, err := os.Stat(filepath.Join(dir, e.Name()))
		return err == nil && info.IsDir()
	}
	return false
}

// Ancestors returns the path chain from the filesystem root down to dir,
// inclusive.
func Ancestors(dir string) []Entry {
	if dir == "" {
		return nil
	}
	clean := filepath.Clean(dir)
	var chain []Entry
	for {
		name := filepath.Base(clean)
		if name == "" || name == string(filepath.Separator) {
			name = clean
		}
		chain = append(chain, Entry{Name: name, Path: clean})
		parent, ok := Parent(clean)
		if !ok {
			break
		}
		clean = parent
	}
	slices.Reverse(chain)
	return chain
}

// ReadNeighbors reads dir's immediate subdirectories and, when dir has a
// parent, its sibling subdirectories. Unreadable directories degrade
// gracefully to empty slices.
func ReadNeighbors(dir string) Neighbors {
	if dir == "" {
		return Neighbors{}
	}
	clean := filepath.Clean(dir)
	children, _ := Subdirs(clean)
	return ReadNeighborsWithChildren(clean, children)
}

// ReadNeighborsWithChildren builds Neighbors using already-listed immediate
// subdirectories of dir, avoiding a duplicate ReadDir of dir when the folder
// was just opened.
func ReadNeighborsWithChildren(dir string, children []Entry) Neighbors {
	if dir == "" {
		return Neighbors{}
	}
	clean := filepath.Clean(dir)
	n := Neighbors{Dir: clean, Children: children}
	if parent, ok := Parent(clean); ok {
		n.Parent = parent
		if siblings, err := Subdirs(parent); err == nil {
			n.Siblings = siblings
		}
	}
	return n
}

// SiblingStep returns the path of the sibling folder delta steps away from
// dir inside siblings (e.g. -1 for previous, +1 for next), or false when
// dir is not found or the target would fall outside siblings.
func SiblingStep(dir string, siblings []Entry, delta int) (string, bool) {
	if dir == "" || delta == 0 || len(siblings) == 0 {
		return "", false
	}
	clean := filepath.Clean(dir)
	idx := slices.IndexFunc(siblings, func(e Entry) bool { return filepath.Clean(e.Path) == clean })
	if idx < 0 {
		return "", false
	}
	next := idx + delta
	if next < 0 || next >= len(siblings) {
		return "", false
	}
	return siblings[next].Path, true
}
