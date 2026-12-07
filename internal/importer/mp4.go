package importer

import (
	"encoding/binary"
	"io"
	"math"
	"time"
)

const (
	maxBoxesPerLevel = 4096
	maxDurationSecs  = uint64(math.MaxInt64 / time.Second)
)

// readMP4Duration reads a clip's length from the moov/mvhd box of an MP4, MOV,
// or M4V file using random-access seeks so multi-gigabyte mdat boxes before
// moov are skipped without reading their bytes. It returns 0 when the file has
// no valid moov/mvhd box.
func readMP4Duration(r io.ReaderAt, size int64) time.Duration {
	if size < 16 {
		return 0
	}
	moovStart, moovEnd, ok := findBox(r, 0, size, [4]byte{'m', 'o', 'o', 'v'})
	if !ok {
		return 0
	}
	mvhdStart, mvhdEnd, ok := findBox(r, moovStart, moovEnd, [4]byte{'m', 'v', 'h', 'd'})
	if !ok {
		return 0
	}
	return parseMVHD(r, mvhdStart, mvhdEnd)
}

// findBox scans sequential ISO BMFF / QuickTime boxes in [start, end) and
// returns the payload byte range [payloadStart, boxEnd) of the first box with
// the given 4-byte type.
func findBox(r io.ReaderAt, start, end int64, want [4]byte) (int64, int64, bool) {
	var hdr [16]byte
	off := start
	for range maxBoxesPerLevel {
		if end-off < 8 {
			return 0, 0, false
		}
		if err := readFullAt(r, hdr[:8], off); err != nil {
			return 0, 0, false
		}
		size32 := binary.BigEndian.Uint32(hdr[0:4])
		var typ [4]byte
		copy(typ[:], hdr[4:8])

		var headerSize int64 = 8
		var boxSize int64
		switch size32 {
		case 0:
			// Extends to the end of the enclosing container or file.
			boxSize = end - off
		case 1:
			// 64-bit extended size (common for mdat > 4 GiB).
			if end-off < 16 {
				return 0, 0, false
			}
			if err := readFullAt(r, hdr[8:16], off+8); err != nil {
				return 0, 0, false
			}
			ext := binary.BigEndian.Uint64(hdr[8:16])
			headerSize = 16
			if ext < 16 || ext > uint64(end-off) {
				return 0, 0, false
			}
			boxSize = int64(ext)
		default:
			if size32 < 8 || uint64(size32) > uint64(end-off) {
				return 0, 0, false
			}
			boxSize = int64(size32)
		}

		boxEnd := off + boxSize
		if typ == want {
			return off + headerSize, boxEnd, true
		}
		off = boxEnd
	}
	return 0, 0, false
}

func parseMVHD(r io.ReaderAt, start, end int64) time.Duration {
	avail := end - start
	if avail < 20 {
		return 0
	}
	toRead := min(avail, int64(32))
	var buf [32]byte
	if err := readFullAt(r, buf[:toRead], start); err != nil {
		return 0
	}
	version := buf[0]
	var timescale uint32
	var duration uint64
	switch version {
	case 0:
		timescale = binary.BigEndian.Uint32(buf[12:16])
		d := binary.BigEndian.Uint32(buf[16:20])
		if d == math.MaxUint32 {
			return 0
		}
		duration = uint64(d)
	case 1:
		if toRead < 32 {
			return 0
		}
		timescale = binary.BigEndian.Uint32(buf[20:24])
		duration = binary.BigEndian.Uint64(buf[24:32])
		if duration == math.MaxUint64 {
			return 0
		}
	default:
		return 0
	}
	if timescale == 0 || duration == 0 {
		return 0
	}
	ts := uint64(timescale)
	secs := duration / ts
	if secs > maxDurationSecs {
		return 0
	}
	rem := duration % ts
	ns := secs*uint64(time.Second) + (rem*uint64(time.Second))/ts
	if ns > math.MaxInt64 {
		return 0
	}
	return time.Duration(ns)
}
