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
	strip := app.Find("id:filmstrip").WindowFrame()
	if f := app.Find("id:photo:c.png").WindowFrame(); f.Origin.Y+f.Size.Height > strip.Origin.Y {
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

	// Pressing Up on the first row or Down on the last row must not slide selection sideways.
	app.Key("g")
	app.WaitFor("id:grid >> label:b.png", time.Second)
	app.Key("right") // c.png (row 0, col 2)
	app.Key("up")    // already on first row -> stays on c.png
	app.Key("enter")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "c.png")

	app.Key("g")
	app.WaitFor("id:grid >> label:i.png", time.Second)
	app.Press("id:grid >> label:i.png") // index 8 (row 2, col 0; last row is [i.png, j.png])
	app.Key("down")                     // already on last row -> stays on i.png
	app.Key("enter")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "i.png")
}

func TestGridStaysBuiltWhileHiddenUntilAnotherFolderOpens(t *testing.T) {
	var v *viewer
	onViewerCreated = func(nv *viewer) { v = nv }
	t.Cleanup(func() { onViewerCreated = nil })
	app := folderOf(t, 10, 760, 500)
	gridCells := func() int {
		v.src.mu.Lock()
		defer v.src.mu.Unlock()
		if !v.src.gridVisActive {
			return -1
		}
		return len(v.src.gridVisible)
	}

	app.Key("g")
	app.WaitFor("id:grid >> label:j.png", time.Second)
	if n := gridCells(); n <= 0 {
		t.Fatalf("the grid shows %d cells to the thumbnail workers, want them all", n)
	}
	app.Key("g")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "a.png")
	if n := len(app.QueryMounted("id:grid")); n != 1 {
		t.Fatalf("%d grids built once hidden, want 1 kept", n)
	}
	if n := gridCells(); n != 0 {
		t.Fatalf("the hidden grid shows %d cells to the thumbnail workers, want none", n)
	}

	// Its keys rest while it is hidden: Return doesn't show it again, nor do
	// Up and Down move by its rows.
	app.Key("enter")
	app.Key("down")
	app.Settle()
	if app.Exists("id:grid") {
		t.Fatal("Return showed the hidden grid")
	}
	shown(t, app, "a.png")

	// Shown again, it is the same grid, its cells shown to the workers again.
	app.Key("g")
	app.WaitFor("id:grid >> label:j.png", time.Second)
	if n := gridCells(); n <= 0 {
		t.Fatalf("the grid shown again shows %d cells to the thumbnail workers", n)
	}
	app.Key("down")
	app.Key("enter")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "e.png")

	// Another folder takes it down.
	other := photos(t, app, image.Pt(10, 10), image.Pt(10, 10))
	app.DropFiles("id:stage", fileURL(filepath.Join(other, "b.png")))
	shown(t, app, "b.png")
	if n := len(app.QueryMounted("id:grid")); n != 0 {
		t.Fatalf("%d grids built after another folder opened, want none", n)
	}
	app.Key("g")
	app.WaitFor("id:grid >> label:a.png", time.Second)
	if app.Exists("id:grid >> label:j.png") {
		t.Fatal("the grid shows the folder before")
	}
}

func TestHiddenGridKeepsItsSizeAndShowsAtTheWindowsNewOne(t *testing.T) {
	var mountedCols []int
	onGridListMount = func(cols int) { mountedCols = append(mountedCols, cols) }
	t.Cleanup(func() { onGridListMount = nil })
	gridWidth := func(app *nsgotest.App) core.Points {
		t.Helper()
		grids := app.QueryMounted("id:grid")
		if len(grids) != 1 {
			t.Fatalf("%d grids built, want 1", len(grids))
		}
		return grids[0].Frame.Size.Width
	}

	// 760×500 fits 4 columns, 1360×500 fits 7.
	app := folderOf(t, 24, 760, 500)
	app.Key("g")
	app.WaitFor("id:grid >> label:a.png", time.Second)
	app.Key("g")
	app.WaitForGone("id:grid", time.Second)

	// Resized while hidden, the grid keeps its size and its columns, so none
	// of it is laid out again.
	for _, w := range []core.Points{940, 1120, 1360} {
		app.Resize(w, 500)
		app.Advance(30 * time.Millisecond)
	}
	app.Advance(time.Second)
	if w := gridWidth(app); w != 760 {
		t.Fatalf("the hidden grid is %vpt wide after the window grew, want the 760 it showed at", w)
	}
	if len(mountedCols) != 1 {
		t.Fatalf("grid lists built = %v, want only the first [4]", mountedCols)
	}

	// Shown, it takes the window's width and its column count at once.
	app.Key("g")
	app.WaitFor("id:grid >> label:a.png", time.Second)
	if w := gridWidth(app); w != 1360 {
		t.Fatalf("the grid shown again is %vpt wide, want 1360", w)
	}
	if len(mountedCols) != 2 || mountedCols[1] != 7 {
		t.Fatalf("grid lists built = %v, want [4 7]", mountedCols)
	}
	a := app.Find("id:grid >> label:a.png").Frame.Size
	if absPoints(a.Width-a.Height) > 1 {
		t.Fatalf("cell not square after showing at the new width: %+v", a)
	}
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

func TestShouldAnimateGridScroll(t *testing.T) {
	cases := []struct {
		name       string
		sameFolder bool
		dt         time.Duration
		rowDelta   int
		want       bool
	}{
		{"deliberate single row down", true, 250 * time.Millisecond, 1, true},
		{"deliberate two rows up", true, 300 * time.Millisecond, -2, true},
		{"rapid key repeat snaps", true, 33 * time.Millisecond, 1, false},
		{"large row jump snaps", true, time.Second, 5, false},
		{"folder switch snaps", false, time.Second, 1, false},
	}
	for _, c := range cases {
		if got := shouldAnimateGridScroll(c.sameFolder, c.dt, c.rowDelta); got != c.want {
			t.Errorf("%s: shouldAnimateGridScroll(%v, %v, %d) = %v, want %v", c.name, c.sameFolder, c.dt, c.rowDelta, got, c.want)
		}
	}
}

func TestGridMetricsRevealAndInitialOffset(t *testing.T) {
	m := gridMetrics{
		cols:      4,
		count:     24, // 6 rows
		rowHeight: 180,
		gap:       6,
		padTop:    64,
		padBottom: 6,
		viewport:  600,
	}
	// Row 0: [64, 244], Row 1: [250, 430], Row 2: [436, 616], Row 3: [622, 802],
	// Row 4: [808, 988], Row 5: [994, 1174]. Content height: 1180, maxScroll: 580.
	if got := m.maxScroll(); got != 580 {
		t.Fatalf("maxScroll = %v, want 580", got)
	}
	if target, scroll := m.revealOffset(0, 0); scroll || target != 0 {
		t.Fatalf("row 0 at y=0: got (%v, %v), want (0, false)", target, scroll)
	}
	if target, scroll := m.revealOffset(0, 7); scroll || target != 0 {
		t.Fatalf("row 1 at y=0: got (%v, %v), want (0, false)", target, scroll)
	}
	if target, scroll := m.revealOffset(0, 8); !scroll || target != 22 {
		t.Fatalf("row 2 at y=0: got (%v, %v), want (22, true)", target, scroll)
	}
	if target, scroll := m.revealOffset(22, 11); scroll || target != 22 {
		t.Fatalf("row 2 already visible at y=22: got (%v, %v), want (22, false)", target, scroll)
	}
	if target, scroll := m.revealOffset(208, 8); scroll || target != 208 {
		t.Fatalf("row 2 visible at y=208: got (%v, %v), want (208, false)", target, scroll)
	}
	if target, scroll := m.revealOffset(208, 4); !scroll || target != 186 {
		t.Fatalf("row 1 above top inset at y=208: got (%v, %v), want (186, true)", target, scroll)
	}
	if target, scroll := m.revealOffset(186, 0); !scroll || target != 0 {
		t.Fatalf("row 0 above top inset at y=186: got (%v, %v), want (0, true)", target, scroll)
	}
	if target, scroll := m.revealOffset(0, 23); !scroll || target != 580 {
		t.Fatalf("last row at y=0: got (%v, %v), want (580, true)", target, scroll)
	}
	if got := m.initialOffset(5); got != 0 {
		t.Fatalf("initialOffset for first-page row = %v, want 0", got)
	}
	if got := m.initialOffset(12); got != 383 {
		// Row 3 top=622, usable=530, centered: 622 - 64 - (530-180)/2 = 383.
		t.Fatalf("initialOffset for offscreen row 3 = %v, want 383", got)
	}
	if got := m.topIndex(372); got != 8 {
		t.Fatalf("topIndex(372) = %d, want 8", got)
	}
	m3 := m
	m3.cols = 3
	if got := m3.offsetForTopIndex(8); got != 372 {
		// Index 8 in 3 columns is row 2 -> 2 * 186 = 372.
		t.Fatalf("offsetForTopIndex(8) in 3 cols = %v, want 372", got)
	}
}

func TestGridClickAndReturnDoNotMoveScrollPosition(t *testing.T) {
	// 760×500 fits 4 columns; 24 photos (a.png..x.png) make 6 rows (~1195pt tall).
	app := folderOf(t, 24, 760, 500)
	app.Key("g")
	app.WaitFor("id:grid-list", time.Second)
	app.WaitFor("id:grid >> label:a.png", time.Second)

	// Scroll down into the middle of the grid.
	const wantY core.Points = 300
	app.ScrollTo("id:grid-list", core.Point{Y: wantY})
	app.WaitFor("id:grid >> label:m.png", time.Second)

	// Clicking visible thumbnails selects them in place without scrolling.
	app.Press("id:grid >> label:m.png")
	app.Settle()
	if got := app.Find("id:grid-list").Offset.Y; absPoints(got-wantY) > 1 {
		t.Fatalf("single click moved grid scroll to %v, want %v", got, wantY)
	}
	app.Press("id:grid >> label:j.png")
	app.Settle()
	if got := app.Find("id:grid-list").Offset.Y; absPoints(got-wantY) > 1 {
		t.Fatalf("second single click moved grid scroll to %v, want %v", got, wantY)
	}

	// Double-clicking opens single-photo mode; pressing G returns to the exact scroll position.
	app.DoublePress("id:grid >> label:m.png")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "m.png")

	app.Key("g")
	app.WaitFor("id:grid-list", time.Second)
	if got := app.Find("id:grid-list").Offset.Y; absPoints(got-wantY) > 1 {
		t.Fatalf("returning to grid after double-click moved scroll to %v, want %v", got, wantY)
	}

	// Navigating in single-photo mode to a photo still fully visible in the saved viewport keeps scroll intact.
	// At y=300 in 760×500, row 2 (i..l: [441, 623.5]) sits fully inside the safe band [364, 794].
	app.DoublePress("id:grid >> label:j.png")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "j.png")
	app.Key("right")
	shown(t, app, "k.png")
	app.Key("g")
	app.WaitFor("id:grid-list", time.Second)
	if got := app.Find("id:grid-list").Offset.Y; absPoints(got-wantY) > 1 {
		t.Fatalf("returning to grid on still-visible photo moved scroll to %v, want %v", got, wantY)
	}

	// Navigating in single-photo mode to an offscreen photo scrolls minimally to reveal it on return.
	app.Key("g")
	app.WaitForGone("id:grid", time.Second)
	app.Key("end")
	shown(t, app, "x.png")
	app.Key("g")
	app.WaitFor("id:grid >> label:x.png", time.Second)
	if got := app.Find("id:grid-list").Offset.Y; got <= wantY {
		t.Fatalf("returning to grid on offscreen last photo stayed at %v, want > %v", got, wantY)
	}
}

func TestGridVerticalTargetStopsAtFirstAndLastRows(t *testing.T) {
	// 10 photos in 4 columns: row 0 [0..3], row 1 [4..7], row 2 [8..9].
	cases := []struct {
		name      string
		cur, cols int
		count     int
		delta     int
		wantIdx   int
		wantOK    bool
	}{
		{"up on first row col 2 stays", 2, 4, 10, -1, 2, false},
		{"up on first row col 0 stays", 0, 4, 10, -1, 0, false},
		{"up from second row moves to first row", 6, 4, 10, -1, 2, true},
		{"down on last partial row col 0 stays", 8, 4, 10, 1, 8, false},
		{"down on last partial row col 1 stays", 9, 4, 10, 1, 9, false},
		{"down from penultimate row beyond partial end lands on last item", 6, 4, 10, 1, 9, true},
		{"down on full last row col 1 stays", 5, 4, 8, 1, 5, false},
		{"single row folder up stays", 1, 4, 3, -1, 1, false},
		{"single row folder down stays", 1, 4, 3, 1, 1, false},
	}
	for _, c := range cases {
		got, ok := gridVerticalTarget(c.cur, c.cols, c.count, c.delta)
		if got != c.wantIdx || ok != c.wantOK {
			t.Errorf("%s: gridVerticalTarget(%d, %d, %d, %d) = (%d, %v), want (%d, %v)",
				c.name, c.cur, c.cols, c.count, c.delta, got, ok, c.wantIdx, c.wantOK)
		}
	}
}

func TestGridArrowKeysScrollOnlyWhenLeavingViewport(t *testing.T) {
	// 760×500 fits 4 columns: rowHeight = 182.5, gap = 6, padTop = 64.
	// Row 0: [64, 246.5], Row 1: [252.5, 435] (both fit inside [64, 494] at y=0).
	// Row 2: [441, 623.5] (overflows 494 by 129.5pt).
	app := folderOf(t, 24, 760, 500)
	app.Key("g")
	app.WaitFor("id:grid-list", time.Second)
	app.WaitFor("id:grid >> label:a.png", time.Second)

	if got := app.Find("id:grid-list").Offset.Y; got != 0 {
		t.Fatalf("initial grid scroll = %v, want 0", got)
	}

	// Moving within visible rows 0 and 1 keeps scroll at 0.
	app.Key("right")
	app.Key("down")
	app.Settle()
	if got := app.Find("id:grid-list").Offset.Y; got != 0 {
		t.Fatalf("moving within visible rows scrolled to %v, want 0", got)
	}

	// Moving down onto row 2 scrolls minimally (~129.5pt) to bring row 2 fully into view.
	app.Key("down")
	app.Settle()
	afterRow2 := app.Find("id:grid-list").Offset.Y
	if absPoints(afterRow2-129.5) > 2 {
		t.Fatalf("moving to row 2 scrolled to %v, want ~129.5", afterRow2)
	}

	// Moving horizontally within row 2 does not scroll.
	app.Key("right")
	app.Settle()
	if got := app.Find("id:grid-list").Offset.Y; absPoints(got-afterRow2) > 1 {
		t.Fatalf("moving horizontally on row 2 scrolled from %v to %v", afterRow2, got)
	}

	// Moving back up to row 1 is still inside the safe viewport [193.5, 623.5], so no scroll.
	app.Key("up")
	app.Settle()
	if got := app.Find("id:grid-list").Offset.Y; absPoints(got-afterRow2) > 1 {
		t.Fatalf("moving up to still-visible row 1 scrolled from %v to %v", afterRow2, got)
	}

	// Moving up to row 0 crosses the top safe edge and scrolls cleanly back to 0.
	app.Key("up")
	app.Settle()
	if got := app.Find("id:grid-list").Offset.Y; absPoints(got) > 1 {
		t.Fatalf("moving back up to row 0 scrolled to %v, want 0", got)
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

func TestGridMetricsVisibleRange(t *testing.T) {
	m := gridMetrics{
		cols:      4,
		count:     40,
		rowHeight: 180,
		gap:       6,
		padTop:    64,
		padBottom: 6,
		viewport:  500,
	}
	// At y=0: rows 0 (64..244), 1 (250..430), 2 (436..616) overlap [0, 500).
	first, last, ok := m.visibleRange(0)
	if !ok || first != 0 || last != 11 {
		t.Fatalf("visibleRange(0) = (%d, %d, %v), want (0, 11, true)", first, last, ok)
	}
	// At y=440: row 1 ends at 430 (above 440); rows 2 (436..616), 3 (622..802), 4 (808..988) overlap [440, 940).
	first, last, ok = m.visibleRange(440)
	if !ok || first != 8 || last != 19 {
		t.Fatalf("visibleRange(440) = (%d, %d, %v), want (8, 19, true)", first, last, ok)
	}
	// Empty folder returns ok=false.
	empty := m
	empty.count = 0
	if _, _, ok := empty.visibleRange(0); ok {
		t.Fatalf("empty visibleRange(0) returned ok=true, want false")
	}
}

func TestGridCellSideAndTopIndexFromListPosition(t *testing.T) {
	if got := gridCellSide(760, 4); absPoints(got-174.5) > 0.01 {
		t.Fatalf("gridCellSide(760, 4) = %v, want 174.5", got)
	}
	// Very narrow temporary width during live shrink must stay >= 1pt.
	if got := gridCellSide(80, 8); got < 1 {
		t.Fatalf("gridCellSide(80, 8) = %v, want >= 1", got)
	}
	if got := gridCellSide(760, 0); got != gridThumb {
		t.Fatalf("gridCellSide(760, 0) = %v, want %v", got, gridThumb)
	}

	m := gridMetrics{
		cols:      4,
		count:     40,
		rowHeight: 182.5,
		gap:       6,
		padTop:    64,
		padBottom: 6,
		viewport:  500,
	}
	cases := []struct {
		name string
		pos  core.ListPosition
		want int
	}{
		{"top of list", core.ListPosition{Index: 0, Offset: -64}, 0},
		{"partially inside top pad", core.ListPosition{Index: 0, Offset: -20}, 0},
		{"start of row 0", core.ListPosition{Index: 0, Offset: 0}, 0},
		{"safe edge reaches row 1", core.ListPosition{Index: 0, Offset: 124.5}, 4},
		{"mid row 1", core.ListPosition{Index: 4, Offset: 47.5}, 4},
		{"deep row after resize", core.ListPosition{Index: 24, Offset: 10}, 24},
		{"clamped to last item", core.ListPosition{Index: 36, Offset: 500}, 39},
	}
	for _, c := range cases {
		if got := m.topIndexFromListPosition(c.pos); got != c.want {
			t.Errorf("%s: topIndexFromListPosition(%+v) = %d, want %d", c.name, c.pos, got, c.want)
		}
	}
}

func TestGridLiveResizeKeepsColumnsDuringDragAndSettlesWithScrollAndSelection(t *testing.T) {
	var mountedCols []int
	onGridListMount = func(cols int) {
		mountedCols = append(mountedCols, cols)
	}
	t.Cleanup(func() { onGridListMount = nil })

	absY := func(app *nsgotest.App, sel string) core.Points {
		t.Helper()
		v := app.Find(sel)
		y := v.Frame.Origin.Y
		for p := v.Parent; p != nil; p = p.Parent {
			y += p.Frame.Origin.Y
		}
		return y
	}

	// 760×500 fits 4 columns; 24 photos (a.png..x.png) make 6 rows.
	app := folderOf(t, 24, 760, 500)
	app.Key("g")
	app.WaitFor("id:grid-list", time.Second)
	app.WaitFor("id:grid >> label:a.png", time.Second)

	if len(mountedCols) != 1 || mountedCols[0] != 4 {
		t.Fatalf("initial grid mounts = %v, want [4]", mountedCols)
	}
	aFrame0 := app.Find("id:grid >> label:a.png").Frame
	if absPoints(aFrame0.Size.Width-aFrame0.Size.Height) > 1 {
		t.Fatalf("initial cell not square: %+v", aFrame0.Size)
	}
	aY0, dY0, eY0 := absY(app, "id:grid >> label:a.png"), absY(app, "id:grid >> label:d.png"), absY(app, "id:grid >> label:e.png")
	if absPoints(aY0-dY0) > 1 || eY0 <= aY0+10 {
		t.Fatalf("expected 4 columns initially: aY=%v dY=%v eY=%v", aY0, dY0, eY0)
	}

	// Scroll down into the middle of the grid (row 3 -> topIndex 12, m.png)
	// and select n.png (index 13) in place.
	const wantY core.Points = 600
	app.ScrollTo("id:grid-list", core.Point{Y: wantY})
	app.WaitFor("id:grid >> label:n.png", time.Second)
	app.Press("id:grid >> label:n.png")
	app.Settle()

	nBefore := app.Find("id:grid >> label:n.png").Frame

	// Sweep width across multiple column breakpoints (4 -> 5 -> 6 -> 7) faster
	// than gridResizeSettleDelay so the grid must NOT remount mid-drag.
	for _, w := range []core.Points{940, 1120, 1360} {
		app.Resize(w, 500)
		app.Advance(30 * time.Millisecond)
	}
	if len(mountedCols) != 1 {
		t.Fatalf("grid remounted mid-drag: mounts = %v, want single initial mount [4]", mountedCols)
	}

	// While still mid-drag at 1360pt, cells keep 4 columns and grow smoothly
	// in width and height (square).
	nMid := app.Find("id:grid >> label:n.png").Frame
	if nMid.Size.Width <= nBefore.Size.Width+80 {
		t.Fatalf("cell width did not adapt during live drag: before=%v mid=%v", nBefore.Size.Width, nMid.Size.Width)
	}
	if absPoints(nMid.Size.Width-nMid.Size.Height) > 1 {
		t.Fatalf("cell not square during live drag: %+v", nMid.Size)
	}
	mYMid, nYMid, qYMid := absY(app, "id:grid >> label:m.png"), absY(app, "id:grid >> label:n.png"), absY(app, "id:grid >> label:q.png")
	if absPoints(mYMid-nYMid) > 1 || qYMid <= mYMid+10 {
		t.Fatalf("column count changed before settle: mY=%v nY=%v qY=%v", mYMid, nYMid, qYMid)
	}

	// After resizing settles, the grid transitions once to 7 columns while
	// preserving both scroll position (anchored at topIndex 12 -> row 1 of 7)
	// and selection (n.png).
	app.Advance(gridResizeSettleDelay + 50*time.Millisecond)
	app.Settle()
	if len(mountedCols) != 2 || mountedCols[1] != 7 {
		t.Fatalf("settled grid mounts = %v, want [4 7]", mountedCols)
	}
	wantSettledM := gridMetrics{
		cols:      7,
		count:     24,
		rowHeight: gridCellSide(1360, 7) + gridRing,
		gap:       gridGap,
		padTop:    64,
		padBottom: gridGap,
		viewport:  500,
	}
	wantSettledY := wantSettledM.offsetForTopIndex(12)
	settledY := app.Find("id:grid-list").Offset.Y
	if absPoints(settledY-wantSettledY) > 2 {
		t.Fatalf("settled scroll offset = %v, want ~%v (anchored at topIndex 12)", settledY, wantSettledY)
	}
	nSettled := app.Find("id:grid >> label:n.png").Frame
	if absPoints(nSettled.Size.Width-nSettled.Size.Height) > 1 {
		t.Fatalf("settled cell not square: %+v", nSettled.Size)
	}
	if nSettled.Size.Width >= nMid.Size.Width-40 {
		t.Fatalf("settled 7-col cell width %v should be smaller than live 4-col width %v", nSettled.Size.Width, nMid.Size.Width)
	}

	// Dragging across breakpoints and returning to the settled column count
	// before settling cancels the pending remount (zero extra remounts).
	for _, w := range []core.Points{940, 760, 1360} {
		app.Resize(w, 500)
		app.Advance(30 * time.Millisecond)
	}
	app.Advance(gridResizeSettleDelay + 50*time.Millisecond)
	app.Settle()
	if len(mountedCols) != 2 {
		t.Fatalf("returning to same column count before settle remounted: mounts = %v, want [4 7]", mountedCols)
	}

	// Selection must remain on n.png across the resize and column transition.
	app.Key("enter")
	app.WaitForGone("id:grid", time.Second)
	shown(t, app, "n.png")
}

func TestGridProgressiveOverlayAlignsWithBaseImage(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless layout check for progressive grid overlay alignment")
	}
	dir := t.TempDir()
	jpg := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(jpg, makeJPEGWithExifThumb(t), 0o644); err != nil {
		t.Fatal(err)
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(760, 500))
	app.ImageSizes = map[string]core.Size{fileURL(jpg): {Width: 800, Height: 600}}
	app.DropFiles("id:stage", fileURL(jpg))
	shown(t, app, "photo.jpg")

	app.Key("g")
	app.WaitFor("id:grid >> label:photo.jpg", time.Second)
	// Wait until the 160px EXIF preview arrives and mounts the sharpening overlay
	// directly inside the selectedRing button beside the base image.
	app.WaitUntil(2*time.Second, func() bool {
		base := app.Query("id:grid >> label:photo.jpg")
		return len(base) == 1 && base[0].Parent != nil && len(base[0].Parent.Children) == 2
	})
	base := app.Find("id:grid >> label:photo.jpg")
	overlay := base.Parent.Children[1]
	if absPoints(base.Frame.Origin.X-overlay.Frame.Origin.X) > 0.5 ||
		absPoints(base.Frame.Origin.Y-overlay.Frame.Origin.Y) > 0.5 ||
		absPoints(base.Frame.Size.Width-overlay.Frame.Size.Width) > 0.5 ||
		absPoints(base.Frame.Size.Height-overlay.Frame.Size.Height) > 0.5 {
		t.Fatalf("progressive overlay frame %+v does not match base image frame %+v", overlay.Frame, base.Frame)
	}
}
