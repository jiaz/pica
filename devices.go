package main

import (
	"context"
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
	"github.com/jiaz/pica/internal/importer"
	"github.com/jiaz/pica/internal/viewport"
	"github.com/jiaz/pica/locales"
)

// watchVolumes reports the mounted volumes, ejectVolume ejects one, and
// countCard counts a card's tiles off the main thread; headless tests may
// replace them.
var (
	watchVolumes = cardwatch.Watch
	ejectVolume  = cardwatch.Eject
	countCard    = importer.Count
)

// volumeWatchDelay is how long after the window opens the volume watcher
// starts when no photo has shown by then; with a photo it starts as the
// first one shows. Either way launching never waits for it.
const volumeWatchDelay = 1500 * time.Millisecond

// ejectNoticeDuration is how long the notice that a card wasn't ejected
// stays.
const ejectNoticeDuration = 4 * time.Second

// cardPillDuration is how long the stage pill naming a newly detected card
// stays visible before fading out.
const cardPillDuration = 8 * time.Second

// cardPillState is the card currently announced on the stage, or, with
// end set, how an import ended while the Import window was closed; with
// neither, no pill is mounted.
type cardPillState struct {
	path   string
	name   string
	photos int
	videos int
	end    *importEnd
}

// shown reports whether the state mounts a pill.
func (st cardPillState) shown() bool { return st.path != "" || st.end != nil }

// deviceTrailing is the room a card's row keeps on its right for its
// buttons: Import and Eject, 22 points each, 2 apart, and their inset.
const deviceTrailing core.Points = 49

// initDevices arms the volume watcher's start and its stop with the app.
func (v *viewer) initDevices() {
	v.volumes = core.NewSignalFunc(v.cx, []cardwatch.Volume(nil), slices.Equal[[]cardwatch.Volume])
	v.volumesListed = core.NewSignal(v.cx, false)
	v.cardPill = core.NewSignal(v.cx, cardPillState{})
	v.cardPillVisible = core.NewSignal(v.cx, false)
	v.ejecting = map[string]bool{}
	v.volumeWatchTimer = v.cx.AfterFunc(volumeWatchDelay, v.startVolumeWatch)
	v.cx.Cleanup(func() {
		v.cancelCardPillCount()
		v.cancelCardPillTimers()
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
// show is no longer among them, the viewer leaves its folder. A newly seen
// card (including one already in when the watcher first reports) is counted
// off the main thread for the stage pill.
func (v *viewer) setVolumes(vols []cardwatch.Volume) {
	prev := v.volumes.GetUntracked()
	v.cx.Batch(func() {
		v.volumes.Set(vols)
		v.volumesListed.Set(true)
	})
	if cur := v.cardPill.GetUntracked().path; cur != "" && !mountedCard(vols, cur) {
		v.dismissCardPill()
	} else if v.cardPillPending != "" && !mountedCard(vols, v.cardPillPending) {
		v.cancelCardPillCount()
	}
	var newest *cardwatch.Volume
	for i := range vols {
		if vols[i].Card && !mountedCard(prev, vols[i].Path) {
			newest = &vols[i]
		}
	}
	if newest != nil {
		v.announceCard(*newest)
	}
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

// mountedCard reports whether a camera card is mounted at path.
func mountedCard(vols []cardwatch.Volume, path string) bool {
	return slices.ContainsFunc(vols, func(vol cardwatch.Volume) bool { return vol.Card && vol.Path == path })
}

func (v *viewer) importOpen() bool {
	return v.importModal.GetUntracked() || v.imp != nil && v.imp.win != nil
}

func (v *viewer) cancelCardPillCount() {
	v.cardPillGen++
	v.cardPillPending = ""
	if v.cardPillCancel != nil {
		v.cardPillCancel()
		v.cardPillCancel = nil
	}
}

func (v *viewer) cancelCardPillTimers() {
	if v.cardPillStop != nil {
		v.cardPillStop()
		v.cardPillStop = nil
	}
	if v.cardPillUnmount != nil {
		v.cardPillUnmount()
		v.cardPillUnmount = nil
	}
}

// announceCard counts vol's tiles off the main thread and displays the stage
// pill if at least one photo or video is found and the Import window is closed.
func (v *viewer) announceCard(vol cardwatch.Volume) {
	if v.importOpen() {
		v.dismissCardPill()
		return
	}
	v.cancelCardPillCount()
	gen := v.cardPillGen
	v.cardPillPending = vol.Path
	ctx, cancel := context.WithCancel(context.Background())
	v.cardPillCancel = cancel
	go func() {
		counts, err := countCard(ctx, vol.Path, importer.DefaultScanOptions())
		v.cx.Post(func() {
			if gen != v.cardPillGen {
				return
			}
			v.cardPillCancel = nil
			v.cardPillPending = ""
			if err != nil || counts.Total() == 0 {
				return
			}
			if v.importOpen() || !mountedCard(v.volumes.GetUntracked(), vol.Path) {
				return
			}
			v.showCardPill(cardPillState{
				path:   vol.Path,
				name:   vol.Name,
				photos: counts.Photos,
				videos: counts.Videos,
			})
		})
	}()
}

func (v *viewer) showCardPill(st cardPillState) {
	v.cancelCardPillTimers()
	v.cardPillHover = false
	v.cx.Batch(func() {
		v.cardPill.Set(st)
		v.cardPillVisible.Set(true)
	})
	v.scheduleCardPillHide(cardPillDuration)
}

func (v *viewer) scheduleCardPillHide(d time.Duration) {
	if v.cardPillStop != nil {
		v.cardPillStop()
		v.cardPillStop = nil
	}
	if v.cardPillHover {
		return
	}
	v.cardPillStop = v.cx.AfterFunc(d, func() {
		v.cardPillStop = nil
		if v.cardPillHover {
			return
		}
		v.cardPillVisible.Set(false)
		v.cardPillUnmount = v.cx.AfterFunc(toolbarFade.Duration, func() {
			v.cardPillUnmount = nil
			if !v.cardPillVisible.GetUntracked() {
				v.cardPill.Set(cardPillState{})
			}
		})
	})
}

func (v *viewer) setCardPillHover(on bool) {
	v.cardPillHover = on
	if on {
		v.cancelCardPillTimers()
		if v.cardPill.GetUntracked().shown() {
			v.cardPillVisible.Set(true)
		}
		return
	}
	if v.cardPill.GetUntracked().shown() && v.cardPillVisible.GetUntracked() {
		v.scheduleCardPillHide(toolbarIdleDelay)
	}
}

// dismissCardPill cancels any pending card count and removes the stage pill
// without leaving any timer running.
func (v *viewer) dismissCardPill() {
	v.cancelCardPillCount()
	v.cancelCardPillTimers()
	v.cardPillHover = false
	if v.cardPill.GetUntracked().shown() || v.cardPillVisible.GetUntracked() {
		v.cx.Batch(func() {
			v.cardPillVisible.Set(false)
			v.cardPill.Set(cardPillState{})
		})
	}
}

func cardCountsText(cx *core.Scope, photos, videos int) string {
	switch {
	case photos > 0 && videos > 0:
		return locales.ImportCountsBoth(cx, locales.ImportPhotos(cx, photos), locales.ImportVideos(cx, videos))
	case videos > 0:
		return locales.ImportVideos(cx, videos)
	default:
		return locales.ImportPhotos(cx, photos)
	}
}

// cardPillView renders the floating glass capsule near the top center of the
// stage naming a newly detected camera card with an Import… button and a
// dismiss button. It takes neither focus nor keyboard shortcuts.
func (v *viewer) cardPillView(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	pill := core.View{
		TestID: "card-pill",
		LabelFunc: func() string {
			st := v.cardPill.Get()
			return locales.CardPillLabel(cx, validUTF8(st.name), cardCountsText(cx, st.photos, st.videos))
		},
		OnMouseEnter: func(core.MouseEvent) { v.setCardPillHover(true) },
		OnMouseLeave: func(core.MouseEvent) { v.setCardPillHover(false) },
		Desktop:      core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		StyleFunc: func() core.Style {
			s := glassPillStyle(cx)
			s.Height = core.Pt(38)
			s.Padding = core.Edges{Left: 14, Right: 8}
			s.CornerRadius = 19
			s.Gap = 8
			if v.cardPillVisible.Get() {
				s.PointerEvents = core.PointerEventsOn
			} else {
				s.PointerEvents = core.PointerEventsNone
			}
			return s
		},
		Children: []core.Node{
			ui.Icon(icons.SDCard, 15, func() core.Color { return ui.Alpha(colors.Text(), 0.78) }),
			core.View{
				Style: core.Style{
					Direction:  core.Row,
					AlignItems: core.AlignCenter,
					Gap:        5,
				},
				Children: []core.Node{
					core.Text{
						TestID:        "card-pill-name",
						ContentFunc:   func() string { return validUTF8(v.cardPill.Get().name) },
						MaxLines:      1,
						EllipsizeMode: core.EllipsizeTail,
						StyleFunc: func() core.Style {
							return core.Style{
								MaxWidth:   core.Pt(180),
								FontSize:   13,
								FontWeight: core.FontWeightSemibold,
								Color:      colors.Text(),
							}
						},
					},
					core.Text{
						TestID: "card-pill-counts",
						ContentFunc: func() string {
							st := v.cardPill.Get()
							return locales.CardPillCounts(cx, cardCountsText(cx, st.photos, st.videos))
						},
						MaxLines: 1,
						StyleFunc: func() core.Style {
							return core.Style{
								FontSize:    13,
								FontVariant: core.FontTabularNums,
								Color:       colors.Muted(),
							}
						},
					},
				},
			},
			base.Button{
				TestID:    "card-pill-import",
				LabelFunc: func() string { return locales.SidebarImportName(cx, validUTF8(v.cardPill.Get().name)) },
				NoFocus:   true,
				Desktop:   core.DesktopViewProps{WindowDrag: core.WindowDragOff},
				OnPress: func(core.PressEvent) {
					path := v.cardPill.GetUntracked().path
					v.dismissCardPill()
					if path != "" {
						v.openImport(path)
					}
				},
				Style: core.Style{
					Height:         core.Pt(26),
					Padding:        core.Symmetric(0, 12),
					Margin:         core.Edges{Left: 4},
					CornerRadius:   13,
					BorderCurve:    core.BorderCurveContinuous,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				StyleFunc: func() core.Style {
					return core.Style{
						Background: colors.Accent(),
						Hover:      &core.Style{Background: ui.Alpha(colors.Accent(), 0.85)},
						Active:     &core.Style{Background: ui.Alpha(colors.Accent(), 0.7)},
					}
				},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string { return locales.SidebarImport(cx) },
						MaxLines:    1,
						StyleFunc: func() core.Style {
							return core.Style{
								FontSize:   12.5,
								FontWeight: core.FontWeightSemibold,
								Color:      colors.OnAccent(),
							}
						},
					},
				},
			},
			base.Button{
				TestID:    "card-pill-dismiss",
				LabelFunc: func() string { return locales.CardPillDismiss(cx) },
				NoFocus:   true,
				Desktop:   core.DesktopViewProps{WindowDrag: core.WindowDragOff},
				OnPress:   func(core.PressEvent) { v.dismissCardPill() },
				Style: core.Style{
					Width:          core.Pt(22),
					Height:         core.Pt(22),
					CornerRadius:   11,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				StyleFunc: func() core.Style {
					return core.Style{
						Hover:  &core.Style{Background: ui.Alpha(colors.Text(), 0.12)},
						Active: &core.Style{Background: ui.Alpha(colors.Text(), 0.20)},
					}
				},
				Children: []core.Node{
					ui.Icon(icons.X, 11, colors.Muted),
				},
			},
		},
	}

	return core.View{
		TestID: "card-pill-wrap",
		StyleFunc: func() core.Style {
			visible := v.cardPillVisible.Get()
			top := core.Points(14)
			if !v.usesWindowsTitleBar(cx) {
				top = titleBarTop(cx) + 12
			}
			s := core.Style{
				Position:       core.Absolute,
				Left:           core.Pt(16),
				Right:          core.Pt(16),
				Top:            core.Pt(top),
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				Transition:     toolbarFade,
			}
			if visible {
				s.Opacity = core.Alpha(1)
				s.Transform = core.Transform{TranslateY: 0}
				s.PointerEvents = core.PointerEventsBoxNone
			} else {
				s.Opacity = core.Alpha(0)
				s.Transform = core.Transform{TranslateY: -6}
				s.PointerEvents = core.PointerEventsNone
			}
			return s
		},
		Children: []core.Node{core.Show{
			When: func() bool { return v.cardPill.Get().end != nil },
			Then: v.importPill,
			Else: func(*core.Scope) core.Node { return pill },
		}},
	}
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
	if vol.Path == "" || v.ejecting[vol.Path] || core.Untracked(v.cx, func() bool { return v.importingFrom(vol.Path) }) {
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
				if v.cardPill.GetUntracked().path == path {
					v.dismissCardPill()
				} else if v.cardPillPending == path {
					v.cancelCardPillCount()
				}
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
// photos, and its Import and Eject buttons; right-click offers Eject and
// Show in Finder. Its buttons sit in a box on the row's right edge. While
// an import reads the card, the box counts it in their place, the row
// brings back the Import window, and Eject is off.
func (v *viewer) sidebarDeviceRow(cx *core.Scope, item func() cardwatch.Volume) core.Node {
	first := item()
	path, name := first.Path, validUTF8(first.Name)
	selected := func() bool {
		vol := item()
		return vol.On(v.dir.Get())
	}
	importing := func() bool { return v.importingFrom(path) }
	button := func(trailing core.Points, press func()) func(*core.Scope) core.Node {
		return func(cx *core.Scope) core.Node {
			return v.sidebarRowButton(cx, "sidebar-device:"+name, func() string { return name }, press, 0, trailing, icons.SDCard, selected)
		}
	}
	row := core.View{
		Style: core.Style{
			Group:    "sidebar-row",
			Position: core.Relative,
		},
		Children: []core.Node{
			core.Show{
				When: importing,
				Then: button(importRowTrailing, func() { v.openImport("") }),
				Else: button(deviceTrailing, func() { v.openCard(path) }),
			},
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
				Children: []core.Node{core.Show{
					When: importing,
					Then: func(cx *core.Scope) core.Node { return v.importRowProgress(cx, core.Untracked(cx, item)) },
					Else: func(cx *core.Scope) core.Node {
						return core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 2},
							Children: []core.Node{
								v.sidebarImportButton(cx, item),
								v.sidebarEjectButton(cx, item, selected),
							},
						}
					},
				}},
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
				Disabled: importing,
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
			OnPress: func(core.PressEvent) {
				v.dismissCardPill()
				v.openImport(core.Untracked(v.cx, item).Path)
			},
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
