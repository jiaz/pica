package main

import (
	"context"
	"errors"
	"log"
	"math"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/viewport"
)

const (
	// rawMinRenderEdge avoids wasting a decode on tiny transient layout sizes.
	rawMinRenderEdge = 512
	// rawMaxWholeEdge caps a single full-frame RGBA upload so medium-format
	// RAWs never allocate unbounded staging buffers.
	rawMaxWholeEdge = 8192
	// rawSharpenRatio matches NSGo's 1.25× re-decode threshold when zooming in.
	rawSharpenRatio = 1.25
)

// newRawEngine creates the progressive RAW renderer; tests may replace it.
var newRawEngine = func() rawengine.Engine { return rawengine.NewNative() }

// rawSettleDelay waits briefly on a RAW photo before starting background RAW
// decoding so rapid stepping never wastes CPU/GPU work.
var rawSettleDelay = 80 * time.Millisecond

type rawRender struct {
	src        core.ImageSource
	edge       int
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
// the GPU until the first photo finishes showing (warmupRaw) or a RAW settles.
func (v *viewer) initRaw() {
	v.raw = newRawEngine()
	v.rawFrames = map[string]rawRender{}
	v.rawFailed = map[string]bool{}
	v.rawGen = core.NewSignal(v.cx, uint64(0))
	v.cx.Cleanup(v.closeRaw)
}

func (v *viewer) closeRaw() {
	v.cancelRawTimer()
	v.cancelRawJob()
	clear(v.rawFrames)
	if v.raw != nil {
		v.raw.Close()
		v.raw = nil
	}
}

// clearRaw drops rendered RAW frames and failure markers (debug cache clear).
func (v *viewer) clearRaw() {
	v.cancelRawTimer()
	v.cancelRawJob()
	clear(v.rawFrames)
	clear(v.rawFailed)
	if v.raw != nil {
		v.raw.Evict("")
	}
	v.rawGen.Update(func(n uint64) uint64 { return n + 1 })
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
	v.rawGen.Get()
	if rr, ok := v.rawFrames[path]; ok && rr.src.Pixels != nil {
		return rr.src, true
	}
	return core.ImageSource{}, false
}

// hasRawFrame reports whether path currently displays a developed RAW frame.
func (v *viewer) hasRawFrame(path string) bool {
	v.rawGen.Get()
	_, ok := v.rawFrames[path]
	return ok
}

func (v *viewer) cancelRawTimer() {
	v.rawTimerGen++
	if v.rawStop != nil {
		v.rawStop()
		v.rawStop = nil
	}
}

func (v *viewer) cancelRawJob() {
	v.rawJobGen++
	v.rawInFlight = rawJobKey{}
	if v.rawCancel != nil {
		v.rawCancel()
		v.rawCancel = nil
	}
}

// evictRawFrames drops rendered RGBA frames for photos no longer on screen so
// memory stays flat across long folders, while keeping v.previous intact until
// the new current photo has loaded (preventing a flash back to preview JPEG).
func (v *viewer) evictRawFrames(cur string) {
	keepPrev := ""
	if cur != "" && !v.loaded[cur] && !v.broken[cur] {
		keepPrev = v.previous
	}
	changed := false
	for p := range v.rawFrames {
		if p != cur && p != keepPrev {
			delete(v.rawFrames, p)
			changed = true
		}
	}
	if changed {
		v.rawGen.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// syncRawUpgrade is a reactive effect that coordinates progressive RAW
// rendering for the current photo:
//   - Stage 0: rawpreview shows the embedded JPEG immediately.
//   - Stage 1: after rawSettleDelay on the photo, render at viewport resolution
//     (Half decode for Bayer RAWs, Full directly for X-Trans RAF / DNG).
//   - Stage 2: when the user zooms past 1.25× the rendered pixels, upgrade to
//     Full resolution seamlessly in place.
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

	v.evictRawFrames(path)

	if path == "" || grid || scrub || !rawengine.IsRAW(path) || v.rawFailed[path] {
		v.cancelRawTimer()
		v.cancelRawJob()
		if path == "" || !rawengine.IsRAW(path) {
			v.raw.Evict("")
		}
		return
	}
	if stage.W <= 0 || stage.H <= 0 {
		return
	}

	ratio := max(float64(v.cx.Env().PixelRatio()), 1)
	want := math.Ceil(max(stage.W, stage.H) * ratio)
	if _, known := v.sizes[path]; known && !zoom.Fitted() {
		r := v.stageOf(path).Frame(zoom)
		want = max(want, math.Ceil(max(r.W, r.H)*ratio))
	}
	wantEdge := min(max(int(want), rawMinRenderEdge), rawMaxWholeEdge)

	cur, has := v.rawFrames[path]
	reqEdge := wantEdge
	reqFull := rawengine.PreferFullDirect(path)

	if has {
		fullLong := max(cur.fullWidth, cur.fullHeight)
		target := wantEdge
		if fullLong > 0 && target > fullLong {
			target = fullLong
		}
		if cur.full && (cur.edge >= target || (fullLong > 0 && cur.edge >= fullLong)) {
			v.cancelRawTimer()
			return
		}
		if !cur.full && float64(target) <= float64(cur.edge)*rawSharpenRatio {
			v.cancelRawTimer()
			return
		}
		reqFull = true
		if fullLong > 0 && float64(target) >= float64(fullLong)*0.8 && fullLong <= rawMaxWholeEdge {
			reqEdge = 0 // exact View::Full
		} else {
			reqEdge = target
		}
	}

	jobKey := rawJobKey{path: path, edge: reqEdge, full: reqFull}
	if v.rawInFlight == jobKey {
		return
	}

	v.cancelRawTimer()
	v.cancelRawJob()

	start := func() {
		v.rawStop = nil
		if v.raw == nil || v.gridShown.GetUntracked() || v.scrubbing.GetUntracked() || v.currentUntracked() != path {
			return
		}
		v.startRawRender(jobKey)
	}
	if rawSettleDelay <= 0 {
		start()
		return
	}
	v.rawTimerGen++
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

func (v *viewer) startRawRender(key rawJobKey) {
	v.cancelRawJob()
	gen := v.rawJobGen
	ctx, cancel := context.WithCancel(context.Background())
	v.rawCancel = cancel
	v.rawInFlight = key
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
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					log.Printf("rawengine: %s: %v", filepath.Base(key.path), err)
					v.rawFailed[key.path] = true
					if !v.loaded[key.path] {
						v.broken[key.path] = true
						v.changes.Update(func(n uint64) uint64 { return n + 1 })
					}
				}
				return
			}
			if v.currentUntracked() != key.path || v.gridShown.GetUntracked() {
				return
			}
			v.applyRawFrame(key.path, frame)
		})
	}()
}

// applyRawFrame installs a developed RAW frame in place, updates the photo's
// true upright dimensions, and rescales any active zoom so the framed region
// stays visually stationary with zero jump.
func (v *viewer) applyRawFrame(path string, frame rawengine.Frame) {
	if frame.Image == nil {
		return
	}
	fullW, fullH := frame.FullWidth, frame.FullHeight
	if fullW <= 0 || fullH <= 0 {
		fullW, fullH = frame.Image.Rect.Dx(), frame.Image.Rect.Dy()
	}
	newPic := viewport.Size{W: float64(fullW), H: float64(fullH)}
	oldPic, hadSize := v.sizes[path]

	v.rawVersion++
	v.rawFrames[path] = rawRender{
		src:        core.ImageSource{Pixels: frame.Image, Version: v.rawVersion},
		edge:       max(frame.Image.Rect.Dx(), frame.Image.Rect.Dy()),
		fullWidth:  fullW,
		fullHeight: fullH,
		full:       frame.Full,
		profile:    frame.Profile,
	}

	v.cx.Batch(func() {
		if hadSize && oldPic.W > 0 && oldPic.H > 0 && (oldPic.W != newPic.W || oldPic.H != newPic.H) {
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
		v.loaded[path] = true
		delete(v.broken, path)
		v.rawGen.Update(func(n uint64) uint64 { return n + 1 })
		v.changes.Update(func(n uint64) uint64 { return n + 1 })
	})
}
