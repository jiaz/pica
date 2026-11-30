package main

import (
	"context"
	"errors"
	"log"
	"math"
	"path/filepath"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/viewport"
)

const (
	// rawMinRenderEdge avoids wasting a decode on tiny transient layout sizes.
	rawMinRenderEdge = 512
	// rawMaxFitEdge caps Stage 1 Fit rendering to a crisp display edge so
	// Decode::Half + GPU rendering stays fast even on 4K/5K Retina screens.
	rawMaxFitEdge = 2560
	// rawMaxWholeEdge caps a single Stage 2 zoomed RGBA upload so medium-format
	// RAWs never allocate unbounded staging buffers.
	rawMaxWholeEdge = 8192
	// rawEdgeBucket quantizes Stage 1 Fit target edges so minor stage layout
	// jitters never cancel and restart an in-flight RAW render.
	rawEdgeBucket = 64
	// rawSharpenRatio matches NSGo's 1.25× re-decode threshold when zooming in.
	rawSharpenRatio = 1.25
	// rawFrameBudget bounds the rendered RAW RGBA LRU cache (typically 5–8
	// fitted RAWs) so stepping back and prefetching ahead feel instant while
	// memory stays flat across long folders.
	rawFrameBudget = 96 << 20
	// rawMaxKeepBytes is the largest single frame retained in the LRU after
	// stepping away; larger Stage 2 zoomed frames are released immediately.
	rawMaxKeepBytes = 32 << 20
)

// newRawEngine creates the progressive RAW renderer; tests may replace it.
var newRawEngine = func() rawengine.Engine { return rawengine.NewNative() }

// rawSettleDelay waits briefly when stepping rapidly through RAW photos so
// intermediate frames don't waste CPU/GPU work. Deliberate opens and settled
// single steps start immediately with zero delay.
var rawSettleDelay = 60 * time.Millisecond

// rawRapidStepWindow defines how close two navigation steps must be before
// rawSettleDelay defers starting the next RAW decode.
var rawRapidStepWindow = 250 * time.Millisecond

type rawRender struct {
	src        core.ImageSource
	edge       int
	bytes      int
	fullWidth  int
	fullHeight int
	full       bool
	profile    string
}

type rawJobKey struct {
	path string
	edge int
	full bool
}

// initRaw initializes progressive RAW state on v. It does not load or touch
// the GPU until the first photo finishes showing (warmupRaw) or a RAW opens.
func (v *viewer) initRaw() {
	v.raw = newRawEngine()
	v.rawFrames = map[string]rawRender{}
	v.rawFailed = map[string]bool{}
	v.rawSignals = map[string]*core.Signal[uint64]{}
	v.rawSync = core.NewSignal(v.cx, uint64(0))
	v.rawHeroBusy = core.NewSignal(v.cx, false)
	v.cx.Cleanup(v.closeRaw)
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
	v.cancelRawTimer()
	v.cancelRawJob()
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
	v.rawHeroBusy.Set(false)
	clear(v.rawFrames)
	v.rawOrder = nil
	v.rawBytes = 0
	clear(v.rawFailed)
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

// rawSource returns the upgraded RAW pixel frame for path when ready.
func (v *viewer) rawSource(path string) (core.ImageSource, bool) {
	v.rawSignalFor(path).Get()
	if rr, ok := v.rawFrames[path]; ok && rr.src.Pixels != nil {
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
	if cur != "" && !v.loaded[cur] && !v.broken[cur] {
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
	return bucketRawEdge(int(want), rawMinRenderEdge, rawMaxFitEdge)
}

// rawMatchesInFlight reports whether the currently running RAW job already
// satisfies target (allowing a small Stage 1 Fit tolerance so minor layout
// adjustments never throw away an almost-finished decode).
func (v *viewer) rawMatchesInFlight(target rawJobKey) bool {
	cur := v.rawInFlight
	if cur.path == "" || cur.path != target.path || cur.full != target.full {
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
		if _, ok := v.rawFrames[q]; ok {
			continue
		}
		return q
	}
	return ""
}

// syncRawUpgrade is a reactive effect that coordinates progressive RAW
// rendering for the current photo and directional background prefetching for
// its immediate RAW neighbors:
//   - Stage 0: rawpreview shows the embedded JPEG immediately.
//   - Stage 1: render at exact fitted display resolution using fast Half
//     decode, pausing background thumbnails so SMB/NAS bandwidth stays
//     uncontended.
//   - Prefetch: once Stage 1 finishes, quietly develop the next 1–2 RAWs in
//     v.navDir into the 96 MiB LRU (promoting an in-flight prefetch if the user
//     steps onto it before it finishes).
//   - Stage 2: when the user zooms past 1.25× the rendered pixels, cancel any
//     prefetch and upgrade to Full resolution seamlessly in place.
func (v *viewer) syncRawUpgrade() {
	if v.raw == nil || !v.raw.Available() {
		return
	}
	path := v.current()
	grid := v.gridShown.Get()
	scrub := v.scrubbing.Get()
	stage := v.stage.Get()
	zoom := v.zoom.Get()
	v.changes.Get()
	v.rawSync.Get()

	v.touchRawFrame(path)
	v.evictRawFrames(path)

	if path == "" || grid || scrub {
		v.rawHeroBusy.Set(false)
		v.cancelRawTimer()
		v.cancelRawJob()
		if path == "" {
			v.raw.Evict("")
		}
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
		// Even while viewing a non-RAW photo (e.g. a JPG in a RAW+JPG folder),
		// prefetch the immediate next RAW neighbor so stepping onto it is fast.
		v.maybeStartRawPrefetch(path, stage, ratio)
		return
	}

	fitEdge := v.rawFitEdge(path, stage, ratio)
	cur, has := v.rawFrames[path]

	needHero := false
	reqEdge := fitEdge
	reqFull := false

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
		switch {
		case cur.full && (cur.edge >= target || (fullLong > 0 && cur.edge >= fullLong)):
			needHero = false
		case !cur.full && float64(target) <= float64(cur.edge)*rawSharpenRatio:
			needHero = false
		default:
			needHero = true
			reqFull = true
			if fullLong > 0 && float64(target) >= float64(fullLong)*0.8 && fullLong <= rawMaxWholeEdge {
				reqEdge = 0 // exact View::Full
			} else {
				reqEdge = target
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

	jobKey := rawJobKey{path: path, edge: reqEdge, full: reqFull}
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

	start := func() {
		v.rawStop = nil
		v.rawTimerKey = rawJobKey{}
		if v.raw == nil || v.gridShown.GetUntracked() || v.scrubbing.GetUntracked() || v.currentUntracked() != path {
			return
		}
		v.startRawRender(jobKey, false)
	}

	rapidStep := !v.lastStep.IsZero() && time.Since(v.lastStep) < rawRapidStepWindow
	if rawSettleDelay <= 0 || (!rapidStep && v.fastSteps == 0) {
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
	pfKey := rawJobKey{
		path: pfPath,
		edge: v.rawFitEdge(pfPath, stage, ratio),
		full: false,
	}
	if v.rawMatchesInFlight(pfKey) {
		return
	}
	v.startRawRender(pfKey, true)
}

func (v *viewer) startRawRender(key rawJobKey, prefetch bool) {
	v.cancelRawJob()
	gen := v.rawJobGen
	ctx, cancel := context.WithCancel(context.Background())
	v.rawCancel = cancel
	v.rawInFlight = key
	v.rawInFlightPrefetch = prefetch
	eng := v.raw

	go func() {
		frame, err := eng.Render(ctx, rawengine.Request{
			Path:    key.path,
			MaxEdge: key.edge,
			Full:    key.full,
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
					v.rawFailed[key.path] = true
					if isCurrent {
						v.rawHeroBusy.Set(false)
						if !v.loaded[key.path] {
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
			v.applyRawFrame(key.path, frame, isCurrent)
		})
	}()
}

// applyRawFrame installs a developed RAW frame into the LRU cache, updates the
// photo's true upright dimensions, rescales any active zoom so the framed
// region stays visually stationary with zero jump, and triggers the next
// directional prefetch pass.
func (v *viewer) applyRawFrame(path string, frame rawengine.Frame, isCurrent bool) {
	if frame.Image == nil {
		return
	}
	fullW, fullH := frame.FullWidth, frame.FullHeight
	if fullW <= 0 || fullH <= 0 {
		fullW, fullH = frame.Image.Rect.Dx(), frame.Image.Rect.Dy()
	}
	newPic := viewport.Size{W: float64(fullW), H: float64(fullH)}
	oldPic, hadSize := v.sizes[path]

	if prev, ok := v.rawFrames[path]; ok {
		v.rawBytes -= prev.bytes
		if v.rawBytes < 0 {
			v.rawBytes = 0
		}
	}
	nbytes := len(frame.Image.Pix)
	v.rawVersion++
	v.rawFrames[path] = rawRender{
		src:        core.ImageSource{Pixels: frame.Image, Version: v.rawVersion},
		edge:       max(frame.Image.Rect.Dx(), frame.Image.Rect.Dy()),
		bytes:      nbytes,
		fullWidth:  fullW,
		fullHeight: fullH,
		full:       frame.Full,
		profile:    frame.Profile,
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
		if isCurrent {
			v.loaded[path] = true
			delete(v.broken, path)
			v.rawHeroBusy.Set(false)
			v.changes.Update(func(n uint64) uint64 { return n + 1 })
		} else if !hadSize {
			v.changes.Update(func(n uint64) uint64 { return n + 1 })
		}
		v.notifyRaw(path)
		v.rawSync.Update(func(n uint64) uint64 { return n + 1 })
	})
}
