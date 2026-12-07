package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/importer"
	"github.com/jiaz/pica/internal/thumbcache"
)

// tempThumbsDir is the folder useTempThumbs last kept a test's thumbnails in.
var tempThumbsDir string

// useTempThumbs keeps this test's thumbnails in a folder of its own.
func useTempThumbs(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	cache := thumbcache.New(dir, 64<<20)
	prev, prevDir := defaultThumbCache, tempThumbsDir
	defaultThumbCache, tempThumbsDir = func() *thumbcache.Cache { return cache }, dir
	t.Cleanup(func() { defaultThumbCache, tempThumbsDir = prev, prevDir })
}

// importDay is the morning of a day of December 2026, local time.
func importDay(day, minute int) time.Time {
	return time.Date(2026, 12, day, 9, minute, 0, 0, time.Local)
}

// stamp dates path's file to at.
func stamp(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// writeTestJPEG writes a small plain JPEG, with no EXIF, at path.
func writeTestJPEG(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 32, 24)), nil); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// writeBytes writes n bytes at path.
func writeBytes(t *testing.T, path string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, n), 0o644); err != nil {
		t.Fatal(err)
	}
}

// importCard builds a card named UNTITLED holding three days: two photos
// on December 1st; two photos and a RAW+JPEG pair on the 3rd; and on the
// 4th a clip with the thumbnail its camera wrote.
func importCard(t *testing.T, app *nsgotest.App) cardwatch.Volume {
	t.Helper()
	root := filepath.Join(t.TempDir(), "UNTITLED")
	dir := filepath.Join(root, "DCIM", "100MSDCF")
	for i, at := range []time.Time{importDay(1, 0), importDay(1, 5), importDay(3, 0), importDay(3, 5)} {
		name := "DSC0000" + string(rune('1'+i)) + ".png"
		// Sizes apart, so no two are the same file.
		stamp(t, writeTestPhoto(t, app, dir, name, image.Pt(400+i, 300)), at)
	}
	raw, jpg := filepath.Join(dir, "DSC00005.ARW"), filepath.Join(dir, "DSC00005.JPG")
	writeBytes(t, raw, 4096)
	writeTestJPEG(t, jpg)
	stamp(t, raw, importDay(3, 10))
	stamp(t, jpg, importDay(3, 10))
	m4 := filepath.Join(root, "PRIVATE", "M4ROOT")
	clip := filepath.Join(m4, "CLIP", "C0001.MP4")
	writeBytes(t, clip, 2_500_000)
	stamp(t, clip, importDay(4, 0))
	writeTestJPEG(t, filepath.Join(m4, "THMBNL", "C0001T01.JPG"))
	return cardwatch.Volume{Path: root, Name: "UNTITLED", FSType: "exfat", Local: true, Total: 64e9, Free: 32e9, Card: true}
}

// importFolder writes photos named name1.png on into a new folder called
// name, each a minute after the one before on December 2nd. With no app
// (before one starts) their sizes aren't registered.
func importFolder(t *testing.T, app *nsgotest.App, name string, n int) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		file := name + string(rune('1'+i)) + ".png"
		var p string
		if app != nil {
			p = writeTestPhoto(t, app, dir, file, image.Pt(400+i, 300))
		} else {
			p = filepath.Join(dir, file)
			var buf bytes.Buffer
			if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40+i, 30))); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		stamp(t, p, importDay(2, i))
	}
	return dir
}

// startImport starts the app with the card in and its row in the sidebar.
func startImport(t *testing.T, storage map[string]string, opts ...nsgotest.Option) (*nsgotest.App, *fakeVolumes) {
	t.Helper()
	useTempThumbs(t)
	f := useFakeVolumes(t)
	if storage == nil {
		storage = map[string]string{}
	}
	storage["sidebar.shown"] = persistedJSON(t, true)
	opts = append([]nsgotest.Option{nsgotest.Size(1000, 640),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}), nsgotest.Storage(storage)}, opts...)
	app := nsgotest.Start(t, Root, opts...)
	app.WaitFor("id:sidebar", time.Second)
	app.Advance(volumeWatchDelay)
	app.WaitUntil(time.Second, f.started)
	return app, f
}

// importWindowOf waits for the open Import window and its browser's first
// day.
func importWindowOf(t *testing.T, app *nsgotest.App) *nsgotest.Surface {
	t.Helper()
	imp := app.Surface("title:Import")
	imp.WaitFor("id:import-window", time.Second)
	return imp
}

// onScreen is where v is in its window: its frame's origin moved by its
// parents' and the scrolling of those that scroll.
func onScreen(v *nsgotest.View) core.Point {
	var at core.Point
	for ; v != nil; v = v.Parent {
		at.X += v.Frame.Origin.X - v.Offset.X
		at.Y += v.Frame.Origin.Y - v.Offset.Y
	}
	return at
}

// inReadingOrder are the views selector finds, top to bottom and left to
// right as they show.
func inReadingOrder(s *nsgotest.Surface, selector string) []*nsgotest.View {
	views := s.Query(selector)
	slices.SortStableFunc(views, func(a, b *nsgotest.View) int {
		pa, pb := onScreen(a), onScreen(b)
		if pa.Y != pb.Y {
			return cmp.Compare(pa.Y, pb.Y)
		}
		return cmp.Compare(pa.X, pb.X)
	})
	return views
}

// texts are what the views selector finds show, in reading order.
func texts(s *nsgotest.Surface, selector string) []string {
	var out []string
	for _, v := range inReadingOrder(s, selector) {
		out = append(out, v.Text)
	}
	return out
}

// tileNames are the browser's tiles' names, in reading order.
func tileNames(s *nsgotest.Surface) []string {
	var out []string
	for _, v := range inReadingOrder(s, "id:import-tile") {
		out = append(out, v.Props.Label)
	}
	return out
}

func TestImportOpensFromTheCardsRow(t *testing.T) {
	app, f := startImport(t, nil)
	insertCard(t, app, f, importCard(t, app))

	if got := app.Find("id:sidebar-import:UNTITLED").Props.Label; got != "Import from “UNTITLED”" {
		t.Fatalf("Import button label = %q", got)
	}
	app.Press("id:sidebar-import:UNTITLED")
	imp := importWindowOf(t, app)
	imp.WaitFor("id:import-day >> nth=0", time.Second)

	if got := imp.Find("id:import-source-name").Text; got != "UNTITLED" {
		t.Fatalf("source = %q, want UNTITLED", got)
	}
	if got := imp.Find("id:import-source-place").Text; got != "64.0 GB card" {
		t.Fatalf("source place = %q, want 64.0 GB card", got)
	}
	if got, want := texts(imp, "id:import-day-title"), []string{"Tue, Dec 1", "Thu, Dec 3", "Fri, Dec 4"}; !slices.Equal(got, want) {
		t.Fatalf("days = %q, want %q", got, want)
	}
	if got, want := texts(imp, "id:import-day-counts"), []string{"2 photos", "3 photos", "1 video"}; !slices.Equal(got, want) {
		t.Fatalf("day counts = %q, want %q", got, want)
	}
	want := []string{"DSC00001.png", "DSC00002.png", "DSC00003.png", "DSC00004.png", "DSC00005.ARW", "C0001.MP4"}
	if got := tileNames(imp); !slices.Equal(got, want) {
		t.Fatalf("tiles = %q, want %q", got, want)
	}
	if got, want := texts(imp, "id:import-tile-badge"), []string{"RAW+J", "2.5 MB"}; !slices.Equal(got, want) {
		t.Fatalf("badges = %q, want %q", got, want)
	}
	if got := imp.Find("id:import-summary").Text; !strings.HasPrefix(got, "5 photos, 1 video · ") {
		t.Fatalf("bottom bar = %q, want 5 photos, 1 video · …", got)
	}

	// Pressing it again brings the same window forward.
	app.Press("id:sidebar-import:UNTITLED")
	if n := len(app.Surfaces()); n != 2 {
		t.Fatalf("%d windows open, want the main window and one Import window", n)
	}
}

func TestImportMenuOpensWithTheCardThatIsIn(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "Trips")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	app, f := startImport(t, map[string]string{"import.sources": persistedJSON(t, []string{folder})})
	insertCard(t, app, f, importCard(t, app))

	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitUntil(time.Second, func() bool { return imp.Find("id:import-source-name").Text == "UNTITLED" })
	imp.WaitFor("id:import-day >> nth=0", time.Second)
	if imp.Close() != true {
		t.Fatal("the Import window did not close")
	}

	// With no card in, it takes the folder chosen last; the shortcut opens
	// it too.
	f.set()
	app.WaitForGone("id:sidebar-device:UNTITLED", time.Second)
	app.Key("mod+shift+i")
	imp = importWindowOf(t, app)
	imp.WaitUntil(time.Second, func() bool { return imp.Find("id:import-source-name").Text == "Trips" })
	imp.WaitFor("text:There are no photos or videos in “Trips”.", time.Second)
}

func TestImportWithNoSourceOffersChooseFolder(t *testing.T) {
	app, _ := startImport(t, map[string]string{
		"import.sources": persistedJSON(t, []string{filepath.Join(t.TempDir(), "Gone")}),
	})
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitFor("id:import-empty", time.Second)
	if got := imp.Find("id:import-source-name").Text; got != "No source" {
		t.Fatalf("source = %q, want No source", got)
	}

	photos := importFolder(t, app, "Photos", 3)
	var asked int
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory {
		asked++
		return []core.Directory{{Path: photos}}
	}
	imp.Press("id:import-empty-choose")
	imp.WaitFor("id:import-day >> nth=0", time.Second)
	if asked != 1 {
		t.Fatalf("asked for a folder %d times, want 1", asked)
	}
	if got, want := tileNames(imp), []string{"Photos1.png", "Photos2.png", "Photos3.png"}; !slices.Equal(got, want) {
		t.Fatalf("tiles = %q, want %q", got, want)
	}
	if got := imp.Find("id:import-summary").Text; !strings.HasPrefix(got, "3 photos · ") {
		t.Fatalf("bottom bar = %q", got)
	}

	// The folder is remembered first, and the next window starts on it.
	imp.Close()
	app.ChooseMenu("File", "Import…")
	imp = importWindowOf(t, app)
	imp.WaitFor("id:import-day >> nth=0", time.Second)
	if got := imp.Find("id:import-source-name").Text; got != "Photos" {
		t.Fatalf("source = %q, want Photos", got)
	}
}

func TestImportSourcePopup(t *testing.T) {
	trips, family := importFolder(t, nil, "Trips", 2), importFolder(t, nil, "Family", 1)
	gone := filepath.Join(t.TempDir(), "Gone")
	app, f := startImport(t, map[string]string{
		"import.sources": persistedJSON(t, []string{trips, gone, family}),
	})
	insertCard(t, app, f, importCard(t, app))
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitFor("id:import-day >> nth=0", time.Second)

	imp.Press("id:import-source")
	imp.WaitFor("id:import-source-choose", time.Second)
	var items []string
	for _, v := range imp.Query("role:menuitem") {
		items = append(items, v.Props.TestID)
	}
	want := []string{"import-source-card:UNTITLED", "import-source-folder:" + trips, "import-source-folder:" + family, "import-source-choose"}
	if !slices.Equal(items, want) {
		t.Fatalf("popup = %q, want %q", items, want)
	}

	// A remembered folder becomes the source and goes first.
	imp.Press("id:import-source-folder:" + family)
	imp.WaitUntil(time.Second, func() bool { return imp.Find("id:import-source-name").Text == "Family" })
	imp.WaitFor("label:Family1.png", time.Second)
	saved, _ := app.Storage().GetItem("import.sources")
	if want := persistedJSON(t, []string{family, trips, gone}); saved != want {
		t.Fatalf("import.sources = %s, want %s", saved, want)
	}

	// Choose Folder… takes any other.
	other := importFolder(t, app, "Videos", 1)
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: other}} }
	imp.Press("id:import-source")
	imp.WaitFor("id:import-source-choose", time.Second)
	imp.Press("id:import-source-choose")
	imp.WaitFor("label:Videos1.png", time.Second)
	imp.Press("id:import-source")
	imp.WaitFor("id:import-source-folder:"+other, time.Second)
	if got := imp.Query("role:menuitem")[1].Props.TestID; got != "import-source-folder:"+other {
		t.Fatalf("first folder in the popup = %q, want the one chosen last", got)
	}
}

func TestImportSubfolders(t *testing.T) {
	app, _ := startImport(t, nil)
	top := importFolder(t, app, "Photos", 1)
	inner := filepath.Join(top, "Inner")
	stamp(t, writeTestPhoto(t, app, inner, "Inner1.png", image.Pt(400, 300)), importDay(2, 30))
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: top}} }

	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.Press("id:import-empty-choose")
	imp.WaitFor("label:Inner1.png", time.Second)
	if !imp.Find("id:import-subfolders").Props.Checked {
		t.Fatal("Include subfolders is off by default")
	}

	imp.Press("id:import-subfolders")
	imp.WaitForGone("label:Inner1.png", time.Second)
	imp.WaitFor("label:Photos1.png", time.Second)
	if saved, _ := app.Storage().GetItem("import.subfolders"); saved != persistedJSON(t, false) {
		t.Fatalf("import.subfolders = %s, want false", saved)
	}

	imp.Press("id:import-subfolders")
	imp.WaitFor("label:Inner1.png", time.Second)
}

// holdScans makes reads wait for release, after reporting 3 of 10 files,
// and records each read's context.
type heldScans struct {
	mu      sync.Mutex
	ctxs    []context.Context
	release chan struct{}
	err     error
}

func holdScans(t *testing.T) *heldScans {
	t.Helper()
	h := &heldScans{release: make(chan struct{})}
	prev := importScan
	importScan = func(ctx context.Context, root string, opts importer.ScanOptions, progress func(importer.ScanProgress)) ([]importer.Item, error) {
		h.mu.Lock()
		h.ctxs = append(h.ctxs, ctx)
		h.mu.Unlock()
		progress(importer.ScanProgress{Done: 3, Total: 10})
		select {
		case <-h.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if h.err != nil {
			return nil, h.err
		}
		return prev(ctx, root, opts, nil)
	}
	t.Cleanup(func() { importScan = prev })
	return h
}

func (h *heldScans) reads() []context.Context {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.ctxs)
}

func TestImportShowsItsReading(t *testing.T) {
	h := holdScans(t)
	app, _ := startImport(t, nil)
	first, second := importFolder(t, app, "Trips", 1), importFolder(t, app, "Family", 2)
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: first}} }
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.Press("id:import-empty-choose")

	imp.WaitFor("id:import-reading", time.Second)
	imp.WaitUntil(time.Second, func() bool {
		return imp.Exists("id:import-reading-count") && imp.Find("id:import-reading-count").Text == "3 of 10 files"
	})
	if !imp.Exists("text:Reading Trips…") {
		t.Fatal("the reading doesn't name its source")
	}
	if got := imp.Find("id:import-reading-progress").Props.Value.Now; got != 30 {
		t.Fatalf("the bar is at %v%%, want 30%%", got)
	}

	// Choosing another source cancels the read in progress.
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: second}} }
	imp.Press("id:import-source")
	imp.WaitFor("id:import-source-choose", time.Second)
	imp.Press("id:import-source-choose")
	imp.WaitUntil(time.Second, func() bool { return len(h.reads()) == 2 })
	if reads := h.reads(); reads[0].Err() == nil || reads[1].Err() != nil {
		t.Fatal("the first read went on after the source changed")
	}
	imp.WaitFor("text:Reading Family…", time.Second)

	close(h.release)
	imp.WaitFor("label:Family2.png", time.Second)
	if imp.Exists("label:Trips1.png") {
		t.Fatal("the cancelled read's photos show")
	}
}

func TestImportClosingStopsTheRead(t *testing.T) {
	h := holdScans(t)
	app, _ := startImport(t, nil)
	dir := importFolder(t, app, "Trips", 1)
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: dir}} }
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.Press("id:import-empty-choose")
	imp.WaitFor("id:import-reading", time.Second)
	imp.WaitUntil(time.Second, func() bool { return len(h.reads()) == 1 })

	imp.Close()
	app.WaitUntil(time.Second, func() bool {
		reads := h.reads()
		return len(reads) > 0 && reads[0].Err() != nil
	})
}

func TestImportSaysASourceCantBeRead(t *testing.T) {
	h := holdScans(t)
	h.err = errors.New("input/output error")
	close(h.release)
	app, _ := startImport(t, nil)
	dir := importFolder(t, app, "Trips", 1)
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: dir}} }
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.Press("id:import-empty-choose")
	imp.WaitFor("text:“Trips” can't be read.", time.Second)
}

func TestImportTileSizeIsRemembered(t *testing.T) {
	app, f := startImport(t, nil)
	insertCard(t, app, f, importCard(t, app))
	app.Press("id:sidebar-import:UNTITLED")
	imp := importWindowOf(t, app)
	imp.WaitFor("id:import-tile >> nth=0", time.Second)
	if w := imp.Find("id:import-tile >> nth=0").Frame.Size.Width; w != importTileDefault {
		t.Fatalf("tile width = %v, want %v", w, importTileDefault)
	}

	for range 3 {
		imp.AccessibilityAction("id:import-tile-size-thumb", core.ActionIncrement)
	}
	imp.WaitUntil(time.Second, func() bool { return imp.Find("id:import-tile >> nth=0").Frame.Size.Width == importTileDefault+6 })
	saved, _ := app.Storage().GetItem("import.tileSize")
	if want := persistedJSON(t, importTileDefault+6); saved != want {
		t.Fatalf("import.tileSize = %s, want %s", saved, want)
	}

	// The next window starts at it.
	imp.Close()
	app.Press("id:sidebar-import:UNTITLED")
	imp = importWindowOf(t, app)
	imp.WaitFor("id:import-tile >> nth=0", time.Second)
	if w := imp.Find("id:import-tile >> nth=0").Frame.Size.Width; w != importTileDefault+6 {
		t.Fatalf("tile width in a new window = %v, want %v", w, importTileDefault+6)
	}
}

func TestImportColumnsFollowTheWidth(t *testing.T) {
	app, _ := startImport(t, nil)
	dir := importFolder(t, app, "Trips", 9)
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: dir}} }
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.Press("id:import-empty-choose")
	imp.WaitFor("id:import-tile >> nth=0", time.Second)

	// The tiles' columns: their distinct places across.
	columns := func() int {
		xs := map[core.Points]bool{}
		for _, v := range imp.Query("id:import-tile") {
			xs[onScreen(v).X] = true
		}
		return len(xs)
	}
	if got := columns(); got != 5 {
		t.Fatalf("columns = %d, want 5 at 128 points in a 758-point browser", got)
	}
	imp.Resize(760, 600)
	imp.WaitUntil(time.Second, func() bool { return columns() == 3 })
}

func TestImportPulledCard(t *testing.T) {
	app, f := startImport(t, nil)
	card := importCard(t, app)
	insertCard(t, app, f, card)
	app.Press("id:sidebar-import:UNTITLED")
	imp := importWindowOf(t, app)
	imp.WaitFor("id:import-day >> nth=0", time.Second)

	f.set()
	imp.WaitFor("text:“UNTITLED” is no longer connected.", time.Second)
	if imp.Exists("id:import-tile") {
		t.Fatal("tiles of a pulled card still show")
	}
	imp.Press("id:import-source")
	imp.WaitFor("id:import-source-choose", time.Second)
	if imp.Exists("id:import-source-card:UNTITLED") {
		t.Fatal("the popup lists a pulled card")
	}
	imp.Key("escape")

	// Put back in, it is read again.
	f.set(card)
	imp.WaitFor("id:import-day >> nth=0", time.Second)
	imp.WaitFor("label:C0001.MP4", time.Second)
}

func TestImportColumnsAndRows(t *testing.T) {
	day := func(d int) importer.Day { return importer.DayOf(importDay(d, 0)) }
	items := []importer.PlannedItem{
		{Item: importer.Item{Day: day(1)}}, {Item: importer.Item{Day: day(1)}}, {Item: importer.Item{Day: day(1)}},
		{Item: importer.Item{Day: day(2), Kind: importer.KindVideo}},
	}
	rows, headers := buildImportRows(items, 2)
	if !slices.Equal(headers, []int{0, 3}) {
		t.Fatalf("headers = %v, want [0 3]", headers)
	}
	want := []importRow{
		{header: true, day: day(1), first: 0, n: 3},
		{day: day(1), first: 0, n: 2},
		{day: day(1), first: 2, n: 1},
		{header: true, day: day(2), first: 3, n: 1},
		{day: day(2), first: 3, n: 1},
	}
	if !slices.Equal(rows, want) {
		t.Fatalf("rows = %+v, want %+v", rows, want)
	}
	if got := importColumns(2*importGridPad+3*128+2*importTileGap, 128); got != 3 {
		t.Fatalf("columns = %d, want 3", got)
	}
	if got := importColumns(10, 128); got != 1 {
		t.Fatalf("columns in a narrow browser = %d, want 1", got)
	}
}

func TestImportPlace(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	for _, c := range []struct{ path, want string }{
		{filepath.Join(home, "Pictures", "Trips"), "~/Pictures"},
		{"/Volumes/Archive/Photos/2026", "Archive/Photos"},
		{"/srv/photos/2026", "/srv/photos"},
		{"/photos", "/"},
	} {
		if got := importPlace(c.path, "/"); got != c.want {
			t.Errorf("importPlace(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

// highlightedTiles are the names of the highlighted tiles, in reading
// order.
func highlightedTiles(s *nsgotest.Surface) []string {
	var out []string
	for _, v := range inReadingOrder(s, "id:import-tile") {
		if v.Props.Selected {
			out = append(out, v.Props.Label)
		}
	}
	return out
}

func TestImportHighlighting(t *testing.T) {
	app, f := startImport(t, nil)
	insertCard(t, app, f, importCard(t, app))
	app.Press("id:sidebar-import:UNTITLED")
	imp := importWindowOf(t, app)
	imp.WaitFor("id:import-day >> nth=0", time.Second)
	// Five tiles fit across: Dec 1 holds 1 and 2, Dec 3 holds 3 to 5, and
	// Dec 4 the clip.
	want := func(step string, names ...string) {
		t.Helper()
		imp.Settle()
		if got := highlightedTiles(imp); !slices.Equal(got, names) {
			t.Fatalf("%s: highlighted %q, want %q", step, got, names)
		}
		count := ""
		if len(names) > 0 {
			count = fmt.Sprintf("%d highlighted", len(names))
		}
		got := ""
		if imp.Exists("id:import-highlighted") {
			got = imp.Find("id:import-highlighted").Text
		}
		if got != count {
			t.Fatalf("%s: bottom bar says %q, want %q", step, got, count)
		}
	}
	want("at first")

	imp.Press("label:DSC00001.png")
	want("click", "DSC00001.png")
	imp.PressWith("label:DSC00004.png", core.Modifiers{Shift: true})
	want("shift-click", "DSC00001.png", "DSC00002.png", "DSC00003.png", "DSC00004.png")
	imp.PressWith("label:DSC00002.png", core.Modifiers{Platform: true})
	want("command-click off", "DSC00001.png", "DSC00003.png", "DSC00004.png")
	imp.PressWith("label:C0001.MP4", core.Modifiers{Platform: true})
	want("command-click on", "DSC00001.png", "DSC00003.png", "DSC00004.png", "C0001.MP4")
	imp.Key("escape")
	want("escape")

	// Arrows start at the first tile, move in a day's rows and across
	// its header to the same column, and stay at the ends.
	imp.Key("right")
	want("right from nothing", "DSC00001.png")
	imp.Key("left")
	want("left at the first", "DSC00001.png")
	imp.Key("right")
	want("right", "DSC00002.png")
	imp.Key("down")
	want("down across a header", "DSC00004.png")
	imp.Key("right")
	imp.Key("down")
	want("down to a shorter row", "C0001.MP4")
	imp.Key("down")
	want("down at the last row", "C0001.MP4")
	imp.Key("up")
	want("up", "DSC00003.png")

	// Shift-arrows grow and shrink the range from where it started.
	imp.Key("right")
	imp.Key("shift+right")
	want("shift-right", "DSC00004.png", "DSC00005.ARW")
	imp.Key("shift+up")
	want("shift-up across a header", "DSC00002.png", "DSC00003.png", "DSC00004.png")
	imp.Key("shift+down")
	want("shift-down back to where it started", "DSC00004.png")

	imp.Key("mod+a")
	want("command-A", "DSC00001.png", "DSC00002.png", "DSC00003.png", "DSC00004.png", "DSC00005.ARW", "C0001.MP4")

	// Letters and digits do nothing.
	imp.Key("escape")
	for _, k := range []string{"a", "x", "1", "space"} {
		imp.Key(k)
	}
	want("letters and digits")
}

func TestImportEscapeClosesTheSourcePopupFirst(t *testing.T) {
	app, f := startImport(t, nil)
	insertCard(t, app, f, importCard(t, app))
	app.Press("id:sidebar-import:UNTITLED")
	imp := importWindowOf(t, app)
	imp.WaitFor("id:import-day >> nth=0", time.Second)
	imp.Press("label:DSC00001.png")
	imp.Press("id:import-source")
	imp.WaitFor("id:import-source-choose", time.Second)

	imp.Key("escape")
	imp.WaitForGone("id:import-source-choose", time.Second)
	if got := highlightedTiles(imp); !slices.Equal(got, []string{"DSC00001.png"}) {
		t.Fatalf("Escape on the popup changed the highlight to %q", got)
	}
	imp.Key("escape")
	imp.Settle()
	if got := highlightedTiles(imp); len(got) != 0 {
		t.Fatalf("Escape after the popup closed left %q highlighted", got)
	}
}

// useQuickLook records what the browser shows in Quick Look.
func useQuickLook(t *testing.T) *[][]any {
	t.Helper()
	var calls [][]any
	prev := quickLook
	quickLook = func(_ *core.Scope, paths []string, index int) bool {
		calls = append(calls, []any{slices.Clone(paths), index})
		return true
	}
	t.Cleanup(func() { quickLook = prev })
	return &calls
}

func TestImportQuickLook(t *testing.T) {
	calls := useQuickLook(t)
	app, f := startImport(t, nil)
	card := importCard(t, app)
	insertCard(t, app, f, card)
	app.Press("id:sidebar-import:UNTITLED")
	imp := importWindowOf(t, app)
	imp.WaitFor("id:import-day >> nth=0", time.Second)

	dir := filepath.Join(card.Path, "DCIM", "100MSDCF")
	files := []string{
		filepath.Join(dir, "DSC00001.png"), filepath.Join(dir, "DSC00002.png"),
		filepath.Join(dir, "DSC00003.png"), filepath.Join(dir, "DSC00004.png"),
		filepath.Join(dir, "DSC00005.ARW"),
		filepath.Join(card.Path, "PRIVATE", "M4ROOT", "CLIP", "C0001.MP4"),
	}
	check := func(step string, index int) {
		t.Helper()
		if len(*calls) != 1 {
			t.Fatalf("%s: Quick Look asked %d times, want once", step, len(*calls))
		}
		got := (*calls)[0]
		*calls = nil
		if !slices.Equal(got[0].([]string), files) || got[1].(int) != index {
			t.Fatalf("%s: Quick Look on %q at %v, want %q at %d", step, got[0], got[1], files, index)
		}
	}

	imp.DoublePress("label:DSC00004.png")
	check("double-click", 3)
	if got := highlightedTiles(imp); !slices.Equal(got, []string{"DSC00004.png"}) {
		t.Fatalf("double-click highlighted %q", got)
	}

	imp.Press("label:C0001.MP4")
	imp.Key("mod+y")
	check("command-Y", 5)

	imp.Key("escape")
	imp.Key("mod+y")
	check("command-Y with nothing highlighted", 0)
}

// stickyShift is how far the list moves the row holding v, a day's
// header, from where it lies, to keep it at the top.
func stickyShift(list, v *nsgotest.View) core.Points {
	for ; v != nil; v = v.Parent {
		for _, c := range list.Sticky {
			if c.Cell == v.ID {
				return list.StickyShift(v.ID)
			}
		}
	}
	return 0
}

func TestImportDayHeadersPin(t *testing.T) {
	app, _ := startImport(t, nil)
	dir := importFolder(t, app, "Trips", 20)
	stamp(t, writeTestPhoto(t, app, dir, "Trips21.png", image.Pt(400, 300)), importDay(3, 0))
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: dir}} }
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.Press("id:import-empty-choose")
	imp.WaitFor("id:import-day >> nth=0", time.Second)

	list := imp.Find("id:import-list")
	if len(list.Sticky) == 0 {
		t.Fatal("the list pins no headers")
	}
	imp.Scroll("id:import-list", 200)
	imp.Settle()
	list = imp.Find("id:import-list")
	first := inReadingOrder(imp, "id:import-day")[0]
	if shift := stickyShift(list, first); shift < 150 {
		t.Fatalf("the first day's header moved %v with the list scrolled 200, want it pinned at the top", shift)
	}
}

func TestImportArrowsKeepTheHighlightInView(t *testing.T) {
	app, _ := startImport(t, nil)
	dir := importFolder(t, app, "Trips", 20)
	stamp(t, writeTestPhoto(t, app, dir, "Trips21.png", image.Pt(400, 300)), importDay(3, 0))
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: dir}} }
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.Press("id:import-empty-choose")
	imp.WaitFor("id:import-day >> nth=0", time.Second)

	// visible reports whether the tile named name lies inside the list,
	// below the header pinned at its top.
	visible := func(name string) bool {
		imp.Settle()
		list := imp.Find("id:import-list")
		tile := imp.Find("label:" + name)
		top, at := onScreen(list).Y+list.Offset.Y, onScreen(tile).Y // the list's own offset scrolls only what it holds
		return at >= top+importHeaderH-1 && at+tile.Frame.Size.Height <= top+list.Frame.Size.Height+1
	}
	imp.Press("label:Trips1.png")
	if visible("Trips21.png") {
		t.Fatal("the window shows every row: the test needs one below the fold")
	}
	for range 5 {
		imp.Key("down")
	}
	if got := highlightedTiles(imp); !slices.Equal(got, []string{"Trips21.png"}) {
		t.Fatalf("down to the last row highlighted %q", got)
	}
	if !visible("Trips21.png") {
		t.Fatal("the highlight moved below the list's bottom")
	}
	for range 5 {
		imp.Key("up")
	}
	if !visible("Trips1.png") {
		t.Fatal("the highlight moved above the list's top, or under its header")
	}
}
