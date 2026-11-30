package thumbcache

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/jpeg"
	"os"

	"github.com/jiaz/pica/internal/rawpreview"
)

// Canon CR3 ISOBMFF UUIDs (ISO/IEC 14496-12 user-extended boxes).
var (
	cr3MetaUUID    = [16]byte{0x85, 0xc0, 0xb6, 0x87, 0x82, 0x0f, 0x11, 0xe0, 0x81, 0x11, 0xf4, 0xce, 0x46, 0x2b, 0x6a, 0x48}
	cr3PreviewUUID = [16]byte{0xea, 0xf4, 0x2b, 0x5e, 0x1c, 0x98, 0x4b, 0x88, 0xb9, 0xfb, 0xb7, 0xdc, 0x40, 0x6e, 0x4d, 0x16}
)

type cr3HeaderInfo struct {
	orientation uint16
	thmb        []byte // 160x120 JPEG inside moov/uuid(meta)/THMB
	prvwOff     int64  // file offset of uuid(preview) box from CTBO[2]
	prvwSize    int64  // byte length of uuid(preview) box from CTBO[2]
}

// extractCR3StripThumb reads only the first 128 KiB of a Canon CR3 file and
// extracts its embedded ~16 KB THMB JPEG turned upright by CMT1's orientation.
func extractCR3StripThumb(path string, minSide int) ([]byte, bool) {
	head, err := readHead(path)
	if err != nil {
		return nil, false
	}
	info := inspectCR3Header(head, minSide)
	if len(info.thmb) == 0 {
		return nil, false
	}
	return info.thmb, true
}

// extractCR3GridFast reads the first 128 KiB of a Canon CR3 file to locate the
// CTBO preview box (~1620x1080 JPEG, ~200-350 KB) and reads only that slice,
// avoiding downloading and demosaicing the entire 25-45 MB CR3 file over SMB.
// It also returns the small THMB JPEG when present as a progressive fallback.
func extractCR3GridFast(path string, fileSize int64, gridMinSide, stripMinSide int) (prvw []byte, thmb []byte) {
	head, err := readHead(path)
	if err != nil {
		return nil, nil
	}
	info := inspectCR3Header(head, stripMinSide)
	if info.prvwOff <= 0 || info.prvwSize <= 56 || info.prvwSize > maxMPFPreview || info.prvwOff+info.prvwSize > fileSize {
		return nil, info.thmb
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, info.thmb
	}
	defer f.Close()

	box := make([]byte, info.prvwSize)
	if _, err := f.ReadAt(box, info.prvwOff); err != nil {
		return nil, info.thmb
	}
	raw := parseCR3PreviewBox(box)
	if len(raw) == 0 {
		return nil, info.thmb
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.ColorModel == color.GrayModel || max(cfg.Width, cfg.Height) < gridMinSide {
		return nil, info.thmb
	}
	out := make([]byte, len(raw))
	copy(out, raw)
	if info.orientation > 1 && info.orientation <= 8 {
		out = rawpreview.WithOrientation(out, info.orientation)
	}
	return out, info.thmb
}

// inspectCR3Header parses moov -> uuid(cr3MetaUUID) -> {CMT1, THMB, CTBO}
// from the file's header prefix.
func inspectCR3Header(buf []byte, minThumbSide int) cr3HeaderInfo {
	var info cr3HeaderInfo
	if !isCR3Prefix(buf) {
		return info
	}
	var rawThumb []byte
	walkISOBMFFBoxes(buf, func(typ string, payload []byte) {
		if typ != "moov" {
			return
		}
		walkISOBMFFBoxes(payload, func(ctyp string, cpayload []byte) {
			if ctyp != "uuid" || len(cpayload) < 16 || !bytes.Equal(cpayload[:16], cr3MetaUUID[:]) {
				return
			}
			walkISOBMFFBoxes(cpayload[16:], func(mtyp string, mpayload []byte) {
				switch mtyp {
				case "CMT1":
					if ori, _, ok := parseTIFFExif(mpayload, 0); ok && ori >= 1 && ori <= 8 {
						info.orientation = ori
					}
				case "THMB":
					rawThumb = parseCR3THMBPayload(mpayload)
				case "CTBO":
					info.prvwOff, info.prvwSize = parseCR3CTBOPreview(mpayload)
				}
			})
		})
	})
	if len(rawThumb) > 0 {
		if cfg, err := jpeg.DecodeConfig(bytes.NewReader(rawThumb)); err == nil &&
			cfg.ColorModel != color.GrayModel && max(cfg.Width, cfg.Height) >= minThumbSide {
			out := make([]byte, len(rawThumb))
			copy(out, rawThumb)
			if info.orientation > 1 && info.orientation <= 8 {
				out = rawpreview.WithOrientation(out, info.orientation)
			}
			info.thmb = out
		}
	}
	return info
}

func isCR3Prefix(buf []byte) bool {
	if len(buf) < 16 || string(buf[4:8]) != "ftyp" {
		return false
	}
	ftypSize := int(binary.BigEndian.Uint32(buf[0:4]))
	if ftypSize < 16 || ftypSize > len(buf) {
		return false
	}
	if string(buf[8:12]) == "crx " {
		return true
	}
	for i := 16; i+4 <= ftypSize; i += 4 {
		if string(buf[i:i+4]) == "crx " {
			return true
		}
	}
	return false
}

// walkISOBMFFBoxes iterates ISO Base Media File Format boxes in buf, calling
// fn(type, payload) for each complete box.
func walkISOBMFFBoxes(buf []byte, fn func(typ string, payload []byte)) {
	for pos := 0; pos+8 <= len(buf); {
		size := uint64(binary.BigEndian.Uint32(buf[pos : pos+4]))
		typ := string(buf[pos+4 : pos+8])
		hdr := uint64(8)
		switch size {
		case 1:
			if pos+16 > len(buf) {
				return
			}
			size = binary.BigEndian.Uint64(buf[pos+8 : pos+16])
			hdr = 16
		case 0:
			size = uint64(len(buf) - pos)
		}
		if size < hdr || uint64(pos)+size > uint64(len(buf)) {
			return
		}
		fn(typ, buf[pos+int(hdr):pos+int(size)])
		pos += int(size)
	}
}

// parseCR3THMBPayload extracts the JPEG bytes from a Canon THMB box payload:
// 4B version/flags, 2B width, 2B height, 4B jpegSize, 4B reserved, then JPEG.
func parseCR3THMBPayload(payload []byte) []byte {
	if len(payload) < 18 {
		return nil
	}
	jpegSize := int(binary.BigEndian.Uint32(payload[8:12]))
	const jpegStart = 16
	if jpegSize < 4 || jpegStart+jpegSize > len(payload) {
		return nil
	}
	raw := payload[jpegStart : jpegStart+jpegSize]
	if raw[0] != 0xff || raw[1] != 0xd8 {
		return nil
	}
	return raw
}

// parseCR3CTBOPreview extracts the file offset and byte length of entry index 2
// (the PRVW uuid box) from a Canon CTBO offset table payload.
func parseCR3CTBOPreview(payload []byte) (off, size int64) {
	if len(payload) < 4 {
		return 0, 0
	}
	count := int(binary.BigEndian.Uint32(payload[0:4]))
	for i := range count {
		base := 4 + i*20
		if base+20 > len(payload) {
			break
		}
		idx := binary.BigEndian.Uint32(payload[base : base+4])
		if idx == 2 {
			o := binary.BigEndian.Uint64(payload[base+4 : base+12])
			s := binary.BigEndian.Uint64(payload[base+12 : base+20])
			return int64(o), int64(s)
		}
	}
	return 0, 0
}

// parseCR3PreviewBox extracts the JPEG bytes from a uuid(cr3PreviewUUID) box:
// 8B header, 16B UUID, 8B flags/version, then a PRVW box whose payload has a
// 16-byte header (4B version/flags, 2B unknown, 2B width, 2B height, 2B unknown,
// 4B jpegSize) followed by the JPEG bytes.
func parseCR3PreviewBox(box []byte) []byte {
	var raw []byte
	walkISOBMFFBoxes(box, func(typ string, payload []byte) {
		if typ != "uuid" || len(payload) < 24 || !bytes.Equal(payload[:16], cr3PreviewUUID[:]) {
			return
		}
		walkISOBMFFBoxes(payload[24:], func(ptyp string, ppayload []byte) {
			if ptyp != "PRVW" || len(ppayload) < 20 {
				return
			}
			jpegSize := int(binary.BigEndian.Uint32(ppayload[12:16]))
			const jpegStart = 16
			if jpegSize < 4 || jpegStart+jpegSize > len(ppayload) {
				return
			}
			b := ppayload[jpegStart : jpegStart+jpegSize]
			if b[0] == 0xff && b[1] == 0xd8 {
				raw = b
			}
		})
	})
	return raw
}
