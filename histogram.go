package main

import (
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/histogram"
	"github.com/jiaz/pica/internal/rawpreview"
	"github.com/jiaz/pica/locales"
)

const (
	// inspectorSectionHistogram is the section ID for the Lightroom-style
	// Histogram module at the top of the right Inspector sidebar.
	inspectorSectionHistogram = "histogram"

	// histSampleMaxEdge caps the decoded sample long edge for non-RAW images
	// so ImageIO decodes in a few milliseconds while providing crisp clipping
	// overlays and accurate 256-bin histograms.
	histSampleMaxEdge = 768

	// histCacheLimit bounds how many recent photos' histogram data and sample
	// buffers remain in memory.
	histCacheLimit = 8

	// histGraphHeight is the height in points of the histogram graph well.
	histGraphHeight core.Points = 112

	histClipHoverNone      uint8 = 0
	histClipHoverShadow    uint8 = 1
	histClipHoverHighlight uint8 = 2
)

// histKey uniquely identifies the rendered pixel source for a photo's
// histogram so RAW profile switches and lens-correction toggles trigger an
// immediate recomputation while keeping prior frames cached cleanly.
type histKey struct {
	path    string
	rawVer  uint64
	preview bool
}

type histEntry struct {
	data   histogram.Data
	sample *image.RGBA
	failed bool
}

type histRGBProbe struct {
	valid   bool
	r, g, b uint8
}

type histOverlayKey struct {
	key       histKey
	shadow    bool
	highlight bool
}

// initHistogram initializes reactive histogram state and caches on v.
func (v *viewer) initHistogram() {
	v.histCache = map[histKey]*histEntry{}
	v.histSync = core.NewSignal(v.cx, uint64(0))
	v.histHoverZone = core.NewSignal(v.cx, histogram.ZoneNone)
	v.histHoverBin = core.NewSignal(v.cx, -1)
	v.histProbe = core.NewSignal(v.cx, histRGBProbe{})
	v.histShadowClip = core.NewSignal(v.cx, false)
	v.histHighlightClip = core.NewSignal(v.cx, false)
	v.histClipHover = core.NewSignal(v.cx, histClipHoverNone)
}

// clearHistogram drops cached histograms, clipping overlays, and hover state.
func (v *viewer) clearHistogram() {
	v.histGen++
	v.histInFlight = histKey{}
	clear(v.histCache)
	v.histOrder = nil
	v.histClipOverlayKey = histOverlayKey{}
	v.histClipOverlaySrc = core.ImageSource{}
	if v.histProbe != nil {
		v.histProbe.Set(histRGBProbe{})
	}
	if v.histSync != nil {
		v.histSync.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// removeHistogram drops cached entries for path (e.g. after moving to Trash).
func (v *viewer) removeHistogram(path string) {
	if path == "" {
		return
	}
	removed := false
	for k := range v.histCache {
		if k.path == path {
			delete(v.histCache, k)
			removed = true
		}
	}
	if removed {
		out := v.histOrder[:0]
		for _, k := range v.histOrder {
			if k.path != path {
				out = append(out, k)
			}
		}
		v.histOrder = out
		if v.histClipOverlayKey.key.path == path {
			v.histClipOverlayKey = histOverlayKey{}
			v.histClipOverlaySrc = core.ImageSource{}
		}
		v.histSync.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// clippingEnabled reports whether either shadow or highlight clipping warning
// is currently toggled on.
func (v *viewer) clippingEnabled() bool {
	if v.histShadowClip == nil || v.histHighlightClip == nil {
		return false
	}
	return v.histShadowClip.Get() || v.histHighlightClip.Get()
}

// clippingShowState returns whether shadow and highlight clipping overlays
// should currently be displayed on the stage (including temporary hover
// preview over either corner triangle, matching Lightroom).
func (v *viewer) clippingShowState() (shadow, highlight bool) {
	if v.histShadowClip == nil || v.histHighlightClip == nil {
		return false, false
	}
	shadow = v.histShadowClip.Get()
	highlight = v.histHighlightClip.Get()
	if v.histClipHover != nil {
		switch v.histClipHover.Get() {
		case histClipHoverShadow:
			shadow = true
		case histClipHoverHighlight:
			highlight = true
		}
	}
	return shadow, highlight
}

// toggleClipping handles Lightroom's J shortcut: turns both shadow and
// highlight clipping warnings on, or turns both off if either is active.
func (v *viewer) toggleClipping() {
	if p := v.currentUntracked(); p == "" || isClip(p) || v.histShadowClip == nil || v.histHighlightClip == nil {
		return
	}
	on := !(v.histShadowClip.GetUntracked() || v.histHighlightClip.GetUntracked())
	v.cx.Batch(func() {
		v.histShadowClip.Set(on)
		v.histHighlightClip.Set(on)
	})
}

func (v *viewer) toggleShadowClipping() {
	if v.histShadowClip == nil {
		return
	}
	v.histShadowClip.Set(!v.histShadowClip.GetUntracked())
}

func (v *viewer) toggleHighlightClipping() {
	if v.histHighlightClip == nil {
		return
	}
	v.histHighlightClip.Set(!v.histHighlightClip.GetUntracked())
}

// activeHistKey returns the target histKey for path along with any already
// available in-memory pixel or preview source.
func (v *viewer) activeHistKey(path string) (histKey, *image.RGBA, []byte) {
	if path == "" {
		return histKey{}, nil, nil
	}
	if src, ok := v.rawSource(path); ok && src.Pixels != nil {
		return histKey{path: path, rawVer: src.Version}, src.Pixels, nil
	}
	if rawpreview.Is(path) {
		if src, ok := v.src.of(path, sourceFull); ok && len(src.Data) > 0 {
			return histKey{path: path, preview: true}, nil, src.Data
		}
		return histKey{}, nil, nil
	}
	return histKey{path: path}, nil, nil
}

// lookupHist returns the best available histogram entry for path (exact match
// for the current rendering first, falling back to the latest entry for the
// same path while a RAW profile switch recomputes so the graph never flashes).
func (v *viewer) lookupHist(path string) (histKey, *histEntry) {
	if path == "" {
		return histKey{}, nil
	}
	key, _, _ := v.activeHistKey(path)
	if key.path != "" {
		if e, ok := v.histCache[key]; ok {
			return key, e
		}
	}
	for i := len(v.histOrder) - 1; i >= 0; i-- {
		k := v.histOrder[i]
		if k.path == path {
			if e, ok := v.histCache[k]; ok && e.data.Valid {
				return k, e
			}
		}
	}
	return histKey{}, nil
}

func (v *viewer) putHistCache(key histKey, entry *histEntry) {
	if key.path == "" {
		return
	}
	// Replace older cached entries for the same path when a newer rendering
	// (e.g. RAW upgrade or profile change) arrives so memory stays bounded.
	for k := range v.histCache {
		if k.path == key.path && k != key {
			delete(v.histCache, k)
		}
	}
	out := v.histOrder[:0]
	for _, k := range v.histOrder {
		if k.path != key.path {
			out = append(out, k)
		}
	}
	v.histOrder = append(out, key)
	v.histCache[key] = entry
	for len(v.histOrder) > histCacheLimit {
		evict := v.histOrder[0]
		v.histOrder = v.histOrder[1:]
		delete(v.histCache, evict)
	}
}

// syncHistogram is a reactive effect that lazily computes the current photo's
// histogram and sample buffer only when the Histogram section is visible or
// clipping warnings are active, keeping cold launch and closed-inspector
// browsing completely unaffected.
func (v *viewer) syncHistogram() {
	path := v.current()
	grid := v.gridShown.Get()
	scrub := v.scrubbing.Get()
	infoOpen := v.infoShown.Get()
	histOpen := infoOpen && v.sectionExpanded(inspectorSectionHistogram, true)
	shadowClip, highClip := v.clippingShowState()
	need := !grid && !scrub && path != "" && !isClip(path) && (histOpen || shadowClip || highClip)

	if !need {
		v.histInFlight = histKey{}
		return
	}

	// Subscribe to RAW upgrades and preview readiness for path.
	key, rawPixels, previewBytes := v.activeHistKey(path)
	if key.path == "" {
		return
	}
	if _, ok := v.histCache[key]; ok {
		return
	}
	if v.histInFlight == key {
		return
	}

	v.histGen++
	gen := v.histGen
	v.histInFlight = key

	go func() {
		t0 := time.Now()
		var sample *image.RGBA
		var err error
		switch {
		case rawPixels != nil:
			sample = rawPixels
		case len(previewBytes) > 0:
			sample, err = histogram.DecodeSampleBytes(previewBytes, histSampleMaxEdge)
		default:
			sample, err = histogram.DecodeSample(key.path, histSampleMaxEdge)
		}
		var entry *histEntry
		if err != nil || sample == nil {
			entry = &histEntry{failed: true}
		} else {
			entry = &histEntry{
				data:   histogram.ComputeFromRGBA(sample),
				sample: sample,
			}
			if !entry.data.Valid {
				entry.failed = true
			}
		}
		dur := time.Since(t0)
		v.cx.Post(func() {
			if gen != v.histGen {
				return
			}
			v.histInFlight = histKey{}
			v.putHistCache(key, entry)
			v.histSync.Update(func(n uint64) uint64 { return n + 1 })
			if onHistogramReady != nil && !entry.failed {
				onHistogramReady(key.path, dur)
			}
		})
	}()
}

// updateStageProbe samples the current photo's RGB value under the pointer for
// Lightroom's live RGB readout below the histogram. Runs only when the
// Histogram panel is visibly open and the user isn't dragging.
func (v *viewer) updateStageProbe(e core.MouseEvent) {
	if v.histProbe == nil || v.stageDragging || e.PressedButton != core.MouseButtonNone {
		return
	}
	if v.gridShown.GetUntracked() ||
		!core.Untracked(v.cx, v.infoShown.Get) ||
		!v.sectionExpandedUntracked(inspectorSectionHistogram, true) {
		if v.histProbe.GetUntracked().valid {
			v.histProbe.Set(histRGBProbe{})
		}
		return
	}
	p := v.currentUntracked()
	if p == "" {
		return
	}
	entry := core.Untracked(v.cx, func() *histEntry {
		_, e := v.lookupHist(p)
		return e
	})
	if entry == nil || entry.sample == nil {
		if v.histProbe.GetUntracked().valid {
			v.histProbe.Set(histRGBProbe{})
		}
		return
	}
	st, ok := v.shownStage()
	if !ok {
		return
	}
	rect := st.Frame(v.zoom.GetUntracked())
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	u := (float64(e.Position.X) - rect.X) / rect.W
	vv := (float64(e.Position.Y) - rect.Y) / rect.H
	r, g, b, hit := histogram.SamplePixel(entry.sample, u, vv, v.turns[p])
	next := histRGBProbe{valid: hit, r: r, g: g, b: b}
	if v.histProbe.GetUntracked() != next {
		v.histProbe.Set(next)
	}
}

func (v *viewer) clearStageProbe() {
	if v.histProbe != nil && v.histProbe.GetUntracked().valid {
		v.histProbe.Set(histRGBProbe{})
	}
}

// clippingOverlaySource returns the cached transparent clipping overlay image
// for path and the active shadow/highlight flags, computing it lazily only
// when clipping warnings are active.
func (v *viewer) clippingOverlaySource(path string, shadow, highlight bool) (core.ImageSource, bool) {
	if path == "" || (!shadow && !highlight) {
		return core.ImageSource{}, false
	}
	v.histSync.Get()
	key, entry := v.lookupHist(path)
	if entry == nil || entry.sample == nil || !entry.data.Valid {
		return core.ImageSource{}, false
	}
	want := histOverlayKey{key: key, shadow: shadow, highlight: highlight}
	if v.histClipOverlayKey != want {
		v.histClipOverlayKey = want
		if ov := histogram.ClippingOverlay(entry.sample, shadow, highlight); ov != nil {
			v.histClipVersion++
			v.histClipOverlaySrc = core.ImageSource{Pixels: ov, Version: v.histClipVersion}
		} else {
			v.histClipOverlaySrc = core.ImageSource{}
		}
	}
	if v.histClipOverlaySrc.Pixels == nil {
		return core.ImageSource{}, false
	}
	return v.histClipOverlaySrc, true
}

// stageClippingOverlay renders Lightroom's blue shadow / red highlight
// clipping warning overlay aligned directly over the displayed photo.
func (v *viewer) stageClippingOverlay(cx *core.Scope) core.Node {
	return core.Show{
		When: func() bool {
			if v.gridShown.Get() {
				return false
			}
			shadow, highlight := v.clippingShowState()
			if !shadow && !highlight {
				return false
			}
			p := v.current()
			if p == "" || isClip(p) || v.shown() != p {
				return false
			}
			_, ok := v.clippingOverlaySource(p, shadow, highlight)
			return ok
		},
		Then: func(cx *core.Scope) core.Node {
			return core.Image{
				TestID: "clipping-overlay",
				SourceFunc: func() core.ImageSource {
					shadow, highlight := v.clippingShowState()
					src, _ := v.clippingOverlaySource(v.current(), shadow, highlight)
					return src
				},
				ResizeMode:   core.Contain,
				FadeDuration: 1,
				StyleFunc: func() core.Style {
					s := v.photoStyle(v.current())
					s.PointerEvents = core.PointerEventsNone
					return s
				},
			}
		},
	}
}

// clipIndicatorColor returns Lightroom's color-coded clipping triangle color
// based on which RGB channels are clipped (White = all 3, Yellow/Magenta/Cyan
// = 2 channels, Red/Green/Blue = 1 channel, dim gray = none).
func clipIndicatorColor(c histogram.ClipInfo) (fill core.Color, active bool) {
	switch {
	case c.R && c.G && c.B:
		return core.RGB(0xf2f4f8), true
	case c.R && c.G:
		return core.RGB(0xebd04e), true
	case c.R && c.B:
		return core.RGB(0xe060b8), true
	case c.G && c.B:
		return core.RGB(0x48cfe6), true
	case c.R:
		return core.RGB(0xf05252), true
	case c.G:
		return core.RGB(0x46cf6b), true
	case c.B:
		return core.RGB(0x4c90ff), true
	default:
		return core.RGBA(0xffffff, 0.24), false
	}
}

func tonalZoneLabel(cx *core.Scope, z histogram.TonalZone) string {
	switch z {
	case histogram.ZoneBlacks:
		return locales.HistogramBlacks(cx)
	case histogram.ZoneShadows:
		return locales.HistogramShadows(cx)
	case histogram.ZoneExposure:
		return locales.HistogramExposure(cx)
	case histogram.ZoneHighlights:
		return locales.HistogramHighlights(cx)
	case histogram.ZoneWhites:
		return locales.HistogramWhites(cx)
	default:
		return ""
	}
}

// formatClipPercent formats a clipping percentage cleanly for tooltips.
func formatClipPercent(pct float64) string {
	if pct < 0.05 {
		return "<0.1"
	}
	if pct < 10 {
		return fmt.Sprintf("%.1f", pct)
	}
	return fmt.Sprintf("%.0f", math.Round(pct))
}

// exposureSummary returns Lightroom's compact camera exposure summary line
// below the histogram (e.g. "ISO 100   50 mm   ƒ/2.8   1/250 s").
func (v *viewer) exposureSummary(cx *core.Scope) string {
	p := v.inspected()
	if p == "" {
		return ""
	}
	v.detailsRead.Get()
	m := v.details[p].meta
	parts := make([]string, 0, 4)
	if m.ISO > 0 {
		parts = append(parts, locales.HistogramISO(cx, strconv.FormatUint(uint64(m.ISO), 10)))
	}
	if m.FocalLength > 0 {
		parts = append(parts, locales.InfoMillimeters(cx, trim(m.FocalLength)))
	}
	if m.Aperture > 0 {
		parts = append(parts, "ƒ/"+trim(m.Aperture))
	}
	if m.Exposure != "" {
		parts = append(parts, locales.InfoSeconds(cx, m.Exposure))
	}
	return strings.Join(parts, "   ")
}

// histogramSectionBody renders the Lightroom-style Histogram module inside the
// right sidebar: additive RGB + luminance graph with five tonal zones, corner
// shadow/highlight clipping indicator toggles, and the live readout / exposure
// summary strip underneath.
func (v *viewer) histogramSectionBody(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)

	graphCanvas := core.Canvas{
		TestID:    "histogram-canvas",
		LabelFunc: func() string { return locales.InspectorHistogram(cx) },
		Style: core.Style{
			Width:  core.Pct(100),
			Height: core.Pt(histGraphHeight),
		},
		Draw: func(d *core.Drawing, size core.Size) {
			v.histSync.Get()
			p := v.inspected()
			_, entry := v.lookupHist(p)
			hoverZone := v.histHoverZone.Get()
			hoverBin := v.histHoverBin.Get()

			var data histogram.Data
			if entry != nil {
				data = entry.data
			}
			drawHistogramGraph(d, size, data, hoverZone, hoverBin)
		},
	}

	clipButton := func(testID string, isHighlight bool, pressed func() bool, onToggle func()) core.Node {
		hoverKind := histClipHoverShadow
		if isHighlight {
			hoverKind = histClipHoverHighlight
		}
		clipInfo := func() histogram.ClipInfo {
			v.histSync.Get()
			_, entry := v.lookupHist(v.inspected())
			if entry == nil || !entry.data.Valid {
				return histogram.ClipInfo{}
			}
			if isHighlight {
				return entry.data.HighlightClip
			}
			return entry.data.ShadowClip
		}
		tooltipText := func() string {
			var label string
			if isHighlight {
				label = locales.HistogramHighlightClipping(cx)
			} else {
				label = locales.HistogramShadowClipping(cx)
			}
			info := clipInfo()
			if info.Active() && info.AnyPercent > 0 {
				label = locales.HistogramClippedDetail(cx, label, formatClipPercent(info.AnyPercent))
			}
			return shortcutHint(cx, label, "j")
		}
		posStyle := core.Style{
			Position: core.Absolute,
			Top:      core.Pt(4),
		}
		if isHighlight {
			posStyle.Right = core.Pt(4)
		} else {
			posStyle.Left = core.Pt(4)
		}
		label := locales.HistogramShadowClipping(cx)
		if isHighlight {
			label = locales.HistogramHighlightClipping(cx)
		}
		return core.View{
			Style:   posStyle,
			Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
			OnMouseEnter: func(core.MouseEvent) {
				v.histClipHover.Set(hoverKind)
			},
			OnMouseLeave: func(core.MouseEvent) {
				if v.histClipHover.GetUntracked() == hoverKind {
					v.histClipHover.Set(histClipHoverNone)
				}
			},
			Children: []core.Node{
				ui.Tooltip{
					Placement: core.PlaceTop,
					TextFunc:  tooltipText,
					Trigger: base.Toggle{
						TestID:   testID,
						Label:    label,
						Pressed:  pressed,
						OnChange: func(bool) { onToggle() },
						StyleFunc: func() core.Style {
							on := pressed()
							bg := core.RGBA(0x000000, 0)
							border := core.RGBA(0xffffff, 0)
							if on {
								bg = core.RGBA(0xffffff, 0.16)
								border = core.RGBA(0xffffff, 0.36)
							}
							return core.Style{
								Width:          core.Pt(18),
								Height:         core.Pt(18),
								CornerRadius:   4,
								BorderCurve:    core.BorderCurveContinuous,
								BorderWidth:    1,
								BorderColor:    border,
								Background:     bg,
								AlignItems:     core.AlignCenter,
								JustifyContent: core.JustifyCenter,
								Hover:          &core.Style{Background: core.RGBA(0xffffff, 0.14)},
								Active:         &core.Style{Background: core.RGBA(0xffffff, 0.22)},
								FocusVisible:   ui.FocusRing(cx, -1),
							}
						},
						Children: []core.Node{
							core.Canvas{
								Style: core.Style{Width: core.Pt(10), Height: core.Pt(10)},
								Draw: func(d *core.Drawing, size core.Size) {
									col, clipped := clipIndicatorColor(clipInfo())
									drawClippingTriangle(d, size, col, clipped, pressed())
								},
							},
						},
					},
				},
			},
		}
	}

	graphBox := core.View{
		TestID:  "histogram-graph",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: core.Style{
			Height:       core.Pt(histGraphHeight),
			CornerRadius: 6,
			BorderCurve:  core.BorderCurveContinuous,
			BorderWidth:  1,
			BorderColor:  core.RGBA(0xffffff, 0.10),
			Background:   core.RGB(0x111214),
			Overflow:     core.Hidden,
		},
		OnLayout: func(b core.Bounds) {
			v.histGraphWidth = float64(b.Size.Width)
		},
		OnMouseMove: func(e core.MouseEvent) {
			w := v.histGraphWidth
			if w <= 0 {
				w = float64(rightSidebarWidth - 28)
			}
			t := float64(e.Position.X) / w
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
			zone := histogram.ZoneAt(t)
			bin := int(math.Round(t * 255))
			if v.histHoverZone.GetUntracked() != zone {
				v.histHoverZone.Set(zone)
			}
			if v.histHoverBin.GetUntracked() != bin {
				v.histHoverBin.Set(bin)
			}
		},
		OnMouseLeave: func(core.MouseEvent) {
			if v.histHoverZone.GetUntracked() != histogram.ZoneNone {
				v.histHoverZone.Set(histogram.ZoneNone)
			}
			if v.histHoverBin.GetUntracked() != -1 {
				v.histHoverBin.Set(-1)
			}
		},
		Children: []core.Node{
			graphCanvas,
			clipButton("histogram-shadow-clip", false, v.histShadowClip.Get, v.toggleShadowClipping),
			clipButton("histogram-highlight-clip", true, v.histHighlightClip.Get, v.toggleHighlightClipping),
		},
	}

	rgbChannelReadout := func(testID string, label func() string, tint core.Color, value func() uint8) core.Node {
		return core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 3},
			Children: []core.Node{
				core.Text{
					ContentFunc: label,
					Style: core.Style{
						FontSize:   10.5,
						FontWeight: core.FontWeightSemibold,
						Color:      tint,
					},
				},
				core.Text{
					TestID: testID,
					ContentFunc: func() string {
						pct := float64(value()) * 100.0 / 255.0
						return locales.HistogramChannelPct(cx, fmt.Sprintf("%.1f", pct))
					},
					StyleFunc: func() core.Style {
						return core.Style{
							FontSize:    11,
							FontVariant: core.FontTabularNums,
							Color:       colors.Text(),
						}
					},
				},
			},
		}
	}

	subBar := core.View{
		TestID: "histogram-readout",
		Style: core.Style{
			Height:         core.Pt(18),
			Direction:      core.Row,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifySpaceBetween,
		},
		Children: []core.Node{
			core.Show{
				When: func() bool { return v.histHoverZone.Get() != histogram.ZoneNone },
				Then: func(cx *core.Scope) core.Node {
					return core.View{
						Style: core.Style{
							FlexGrow:       1,
							Direction:      core.Row,
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifySpaceBetween,
						},
						Children: []core.Node{
							core.Text{
								TestID: "histogram-zone-label",
								ContentFunc: func() string {
									return tonalZoneLabel(cx, v.histHoverZone.Get())
								},
								StyleFunc: func() core.Style {
									return core.Style{
										FontSize:   11,
										FontWeight: core.FontWeightMedium,
										Color:      colors.Text(),
									}
								},
							},
							core.Text{
								TestID: "histogram-level-value",
								ContentFunc: func() string {
									bin := v.histHoverBin.Get()
									if bin < 0 {
										return ""
									}
									pct := int(math.Round(float64(bin) * 100.0 / 255.0))
									return locales.HistogramLevelPct(cx, strconv.Itoa(pct))
								},
								StyleFunc: func() core.Style {
									return core.Style{
										FontSize:    11,
										FontVariant: core.FontTabularNums,
										Color:       colors.Muted(),
									}
								},
							},
						},
					}
				},
				Else: func(cx *core.Scope) core.Node {
					return core.Show{
						When: func() bool { return v.histProbe.Get().valid },
						Then: func(cx *core.Scope) core.Node {
							return core.View{
								TestID: "histogram-rgb-probe",
								Style: core.Style{
									FlexGrow:       1,
									Direction:      core.Row,
									AlignItems:     core.AlignCenter,
									JustifyContent: core.JustifySpaceBetween,
								},
								Children: []core.Node{
									rgbChannelReadout("histogram-probe-r", func() string { return locales.HistogramChannelR(cx) }, core.RGB(0xf06868), func() uint8 { return v.histProbe.Get().r }),
									rgbChannelReadout("histogram-probe-g", func() string { return locales.HistogramChannelG(cx) }, core.RGB(0x4ed473), func() uint8 { return v.histProbe.Get().g }),
									rgbChannelReadout("histogram-probe-b", func() string { return locales.HistogramChannelB(cx) }, core.RGB(0x5e9eff), func() uint8 { return v.histProbe.Get().b }),
								},
							}
						},
						Else: func(cx *core.Scope) core.Node {
							return core.Text{
								TestID:        "histogram-exposure",
								ContentFunc:   func() string { return v.exposureSummary(cx) },
								MaxLines:      1,
								EllipsizeMode: core.EllipsizeTail,
								StyleFunc: func() core.Style {
									return core.Style{
										FlexGrow:    1,
										MinWidth:    core.Pt(0),
										FontSize:    11,
										FontVariant: core.FontTabularNums,
										Color:       colors.Muted(),
									}
								},
							}
						},
					}
				},
			},
		},
	}

	return core.View{
		TestID: "histogram-panel",
		Style: core.Style{
			Padding: core.Edges{Top: 4, Right: 14, Bottom: 10, Left: 14},
			Gap:     6,
		},
		Children: []core.Node{
			graphBox,
			subBar,
		},
	}
}

// drawClippingTriangle draws Lightroom's compact upward triangle clipping
// indicator inside the corner toggle button.
func drawClippingTriangle(d *core.Drawing, size core.Size, col core.Color, clipped, active bool) {
	w, h := float32(size.Width), float32(size.Height)
	if w <= 0 || h <= 0 {
		return
	}
	cx := w * 0.5
	topY := h * 0.18
	botY := h * 0.84
	halfW := w * 0.38

	d.BeginPath().
		MoveTo(cx, topY).
		LineTo(cx+halfW, botY).
		LineTo(cx-halfW, botY).
		ClosePath()
	if clipped {
		d.SetFillColor(col).Fill()
		return
	}
	if active {
		d.SetStrokeColor(core.RGBA(0xffffff, 0.72)).SetLineWidth(1.2).SetLineJoin(core.JoinRound).Stroke()
		return
	}
	d.SetStrokeColor(col).SetLineWidth(1.1).SetLineJoin(core.JoinRound).Stroke()
}

// drawHistogramGraph draws the Lightroom-style RGB + luminance histogram with
// exact 7-color additive RGB overlap regions, five tonal zone dividers, and
// optional hover zone highlighting.
func drawHistogramGraph(d *core.Drawing, size core.Size, data histogram.Data, hoverZone histogram.TonalZone, hoverBin int) {
	w, h := float32(size.Width), float32(size.Height)
	if w <= 2 || h <= 2 {
		return
	}

	// Highlight hovered tonal zone subtly behind the curves.
	if hoverZone != histogram.ZoneNone {
		x0, x1 := histogram.ZoneBounds(hoverZone)
		d.SetFillColor(core.RGBA(0xffffff, 0.065)).
			FillRect(float32(x0)*w, 0, float32(x1-x0)*w, h)
	}

	// Subtle horizontal reference grid lines (thirds).
	d.SetStrokeColor(core.RGBA(0xffffff, 0.045)).SetLineWidth(1)
	for _, frac := range []float32{0.34, 0.67} {
		y := float32(math.Round(float64(h*frac))) + 0.5
		d.BeginPath().MoveTo(0, y).LineTo(w, y).Stroke()
	}

	// Vertical tonal-zone dividers behind the curves.
	d.SetStrokeColor(core.RGBA(0xffffff, 0.085)).SetLineWidth(1)
	for _, div := range histogram.ZoneDividers {
		x := float32(math.Round(div*float64(w))) + 0.5
		d.BeginPath().MoveTo(x, 0).LineTo(x, h).Stroke()
	}

	if !data.Valid {
		return
	}

	const (
		topPad    float32 = 24
		bottomPad float32 = 1
		sidePad   float32 = 1
	)
	usableW := w - 2*sidePad
	usableH := h - topPad - bottomPad
	if usableW <= 0 || usableH <= 0 {
		return
	}
	baseY := h - bottomPad

	var minRG, minRB, minGB, minRGB [256]float32
	for i := range 256 {
		r, g, b := data.NormR[i], data.NormG[i], data.NormB[i]
		rg := min(r, g)
		minRG[i] = rg
		minRB[i] = min(r, b)
		minGB[i] = min(g, b)
		minRGB[i] = min(rg, b)
	}

	fillCurve := func(vals *[256]float32, col core.Color) {
		d.BeginPath().MoveTo(sidePad, baseY)
		for i := range 256 {
			x := sidePad + (float32(i)/255.0)*usableW
			y := baseY - vals[i]*usableH
			d.LineTo(x, y)
		}
		d.LineTo(sidePad+usableW, baseY).ClosePath().SetFillColor(col).Fill()
	}

	strokeCurve := func(vals *[256]float32, col core.Color, width float32) {
		d.BeginPath()
		for i := range 256 {
			x := sidePad + (float32(i)/255.0)*usableW
			y := baseY - vals[i]*usableH
			if i == 0 {
				d.MoveTo(x, y)
			} else {
				d.LineTo(x, y)
			}
		}
		d.SetStrokeColor(col).SetLineWidth(width).SetLineJoin(core.JoinRound).Stroke()
	}

	// 1. Subtle neutral Luminance silhouette behind RGB curves.
	fillCurve(&data.NormLum, core.RGBA(0x8e95a3, 0.28))

	// 2. Exact 7-color additive RGB decomposition in mathematically exact
	// painter's order (single channels -> pairwise overlaps -> triple overlap).
	fillCurve(&data.NormR, core.RGB(0xc4393b)) // Red
	fillCurve(&data.NormG, core.RGB(0x2d9c4d)) // Green
	fillCurve(&data.NormB, core.RGB(0x2f6ed1)) // Blue

	fillCurve(&minRG, core.RGB(0xc7af38)) // Yellow (R + G)
	fillCurve(&minRB, core.RGB(0xb34994)) // Magenta (R + B)
	fillCurve(&minGB, core.RGB(0x31a6ba)) // Cyan (G + B)

	fillCurve(&minRGB, core.RGB(0xa6acb8)) // Neutral light gray (R + G + B)

	// 3. Crisp antialiased channel contours on top so peaks stay sharp on Retina.
	strokeCurve(&data.NormR, core.RGBA(0xf25c5c, 0.85), 0.9)
	strokeCurve(&data.NormG, core.RGBA(0x4dd672, 0.85), 0.9)
	strokeCurve(&data.NormB, core.RGBA(0x5c9cff, 0.85), 0.9)
	strokeCurve(&data.NormLum, core.RGBA(0xdce1eb, 0.42), 0.75)

	// 4. Keep tonal-zone dividers faintly visible through the curves, matching
	// Lightroom Classic's five-zone grid.
	d.SetStrokeColor(core.RGBA(0xffffff, 0.075)).SetLineWidth(1)
	for _, div := range histogram.ZoneDividers {
		x := float32(math.Round(div*float64(w))) + 0.5
		d.BeginPath().MoveTo(x, 0).LineTo(x, h).Stroke()
	}

	// 5. Subtle vertical cursor line when hovering over the graph.
	if hoverBin >= 0 && hoverBin <= 255 {
		hx := sidePad + (float32(hoverBin)/255.0)*usableW
		d.SetStrokeColor(core.RGBA(0xffffff, 0.28)).SetLineWidth(1).
			BeginPath().MoveTo(hx, 0).LineTo(hx, h).Stroke()
	}
}
