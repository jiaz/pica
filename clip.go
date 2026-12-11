package main

import (
	"errors"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/locales"
)

// A clip is a folder's video, one of the kinds folder.IsVideo names, shown
// on the stage in the platform's player (core.Video, AVFoundation on macOS),
// or a message that it can't play with a way to open it in its own app when
// macOS has no decoder for it, with Pica's own controls in the bottom HUD: the platform's own sit under the HUD and leave a click on the
// picture to them. Only the current clip has a player; leaving it (another
// item, another folder, the grid, a held arrow key sweeping past) unmounts
// the player, which stops its picture and sound and lets go of its file.

const (
	// clipProgressInterval is how often a playing clip reports where it
	// is, which moves the scrubber and the elapsed time: five times a
	// second, a few points a step on a 10-second clip, and a commit of
	// the window's tree no more often while a clip plays.
	clipProgressInterval = 200 * time.Millisecond
	// clipSeekHold is how long after a scrub the player's own reports of
	// its position are passed over, so the knob stays where the pointer
	// put it while the player catches up.
	clipSeekHold = 400 * time.Millisecond
)

// errNoPicture is a clip that opened without a picture to show: only
// sound, or a picture macOS has no decoder for.
var errNoPicture = errors.New("the clip has no picture the platform decodes")

// onClipLoad, when set, hears the current clip's player open, on the engine
// goroutine: its first frame can show from then on. The performance test
// times it.
var onClipLoad func(path string)

// clipTime is where the player ref names is in its clip.
type clipTime struct {
	ref           *core.Ref
	pos, duration time.Duration
}

// isClip says whether path names a clip.
func isClip(path string) bool { return path != "" && folder.IsClip(filepath.Base(path)) }

// initClips makes the clips' state.
func (v *viewer) initClips() {
	v.clipMuted = core.NewPersisted(v.cx, "clip.muted", false, core.PersistOptions{})
	v.clipPlaying = core.NewSignal[*core.Ref](v.cx, nil)
	v.clipTime = core.NewSignal(v.cx, clipTime{})
}

// currentClip returns the current item when it is a clip, else "".
func (v *viewer) currentClip() string {
	if p := v.current(); isClip(p) {
		return p
	}
	return ""
}

// onClip says whether the current item is a clip.
func (v *viewer) onClip() bool { return v.currentClip() != "" }

// clipWindow is the clip with a player on the stage: the current one, unless
// the grid covers the stage, a held key sweeps past it, or it can't play.
func (v *viewer) clipWindow() []string {
	p := v.currentClip()
	v.changes.Get()
	if p == "" || v.gridShown.Get() || v.scrubbing.Get() || v.broken[p] {
		return nil
	}
	return []string{p}
}

// clipView is the current clip's player, filling the stage, its picture
// fitted. It opens paused on its first frame and stays hidden until it
// can show it, the photo before it showing meanwhile.
func (v *viewer) clipView(cx *core.Scope, item func() string, _ func() int) core.Node {
	path := item()
	name := filepath.Base(path)
	ref := &core.Ref{}
	v.clipRef = ref
	cx.Cleanup(func() {
		delete(v.loaded, path)
		if v.clipRef == ref {
			v.clipRef = nil
		}
		if v.clipPlaying.GetUntracked() == ref {
			v.clipPlaying.Set(nil)
		}
	})
	// The clip's keys, bound while it has a player: Space plays and pauses
	// it once per press, a held Space not repeating, and M mutes. Bound
	// after the viewer's own, they take Space from stepping.
	cx.OnKey("space", v.toggleClip)
	cx.OnKey("m", v.toggleMute)
	return core.Video{
		TestID:           "clip:" + name,
		Source:           path,
		PausedFunc:       func() bool { return v.clipPlaying.Get() != ref },
		MutedFunc:        v.clipMuted.Get,
		ResizeMode:       core.Contain,
		ProgressInterval: clipProgressInterval,
		Ref:              ref,
		LabelFunc:        func() string { return validUTF8(name) },
		StyleFunc: func() core.Style {
			s := core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0)}
			if v.shown() != path {
				s.Opacity = core.Alpha(0)
			}
			return s
		},
		OnLoad:     func(info core.VideoInfo) { v.clipLoaded(path, ref, info) },
		OnProgress: func(pos, duration time.Duration) { v.clipProgress(ref, pos, duration) },
		OnEnd:      func() { v.clipEnded(ref) },
		// The system paused it (another app took the sound, the output
		// went away), or played it again after: Pica's state follows.
		OnPause: func(core.VideoPauseReason) {
			if v.clipPlaying.GetUntracked() == ref {
				v.clipPlaying.Set(nil)
			}
		},
		OnPlay:  func() { v.clipPlaying.Set(ref) },
		OnError: func(err error) { v.clipFailed(path, ref, err) },
		OnPress: func(core.PressEvent) { v.toggleClip() },
	}
}

// clipLoaded hears the clip at path open: it shows from then on, unless it
// has no picture.
func (v *viewer) clipLoaded(path string, ref *core.Ref, info core.VideoInfo) {
	if info.Size.Width <= 0 || info.Size.Height <= 0 {
		v.clipFailed(path, ref, errNoPicture)
		return
	}
	if t := v.clipTime.GetUntracked(); t.ref != ref {
		v.clipTime.Set(clipTime{ref: ref, duration: info.Duration})
	} else if t.duration == 0 {
		t.duration = info.Duration
		v.clipTime.Set(t)
	}
	delete(v.broken, path)
	v.loaded[path] = true
	v.changes.Update(func(n uint64) uint64 { return n + 1 })
	if v.currentUntracked() == path {
		v.startVolumeWatch()
	}
	if onClipLoad != nil {
		onClipLoad(path)
	}
}

// clipFailed marks the clip at path as one that can't play: the stage says
// so, its player goes, and stepping goes on.
func (v *viewer) clipFailed(path string, ref *core.Ref, _ error) {
	if v.clipPlaying.GetUntracked() == ref {
		v.clipPlaying.Set(nil)
	}
	delete(v.loaded, path)
	v.broken[path] = true
	v.changes.Update(func(n uint64) uint64 { return n + 1 })
}

// clipProgress follows the player while it plays, past a scrub's hold.
func (v *viewer) clipProgress(ref *core.Ref, pos, duration time.Duration) {
	if time.Since(v.clipSeekAt) < clipSeekHold {
		return
	}
	v.clipTime.Set(clipTime{ref: ref, pos: min(pos, duration), duration: duration})
}

// clipEnded leaves the clip paused on its last frame; playing it again
// starts it over.
func (v *viewer) clipEnded(ref *core.Ref) {
	if v.clipPlaying.GetUntracked() == ref {
		v.clipPlaying.Set(nil)
	}
	if t := v.clipTime.GetUntracked(); t.ref == ref {
		t.pos = t.duration
		v.clipTime.Set(t)
	}
}

// clipIsPlaying says whether the current clip plays.
func (v *viewer) clipIsPlaying() bool {
	ref := v.clipPlaying.Get()
	return ref != nil && ref == v.clipRef && v.onClip()
}

// toggleClip plays the current clip, from the start once it ended, or
// pauses it; the HUD shows, and fades 2 s later while it plays.
func (v *viewer) toggleClip() {
	ref := v.clipRef
	if ref == nil || !isClip(v.currentUntracked()) {
		return
	}
	if v.clipPlaying.GetUntracked() == ref {
		v.clipPlaying.Set(nil)
	} else {
		v.clipPlaying.Set(ref)
	}
	v.toolbarActive.Set(true)
	v.scheduleToolbarHide(toolbarIdleDelay)
}

// toggleMute mutes clips or gives them their sound back, for this and later
// runs.
func (v *viewer) toggleMute() {
	_ = v.clipMuted.Set(!core.Untracked(v.cx, v.clipMuted.Get))
}

// seekClip moves the current clip to pos, playing on from there if it
// plays.
func (v *viewer) seekClip(pos time.Duration) {
	ref := v.clipRef
	t := v.clipTime.GetUntracked()
	if ref == nil || t.ref != ref || t.duration <= 0 {
		return
	}
	pos = min(max(pos, 0), t.duration)
	v.clipSeekAt = time.Now()
	ref.Seek(pos)
	t.pos = pos
	v.clipTime.Set(t)
}

// clipPosition is the current clip's position and length, zero until it
// opens.
func (v *viewer) clipPosition() (pos, duration time.Duration) {
	t := v.clipTime.Get()
	if t.ref == nil || t.ref != v.clipRef || !v.onClip() {
		return 0, 0
	}
	return t.pos, t.duration
}

// clipControls are the HUD's controls on a clip, in place of zoom and rotate:
// play and pause, the elapsed time, the scrubber, the length and mute; in
// the top bar (top) with their tips below them and the scrubber fitting the
// bar.
func (v *viewer) clipControls(cx *core.Scope, top bool) core.Node {
	colors := ui.ColorsOf(cx)
	tip := core.PlaceTop
	if top {
		tip = core.PlaceBottom
	}
	noPlayer := func() bool { return !v.onClip() || v.clipCannotPlay() }
	timeText := func(testID string, value func() string) core.Node {
		return core.Text{
			TestID:      testID,
			ContentFunc: value,
			MaxLines:    1,
			StyleFunc: func() core.Style {
				return core.Style{FontSize: 11.5, FontWeight: core.FontWeightMedium, FontVariant: core.FontTabularNums,
					Color: colors.Muted(), MinWidth: core.Pt(34), TextAlign: core.TextAlignCenter}
			},
		}
	}
	return core.View{
		TestID: "toolbar-clip",
		Style:  core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4},
		Children: []core.Node{
			toolbarAction(cx, tip, "toolbar-play",
				func() *core.SVG {
					if v.clipIsPlaying() {
						return icons.Pause()
					}
					return icons.Play()
				},
				func() string {
					if v.clipIsPlaying() {
						return locales.ClipPause(cx)
					}
					return locales.ClipPlay(cx)
				}, "space", noPlayer, v.toggleClip),
			timeText("toolbar-clip-elapsed", func() string {
				pos, _ := v.clipPosition()
				return clipLength(pos)
			}),
			// The scrubber grows with the stage (clipScrubberWidth). It has
			// no step: a stepped slider keeps room under its track for tick
			// marks, which would lift the track off the HUD's center line,
			// and the arrow keys move it a hundredth of the clip.
			core.View{
				TestID: "toolbar-clip-track",
				StyleFunc: func() core.Style {
					w := clipScrubberWidth(v.stage.Get().W)
					if top {
						w = v.topBarScrubberWidth()
					}
					return core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Width: core.Pt(w)}
				},
				Children: []core.Node{
					ui.Slider{
						TestID:    "toolbar-clip-scrubber",
						LabelFunc: func() string { return locales.ClipPosition(cx) },
						Value: func() float64 {
							pos, _ := v.clipPosition()
							return pos.Seconds()
						},
						MinFunc: func() float64 { return 0 },
						MaxFunc: func() float64 {
							_, d := v.clipPosition()
							return d.Seconds()
						},
						OnChange: func(s float64) { v.seekClip(time.Duration(s * float64(time.Second))) },
						Disabled: func() bool {
							_, d := v.clipPosition()
							return noPlayer() || d <= 0
						},
						ValueText: func(float64) string {
							pos, d := v.clipPosition()
							return locales.ClipTimeOf(cx, clipLength(pos), clipLength(d))
						},
						Style: core.Style{FlexGrow: 1},
					},
				},
			},
			timeText("toolbar-clip-length", func() string {
				_, d := v.clipPosition()
				return clipLength(d)
			}),
			toolbarAction(cx, tip, "toolbar-mute",
				func() *core.SVG {
					if v.clipMuted.Get() {
						return icons.VolumeOff()
					}
					return icons.Volume()
				},
				func() string {
					if v.clipMuted.Get() {
						return locales.ClipUnmute(cx)
					}
					return locales.ClipMute(cx)
				}, "m", noPlayer, v.toggleMute),
		},
	}
}

// clipMenuItems are the stage menu's items for a clip: play or pause it, and
// mute.
func (v *viewer) clipMenuItems(cx *core.Scope) core.Node {
	noPlayer := v.clipCannotPlay
	return core.Group{
		ui.MenuItem{
			TestID: "stage-play",
			TextFunc: func() string {
				if v.clipIsPlaying() {
					return locales.ClipPause(cx)
				}
				return locales.ClipPlay(cx)
			},
			Shortcut: "space", Disabled: noPlayer, OnSelect: v.toggleClip,
		},
		ui.MenuItem{TestID: "stage-mute", TextFunc: func() string { return locales.ClipMute(cx) }, Shortcut: "m",
			Checked: v.clipMuted.Get, Disabled: noPlayer, OnSelect: v.toggleMute},
	}
}

// clipScrubberMin is the scrubber's shortest length in the HUD, and
// clipHUDRest what the rest of the bar takes on a clip beside it (the
// arrows, play, the two times, mute, the filmstrip, the menu, the
// dividers and the pill's padding), with room around the bar.
const (
	clipScrubberMin core.Points = 200
	clipHUDRest     core.Points = 420
)

// clipScrubberWidth is the scrubber's length in the HUD over a stage w
// wide: half of it, so a long clip moves a few seconds a point, never
// shorter than clipScrubberMin unless the stage is too narrow for the bar,
// and never so long that the bar overflows the stage.
func clipScrubberWidth(w float64) core.Points {
	room := core.Points(w) - clipHUDRest
	half := min(core.Points(w/2), room)
	return max(min(clipScrubberMin, max(room, 80)), half)
}

// cannotPlay is what stands in for a clip that can't play: why, and a way
// to open it in the app macOS gives its type.
func (v *viewer) cannotPlay(cx *core.Scope) core.Node {
	return core.Group{
		core.Text{
			TestID:      "message",
			ContentFunc: func() string { return locales.CannotPlay(cx, validUTF8(filepath.Base(v.current()))) },
			StyleFunc: func() core.Style {
				return core.Style{FontSize: 15, FontWeight: core.FontWeightMedium, Color: ui.ColorsOf(cx).Muted()}
			},
		},
		ui.Button{
			TestID:   "open-in-default-app",
			TextFunc: func() string { return locales.OpenInDefaultApp(cx) },
			Variant:  ui.ButtonSecondary,
			OnPress:  v.openInDefaultApp,
		},
	}
}

// openInDefaultApp opens the current item in the app macOS gives its type.
func (v *viewer) openInDefaultApp() {
	if p := v.shownPath(); p != "" {
		v.cx.OpenFile(core.SharedFile{Path: p}, nil)
	}
}
