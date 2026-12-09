//go:build darwin

package clipinfo

import (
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

// cmTimeValid is kCMTimeFlags_Valid; a time without it, or with one of
// the flags for an infinity or an indefinite time, has no length.
const (
	cmTimeValid      = 1
	cmTimeNotNumeric = 4 | 8 | 16
)

// cgSize is CoreGraphics' CGSize, cgAffineTransform its
// CGAffineTransform.
type (
	cgSize            struct{ Width, Height float64 }
	cgAffineTransform struct{ A, B, C, D, Tx, Ty float64 }
)

// creationDateID is the identifier of QuickTime's creation date, the
// one an iPhone and many cameras write with its time zone.
const creationDateID = "mdta/com.apple.quicktime.creationdate"

var (
	loadOnce sync.Once
	loadErr  error

	poolPush func() uintptr
	poolPop  func(uintptr)

	classNSURL, classNSString, classAsset, classMetadataItem objc.Class

	selFileURL, selWithUTF8, selUTF8, selAsset, selDuration, selTracks,
	selCount, selFirst, selNaturalSize, selTransform, selMetadata,
	selFiltered, selStringValue objc.SEL
)

func load() error {
	loadOnce.Do(func() {
		for _, fw := range []string{
			"/System/Library/Frameworks/Foundation.framework/Foundation",
			"/System/Library/Frameworks/AVFoundation.framework/AVFoundation",
		} {
			if _, loadErr = purego.Dlopen(fw, purego.RTLD_NOW|purego.RTLD_GLOBAL); loadErr != nil {
				return
			}
		}
		lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			loadErr = err
			return
		}
		purego.RegisterLibFunc(&poolPush, lib, "objc_autoreleasePoolPush")
		purego.RegisterLibFunc(&poolPop, lib, "objc_autoreleasePoolPop")
		classNSURL = objc.GetClass("NSURL")
		classNSString = objc.GetClass("NSString")
		classAsset = objc.GetClass("AVURLAsset")
		classMetadataItem = objc.GetClass("AVMetadataItem")
		if classNSURL == 0 || classNSString == 0 || classAsset == 0 || classMetadataItem == 0 {
			loadErr = ErrUnreadable
			return
		}
		selFileURL = objc.RegisterName("fileURLWithPath:")
		selWithUTF8 = objc.RegisterName("stringWithUTF8String:")
		selUTF8 = objc.RegisterName("UTF8String")
		selAsset = objc.RegisterName("URLAssetWithURL:options:")
		selDuration = objc.RegisterName("duration")
		selTracks = objc.RegisterName("tracksWithMediaType:")
		selCount = objc.RegisterName("count")
		selFirst = objc.RegisterName("firstObject")
		selNaturalSize = objc.RegisterName("naturalSize")
		selTransform = objc.RegisterName("preferredTransform")
		selMetadata = objc.RegisterName("metadata")
		selFiltered = objc.RegisterName("metadataItemsFromArray:filteredByIdentifier:")
		selStringValue = objc.RegisterName("stringValue")
	})
	return loadErr
}

func read(path string) (Info, error) {
	if err := load(); err != nil {
		return Info{}, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := poolPush()
	defer poolPop(pool)

	str := nsString(path)
	if str == 0 {
		return Info{}, ErrUnreadable
	}
	asset := objc.ID(classAsset).Send(selAsset, objc.ID(classNSURL).Send(selFileURL, str), objc.ID(0))
	if asset == 0 {
		return Info{}, ErrUnreadable
	}
	var info Info
	info.Length = duration(objc.Send[cmTime](asset, selDuration))
	if track := first(asset.Send(selTracks, nsString("vide"))); track != 0 {
		size := objc.Send[cgSize](track, selNaturalSize)
		t := objc.Send[cgAffineTransform](track, selTransform)
		info.Width, info.Height = upright(size.Width, size.Height, t.A, t.B, t.C, t.D)
	}
	if items := asset.Send(selMetadata); items != 0 {
		dated := objc.ID(classMetadataItem).Send(selFiltered, items, nsString(creationDateID))
		if item := first(dated); item != 0 {
			if t, ok := parseCreationDate(goString(item.Send(selStringValue))); ok {
				info.Recorded = t
			}
		}
	}
	if info.Length == 0 && info.Width == 0 {
		return info, ErrUnreadable
	}
	return info, nil
}

// first is an NSArray's first item, 0 for none.
func first(array objc.ID) objc.ID {
	if array == 0 || objc.Send[uint](array, selCount) == 0 {
		return 0
	}
	return array.Send(selFirst)
}

// nsString is s as an autoreleased NSString.
func nsString(s string) objc.ID {
	b := append([]byte(s), 0)
	str := objc.ID(classNSString).Send(selWithUTF8, unsafe.Pointer(&b[0]))
	runtime.KeepAlive(b)
	return str
}

// goString is an NSString's text, "" for none.
func goString(str objc.ID) string {
	if str == 0 {
		return ""
	}
	p := objc.Send[*byte](str, selUTF8)
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

// duration is t as a duration, 0 when it isn't a number of seconds.
func duration(t cmTime) time.Duration {
	if t.Flags&cmTimeValid == 0 || t.Flags&cmTimeNotNumeric != 0 || t.Timescale <= 0 || t.Value <= 0 {
		return 0
	}
	sec := t.Value / int64(t.Timescale)
	rem := t.Value % int64(t.Timescale)
	return time.Duration(sec)*time.Second + time.Duration(rem)*time.Second/time.Duration(t.Timescale)
}
