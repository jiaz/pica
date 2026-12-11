package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/folder"
)

// writeTestPhoto writes a single PNG into dir with the given filename and registers
// its pixel size on app for headless tests.
func writeTestPhoto(t *testing.T, app *nsgotest.App, dir, name string, sz image.Point) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if app.ImageSizes == nil {
		app.ImageSizes = map[string]core.Size{}
	}
	path := filepath.Join(dir, name)
	img := image.NewRGBA(image.Rect(0, 0, sz.X, sz.Y))
	img.Set(0, 0, color.White)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	app.ImageSizes[fileURL(path)] = core.Size{Width: core.Points(sz.X), Height: core.Points(sz.Y)}
	return path
}

// albumTree builds a nested trip directory for folder browsing tests:
//
//	root/
//	  2026/              (no direct photos)
//	    Hokkaido/        (h1.png)
//	    Kyoto/           (k1.png, k2.png)
//	      Day1/          (d1.png)
//	    Osaka/           (o1.png)
func albumTree(t *testing.T, app *nsgotest.App) (yearDir, hokkaido, kyoto, day1, osaka string) {
	t.Helper()
	yearDir = filepath.Join(t.TempDir(), "2026")
	hokkaido = filepath.Join(yearDir, "Hokkaido")
	kyoto = filepath.Join(yearDir, "Kyoto")
	day1 = filepath.Join(kyoto, "Day1")
	osaka = filepath.Join(yearDir, "Osaka")
	writeTestPhoto(t, app, hokkaido, "h1.png", image.Pt(400, 300))
	writeTestPhoto(t, app, kyoto, "k1.png", image.Pt(400, 300))
	writeTestPhoto(t, app, kyoto, "k2.png", image.Pt(400, 300))
	writeTestPhoto(t, app, day1, "d1.png", image.Pt(400, 300))
	writeTestPhoto(t, app, osaka, "o1.png", image.Pt(400, 300))
	return yearDir, hokkaido, kyoto, day1, osaka
}

func TestSidebarNavigatesSiblingsSubfoldersAndParent(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 640), nsgotest.Idiom(core.IdiomDesktop))
	_, _, kyoto, _, _ := albumTree(t, app)

	app.DropFiles("id:stage", fileURL(filepath.Join(kyoto, "k1.png")))
	shown(t, app, "k1.png")

	if app.Exists("id:sidebar") {
		t.Fatal("sidebar should start hidden")
	}

	// Open the sidebar with 'b'.
	app.Key("b")
	sidebar := app.WaitFor("id:sidebar", time.Second).WindowFrame()
	app.WaitFor("id:sidebar-navigation", time.Second)
	app.WaitFor("id:sidebar-parent", time.Second)
	app.WaitFor("id:sidebar-dir:Hokkaido", time.Second)
	app.WaitFor("id:sidebar-dir:Kyoto", time.Second)
	app.WaitFor("id:sidebar-dir:Osaka", time.Second)
	app.WaitFor("id:sidebar-child:Day1", time.Second)
	// The folder they are in names the Navigation header, with its up button
	// beside Open Folder: its name opens nothing, and the folders below start
	// where it does.
	if app.Exists("text:Navigation") {
		t.Fatal("the header still says Navigation with a folder open")
	}
	parentName := app.Find("id:sidebar-parent-name")
	if parentName.Text != "2026" {
		t.Fatalf("sidebar-parent-name = %q, want 2026", parentName.Text)
	}
	nameX := parentName.WindowFrame().Origin.X
	if iconX := app.Find("id:sidebar-dir:Hokkaido").Children[0].WindowFrame().Origin.X; iconX != nameX {
		t.Fatalf("sibling folder icon x=%v, want it under the parent's name x=%v", iconX, nameX)
	}
	up := app.Find("id:sidebar-parent").WindowFrame()
	if open := app.Find("id:sidebar-open").WindowFrame(); up.Origin.Y != open.Origin.Y || up.Origin.X >= open.Origin.X {
		t.Fatalf("up button %+v, want it just left of the Open Folder button %+v", up, open)
	}
	app.Press("id:sidebar-parent-name")
	if got := app.Find("id:nav-folder").Text; got != "Kyoto" {
		t.Fatalf("pressing the parent's name opened %q, want Kyoto still open", got)
	}
	// Places sits above Navigation in the sidebar; wait for loadStandardPlaces
	// so nsgotest's lazy user directories are created before TempDir cleanup.
	placesY := app.WaitFor("id:sidebar-places", time.Second).Frame.Origin.Y
	app.WaitFor("id:sidebar-place-pictures", time.Second)
	navHeaderY := app.Find("id:sidebar-navigation").Frame.Origin.Y
	if placesY >= navHeaderY {
		t.Fatalf("sidebar-places (y=%v) should sit above sidebar-navigation (y=%v)", placesY, navHeaderY)
	}

	// The top-left nav pill and stage sit cleanly to the right of the sidebar.
	app.Hover("id:stage")
	navPill := app.Find("id:nav-pill")
	navX := navPill.Frame.Origin.X
	for p := navPill.Parent; p != nil; p = p.Parent {
		navX += p.Frame.Origin.X
	}
	if navX < sidebar.Origin.X+sidebar.Size.Width {
		t.Fatalf("nav-pill window x=%v overlaps sidebar %+v", navX, sidebar)
	}

	// Click a sibling folder (Osaka) to switch directly to its photos.
	app.Press("id:sidebar-dir:Osaka")
	shown(t, app, "o1.png")
	if got := app.Find("id:nav-folder").Text; got != "Osaka" {
		t.Fatalf("nav-folder = %q, want Osaka", got)
	}

	// Switch back to Kyoto and drill into its subfolder Day1.
	app.Press("id:sidebar-dir:Kyoto")
	shown(t, app, "k1.png")
	app.WaitFor("id:sidebar-child:Day1", time.Second)
	app.Press("id:sidebar-child:Day1")
	shown(t, app, "d1.png")

	// Go up twice to 2026 (which has only subfolders, no photos directly).
	app.Press("id:sidebar-parent")
	shown(t, app, "k1.png")
	app.WaitFor("id:sidebar-parent-name", time.Second)
	app.Press("id:sidebar-parent")
	app.WaitFor("text:There are no photos in “2026”.", time.Second)
	app.Find("id:message-icon")
	// The stage shows only the empty-state notice (no folder button wall);
	// subfolders are browsed from the sidebar.
	if app.Exists("id:empty-subfolder:Hokkaido") {
		t.Fatal("empty stage should not list subfolders")
	}
	app.WaitFor("id:sidebar-child:Hokkaido", time.Second)
	app.Press("id:sidebar-child:Hokkaido")
	shown(t, app, "h1.png")

	// Close sidebar via the sidebar header's toggle button.
	app.Press("id:sidebar-toggle")
	app.WaitForGone("id:sidebar", time.Second)
	// When closed, the floating toggle remains mounted so the sidebar can be reopened.
	app.WaitFor("id:sidebar-toggle-bar", time.Second)
	app.Press("id:sidebar-toggle")
	app.WaitFor("id:sidebar", time.Second)
}

func TestNavigationHeaderNamesTheListedFolder(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 640), nsgotest.Storage(map[string]string{
		"sidebar.shown": persistedJSON(t, true),
	}))
	// With no folder open, the section is headed Navigation and has no way up.
	app.WaitFor("text:Navigation", time.Second)
	if app.Exists("id:sidebar-parent") || app.Exists("id:sidebar-parent-name") {
		t.Fatal("an empty window shows a folder name or an up button in Navigation")
	}

	// A photo opened on its own names the folder its folder is in.
	_, _, kyoto, _, _ := albumTree(t, app)
	app.DropFiles("id:stage", fileURL(filepath.Join(kyoto, "k1.png")))
	shown(t, app, "k1.png")
	if got := app.WaitFor("id:sidebar-parent-name", time.Second).Text; got != "2026" {
		t.Fatalf("header names %q, want 2026", got)
	}
	app.WaitFor("id:sidebar-parent", time.Second)
	if app.Exists("text:Navigation") {
		t.Fatal("the header still says Navigation with a photo open")
	}
}

// holdFolderReads lets the test hold the read of a folder the viewer opens,
// to see the window while the read waits: hold(dir) holds reads of dir until
// the release it returns is called.
func holdFolderReads(t *testing.T) (hold func(dir string) (release func())) {
	t.Helper()
	var mu sync.Mutex
	gates := map[string]chan struct{}{}
	prev := readFolder
	readFolder = func(dir string) (folder.Folder, error) {
		mu.Lock()
		gate := gates[filepath.Clean(dir)]
		mu.Unlock()
		if gate != nil {
			<-gate
		}
		return prev(dir)
	}
	t.Cleanup(func() { readFolder = prev })
	return func(dir string) func() {
		clean := filepath.Clean(dir)
		gate := make(chan struct{})
		mu.Lock()
		gates[clean] = gate
		mu.Unlock()
		var once sync.Once
		release := func() {
			once.Do(func() {
				mu.Lock()
				delete(gates, clean)
				mu.Unlock()
				close(gate)
			})
		}
		t.Cleanup(release)
		return release
	}
}

// navRows fails the test unless the Navigation list shows every row in want
// and none in gone.
func navRows(t *testing.T, app *nsgotest.App, when string, want, gone []string) {
	t.Helper()
	for _, id := range want {
		if !app.Exists("id:" + id) {
			t.Errorf("%s: the list has no %s", when, id)
		}
	}
	for _, id := range gone {
		if app.Exists("id:" + id) {
			t.Errorf("%s: the list still shows %s", when, id)
		}
	}
}

// While a folder opened from the sidebar is read, the Navigation list shows
// the folders around it as far as they are known, never the rows of the
// folder open before it under the header naming the new one's parent.
func TestNavigationListFollowsTheOpenedFolderAtOnce(t *testing.T) {
	hold := holdFolderReads(t)
	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 640), nsgotest.Idiom(core.IdiomDesktop), nsgotest.Storage(map[string]string{
		"sidebar.shown": persistedJSON(t, true),
	}))
	_, _, kyoto, day1, osaka := albumTree(t, app)
	app.DropFiles("id:stage", fileURL(filepath.Join(kyoto, "k1.png")))
	shown(t, app, "k1.png")
	app.WaitFor("id:sidebar-child:Day1", time.Second)
	app.Hover("id:sidebar-child:Day1")
	app.Press("id:sidebar-pin-child:Day1")
	app.WaitFor("id:sidebar-pinned:Day1", time.Second)

	// Up to 2026, which holds no photos, with its trips beneath it.
	app.Press("id:sidebar-parent")
	app.WaitFor("text:There are no photos in “2026”.", time.Second)
	app.WaitFor("id:sidebar-child:Kyoto", time.Second)

	// Into one of them: its fellow trips are 2026's subfolders, known already.
	release := hold(kyoto)
	app.Press("id:sidebar-child:Kyoto")
	if got := app.Find("id:sidebar-parent-name").Text; got != "2026" {
		t.Fatalf("header names %q while Kyoto is read, want 2026", got)
	}
	navRows(t, app, "into Kyoto",
		[]string{"sidebar-dir:Hokkaido", "sidebar-dir:Kyoto", "sidebar-dir:Osaka"},
		[]string{"sidebar-dir:2026", "sidebar-child:Hokkaido", "sidebar-child:Kyoto", "sidebar-child:Osaka"})
	release()
	shown(t, app, "k1.png")
	app.WaitFor("id:sidebar-child:Day1", time.Second)

	// Across to a sibling: Kyoto's subfolder doesn't show beneath Osaka.
	release = hold(osaka)
	app.Press("id:sidebar-dir:Osaka")
	navRows(t, app, "across to Osaka",
		[]string{"sidebar-dir:Hokkaido", "sidebar-dir:Kyoto", "sidebar-dir:Osaka"},
		[]string{"sidebar-child:Day1"})
	release()
	shown(t, app, "o1.png")

	// To a pinned folder elsewhere: it shows alone until its neighbors are read.
	release = hold(day1)
	app.Press("id:sidebar-pinned:Day1")
	if got := app.Find("id:sidebar-parent-name").Text; got != "Kyoto" {
		t.Fatalf("header names %q while Day1 is read, want Kyoto", got)
	}
	navRows(t, app, "to the pinned Day1",
		[]string{"sidebar-dir:Day1"},
		[]string{"sidebar-dir:Hokkaido", "sidebar-dir:Kyoto", "sidebar-dir:Osaka"})
	release()
	shown(t, app, "d1.png")
	app.WaitFor("id:sidebar-dir:Day1", time.Second)

	// Up: Day1, the list it was in, goes beneath Kyoto.
	release = hold(kyoto)
	app.Press("id:sidebar-parent")
	if got := app.Find("id:sidebar-parent-name").Text; got != "2026" {
		t.Fatalf("header names %q while Kyoto is read, want 2026", got)
	}
	navRows(t, app, "up to Kyoto",
		[]string{"sidebar-dir:Kyoto", "sidebar-child:Day1"},
		[]string{"sidebar-dir:Day1"})
	release()
	shown(t, app, "k1.png")
	app.WaitFor("id:sidebar-dir:Hokkaido", time.Second)
	app.WaitFor("id:sidebar-dir:Osaka", time.Second)
	app.WaitFor("id:sidebar-child:Day1", time.Second)
}

func TestSidebarRefreshesOnNewExternalFolders(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 640), nsgotest.Idiom(core.IdiomDesktop))
	yearDir, _, kyoto, _, _ := albumTree(t, app)

	app.DropFiles("id:stage", fileURL(filepath.Join(kyoto, "k1.png")))
	shown(t, app, "k1.png")
	app.Key("b")
	app.WaitFor("id:sidebar-dir:Kyoto", time.Second)
	app.WaitFor("id:sidebar-child:Day1", time.Second)

	// Re-clicking the open folder picks up newly created subfolders on disk.
	day2 := filepath.Join(kyoto, "Day2")
	writeTestPhoto(t, app, day2, "d2.png", image.Pt(400, 300))
	app.Press("id:sidebar-dir:Kyoto")
	app.WaitFor("id:sidebar-child:Day2", 2*time.Second)

	// Opening a newly created sibling under the same parent refreshes the
	// sibling list instead of reusing the stale cached siblings.
	tokyo := filepath.Join(yearDir, "Tokyo")
	t1 := writeTestPhoto(t, app, tokyo, "t1.png", image.Pt(400, 300))
	app.DropFiles("id:stage", fileURL(t1))
	shown(t, app, "t1.png")
	app.WaitFor("id:sidebar-dir:Tokyo", 2*time.Second)
}

// The sidebar has one toggle, which slides between the window controls and
// the open sidebar's top-right corner at the same height.
func TestSidebarToggleSlidesBetweenWindowControlsAndSidebar(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("sets simulated macOS title-bar insets")
	}
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 640),
		nsgotest.Environment(core.Environment{
			OS:       core.OSMacOS,
			Idiom:    core.IdiomDesktop,
			TitleBar: core.Edges{Top: 52, Left: 78},
		}),
	)
	dir := photos(t, app, image.Pt(800, 600))
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")
	app.Hover("id:stage")

	// Closed: the toggle sits right of the traffic lights and left of the nav pill.
	closed := app.Find("id:sidebar-toggle").WindowFrame()
	if closed.Origin.X < 78 {
		t.Fatalf("closed sidebar-toggle x=%v overlaps traffic lights ending at 78", closed.Origin.X)
	}
	if nav := app.Find("id:nav-pill").WindowFrame(); nav.Origin.X < closed.Origin.X+closed.Size.Width {
		t.Fatalf("nav-pill x=%v overlaps closed sidebar-toggle %+v", nav.Origin.X, closed)
	}

	// Open: the same toggle, at the same height, at the sidebar's right.
	app.Press("id:sidebar-toggle")
	sidebar := app.WaitFor("id:sidebar", time.Second).WindowFrame()
	app.Settle()
	if n := len(app.Query("id:sidebar-toggle")); n != 1 {
		t.Fatalf("%d sidebar toggles with the sidebar open, want 1", n)
	}
	open := app.Find("id:sidebar-toggle").WindowFrame()
	if open.Origin.Y != closed.Origin.Y {
		t.Fatalf("sidebar-toggle y=%v open, %v closed: want it at one height", open.Origin.Y, closed.Origin.Y)
	}
	if right := sidebar.Origin.X + sidebar.Size.Width; open.Origin.X < 78 || open.Origin.X+open.Size.Width > right {
		t.Fatalf("open sidebar-toggle %+v outside the sidebar's top right [78, %v]", open, right)
	}
	// Wait for loadStandardPlaces to finish creating nsgotest's lazy user
	// directories before TempDir cleanup runs RemoveAll.
	app.WaitFor("id:sidebar-place-pictures", time.Second)
}

func TestFolderShortcutsAndNavMenuSwitchParentAndSiblings(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(960, 600), nsgotest.Idiom(core.IdiomDesktop))
	_, _, kyoto, _, _ := albumTree(t, app)

	app.DropFiles("id:stage", fileURL(filepath.Join(kyoto, "k1.png")))
	shown(t, app, "k1.png")

	// Switch to next and previous sibling folders with shortcuts while sidebar is closed.
	app.Key("mod+alt+right")
	shown(t, app, "o1.png")
	app.Key("mod+alt+left")
	shown(t, app, "k1.png")
	app.Key("mod+alt+left")
	shown(t, app, "h1.png")

	// Open the top-left navigation menu and jump via Next Folder and Parent Folder.
	app.Hover("id:stage")
	app.Press("id:nav-menu")
	app.WaitFor("id:nav-next-folder", time.Second)
	app.Press("id:nav-next-folder")
	shown(t, app, "k1.png")

	// Cmd+Up moves to the parent folder (2026) and keeps nav-bar visible so
	// the user can navigate subfolders without getting stuck.
	app.Key("mod+up")
	app.WaitFor("text:There are no photos in “2026”.", time.Second)
	app.WaitFor("id:nav-bar", time.Second)
	if got := app.Find("id:nav-folder").Text; got != "2026" {
		t.Fatalf("nav-folder on empty parent = %q, want 2026", got)
	}
	if got := app.Find("id:nav-position").Text; got != "0 photos" {
		t.Fatalf("nav-position on empty parent = %q, want 0 photos", got)
	}
}

func TestSidebarPlacesOpensPicturesFolder(t *testing.T) {
	pics := filepath.Join(t.TempDir(), "Pictures")
	if err := os.MkdirAll(pics, 0o755); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, Root,
		nsgotest.Size(900, 600),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.UserDirs(map[core.StandardDir]string{core.PicturesDir: pics}),
	)
	writeTestPhoto(t, app, pics, "pic1.png", image.Pt(300, 200))

	app.Key("b")
	app.WaitFor("id:sidebar-place-pictures", time.Second)
	app.Press("id:sidebar-place-pictures")
	shown(t, app, "pic1.png")
}

func TestWindowsTitleBarSidebarAndSystemMenu(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("sets simulated Windows and macOS title-bar insets")
	}
	windowY := func(v *nsgotest.View) core.Points {
		y := v.Frame.Origin.Y
		for p := v.Parent; p != nil; p = p.Parent {
			y += p.Frame.Origin.Y
		}
		return y
	}

	// Windows: dedicated 40pt full-width title bar sits above the sidebar,
	// stage and info panel, with a clickable system menu button and no blank
	// macOS-style header at the top of the sidebar.
	pics := filepath.Join(t.TempDir(), "Pictures")
	if err := os.MkdirAll(pics, 0o755); err != nil {
		t.Fatal(err)
	}
	win := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 640),
		nsgotest.UserDirs(map[core.StandardDir]string{core.PicturesDir: pics}),
		nsgotest.Environment(core.Environment{
			OS:       core.OSWindows,
			Idiom:    core.IdiomDesktop,
			TitleBar: core.Edges{Top: windowsTitleBarHeight, Right: 138},
		}),
	)

	tb := win.WaitFor("id:win-titlebar", time.Second)
	if tb.Frame.Origin.Y != 0 || tb.Frame.Size.Height != windowsTitleBarHeight {
		t.Fatalf("win-titlebar frame = %+v, want y=0 h=%v", tb.Frame, windowsTitleBarHeight)
	}
	if tb.Props.WindowDrag != core.WindowDragOn {
		t.Fatalf("win-titlebar WindowDrag = %v, want WindowDragOn", tb.Props.WindowDrag)
	}
	if got := win.Find("id:win-titlebar-drag").Props.WindowDrag; got != core.WindowDragOn {
		t.Fatalf("win-titlebar-drag WindowDrag = %v, want WindowDragOn", got)
	}
	if got := win.Find("id:win-titlebar-controls").Props.WindowDrag; got != core.WindowDragOff {
		t.Fatalf("win-titlebar-controls WindowDrag = %v, want WindowDragOff", got)
	}
	if got := win.Find("id:win-title").Text; got != "Pica" {
		t.Fatalf("empty win-title = %q, want Pica", got)
	}
	if win.Exists("id:sidebar-toggle-bar") || win.Exists("id:nav-bar") || win.Exists("id:top-scrim") {
		t.Fatal("Windows windowed mode should not mount macOS floating top chrome or top-scrim")
	}

	// Clicking the Windows title bar menu button opens the native system
	// application menu as a popup and its actions work.
	win.Press("id:win-menu")
	if len(win.PopupMenu) == 0 {
		t.Fatal("pressing win-menu did not open application popup menu")
	}
	win.ChoosePopup("View", "Folders Sidebar")
	sidebar := win.WaitFor("id:sidebar", time.Second)
	if y := windowY(sidebar); y != windowsTitleBarHeight {
		t.Fatalf("Windows sidebar top y=%v, want %v (flush below title bar)", y, windowsTitleBarHeight)
	}
	if win.Exists("id:sidebar-header") {
		t.Fatal("Windows sidebar should not mount a blank top sidebar-header while win-titlebar is shown")
	}
	placesY := windowY(win.WaitFor("id:sidebar-places", time.Second))
	if placesY != windowsTitleBarHeight {
		t.Fatalf("Windows sidebar-places y=%v, want %v (no empty header gap)", placesY, windowsTitleBarHeight)
	}

	// Open a photo: title bar shows inline view/folder controls and filename;
	// stage and info panel sit cleanly below the title bar with no scrim.
	dir := photos(t, win, image.Pt(800, 600), image.Pt(800, 600))
	win.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, win, "a.png")

	if win.Exists("id:top-scrim") {
		t.Fatal("top-scrim should not mount when Windows uses win-titlebar")
	}
	if y := windowY(win.Find("id:stage")); y != windowsTitleBarHeight {
		t.Fatalf("Windows stage top y=%v, want %v", y, windowsTitleBarHeight)
	}
	if got := win.Find("id:win-title").Text; got != "a.png" {
		t.Fatalf("photo win-title = %q, want a.png", got)
	}
	if got := win.Find("id:nav-position").Text; got != "1 / 2" {
		t.Fatalf("Windows titlebar nav-position = %q, want 1 / 2", got)
	}

	// Right inspector sidebar sits directly below the Windows title bar.
	win.Key("i")
	rs := win.WaitFor("id:right-sidebar", time.Second)
	if y := windowY(rs); y != windowsTitleBarHeight {
		t.Fatalf("Windows right-sidebar top y=%v, want %v", y, windowsTitleBarHeight)
	}
	if nameY := windowY(win.Find("id:info-name")); nameY != windowsTitleBarHeight+10 {
		t.Fatalf("Windows info-name y=%v, want %v", nameY, windowsTitleBarHeight+10)
	}

	// Grid view keeps the mode switcher and folder menu in win-titlebar.
	win.Press("id:nav-mode-grid")
	win.WaitFor("id:grid", time.Second)
	if got := win.Find("id:nav-position").Text; got != "2 photos" {
		t.Fatalf("Windows grid nav-position = %q, want 2 photos", got)
	}
	win.Press("id:nav-mode-photo")
	win.WaitForGone("id:grid", time.Second)

	// Full screen on Windows hides win-titlebar so the stage fills edge-to-edge,
	// and shows the compact Windows sidebar header while the sidebar is open.
	win.SetEnvironment(core.Environment{
		OS:         core.OSWindows,
		Idiom:      core.IdiomDesktop,
		FullScreen: true,
	})
	win.WaitForGone("id:win-titlebar", time.Second)
	if y := windowY(win.Find("id:stage")); y != 0 {
		t.Fatalf("Windows full-screen stage top y=%v, want 0", y)
	}
	win.WaitFor("id:sidebar-header >> id:win-menu", time.Second)

	// Linux: uses a dedicated 46pt GNOME/Libadwaita style header bar with
	// left navigation controls, centered filename title, right primary menu
	// button and circular window controls (Minimize, Maximize, Close), and
	// hides the header bar in full screen.
	lin := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 640),
		nsgotest.UserDirs(map[core.StandardDir]string{core.PicturesDir: pics}),
		nsgotest.Environment(core.Environment{
			OS:       core.OSLinux,
			Idiom:    core.IdiomDesktop,
			TitleBar: core.Edges{Top: linuxHeaderBarHeight},
		}),
	)
	linHB := lin.WaitFor("id:linux-headerbar", time.Second)
	if linHB.Frame.Size.Height != linuxHeaderBarHeight {
		t.Fatalf("Linux headerbar height = %v, want %v", linHB.Frame.Size.Height, linuxHeaderBarHeight)
	}
	linTop := windowY(linHB) + linHB.Frame.Size.Height
	lin.WaitFor("id:linux-window-controls", time.Second)
	if !lin.Exists("id:linux-window-min") || !lin.Exists("id:linux-window-max") || !lin.Exists("id:linux-window-close") {
		t.Fatal("Linux header bar missing minimize/maximize/close circular buttons")
	}
	if lin.Exists("id:win-titlebar") || lin.Exists("id:sidebar-toggle-bar") || lin.Exists("id:nav-bar") || lin.Exists("id:top-scrim") {
		t.Fatal("Linux windowed mode should not mount Windows title bar, macOS floating top chrome, or top-scrim")
	}
	lin.Press("id:linux-menu")
	if len(lin.PopupMenu) == 0 {
		t.Fatal("pressing linux-menu on Linux did not open application popup menu")
	}
	lin.ChoosePopup("View", "Folders Sidebar")
	linSidebar := lin.WaitFor("id:sidebar", time.Second)
	if y := windowY(linSidebar); y != linTop {
		t.Fatalf("Linux sidebar top y=%v, want %v", y, linTop)
	}
	// Sidebar toggle in header bar collapses and re-expands cleanly.
	lin.Press("id:sidebar-toggle")
	lin.WaitForGone("id:sidebar", time.Second)
	lin.Press("id:sidebar-toggle")
	lin.WaitFor("id:sidebar", time.Second)
	linDir := photos(t, lin, image.Pt(800, 600), image.Pt(800, 600))
	lin.DropFiles("id:stage", fileURL(filepath.Join(linDir, "a.png")))
	shown(t, lin, "a.png")
	if y := windowY(lin.Find("id:stage")); y != linTop {
		t.Fatalf("Linux stage top y=%v, want %v", y, linTop)
	}
	if got := lin.Find("id:linux-title").Text; got != "a.png" {
		t.Fatalf("Linux photo title = %q, want a.png", got)
	}
	lin.SetEnvironment(core.Environment{
		OS:         core.OSLinux,
		Idiom:      core.IdiomDesktop,
		FullScreen: true,
	})
	lin.WaitForGone("id:linux-headerbar", time.Second)
	if y := windowY(lin.Find("id:stage")); y != 0 {
		t.Fatalf("Linux full-screen stage top y=%v, want 0", y)
	}
	lin.WaitFor("id:sidebar-header >> id:win-menu", time.Second)

	// macOS: a hidden system title bar, the sidebar full height under the
	// window controls (a 52pt header), and a 52pt top bar across the stage
	// and the Inspector; the stage starts under the bar.
	mac := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 640),
		nsgotest.Environment(core.Environment{
			OS:       core.OSMacOS,
			Idiom:    core.IdiomDesktop,
			TitleBar: core.Edges{Top: titleBarHeight, Left: 78},
		}),
	)
	macDir := photos(t, mac, image.Pt(800, 600))
	mac.DropFiles("id:stage", fileURL(filepath.Join(macDir, "a.png")))
	shown(t, mac, "a.png")
	if mac.Exists("id:win-titlebar") || mac.Exists("id:win-menu") || mac.Exists("id:top-scrim") {
		t.Fatal("macOS should not mount Windows title bar or top-scrim")
	}
	if y := windowY(mac.Find("id:stage")); y != titleBarHeight {
		t.Fatalf("macOS stage top y=%v, want %v (under the top bar)", y, titleBarHeight)
	}
	mac.Key("b")
	macHeader := mac.WaitFor("id:sidebar-header", time.Second)
	if macHeader.Frame.Size.Height != titleBarHeight {
		t.Fatalf("macOS sidebar-header height=%v, want %v", macHeader.Frame.Size.Height, titleBarHeight)
	}
	// The Inspector sits under the top bar, whose end holds its toggle.
	mac.Key("i")
	macRight := mac.WaitFor("id:right-sidebar-header", time.Second)
	if y := windowY(macRight); y != titleBarHeight {
		t.Fatalf("macOS right-sidebar-header top y=%v, want %v (under the top bar)", y, titleBarHeight)
	}
	if mac.Exists("id:right-sidebar-header >> id:right-sidebar-toggle") {
		t.Fatal("the Inspector toggle should sit in the top bar, not the Inspector's header")
	}
	if toggle := mac.Find("id:right-sidebar-toggle"); windowY(toggle)+toggle.Frame.Size.Height > titleBarHeight {
		t.Fatalf("Inspector toggle bottom y=%v, want within the %vpt top bar", windowY(toggle)+toggle.Frame.Size.Height, titleBarHeight)
	}
	mac.WaitFor("id:sidebar-place-pictures", time.Second)

	// In full screen the bar floats over a full-height stage and fades with
	// the HUD.
	macFull := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 640),
		nsgotest.Environment(core.Environment{
			OS:         core.OSMacOS,
			Idiom:      core.IdiomDesktop,
			FullScreen: true,
		}),
	)
	macFull.DropFiles("id:stage", fileURL(filepath.Join(macDir, "a.png")))
	shown(t, macFull, "a.png")
	if y := windowY(macFull.Find("id:stage")); y != 0 {
		t.Fatalf("macOS full-screen stage top y=%v, want 0", y)
	}
	if op := macFull.Find("id:window-drag-bar").Style.Opacity; op != 0 {
		t.Fatalf("macOS full-screen top bar opacity at rest = %v, want 0", op)
	}
	macFull.Hover("id:stage")
	if op := macFull.Find("id:window-drag-bar").Style.Opacity; op != 1 {
		t.Fatalf("macOS full-screen top bar opacity after hover = %v, want 1", op)
	}
}

func TestSidebarSelectionKeepsLayoutAndFontStable(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 640), nsgotest.Idiom(core.IdiomDesktop))
	_, _, kyoto, _, _ := albumTree(t, app)

	app.DropFiles("id:stage", fileURL(filepath.Join(kyoto, "k1.png")))
	shown(t, app, "k1.png")

	app.Key("b")
	app.WaitFor("id:sidebar-place-pictures", time.Second)
	app.WaitFor("id:sidebar-dir:Hokkaido", time.Second)
	app.WaitFor("id:sidebar-dir:Osaka", time.Second)

	snapshot := func(id string) (rowFrame, iconFrame, textFrame core.Bounds, weight core.FontWeight, size core.Points, bg, border, textColor core.Color) {
		t.Helper()
		row := app.Find(id)
		if len(row.Children) != 2 {
			t.Fatalf("%s children = %d, want 2 (icon + label)", id, len(row.Children))
		}
		ic, txt := row.Children[0], row.Children[1]
		return row.Frame, ic.Frame, txt.Frame, txt.TextStyle.Font.Weight, txt.TextStyle.Font.Size, row.Style.Background, row.Style.BorderColor, txt.TextStyle.Color
	}

	// Capture Hokkaido while unselected (Kyoto is active).
	uRow, uIcon, uText, uWeight, uSize, uBg, uBorder, uTextCol := snapshot("id:sidebar-dir:Hokkaido")
	if uBg != 0 || uBorder != core.Transparent {
		t.Fatalf("unselected row bg/border = (%#x, %#x), want (0, transparent)", uBg, uBorder)
	}

	// Select Hokkaido: geometry and font metrics must remain pixel-identical,
	// while high-contrast frosted pill fill and pure white ink take effect.
	app.Press("id:sidebar-dir:Hokkaido")
	shown(t, app, "h1.png")

	sRow, sIcon, sText, sWeight, sSize, sBg, sBorder, sTextCol := snapshot("id:sidebar-dir:Hokkaido")
	if sRow != uRow {
		t.Fatalf("row frame shifted on select: unselected=%+v selected=%+v", uRow, sRow)
	}
	if sIcon != uIcon {
		t.Fatalf("icon frame shifted on select: unselected=%+v selected=%+v", uIcon, sIcon)
	}
	if sText != uText {
		t.Fatalf("label frame shifted on select: unselected=%+v selected=%+v", uText, sText)
	}
	if sWeight != uWeight || sSize != uSize {
		t.Fatalf("label font changed on select: unselected=(weight=%v size=%v) selected=(weight=%v size=%v)", uWeight, uSize, sWeight, sSize)
	}
	if sBg == 0 || sBorder == core.Transparent {
		t.Fatalf("selected row bg/border = (%#x, %#x), want visible highlight pill and rim", sBg, sBorder)
	}
	wantWhite := core.RGB(0xffffff)
	if sTextCol != wantWhite {
		t.Fatalf("selected label color = %#x, want pure white %#x", sTextCol, wantWhite)
	}
	if sTextCol == uTextCol {
		t.Fatalf("selected label color %#x did not distinguish from unselected", sTextCol)
	}

	// Deselect Hokkaido by switching to Osaka: Hokkaido returns to its exact
	// original frame, font and idle styling with zero drift.
	app.Press("id:sidebar-dir:Osaka")
	shown(t, app, "o1.png")

	dRow, dIcon, dText, dWeight, dSize, dBg, dBorder, dTextCol := snapshot("id:sidebar-dir:Hokkaido")
	if dRow != uRow || dIcon != uIcon || dText != uText || dWeight != uWeight || dSize != uSize {
		t.Fatalf("row drifted after deselect: before=(%v,%v,%v,%v,%v) after=(%v,%v,%v,%v,%v)",
			uRow, uIcon, uText, uWeight, uSize, dRow, dIcon, dText, dWeight, dSize)
	}
	if dBg != 0 || dBorder != core.Transparent || dTextCol != uTextCol {
		t.Fatalf("deselected style = (%#x, %#x, %#x), want original (%#x, %#x, %#x)",
			dBg, dBorder, dTextCol, uBg, uBorder, uTextCol)
	}
}

func TestSidebarPinAndUnpinFoldersFromNavigationAndPlaces(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 640), nsgotest.Idiom(core.IdiomDesktop))
	_, hokkaido, kyoto, day1, osaka := albumTree(t, app)

	app.DropFiles("id:stage", fileURL(filepath.Join(kyoto, "k1.png")))
	shown(t, app, "k1.png")

	app.Key("b")
	app.WaitFor("id:sidebar-place-pictures", time.Second)
	app.WaitFor("id:sidebar-dir:Hokkaido", time.Second)
	app.WaitFor("id:sidebar-dir:Osaka", time.Second)
	app.WaitFor("id:sidebar-child:Day1", time.Second)

	// Pin a sibling folder (Osaka) via its hover pin button.
	app.Hover("id:sidebar-dir:Osaka")
	app.Press("id:sidebar-pin:Osaka")
	app.WaitFor("id:sidebar-pinned:Osaka", time.Second)

	// Pin a subfolder (Day1) via its pin button, and the parent folder (2026)
	// from its name's context menu.
	app.Hover("id:sidebar-child:Day1")
	app.Press("id:sidebar-pin-child:Day1")
	app.WaitFor("id:sidebar-pinned:Day1", time.Second)

	app.RightClick("id:sidebar-parent-name")
	app.WaitFor("id:sidebar-ctx-pin-toggle", time.Second)
	app.Press("id:sidebar-ctx-pin-toggle")
	app.WaitFor("id:sidebar-pinned:2026", time.Second)

	// Clicking a pinned folder in Places opens its photos directly.
	app.Press("id:sidebar-pinned:Osaka")
	shown(t, app, "o1.png")
	if got := app.Find("id:nav-folder").Text; got != "Osaka" {
		t.Fatalf("nav-folder = %q, want Osaka", got)
	}

	// Clicking the pinned Day1 row opens Day1 even though Kyoto is no longer active.
	app.Press("id:sidebar-pinned:Day1")
	shown(t, app, "d1.png")

	// Unpin Osaka from Places via its hover remove button.
	app.Hover("id:sidebar-pinned:Osaka")
	app.Press("id:sidebar-unpin:Osaka")
	app.WaitForGone("id:sidebar-pinned:Osaka", time.Second)

	// Pin Hokkaido via right-click context menu on the Navigation row, then
	// remove it via right-click context menu on the pinned Places row.
	app.Press("id:sidebar-pinned:2026")
	app.WaitFor("id:sidebar-child:Hokkaido", time.Second)
	app.RightClick("id:sidebar-child:Hokkaido")
	app.WaitFor("id:sidebar-ctx-pin-toggle", time.Second)
	app.Press("id:sidebar-ctx-pin-toggle")
	app.WaitFor("id:sidebar-pinned:Hokkaido", time.Second)

	app.RightClick("id:sidebar-pinned:Hokkaido")
	app.WaitFor("id:sidebar-ctx-pin-toggle", time.Second)
	app.Press("id:sidebar-ctx-pin-toggle")
	app.WaitForGone("id:sidebar-pinned:Hokkaido", time.Second)

	// Right-click a folder row and choose Copy Path.
	app.RightClick("id:sidebar-child:Hokkaido")
	app.WaitFor("id:sidebar-ctx-copy-path", time.Second)
	app.Press("id:sidebar-ctx-copy-path")
	if app.Clipboard != hokkaido {
		t.Fatalf("sidebar Copy Path copied %q, want %q", app.Clipboard, hokkaido)
	}
	if got := app.WaitFor("id:copy-toast-text", time.Second).Text; got != "Copied Folder Path" {
		t.Fatalf("sidebar copy toast text = %q, want Copied Folder Path", got)
	}

	// Pin via the '+' button in the Places header.
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory {
		return []core.Directory{{Path: hokkaido}}
	}
	app.Press("id:sidebar-pin-pick")
	app.WaitFor("id:sidebar-pinned:Hokkaido", time.Second)

	// Verify persistence: pinned folders survive across app restarts.
	_ = day1
	_ = osaka
	saved, ok := app.Storage().GetItem("sidebar.pinnedFolders")
	if !ok || saved == "" {
		t.Fatal("sidebar.pinnedFolders was not persisted in storage")
	}
	restarted := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 640),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Storage(map[string]string{
			"sidebar.shown":         `{"version":0,"value":true}`,
			"sidebar.pinnedFolders": saved,
		}),
	)
	restarted.WaitFor("id:sidebar-pinned:Day1", time.Second)
	restarted.WaitFor("id:sidebar-pinned:2026", time.Second)
	restarted.WaitFor("id:sidebar-pinned:Hokkaido", time.Second)
	restarted.WaitFor("id:sidebar-place-pictures", time.Second)
}

func TestSidebarDragFolderToPlacesAndReorder(t *testing.T) {
	pics := filepath.Join(t.TempDir(), "Pictures")
	if err := os.MkdirAll(pics, 0o755); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 640),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.UserDirs(map[core.StandardDir]string{core.PicturesDir: pics}),
	)
	_, _, kyoto, _, _ := albumTree(t, app)

	app.DropFiles("id:stage", fileURL(filepath.Join(kyoto, "k1.png")))
	shown(t, app, "k1.png")

	app.Key("b")
	app.WaitFor("id:sidebar-places", time.Second)
	app.WaitFor("id:sidebar-dir:Hokkaido", time.Second)
	app.WaitFor("id:sidebar-dir:Osaka", time.Second)

	// Drag Osaka from Navigation into Places: verify Places never resizes or
	// pushes Navigation while dragging, and dropping pins Osaka without
	// switching away from the currently displayed Kyoto photo.
	placesBefore := app.Find("id:sidebar-places").WindowFrame()
	navBefore := app.Find("id:sidebar-navigation").WindowFrame()
	osakaNav := app.Find("id:sidebar-dir:Osaka").WindowFrame()
	finger := app.Touch("id:sidebar-dir:Osaka", core.Point{X: osakaNav.Size.Width / 2, Y: osakaNav.Size.Height / 2})
	finger.Move(core.Point{
		X: placesBefore.Origin.X + placesBefore.Size.Width/2 - osakaNav.Origin.X,
		Y: placesBefore.Origin.Y + placesBefore.Size.Height/2 - osakaNav.Origin.Y,
	})
	app.WaitFor("id:sidebar-places-drop-tint", time.Second)
	app.WaitFor("id:sidebar-places-insertion-bar", time.Second)
	if placesDuring := app.Find("id:sidebar-places").WindowFrame(); placesDuring.Size.Height != placesBefore.Size.Height {
		t.Fatalf("sidebar-places resized during pin drag: before=%v during=%v", placesBefore.Size.Height, placesDuring.Size.Height)
	}
	if navDuring := app.Find("id:sidebar-navigation").WindowFrame(); navDuring.Origin.Y != navBefore.Origin.Y {
		t.Fatalf("sidebar-navigation shifted during pin drag: before=%v during=%v", navBefore.Origin.Y, navDuring.Origin.Y)
	}
	finger.Lift()

	app.WaitFor("id:sidebar-pinned:Osaka", time.Second)
	if got := app.Find("id:nav-folder").Text; got != "Kyoto" {
		t.Fatalf("dragging Osaka to Places switched active folder to %q, want Kyoto", got)
	}

	// Drag Hokkaido into Places as well: Hokkaido appears below Osaka.
	app.DragTo("id:sidebar-dir:Hokkaido", "id:sidebar-places")
	osakaY := app.WaitFor("id:sidebar-pinned:Osaka", time.Second).WindowFrame().Origin.Y
	hokkaidoY := app.WaitFor("id:sidebar-pinned:Hokkaido", time.Second).WindowFrame().Origin.Y
	if hokkaidoY <= osakaY {
		t.Fatalf("expected Hokkaido (y=%v) below Osaka (y=%v) initially", hokkaidoY, osakaY)
	}

	// Drag Hokkaido onto Osaka's upper half to reorder Hokkaido before Osaka:
	// verify Places stays the exact same height and shows only the insertion
	// bar (no outer drop ring and no placeholder resize).
	placesReorderBefore := app.Find("id:sidebar-places").WindowFrame()
	navReorderBefore := app.Find("id:sidebar-navigation").WindowFrame()
	osakaFrame := app.Find("id:sidebar-pinned:Osaka").WindowFrame()
	hokkaidoFrame := app.Find("id:sidebar-pinned:Hokkaido").WindowFrame()
	reorderFinger := app.Touch("id:sidebar-pinned:Hokkaido", core.Point{X: hokkaidoFrame.Size.Width / 2, Y: hokkaidoFrame.Size.Height / 2})
	reorderFinger.Move(core.Point{
		X: osakaFrame.Origin.X + osakaFrame.Size.Width/2 - hokkaidoFrame.Origin.X,
		Y: osakaFrame.Origin.Y + 6 - hokkaidoFrame.Origin.Y,
	})
	app.WaitFor("id:sidebar-places-insertion-bar", time.Second)
	if app.Exists("id:sidebar-places-drop-tint") {
		t.Fatal("reordering within Places should not show the outer pin drop tint")
	}
	if placesDuring := app.Find("id:sidebar-places").WindowFrame(); placesDuring.Size.Height != placesReorderBefore.Size.Height {
		t.Fatalf("sidebar-places resized during reorder: before=%v during=%v", placesReorderBefore.Size.Height, placesDuring.Size.Height)
	}
	if navDuring := app.Find("id:sidebar-navigation").WindowFrame(); navDuring.Origin.Y != navReorderBefore.Origin.Y {
		t.Fatalf("sidebar-navigation shifted during reorder: before=%v during=%v", navReorderBefore.Origin.Y, navDuring.Origin.Y)
	}
	reorderFinger.Lift()
	app.WaitUntil(time.Second, func() bool {
		h := app.Find("id:sidebar-pinned:Hokkaido").WindowFrame().Origin.Y
		o := app.Find("id:sidebar-pinned:Osaka").WindowFrame().Origin.Y
		return h < o
	})

	// Drag Hokkaido onto Osaka's lower half to move it back below Osaka.
	osakaFrame = app.Find("id:sidebar-pinned:Osaka").WindowFrame()
	hokkaidoFrame = app.Find("id:sidebar-pinned:Hokkaido").WindowFrame()
	lowerFinger := app.Touch("id:sidebar-pinned:Hokkaido", core.Point{X: hokkaidoFrame.Size.Width / 2, Y: hokkaidoFrame.Size.Height / 2})
	lowerFinger.Move(core.Point{
		X: osakaFrame.Origin.X + osakaFrame.Size.Width/2 - hokkaidoFrame.Origin.X,
		Y: osakaFrame.Origin.Y + osakaFrame.Size.Height - 4 - hokkaidoFrame.Origin.Y,
	})
	app.WaitFor("id:sidebar-places-insertion-bar", time.Second)
	lowerFinger.Lift()
	app.WaitUntil(time.Second, func() bool {
		h := app.Find("id:sidebar-pinned:Hokkaido").WindowFrame().Origin.Y
		o := app.Find("id:sidebar-pinned:Osaka").WindowFrame().Origin.Y
		return h > o
	})
}

func TestSidebarDropFoldersFromFinderOntoPlaces(t *testing.T) {
	pics := filepath.Join(t.TempDir(), "Pictures")
	if err := os.MkdirAll(pics, 0o755); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 640),
		nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.UserDirs(map[core.StandardDir]string{core.PicturesDir: pics}),
	)
	_, hokkaido, kyoto, _, osaka := albumTree(t, app)
	photoFile := filepath.Join(kyoto, "k1.png")

	app.DropFiles("id:stage", fileURL(photoFile))
	shown(t, app, "k1.png")
	app.Key("b")
	app.WaitFor("id:sidebar-place-pictures", time.Second)

	// Dropping a folder, a duplicate of standard Pictures, and a regular photo
	// file onto Places pins only the new directory without duplicating Pictures
	// or adding the file, and keeps Kyoto open on stage.
	app.DropFiles("id:sidebar-places", fileURL(osaka), fileURL(pics), fileURL(photoFile), fileURL(osaka))
	app.WaitFor("id:sidebar-pinned:Osaka", time.Second)
	if app.Exists("id:sidebar-pinned:Pictures") {
		t.Fatal("dropping built-in Pictures onto Places should not create a duplicate pinned entry")
	}
	if app.Exists("id:sidebar-pinned:k1.png") {
		t.Fatal("dropping a non-directory file onto Places should be ignored")
	}
	if got := app.Find("id:nav-folder").Text; got != "Kyoto" {
		t.Fatalf("dropping folder onto Places switched active folder to %q, want Kyoto", got)
	}

	// Dropping two folders that share the same basename disambiguates their labels.
	dupRoot := t.TempDir()
	day1A := filepath.Join(dupRoot, "2025", "Day1")
	day1B := filepath.Join(dupRoot, "2026", "Day1")
	if err := os.MkdirAll(day1A, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(day1B, 0o755); err != nil {
		t.Fatal(err)
	}
	app.DropFiles("id:sidebar-places", fileURL(day1A), fileURL(day1B), fileURL(hokkaido))
	app.WaitFor("id:sidebar-pinned:Hokkaido", time.Second)
	a := app.WaitFor("id:sidebar-pinned:2025/Day1", time.Second)
	b := app.WaitFor("id:sidebar-pinned:2026/Day1", time.Second)
	if a.Children[1].Text != "Day1 — 2025" || b.Children[1].Text != "Day1 — 2026" {
		t.Fatalf("duplicate pinned labels = (%q, %q), want (Day1 — 2025, Day1 — 2026)", a.Children[1].Text, b.Children[1].Text)
	}
}

func TestSidebarPinAndDragOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("verifies real macOS window rendering and drag-and-drop: nsgo test -target macos")
	}
	yearDir := filepath.Join(t.TempDir(), "2026")
	hokkaido := filepath.Join(yearDir, "Hokkaido")
	kyoto := filepath.Join(yearDir, "Kyoto")
	osaka := filepath.Join(yearDir, "Osaka")
	day1 := filepath.Join(kyoto, "Day1")
	writePhoto := func(dir, name string) string {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		img := image.NewRGBA(image.Rect(0, 0, 400, 300))
		img.Set(0, 0, color.RGBA{40, 120, 200, 255})
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		return p
	}
	writePhoto(hokkaido, "h1.png")
	first := writePhoto(kyoto, "k1.png")
	writePhoto(day1, "d1.png")
	writePhoto(osaka, "o1.png")

	launchPath = first
	t.Cleanup(func() { launchPath = "" })

	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 640))
	app.WaitUntil(3*time.Second, func() bool {
		vs := app.Query("id:photo:k1.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})

	app.Key("b")
	slidePanels(app)
	app.WaitFor("id:sidebar-places", 2*time.Second)
	app.WaitFor("id:sidebar-dir:Hokkaido", 2*time.Second)
	app.WaitFor("id:sidebar-dir:Osaka", 2*time.Second)

	// Pin Osaka via its pin button.
	app.Hover("id:sidebar-dir:Osaka")
	app.Press("id:sidebar-pin:Osaka")
	app.WaitFor("id:sidebar-pinned:Osaka", 2*time.Second)

	// Drag Hokkaido from Navigation onto Places in the real macOS window.
	app.DragTo("id:sidebar-dir:Hokkaido", "id:sidebar-places")
	app.WaitFor("id:sidebar-pinned:Hokkaido", 2*time.Second)
	if app.Find("id:sidebar-pinned:Hokkaido").WindowFrame().Origin.Y <= app.Find("id:sidebar-pinned:Osaka").WindowFrame().Origin.Y {
		t.Fatal("expected Hokkaido pinned below Osaka initially")
	}

	// Reorder Hokkaido above Osaka inside Places on real macOS.
	app.DragTo("id:sidebar-pinned:Hokkaido", "id:sidebar-pinned:Osaka")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:sidebar-pinned:Hokkaido").WindowFrame().Origin.Y < app.Find("id:sidebar-pinned:Osaka").WindowFrame().Origin.Y
	})

	// Hover Osaka in Places so we can visually inspect both Places and Navigation.
	app.Hover("id:sidebar-pinned:Osaka")
	app.Screenshot("sidebar-pinned-places")

	// Clicking a pinned folder opens it.
	app.Press("id:sidebar-pinned:Hokkaido")
	app.WaitUntil(3*time.Second, func() bool {
		vs := app.Query("id:photo:h1.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})

	// Clean up persisted pinned entries from the macOS test storage.
	app.Hover("id:sidebar-pinned:Osaka")
	app.Press("id:sidebar-unpin:Osaka")
	app.WaitForGone("id:sidebar-pinned:Osaka", 2*time.Second)
	app.Hover("id:sidebar-pinned:Hokkaido")
	app.Press("id:sidebar-unpin:Hokkaido")
	app.WaitForGone("id:sidebar-pinned:Hokkaido", 2*time.Second)
}

func TestSidebarScrollEdgeByPlatform(t *testing.T) {
	makeManySiblings := func(t *testing.T, app *nsgotest.App) (yearDir, openPhoto string, dirs []string) {
		t.Helper()
		yearDir = filepath.Join(t.TempDir(), "2026")
		for i := 1; i <= 20; i++ {
			d := filepath.Join(yearDir, fmt.Sprintf("2026-01-%02d", i))
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
			dirs = append(dirs, d)
		}
		openPhoto = writeTestPhoto(t, app, dirs[0], "a.png", image.Pt(400, 300))
		return yearDir, openPhoto, dirs
	}
	hasMask := func(v *nsgotest.View) bool {
		return v != nil && v.Style.Effects != nil && v.Style.Effects.Mask != nil
	}

	t.Run("macOS uses progressive blur scroll-under and top fade", func(t *testing.T) {
		app := nsgotest.Start(t, Root, nsgotest.Size(1000, 620), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
		_, openPhoto, dirs := makeManySiblings(t, app)
		app.DropFiles("id:stage", fileURL(openPhoto))
		shown(t, app, "a.png")

		app.Key("b")
		app.WaitFor("id:sidebar-nav-header-overlay", time.Second)
		app.WaitFor("id:sidebar-dir:2026-01-20", time.Second)

		scroll := app.Find("id:sidebar-nav-scroll")
		topEdge := scroll.Scroll.Edges[0]
		if topEdge.Drawn() != core.EdgeEffectSoft {
			t.Fatalf("macOS sidebar-nav-scroll top edge = %v, want EdgeEffectSoft", topEdge.Drawn())
		}
		// Blur band must end at or above the first visible row so the first row
		// stays completely sharp when resting at scrollY == 0.
		scrollTop := scroll.WindowFrame().Origin.Y
		firstRowTop := app.Find("id:sidebar-dir:2026-01-01").WindowFrame().Origin.Y
		if blurBottom := scrollTop + topEdge.Band(); blurBottom > firstRowTop+0.5 {
			t.Fatalf("macOS blur band bottom (%v) overlaps resting first row top (%v)", blurBottom, firstRowTop)
		}
		if hasMask(app.Find("id:sidebar-nav-scroll-wrap")) {
			t.Fatal("macOS sidebar-nav-scroll-wrap should have no mask while resting at top")
		}

		// Scrolling engages the scroll-under fade mask and stretches the
		// blur past the header, so rows soften before they reach it.
		restBand := topEdge.Band()
		app.ScrollTo("id:sidebar-nav-scroll", core.Point{Y: 120})
		app.WaitUntil(time.Second, func() bool {
			return hasMask(app.Find("id:sidebar-nav-scroll-wrap"))
		})
		if band := app.Find("id:sidebar-nav-scroll").Scroll.Edges[0].Band(); band != restBand+sidebarSoftEdgeTail/2 {
			t.Fatalf("macOS blur band scrolled = %v, want %v past its resting %v", band, sidebarSoftEdgeTail/2, restBand)
		}

		// Scrolling back to top clears the mask and pulls the blur back
		// above the first row.
		app.ScrollTo("id:sidebar-nav-scroll", core.Point{Y: 0})
		app.WaitUntil(time.Second, func() bool {
			return !hasMask(app.Find("id:sidebar-nav-scroll-wrap"))
		})
		if band := app.Find("id:sidebar-nav-scroll").Scroll.Edges[0].Band(); band != restBand {
			t.Fatalf("macOS blur band back at rest = %v, want %v", band, restBand)
		}

		// Overflowing Places also gets a scroll-triggered top fade mask.
		uris := make([]string, 0, 10)
		for _, d := range dirs[:10] {
			uris = append(uris, fileURL(d))
		}
		app.DropFiles("id:sidebar-places", uris...)
		app.WaitFor("id:sidebar-pinned:2026-01-10", time.Second)
		if hasMask(app.Find("id:sidebar-places-scroll-wrap")) {
			t.Fatal("sidebar-places-scroll-wrap should have no mask while resting at top")
		}
		app.ScrollTo("id:sidebar-places-scroll", core.Point{Y: 60})
		app.WaitUntil(time.Second, func() bool {
			return hasMask(app.Find("id:sidebar-places-scroll-wrap"))
		})
		app.ScrollTo("id:sidebar-places-scroll", core.Point{Y: 0})
		app.WaitUntil(time.Second, func() bool {
			return !hasMask(app.Find("id:sidebar-places-scroll-wrap"))
		})

		// Parent button in the overlay remains clickable while scrolled.
		app.ScrollTo("id:sidebar-nav-scroll", core.Point{Y: 120})
		app.WaitUntil(time.Second, func() bool {
			return hasMask(app.Find("id:sidebar-nav-scroll-wrap"))
		})
		app.Press("id:sidebar-parent")
		app.WaitUntil(time.Second, func() bool {
			return app.Find("id:nav-folder").Text == "2026"
		})
	})

	for _, tc := range []struct {
		name string
		os   core.OS
	}{
		{name: "Windows", os: core.OSWindows},
		{name: "Linux", os: core.OSLinux},
	} {
		t.Run(tc.name+" uses top alpha fade without blur overlay", func(t *testing.T) {
			app := nsgotest.Start(t, Root, nsgotest.Size(1000, 620), nsgotest.Environment(core.Environment{OS: tc.os, Idiom: core.IdiomDesktop}))
			_, openPhoto, _ := makeManySiblings(t, app)
			app.DropFiles("id:stage", fileURL(openPhoto))
			shown(t, app, "a.png")

			app.Key("b")
			app.WaitFor("id:sidebar-dir:2026-01-20", time.Second)

			if app.Exists("id:sidebar-nav-header-overlay") {
				t.Fatalf("%s should not mount macOS overlay header", tc.name)
			}
			scroll := app.Find("id:sidebar-nav-scroll")
			if got := scroll.Scroll.Edges[0].Drawn(); got != core.EdgeEffectHidden {
				t.Fatalf("%s sidebar-nav-scroll top edge = %v, want EdgeEffectHidden", tc.name, got)
			}
			if hasMask(app.Find("id:sidebar-nav-scroll-wrap")) {
				t.Fatalf("%s sidebar-nav-scroll-wrap should have no mask while resting at top", tc.name)
			}

			app.ScrollTo("id:sidebar-nav-scroll", core.Point{Y: 120})
			app.WaitUntil(time.Second, func() bool {
				return hasMask(app.Find("id:sidebar-nav-scroll-wrap"))
			})

			app.ScrollTo("id:sidebar-nav-scroll", core.Point{Y: 0})
			app.WaitUntil(time.Second, func() bool {
				return !hasMask(app.Find("id:sidebar-nav-scroll-wrap"))
			})
		})
	}
}

func TestSidebarScrollEdgeOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("verifies real macOS sidebar scroll edge rendering: nsgo test -target macos")
	}
	yearDir := filepath.Join(t.TempDir(), "2026")
	var dirs []string
	for i := 1; i <= 20; i++ {
		d := filepath.Join(yearDir, fmt.Sprintf("2026-02-%02d", i))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, d)
	}
	hero := filepath.Join(dirs[6], "photo.png")
	img := image.NewRGBA(image.Rect(0, 0, 800, 540))
	for y := range 540 {
		for x := range 800 {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(42 + 40*x/800),
				G: uint8(78 + 70*(540-y)/540),
				B: uint8(44 + 35*y/540),
				A: 255,
			})
		}
	}
	f, err := os.Create(hero)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	launchPath = hero
	t.Cleanup(func() { launchPath = "" })

	// 1. Native macOS: progressive blur scroll-under + top fade.
	macApp := nsgotest.Start(t, Root, nsgotest.Size(920, 620), nsgotest.Storage(map[string]string{
		"sidebar.shown": persistedJSON(t, true),
	}))
	macApp.WaitUntil(5*time.Second, func() bool {
		vs := macApp.Query("id:photo:photo.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})
	macApp.WaitFor("id:sidebar-nav-header-overlay", 2*time.Second)
	macApp.WaitFor("id:sidebar-dir:2026-02-20", 2*time.Second)
	macApp.Screenshot("sidebar-edge-macos-rest")
	macApp.Scroll("id:sidebar-nav-scroll", 165)
	macApp.WaitUntil(2*time.Second, func() bool {
		v := macApp.Find("id:sidebar-nav-scroll-wrap")
		return v != nil && v.Style.Effects != nil && v.Style.Effects.Mask != nil
	})
	// Wait for macOS eased wheel settle before snapping the screenshot.
	time.Sleep(350 * time.Millisecond)
	macApp.Screenshot("sidebar-edge-macos-scrolled")

	// Verify parent row remains clickable while scrolled.
	macApp.Press("id:sidebar-parent")
	macApp.WaitUntil(2*time.Second, func() bool {
		return macApp.Find("id:nav-folder").Text == "2026"
	})

	// 2. Simulated Windows chrome: scroll-triggered top alpha fade (Option A).
	prevOS := previewOSOverride
	previewOSOverride = core.OSWindows
	t.Cleanup(func() { previewOSOverride = prevOS })

	winApp := nsgotest.Start(t, Root, nsgotest.Size(920, 620), nsgotest.Storage(map[string]string{
		"sidebar.shown": persistedJSON(t, true),
	}))
	winApp.WaitUntil(5*time.Second, func() bool {
		vs := winApp.Query("id:photo:photo.png")
		return len(vs) > 0 && vs[0].Style.Opacity == 1
	})
	winApp.WaitFor("id:sidebar-dir:2026-02-20", 2*time.Second)
	if winApp.Exists("id:sidebar-nav-header-overlay") {
		t.Fatal("Windows preview should use top alpha fade, not macOS blur overlay")
	}
	winApp.Scroll("id:sidebar-nav-scroll", 165)
	winApp.WaitUntil(2*time.Second, func() bool {
		v := winApp.Find("id:sidebar-nav-scroll-wrap")
		return v != nil && v.Style.Effects != nil && v.Style.Effects.Mask != nil
	})
	time.Sleep(350 * time.Millisecond)
	winApp.Screenshot("sidebar-edge-windows-scrolled")
}
