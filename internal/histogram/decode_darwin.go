//go:build darwin

package histogram

import (
	"errors"
	"image"
	"runtime"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	cfNumberFloat64               = 6
	cgImageAlphaPremultipliedLast = 1
	cgBitmapByteOrder32Big        = 4 << 12
)

type cgPoint struct {
	_    structs.HostLayout
	X, Y float64
}

type cgSize struct {
	_    structs.HostLayout
	W, H float64
}

type cgRect struct {
	_      structs.HostLayout
	Origin cgPoint
	Size   cgSize
}

var (
	cgOnce sync.Once
	cgErr  error

	cfRelease                  func(uintptr)
	cfDataCreate               func(alloc uintptr, bytes *byte, n int) uintptr
	cfNumberCreate             func(alloc uintptr, kind int, value unsafe.Pointer) uintptr
	cfDictionaryCreate         func(alloc uintptr, keys, values *uintptr, n int, keyCB, valueCB uintptr) uintptr
	cfURLCreateFromFSRep       func(alloc uintptr, buf *byte, n int, isDir bool) uintptr
	cgImageGetWidth            func(uintptr) int
	cgImageGetHeight           func(uintptr) int
	cgColorSpaceCreateWithName func(name uintptr) uintptr
	cgBitmapContextCreate      func(data uintptr, w, h, bits, row, space uintptr, info uint32) uintptr
	cgContextDrawImage         func(ctx uintptr, r cgRect, img uintptr)
	cgImageSourceCreateWithURL func(url, options uintptr) uintptr
	cgImageSourceCreateData    func(data, options uintptr) uintptr
	cgImageSourceCreateThumb   func(src uintptr, i int, options uintptr) uintptr

	cfTrue          uintptr
	cfKeyCallbacks  uintptr
	cfValCallbacks  uintptr
	keyAlways       uintptr
	keyUpright      uintptr
	keyMaxPixelSize uintptr
	keyShouldCache  uintptr
	srgbSpace       uintptr
)

func loadCoreGraphics() error {
	cgOnce.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			cgErr = err
			return
		}
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			cgErr = err
			return
		}
		io, err := purego.Dlopen("/System/Library/Frameworks/ImageIO.framework/ImageIO", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			cgErr = err
			return
		}

		reg := purego.RegisterLibFunc
		reg(&cfRelease, cf, "CFRelease")
		reg(&cfDataCreate, cf, "CFDataCreate")
		reg(&cfNumberCreate, cf, "CFNumberCreate")
		reg(&cfDictionaryCreate, cf, "CFDictionaryCreate")
		reg(&cfURLCreateFromFSRep, cf, "CFURLCreateFromFileSystemRepresentation")
		reg(&cgImageGetWidth, cg, "CGImageGetWidth")
		reg(&cgImageGetHeight, cg, "CGImageGetHeight")
		reg(&cgColorSpaceCreateWithName, cg, "CGColorSpaceCreateWithName")
		reg(&cgBitmapContextCreate, cg, "CGBitmapContextCreate")
		reg(&cgContextDrawImage, cg, "CGContextDrawImage")
		reg(&cgImageSourceCreateWithURL, io, "CGImageSourceCreateWithURL")
		reg(&cgImageSourceCreateData, io, "CGImageSourceCreateWithData")
		reg(&cgImageSourceCreateThumb, io, "CGImageSourceCreateThumbnailAtIndex")

		sym := func(lib uintptr, name string) uintptr {
			addr, e := purego.Dlsym(lib, name)
			if e != nil && cgErr == nil {
				cgErr = e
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
		keyUpright = deref(io, "kCGImageSourceCreateThumbnailWithTransform")
		keyMaxPixelSize = deref(io, "kCGImageSourceThumbnailMaxPixelSize")
		keyShouldCache = deref(io, "kCGImageSourceShouldCacheImmediately")
		srgbName := deref(cg, "kCGColorSpaceSRGB")
		if srgbName != 0 {
			srgbSpace = cgColorSpaceCreateWithName(srgbName)
		}
		if srgbSpace == 0 && cgErr == nil {
			cgErr = errors.New("histogram: cannot create sRGB color space")
		}
	})
	return cgErr
}

func cfFree(ref uintptr) {
	if ref != 0 {
		cfRelease(ref)
	}
}

func decodeFromSource(src uintptr, maxEdge int) (*image.RGBA, error) {
	if maxEdge <= 0 {
		maxEdge = 512
	}
	maxVal := float64(maxEdge)
	maxNum := cfNumberCreate(0, cfNumberFloat64, unsafe.Pointer(&maxVal))
	if maxNum == 0 {
		return nil, errors.New("histogram: cannot allocate maxPixelSize")
	}
	defer cfFree(maxNum)

	keys := []uintptr{keyAlways, keyUpright, keyMaxPixelSize, keyShouldCache}
	vals := []uintptr{cfTrue, cfTrue, maxNum, cfTrue}
	opts := cfDictionaryCreate(0, &keys[0], &vals[0], len(keys), cfKeyCallbacks, cfValCallbacks)
	if opts == 0 {
		return nil, errors.New("histogram: cannot allocate options dictionary")
	}
	defer cfFree(opts)

	cgImg := cgImageSourceCreateThumb(src, 0, opts)
	if cgImg == 0 {
		return nil, errors.New("histogram: cannot decode image")
	}
	defer cfFree(cgImg)

	w := cgImageGetWidth(cgImg)
	h := cgImageGetHeight(cgImg)
	if w <= 0 || h <= 0 {
		return nil, errors.New("histogram: empty image")
	}

	out := image.NewRGBA(image.Rect(0, 0, w, h))
	ctx := cgBitmapContextCreate(
		uintptr(unsafe.Pointer(&out.Pix[0])),
		uintptr(w),
		uintptr(h),
		8,
		uintptr(out.Stride),
		srgbSpace,
		cgImageAlphaPremultipliedLast|cgBitmapByteOrder32Big,
	)
	if ctx == 0 {
		runtime.KeepAlive(out.Pix)
		return nil, errors.New("histogram: cannot create bitmap context")
	}
	defer cfFree(ctx)

	cgContextDrawImage(ctx, cgRect{Size: cgSize{W: float64(w), H: float64(h)}}, cgImg)
	runtime.KeepAlive(out.Pix)
	return out, nil
}

// DecodeSample decodes an upright, sRGB 8-bit RGBA sample of path scaled to at
// most maxEdge pixels on its long side via macOS ImageIO + CoreGraphics.
func DecodeSample(path string, maxEdge int) (*image.RGBA, error) {
	if path == "" {
		return nil, errors.New("histogram: empty path")
	}
	if err := loadCoreGraphics(); err != nil {
		return nil, err
	}
	url := cfURLCreateFromFSRep(0, unsafe.StringData(path), len(path), false)
	runtime.KeepAlive(path)
	if url == 0 {
		return nil, errors.New("histogram: invalid path")
	}
	defer cfFree(url)

	src := cgImageSourceCreateWithURL(url, 0)
	if src == 0 {
		return nil, errors.New("histogram: unsupported image file")
	}
	defer cfFree(src)

	return decodeFromSource(src, maxEdge)
}

// DecodeSampleBytes decodes an upright, sRGB 8-bit RGBA sample from encoded
// image bytes (such as a RAW's embedded JPEG preview) scaled to at most
// maxEdge pixels on its long side.
func DecodeSampleBytes(data []byte, maxEdge int) (*image.RGBA, error) {
	if len(data) == 0 {
		return nil, errors.New("histogram: empty data")
	}
	if err := loadCoreGraphics(); err != nil {
		return nil, err
	}
	cfData := cfDataCreate(0, &data[0], len(data))
	runtime.KeepAlive(data)
	if cfData == 0 {
		return nil, errors.New("histogram: cannot wrap data")
	}
	defer cfFree(cfData)

	src := cgImageSourceCreateData(cfData, 0)
	if src == 0 {
		return nil, errors.New("histogram: unsupported image bytes")
	}
	defer cfFree(src)

	return decodeFromSource(src, maxEdge)
}
