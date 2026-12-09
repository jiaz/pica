//go:build darwin

package thumbcache

import (
	"errors"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// cmTime is CoreMedia's CMTime.
type cmTime struct {
	Value     int64
	Timescale int32
	Flags     uint32
	Epoch     int64
}

// cmTimeValid is kCMTimeFlags_Valid; a time without it, or with
// kCMTimeFlags_Indefinite (16) or an infinity, has no length.
const (
	cmTimeValid      = 1
	cmTimeNotNumeric = 4 | 8 | 16
)

// cgSize is CoreGraphics' CGSize.
type cgSize struct{ Width, Height float64 }

var (
	avOnce sync.Once
	avErr  error

	autoreleasePoolPush func() uintptr
	autoreleasePoolPop  func(uintptr)
	cgImageRelease      func(uintptr)

	classNSURL          objc.Class
	classNSString       objc.Class
	classAVURLAsset     objc.Class
	classImageGenerator objc.Class

	selFileURLWithPath      objc.SEL
	selStringWithUTF8String objc.SEL
	selURLAssetWithURL      objc.SEL
	selGeneratorWithAsset   objc.SEL
	selSetAppliesTransform  objc.SEL
	selSetMaximumSize       objc.SEL
	selCopyCGImage          objc.SEL
	selDuration             objc.SEL
)

func loadAVFoundation() error {
	avOnce.Do(func() {
		if avErr = loadImageIO(); avErr != nil {
			return
		}
		if _, avErr = purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_NOW|purego.RTLD_GLOBAL); avErr != nil {
			return
		}
		if _, avErr = purego.Dlopen("/System/Library/Frameworks/AVFoundation.framework/AVFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL); avErr != nil {
			return
		}
		lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			avErr = err
			return
		}
		purego.RegisterLibFunc(&autoreleasePoolPush, lib, "objc_autoreleasePoolPush")
		purego.RegisterLibFunc(&autoreleasePoolPop, lib, "objc_autoreleasePoolPop")
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			avErr = err
			return
		}
		purego.RegisterLibFunc(&cgImageRelease, cg, "CGImageRelease")

		classNSURL = objc.GetClass("NSURL")
		classNSString = objc.GetClass("NSString")
		classAVURLAsset = objc.GetClass("AVURLAsset")
		classImageGenerator = objc.GetClass("AVAssetImageGenerator")
		if classNSURL == 0 || classNSString == 0 || classAVURLAsset == 0 || classImageGenerator == 0 {
			avErr = errors.New("thumbcache: AVFoundation is missing")
			return
		}
		selFileURLWithPath = objc.RegisterName("fileURLWithPath:")
		selStringWithUTF8String = objc.RegisterName("stringWithUTF8String:")
		selURLAssetWithURL = objc.RegisterName("URLAssetWithURL:options:")
		selGeneratorWithAsset = objc.RegisterName("assetImageGeneratorWithAsset:")
		selSetAppliesTransform = objc.RegisterName("setAppliesPreferredTrackTransform:")
		selSetMaximumSize = objc.RegisterName("setMaximumSize:")
		selCopyCGImage = objc.RegisterName("copyCGImageAtTime:actualTime:error:")
		selDuration = objc.RegisterName("duration")
	})
	return avErr
}

// clipFrame reads the clip at path with AVFoundation: its first frame,
// turned as it plays and at most maxPixels on its long side, as a JPEG, and
// its length (0 when it has none). A clip AVFoundation can't open or
// decode has no frame, and returns an error with whatever length it read.
// It blocks while AVFoundation decodes, so it runs off the main thread.
func clipFrame(path string, maxPixels int) ([]byte, time.Duration, error) {
	if err := loadAVFoundation(); err != nil {
		return nil, 0, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := autoreleasePoolPush()
	defer autoreleasePoolPop(pool)

	cpath := append([]byte(path), 0)
	str := objc.ID(classNSString).Send(selStringWithUTF8String, unsafe.Pointer(&cpath[0]))
	runtime.KeepAlive(cpath)
	if str == 0 {
		return nil, 0, errors.New("thumbcache: invalid clip path")
	}
	url := objc.ID(classNSURL).Send(selFileURLWithPath, str)
	asset := objc.ID(classAVURLAsset).Send(selURLAssetWithURL, url, objc.ID(0))
	if asset == 0 {
		return nil, 0, errors.New("thumbcache: cannot open clip")
	}
	length := cmDuration(objc.Send[cmTime](asset, selDuration))

	gen := objc.ID(classImageGenerator).Send(selGeneratorWithAsset, asset)
	if gen == 0 {
		return nil, length, errors.New("thumbcache: cannot read clip frames")
	}
	gen.Send(selSetAppliesTransform, true)
	gen.Send(selSetMaximumSize, cgSize{float64(maxPixels), float64(maxPixels)})
	var nsErr objc.ID
	img := objc.Send[uintptr](gen, selCopyCGImage, cmTime{Timescale: 1, Flags: cmTimeValid}, unsafe.Pointer(nil), unsafe.Pointer(&nsErr))
	if img == 0 {
		return nil, length, errors.New("thumbcache: clip has no frame")
	}
	defer cgImageRelease(img)
	data, err := encodeCGImage(img)
	return data, length, err
}

// cmDuration is t as a duration, 0 when it isn't a number of seconds.
func cmDuration(t cmTime) time.Duration {
	if t.Flags&cmTimeValid == 0 || t.Flags&cmTimeNotNumeric != 0 || t.Timescale <= 0 || t.Value <= 0 {
		return 0
	}
	sec := t.Value / int64(t.Timescale)
	rem := t.Value % int64(t.Timescale)
	return time.Duration(sec)*time.Second + time.Duration(rem)*time.Second/time.Duration(t.Timescale)
}
