package main

import (
	"errors"
	"log"
	"path/filepath"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/internal/viewport"
	"github.com/jiaz/pica/locales"
)

// watchVolumes reports the mounted volumes, and ejectVolume ejects one;
// headless tests replace both, since nothing mounts there.
var (
	watchVolumes = cardwatch.Watch
	ejectVolume  = cardwatch.Eject
)

// volumeWatchDelay is how long after the window opens the volume watcher
// starts when no photo has shown by then; with a photo it starts as the
// first one shows. Either way launching never waits for it.
const volumeWatchDelay = 1500 * time.Millisecond

// ejectNoticeDuration is how long the notice that a card wasn't ejected
// stays.
const ejectNoticeDuration = 4 * time.Second

// deviceTrailing is the room a card's row keeps on its right for its
// buttons: Import and Eject, 22 points each, 2 apart, and their inset.
const deviceTrailing core.Points = 49

// initDevices arms the volume watcher's start and its stop with the app.
func (v *viewer) initDevices() {
	v.volumes = core.NewSignalFunc(v.cx, []cardwatch.Volume(nil), slices.Equal[[]cardwatch.Volume])
	v.volumesListed = core.NewSignal(v.cx, false)
	v.ejecting = map[string]bool{}
	v.volumeWatchTimer = v.cx.AfterFunc(volumeWatchDelay, v.startVolumeWatch)
	v.cx.Cleanup(func() {
		if v.volumeStop != nil {
			v.volumeStop()
			v.volumeStop = nil
		}
	})
}

// startVolumeWatch starts reporting the mounted volumes, once. The watcher
// lists them on its own goroutine and then sleeps in the kernel until a
// volume mounts or unmounts.
func (v *viewer) startVolumeWatch() {
	if v.volumeWatchStarted {
		return
	}
	v.volumeWatchStarted = true
	if v.volumeWatchTimer != nil {
		v.volumeWatchTimer()
		v.volumeWatchTimer = nil
	}
	stop, err := watchVolumes(func(vols []cardwatch.Volume) {
		v.cx.Post(func() { v.setVolumes(vols) })
	})
	if err != nil {
		log.Printf("cannot watch volumes: %v", err)
		return
	}
	v.volumeStop = stop
}

// setVolumes takes the volumes mounted now. When the card whose photos
// show is no longer among them, the viewer leaves its folder.
func (v *viewer) setVolumes(vols []cardwatch.Volume) {
	prev := v.volumes.GetUntracked()
	v.cx.Batch(func() {
		v.volumes.Set(vols)
		v.volumesListed.Set(true)
	})
	dir := v.dir.GetUntracked()
	for _, old := range prev {
		if old.Card && !mounted(vols, old.Path) && (old.On(dir) || old.On(v.openingDir)) {
			v.leaveFolder()
			return
		}
	}
}

// mounted reports whether a volume is mounted at path.
func mounted(vols []cardwatch.Volume, path string) bool {
	return slices.ContainsFunc(vols, func(vol cardwatch.Volume) bool { return vol.Path == path })
}

// cards returns the camera cards mounted now, by mount point.
func (v *viewer) cards() []cardwatch.Volume {
	var cards []cardwatch.Volume
	for _, vol := range v.volumes.Get() {
		if vol.Card {
			cards = append(cards, vol)
		}
	}
	return cards
}

// hasCards reports whether a camera card is mounted.
func (v *viewer) hasCards() bool {
	return slices.ContainsFunc(v.volumes.Get(), func(vol cardwatch.Volume) bool { return vol.Card })
}

// cardFolder returns the folder a card opens at: the first folder under its
// DCIM, in Finder's order, that holds photos, or DCIM itself when none does.
func cardFolder(root string) string {
	dcim := filepath.Join(root, "DCIM")
	subs, _ := folder.Subdirs(dcim)
	for _, sub := range subs {
		if f, err := folder.Read(sub.Path); err == nil && f.Len() > 0 {
			return sub.Path
		}
	}
	return dcim
}

// openCard opens the photos of the card mounted at root, found off the
// engine, unless another folder starts opening first.
func (v *viewer) openCard(root string) {
	if v.sidebarDragEnded {
		return
	}
	n := v.opening
	go func() {
		dir := cardFolder(root)
		v.cx.Post(func() {
			if n == v.opening {
				v.openDir(dir)
			}
		})
	}()
}

// ejectCard ejects a card off the engine, leaving its folder first when its
// photos show. The row goes once it is ejected; when it can't be, a notice
// says so.
func (v *viewer) ejectCard(vol cardwatch.Volume) { v.ejectCardThen(vol, nil) }

// ejectCardThen is ejectCard, telling done, when it isn't nil, whether
// the card was ejected.
func (v *viewer) ejectCardThen(vol cardwatch.Volume, done func(ejected bool)) {
	if vol.Path == "" || v.ejecting[vol.Path] {
		if done != nil {
			done(false)
		}
		return
	}
	v.ejecting[vol.Path] = true
	if vol.On(v.dir.GetUntracked()) || vol.On(v.openingDir) {
		v.leaveFolder()
	}
	path, name := vol.Path, vol.Name
	go func() {
		err := ejectVolume(path)
		v.cx.Post(func() {
			delete(v.ejecting, path)
			switch {
			case err == nil || errors.Is(err, cardwatch.ErrGone):
				v.volumes.Set(slices.DeleteFunc(slices.Clone(v.volumes.GetUntracked()), func(vol cardwatch.Volume) bool {
					return vol.Path == path
				}))
			case errors.Is(err, cardwatch.ErrBusy):
				log.Printf("%s not ejected: %v", path, err)
				v.showNotice(copyNoticeEjectBusy, name)
			default:
				log.Printf("%s not ejected: %v", path, err)
				v.showNotice(copyNoticeEjectFailed, name)
			}
			if done != nil {
				done(err == nil || errors.Is(err, cardwatch.ErrGone))
			}
		})
	}()
}

// leaveFolder closes the folder that is open, and any opening, leaving the
// window with nothing open.
func (v *viewer) leaveFolder() {
	v.opening++
	v.openingDir = ""
	v.src.setOpening(false)
	v.src.setActiveDir("")
	v.rawFolder = nil
	v.pairSwapped = nil
	v.gridScroll = gridScrollState{}
	v.previous = ""
	v.openedDir, v.openedSubdirs = "", nil
	v.cx.Batch(func() {
		v.folder.Set(nil)
		v.dir.Set("")
		v.index.Set(0)
		v.gridShown.Set(false)
		v.notice.Set(notice{})
		v.zoom.Set(viewport.View{})
	})
}

// devicesSection is the sidebar's Devices section, above Places while a
// camera card is mounted: a row for each card.
func (v *viewer) devicesSection(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Show{
		When: v.hasCards,
		Then: func(cx *core.Scope) core.Node {
			return core.View{
				TestID: "sidebar-devices",
				StyleFunc: func() core.Style {
					top := core.Points(4)
					if v.usesWindowsTitleBar(cx) {
						top = 10
					}
					return core.Style{
						FlexShrink:  core.NoShrink,
						Padding:     core.Edges{Top: top, Right: 10, Bottom: 2, Left: 10},
						Gap:         2,
						Borders:     core.Edges{Bottom: 1},
						BorderColor: colors.Border(),
					}
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{
							Direction:  core.Row,
							AlignItems: core.AlignCenter,
							FlexShrink: core.NoShrink,
							Height:     core.Pt(24),
							Padding:    core.Edges{Left: 8, Bottom: 2},
						},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string { return locales.SidebarDevices(cx) },
								StyleFunc: func() core.Style {
									return core.Style{
										FontSize:   11,
										FontWeight: core.FontWeightSemibold,
										Color:      colors.Muted(),
									}
								},
							},
						},
					},
					core.View{
						Style: core.Style{Padding: core.Edges{Top: 3, Bottom: 7}, Gap: 2},
						Children: []core.Node{
							core.Each(
								v.cards,
								func(vol cardwatch.Volume) string { return vol.Path },
								func(cx *core.Scope, item func() cardwatch.Volume, _ func() int) core.Node {
									return v.sidebarDeviceRow(cx, item)
								},
							),
						},
					},
				},
			}
		},
	}
}

// sidebarDeviceRow is a card's row: its icon and name, which open its
// photos, and its Eject button; right-click offers Eject and Show in
// Finder. Its buttons sit in a box on the row's right edge.
func (v *viewer) sidebarDeviceRow(cx *core.Scope, item func() cardwatch.Volume) core.Node {
	first := item()
	path, name := first.Path, validUTF8(first.Name)
	selected := func() bool {
		vol := item()
		return vol.On(v.dir.Get())
	}
	row := core.View{
		Style: core.Style{
			Group:    "sidebar-row",
			Position: core.Relative,
		},
		Children: []core.Node{
			v.sidebarRowButton(cx, "sidebar-device:"+name, func() string { return name }, func() { v.openCard(path) }, 0, deviceTrailing, icons.SDCard, selected),
			core.View{
				TestID: "sidebar-device-actions:" + name,
				Style: core.Style{
					Position:   core.Absolute,
					Top:        core.Pt(3),
					Right:      core.Pt(3),
					Direction:  core.Row,
					AlignItems: core.AlignCenter,
					Gap:        2,
				},
				Children: []core.Node{
					v.sidebarImportButton(cx, item),
					v.sidebarEjectButton(cx, item, selected),
				},
			},
		},
	}
	return ui.ContextMenu{
		Trigger: row,
		Children: []core.Node{
			ui.MenuItem{
				TestID:   "sidebar-ctx-eject",
				TextFunc: func() string { return locales.SidebarEject(cx) },
				Icon:     icons.Eject,
				OnSelect: func() { v.ejectCard(core.Untracked(v.cx, item)) },
			},
			ui.MenuSeparator{},
			v.revealMenuItem(cx, func() string { return path }),
		},
	}
}

// sidebarImportButton is the Import button on a card's row: it opens the
// Import window on the card.
func (v *viewer) sidebarImportButton(cx *core.Scope, item func() cardwatch.Volume) core.Node {
	colors := ui.ColorsOf(cx)
	name := validUTF8(core.Untracked(cx, item).Name)
	return ui.Tooltip{
		Placement: core.PlaceRight,
		TextFunc:  func() string { return locales.SidebarImport(cx) },
		Trigger: base.Button{
			TestID:    "sidebar-import:" + name,
			LabelFunc: func() string { return locales.SidebarImportName(cx, name) },
			NoFocus:   true,
			OnPress:   func(core.PressEvent) { v.openImport(core.Untracked(v.cx, item).Path) },
			Style: core.Style{
				Width:          core.Pt(22),
				Height:         core.Pt(22),
				CornerRadius:   6,
				BorderCurve:    core.BorderCurveContinuous,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				return core.Style{
					Background:   colors.Accent(),
					Hover:        &core.Style{Background: ui.Alpha(colors.Accent(), 0.85)},
					Active:       &core.Style{Background: ui.Alpha(colors.Accent(), 0.7)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{
				core.Icon{
					SVG:       icons.Download(),
					Style:     core.Style{Width: core.Pt(13), Height: core.Pt(13)},
					StyleFunc: func() core.Style { return core.Style{Color: colors.OnAccent()} },
				},
			},
		},
	}
}

// sidebarEjectButton is the Eject button on a card's row.
func (v *viewer) sidebarEjectButton(cx *core.Scope, item func() cardwatch.Volume, selected func() bool) core.Node {
	colors := ui.ColorsOf(cx)
	name := validUTF8(core.Untracked(cx, item).Name)
	return ui.Tooltip{
		Placement: core.PlaceRight,
		TextFunc:  func() string { return locales.SidebarEject(cx) },
		Trigger: base.Button{
			TestID:    "sidebar-eject:" + name,
			LabelFunc: func() string { return locales.SidebarEjectName(cx, name) },
			NoFocus:   true,
			OnPress:   func(core.PressEvent) { v.ejectCard(core.Untracked(v.cx, item)) },
			Style: core.Style{
				Width:          core.Pt(22),
				Height:         core.Pt(22),
				CornerRadius:   6,
				BorderCurve:    core.BorderCurveContinuous,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.22)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{
				core.Icon{
					SVG:   icons.Eject(),
					Style: core.Style{Width: core.Pt(13), Height: core.Pt(13)},
					StyleFunc: func() core.Style {
						if selected() {
							return core.Style{Color: ui.Alpha(colors.OnAccent(), 0.88)}
						}
						return core.Style{Color: colors.Muted()}
					},
				},
			},
		},
	}
}
