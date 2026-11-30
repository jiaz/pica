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

// exifHeadLimit bounds how many bytes are read from a file's header to look
// for embedded EXIF thumbnails or MPF preview tables (128 KiB covers
// APP0/APP1/APP2 headers and TIFF IFD1 thumbnails in a single SMB read).
const exifHeadLimit = 128 << 10

// maxMPFPreview caps the byte size of an MPF secondary preview we read so a
// malformed header cannot trigger a huge allocation.
const maxMPFPreview = 4 << 20

// readHead reads up to exifHeadLimit bytes from the start of path in one call.
func readHead(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, exifHeadLimit)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return buf[:n], nil
}

// extractTIFFStripThumb reads only the first 128 KiB of a TIFF-based RAW file
// (e.g. Sony ARW, Nikon NEF, Canon CR2) and extracts its small IFD1 EXIF
// thumbnail (typically 160x120, ~6-10 KB at offset ~44 KB) turned upright.
func extractTIFFStripThumb(path string, minSide int) ([]byte, bool) {
	head, err := readHead(path)
	if err != nil || len(head) < 8 {
		return nil, false
	}
	return extractTIFFExifThumb(head, minSide)
}

// extractRAFExifThumb reads only the first 128 KiB of a Fujifilm RAF file
// and extracts the 160x120 EXIF thumbnail embedded inside its header JPEG
// (typically at offset ~4 KB), avoiding a multi-megabyte read for strip
// cells and instant progressive grid previews.
func extractRAFExifThumb(path string, minSide int) ([]byte, bool) {
	head, err := readHead(path)
	if err != nil || len(head) < 92 || !bytes.HasPrefix(head, []byte("FUJIFILMCCD-RAW")) {
		return nil, false
	}
	off := int(binary.BigEndian.Uint32(head[84:88]))
	if off < 92 || off+4 >= len(head) {
		return nil, false
	}
	return parseJPEGExifThumb(head[off:], minSide)
}

// extractJPEGExifThumb reads only the header of a JPEG file and extracts its
// embedded EXIF thumbnail (IFD1), turned upright by IFD0's orientation, when
// its long side is at least minSide pixels.
func extractJPEGExifThumb(path string, minSide int) ([]byte, bool) {
	head, err := readHead(path)
	if err != nil {
		return nil, false
	}
	return parseJPEGExifThumb(head, minSide)
}

// jpegHeaderInfo holds what a single 128 KiB header read of a JPEG reveals:
// main EXIF orientation, optional small EXIF thumbnail, and optional MPF
// high-resolution preview location (CIPA DC-007 Multi-Picture Format).
type jpegHeaderInfo struct {
	orientation uint16
	exifThumb   []byte
	mpfOffset   int64
	mpfLength   int64
}

// inspectJPEGHeader parses APP1 (Exif) and APP2 (MPF) segments from a JPEG
// header prefix without reading the main image scan data.
func inspectJPEGHeader(buf []byte, exifMinSide int) jpegHeaderInfo {
	var info jpegHeaderInfo
	if len(buf) < 4 || buf[0] != 0xff || buf[1] != 0xd8 {
		return info
	}
	i := 2
	for i+4 <= len(buf) {
		if buf[i] != 0xff {
			break
		}
		for i < len(buf) && buf[i] == 0xff {
			i++
		}
		if i >= len(buf) {
			break
		}
		marker := buf[i]
		i++
		if marker == 0xda || marker == 0xd9 { // SOS or EOI: end of headers
			break
		}
		if marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
			continue
		}
		if i+2 > len(buf) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(buf[i : i+2]))
		if segLen < 2 || i+segLen > len(buf) {
			break
		}
		payloadStart := i + 2
		payload := buf[payloadStart : i+segLen]
		i += segLen

		switch {
		case marker == 0xe1 && bytes.HasPrefix(payload, []byte("Exif\x00\x00")):
			tiff := payload[6:]
			if ori, thumb, ok := parseTIFFExif(tiff, exifMinSide); ok {
				if ori > 0 {
					info.orientation = ori
				}
				if len(thumb) > 0 && len(info.exifThumb) == 0 {
					info.exifThumb = thumb
				}
			}
		case marker == 0xe2 && bytes.HasPrefix(payload, []byte("MPF\x00")) && info.mpfLength == 0:
			// MPF offsets are relative to the start of the TIFF header
			// immediately following "MPF\x00" (payloadStart + 4).
			mpfBase := int64(payloadStart + 4)
			if off, length, ok := parseMPFPreview(payload[4:], mpfBase); ok {
				info.mpfOffset, info.mpfLength = off, length
			}
		}
	}
	return info
}

// extractJPEGGridFast reads only the first 128 KiB of a JPEG. If an MPF
// high-resolution preview (typically 1616x1080, 250-650 KB) is embedded, it
// reads only that slice via ReadAt and returns it as mpfPreview. Otherwise it
// returns any small embedded EXIF thumbnail as exifThumb so the grid can show
// an immediate preview before upgrading to 512px in the background.
func extractJPEGGridFast(path string, fileSize int64, gridMinSide, exifMinSide int) (mpfPreview []byte, exifThumb []byte) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	defer f.Close()

	head := make([]byte, exifHeadLimit)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, nil
	}
	info := inspectJPEGHeader(head[:n], exifMinSide)

	if info.mpfOffset > 0 && info.mpfLength > 4 && info.mpfLength <= maxMPFPreview && info.mpfOffset+info.mpfLength <= fileSize {
		data := make([]byte, info.mpfLength)
		got, rerr := f.ReadAt(data, info.mpfOffset)
		if (rerr == nil || (errors.Is(rerr, io.EOF) && int64(got) == info.mpfLength)) &&
			got >= 4 && data[0] == 0xff && data[1] == 0xd8 {
			if cfg, derr := jpeg.DecodeConfig(bytes.NewReader(data)); derr == nil &&
				cfg.ColorModel != color.GrayModel && max(cfg.Width, cfg.Height) >= gridMinSide {
				if info.orientation > 1 && info.orientation <= 8 {
					data = rawpreview.WithOrientation(data, info.orientation)
				}
				return data, nil
			}
		}
	}
	return nil, info.exifThumb
}

// parseMPFPreview parses a CIPA DC-007 MPF TIFF header and returns the
// absolute file offset and byte length of the best embedded display preview
// (preferring Large Thumbnail Class 2 / Full HD, then Class 1 / VGA).
func parseMPFPreview(tiff []byte, mpfBase int64) (absOff, length int64, ok bool) {
	if len(tiff) < 8 {
		return 0, 0, false
	}
	var order binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2a && tiff[3] == 0x00:
		order = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2a:
		order = binary.BigEndian
	default:
		return 0, 0, false
	}
	ifdOff := int(order.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return 0, 0, false
	}
	count := int(order.Uint16(tiff[ifdOff : ifdOff+2]))
	if ifdOff+2+count*12 > len(tiff) {
		return 0, 0, false
	}
	var numImgs, entriesOff int
	for i := range count {
		e := tiff[ifdOff+2+i*12 : ifdOff+2+(i+1)*12]
		tag := order.Uint16(e[0:2])
		val := int(order.Uint32(e[8:12]))
		switch tag {
		case 0xb001: // NumberOfImages
			numImgs = val
		case 0xb002: // MPEntry
			entriesOff = val
		}
	}
	if numImgs < 2 || entriesOff < 8 || entriesOff+numImgs*16 > len(tiff) {
		return 0, 0, false
	}
	// Each MP Entry is 16 bytes: attr (4), size (4), offset (4), deps (4).
	// Entry 0 is the primary image (offset == 0). Pick the best secondary
	// preview: Full HD thumbnail (0x010002) over VGA thumbnail (0x010001).
	bestScore := 0
	for idx := 1; idx < numImgs; idx++ {
		ent := tiff[entriesOff+idx*16 : entriesOff+(idx+1)*16]
		attr := order.Uint32(ent[0:4])
		sz := int64(order.Uint32(ent[4:8]))
		relOff := int64(order.Uint32(ent[8:12]))
		if relOff <= 0 || sz <= 4 || sz > maxMPFPreview {
			continue
		}
		mpType := attr & 0x00ffffff
		score := 0
		switch mpType {
		case 0x010002: // Large Thumbnail (Class 2, Full HD)
			score = 3
		case 0x010001: // Large Thumbnail (Class 1, VGA)
			score = 2
		default:
			// Skip gain maps / depth maps / non-thumbnail auxiliary images.
			continue
		}
		if score > bestScore {
			bestScore = score
			absOff = mpfBase + relOff
			length = sz
			ok = true
		}
	}
	return absOff, length, ok
}

func parseJPEGExifThumb(buf []byte, minSide int) ([]byte, bool) {
	info := inspectJPEGHeader(buf, minSide)
	if len(info.exifThumb) == 0 {
		return nil, false
	}
	return info.exifThumb, true
}

// extractTIFFExifThumb parses a TIFF header (standalone or inside JPEG APP1)
// for IFD0's Orientation and IFD1's embedded JPEG thumbnail.
func extractTIFFExifThumb(tiff []byte, minSide int) ([]byte, bool) {
	_, thumb, ok := parseTIFFExif(tiff, minSide)
	return thumb, ok && len(thumb) > 0
}

func parseTIFFExif(tiff []byte, minSide int) (ori uint16, thumb []byte, ok bool) {
	if len(tiff) < 8 {
		return 0, nil, false
	}
	var order binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I' && tiff[2] == 0x2a && tiff[3] == 0x00:
		order = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M' && tiff[2] == 0x00 && tiff[3] == 0x2a:
		order = binary.BigEndian
	default:
		return 0, nil, false
	}
	ifd0Off := int(order.Uint32(tiff[4:8]))
	ori, ifd1Off, valid := parseIFD0(tiff, order, ifd0Off)
	if !valid {
		return 0, nil, false
	}
	if ifd1Off <= 0 {
		return ori, nil, true
	}
	thumbOff, thumbLen := parseIFD1Thumb(tiff, order, ifd1Off)
	if thumbOff <= 0 || thumbLen <= 4 || thumbOff+thumbLen > len(tiff) {
		return ori, nil, true
	}
	raw := tiff[thumbOff : thumbOff+thumbLen]
	if raw[0] != 0xff || raw[1] != 0xd8 {
		return ori, nil, true
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.ColorModel == color.GrayModel || max(cfg.Width, cfg.Height) < minSide {
		return ori, nil, true
	}
	out := make([]byte, len(raw))
	copy(out, raw)
	if ori > 1 && ori <= 8 {
		out = rawpreview.WithOrientation(out, ori)
	}
	return ori, out, true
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
