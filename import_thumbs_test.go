package main

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/thumbcache"
)

// rawCard is a card named UNTITLED holding three RAWs shot on December 3rd,
// each a different size, so no two are the same file.
func rawCard(t *testing.T) (cardwatch.Volume, []string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "UNTITLED")
	var paths []string
	for i, name := range []string{"DSC00001.ARW", "DSC00002.ARW", "DSC00003.ARW"} {
		p := filepath.Join(root, "DCIM", "100MSDCF", name)
		writeBytes(t, p, 4096+i)
		stamp(t, p, importDay(3, i))
		paths = append(paths, p)
	}
	return cardwatch.Volume{Path: root, Name: "UNTITLED", FSType: "exfat", Local: true, Total: 64e9, Free: 32e9, Card: true}, paths
}

// gridShows says whether the grid's picture of name is data.
func gridShows(app *nsgotest.App, name string, data []byte) bool {
	for _, v := range app.Query("label:" + name) {
		if string(v.Image.Source.Data) == string(data) {
			return true
		}
	}
	return false
}

// importRAWCard imports the three RAWs of rawCard, with thumbnails cached
// for the first two, and waits for the result.
func importRAWCard(t *testing.T, cacheFails bool) (*nsgotest.App, *nsgotest.Surface, *thumbcache.Cache, *heldRun, [][]byte) {
	t.Helper()
	runs := holdRuns(t)
	photos := newDir(t, "Photos")
	app, f := startImport(t, photosStorage(t, photos))
	cache := defaultThumbCache()
	card, paths := rawCard(t)

	// The thumbnails Pica made of the first two while it showed them. A
	// thumbnail made again from these files couldn't be these bytes.
	var thumbs [][]byte
	for _, p := range paths[:2] {
		thumb := []byte("the thumbnail Pica made of " + filepath.Base(p))
		if !cache.SaveFromBytes(p, thumb) {
			t.Fatalf("caching %s's thumbnail", p)
		}
		thumbs = append(thumbs, thumb)
	}

	insertCard(t, app, f, card)
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitUntil(time.Second, func() bool { return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled })
	if cacheFails {
		// A cache that can't be written to.
		lockCache(t)
	}
	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()
	r.copiedOnDisk(t, "DSC00001.ARW", "DSC00002.ARW", "DSC00003.ARW")
	r.finish(nil)
	imp.WaitFor("id:import-show-photos", time.Second)
	return app, imp, cache, r, thumbs
}

// lockCache makes the test's thumbnail folders read-only until it ends.
func lockCache(t *testing.T) {
	t.Helper()
	var dirs []string
	if err := filepath.WalkDir(tempThumbsDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, d := range dirs {
			_ = os.Chmod(d, 0o755)
		}
	})
}

func TestImportCarriesThumbnails(t *testing.T) {
	app, imp, cache, r, thumbs := importRAWCard(t, false)

	// As the result shows, the copies of the two photos Pica had made
	// thumbnails of have those thumbnails; the third has none.
	for i, name := range []string{"DSC00001.ARW", "DSC00002.ARW"} {
		data, ok := cache.ReadCached(r.file(t, name).Target, thumbcache.TierGrid)
		if !ok || string(data) != string(thumbs[i]) {
			t.Fatalf("%s's copy has thumbnail %q, %v", name, data, ok)
		}
	}
	if data, ok := cache.ReadCached(r.file(t, "DSC00003.ARW").Target, thumbcache.TierStrip); ok {
		t.Fatalf("DSC00003.ARW's copy has thumbnail %q it never had", data)
	}

	// The grid of where they went shows them as they were cached: it
	// made none of them again.
	imp.Press("id:import-show-photos")
	app.WaitFor("id:grid", time.Second)
	if got := app.Find("id:nav-folder").Text; got != "2026-12-03" {
		t.Fatalf("Show Photos opened %q", got)
	}
	for i, name := range []string{"DSC00001.ARW", "DSC00002.ARW"} {
		app.WaitUntil(2*time.Second, func() bool { return gridShows(app, name, thumbs[i]) })
	}
}

func TestImportGoesOnWhenThumbnailsCantBeCarried(t *testing.T) {
	_, imp, cache, r, _ := importRAWCard(t, true)

	// Nothing was carried, and the import ran through as before.
	if got := textOf(imp, "id:import-result"); got == "" || !imp.Exists("id:import-show-photos") || imp.Exists("id:import-failed") {
		t.Fatalf("the import ended with %q", got)
	}
	if _, ok := cache.ReadCached(r.file(t, "DSC00001.ARW").Target, thumbcache.TierStrip); ok {
		t.Fatal("a thumbnail was carried into a read-only cache")
	}
	for _, name := range []string{"DSC00001.ARW", "DSC00002.ARW", "DSC00003.ARW"} {
		if _, err := os.Stat(r.file(t, name).Target); err != nil {
			t.Fatalf("%s wasn't imported: %v", name, err)
		}
	}
}

// clipHeader is the start of an MP4 whose header says it lasts length:
// enough for an import to read its length, and no clip macOS can play.
func clipHeader(length time.Duration, pad int) []byte {
	box := func(typ string, payload []byte) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(8+len(payload)))
		return append(append(b, typ...), payload...)
	}
	mvhd := make([]byte, 20)
	binary.BigEndian.PutUint32(mvhd[12:16], 1000)
	binary.BigEndian.PutUint32(mvhd[16:20], uint32(length/time.Millisecond))
	out := box("ftyp", []byte("isom\x00\x00\x02\x00"))
	out = append(out, box("moov", box("mvhd", mvhd))...)
	return append(out, box("mdat", make([]byte, pad))...)
}

func TestImportGivesClipsTheirThumbnails(t *testing.T) {
	if !folder.IsClip("x.mp4") {
		t.Skip("the main window lists clips on macOS")
	}
	runs := holdRuns(t)
	photos := newDir(t, "Photos")
	app, f := startImport(t, photosStorage(t, photos))
	cache := defaultThumbCache()

	// A Sony card: C0001 with the thumbnail the camera wrote, C0002 with
	// one Pica made while it showed the card's folder, C0003 with neither.
	root := filepath.Join(t.TempDir(), "UNTITLED")
	clips := filepath.Join(root, "PRIVATE", "M4ROOT", "CLIP")
	for i, c := range []struct {
		name   string
		length time.Duration
	}{{"C0001.MP4", 8 * time.Second}, {"C0002.MP4", 3 * time.Second}, {"C0003.MP4", 75 * time.Second}} {
		p := filepath.Join(clips, c.name)
		if err := os.MkdirAll(clips, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, clipHeader(c.length, 1000+i), 0o644); err != nil {
			t.Fatal(err)
		}
		stamp(t, p, importDay(3, i))
	}
	thumb := filepath.Join(root, "PRIVATE", "M4ROOT", "THMBNL", "C0001T01.JPG")
	if err := os.MkdirAll(filepath.Dir(thumb), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(thumb, clipFrameJPEG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if !cache.SaveClip(filepath.Join(clips, "C0002.MP4"), clipFrameJPEG(t), 3*time.Second) {
		t.Fatal("caching C0002.MP4's thumbnail")
	}
	writeBytes(t, filepath.Join(root, "DCIM", "100MSDCF", "DSC00001.JPG"), 2048)
	stamp(t, filepath.Join(root, "DCIM", "100MSDCF", "DSC00001.JPG"), importDay(3, 9))
	card := cardwatch.Volume{Path: root, Name: "UNTITLED", FSType: "exfat", Local: true, Total: 64e9, Free: 32e9, Card: true}

	insertCard(t, app, f, card)
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitUntil(time.Second, func() bool { return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled })
	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()
	r.copiedOnDisk(t, "C0001.MP4", "C0002.MP4", "C0003.MP4", "DSC00001.JPG")
	r.finish(nil)
	imp.WaitFor("id:import-show-photos", time.Second)

	// The copies of C0001 and C0002 have thumbnails with their lengths:
	// the camera's, and the one Pica had. C0003's is made when it shows.
	for name, want := range map[string]time.Duration{"C0001.MP4": 8 * time.Second, "C0002.MP4": 3 * time.Second} {
		got, err := cache.Clip(r.file(t, name).Target, true)
		if err != nil || len(got.Frame) == 0 || got.Length != want {
			t.Fatalf("%s's copy: %d bytes, %v, %v; want a frame and %v", name, len(got.Frame), got.Length, err, want)
		}
	}
	if _, err := cache.Clip(r.file(t, "C0003.MP4").Target, true); !errors.Is(err, thumbcache.ErrNotCached) {
		t.Fatalf("C0003.MP4's copy has a thumbnail it never had: %v", err)
	}

	// The grid of where they went shows the two lengths from the cache,
	// and C0003, whose copy has no frame, its size.
	imp.Press("id:import-show-photos")
	app.WaitFor("id:grid", time.Second)
	app.WaitUntil(2*time.Second, func() bool {
		var got []string
		for _, b := range app.Query("id:clip-tile-badge") {
			got = append(got, b.Text)
		}
		slices.Sort(got)
		return slices.Equal(got, []string{"0:03", "0:08", fileSize(int64(len(clipHeader(0, 1002))))})
	})
}
