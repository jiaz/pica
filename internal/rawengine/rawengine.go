// Package rawengine provides progressive, camera-profiled RAW rendering
// backed by a prebuilt libpica_raw shared library loaded through purego
// (no cgo). When the native library is absent (for example in headless tests
// or before prebuilt libraries are bundled), Available reports false and
// callers fall back to embedded previews.
package rawengine

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"strings"
)

// ErrUnavailable reports that the native RAW rendering library is not present
// on this machine or target.
var ErrUnavailable = errors.New("rawengine: native RAW library unavailable")

// rawExts are the camera RAW file extensions handled by the progressive RAW
// rendering pipeline.
var rawExts = map[string]bool{
	"dng": true, "cr2": true, "cr3": true, "crw": true,
	"nef": true, "nrw": true,
	"arw": true, "srf": true, "sr2": true,
	"raf": true,
	"orf": true,
	"rw2": true, "rwl": true,
	"pef": true,
	"srw": true,
	"3fr": true, "fff": true, "iiq": true,
	"erf": true, "kdc": true, "dcr": true, "mos": true, "mrw": true,
	"x3f": true,
}

// IsRAW reports whether path names a camera RAW file eligible for progressive
// RAW decoding.
func IsRAW(path string) bool {
	if path == "" {
		return false
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	return rawExts[ext]
}

// PreferFullDirect reports whether a RAW format gains little from a separate
// half-size decode pass before full decoding. Compressed Fujifilm X-Trans RAF
// files spend most of their time decompressing the sensor stream in either
// mode, and Linear DNG files (such as Apple ProRAW) are already demosaiced.
func PreferFullDirect(path string) bool {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	return ext == "raf" || ext == "dng"
}

// Request describes a single RAW render pass.
type Request struct {
	Path    string
	MaxEdge int  // long edge in physical pixels; 0 renders full resolution
	Full    bool // force full-resolution demosaic instead of a half-size draft
}

// Frame is a rendered 8-bit sRGB RGBA image ready for display alongside the
// photo's true upright full-resolution pixel dimensions.
type Frame struct {
	Image      *image.RGBA
	FullWidth  int
	FullHeight int
	Full       bool
	Profile    string
	OnGPU      bool
}

// Engine renders camera RAW files progressively and supports cancellation and
// explicit eviction so memory stays flat while stepping through large folders.
type Engine interface {
	Available() bool
	Warmup()
	Render(ctx context.Context, req Request) (Frame, error)
	Evict(keepPath string)
	Close()
}
