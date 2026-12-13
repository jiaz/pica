package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/clipinfo"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/internal/meta"
	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/locales"
)

// details is what a photo's or a clip's file says about it, read off the
// engine.
type details struct {
	size     int64     // bytes on disk
	modified time.Time // the file's modification time
	meta     meta.Info // a photo's
	clip     clipinfo.Info
}

// infoRow is a line of the info panel: a section's title, or a label and
// its value, whose text takes id as its test ID when it has one.
type infoRow struct {
	title        bool
	label, value string
	id           string
}

// key tells rows apart: a section's title from a label of the same words.
func (r infoRow) key() string {
	if r.title {
		return "#" + r.label
	}
	return r.label
}

// readClipInfo reads what a clip's file says about it; tests stand in for
// AVFoundation with their own.
var readClipInfo = clipinfo.Read

// readDetails reads the current photo's details once the right sidebar shows it.
func (v *viewer) readDetails() {
	if !v.infoShown.Get() {
		return
	}
	p := v.current()
	if p == "" {
		return
	}
	if _, ok := v.details[p]; ok {
		return
	}
	v.details[p] = details{} // being read
	go func() {
		t0 := time.Now()
		var d details
		if st, err := os.Stat(p); err == nil {
			d.size, d.modified = st.Size(), st.ModTime()
		}
		if isClip(p) {
			d.clip, _ = readClipInfo(p)
		} else {
			d.meta, _ = meta.Read(p)
		}
		dur := time.Since(t0)
		v.cx.Post(func() {
			v.details[p] = d
			v.detailsRead.Update(func(n uint64) uint64 { return n + 1 })
			if onDetailsRead != nil {
				onDetailsRead(p, dur)
			}
		})
	}()
}

// infoRows are the current photo's lines of the panel, in the language
// the app shows.
func (v *viewer) infoRows(cx *core.Scope) []infoRow {
	p := v.inspected()
	if p == "" {
		return nil
	}
	v.detailsRead.Get()
	v.changes.Get()
	d := v.details[p]
	m := d.meta
	tr := locales.For(cx)
	lang := i18n.Language(cx)
	rows := []infoRow{
		{title: true, label: tr.InfoFile()},
		{label: tr.InfoName(), value: validUTF8(filepath.Base(p)), id: "info-name"},
	}
	add := func(label, value string) {
		if value = validUTF8(value); value != "" {
			rows = append(rows, infoRow{label: label, value: value})
		}
	}
	add(tr.InfoFolder(), homeAbbreviated(filepath.Dir(p)))
	if d.size > 0 {
		add(tr.InfoSize(), fileSize(d.size))
	}
	if isClip(p) {
		return append(rows, v.clipInfoRows(cx, p, d)...)
	}
	if px, ok := v.sizes[p]; ok {
		w, h := int(px.W), int(px.H)
		dims := tr.InfoPixels(strconv.Itoa(w), strconv.Itoa(h), megapixels(w, h))
		if !v.hasRawFrame(p) {
			if src, _ := v.src.of(p, sourceFull); src.Data != nil {
				// A RAW shown by its camera's preview: the preview's size.
				dims = tr.InfoPreviewPixels(strconv.Itoa(w), strconv.Itoa(h))
			}
		}
		add(tr.InfoDimensions(), dims)
	}
	add(tr.InfoFormat(), strings.ToUpper(strings.TrimPrefix(filepath.Ext(p), ".")))
	if f := v.folder.Get(); f != nil {
		if pair := f.Companion(filepath.Base(p)); pair != "" {
			add(tr.InfoPairedFile(), pair)
		}
	}
	if prof := v.rawProfileName(p); prof != "" {
		add(tr.InfoRawProfile(), prof)
	}
	if lp, src, enabled, loaded := v.rawLensInfo(p); loaded && enabled && src != rawengine.LensSourceNone && lp != "" {
		add(tr.InfoLensCorrection(), lp)
	}
	add(tr.InfoColorProfile(), m.Profile)

	camera := len(rows)
	add(tr.InfoCamera(), m.Camera)
	add(tr.InfoLens(), m.Lens)
	if m.FocalLength > 0 {
		f := tr.InfoMillimeters(trim(m.FocalLength))
		if m.FocalLength35 > 0 && m.FocalLength35 != m.FocalLength {
			f = tr.InfoFocal35(trim(m.FocalLength), trim(m.FocalLength35))
		}
		add(tr.InfoFocalLength(), f)
	}
	if m.Aperture > 0 {
		add(tr.InfoAperture(), "ƒ/"+trim(m.Aperture))
	}
	if m.Exposure != "" {
		add(tr.InfoShutter(), tr.InfoSeconds(m.Exposure))
	}
	if m.ISO > 0 {
		add(tr.InfoISO(), strconv.FormatUint(uint64(m.ISO), 10))
	}
	if m.Bias != "" {
		add(tr.InfoExposureBias(), tr.InfoEV(strings.Replace(m.Bias, "-", "−", 1)))
	}
	switch m.Flash {
	case meta.FlashFired:
		add(tr.InfoFlash(), tr.InfoFlashFired())
	case meta.FlashNotFired:
		add(tr.InfoFlash(), tr.InfoFlashNotFired())
	}
	if len(rows) > camera {
		rows = append(rows[:camera:camera], append([]infoRow{{title: true, label: tr.InfoCameraSection()}}, rows[camera:]...)...)
	}

	if !m.Taken.IsZero() || m.Located {
		rows = append(rows, infoRow{title: true, label: tr.InfoTakenSection()})
	}
	if !m.Taken.IsZero() {
		when := i18n.FormatDate(lang, m.Taken, i18n.DateOptions{Date: i18n.LongStyle, Time: i18n.ShortStyle})
		if m.Zoned {
			when += " " + utcOffset(m.Taken)
		}
		add(tr.InfoTaken(), when)
	}
	if m.Located {
		add(tr.InfoLocation(), meta.Coordinates(m.Lat, m.Lon))
	}
	return rows
}

// clipInfoRows are a clip's lines of the panel after its folder and size:
// its picture's size, its length, its format, and when it was recorded,
// as the clip says with its time zone, else its file's modification time,
// which an import files it by. Nothing only a photo has.
func (v *viewer) clipInfoRows(cx *core.Scope, p string, d details) []infoRow {
	tr := locales.For(cx)
	var rows []infoRow
	add := func(label, value string) {
		if value = validUTF8(value); value != "" {
			rows = append(rows, infoRow{label: label, value: value})
		}
	}
	if c := d.clip; c.Width > 0 && c.Height > 0 {
		add(tr.InfoDimensions(), tr.InfoClipPixels(strconv.Itoa(c.Width), strconv.Itoa(c.Height)))
	}
	if d.clip.Length > 0 {
		add(tr.InfoLength(), clipLength(d.clip.Length))
	}
	add(tr.InfoFormat(), strings.ToUpper(strings.TrimPrefix(filepath.Ext(p), ".")))
	lang := i18n.Language(cx)
	date := i18n.DateOptions{Date: i18n.LongStyle, Time: i18n.ShortStyle}
	switch {
	case !d.clip.Recorded.IsZero():
		rows = append(rows, infoRow{title: true, label: tr.InfoTakenSection()})
		add(tr.InfoTaken(), i18n.FormatDate(lang, d.clip.Recorded, date)+" "+utcOffset(d.clip.Recorded))
	case !d.modified.IsZero():
		rows = append(rows, infoRow{title: true, label: tr.InfoTakenSection()})
		add(tr.InfoTaken(), i18n.FormatDate(lang, d.modified.In(time.Local), date))
	}
	return rows
}

// homeAbbreviated writes a path in the user's home folder from "~", as a
// shell does.
func homeAbbreviated(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return filepath.Join("~", rest)
	}
	return path
}

// fileSize writes a size in bytes as Finder does, in powers of 1000.
func fileSize(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1000*1000:
		return fmt.Sprintf("%.0f KB", float64(n)/1000)
	case n < 1000*1000*1000:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.2f GB", float64(n)/1e9)
}

// megapixels writes a photo's pixel count in millions, to a tenth.
func megapixels(w, h int) string {
	return strconv.FormatFloat(float64(w)*float64(h)/1e6, 'f', 1, 64)
}

// trim writes a number to a tenth, without a trailing ".0".
func trim(f float64) string { return strconv.FormatFloat(float64(int(f*10+0.5))/10, 'f', -1, 64) }

// utcOffset writes a time's offset from UTC: "UTC−08:00".
func utcOffset(t interface{ Zone() (string, int) }) string {
	_, off := t.Zone()
	sign := "+"
	if off < 0 {
		sign, off = "−", -off
	}
	return fmt.Sprintf("UTC%s%02d:%02d", sign, off/3600, off%3600/60)
}

// infoSectionBody is the collapsible Info module inside the right sidebar.
func (v *viewer) infoSectionBody(cx *core.Scope) core.Node {
	return core.View{
		TestID:     "info",
		Selectable: true,
		Style:      core.Style{Padding: core.Edges{Top: 2, Right: 14, Bottom: 12, Left: 14}, Gap: 4},
		Children: []core.Node{
			core.Each(func() []infoRow { return v.infoRows(cx) }, infoRow.key, v.infoLine),
		},
	}
}

// infoLine is one line of the panel.
func (v *viewer) infoLine(cx *core.Scope, row func() infoRow, index func() int) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Show{
		When: func() bool { return row().title },
		Then: func(cx *core.Scope) core.Node {
			heading := core.Text{ContentFunc: func() string { return row().label }, StyleFunc: func() core.Style {
				return core.Style{FontSize: 10.5, FontWeight: core.FontWeightSemibold, LetterSpacing: 0.6,
					Color: colors.Muted()}
			}}
			if index() != 0 {
				return core.View{
					Style:    core.Style{Margin: core.Edges{Top: 12, Bottom: 2}},
					Children: []core.Node{heading},
				}
			}
			copied := func() bool {
				return v.copyNoticeVisible.Get() && v.copyNoticeKind.Get() == copyNoticeFilePath
			}
			copyBtn := ui.Tooltip{
				Placement: core.PlaceLeft,
				TextFunc:  func() string { return shortcutHint(cx, locales.MenuCopyPath(cx), "mod+alt+c") },
				Trigger: base.Button{
					TestID:    "info-copy-path",
					LabelFunc: func() string { return locales.MenuCopyPath(cx) },
					OnPress:   func(core.PressEvent) { v.copyPath() },
					Desktop:   core.DesktopViewProps{WindowDrag: core.WindowDragOff},
					Style: core.Style{
						Width:          core.Pt(22),
						Height:         core.Pt(22),
						CornerRadius:   5,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
					},
					StyleFunc: func() core.Style {
						return core.Style{
							Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.10)},
							Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.18)},
							FocusVisible: ui.FocusRing(cx, -2),
						}
					},
					Children: []core.Node{
						ui.IconOf(func() *core.SVG {
							if copied() {
								return icons.Check()
							}
							return icons.Copy()
						}, 12.5, func() core.Color {
							if copied() {
								return colors.Accent()
							}
							return colors.Muted()
						}),
					},
				},
			}
			return core.View{
				Style: core.Style{
					Direction:      core.Row,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Margin:         core.Edges{Top: 2, Bottom: 2},
				},
				Children: []core.Node{heading, copyBtn},
			}
		},
		Else: func(cx *core.Scope) core.Node {
			// Rows are keyed by their label, so a row's ID stays its own.
			id := core.Untracked(cx, row).id
			if id == "" {
				id = "info-value"
			}
			return core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				core.Text{ContentFunc: func() string { return row().label }, StyleFunc: func() core.Style {
					return core.Style{Width: core.Pt(92), FlexShrink: core.NoShrink, FontSize: 12, Color: colors.Muted()}
				}},
				core.Text{TestID: id, ContentFunc: func() string { return row().value },
					Style: core.Style{FlexShrink: core.Shrink(1), FontSize: 12}},
			}}
		},
	}
}
