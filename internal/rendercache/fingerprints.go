package rendercache

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// fingerprintLog is the file, in the cache's folder, that remembers
// fingerprints between sessions.
const fingerprintLog = "fingerprints.log"

type memo struct {
	size int64
	mod  int64
	fp   Fingerprint
}

// fingerprints remembers files' fingerprints by path while their size and
// modification time stay the same: in memory, and in a log in the cache's
// folder so a new session finds a photo's master without reading the photo.
// On a NAS that read costs 20–40 ms. A file renamed, moved or rewritten is
// read again.
//
// The log has a line per fingerprint learned, "fp size mtime path" separated
// by tabs with the path quoted; the last line for a path wins. It is
// rewritten from memory when it grows to twice what memory holds.
type fingerprints struct {
	log   string // "" remembers in memory only
	limit int    // most paths remembered

	once  sync.Once
	mu    sync.Mutex
	memos map[string]memo
	lines int // lines in the log
}

func newFingerprints(dir string) *fingerprints {
	f := &fingerprints{limit: maxMemo, memos: map[string]memo{}}
	if dir != "" {
		f.log = filepath.Join(dir, fingerprintLog)
	}
	return f
}

// load reads the log once, before the first lookup.
func (f *fingerprints) load() {
	f.once.Do(func() {
		if f.log == "" {
			return
		}
		file, err := os.Open(f.log)
		if err != nil {
			return
		}
		defer file.Close()
		f.mu.Lock()
		defer f.mu.Unlock()
		sc := bufio.NewScanner(file)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			f.lines++
			path, m, ok := parseMemo(sc.Text())
			if !ok {
				continue
			}
			f.memos[path] = m
		}
		f.trim()
	})
}

func parseMemo(line string) (string, memo, bool) {
	parts := strings.SplitN(line, "\t", 4)
	if len(parts) != 4 {
		return "", memo{}, false
	}
	raw, err := hex.DecodeString(parts[0])
	size, err1 := strconv.ParseInt(parts[1], 10, 64)
	mod, err2 := strconv.ParseInt(parts[2], 10, 64)
	path, err3 := strconv.Unquote(parts[3])
	if err != nil || err1 != nil || err2 != nil || err3 != nil || len(raw) != len(Fingerprint{}) {
		return "", memo{}, false
	}
	return path, memo{size: size, mod: mod, fp: Fingerprint(raw)}, true
}

func formatMemo(path string, m memo) string {
	return fmt.Sprintf("%s\t%d\t%d\t%s\n", hex.EncodeToString(m.fp[:]), m.size, m.mod, strconv.Quote(path))
}

// get returns path's fingerprint when it is remembered for this size and
// modification time.
func (f *fingerprints) get(path string, size, mod int64) (Fingerprint, bool) {
	f.load()
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.memos[path]
	if !ok || m.size != size || m.mod != mod {
		return Fingerprint{}, false
	}
	return m.fp, true
}

// peek returns path's remembered fingerprint whatever the file's size and
// modification time are now.
func (f *fingerprints) peek(path string) (Fingerprint, bool) {
	f.load()
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.memos[path]
	return m.fp, ok
}

// put remembers path's fingerprint and adds it to the log.
func (f *fingerprints) put(path string, m memo) {
	f.load()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.memos[path] = m
	if f.trim() || (f.lines > 2*len(f.memos) && f.lines > 64) {
		f.rewrite()
		return
	}
	if f.log == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(f.log), 0o755); err != nil {
		return
	}
	file, err := os.OpenFile(f.log, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return
	}
	if _, err := file.WriteString(formatMemo(path, m)); err == nil {
		f.lines++
	}
	file.Close()
}

// trim forgets about half the paths, in no order, when memory holds more
// than the limit, and reports whether it did. f.mu is held.
func (f *fingerprints) trim() bool {
	if len(f.memos) <= f.limit {
		return false
	}
	keep := f.limit / 2
	for path := range f.memos {
		if len(f.memos) <= keep {
			break
		}
		delete(f.memos, path)
	}
	return true
}

// rewrite replaces the log with what memory holds. f.mu is held.
func (f *fingerprints) rewrite() {
	if f.log == "" {
		f.lines = len(f.memos)
		return
	}
	if err := os.MkdirAll(filepath.Dir(f.log), 0o755); err != nil {
		return
	}
	// The store's prefix for files being written: pruning removes stale ones.
	tmp, err := os.CreateTemp(filepath.Dir(f.log), ".tmp-fingerprints-*")
	if err != nil {
		return
	}
	w := bufio.NewWriter(tmp)
	for path, m := range f.memos {
		w.WriteString(formatMemo(path, m))
	}
	werr := w.Flush()
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), f.log) != nil {
		_ = os.Remove(tmp.Name())
		return
	}
	f.lines = len(f.memos)
}
