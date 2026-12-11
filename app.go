// Command pica is a small, fast photo viewer.
package main

import (
	"os"
	"runtime"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"

	"github.com/jiaz/pica/locales"
)

// launchPath is the photo or folder named on the command line, which
// macOS leaves to the app; NSGo delivers Windows' and Linux's to
// OnOpenFiles.
var launchPath string

// encodedImageCacheLimit raises NSGo's encoded image cache above its 32 MiB
// default so stepping back through or zooming into 10–20 MB camera photos on
// a NAS hits memory instead of re-reading over the network.
const encodedImageCacheLimit int64 = 128 << 20

// Root is the app's window: the viewer, its keys and its menus. It is
// always dark, as photos look best on a dark surround.
func Root(cx *core.Scope) core.Node {
	mark("root")
	cx.SetAppearance(core.AppearanceDark)
	cx.SetImageCacheLimit(encodedImageCacheLimit)
	if desktop.IsAvailable(cx) {
		switch {
		case simulatingWindows(cx):
			desktop.SetTitleBar(cx, desktop.TitleBarHidden, windowsTitleBarHeight)
			desktop.SetWindowControls(cx, desktop.WindowControls{Hidden: true})
		case simulatingLinux(cx):
			desktop.SetTitleBar(cx, desktop.TitleBarHidden, linuxHeaderBarHeight)
			desktop.SetWindowControls(cx, desktop.WindowControls{Hidden: true})
		case effectiveOS(cx) == core.OSWindows:
			desktop.SetTitleBar(cx, desktop.TitleBarHidden, windowsTitleBarHeight)
			desktop.SetWindowControls(cx, desktop.WindowControls{Style: desktop.WindowControlsSystem})
		case effectiveOS(cx) == core.OSLinux:
			desktop.SetTitleBar(cx, desktop.TitleBarHidden, linuxHeaderBarHeight)
		default:
			desktop.SetTitleBar(cx, desktop.TitleBarHidden, titleBarHeight)
		}
		desktop.SetWindowMaterial(cx, desktop.WindowMaterialSidebar)
	}
	v := newViewer(cx)
	cx.OnOpenFiles(func(paths []string) {
		mark("files")
		if len(paths) > 0 {
			v.open(paths[0])
		}
	})
	if launchPath != "" {
		v.open(launchPath)
	} else if v.opening == 0 {
		v.openStartup()
	}
	keepFrame(cx)
	v.bindKeys()
	v.bindZoomKeys()
	v.bindActionKeys()
	cx.Effect(func() { desktop.SetApplicationMenu(cx, v.menu(locales.For(cx))) })
	cx.Effect(func() { cx.SetTitle(v.title()) })
	return v.view()
}

// firstPath returns the first argument that names a file or folder, past
// the flags the system or NSGo add.
func firstPath(args []string) string {
	for _, a := range args {
		if a == "" || a[0] == '-' {
			continue
		}
		if _, err := os.Stat(a); err == nil {
			return a
		}
	}
	return ""
}

func main() {
	mark("main")
	if runtime.GOOS == "darwin" {
		launchPath = firstPath(os.Args[1:])
	}
	opts := []nsgo.Option{
		nsgo.WindowSize(1200, 800),
		nsgo.WindowMaterial(desktop.WindowMaterialSidebar),
		// The sidebars' Liquid Glass and the title bar go flat while the
		// window is in the back, as other Mac apps' do.
		nsgo.WindowNativeInactiveAppearance(),
	}
	windowFile = windowFilePath()
	if f, ok := loadFrame(windowFile); ok {
		opts = append(opts, nsgo.WindowFrame(f))
	}
	nsgo.Run(Root, opts...)
}
