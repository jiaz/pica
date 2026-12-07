package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/importer"
)

// planCall is one plan the Import window made: what it planned against,
// and what it found.
type planCall struct {
	dest    importer.Destinations
	layout  importer.Layout
	history *importer.History
	planned []importer.PlannedItem
	err     error
}

// planLog records the window's plans.
type planLog struct {
	mu    sync.Mutex
	calls []planCall
}

// recordPlans records every plan the window makes, with the day the
// Organize popup's examples show fixed at December 6th, 2026, and the
// history kept in a file of the test's own.
func recordPlans(t *testing.T) *planLog {
	t.Helper()
	l := &planLog{}
	prev, prevToday, prevHistory := importPlan, importToday, importHistoryPath
	history := filepath.Join(t.TempDir(), importHistoryFile)
	importHistoryPath = func(*core.Scope) string { return history }
	importToday = func() importer.Day { return importer.Day{Year: 2026, Month: time.December, Day: 6} }
	importPlan = func(ctx context.Context, items []importer.Item, dest importer.Destinations, layout importer.Layout, h *importer.History) ([]importer.PlannedItem, error) {
		planned, err := prev(ctx, items, dest, layout, h)
		l.mu.Lock()
		l.calls = append(l.calls, planCall{dest, layout, h, planned, err})
		l.mu.Unlock()
		return planned, err
	}
	t.Cleanup(func() { importPlan, importToday, importHistoryPath = prev, prevToday, prevHistory })
	return l
}

func (l *planLog) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.calls)
}

func (l *planLog) last() planCall {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.calls) == 0 {
		return planCall{}
	}
	return l.calls[len(l.calls)-1]
}

// target is where the last plan puts the file named name.
func (l *planLog) target(name string) string {
	for _, it := range l.last().planned {
		for _, f := range it.Files {
			if f.File.Name == name {
				return f.Target
			}
		}
	}
	return ""
}

// allText is what v and the views in it show, joined by spaces.
func allText(v *nsgotest.View) string {
	var parts []string
	var walk func(v *nsgotest.View)
	walk = func(v *nsgotest.View) {
		if v.Text != "" {
			parts = append(parts, v.Text)
		}
		for _, c := range v.Children {
			walk(c)
		}
	}
	walk(v)
	return strings.Join(parts, " ")
}

// newDir makes a folder called name in a new temporary folder.
func newDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// openCardImport opens the Import window on the card importCard builds,
// and waits for its days.
func openCardImport(t *testing.T, storage map[string]string) (*nsgotest.App, *nsgotest.Surface) {
	t.Helper()
	app, f := startImport(t, storage)
	insertCard(t, app, f, importCard(t, app))
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitFor("id:import-day >> nth=0", time.Second)
	return app, imp
}

// menuIDs are the test ids of the open popup's items.
func menuIDs(s *nsgotest.Surface) []string {
	var out []string
	for _, v := range s.Query("role:menuitem") {
		out = append(out, v.Props.TestID)
	}
	return out
}

func TestImportPhotosFolderIsChosenAndRemembered(t *testing.T) {
	plans := recordPlans(t)
	app, imp := openCardImport(t, nil)

	// No folder yet: the control asks for one, the days land nowhere, and
	// the items are judged by the history alone.
	if got := allText(imp.Find("id:import-photos")); got != "Choose Folder…" {
		t.Fatalf("Photos = %q, want it to ask for a folder", got)
	}
	if got := imp.Query("id:import-day-target"); len(got) != 0 {
		t.Fatalf("%d days say where they land with no Photos folder", len(got))
	}
	if got := plans.last().dest; got != (importer.Destinations{}) {
		t.Fatalf("planned against %+v, want no destination", got)
	}

	photos := newDir(t, "Photos")
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: photos}} }
	n := plans.count()
	imp.Press("id:import-photos")
	imp.WaitUntil(time.Second, func() bool { return strings.HasSuffix(allText(imp.Find("id:import-photos")), "Photos") })
	imp.WaitUntil(time.Second, func() bool { return plans.count() > n })
	if got := plans.last().dest.Photos; got != photos {
		t.Fatalf("planned into %q, want %q", got, photos)
	}
	if got, want := plans.target("DSC00003.png"), filepath.Join(photos, "2026", "2026-12-03", "DSC00003.png"); got != want {
		t.Fatalf("DSC00003.png goes to %q, want %q", got, want)
	}
	if got, want := texts(imp, "id:import-day-target"), []string{"→ 2026/2026-12-01", "→ 2026/2026-12-03", "→ 2026/2026-12-04"}; !slices.Equal(got, want) {
		t.Fatalf("days land in %q, want %q", got, want)
	}
	imp.WaitFor("id:import-free", time.Second)
	if got := imp.Find("id:import-free").Text; !strings.Contains(got, " free") {
		t.Fatalf("room left = %q", got)
	}

	// Five more: the popup keeps the last five, newest first.
	var chosen []string
	for i := range 5 {
		dir := newDir(t, "Photos")
		chosen = append([]string{dir}, chosen...)
		app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: dir}} }
		imp.Press("id:import-photos")
		imp.WaitFor("id:import-photos-choose", time.Second)
		if i == 0 {
			if got, want := menuIDs(imp), []string{"import-photos-folder:" + photos, "import-photos-choose"}; !slices.Equal(got, want) {
				t.Fatalf("popup = %q, want %q", got, want)
			}
		}
		imp.Press("id:import-photos-choose")
		imp.WaitUntil(time.Second, func() bool { return plans.last().dest.Photos == dir })
	}
	saved, _ := app.Storage().GetItem("import.photoDestinations")
	if want := persistedJSON(t, chosen); saved != want {
		t.Fatalf("import.photoDestinations = %s, want %s", saved, want)
	}

	// A remembered one goes first again.
	imp.Press("id:import-photos")
	imp.WaitFor("id:import-photos-folder:"+chosen[3], time.Second)
	imp.Press("id:import-photos-folder:" + chosen[3])
	imp.WaitUntil(time.Second, func() bool { return plans.last().dest.Photos == chosen[3] })
	saved, _ = app.Storage().GetItem("import.photoDestinations")
	if want := persistedJSON(t, []string{chosen[3], chosen[0], chosen[1], chosen[2], chosen[4]}); saved != want {
		t.Fatalf("import.photoDestinations = %s, want %s", saved, want)
	}
}

func TestImportOrganize(t *testing.T) {
	plans := recordPlans(t)
	photos := newDir(t, "Photos")
	app, imp := openCardImport(t, map[string]string{"import.photoDestinations": persistedJSON(t, []string{photos})})
	if got := allText(imp.Find("id:import-layout")); got != "By date 2026/2026-12-06" {
		t.Fatalf("Organize = %q, want by year and date", got)
	}
	choose := func(layout string) {
		t.Helper()
		n := plans.count()
		imp.Press("id:import-layout")
		imp.WaitFor("id:import-layout:"+layout, time.Second)
		imp.Press("id:import-layout:" + layout)
		imp.WaitUntil(time.Second, func() bool { return plans.count() > n })
		if saved, _ := app.Storage().GetItem("import.layout"); saved != persistedJSON(t, layout) {
			t.Fatalf("import.layout = %s, want %q", saved, layout)
		}
	}
	lands := func(want ...string) {
		t.Helper()
		imp.WaitUntil(time.Second, func() bool { return slices.Equal(texts(imp, "id:import-day-target"), want) })
	}
	lands("→ 2026/2026-12-01", "→ 2026/2026-12-03", "→ 2026/2026-12-04")

	choose(importLayoutDate)
	lands("→ 2026-12-01", "→ 2026-12-03", "→ 2026-12-04")
	if got, want := plans.target("DSC00001.png"), filepath.Join(photos, "2026-12-01", "DSC00001.png"); got != want {
		t.Fatalf("DSC00001.png goes to %q, want %q", got, want)
	}

	// One folder: its name comes from the field; with none, the files go
	// straight into the Photos folder.
	choose(importLayoutFolder)
	lands("→ Photos", "→ Photos", "→ Photos")
	if got, want := plans.target("DSC00001.png"), filepath.Join(photos, "DSC00001.png"); got != want {
		t.Fatalf("DSC00001.png goes to %q, want %q", got, want)
	}
	imp.Type("id:import-folder-name", "Trip/Day")
	lands("→ Trip-Day", "→ Trip-Day", "→ Trip-Day")
	imp.WaitUntil(time.Second, func() bool {
		return plans.target("C0001.MP4") == filepath.Join(photos, "Trip-Day", "C0001.MP4")
	})
	if saved, _ := app.Storage().GetItem("import.folderName"); saved != persistedJSON(t, "Trip/Day") {
		t.Fatalf("import.folderName = %s", saved)
	}

	choose(importLayoutYearDate)
	lands("→ 2026/2026-12-01", "→ 2026/2026-12-03", "→ 2026/2026-12-04")
	if got := imp.Query("id:import-folder-name"); len(got) != 0 {
		t.Fatal("the folder name shows by year and date")
	}
}

func TestImportVideosGoWithThePhotos(t *testing.T) {
	plans := recordPlans(t)
	photos, videos := newDir(t, "Photos"), newDir(t, "Videos")
	app, imp := openCardImport(t, map[string]string{"import.photoDestinations": persistedJSON(t, []string{photos})})

	if got := allText(imp.Find("id:import-videos")); got != "With the photos" {
		t.Fatalf("Videos = %q, want with the photos", got)
	}
	if got, want := plans.target("C0001.MP4"), filepath.Join(photos, "2026", "2026-12-04", "C0001.MP4"); got != want {
		t.Fatalf("the clip goes to %q, want %q", got, want)
	}

	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: videos}} }
	imp.Press("id:import-videos")
	imp.WaitFor("id:import-videos-choose", time.Second)
	if got, want := menuIDs(imp), []string{"import-videos-with-photos", "import-videos-choose"}; !slices.Equal(got, want) {
		t.Fatalf("popup = %q, want %q", got, want)
	}
	imp.Press("id:import-videos-choose")
	imp.WaitUntil(time.Second, func() bool { return plans.last().dest.Videos == videos })
	if got, want := plans.target("C0001.MP4"), filepath.Join(videos, "2026", "2026-12-04", "C0001.MP4"); got != want {
		t.Fatalf("the clip goes to %q, want %q", got, want)
	}
	if got, want := plans.target("DSC00001.png"), filepath.Join(photos, "2026", "2026-12-01", "DSC00001.png"); got != want {
		t.Fatalf("DSC00001.png goes to %q, want %q", got, want)
	}
	if got := allText(imp.Find("id:import-videos")); !strings.HasSuffix(got, "Videos") {
		t.Fatalf("Videos = %q, want the folder", got)
	}
	if saved, _ := app.Storage().GetItem("import.videoDestination"); saved != persistedJSON(t, videos) {
		t.Fatalf("import.videoDestination = %s", saved)
	}

	// Back with the photos.
	imp.Press("id:import-videos")
	imp.WaitFor("id:import-videos-folder:"+videos, time.Second)
	imp.Press("id:import-videos-with-photos")
	imp.WaitUntil(time.Second, func() bool { return plans.last().dest.Videos == "" })
	if got := allText(imp.Find("id:import-videos")); got != "With the photos" {
		t.Fatalf("Videos = %q, want with the photos", got)
	}
	if saved, _ := app.Storage().GetItem("import.videoDestination"); saved != persistedJSON(t, "") {
		t.Fatalf("import.videoDestination = %s", saved)
	}

	// A source with no video has no Videos row.
	folder := importFolder(t, app, "Family", 2)
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory { return []core.Directory{{Path: folder}} }
	imp.Press("id:import-source")
	imp.WaitFor("id:import-source-choose", time.Second)
	imp.Press("id:import-source-choose")
	imp.WaitFor("label:Family1.png", time.Second)
	if got := imp.Query("id:import-videos"); len(got) != 0 {
		t.Fatal("a source with no video shows the Videos row")
	}
}

func TestImportPlanKeepsTheListAndCancels(t *testing.T) {
	plans := recordPlans(t)
	photos := newDir(t, "Photos")

	// Hold every plan after the first until the test lets it go, or it is
	// cancelled.
	var mu sync.Mutex
	held := 0
	var cancelled []bool
	release := make(chan struct{})
	recorded := importPlan
	importPlan = func(ctx context.Context, items []importer.Item, dest importer.Destinations, layout importer.Layout, h *importer.History) ([]importer.PlannedItem, error) {
		mu.Lock()
		held++
		first := held == 1
		mu.Unlock()
		if !first {
			select {
			case <-release:
			case <-ctx.Done():
				mu.Lock()
				cancelled = append(cancelled, true)
				mu.Unlock()
				return nil, ctx.Err()
			}
		}
		return recorded(ctx, items, dest, layout, h)
	}
	app, imp := openCardImport(t, map[string]string{"import.photoDestinations": persistedJSON(t, []string{photos})})
	_ = app

	// A plan running keeps the list as it is.
	imp.Press("id:import-layout")
	imp.WaitFor("id:import-layout:date", time.Second)
	imp.Press("id:import-layout:date")
	imp.WaitUntil(time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return held == 2 })
	if got := tileNames(imp); len(got) != 6 {
		t.Fatalf("tiles while planning = %q", got)
	}

	// A newer one cancels it.
	imp.Press("id:import-layout")
	imp.WaitFor("id:import-layout:yearDate", time.Second)
	imp.Press("id:import-layout:yearDate")
	imp.WaitUntil(time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return len(cancelled) == 1 && held == 3 })
	close(release)
	imp.WaitUntil(time.Second, func() bool { return plans.last().layout.Kind == importer.LayoutYearDate && plans.last().err == nil })
	if got := plans.target("DSC00001.png"); got != filepath.Join(photos, "2026", "2026-12-01", "DSC00001.png") {
		t.Fatalf("DSC00001.png goes to %q", got)
	}
}

func TestImportJudgesByTheHistoryWhenThePhotosFolderCantBeRead(t *testing.T) {
	plans := recordPlans(t)
	photos := newDir(t, "Photos")
	day := filepath.Join(photos, "2026", "2026-12-01")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(day, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(day, 0o755) })
	if _, err := os.ReadDir(day); err == nil {
		t.Skip("the folder reads with no permissions: running as root")
	}

	// The clip was imported before.
	app, f := startImport(t, map[string]string{"import.photoDestinations": persistedJSON(t, []string{photos})})
	card := importCard(t, app)
	items, err := importer.Scan(context.Background(), card.Path, importer.ScanOptions{Subfolders: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, err := importer.LoadHistory(importHistoryPath(nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Name == "C0001.MP4" {
			if err := h.Add(it.Fingerprint()); err != nil {
				t.Fatal(err)
			}
		}
	}
	insertCard(t, app, f, card)
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitFor("id:import-day >> nth=0", time.Second)

	last := plans.last()
	if last.dest != (importer.Destinations{}) || last.err != nil {
		t.Fatalf("last plan = %+v, %v; want one by the history alone", last.dest, last.err)
	}
	statuses := map[string]importer.Status{}
	for _, it := range last.planned {
		statuses[it.Item.Name] = it.Main().Status
	}
	if statuses["C0001.MP4"] != importer.StatusAlreadyImported || statuses["DSC00001.png"] != importer.StatusNew {
		t.Fatalf("statuses = %v, want the clip already imported and the photos new", statuses)
	}
}
