package importer

import (
	"io"
	"os"
	"time"
)

type fileReader interface {
	io.Reader
	io.ReaderAt
	io.Closer
	Stat() (os.FileInfo, error)
}

type fileWriter interface {
	io.Writer
	io.Closer
	Sync() error
}

// fileSystem is the seam used by tests to inject I/O and verification faults.
type fileSystem interface {
	Stat(name string) (os.FileInfo, error)
	ReadDir(name string) ([]os.DirEntry, error)
	MkdirAll(path string, perm os.FileMode) error
	Open(name string) (fileReader, error)
	OpenNoCache(name string) (fileReader, error)
	Create(name string) (fileWriter, error)
	Rename(oldpath, newpath string) error
	Remove(name string) error
	Chtimes(name string, atime, mtime time.Time) error
}

type osFS struct{}

func (osFS) Stat(name string) (os.FileInfo, error)        { return os.Stat(name) }
func (osFS) ReadDir(name string) ([]os.DirEntry, error)   { return os.ReadDir(name) }
func (osFS) MkdirAll(path string, perm os.FileMode) error { return os.MkdirAll(path, perm) }
func (osFS) Open(name string) (fileReader, error)         { return os.Open(name) }
func (osFS) OpenNoCache(name string) (fileReader, error)  { return openNoCache(name) }
func (osFS) Rename(oldpath, newpath string) error         { return os.Rename(oldpath, newpath) }
func (osFS) Remove(name string) error                     { return os.Remove(name) }
func (osFS) Chtimes(name string, a, m time.Time) error    { return os.Chtimes(name, a, m) }
func (osFS) Create(name string) (fileWriter, error) {
	return os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
}

func defaultFS(fsys fileSystem) fileSystem {
	if fsys != nil {
		return fsys
	}
	return osFS{}
}
