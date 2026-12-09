// Package thumbcache provides fast, disk-cached thumbnails for the filmstrip
// and folder grid so browsing photos over NAS/SMB avoids downloading full
// multi-megabyte originals for every thumbnail cell.
package thumbcache

import (
	"crypto/sha256"
	"encoding/hex"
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

	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/rawpreview"
)

// Tier identifies which thumbnail surface is requesting a picture.
type Tier uint8

const (
	// TierStrip is the compact 56pt filmstrip (~112 px at 2x Retina).
	// It prefers any cached grid thumbnail on disk, then fast embedded
	// EXIF/TIFF/HEIF thumbnails read from the file's header.
	TierStrip Tier = iota
	// TierGrid is the larger folder grid (168–260pt, ~512 px at 2x Retina).
	TierGrid
)

const (
	// StripMinPixels is the minimum long side accepted for a strip thumbnail.
	StripMinPixels = 112
	// GridMaxPixels is the long side of persisted grid thumbnails.
	GridMaxPixels = 512
	// smallFileCutoff skips disk thumbnail generation for tiny files so small
	// local assets and synthetic test fixtures load directly without overhead.
	smallFileCutoff = 256 << 10
	// DefaultMaxBytes caps the persistent disk cache at 512 MiB (~20,000 thumbs).
	DefaultMaxBytes int64 = 512 << 20
	// pruneEveryWrites triggers a lazy background size check every N writes.
	pruneEveryWrites = 200
)

// maxInMemorySource is the largest file whose bytes are read into memory to
// decode its full image for a thumbnail; ImageIO opens larger files from
// their path. It bounds what a thumbnail pass holds at once to this much per
// worker, and covers camera and phone JPEGs and HEIFs.
var maxInMemorySource int64 = 32 << 20

// Stats summarizes the thumbnail files currently stored on disk.
type Stats struct {
	Files int
	Bytes int64
}

// ErrUseOriginal tells the caller to fall back to the original file URL.
var ErrUseOriginal = errors.New("thumbcache: use original")

// Result holds the thumbnail bytes, optional full-resolution RAW preview bytes
// when a single-preview RAW was already read, and PreviewOnly when a grid
// request returned an instant low-res EXIF preview that should be upgraded to
// 512px in the background.
type Result struct {
	Data        []byte
	FullPreview []byte
	PreviewOnly bool
}

// Cache stores JPEG thumbnails on local disk, keyed by path, size, mtime and
// tier, and prunes least-recently-used entries lazily above maxBytes.
type Cache struct {
	dir      string
	maxBytes atomic.Int64
	writes   atomic.Int64
	pruning  atomic.Bool
}

var (
	defaultOnce  sync.Once
	defaultCache *Cache
)

// Default returns the process-wide thumbnail cache under the user's OS cache
// directory (e.g. ~/Library/Caches/com.flintwright.pica/thumbs on macOS).
func Default() *Cache {
	defaultOnce.Do(func() {
		if dir := os.Getenv("PICA_THUMB_CACHE_DIR"); dir != "" {
			defaultCache = New(dir, DefaultMaxBytes)
			return
		}
		base, err := os.UserCacheDir()
		if err != nil || base == "" {
			defaultCache = &Cache{}
			return
		}
		defaultCache = New(filepath.Join(base, "com.flintwright.pica", "thumbs"), DefaultMaxBytes)
	})
	return defaultCache
}

// New creates a Cache rooted at dir with the given byte budget. If dir is
// empty, disk persistence is disabled and only fast in-flight extraction runs.
func New(dir string, maxBytes int64) *Cache {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	c := &Cache{dir: dir}
	c.maxBytes.Store(maxBytes)
	return c
}

// MaxBytes returns the current disk cache budget in bytes.
func (c *Cache) MaxBytes() int64 {
	if c == nil {
		return 0
	}
	return c.maxBytes.Load()
}

// SetMaxBytes updates the disk cache budget in bytes and triggers background
// pruning when the limit is lowered.
func (c *Cache) SetMaxBytes(n int64) {
	if c == nil {
		return
	}
	if n <= 0 {
		n = DefaultMaxBytes
	}
	prev := c.maxBytes.Swap(n)
	if n < prev {
		c.pruneAsync()
	}
}

// Stats scans the cache directory and returns the count and total size of
// cached thumbnail files. Safe to call off the UI thread.
func (c *Cache) Stats() Stats {
	if c == nil || c.dir == "" {
		return Stats{}
	}
	var st Stats
	_ = filepath.WalkDir(c.dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jpg") {
			return nil
		}
		if info, err := d.Info(); err == nil {
			st.Files++
			st.Bytes += info.Size()
		}
		return nil
	})
	return st
}

// Get returns full-quality thumbnail JPEG bytes for path at tier, checking
// the local disk cache first and generating/persisting on miss.
func (c *Cache) Get(path string, tier Tier) (Result, error) {
	return c.get(path, tier, false)
}

// GetFast works like Get, except on a cold TierGrid miss for a JPEG without
// an embedded MPF high-res preview it returns the embedded 160x120 EXIF
// thumbnail immediately with PreviewOnly=true so the grid paints right away
// and the caller can sharpen it via UpgradeGrid in a low-priority pass.
func (c *Cache) GetFast(path string, tier Tier) (Result, error) {
	return c.get(path, tier, tier == TierGrid)
}

// UpgradeGrid builds and persists the crisp 512px TierGrid thumbnail for path.
func (c *Cache) UpgradeGrid(path string) (Result, error) {
	return c.get(path, TierGrid, false)
}

func (c *Cache) get(path string, tier Tier, allowPreview bool) (Result, error) {
	if path == "" {
		return Result{}, ErrUseOriginal
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "svg" || ext == "svgz" {
		return Result{}, ErrUseOriginal
	}
	if folder.IsVideo(path) {
		// A clip's thumbnail is a frame of it, whatever its size; the
		// clip itself is no picture to fall back on.
		clip, err := c.Clip(path, false)
		return Result{Data: clip.Frame}, err
	}

	st, err := os.Stat(path)
	if err != nil {
		return Result{}, err
	}
	if !st.Mode().IsRegular() {
		return Result{}, ErrUseOriginal
	}
	isRAW := rawpreview.Is(path)
	if !isRAW && st.Size() <= smallFileCutoff {
		return Result{}, ErrUseOriginal
	}

	abs := filepath.Clean(path)
	size, modNano := st.Size(), st.ModTime().UnixNano()

	// 1. Check local disk cache first (grid tier satisfies both grid and strip).
	gridKey := cacheKey("g", abs, size, modNano)
	if data, ok := c.readDisk(gridKey); ok {
		return Result{Data: data}, nil
	}
	stripKey := cacheKey(stripTag, abs, size, modNano)
	if tier == TierStrip {
		if data, ok := c.readDisk(stripKey); ok {
			return Result{Data: data}, nil
		}
	} else if allowPreview {
		// If the filmstrip already cached a fast EXIF/TIFF preview on local
		// SSD, paint the grid cell instantaneously and upgrade to 512px in
		// the background upgrade pass.
		if data, ok := c.readDisk(stripKey); ok {
			return Result{Data: data, PreviewOnly: true}, nil
		}
	}

	// 2. Cache miss: extract or generate thumbnail with minimal NAS I/O.
	if isRAW {
		// For Canon CR3 (ISOBMFF/CRX): read only the first 128 KiB to grab the
		// ~16 KB THMB JPEG for strip cells, or seek directly via CTBO to the
		// ~200-350 KB PRVW JPEG for crisp 512px grid thumbnails instead of
		// downloading and demosaicing the 25-45 MB RAW file.
		if ext == "cr3" {
			if tier == TierStrip {
				if thumb, ok := extractCR3StripThumb(abs, StripMinPixels); ok {
					c.writeDisk(stripKey, thumb)
					return Result{Data: thumb}, nil
				}
			} else {
				prvw, thmb := extractCR3GridFast(abs, size, GridMaxPixels, StripMinPixels)
				if len(prvw) > 0 {
					thumb := prvw
					if encoded, err := encodeThumbFromBytes(prvw, GridMaxPixels); err == nil && len(encoded) > 0 {
						thumb = encoded
					}
					c.writeDisk(gridKey, thumb)
					return Result{Data: thumb}, nil
				}
				if allowPreview && len(thmb) > 0 {
					c.writeDisk(stripKey, thmb)
					return Result{Data: thmb, PreviewOnly: true}, nil
				}
			}
		}
		// For Fujifilm RAF, its embedded full-res JPEG is ~4-8 MB; grab the
		// tiny 160x120 EXIF thumbnail from the first 128 KiB for filmstrip
		// cells and instant progressive grid previews.
		if ext == "raf" && (tier == TierStrip || allowPreview) {
			if thumb, ok := extractRAFExifThumb(abs, StripMinPixels); ok {
				c.writeDisk(stripKey, thumb)
				return Result{Data: thumb, PreviewOnly: tier == TierGrid}, nil
			}
		}
		// For the compact 56pt filmstrip on TIFF-based RAWs, try the tiny
		// IFD1 EXIF thumbnail inside the first 128 KiB first (e.g. 6-10 KB at
		// offset 44 KB in Sony ARW) instead of reading the larger preview.
		if tier == TierStrip {
			if thumb, ok := extractTIFFStripThumb(abs, StripMinPixels); ok {
				c.writeDisk(stripKey, thumb)
				return Result{Data: thumb}, nil
			}
		}
		preview, isFull, err := rawpreview.ExtractThumbnail(abs, GridMaxPixels)
		if err == nil {
			thumb := preview
			if encoded, err := encodeThumbFromBytes(preview, GridMaxPixels); err == nil && len(encoded) > 0 {
				thumb = encoded
			}
			c.writeDisk(gridKey, thumb)
			var full []byte
			if isFull {
				full = preview
			}
			return Result{Data: thumb, FullPreview: full}, nil
		}
		// RAW without an embedded preview (e.g. ORF/RW2): fall back to ImageIO.
	}

	isHEIF := ext == "heic" || ext == "heif" || ext == "hif" || ext == "avif"
	if isHEIF && (tier == TierStrip || allowPreview) {
		// Try the container's embedded thmb item via URL without falling back
		// to decoding the multi-megabyte main image.
		if data, side, err := encodeEmbeddedThumbFromFile(abs, GridMaxPixels); err == nil && len(data) > 0 && side >= StripMinPixels {
			if side >= 400 {
				c.writeDisk(gridKey, data)
				return Result{Data: data}, nil
			}
			c.writeDisk(stripKey, data)
			return Result{Data: data, PreviewOnly: tier == TierGrid}, nil
		}
	}

	isJPG := ext == "jpg" || ext == "jpeg" || ext == "jpe"
	if tier == TierStrip && isJPG {
		if thumb, ok := extractJPEGExifThumb(abs, StripMinPixels); ok {
			c.writeDisk(stripKey, thumb)
			return Result{Data: thumb}, nil
		}
	}

	if tier == TierGrid && isJPG {
		// Camera JPEGs (Sony, Canon, Nikon, Fuji, etc.) embed a 250-650 KB
		// Full HD preview via APP2 MPF. Reading only that slice avoids
		// downloading the entire 8-19 MB full-resolution JPEG over SMB.
		mpf, exifThumb := extractJPEGGridFast(abs, size, GridMaxPixels, StripMinPixels)
		if len(mpf) > 0 {
			thumb := mpf
			if encoded, err := encodeThumbFromBytes(mpf, GridMaxPixels); err == nil && len(encoded) > 0 {
				thumb = encoded
			}
			c.writeDisk(gridKey, thumb)
			return Result{Data: thumb}, nil
		}
		if allowPreview && len(exifThumb) > 0 {
			c.writeDisk(stripKey, exifThumb)
			return Result{Data: exifThumb, PreviewOnly: true}, nil
		}
	}

	if tier == TierStrip {
		// Try embedded thumbnail via ImageIO (e.g. HEIC embedded thumb) without
		// forcing a full-image decode unless absent.
		data, side, err := encodeThumbFromFile(abs, GridMaxPixels, false)
		if err == nil && len(data) > 0 {
			if side >= 400 {
				c.writeDisk(gridKey, data)
			} else {
				c.writeDisk(stripKey, data)
			}
			return Result{Data: data}, nil
		}
		if errors.Is(err, ErrUseOriginal) {
			return Result{}, ErrUseOriginal
		}
	}

	data, err := fullImageThumb(abs, size, isRAW)
	if err != nil {
		return Result{}, err
	}
	c.writeDisk(gridKey, data)
	return Result{Data: data}, nil
}

// fullImageThumb decodes the full image of the file at abs into a 512px
// thumbnail. Decoding it takes every byte of the file, so a file of up to
// maxInMemorySource is read with ordinary file reads, which leave it in the
// system's cache for its next reader (see encodeThumbFromFileData). ImageIO
// opens from their path the files it identifies by their name (a RAW with no
// embedded preview, which read as bytes is taken for a plain TIFF), the
// larger ones, and any it could not decode from bytes.
func fullImageThumb(abs string, size int64, isRAW bool) ([]byte, error) {
	if !isRAW && size <= maxInMemorySource {
		if data, _, err := encodeThumbFromFileData(abs, GridMaxPixels); err == nil {
			return data, nil
		}
	}
	data, _, err := encodeThumbFromFile(abs, GridMaxPixels, true)
	return data, err
}

// ReadCached checks only the local disk cache without touching the source
// file's pixel bytes (it still stats path to verify size and mtime).
func (c *Cache) ReadCached(path string, tier Tier) ([]byte, bool) {
	if c == nil || c.dir == "" || path == "" {
		return nil, false
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return nil, false
	}
	abs := filepath.Clean(path)
	size, modNano := st.Size(), st.ModTime().UnixNano()
	if data, ok := c.readDisk(cacheKey("g", abs, size, modNano)); ok {
		return data, true
	}
	if tier == TierStrip {
		if data, ok := c.readDisk(cacheKey(stripTag, abs, size, modNano)); ok {
			return data, true
		}
	}
	return nil, false
}

// SaveFromBytes encodes an already-in-memory preview (such as a RAW file's
// full preview loaded for the stage) to a 512px grid thumbnail and persists it
// to local disk if not already cached, avoiding any re-read of the source file.
func (c *Cache) SaveFromBytes(path string, preview []byte) bool {
	if c == nil || c.dir == "" || path == "" || len(preview) == 0 {
		return false
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	abs := filepath.Clean(path)
	gridKey := cacheKey("g", abs, st.Size(), st.ModTime().UnixNano())
	if _, err := os.Stat(c.filePath(gridKey)); err == nil {
		return false
	}
	thumb := preview
	if encoded, err := encodeThumbFromBytes(preview, GridMaxPixels); err == nil && len(encoded) > 0 {
		thumb = encoded
	}
	c.writeDisk(gridKey, thumb)
	return true
}

// Carry gives the file at to, a copy of the file at from, the thumbnails
// cached for from: its grid thumbnail, and its filmstrip thumbnail or fast
// grid preview. It copies them as they are, decoding nothing and reading
// neither file's bytes, and keeps any to already has. Two files of
// different sizes aren't copies, and carry nothing. It reports whether to
// has a thumbnail from from.
func (c *Cache) Carry(from, to string) bool {
	if c == nil || c.dir == "" || from == "" || to == "" {
		return false
	}
	fst, err := os.Stat(from)
	if err != nil || !fst.Mode().IsRegular() {
		return false
	}
	tst, err := os.Stat(to)
	if err != nil || !tst.Mode().IsRegular() || tst.Size() != fst.Size() {
		return false
	}
	fromAbs, toAbs := filepath.Clean(from), filepath.Clean(to)
	carried := false
	for _, tag := range []string{"g", stripTag} {
		data, ok := c.readDisk(cacheKey(tag, fromAbs, fst.Size(), fst.ModTime().UnixNano()))
		if !ok {
			continue
		}
		key := cacheKey(tag, toAbs, tst.Size(), tst.ModTime().UnixNano())
		if _, err := os.Stat(c.filePath(key)); err != nil {
			c.writeDisk(key, data)
			if _, err := os.Stat(c.filePath(key)); err != nil {
				continue
			}
		}
		carried = true
	}
	return carried
}

// stripTag keys filmstrip thumbnails and fast grid previews. It is s2, not s,
// so thumbnails cached with an EXIF thumbnail's black bars (trimLetterbox)
// are made again; the cache prunes the old files as it fills.
const stripTag = "s2"

func cacheKey(tier, abs string, size, modNano int64) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%d\x00%d", tier, abs, size, modNano)
	return hex.EncodeToString(h.Sum(nil))
}

func (c *Cache) filePath(key string) string {
	return filepath.Join(c.dir, key[:2], key+".jpg")
}

func (c *Cache) readDisk(key string) ([]byte, bool) {
	if c == nil || c.dir == "" {
		return nil, false
	}
	p := c.filePath(key)
	b, err := os.ReadFile(p)
	if err != nil || len(b) == 0 {
		return nil, false
	}
	// Refresh mtime at most once per day so LRU pruning keeps active photos
	// without causing extra SSD writes on every hit.
	if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > 24*time.Hour {
		now := time.Now()
		_ = os.Chtimes(p, now, now)
	}
	return b, true
}

func (c *Cache) writeDisk(key string, data []byte) {
	if c == nil || c.dir == "" || len(data) == 0 {
		return
	}
	p := c.filePath(key)
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, p); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if c.writes.Add(1)%pruneEveryWrites == 0 {
		c.pruneAsync()
	}
}

func (c *Cache) pruneAsync() {
	if c.dir == "" || !c.pruning.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer c.pruning.Store(false)
		c.Prune()
	}()
}

// Clear empties the disk cache immediately by renaming the cache directory
// aside, then removes the old files and reports how many files and bytes
// were deleted. Calling Clear returns as soon as the cache is empty so
// subsequent lookups immediately miss.
func (c *Cache) Clear(onRemoved func(files int, bytes int64)) {
	if c == nil || c.dir == "" {
		if onRemoved != nil {
			onRemoved(0, 0)
		}
		return
	}
	stale := fmt.Sprintf("%s.clearing-%d", c.dir, time.Now().UnixNano())
	if err := os.Rename(c.dir, stale); err != nil {
		if onRemoved != nil {
			onRemoved(0, 0)
		}
		return
	}
	go func() {
		var files int
		var total int64
		_ = filepath.WalkDir(stale, func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			files++
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
			return nil
		})
		_ = os.RemoveAll(stale)
		if onRemoved != nil {
			onRemoved(files, total)
		}
	}()
}

// Prune trims the oldest cached thumbnails when the disk cache exceeds
// maxBytes, bringing usage down to 80% of maxBytes.
func (c *Cache) Prune() {
	if c == nil || c.dir == "" {
		return
	}
	limit := c.maxBytes.Load()
	if limit <= 0 {
		return
	}
	type item struct {
		path string
		size int64
		mod  time.Time
	}
	var items []item
	var total int64
	_ = filepath.WalkDir(c.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jpg") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		total += info.Size()
		items = append(items, item{path: p, size: info.Size(), mod: info.ModTime()})
		return nil
	})
	if total <= limit {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.Before(items[j].mod) })
	target := limit * 4 / 5
	for _, it := range items {
		if total <= target {
			break
		}
		if os.Remove(it.path) == nil {
			total -= it.size
		}
	}
}
