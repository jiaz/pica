package main

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"

	"github.com/jiaz/pica/internal/viewport"
	"github.com/jiaz/pica/locales"
)

// wheelZoom is how much a Command+scroll of one point zooms: a wheel's
// notch (40 points on a Mac) zooms by about 22%.
const wheelZoom = 0.005

// stageOf returns what places the photo at path in the stage, as its size
// and the stage's are known so far.
func (v *viewer) stageOf(path string) viewport.Stage {
	pic := v.sizes[path]
	if v.turnsOf(path)%2 == 1 {
		pic.W, pic.H = pic.H, pic.W
	}
	return viewport.Stage{Pic: pic, View: v.stage.Get(), Ratio: float64(v.cx.Env().PixelRatio()), Fill: v.standsIn(path)}
}

// standsIn says whether path shows a preview that stands in for its RAW only
// while the RAW engine develops it: it is placed as the RAW will be.
func (v *viewer) standsIn(path string) bool {
	return v.src.engineOnly[path] && !v.hasRawFrame(path)
}

// shownStage is stageOf the current photo, without following it.
func (v *viewer) shownStage() (viewport.Stage, bool) {
	var s viewport.Stage
	ok := false
	v.cx.Untrack(func() {
		p := v.current()
		if _, known := v.sizes[p]; p != "" && known {
			s, ok = v.stageOf(p), true
		}
	})
	return s, ok
}

// setZoom shows the current photo as fn changes its zoom.
func (v *viewer) setZoom(fn func(s viewport.Stage, z viewport.View) viewport.View) {
	if s, ok := v.shownStage(); ok {
		v.zoom.Set(fn(s, v.zoom.GetUntracked()))
	}
}

func (v *viewer) fit() { v.zoom.Set(viewport.View{}) }

func (v *viewer) actualSize() {
	v.setZoom(func(s viewport.Stage, z viewport.View) viewport.View {
		return s.ZoomTo(z, s.ActualSize(), s.View.W/2, s.View.H/2)
	})
}

func (v *viewer) zoomIn() {
	v.setZoom(func(s viewport.Stage, z viewport.View) viewport.View { return s.Step(z, 1) })
}

func (v *viewer) zoomOut() {
	v.setZoom(func(s viewport.Stage, z viewport.View) viewport.View { return s.Step(z, -1) })
}

// toggleZoom toggles the current photo between its fit and actual size
// around the stage's center.
func (v *viewer) toggleZoom() {
	v.setZoom(func(s viewport.Stage, z viewport.View) viewport.View {
		return s.Toggle(z, s.View.W/2, s.View.H/2)
	})
}

// zoomStatus returns the current photo's zoom percentage (100 for actual
// size) and whether it is fitted to the stage.
func (v *viewer) zoomStatus() (percent int, fitted bool) {
	p := v.current()
	z := v.zoom.Get()
	v.changes.Get()
	if p == "" {
		return 100, true
	}
	if _, known := v.sizes[p]; !known {
		return 100, z.Fitted()
	}
	s := v.stageOf(p)
	pct := int(math.Round(s.Percent(z)))
	if pct < 1 {
		pct = 1
	}
	return pct, z.Fitted()
}

// pinch zooms around the fingers, from the zoom the pinch began at.
func (v *viewer) pinch(e core.GestureEvent) {
	s, ok := v.shownStage()
	if !ok {
		return
	}
	switch e.Phase {
	case core.GestureBegan:
		v.stageDragging = true
		v.gesture = v.zoom.GetUntracked()
	case core.GestureChanged:
		scale := s.Scale(v.gesture) * float64(e.Value)
		v.zoom.Set(s.ZoomTo(v.gesture, scale, float64(e.Position.X), float64(e.Position.Y)))
	case core.GestureEnded:
		v.stageDragging = false
		scale := s.Scale(v.gesture) * float64(e.Value)
		v.zoom.Set(s.ZoomTo(v.gesture, scale, float64(e.Position.X), float64(e.Position.Y)))
	case core.GestureCancelled:
		v.stageDragging = false
		v.zoom.Set(v.gesture)
	}
}

// wheel zooms around the pointer with Command or Control held, and
// otherwise pans a zoomed photo as a scroll moves content. It keeps every
// scroll over the stage from the views around it.
func (v *viewer) wheel(e core.WheelEvent) bool {
	s, ok := v.shownStage()
	if !ok {
		return true
	}
	z := v.zoom.GetUntracked()
	switch {
	case e.Modifiers.Platform || e.Modifiers.Control:
		factor := math.Exp(float64(e.Delta.Y) * wheelZoom)
		v.zoom.Set(s.ZoomBy(z, factor, float64(e.Position.X), float64(e.Position.Y)))
	case s.Zoomed(z):
		v.zoom.Set(s.Pan(z, float64(e.Delta.X), float64(e.Delta.Y)))
	}
	return true
}

// drag pans a zoomed photo with the pointer.
func (v *viewer) drag(e core.PanEvent) {
	s, ok := v.shownStage()
	if !ok {
		return
	}
	switch e.Phase {
	case core.GestureBegan:
		v.stageDragging = true
		v.gesture = v.zoom.GetUntracked()
	case core.GestureChanged:
		if s.Zoomed(v.gesture) {
			v.zoom.Set(s.Pan(v.gesture, float64(e.Translation.X), float64(e.Translation.Y)))
		}
	case core.GestureEnded:
		v.stageDragging = false
		if s.Zoomed(v.gesture) {
			v.zoom.Set(s.Pan(v.gesture, float64(e.Translation.X), float64(e.Translation.Y)))
		}
	case core.GestureCancelled:
		v.stageDragging = false
		v.zoom.Set(v.gesture)
	}
}

// press toggles a double-clicked photo between its fit and actual size
// around the click. Clicks keep counting past two while they come quickly
// at one place, so every second one toggles.
func (v *viewer) press(e core.PressEvent) {
	if e.Clicks < 2 || e.Clicks%2 != 0 {
		return
	}
	v.setZoom(func(s viewport.Stage, z viewport.View) viewport.View {
		return s.Toggle(z, float64(e.Position.X), float64(e.Position.Y))
	})
}

// bindZoomKeys binds the keys that zoom: Preview's with Command and
// single keys without.
func (v *viewer) bindZoomKeys() {
	for key, fn := range map[string]func(){
		"0": v.fit, "mod+0": v.fit,
		"1": v.actualSize,
		"=": v.zoomIn, "shift+=": v.zoomIn, "mod+=": v.zoomIn, "mod+shift+=": v.zoomIn,
		"-": v.zoomOut, "mod+-": v.zoomOut,
	} {
		v.cx.OnKeyWith(key, core.KeyOptions{Repeat: true}, fn)
	}
}

// viewMenu is the View menu's items.
func (v *viewer) viewMenu(tr locales.Messages) []desktop.MenuItem {
	none := v.folder.Get() == nil
	// A clip is shown fitted, without zoom or the clipping warning.
	photoOnly := none || v.onClip()
	grouping := v.groupPairs.Get()
	items := []desktop.MenuItem{
		{Label: tr.MenuFoldersSidebar(), Shortcut: "b", Checkable: true, Checked: v.sidebarShown.Get(), OnSelect: v.toggleSidebar},
		{Label: tr.MenuInspector(), Shortcut: "i", Checkable: true, Checked: v.infoShown.Get(), Disabled: none, OnSelect: v.toggleInspector},
		{Label: tr.MenuGrid(), Shortcut: "g", Checkable: true, Checked: v.gridShown.Get(), Disabled: none, OnSelect: v.toggleGrid},
		{Label: tr.MenuFilmstrip(), Shortcut: "t", Checkable: true, Checked: v.stripShown.Get(), OnSelect: v.toggleStrip},
		{Label: tr.MenuShowClipping(), Shortcut: "j", Checkable: true, Checked: v.clippingEnabled(), Disabled: photoOnly, OnSelect: v.toggleClipping},
		{Label: tr.MenuKeepToolbar(), Checkable: true, Checked: v.toolbarPinned.Get(), OnSelect: v.toggleToolbarPinned},
		{Separator: true},
		{Label: tr.MenuGroupPairs(), Checkable: true, Checked: grouping, OnSelect: v.toggleGroupPairs},
	}
	if grouping {
		pref := normalizePairPrefer(v.pairPrefer.Get())
		items = append(items, desktop.MenuItem{
			Label: tr.MenuPairPrefer(),
			Items: []desktop.MenuItem{
				{Label: tr.PairFormatJpeg(), Radio: true, Checked: pref == pairPreferJPEG, OnSelect: func() { v.setPairPrefer(pairPreferJPEG) }},
				{Label: tr.PairFormatRaw(), Radio: true, Checked: pref == pairPreferRAW, OnSelect: func() { v.setPairPrefer(pairPreferRAW) }},
			},
		})
	}
	items = append(items,
		desktop.MenuItem{Separator: true},
		desktop.MenuItem{Label: tr.MenuActualSize(), Shortcut: "1", Disabled: photoOnly, OnSelect: v.actualSize},
		desktop.MenuItem{Label: tr.MenuFit(), Shortcut: "0", Disabled: photoOnly, OnSelect: v.fit},
		desktop.MenuItem{Label: tr.MenuZoomIn(), Shortcut: "mod+=", Disabled: photoOnly, OnSelect: v.zoomIn},
		desktop.MenuItem{Label: tr.MenuZoomOut(), Shortcut: "mod+-", Disabled: photoOnly, OnSelect: v.zoomOut},
	)
	return items
}
