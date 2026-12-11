// Package rawpreview finds the JPEG a camera embeds in its RAW files, which
// Pica shows in place of decoding the RAW: it is ready at once, and macOS's
// ImageIO misreads the TIFF-based RAW formats when handed their bytes.
// libpica_raw finds it, reading the file's previews in pieces and its sensor
// data not at all (rawengine.ReadEmbeddedPreview); where it finds none it
// reads (the TIFF-based formats RAWmakase doesn't read in pieces), the
// package reads the file's TIFF directories itself (tiff.go), or a RAF's
// header.
package rawpreview

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jiaz/pica/internal/rawengine"
)

// MinSide is the long side, in pixels, a preview needs to stand in for a
// RAW ImageIO reads well: smaller ones show only when there is no other
// way, or while a RAW engine develops the file (EnginePreview).
const MinSide = 2560

// EngineMinSide is the long side, in pixels, a preview needs to show while a
// RAW engine develops the file: the window shows it at the developed photo's
// size, which smaller ones would blur.
const EngineMinSide = 1280

// maxPreview bounds the bytes read for one preview.
const maxPreview = 64 << 20

// headReadBytes is how much of a RAW file is buffered upfront in a single
// read. On SMB/NAS mounts, a single 768 KiB read replaces dozens of tiny
// unbuffered TIFF/EXIF syscalls and still holds the entire embedded preview
// for formats like Sony ARW (~240-540 KB at offset ~200 KB).
const headReadBytes = 768 << 10

// sofScanLimit bounds the initial header read of a candidate JPEG to inspect
// its dimensions and color model without fetching the full stream. Fujifilm
// RAF embedded JPEGs commonly carry >64 KiB of APP1 Exif + XMP before SOF0
// (~76 KiB), so 256 KiB covers them in one pass (already inside headReadBytes).
const sofScanLimit = 256 << 10

// tiffBased are RAW formats built on TIFF, which ImageIO reads as plain
// TIFF without its type, as NSGo hands it a file's bytes: it shows their
// thumbnail, or nothing. Their preview always shows.
var tiffBased = map[string]bool{
	"nef": true, "nrw": true, "arw": true, "srf": true, "sr2": true, "cr2": true, "pef": true,
	"erf": true, "3fr": true, "fff": true, "iiq": true, "dcr": true, "kdc": true, "mos": true,
}

// others are RAW formats ImageIO reads, slowly: their preview shows when it
// is at least MinSide.
var others = map[string]bool{"cr3": true, "raf": true, "dng": true}

func ext(path string) string { return strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")) }

// Is says whether path names a camera RAW file this package looks into.
func Is(path string) bool { e := ext(path); return tiffBased[e] || others[e] }

// ErrNone says a file has no preview to show in its place.
var ErrNone = errors.New("rawpreview: no preview to show")

// Preview returns the JPEG to show for the RAW file at path, turned upright
// as the RAW's orientation says, or ErrNone to show the file itself.
func Preview(path string) ([]byte, error) {
	data, _, err := extract(path, 0, false)
	return data, err
}

// EnginePreview returns the JPEG to show for the RAW file at path while a RAW
// engine develops it: its largest, turned upright, when its long side is
// EngineMinSide or more, so a RAF, CR3 or DNG with a preview smaller than
// MinSide shows at once instead of waiting for ImageIO to develop it. alone
// says whether Preview returns it too; when it doesn't, the file itself is
// the better picture if the engine fails.
func EnginePreview(path string) (data []byte, alone bool, err error) {
	return extract(path, 0, true)
}

// Thumbnail returns the smallest JPEG embedded in the RAW file at path
// whose long side is at least minSide, else its largest, turned upright, or
// ErrNone. ImageIO's thumbnail of a RAW develops the whole RAW, which takes
// up to seconds, so every RAW format's thumbnail comes from its previews.
func Thumbnail(path string, minSide int) ([]byte, error) {
	data, _, err := extract(path, max(minSide, 1), false)
	return data, err
}

// ExtractThumbnail works like Thumbnail and also reports whether the returned
// JPEG is already the full Preview for path (so callers can reuse it for both
// thumbnails and full viewing without re-reading the file).
func ExtractThumbnail(path string, minSide int) (data []byte, isFull bool, err error) {
	return extract(path, max(minSide, 1), false)
}

// prefixReader caches the first chunk of an *os.File in memory so sequential
// and random header reads (TIFF IFDs, EXIF, SOF headers, and previews inside
// the prefix) complete without extra syscalls or SMB round-trips.
type prefixReader struct {
	f    *os.File
	head []byte
	size int64 // -1 until known
	pos  int64
}

func newPrefixReader(f *os.File, prefix int) (*prefixReader, error) {
	buf := make([]byte, prefix)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	size := int64(-1)
	if n < prefix {
		// Reached EOF in one read: we already have the entire file in memory.
		size = int64(n)
	}
	return &prefixReader{f: f, head: buf[:n], size: size}, nil
}

func (r *prefixReader) fileSize() (int64, error) {
	if r.size >= 0 {
		return r.size, nil
	}
	st, err := r.f.Stat()
	if err != nil {
		return 0, err
	}
	r.size = st.Size()
	return r.size, nil
}

func (r *prefixReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.pos < int64(len(r.head)) {
		n := copy(p, r.head[r.pos:])
		r.pos += int64(n)
		return n, nil
	}
	if r.size >= 0 && r.pos >= r.size {
		return 0, io.EOF
	}
	n, err := r.f.ReadAt(p, r.pos)
	r.pos += int64(n)
	return n, err
}

func (r *prefixReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("rawpreview: negative offset")
	}
	if len(p) == 0 {
		return 0, nil
	}
	if off+int64(len(p)) <= int64(len(r.head)) {
		return copy(p, r.head[off:]), nil
	}
	var copied int
	if off < int64(len(r.head)) {
		copied = copy(p, r.head[off:])
		off += int64(copied)
		p = p[copied:]
	}
	if r.size >= 0 && off >= r.size {
		return copied, io.EOF
	}
	n, err := r.f.ReadAt(p, off)
	return copied + n, err
}

func (r *prefixReader) Seek(offset int64, whence int) (int64, error) {
	var base int64
	switch whence {
	case io.SeekStart:
		base = 0
	case io.SeekCurrent:
		base = r.pos
	case io.SeekEnd:
		sz, err := r.fileSize()
		if err != nil {
			return 0, err
		}
		base = sz
	default:
		return 0, errors.New("rawpreview: invalid whence")
	}
	next := base + offset
	if next < 0 {
		return 0, errors.New("rawpreview: negative seek")
	}
	r.pos = next
	return next, nil
}

// readSlice returns an owned byte slice of length n starting at off.
func (r *prefixReader) readSlice(off, n int64) ([]byte, error) {
	if off < 0 || n <= 0 || n > maxPreview {
		return nil, ErrNone
	}
	if off+n <= int64(len(r.head)) {
		out := make([]byte, n)
		copy(out, r.head[off:off+n])
		return out, nil
	}
	sz, err := r.fileSize()
	if err != nil || off+n > sz {
		return nil, ErrNone
	}
	out := make([]byte, n)
	got, err := r.ReadAt(out, off)
	if err != nil && (!errors.Is(err, io.EOF) || int64(got) != n) {
		return nil, err
	}
	if int64(got) != n {
		return nil, ErrNone
	}
	return out, nil
}

// candidate locates an embedded JPEG in the RAW file. data is populated only
// when libpica_raw already read it or after the winner is chosen.
type candidate struct {
	offset int64
	length int64
	side   int
	data   []byte
}

// extract picks a preview from path: the largest when minSide == 0 (full
// Preview), else the smallest with long side >= minSide (or the largest if
// none reaches minSide). It also reports whether the chosen JPEG is eligible
// to serve as the full Preview; with anySize, a full Preview not eligible
// comes back too when its long side is EngineMinSide or more.
func extract(path string, minSide int, anySize bool) ([]byte, bool, error) {
	e := ext(path)
	if !tiffBased[e] && !others[e] {
		return nil, false, ErrNone
	}
	chosen, largest, ori, ok := engineCandidate(path, minSide)
	var rs *prefixReader
	if !ok {
		f, err := os.Open(path)
		if err != nil {
			return nil, false, err
		}
		defer f.Close()
		if rs, err = newPrefixReader(f, headReadBytes); err != nil {
			return nil, false, err
		}
		if chosen, largest, ori, ok = ownCandidate(rs, e, minSide); !ok {
			return nil, false, ErrNone
		}
	}
	fullEligible := largest && (tiffBased[e] || chosen.side >= MinSide)
	if minSide == 0 && !fullEligible && (!anySize || chosen.side < EngineMinSide) {
		return nil, false, ErrNone
	}

	data := chosen.data
	if data == nil {
		var err error
		data, err = rs.readSlice(chosen.offset, chosen.length)
		if err != nil {
			return nil, false, err
		}
		if len(data) < 3 || data[0] != 0xff || data[1] != 0xd8 {
			return nil, false, ErrNone
		}
	}
	if ori > 1 && ori <= 8 {
		data = WithOrientation(data, ori)
	}
	return data, fullEligible, nil
}

// engineCandidate is the preview libpica_raw reads from the RAW at path: its
// largest when minSide is 0, else the smallest whose long side is minSide or
// more (its largest when none is), with whether it is the largest and the
// RAW's orientation. ok is false when it reads none in color, or the library
// isn't there.
func engineCandidate(path string, minSide int) (c candidate, largest bool, ori uint16, ok bool) {
	p, err := rawengine.ReadEmbeddedPreview(path, minSide)
	if err != nil || len(p.Data) < 3 || p.Data[0] != 0xff || p.Data[1] != 0xd8 {
		return candidate{}, false, 0, false
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(p.Data))
	if err != nil || cfg.ColorModel == color.GrayModel {
		return candidate{}, false, 0, false
	}
	return candidate{side: max(cfg.Width, cfg.Height), data: p.Data}, p.Largest, p.Orientation, true
}

// ownCandidate is the preview the package finds itself in a TIFF-based RAW
// or a RAF, chosen as engineCandidate's is.
func ownCandidate(rs *prefixReader, e string, minSide int) (c candidate, largest bool, ori uint16, ok bool) {
	var list []candidate
	if e == "raf" {
		if c, ok := rafCandidate(rs); ok {
			list = append(list, c)
			ori = rafOrientation(rs, c)
		}
	} else {
		list, ori = tiffCandidates(rs)
	}
	if len(list) == 0 {
		return candidate{}, false, 0, false
	}

	// Track the largest candidate to know whether a thumbnail pick is also
	// the full preview.
	largestIdx := 0
	for i := 1; i < len(list); i++ {
		if list[i].side > list[largestIdx].side {
			largestIdx = i
		}
	}

	pickIdx := largestIdx
	if minSide > 0 {
		pickIdx = -1
		best := 0
		for i, c := range list {
			better := pickIdx < 0 ||
				(best >= minSide && c.side >= minSide && c.side < best) ||
				(best < minSide && c.side > best)
			if better {
				pickIdx, best = i, c.side
			}
		}
	}
	return list[pickIdx], pickIdx == largestIdx, ori, true
}

// decodeJPEGConfigAt inspects the JPEG header starting at off (bounded by
// length), expanding the header window if large APPn metadata pushes SOF past
// sofScanLimit.
func decodeJPEGConfigAt(rs *prefixReader, off, length int64) (image.Config, error) {
	for _, limit := range []int64{sofScanLimit, 1 << 20} {
		win := min(length, limit)
		hdr := make([]byte, win)
		n, err := rs.ReadAt(hdr, off)
		if n < 4 || (err != nil && !errors.Is(err, io.EOF)) {
			return image.Config{}, ErrNone
		}
		hdr = hdr[:n]
		if hdr[0] != 0xff || hdr[1] != 0xd8 {
			return image.Config{}, ErrNone
		}
		cfg, derr := jpeg.DecodeConfig(bytes.NewReader(hdr))
		if derr == nil {
			return cfg, nil
		}
		if win >= length || (!errors.Is(derr, io.EOF) && !errors.Is(derr, io.ErrUnexpectedEOF)) {
			return image.Config{}, derr
		}
	}
	return image.Config{}, ErrNone
}

// tiffCandidates reads a TIFF-based RAW's directories (getting its
// orientation at the same time) and inspects each JPEG they point at by its
// header, reading no preview's data until one is chosen.
func tiffCandidates(rs *prefixReader) ([]candidate, uint16) {
	t, ok := openTIFF(rs, 0)
	if !ok {
		return nil, 0
	}
	spans, ori := t.images()
	seen := map[span]bool{}
	var out []candidate
	for _, sp := range spans {
		if sp.off == 0 || sp.length == 0 || int64(sp.length) > maxPreview || seen[sp] {
			continue
		}
		seen[sp] = true
		cfg, err := decodeJPEGConfigAt(rs, int64(sp.off), int64(sp.length))
		if err != nil || cfg.ColorModel == color.GrayModel {
			continue
		}
		out = append(out, candidate{
			offset: int64(sp.off),
			length: int64(sp.length),
			side:   max(cfg.Width, cfg.Height),
		})
	}
	return out, ori
}

// rafOrientation reads a RAF's orientation from the EXIF of its JPEG, c,
// which is the RAF's own.
func rafOrientation(rs *prefixReader, c candidate) uint16 {
	hdr := make([]byte, min(c.length, sofScanLimit))
	n, err := rs.ReadAt(hdr, c.offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0
	}
	return JPEGOrientation(hdr[:n])
}

// rafCandidate locates the JPEG a Fujifilm RAF file's header points at.
func rafCandidate(rs *prefixReader) (candidate, bool) {
	if len(rs.head) < 92 || !bytes.HasPrefix(rs.head, []byte("FUJIFILMCCD-RAW")) {
		return candidate{}, false
	}
	off := int64(binary.BigEndian.Uint32(rs.head[84:]))
	n := int64(binary.BigEndian.Uint32(rs.head[88:]))
	if n <= 0 || n > maxPreview {
		return candidate{}, false
	}
	sz, err := rs.fileSize()
	if err != nil || off+n > sz {
		return candidate{}, false
	}
	cfg, err := decodeJPEGConfigAt(rs, off, n)
	if err != nil || cfg.ColorModel == color.GrayModel {
		return candidate{}, false
	}
	return candidate{offset: off, length: n, side: max(cfg.Width, cfg.Height)}, true
}

// WithOrientation returns the JPEG data with an EXIF segment ahead of its
// others saying orientation o, which ImageIO turns it upright by: a
// camera's preview or embedded thumbnail is stored as the sensor saw it, and
// only the main file's EXIF says how the camera was held.
func WithOrientation(data []byte, o uint16) []byte {
	if o <= 1 || o > 8 || len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		return data
	}
	// A little-endian TIFF with one IFD of one entry: Orientation, SHORT.
	tiff := []byte("II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00")
	tiff = binary.LittleEndian.AppendUint16(tiff, o)
	tiff = append(tiff, 0, 0, 0, 0, 0, 0) // value padding, then no next IFD
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	out := make([]byte, 0, len(data)+len(app1)+4)
	out = append(out, 0xff, 0xd8, 0xff, 0xe1)
	out = binary.BigEndian.AppendUint16(out, uint16(len(app1)+2))
	out = append(out, app1...)
	return append(out, data[2:]...)
}
