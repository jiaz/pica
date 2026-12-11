package meta

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"sort"
	"strings"
	"unicode/utf16"
)

// maxProfile bounds the bytes read for one embedded profile, or for the
// HEIF metadata that holds it; real ones are a few kilobytes, a printer's
// a few megabytes.
const maxProfile = 16 << 20

var be = binary.BigEndian

// colorProfile names the color space a photo's file says its pixels are
// in: its embedded ICC profile's description ("Display P3", "Adobe RGB
// (1998)"), or the color primaries a HEIC, AVIF or PNG names instead, or
// sRGB for a PNG that says it is. A file that says none of these, or
// whose format this reader doesn't know, gives "".
func colorProfile(r io.ReadSeeker) string {
	var head [16]byte
	n, _ := io.ReadFull(r, head[:])
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return ""
	}
	h := head[:n]
	switch {
	case bytes.HasPrefix(h, []byte{0xff, 0xd8}):
		return iccName(jpegProfile(r))
	case bytes.HasPrefix(h, []byte("\x89PNG\r\n\x1a\n")):
		return pngProfile(r)
	case len(h) >= 12 && string(h[:4]) == "RIFF" && string(h[8:12]) == "WEBP":
		return iccName(webpProfile(r))
	case len(h) >= 8 && string(h[4:8]) == "ftyp":
		return heifProfile(r)
	case bytes.HasPrefix(h, []byte("II*\x00")):
		return iccName(tiffProfile(r, binary.LittleEndian))
	case bytes.HasPrefix(h, []byte("MM\x00*")):
		return iccName(tiffProfile(r, binary.BigEndian))
	}
	return ""
}

// read reads n bytes at the reader's offset, or nil when it can't.
func read(r io.Reader, n int64) []byte {
	if n < 0 || n > maxProfile {
		return nil
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil
	}
	return b
}

func skip(r io.Seeker, n int64) bool {
	_, err := r.Seek(n, io.SeekCurrent)
	return err == nil
}

// jpegProfile joins a JPEG's APP2 ICC_PROFILE segments, which split a
// profile over 64 KB into numbered chunks, in their order.
func jpegProfile(r io.ReadSeeker) []byte {
	chunks := map[byte][]byte{}
	if !skip(r, 2) { // SOI
		return nil
	}
	for {
		var m [2]byte
		if _, err := io.ReadFull(r, m[:]); err != nil || m[0] != 0xff {
			break
		}
		for m[1] == 0xff { // fill bytes before a marker
			if _, err := io.ReadFull(r, m[1:]); err != nil {
				return nil
			}
		}
		marker := m[1]
		if marker == 0xda || marker == 0xd9 { // the image data, or its end: no more headers
			break
		}
		if marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) { // markers without a length
			continue
		}
		var l [2]byte
		if _, err := io.ReadFull(r, l[:]); err != nil {
			break
		}
		size := int64(be.Uint16(l[:])) - 2
		if size < 0 {
			break
		}
		if marker != 0xe2 {
			if !skip(r, size) {
				break
			}
			continue
		}
		seg := read(r, size)
		if seg == nil {
			break
		}
		if body, ok := bytes.CutPrefix(seg, []byte("ICC_PROFILE\x00")); ok && len(body) >= 2 {
			chunks[body[0]] = body[2:]
		}
	}
	seqs := make([]int, 0, len(chunks))
	for s := range chunks {
		seqs = append(seqs, int(s))
	}
	sort.Ints(seqs)
	var p []byte
	for _, s := range seqs {
		p = append(p, chunks[byte(s)]...)
	}
	return p
}

// pngProfile names a PNG's color space from the chunks before its image
// data: cICP's primaries, which the PNG specification puts before the
// others, else iCCP's profile, else sRGB's.
func pngProfile(r io.ReadSeeker) string {
	if !skip(r, 8) {
		return ""
	}
	var cicp, icc string
	var srgb bool
	for done := false; !done; {
		var h [8]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			break
		}
		size := int64(be.Uint32(h[:4]))
		switch string(h[4:]) {
		case "IDAT", "IEND":
			done = true
			continue
		case "cICP", "iCCP":
			data := read(r, size)
			if data == nil {
				return ""
			}
			if string(h[4:]) == "iCCP" {
				icc = iccName(inflateICCP(data))
			} else if len(data) >= 2 {
				cicp = primariesName(uint16(data[0]), uint16(data[1]))
			}
		case "sRGB":
			srgb = true
			if !skip(r, size) {
				done = true
			}
		default:
			if !skip(r, size) {
				done = true
			}
		}
		if !skip(r, 4) { // the CRC
			break
		}
	}
	switch {
	case cicp != "":
		return cicp
	case icc != "":
		return icc
	case srgb:
		return srgbName
	}
	return ""
}

// inflateICCP reads an iCCP chunk's profile: after a name of 1–79 bytes
// and its NUL, the compression method, 0 for zlib, and the compressed
// profile.
func inflateICCP(data []byte) []byte {
	name := bytes.IndexByte(data, 0)
	if name < 1 || name+2 > len(data) || data[name+1] != 0 {
		return nil
	}
	z, err := zlib.NewReader(bytes.NewReader(data[name+2:]))
	if err != nil {
		return nil
	}
	p, err := io.ReadAll(io.LimitReader(z, maxProfile))
	if err != nil {
		return nil
	}
	return p
}

// webpProfile reads an extended WebP's ICCP chunk.
func webpProfile(r io.ReadSeeker) []byte {
	if !skip(r, 12) {
		return nil
	}
	for {
		var h [8]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return nil
		}
		size := int64(binary.LittleEndian.Uint32(h[4:]))
		if string(h[:4]) == "ICCP" {
			return read(r, size)
		}
		if !skip(r, size+size&1) { // chunks are padded to an even size
			return nil
		}
	}
}

// tiffProfile reads the ICC profile in a TIFF's first IFD (tag 34675),
// where RAW formats built on TIFF keep it too.
func tiffProfile(r io.ReadSeeker, order binary.ByteOrder) []byte {
	var h [8]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return nil
	}
	if _, err := r.Seek(int64(order.Uint32(h[4:])), io.SeekStart); err != nil {
		return nil
	}
	var c [2]byte
	if _, err := io.ReadFull(r, c[:]); err != nil {
		return nil
	}
	entries := read(r, int64(order.Uint16(c[:]))*12)
	for e := entries; len(e) >= 12; e = e[12:] {
		if order.Uint16(e) != 0x8773 {
			continue
		}
		size := int64(order.Uint32(e[4:8]))
		if size <= 4 {
			return nil
		}
		if _, err := r.Seek(int64(order.Uint32(e[8:12])), io.SeekStart); err != nil {
			return nil
		}
		return read(r, size)
	}
	return nil
}

// box is an ISO base media file box: its type and what it holds.
type box struct {
	typ  string
	body []byte
}

// boxes splits b into the boxes it holds.
func boxes(b []byte) []box {
	var out []box
	for len(b) >= 8 {
		size, typ, head := uint64(be.Uint32(b)), string(b[4:8]), uint64(8)
		switch size {
		case 0:
			size = uint64(len(b))
		case 1:
			if len(b) < 16 {
				return out
			}
			size, head = be.Uint64(b[8:]), 16
		}
		if size < head || size > uint64(len(b)) {
			return out
		}
		out = append(out, box{typ, b[head:size]})
		b = b[size:]
	}
	return out
}

// heifProfile names the color space of a HEIC or AVIF file's primary
// image: from its colr property's ICC profile, else the primaries its
// nclx one names.
func heifProfile(r io.ReadSeeker) string {
	meta := heifMeta(r)
	if len(meta) < 4 {
		return ""
	}
	primary, hasPrimary := uint32(0), false
	var props []box
	var assoc map[uint32][]int
	for _, b := range boxes(meta[4:]) { // after the full box's version and flags
		switch b.typ {
		case "pitm":
			if len(b.body) >= 6 && b.body[0] == 0 {
				primary, hasPrimary = uint32(be.Uint16(b.body[4:])), true
			} else if len(b.body) >= 8 {
				primary, hasPrimary = be.Uint32(b.body[4:]), true
			}
		case "iprp":
			for _, c := range boxes(b.body) {
				switch c.typ {
				case "ipco":
					props = boxes(c.body)
				case "ipma":
					assoc = associations(c.body)
				}
			}
		}
	}
	var colrs []box
	if indexes, ok := assoc[primary]; ok && hasPrimary {
		for _, i := range indexes {
			if i >= 1 && i <= len(props) && props[i-1].typ == "colr" {
				colrs = append(colrs, props[i-1])
			}
		}
	}
	if colrs == nil {
		for _, p := range props {
			if p.typ == "colr" {
				colrs = append(colrs, p)
			}
		}
	}
	var nclx string
	for _, c := range colrs {
		if len(c.body) < 4 {
			continue
		}
		switch string(c.body[:4]) {
		case "prof", "rICC":
			if name := iccName(c.body[4:]); name != "" {
				return name
			}
		case "nclx":
			if nclx == "" && len(c.body) >= 8 {
				nclx = primariesName(be.Uint16(c.body[4:]), be.Uint16(c.body[6:]))
			}
		}
	}
	return nclx
}

// heifMeta reads the body of the file's top-level meta box, skipping the
// boxes around it.
func heifMeta(r io.ReadSeeker) []byte {
	for {
		var h [8]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return nil
		}
		size, head := int64(be.Uint32(h[:4])), int64(8)
		switch size {
		case 0: // to the end of the file
			if string(h[4:]) != "meta" {
				return nil
			}
			b, _ := io.ReadAll(io.LimitReader(r, maxProfile))
			return b
		case 1:
			var l [8]byte
			if _, err := io.ReadFull(r, l[:]); err != nil {
				return nil
			}
			size, head = int64(be.Uint64(l[:])), 16
		}
		if size < head {
			return nil
		}
		if string(h[4:]) == "meta" {
			return read(r, size-head)
		}
		if !skip(r, size-head) {
			return nil
		}
	}
}

// associations reads an ipma box: each item's properties, as 1-based
// indexes into ipco.
func associations(b []byte) map[uint32][]int {
	if len(b) < 8 {
		return nil
	}
	version, wide := b[0], b[3]&1 != 0
	n := be.Uint32(b[4:])
	b = b[8:]
	out := map[uint32][]int{}
	for ; n > 0; n-- {
		var item uint32
		if version < 1 {
			if len(b) < 3 {
				return out
			}
			item, b = uint32(be.Uint16(b)), b[2:]
		} else {
			if len(b) < 5 {
				return out
			}
			item, b = be.Uint32(b), b[4:]
		}
		count := int(b[0])
		b = b[1:]
		for ; count > 0; count-- {
			if wide {
				if len(b) < 2 {
					return out
				}
				out[item] = append(out[item], int(be.Uint16(b)&0x7fff))
				b = b[2:]
			} else {
				if len(b) < 1 {
					return out
				}
				out[item] = append(out[item], int(b[0]&0x7f))
				b = b[1:]
			}
		}
	}
	return out
}

// srgbName is what sRGB's profile calls itself.
const srgbName = "sRGB IEC61966-2.1"

// primariesName names the color space of an nclx colr's or a PNG cICP's
// primaries and transfer characteristics (ITU-T H.273's code points), as
// ColorSync names its profiles; "" for ones it doesn't name.
func primariesName(primaries, transfer uint16) string {
	hdr := map[uint16]string{16: " PQ", 18: " HLG"}[transfer]
	switch primaries {
	case 1:
		if transfer == 13 {
			return srgbName
		}
		return "Rec. ITU-R BT.709"
	case 9:
		if hdr != "" {
			return "Rec. ITU-R BT.2100" + hdr
		}
		return "Rec. ITU-R BT.2020"
	case 11:
		return "DCI-P3"
	case 12:
		return "Display P3" + hdr
	}
	return ""
}

// iccName reads an ICC profile's description: its desc tag, which
// version 2 profiles write as ASCII (textDescriptionType) and version 4
// ones as localized UTF-16 (multiLocalizedUnicodeType), of which it
// takes the English.
func iccName(p []byte) string {
	if len(p) < 132 || string(p[36:40]) != "acsp" {
		return ""
	}
	n := be.Uint32(p[128:])
	table := p[132:]
	for ; n > 0 && len(table) >= 12; n, table = n-1, table[12:] {
		if string(table[:4]) != "desc" {
			continue
		}
		off, size := uint64(be.Uint32(table[4:])), uint64(be.Uint32(table[8:]))
		if off+size > uint64(len(p)) || size < 12 {
			return ""
		}
		return clean(tagText(p[off : off+size]))
	}
	return ""
}

func tagText(t []byte) string {
	switch string(t[:4]) {
	case "desc":
		count := uint64(be.Uint32(t[8:]))
		if 12+count > uint64(len(t)) {
			return ""
		}
		ascii := t[12 : 12+count]
		if i := bytes.IndexByte(ascii, 0); i >= 0 {
			ascii = ascii[:i]
		}
		return string(ascii)
	case "mluc":
		if len(t) < 16 {
			return ""
		}
		n, recSize := be.Uint32(t[8:]), uint64(be.Uint32(t[12:]))
		if recSize < 12 {
			return ""
		}
		var first, english string
		for i := uint64(0); i < uint64(n) && 16+(i+1)*recSize <= uint64(len(t)); i++ {
			rec := t[16+i*recSize:]
			size, off := uint64(be.Uint32(rec[4:])), uint64(be.Uint32(rec[8:]))
			if off+size > uint64(len(t)) {
				continue
			}
			s := utf16BE(t[off : off+size])
			if i == 0 {
				first = s
			}
			if string(rec[:2]) == "en" && english == "" {
				english = s
			}
		}
		if english != "" {
			return english
		}
		return first
	}
	return ""
}

func utf16BE(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = be.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

// clean cuts at any NUL terminator, drops invalid UTF-8 bytes (which
// would crash CoreText UTF-16 offset mapping), and trims whitespace.
func clean(s string) string {
	if before, _, ok := strings.Cut(s, "\x00"); ok {
		s = before
	}
	// Bytes that aren't UTF-8 go, and so do the replacement characters
	// RAWmakase reads them as.
	return strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\uFFFD", ""))
}
