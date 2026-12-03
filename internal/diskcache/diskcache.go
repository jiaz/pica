// Package diskcache keeps files in a local directory under hex keys, replaces
// them atomically, and holds the most recently used within a byte budget.
//
// Files live at <dir>/<key[:2]>/<key><ext>: 256 shard directories keep each
// directory small. A write goes to a temporary file in the shard and is
// renamed into place, so a reader sees a whole file or none. Reads refresh a
// file's modification time when it is older than Options.TouchAfter, and
// pruning removes the oldest files first, so modification time orders the
// cache from least to most recently used.
package diskcache

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// tempPrefix starts the name of a file being written; pruning removes ones
// older than staleTemp, left behind by a crash mid-write.
const (
	tempPrefix = ".tmp-"
	staleTemp  = time.Hour
)

// ErrBadKey reports a key that is not lowercase hex of at least three digits.
var ErrBadKey = errors.New("diskcache: key must be lowercase hex, at least 3 digits")

// Options configure a Store.
type Options struct {
	// Ext is the extension of every cached file, such as ".jpg".
	Ext string
	// MaxBytes is the budget; pruning starts when the cache grows past it.
	MaxBytes int64
	// PruneTo is the share of MaxBytes a prune leaves, between 0.5 and 1.
	PruneTo float64
	// TouchAfter is how old a file's modification time must be before a read
	// refreshes it: reads stay cheap, and the order stays right to this
	// granularity.
	TouchAfter time.Duration
}

// Stats is how many files the cache holds and their total size.
type Stats struct {
	Files int
	Bytes int64
}

// Store is a directory of cached files. Its methods are safe for concurrent
// use. A Store with an empty directory caches nothing.
type Store struct {
	dir        string
	ext        string
	pruneTo    float64
	touchAfter time.Duration
	maxBytes   atomic.Int64

	mu      sync.Mutex
	total   int64 // bytes on disk, exact after a prune, estimated between
	scanned bool  // whether a prune has measured total since start

	pruning atomic.Bool
	pruned  chan struct{} // receives after each background prune (tests)
}

// New opens the store at dir. The directory is created on the first write.
func New(dir string, opt Options) *Store {
	if opt.PruneTo < 0.5 || opt.PruneTo > 1 {
		opt.PruneTo = 0.9
	}
	s := &Store{dir: dir, ext: opt.Ext, pruneTo: opt.PruneTo, touchAfter: opt.TouchAfter}
	s.maxBytes.Store(opt.MaxBytes)
	return s
}

// Dir is the store's directory.
func (s *Store) Dir() string { return s.dir }

// MaxBytes is the current budget.
func (s *Store) MaxBytes() int64 { return s.maxBytes.Load() }

// SetMaxBytes changes the budget and prunes in the background when the
// cache no longer fits it.
func (s *Store) SetMaxBytes(n int64) {
	s.maxBytes.Store(n)
	s.mu.Lock()
	over := !s.scanned || s.total > n
	s.mu.Unlock()
	if over {
		s.pruneAsync()
	}
}

func validKey(key string) bool {
	if len(key) < 3 {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Path is where the file for key lives, whether or not it exists.
func (s *Store) Path(key string) string {
	return filepath.Join(s.dir, key[:2], key+s.ext)
}

// Read returns the file for key, or an error satisfying
// errors.Is(err, fs.ErrNotExist) when the cache has none.
func (s *Store) Read(key string) ([]byte, error) {
	if s.dir == "" {
		return nil, fs.ErrNotExist
	}
	if !validKey(key) {
		return nil, ErrBadKey
	}
	p := s.Path(key)
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	if s.touchAfter > 0 {
		if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > s.touchAfter {
			now := time.Now()
			_ = os.Chtimes(p, now, now)
		}
	}
	return data, nil
}

// Has reports whether the cache holds a file for key, without reading it.
func (s *Store) Has(key string) bool {
	if s.dir == "" || !validKey(key) {
		return false
	}
	_, err := os.Stat(s.Path(key))
	return err == nil
}

// Write stores data under key, replacing any file it had, and prunes in the
// background when the cache outgrows its budget.
func (s *Store) Write(key string, data []byte) error {
	if s.dir == "" {
		return nil
	}
	if !validKey(key) {
		return ErrBadKey
	}
	p := s.Path(key)
	shard := filepath.Dir(p)
	if err := os.MkdirAll(shard, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(shard, tempPrefix+"*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(name)
		return errors.Join(werr, cerr)
	}
	var replaced int64
	if st, err := os.Stat(p); err == nil {
		replaced = st.Size()
	}
	if err := os.Rename(name, p); err != nil {
		_ = os.Remove(name)
		return err
	}
	s.mu.Lock()
	s.total += int64(len(data)) - replaced
	over := !s.scanned || s.total > s.maxBytes.Load()
	s.mu.Unlock()
	if over {
		s.pruneAsync()
	}
	return nil
}

// Remove deletes the file for key, if any.
func (s *Store) Remove(key string) {
	if s.dir == "" || !validKey(key) {
		return
	}
	p := s.Path(key)
	st, err := os.Stat(p)
	if err != nil {
		return
	}
	if os.Remove(p) == nil {
		s.mu.Lock()
		s.total -= st.Size()
		s.mu.Unlock()
	}
}

type file struct {
	path string
	size int64
	mod  time.Time
}

// scan lists the cached files and removes temporary files older than
// staleTemp.
func (s *Store) scan() []file {
	var files []file
	_ = filepath.WalkDir(s.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, tempPrefix) {
			if time.Since(info.ModTime()) > staleTemp {
				_ = os.Remove(p)
			}
			return nil
		}
		if strings.HasSuffix(name, s.ext) {
			files = append(files, file{path: p, size: info.Size(), mod: info.ModTime()})
		}
		return nil
	})
	return files
}

// Stats counts the cached files and their bytes.
func (s *Store) Stats() Stats {
	if s.dir == "" {
		return Stats{}
	}
	var st Stats
	for _, f := range s.scan() {
		st.Files++
		st.Bytes += f.size
	}
	return st
}

// Prune measures the cache and, when it is over budget, removes the least
// recently used files until it holds PruneTo of the budget.
func (s *Store) Prune() {
	if s.dir == "" {
		return
	}
	files := s.scan()
	var total int64
	for _, f := range files {
		total += f.size
	}
	if limit := s.maxBytes.Load(); limit > 0 && total > limit {
		sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
		target := int64(float64(limit) * s.pruneTo)
		for _, f := range files {
			if total <= target {
				break
			}
			if os.Remove(f.path) == nil {
				total -= f.size
			}
		}
	}
	s.mu.Lock()
	s.total = total
	s.scanned = true
	s.mu.Unlock()
}

func (s *Store) pruneAsync() {
	if !s.pruning.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.pruning.Store(false)
		s.Prune()
		if s.pruned != nil {
			s.pruned <- struct{}{}
		}
	}()
}

// Clear empties the cache at once: it renames the directory aside, so the
// next read misses, and deletes the old files in the background, reporting
// how many it removed when given onRemoved.
func (s *Store) Clear(onRemoved func(files int, bytes int64)) {
	report := func(files int, bytes int64) {
		if onRemoved != nil {
			onRemoved(files, bytes)
		}
	}
	if s.dir == "" {
		report(0, 0)
		return
	}
	stale := fmt.Sprintf("%s.clearing-%d", s.dir, time.Now().UnixNano())
	if err := os.Rename(s.dir, stale); err != nil {
		report(0, 0)
		return
	}
	s.mu.Lock()
	s.total = 0
	s.scanned = true
	s.mu.Unlock()
	go func() {
		var files int
		var bytes int64
		_ = filepath.WalkDir(stale, func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			files++
			if info, err := d.Info(); err == nil {
				bytes += info.Size()
			}
			return nil
		})
		_ = os.RemoveAll(stale)
		report(files, bytes)
	}()
}
