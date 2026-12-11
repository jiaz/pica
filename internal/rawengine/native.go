package rawengine

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// rendererIdle is how long the engine keeps its renderer after a render. The
// renderer keeps what it made of the last photo until another photo replaces
// it: the photo's pyramid, its stages before color, and on the GPU the photo
// and its samples, about 1.9 GB for a 33-megapixel photo developed in full.
// While it has them, rendering the photo again with another profile or lens
// setting takes 30–65 ms instead of about 200 ms. Once the engine is idle they are
// given back, with the large blocks libpica_raw kept for reuse (from 0.2.3),
// and the photo's decode stays until Evict. Keep holds them longer for a
// photo whose profile is being chosen.
var rendererIdle = time.Second

const (
	minABIVersion = 2
	maxABIVersion = 5
	engineBuildID = "pica-raw-ffi-4"
)

type cPhotoInfo struct {
	RawWidth     uint32
	RawHeight    uint32
	ProfileCount uint32
	IsRendered   uint32
}

type cFrame struct {
	Ptr        *byte
	Len        uintptr
	Cap        uintptr
	Width      uint32
	Height     uint32
	FullWidth  uint32
	FullHeight uint32
	OnGPU      uint8
	_pad       [3]byte
}

type ffiFuncs struct {
	abiVersion             func() uint32
	lastError              func(buf *byte, cap uintptr) uintptr
	ctxNew                 func(cacheDir, dataDirs, buildID string) uintptr
	ctxFree                func(ctx uintptr)
	cancelNew              func() uintptr
	cancelTrigger          func(cancel uintptr)
	cancelFree             func(cancel uintptr)
	open                   func(ctx uintptr, path string, cancel uintptr, outInfo *cPhotoInfo) uintptr
	photoCamera            func(photo uintptr, buf *byte, cap uintptr) uintptr
	photoProfile           func(photo uintptr, buf *byte, cap uintptr) uintptr
	photoProfileCount      func(photo uintptr) uint32
	photoProfileName       func(photo uintptr, idx uint32, buf *byte, cap uintptr) uintptr
	photoProfileGroup      func(photo uintptr, idx uint32) uint8
	photoSetProfile        func(photo uintptr, name string) int32
	photoSetLensCorrection func(photo uintptr, enabled uint8) int32
	photoSetLensAlignment  func(photo uintptr, align uint8) int32
	photoLensProfile       func(photo uintptr, buf *byte, cap uintptr) uintptr
	photoLensSource        func(photo uintptr) uint8
	hasLensAPI             bool
	hasLensAlignAPI        bool
	photoExif              func(path string, out *cExif) int32
	embeddedPreview        func(path string, minSide uint32, out *cPreview) int32
	previewFree            func(p *cPreview)
	hasFileFactsAPI        bool
	photoFree              func(photo uintptr)
	decode                 func(photo uintptr, full uint8, cancel uintptr) uintptr
	imageFree              func(img uintptr)
	rendererNew            func(ctx uintptr) uintptr
	rendererFree           func(r uintptr)
	renderFit              func(r, photo, img uintptr, maxEdge uint32, cancel uintptr, out *cFrame) int32
	renderRegion           func(r, photo, img uintptr, x, y, w, h uint32, cancel uintptr, out *cFrame) int32
	frameFree              func(f *cFrame)
}

var (
	libOnce sync.Once
	libPath string
	lib     *ffiFuncs
	libErr  error
)

// findLibrary locates libpica_raw via PICA_RAW_LIB, NSGo's bundled library
// path beside the executable / inside Contents/Frameworks, or a local Cargo
// release build when running from a source checkout.
func findLibrary() string {
	if env := strings.TrimSpace(os.Getenv("PICA_RAW_LIB")); env != "" {
		if _, err := os.Stat(env); err == nil {
			return env
		}
	}
	name := libFileName()
	if name == "" {
		return ""
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		p := bundledLibPath(exe)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		dir := wd
		for range 6 {
			candidate := filepath.Join(dir, "native", "pica-raw-ffi", "target", "release", name)
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return ""
}

// FindLibrary returns where libpica_raw would be loaded from, as the engine
// finds it, without loading it; "" when it finds none.
func FindLibrary() string { return findLibrary() }

func loadNativeLib() (*ffiFuncs, error) {
	libOnce.Do(func() {
		p := findLibrary()
		if p == "" {
			libErr = ErrUnavailable
			return
		}
		h, err := openSharedLib(p)
		if err != nil {
			libErr = fmt.Errorf("rawengine: dlopen %s: %w", p, err)
			return
		}
		f := &ffiFuncs{}
		purego.RegisterLibFunc(&f.abiVersion, h, "pica_raw_abi_version")
		abi := f.abiVersion()
		if abi < minABIVersion || abi > maxABIVersion {
			libErr = fmt.Errorf("rawengine: ABI version %d, want %d..%d", abi, minABIVersion, maxABIVersion)
			return
		}
		purego.RegisterLibFunc(&f.lastError, h, "pica_raw_last_error")
		purego.RegisterLibFunc(&f.ctxNew, h, "pica_raw_ctx_new")
		purego.RegisterLibFunc(&f.ctxFree, h, "pica_raw_ctx_free")
		purego.RegisterLibFunc(&f.cancelNew, h, "pica_raw_cancel_new")
		purego.RegisterLibFunc(&f.cancelTrigger, h, "pica_raw_cancel_trigger")
		purego.RegisterLibFunc(&f.cancelFree, h, "pica_raw_cancel_free")
		purego.RegisterLibFunc(&f.open, h, "pica_raw_open")
		purego.RegisterLibFunc(&f.photoCamera, h, "pica_raw_photo_camera")
		purego.RegisterLibFunc(&f.photoProfile, h, "pica_raw_photo_profile")
		purego.RegisterLibFunc(&f.photoProfileCount, h, "pica_raw_photo_profile_count")
		purego.RegisterLibFunc(&f.photoProfileName, h, "pica_raw_photo_profile_name")
		purego.RegisterLibFunc(&f.photoProfileGroup, h, "pica_raw_photo_profile_group")
		purego.RegisterLibFunc(&f.photoSetProfile, h, "pica_raw_photo_set_profile")
		if abi >= 3 {
			purego.RegisterLibFunc(&f.photoSetLensCorrection, h, "pica_raw_photo_set_lens_correction")
			purego.RegisterLibFunc(&f.photoLensProfile, h, "pica_raw_photo_lens_profile")
			purego.RegisterLibFunc(&f.photoLensSource, h, "pica_raw_photo_lens_source")
			f.hasLensAPI = true
		}
		if abi >= 4 {
			purego.RegisterLibFunc(&f.photoSetLensAlignment, h, "pica_raw_photo_set_lens_alignment")
			f.hasLensAlignAPI = true
		}
		if abi >= 5 {
			purego.RegisterLibFunc(&f.photoExif, h, "pica_raw_photo_exif")
			purego.RegisterLibFunc(&f.embeddedPreview, h, "pica_raw_embedded_preview")
			purego.RegisterLibFunc(&f.previewFree, h, "pica_raw_preview_free")
			f.hasFileFactsAPI = true
		}
		purego.RegisterLibFunc(&f.photoFree, h, "pica_raw_photo_free")
		purego.RegisterLibFunc(&f.decode, h, "pica_raw_decode")
		purego.RegisterLibFunc(&f.imageFree, h, "pica_raw_image_free")
		purego.RegisterLibFunc(&f.rendererNew, h, "pica_raw_renderer_new")
		purego.RegisterLibFunc(&f.rendererFree, h, "pica_raw_renderer_free")
		purego.RegisterLibFunc(&f.renderFit, h, "pica_raw_render_fit")
		purego.RegisterLibFunc(&f.renderRegion, h, "pica_raw_render_region")
		purego.RegisterLibFunc(&f.frameFree, h, "pica_raw_frame_free")
		libPath = p
		lib = f
	})
	return lib, libErr
}

func (f *ffiFuncs) errString() string {
	buf := make([]byte, 1024)
	n := f.lastError(&buf[0], uintptr(len(buf)))
	if n == 0 {
		return "unknown native RAW error"
	}
	return string(buf[:n])
}

// NativeEngine wraps libpica_raw with a GPU/CPU renderer, let go of while
// idle (rendererIdle), and a 1-photo active decode cache so memory stays flat
// while browsing.
type NativeEngine struct {
	mu       sync.Mutex
	closed   bool
	ctx      uintptr
	renderer uintptr
	// renders counts renders, so a release scheduled after one is dropped
	// once another starts.
	renders uint64
	idle    *time.Timer

	// km guards what Keep and Ready read without waiting for a render: the
	// photo whose renderer is held past rendererIdle and until when, and the
	// photo that develops again at once.
	km        sync.Mutex
	keepPath  string
	keepUntil time.Time
	readyPath string

	activePath           string
	activePhoto          uintptr
	activeCamera         string
	activeProfile        string
	activeDefaultProfile string
	activeProfiles       []ProfileOption
	activeLensCorrection bool
	activeLensAlignment  LensAlignment
	activeLensProfile    string
	activeLensSource     LensSource
	activeHalf           uintptr
	activeFull           uintptr
	activeFullW          int
	activeFullH          int
	activeRawW           int
	activeRawH           int
}

// NewNative returns a NativeEngine that lazily initializes the shared library
// and GPU renderer on first Warmup or Render call.
func NewNative() *NativeEngine {
	return &NativeEngine{}
}

// Available reports whether libpica_raw was found and loaded with a matching ABI.
func (e *NativeEngine) Available() bool {
	if e == nil {
		return false
	}
	f, err := loadNativeLib()
	return err == nil && f != nil
}

// LibraryPath returns the resolved path to libpica_raw if loaded, else "".
func LibraryPath() string {
	_, _ = loadNativeLib()
	return libPath
}

// LoadError returns the error encountered while loading libpica_raw, if any.
func LoadError() error {
	_, err := loadNativeLib()
	return err
}

// Warmup initializes the native context and renderer in the background so GPU
// device setup finishes off the cold-start path.
func (e *NativeEngine) Warmup() {
	if e == nil || !e.Available() {
		return
	}
	go func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if !e.closed {
			_, _ = e.ensureLocked()
		}
	}()
}

func (e *NativeEngine) ensureLocked() (*ffiFuncs, error) {
	if e.closed {
		return nil, errors.New("rawengine: engine closed")
	}
	f, err := loadNativeLib()
	if err != nil {
		return nil, err
	}
	if e.ctx == 0 {
		var dirs []string
		for i, d := range defaultDataDirs() {
			if d == "" {
				continue
			}
			if i == 0 {
				// Always keep Pica's primary data dir first so rawmakase-core's
				// lensfun::installed::Handle watches <primary>/lensfun live even
				// before the user downloads the Lensfun database.
				_ = os.MkdirAll(d, 0o755)
				dirs = append(dirs, d)
				continue
			}
			if st, err := os.Stat(d); err == nil && st.IsDir() {
				dirs = append(dirs, d)
			}
		}
		dataDirs := strings.Join(dirs, "\n")
		cacheDir := defaultCacheDir()
		if cacheDir != "" {
			_ = os.MkdirAll(cacheDir, 0o755)
		}
		e.ctx = f.ctxNew(cacheDir, dataDirs, engineBuildID)
		if e.ctx == 0 {
			return nil, fmt.Errorf("rawengine: init context: %s", f.errString())
		}
	}
	if e.renderer == 0 {
		e.renderer = f.rendererNew(e.ctx)
		if e.renderer == 0 {
			return nil, fmt.Errorf("rawengine: init renderer: %s", f.errString())
		}
	}
	return f, nil
}

func (e *NativeEngine) clearActiveLocked(f *ffiFuncs) {
	if f == nil {
		return
	}
	e.setReady("")
	if e.activeHalf != 0 {
		f.imageFree(e.activeHalf)
		e.activeHalf = 0
	}
	if e.activeFull != 0 {
		f.imageFree(e.activeFull)
		e.activeFull = 0
	}
	if e.activePhoto != 0 {
		f.photoFree(e.activePhoto)
		e.activePhoto = 0
	}
	e.activePath = ""
	e.activeCamera = ""
	e.activeProfile = ""
	e.activeDefaultProfile = ""
	e.activeProfiles = nil
	e.activeLensCorrection = false
	e.activeLensProfile = ""
	e.activeLensSource = LensSourceNone
	e.activeFullW = 0
	e.activeFullH = 0
	e.activeRawW = 0
	e.activeRawH = 0
}

// releaseRendererLocked frees the renderer and what it keeps of the last
// photo; the next render makes a new one. e.mu is held.
func (e *NativeEngine) releaseRendererLocked() {
	if e.renderer == 0 {
		return
	}
	e.setReady("")
	if f, err := loadNativeLib(); err == nil && f != nil {
		f.rendererFree(e.renderer)
	}
	e.renderer = 0
}

// releaseRendererLater frees the renderer once rendererIdle passes without
// another render, or once the photo it holds is no longer kept (Keep) when
// that is later. e.mu is held.
func (e *NativeEngine) releaseRendererLater() {
	if e.renderer == 0 {
		return
	}
	e.releaseRendererAfter(max(rendererIdle, e.keptFor()))
}

// releaseRendererAfter frees the renderer in d unless a render starts before
// then, waiting on while its photo is kept. e.mu is held.
func (e *NativeEngine) releaseRendererAfter(d time.Duration) {
	if e.idle != nil {
		e.idle.Stop()
	}
	n := e.renders
	e.idle = time.AfterFunc(d, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.renders != n || e.closed {
			return
		}
		if left := e.keptFor(); left > 0 {
			e.releaseRendererAfter(left) // Keep moved the time meanwhile
			return
		}
		e.releaseRendererLocked()
	})
}

// keptFor is how much longer the photo the renderer holds is kept: 0 when it
// is not. e.mu is held.
func (e *NativeEngine) keptFor() time.Duration {
	e.km.Lock()
	defer e.km.Unlock()
	if e.keepPath == "" || e.keepPath != e.activePath {
		return 0
	}
	return max(0, time.Until(e.keepUntil))
}

func (e *NativeEngine) setReady(path string) {
	e.km.Lock()
	e.readyPath = path
	e.km.Unlock()
}

// Keep holds the renderer, with what it made of path, until d passes instead
// of letting it go once idle (rendererIdle): about 1.9 GB for a 33-megapixel
// photo, which a change of the photo's profile or lens correction then
// develops from in 30–65 ms. An empty path or a d of 0 ends that, as does
// keeping another photo or evicting this one. It returns at once: the
// renderer's release follows the new time when the render in flight ends.
func (e *NativeEngine) Keep(path string, d time.Duration) {
	if e == nil {
		return
	}
	e.km.Lock()
	if path == "" || d <= 0 {
		e.keepPath, e.keepUntil = "", time.Time{}
	} else {
		e.keepPath, e.keepUntil = path, time.Now().Add(d)
	}
	e.km.Unlock()
	go func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if !e.closed {
			e.releaseRendererLater()
		}
	}()
}

// Ready reports whether path develops again at once: its full-size decode
// and the renderer's work on it are in memory. It returns without waiting
// for a render in flight, and is false during one.
func (e *NativeEngine) Ready(path string) bool {
	if e == nil || path == "" {
		return false
	}
	e.km.Lock()
	defer e.km.Unlock()
	return e.readyPath == path
}

// Evict releases any cached open photo and decoded sensor buffers whose path
// differs from keepPath (or all of them when keepPath is ""), with what the
// renderer keeps of it.
func (e *NativeEngine) Evict(keepPath string) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.activePath == "" || e.activePath == keepPath {
		return
	}
	if f, err := loadNativeLib(); err == nil && f != nil {
		e.clearActiveLocked(f)
	}
	e.releaseRendererLocked()
}

// Close releases all native handles held by e.
func (e *NativeEngine) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	e.closed = true
	if e.idle != nil {
		e.idle.Stop()
	}
	f, err := loadNativeLib()
	if err != nil || f == nil {
		return
	}
	e.clearActiveLocked(f)
	if e.renderer != 0 {
		f.rendererFree(e.renderer)
		e.renderer = 0
	}
	if e.ctx != 0 {
		f.ctxFree(e.ctx)
		e.ctx = 0
	}
}

// Render decodes and develops req.Path into an 8-bit sRGB RGBA image at the
// requested target long edge, honoring cancellation from ctx.
func (e *NativeEngine) Render(ctx context.Context, req Request) (Frame, error) {
	if e == nil {
		return Frame{}, ErrUnavailable
	}
	if req.Path == "" {
		return Frame{}, errors.New("rawengine: empty path")
	}
	if err := ctx.Err(); err != nil {
		return Frame{}, err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.renders++
	defer e.releaseRendererLater()
	e.setReady("")

	if err := ctx.Err(); err != nil {
		return Frame{}, err
	}
	f, err := e.ensureLocked()
	if err != nil {
		return Frame{}, err
	}

	cancel := f.cancelNew()
	var cancelMu sync.Mutex
	cancelAlive := true
	stop := context.AfterFunc(ctx, func() {
		cancelMu.Lock()
		if cancelAlive {
			f.cancelTrigger(cancel)
		}
		cancelMu.Unlock()
	})
	defer func() {
		stop()
		cancelMu.Lock()
		cancelAlive = false
		f.cancelFree(cancel)
		cancelMu.Unlock()
	}()

	if e.activePath != req.Path {
		e.clearActiveLocked(f)
		var info cPhotoInfo
		photo := f.open(e.ctx, req.Path, cancel, &info)
		if err := ctx.Err(); err != nil {
			if photo != 0 {
				f.photoFree(photo)
			}
			return Frame{}, err
		}
		if photo == 0 {
			return Frame{}, fmt.Errorf("rawengine: open %s: %s", filepath.Base(req.Path), f.errString())
		}
		pbuf := make([]byte, 256)
		cn := f.photoCamera(photo, &pbuf[0], uintptr(len(pbuf)))
		cameraName := string(pbuf[:cn])
		pn := f.photoProfile(photo, &pbuf[0], uintptr(len(pbuf)))
		defaultProfile := string(pbuf[:pn])

		count := f.photoProfileCount(photo)
		profiles := make([]ProfileOption, 0, count)
		for idx := uint32(0); idx < count; idx++ {
			n := f.photoProfileName(photo, idx, &pbuf[0], uintptr(len(pbuf)))
			if n == 0 {
				continue
			}
			profiles = append(profiles, ProfileOption{
				Name:  string(pbuf[:n]),
				Group: ProfileGroup(f.photoProfileGroup(photo, idx)),
			})
		}

		e.activePath = req.Path
		e.activePhoto = photo
		e.activeCamera = cameraName
		e.activeProfile = defaultProfile
		e.activeDefaultProfile = defaultProfile
		e.activeProfiles = profiles
		if f.hasLensAPI {
			ln := f.photoLensProfile(photo, &pbuf[0], uintptr(len(pbuf)))
			e.activeLensProfile = string(pbuf[:ln])
			e.activeLensSource = LensSource(f.photoLensSource(photo))
			e.activeLensCorrection = true
			e.activeLensAlignment = LensAlignmentLightroom
		} else {
			e.activeLensProfile = ""
			e.activeLensSource = LensSourceNone
			e.activeLensCorrection = false
			e.activeLensAlignment = LensAlignmentLightroom
		}
		e.activeRawW = int(info.RawWidth)
		e.activeRawH = int(info.RawHeight)
	}

	wantProfile := req.Profile
	if wantProfile == "" {
		wantProfile = e.activeDefaultProfile
	}
	if wantProfile != e.activeProfile {
		rc := f.photoSetProfile(e.activePhoto, req.Profile)
		if rc != 0 && req.Profile != "" {
			// Requested profile isn't available for this photo (e.g. from another
			// camera or uninstalled .dcp); fall back cleanly to the photo's default.
			rc = f.photoSetProfile(e.activePhoto, "")
		}
		if rc == 0 {
			pbuf := make([]byte, 256)
			pn := f.photoProfile(e.activePhoto, &pbuf[0], uintptr(len(pbuf)))
			e.activeProfile = string(pbuf[:pn])
		}
	}

	if f.hasLensAPI && req.LensCorrection != e.activeLensCorrection {
		var flag uint8
		if req.LensCorrection {
			flag = 1
		}
		if f.photoSetLensCorrection(e.activePhoto, flag) == 0 {
			e.activeLensCorrection = req.LensCorrection
		}
	}

	if f.hasLensAlignAPI && req.LensAlignment != e.activeLensAlignment {
		if f.photoSetLensAlignment(e.activePhoto, uint8(req.LensAlignment)) == 0 {
			e.activeLensAlignment = req.LensAlignment
		}
	}

	// Use Decode::Half for Stage 1 Fit across all RAW formats: Bayer RAWs skip
	// full demosaic + highlight recovery, X-Trans RAFs skip full-res highlight
	// recovery and upload a 4× smaller texture to GPU, and non-mosaic Linear
	// DNGs (such as iPhone ProRAW) automatically decode at full resolution
	// either way. Only escalate to Decode::Full when explicitly requested
	// (e.g., Stage 2 zoom) or when a Full decode is already cached.
	needFull := req.Full || req.MaxEdge == 0 || e.activeFull != 0

	var imgHandle uintptr
	var isFull bool
	if needFull {
		if e.activeFull == 0 {
			// Free half-size decode first so half and full never coexist in RAM.
			if e.activeHalf != 0 {
				f.imageFree(e.activeHalf)
				e.activeHalf = 0
			}
			fullImg := f.decode(e.activePhoto, 1, cancel)
			if err := ctx.Err(); err != nil {
				if fullImg != 0 {
					f.imageFree(fullImg)
				}
				return Frame{}, err
			}
			if fullImg == 0 {
				return Frame{}, fmt.Errorf("rawengine: decode full %s: %s", filepath.Base(req.Path), f.errString())
			}
			e.activeFull = fullImg
		}
		imgHandle = e.activeFull
		isFull = true
	} else {
		if e.activeHalf == 0 {
			halfImg := f.decode(e.activePhoto, 0, cancel)
			if err := ctx.Err(); err != nil {
				if halfImg != 0 {
					f.imageFree(halfImg)
				}
				return Frame{}, err
			}
			if halfImg == 0 {
				return Frame{}, fmt.Errorf("rawengine: decode half %s: %s", filepath.Base(req.Path), f.errString())
			}
			e.activeHalf = halfImg
		}
		imgHandle = e.activeHalf
		isFull = false
	}

	var cf cFrame
	rc := f.renderFit(e.renderer, e.activePhoto, imgHandle, uint32(max(req.MaxEdge, 0)), cancel, &cf)
	if err := ctx.Err(); err != nil {
		f.frameFree(&cf)
		return Frame{}, err
	}
	if rc != 0 {
		f.frameFree(&cf)
		return Frame{}, fmt.Errorf("rawengine: render %s: %s", filepath.Base(req.Path), f.errString())
	}
	defer f.frameFree(&cf)

	if cf.Ptr == nil || cf.Width == 0 || cf.Height == 0 {
		return Frame{}, errors.New("rawengine: empty rendered frame")
	}

	pix := make([]byte, int(cf.Len))
	copy(pix, unsafe.Slice(cf.Ptr, int(cf.Len)))
	rgba := &image.RGBA{
		Pix:    pix,
		Stride: int(cf.Width) * 4,
		Rect:   image.Rect(0, 0, int(cf.Width), int(cf.Height)),
	}

	fullW, fullH, isFull := resolveFullDimensions(int(cf.FullWidth), int(cf.FullHeight), e.activeRawW, e.activeRawH, isFull)
	if fullW > 0 && fullH > 0 {
		e.activeFullW = fullW
		e.activeFullH = fullH
	}
	if needFull {
		e.setReady(req.Path)
	}

	return Frame{
		Image:          rgba,
		FullWidth:      e.activeFullW,
		FullHeight:     e.activeFullH,
		Full:           isFull,
		Camera:         e.activeCamera,
		Profile:        e.activeProfile,
		Profiles:       slices.Clone(e.activeProfiles),
		LensCorrection: e.activeLensCorrection,
		LensAlignment:  e.activeLensAlignment,
		LensProfile:    e.activeLensProfile,
		LensSource:     e.activeLensSource,
		OnGPU:          cf.OnGPU != 0,
	}, nil
}

// resolveFullDimensions reconciles the output size reported by rawmakase-core
// against the sensor's raw dimensions. Mosaic RAWs decoded with Decode::Half
// report half-sized dimensions that must be doubled to reflect the true
// upright sensor size; non-mosaic RAWs (such as Linear ProRAW DNGs) already
// decode at full resolution in Half mode and are reported as Full directly.
func resolveFullDimensions(outW, outH, rawW, rawH int, isFull bool) (int, int, bool) {
	if isFull || rawW <= 0 || rawH <= 0 || outW <= 0 || outH <= 0 {
		return outW, outH, isFull
	}
	rawLong := max(rawW, rawH)
	outLong := max(outW, outH)
	if outLong*4 <= rawLong*3 {
		return outW * 2, outH * 2, false
	}
	return outW, outH, true
}
