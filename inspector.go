package main

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/locales"
)

const (
	// rightSidebarWidth is the Lightroom-style right inspector sidebar's width in points.
	rightSidebarWidth core.Points = 280
	// infoWidth aliases rightSidebarWidth for layout geometry calculations.
	infoWidth = rightSidebarWidth

	inspectorSectionBasic = "basic-adjustment"
	inspectorSectionInfo  = "info"
)

// inspectorSection describes one collapsible module inside the right sidebar.
// Adding a new right-sidebar feature only requires registering another
// inspectorSection in inspectorSections().
type inspectorSection struct {
	id              string
	title           func(*core.Scope) string
	icon            func() *core.SVG
	defaultExpanded bool
	visible         func() bool // nil means always visible
	body            func(*core.Scope) core.Node
}

// initInspector initializes persisted expand/collapse state for right-sidebar
// modules.
func (v *viewer) initInspector() {
	v.inspectorSectionsPref = core.NewPersisted(v.cx, "inspector.sections", "{}", core.PersistOptions{})
	v.inspectorSectionSaved = parseSectionStates(core.Untracked(v.cx, v.inspectorSectionsPref.Get))
	// Migrate legacy section keys to "basic-adjustment" if not yet set.
	if _, hasNew := v.inspectorSectionSaved[inspectorSectionBasic]; !hasNew {
		for _, legacyKey := range []string{"styling", "raw-style"} {
			if legacy, hasOld := v.inspectorSectionSaved[legacyKey]; hasOld {
				v.inspectorSectionSaved[inspectorSectionBasic] = legacy
				break
			}
		}
	}
	v.inspectorSectionOpen = map[string]*core.Signal[bool]{}
}

func parseSectionStates(raw string) map[string]bool {
	out := map[string]bool{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	var decoded map[string]bool
	if err := json.Unmarshal([]byte(raw), &decoded); err == nil {
		for k, val := range decoded {
			if k != "" {
				out[k] = val
			}
		}
	}
	return out
}

func (v *viewer) saveSectionStates() {
	if v.inspectorSectionsPref == nil {
		return
	}
	b, err := json.Marshal(v.inspectorSectionSaved)
	if err != nil {
		return
	}
	_ = v.inspectorSectionsPref.Set(string(b))
}

func (v *viewer) sectionSignal(id string, defaultOpen bool) *core.Signal[bool] {
	sig, ok := v.inspectorSectionOpen[id]
	if !ok {
		open := defaultOpen
		if saved, exists := v.inspectorSectionSaved[id]; exists {
			open = saved
		}
		sig = core.NewSignal(v.cx, open)
		v.inspectorSectionOpen[id] = sig
	}
	return sig
}

func (v *viewer) sectionExpanded(id string, defaultOpen bool) bool {
	return v.sectionSignal(id, defaultOpen).Get()
}

func (v *viewer) sectionExpandedUntracked(id string, defaultOpen bool) bool {
	return v.sectionSignal(id, defaultOpen).GetUntracked()
}

func (v *viewer) setSectionExpanded(id string, open bool) {
	sig := v.sectionSignal(id, open)
	sig.Set(open)
	if !open && id == inspectorSectionBasic && v.rawStyleMenuOpen.GetUntracked() {
		v.rawStyleMenuOpen.Set(false)
	}
	if v.inspectorSectionSaved == nil {
		v.inspectorSectionSaved = map[string]bool{}
	}
	v.inspectorSectionSaved[id] = open
	v.saveSectionStates()
}

func (v *viewer) toggleSection(id string, defaultOpen bool) {
	v.setSectionExpanded(id, !v.sectionExpandedUntracked(id, defaultOpen))
}

// toggleInspector shows or hides the right sidebar while keeping every
// section's expand/collapse state untouched.
func (v *viewer) toggleInspector() {
	if v.currentUntracked() == "" {
		return
	}
	next := !core.Untracked(v.cx, v.infoShown.Get)
	if !next && v.rawStyleMenuOpen.GetUntracked() {
		v.rawStyleMenuOpen.Set(false)
	}
	_ = v.infoShown.Set(next)
}

// toggleInfo handles the I / Cmd+I shortcut: opens the right sidebar and
// expands Info if closed or collapsed; closes the right sidebar if Info is
// already open.
func (v *viewer) toggleInfo() {
	if v.currentUntracked() == "" {
		return
	}
	shown := core.Untracked(v.cx, v.infoShown.Get)
	if !shown {
		v.setSectionExpanded(inspectorSectionInfo, true)
		_ = v.infoShown.Set(true)
		return
	}
	if !v.sectionExpandedUntracked(inspectorSectionInfo, true) {
		v.setSectionExpanded(inspectorSectionInfo, true)
		return
	}
	if v.rawStyleMenuOpen.GetUntracked() {
		v.rawStyleMenuOpen.Set(false)
	}
	_ = v.infoShown.Set(false)
}

// toggleRawStyle handles the P shortcut: opens the right sidebar and expands
// Basic Adjustment (opening the Profile dropdown on RAW photos with profiles),
// or toggles the dropdown / section when already open.
func (v *viewer) toggleRawStyle() {
	path := v.currentUntracked()
	if path == "" {
		return
	}
	hasProfiles := len(core.Untracked(v.cx, func() []rawengine.ProfileOption { return v.rawProfiles(path) })) > 0
	shown := core.Untracked(v.cx, v.infoShown.Get)
	if !shown {
		v.setSectionExpanded(inspectorSectionBasic, true)
		_ = v.infoShown.Set(true)
		if hasProfiles {
			v.rawStyleMenuOpen.Set(true)
		}
		return
	}
	if !v.sectionExpandedUntracked(inspectorSectionBasic, true) {
		v.setSectionExpanded(inspectorSectionBasic, true)
		if hasProfiles {
			v.rawStyleMenuOpen.Set(true)
		}
		return
	}
	if hasProfiles {
		v.rawStyleMenuOpen.Set(!v.rawStyleMenuOpen.GetUntracked())
		return
	}
	if v.sectionExpandedUntracked(inspectorSectionInfo, true) {
		v.setSectionExpanded(inspectorSectionBasic, false)
		return
	}
	_ = v.infoShown.Set(false)
}

// inspectorSections returns the ordered list of collapsible modules hosted by
// the right sidebar.
func (v *viewer) inspectorSections() []inspectorSection {
	return []inspectorSection{
		{
			id:              inspectorSectionBasic,
			title:           locales.InspectorBasicAdjustment,
			icon:            icons.Palette,
			defaultExpanded: true,
			body:            v.basicAdjustmentSectionBody,
		},
		{
			id:              inspectorSectionInfo,
			title:           locales.InspectorInfo,
			icon:            icons.Info,
			defaultExpanded: true,
			body:            v.infoSectionBody,
		},
	}
}

// closedRightSidebarToggleRight returns the X inset from the right edge for
// the floating right-sidebar toggle when the right sidebar is closed.
func closedRightSidebarToggleRight(cx *core.Scope) core.Points {
	if right := desktop.TitleBar(cx).Right; right > 0 {
		return right + 8
	}
	return 14
}

// rightSidebarToggleButton renders the circular Liquid Glass toggle button for
// the right inspector sidebar, mirroring the left Folders sidebar toggle.
func (v *viewer) rightSidebarToggleButton(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return ui.Tooltip{
		Placement: core.PlaceBottom,
		TextFunc:  func() string { return shortcutHint(cx, locales.MenuInspector(cx), "i") },
		Trigger: base.Toggle{
			TestID:   "right-sidebar-toggle",
			Label:    locales.MenuInspector(cx),
			Pressed:  v.infoShown.Get,
			OnChange: func(bool) { v.toggleInspector() },
			StyleFunc: func() core.Style {
				return ui.FinOf(cx).Glass().Over(core.Style{
					Width:            core.Pt(sidebarToggleSize),
					Height:           core.Pt(sidebarToggleSize),
					CornerRadius:     sidebarToggleSize / 2,
					BorderCurve:      core.BorderCurveContinuous,
					BorderWidth:      1,
					BorderColor:      ui.Alpha(colors.Text(), 0.14),
					Background:       ui.Alpha(colors.Surface(), 0.58),
					GlassEffect:      core.GlassRegular,
					GlassInteractive: true,
					AlignItems:       core.AlignCenter,
					JustifyContent:   core.JustifyCenter,
					Hover:            &core.Style{Background: ui.Alpha(colors.Text(), 0.12)},
					Active:           &core.Style{Background: ui.Alpha(colors.Text(), 0.20)},
					FocusVisible:     ui.FocusRing(cx, -2),
				})
			},
			Children: []core.Node{ui.IconOf(func() *core.SVG {
				if v.infoShown.Get() {
					return icons.PanelRightFill()
				}
				return icons.PanelRight()
			}, 16, colors.Text)},
		},
	}
}

// closedRightSidebarToggle floats the circular right-sidebar toggle button at
// the top-right corner of the stage whenever the right sidebar is closed and a
// photo is open. In windowed mode it stays visible; in full screen it follows
// the floating HUD auto-hide so the photo stays unobstructed.
func (v *viewer) closedRightSidebarToggle(cx *core.Scope) core.Node {
	return core.View{
		TestID:  "right-sidebar-toggle-bar",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		StyleFunc: func() core.Style {
			top := (titleBarTop(cx) - sidebarToggleSize) / 2
			visible := !cx.Env().FullScreen() || v.navVisible()
			s := core.Style{
				Position:   core.Absolute,
				Top:        core.Pt(top),
				Right:      core.Pt(closedRightSidebarToggleRight(cx)),
				Transition: toolbarFade,
			}
			if visible {
				s.Opacity = core.Alpha(1)
				s.Transform = core.Transform{TranslateY: 0}
				s.PointerEvents = core.PointerEventsOn
			} else {
				s.Opacity = core.Alpha(0)
				s.Transform = core.Transform{TranslateY: -6}
				s.PointerEvents = core.PointerEventsNone
			}
			return s
		},
		Children: []core.Node{v.rightSidebarToggleButton(cx)},
	}
}

// rightSidebarSubtitle returns a compact format + pixel dimensions line for
// the right sidebar's top header (e.g. "ARW · 4608 × 3072").
func (v *viewer) rightSidebarSubtitle(cx *core.Scope) string {
	p := v.current()
	if p == "" {
		return ""
	}
	v.changes.Get()
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(p), "."))
	if px, ok := v.sizes[p]; ok && px.W > 0 && px.H > 0 {
		return locales.InspectorHeaderSpecs(cx, ext, strconv.Itoa(int(px.W)), strconv.Itoa(int(px.H)))
	}
	return ext
}

// rightSidebar renders the Lightroom-inspired extensible right inspector
// sidebar with a photo header and collapsible feature sections.
func (v *viewer) rightSidebar(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	sections := v.inspectorSections()

	titleBlock := core.View{
		Style: core.Style{FlexGrow: 1, MinWidth: core.Pt(0), Gap: 1},
		Children: []core.Node{
			core.Text{
				TestID:        "info-name",
				ContentFunc:   func() string { return validUTF8(filepath.Base(v.current())) },
				MaxLines:      1,
				EllipsizeMode: core.EllipsizeTail,
				StyleFunc: func() core.Style {
					return core.Style{
						FontSize:   13,
						FontWeight: core.FontWeightSemibold,
						Color:      colors.Text(),
					}
				},
			},
			core.Show{
				When: func() bool { return v.rightSidebarSubtitle(cx) != "" },
				Then: func(cx *core.Scope) core.Node {
					return core.Text{
						TestID:        "right-sidebar-subtitle",
						ContentFunc:   func() string { return v.rightSidebarSubtitle(cx) },
						MaxLines:      1,
						EllipsizeMode: core.EllipsizeTail,
						StyleFunc: func() core.Style {
							return core.Style{
								FontSize:    11,
								FontVariant: core.FontTabularNums,
								Color:       colors.Muted(),
							}
						},
					}
				},
			},
		},
	}

	header := core.Show{
		When: func() bool { return !v.usesWindowsTitleBar(cx) },
		Then: func(cx *core.Scope) core.Node {
			return core.View{
				TestID:  "right-sidebar-header",
				Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
				StyleFunc: func() core.Style {
					return core.Style{
						Direction:   core.Row,
						AlignItems:  core.AlignCenter,
						FlexShrink:  core.NoShrink,
						Height:      core.Pt(titleBarTop(cx)),
						Padding:     core.Edges{Left: 14, Right: 14},
						Gap:         8,
						Borders:     core.Edges{Bottom: 1},
						BorderColor: colors.Border(),
					}
				},
				Children: []core.Node{
					titleBlock,
					v.rightSidebarToggleButton(cx),
				},
			}
		},
		Else: func(cx *core.Scope) core.Node {
			return core.View{
				TestID: "right-sidebar-header",
				StyleFunc: func() core.Style {
					return core.Style{
						FlexShrink:  core.NoShrink,
						Padding:     core.Edges{Top: 10, Right: 14, Bottom: 10, Left: 14},
						Borders:     core.Edges{Bottom: 1},
						BorderColor: colors.Border(),
					}
				},
				Children: []core.Node{titleBlock},
			}
		},
	}

	sectionNodes := make([]core.Node, 0, len(sections))
	for _, sec := range sections {
		sec := sec
		node := v.renderInspectorSection(cx, sec)
		if sec.visible != nil {
			node = core.Show{
				When: sec.visible,
				Then: func(*core.Scope) core.Node { return node },
			}
		}
		sectionNodes = append(sectionNodes, node)
	}

	return core.View{
		TestID: "right-sidebar",
		StyleFunc: func() core.Style {
			return core.Style{
				Width:       core.Pt(rightSidebarWidth),
				FlexShrink:  core.NoShrink,
				Background:  ui.Chrome(cx),
				Borders:     core.Edges{Left: 1},
				BorderColor: colors.Border(),
			}
		},
		Children: []core.Node{
			header,
			core.Scroll{
				Style: core.Style{FlexGrow: 1},
				Children: []core.Node{
					core.View{
						Style:    core.Style{Padding: core.Edges{Bottom: 16}},
						Children: sectionNodes,
					},
				},
			},
		},
	}
}

// renderInspectorSection renders one Lightroom-style collapsible module with
// a disclosure triangle, icon, title, and animated collapsible body.
func (v *viewer) renderInspectorSection(cx *core.Scope, sec inspectorSection) core.Node {
	colors := ui.ColorsOf(cx)
	isOpen := func() bool { return v.sectionExpanded(sec.id, sec.defaultExpanded) }

	arrowStyle := core.Style{FlexShrink: core.NoShrink}
	if !ui.ReduceMotion(cx) {
		arrowStyle.Transition = core.Transition{
			Duration:   180 * time.Millisecond,
			Easing:     core.EaseOut,
			Properties: core.TransitionTransform,
		}
	}
	arrow := core.View{
		Style: arrowStyle,
		StyleFunc: func() core.Style {
			var deg float32
			if isOpen() {
				deg = 90
			}
			return core.Style{Transform: core.Transform{Rotate: deg}}
		},
		Children: []core.Node{ui.Icon(icons.ChevronRight, 11, colors.Muted)},
	}

	headerChildren := []core.Node{arrow}
	if sec.icon != nil {
		headerChildren = append(headerChildren, ui.Icon(sec.icon, 13, colors.Muted))
	}
	headerChildren = append(headerChildren, core.Text{
		ContentFunc: func() string { return sec.title(cx) },
		MaxLines:    1,
		StyleFunc: func() core.Style {
			return core.Style{
				FlexGrow:   1,
				MinWidth:   core.Pt(0),
				FontSize:   12.5,
				FontWeight: core.FontWeightSemibold,
				Color:      colors.Text(),
			}
		},
	})

	trigger := base.Button{
		TestID:    "inspector-section-toggle:" + sec.id,
		LabelFunc: func() string { return sec.title(cx) },
		Expanded:  isOpen,
		OnPress:   func(core.PressEvent) { v.toggleSection(sec.id, sec.defaultExpanded) },
		Desktop:   core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style: core.Style{
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			Height:     core.Pt(36),
			Padding:    core.Symmetric(0, 12),
			Gap:        6,
		},
		StyleFunc: func() core.Style {
			return core.Style{
				Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.06)},
				Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.11)},
				FocusVisible: ui.FocusRing(cx, -2),
			}
		},
		Children: headerChildren,
	}

	return core.View{
		TestID: "inspector-section:" + sec.id,
		StyleFunc: func() core.Style {
			return core.Style{
				Borders:     core.Edges{Bottom: 1},
				BorderColor: colors.Border(),
			}
		},
		Children: []core.Node{
			base.Collapsible{
				Open:     isOpen,
				Reveal:   func() bool { return true },
				Children: []core.Node{trigger},
				Content: core.View{
					TestID:   "inspector-section-body:" + sec.id,
					Children: []core.Node{sec.body(cx)},
				},
			},
		},
	}
}

type rawProfileRow struct {
	key    string
	header bool
	group  rawengine.ProfileGroup
	first  bool
	name   string
}

func (v *viewer) rawProfileRows() []rawProfileRow {
	opts := v.rawProfiles(v.current())
	if len(opts) == 0 {
		return nil
	}
	rows := make([]rawProfileRow, 0, len(opts)+4)
	for i, opt := range opts {
		if i == 0 || opt.Group != opts[i-1].Group {
			rows = append(rows, rawProfileRow{
				key:    "hdr:" + strconv.Itoa(int(opt.Group)),
				header: true,
				group:  opt.Group,
				first:  i == 0,
			})
		}
		rows = append(rows, rawProfileRow{
			key:  "opt:" + opt.Name,
			name: opt.Name,
		})
	}
	return rows
}

func rawProfileGroupLabel(cx *core.Scope, g rawengine.ProfileGroup) string {
	switch g {
	case rawengine.ProfileAdobe:
		return locales.InspectorProfileAdobe(cx)
	case rawengine.ProfileCamera:
		return locales.InspectorProfileCamera(cx)
	case rawengine.ProfileCustom:
		return locales.InspectorProfileCustom(cx)
	default:
		return locales.InspectorProfileBuiltin(cx)
	}
}

// adjustmentFieldRow renders one labeled control row inside the Basic
// Adjustment section (e.g. Profile dropdown and future style controls).
func adjustmentFieldRow(cx *core.Scope, testID string, label func() string, control core.Node) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		TestID: testID,
		Style: core.Style{
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			Gap:        8,
		},
		Children: []core.Node{
			core.Text{
				ContentFunc: label,
				MaxLines:    1,
				StyleFunc: func() core.Style {
					return core.Style{
						Width:      core.Pt(60),
						FlexShrink: core.NoShrink,
						FontSize:   12,
						Color:      colors.Muted(),
					}
				},
			},
			core.View{
				Style:    core.Style{FlexGrow: 1, MinWidth: core.Pt(0)},
				Children: []core.Node{control},
			},
		},
	}
}

// basicAdjustmentSectionBody renders the extensible Basic Adjustment module
// inside the right sidebar. On RAW photos it shows the grouped Profile
// dropdown; on non-RAW photos the Profile option is omitted (leaving room for
// future non-RAW adjustments).
func (v *viewer) basicAdjustmentSectionBody(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)

	profileControl := core.Show{
		When: func() bool { return len(v.rawProfiles(v.current())) > 0 },
		Then: func(cx *core.Scope) core.Node {
			cx.Cleanup(func() {
				if v.rawStyleMenuOpen.GetUntracked() {
					v.rawStyleMenuOpen.Set(false)
				}
			})
			return ui.Menu{
				TestID: "basic-profile-dropdown",
				Open:   v.rawStyleMenuOpen.Get,
				OnOpenChange: func(open bool, _ base.Reason) {
					v.rawStyleMenuOpen.Set(open)
					if !open {
						v.cx.Post(func() {
							if ref := core.FocusedRef(v.cx); ref != nil {
								ref.Blur()
							}
						})
					}
				},
				Placement: core.PlaceBottom,
				Align:     core.AlignEnd,
				MaxHeight: 360,
				LabelFunc: func() string { return locales.InspectorProfile(cx) },
				Trigger:   ui.Button{Style: core.Style{Width: core.Pct(100), CornerRadius: sidebarRowRadius(cx)}},
				Face: core.View{
					Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
					Style: core.Style{
						Width:        core.Pct(100),
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Height:       core.Pt(28),
						Padding:      core.Symmetric(0, 9),
						Gap:          6,
						BorderWidth:  1,
						CornerRadius: sidebarRowRadius(cx),
						BorderCurve:  core.BorderCurveContinuous,
					},
					StyleFunc: func() core.Style {
						if v.rawStyleMenuOpen.Get() {
							return core.Style{
								Background:  core.RGBA(0xffffff, 0.14),
								BorderColor: core.RGBA(0xffffff, 0.18),
							}
						}
						return core.Style{
							Background:  core.RGBA(0xffffff, 0.07),
							BorderColor: core.RGBA(0xffffff, 0.12),
							GroupStyle: &core.GroupStyle{
								Hover:  &core.Style{Background: core.RGBA(0xffffff, 0.11)},
								Active: &core.Style{Background: core.RGBA(0xffffff, 0.15)},
							},
						}
					},
					Children: []core.Node{
						core.Text{
							TestID:        "basic-profile-value",
							ContentFunc:   func() string { return validUTF8(v.rawProfileName(v.current())) },
							MaxLines:      1,
							EllipsizeMode: core.EllipsizeTail,
							StyleFunc: func() core.Style {
								return core.Style{
									FlexGrow: 1,
									MinWidth: core.Pt(0),
									FontSize: 12.5,
									Color:    colors.Text(),
								}
							},
						},
						ui.Icon(icons.ChevronDown, 12, colors.Muted),
					},
				},
				Children: []core.Node{
					core.Each(
						v.rawProfileRows,
						func(r rawProfileRow) string { return r.key },
						func(cx *core.Scope, item func() rawProfileRow, _ func() int) core.Node {
							row := item()
							if row.header {
								label := ui.MenuLabel{Text: rawProfileGroupLabel(cx, row.group)}
								if row.first {
									return label
								}
								return core.Group{ui.MenuSeparator{}, label}
							}
							name := row.name
							return ui.MenuItem{
								TestID: "profile:" + name,
								Text:   validUTF8(name),
								Checked: func() bool {
									return strings.EqualFold(v.rawProfileName(v.current()), name)
								},
								OnSelect: func() { v.setRawProfile(name) },
							}
						},
					),
				},
			}
		},
		Else: func(cx *core.Scope) core.Node {
			return core.Text{
				TestID: "basic-profile-status",
				ContentFunc: func() string {
					p := v.current()
					v.rawSync.Get()
					if v.raw != nil && v.raw.Available() && !v.rawFailed[p] {
						return locales.InspectorRawLoading(cx)
					}
					return locales.InspectorRawUnavailable(cx)
				},
				StyleFunc: func() core.Style {
					return core.Style{FontSize: 12, Color: colors.Muted()}
				},
			}
		},
	}

	return core.View{
		TestID: "basic-adjustment-panel",
		Style:  core.Style{Padding: core.Edges{Top: 4, Right: 14, Bottom: 12, Left: 14}, Gap: 8},
		Children: []core.Node{
			core.Show{
				When: func() bool { return rawengine.IsRAW(v.current()) },
				Then: func(cx *core.Scope) core.Node {
					return adjustmentFieldRow(cx, "basic-profile-row", func() string { return locales.InspectorProfile(cx) }, profileControl)
				},
			},
		},
	}
}
