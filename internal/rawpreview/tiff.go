package rawpreview

import (
	"bytes"
	"encoding/binary"
	"io"
)

// TIFF tags this package reads.
const (
	tagStripOffsets    = 0x0111
	tagOrientation     = 0x0112
	tagStripByteCounts = 0x0117
	tagSubIFDs         = 0x014a
	tagJPEGOffset      = 0x0201
	tagJPEGLength      = 0x0202
)

// Bounds on a TIFF's directories, which a damaged or hostile file could
// make endless.
const (
	maxEntries = 1024
	maxIFDs    = 32
)

// tiff reads the directories of a TIFF in r, whose header is at base:
// a RAW file's own, or the EXIF in a JPEG's APP1 segment.
type tiff struct {
	r     io.ReaderAt
	base  int64
	order binary.ByteOrder
	first uint32
}

// openTIFF reads the TIFF header at base in r: its byte order and where its
// first directory is.
func openTIFF(r io.ReaderAt, base int64) (tiff, bool) {
	var h [8]byte
	if n, _ := r.ReadAt(h[:], base); n < len(h) {
		return tiff{}, false
	}
	var order binary.ByteOrder
	switch string(h[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return tiff{}, false
	}
	return tiff{r: r, base: base, order: order, first: order.Uint32(h[4:])}, true
}

// entry is a directory's entry: its value, or where it is, in raw.
type entry struct {
	tag, typ uint16
	count    uint32
	raw      [4]byte
}

// ifd reads the directory at off: its entries and where the next one is.
func (t tiff) ifd(off uint32) ([]entry, uint32, bool) {
	var nb [2]byte
	if off == 0 {
		return nil, 0, false
	}
	if n, _ := t.r.ReadAt(nb[:], t.base+int64(off)); n < len(nb) {
		return nil, 0, false
	}
	count := int(t.order.Uint16(nb[:]))
	if count == 0 || count > maxEntries {
		return nil, 0, false
	}
	buf := make([]byte, count*12+4)
	n, _ := t.r.ReadAt(buf, t.base+int64(off)+2)
	if n < count*12 {
		return nil, 0, false
	}
	out := make([]entry, count)
	for i := range out {
		b := buf[i*12:]
		out[i] = entry{tag: t.order.Uint16(b), typ: t.order.Uint16(b[2:]), count: t.order.Uint32(b[4:])}
		copy(out[i].raw[:], b[8:12])
	}
	var next uint32
	if n >= count*12+4 {
		next = t.order.Uint32(buf[count*12:])
	}
	return out, next, true
}

// uint reads the i-th value of an entry of SHORTs, LONGs or IFD offsets.
func (t tiff) uint(e entry, i uint32) (uint32, bool) {
	var size uint32
	switch e.typ {
	case 3: // SHORT
		size = 2
	case 4, 13: // LONG, IFD
		size = 4
	default:
		return 0, false
	}
	if i >= e.count {
		return 0, false
	}
	var b [4]byte
	if uint64(e.count)*uint64(size) <= 4 {
		copy(b[:], e.raw[i*size:])
	} else if n, _ := t.r.ReadAt(b[:size], t.base+int64(t.order.Uint32(e.raw[:]))+int64(i*size)); n < int(size) {
		return 0, false
	}
	if size == 2 {
		return uint32(t.order.Uint16(b[:])), true
	}
	return t.order.Uint32(b[:]), true
}

// find returns the entry of tag in entries.
func find(entries []entry, tag uint16) (entry, bool) {
	for _, e := range entries {
		if e.tag == tag {
			return e, true
		}
	}
	return entry{}, false
}

// single reads a tag holding one value.
func (t tiff) single(entries []entry, tag uint16) (uint32, bool) {
	e, ok := find(entries, tag)
	if !ok || e.count != 1 {
		return 0, false
	}
	return t.uint(e, 0)
}

// span is where a directory says an image is in the file: its JPEG
// (JPEGInterchangeFormat) or its one strip.
type span struct{ off, length uint32 }

// images returns the images the directories of t point at, IFD0 first, then
// the directories after it and each one's SubIFDs, and IFD0's orientation.
func (t tiff) images() ([]span, uint16) {
	var out []span
	var orientation uint16
	seen := map[uint32]bool{}
	var visit func(off uint32, chain bool)
	visit = func(off uint32, chain bool) {
		for off != 0 && !seen[off] && len(seen) < maxIFDs {
			seen[off] = true
			entries, next, ok := t.ifd(off)
			if !ok {
				return
			}
			if len(seen) == 1 {
				if o, ok := t.single(entries, tagOrientation); ok && o <= 8 {
					orientation = uint16(o)
				}
			}
			if at, ok := t.single(entries, tagJPEGOffset); ok {
				if n, ok := t.single(entries, tagJPEGLength); ok {
					out = append(out, span{at, n})
				}
			}
			if at, ok := t.single(entries, tagStripOffsets); ok {
				if n, ok := t.single(entries, tagStripByteCounts); ok {
					out = append(out, span{at, n})
				}
			}
			if subs, ok := find(entries, tagSubIFDs); ok {
				for i := range min(subs.count, maxIFDs) {
					if sub, ok := t.uint(subs, i); ok {
						visit(sub, false)
					}
				}
			}
			if !chain {
				return
			}
			off = next
		}
	}
	visit(t.first, true)
	return out, orientation
}

// JPEGOrientation reads the orientation the EXIF of the JPEG data says, from
// the first APP1 segment holding EXIF before its image data: 1 to 8, or 0
// when it says none.
func JPEGOrientation(data []byte) uint16 {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return 0
	}
	for i := 2; i+4 <= len(data) && data[i] == 0xff; {
		marker := data[i+1]
		switch {
		case marker == 0xff:
			i++
			continue
		case marker == 0xd9 || marker == 0xda:
			return 0
		}
		n := int(binary.BigEndian.Uint16(data[i+2:]))
		if n < 2 || i+2+n > len(data) {
			return 0
		}
		if body := data[i+4 : i+2+n]; marker == 0xe1 && bytes.HasPrefix(body, []byte("Exif\x00\x00")) {
			t, ok := openTIFF(bytes.NewReader(body[6:]), 0)
			if !ok {
				return 0
			}
			entries, _, ok := t.ifd(t.first)
			if !ok {
				return 0
			}
			if o, ok := t.single(entries, tagOrientation); ok && o <= 8 {
				return uint16(o)
			}
			return 0
		}
		i += 2 + n
	}
	return 0
}
