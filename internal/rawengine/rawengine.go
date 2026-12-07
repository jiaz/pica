// Package rawengine provides progressive, camera-profiled RAW rendering
// backed by a prebuilt libpica_raw shared library loaded through purego
// (no cgo). When the native library is absent (for example in headless tests
// or before prebuilt libraries are bundled), Available reports false and
// callers fall back to embedded previews.
package rawengine

import (
	"context"
	"embed"
	"errors"
	"image"
	"path/filepath"
	"strings"
	"time"
)

// Preserve nsgo-natives.yaml and its license files when vendoring.
//
//go:embed nsgo-natives.yaml licenses/*
var _ embed.FS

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

// ProfileGroup categorizes available camera profiles for grouped menu display.
type ProfileGroup uint8

const (
	ProfileBuiltin ProfileGroup = iota
	ProfileAdobe
	ProfileCamera
	ProfileCustom
)

// ProfileOption describes one camera profile selectable for a RAW photo.
type ProfileOption struct {
	Name  string
	Group ProfileGroup
}

// LensSource identifies where a RAW photo's automatic lens correction comes from.
type LensSource uint8

const (
	LensSourceNone LensSource = iota
	LensSourceAdobe
	LensSourceBuiltin
	LensSourceLensfun
)

// LensAlignment controls how lens distortion correction is scaled when a
// camera's in-camera JPEG ISP differs from Adobe Lightroom Classic.
type LensAlignment uint8

const (
	// LensAlignmentLightroom matches Adobe Camera Raw / Lightroom Classic (default).
	LensAlignmentLightroom LensAlignment = iota
	// LensAlignmentCamera matches the camera's in-camera JPEG distortion
	// correction (for example, Sony E-mount SubIFD 0x7037 tables).
	LensAlignmentCamera
)

// DataDirs returns the folders the RAW engine reads camera profiles, lens
// profiles and the Lensfun database from, Pica's own first.
func DataDirs() []string { return defaultDataDirs() }

// LensfunDir returns the directory where Pica installs the optional Lensfun
// fallback database (<primaryDataDir>/lensfun), matching the directory watched
// live by rawmakase-core's lensfun::installed::Handle.
func LensfunDir() string {
	dirs := defaultDataDirs()
	if len(dirs) == 0 || dirs[0] == "" {
		return ""
	}
	return filepath.Join(dirs[0], "lensfun")
}

// Request describes a single RAW render pass.
type Request struct {
	Path           string
	MaxEdge        int           // long edge in physical pixels; 0 renders full resolution
	Full           bool          // force full-resolution demosaic instead of a half-size draft
	Profile        string        // desired camera profile name; "" uses the photo's default
	LensCorrection bool          // apply automatic lens distortion & vignetting correction
	LensAlignment  LensAlignment // Lightroom Classic (default) or in-camera JPEG alignment
}

// Frame is a rendered 8-bit sRGB RGBA image ready for display alongside the
// photo's true upright full-resolution pixel dimensions, available camera
// profiles, and matched lens correction metadata.
type Frame struct {
	Image          *image.RGBA
	FullWidth      int
	FullHeight     int
	Full           bool
	Camera         string
	Profile        string
	Profiles       []ProfileOption
	LensCorrection bool
	LensAlignment  LensAlignment
	LensProfile    string
	LensSource     LensSource
	OnGPU          bool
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

// Keeper is an Engine that can hold a photo ready to develop again at once,
// which a change of its profile or lens correction starts from (NativeEngine).
type Keeper interface {
	// Keep holds the renderer, with what it made of path, until d passes
	// instead of letting it go once idle; an empty path or a d of 0 ends
	// that. It returns without waiting for a render in flight.
	Keep(path string, d time.Duration)
	// Ready reports whether path develops again at once: its full-size
	// decode and the renderer's work on it are in memory. It returns without
	// waiting for a render in flight, and is false during one.
	Ready(path string) bool
}
