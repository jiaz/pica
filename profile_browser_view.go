package main

import (
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/locales"
)

// profileRowHeight is a profile row's height in the profile browser.
const profileRowHeight = 56

// profileList is what the profile browser's list knows of its rows: where
// each lies in the list and the view to scroll to it, which rows show, and
// where the pointer last was over it.
type profileList struct {
	refs map[string]*core.Ref
	tops map[string]core.Points
	// scrollY and height are the list's scroll offset and visible height.
	scrollY, height core.Points
	// pointer is where the pointer last was over the list, in the page.
	pointer    core.Point
	hasPointer bool
	pending    bool // a check of the rows in view is posted
	revealed   bool // the chosen row was scrolled into view on opening
}

// profileBrowserPane is the profile browser in the right sidebar, below the
// histogram: a header with the button that closes it and the highlighted
// profile's name, then the current photo's profiles, each with a thumbnail
// of the photo in it. The pointer over a row, or the arrow keys, highlight
// it, and the stage shows it; a click or Return chooses it.
func (v *viewer) profileBrowserPane(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	l := &profileList{refs: map[string]*core.Ref{}, tops: map[string]core.Points{}}
	// The rows in view are not known until the list lays out: until then
	// thumbnails come in list order.
	v.setProfileThumbsInView(0, -1)

	back := base.Button{
		TestID:    "profile-browser-back",
		LabelFunc: func() string { return locales.InspectorProfile(cx) },
		OnPress:   func(core.PressEvent) { v.closeProfileBrowser() },
		Desktop:   core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: core.Style{
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			Gap:          5,
			Padding:      core.Edges{Top: 5, Right: 8, Bottom: 5, Left: 6},
			CornerRadius: 7,
			BorderCurve:  core.BorderCurveContinuous,
		},
		StyleFunc: func() core.Style {
			return core.Style{
				Hover:        &core.Style{Background: core.RGBA(0xffffff, 0.10)},
				Active:       &core.Style{Background: core.RGBA(0xffffff, 0.15)},
				FocusVisible: ui.FocusRing(cx, -2),
			}
		},
		Children: []core.Node{
			ui.Icon(icons.ChevronLeft, 12, colors.Text),
			core.Text{
				ContentFunc: func() string { return locales.InspectorProfile(cx) },
				MaxLines:    1,
				StyleFunc: func() core.Style {
					return core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold, Color: colors.Text()}
				},
			},
		},
	}

	header := core.View{
		TestID: "profile-browser-header",
		StyleFunc: func() core.Style {
			return core.Style{
				Direction:   core.Row,
				AlignItems:  core.AlignCenter,
				FlexShrink:  core.NoShrink,
				Height:      core.Pt(40),
				Padding:     core.Edges{Left: 8, Right: 14},
				Gap:         8,
				Borders:     core.Edges{Bottom: 1},
				BorderColor: colors.Border(),
			}
		},
		Children: []core.Node{
			back,
			core.View{Style: core.Style{FlexGrow: 1}},
			core.Text{
				TestID:        "profile-browser-highlight",
				ContentFunc:   func() string { return validUTF8(v.highlightedProfile().name) },
				MaxLines:      1,
				EllipsizeMode: core.EllipsizeTail,
				StyleFunc: func() core.Style {
					return core.Style{
						MaxWidth:   core.Pt(150),
						MinWidth:   core.Pt(0),
						FlexShrink: core.Shrink(1),
						FontSize:   11.5,
						Color:      colors.Muted(),
					}
				},
			},
		},
	}

	list := &core.Ref{}
	rows := core.Each(
		v.rawProfileRows,
		func(r rawProfileRow) string { return r.key },
		func(cx *core.Scope, item func() rawProfileRow, _ func() int) core.Node {
			row := item()
			if row.header {
				return core.Text{
					TestID:      "profile-group:" + rawProfileGroupLabel(cx, row.group),
					ContentFunc: func() string { return rawProfileGroupLabel(cx, row.group) },
					MaxLines:    1,
					StyleFunc: func() core.Style {
						return core.Style{
							Padding:         core.Edges{Top: 8, Right: 14, Bottom: 4, Left: 14},
							FontSize:        10.5,
							FontWeight:      core.FontWeightSemibold,
							LetterSpacingEm: 0.07,
							Color:           colors.Muted(),
						}
					},
				}
			}
			return v.profileRow(cx, l, row.name)
		},
	)

	body := core.Show{
		When: func() bool { return len(v.rawProfiles(v.inspected())) > 0 },
		Then: func(cx *core.Scope) core.Node {
			return core.Scroll{
				TestID:   "profile-browser-list",
				Ref:      list,
				Label:    locales.InspectorProfile(cx),
				Style:    core.Style{FlexGrow: 1},
				OnLayout: func(b core.Bounds) { l.height = b.Size.Height; v.checkProfilesInView(l) },
				OnScroll: func(e core.ScrollEvent) {
					l.scrollY, l.height = e.Offset.Y, e.Size.Height
					v.checkProfilesInView(l)
				},
				Children: []core.Node{
					core.View{
						Style:    core.Style{Padding: core.Edges{Top: 4, Bottom: 8}},
						Children: []core.Node{rows},
					},
				},
			}
		},
		Else: func(cx *core.Scope) core.Node {
			return core.Text{
				TestID: "profile-browser-message",
				ContentFunc: func() string {
					p := v.inspected()
					v.rawSync.Get()
					if rawengine.IsRAW(p) && v.raw != nil && v.raw.Available() && !v.rawFailed[p] && !v.hasRawFrame(p) {
						return locales.InspectorRawLoading(cx)
					}
					return locales.InspectorNoProfiles(cx)
				},
				StyleFunc: func() core.Style {
					return core.Style{
						Padding:   core.Edges{Top: 26, Right: 22, Bottom: 26, Left: 22},
						FontSize:  12.5,
						TextAlign: core.TextAlignCenter,
						Color:     colors.Muted(),
					}
				},
			}
		},
	}

	return core.View{
		TestID: "profile-browser",
		Style:  core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
		Children: []core.Node{
			header,
			core.View{
				Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)},
				// The pointer leaving the list shows the chosen profile
				// again; a highlight the arrow keys moved stays.
				OnMouseLeave: func(core.MouseEvent) {
					l.hasPointer = false
					v.clearProfileHighlight(true)
				},
				Children: []core.Node{body},
			},
			// The arrow keys, Return and Escape are the browser's while it
			// shows, and the grid's while that does.
			core.Show{
				When: func() bool { return !v.gridShown.Get() },
				Then: func(cx *core.Scope) core.Node {
					v.bindProfileBrowserKeys(cx, l)
					return core.Group{}
				},
			},
		},
	}
}

// profileRow is the profile browser's row for name: a thumbnail of the
// photo in it, its name, and a check mark when it is the chosen one.
func (v *viewer) profileRow(cx *core.Scope, l *profileList, name string) core.Node {
	colors := ui.ColorsOf(cx)
	ref := &core.Ref{}
	l.refs[name] = ref
	cx.Cleanup(func() {
		if l.refs[name] == ref {
			delete(l.refs, name)
			delete(l.tops, name)
		}
	})
	chosen := func() bool { return strings.EqualFold(v.rawProfileName(v.inspected()), name) }
	lit := func() (bool, bool) {
		hl := v.highlightedProfile()
		on := strings.EqualFold(hl.name, name)
		return on, on && hl.byKeys
	}

	ring := core.View{
		Style: core.Style{
			FlexShrink:   core.NoShrink,
			Padding:      core.All(1),
			BorderWidth:  2,
			CornerRadius: 8,
			BorderCurve:  core.BorderCurveContinuous,
		},
		StyleFunc: func() core.Style {
			switch on, _ := lit(); {
			case chosen():
				return core.Style{BorderColor: colors.Accent()}
			case on:
				return core.Style{BorderColor: core.RGBA(0xffffff, 0.92)}
			default:
				return core.Style{BorderColor: core.Transparent}
			}
		},
		Children: []core.Node{
			core.Image{
				TestID: "profile-thumb:" + name,
				SourceFunc: func() core.ImageSource {
					src, _ := v.profileThumb(name)
					return src
				},
				ResizeMode:     core.Cover,
				ElementsHidden: true,
				Style: core.Style{
					Width:        core.Pt(72),
					Height:       core.Pt(48),
					CornerRadius: 5,
					BorderCurve:  core.BorderCurveContinuous,
					Background:   core.RGBA(0xffffff, 0.07),
				},
			},
		},
	}

	label := core.Text{
		ContentFunc:   func() string { return validUTF8(name) },
		MaxLines:      1,
		EllipsizeMode: core.EllipsizeTail,
		StyleFunc: func() core.Style {
			s := core.Style{FlexGrow: 1, MinWidth: core.Pt(0), FontSize: 12.5, Color: colors.Muted()}
			if on, _ := lit(); on || chosen() {
				s.Color = colors.Text()
			}
			if chosen() {
				s.FontWeight = core.FontWeightSemibold
			}
			return s
		},
	}

	button := base.Button{
		TestID:   "profile:" + name,
		Label:    validUTF8(name),
		NoFocus:  true, // the arrow keys reach the rows
		Selected: chosen,
		OnPress:  func(core.PressEvent) { v.chooseProfile(name) },
		Desktop:  core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: core.Style{
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			Gap:          10,
			Height:       core.Pt(profileRowHeight),
			Padding:      core.Edges{Left: 4, Right: 8},
			CornerRadius: 9,
			BorderCurve:  core.BorderCurveContinuous,
		},
		StyleFunc: func() core.Style {
			on, byKeys := lit()
			if !on {
				return core.Style{}
			}
			s := core.Style{Background: core.RGBA(0xffffff, 0.11)}
			if byKeys {
				ring := ui.FocusRing(cx, -2)
				s.OutlineWidth, s.OutlineColor, s.OutlineOffset = ring.OutlineWidth, ring.OutlineColor, ring.OutlineOffset
			}
			return s
		},
		Children: []core.Node{
			ring,
			label,
			core.Show{
				When: chosen,
				Then: func(cx *core.Scope) core.Node {
					return core.View{
						TestID:   "profile-check:" + name,
						Children: []core.Node{ui.Icon(icons.Check, 14, colors.Accent)},
					}
				},
			},
		},
	}

	return core.View{
		Ref:          ref,
		Style:        core.Style{Margin: core.Edges{Left: 8, Right: 8}},
		OnLayout:     func(b core.Bounds) { v.profileRowLaidOut(l, name, b) },
		OnMouseEnter: func(e core.MouseEvent) { v.pointerOverProfile(l, name, e) },
		OnMouseMove:  func(e core.MouseEvent) { v.pointerOverProfile(l, name, e) },
		Children:     []core.Node{button},
	}
}

// pointerOverProfile highlights name, the row under the pointer, unless
// only the list moved under a resting pointer: a row the arrow keys scrolled
// there takes no highlight from them.
func (v *viewer) pointerOverProfile(l *profileList, name string, e core.MouseEvent) {
	moved := !l.hasPointer || e.PagePosition != l.pointer
	l.pointer, l.hasPointer = e.PagePosition, true
	hl := v.pb.hl.GetUntracked()
	if hl.byKeys && !moved {
		return
	}
	if strings.EqualFold(hl.name, name) && !hl.byKeys {
		return
	}
	v.highlightProfile(name, false)
}

// profileRowLaidOut notes where name's row lies in the list. On opening, the
// list scrolls so the chosen row shows, centred when the list is long
// enough.
func (v *viewer) profileRowLaidOut(l *profileList, name string, b core.Bounds) {
	l.tops[name] = b.Origin.Y
	if !l.revealed && strings.EqualFold(name, v.rawProfileNameUntracked()) {
		l.revealed = true
		if ref := l.refs[name]; ref != nil {
			ref.Reveal(core.RevealOptions{Vertical: core.ScrollAlignCenter})
		}
	}
	v.checkProfilesInView(l)
}

// rawProfileNameUntracked is the current photo's chosen profile, read
// without tracking.
func (v *viewer) rawProfileNameUntracked() string {
	return core.Untracked(v.cx, func() string { return v.rawProfileName(v.currentUntracked()) })
}

// checkProfilesInView tells the browser, once this turn's layout is done,
// which profiles' rows show, so their thumbnails come first.
func (v *viewer) checkProfilesInView(l *profileList) {
	if l.pending {
		return
	}
	l.pending = true
	v.cx.Post(func() {
		l.pending = false
		if l.height <= 0 {
			return
		}
		opts := core.Untracked(v.cx, func() []rawengine.ProfileOption { return v.rawProfiles(v.currentUntracked()) })
		from, to := -1, -1
		for i, o := range opts {
			top, ok := l.tops[o.Name]
			if !ok || top+profileRowHeight <= l.scrollY || top >= l.scrollY+l.height {
				continue
			}
			if from < 0 {
				from = i
			}
			to = i
		}
		if from >= 0 {
			v.setProfileThumbsInView(from, to)
		}
	})
}

// bindProfileBrowserKeys binds the browser's keys in cx: the arrows move the
// highlight and bring its row into view, Return chooses the highlighted
// profile and Escape closes the browser. They take the keys from a focused
// button too, which would otherwise press it.
func (v *viewer) bindProfileBrowserKeys(cx *core.Scope, l *profileList) {
	move := func(delta int) func() {
		return func() {
			i := v.moveProfileHighlight(delta)
			if i < 0 {
				return
			}
			opts := core.Untracked(v.cx, func() []rawengine.ProfileOption { return v.rawProfiles(v.currentUntracked()) })
			if i < len(opts) {
				if ref := l.refs[opts[i].Name]; ref != nil {
					ref.Reveal(core.RevealOptions{Vertical: core.ScrollAlignNearest})
				}
			}
		}
	}
	repeat := core.KeyOptions{When: core.KeyNotEditing, Repeat: true}
	once := core.KeyOptions{When: core.KeyNotEditing}
	cx.OnKeyWith("down", repeat, move(1))
	cx.OnKeyWith("up", repeat, move(-1))
	cx.OnKeyWith("enter", once, v.chooseHighlightedProfile)
	cx.OnKeyWith("escape", once, v.closeProfileBrowser)
}
