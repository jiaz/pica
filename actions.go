package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"

	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/thumbcache"
	"github.com/jiaz/pica/internal/viewport"
	"github.com/jiaz/pica/locales"
)

// turnsOf returns how many quarter turns clockwise the photo at path is
// shown rotated by; the file itself never changes.
func (v *viewer) turnsOf(path string) int {
	v.changes.Get()
	return v.turns[path]
}

// rotate turns the current photo's view a quarter clockwise (dir 1) or
// counterclockwise (dir -1), fitted again.
func (v *viewer) rotate(dir int) {
	p := v.shownPath()
	if p == "" || isClip(p) {
		return
	}
	v.cx.Batch(func() {
		v.turns[p] = ((v.turns[p]+dir)%4 + 4) % 4
		v.changes.Update(func(n uint64) uint64 { return n + 1 })
		v.zoom.Set(viewport.View{})
	})
}

// shownPath is current without following it, for handlers.
func (v *viewer) shownPath() string {
	var p string
	v.cx.Untrack(func() { p = v.current() })
	return p
}

// rotated returns the frame of the view of a photo turned by turns
// quarters whose turned picture shows at r: the same center, its sides
// swapped for an odd number of turns, since the view is laid out unturned
// and then turned around its center.
func rotated(r viewport.Rect, turns int) viewport.Rect {
	if turns%2 == 0 {
		return r
	}
	return viewport.Rect{X: r.X + (r.W-r.H)/2, Y: r.Y + (r.H-r.W)/2, W: r.H, H: r.W}
}

// toggleFullScreen enters or leaves full screen.
func (v *viewer) toggleFullScreen() { v.cx.ToggleFullScreen() }

// escape dismisses any open menu first, else leaves full screen.
func (v *viewer) escape() {
	if v.closeMenus() {
		return
	}
	v.leaveFullScreen()
}

// leaveFullScreen leaves full screen, as Escape does.
func (v *viewer) leaveFullScreen() {
	if v.cx.Env().FullScreen() {
		v.cx.SetFullScreen(false)
	}
}

// trash moves the current photo to the Trash and shows the next one, or
// the previous one after the last.
func (v *viewer) trash() {
	p := v.shownPath()
	if p == "" {
		return
	}
	desktop.TrashFile(v.cx, p, func(_ string, err error) {
		if err != nil {
			v.cx.ShowAlert(core.AlertConfig{
				Title:   locales.CannotTrash(v.cx, validUTF8(filepath.Base(p))),
				Message: validUTF8(err.Error()),
				Actions: []core.AlertAction{{Label: locales.Ok(v.cx)}},
			}, nil)
			return
		}
		v.removed(p)
	})
}

// removed forgets the photo at path, gone from its folder.
func (v *viewer) removed(path string) {
	raw := v.rawFolder
	if raw == nil {
		raw = v.folder.GetUntracked()
	}
	if raw == nil {
		return
	}
	curIdx := v.index.GetUntracked()
	restRaw := raw.Without(filepath.Base(path))
	delete(v.pairSwapped, folder.PairStem(filepath.Base(path)))
	if v.previous == path {
		v.previous = ""
	}
	delete(v.sizes, path)
	delete(v.turns, path)
	v.removeHistogram(path)
	v.cx.Batch(func() {
		v.changes.Update(func(n uint64) uint64 { return n + 1 })
		v.zoom.Set(viewport.View{})
		if restRaw.Len() == 0 {
			v.rawFolder = nil
			v.folder.Set(nil)
			v.dir.Set("")
			v.index.Set(0)
			return
		}
		v.rawFolder = &restRaw
		disp, _ := v.displayedFolder(&restRaw, "")
		v.folder.Set(disp)
		v.index.Set(min(curIdx, disp.Len()-1))
	})
}

// reveal shows the current photo selected in Finder, Explorer or the file
// manager.
func (v *viewer) reveal() {
	if p := v.shownPath(); p != "" {
		desktop.RevealFile(v.cx, p, nil)
	}
}

const copyNoticeDuration = 1600 * time.Millisecond

// cancelCopyNotice stops any pending copy-confirmation auto-hide timer so
// idle CPU stays ~0.
func (v *viewer) cancelCopyNotice() {
	if v.copyNoticeStop != nil {
		v.copyNoticeStop()
		v.copyNoticeStop = nil
	}
}

// showCopyNotice briefly displays the floating glass confirmation pill after
// copying a file or folder path.
func (v *viewer) showCopyNotice(kind copyNoticeKind) { v.showNotice(kind, "") }

// showNotice briefly displays the floating glass notice pill, naming name
// where its kind says something of a card; one saying something failed
// stays longer.
func (v *viewer) showNotice(kind copyNoticeKind, name string) {
	v.cancelCopyNotice()
	v.cx.Batch(func() {
		v.copyNoticeKind.Set(kind)
		v.copyNoticeName.Set(name)
		v.copyNoticeVisible.Set(true)
	})
	d := copyNoticeDuration
	if kind.failed() {
		d = ejectNoticeDuration
	}
	v.copyNoticeStop = v.cx.AfterFunc(d, func() {
		v.copyNoticeStop = nil
		v.copyNoticeVisible.Set(false)
	})
}

// copyPhoto puts the current photo on the clipboard, read off the engine.
func (v *viewer) copyPhoto() {
	p := v.shownPath()
	if p == "" {
		return
	}
	if isClip(p) {
		// A clip goes on as its file alone: no app pastes it as an image,
		// and it can be gigabytes.
		copyToClipboard(v.cx, p, nil)
		return
	}
	go func() {
		data, err := os.ReadFile(p)
		if err != nil {
			return
		}
		v.cx.Post(func() { copyToClipboard(v.cx, p, data) })
	}()
}

// copyPath puts the current photo's full local file path on the clipboard as
// plain text and shows a brief confirmation pill.
func (v *viewer) copyPath() {
	p := v.shownPath()
	if p == "" {
		return
	}
	v.cx.SetClipboard(p)
	v.showCopyNotice(copyNoticeFilePath)
}

// copyFolderPath puts a folder's full local path on the clipboard as plain
// text and shows a brief confirmation pill.
func (v *viewer) copyFolderPath(path string) {
	if path == "" {
		return
	}
	v.cx.SetClipboard(path)
	v.showCopyNotice(copyNoticeFolderPath)
}

// clearCache is a debug shortcut (Cmd+Shift+K / Ctrl+Shift+K) that flushes
// the persistent disk thumbnail cache, in-memory preview/thumbnail caches,
// NSGo's encoded image cache, and metadata cache, then reloads the current
// folder cold when one is open.
func (v *viewer) clearCache() {
	v.src.clear()
	v.clearRaw()
	v.clearHistogram()
	v.cacheStatsGen++
	v.cacheStats.Set(thumbcache.Stats{})
	v.cacheStatsLoaded.Set(true)
	v.src.thumbs.Clear(func(files int, bytes int64) {
		log.Printf("cleared thumbnail cache (%d files, %.1f MB)", files, float64(bytes)/1e6)
	})
	v.cx.SetImageCacheLimit(0)
	v.cx.SetImageCacheLimit(encodedImageCacheLimit)
	clear(v.details)
	clear(v.loaded)
	clear(v.sizes)
	clear(v.broken)
	v.previous = ""
	v.neighborsGen++
	v.neighborsLoading = ""
	v.neighborsStale = true
	v.openedDir = ""
	v.openedSubdirs = nil
	v.cacheGen.Update(func(n uint64) uint64 { return n + 1 })
	v.changes.Update(func(n uint64) uint64 { return n + 1 })
	if d := v.dir.GetUntracked(); d != "" {
		v.openDir(d)
	}
}

// bindActionKeys binds the keys of the photo's actions.
func (v *viewer) bindActionKeys() {
	for key, fn := range map[string]func(){
		"[": func() { v.rotate(-1) },
		"]": func() { v.rotate(1) },
		// NSGo names a key by what the keyboard layout types: Pinyin's
		// types full-width brackets on the same keys.
		"【":             func() { v.rotate(-1) },
		"】":             func() { v.rotate(1) },
		"f":             v.toggleFullScreen,
		"j":             v.toggleClipping,
		"p":             v.toggleProfileBrowser,
		"r":             v.togglePairFileFromKey,
		"escape":        v.escape,
		"mod+backspace": v.trash,
		"mod+c":         v.copyPhoto,
		"mod+alt+c":     v.copyPath,
		"i":             v.toggleInfo,
		"t":             v.toggleStrip,
		"g":             v.toggleGrid,
		"b":             v.toggleSidebar,
		"mod+b":         v.toggleSidebar,
		"mod+i":         v.toggleInfo,
		"mod+up":        v.openParent,
		"mod+alt+left":  func() { v.stepSibling(-1) },
		"mod+alt+right": func() { v.stepSibling(1) },
		"mod+,":         v.openSettings,
		"mod+shift+k":   v.clearCache,
	} {
		v.cx.OnKey(key, fn)
	}
}

// revealLabel is Show in Finder's name on this platform.
func (v *viewer) revealLabel(tr locales.Messages) string {
	switch v.cx.Env().OS() {
	case core.OSMacOS:
		return tr.MenuShowInFinder()
	case core.OSWindows:
		return tr.MenuShowInExplorer()
	}
	return tr.MenuShowInFolder()
}

// pairFormatLabelMsg returns a short localized format label (RAW, JPEG, HEIC,
// HEIF) for a filename in a grouped pair.
func pairFormatLabelMsg(tr locales.Messages, name string) string {
	if folder.IsRAW(name) {
		return tr.PairFormatRaw()
	}
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(name), ".")) {
	case "heic":
		return tr.PairFormatHeic()
	case "heif", "hif":
		return tr.PairFormatHeif()
	default:
		return tr.PairFormatJpeg()
	}
}

// pairSwitchLabelMsg returns the action label ("Switch to RAW" or "Switch to
// JPEG/HEIC") for toggling the current grouped pair.
func (v *viewer) pairSwitchLabelMsg(tr locales.Messages, path string) string {
	proc, _, isRAW, ok := v.pairFiles(path)
	if !ok {
		return ""
	}
	if isRAW {
		return tr.MenuSwitchToProcessed(pairFormatLabelMsg(tr, proc))
	}
	return tr.MenuSwitchToRaw()
}

// photoMenu is the Photo menu: what acts on the current photo.
func (v *viewer) photoMenu(tr locales.Messages) []desktop.MenuItem {
	p := v.current()
	none := p == ""
	items := []desktop.MenuItem{
		{Label: tr.MenuRotateLeft(), Shortcut: "[", Disabled: none, OnSelect: func() { v.rotate(-1) }},
		{Label: tr.MenuRotateRight(), Shortcut: "]", Disabled: none, OnSelect: func() { v.rotate(1) }},
	}
	if isClip(p) {
		v.changes.Get()
		noPlayer := v.broken[p]
		play := tr.ClipPlay()
		if v.clipIsPlaying() {
			play = tr.ClipPause()
		}
		items = []desktop.MenuItem{
			{Label: play, Shortcut: "space", Disabled: noPlayer, OnSelect: v.toggleClip},
			{Label: tr.ClipMute(), Shortcut: "m", Checkable: true, Checked: v.clipMuted.Get(), Disabled: noPlayer, OnSelect: v.toggleMute},
		}
	}
	if label := v.pairSwitchLabelMsg(tr, p); label != "" {
		items = append(items,
			desktop.MenuItem{Separator: true},
			desktop.MenuItem{Label: label, Shortcut: "r", OnSelect: func() { v.togglePairFile() }},
		)
	}
	addedRawSep := false
	if opts := v.rawProfiles(p); len(opts) > 1 {
		active := v.rawProfileName(p)
		sub := make([]desktop.MenuItem, 0, len(opts)+3)
		for i, opt := range opts {
			if i > 0 && opt.Group != opts[i-1].Group {
				sub = append(sub, desktop.MenuItem{Separator: true})
			}
			name := opt.Name
			sub = append(sub, desktop.MenuItem{
				Label:     name,
				Checkable: true,
				Checked:   name == active,
				OnSelect:  func() { v.setRawProfile(name) },
			})
		}
		items = append(items,
			desktop.MenuItem{Separator: true},
			desktop.MenuItem{Label: tr.MenuRawProfile(), Items: sub},
		)
		addedRawSep = true
	}
	if rawengine.IsRAW(p) && v.raw != nil && v.raw.Available() {
		if !addedRawSep {
			items = append(items, desktop.MenuItem{Separator: true})
		}
		items = append(items, desktop.MenuItem{
			Label:     tr.MenuLensCorrection(),
			Checkable: true,
			Checked:   v.rawLensCorrectionEnabled(),
			OnSelect:  v.toggleRawLensCorrection,
		})
	}
	items = append(items,
		desktop.MenuItem{Separator: true},
		desktop.MenuItem{Label: tr.MenuInspector(), Shortcut: "i", Checkable: true, Checked: v.infoShown.Get(), Disabled: none, OnSelect: v.toggleInspector},
		desktop.MenuItem{Label: tr.MenuCopyPath(), Shortcut: "mod+alt+c", Disabled: none, OnSelect: v.copyPath},
		desktop.MenuItem{Label: v.revealLabel(tr), Disabled: none, OnSelect: v.reveal},
		desktop.MenuItem{Label: tr.MenuTrash(), Shortcut: "mod+backspace", Disabled: none, OnSelect: v.trash},
	)
	return items
}
