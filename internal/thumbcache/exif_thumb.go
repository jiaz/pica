package thumbcache

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/color"
	"image/jpeg"
	"io"
	"os"

	"github.com/jiaz/pica/internal/rawpreview"
)

// exifHeadLimit bounds how many bytes are read from a JPEG's header to look
// for an embedded EXIF thumbnail (128 KiB covers APP0/APP2 + 64 KiB APP1 in
// a single SMB read).
const exifHeadLimit = 128 << 10

// extractJPEGExifThumb reads only the header of a JPEG file and extracts its
// embedded EXIF thumbnail (IFD1), turned upright by IFD0's orientation, when
// its long side is at least minSide pixels.
func extractJPEGExifThumb(path string, minSide int) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	buf := make([]byte, exifHeadLimit)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, false
	}
	return parseJPEGExifThumb(buf[:n], minSide)
}

func parseJPEGExifThumb(buf []byte, minSide int) ([]byte, bool) {
	if len(buf) < 4 || buf[0] != 0xff || buf[1] != 0xd8 {
		return nil, false
	}
	i := 2
	for i+4 <= len(buf) {
		if buf[i] != 0xff {
			return nil, false
		}
		for i < len(buf) && buf[i] == 0xff {
			i++
		}
		if i >= len(buf) {
			return nil, false
		}
		marker := buf[i]
		i++
		if marker == 0xda || marker == 0xd9 { // SOS or EOI: end of headers
			return nil, false
		}
		if marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
			continue
		}
		if i+2 > len(buf) {
			return nil, false
		}
		segLen := int(binary.BigEndian.Uint16(buf[i : i+2]))
		if segLen < 2 || i+segLen > len(buf) {
			return nil, false
		}
		payload := buf[i+2 : i+segLen]
		i += segLen
		if marker == 0xe1 && bytes.HasPrefix(payload, []byte("Exif\x00\x00")) {
			if thumb, ok := extractTIFFExifThumb(payload[6:], minSide); ok {
				return thumb, true
			}
		}
	}
	return nil, false
}

// extractTIFFExifThumb parses an APP1 TIFF header for IFD0's Orientation and
// IFD1's embedded JPEG thumbnail (JPEGInterchangeFormat + Length).
func extractTIFFExifThumb(tiff []byte, minSide int) ([]byte, bool) {
	if len(tiff) < 8 {
		return nil, false
	}
	var order binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2a && tiff[3] == 0x00:
		order = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2a:
		order = binary.BigEndian
	default:
		return nil, false
	}
	ifd0Off := int(order.Uint32(tiff[4:8]))
	ori, ifd1Off, ok := parseIFD0(tiff, order, ifd0Off)
	if !ok || ifd1Off <= 0 {
		return nil, false
	}
	thumbOff, thumbLen := parseIFD1Thumb(tiff, order, ifd1Off)
	if thumbOff <= 0 || thumbLen <= 4 || thumbOff+thumbLen > len(tiff) {
		return nil, false
	}
	raw := tiff[thumbOff : thumbOff+thumbLen]
	if raw[0] != 0xff || raw[1] != 0xd8 {
		return nil, false
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.ColorModel == color.GrayModel || max(cfg.Width, cfg.Height) < minSide {
		return nil, false
	}
	out := make([]byte, len(raw))
	copy(out, raw)
	if ori > 1 && ori <= 8 {
		out = rawpreview.WithOrientation(out, ori)
	}
	return out, true
}

func parseIFD0(tiff []byte, order binary.ByteOrder, off int) (ori uint16, nextIFD int, ok bool) {
	if off < 8 || off+2 > len(tiff) {
		return 0, 0, false
	}
	count := int(order.Uint16(tiff[off : off+2]))
	end := off + 2 + count*12
	if end+4 > len(tiff) {
		return 0, 0, false
	}
	for i := range count {
		e := tiff[off+2+i*12 : off+2+(i+1)*12]
		if order.Uint16(e[0:2]) == 0x0112 { // Orientation (SHORT)
			ori = order.Uint16(e[8:10])
		}
	}
	return ori, int(order.Uint32(tiff[end : end+4])), true
}

func parseIFD1Thumb(tiff []byte, order binary.ByteOrder, off int) (thumbOff, thumbLen int) {
	if off < 8 || off+2 > len(tiff) {
		return 0, 0
	}
	count := int(order.Uint16(tiff[off : off+2]))
	end := off + 2 + count*12
	if end > len(tiff) {
		return 0, 0
	}
	for i := range count {
		e := tiff[off+2+i*12 : off+2+(i+1)*12]
		tag := order.Uint16(e[0:2])
		typ := order.Uint16(e[2:4])
		val := readTIFFUint(e[8:12], typ, order)
		switch tag {
		case 0x0201: // JPEGInterchangeFormat
			thumbOff = int(val)
		case 0x0202: // JPEGInterchangeFormatLength
			thumbLen = int(val)
		}
	}
	return thumbOff, thumbLen
}

func readTIFFUint(b []byte, typ uint16, order binary.ByteOrder) uint32 {
	if typ == 3 { // SHORT
		return uint32(order.Uint16(b[0:2]))
	}
	return order.Uint32(b[0:4])
}
