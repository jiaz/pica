//go:build darwin

package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// The selected nav segment shows no hover style, so the window stops hearing the pointer over it; a segment
// pressed and then left for the other one goes back to its plain look, not to the hover it had when pressed.
func TestNavSegmentDropsHoverOnceLeftOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("hover follows the real window's pointer: -target macos")
	}
	_, firstPhoto := buildPreviewAlbum(t)
	launchPath = firstPhoto
	defer func() { launchPath = "" }()
	app := nsgotest.Start(t, Root, nsgotest.Size(1060, 680))
	app.WaitUntil(5*time.Second, func() bool {
		vs := app.Query("id:photo:temple.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})
	app.Hover("id:stage")
	plain := app.Find("id:nav-mode-grid").Style.Background

	app.Press("id:nav-mode-grid")
	app.WaitUntil(2*time.Second, func() bool { return app.Find("id:nav-mode-grid").Style.Background != plain })
	app.Press("id:nav-mode-photo")
	app.Hover("id:stage")
	app.WaitUntil(2*time.Second, func() bool { return app.Find("id:nav-mode-grid").Style.Background == plain })
}

// The HUD comes back in a real window when the pointer returns to the
// photo from the sidebar, after a folder picked there and the HUD idled out.
func TestHUDWakesWhenThePointerComesBackFromTheSidebarOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("hover follows the real window's pointer: -target macos")
	}
	_, firstPhoto := buildPreviewAlbum(t)
	launchPath = firstPhoto
	defer func() { launchPath = "" }()
	app := nsgotest.Start(t, Root, nsgotest.Size(1060, 680))
	showsPhoto := func(name string) {
		t.Helper()
		app.WaitUntil(5*time.Second, func() bool {
			vs := app.Query("id:photo:" + name)
			return len(vs) > 0 && vs[0].Style.Opacity == 1
		})
	}
	showsPhoto("temple.png")
	hudWakesFromTheSidebar(t, app, "Osaka", func() { showsPhoto("castle.png") })
}
