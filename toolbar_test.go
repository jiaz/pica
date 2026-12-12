package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/exiftest"
	"github.com/jiaz/pica/internal/rawengine"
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

// The HUD comes back when the pointer returns to the photo from the
// sidebar, after a folder picked there and the HUD idled out meanwhile.
func TestHUDWakesWhenThePointerComesBackFromTheSidebar(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("reports loads headless; TestHUDWakesWhenThePointerComesBackFromTheSidebarOnMac runs it in a real window")
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 640), nsgotest.Idiom(core.IdiomDesktop))
	_, _, kyoto, _, _ := albumTree(t, app)
	app.DropFiles("id:stage", fileURL(filepath.Join(kyoto, "k1.png")))
	shown(t, app, "k1.png")
	hudWakesFromTheSidebar(t, app, "Osaka", func() { shown(t, app, "o1.png") })
}

// hudWakesFromTheSidebar opens the sidebar on a photo shown, moves the
// pointer onto the photo, then to the folder's row to pick it, waits for
// the HUD to idle out and moves the pointer back: the HUD shows each time
// the pointer is on the photo. picked waits for the folder's photo.
func hudWakesFromTheSidebar(t *testing.T, app *nsgotest.App, folder string, picked func()) {
	t.Helper()
	hud := func(want float32, when string) {
		t.Helper()
		if op := app.Find("id:nav-bar").Style.Opacity; op != want {
			t.Fatalf("nav-bar opacity %s = %v, want %v", when, op, want)
		}
		if op := app.Find("id:toolbar").Style.Opacity; op != want {
			t.Fatalf("toolbar opacity %s = %v, want %v", when, op, want)
		}
	}
	app.Key("b")
	slidePanels(app)
	row := "id:sidebar-dir:" + folder
	app.WaitFor(row, time.Second)

	app.Hover("id:stage")
	hud(1, "with the pointer on the photo")

	app.Hover(row)
	app.Press(row)
	picked()
	app.Advance(toolbarIdleDelay + 200*time.Millisecond)
	hud(0, "once idle with the pointer in the sidebar")

	app.Hover("id:stage")
	hud(1, "with the pointer back on the photo")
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
	photoMore := app.Find("id:nav-more").Frame.Origin

	// Jump to last photo through the top bar's "•••" menu.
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
	if gridMore := app.Find("id:nav-more").Frame.Origin; gridMore != photoMore {
		t.Fatalf("nav-more moved on mode switch: photo %+v, grid %+v", photoMore, gridMore)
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

	// Info and RAW Profile buttons moved to the right sidebar and must not appear in the floating bar.
	if app.Exists("id:toolbar-info") || app.Exists("id:toolbar-profile") {
		t.Fatal("toolbar-info and toolbar-profile should be removed from floating toolbar")
	}

	// The filmstrip has no button of its own: its key, its item in the
	// "•••" menu, and the Right sidebar toggle, the pill never overlapping
	// either.
	if app.Exists("id:toolbar-filmstrip") {
		t.Fatal("the toolbar should have no Filmstrip button")
	}
	app.Key("t")
	strip := app.WaitFor("id:filmstrip", time.Second).WindowFrame()
	pill := app.Find("id:toolbar-pill").WindowFrame()
	if pill.Origin.Y+pill.Size.Height > strip.Origin.Y {
		t.Fatalf("toolbar pill %+v overlaps filmstrip at y=%v", pill, strip.Origin.Y)
	}

	app.Press("id:right-sidebar-toggle")
	rs := app.WaitFor("id:right-sidebar", time.Second).WindowFrame()
	pill = app.Find("id:toolbar-pill").WindowFrame()
	if pill.Origin.X+pill.Size.Width > rs.Origin.X {
		t.Fatalf("toolbar pill %+v overlaps right sidebar at x=%v", pill, rs.Origin.X)
	}
	app.Press("id:right-sidebar-toggle")
	app.WaitForGone("id:right-sidebar", time.Second)
	app.Press("id:nav-menu")
	app.Press("role:menuitem Filmstrip")
	app.WaitForGone("id:filmstrip", time.Second)
}

func TestToolbarOverflowMenuAndPinning(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses manual clock advancement")
	}
	app, dir := toolbarApp(t, 900, 600, 3)
	app.Hover("id:stage")
	if app.Exists("id:toolbar-more") {
		t.Fatal("the floating toolbar should leave its actions to the top bar's \"•••\"")
	}
	app.Press("id:nav-menu")

	// Open menu holds both HUD pills visible past the idle timeout.
	app.Advance(toolbarIdleDelay + time.Second)
	if app.Find("id:toolbar").Style.Opacity != 1 || app.Find("id:nav-bar").Style.Opacity != 1 {
		t.Fatal("HUD hid while overflow menu was open")
	}

	// Pin both floating pills visible via the "•••" menu.
	app.Press("role:menuitem Keep Toolbar Visible")
	app.HoverOut()
	app.Advance(toolbarIdleDelay + time.Second)
	if app.Find("id:toolbar").Style.Opacity != 1 || app.Find("id:nav-bar").Style.Opacity != 1 {
		t.Fatal("pinned HUD faded out")
	}

	// Move to Trash via the "•••" menu.
	app.Press("id:nav-menu")
	app.Press("role:menuitem Move to Trash")
	shown(t, app, "b.png")
	if want := []string{filepath.Join(dir, "a.png")}; !slices.Equal(app.TrashedFiles, want) {
		t.Fatalf("trashed = %q, want %q", app.TrashedFiles, want)
	}
}

func TestToolbarCompactFoldsSecondaryControlsIntoMenu(t *testing.T) {
	app, _ := toolbarApp(t, 400, 400, 2)
	app.Hover("id:stage")
	if app.Exists("id:toolbar-rotate-left") {
		t.Fatal("compact HUD should fold rotate into the \"•••\" menu")
	}
	if w := app.Find("id:nav-title").Frame.Size.Width; w > navTitleNarrow {
		t.Fatalf("compact title is %v wide, want at most %v", w, navTitleNarrow)
	}
	app.Press("id:nav-menu")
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
	app.Press("role:menuitem Inspector")
	app.WaitFor("id:right-sidebar", time.Second)

	app.RightClick("id:stage")
	app.Press("role:menuitem Move to Trash")
	shown(t, app, "b.png")
	if want := []string{filepath.Join(dir, "a.png")}; !slices.Equal(app.TrashedFiles, want) {
		t.Fatalf("trashed = %q, want %q", app.TrashedFiles, want)
	}
}

func TestCopyPathFromOverflowAndContextMenus(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless menu and layout check")
	}
	app, dir := toolbarApp(t, 900, 600, 2)
	aPath := filepath.Join(dir, "a.png")
	bPath := filepath.Join(dir, "b.png")

	// Copy File Path from the top bar's "•••" menu.
	app.Hover("id:stage")
	app.Press("id:nav-menu")
	app.Press("id:toolbar-copy-path")
	if app.Clipboard != aPath {
		t.Fatalf("overflow menu copied %q, want %q", app.Clipboard, aPath)
	}
	windowY := func(v *nsgotest.View) core.Points {
		y := v.Frame.Origin.Y
		for p := v.Parent; p != nil; p = p.Parent {
			y += p.Frame.Origin.Y
		}
		return y
	}
	toastView := app.WaitFor("id:copy-toast-pill", time.Second)
	toolbarView := app.Find("id:toolbar-pill")
	// Toast must sit cleanly above the visible bottom toolbar without overlapping.
	if toastBottom, toolbarTop := windowY(toastView)+toastView.Frame.Size.Height, windowY(toolbarView); toastBottom > toolbarTop {
		t.Fatalf("copy toast bottom (%v) overlaps toolbar top (%v)", toastBottom, toolbarTop)
	}

	// Step to b.png and copy its path from the stage right-click context menu.
	app.Key("right")
	shown(t, app, "b.png")
	app.RightClick("id:stage")
	app.Press("id:stage-copy-path")
	if app.Clipboard != bPath {
		t.Fatalf("context menu copied %q, want %q", app.Clipboard, bPath)
	}
}

func TestToolbarPairMenuAndShortcutSwitchFiles(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless test with synthetic RAW + JPEG/HEIC files and manual clock")
	}
	dir := filepath.Join(t.TempDir(), "Shoot")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	helper := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} })
	jpgA := writeTestPhoto(t, helper, dir, "DSC0001.JPG", image.Pt(1200, 800))
	arwA := filepath.Join(dir, "DSC0001.ARW")
	if err := os.WriteFile(arwA, []byte("raw"), 0o644); err != nil {
		t.Fatal(err)
	}
	soloB := writeTestPhoto(t, helper, dir, "DSC0002.JPG", image.Pt(1200, 800))
	heicC := filepath.Join(dir, "IMG_0003.HEIC")
	dngC := filepath.Join(dir, "IMG_0003.DNG")
	if err := os.WriteFile(heicC, []byte("heic"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dngC, []byte("dng"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := nsgotest.Start(t, Root,
		nsgotest.Size(900, 600),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}),
		nsgotest.Storage(map[string]string{
			"view.groupRawJpeg": persistedJSON(t, true),
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(jpgA):  {Width: 1200, Height: 800},
		fileURL(arwA):  {Width: 1200, Height: 800},
		fileURL(soloB): {Width: 1200, Height: 800},
		fileURL(heicC): {Width: 1200, Height: 800},
		fileURL(dngC):  {Width: 1200, Height: 800},
	}

	app.DropFiles("id:stage", fileURL(jpgA))
	shown(t, app, "DSC0001.JPG")
	app.WaitUntil(time.Second, func() bool {
		return app.Find("id:nav-position").Text == "1 / 3"
	})

	// Floating pair switcher shows JPEG on a grouped pair and holds the HUD open while its menu is open.
	app.Hover("id:stage")
	app.WaitFor("id:toolbar-pair", time.Second)
	if got := app.Find("id:toolbar-pair-text").Text; got != "JPEG" {
		t.Fatalf("toolbar-pair-text = %q, want JPEG", got)
	}
	app.Press("id:toolbar-pair")
	app.WaitFor("id:pair-option-processed", time.Second)
	app.WaitFor("id:pair-option-raw", time.Second)
	app.Advance(toolbarIdleDelay + time.Second)
	if app.Find("id:toolbar").Style.Opacity != 1 {
		t.Fatal("HUD hid while pair menu was open")
	}

	// Selecting RAW switches in place at 1 / 3 and blurs trigger so Right arrow immediately steps.
	app.Press("id:pair-option-raw")
	shown(t, app, "DSC0001.ARW")
	if got := app.Find("id:nav-position").Text; got != "1 / 3" {
		t.Fatalf("nav-position after switching to RAW = %q, want 1 / 3", got)
	}
	if got := app.Find("id:toolbar-pair-text").Text; got != "RAW" {
		t.Fatalf("toolbar-pair-text after switching to RAW = %q, want RAW", got)
	}

	// Stepping right moves to standalone DSC0002.JPG where the pair menu hides and R is a no-op.
	app.Key("right")
	shown(t, app, "DSC0002.JPG")
	if app.Exists("id:toolbar-pair") {
		t.Fatal("toolbar-pair should hide on standalone photo")
	}
	app.Key("r")
	if !app.Exists("id:photo:DSC0002.JPG") {
		t.Fatal("pressing R on standalone photo should not change photo")
	}

	// Stepping left returns to DSC0001 with its per-photo RAW choice preserved.
	app.Key("left")
	shown(t, app, "DSC0001.ARW")
	if got := app.Find("id:toolbar-pair-text").Text; got != "RAW" {
		t.Fatalf("per-photo RAW override was lost after stepping away: got %q", got)
	}

	// Let HUD fade out, then press R: switches back to JPEG and transiently wakes HUD.
	app.HoverOut()
	app.Advance(toolbarIdleDelay + 200*time.Millisecond)
	if app.Find("id:toolbar").Style.Opacity != 0 {
		t.Fatal("toolbar should fade out when idle")
	}
	app.Key("r")
	shown(t, app, "DSC0001.JPG")
	if got := app.Find("id:toolbar-pair-text").Text; got != "JPEG" {
		t.Fatalf("toolbar-pair-text after pressing R = %q, want JPEG", got)
	}
	if op := app.Find("id:toolbar").Style.Opacity; op != 1 {
		t.Fatalf("toolbar opacity after R toggle = %v, want 1", op)
	}
	app.Advance(toolbarIdleDelay + 200*time.Millisecond)
	if op := app.Find("id:toolbar").Style.Opacity; op != 0 {
		t.Fatalf("toolbar should auto-hide after R toggle, opacity = %v", op)
	}

	// Stage context menu offers Switch to RAW on paired photo.
	app.RightClick("id:stage")
	app.WaitFor("id:stage-switch-pair", time.Second)
	app.Press("id:stage-switch-pair")
	shown(t, app, "DSC0001.ARW")

	// HEIC + DNG pair shows HEIC / RAW labels.
	app.Key("end")
	shown(t, app, "IMG_0003.HEIC")
	app.Hover("id:stage")
	if got := app.Find("id:toolbar-pair-text").Text; got != "HEIC" {
		t.Fatalf("HEIC pair toolbar-pair-text = %q, want HEIC", got)
	}
	app.Key("r")
	shown(t, app, "IMG_0003.DNG")
	if got := app.Find("id:toolbar-pair-text").Text; got != "RAW" {
		t.Fatalf("DNG pair toolbar-pair-text = %q, want RAW", got)
	}

	// Top-left Navigation & View menu offers Default in Pair submenu while grouping is enabled.
	app.Press("id:nav-menu")
	app.WaitFor("id:nav-pair-prefer-submenu", time.Second)
	app.Press("id:nav-pair-prefer-submenu")
	app.WaitFor("id:nav-pair-prefer-raw", time.Second)
	app.Press("id:nav-pair-prefer-raw")
	app.Key("home")
	shown(t, app, "DSC0001.ARW")
	if got := app.Find("id:toolbar-pair-text").Text; got != "RAW" {
		t.Fatalf("after setting Default in Pair to RAW via nav menu, toolbar-pair-text = %q, want RAW", got)
	}
}

func TestPairSwitcherAndSettingsOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("real macOS window test")
	}
	makeGradientImg := func(w, h int, c0, c1 color.RGBA) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				t := float64(x+y) / float64(w+h)
				img.SetRGBA(x, y, color.RGBA{
					R: uint8(float64(c0.R)*(1-t) + float64(c1.R)*t),
					G: uint8(float64(c0.G)*(1-t) + float64(c1.G)*t),
					B: uint8(float64(c0.B)*(1-t) + float64(c1.B)*t),
					A: 255,
				})
			}
		}
		return img
	}
	encodeJPEG := func(img image.Image) []byte {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	fake := &fakeRawEngine{
		fullW:  4608,
		fullH:  3072,
		camera: "Sony ILCE-7M4",
		profiles: []rawengine.ProfileOption{
			{Name: "RAWmakase Color", Group: rawengine.ProfileBuiltin},
			{Name: "Adobe Color", Group: rawengine.ProfileAdobe},
			{Name: "Camera FL", Group: rawengine.ProfileCamera},
			{Name: "Camera VV", Group: rawengine.ProfileCamera},
		},
		renderImg: func(w, h int) *image.RGBA {
			return makeGradientImg(w, h, color.RGBA{38, 128, 168, 255}, color.RGBA{22, 48, 72, 255})
		},
	}
	origEngine := newRawEngine
	origDelay := rawSettleDelay
	newRawEngine = func() rawengine.Engine { return fake }
	rawSettleDelay = 0
	t.Cleanup(func() {
		newRawEngine = origEngine
		rawSettleDelay = origDelay
	})

	dir := filepath.Join(t.TempDir(), "PairShoot")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	jpgBytes := encodeJPEG(makeGradientImg(1200, 800, color.RGBA{214, 118, 66, 255}, color.RGBA{68, 42, 74, 255}))
	rawPrevBytes := encodeJPEG(makeGradientImg(1200, 800, color.RGBA{38, 128, 168, 255}, color.RGBA{22, 48, 72, 255}))
	jpgPath := filepath.Join(dir, "DSC0001.JPG")
	arwPath := filepath.Join(dir, "DSC0001.ARW")
	if err := os.WriteFile(jpgPath, jpgBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(arwPath, exiftest.TIFFWithJPEG(rawPrevBytes, 1), 0o644); err != nil {
		t.Fatal(err)
	}

	launchPath = jpgPath
	t.Cleanup(func() { launchPath = "" })
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1100, 740),
		nsgotest.Storage(map[string]string{
			"toolbar.pinned":    persistedJSON(t, true),
			"info.shown":        persistedJSON(t, true),
			"view.groupRawJpeg": persistedJSON(t, true),
		}),
	)
	app.WaitUntil(3*time.Second, func() bool {
		return app.Exists("id:toolbar-pair") && app.Exists("id:info-name")
	})
	if got := app.Find("id:toolbar-pair-text").Text; got != "JPEG" {
		t.Fatalf("initial toolbar-pair-text = %q, want JPEG", got)
	}
	if app.Exists("id:toolbar-profile") || app.Exists("id:toolbar-info") {
		t.Fatal("toolbar-profile and toolbar-info should not appear in floating toolbar")
	}
	if app.Exists("id:basic-profile-row") {
		t.Fatal("Profile option should not appear while viewing paired JPEG")
	}

	// Open the floating pair menu and capture it.
	app.Press("id:toolbar-pair")
	app.WaitFor("id:pair-option-raw", 2*time.Second)
	app.Settle()
	app.Screenshot("pair-menu-open")

	// Select RAW from the floating menu: the Profile field populates in Basic Adjustment.
	app.Press("id:pair-option-raw")
	app.WaitFor("id:basic-profile-field", 3*time.Second)
	app.WaitUntil(3*time.Second, func() bool {
		return app.Find("id:toolbar-pair-text").Text == "RAW" &&
			app.Find("id:basic-profile-value").Text == "RAWmakase Color" &&
			app.Find("id:info-name").Text == "DSC0001.ARW" &&
			!app.Exists("id:message")
	})
	app.Settle()
	app.Screenshot("pair-switched-raw")

	// Press R to toggle back to JPEG: Profile option hides cleanly.
	app.Key("r")
	app.WaitUntil(3*time.Second, func() bool {
		return app.Find("id:toolbar-pair-text").Text == "JPEG" &&
			app.Find("id:info-name").Text == "DSC0001.JPG" &&
			!app.Exists("id:basic-profile-row")
	})

	// Switch Default in Pair to RAW via the View menu bar and verify live update.
	app.ChooseMenu("View", "Default in Pair", "RAW")
	app.WaitFor("id:basic-profile-field", 3*time.Second)
	app.WaitUntil(3*time.Second, func() bool {
		return app.Find("id:toolbar-pair-text").Text == "RAW" && app.Find("id:info-name").Text == "DSC0001.ARW"
	})

	// Open Settings and verify it only contains Startup and Thumbnail cache (no Interface section).
	app.Key("mod+,")
	settings := app.Surface("title:Settings")
	settings.WaitFor("id:settings-window", 2*time.Second)
	if settings.Exists("text:Interface") || settings.Exists("text:Default in pair") {
		t.Fatal("Settings window should not show moved Interface toggles")
	}
	settings.Settle()
	settings.Screenshot("pair-settings")
	settings.Key("escape")
	app.WaitUntil(2*time.Second, func() bool { return len(app.Surfaces()) == 1 })
}

// topBarToolbarApp starts a macOS window w wide with three photos open on
// a.png, the toolbar placed as storage says.
func topBarToolbarApp(t *testing.T, w core.Points, place string) *nsgotest.App {
	t.Helper()
	storage := map[string]string{}
	if place != "" {
		storage["toolbar.placement"] = persistedJSON(t, place)
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(w, 600), nsgotest.Storage(storage),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	dir := photos(t, app, image.Pt(2000, 1000), image.Pt(2000, 1000), image.Pt(2000, 1000))
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")
	app.Hover("id:stage")
	return app
}

// inTopBar reports whether the toolbar's controls sit within the top bar.
func inTopBar(app *nsgotest.App) bool {
	f := app.Find("id:toolbar-controls").WindowFrame()
	return f.Origin.Y >= 0 && f.Origin.Y+f.Size.Height <= titleBarHeight
}

func TestToolbarMovesToTheTopBarFromSettings(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses manual clock advancement")
	}
	app := topBarToolbarApp(t, 1200, "")
	if inTopBar(app) {
		t.Fatal("the toolbar starts in the top bar, want floating over the stage")
	}

	app.Key("mod+,")
	settings := app.Surface("title:Settings")
	if !settings.Find("id:settings-toolbar-floating").Props.Selected {
		t.Fatal("Floating isn't the toolbar's default in Settings")
	}
	settings.Press("id:settings-toolbar-topbar")
	if !settings.Find("id:settings-toolbar-topbar").Props.Selected {
		t.Fatal("Top Bar isn't selected after choosing it")
	}
	if !settings.Close() {
		t.Fatal("Settings didn't close")
	}

	app.Hover("id:stage")
	app.WaitUntil(time.Second, func() bool { return inTopBar(app) })
	if app.Exists("id:toolbar-pill") {
		t.Fatal("the top bar shows the floating toolbar's one pill, want a pill for each group")
	}
	// Its groups are pills of their own, left to right just after the
	// title and the view switch's pill, at its height and on its line, the
	// "•••" pill last.
	title := app.Find("id:nav-title").WindowFrame()
	nav := app.Find("id:nav-pill").WindowFrame()
	if nav.Origin.X != title.Origin.X+title.Size.Width+topBarPillGap {
		t.Fatalf("the view switch %v should start %v after the title %v", nav, topBarPillGap, title)
	}
	end := nav.Origin.X + nav.Size.Width
	for _, id := range []string{"toolbar-group-step", "toolbar-group-zoom", "toolbar-group-rotate", "nav-more"} {
		f := app.Find("id:" + id).WindowFrame()
		if f.Origin.X != end+topBarPillGap {
			t.Fatalf("%s %v should start %v after the pill before it, which ends at %v", id, f, topBarPillGap, end)
		}
		if f.Size.Height != sidebarToggleSize || f.Origin.Y != nav.Origin.Y {
			t.Fatalf("%s %v should match the view switch's height and line %v", id, f, nav)
		}
		end = f.Origin.X + f.Size.Width
	}
	// Its buttons work there, and its menu opens below it.
	app.Press("id:toolbar-next")
	shown(t, app, "b.png")
	more := app.Find("id:nav-more").WindowFrame()
	app.Press("id:nav-menu")
	if item := app.Find("role:menuitem Keep Toolbar Visible").WindowFrame(); item.Origin.Y < more.Origin.Y+more.Size.Height {
		t.Fatalf("the \"•••\" menu's item %v opens above its pill %v, want below", item, more)
	}
	app.Key("escape")
	// It fades with the title and the view switch, in whose row it sits.
	if !app.Exists("id:nav-bar >> id:toolbar") {
		t.Fatal("the top bar's toolbar isn't in the title's row")
	}
	app.HoverOut()
	app.Advance(toolbarIdleDelay + time.Second)
	if app.Find("id:nav-bar").Style.Opacity != 0 {
		t.Fatal("the top bar's toolbar should fade with the title")
	}
	app.Hover("id:stage")
	if app.Find("id:nav-bar").Style.Opacity != 1 {
		t.Fatal("the top bar's toolbar should come back with the pointer")
	}
	// The grid shows neither.
	app.Key("g")
	app.WaitFor("id:grid", time.Second)
	if app.Exists("id:toolbar") {
		t.Fatal("the grid shows the photo toolbar")
	}
}

func TestToolbarInTheTopBarFoldsThenFloatsWhenNarrow(t *testing.T) {
	app := topBarToolbarApp(t, 1200, toolbarTopBar)
	if !inTopBar(app) || !app.Exists("id:toolbar-rotate-left") {
		t.Fatal("a wide window should show the whole toolbar in the top bar")
	}
	// Narrower, rotate folds into the menu and the title narrows.
	app = topBarToolbarApp(t, 800, toolbarTopBar)
	if !inTopBar(app) || app.Exists("id:toolbar-rotate-left") {
		t.Fatal("a narrower window should keep the toolbar in the top bar, compact")
	}
	if w := app.Find("id:nav-title").Frame.Size.Width; w > navTitleNarrow {
		t.Fatalf("the compact title is %v wide, want at most %v", w, navTitleNarrow)
	}
	// Too narrow for both, the toolbar floats over the stage.
	app = topBarToolbarApp(t, 600, toolbarTopBar)
	if inTopBar(app) {
		t.Fatal("a window too narrow for both pills should float the toolbar over the stage")
	}
}
