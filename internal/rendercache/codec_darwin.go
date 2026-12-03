//go:build darwin

package rendercache

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	cfUTF8Encoding  = 0x08000100
	cfNumberFloat64 = 6

	// CGImageAlphaInfo values.
	alphaPremultipliedLast = 1
	alphaNoneSkipLast      = 5

	// vImage flags.
	vImageHighQualityResampling = 32
	vImageNoAllocate            = 512
)

// vImageBuffer is vImage_Buffer.
type vImageBuffer struct {
	data     unsafe.Pointer
	height   uintptr
	width    uintptr
	rowBytes uintptr
}

// vImageCGImageFormat is vImage_CGImageFormat.
type vImageCGImageFormat struct {
	bitsPerComponent uint32
	bitsPerPixel     uint32
	colorSpace       uintptr
	bitmapInfo       uint32
	version          uint32
	decode           uintptr
	renderingIntent  int32
	_                int32
}

var (
	codecOnce sync.Once
	codecErr  error

	cfRelease           func(uintptr)
	cfDataCreate        func(alloc uintptr, bytes *byte, n int) uintptr
	cfDataCreateMutable func(alloc uintptr, capacity int) uintptr
	cfDataGetLength     func(data uintptr) int
	cfDataGetBytePtr    func(data uintptr) *byte
	cfStringCreate      func(alloc uintptr, bytes *byte, n int, encoding uint32, bom bool) uintptr
	cfNumberCreate      func(alloc uintptr, kind int, value unsafe.Pointer) uintptr
	cfDictionaryCreate  func(alloc uintptr, keys, values *uintptr, n int, keyCB, valueCB uintptr) uintptr

	cgColorSpaceCreateWithName func(name uintptr) uintptr
	cgDataProviderWithCFData   func(data uintptr) uintptr
	cgImageCreate              func(w, h, bitsPerComponent, bitsPerPixel, bytesPerRow uintptr, space uintptr, info uint32, provider, decode uintptr, interpolate bool, intent int32) uintptr
	cgImageGetWidth            func(image uintptr) uintptr
	cgImageGetHeight           func(image uintptr) uintptr

	cgImageSourceCreateWithData func(data, options uintptr) uintptr
	cgImageSourceCreateImage    func(source uintptr, index uintptr, options uintptr) uintptr
	cgImageDestCreateWithData   func(data, uti uintptr, count uintptr, options uintptr) uintptr
	cgImageDestAddImage         func(dest, image, properties uintptr)
	cgImageDestFinalize         func(dest uintptr) bool

	vImageInitWithCGImage func(buf *vImageBuffer, format *vImageCGImageFormat, background uintptr, image uintptr, flags uint32) int
	vImageScaleARGB8888   func(src, dst *vImageBuffer, temp uintptr, flags uint32) int

	cfTrue          uintptr
	cfKeyCallbacks  uintptr
	cfValCallbacks  uintptr
	keyLossyQuality uintptr
	keyShouldCache  uintptr
	utiJPEG         uintptr
	srgb            uintptr
)

func loadCodec() error {
	codecOnce.Do(func() {
		open := func(path string) uintptr {
			lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil && codecErr == nil {
				codecErr = err
			}
			return lib
		}
		cf := open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
		cg := open("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
		io := open("/System/Library/Frameworks/ImageIO.framework/ImageIO")
		acc := open("/System/Library/Frameworks/Accelerate.framework/Accelerate")
		if codecErr != nil {
			return
		}
		sym := func(lib uintptr, name string) uintptr {
			addr, err := purego.Dlsym(lib, name)
			if err != nil && codecErr == nil {
				codecErr = err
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
		reg := func(fptr any, lib uintptr, name string) {
			if sym(lib, name) != 0 {
				purego.RegisterLibFunc(fptr, lib, name)
			}
		}
		reg(&cfRelease, cf, "CFRelease")
		reg(&cfDataCreate, cf, "CFDataCreate")
		reg(&cfDataCreateMutable, cf, "CFDataCreateMutable")
		reg(&cfDataGetLength, cf, "CFDataGetLength")
		reg(&cfDataGetBytePtr, cf, "CFDataGetBytePtr")
		reg(&cfStringCreate, cf, "CFStringCreateWithBytes")
		reg(&cfNumberCreate, cf, "CFNumberCreate")
		reg(&cfDictionaryCreate, cf, "CFDictionaryCreate")
		reg(&cgColorSpaceCreateWithName, cg, "CGColorSpaceCreateWithName")
		reg(&cgDataProviderWithCFData, cg, "CGDataProviderCreateWithCFData")
		reg(&cgImageCreate, cg, "CGImageCreate")
		reg(&cgImageGetWidth, cg, "CGImageGetWidth")
		reg(&cgImageGetHeight, cg, "CGImageGetHeight")
		reg(&cgImageSourceCreateWithData, io, "CGImageSourceCreateWithData")
		reg(&cgImageSourceCreateImage, io, "CGImageSourceCreateImageAtIndex")
		reg(&cgImageDestCreateWithData, io, "CGImageDestinationCreateWithData")
		reg(&cgImageDestAddImage, io, "CGImageDestinationAddImage")
		reg(&cgImageDestFinalize, io, "CGImageDestinationFinalize")
		reg(&vImageInitWithCGImage, acc, "vImageBuffer_InitWithCGImage")
		reg(&vImageScaleARGB8888, acc, "vImageScale_ARGB8888")
		cfTrue = deref(cf, "kCFBooleanTrue")
		cfKeyCallbacks = sym(cf, "kCFTypeDictionaryKeyCallBacks")
		cfValCallbacks = sym(cf, "kCFTypeDictionaryValueCallBacks")
		keyLossyQuality = deref(io, "kCGImageDestinationLossyCompressionQuality")
		keyShouldCache = deref(io, "kCGImageSourceShouldCacheImmediately")
		sRGBName := deref(cg, "kCGColorSpaceSRGB")
		if codecErr != nil {
			return
		}
		jpeg := "public.jpeg"
		utiJPEG = cfStringCreate(0, unsafe.StringData(jpeg), len(jpeg), cfUTF8Encoding, false)
		srgb = cgColorSpaceCreateWithName(sRGBName)
		if utiJPEG == 0 || srgb == 0 {
			codecErr = errors.New("rendercache: ImageIO setup failed")
		}
	})
	return codecErr
}

func release(ref uintptr) {
	if ref != 0 {
		cfRelease(ref)
	}
}

func dict(key, value uintptr) uintptr {
	keys, values := []uintptr{key}, []uintptr{value}
	return cfDictionaryCreate(0, &keys[0], &values[0], 1, cfKeyCallbacks, cfValCallbacks)
}

// Encode stores img as an sRGB JPEG of the given quality (0 to 1). ImageIO
// writes sRGB without an embedded profile and reads it back as sRGB.
func Encode(img *image.RGBA, quality float64) ([]byte, error) {
	if err := loadCodec(); err != nil {
		return nil, err
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("rendercache: empty image")
	}
	pix := img.Pix
	if img.Stride != w*4 || len(pix) != w*h*4 {
		tight := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			copy(tight.Pix[y*w*4:(y+1)*w*4], img.Pix[img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y):])
		}
		pix = tight.Pix
	}
	data := cfDataCreate(0, &pix[0], len(pix)) // a copy CoreGraphics owns
	runtime.KeepAlive(pix)
	defer release(data)
	provider := cgDataProviderWithCFData(data)
	if provider == 0 {
		return nil, errors.New("rendercache: CGDataProvider failed")
	}
	defer release(provider)
	cgimg := cgImageCreate(uintptr(w), uintptr(h), 8, 32, uintptr(w*4), srgb, alphaNoneSkipLast, provider, 0, false, 0)
	if cgimg == 0 {
		return nil, errors.New("rendercache: CGImageCreate failed")
	}
	defer release(cgimg)
	out := cfDataCreateMutable(0, 0)
	defer release(out)
	dest := cgImageDestCreateWithData(out, utiJPEG, 1, 0)
	if dest == 0 {
		return nil, errors.New("rendercache: no JPEG encoder")
	}
	defer release(dest)
	q := cfNumberCreate(0, cfNumberFloat64, unsafe.Pointer(&quality))
	defer release(q)
	props := dict(keyLossyQuality, q)
	defer release(props)
	cgImageDestAddImage(dest, cgimg, props)
	if !cgImageDestFinalize(dest) {
		return nil, errors.New("rendercache: JPEG encoding failed")
	}
	n := cfDataGetLength(out)
	b := make([]byte, n)
	copy(b, unsafe.Slice(cfDataGetBytePtr(out), n))
	return b, nil
}

// DecodeFit decodes an encoded picture, in sRGB, and shrinks it to maxEdge
// pixels on its long side with vImage's high-quality resampling (no change
// when it already fits or maxEdge is not positive).
func DecodeFit(data []byte, maxEdge int) (*image.RGBA, error) {
	if err := loadCodec(); err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("rendercache: no data")
	}
	cfd := cfDataCreate(0, &data[0], len(data))
	runtime.KeepAlive(data)
	defer release(cfd)
	src := cgImageSourceCreateWithData(cfd, 0)
	if src == 0 {
		return nil, errors.New("rendercache: unreadable picture")
	}
	defer release(src)
	opts := dict(keyShouldCache, cfTrue)
	defer release(opts)
	cgimg := cgImageSourceCreateImage(src, 0, opts)
	if cgimg == 0 {
		return nil, errors.New("rendercache: undecodable picture")
	}
	defer release(cgimg)
	w, h := int(cgImageGetWidth(cgimg)), int(cgImageGetHeight(cgimg))
	format := vImageCGImageFormat{bitsPerComponent: 8, bitsPerPixel: 32, colorSpace: srgb, bitmapInfo: alphaPremultipliedLast}
	full := image.NewRGBA(image.Rect(0, 0, w, h))
	whole := vImageBuffer{data: unsafe.Pointer(&full.Pix[0]), height: uintptr(h), width: uintptr(w), rowBytes: uintptr(full.Stride)}
	if e := vImageInitWithCGImage(&whole, &format, 0, cgimg, vImageNoAllocate); e != 0 {
		return nil, fmt.Errorf("rendercache: vImage conversion failed (%d)", e)
	}
	dw, dh := fitSize(w, h, maxEdge)
	if dw == w && dh == h {
		return full, nil
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	fit := vImageBuffer{data: unsafe.Pointer(&out.Pix[0]), height: uintptr(dh), width: uintptr(dw), rowBytes: uintptr(out.Stride)}
	e := vImageScaleARGB8888(&whole, &fit, 0, vImageHighQualityResampling)
	runtime.KeepAlive(full)
	runtime.KeepAlive(out)
	if e != 0 {
		return nil, fmt.Errorf("rendercache: vImage scaling failed (%d)", e)
	}
	return out, nil
}

// Supported reports whether masters can be encoded and decoded here.
func Supported() bool { return loadCodec() == nil }

// Shrink returns img shrunk to maxEdge pixels on its long side with vImage's
// high-quality resampling, or img itself when it already fits.
func Shrink(img *image.RGBA, maxEdge int) (*image.RGBA, error) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	dw, dh := fitSize(w, h, maxEdge)
	if dw == w && dh == h {
		return img, nil
	}
	if err := loadCodec(); err != nil {
		return nil, err
	}
	src := vImageBuffer{
		data:     unsafe.Pointer(&img.Pix[img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y)]),
		height:   uintptr(h),
		width:    uintptr(w),
		rowBytes: uintptr(img.Stride),
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	dst := vImageBuffer{data: unsafe.Pointer(&out.Pix[0]), height: uintptr(dh), width: uintptr(dw), rowBytes: uintptr(out.Stride)}
	e := vImageScaleARGB8888(&src, &dst, 0, vImageHighQualityResampling)
	runtime.KeepAlive(img)
	runtime.KeepAlive(out)
	if e != 0 {
		return nil, fmt.Errorf("rendercache: vImage scaling failed (%d)", e)
	}
	return out, nil
}
