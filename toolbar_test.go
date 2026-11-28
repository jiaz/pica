package main

import (
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// toolbarApp starts a desktop-idiom window with n 2000×1000 photos opened
// on a.png so HUD hover, tooltips, menus and zoom controls can be exercised.
func toolbarApp(t *testing.T, w, h core.Points, n int) (*nsgotest.App, string) {
	t.Helper()
	opts := []nsgotest.Option{nsgotest.Size(w, h)}
	if nsgotest.Target() == "" {
		opts = append(opts, nsgotest.Idiom(core.IdiomDesktop))
	}
	app := nsgotest.Start(t, Root, opts...)
	sizes := make([]image.Point, n)
	for i := range sizes {
		sizes[i] = image.Pt(2000, 1000)
	}
	dir := photos(t, app, sizes...)
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")
	return app, dir
}

func TestHUDHiddenWhenEmptyAndAutoHidesOnIdle(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses manual clock advancement")
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600), nsgotest.Idiom(core.IdiomDesktop))
	if app.Exists("id:toolbar") || app.Exists("id:nav-bar") {
		t.Fatal("HUD mounted before a photo opened")
	}
	// Right-clicking the empty stage offers Open and Open Folder.
	app.RightClick("id:stage")
	app.Find("role:menuitem Open…")
	app.Find("role:menuitem Open Folder…")
	app.Key("escape")
	app.WaitForGone("role:menu", time.Second)

	dir := photos(t, app, image.Pt(2000, 1000), image.Pt(2000, 1000))
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")

	// Both pills stay hidden right after opening so nothing gets in the way.
	if op := app.Find("id:toolbar").Style.Opacity; op != 0 {
		t.Fatalf("toolbar opacity at rest = %v, want 0", op)
	}
	if op := app.Find("id:nav-bar").Style.Opacity; op != 0 {
		t.Fatalf("nav-bar opacity at rest = %v, want 0", op)
	}

	// Moving the pointer onto the stage reveals both pills together.
	app.Hover("id:stage")
	if op := app.Find("id:toolbar").Style.Opacity; op != 1 {
		t.Fatalf("toolbar opacity after hover = %v, want 1", op)
	}
	if op := app.Find("id:nav-bar").Style.Opacity; op != 1 {
		t.Fatalf("nav-bar opacity after hover = %v, want 1", op)
	}

	// Idle fades both out, and keyboard navigation does not wake them.
	app.Advance(toolbarIdleDelay + 200*time.Millisecond)
	if op := app.Find("id:toolbar").Style.Opacity; op != 0 {
		t.Fatalf("toolbar opacity after idle = %v, want 0", op)
	}
	if op := app.Find("id:nav-bar").Style.Opacity; op != 0 {
		t.Fatalf("nav-bar opacity after idle = %v, want 0", op)
	}
	app.Key("right")
	shown(t, app, "b.png")
	if op := app.Find("id:toolbar").Style.Opacity; op != 0 || app.Find("id:nav-bar").Style.Opacity != 0 {
		t.Fatal("HUD woke on keyboard nav")
	}

	// Hovering either pill holds both visible past the idle timeout.
	app.Hover("id:stage")
	app.Hover("id:nav-pill")
	app.Advance(toolbarIdleDelay + time.Second)
	if app.Find("id:nav-bar").Style.Opacity != 1 || app.Find("id:toolbar").Style.Opacity != 1 {
		t.Fatal("HUD hid while nav pill was hovered")
	}
	app.Hover("id:toolbar-pill")
	app.Advance(toolbarIdleDelay + time.Second)
	if app.Find("id:nav-bar").Style.Opacity != 1 || app.Find("id:toolbar").Style.Opacity != 1 {
		t.Fatal("HUD hid while bottom toolbar was hovered")
	}

	// Leaving fades both out again.
	app.HoverOut()
	app.Advance(toolbarIdleDelay + 200*time.Millisecond)
	if app.Find("id:toolbar").Style.Opacity != 0 || app.Find("id:nav-bar").Style.Opacity != 0 {
		t.Fatal("HUD stayed visible after leaving")
	}
}

func TestNavBarSwitchesViewsInPlaceAndControlsPhotoNavigation(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses manual clock advancement")
	}
	app, dir := toolbarApp(t, 900, 600, 3)
	app.Hover("id:stage")

	if got := app.Find("id:nav-folder").Text; got != filepath.Base(dir) {
		t.Fatalf("nav-folder = %q, want %q", got, filepath.Base(dir))
	}
	if got := app.Find("id:nav-position").Text; got != "1 / 3" {
		t.Fatalf("nav-position = %q, want 1 / 3", got)
	}
	photoPos := app.Find("id:nav-pill").Frame.Origin

	// Jump to last photo through the top-left Navigation & View menu.
	app.Press("id:nav-menu")
	app.Advance(toolbarIdleDelay + time.Second)
	if app.Find("id:nav-bar").Style.Opacity != 1 {
		t.Fatal("nav-bar hid while its menu was open")
	}
	app.Press("role:menuitem Last Photo")
	shown(t, app, "c.png")
	if got := app.Find("id:nav-position").Text; got != "3 / 3" {
		t.Fatalf("nav-position after Last Photo = %q, want 3 / 3", got)
	}

	// Switch to Grid view via the top-left segmented switcher.
	app.Hover("id:stage")
	app.Press("id:nav-mode-grid")
	app.WaitFor("id:grid", time.Second)
	if app.Exists("id:toolbar") {
		t.Fatal("bottom photo toolbar should not show in grid mode")
	}
	// The nav pill stays in the exact same top-left spot and stays visible.
	gridPos := app.Find("id:nav-pill").Frame.Origin
	if gridPos != photoPos {
		t.Fatalf("nav-pill moved on mode switch: photo %+v, grid %+v", photoPos, gridPos)
	}
	if got := app.Find("id:nav-position").Text; got != "3 photos" {
		t.Fatalf("nav-position in grid = %q, want 3 photos", got)
	}
	app.HoverOut()
	app.Advance(toolbarIdleDelay + time.Second)
	if app.Find("id:nav-bar").Style.Opacity != 1 {
		t.Fatal("nav-bar should stay visible in grid mode")
	}

	// Switch back to Single Photo via the same top-left segmented switcher.
	app.Press("id:nav-mode-photo")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "c.png")
	if got := app.Find("id:nav-position").Text; got != "3 / 3" {
		t.Fatalf("nav-position back in photo = %q, want 3 / 3", got)
	}
}

func TestToolbarNavigationZoomRotateAndPanels(t *testing.T) {
	app, _ := toolbarApp(t, 900, 600, 3)
	app.Hover("id:stage")
	if app.Enabled("id:toolbar-prev") {
		t.Fatal("prev enabled on first photo")
	}

	// Navigate forward and back with the toolbar buttons.
	app.Press("id:toolbar-next")
	shown(t, app, "b.png")
	if got := app.Find("id:nav-position").Text; got != "2 / 3" {
		t.Fatalf("position = %q, want 2 / 3", got)
	}
	app.Press("id:toolbar-next")
	shown(t, app, "c.png")
	if app.Enabled("id:toolbar-next") {
		t.Fatal("next enabled on last photo")
	}
	app.Press("id:toolbar-prev")
	shown(t, app, "b.png")

	// Zoom controls and Fit ↔ 100% readout button.
	if got := app.Find("id:toolbar-zoom-text").Text; got != "Fit" {
		t.Fatalf("zoom text = %q, want Fit", got)
	}
	app.Press("id:toolbar-zoom")
	if got := app.Find("id:toolbar-zoom-text").Text; got != "100%" {
		t.Fatalf("zoom text after toggle = %q, want 100%%", got)
	}
	app.Press("id:toolbar-zoom-in")
	if got := app.Find("id:toolbar-zoom-text").Text; got != "150%" {
		t.Fatalf("zoom text after zoom in = %q, want 150%%", got)
	}
	app.Press("id:toolbar-zoom-out")
	if got := app.Find("id:toolbar-zoom-text").Text; got != "100%" {
		t.Fatalf("zoom text after zoom out = %q, want 100%%", got)
	}
	app.Press("id:toolbar-zoom")
	if got := app.Find("id:toolbar-zoom-text").Text; got != "Fit" {
		t.Fatalf("zoom text after refit = %q, want Fit", got)
	}

	// Rotate buttons.
	app.Press("id:toolbar-rotate-right")
	if r := app.Find("id:photo:b.png").Style.Transform.Rotate; r != 90 {
		t.Fatalf("rotation = %v, want 90", r)
	}
	app.Press("id:toolbar-rotate-left")
	if r := app.Find("id:photo:b.png").Style.Transform.Rotate; r != 0 {
		t.Fatalf("rotation = %v, want 0", r)
	}

	// Filmstrip & Info panel toggles, checking the pill never overlaps either.
	app.Press("id:toolbar-filmstrip")
	strip := app.WaitFor("id:filmstrip", time.Second).Frame
	pill := app.Find("id:toolbar-pill").Frame
	if pill.Origin.Y+pill.Size.Height > strip.Origin.Y {
		t.Fatalf("toolbar pill %+v overlaps filmstrip at y=%v", pill, strip.Origin.Y)
	}

	app.Press("id:toolbar-info")
	info := app.WaitFor("id:info", time.Second).Frame
	pill = app.Find("id:toolbar-pill").Frame
	if pill.Origin.X+pill.Size.Width > info.Origin.X {
		t.Fatalf("toolbar pill %+v overlaps info panel at x=%v", pill, info.Origin.X)
	}
	app.Press("id:toolbar-info")
	app.WaitForGone("id:info", time.Second)
	app.Press("id:toolbar-filmstrip")
	app.WaitForGone("id:filmstrip", time.Second)
}

func TestToolbarOverflowMenuAndPinning(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses manual clock advancement")
	}
	app, dir := toolbarApp(t, 900, 600, 3)
	app.Hover("id:stage")
	app.Press("id:toolbar-more")

	// Open menu holds both HUD pills visible past the idle timeout.
	app.Advance(toolbarIdleDelay + time.Second)
	if app.Find("id:toolbar").Style.Opacity != 1 || app.Find("id:nav-bar").Style.Opacity != 1 {
		t.Fatal("HUD hid while overflow menu was open")
	}

	// Pin both floating pills visible via the overflow menu.
	app.Press("role:menuitem Keep Toolbar Visible")
	app.HoverOut()
	app.Advance(toolbarIdleDelay + time.Second)
	if app.Find("id:toolbar").Style.Opacity != 1 || app.Find("id:nav-bar").Style.Opacity != 1 {
		t.Fatal("pinned HUD faded out")
	}

	// Move to Trash via the overflow menu.
	app.Press("id:toolbar-more")
	app.Press("role:menuitem Move to Trash")
	shown(t, app, "b.png")
	if want := []string{filepath.Join(dir, "a.png")}; !slices.Equal(app.TrashedFiles, want) {
		t.Fatalf("trashed = %q, want %q", app.TrashedFiles, want)
	}
}

func TestToolbarCompactFoldsSecondaryControlsIntoMenu(t *testing.T) {
	app, _ := toolbarApp(t, 400, 400, 2)
	app.Hover("id:stage")
	if app.Exists("id:nav-folder") || app.Exists("id:toolbar-rotate-left") {
		t.Fatal("compact HUD should hide folder name and fold rotate into overflow menu")
	}
	app.Press("id:toolbar-more")
	app.Press("role:menuitem Rotate Right")
	if r := app.Find("id:photo:a.png").Style.Transform.Rotate; r != 90 {
		t.Fatalf("rotation via compact overflow menu = %v, want 90", r)
	}
}

func TestStageContextMenuActions(t *testing.T) {
	app, dir := toolbarApp(t, 900, 600, 2)
	app.RightClick("id:stage")
	app.Press("role:menuitem Rotate Right")
	if r := app.Find("id:photo:a.png").Style.Transform.Rotate; r != 90 {
		t.Fatalf("rotation via context menu = %v, want 90", r)
	}

	app.RightClick("id:stage")
	app.Press("role:menuitem Show Info")
	app.WaitFor("id:info", time.Second)

	app.RightClick("id:stage")
	app.Press("role:menuitem Move to Trash")
	shown(t, app, "b.png")
	if want := []string{filepath.Join(dir, "a.png")}; !slices.Equal(app.TrashedFiles, want) {
		t.Fatalf("trashed = %q, want %q", app.TrashedFiles, want)
	}
}
