//go:build darwin

package thumbcache

import (
	"errors"
	"io"
	"os"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	cfUTF8Encoding   = 0x08000100
	cfNumberFloat64  = 6
	thumbJPEGQuality = 0.82

	thumbModeEmbeddedOnly = 0
	thumbModeIfAbsent     = 1
	thumbModeAlways       = 2
)

var (
	imageioOnce sync.Once
	imageioErr  error

	cfRelease                  func(uintptr)
	cfDataCreate               func(alloc uintptr, bytes *byte, n int) uintptr
	cfDataCreateMutable        func(alloc uintptr, capacity int) uintptr
	cfDataGetLength            func(data uintptr) int
	cfDataSetLength            func(data uintptr, n int)
	cfDataGetBytePtr           func(data uintptr) *byte
	cfDataGetMutableBytePtr    func(data uintptr) *byte
	cfStringCreateWithBytes    func(alloc uintptr, bytes *byte, n int, encoding uint32, bom bool) uintptr
	cfNumberCreate             func(alloc uintptr, kind int, value unsafe.Pointer) uintptr
	cfDictionaryCreate         func(alloc uintptr, keys, values *uintptr, n int, keyCB, valueCB uintptr) uintptr
	cfURLCreateFromFSRep       func(alloc uintptr, buf *byte, n int, isDir bool) uintptr
	cgImageGetWidth            func(uintptr) int
	cgImageGetHeight           func(uintptr) int
	cgImageSourceCreateWithURL func(url, options uintptr) uintptr
	cgImageSourceCreateData    func(data, options uintptr) uintptr
	cgImageSourceCreateThumb   func(src uintptr, i int, options uintptr) uintptr
	cgImageDestCreateWithData  func(data, uti uintptr, count int, options uintptr) uintptr
	cgImageDestAddImage        func(dest, image, properties uintptr)
	cgImageDestFinalize        func(dest uintptr) bool

	cfTrue          uintptr
	cfKeyCallbacks  uintptr
	cfValCallbacks  uintptr
	keyAlways       uintptr
	keyIfAbsent     uintptr
	keyUpright      uintptr
	keyMaxPixelSize uintptr
	keyShouldCache  uintptr
	keyLossyQuality uintptr
	utiJPEG         uintptr
)

func loadImageIO() error {
	imageioOnce.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			imageioErr = err
			return
		}
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			imageioErr = err
			return
		}
		io, err := purego.Dlopen("/System/Library/Frameworks/ImageIO.framework/ImageIO", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			imageioErr = err
			return
		}

		reg := purego.RegisterLibFunc
		reg(&cfRelease, cf, "CFRelease")
		reg(&cfDataCreate, cf, "CFDataCreate")
		reg(&cfDataCreateMutable, cf, "CFDataCreateMutable")
		reg(&cfDataGetLength, cf, "CFDataGetLength")
		reg(&cfDataSetLength, cf, "CFDataSetLength")
		reg(&cfDataGetBytePtr, cf, "CFDataGetBytePtr")
		reg(&cfDataGetMutableBytePtr, cf, "CFDataGetMutableBytePtr")
		reg(&cfStringCreateWithBytes, cf, "CFStringCreateWithBytes")
		reg(&cfNumberCreate, cf, "CFNumberCreate")
		reg(&cfDictionaryCreate, cf, "CFDictionaryCreate")
		reg(&cfURLCreateFromFSRep, cf, "CFURLCreateFromFileSystemRepresentation")
		reg(&cgImageGetWidth, cg, "CGImageGetWidth")
		reg(&cgImageGetHeight, cg, "CGImageGetHeight")
		reg(&cgImageSourceCreateWithURL, io, "CGImageSourceCreateWithURL")
		reg(&cgImageSourceCreateData, io, "CGImageSourceCreateWithData")
		reg(&cgImageSourceCreateThumb, io, "CGImageSourceCreateThumbnailAtIndex")
		reg(&cgImageDestCreateWithData, io, "CGImageDestinationCreateWithData")
		reg(&cgImageDestAddImage, io, "CGImageDestinationAddImage")
		reg(&cgImageDestFinalize, io, "CGImageDestinationFinalize")

		sym := func(lib uintptr, name string) uintptr {
			addr, e := purego.Dlsym(lib, name)
			if e != nil && imageioErr == nil {
				imageioErr = e
			}
			return addr
		}
		deref := func(lib uintptr, name string) uintptr {
			addr := sym(lib, name)
			if addr == 0 {
				return 0
			}
			return **(**uintptr)(unsafe.Pointer(&addr))
		}

		cfTrue = deref(cf, "kCFBooleanTrue")
		cfKeyCallbacks = sym(cf, "kCFTypeDictionaryKeyCallBacks")
		cfValCallbacks = sym(cf, "kCFTypeDictionaryValueCallBacks")
		keyAlways = deref(io, "kCGImageSourceCreateThumbnailFromImageAlways")
		keyIfAbsent = deref(io, "kCGImageSourceCreateThumbnailFromImageIfAbsent")
		keyUpright = deref(io, "kCGImageSourceCreateThumbnailWithTransform")
		keyMaxPixelSize = deref(io, "kCGImageSourceThumbnailMaxPixelSize")
		keyShouldCache = deref(io, "kCGImageSourceShouldCacheImmediately")
		keyLossyQuality = deref(io, "kCGImageDestinationLossyCompressionQuality")

		s := "public.jpeg"
		utiJPEG = cfStringCreateWithBytes(0, unsafe.StringData(s), len(s), cfUTF8Encoding, false)
	})
	return imageioErr
}

func release(ref uintptr) {
	if ref != 0 {
		cfRelease(ref)
	}
}

func floatNumber(v float64) uintptr {
	return cfNumberCreate(0, cfNumberFloat64, unsafe.Pointer(&v))
}

func makeDict(keys, values []uintptr) uintptr {
	return cfDictionaryCreate(0, &keys[0], &values[0], len(keys), cfKeyCallbacks, cfValCallbacks)
}

func encodeFromSource(src uintptr, maxPixels int, mode int) ([]byte, int, error) {
	maxNum := floatNumber(float64(maxPixels))
	defer release(maxNum)
	keys := []uintptr{keyUpright, keyMaxPixelSize, keyShouldCache}
	vals := []uintptr{cfTrue, maxNum, cfTrue}
	switch mode {
	case thumbModeAlways:
		keys = append(keys, keyAlways)
		vals = append(vals, cfTrue)
	case thumbModeIfAbsent:
		keys = append(keys, keyIfAbsent)
		vals = append(vals, cfTrue)
	}
	opts := makeDict(keys, vals)
	defer release(opts)

	img := cgImageSourceCreateThumb(src, 0, opts)
	if img == 0 {
		return nil, 0, errors.New("thumbcache: cannot decode thumbnail")
	}
	defer release(img)

	side := max(cgImageGetWidth(img), cgImageGetHeight(img))
	b, err := encodeCGImage(img)
	return b, side, err
}

// encodeCGImage encodes the CGImage img as a thumbnail JPEG.
func encodeCGImage(img uintptr) ([]byte, error) {
	out := cfDataCreateMutable(0, 0)
	if out == 0 {
		return nil, errors.New("thumbcache: cannot allocate output data")
	}
	defer release(out)

	dest := cgImageDestCreateWithData(out, utiJPEG, 1, 0)
	if dest == 0 {
		return nil, errors.New("thumbcache: cannot create image destination")
	}
	defer release(dest)

	q := floatNumber(thumbJPEGQuality)
	defer release(q)
	props := makeDict([]uintptr{keyLossyQuality}, []uintptr{q})
	defer release(props)

	cgImageDestAddImage(dest, img, props)
	if !cgImageDestFinalize(dest) {
		return nil, errors.New("thumbcache: cannot finalize JPEG thumbnail")
	}

	n := cfDataGetLength(out)
	if n <= 0 {
		return nil, errors.New("thumbcache: empty JPEG thumbnail")
	}
	b := make([]byte, n)
	copy(b, unsafe.Slice(cfDataGetBytePtr(out), n))
	return b, nil
}

// encodeThumbFromBytes downscales encoded image bytes (such as a RAW's
// embedded preview) to an upright JPEG of at most maxPixels on its long side.
func encodeThumbFromBytes(data []byte, maxPixels int) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("thumbcache: empty data")
	}
	if err := loadImageIO(); err != nil {
		return nil, err
	}
	cfData := cfDataCreate(0, &data[0], len(data))
	runtime.KeepAlive(data)
	if cfData == 0 {
		return nil, errors.New("thumbcache: cannot wrap image bytes")
	}
	defer release(cfData)

	src := cgImageSourceCreateData(cfData, 0)
	if src == 0 {
		return nil, errors.New("thumbcache: unsupported image data")
	}
	defer release(src)

	b, _, err := encodeFromSource(src, maxPixels, thumbModeAlways)
	return b, err
}

// encodeEmbeddedThumbFromFile extracts ONLY an embedded container thumbnail
// (such as a HEIC/HEIF/AVIF thmb item) via CGImageSourceCreateWithURL without
// falling back to reading and decoding the full multi-megabyte main image.
func encodeEmbeddedThumbFromFile(path string, maxPixels int) ([]byte, int, error) {
	return encodeThumbFromFileMode(path, maxPixels, thumbModeEmbeddedOnly)
}

// encodeThumbFromFileData reads the whole file at path with ordinary file
// reads, into memory ImageIO owns, and encodes a thumbnail JPEG of at most
// maxPixels on its long side from the full image, returning the encoded bytes
// and resulting long side in pixels. On a network volume macOS keeps a file
// read this way in its cache for about two minutes, so a read of it in that
// time (the stage opening the photo, or another thumbnail of it) is served
// from memory; a file ImageIO opens from its path leaves that cache as soon
// as ImageIO is done with it and is fetched from the server again.
func encodeThumbFromFileData(path string, maxPixels int) ([]byte, int, error) {
	if path == "" {
		return nil, 0, ErrUseOriginal
	}
	if err := loadImageIO(); err != nil {
		return nil, 0, ErrUseOriginal
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	size := st.Size()
	if size <= 0 || size > maxInMemorySource {
		return nil, 0, errors.New("thumbcache: file size outside the in-memory range")
	}

	buf := cfDataCreateMutable(0, 0)
	if buf == 0 {
		return nil, 0, errors.New("thumbcache: cannot allocate source data")
	}
	defer release(buf)
	cfDataSetLength(buf, int(size))
	ptr := cfDataGetMutableBytePtr(buf)
	if ptr == nil {
		return nil, 0, errors.New("thumbcache: cannot allocate source data")
	}
	n, err := io.ReadFull(f, unsafe.Slice(ptr, int(size)))
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, 0, err
	}
	if int64(n) < size {
		cfDataSetLength(buf, n)
	}

	src := cgImageSourceCreateData(buf, 0)
	if src == 0 {
		return nil, 0, errors.New("thumbcache: unsupported image data")
	}
	defer release(src)

	return encodeFromSource(src, maxPixels, thumbModeAlways)
}

// encodeThumbFromFile opens path via CGImageSourceCreateWithURL and encodes a
// thumbnail JPEG of at most maxPixels on its long side, returning the encoded
// bytes and resulting long side in pixels.
func encodeThumbFromFile(path string, maxPixels int, always bool) ([]byte, int, error) {
	mode := thumbModeIfAbsent
	if always {
		mode = thumbModeAlways
	}
	return encodeThumbFromFileMode(path, maxPixels, mode)
}

func encodeThumbFromFileMode(path string, maxPixels int, mode int) ([]byte, int, error) {
	if path == "" {
		return nil, 0, ErrUseOriginal
	}
	if err := loadImageIO(); err != nil {
		return nil, 0, ErrUseOriginal
	}
	url := cfURLCreateFromFSRep(0, unsafe.StringData(path), len(path), false)
	runtime.KeepAlive(path)
	if url == 0 {
		return nil, 0, errors.New("thumbcache: invalid file path")
	}
	defer release(url)

	src := cgImageSourceCreateWithURL(url, 0)
	if src == 0 {
		return nil, 0, errors.New("thumbcache: unsupported image file")
	}
	defer release(src)

	return encodeFromSource(src, maxPixels, mode)
}
