// Package exiftest writes photos with known EXIF for tests: an iPhone 15
// Pro's JPEG taken at 1/125 s, ƒ/1.8, ISO 200, −2/3 EV, without flash,
// at 50 mm (75 mm in 35 mm), on 2026-11-20 at 14:30:05.517 UTC−08:00, at
// 47.61° N, 122.2° W, in Display P3. It also builds ICC profiles that
// name themselves.
package exiftest

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"unicode/utf16"
)

// entry is a TIFF tag: its type and the bytes of its count values.
type entry struct {
	tag, typ uint16
	count    uint32
	data     []byte
}

const (
	typASCII     = 2
	typShort     = 3
	typLong      = 4
	typRational  = 5
	typSRational = 10
)

var le = binary.LittleEndian

func ascii(tag uint16, s string) entry {
	return entry{tag, typASCII, uint32(len(s) + 1), append([]byte(s), 0)}
}

func short(tag, v uint16) entry { return entry{tag, typShort, 1, le.AppendUint16(nil, v)} }

func long(tag uint16, v uint32) entry { return entry{tag, typLong, 1, le.AppendUint32(nil, v)} }

func rational(tag uint16, typ uint16, pairs ...int32) entry {
	var b []byte
	for _, v := range pairs {
		b = le.AppendUint32(b, uint32(v))
	}
	return entry{tag, typ, uint32(len(pairs) / 2), b}
}

// ifd appends an IFD of entries, in tag order, at offset at of the TIFF
// data out, with its values after it; next is the next IFD's offset.
func ifd(out []byte, entries []entry) []byte {
	at := uint32(len(out))
	data := at + 2 + uint32(len(entries))*12 + 4
	var tail []byte
	out = le.AppendUint16(out, uint16(len(entries)))
	for _, e := range entries {
		out = le.AppendUint16(out, e.tag)
		out = le.AppendUint16(out, e.typ)
		out = le.AppendUint32(out, e.count)
		if len(e.data) <= 4 {
			out = append(out, append(e.data, make([]byte, 4-len(e.data))...)...)
			continue
		}
		out = le.AppendUint32(out, data+uint32(len(tail)))
		tail = append(tail, e.data...)
		if len(tail)%2 == 1 {
			tail = append(tail, 0)
		}
	}
	out = le.AppendUint32(out, 0)
	return append(out, tail...)
}

// PhoneJPEG writes IMG_0001.jpg into dir: an 8×8 JPEG whose EXIF says
// what an iPhone's would (see the package's doc), and returns its path.
func PhoneJPEG(dir string) (string, error) {
	tiff := []byte("II*\x00\x08\x00\x00\x00")
	// IFD0 at 8 points at the Exif and GPS IFDs, placed after it: lay
	// them out first to know their offsets.
	exifEntries := []entry{
		rational(0x829a, typRational, 1, 125),
		rational(0x829d, typRational, 18, 10),
		short(0x8827, 200),
		ascii(0x9003, "2026:11:20 14:30:05"),
		ascii(0x9011, "-08:00"),
		rational(0x9204, typSRational, -2, 3),
		short(0x9209, 0x10),
		rational(0x920a, typRational, 50, 1),
		ascii(0x9291, "517"),
		short(0xa405, 75),
		ascii(0xa434, "iPhone 15 Pro back triple camera 6.86mm f/1.78"),
	}
	gpsEntries := []entry{
		ascii(0x0001, "N"),
		rational(0x0002, typRational, 47, 1, 36, 1, 3600, 100),
		ascii(0x0003, "W"),
		rational(0x0004, typRational, 122, 1, 12, 1, 0, 1),
	}
	ifd0 := func(exifAt, gpsAt uint32) []entry {
		return []entry{ascii(0x010f, "Apple"), ascii(0x0110, "iPhone 15 Pro"), long(0x8769, exifAt), long(0x8825, gpsAt)}
	}
	probe := ifd(bytes.Clone(tiff), ifd0(0, 0))
	exifAt := uint32(len(probe))
	withExif := ifd(probe, exifEntries)
	gpsAt := uint32(len(withExif))
	out := ifd(ifd(ifd(bytes.Clone(tiff), ifd0(exifAt, gpsAt)), exifEntries), gpsEntries)

	var img bytes.Buffer
	if err := jpeg.Encode(&img, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		return "", err
	}
	app1 := append([]byte("Exif\x00\x00"), out...)
	// An iPhone's profile, in one APP2 chunk: the first of one.
	app2 := append([]byte("ICC_PROFILE\x00\x01\x01"), ICCProfile("Display P3", true)...)
	var file []byte
	file = append(file, img.Bytes()[:2]...) // SOI
	for _, seg := range []struct {
		marker byte
		data   []byte
	}{{0xe1, app1}, {0xe2, app2}} {
		file = append(file, 0xff, seg.marker)
		file = binary.BigEndian.AppendUint16(file, uint16(len(seg.data)+2))
		file = append(file, seg.data...)
	}
	file = append(file, img.Bytes()[2:]...)
	path := filepath.Join(dir, "IMG_0001.jpg")
	return path, os.WriteFile(path, file, 0o644)
}

// ICCProfile builds a display profile whose description is desc and
// that holds nothing else: a version 4 profile, whose desc tag is
// localized UTF-16 (in English, for the United States), or a version 2
// one, whose desc tag is ASCII.
func ICCProfile(desc string, v4 bool) []byte {
	be := binary.BigEndian
	var tag []byte
	version := uint32(0x02100000)
	if v4 {
		version = 0x04300000
		text := utf16.Encode([]rune(desc))
		tag = append([]byte("mluc\x00\x00\x00\x00"), be.AppendUint32(be.AppendUint32(nil, 1), 12)...)
		tag = append(tag, "enUS"...)
		tag = be.AppendUint32(tag, uint32(2*len(text)))
		tag = be.AppendUint32(tag, 28)
		for _, u := range text {
			tag = be.AppendUint16(tag, u)
		}
	} else {
		tag = append([]byte("desc\x00\x00\x00\x00"), be.AppendUint32(nil, uint32(len(desc)+1))...)
		tag = append(append(tag, desc...), 0)
		// No Unicode or ScriptCode description: their language, counts
		// and the ScriptCode's fixed 67 bytes are zero.
		tag = append(tag, make([]byte, 4+4+2+1+67)...)
	}
	const tags = 128 + 4 + 12 // the header, the tag count, one tag's entry
	header := make([]byte, 128)
	be.PutUint32(header[0:], uint32(tags+len(tag)))
	be.PutUint32(header[8:], version)
	copy(header[12:], "mntrRGB XYZ ")
	copy(header[36:], "acsp")
	p := be.AppendUint32(header, 1)
	p = append(p, "desc"...)
	p = be.AppendUint32(p, tags)
	p = be.AppendUint32(p, uint32(len(tag)))
	return append(p, tag...)
}

// OrientedJPEG encodes img as a JPEG whose EXIF orientation is
// orientation (1 to 8): 6 says to turn it a quarter clockwise to show it
// upright, as a phone held upright writes it.
func OrientedJPEG(img image.Image, orientation uint16) ([]byte, error) {
	var enc bytes.Buffer
	if err := jpeg.Encode(&enc, img, &jpeg.Options{Quality: 95}); err != nil {
		return nil, err
	}
	tiff := ifd([]byte("II*\x00\x08\x00\x00\x00"), []entry{short(0x0112, orientation)})
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	var file []byte
	file = append(file, enc.Bytes()[:2]...) // SOI
	file = append(file, 0xff, 0xe1)
	file = binary.BigEndian.AppendUint16(file, uint16(len(app1)+2))
	file = append(file, app1...)
	return append(file, enc.Bytes()[2:]...), nil
}

// SonyARW writes DSC00001.ARW into dir: the EXIF of a Sony ILCE-7M5's
// RAW file shot with an FE 40mm F2.5 G, and returns its path. As in the
// camera's files, the maker note holds values at offsets from the TIFF
// header, and the lens's name comes after the maker note.
func SonyARW(dir string) (string, error) {
	head := []byte("II*\x00\x08\x00\x00\x00")
	ifd0 := func(exifAt uint32) []entry {
		return []entry{ascii(0x010f, "SONY"), ascii(0x0110, "ILCE-7M5"), long(0x8769, exifAt)}
	}
	exifAt := uint32(len(ifd(bytes.Clone(head), ifd0(0))))
	// The ExifIFD's first value, the maker note, starts right after it.
	makerAt := exifAt + 2 + 2*12 + 4
	// One Sony tag, CreativeStyle, too long to fit in its entry.
	maker := ifd(make([]byte, makerAt), []entry{ascii(0xb020, "Standard\x00\x00\x00\x00\x00\x00\x00")})[makerAt:]
	exifEntries := []entry{
		{0x927c, 7, uint32(len(maker)), maker},
		ascii(0xa434, "FE 40mm F2.5 G"),
	}
	out := ifd(ifd(bytes.Clone(head), ifd0(exifAt)), exifEntries)
	// Room past the values, as the RAW's image data takes there.
	out = append(out, make([]byte, 1024)...)
	path := filepath.Join(dir, "DSC00001.ARW")
	return path, os.WriteFile(path, out, 0o644)
}

// TIFFWithJPEG builds a TIFF-based RAW's skeleton: an IFD0 saying
// orientation and pointing at jpeg, embedded after it, as a camera points
// at its preview.
func TIFFWithJPEG(jpegData []byte, orientation uint16) []byte {
	head := []byte("II*\x00\x08\x00\x00\x00")
	entries := func(at uint32) []entry {
		return []entry{short(0x0112, orientation), long(0x0201, at), long(0x0202, uint32(len(jpegData)))}
	}
	at := uint32(len(ifd(bytes.Clone(head), entries(0))))
	return append(ifd(bytes.Clone(head), entries(at)), jpegData...)
}
