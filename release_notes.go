package main

import (
	_ "embed"
	"sync"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/changelog"
	"github.com/jiaz/pica/locales"
)

const changelogWebBaseURL = "https://pica.flintwright.com/changelog/"

//go:embed CHANGELOG.md
var embeddedChangelog string

var (
	changelogOnce     sync.Once
	publishedReleases []changelog.Release
	allNotesMarkdown  string
)

func loadChangelog() ([]changelog.Release, string) {
	changelogOnce.Do(func() {
		parsed, err := changelog.Parse(embeddedChangelog)
		if err != nil {
			allNotesMarkdown = embeddedChangelog
			return
		}
		publishedReleases = changelog.Published(parsed)
		allNotesMarkdown = changelog.RenderViewerMarkdown(publishedReleases)
	})
	return publishedReleases, allNotesMarkdown
}

func currentAppVersion(releases []changelog.Release) string {
	if v := changelog.NormalizeVersion(core.App().Version); v != "" {
		return v
	}
	if len(releases) > 0 {
		return releases[0].Version
	}
	return ""
}

// openReleaseNotes opens the standalone Release Notes window (or focuses it if
// already open). On platforms where desktop.OpenWindow is unavailable, it falls
// back to an in-window modal dialog.
func (v *viewer) openReleaseNotes() {
	v.closeMenus()
	w := desktop.OpenWindow(v.cx, desktop.WindowOptions{
		Key:    "release-notes",
		Title:  locales.ReleaseNotesTitle(v.cx),
		Width:  600,
		Height: 680,
		Parent: desktop.CurrentWindow(v.cx),
		Constraints: desktop.WindowConstraints{
			MinWidth:  440,
			MinHeight: 380,
		},
	}, v.releaseNotesWindow)
	if w == nil {
		v.releaseNotesModal.Set(true)
	}
}

// releaseNotesWindow is the root view of the standalone Release Notes window.
func (v *viewer) releaseNotesWindow(cx *core.Scope) core.Node {
	cx.SetAppearance(core.AppearanceDark)
	cx.OnKey("escape", func() { desktop.CloseWindow(cx) })
	cx.OnKey("mod+w", func() { desktop.CloseWindow(cx) })
	return core.View{
		TestID: "release-notes-window",
		StyleFunc: func() core.Style {
			return core.Style{
				FlexGrow:   1,
				FlexShrink: 1,
				Background: ui.ColorsOf(cx).Background(),
			}
		},
		Children: []core.Node{v.releaseNotesContent(cx, true)},
	}
}

// releaseNotesDialog is the in-window modal fallback when the platform doesn't
// support secondary desktop windows.
func (v *viewer) releaseNotesDialog(cx *core.Scope) core.Node {
	return ui.Dialog{
		TestID:       "release-notes-dialog",
		Open:         v.releaseNotesModal.Get,
		OnOpenChange: func(open bool, _ base.Reason) { v.releaseNotesModal.Set(open) },
		TitleFunc:    func() string { return locales.ReleaseNotesTitle(cx) },
		Style:        core.Style{Width: core.Pt(560), Height: core.Pt(540)},
		Children:     []core.Node{v.releaseNotesContent(cx, false)},
		Footer: []core.Node{
			ui.Button{
				TextFunc: func() string { return locales.ReleaseNotesClose(cx) },
				OnPress:  func() { v.releaseNotesModal.Set(false) },
			},
		},
	}
}

func (v *viewer) releaseNotesContent(cx *core.Scope, showHeader bool) core.Node {
	colors := ui.ColorsOf(cx)
	releases, allMD := loadChangelog()
	selected := core.NewSignal(cx, "") // "" means all releases

	selectedRelease := func() (changelog.Release, bool) {
		slug := selected.Get()
		if slug == "" {
			return changelog.Release{}, false
		}
		return changelog.Find(releases, slug)
	}

	markdownForSelection := func() string {
		if rel, ok := selectedRelease(); ok {
			return changelog.RenderViewerMarkdown([]changelog.Release{rel})
		}
		return allMD
	}

	webURL := func() string {
		if rel, ok := selectedRelease(); ok {
			return changelogWebBaseURL + rel.Slug() + "/"
		}
		return changelogWebBaseURL
	}

	versionChip := func(testID, value string, label func() string) core.Node {
		active := func() bool { return selected.Get() == value }
		return base.Button{
			TestID:    testID,
			LabelFunc: label,
			Selected:  active,
			OnPress:   func(core.PressEvent) { selected.Set(value) },
			Style: core.Style{
				Height:         core.Pt(26),
				Padding:        core.Symmetric(0, 10),
				CornerRadius:   6,
				BorderCurve:    core.BorderCurveContinuous,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				FlexShrink:     0,
			},
			StyleFunc: func() core.Style {
				if active() {
					return core.Style{
						Background:   colors.AccentFill(),
						FocusVisible: ui.FocusRing(cx, -2),
					}
				}
				return core.Style{
					Background:   ui.Alpha(colors.Text(), 0.06),
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.12)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.18)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: label,
					MaxLines:    1,
					StyleFunc: func() core.Style {
						col := colors.Muted()
						weight := core.FontWeightNormal
						if active() {
							col = colors.OnAccent()
							weight = core.FontWeightMedium
						}
						return core.Style{
							FontSize:    12,
							FontWeight:  weight,
							FontVariant: core.FontTabularNums,
							Color:       col,
						}
					},
				},
			},
		}
	}

	chips := make([]core.Node, 0, len(releases)+1)
	chips = append(chips, versionChip("release-notes-filter-all", "", func() string {
		return locales.ReleaseNotesAll(cx)
	}))
	for _, r := range releases {
		slug := r.Slug()
		chips = append(chips, versionChip("release-notes-filter-"+slug, slug, func() string {
			return slug
		}))
	}

	ver := currentAppVersion(releases)
	var headerNode core.Node
	if showHeader {
		headerNode = core.View{
			StyleFunc: func() core.Style {
				return core.Style{
					Direction:      core.Row,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Padding:        core.Edges{Top: 18, Right: 22, Bottom: 12, Left: 22},
					Gap:            12,
				}
			},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 2},
					Children: []core.Node{
						core.Text{
							ContentFunc: func() string { return locales.ReleaseNotesTitle(cx) },
							StyleFunc: func() core.Style {
								return core.Style{
									FontSize:   18,
									FontWeight: core.FontWeightSemibold,
									Color:      colors.Text(),
								}
							},
						},
						core.Show{
							When: func() bool { return ver != "" },
							Then: func(cx *core.Scope) core.Node {
								return core.Text{
									TestID:      "release-notes-version",
									ContentFunc: func() string { return locales.ReleaseNotesVersion(cx, ver) },
									StyleFunc: func() core.Style {
										return core.Style{
											FontSize:    12,
											FontVariant: core.FontTabularNums,
											Color:       colors.Muted(),
										}
									},
								}
							},
						},
					},
				},
				ui.Button{
					TestID:   "release-notes-web",
					TextFunc: func() string { return locales.ReleaseNotesOpenWeb(cx) },
					Icon:     lucide.ExternalLink,
					Variant:  ui.ButtonSecondary,
					Size:     ui.SizeSmall,
					OnPress:  func() { cx.OpenURL(webURL(), nil) },
				},
			},
		}
	}

	padX := core.Points(22)
	if !showHeader {
		padX = 0
	}

	filterBar := core.View{
		StyleFunc: func() core.Style {
			return core.Style{
				Padding:      core.Edges{Top: 0, Right: padX, Bottom: 12, Left: padX},
				Borders:      core.Edges{Bottom: 1},
				BorderColors: core.EdgeColors{Bottom: colors.Line()},
			}
		},
		Children: []core.Node{
			core.Scroll{
				Horizontal: true,
				Style:      core.Style{FlexShrink: 0},
				Children: []core.Node{
					core.View{
						TestID:   "release-notes-filters",
						Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: chips,
					},
				},
			},
		},
	}

	bodyScroll := core.Scroll{
		Style: core.Style{FlexGrow: 1, FlexShrink: 1},
		Children: []core.Node{
			core.View{
				Style: core.Style{Padding: core.Edges{Top: 18, Right: padX, Bottom: 24, Left: padX}},
				Children: []core.Node{
					ui.TextView{
						TestID:       "release-notes-body",
						MarkdownFunc: markdownForSelection,
						Selectable:   true,
						OpenLinks:    true,
						Styles: textview.Styles{
							textview.PartRoot: {Gap: 10},
							textview.PartHeading2: {
								FontSize:   16,
								LineHeight: 22,
								FontWeight: core.FontWeightSemibold,
								Margin:     core.Edges{Top: 4},
							},
							textview.PartHeading3: {
								FontSize:   13,
								LineHeight: 18,
								FontWeight: core.FontWeightSemibold,
								Margin:     core.Edges{Top: 6},
							},
						},
					},
				},
			},
		},
	}

	children := make([]core.Node, 0, 3)
	if headerNode != nil {
		children = append(children, headerNode)
	}
	children = append(children, filterBar, bodyScroll)
	return core.View{
		Style:    core.Style{FlexGrow: 1, FlexShrink: 1},
		Children: children,
	}
}
