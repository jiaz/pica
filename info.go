package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/meta"
	"github.com/jiaz/pica/locales"
)

// infoWidth is the info panel's width in points.
const infoWidth = 280

// details is what a photo's file says about it, read off the engine.
type details struct {
	size int64 // bytes on disk
	meta meta.Info
}

// infoRow is a line of the info panel: a section's title, or a label and
// its value.
type infoRow struct {
	title        bool
	label, value string
}

// key tells rows apart: a section's title from a label of the same words.
func (r infoRow) key() string {
	if r.title {
		return "#" + r.label
	}
	return r.label
}

// toggleInfo shows or hides the info panel, which stays as the user left
// it the next time the app opens.
func (v *viewer) toggleInfo() {
	_ = v.infoShown.Set(!v.infoShown.Get())
}

// readDetails reads the current photo's details once the panel shows it.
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
		var d details
		if st, err := os.Stat(p); err == nil {
			d.size = st.Size()
		}
		d.meta, _ = meta.Read(p)
		v.cx.Post(func() {
			v.details[p] = d
			v.detailsRead.Update(func(n uint64) uint64 { return n + 1 })
		})
	}()
}

// infoRows are the current photo's lines of the panel, in the language
// the app shows.
func (v *viewer) infoRows(cx *core.Scope) []infoRow {
	p := v.current()
	if p == "" {
		return nil
	}
	v.detailsRead.Get()
	v.changes.Get()
	d := v.details[p]
	m := d.meta
	tr := locales.For(cx)
	lang := i18n.Language(cx)
	rows := []infoRow{{title: true, label: tr.InfoFile()}}
	add := func(label, value string) {
		if value = validUTF8(value); value != "" {
			rows = append(rows, infoRow{label: label, value: value})
		}
	}
	add(tr.InfoFolder(), homeAbbreviated(filepath.Dir(p)))
	if d.size > 0 {
		add(tr.InfoSize(), fileSize(d.size))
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

// info is the panel beside the photo.
func (v *viewer) info(cx *core.Scope) core.Node {
	return core.View{
		TestID: "info",
		StyleFunc: func() core.Style {
			c := ui.ColorsOf(cx)
			return core.Style{Width: core.Pt(infoWidth), FlexShrink: core.NoShrink, Background: c.Surface(),
				Borders: core.Edges{Left: 1}, BorderColor: c.Border()}
		},
		Selectable: true,
		Children: []core.Node{core.Scroll{
			Style: core.Style{FlexGrow: 1},
			Children: []core.Node{core.View{
				StyleFunc: func() core.Style {
					top := core.Points(16)
					if !v.usesWindowsTitleBar(cx) {
						if tb := desktop.TitleBar(cx); tb.Right > 0 && tb.Top > 0 {
							top = tb.Top + 10
						}
					}
					return core.Style{Padding: core.Edges{Top: top, Right: 16, Bottom: 16, Left: 16}, Gap: 4}
				},
				Children: []core.Node{
					core.Text{TestID: "info-name", ContentFunc: func() string { return validUTF8(filepath.Base(v.current())) },
						Style: core.Style{FontSize: 15, FontWeight: core.FontWeightSemibold, Margin: core.Edges{Bottom: 4}}},
					core.Each(func() []infoRow { return v.infoRows(cx) }, infoRow.key, v.infoLine),
				},
			}},
		}},
	}
}

// infoLine is one line of the panel.
func (v *viewer) infoLine(cx *core.Scope, row func() infoRow, _ func() int) core.Node {
	return core.Show{
		When: func() bool { return row().title },
		Then: func(cx *core.Scope) core.Node {
			return core.Text{ContentFunc: func() string { return row().label }, StyleFunc: func() core.Style {
				return core.Style{FontSize: 11, FontWeight: core.FontWeightSemibold, Color: ui.ColorsOf(cx).Muted(),
					Margin: core.Edges{Top: 14, Bottom: 2}}
			}}
		},
		Else: func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				core.Text{ContentFunc: func() string { return row().label }, StyleFunc: func() core.Style {
					return core.Style{Width: core.Pt(96), FlexShrink: core.NoShrink, Color: ui.ColorsOf(cx).Muted()}
				}},
				core.Text{TestID: "info-value", ContentFunc: func() string { return row().value }, Style: core.Style{FlexShrink: core.Shrink(1)}},
			}}
		},
	}
}
