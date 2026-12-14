package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/rawengine/rawenginetest"
)

// TestMain gives the platform the main thread under nsgo test -target.
// Headless, the viewer sees no volumes unless a test hands it some
// (useFakeVolumes), whatever this computer has mounted.
func TestMain(m *testing.M) {
	// The fake cards the -target macos tests attach are hidden from Finder.
	cardwatch.HiddenCards = true
	if nsgotest.Target() == "" {
		watchVolumes = func(report func([]cardwatch.Volume)) (func(), error) {
			report(nil)
			return func() {}, nil
		}
	}
	// libpica_raw reads a photo's EXIF; the tests that read it require it.
	_ = rawenginetest.Ready()
	nsgotest.Main(m)
}

// photos writes PNGs of the given sizes into a new folder, named a.png,
// b.png and so on, and returns the folder. Headless, app's platform reads
// the sizes it is given rather than the files.
func photos(t *testing.T, app *nsgotest.App, sizes ...image.Point) string {
	t.Helper()
	dir := t.TempDir()
	if app.ImageSizes == nil {
		app.ImageSizes = map[string]core.Size{}
	}
	for i, s := range sizes {
		img := image.NewRGBA(image.Rect(0, 0, s.X, s.Y))
		for p := range len(img.Pix) / 4 {
			img.Pix[p*4], img.Pix[p*4+3] = uint8(40*i), 255
		}
		img.Set(0, 0, color.White)
		path := filepath.Join(dir, string(rune('a'+i))+".png")
		app.ImageSizes[fileURL(path)] = core.Size{Width: core.Points(s.X), Height: core.Points(s.Y)}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	return dir
}

// shown waits until photo name is the one on screen. Headless, where
// nothing decodes, it first reports the photo's picture loaded, as a
// platform does once it decodes it: until then the photo before it stays.
func shown(t *testing.T, app *nsgotest.App, name string) {
	t.Helper()
	wait := 2 * time.Second
	if nsgotest.Target() == "" {
		app.WaitFor("id:photo:"+name, wait)
		load(app, name)
	} else {
		// Software decoding 36 MP HEIC wallpapers on virtualized macOS CI
		// runners takes ~2.5-4s, so match showLoaded's 10s target timeout.
		wait = 10 * time.Second
	}
	app.WaitUntil(wait, func() bool {
		v := app.Query("id:photo:" + name)
		return len(v) == 1 && v[0].Style.Opacity == 1
	})
}

// load reports photo name's picture loaded, as the platform does once it
// decodes it; headless nothing decodes.
// titled waits for the main window's title to be title, which follows the
// current photo a frame after it changes (followTitle).
func titled(t *testing.T, app *nsgotest.App, title string) {
	t.Helper()
	app.WaitUntil(2*time.Second, func() bool { return app.Title == title })
}

func load(app *nsgotest.App, name string) {
	size := core.Size{Width: 10, Height: 10}
	for uri, s := range app.ImageSizes {
		if strings.HasSuffix(uri, "/"+name) {
			size = s
		}
	}
	app.Load("id:photo:"+name, size)
}

func TestEmptyWindowOffersToOpen(t *testing.T) {
	app := nsgotest.Start(t, Root)
	app.Surface("title:Pica")
	app.Find("text:Open a photo")
	app.Find("role:button Open…")
	app.Find("role:button Open Folder…")
}

func TestOpenFolderShowsItsFirstPhoto(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("a real platform shows its own folder picker, which the test can't answer")
	}
	app := nsgotest.Start(t, Root)
	dir := photos(t, app, image.Pt(400, 300), image.Pt(300, 400))
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory {
		return []core.Directory{{Name: filepath.Base(dir), Path: dir}}
	}
	app.Press("role:button Open Folder…")
	shown(t, app, "a.png")
	if n := len(app.DirectoryPicks); n != 1 {
		t.Fatalf("folder picks = %d, want 1", n)
	}
}

func TestDroppedPhotoShowsFittedAndArrowsMoveThroughFolder(t *testing.T) {
	app := nsgotest.Start(t, Root, stageSize400)
	dir := photos(t, app, image.Pt(800, 400), image.Pt(400, 800), image.Pt(100, 50), image.Pt(60, 60))
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "b.png")))
	// It mounts at once to decode, hidden, at the stage's size.
	if v := app.WaitFor("id:photo:b.png", time.Second); v.Style.Opacity != 0 || v.Frame.Size.Width != 400 {
		t.Fatalf("b.png before its picture loaded: opacity %v, frame %+v; want hidden at the stage's size", v.Style.Opacity, v.Frame)
	}
	if app.Exists("id:photo:a.png") {
		t.Fatal("a neighbor mounted before the photo loaded")
	}
	load(app, "b.png")

	// A tall photo fits the window's height, centered across it.
	f := app.Find("id:photo:b.png").Frame
	if f.Size.Height != 400 || f.Size.Width != 200 || f.Origin.X != 100 {
		t.Fatalf("b.png's frame = %+v, want 200×400 at x 100", f)
	}
	// Once it shows, its neighbors are laid out under it, hidden.
	if v := app.WaitFor("id:photo:a.png", time.Second); v.Style.Opacity != 0 {
		t.Fatalf("a.png's opacity = %v, want 0", v.Style.Opacity)
	}

	titled(t, app, "b.png") // the window's title is the photo's name

	app.Key("right")
	shown(t, app, "c.png")
	titled(t, app, "c.png")
	app.Key("end")
	shown(t, app, "d.png")
	app.Key("right") // the last photo stays
	shown(t, app, "d.png")
	app.Key("home")
	shown(t, app, "a.png")
	app.Key("space")
	shown(t, app, "b.png")
	app.Key("shift+space")
	shown(t, app, "a.png")
}

func TestPhotosAreNeverBlownUpWhenFitting(t *testing.T) {
	app := nsgotest.Start(t, Root, stageSize400)
	dir := photos(t, app, image.Pt(100, 50))
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")
	f := app.Find("id:photo:a.png").Frame
	// One photo pixel per screen pixel at most: at most 100 points wide
	// at 1x, 50 at 2x.
	if f.Size.Width > 100 || f.Size.Width*2 != f.Size.Height*4 {
		t.Fatalf("a.png's frame = %+v, want at most 100×50 and 2:1", f)
	}
}

func TestFolderWithoutPhotosSaysSo(t *testing.T) {
	dir := t.TempDir()
	app := nsgotest.Start(t, Root)
	app.DropFiles("id:stage", fileURL(dir))
	app.WaitFor("text:There are no photos in “"+filepath.Base(dir)+"”.", time.Second)
}

func TestBrokenPhotoSaysSo(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.jpg"), []byte("not a jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, Root)
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "broken.jpg")))
	// Headless nothing decodes: report the load of no picture.
	app.WaitFor("id:photo:broken.jpg", time.Second)
	app.Load("id:photo:broken.jpg", core.Size{})
	app.WaitFor("text:Pica can't show “broken.jpg”.", 2*time.Second)
}

func TestFirstPathSkipsFlags(t *testing.T) {
	dir := t.TempDir()
	if got := firstPath([]string{"-NSDocumentRevisionsDebugMode", "YES", "--nsgo-lang=en", dir}); got != dir {
		t.Fatalf("firstPath = %q, want %q", got, dir)
	}
	if got := firstPath([]string{"-flag", "/no/such/file"}); got != "" {
		t.Fatalf("firstPath = %q, want none", got)
	}
}

func TestFileURLRoundTrips(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a photo #1.jpg")
	if got := pathOf(fileURL(p)); got != p {
		t.Fatalf("pathOf(fileURL(%q)) = %q", p, got)
	}
}

// frameOf returns where photo name shows in the stage.
func frameOf(app *nsgotest.App, name string) core.Bounds {
	return app.Find("id:photo:" + name).Frame
}

// zoomed opens a 2000×1000 photo a.png, with b.png after it, in a
// 400×400 window, fitted at 400×200.
// stageSize400 opens the window 400 points wide and as tall as a 400×400
// stage under the macOS top bar.
var stageSize400 = nsgotest.Size(400, 400+titleBarHeight)

func zoomed(t *testing.T) *nsgotest.App {
	t.Helper()
	app := nsgotest.Start(t, Root, stageSize400)
	dir := photos(t, app, image.Pt(2000, 1000), image.Pt(2000, 1000))
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")
	if f := frameOf(app, "a.png"); f.Size.Width != 400 || f.Size.Height != 200 {
		t.Fatalf("fitted frame = %+v, want 400×200", f)
	}
	return app
}

func fitted(t *testing.T, app *nsgotest.App, name string) {
	t.Helper()
	if f := frameOf(app, name); f.Size.Width != 400 || f.Origin.X != 0 || f.Origin.Y != 100 {
		t.Fatalf("%s's frame = %+v, want fitted at 400×200", name, f)
	}
}

func TestZoomKeysAndDoubleClick(t *testing.T) {
	app := zoomed(t)
	ratio := float32(app.Find("id:stage").Frame.Size.Width) / 400 // 1 headless
	_ = ratio

	app.Key("1")
	actual := frameOf(app, "a.png")
	if actual.Size.Width <= 400 || actual.Size.Width != 2*actual.Size.Height || actual.Origin.X != (400-actual.Size.Width)/2 {
		t.Fatalf("actual size frame = %+v, want 2:1, wider than the window, centered", actual)
	}
	app.Key("0")
	fitted(t, app, "a.png")

	app.DoublePress("id:stage")
	if f := frameOf(app, "a.png"); f.Size != actual.Size {
		t.Fatalf("double click: frame = %+v, want actual size %+v", f, actual.Size)
	}
	app.DoublePress("id:stage")
	fitted(t, app, "a.png")

	app.Key("=")
	if f := frameOf(app, "a.png"); f.Size.Width <= 400 {
		t.Fatalf("zoom in: frame = %+v, want wider than the fit", f)
	}
	app.Key("-")
	fitted(t, app, "a.png")

	// The next photo shows fitted, whatever the last one's zoom.
	app.Key("1")
	app.Key("right")
	shown(t, app, "b.png")
	fitted(t, app, "b.png")
}

func TestPinchZoomsAroundTheFingersAndDragPans(t *testing.T) {
	app := zoomed(t)
	app.Pinch("id:stage", 1.5, 2)
	f := frameOf(app, "a.png")
	if f.Size.Width != 800 || f.Origin.X != -200 || f.Origin.Y != 0 {
		t.Fatalf("pinched to 2x at the center: frame = %+v, want 800×400 at -200, 0", f)
	}
	app.Pan("id:stage", core.Point{X: 50}, core.Point{X: 100})
	if f := frameOf(app, "a.png"); f.Origin.X != -100 {
		t.Fatalf("dragged right 100: frame = %+v, want x -100", f)
	}
	app.Pan("id:stage", core.Point{X: 1000})
	if f := frameOf(app, "a.png"); f.Origin.X != 0 {
		t.Fatalf("dragged far right: frame = %+v, want x 0, no gap", f)
	}
	app.Pinch("id:stage", 0.5, 0.2)
	fitted(t, app, "a.png")
}

func TestCommandScrollZoomsAndScrollPans(t *testing.T) {
	app := zoomed(t)
	app.Wheel("id:stage", core.Point{Y: 40}, core.Modifiers{})
	fitted(t, app, "a.png") // a fitted photo doesn't scroll

	app.Wheel("id:stage", core.Point{Y: 200}, core.Modifiers{Platform: true})
	f := frameOf(app, "a.png")
	if f.Size.Width <= 400 {
		t.Fatalf("Command+scroll: frame = %+v, want zoomed in", f)
	}
	app.Wheel("id:stage", core.Point{X: -30}, core.Modifiers{})
	if g := frameOf(app, "a.png"); g.Origin.X != f.Origin.X-30 {
		t.Fatalf("scroll left 30: x = %v, want %v", g.Origin.X, f.Origin.X-30)
	}
	app.Wheel("id:stage", core.Point{Y: -1000}, core.Modifiers{Platform: true})
	fitted(t, app, "a.png")
}

func TestJumpKeepsTheLastPhotoUntilTheNextDecodes(t *testing.T) {
	app := folderOf(t, 10, 400, 400) // a.png shows
	app.Key("end")
	// j.png is mounted to decode, hidden; a.png stays on screen.
	if v := app.WaitFor("id:photo:j.png", time.Second); v.Style.Opacity != 0 {
		t.Fatalf("j.png shows before its picture loaded (opacity %v)", v.Style.Opacity)
	}
	if v := app.Find("id:photo:a.png"); v.Style.Opacity != 1 {
		t.Fatalf("a.png left the screen before j.png could show (opacity %v)", v.Style.Opacity)
	}
	titled(t, app, "j.png")
	load(app, "j.png")
	shown(t, app, "j.png")
	app.WaitForGone("id:photo:a.png", time.Second)
}

func TestDirectionalPrefetchLeansTowardTravelDirection(t *testing.T) {
	app := nsgotest.Start(t, Root, stageSize400)
	sizes := make([]image.Point, 8)
	for i := range sizes {
		sizes[i] = image.Pt(10, 10)
	}
	dir := photos(t, app, sizes...) // a.png .. h.png

	// Opening in the middle (d.png, index 3) starts neutral: symmetric [b..f].
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "d.png")))
	shown(t, app, "d.png")
	app.WaitFor("id:photo:b.png", time.Second)
	app.WaitFor("id:photo:f.png", time.Second)
	if app.Exists("id:photo:a.png") || app.Exists("id:photo:g.png") {
		t.Fatal("initial neutral open should mount symmetric [-2, +2]")
	}

	// Stepping forward (d -> e, index 4) shifts the 5-photo window to [d..h]:
	// 3 photos ahead (f, g, h) and 1 behind (d).
	app.Key("right")
	shown(t, app, "e.png")
	app.WaitFor("id:photo:h.png", time.Second)
	app.WaitForGone("id:photo:c.png", time.Second)
	if !app.Exists("id:photo:d.png") {
		t.Fatal("d.png (1 behind) should remain mounted")
	}

	// Stepping backward (e -> d, index 3) shifts the window to [a..e]:
	// 3 photos ahead backward (c, b, a) and 1 behind (e).
	app.Key("left")
	shown(t, app, "d.png")
	app.WaitFor("id:photo:a.png", time.Second)
	app.WaitForGone("id:photo:f.png", time.Second)
	if !app.Exists("id:photo:e.png") {
		t.Fatal("e.png (1 behind when going backward) should remain mounted")
	}
}

func TestWindowKeepsDecodedNeighborsWhileJumping(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("checks exact intermediate window state before load completes")
	}
	app := nsgotest.Start(t, Root, stageSize400)
	sizes := make([]image.Point, 10)
	for i := range sizes {
		sizes[i] = image.Pt(10, 10)
	}
	dir := photos(t, app, sizes...) // a.png .. j.png

	// Open at b.png (index 1) and decode its neutral window [a, b, c, d].
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "b.png")))
	shown(t, app, "b.png")
	for _, name := range []string{"a.png", "c.png", "d.png"} {
		app.WaitFor("id:photo:"+name, time.Second)
		load(app, name)
	}

	// Jump forward to e.png (index 4), which is NOT yet loaded.
	// New directional window is [d, e, f, g, h]: d.png is already decoded and
	// must stay mounted, while unloaded f.png must wait until e.png loads.
	app.Key("t")
	app.WaitFor("id:filmstrip >> label:e.png", time.Second)
	app.Press("id:filmstrip >> label:e.png")
	if v := app.WaitFor("id:photo:e.png", time.Second); v.Style.Opacity != 0 {
		t.Fatalf("e.png opacity = %v before load, want 0", v.Style.Opacity)
	}
	if !app.Exists("id:photo:d.png") {
		t.Fatal("already-decoded neighbor d.png was unmounted while e.png loaded")
	}
	if app.Exists("id:photo:f.png") {
		t.Fatal("unloaded neighbor f.png mounted before e.png finished loading")
	}
	if v := app.Find("id:photo:b.png"); v.Style.Opacity != 1 {
		t.Fatalf("previous photo b.png opacity = %v, want 1", v.Style.Opacity)
	}

	load(app, "e.png")
	shown(t, app, "e.png")
	app.WaitFor("id:photo:h.png", time.Second)
}

// TestNeighborsWaitForTheFilmstrip keeps photos not decoded yet off the stage
// while filmstrip cells wait for their thumbnails, so the strip's small reads
// go first, and decodes them once the cells have them.
func TestNeighborsWaitForTheFilmstrip(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("holds a cell's thumbnail back, as only a headless test can")
	}
	var v *viewer
	onViewerCreated = func(nv *viewer) { v = nv }
	t.Cleanup(func() { onViewerCreated = nil })
	app := nsgotest.Start(t, Root, stageSize400)
	sizes := make([]image.Point, 6)
	for i := range sizes {
		sizes[i] = image.Pt(10, 10)
	}
	dir := photos(t, app, sizes...) // a.png .. f.png

	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "c.png")))
	shown(t, app, "c.png")
	load(app, "b.png")
	app.WaitFor("id:photo:e.png", time.Second)

	// The filmstrip opens with its thumbnail workers held, so its cells wait.
	app.Post(func() { v.src.setOpening(true) })
	app.Key("t")
	app.WaitFor("id:filmstrip >> label:f.png", time.Second)
	app.WaitForGone("id:photo:e.png", time.Second)
	if app.Exists("id:photo:d.png") || app.Exists("id:photo:a.png") {
		t.Fatal("neighbors not decoded yet stayed on the stage while filmstrip cells waited")
	}
	if !app.Exists("id:photo:c.png") || !app.Exists("id:photo:b.png") {
		t.Fatal("the current photo and a decoded neighbor should stay on the stage")
	}

	app.Post(func() { v.src.setOpening(false) })
	app.WaitFor("id:photo:e.png", time.Second)
	app.WaitFor("id:photo:a.png", time.Second)
}

func TestRapidKeySweepDefersIntermediateFullResStageLoads(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("checks debounced stage mounting before settle timer fires")
	}
	app := folderOf(t, 10, 400, 400) // a.png shown; b..j unloaded
	// Sweep rapidly across 6 unloaded photos (simulating holding Right arrow).
	for range 6 {
		app.Key("right")
	}
	// Intermediate photos past the first two rapid steps must not mount while
	// sweeping, avoiding a flood of stale full-res downloads.
	if app.Exists("id:photo:e.png") || app.Exists("id:photo:f.png") || app.Exists("id:photo:g.png") {
		t.Fatal("intermediate full-res stage photos mounted during rapid key sweep")
	}
	// Once key repeat stops and the settle timer fires, only the landing photo mounts.
	if v := app.WaitFor("id:photo:g.png", time.Second); v.Style.Opacity != 0 {
		t.Fatalf("g.png opacity = %v before load, want 0", v.Style.Opacity)
	}
	if app.Exists("id:photo:e.png") {
		t.Fatal("skipped intermediate photo e.png should never have mounted")
	}
	load(app, "g.png")
	shown(t, app, "g.png")
}
