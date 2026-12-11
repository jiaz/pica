package icons

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestAllIconsParseAndMeasure(t *testing.T) {
	all := []struct {
		name string
		fn   func() *core.SVG
	}{
		{"ArrowUp", ArrowUp},
		{"Check", Check},
		{"ChevronDown", ChevronDown},
		{"ChevronFirst", ChevronFirst},
		{"ChevronLast", ChevronLast},
		{"ChevronLeft", ChevronLeft},
		{"ChevronRight", ChevronRight},
		{"Copy", Copy},
		{"Desktop", Desktop},
		{"Download", Download},
		{"Eject", Eject},
		{"Ellipsis", Ellipsis},
		{"ExternalLink", ExternalLink},
		{"Film", Film},
		{"Pause", Pause},
		{"Volume", Volume},
		{"VolumeOff", VolumeOff},
		{"Folder", Folder},
		{"FolderDown", FolderDown},
		{"FolderOpen", FolderOpen},
		{"FolderTree", FolderTree},
		{"FolderUp", FolderUp},
		{"Folders", Folders},
		{"GalleryThumbnails", GalleryThumbnails},
		{"Histogram", Histogram},
		{"Image", Image},
		{"ImageOff", ImageOff},
		{"Info", Info},
		{"InfoFill", InfoFill},
		{"Layers", Layers},
		{"LayoutGrid", LayoutGrid},
		{"Maximize2", Maximize2},
		{"Menu", Menu},
		{"Minimize2", Minimize2},
		{"Minus", Minus},
		{"Palette", Palette},
		{"PanelLeft", PanelLeft},
		{"PanelLeftFill", PanelLeftFill},
		{"PanelRight", PanelRight},
		{"PanelRightFill", PanelRightFill},
		{"Pin", Pin},
		{"Play", Play},
		{"Plus", Plus},
		{"RotateCcw", RotateCcw},
		{"RotateCw", RotateCw},
		{"SDCard", SDCard},
		{"ScrollText", ScrollText},
		{"Server", Server},
		{"Settings", Settings},
		{"Trash", Trash},
		{"X", X},
	}
	for _, tc := range all {
		svg := tc.fn()
		if svg == nil {
			t.Fatalf("%s: returned nil SVG", tc.name)
		}
		w, h := svg.Size()
		if w <= 0 || h <= 0 {
			t.Errorf("%s: invalid size %gx%g", tc.name, w, h)
		}
		if got := tc.fn(); got != svg {
			t.Errorf("%s: expected cached *core.SVG pointer", tc.name)
		}
	}
}
