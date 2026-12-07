package importer

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// History is an append-only set of imported file fingerprints persisted one
// lowercase hex line per entry. A torn last line is ignored on load, and
// subsequent appends begin on a new line so later entries remain readable.
// History is safe for concurrent use.
type History struct {
	path string

	mu           sync.RWMutex
	seen         map[Fingerprint]struct{}
	needsNewline bool
}

// LoadHistory loads an import history file from path. If path does not exist
// yet, it returns an empty History ready to append to path. If path is empty,
// the History stays in memory only.
func LoadHistory(path string) (*History, error) {
	h := &History{
		path: path,
		seen: make(map[Fingerprint]struct{}),
	}
	if path == "" {
		return h, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return h, nil
		}
		return nil, err
	}
	if len(data) == 0 {
		return h, nil
	}
	h.needsNewline = data[len(data)-1] != '\n'

	// Only newline-terminated lines are guaranteed complete; a final fragment
	// without '\n' is treated as a torn write and ignored.
	for len(data) > 0 {
		idx := bytes.IndexByte(data, '\n')
		if idx < 0 {
			break
		}
		line := bytes.TrimSuffix(data[:idx], []byte{'\r'})
		data = data[idx+1:]
		if len(line) == 0 {
			continue
		}
		fp, err := ParseFingerprint(string(line))
		if err != nil {
			continue
		}
		h.seen[fp] = struct{}{}
	}
	return h, nil
}

// Has reports whether fp is recorded in h. A nil History reports false.
func (h *History) Has(fp Fingerprint) bool {
	if h == nil {
		return false
	}
	h.mu.RLock()
	_, ok := h.seen[fp]
	h.mu.RUnlock()
	return ok
}

// Len returns the number of distinct fingerprints recorded in h.
func (h *History) Len() int {
	if h == nil {
		return 0
	}
	h.mu.RLock()
	n := len(h.seen)
	h.mu.RUnlock()
	return n
}

// Add appends fp to h if it is not already present. A nil History is a no-op.
func (h *History) Add(fp Fingerprint) error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.seen[fp]; ok {
		return nil
	}
	if h.path != "" {
		if err := os.MkdirAll(filepath.Dir(h.path), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(h.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
		if err != nil {
			return err
		}
		var line string
		if h.needsNewline {
			line = "\n" + fp.String() + "\n"
		} else {
			line = fp.String() + "\n"
		}
		_, werr := f.WriteString(line)
		cerr := f.Close()
		if werr != nil {
			return werr
		}
		if cerr != nil {
			return cerr
		}
		h.needsNewline = false
	}
	h.seen[fp] = struct{}{}
	return nil
}
