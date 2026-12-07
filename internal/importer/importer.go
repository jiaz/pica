// Package importer scans camera cards and folders into grouped photo and video
// items, plans dated destinations without overwriting existing files, copies
// and verifies files one at a time, and keeps an append-only import history.
package importer

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/jiaz/pica/internal/folder"
)

const (
	// fingerprintSpan is the number of bytes hashed from each end of a file.
	// Files smaller than 2*fingerprintSpan are hashed in full without overlap.
	fingerprintSpan = 64 << 10

	fingerprintDomain = "pica-fp/1\x00"
)

var (
	// ErrVerifyMismatch reports that a copied file's read-back SHA-256 did not
	// match the SHA-256 of the bytes read from the source.
	ErrVerifyMismatch = errors.New("importer: verification checksum mismatch")
	// ErrNoSpace reports that a destination ran out of free space.
	ErrNoSpace = errors.New("importer: no space left on device")
	// ErrSourceGone reports that the source root became unavailable mid-run.
	ErrSourceGone = errors.New("importer: source folder is no longer available")
	// ErrDestGone reports that a destination root became unavailable mid-run.
	ErrDestGone = errors.New("importer: destination folder is no longer available")
)

var videoExtensions = map[string]bool{
	"mp4":  true,
	"mov":  true,
	"m4v":  true,
	"mts":  true,
	"m2ts": true,
	"avi":  true,
	"mxf":  true,
	"crm":  true,
}

var mp4DurationExtensions = map[string]bool{
	"mp4": true,
	"mov": true,
	"m4v": true,
}

// IsPhoto reports whether name has a still image extension accepted by folder.Supported.
func IsPhoto(name string) bool {
	return folder.Supported(name)
}

// IsVideo reports whether name has a supported camera video extension.
func IsVideo(name string) bool {
	return videoExtensions[lowerExt(name)]
}

func hasMP4Duration(name string) bool {
	return mp4DurationExtensions[lowerExt(name)]
}

func lowerExt(name string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
}

// Fingerprint identifies a file by its size, its first 64 KiB, and its last
// 64 KiB (the whole file when smaller than 128 KiB).
type Fingerprint [32]byte

// String returns the fingerprint as 64 lowercase hexadecimal characters.
func (f Fingerprint) String() string {
	return hex.EncodeToString(f[:])
}

// IsZero reports whether f is the zero fingerprint.
func (f Fingerprint) IsZero() bool {
	return f == (Fingerprint{})
}

// ParseFingerprint parses a 64-character hexadecimal fingerprint.
func ParseFingerprint(s string) (Fingerprint, error) {
	if len(s) != len(Fingerprint{})*2 {
		return Fingerprint{}, fmt.Errorf("importer: invalid fingerprint length %d", len(s))
	}
	raw, err := hex.DecodeString(s)
	if err != nil {
		return Fingerprint{}, fmt.Errorf("importer: invalid fingerprint: %w", err)
	}
	return Fingerprint(raw), nil
}

// FileFingerprint computes the fingerprint of the file at path.
func FileFingerprint(path string) (Fingerprint, error) {
	return fingerprintPath(osFS{}, path, nil)
}

func fingerprintPath(fsys fileSystem, path string, buf []byte) (Fingerprint, error) {
	f, err := fsys.Open(path)
	if err != nil {
		return Fingerprint{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Fingerprint{}, err
	}
	return fingerprintReader(f, st.Size(), buf)
}

func fingerprintReader(r io.ReaderAt, size int64, buf []byte) (Fingerprint, error) {
	if size < 0 {
		return Fingerprint{}, fmt.Errorf("importer: negative file size %d", size)
	}
	h := sha256.New()
	_, _ = io.WriteString(h, fingerprintDomain)
	var sizeBuf [8]byte
	binary.LittleEndian.PutUint64(sizeBuf[:], uint64(size))
	h.Write(sizeBuf[:])

	head := min(size, fingerprintSpan)
	tail := min(size-head, fingerprintSpan)
	need := int(head + tail)
	if need > 0 {
		if cap(buf) < need {
			buf = make([]byte, need)
		} else {
			buf = buf[:need]
		}
		if head > 0 {
			if err := readFullAt(r, buf[:head], 0); err != nil {
				return Fingerprint{}, err
			}
		}
		if tail > 0 {
			if err := readFullAt(r, buf[head:], size-tail); err != nil {
				return Fingerprint{}, err
			}
		}
		h.Write(buf)
	}
	return Fingerprint(h.Sum(nil)), nil
}

func readFullAt(r io.ReaderAt, p []byte, off int64) error {
	var done int
	for done < len(p) {
		n, err := r.ReadAt(p[done:], off+int64(done))
		done += n
		if err != nil {
			if errors.Is(err, io.EOF) {
				if done == len(p) {
					return nil
				}
				return io.ErrUnexpectedEOF
			}
			return err
		}
		if n == 0 {
			return io.ErrUnexpectedEOF
		}
	}
	return nil
}

// Day is a calendar day with no time zone attached.
type Day struct {
	Year  int
	Month time.Month
	Day   int
}

// DayOf returns t's calendar day in t's own location, without time zone conversion.
func DayOf(t time.Time) Day {
	if t.IsZero() {
		return Day{}
	}
	y, m, d := t.Date()
	return Day{Year: y, Month: m, Day: d}
}

// IsZero reports whether d is the zero Day.
func (d Day) IsZero() bool {
	return d == (Day{})
}

// String formats d as YYYY-MM-DD.
func (d Day) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

// YearString formats d's year as YYYY.
func (d Day) YearString() string {
	return fmt.Sprintf("%04d", d.Year)
}

// Time returns midnight on d in UTC, suitable for weekday and header formatting
// without shifting the calendar date.
func (d Day) Time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// Compare returns -1, 0, or +1 as d is before, equal to, or after other.
func (d Day) Compare(other Day) int {
	if d.Year != other.Year {
		if d.Year < other.Year {
			return -1
		}
		return 1
	}
	if d.Month != other.Month {
		if d.Month < other.Month {
			return -1
		}
		return 1
	}
	if d.Day != other.Day {
		if d.Day < other.Day {
			return -1
		}
		return 1
	}
	return 0
}

// ItemKind identifies whether a scanned tile holds a photo or a video clip.
type ItemKind uint8

const (
	KindPhoto ItemKind = iota
	KindVideo
)

// String returns "photo" or "video".
func (k ItemKind) String() string {
	switch k {
	case KindPhoto:
		return "photo"
	case KindVideo:
		return "video"
	default:
		return fmt.Sprintf("ItemKind(%d)", k)
	}
}

// FileRole identifies the role of a file inside an Item.
type FileRole uint8

const (
	RoleRAW FileRole = iota
	RoleProcessed
	RoleVideo
	RoleSidecar
)

// IsSidecar reports whether r is a sidecar role that travels with its main file.
func (r FileRole) IsSidecar() bool {
	return r == RoleSidecar
}

// File describes one file on the source belonging to an Item.
type File struct {
	Path        string
	Name        string
	RelDir      string // directory relative to scan root; "" at root
	Role        FileRole
	Size        int64
	ModTime     time.Time
	Fingerprint Fingerprint
}

// Item is one tile in the import browser: a photo (optionally paired RAW +
// JPEG/HEIF) or a video clip, together with its same-directory sidecars.
type Item struct {
	Kind      ItemKind
	Name      string        // main file's base name
	Dir       string        // full source directory containing this item's files
	RelDir    string        // directory relative to scan root; "" at root
	Taken     time.Time     // EXIF wall clock for photos when present; local mtime otherwise
	Day       Day           // calendar day of Taken without time zone conversion
	Duration  time.Duration // video length from moov/mvhd; 0 if unavailable or photo
	ThumbPath string        // video camera thumbnail path (THMBNL/<stem>T01.JPG or .THM)
	Files     []File        // main file(s) first (RAW, Processed, or Video), then sidecars
}

// Main returns the item's primary file (RAW before processed in a pair, or the
// video clip), or a zero File if Files is empty.
func (it Item) Main() File {
	if len(it.Files) == 0 {
		return File{}
	}
	return it.Files[0]
}

// Fingerprint returns the fingerprint of the item's main file.
func (it Item) Fingerprint() Fingerprint {
	return it.Main().Fingerprint
}

// Size returns the combined byte size of all files in the item.
func (it Item) Size() int64 {
	var total int64
	for _, f := range it.Files {
		total += f.Size
	}
	return total
}

// HasRole reports whether any file in the item has role r.
func (it Item) HasRole(r FileRole) bool {
	for _, f := range it.Files {
		if f.Role == r {
			return true
		}
	}
	return false
}

// IsPair reports whether the item is a grouped RAW + JPEG/HEIF photo pair.
func (it Item) IsPair() bool {
	return it.Kind == KindPhoto && it.HasRole(RoleRAW) && it.HasRole(RoleProcessed)
}

// LayoutKind controls how imported files are organized beneath a destination.
type LayoutKind uint8

const (
	// LayoutYearDate organizes files into YYYY/YYYY-MM-DD (e.g. 2026/2026-12-06).
	LayoutYearDate LayoutKind = iota
	// LayoutDate organizes files into YYYY-MM-DD (e.g. 2026-12-06).
	LayoutDate
	// LayoutFolder puts every file into one named folder.
	LayoutFolder
)

// Layout chooses the subfolder beneath a destination for an item's day.
type Layout struct {
	Kind       LayoutKind
	FolderName string // used when Kind == LayoutFolder
}

// Subdir returns the relative subfolder for day under this layout.
func (l Layout) Subdir(day Day) string {
	switch l.Kind {
	case LayoutDate:
		return day.String()
	case LayoutFolder:
		return strings.Trim(strings.TrimSpace(l.FolderName), `/\`)
	default:
		return filepath.Join(day.YearString(), day.String())
	}
}

// Destinations names the destination roots for photos and videos.
type Destinations struct {
	Photos string
	Videos string // empty means with the photos
}

// For returns the destination root for kind.
func (d Destinations) For(kind ItemKind) string {
	if kind == KindVideo && d.Videos != "" {
		return d.Videos
	}
	return d.Photos
}

// Status reports whether a planned file needs copying.
type Status uint8

const (
	StatusNew Status = iota
	StatusAlreadyImported
	StatusAlreadyThere
)

// String returns a short name for s.
func (s Status) String() string {
	switch s {
	case StatusNew:
		return "new"
	case StatusAlreadyImported:
		return "already_imported"
	case StatusAlreadyThere:
		return "already_there"
	default:
		return fmt.Sprintf("Status(%d)", s)
	}
}
