package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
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
	sidebar := app.WaitFor("id:sidebar", time.Second).Frame
	app.WaitFor("id:sidebar-navigation", time.Second)
	app.WaitFor("id:sidebar-parent", time.Second)
	app.WaitFor("id:sidebar-dir:Hokkaido", time.Second)
	app.WaitFor("id:sidebar-dir:Kyoto", time.Second)
	app.WaitFor("id:sidebar-dir:Osaka", time.Second)
	app.WaitFor("id:sidebar-child:Day1", time.Second)
	// Places sits above Navigation in the sidebar.
	placesY := app.WaitFor("id:sidebar-places", time.Second).Frame.Origin.Y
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

func TestSidebarToggleMovesBetweenHeaderAndWindowControls(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("sets simulated macOS title-bar insets")
	}
	windowX := func(v *nsgotest.View) core.Points {
		x := v.Frame.Origin.X
		for p := v.Parent; p != nil; p = p.Parent {
			x += p.Frame.Origin.X
		}
		return x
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

	// Closed: toggle sits right of the traffic lights and left of nav-pill.
	closedToggle := app.Find("id:sidebar-toggle")
	toggleX := windowX(closedToggle)
	if toggleX < 78 {
		t.Fatalf("closed sidebar-toggle x=%v overlaps traffic lights ending at 78", toggleX)
	}
	navX := windowX(app.Find("id:nav-pill"))
	if navX < toggleX+closedToggle.Frame.Size.Width {
		t.Fatalf("nav-pill x=%v overlaps closed sidebar-toggle (x=%v, w=%v)", navX, toggleX, closedToggle.Frame.Size.Width)
	}

	// Open: toggle moves inside the sidebar header on its right side, clear of traffic lights.
	app.Press("id:sidebar-toggle")
	sidebar := app.WaitFor("id:sidebar", time.Second).Frame
	openToggle := app.WaitFor("id:sidebar-header >> id:sidebar-toggle", time.Second)
	openToggleX := windowX(openToggle)
	if openToggleX < 78 || openToggleX+openToggle.Frame.Size.Width > sidebar.Origin.X+sidebar.Size.Width {
		t.Fatalf("open sidebar-toggle x=%v (w=%v) outside sidebar header [78, %v]", openToggleX, openToggle.Frame.Size.Width, sidebar.Origin.X+sidebar.Size.Width)
	}
	if app.Exists("id:sidebar-toggle-bar") {
		t.Fatal("closed sidebar toggle bar should not mount while sidebar is open")
	}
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

func TestWindowsTopScrimAndInfoInset(t *testing.T) {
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

	// Windows: right-side system caption buttons sit over a full-bleed stage
	// with a soft top scrim on single photos, and the info panel clears them.
	win := nsgotest.Start(t, Root,
		nsgotest.Size(1000, 640),
		nsgotest.Environment(core.Environment{
			OS:       core.OSWindows,
			Idiom:    core.IdiomDesktop,
			TitleBar: core.Edges{Top: windowsTitleBarHeight, Right: 138},
		}),
	)
	if win.Exists("id:top-scrim") {
		t.Fatal("top-scrim should not mount on an empty stage")
	}
	dir := photos(t, win, image.Pt(800, 600))
	win.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, win, "a.png")

	if y := windowY(win.Find("id:stage")); y != 0 {
		t.Fatalf("stage top y=%v, want 0 (edge-to-edge photo)", y)
	}
	scrim := win.WaitFor("id:top-scrim", time.Second)
	if scrim.Frame.Origin.Y != 0 || scrim.Frame.Size.Height != topScrimHeight {
		t.Fatalf("top-scrim frame = %+v, want y=0 h=%v", scrim.Frame, topScrimHeight)
	}

	// Grid view already sits on a dark canvas, so the scrim hides.
	win.Key("g")
	win.WaitFor("id:grid", time.Second)
	win.WaitForGone("id:top-scrim", time.Second)
	win.Key("g")
	win.WaitFor("id:top-scrim", time.Second)

	// Info panel stays full-height but offsets its heading below the 36pt caption buttons.
	win.Key("i")
	win.WaitFor("id:info", time.Second)
	if y := windowY(win.Find("id:info")); y != 0 {
		t.Fatalf("info panel top y=%v, want 0", y)
	}
	if nameY := windowY(win.Find("id:info-name")); nameY < windowsTitleBarHeight {
		t.Fatalf("info-name y=%v overlaps %vpt Windows caption buttons", nameY, windowsTitleBarHeight)
	}

	// macOS: traffic lights are on the left (Right == 0), so no top scrim mounts
	// and the info panel keeps its standard 16pt top padding.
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
	if mac.Exists("id:top-scrim") {
		t.Fatal("top-scrim should not mount on macOS")
	}
	mac.Key("i")
	mac.WaitFor("id:info", time.Second)
	if nameY := windowY(mac.Find("id:info-name")); nameY >= windowsTitleBarHeight {
		t.Fatalf("macOS info-name y=%v should keep standard 16pt top inset", nameY)
	}
}
