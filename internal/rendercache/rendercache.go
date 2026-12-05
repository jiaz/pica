// Package rendercache keeps developed RAW photos on local disk, so each photo
// is developed once and shows at once every time after.
//
// # Masters
//
// A master is a photo developed from its full-resolution decode at MasterEdge
// pixels on its long side (the photo's own size when smaller), upright and in
// sRGB, stored as a JPEG of quality 0.9: about 3.4–5.2 MB for a 33-megapixel
// photo. It is shown by decoding it and shrinking it to the view's pixels
// with a high-quality filter (DecodeFit), about 45 ms for a 2560-pixel view.
// Developing larger than the screen and shrinking keeps the detail Lightroom
// shows at fit; rawmakase developing directly at screen size is softer, and
// so is ImageIO's own shrinking while it decodes.
//
// # Keys and invalidation
//
// A master's key is a SHA-256 over everything that changes its pixels:
//
//   - FormatVersion, raised to drop every master after a change here.
//   - Env: the RAW engine library, the Adobe Camera Raw profiles and lens
//     profiles installed, Pica's own profile, lens-profile and Lensfun
//     folders, and Pica's corrections to the engine. A change to any of them,
//     which happens on upgrades and installs, makes every master miss; they
//     age out of the cache.
//   - The source file's Fingerprint: its size and its first and last 64 KiB.
//     It survives renaming, moving and copying the file, and changes when the
//     file is rewritten. The cache remembers each path's fingerprint, across
//     sessions, while the file's size and modification time stay the same, so
//     a hit reads nothing from the photo (20–40 ms saved a photo on a NAS).
//   - Settings: the camera profile ("" for the photo's default, compared
//     without case) and lens correction.
//   - MasterEdge and the encoding.
//
// Rotation is not in it: masters are upright and turned when shown.
//
// # Files
//
// Masters live under <dir>/<key[:2]>/<key>.jpg (package diskcache), and the
// remembered fingerprints in <dir>/fingerprints.log. A comment
// segment right after the JPEG's start holds "PICA-RENDER/1" and Meta as JSON:
// the photo's full size, camera, profile, profiles and lens correction, so a
// hit lays the photo out and fills Info without opening the RAW. A file whose
// Meta is unreadable or names another key is removed and read as a miss.
//
// # Budget
//
// The cache keeps the most recently used masters within its budget,
// DefaultMaxBytes unless changed: about 900 33-megapixel photos. Reads mark a
// master used at most once an hour; going over the budget removes the least
// recently used down to 90% of it.
package rendercache

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jiaz/pica/internal/diskcache"
)

const (
	// FormatVersion is part of every key: raising it drops every master.
	FormatVersion = 1
	// MasterEdge is a master's long side in pixels: enough for a fit view on
	// 5K and 6K displays and for zooming to about 60% of a 33-megapixel
	// photo, at a size that develops in about a second.
	MasterEdge = 4096
	// Quality is the JPEG quality masters are stored at.
	Quality = 0.9
	// DefaultMaxBytes is the cache's default budget: 4 GiB.
	DefaultMaxBytes int64 = 4 << 30

	// fingerprintSpan is how much of each end of a file its fingerprint reads.
	fingerprintSpan = 64 << 10
	// maxMemo bounds how many paths' fingerprints a Cache remembers.
	maxMemo = 16384
	// touchAfter is how stale a master's use time must be before a read
	// refreshes it.
	touchAfter = time.Hour
)

var (
	// ErrUnsupported is returned where this platform cannot encode or decode
	// masters; the cache is then left unused.
	ErrUnsupported = errors.New("rendercache: not supported on this platform")
	// ErrTooLarge rejects a master longer than MasterEdge.
	ErrTooLarge = fmt.Errorf("rendercache: master longer than %d pixels", MasterEdge)
)

// Env names the versions of everything outside a photo that changes how it
// develops. Each field is an opaque stamp; see FileDigest and TreeStamp.
type Env struct {
	// Engine identifies the RAW engine library (its FileDigest).
	Engine string
	// Adobe stamps the Adobe Camera Raw profiles and lens profiles installed.
	Adobe string
	// Data stamps Pica's own camera-profile, lens-profile and Lensfun folders.
	Data string
	// Pica names Pica's corrections to the engine's development, such as its
	// Sony A7 V baseline exposure; change it when one changes.
	Pica string
}

func (e Env) digest() [32]byte {
	h := sha256.New()
	for _, s := range []string{"env/1", e.Engine, e.Adobe, e.Data, e.Pica} {
		io.WriteString(h, s)
		h.Write([]byte{0})
	}
	return [32]byte(h.Sum(nil))
}

// Settings are the choices that change how a photo develops.
type Settings struct {
	// Profile is the camera profile's name, "" for the photo's default.
	Profile string
	// LensCorrection is whether automatic lens correction applies.
	LensCorrection bool
	// LensAlignment selects how lens distortion correction is aligned
	// (0 = Lightroom Classic default, 1 = in-camera JPEG).
	LensAlignment uint8
}

// Fingerprint identifies a source file by its size and the bytes at both of
// its ends: a RAW's header (with its capture time and camera) and the end of
// its sensor data.
type Fingerprint [32]byte

// Key identifies one master.
type Key [32]byte

// String is the key as lowercase hex, the master's file name.
func (k Key) String() string { return hex.EncodeToString(k[:]) }

// KeyFor is the key of the master of the photo fp developed with s in env.
func KeyFor(env Env, fp Fingerprint, s Settings) Key {
	h := sha256.New()
	fmt.Fprintf(h, "pica-render/%d\x00", FormatVersion)
	d := env.digest()
	h.Write(d[:])
	h.Write(fp[:])
	io.WriteString(h, strings.ToLower(strings.TrimSpace(s.Profile)))
	lens := byte(0)
	if s.LensCorrection {
		lens = 1
	}
	h.Write([]byte{0, lens})
	if s.LensCorrection && s.LensAlignment != 0 {
		h.Write([]byte{0, s.LensAlignment})
	}
	binary.Write(h, binary.LittleEndian, uint32(MasterEdge))
	fmt.Fprintf(h, "jpeg/%.2f/srgb", Quality)
	return Key(h.Sum(nil))
}

// Profile is a camera profile a photo can develop with.
type Profile struct {
	Name  string `json:"name"`
	Group uint8  `json:"group"`
}

// Meta describes a master. The cache fills Version, Key, Width, Height and
// Created; the caller fills the rest from the development.
type Meta struct {
	Version int    `json:"v"`
	Key     string `json:"key"`
	// FullWidth and FullHeight are the photo's upright full-resolution size.
	FullWidth  int `json:"fullW"`
	FullHeight int `json:"fullH"`
	// Width and Height are the master's size.
	Width          int       `json:"w"`
	Height         int       `json:"h"`
	Camera         string    `json:"camera,omitempty"`
	Profile        string    `json:"profile,omitempty"`
	Profiles       []Profile `json:"profiles,omitempty"`
	LensCorrection bool      `json:"lens,omitempty"`
	LensAlignment  uint8     `json:"lensAlign,omitempty"`
	LensProfile    string    `json:"lensProfile,omitempty"`
	LensSource     uint8     `json:"lensSource,omitempty"`
	Created        int64     `json:"created"`
}

// Entry is a master read from the cache.
type Entry struct {
	Meta Meta
	// Data is the master's JPEG, Meta included.
	Data []byte
}

// Cache is a directory of masters. Its methods are safe for concurrent use.
type Cache struct {
	store *diskcache.Store
	fps   *fingerprints
}

// New opens the cache in dir with a budget of maxBytes (DefaultMaxBytes when
// not positive). An empty dir caches nothing.
func New(dir string, maxBytes int64) *Cache {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	return &Cache{
		store: diskcache.New(dir, diskcache.Options{
			Ext:        ".jpg",
			MaxBytes:   maxBytes,
			PruneTo:    0.9,
			TouchAfter: touchAfter,
		}),
		fps: newFingerprints(dir),
	}
}

var (
	defaultOnce  sync.Once
	defaultCache *Cache
)

// Default is the cache under the user's cache folder:
// ~/Library/Caches/com.flintwright.pica/renders on macOS.
func Default() *Cache {
	defaultOnce.Do(func() {
		dir := os.Getenv("PICA_RENDER_CACHE_DIR")
		if dir == "" {
			if base, err := os.UserCacheDir(); err == nil && base != "" {
				dir = filepath.Join(base, "com.flintwright.pica", "renders")
			}
		}
		defaultCache = New(dir, DefaultMaxBytes)
	})
	return defaultCache
}

// Fingerprint reads path's fingerprint, or remembers it, in this session or
// an earlier one, while the file's size and modification time stay the same.
func (c *Cache) Fingerprint(path string) (Fingerprint, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Fingerprint{}, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return Fingerprint{}, err
	}
	if !st.Mode().IsRegular() {
		return Fingerprint{}, fmt.Errorf("rendercache: %s is not a regular file", path)
	}
	size, mod := st.Size(), st.ModTime().UnixNano()
	if fp, ok := c.fps.get(abs, size, mod); ok {
		return fp, nil
	}
	f, err := os.Open(abs)
	if err != nil {
		return Fingerprint{}, err
	}
	defer f.Close()
	fp, err := fingerprint(f, size)
	if err != nil {
		return Fingerprint{}, err
	}
	c.fps.put(abs, memo{size: size, mod: mod, fp: fp})
	return fp, nil
}

func fingerprint(r io.ReaderAt, size int64) (Fingerprint, error) {
	h := sha256.New()
	io.WriteString(h, "pica-fp/1\x00")
	binary.Write(h, binary.LittleEndian, size)
	head := min(size, fingerprintSpan)
	tail := min(size-head, fingerprintSpan)
	buf := make([]byte, head+tail)
	if _, err := r.ReadAt(buf[:head], 0); err != nil && !errors.Is(err, io.EOF) {
		return Fingerprint{}, err
	}
	if _, err := r.ReadAt(buf[head:], size-tail); err != nil && !errors.Is(err, io.EOF) {
		return Fingerprint{}, err
	}
	h.Write(buf)
	return Fingerprint(h.Sum(nil)), nil
}

// Get reads the master for k. It reports false on a miss, and removes a file
// that is not a master for k.
func (c *Cache) Get(k Key) (Entry, bool) {
	name := k.String()
	data, err := c.store.Read(name)
	if err != nil {
		return Entry{}, false
	}
	m, err := readMeta(data)
	if err != nil || m.Version != FormatVersion || m.Key != name {
		c.store.Remove(name)
		return Entry{}, false
	}
	return Entry{Meta: m, Data: data}, true
}

// Put encodes img as the master for k with meta, replacing any it had.
// img must be upright, in sRGB and at most MasterEdge on its long side.
func (c *Cache) Put(k Key, img *image.RGBA, meta Meta) error {
	if img == nil || img.Rect.Empty() {
		return errors.New("rendercache: empty master")
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if max(w, h) > MasterEdge {
		return ErrTooLarge
	}
	jpeg, err := Encode(img, Quality)
	if err != nil {
		return err
	}
	meta.Width, meta.Height = w, h
	return c.PutJPEG(k, jpeg, meta)
}

// PutJPEG stores an encoded master for k with meta, replacing any it had.
func (c *Cache) PutJPEG(k Key, jpeg []byte, meta Meta) error {
	meta.Version = FormatVersion
	meta.Key = k.String()
	if meta.Created == 0 {
		meta.Created = time.Now().Unix()
	}
	data, err := withMeta(jpeg, meta)
	if err != nil {
		return err
	}
	return c.store.Write(meta.Key, data)
}

// Has reports whether the cache holds a master for k, without reading it.
func (c *Cache) Has(k Key) bool { return c.store.Has(k.String()) }

// Remembered returns the fingerprint last read for path, in this session or
// an earlier one, without looking at the file: cheap enough to decide what to
// show before reading anything, and right unless the file changed since.
func (c *Cache) Remembered(path string) (Fingerprint, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Fingerprint{}, false
	}
	return c.fps.peek(abs)
}

// Remove deletes the master for k, if any.
func (c *Cache) Remove(k Key) { c.store.Remove(k.String()) }

// MaxBytes is the cache's budget.
func (c *Cache) MaxBytes() int64 { return c.store.MaxBytes() }

// SetMaxBytes changes the budget (DefaultMaxBytes when not positive) and
// trims the cache to it in the background.
func (c *Cache) SetMaxBytes(n int64) {
	if n <= 0 {
		n = DefaultMaxBytes
	}
	c.store.SetMaxBytes(n)
}

// Stats counts the masters on disk and their bytes.
func (c *Cache) Stats() diskcache.Stats { return c.store.Stats() }

// Clear removes every master at once; see diskcache.Store.Clear.
func (c *Cache) Clear(onRemoved func(files int, bytes int64)) { c.store.Clear(onRemoved) }
