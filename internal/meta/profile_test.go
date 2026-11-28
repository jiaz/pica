package meta

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"

	"github.com/jiaz/pica/internal/exiftest"
)

// jpegWith writes an 8×8 JPEG with each APP2 payload after its SOI.
func jpegWith(t *testing.T, app2 ...[]byte) []byte {
	t.Helper()
	var img bytes.Buffer
	if err := jpeg.Encode(&img, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	file := append([]byte{}, img.Bytes()[:2]...)
	for _, seg := range app2 {
		file = append(file, 0xff, 0xe2)
		file = binary.BigEndian.AppendUint16(file, uint16(len(seg)+2))
		file = append(file, seg...)
	}
	return append(file, img.Bytes()[2:]...)
}

// pngWith writes an 8×8 PNG with chunks, each a type and its data,
// after its IHDR.
func pngWith(t *testing.T, chunks ...string) []byte {
	t.Helper()
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	var extra []byte
	for _, c := range chunks {
		chunk := binary.BigEndian.AppendUint32(nil, uint32(len(c)-4))
		chunk = append(chunk, c...)
		extra = append(extra, binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))...)
	}
	const ihdrEnd = 8 + 4 + 4 + 13 + 4
	b := img.Bytes()
	return append(append(append([]byte{}, b[:ihdrEnd]...), extra...), b[ihdrEnd:]...)
}

// iCCP is a PNG's iCCP chunk holding profile.
func iCCP(profile []byte) string {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	w.Write(profile)
	w.Close()
	return "iCCP" + "ICC Profile\x00\x00" + z.String()
}

// webpWith writes an extended WebP's header chunks: VP8X, an odd-sized
// EXIF one that needs padding, then ICCP.
func webpWith(profile []byte) []byte {
	le := binary.LittleEndian
	chunk := func(b []byte, typ string, data []byte) []byte {
		b = le.AppendUint32(append(b, typ...), uint32(len(data)))
		b = append(b, data...)
		if len(data)%2 == 1 {
			b = append(b, 0)
		}
		return b
	}
	body := chunk([]byte("WEBP"), "VP8X", make([]byte, 10))
	body = chunk(body, "EXIF", []byte("abc"))
	body = chunk(body, "ICCP", profile)
	return append(le.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
}

func isoBox(typ string, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	return append(binary.BigEndian.AppendUint32(nil, uint32(8+len(body))), append([]byte(typ), body...)...)
}

// fullBox is a box with a version and flags before its body.
func fullBox(typ string, version byte, parts ...[]byte) []byte {
	return isoBox(typ, append([][]byte{{version, 0, 0, 0}}, parts...)...)
}

func u16(v uint16) []byte { return binary.BigEndian.AppendUint16(nil, v) }
func u32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }

func nclx(primaries, transfer uint16) []byte {
	return isoBox("colr", []byte("nclx"), u16(primaries), u16(transfer), u16(1), []byte{0x80})
}

// heic writes a HEIC whose primary item 1 is in Display P3 (an ICC
// profile) and whose thumbnail, item 2, says BT.709 (nclx); its image
// data comes before its metadata, as some writers put it.
func heic() []byte {
	ipco := isoBox("ipco",
		isoBox("ispe", make([]byte, 12)), // 1
		nclx(1, 1),                       // 2
		isoBox("colr", []byte("prof"), exiftest.ICCProfile("Display P3", true)), // 3
	)
	ipma := fullBox("ipma", 0, u32(2), u16(2), []byte{2, 2, 0x80 | 1}, u16(1), []byte{2, 1, 0x80 | 3})
	meta := fullBox("meta", 0,
		fullBox("hdlr", 0, make([]byte, 4), []byte("pict"), make([]byte, 13)),
		fullBox("pitm", 0, u16(1)),
		isoBox("iprp", ipco, ipma),
	)
	return bytes.Join([][]byte{isoBox("ftyp", []byte("heic"), u32(0), []byte("mif1heic")), isoBox("mdat", make([]byte, 100)), meta}, nil)
}

// avif writes an AVIF without a primary item, whose only colr names its
// primaries.
func avif(primaries, transfer uint16) []byte {
	meta := fullBox("meta", 0, isoBox("iprp", isoBox("ipco", nclx(primaries, transfer))))
	return append(isoBox("ftyp", []byte("avif"), u32(0), []byte("mif1avif")), meta...)
}

// tiffWith writes a TIFF whose first IFD holds its width and profile.
func tiffWith(order binary.AppendByteOrder, profile []byte) []byte {
	b := []byte("II*\x00")
	if order == binary.BigEndian {
		b = []byte("MM\x00*")
	}
	b = order.AppendUint32(b, 8)
	b = order.AppendUint16(b, 2)
	b = order.AppendUint16(order.AppendUint16(b, 0x0100), 3) // ImageWidth, SHORT
	b = order.AppendUint32(b, 1)
	b = order.AppendUint16(order.AppendUint16(b, 8), 0)      // 8 px, padded to 4 bytes
	b = order.AppendUint16(order.AppendUint16(b, 0x8773), 7) // InterColorProfile, UNDEFINED
	b = order.AppendUint32(b, uint32(len(profile)))
	b = order.AppendUint32(b, 8+2+2*12+4)
	b = order.AppendUint32(b, 0) // no next IFD
	return append(b, profile...)
}

// twoLanguages is a version 4 profile whose desc has German first, then
// English.
func twoLanguages() []byte {
	be := binary.BigEndian
	p := exiftest.ICCProfile("x", true)[:144]
	recs := [][2]string{{"deDE", "Anzeige P3"}, {"enUS", "Display P3"}}
	tag := append([]byte("mluc\x00\x00\x00\x00"), append(u32(uint32(len(recs))), u32(12)...)...)
	var text []byte
	for _, r := range recs {
		tag = append(tag, r[0]...)
		var s []byte
		for _, u := range utf16.Encode([]rune(r[1])) {
			s = be.AppendUint16(s, u)
		}
		tag = append(tag, u32(uint32(len(s)))...)
		tag = append(tag, u32(uint32(16+12*len(recs)+len(text)))...)
		text = append(text, s...)
	}
	tag = append(tag, text...)
	be.PutUint32(p[0:], uint32(len(p)+len(tag)))
	be.PutUint32(p[140:], uint32(len(tag)))
	return append(p, tag...)
}

func TestColorProfile(t *testing.T) {
	adobe := exiftest.ICCProfile("Adobe RGB (1998)", false)
	half := len(adobe) / 2
	for _, c := range []struct {
		name string
		file []byte
		want string
	}{
		{"JPEG, one chunk", jpegWith(t, append([]byte("ICC_PROFILE\x00\x01\x01"), exiftest.ICCProfile("Display P3", true)...)), "Display P3"},
		// The second chunk first: chunks join by their numbers.
		{"JPEG, two chunks", jpegWith(t,
			append([]byte("ICC_PROFILE\x00\x02\x02"), adobe[half:]...),
			append([]byte("ICC_PROFILE\x00\x01\x02"), adobe[:half]...)), "Adobe RGB (1998)"},
		{"JPEG, no profile", jpegWith(t), ""},
		{"PNG, iCCP", pngWith(t, iCCP(exiftest.ICCProfile("Adobe RGB (1998)", false))), "Adobe RGB (1998)"},
		// As macOS writes an sRGB picture, a screenshot's too.
		{"PNG, sRGB", pngWith(t, "sRGB\x00"), "sRGB IEC61966-2.1"},
		// cICP comes first, for an HDR PNG whose profile is its SDR fallback.
		{"PNG, cICP", pngWith(t, "cICP\x09\x10\x00\x01", iCCP(exiftest.ICCProfile("Display P3", true))), "Rec. ITU-R BT.2100 PQ"},
		{"PNG, unnamed cICP", pngWith(t, "cICP\x02\x02\x00\x01", iCCP(exiftest.ICCProfile("Display P3", true))), "Display P3"},
		{"PNG, none", pngWith(t), ""},
		{"WebP", webpWith(exiftest.ICCProfile("Display P3", true)), "Display P3"},
		{"HEIC, the primary item's", heic(), "Display P3"},
		{"AVIF, P3", avif(12, 13), "Display P3"},
		{"AVIF, HDR", avif(9, 16), "Rec. ITU-R BT.2100 PQ"},
		{"AVIF, sRGB", avif(1, 13), "sRGB IEC61966-2.1"},
		{"AVIF, unspecified", avif(2, 2), ""},
		{"TIFF, little-endian", tiffWith(binary.LittleEndian, adobe), "Adobe RGB (1998)"},
		{"TIFF, big-endian", tiffWith(binary.BigEndian, adobe), "Adobe RGB (1998)"},
		{"English among languages", jpegWith(t, append([]byte("ICC_PROFILE\x00\x01\x01"), twoLanguages()...)), "Display P3"},
		{"not a picture", []byte("hello, world"), ""},
	} {
		if got := colorProfile(bytes.NewReader(c.file)); got != c.want {
			t.Errorf("%s: colorProfile = %q, want %q", c.name, got, c.want)
		}
		// A file cut short anywhere gives a name or none, never a panic.
		for n := range len(c.file) {
			colorProfile(bytes.NewReader(c.file[:n]))
		}
	}
}

func TestReadProfileWithoutEXIF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p3.png")
	if err := os.WriteFile(path, pngWith(t, iCCP(exiftest.ICCProfile("Display P3", true))), 0o644); err != nil {
		t.Fatal(err)
	}
	in, err := Read(path)
	if err != nil || in != (Info{Profile: "Display P3"}) {
		t.Fatalf("Read(p3.png) = %+v, %v; want only its profile", in, err)
	}
}
