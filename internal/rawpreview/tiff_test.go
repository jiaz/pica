package rawpreview

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
)

// ent is a directory entry to write: its tag, type (3 SHORT, 4 LONG) and
// values.
type ent struct {
	tag, typ uint16
	vals     []uint32
}

// dir is a directory to write and where the next one is.
type dir struct {
	entries []ent
	next    uint32
}

// tiffFile writes a TIFF of order whose first directory is at first, each
// of dirs at its offset with its values too long for an entry right after
// it, size bytes long in all.
func tiffFile(order binary.ByteOrder, first uint32, dirs map[uint32]dir, size int) []byte {
	b := make([]byte, size)
	if order == binary.LittleEndian {
		copy(b, "II*\x00")
	} else {
		copy(b, "MM\x00*")
	}
	order.PutUint32(b[4:], first)
	for off, d := range dirs {
		p := int(off)
		order.PutUint16(b[p:], uint16(len(d.entries)))
		extra := p + 2 + 12*len(d.entries) + 4
		for i, e := range d.entries {
			at := b[p+2+12*i:]
			order.PutUint16(at, e.tag)
			order.PutUint16(at[2:], e.typ)
			order.PutUint32(at[4:], uint32(len(e.vals)))
			vals := at[8:12]
			width := 4
			if e.typ == 3 {
				width = 2
			}
			if len(e.vals)*width > 4 {
				order.PutUint32(vals, uint32(extra))
				vals = b[extra:]
				extra += len(e.vals) * width
			}
			for j, v := range e.vals {
				if width == 2 {
					order.PutUint16(vals[2*j:], uint16(v))
				} else {
					order.PutUint32(vals[4*j:], v)
				}
			}
		}
		order.PutUint32(b[p+2+12*len(d.entries):], d.next)
	}
	return b
}

func TestTIFFImagesAreEveryDirectorysJPEGAndStrip(t *testing.T) {
	for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		file := tiffFile(order, 8, map[uint32]dir{
			8: {entries: []ent{
				{tagOrientation, 3, []uint32{6}},
				{tagSubIFDs, 4, []uint32{0x200, 0x300}},
				{tagJPEGOffset, 4, []uint32{0x1000}},
				{tagJPEGLength, 4, []uint32{100}},
			}, next: 0x100},
			0x100: {entries: []ent{
				{tagStripOffsets, 4, []uint32{0x2000}},
				{tagStripByteCounts, 4, []uint32{50}},
			}},
			0x200: {entries: []ent{
				{tagJPEGOffset, 4, []uint32{0x3000}},
				{tagJPEGLength, 4, []uint32{200}},
			}},
			0x300: {entries: []ent{
				{tagOrientation, 3, []uint32{3}},
				{tagStripOffsets, 3, []uint32{0x500}},
				{tagStripByteCounts, 3, []uint32{10}},
			}},
		}, 0x400)
		tf, ok := openTIFF(bytes.NewReader(file), 0)
		if !ok {
			t.Fatalf("%v: not read as a TIFF", order)
		}
		spans, orientation := tf.images()
		want := []span{{0x1000, 100}, {0x3000, 200}, {0x500, 10}, {0x2000, 50}}
		if !slices.Equal(spans, want) || orientation != 6 {
			t.Errorf("%v: images = %v, orientation %d; want %v, orientation 6", order, spans, orientation, want)
		}
	}
}

func TestTIFFImagesOfAStripListAreNone(t *testing.T) {
	file := tiffFile(binary.LittleEndian, 8, map[uint32]dir{
		8: {entries: []ent{
			{tagStripOffsets, 4, []uint32{0x1000, 0x2000}},
			{tagStripByteCounts, 4, []uint32{10, 10}},
		}},
	}, 0x100)
	tf, _ := openTIFF(bytes.NewReader(file), 0)
	if spans, _ := tf.images(); len(spans) != 0 {
		t.Errorf("images = %v, want none", spans)
	}
}

func TestTIFFImagesEndWhereDirectoriesLoop(t *testing.T) {
	jpeg := []ent{{tagJPEGOffset, 4, []uint32{0x1000}}, {tagJPEGLength, 4, []uint32{100}}}
	self := tiffFile(binary.LittleEndian, 8, map[uint32]dir{
		8: {entries: append([]ent{{tagSubIFDs, 4, []uint32{8}}}, jpeg...), next: 8},
	}, 0x100)
	tf, _ := openTIFF(bytes.NewReader(self), 0)
	if spans, _ := tf.images(); len(spans) != 1 {
		t.Errorf("a directory naming itself: images = %v, want one", spans)
	}

	// A chain longer than maxIFDs is read up to maxIFDs.
	dirs := map[uint32]dir{}
	for i := range uint32(40) {
		dirs[8+i*0x40] = dir{entries: jpeg, next: 8 + (i+1)*0x40}
	}
	long := tiffFile(binary.LittleEndian, 8, dirs, 8+41*0x40)
	tf, _ = openTIFF(bytes.NewReader(long), 0)
	if spans, _ := tf.images(); len(spans) != maxIFDs {
		t.Errorf("a chain of 40 directories: %d images, want %d", len(spans), maxIFDs)
	}
}

func TestTIFFDamagedDirectoriesHaveNoImages(t *testing.T) {
	if _, ok := openTIFF(bytes.NewReader([]byte("II+\x00\x08\x00\x00\x00")), 0); ok {
		t.Error("a file of no TIFF magic was read as a TIFF")
	}
	if _, ok := openTIFF(bytes.NewReader([]byte("II*\x00")), 0); ok {
		t.Error("a header cut short was read as a TIFF")
	}
	jpeg := []ent{{tagJPEGOffset, 4, []uint32{0x1000}}, {tagJPEGLength, 4, []uint32{100}}}
	for name, file := range map[string][]byte{
		"first directory past the end": tiffFile(binary.LittleEndian, 0x9000, nil, 0x100),
		"no entries":                   tiffFile(binary.LittleEndian, 8, map[uint32]dir{8: {}}, 0x100),
		"entries cut short":            tiffFile(binary.LittleEndian, 8, map[uint32]dir{8: {entries: jpeg}}, 0x100)[:8+2+12],
		"SubIFDs past the end": tiffFile(binary.LittleEndian, 8, map[uint32]dir{
			8: {entries: []ent{{tagSubIFDs, 4, []uint32{0x9000, 0x9100}}}},
		}, 0x40),
	} {
		tf, ok := openTIFF(bytes.NewReader(file), 0)
		if !ok {
			t.Fatalf("%s: header not read", name)
		}
		if spans, _ := tf.images(); len(spans) != 0 {
			t.Errorf("%s: images = %v, want none", name, spans)
		}
	}
	many := tiffFile(binary.LittleEndian, 8, nil, 0x100)
	binary.LittleEndian.PutUint16(many[8:], maxEntries+1)
	tf, _ := openTIFF(bytes.NewReader(many), 0)
	if _, _, ok := tf.ifd(8); ok {
		t.Errorf("a directory of %d entries was read", maxEntries+1)
	}
}

// segment is a JPEG marker segment of marker holding body.
func segment(marker byte, body []byte) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xff, marker}, uint16(len(body)+2)), body...)
}

// exif is an APP1 body of EXIF in order whose IFD0 holds orientation.
func exif(order binary.ByteOrder, orientation uint32) []byte {
	return append([]byte("Exif\x00\x00"), tiffFile(order, 8, map[uint32]dir{
		8: {entries: []ent{{tagOrientation, 3, []uint32{orientation}}}},
	}, 8+2+12+4)...)
}

func TestJPEGOrientation(t *testing.T) {
	plain := jpegOf(t, 8, 8)
	soi, rest := plain[:2], plain[2:]
	jfif := segment(0xe0, []byte("JFIF\x00\x01\x02\x00\x00\x01\x00\x01\x00\x00"))
	join := func(parts ...[]byte) []byte { return slices.Concat(parts...) }
	for _, c := range []struct {
		name string
		data []byte
		want uint16
	}{
		{"no EXIF", plain, 0},
		{"EXIF first", join(soi, segment(0xe1, exif(binary.LittleEndian, 6)), rest), 6},
		{"EXIF after JFIF and fill bytes", join(soi, jfif, []byte{0xff}, segment(0xe1, exif(binary.BigEndian, 8)), rest), 8},
		{"XMP before EXIF", join(soi, segment(0xe1, []byte("http://ns.adobe.com/xap/1.0/\x00<x/>")), segment(0xe1, exif(binary.LittleEndian, 3)), rest), 3},
		{"no orientation there could be", join(soi, segment(0xe1, exif(binary.LittleEndian, 9)), rest), 0},
		{"EXIF of no TIFF", join(soi, segment(0xe1, []byte("Exif\x00\x00nothing")), rest), 0},
		{"segment longer than the file", join(soi, []byte{0xff, 0xe1, 0xff, 0xff}, []byte("Exif\x00\x00")), 0},
		{"EXIF only after the image data", join(plain[:len(plain)-2], segment(0xe1, exif(binary.LittleEndian, 6)), []byte{0xff, 0xd9}), 0},
		{"not a JPEG", []byte("II*\x00\x08\x00\x00\x00"), 0},
		{"empty", nil, 0},
	} {
		if got := JPEGOrientation(c.data); got != c.want {
			t.Errorf("%s: orientation %d, want %d", c.name, got, c.want)
		}
	}
}
