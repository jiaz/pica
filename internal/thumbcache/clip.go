package thumbcache

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// ErrNoFrame is a clip with no frame to show: one macOS can't decode, or
// one that isn't a clip at all.
var ErrNoFrame = errors.New("thumbcache: clip has no frame")

// ErrNotCached is a clip whose thumbnail isn't on disk, asked for from the
// disk alone.
var ErrNotCached = errors.New("thumbcache: not cached")

// Clip is a clip's thumbnail: its first frame as a JPEG of at most
// GridMaxPixels on its long side (nil when it has none), its length (0
// when it has none) and its file's size.
type Clip struct {
	Frame  []byte
	Length time.Duration
	Size   int64
}

// Clip returns the thumbnail of the clip at path: from the disk cache, or
// read with AVFoundation (clipFrame) and stored there, unless cachedOnly,
// when a miss is ErrNotCached. The frame is the clip's first, the one the
// stage shows on arriving at it, so the tile and the stage agree. One
// cache entry, the grid's, serves the filmstrip too, and holds the length
// in a JPEG comment, so a cached clip is never opened again and Carry
// carries both. A clip with no frame returns ErrNoFrame, with its length
// and size, and stores nothing, so it is read again next time.
func (c *Cache) Clip(path string, cachedOnly bool) (Clip, error) {
	st, err := os.Stat(path)
	if err != nil {
		return Clip{}, err
	}
	if !st.Mode().IsRegular() {
		return Clip{Size: st.Size()}, ErrNoFrame
	}
	abs := filepath.Clean(path)
	key := cacheKey("g", abs, st.Size(), st.ModTime().UnixNano())
	if data, ok := c.readDisk(key); ok {
		return Clip{Frame: data, Length: ClipLength(data), Size: st.Size()}, nil
	}
	if cachedOnly {
		return Clip{Size: st.Size()}, ErrNotCached
	}
	frame, length, err := clipFrame(abs, GridMaxPixels)
	if err != nil || len(frame) == 0 {
		return Clip{Length: length, Size: st.Size()}, ErrNoFrame
	}
	frame = withClipLength(frame, length)
	c.writeDisk(key, frame)
	return Clip{Frame: frame, Length: length, Size: st.Size()}, nil
}

// SaveClip stores frame, a picture of the clip at path in any format
// ImageIO reads (the thumbnail a camera wrote beside it), as that clip's
// thumbnail with its length, unless it has one already. An import gives
// a clip it copies the camera's thumbnail this way. It reports whether
// the clip has a thumbnail from frame.
func (c *Cache) SaveClip(path string, frame []byte, length time.Duration) bool {
	if c == nil || c.dir == "" || path == "" || len(frame) == 0 {
		return false
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	key := cacheKey("g", filepath.Clean(path), st.Size(), st.ModTime().UnixNano())
	if _, err := os.Stat(c.filePath(key)); err == nil {
		return false
	}
	thumb, err := encodeThumbFromBytes(frame, GridMaxPixels)
	if err != nil || len(thumb) == 0 {
		return false
	}
	c.writeDisk(key, withClipLength(thumb, length))
	_, err = os.Stat(c.filePath(key))
	return err == nil
}

// clipLengthTag starts the JPEG comment that holds a clip's length in
// nanoseconds.
const clipLengthTag = "pica.clip.length="

// withClipLength puts length in a comment right after the JPEG's start, if
// it is a JPEG and the clip has a length.
func withClipLength(jpeg []byte, length time.Duration) []byte {
	if length <= 0 || len(jpeg) < 2 || jpeg[0] != 0xFF || jpeg[1] != 0xD8 {
		return jpeg
	}
	body := clipLengthTag + strconv.FormatInt(int64(length), 10)
	out := make([]byte, 0, len(jpeg)+4+len(body))
	out = append(out, 0xFF, 0xD8, 0xFF, 0xFE)
	out = binary.BigEndian.AppendUint16(out, uint16(2+len(body)))
	out = append(out, body...)
	return append(out, jpeg[2:]...)
}

// ClipLength is the length withClipLength put in a clip's thumbnail, 0
// when it has none.
func ClipLength(jpeg []byte) time.Duration {
	if len(jpeg) < 6 || !bytes.Equal(jpeg[:4], []byte{0xFF, 0xD8, 0xFF, 0xFE}) {
		return 0
	}
	n := int(binary.BigEndian.Uint16(jpeg[4:6]))
	if n < 2 || 4+n > len(jpeg) {
		return 0
	}
	body, ok := bytes.CutPrefix(jpeg[6:4+n], []byte(clipLengthTag))
	if !ok {
		return 0
	}
	ns, err := strconv.ParseInt(string(body), 10, 64)
	if err != nil || ns <= 0 {
		return 0
	}
	return time.Duration(ns)
}
