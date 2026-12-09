// Package folder lists the pictures and clips in a folder in the order
// Finder shows them, for moving through them one by one.
package folder

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Folder is the pictures and clips in a directory, by name, sorted with Less, along
// with its immediate non-hidden subdirectories read in the same pass.
// Pairs, when non-nil, maps a displayed primary filename (e.g. a JPEG or RAW)
// to its grouped companion filename.
type Folder struct {
	Dir     string
	Names   []string
	Subdirs []Entry
	Pairs   map[string]string
}

// Len returns how many pictures f has.
func (f Folder) Len() int { return len(f.Names) }

// Path returns the path of the i-th picture.
func (f Folder) Path(i int) string { return filepath.Join(f.Dir, f.Names[i]) }

// Index returns the index of the picture named name, or -1.
func (f Folder) Index(name string) int {
	if i, ok := slices.BinarySearchFunc(f.Names, name, compare); ok {
		return i
	}
	if f.Pairs != nil {
		return slices.Index(f.Names, name)
	}
	return -1
}

// Without returns f without the picture named name, as after it is
// trashed.
func (f Folder) Without(name string) Folder {
	i := f.Index(name)
	if i < 0 {
		return f
	}
	var pairs map[string]string
	if len(f.Pairs) > 0 {
		pairs = make(map[string]string, len(f.Pairs))
		for k, v := range f.Pairs {
			if k != name && v != name {
				pairs[k] = v
			}
		}
		if len(pairs) == 0 {
			pairs = nil
		}
	}
	return Folder{Dir: f.Dir, Names: slices.Delete(slices.Clone(f.Names), i, i+1), Subdirs: f.Subdirs, Pairs: pairs}
}

// Read lists the pictures and clips Listed finds in dir, leaving out hidden
// files and folders, and collects immediate subdirectories in the same pass.
func Read(dir string) (Folder, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Folder{}, err
	}
	f := Folder{Dir: dir}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if isDir(dir, e) {
			f.Subdirs = append(f.Subdirs, Entry{
				Name: name,
				Path: filepath.Join(dir, name),
			})
			continue
		}
		if Listed(name) && isFile(dir, e) {
			f.Names = append(f.Names, name)
		}
	}
	slices.SortFunc(f.Names, compare)
	slices.SortFunc(f.Subdirs, func(a, b Entry) int { return compare(a.Name, b.Name) })
	return f, nil
}

// isFile says whether e is a regular file, or a link to one.
func isFile(dir string, e fs.DirEntry) bool {
	switch t := e.Type(); {
	case t.IsRegular():
		return true
	case t&fs.ModeSymlink != 0:
		info, err := os.Stat(filepath.Join(dir, e.Name()))
		return err == nil && info.Mode().IsRegular()
	}
	return false
}

// ErrNoPictures is Open's error for a folder with no pictures in it.
var ErrNoPictures = errors.New("folder: no pictures")

// Open reads the folder of what path names: for a file, its directory,
// with the index of the file in it, which is kept even when its name is
// not one Supported knows, since the user chose it; for a directory, the
// directory itself and its first picture.
func Open(path string) (Folder, int, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return Folder{}, 0, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return Folder{}, 0, err
	}
	if info.IsDir() {
		f, err := Read(path)
		if err == nil && f.Len() == 0 {
			err = ErrNoPictures
		}
		return f, 0, err
	}
	dir, name := filepath.Split(path)
	dir = filepath.Clean(dir)
	f, err := Read(dir)
	if err != nil {
		// A folder the app may not list still shows the file itself.
		return Folder{Dir: dir, Names: []string{name}}, 0, nil
	}
	i, ok := slices.BinarySearchFunc(f.Names, name, compare)
	if !ok {
		f.Names = slices.Insert(f.Names, i, name)
	}
	return f, i, nil
}
