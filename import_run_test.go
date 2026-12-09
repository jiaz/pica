package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/importer"
)

// heldRun is an import a test drives in place of importer.Run: the test
// reports its files started, copied and failed, and ends it; Stop ends it
// as Run does.
type heldRun struct {
	files    []importer.PlannedFile
	opts     importer.RunOptions
	ctx      context.Context
	progress func(importer.RunProgress)
	end      chan heldEnd

	mu  sync.Mutex
	res importer.RunResult
}

type heldEnd struct {
	res importer.RunResult
	err error
}

type heldRuns struct {
	mu   sync.Mutex
	runs []*heldRun
}

// textOf is the text a view shows, or "" when it shows none, as a Text
// with empty content isn't mounted.
func textOf(s *nsgotest.Surface, selector string) string {
	if !s.Exists(selector) {
		return ""
	}
	return s.Find(selector).Text
}

// closeRequests counts the Import window's requests to close. A headless
// second window records them and stays open, so closed closes it as the
// platform would.
type closeRequests struct{ n atomic.Int32 }

func countCloses(t *testing.T) *closeRequests {
	t.Helper()
	c := &closeRequests{}
	prev := closeImportWindow
	closeImportWindow = func(*core.Scope) { c.n.Add(1) }
	t.Cleanup(func() { closeImportWindow = prev })
	return c
}

// closed waits for the window to ask to close, and closes it.
func (c *closeRequests) closed(t *testing.T, app *nsgotest.App, imp *nsgotest.Surface) {
	t.Helper()
	app.WaitUntil(time.Second, func() bool { return c.n.Load() > 0 })
	c.n.Store(0)
	imp.Close()
	app.WaitUntil(time.Second, func() bool { return len(app.Surfaces()) == 1 })
}

// holdRuns makes every import a heldRun.
func holdRuns(t *testing.T) *heldRuns {
	t.Helper()
	h := &heldRuns{}
	prev := importRun
	importRun = func(ctx context.Context, files []importer.PlannedFile, opts importer.RunOptions, progress func(importer.RunProgress)) (importer.RunResult, error) {
		r := &heldRun{files: files, opts: opts, ctx: ctx, progress: progress, end: make(chan heldEnd, 1)}
		h.mu.Lock()
		h.runs = append(h.runs, r)
		h.mu.Unlock()
		select {
		case e := <-r.end:
			return e.res, e.err
		case <-ctx.Done():
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.res, ctx.Err()
		}
	}
	t.Cleanup(func() { importRun = prev })
	return h
}

func (h *heldRuns) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.runs)
}

func (h *heldRuns) last() *heldRun {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.runs[len(h.runs)-1]
}

// file is the run's file named name.
func (r *heldRun) file(t *testing.T, name string) importer.PlannedFile {
	t.Helper()
	for _, f := range r.files {
		if f.File.Name == name {
			return f
		}
	}
	t.Fatalf("%s is not in the import", name)
	return importer.PlannedFile{}
}

// names are the run's files' names.
func (r *heldRun) names() []string {
	var out []string
	for _, f := range r.files {
		out = append(out, f.File.Name)
	}
	slices.Sort(out)
	return out
}

func (r *heldRun) report(ev importer.RunEvent, f importer.PlannedFile, written int64, err error) {
	r.mu.Lock()
	p := importer.RunProgress{
		Event: ev, File: f, Source: f.File.Path, Target: f.Target, Err: err,
		FilesDone: len(r.res.Copied), FilesFailed: len(r.res.Failed), FilesTotal: len(r.files),
		BytesDone: r.res.BytesDone + written, BytesTotal: importer.RequiredBytes(r.files),
	}
	r.mu.Unlock()
	r.progress(p)
}

// started reports name started, and written bytes of it copied.
func (r *heldRun) started(t *testing.T, name string, written int64) {
	t.Helper()
	f := r.file(t, name)
	r.report(importer.EventFileStarted, f, 0, nil)
	if written > 0 {
		r.report(importer.EventFileProgress, f, written, nil)
	}
}

// copied reports name started and copied.
func (r *heldRun) copied(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		f := r.file(t, name)
		r.report(importer.EventFileStarted, f, 0, nil)
		r.mu.Lock()
		r.res.Copied = append(r.res.Copied, importer.CopiedFile{File: f, Source: f.File.Path, Target: f.Target, Verified: r.opts.Verify})
		r.res.BytesDone += f.File.Size
		r.mu.Unlock()
		r.report(importer.EventFileFinished, f, 0, nil)
	}
}

// failed reports name started and failed with err.
func (r *heldRun) failed(t *testing.T, name string, err error) {
	t.Helper()
	f := r.file(t, name)
	r.report(importer.EventFileStarted, f, 0, nil)
	r.mu.Lock()
	r.res.Failed = append(r.res.Failed, importer.FailedFile{File: f, Err: err})
	r.mu.Unlock()
	r.report(importer.EventFileFailed, f, 0, err)
}

// finish ends the run with what was reported, and err.
func (r *heldRun) finish(err error) {
	r.mu.Lock()
	res := r.res
	r.mu.Unlock()
	r.end <- heldEnd{res, err}
}

// runMarks are the listed tiles' marks in the import, by name: "" for a
// tile with its box.
func runMarks(s *nsgotest.Surface) map[string]string {
	out := map[string]string{}
	for _, v := range inReadingOrder(s, "id:import-tile") {
		if m := within(v, "import-run-mark"); m != nil {
			out[v.Props.Label] = m.Props.Label
		} else {
			out[v.Props.Label] = ""
		}
	}
	return out
}

// dayTexts are what the day headers say of their days, in order.
func dayTexts(s *nsgotest.Surface) []string {
	return texts(s, "id:import-day-counts")
}

// photosStorage keeps photos as the chosen Photos folder.
func photosStorage(t *testing.T, photos string) map[string]string {
	t.Helper()
	return map[string]string{"import.photoDestinations": persistedJSON(t, []string{photos})}
}

// importShowing says whether an import's result offers a Show.
func importShowing(imp *nsgotest.Surface) bool {
	for _, what := range []string{"photos", "videos", "both"} {
		if imp.Exists("id:import-show-" + what) {
			return true
		}
	}
	return false
}

var importCardFiles = []string{"C0001.MP4", "DSC00001.png", "DSC00002.png", "DSC00003.png", "DSC00004.png", "DSC00005.ARW", "DSC00005.JPG"}

func TestImportIsOffUntilItCanImport(t *testing.T) {
	runs := holdRuns(t)

	// No Photos folder.
	_, imp, _ := openPicking(t, nil)
	start := imp.Find("id:import-start")
	if !start.Props.Disabled || allText(start) != "Import 6 Items" {
		t.Fatalf("Import with no Photos folder: %q, disabled %v", allText(start), start.Props.Disabled)
	}
	imp.Key("enter")
	imp.Settle()
	if runs.count() != 0 {
		t.Fatal("Enter imported with no Photos folder chosen")
	}
}

func TestImportIsOffWithNothingTickedAndWhilePlanning(t *testing.T) {
	runs := holdRuns(t)
	photos := newDir(t, "Photos")

	// Hold every plan after the first until the test lets it go.
	var mu sync.Mutex
	held := 0
	release := make(chan struct{})
	_, imp, plans := openPicking(t, photosStorage(t, photos))
	recorded := importPlan
	t.Cleanup(func() { importPlan = recorded })
	importPlan = func(ctx context.Context, items []importer.Item, dest importer.Destinations, layout importer.Layout, h *importer.History) ([]importer.PlannedItem, error) {
		mu.Lock()
		held++
		mu.Unlock()
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return recorded(ctx, items, dest, layout, h)
	}
	if start := imp.Find("id:import-start"); start.Props.Disabled {
		t.Fatal("Import is off with everything ticked and a Photos folder")
	}

	// Nothing ticked.
	imp.Press("id:import-untick-all")
	if start := imp.Find("id:import-start"); !start.Props.Disabled || allText(start) != "Import" {
		t.Fatalf("Import with nothing ticked: %q, disabled %v", allText(start), start.Props.Disabled)
	}
	imp.Press("id:import-tick-all")
	if start := imp.Find("id:import-start"); start.Props.Disabled || allText(start) != "Import 6 Items" {
		t.Fatalf("Import ticked again: %q, disabled %v", allText(start), start.Props.Disabled)
	}

	// A plan running, whose targets the import would take.
	n := plans.count()
	imp.Press("id:import-layout")
	imp.WaitFor("id:import-layout:date", time.Second)
	imp.Press("id:import-layout:date")
	imp.WaitUntil(time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return held == 1 })
	if start := imp.Find("id:import-start"); !start.Props.Disabled {
		t.Fatal("Import is on while a plan runs")
	}
	imp.Key("enter")
	imp.Settle()
	if runs.count() != 0 {
		t.Fatal("Enter imported while a plan ran")
	}
	close(release)
	imp.WaitUntil(time.Second, func() bool { return plans.count() > n })
	imp.WaitUntil(time.Second, func() bool { return !imp.Find("id:import-start").Props.Disabled })

	// Enter imports, into the plan's targets.
	imp.Key("enter")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	if got := runs.last().file(t, "DSC00001.png").Target; got != filepath.Join(photos, "2026-12-01", "DSC00001.png") {
		t.Fatalf("DSC00001.png goes to %q", got)
	}
}

func TestImportRunsWhatIsTicked(t *testing.T) {
	runs := holdRuns(t)
	photos := newDir(t, "Photos")
	app, imp, _ := openPicking(t, photosStorage(t, photos))

	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()
	if got := r.names(); !slices.Equal(got, importCardFiles) {
		t.Fatalf("imported %q, want %q", got, importCardFiles)
	}
	if !r.opts.Verify || !strings.HasSuffix(r.opts.SourceRoot, "UNTITLED") || !slices.Equal(r.opts.DestRoots, []string{photos}) || r.opts.History == nil {
		t.Fatalf("options %+v", r.opts)
	}

	// It holds off sleep, not the display.
	if len(app.Awake) != 1 || app.Awake[0].Display || app.Awake[0].Reason != "Importing photos" {
		t.Fatalf("keep-awake holds %+v", app.Awake)
	}

	// Every tile waits; the sidebar, the filter bar and the boxes are locked.
	imp.WaitFor("id:import-stop", time.Second)
	for name, mark := range runMarks(imp) {
		if mark != "Waiting" {
			t.Fatalf("%s's mark is %q, want Waiting", name, mark)
		}
	}
	for _, id := range []string{"import-subfolders", "import-verify", "import-eject"} {
		if !imp.Find("id:" + id).Props.Disabled {
			t.Fatalf("%s responds while importing", id)
		}
	}
	if !imp.Find("id:import-day-tick >> nth=0").Props.Disabled {
		t.Fatal("a day's box responds while importing")
	}
	imp.Press("id:import-status:all")
	if !imp.Find("id:import-status:new").Props.Checked {
		t.Fatal("the filter bar changed while importing")
	}
	if imp.Exists("id:import-start") || imp.Exists("id:import-tile-size") {
		t.Fatal("the bottom bar still offers Import while importing")
	}

	// A file being copied fills its tile's mark, and its day says where
	// the import is.
	r.started(t, "DSC00001.png", 10)
	imp.WaitUntil(time.Second, func() bool { return runMarks(imp)["DSC00001.png"] == "Copying" })
	if got := dayTexts(imp)[0]; got != "DSC00001.png · 1 of 2" {
		t.Fatalf("the day being copied says %q", got)
	}
	if got := imp.Find("id:import-run-count").Text; !strings.HasPrefix(got, "0 of 6 · ") {
		t.Fatalf("progress says %q", got)
	}
	if got := textOf(imp, "id:import-run-rate"); got != "" {
		t.Fatalf("the speed shows before a second has passed: %q", got)
	}

	// Copied, it has a tick; the speed and the time left show after a
	// second.
	app.Advance(2 * time.Second)
	r.copied(t, "DSC00001.png")
	imp.WaitUntil(time.Second, func() bool { return runMarks(imp)["DSC00001.png"] == "Copied" })
	if got := imp.Find("id:import-run-count").Text; !strings.HasPrefix(got, "1 of 6 · ") {
		t.Fatalf("progress says %q", got)
	}
	if got := textOf(imp, "id:import-run-rate"); !strings.Contains(got, " KB/s · about ") || !strings.HasSuffix(got, " min left") {
		t.Fatalf("speed says %q", got)
	}

	// A file that fails marks its tile, and its day says so.
	r.failed(t, "DSC00002.png", errors.New("input/output error"))
	imp.WaitUntil(time.Second, func() bool { return runMarks(imp)["DSC00002.png"] == "Failed" })
	if got := dayTexts(imp)[0]; got != "2 photos · 1 failed" {
		t.Fatalf("the day with a failure says %q", got)
	}

	// A day done says it was copied and verified.
	r.copied(t, "DSC00003.png", "DSC00004.png", "DSC00005.ARW", "DSC00005.JPG")
	imp.WaitUntil(time.Second, func() bool { return dayTexts(imp)[1] == "3 photos · copied and verified" })
	r.copied(t, "C0001.MP4")
	r.finish(nil)

	// It ends: what was imported and what failed, sleep allowed again, and
	// the Failed chip, chosen, listing what failed, with Try Again.
	imp.WaitFor("id:import-result", time.Second)
	if got := imp.Find("id:import-result").Text; got != "5 of 6 imported · 1 failed, still on the card" {
		t.Fatalf("result says %q", got)
	}
	if len(app.Awake) != 0 {
		t.Fatalf("still holding off sleep: %+v", app.Awake)
	}
	if got := tileNames(imp); !slices.Equal(got, []string{"DSC00002.png"}) {
		t.Fatalf("tiles after the import: %q", got)
	}
	if chip := imp.Find("id:import-failed"); !chip.Props.Checked || allText(chip) != "Failed 1" {
		t.Fatalf("the Failed chip says %q, chosen %v", allText(chip), chip.Props.Checked)
	}
	if marks := runMarks(imp); marks["DSC00002.png"] != "Failed" {
		t.Fatalf("marks after the import: %v", marks)
	}
	if !imp.Find("id:import-subfolders").Props.Disabled {
		t.Fatal("the sidebar unlocked with the result showing")
	}
	if importShowing(imp) || !imp.Exists("id:import-try-again") {
		t.Fatal("the result offers Show, or no Try Again, with a file failed")
	}

	// The chip turned off, the filter lists everything again.
	imp.Press("id:import-failed")
	imp.WaitUntil(time.Second, func() bool { return len(tileNames(imp)) == 6 })
	if marks := runMarks(imp); marks["DSC00001.png"] != "Copied" || marks["DSC00002.png"] != "Failed" || marks["C0001.MP4"] != "Copied" {
		t.Fatalf("marks with the Failed chip off: %v", marks)
	}

	// Done closes the window.
	closes := countCloses(t)
	imp.Press("id:import-done")
	closes.closed(t, app, imp)
}

func TestImportTryAgain(t *testing.T) {
	runs := holdRuns(t)
	photos := newDir(t, "Photos")
	app, f := startImport(t, photosStorage(t, photos))
	card := importCard(t, app)
	insertCard(t, app, f, card)
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitUntil(time.Second, func() bool { return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled })

	// Two files fail; the card stays in.
	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()
	r.copied(t, "DSC00001.png", "DSC00003.png", "DSC00004.png", "C0001.MP4")
	r.failed(t, "DSC00002.png", errors.New("input/output error"))
	r.failed(t, "DSC00005.ARW", importer.ErrVerifyMismatch)
	r.copied(t, "DSC00005.JPG")
	// The RAW's JPEG is on disk, as a real run leaves it.
	jpg := r.file(t, "DSC00005.JPG")
	data, err := os.ReadFile(jpg.File.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(jpg.Target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jpg.Target, data, 0o644); err != nil {
		t.Fatal(err)
	}
	r.finish(nil)
	imp.WaitFor("id:import-try-again", time.Second)
	imp.WaitUntil(time.Second, func() bool { return !imp.Find("id:import-try-again").Props.Disabled })
	if got := tileNames(imp); !slices.Equal(got, []string{"DSC00002.png", "DSC00005.ARW"}) {
		t.Fatalf("Failed lists %q", got)
	}
	if got := f.ejects(); len(got) != 0 {
		t.Fatalf("ejected %q with files failed", got)
	}

	// Try Again copies only the files that failed, the RAW's JPEG copied
	// already left out.
	imp.Press("id:import-try-again")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 2 })
	r = runs.last()
	if got := r.names(); !slices.Equal(got, []string{"DSC00002.png", "DSC00005.ARW"}) {
		t.Fatalf("Try Again copies %q", got)
	}
	imp.WaitFor("id:import-stop", time.Second)
	if marks := runMarks(imp); marks["DSC00002.png"] != "Waiting" || marks["DSC00005.ARW"] != "Waiting" {
		t.Fatalf("marks trying again: %v", marks)
	}

	// Through with nothing failed, the chip goes, the card is ejected and
	// Show Photos is back.
	r.copied(t, "DSC00002.png", "DSC00005.ARW")
	r.finish(nil)
	imp.WaitFor("id:import-show-photos", time.Second)
	if got := imp.Find("id:import-result").Text; !strings.HasPrefix(got, "2 photos imported · ") {
		t.Fatalf("result says %q", got)
	}
	if imp.Exists("id:import-failed") || imp.Exists("id:import-try-again") {
		t.Fatal("the Failed chip or Try Again stays after everything was imported")
	}
	app.WaitUntil(time.Second, func() bool { return slices.Equal(f.ejects(), []string{card.Path}) })
}

func TestImportStop(t *testing.T) {
	runs := holdRuns(t)
	photos := newDir(t, "Photos")
	app, imp, _ := openPicking(t, photosStorage(t, photos))
	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()
	r.copied(t, "DSC00001.png")
	r.started(t, "DSC00002.png", 100)
	imp.WaitUntil(time.Second, func() bool { return runMarks(imp)["DSC00002.png"] == "Copying" })

	imp.Press("id:import-stop")
	imp.WaitFor("id:import-result", time.Second)
	if r.ctx.Err() == nil {
		t.Fatal("Stop didn't stop the import")
	}
	if got := imp.Find("id:import-result").Text; got != "Stopped · 1 of 6 imported" {
		t.Fatalf("result says %q", got)
	}
	marks := runMarks(imp)
	if marks["DSC00001.png"] != "Copied" || marks["DSC00002.png"] != "" || marks["DSC00003.png"] != "" {
		t.Fatalf("marks after Stop: %v", marks)
	}
	if len(app.Awake) != 0 {
		t.Fatalf("still holding off sleep: %+v", app.Awake)
	}
}

func TestImportSaysWhatStoppedIt(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{importer.ErrSourceGone, "“UNTITLED” was disconnected · 1 of 6 imported"},
		{importer.ErrDestGone, "“Photos” was disconnected · 1 of 6 imported"},
		{importer.ErrNoSpace, "“Photos” is full · 1 of 6 imported"},
	} {
		t.Run(tc.err.Error(), func(t *testing.T) {
			runs := holdRuns(t)
			photos := newDir(t, "Photos")
			_, imp, _ := openPicking(t, photosStorage(t, photos))
			imp.Press("id:import-start")
			imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
			r := runs.last()
			r.copied(t, "DSC00001.png")
			r.failed(t, "DSC00002.png", tc.err)
			r.finish(tc.err)
			imp.WaitFor("id:import-result", time.Second)
			if got := imp.Find("id:import-result").Text; got != tc.want {
				t.Fatalf("result says %q, want %q", got, tc.want)
			}
		})
	}
}

func TestImportCopiesAndShowsThePhotos(t *testing.T) {
	photos := newDir(t, "Photos")
	plans := recordPlans(t)
	app, f := startImport(t, photosStorage(t, photos))
	card := importCard(t, app)
	insertCard(t, app, f, card)
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitUntil(time.Second, func() bool { return plans.count() > 0 })
	imp.WaitUntil(time.Second, func() bool { return !imp.Find("id:import-start").Props.Disabled })
	n := plans.count()

	imp.Press("id:import-start")
	imp.WaitFor("id:import-result", 5*time.Second)
	imp.WaitUntil(time.Second, func() bool { return strings.HasSuffix(imp.Find("id:import-result").Text, " · card ejected") })
	got := imp.Find("id:import-result").Text
	if !strings.HasPrefix(got, "5 photos and 1 video imported · ") || !strings.Contains(got, " · every copy verified") {
		t.Fatalf("result says %q", got)
	}

	// The files are in their folders, in the history, and the plan made
	// again reads them as imported.
	for _, rel := range []string{"2026/2026-12-01/DSC00001.png", "2026/2026-12-03/DSC00005.ARW", "2026/2026-12-03/DSC00005.JPG", "2026/2026-12-04/C0001.MP4"} {
		if _, err := os.Stat(filepath.Join(photos, rel)); err != nil {
			t.Fatalf("%s isn't imported: %v", rel, err)
		}
	}
	imp.WaitUntil(time.Second, func() bool { return plans.count() > n })
	for _, it := range plans.last().planned {
		if it.CanCopy() {
			t.Fatalf("%s reads as still to import after the import", it.Item.Name)
		}
	}
	h, err := importer.LoadHistory(importHistoryPath(nil))
	if err != nil || h.Len() != len(importCardFiles) {
		t.Fatalf("history holds %d files (%v), want %d", h.Len(), err, len(importCardFiles))
	}

	// The card was ejected, and the browser stays as it was.
	if got := f.ejects(); !slices.Equal(got, []string{card.Path}) {
		t.Fatalf("ejected %q", got)
	}
	if got := tileNames(imp); len(got) != 6 {
		t.Fatalf("tiles after the import: %q", got)
	}

	// With the clip beside the photos, Show Photos and Videos opens the
	// newest day's folder in the grid and closes the window.
	closes := countCloses(t)
	if got := allText(imp.Find("id:import-show-both")); got != "Show Photos and Videos" {
		t.Fatalf("the result's Show says %q", got)
	}
	imp.Press("id:import-show-both")
	closes.closed(t, app, imp)
	app.WaitFor("id:grid", time.Second)
	if got := app.Find("id:grid").Frame.Size.Width; got == 0 {
		t.Fatal("the grid doesn't show")
	}
	// The clip's day is the newest: Show lands on it, the clip listed.
	app.WaitUntil(time.Second, func() bool { return app.Find("id:nav-folder").Text == "2026-12-04" })
	app.WaitFor("label:C0001.MP4", time.Second)
}

func TestImportEjectsOnlyWhenItShould(t *testing.T) {
	t.Run("switched off", func(t *testing.T) {
		photos := newDir(t, "Photos")
		storage := photosStorage(t, photos)
		storage["import.eject"] = persistedJSON(t, false)
		app, f := startImport(t, storage)
		insertCard(t, app, f, importCard(t, app))
		app.ChooseMenu("File", "Import…")
		imp := importWindowOf(t, app)
		imp.WaitUntil(time.Second, func() bool { return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled })
		if imp.Find("id:import-eject").Props.Checked {
			t.Fatal("the eject switch is on")
		}
		imp.Press("id:import-start")
		imp.WaitFor("id:import-result", 5*time.Second)
		imp.Settle()
		if got := f.ejects(); len(got) != 0 {
			t.Fatalf("ejected %q with the switch off", got)
		}
		if got := imp.Find("id:import-result").Text; strings.Contains(got, "ejected") {
			t.Fatalf("result says %q", got)
		}
	})
	t.Run("a file failed", func(t *testing.T) {
		runs := holdRuns(t)
		photos := newDir(t, "Photos")
		app, f := startImport(t, photosStorage(t, photos))
		insertCard(t, app, f, importCard(t, app))
		app.ChooseMenu("File", "Import…")
		imp := importWindowOf(t, app)
		imp.WaitUntil(time.Second, func() bool { return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled })
		imp.Press("id:import-start")
		imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
		r := runs.last()
		r.failed(t, "DSC00001.png", errors.New("input/output error"))
		r.finish(nil)
		imp.WaitFor("id:import-result", time.Second)
		imp.Settle()
		if got := f.ejects(); len(got) != 0 {
			t.Fatalf("ejected %q with a file failed", got)
		}
	})
	t.Run("a folder", func(t *testing.T) {
		photos := newDir(t, "Photos")
		app, f := startImport(t, photosStorage(t, photos))
		dir := importFolder(t, app, "Trips", 2)
		app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: dir}} }
		app.ChooseMenu("File", "Import…")
		imp := importWindowOf(t, app)
		imp.Press("id:import-empty-choose")
		imp.WaitUntil(time.Second, func() bool { return imp.Exists("id:import-start") && !imp.Find("id:import-start").Props.Disabled })
		if imp.Exists("id:import-eject") {
			t.Fatal("the eject switch shows with no card")
		}
		imp.Press("id:import-start")
		imp.WaitFor("id:import-result", 5*time.Second)
		imp.Settle()
		if got := f.ejects(); len(got) != 0 {
			t.Fatalf("ejected %q importing a folder", got)
		}
		if got := imp.Find("id:import-result").Text; !strings.HasPrefix(got, "2 photos imported · ") || strings.Contains(got, "ejected") {
			t.Fatalf("result says %q", got)
		}
	})
}

func TestImportGoesOnWhileTheWindowIsClosed(t *testing.T) {
	runs := holdRuns(t)
	photos := newDir(t, "Photos")
	// The card stays in after the import, for the window opened last.
	storage := photosStorage(t, photos)
	storage["import.eject"] = persistedJSON(t, false)
	app, imp, _ := openPicking(t, storage)
	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()
	r.copied(t, "DSC00001.png")
	imp.WaitUntil(time.Second, func() bool { return runMarks(imp)["DSC00001.png"] == "Copied" })

	// Closed, the import goes on and keeps holding off sleep.
	imp.Close()
	app.WaitUntil(time.Second, func() bool { return len(app.Surfaces()) == 1 })
	r.copied(t, "DSC00002.png")
	app.Settle()
	if r.ctx.Err() != nil {
		t.Fatal("closing the window stopped the import")
	}
	if len(app.Awake) != 1 {
		t.Fatalf("keep-awake holds %+v with the window closed", app.Awake)
	}

	// Opened again, it shows the import where it is.
	app.ChooseMenu("File", "Import…")
	imp = importWindowOf(t, app)
	imp.WaitFor("id:import-stop", time.Second)
	if marks := runMarks(imp); marks["DSC00001.png"] != "Copied" || marks["DSC00002.png"] != "Copied" || marks["DSC00003.png"] != "Waiting" {
		t.Fatalf("marks after opening again: %v", marks)
	}
	if got := imp.Find("id:import-run-count").Text; !strings.HasPrefix(got, "2 of 6 · ") {
		t.Fatalf("progress says %q", got)
	}

	// Closed again, it ends; opened, it says how it ended.
	imp.Close()
	app.WaitUntil(time.Second, func() bool { return len(app.Surfaces()) == 1 })
	r.copied(t, "DSC00003.png", "DSC00004.png", "DSC00005.ARW", "DSC00005.JPG", "C0001.MP4")
	r.finish(nil)
	app.WaitUntil(time.Second, func() bool { return len(app.Awake) == 0 })
	app.ChooseMenu("File", "Import…")
	imp = importWindowOf(t, app)
	imp.WaitFor("id:import-result", time.Second)

	// Closed with the result showing, the window starts over next time.
	imp.Close()
	app.WaitUntil(time.Second, func() bool { return len(app.Surfaces()) == 1 })
	app.ChooseMenu("File", "Import…")
	imp = importWindowOf(t, app)
	imp.WaitFor("id:import-filter-bar", time.Second)
	if imp.Exists("id:import-result") {
		t.Fatal("the last import's result shows in a new window")
	}
}

func TestImportVerifyOption(t *testing.T) {
	runs := holdRuns(t)
	photos := newDir(t, "Photos")
	_, imp, _ := openPicking(t, photosStorage(t, photos))
	if !imp.Find("id:import-verify").Props.Checked || !imp.Find("id:import-eject").Props.Checked {
		t.Fatal("Verify copies and Eject card start off")
	}
	imp.Press("id:import-verify")
	imp.Press("id:import-start")
	imp.WaitUntil(time.Second, func() bool { return runs.count() == 1 })
	r := runs.last()
	if r.opts.Verify {
		t.Fatal("verifying with the switch off")
	}
	r.copied(t, "DSC00001.png", "DSC00002.png")
	imp.WaitUntil(time.Second, func() bool { return dayTexts(imp)[0] == "2 photos · copied" })
}

func TestImportCancelClosesTheWindow(t *testing.T) {
	closes := countCloses(t)
	app, imp, _ := openPicking(t, nil)
	imp.Press("id:import-cancel")
	closes.closed(t, app, imp)

	// So does Command-W.
	app.ChooseMenu("File", "Import…")
	imp = importWindowOf(t, app)
	imp.WaitFor("id:import-filter-bar", time.Second)
	imp.Key("mod+w")
	closes.closed(t, app, imp)
}

func TestImportSizesAndDurations(t *testing.T) {
	for _, tc := range []struct {
		part, whole int64
		p, w        string
	}{
		{6_100_000_000, 15_900_000_000, "6.1", "15.9 GB"},
		{0, 629_000_000, "0", "629 MB"},
		{96_000_000, 1_500_000_000, "0.1", "1.5 GB"},
		{512, 900, "512", "900 bytes"},
	} {
		if p, w := importSizes(tc.part, tc.whole); p != tc.p || w != tc.w {
			t.Errorf("importSizes(%d, %d) = %q, %q; want %q, %q", tc.part, tc.whole, p, w, tc.p, tc.w)
		}
	}
}
