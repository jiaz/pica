package main

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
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
