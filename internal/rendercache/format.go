package rendercache

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
)

// metaTag starts the comment segment holding a master's Meta.
const metaTag = "PICA-RENDER/1\n"

var errNoMeta = errors.New("rendercache: no master metadata")

// withMeta returns jpeg with a comment segment holding meta right after its
// start of image, where readMeta finds it in the file's first bytes.
func withMeta(jpeg []byte, meta Meta) ([]byte, error) {
	if len(jpeg) < 4 || jpeg[0] != 0xFF || jpeg[1] != 0xD8 {
		return nil, errors.New("rendercache: not a JPEG")
	}
	js, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	payload := len(metaTag) + len(js)
	if payload+2 > 0xFFFF {
		return nil, errors.New("rendercache: master metadata too large")
	}
	out := make([]byte, 0, len(jpeg)+4+payload)
	out = append(out, 0xFF, 0xD8, 0xFF, 0xFE)
	out = binary.BigEndian.AppendUint16(out, uint16(payload+2))
	out = append(out, metaTag...)
	out = append(out, js...)
	return append(out, jpeg[2:]...), nil
}

// readMeta finds the Meta in a master's segments before its image data.
func readMeta(data []byte) (Meta, error) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return Meta{}, errNoMeta
	}
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xFF {
			return Meta{}, errNoMeta
		}
		marker := data[i+1]
		if marker == 0xDA || marker == 0xD9 { // start of scan, end of image
			return Meta{}, errNoMeta
		}
		n := int(binary.BigEndian.Uint16(data[i+2:]))
		if n < 2 || i+2+n > len(data) {
			return Meta{}, errNoMeta
		}
		seg := data[i+4 : i+2+n]
		if marker == 0xFE && bytes.HasPrefix(seg, []byte(metaTag)) {
			var m Meta
			if err := json.Unmarshal(seg[len(metaTag):], &m); err != nil {
				return Meta{}, err
			}
			return m, nil
		}
		i += 2 + n
	}
	return Meta{}, errNoMeta
}
