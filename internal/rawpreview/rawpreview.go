// Package rawpreview finds the JPEG a camera embeds in its RAW files, which
// Pica shows in place of decoding the RAW: it is ready at once, and macOS's
// ImageIO misreads the TIFF-based RAW formats when handed their bytes.
package rawpreview

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/evanoberholster/imagemeta"
)

// MinSide is the long side, in pixels, a preview needs to stand in for a
// RAW ImageIO reads well: smaller ones show only when there is no other
// way.
const MinSide = 2560

// maxPreview bounds the bytes read for one preview.
const maxPreview = 64 << 20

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
	e := ext(path)
	f, list, err := open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var pick []byte
	best := 0
	for _, c := range list {
		if c.side > best {
			pick, best = c.data, c.side
		}
	}
	if pick == nil || !tiffBased[e] && best < MinSide {
		return nil, ErrNone
	}
	return upright(f, pick), nil
}

// Thumbnail returns the smallest JPEG embedded in the RAW file at path
// whose long side is at least minSide, else its largest, turned upright, or
// ErrNone. ImageIO's thumbnail of a RAW develops the whole RAW, which takes
// up to seconds, so every RAW format's thumbnail comes from its previews.
func Thumbnail(path string, minSide int) ([]byte, error) {
	f, list, err := open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var pick []byte
	best := 0 // pick's long side
	// better says whether a preview of long side side beats pick: the
	// smallest at least minSide, and while none is, the largest.
	better := func(side int) bool {
		switch {
		case pick == nil:
			return true
		case best >= minSide:
			return side >= minSide && side < best
		}
		return side > best
	}
	for _, c := range list {
		if better(c.side) {
			pick, best = c.data, c.side
		}
	}
	if pick == nil {
		return nil, ErrNone
	}
	return upright(f, pick), nil
}

// candidate is an embedded JPEG and its long side in pixels.
type candidate struct {
	data []byte
	side int
}

// open opens the RAW file at path and reads the color JPEGs embedded in it,
// or ErrNone for a file this package doesn't look into or one without
// them. Grayscale JPEGs are left out: they are masks and maps, such as the
// semantic matte an iPhone's DNG carries, never the photo.
func open(path string) (*os.File, []candidate, error) {
	e := ext(path)
	if !tiffBased[e] && !others[e] {
		return nil, nil, ErrNone
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	var found [][]byte
	switch e {
	case "cr3":
		if data, err := imagemeta.PreviewCR3(f); err == nil {
			found = append(found, data)
		}
	case "raf":
		if data, err := rafPreview(f); err == nil {
			found = append(found, data)
		}
	default:
		list, _ := imagemeta.TIFFPreviews(f, imagemeta.WithMaxPreviewLength(maxPreview))
		for _, p := range list {
			if data, err := imagemeta.ExtractPreview(f, p, imagemeta.WithMaxPreviewLength(maxPreview)); err == nil {
				found = append(found, data)
			}
		}
	}
	var out []candidate
	for _, data := range found {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.ColorModel == color.GrayModel {
			continue
		}
		out = append(out, candidate{data, max(cfg.Width, cfg.Height)})
	}
	if len(out) == 0 {
		f.Close()
		return nil, nil, ErrNone
	}
	return f, out, nil
}

// upright returns data with the RAW f's orientation, when it isn't the
// normal one.
func upright(f *os.File, data []byte) []byte {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return data
	}
	if ex, err := imagemeta.Decode(f); err == nil {
		if o := uint16(ex.IFD0.Orientation); o > 1 && o <= 8 {
			return withOrientation(data, o)
		}
	}
	return data
}

// rafPreview reads the JPEG a Fujifilm RAF file's header points at.
func rafPreview(f *os.File) ([]byte, error) {
	head := make([]byte, 92)
	if _, err := f.ReadAt(head, 0); err != nil || !bytes.HasPrefix(head, []byte("FUJIFILMCCD-RAW")) {
		return nil, ErrNone
	}
	off, n := binary.BigEndian.Uint32(head[84:]), binary.BigEndian.Uint32(head[88:])
	st, err := f.Stat()
	if err != nil || n == 0 || n > maxPreview || int64(off)+int64(n) > st.Size() {
		return nil, ErrNone
	}
	data := make([]byte, n)
	if _, err := f.ReadAt(data, int64(off)); err != nil {
		return nil, err
	}
	return data, nil
}

// withOrientation returns the JPEG data with an EXIF segment ahead of its
// others saying orientation o, which ImageIO turns it upright by: a
// camera's preview is stored as the sensor saw it, and only the RAW says
// how the camera was held.
func withOrientation(data []byte, o uint16) []byte {
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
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
