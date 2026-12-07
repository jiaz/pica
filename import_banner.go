package main

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/importer"
	"github.com/jiaz/pica/locales"
)

// importBanner is what keeps an import from starting, said at the top of
// the To section: a destination on a volume that isn't mounted, or less
// room on a volume than what is ticked needs there. The zero value is
// none.
type importBanner struct {
	gone   string // the name of a destination's volume that isn't mounted
	volume string // the volume with too little room, "" when none
	needed int64  // what is ticked needs on it
	free   int64  // the room left on it
}

// startBanner follows what keeps an import from starting, and makes the
// plan again when a destination's volume comes back.
func (w *importWindow) startBanner() {
	w.banner = core.NewMemo(w.cx, w.bannerNow)
	gone := ""
	w.cx.Effect(func() {
		now := w.banner.Get().gone
		core.Untracked(w.cx, func() struct{} {
			if gone != "" && now == "" && !w.running() {
				w.plan()
			}
			gone = now
			return struct{}{}
		})
	})
}

// bannerNow is the banner the choices and the volumes call for, tracked.
func (w *importWindow) bannerNow() importBanner {
	if !w.v.volumesListed.Get() {
		return importBanner{}
	}
	dest := w.importDests()
	vols := w.v.volumes.Get()
	for _, root := range []string{dest.Photos, dest.Videos} {
		if name, gone := importDestGone(root, vols); gone {
			return importBanner{gone: name}
		}
	}
	if dest.Photos == "" {
		return importBanner{}
	}
	videos := dest.Videos
	if videos == "" {
		videos = dest.Photos
	}
	set := w.set.Get()
	photosOn, _ := importVolumeOf(dest.Photos, vols)
	videosOn, _ := importVolumeOf(videos, vols)
	needed := map[string]int64{}
	needed[photosOn] += importer.RequiredBytesFor(set, importer.KindPhoto)
	needed[videosOn] += importer.RequiredBytesFor(set, importer.KindVideo)
	for _, f := range w.free.Get() {
		if n := needed[f.mount]; n > f.bytes {
			return importBanner{volume: f.volume, needed: n, free: f.bytes}
		}
	}
	return importBanner{}
}

// importDestGone reports whether root is on a volume under /Volumes that
// isn't mounted, a share or a disk that went away, and that volume's name.
func importDestGone(root string, vols []cardwatch.Volume) (string, bool) {
	if root == "" {
		return "", false
	}
	rest, ok := strings.CutPrefix(filepath.Clean(root), "/Volumes/")
	if !ok {
		return "", false
	}
	name, _, _ := strings.Cut(rest, "/")
	mount := filepath.Join("/Volumes", name)
	if name == "" || name == startupDiskName() || slices.ContainsFunc(vols, func(vol cardwatch.Volume) bool { return vol.Path == mount }) {
		return "", false
	}
	return validUTF8(name), true
}

// bannerView is the banner at the top of the To section, while one
// stands: what is wrong, in strong text, and what to do about it.
func (w *importWindow) bannerView(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	title := func() string {
		b := w.banner.Get()
		if b.gone != "" {
			return locales.ImportDestGone(cx, b.gone)
		}
		return locales.ImportNoRoom(cx, importSize(b.needed), importSize(b.free))
	}
	hint := func() string {
		if w.banner.Get().gone != "" {
			return locales.ImportDestGoneHint(cx)
		}
		return locales.ImportNoRoomHint(cx)
	}
	return core.Show{
		When: func() bool { return w.banner.Get() != importBanner{} },
		Then: func(cx *core.Scope) core.Node {
			return core.View{
				TestID: "import-banner",
				Role:   core.RoleAlert,
				StyleFunc: func() core.Style {
					return core.Style{
						Direction:    core.Row,
						AlignItems:   core.AlignStart,
						Gap:          10,
						Padding:      core.Edges{Top: 10, Right: 12, Bottom: 10, Left: 12},
						Margin:       core.Edges{Bottom: 8},
						CornerRadius: 10,
						BorderCurve:  core.BorderCurveContinuous,
						Background:   ui.Alpha(colors.Warn(), 0.1),
						BorderWidth:  1,
						BorderColor:  ui.Alpha(colors.Warn(), 0.28),
					}
				},
				Children: []core.Node{
					core.View{
						StyleFunc: func() core.Style {
							return core.Style{Width: core.Pt(20), Height: core.Pt(20), CornerRadius: 10, Background: colors.Warn(),
								AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.Shrink(0)}
						},
						Children: []core.Node{core.Text{Content: "!", Style: core.Style{FontSize: 12, FontWeight: core.FontWeightBold, Color: core.RGBA(0x111111, 1)}}},
					},
					core.View{
						Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 2},
						Children: []core.Node{
							core.Text{
								TestID:      "import-banner-title",
								ContentFunc: title,
								Style:       core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold},
								StyleFunc:   func() core.Style { return core.Style{Color: colors.Text()} },
							},
							core.Text{
								TestID:      "import-banner-hint",
								ContentFunc: hint,
								Style:       core.Style{FontSize: 11.5},
								StyleFunc:   func() core.Style { return core.Style{Color: colors.Muted()} },
							},
						},
					},
				},
			}
		},
	}
}
