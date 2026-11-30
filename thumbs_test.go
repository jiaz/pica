package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/exiftest"
)

// folderOf opens the first of n 10×10 photos, a.png on, in a window of
// w×h points.
func folderOf(t *testing.T, n int, w, h core.Points) *nsgotest.App {
	t.Helper()
	app := nsgotest.Start(t, Root, nsgotest.Size(w, h))
	sizes := make([]image.Point, n)
	for i := range sizes {
		sizes[i] = image.Pt(10, 10)
	}
	dir := photos(t, app, sizes...)
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")
	return app
}

func TestFilmstripGoesToThePressedPhoto(t *testing.T) {
	app := folderOf(t, 5, 600, 400)
	if app.Exists("id:filmstrip") {
		t.Fatal("the filmstrip shows before it's asked for")
	}
	app.Key("t")
	app.WaitFor("id:filmstrip >> label:e.png", time.Second)
	app.Press("id:filmstrip >> label:c.png")
	shown(t, app, "c.png")
	// The photo fits above the strip.
	strip := app.Find("id:filmstrip").Frame
	if f := frameOf(app, "c.png"); f.Origin.Y+f.Size.Height > strip.Origin.Y {
		t.Fatalf("photo %+v runs under the strip at y %v", f, strip.Origin.Y)
	}
	app.Key("t")
	app.WaitForGone("id:filmstrip", time.Second)
}

func TestGridMovesByRowsAndOpensThePhoto(t *testing.T) {
	// 760 points fit 4 columns of at least 168 and their gaps.
	app := folderOf(t, 10, 760, 500)
	app.Key("g")
	app.WaitFor("id:grid >> label:j.png", time.Second)
	app.Key("down")
	app.Key("right")
	app.Key("enter")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "f.png") // a, down a row of 4 to e, then f

	app.Key("g")
	app.WaitFor("id:grid", time.Second)
	app.Key("escape")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "f.png")

	app.Key("g")
	app.WaitFor("id:grid >> label:b.png", time.Second)
	app.DoublePress("id:grid >> label:b.png")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "b.png")
}

func TestGridSwitchesFoldersCleanlyWithoutHiddenFilmstrip(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(960, 600), nsgotest.Idiom(core.IdiomDesktop))
	_, hokkaido, kyoto, _, _ := albumTree(t, app)

	app.DropFiles("id:stage", fileURL(filepath.Join(kyoto, "k1.png")))
	shown(t, app, "k1.png")

	// Turn on both sidebar and filmstrip, then switch to Grid view.
	app.Key("b")
	app.WaitFor("id:sidebar-dir:Hokkaido", time.Second)
	app.Key("t")
	app.WaitFor("id:filmstrip", time.Second)
	app.Key("g")
	app.WaitFor("id:grid >> label:k1.png", time.Second)
	if app.Exists("id:filmstrip") {
		t.Fatal("filmstrip should unmount while grid view covers it")
	}

	// Switch to Hokkaido directly while staying in Grid view.
	app.Press("id:sidebar-dir:Hokkaido")
	app.WaitFor("id:grid >> label:h1.png", time.Second)
	if app.Exists("id:photo:h1.png") {
		t.Fatal("unloaded stage photo should not mount behind the grid")
	}

	// Opening the photo from the new folder's grid shows it cleanly.
	app.DoublePress("id:grid >> label:h1.png")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "h1.png")
	app.WaitFor("id:filmstrip", time.Second)
	_ = hokkaido
}

func TestColumns(t *testing.T) {
	for _, c := range []struct {
		width float64
		want  int
	}{{100, 1}, {360, 2}, {700, 3}, {760, 4}, {1200, 6}} {
		if got := columns(c.width); got != c.want {
			t.Errorf("columns(%v) = %d, want %d", c.width, got, c.want)
		}
	}
}

func TestShouldAnimateStripScroll(t *testing.T) {
	cases := []struct {
		name       string
		sameFolder bool
		dt         time.Duration
		delta      int
		want       bool
	}{
		{"deliberate single step right", true, 250 * time.Millisecond, 1, true},
		{"deliberate short click left", true, 300 * time.Millisecond, -4, true},
		{"rapid key repeat snaps", true, 33 * time.Millisecond, 1, false},
		{"large jump snaps", true, time.Second, 10, false},
		{"folder switch snaps", false, time.Second, 0, false},
	}
	for _, c := range cases {
		if got := shouldAnimateStripScroll(c.sameFolder, c.dt, c.delta); got != c.want {
			t.Errorf("%s: shouldAnimateStripScroll(%v, %v, %d) = %v, want %v", c.name, c.sameFolder, c.dt, c.delta, got, c.want)
		}
	}
}

func TestGridToSingleShowsCachedThumbnailPlaceholderUntilFullResLoads(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("checks placeholder visibility before full-resolution load finishes")
	}
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 640, 480)), nil); err != nil {
		t.Fatal(err)
	}
	rawBytes := exiftest.TIFFWithJPEG(buf.Bytes(), 1)
	names := []string{"a.arw", "b.arw", "c.arw", "d.arw", "e.arw", "f.arw"}
	app := nsgotest.Start(t, Root, nsgotest.Size(760, 500))
	app.ImageSizes = map[string]core.Size{}
	for _, name := range names {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, rawBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		app.ImageSizes[fileURL(p)] = core.Size{Width: 640, Height: 480}
	}

	// Open a.arw, switch to Grid, and wait for f.arw's grid thumbnail to cache in memory.
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.arw")))
	shown(t, app, "a.arw")
	app.Key("g")
	app.WaitFor("id:grid >> label:f.arw", time.Second)
	// Wait briefly for the background worker to populate f.arw's grid thumbnail.
	time.Sleep(150 * time.Millisecond)
	app.Settle()

	// Double-clicking f.arw closes the grid, clears stale a.arw, and immediately
	// displays f.arw's cached thumbnail placeholder while full-res f.arw decodes.
	app.DoublePress("id:grid >> label:f.arw")
	app.WaitForGone("id:grid", time.Second)
	app.WaitFor("id:stage-placeholder", time.Second)
	if v := app.WaitFor("id:photo:f.arw", time.Second); v.Style.Opacity != 0 {
		t.Fatalf("f.arw full-res opacity = %v before load, want 0", v.Style.Opacity)
	}
	if app.Exists("id:photo:a.arw") {
		t.Fatal("stale a.arw should not stay mounted over the stage after leaving grid for f.arw")
	}

	// Once full-res f.arw loads, it reveals at Opacity 1 and the placeholder unmounts.
	load(app, "f.arw")
	shown(t, app, "f.arw")
	app.WaitForGone("id:stage-placeholder", time.Second)
}

func TestScrubSettleKeepsThumbnailPlaceholderWithoutFlippingToOldPhoto(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("checks placeholder state during scrub settle before full-res load finishes")
	}
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 640, 480)), nil); err != nil {
		t.Fatal(err)
	}
	rawBytes := exiftest.TIFFWithJPEG(buf.Bytes(), 1)
	names := []string{"a.arw", "b.arw", "c.arw", "d.arw", "e.arw", "f.arw"}
	app := nsgotest.Start(t, Root, nsgotest.Size(760, 500))
	app.ImageSizes = map[string]core.Size{}
	for _, name := range names {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, rawBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		app.ImageSizes[fileURL(p)] = core.Size{Width: 640, Height: 480}
	}

	// Open a.arw and turn on the filmstrip so thumbnails cache in memory.
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.arw")))
	shown(t, app, "a.arw")
	app.Key("t")
	app.WaitFor("id:filmstrip >> label:f.arw", time.Second)
	time.Sleep(150 * time.Millisecond)
	app.Settle()

	// Sweep rapidly from a.arw to f.arw (5 fast right steps).
	for range 5 {
		app.Key("right")
	}
	// During scrubbing, f.arw's cached thumbnail shows and old a.arw is dropped.
	app.WaitFor("id:stage-placeholder", time.Second)
	if app.Exists("id:photo:a.arw") {
		t.Fatal("old a.arw should not stay mounted once scrub thumbnail took over")
	}

	// After the 120ms scrub settle timer fires, f.arw mounts at Opacity 0 while
	// stage-placeholder stays visible (never flipping back to a.arw).
	if v := app.WaitFor("id:photo:f.arw", time.Second); v.Style.Opacity != 0 {
		t.Fatalf("f.arw opacity = %v before load, want 0", v.Style.Opacity)
	}
	if !app.Exists("id:stage-placeholder") {
		t.Fatal("stage-placeholder disappeared before full-res f.arw loaded")
	}
	if app.Exists("id:photo:a.arw") {
		t.Fatal("old a.arw flipped back onto the stage after scrub settle")
	}

	load(app, "f.arw")
	shown(t, app, "f.arw")
	app.WaitForGone("id:stage-placeholder", time.Second)
}
