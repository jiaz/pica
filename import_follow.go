package main

import (
	"context"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/locales"
)

// The main window during an import, with the Import window open or not:
// the card's row in Devices counts the import and brings the window back,
// the card isn't ejected while the import reads it, a pill on the stage
// says how the import ended when the window is closed, and quitting asks
// first.

// importFollow is what the main window shows of the import running.
type importFollow struct {
	running bool
	card    string // the mount point of the card it reads; "" for a folder
	source  string // the name of the card or folder it reads
	copied  int    // items copied whole
	done    int    // items copied whole or failed
	total   int    // items in it
}

// importEnd is how an import ended while the Import window was closed, as
// the stage pill says it.
type importEnd struct {
	outcome importOutcome
	source  string // the name of the card or folder it read
}

// importRowTrailing is the room a card's row keeps on its right for the
// import's count and ring while one reads the card.
const importRowTrailing core.Points = 84

// initImportFollow arms the quit question and, at the end, stopping an
// import that runs.
func (v *viewer) initImportFollow() {
	v.importing = core.NewSignal(v.cx, importFollow{})
	desktop.OnQuitRequest(v.cx, v.askBeforeQuitting)
	// Quitting without asking (the session ending) stops the import and
	// waits, as long as quitting allows, for it to remove the file it was
	// on.
	v.cx.OnQuit(func(ctx context.Context) {
		w := v.imp
		if w == nil || !w.running() || w.runDone == nil {
			return
		}
		w.stopRun()
		select {
		case <-w.runDone:
		case <-ctx.Done():
		}
	})
}

// importingFrom reports, tracked, whether the import running reads the
// card mounted at path.
func (v *viewer) importingFrom(path string) bool {
	f := v.importing.Get()
	return f.running && f.card != "" && f.card == path
}

// followRun tells the main window about the import w runs: where it is,
// or, with running false, that it ended.
func (v *viewer) followRun(w *importWindow) {
	if !w.running() {
		v.importing.Set(importFollow{})
		return
	}
	f := importFollow{
		running: true,
		card:    w.runCard.Path,
		source:  w.sourceName(w.source.GetUntracked()),
		total:   len(w.runItems),
	}
	for _, it := range w.runItems {
		switch {
		case it.failed > 0 && it.done+it.failed == it.files:
			f.done++
		case it.done == it.files:
			f.copied++
			f.done++
		}
	}
	v.importing.Set(f)
}

// importEnded takes an import's end: the main window stops following it,
// a quit waiting for it goes ahead, and with the Import window closed the
// stage pill says how it ended.
func (v *viewer) importEnded(w *importWindow) {
	v.importing.Set(importFollow{})
	if quit := v.quitAfterImport; quit != nil {
		v.quitAfterImport = nil
		quit(true)
		return
	}
	if v.importOpen() {
		return
	}
	v.showCardPill(cardPillState{end: &importEnd{
		outcome: w.outcome.GetUntracked(),
		source:  w.sourceName(w.source.GetUntracked()),
	}})
}

// askBeforeQuitting asks, while an import runs, whether to stop it and
// quit or keep importing. Stopping waits for the import to remove the file
// it was on; quitting without asking is left to OnQuit.
func (v *viewer) askBeforeQuitting(q *desktop.QuitRequest) {
	w := v.imp
	if q.Forced() || w == nil || !w.running() {
		return
	}
	done := q.Defer()
	f := v.importing.GetUntracked()
	copied := i18n.FormatInteger(i18n.Language(v.cx), float64(f.copied))
	msg := locales.ImportQuitCard(v.cx, copied, f.total)
	if f.card == "" {
		msg = locales.ImportQuitFolder(v.cx, copied, f.total, validUTF8(f.source))
	}
	v.cx.ShowAlert(core.AlertConfig{
		Title:   locales.ImportQuitTitle(v.cx),
		Message: msg,
		Actions: []core.AlertAction{
			{Label: locales.ImportKeepImporting(v.cx)},
			{Label: locales.ImportStopAndQuit(v.cx)},
		},
		Cancelable: true,
	}, func(i int) {
		if i != 1 {
			done(false)
			return
		}
		if v.imp != w || !w.running() {
			done(true)
			return
		}
		v.quitAfterImport = done
		w.pressStop()
	})
}

// importRowProgress is a card's row's trailing box while an import reads
// the card: how many of its items are done, and a ring filling as they
// are.
func (v *viewer) importRowProgress(cx *core.Scope, vol cardwatch.Volume) core.Node {
	colors := ui.ColorsOf(cx)
	lang := i18n.Language(cx)
	count := func(n int) string { return i18n.FormatInteger(lang, float64(n)) }
	return core.View{
		TestID: "sidebar-import-progress:" + validUTF8(vol.Name),
		Role:   core.RoleProgressBar,
		LabelFunc: func() string {
			f := v.importing.Get()
			return locales.ImportRowLabel(cx, count(f.done), count(f.total))
		},
		Style: core.Style{
			Height:     core.Pt(22),
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			Gap:        6,
			Padding:    core.Edges{Right: 4},
		},
		Children: []core.Node{
			core.Text{
				TestID: "sidebar-import-count:" + validUTF8(vol.Name),
				ContentFunc: func() string {
					f := v.importing.Get()
					return locales.ImportRowCount(cx, count(f.done), count(f.total))
				},
				MaxLines: 1,
				StyleFunc: func() core.Style {
					return core.Style{FontSize: 11, FontVariant: core.FontTabularNums, Color: colors.Muted()}
				},
			},
			ui.ProgressRing{
				Size:      14,
				LineWidth: 2.5,
				Value: func() float32 {
					f := v.importing.Get()
					if f.total == 0 {
						return 0
					}
					return 100 * float32(f.done) / float32(f.total)
				},
			},
		},
	}
}

// importPill is the stage pill's content when an import ended with the
// Import window closed: how it ended, in a line, and Show, which opens
// what the Import window's Show opens (Show Videos and Show Photos when
// they went to folders of their own); or, when it didn't run through,
// Open Import, which brings back the window and its result.
func (v *viewer) importPill(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	end := func() importEnd {
		if e := v.cardPill.Get().end; e != nil {
			return *e
		}
		return importEnd{}
	}
	whole := func() bool { o := end().outcome; return o.err == nil && o.failed == 0 && len(o.shows()) > 0 }
	text := func() string {
		e := end()
		if whole() {
			return locales.ImportPillImported(cx, importCounts(cx, e.outcome.photos, e.outcome.videos))
		}
		var b strings.Builder
		for _, sp := range importResultSpans(cx, colors, e.outcome, e.source) {
			b.WriteString(sp.Content)
		}
		return b.String()
	}
	return core.View{
		TestID:       "import-pill",
		LabelFunc:    text,
		OnMouseEnter: func(core.MouseEvent) { v.setCardPillHover(true) },
		OnMouseLeave: func(core.MouseEvent) { v.setCardPillHover(false) },
		Desktop:      core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		StyleFunc: func() core.Style {
			s := glassPillStyle(cx)
			s.Height = core.Pt(38)
			s.Padding = core.Edges{Left: 10, Right: 8}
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
			core.View{
				TestID: "import-pill-mark",
				StyleFunc: func() core.Style {
					bg := colors.Up()
					if !whole() {
						bg = colors.Warn()
					}
					return core.Style{Width: core.Pt(18), Height: core.Pt(18), CornerRadius: 9, Background: bg,
						AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink}
				},
				Children: []core.Node{core.Show{
					When: whole,
					Then: func(*core.Scope) core.Node {
						return core.Icon{SVG: icons.Check(), Style: core.Style{Width: core.Pt(12), Height: core.Pt(12), Color: core.RGBA(0xffffff, 1)}}
					},
					Else: func(*core.Scope) core.Node {
						return core.Text{Content: "!", Style: core.Style{FontSize: 12, FontWeight: core.FontWeightBold, Color: core.RGBA(0xffffff, 1)}}
					},
				}},
			},
			core.Text{
				TestID:        "import-pill-text",
				ContentFunc:   text,
				MaxLines:      1,
				EllipsizeMode: core.EllipsizeTail,
				StyleFunc: func() core.Style {
					return core.Style{MaxWidth: core.Pt(420), FontSize: 13, FontVariant: core.FontTabularNums, Color: colors.Text()}
				},
			},
			core.Show{
				When: whole,
				Then: func(cx *core.Scope) core.Node {
					// Show, or Show Videos and Show Photos when they went
					// to folders of their own.
					return core.Dynamic(func(cx *core.Scope) core.Node {
						shows := end().outcome.shows()
						if len(shows) == 1 {
							s := shows[0]
							return importPillLink(cx, "import-pill-show",
								func() string { return locales.ImportPillShow(cx) },
								func() string { return importPillShowLabel(cx, s.what) },
								func() { v.showImported(s.dir) })
						}
						nodes := make(core.Group, 0, len(shows))
						for _, s := range shows {
							nodes = append(nodes, importPillLink(cx, importShowID("import-pill-show", s.what),
								func() string { return importShowText(cx, s.what) },
								func() string { return importPillShowLabel(cx, s.what) },
								func() { v.showImported(s.dir) }))
						}
						return nodes
					})
				},
				Else: func(cx *core.Scope) core.Node {
					return importPillLink(cx, "import-pill-open",
						func() string { return locales.ImportPillOpen(cx) },
						func() string { return locales.ImportPillOpenLabel(cx) },
						func() {
							v.dismissCardPill()
							v.openImport("")
						})
				},
			},
			base.Button{
				TestID:    "import-pill-dismiss",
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
				Children: []core.Node{iconView(icons.X, 11, colors.Muted)},
			},
		},
	}
}

// importPillLink is a pill's action drawn as a link: the accent's text,
// taking neither focus nor keys.
func importPillLink(cx *core.Scope, id string, text, label func() string, press func()) core.Node {
	colors := ui.ColorsOf(cx)
	return base.Button{
		TestID:    id,
		LabelFunc: label,
		NoFocus:   true,
		Desktop:   core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		OnPress:   func(core.PressEvent) { press() },
		Style: core.Style{
			Height:         core.Pt(26),
			Padding:        core.Symmetric(0, 6),
			CornerRadius:   13,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
		},
		StyleFunc: func() core.Style {
			return core.Style{
				Hover:  &core.Style{Background: ui.Alpha(colors.Text(), 0.10)},
				Active: &core.Style{Background: ui.Alpha(colors.Text(), 0.18)},
			}
		},
		Children: []core.Node{core.Text{
			ContentFunc: text,
			MaxLines:    1,
			StyleFunc: func() core.Style {
				return core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold, Color: colors.Accent()}
			},
		}},
	}
}

// importPillShowLabel is what the pill's Show that opens what says to
// accessibility.
func importPillShowLabel(cx *core.Scope, what importShowWhat) string {
	switch what {
	case showVideos:
		return locales.ImportPillShowVideosLabel(cx)
	case showBoth:
		return locales.ImportPillShowBothLabel(cx)
	}
	return locales.ImportPillShowLabel(cx)
}

// showImported does what the Import window's Show does: it opens dir,
// the folder of the newest day the import copied to, in the grid, and
// lets the import's result go, as closing the window would.
func (v *viewer) showImported(dir string) {
	v.dismissCardPill()
	if dir == "" {
		return
	}
	v.openDirInGrid(dir)
	if w := v.imp; w != nil && w.win == nil && !v.importModal.GetUntracked() && !w.running() {
		w.cx.Dispose()
	}
}
