package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/jiaz/pica/internal/lensfun"
	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/rawmaster"
	"github.com/jiaz/pica/internal/rendercache"
	"github.com/jiaz/pica/internal/viewport"
)

const (
	// rawMinRenderEdge avoids wasting a decode on tiny transient layout sizes.
	rawMinRenderEdge = 512
	// rawMaxFitEdge caps Stage 1 Fit rendering when frames come straight from
	// the engine (no masters), so Decode::Half + GPU rendering stays fast even
	// on 4K/5K Retina screens. Frames shrunk from cached masters go up to
	// rendercache.MasterEdge, which fits 5K and 6K displays.
	rawMaxFitEdge = 2560
	// rawMaxWholeEdge caps a single Stage 2 zoomed RGBA upload so medium-format
	// RAWs never allocate unbounded staging buffers.
	rawMaxWholeEdge = 8192
	// rawEdgeBucket quantizes Stage 1 Fit target edges so minor stage layout
	// jitters never cancel and restart an in-flight RAW render.
	rawEdgeBucket = 64
	// rawSharpenRatio matches NSGo's 1.25× re-decode threshold when zooming in.
	rawSharpenRatio = 1.25
	// rawFrameBudget bounds the rendered RAW RGBA LRU cache (4–8 fitted RAWs:
	// a 4096-pixel fit is 45 MB, a 2560-pixel one 17 MB) so stepping back and
	// prefetching ahead feel instant while memory stays flat across long
	// folders.
	rawFrameBudget = 192 << 20
	// rawMaxKeepBytes is the largest single frame retained in the LRU after
	// stepping away (a 4096-pixel fit); larger Stage 2 zoomed frames are
	// released immediately.
	rawMaxKeepBytes = 48 << 20
	// rawHoldMax is the longest a RAW photo's embedded preview waits for its
	// cached master before showing anyway.
	rawHoldMax = 250 * time.Millisecond
)

var (
	// rawReadyAfterSwitch is how long the current RAW photo stays ready to
	// develop again at once (holdRawReady) after its profile or lens
	// correction changed, its profile browser closed, or the pointer came
	// over its Profile field: long enough to try another profile, short
	// enough that its neighbours, which wait meanwhile, soon follow the
	// change.
	rawReadyAfterSwitch = 4 * time.Second
	// rawReadyBrowserOpen is how long it stays ready under an open profile
	// browser, renewed by each highlight and choice there.
	rawReadyBrowserOpen = 30 * time.Second
)

// onRawFrame, when set (tests), hears each developed frame as it is installed.
var onRawFrame func(path string)

// newRawEngine creates the progressive RAW renderer, serving frames from
// cached masters where it can; tests may replace it.
var newRawEngine = func() rawengine.Engine {
	return rawmaster.New(rawengine.NewNative(), rendercache.Default(), rawmaster.DefaultEnv)
}

// rawMasters is an engine serving frames from cached masters
// (rawmaster.Engine).
type rawMasters interface {
	Masters() bool
	Probe(path, profile string, lensCorrection bool, lensAlignment rawengine.LensAlignment) bool
	InvalidateEnv()
}

// rawReadier is an engine that can hold a photo ready to develop again at
// once, whatever its profile or lens correction (rawmaster.Engine).
type rawReadier interface {
	Holds() bool
	Prime(ctx context.Context, req rawengine.Request, keep time.Duration) error
	Keep(path string, d time.Duration)
}

// rawReadyEngine returns v's engine when it can hold a photo ready.
func (v *viewer) rawReadyEngine() rawReadier {
	if r, ok := v.raw.(rawReadier); ok && r.Holds() {
		return r
	}
	return nil
}

// rawMasterEngine returns v's engine when it serves frames from masters.
func (v *viewer) rawMasterEngine() rawMasters {
	if m, ok := v.raw.(rawMasters); ok && m.Masters() {
		return m
	}
	return nil
}

// rawFitCap is the largest fitted frame v develops.
func (v *viewer) rawFitCap() int {
	if v.rawMasterEngine() != nil {
		return rendercache.MasterEdge
	}
	return rawMaxFitEdge
}

// Lensfun database hooks; tests may replace them.
var (
	lensfunDir     = rawengine.LensfunDir
	statusLensfun  = lensfun.Status
	installLensfun = lensfun.Install
	removeLensfun  = lensfun.Remove
)

// lensfunUIState holds the reactive state of the optional Lensfun fallback DB.
type lensfunUIState struct {
	installed bool
	manifest  lensfun.Manifest
	busy      bool
	done      int64
	total     int64
	err       string
}

// rawSettleDelay waits briefly when stepping rapidly through RAW photos so
// intermediate frames don't waste CPU/GPU work. Deliberate opens and settled
// single steps start immediately with zero delay.
var rawSettleDelay = 60 * time.Millisecond

// rawRapidStepWindow defines how close two navigation steps must be before
// rawSettleDelay defers starting the next RAW decode.
var rawRapidStepWindow = 250 * time.Millisecond

type rawRender struct {
	src            core.ImageSource
	edge           int
	bytes          int
	fullWidth      int
	fullHeight     int
	full           bool
	camera         string
	profile        string
	profiles       []rawengine.ProfileOption
	lensCorrection bool
	lensAlignment  rawengine.LensAlignment
	lensProfile    string
	lensSource     rawengine.LensSource
	lensfunGen     uint64
}

type rawJobKey struct {
	path           string
	edge           int
	full           bool
	profile        string
	lensCorrection bool
	lensAlignment  rawengine.LensAlignment
	lensfunGen     uint64
}

// initRaw initializes progressive RAW state on v. It does not load or touch
// the GPU until the first photo finishes showing (warmupRaw) or a RAW opens.
func (v *viewer) initRaw() {
	v.raw = newRawEngine()
	eng := v.raw
	v.src.rawEngine = func() bool { return eng != nil && eng.Available() }
	v.rawFrames = map[string]rawRender{}
	v.rawFailed = map[string]bool{}
	v.rawSignals = map[string]*core.Signal[uint64]{}
	v.rawSync = core.NewSignal(v.cx, uint64(0))
	v.rawHeroBusy = core.NewSignal(v.cx, false)
	v.rawHoldTick = core.NewSignal(v.cx, uint64(0))
	v.rawLensCorrection = core.NewPersisted(v.cx, "raw.lensCorrection", true, core.PersistOptions{})
	v.rawLensAlign = core.NewPersisted(v.cx, "raw.lensAlignment", lensAlignLightroom, core.PersistOptions{})
	v.lensfunState = core.NewSignal(v.cx, lensfunUIState{})
	v.rawCameraProfiles = core.NewPersisted(v.cx, "raw.cameraProfiles", "{}", core.PersistOptions{})
	v.rawCameraPref = parseCameraProfiles(core.Untracked(v.cx, v.rawCameraProfiles.Get))
	v.rawPathCamera = map[string]string{}
	v.rawFolderCamera = map[string]string{}
	v.rawProfileOf = map[string]string{}
	v.cx.Cleanup(v.closeRaw)
}

func parseCameraProfiles(raw string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	var decoded map[string]string
	if err := json.Unmarshal([]byte(raw), &decoded); err == nil {
		for k, val := range decoded {
			if k != "" && val != "" {
				out[k] = val
			}
		}
	}
	return out
}

func (v *viewer) saveCameraProfiles() {
	if v.rawCameraProfiles == nil {
		return
	}
	b, err := json.Marshal(v.rawCameraPref)
	if err != nil {
		return
	}
	_ = v.rawCameraProfiles.Set(string(b))
}

func (v *viewer) rawSignalFor(path string) *core.Signal[uint64] {
	sig, ok := v.rawSignals[path]
	if !ok {
		sig = core.NewSignal(v.cx, uint64(0))
		v.rawSignals[path] = sig
	}
	return sig
}

func (v *viewer) notifyRaw(path string) {
	if sig, ok := v.rawSignals[path]; ok {
		sig.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (v *viewer) closeRaw() {
	v.cancelLensfunDownload()
	v.cancelRawTimer()
	v.cancelRawJob()
	v.resetBrowser(true)
	v.endRawReady()
	v.stopRawHold()
	clear(v.rawFrames)
	v.rawOrder = nil
	v.rawBytes = 0
	if v.raw != nil {
		v.raw.Close()
		v.raw = nil
	}
}

// clearRaw drops rendered RAW frames and failure markers (debug cache clear).
func (v *viewer) clearRaw() {
	v.cancelRawTimer()
	v.cancelRawJob()
	v.resetBrowser(true)
	v.endRawReady()
	v.releaseRawHold("")
	v.rawHeroBusy.Set(false)
	clear(v.rawFrames)
	v.rawOrder = nil
	v.rawBytes = 0
	clear(v.rawFailed)
	clear(v.rawPathCamera)
	clear(v.rawFolderCamera)
	if v.raw != nil {
		v.raw.Evict("")
	}
	for _, sig := range v.rawSignals {
		sig.Update(func(n uint64) uint64 { return n + 1 })
	}
	v.rawSync.Update(func(n uint64) uint64 { return n + 1 })
}

// warmupRaw initializes the native RAW GPU renderer in the background once the
// first photo is on screen, keeping cold launch latency untouched.
func (v *viewer) warmupRaw() {
	if v.rawWarmed || v.raw == nil {
		return
	}
	v.rawWarmed = true
	v.raw.Warmup()
}

// rawSource returns the upgraded RAW pixel frame for path when ready: the
// frame of the profile highlighted in the profile browser while there is one,
// else the chosen profile's.
func (v *viewer) rawSource(path string) (core.ImageSource, bool) {
	v.rawSignalFor(path).Get()
	rr, ok := v.rawFrames[path]
	if src, hl := v.highlightSource(path, rr); hl {
		return src, true
	}
	if ok && rr.src.Pixels != nil {
		return rr.src, true
	}
	return core.ImageSource{}, false
}

// hasRawFrame reports whether path currently displays a developed RAW frame.
func (v *viewer) hasRawFrame(path string) bool {
	v.rawSignalFor(path).Get()
	_, ok := v.rawFrames[path]
	return ok
}

// rawProfileName returns the active camera profile name for path, or "" if
// path is not currently showing a developed RAW frame.
func (v *viewer) rawProfileName(path string) string {
	if path == "" {
		return ""
	}
	v.rawSignalFor(path).Get()
	if rr, ok := v.rawFrames[path]; ok {
		return rr.profile
	}
	return ""
}

// rawProfiles returns the selectable camera profiles for path once opened.
func (v *viewer) rawProfiles(path string) []rawengine.ProfileOption {
	if path == "" {
		return nil
	}
	v.rawSignalFor(path).Get()
	if rr, ok := v.rawFrames[path]; ok {
		return rr.profiles
	}
	return nil
}

// canSwitchRawProfile reports whether path currently has multiple selectable
// RAW profiles.
func (v *viewer) canSwitchRawProfile(path string) bool {
	return len(v.rawProfiles(path)) > 1
}

// rawLensCorrectionEnabled reports whether automatic RAW lens correction is
// enabled globally.
func (v *viewer) rawLensCorrectionEnabled() bool {
	if v.rawLensCorrection == nil {
		return true
	}
	return v.rawLensCorrection.Get()
}

// rawLensInfo returns the matched lens correction profile name, source,
// rendered enabled state, and whether the RAW frame for path has loaded.
func (v *viewer) rawLensInfo(path string) (string, rawengine.LensSource, bool, bool) {
	if path == "" {
		return "", rawengine.LensSourceNone, false, false
	}
	v.rawSignalFor(path).Get()
	if rr, ok := v.rawFrames[path]; ok {
		return rr.lensProfile, rr.lensSource, rr.lensCorrection, true
	}
	return "", rawengine.LensSourceNone, false, false
}

// setRawLensCorrection enables or disables automatic RAW lens distortion and
// vignetting correction, persists the preference across runs, and triggers an
// immediate GPU re-render from the cached sensor decode.
func (v *viewer) setRawLensCorrection(on bool) {
	if v.rawLensCorrection == nil {
		return
	}
	if core.Untracked(v.cx, v.rawLensCorrection.Get) == on {
		return
	}
	_ = v.rawLensCorrection.Set(on)
	v.rawSync.Update(func(n uint64) uint64 { return n + 1 })
}

// toggleRawLensCorrection flips automatic RAW lens correction on or off.
func (v *viewer) toggleRawLensCorrection() {
	if v.rawLensCorrection == nil {
		return
	}
	v.setRawLensCorrection(!core.Untracked(v.cx, v.rawLensCorrection.Get))
}

// rawLensAlignmentMode returns the persisted lens distortion alignment key
// ("lightroom" or "camera"), tracking the signal for reactive UI updates.
func (v *viewer) rawLensAlignmentMode() string {
	if v.rawLensAlign == nil {
		return lensAlignLightroom
	}
	return normalizeLensAlignment(v.rawLensAlign.Get())
}

// rawLensAlignment returns the active rawengine.LensAlignment (tracked).
func (v *viewer) rawLensAlignment() rawengine.LensAlignment {
	return lensAlignmentValue(v.rawLensAlignmentMode())
}

// rawLensAlignmentUntracked returns the active rawengine.LensAlignment without
// registering a reactive dependency.
func (v *viewer) rawLensAlignmentUntracked() rawengine.LensAlignment {
	if v.rawLensAlign == nil {
		return rawengine.LensAlignmentLightroom
	}
	return lensAlignmentValue(core.Untracked(v.cx, v.rawLensAlign.Get))
}

// setRawLensAlignment switches lens distortion alignment between Lightroom
// Classic and in-camera JPEG, persists the preference across runs, and triggers
// an immediate GPU re-render from the cached sensor decode.
func (v *viewer) setRawLensAlignment(mode string) {
	if v.rawLensAlign == nil {
		return
	}
	mode = normalizeLensAlignment(mode)
	if normalizeLensAlignment(core.Untracked(v.cx, v.rawLensAlign.Get)) == mode {
		return
	}
	_ = v.rawLensAlign.Set(mode)
	v.rawSync.Update(func(n uint64) uint64 { return n + 1 })
}

// ensureLensfunStatus lazily reads the installed Lensfun manifest once off the
// UI thread (keeping cold launch completely untouched).
func (v *viewer) ensureLensfunStatus() {
	if v.lensfunLoaded {
		return
	}
	v.lensfunLoaded = true
	v.refreshLensfunStatus()
}

// refreshLensfunStatus checks whether the Lensfun database is installed on disk.
func (v *viewer) refreshLensfunStatus() {
	dir := lensfunDir()
	if dir == "" {
		return
	}
	go func() {
		m, ok := statusLensfun(dir)
		v.cx.Post(func() {
			if v.lensfunState == nil {
				return
			}
			cur := v.lensfunState.GetUntracked()
			if cur.busy {
				return
			}
			cur.installed = ok
			cur.manifest = m
			v.lensfunState.Set(cur)
		})
	}()
}

// cancelLensfunDownload cancels an in-flight Lensfun database download.
func (v *viewer) cancelLensfunDownload() {
	v.lensfunGen++
	if v.lensfunCancel != nil {
		v.lensfunCancel()
		v.lensfunCancel = nil
	}
	if v.lensfunState != nil {
		cur := v.lensfunState.GetUntracked()
		if cur.busy {
			cur.busy = false
			cur.done = 0
			cur.total = 0
			v.lensfunState.Set(cur)
		}
	}
}

// startLensfunDownload fetches and installs (or updates) the Lensfun fallback
// lens database in the background, then immediately refreshes open RAW frames
// without restarting Pica.
func (v *viewer) startLensfunDownload() {
	if v.lensfunState == nil {
		return
	}
	dir := lensfunDir()
	if dir == "" {
		return
	}
	cur := v.lensfunState.GetUntracked()
	if cur.busy {
		return
	}
	v.lensfunLoaded = true
	v.lensfunGen++
	gen := v.lensfunGen
	ctx, cancel := context.WithCancel(context.Background())
	v.lensfunCancel = cancel
	cur.busy = true
	cur.done = 0
	cur.total = 0
	cur.err = ""
	v.lensfunState.Set(cur)

	go func() {
		var lastReport time.Time
		m, updated, err := installLensfun(ctx, dir, func(done, total int64) {
			now := time.Now()
			if !lastReport.IsZero() && now.Sub(lastReport) < 80*time.Millisecond && done != total {
				return
			}
			lastReport = now
			v.cx.Post(func() {
				if gen != v.lensfunGen || v.lensfunState == nil {
					return
				}
				st := v.lensfunState.GetUntracked()
				if !st.busy {
					return
				}
				st.done = done
				st.total = total
				v.lensfunState.Set(st)
			})
		})
		v.cx.Post(func() {
			if gen != v.lensfunGen || v.lensfunState == nil {
				return
			}
			v.lensfunCancel = nil
			st := v.lensfunState.GetUntracked()
			st.busy = false
			st.done = 0
			st.total = 0
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					st.err = err.Error()
				}
				v.lensfunState.Set(st)
				return
			}
			st.installed = true
			st.manifest = m
			st.err = ""
			v.lensfunState.Set(st)
			if updated || !cur.installed {
				v.reloadRawAfterLensfunChange()
			}
		})
	}()
}

// removeLensfunDatabase deletes the installed Lensfun fallback database and
// refreshes open RAW frames in place.
func (v *viewer) removeLensfunDatabase() {
	if v.lensfunState == nil {
		return
	}
	dir := lensfunDir()
	if dir == "" {
		return
	}
	v.cancelLensfunDownload()
	v.lensfunGen++
	gen := v.lensfunGen
	go func() {
		err := removeLensfun(dir)
		v.cx.Post(func() {
			if gen != v.lensfunGen || v.lensfunState == nil {
				return
			}
			st := v.lensfunState.GetUntracked()
			if err != nil {
				st.err = err.Error()
				v.lensfunState.Set(st)
				return
			}
			st.installed = false
			st.manifest = lensfun.Manifest{}
			st.err = ""
			v.lensfunState.Set(st)
			v.reloadRawAfterLensfunChange()
		})
	}()
}

// reloadRawAfterLensfunChange evicts the cached native photo handle so
// rawmakase-core re-opens and re-evaluates Lensfun fallback immediately without
// blanking the currently displayed RAW frame.
func (v *viewer) reloadRawAfterLensfunChange() {
	if v.raw != nil {
		v.raw.Evict("")
	}
	if m := v.rawMasterEngine(); m != nil {
		m.InvalidateEnv() // the Lensfun database is part of every master's key
	}
	v.rawLensfunGen++
	v.rawSync.Update(func(n uint64) uint64 { return n + 1 })
}

// desiredRawProfile returns the preferred profile name for path, checking the
// photo's camera preference first, then any per-photo fallback (for cameras
// without a camera name), then the current folder's most recently seen camera
// preference (for prefetching).
func (v *viewer) desiredRawProfile(path string) string {
	if cam := v.rawPathCamera[path]; cam != "" {
		if p := v.rawCameraPref[cam]; p != "" {
			return p
		}
	}
	if p := v.rawProfileOf[path]; p != "" {
		return p
	}
	if dir := filepath.Clean(filepath.Dir(path)); dir != "" {
		if cam := v.rawFolderCamera[dir]; cam != "" {
			return v.rawCameraPref[cam]
		}
	}
	return ""
}

func hasProfileOption(options []rawengine.ProfileOption, name string) bool {
	for _, opt := range options {
		if strings.EqualFold(opt.Name, name) {
			return true
		}
	}
	return false
}

// setRawProfile switches the current RAW photo to profileName, persists the
// preference for its camera model across sessions, and triggers an immediate
// GPU re-render without re-decoding the RAW file. Neighbor LRU frames from the
// same camera stay visible (never blanked) and are quietly re-rendered with
// the new profile in place.
func (v *viewer) setRawProfile(profileName string) {
	if profileName == "" {
		return
	}
	path := v.currentUntracked()
	if path == "" || !rawengine.IsRAW(path) {
		return
	}
	cur, ok := v.rawFrames[path]
	if !ok {
		return
	}
	if len(cur.profiles) > 0 && !hasProfileOption(cur.profiles, profileName) {
		return
	}
	if strings.EqualFold(cur.profile, profileName) {
		return
	}
	v.dropPendingStore()
	v.saveRawProfile(path, cur.camera, profileName)
}

// saveRawProfile remembers profileName for path's camera, or for path alone
// when its camera has no name, and lets the photos it applies to follow.
func (v *viewer) saveRawProfile(path, camera, profileName string) {
	if camera != "" {
		v.rawCameraPref[camera] = profileName
		v.saveCameraProfiles()
		for p, cam := range v.rawPathCamera {
			if cam == camera {
				delete(v.rawProfileOf, p)
			}
		}
	} else {
		v.rawProfileOf[path] = profileName
	}
	v.rawSync.Update(func(n uint64) uint64 { return n + 1 })
}

// rawPreviewHeld reports whether path's embedded preview waits for its
// cached master, which shows in about 40 ms, so a photo developed before shows
// its developed look first instead of flashing the camera's. A photo decides
// once each time it becomes current, when its view first asks what to show,
// before its preview can load: it holds only when nothing of it shows yet,
// the user is not stepping fast or scrubbing, and its master is most likely
// cached. The hold ends when its frame arrives, its development fails, it
// stops being current, or after rawHoldMax.
func (v *viewer) rawPreviewHeld(path string) bool {
	if v.rawHoldTick == nil {
		return false
	}
	v.rawHoldTick.Get()
	if path != v.rawHeld {
		if path != v.currentUntracked() {
			return false
		}
		v.rawHeld = path
		v.rawHoldUntil = time.Time{}
		if v.shouldHoldRaw(path) {
			v.rawHoldUntil = time.Now().Add(rawHoldMax)
			v.stopRawHold()
			timer := time.AfterFunc(rawHoldMax, func() { v.cx.Post(v.bumpRawHold) })
			v.rawHoldStop = timer.Stop
		}
	}
	return !v.rawHoldUntil.IsZero() && time.Now().Before(v.rawHoldUntil)
}

func (v *viewer) shouldHoldRaw(path string) bool {
	m := v.rawMasterEngine()
	if m == nil || !rawengine.IsRAW(path) || v.rawFailed[path] || v.isLoaded(path) {
		return false
	}
	if v.gridShown.GetUntracked() || v.scrubbing.GetUntracked() || v.fastSteps > 0 {
		return false
	}
	wantLens := v.rawLensCorrection == nil || core.Untracked(v.cx, v.rawLensCorrection.Get)
	return m.Probe(path, v.desiredRawProfile(path), wantLens, v.rawLensAlignmentUntracked())
}

// releaseRawHold ends path's hold ("" for any photo's) and lets its preview
// show.
func (v *viewer) releaseRawHold(path string) {
	if v.rawHoldUntil.IsZero() || (path != "" && path != v.rawHeld) {
		return
	}
	v.rawHoldUntil = time.Time{}
	v.stopRawHold()
	v.bumpRawHold()
}

func (v *viewer) stopRawHold() {
	if v.rawHoldStop != nil {
		v.rawHoldStop()
		v.rawHoldStop = nil
	}
}

func (v *viewer) bumpRawHold() {
	if v.rawHoldTick != nil {
		v.rawHoldTick.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// holdRawReady keeps path, the current RAW photo, ready to develop again at
// once for d: the engine holds its full-size decode and the renderer's work
// on it, so a change of its profile or lens correction shows in 45–85 ms
// instead of half a second. With prime it is made ready when it is not (its
// frame came from a cached master, or the engine developed a neighbour
// since), which takes that half second: for a change that may follow, as
// when its profile browser opens. Neighbours are not developed meanwhile, which
// would take the engine from it; they follow when the hold ends. It does
// nothing for a photo with no developed frame, or where the engine cannot
// hold one.
func (v *viewer) holdRawReady(path string, d time.Duration, prime bool) {
	v.holdRawReadyAt(path, d, prime, 0)
}

// holdRawReadyAt is holdRawReady with an explicit MaxEdge for the warmup
// render when prime is true (0 warms at rendercache.MasterEdge).
func (v *viewer) holdRawReadyAt(path string, d time.Duration, prime bool, primeEdge int) {
	r := v.rawReadyEngine()
	if r == nil || path == "" || d <= 0 || path != v.currentUntracked() {
		return
	}
	if _, has := v.rawFrames[path]; !has || v.rawFailed[path] {
		return
	}
	if v.rawReady != path {
		v.endRawReady()
	}
	v.rawReady = path
	v.stopRawReadyTimer()
	gen := v.rawReadyGen
	timer := time.AfterFunc(d, func() {
		v.cx.Post(func() {
			if gen != v.rawReadyGen {
				return
			}
			v.endRawReady()
			v.rawSync.Update(func(n uint64) uint64 { return n + 1 }) // its neighbours follow
		})
	})
	v.rawReadyStop = timer.Stop
	if v.rawInFlightPrefetch {
		v.cancelRawJob()
	}
	if !prime || v.rawPriming == path || (v.pb.job.kind != browseIdle && v.pb.job.path == path) {
		// Being made ready, or developed for the profile browser, which
		// leaves it ready.
		r.Keep(path, d)
		return
	}
	v.cancelRawPrime()
	ctx, cancel := context.WithCancel(context.Background())
	v.rawPrimeCancel = cancel
	v.rawPriming = path
	pgen := v.rawPrimeGen
	wantLens := v.rawLensCorrection == nil || core.Untracked(v.cx, v.rawLensCorrection.Get)
	req := rawengine.Request{
		Path:           path,
		MaxEdge:        primeEdge,
		Profile:        v.desiredRawProfile(path),
		LensCorrection: wantLens,
		LensAlignment:  v.rawLensAlignmentUntracked(),
	}
	go func() {
		err := r.Prime(ctx, req, d)
		v.cx.Post(func() {
			if pgen != v.rawPrimeGen {
				return
			}
			v.rawPriming = ""
			v.rawPrimeCancel = nil
			if err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("rawengine: readying %s: %v", filepath.Base(path), err)
			}
			v.pumpBrowser() // its thumbnails waited for it
		})
	}()
}

// rawReadyFor is how long a photo stays ready from now: longer under its
// open profile browser.
func (v *viewer) rawReadyFor() time.Duration {
	if v.pb.open != nil && v.pb.open.GetUntracked() {
		return rawReadyBrowserOpen
	}
	return rawReadyAfterSwitch
}

// endRawReady lets the engine give up what holdRawReady kept.
func (v *viewer) endRawReady() {
	v.cancelRawPrime()
	v.stopRawReadyTimer()
	if v.rawReady == "" {
		return
	}
	v.rawReady = ""
	if r := v.rawReadyEngine(); r != nil {
		r.Keep("", 0)
	}
}

func (v *viewer) stopRawReadyTimer() {
	v.rawReadyGen++
	if v.rawReadyStop != nil {
		v.rawReadyStop()
		v.rawReadyStop = nil
	}
}

func (v *viewer) cancelRawPrime() {
	v.rawPrimeGen++
	v.rawPriming = ""
	if v.rawPrimeCancel != nil {
		v.rawPrimeCancel()
		v.rawPrimeCancel = nil
	}
}

// syncRawReady is a reactive effect that readies the current RAW photo while
// its profile browser is open, so the profiles highlighted there show at
// once, and keeps it ready a little longer once it closes.
func (v *viewer) syncRawReady() {
	open := v.pb.open.Get()
	path := v.current()
	was := v.rawBrowserWasOpen
	v.rawBrowserWasOpen = open
	switch {
	case open && v.hasRawFrame(path):
		v.holdRawReadyAt(path, rawReadyBrowserOpen, true, v.browseThumbPixels())
	case !open && was && v.rawReady == path:
		v.holdRawReady(path, rawReadyAfterSwitch, false)
	}
}

func (v *viewer) cancelRawTimer() {
	v.rawTimerGen++
	v.rawTimerKey = rawJobKey{}
	if v.rawStop != nil {
		v.rawStop()
		v.rawStop = nil
	}
}

func (v *viewer) cancelRawJob() {
	v.rawJobGen++
	v.rawInFlight = rawJobKey{}
	v.rawInFlightPrefetch = false
	if v.rawCancel != nil {
		v.rawCancel()
		v.rawCancel = nil
	}
}

func (v *viewer) touchRawFrame(path string) {
	if _, ok := v.rawFrames[path]; !ok {
		return
	}
	if idx := slices.Index(v.rawOrder, path); idx >= 0 {
		v.rawOrder = append(v.rawOrder[:idx], v.rawOrder[idx+1:]...)
	}
	v.rawOrder = append(v.rawOrder, path)
}

func (v *viewer) dropRawFrame(path string) {
	rr, ok := v.rawFrames[path]
	if !ok {
		return
	}
	delete(v.rawFrames, path)
	v.rawBytes -= rr.bytes
	if v.rawBytes < 0 {
		v.rawBytes = 0
	}
	if idx := slices.Index(v.rawOrder, path); idx >= 0 {
		v.rawOrder = append(v.rawOrder[:idx], v.rawOrder[idx+1:]...)
	}
	v.notifyRaw(path)
}

// evictRawFrames enforces rawFrameBudget while keeping recent fitted RAWs from
// the current folder ready for instant back/forward navigation. Oversized
// Stage 2 zoomed frames and entries from other folders are released as soon as
// the user steps away, while keeping v.previous intact until cur loads.
func (v *viewer) evictRawFrames(cur string) {
	keepPrev := ""
	if cur != "" && !v.isLoaded(cur) && !v.broken[cur] {
		keepPrev = v.previous
	}
	curDir := ""
	if cur != "" {
		curDir = filepath.Clean(filepath.Dir(cur))
	}

	// Release oversized zoomed buffers and frames from previous folders first.
	for i := 0; i < len(v.rawOrder); {
		p := v.rawOrder[i]
		if p == cur || p == keepPrev {
			i++
			continue
		}
		rr := v.rawFrames[p]
		otherDir := curDir == "" || filepath.Clean(filepath.Dir(p)) != curDir
		if otherDir || rr.bytes > rawMaxKeepBytes {
			v.dropRawFrame(p)
			continue
		}
		i++
	}

	// Enforce the total LRU byte budget, evicting oldest entries first.
	for i := 0; v.rawBytes > rawFrameBudget && i < len(v.rawOrder); {
		p := v.rawOrder[i]
		if p == cur || p == keepPrev {
			i++
			continue
		}
		v.dropRawFrame(p)
	}

	// Drop stale per-path signals from previous folders so long sessions stay tidy.
	if curDir != "" && len(v.rawSignals) > 32 {
		for p := range v.rawSignals {
			if p != cur && p != keepPrev {
				if _, kept := v.rawFrames[p]; !kept && filepath.Clean(filepath.Dir(p)) != curDir {
					delete(v.rawSignals, p)
				}
			}
		}
	}
}

func bucketRawEdge(edge, lo, hi int) int {
	if edge < lo {
		return lo
	}
	if edge > hi {
		return hi
	}
	if rawEdgeBucket > 1 {
		edge = ((edge + rawEdgeBucket - 1) / rawEdgeBucket) * rawEdgeBucket
		if edge > hi {
			edge = hi
		}
	}
	return edge
}

// rawFitEdge computes the Stage 1 physical long edge for path fitted to stage.
// When the photo's aspect ratio is already known (from its Stage 0 preview),
// it uses the photo's exact fitted bounds so portrait shots on landscape
// displays don't over-render hidden pixels.
func (v *viewer) rawFitEdge(path string, stage viewport.Size, ratio float64) int {
	want := math.Ceil(max(stage.W, stage.H) * ratio)
	if _, known := v.sizes[path]; known {
		r := v.stageOf(path).Frame(viewport.View{})
		if r.W > 0 && r.H > 0 {
			want = math.Ceil(max(r.W, r.H) * ratio)
		}
	}
	return bucketRawEdge(int(want), rawMinRenderEdge, v.rawFitCap())
}

// rawMatchesInFlight reports whether the currently running RAW job already
// satisfies target (allowing a small Stage 1 Fit tolerance so minor layout
// adjustments never throw away an almost-finished decode).
func (v *viewer) rawMatchesInFlight(target rawJobKey) bool {
	cur := v.rawInFlight
	if cur.path == "" || cur.path != target.path || cur.full != target.full || cur.lensCorrection != target.lensCorrection || cur.lensAlignment != target.lensAlignment || cur.lensfunGen != target.lensfunGen || !strings.EqualFold(cur.profile, target.profile) {
		return false
	}
	if cur.edge == target.edge {
		return true
	}
	if !target.full && cur.edge > 0 && target.edge > 0 {
		// Accept any in-flight Stage 1 Fit that is at least 85% of target.
		return float64(cur.edge)*1.15 >= float64(target.edge)
	}
	return false
}

// nextRawPrefetch chooses the highest-priority unrendered neighbor RAW to
// develop quietly in the background, biased toward v.navDir so stepping
// forward displays developed RAWs in 0 ms.
func (v *viewer) nextRawPrefetch(cur string) string {
	f := v.folder.GetUntracked()
	if f == nil || f.Len() < 2 {
		return ""
	}
	i := v.index.GetUntracked()
	var offsets []int
	switch {
	case v.navDir > 0:
		offsets = []int{1, 2}
	case v.navDir < 0:
		offsets = []int{-1, -2}
	default:
		offsets = []int{1, 2, -1}
	}
	for _, d := range offsets {
		j := i + d
		if j < 0 || j >= f.Len() {
			continue
		}
		q := f.Path(j)
		if q == "" || q == cur || !rawengine.IsRAW(q) || v.rawFailed[q] {
			continue
		}
		if rr, ok := v.rawFrames[q]; ok {
			want := v.desiredRawProfile(q)
			wantLens := v.rawLensCorrection == nil || core.Untracked(v.cx, v.rawLensCorrection.Get)
			wantAlign := v.rawLensAlignmentUntracked()
			profileMatch := want == "" || strings.EqualFold(rr.profile, want) || !hasProfileOption(rr.profiles, want)
			lensMatch := (rr.lensSource == rawengine.LensSourceNone || (rr.lensCorrection == wantLens && (!wantLens || rr.lensAlignment == wantAlign))) &&
				(rr.lensfunGen == v.rawLensfunGen || rr.lensSource == rawengine.LensSourceAdobe || rr.lensSource == rawengine.LensSourceBuiltin)
			if profileMatch && lensMatch {
				continue
			}
		}
		return q
	}
	return ""
}

// resyncRaw runs syncRawUpgrade again, for a change it doesn't track.
func (v *viewer) resyncRaw() {
	if v.rawSync != nil {
		v.rawSync.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// leavingFolder reports whether a folder other than the one shown is being
// listed to replace it.
func (v *viewer) leavingFolder() bool {
	if v.openingDir == "" {
		return false
	}
	f := v.folder.GetUntracked()
	return f == nil || filepath.Clean(f.Dir) != v.openingDir
}

// syncRawUpgrade is a reactive effect that coordinates progressive RAW
// rendering for the current photo, instant GPU profile re-rendering, and
// directional background prefetching for immediate RAW neighbors.
func (v *viewer) syncRawUpgrade() {
	if v.raw == nil || !v.raw.Available() {
		return
	}
	path := v.current()
	grid := v.gridShown.Get()
	scrub := v.scrubbing.Get()
	stage := v.stage.Get()
	zoom := v.zoom.Get()
	wantLens := v.rawLensCorrectionEnabled()
	wantLensAlign := v.rawLensAlignment()
	v.changes.Get()
	v.rawSync.Get()

	v.touchRawFrame(path)
	v.evictRawFrames(path)

	if path != v.rawHeld {
		// Another photo became current without its view asking what to show
		// (it was decoded ahead): a hold for the last one ends.
		v.releaseRawHold("")
		v.rawHeld = ""
	}
	if v.rawReady != "" && (v.rawReady != path || grid || scrub) {
		v.endRawReady()
	}
	if path == "" || grid || scrub {
		v.releaseRawHold("")
		v.rawHeroBusy.Set(false)
		v.cancelRawTimer()
		v.cancelRawJob()
		if path == "" {
			v.raw.Evict("")
		}
		return
	}
	if v.leavingFolder() {
		// Another folder is being listed, and its first photo replaces this
		// one: developing this one would read a whole RAW off the disk or
		// the network while that photo and its filmstrip wait for theirs.
		v.releaseRawHold("")
		v.rawHeroBusy.Set(false)
		v.cancelRawTimer()
		v.cancelRawJob()
		return
	}
	if stage.W <= 0 || stage.H <= 0 {
		v.rawHeroBusy.Set(false)
		return
	}

	ratio := max(float64(v.cx.Env().PixelRatio()), 1)

	if !rawengine.IsRAW(path) || v.rawFailed[path] {
		v.rawHeroBusy.Set(false)
		v.cancelRawTimer()
		v.maybeStartRawPrefetch(path, stage, ratio)
		return
	}

	fitEdge := v.rawFitEdge(path, stage, ratio)
	cur, has := v.rawFrames[path]
	wantProfile := v.desiredRawProfile(path)

	needHero := false
	reqEdge := fitEdge
	reqFull := false
	instantSwitch := false

	if !has {
		needHero = true
	} else {
		want := float64(fitEdge)
		if !zoom.Fitted() {
			if _, known := v.sizes[path]; known {
				r := v.stageOf(path).Frame(zoom)
				want = max(want, math.Ceil(max(r.W, r.H)*ratio))
			}
		}
		target := min(max(int(want), rawMinRenderEdge), rawMaxWholeEdge)
		fullLong := max(cur.fullWidth, cur.fullHeight)
		if fullLong > 0 && target > fullLong {
			target = fullLong
		}

		needProfile := wantProfile != "" &&
			!strings.EqualFold(cur.profile, wantProfile) &&
			(len(cur.profiles) == 0 || hasProfileOption(cur.profiles, wantProfile))
		needLens := cur.lensSource != rawengine.LensSourceNone && cur.lensCorrection != wantLens
		needLensAlign := cur.lensSource != rawengine.LensSourceNone && cur.lensCorrection && wantLens && cur.lensAlignment != wantLensAlign
		needLensfunRefresh := cur.lensfunGen != v.rawLensfunGen &&
			(cur.lensSource == rawengine.LensSourceNone || cur.lensSource == rawengine.LensSourceLensfun)

		needZoomUpgrade := false
		switch {
		case cur.full && (cur.edge >= target || (fullLong > 0 && cur.edge >= fullLong)):
			needZoomUpgrade = false
		case !cur.full && float64(target) <= float64(cur.edge)*rawSharpenRatio:
			needZoomUpgrade = false
		default:
			needZoomUpgrade = true
		}

		if needZoomUpgrade {
			needHero = true
			reqFull = true
			if fullLong > 0 && float64(target) >= float64(fullLong)*0.8 && fullLong <= rawMaxWholeEdge {
				reqEdge = 0 // exact View::Full
			} else {
				reqEdge = target
			}
		} else if needProfile || needLens || needLensAlign || needLensfunRefresh {
			needHero = true
			instantSwitch = true
			reqFull = cur.full
			if cur.full && fullLong > 0 && cur.edge >= fullLong && fullLong <= rawMaxWholeEdge {
				reqEdge = 0
			} else {
				reqEdge = max(cur.edge, fitEdge)
			}
		}
	}

	if !needHero {
		v.rawHeroBusy.Set(false)
		v.cancelRawTimer()
		v.maybeStartRawPrefetch(path, stage, ratio)
		return
	}

	// Pause background thumbnail workers while Stage 1 develops the hero RAW so
	// SMB/NAS bandwidth isn't split across 8 thumbnail streams.
	v.rawHeroBusy.Set(!has)

	jobKey := rawJobKey{path: path, edge: reqEdge, full: reqFull, profile: wantProfile, lensCorrection: wantLens, lensAlignment: wantLensAlign, lensfunGen: v.rawLensfunGen}
	if v.rawMatchesInFlight(jobKey) {
		// Promote an in-flight prefetch directly to hero without restarting it.
		v.rawInFlightPrefetch = false
		v.cancelRawTimer()
		return
	}
	if v.rawTimerKey == jobKey {
		// Keep the already-armed settle timer running across unrelated v.changes updates.
		return
	}

	v.cancelRawTimer()
	v.cancelRawJob()
	if instantSwitch {
		// Whatever is tried next develops from what this one leaves in the
		// engine.
		v.holdRawReady(path, v.rawReadyFor(), false)
	}

	start := func() {
		v.rawStop = nil
		v.rawTimerKey = rawJobKey{}
		if v.raw == nil || v.gridShown.GetUntracked() || v.scrubbing.GetUntracked() || v.currentUntracked() != path {
			return
		}
		v.startRawRender(jobKey, false)
	}

	rapidStep := !v.lastStep.IsZero() && time.Since(v.lastStep) < rawRapidStepWindow
	if rawSettleDelay <= 0 || instantSwitch || (!rapidStep && v.fastSteps == 0) {
		start()
		return
	}

	v.rawTimerGen++
	v.rawTimerKey = jobKey
	tgen := v.rawTimerGen
	timer := time.AfterFunc(rawSettleDelay, func() {
		v.cx.Post(func() {
			if tgen != v.rawTimerGen {
				return
			}
			start()
		})
	})
	v.rawStop = timer.Stop
}

func (v *viewer) maybeStartRawPrefetch(cur string, stage viewport.Size, ratio float64) {
	if cur != "" && v.rawReady == cur {
		// The engine holds cur ready for another profile, and developing a
		// neighbour would take that from it.
		if v.rawInFlightPrefetch {
			v.cancelRawJob()
		}
		return
	}
	pfPath := v.nextRawPrefetch(cur)
	if pfPath == "" {
		if v.rawInFlightPrefetch {
			v.cancelRawJob()
		}
		if !rawengine.IsRAW(cur) && v.rawInFlight.path == "" {
			v.raw.Evict("")
		}
		return
	}
	wantLens := v.rawLensCorrection == nil || core.Untracked(v.cx, v.rawLensCorrection.Get)
	pfKey := rawJobKey{
		path:           pfPath,
		edge:           v.rawFitEdge(pfPath, stage, ratio),
		full:           false,
		profile:        v.desiredRawProfile(pfPath),
		lensCorrection: wantLens,
		lensAlignment:  v.rawLensAlignmentUntracked(),
		lensfunGen:     v.rawLensfunGen,
	}
	if v.rawMatchesInFlight(pfKey) {
		return
	}
	v.startRawRender(pfKey, true)
}

func (v *viewer) startRawRender(key rawJobKey, prefetch bool) {
	v.cancelRawJob()
	if !prefetch {
		v.yieldBrowser(key.path)
	}
	gen := v.rawJobGen
	ctx, cancel := context.WithCancel(context.Background())
	v.rawCancel = cancel
	v.rawInFlight = key
	v.rawInFlightPrefetch = prefetch
	eng := v.raw

	go func() {
		frame, err := eng.Render(ctx, rawengine.Request{
			Path:           key.path,
			MaxEdge:        key.edge,
			Full:           key.full,
			Profile:        key.profile,
			LensCorrection: key.lensCorrection,
			LensAlignment:  key.lensAlignment,
		})
		v.cx.Post(func() {
			if gen != v.rawJobGen {
				return
			}
			v.rawCancel = nil
			v.rawInFlight = rawJobKey{}
			v.rawInFlightPrefetch = false
			isCurrent := v.currentUntracked() == key.path
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					log.Printf("rawengine: %s: %v", filepath.Base(key.path), err)
					v.releaseRawHold(key.path)
					v.rawFailed[key.path] = true
					v.src.engineFailed(key.path)
					if isCurrent {
						v.rawHeroBusy.Set(false)
						if !v.isLoaded(key.path) {
							v.broken[key.path] = true
							v.changes.Update(func(n uint64) uint64 { return n + 1 })
						}
					}
					v.rawSync.Update(func(n uint64) uint64 { return n + 1 })
				}
				return
			}
			if v.gridShown.GetUntracked() {
				return
			}
			v.applyRawFrame(key.path, frame, key.lensfunGen, isCurrent)
			if isCurrent && v.rawReady == key.path {
				// A frame that came from a cached master left the engine as
				// it was: ready it for the next change. Under an open profile
				// browser warm at thumbnail size; otherwise (menu/lens switch)
				// keep warming at master size for the next 4096 master render.
				edge := 0
				if v.pb.open != nil && v.pb.open.GetUntracked() {
					edge = v.browseThumbPixels()
				}
				v.holdRawReadyAt(key.path, v.rawReadyFor(), true, edge)
			}
		})
	}()
}

// applyRawFrame installs a developed RAW frame into the LRU cache, updates the
// photo's true upright dimensions and available camera profiles, rescales any
// active zoom so the framed region stays visually stationary with zero jump,
// and triggers the next directional prefetch pass.
func (v *viewer) applyRawFrame(path string, frame rawengine.Frame, lensfunGen uint64, isCurrent bool) {
	if frame.Image == nil {
		return
	}
	fullW, fullH := frame.FullWidth, frame.FullHeight
	if fullW <= 0 || fullH <= 0 {
		fullW, fullH = frame.Image.Rect.Dx(), frame.Image.Rect.Dy()
	}
	newPic := viewport.Size{W: float64(fullW), H: float64(fullH)}
	oldPic, hadSize := v.sizes[path]
	wasReady := v.isLoaded(path)

	if frame.Camera != "" {
		v.rawPathCamera[path] = frame.Camera
		if dir := filepath.Clean(filepath.Dir(path)); dir != "" {
			v.rawFolderCamera[dir] = frame.Camera
		}
	}

	if prev, ok := v.rawFrames[path]; ok {
		v.rawBytes -= prev.bytes
		if v.rawBytes < 0 {
			v.rawBytes = 0
		}
	}
	nbytes := len(frame.Image.Pix)
	if onRawFrame != nil {
		onRawFrame(path)
	}
	if onRawFrameInfo != nil {
		onRawFrameInfo(path, frame.Full, frame.Profile)
	}
	if isCurrent {
		v.logFirstRaw()
	}
	v.rawVersion++
	v.rawFrames[path] = rawRender{
		src:            core.ImageSource{Pixels: frame.Image, Version: v.rawVersion},
		edge:           max(frame.Image.Rect.Dx(), frame.Image.Rect.Dy()),
		bytes:          nbytes,
		fullWidth:      fullW,
		fullHeight:     fullH,
		full:           frame.Full,
		camera:         frame.Camera,
		profile:        frame.Profile,
		profiles:       frame.Profiles,
		lensCorrection: frame.LensCorrection,
		lensAlignment:  frame.LensAlignment,
		lensProfile:    frame.LensProfile,
		lensSource:     frame.LensSource,
		lensfunGen:     lensfunGen,
	}
	v.rawBytes += nbytes
	v.touchRawFrame(path)

	v.cx.Batch(func() {
		if isCurrent && hadSize && oldPic.W > 0 && oldPic.H > 0 && (oldPic.W != newPic.W || oldPic.H != newPic.H) {
			if z := v.zoom.GetUntracked(); !z.Fitted() {
				oldW, oldH := oldPic.W, oldPic.H
				newW, newH := newPic.W, newPic.H
				if v.turnsOf(path)%2 == 1 {
					oldW, oldH = oldH, oldW
					newW, newH = newH, newW
				}
				z.Scale *= oldW / newW
				z.CX *= newW / oldW
				z.CY *= newH / oldH
				v.zoom.Set(z)
			}
		}
		v.sizes[path] = newPic
		v.releaseRawHold(path)
		if isCurrent {
			v.loaded[path] = true
			delete(v.broken, path)
			v.rawHeroBusy.Set(false)
			v.changes.Update(func(n uint64) uint64 { return n + 1 })
		} else if !hadSize || !wasReady {
			v.changes.Update(func(n uint64) uint64 { return n + 1 })
		}
		v.notifyRaw(path)
		v.rawSync.Update(func(n uint64) uint64 { return n + 1 })
	})
}
