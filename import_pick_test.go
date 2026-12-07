package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/importer"
)

// importedBefore puts the card's files named in the import history, as an
// import of them before would.
func importedBefore(t *testing.T, card cardwatch.Volume, names ...string) {
	t.Helper()
	items, err := importer.Scan(context.Background(), card.Path, importer.ScanOptions{Subfolders: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, err := importer.LoadHistory(importHistoryPath(nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if !slices.Contains(names, it.Name) {
			continue
		}
		for _, f := range it.Files {
			if err := h.Add(f.Fingerprint); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// alreadyThere copies the card's items named into photos, where the By year
// and date layout puts them, as an import of them before would.
func alreadyThere(t *testing.T, card cardwatch.Volume, photos string, names ...string) {
	t.Helper()
	items, err := importer.Scan(context.Background(), card.Path, importer.ScanOptions{Subfolders: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if !slices.Contains(names, it.Name) {
			continue
		}
		dir := filepath.Join(photos, importer.Layout{Kind: importer.LayoutYearDate}.Subdir(it.Day))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, f := range it.Files {
			data, err := os.ReadFile(f.Path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, f.Name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// openPicking opens the Import window on the card importCard builds, with
// the files named in imported imported before, and waits for its first
// plan to land. The card holds DSC00001 and 2 on December 1st, DSC00003,
// 4 and the DSC00005 RAW+JPEG pair on the 3rd, and the clip C0001 on the
// 4th.
func openPicking(t *testing.T, storage map[string]string, imported ...string) (*nsgotest.App, *nsgotest.Surface, *planLog) {
	t.Helper()
	return openPickingWith(t, storage, func(card cardwatch.Volume) { importedBefore(t, card, imported...) })
}

// openPickingWith is openPicking with the card prepared by prepare before
// it is inserted.
func openPickingWith(t *testing.T, storage map[string]string, prepare func(card cardwatch.Volume)) (*nsgotest.App, *nsgotest.Surface, *planLog) {
	t.Helper()
	plans := recordPlans(t)
	app, f := startImport(t, storage)
	card := importCard(t, app)
	prepare(card)
	insertCard(t, app, f, card)
	app.ChooseMenu("File", "Import…")
	imp := importWindowOf(t, app)
	imp.WaitFor("id:import-filter-bar", time.Second)
	imp.WaitUntil(time.Second, func() bool { return plans.count() > 0 })
	imp.Settle()
	return app, imp, plans
}

// filterCounts is what the filter bar shows: each choice's name, its
// count, and * when chosen.
func filterCounts(s *nsgotest.Surface) string {
	var parts []string
	for _, id := range []string{"import-status:new", "import-status:all", "import-kind:raw", "import-kind:jpeg", "import-kind:video"} {
		v := s.Find("id:" + id)
		part := allText(v)
		if v.Props.Checked {
			part += "*"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, " | ")
}

// tickedTiles are the listed tiles whose box is ticked, and the greyed
// ones, imported before, in reading order.
func tickedTiles(s *nsgotest.Surface) (ticked, greyed []string) {
	ticked, greyed, _ = tileBoxes(s)
	return ticked, greyed
}

// tileBoxes are the listed tiles whose box is ticked, the greyed ones,
// imported before, and those whose box doesn't respond, wholly at their
// targets, in reading order.
func tileBoxes(s *nsgotest.Surface) (ticked, greyed, dead []string) {
	for _, v := range inReadingOrder(s, "id:import-tile") {
		box := s.Find("label:Import " + v.Props.Label)
		if box.Props.Checked {
			ticked = append(ticked, v.Props.Label)
		}
		if within(v, "import-tile-imported") != nil {
			greyed = append(greyed, v.Props.Label)
		}
		if box.Props.Disabled {
			dead = append(dead, v.Props.Label)
		}
	}
	return ticked, greyed, dead
}

// within is the view in v with the test id id, or nil.
func within(v *nsgotest.View, id string) *nsgotest.View {
	if v.Props.TestID == id {
		return v
	}
	for _, c := range v.Children {
		if got := within(c, id); got != nil {
			return got
		}
	}
	return nil
}

// dayBox is the state of the box of the nth day listed, and its counts.
func dayBox(s *nsgotest.Surface, n int) string {
	days := inReadingOrder(s, "id:import-day")
	if n >= len(days) {
		return "missing"
	}
	box := within(days[n], "import-day-tick")
	state := "none"
	switch {
	case box.Props.Disabled:
		state = "off"
	case box.Props.Indeterminate:
		state = "some"
	case box.Props.Checked:
		state = "all"
	}
	return state + " " + within(days[n], "import-day-counts").Text
}

// pressDayBox presses the box of the nth day listed, by its label: the
// day.
func pressDayBox(s *nsgotest.Surface, n int) {
	s.Press("label:" + within(inReadingOrder(s, "id:import-day")[n], "import-day-tick").Props.Label)
	s.Settle()
}

func TestImportFilterBarCountsAndLists(t *testing.T) {
	_, imp, _ := openPicking(t, nil, "DSC00001.png", "C0001.MP4")
	check := func(step, counts string, tiles []string, summary string) {
		t.Helper()
		imp.Settle()
		if got := filterCounts(imp); got != counts {
			t.Fatalf("%s: filter bar %q, want %q", step, got, counts)
		}
		if got := tileNames(imp); !slices.Equal(got, tiles) {
			t.Fatalf("%s: tiles %q, want %q", step, got, tiles)
		}
		if got := imp.Find("id:import-summary").Text; !strings.HasPrefix(got, summary) {
			t.Fatalf("%s: bottom bar says %q, want %q…", step, got, summary)
		}
	}
	// New lists what has something new, all of it ticked.
	check("at first", "New 4* | All 6 | RAW 1* | JPEG 4* | Video 0*",
		[]string{"DSC00002.png", "DSC00003.png", "DSC00004.png", "DSC00005.ARW"}, "4 photos · ")
	if ticked, greyed := tickedTiles(imp); len(ticked) != 4 || len(greyed) != 0 {
		t.Fatalf("at first: ticked %q, greyed %q", ticked, greyed)
	}

	// Without JPEG, a pair is its RAW alone.
	imp.Press("id:import-kind:jpeg")
	check("JPEG off", "New 1* | All 2 | RAW 1* | JPEG 4 | Video 0*",
		[]string{"DSC00005.ARW"}, "1 photo · ")

	// All lists what was imported before, greyed and unticked, its boxes
	// live: with no Photos folder, nothing is known to be there.
	imp.Press("id:import-kind:jpeg")
	imp.Press("id:import-status:all")
	check("All", "New 4 | All 6* | RAW 1* | JPEG 5* | Video 1*",
		[]string{"DSC00001.png", "DSC00002.png", "DSC00003.png", "DSC00004.png", "DSC00005.ARW", "C0001.MP4"}, "4 photos · ")
	ticked, greyed, dead := tileBoxes(imp)
	if !slices.Equal(greyed, []string{"DSC00001.png", "C0001.MP4"}) || slices.Contains(ticked, "DSC00001.png") || slices.Contains(ticked, "C0001.MP4") || len(dead) != 0 {
		t.Fatalf("All: ticked %q, greyed %q, dead %q; want DSC00001.png and C0001.MP4 greyed and unticked, every box live", ticked, greyed, dead)
	}
	if n := len(imp.Query("id:import-tile-imported")); n != 2 {
		t.Fatalf("All: %d tiles say they are imported, want 2", n)
	}

	// Video alone, under All, lists the clip; the summary has nothing.
	imp.Press("id:import-kind:raw")
	imp.Press("id:import-kind:jpeg")
	check("Video alone", "New 0 | All 1* | RAW 1 | JPEG 5 | Video 1*",
		[]string{"C0001.MP4"}, "Nothing to import")

	// With no kind chosen, nothing is listed, and the browser says so.
	imp.Press("id:import-kind:video")
	check("no kind", "New 0 | All 0* | RAW 1 | JPEG 5 | Video 1",
		nil, "Nothing to import")
	if got := allText(imp.Find("id:import-nothing-listed")); got != "Nothing here matches these filters" {
		t.Fatalf("no kind: the browser says %q", got)
	}
	imp.Press("id:import-kind:video")
	imp.WaitForGone("id:import-nothing-listed", time.Second)
}

func TestImportGreyedItems(t *testing.T) {
	photos := newDir(t, "Photos")
	storage := map[string]string{"import.photoDestinations": persistedJSON(t, []string{photos})}
	// DSC00001.png was imported and is gone from the Photos folder since;
	// the clip was imported and is still there.
	_, imp, plans := openPickingWith(t, storage, func(card cardwatch.Volume) {
		importedBefore(t, card, "DSC00001.png", "C0001.MP4")
		alreadyThere(t, card, photos, "C0001.MP4")
	})
	summary := func(step, want string) {
		t.Helper()
		imp.Settle()
		if got := imp.Find("id:import-summary").Text; !strings.HasPrefix(got, want) {
			t.Fatalf("%s: bottom bar says %q, want %q…", step, got, want)
		}
	}
	boxes := func(step string, wantTicked []string) {
		t.Helper()
		imp.Settle()
		ticked, greyed, dead := tileBoxes(imp)
		if !slices.Equal(ticked, wantTicked) || !slices.Equal(greyed, []string{"DSC00001.png", "C0001.MP4"}) || !slices.Equal(dead, []string{"C0001.MP4"}) {
			t.Fatalf("%s: ticked %q, greyed %q, dead %q; want %q ticked, DSC00001.png and the clip greyed, the clip's box dead", step, ticked, greyed, dead, wantTicked)
		}
	}
	newOnes := []string{"DSC00002.png", "DSC00003.png", "DSC00004.png", "DSC00005.ARW"}
	imp.Press("id:import-status:all")
	boxes("under All", newOnes)
	summary("under All", "4 photos · ")
	if got := dayBox(imp, 2); got != "off 1 video" {
		t.Fatalf("the clip's day box: %q, want off", got)
	}

	// The photo imported before ticks, to be copied again.
	imp.Press("label:Import DSC00001.png")
	boxes("its box", append([]string{"DSC00001.png"}, newOnes...))
	summary("its box", "5 photos · ")
	if got := dayBox(imp, 0); got != "all 2 photos" {
		t.Fatalf("its day box: %q", got)
	}

	// Under New it isn't listed, and isn't copied.
	imp.Press("id:import-status:new")
	summary("under New", "4 photos · ")
	imp.Press("id:import-status:all")
	summary("under All again", "5 photos · ")

	// Space and Tick All leave the clip be; Space unticks the photo.
	imp.Press("label:C0001.MP4")
	imp.Key("space")
	imp.Press("id:import-tick-all")
	boxes("Space and Tick All on the clip", append([]string{"DSC00001.png"}, newOnes...))
	imp.Press("label:DSC00001.png")
	imp.Key("space")
	boxes("Space on the photo", newOnes)
	imp.Press("id:import-tick-all")
	boxes("Tick All", append([]string{"DSC00001.png"}, newOnes...))

	// A new plan keeps the tick; under By date the clip is no longer at its
	// target, and its box responds.
	n := plans.count()
	imp.Press("id:import-layout")
	imp.WaitFor("id:import-layout:date", time.Second)
	imp.Press("id:import-layout:date")
	imp.WaitUntil(time.Second, func() bool { return plans.count() > n && plans.last().layout.Kind == importer.LayoutDate })
	imp.Settle()
	ticked, greyed, dead := tileBoxes(imp)
	if want := append([]string{"DSC00001.png"}, newOnes...); !slices.Equal(ticked, want) || !slices.Equal(greyed, []string{"DSC00001.png", "C0001.MP4"}) || len(dead) != 0 {
		t.Fatalf("By date: ticked %q, greyed %q, dead %q; want %q ticked, every box live", ticked, greyed, dead, want)
	}
	if got := dayBox(imp, 2); got != "none 0 of 1 video" {
		t.Fatalf("By date, the clip's day box: %q", got)
	}
}

func TestImportDayBox(t *testing.T) {
	_, imp, _ := openPicking(t, nil)
	if got := dayBox(imp, 1); got != "all 3 photos" {
		t.Fatalf("at first, Dec 3: %q", got)
	}

	// Unticking one makes it some, and says how many.
	imp.Press("label:Import DSC00003.png")
	imp.Settle()
	if got := dayBox(imp, 1); got != "some 2 of 3 photos" {
		t.Fatalf("one unticked, Dec 3: %q", got)
	}
	if got := imp.Find("id:import-summary").Text; !strings.HasPrefix(got, "4 photos, 1 video · ") {
		t.Fatalf("one unticked: bottom bar says %q", got)
	}

	// Its box ticks the day from some, unticks it from all, and leaves
	// the other days.
	pressDayBox(imp, 1)
	if got := dayBox(imp, 1); got != "all 3 photos" {
		t.Fatalf("pressed from some, Dec 3: %q", got)
	}
	pressDayBox(imp, 1)
	if got := dayBox(imp, 1); got != "none 0 of 3 photos" {
		t.Fatalf("pressed from all, Dec 3: %q", got)
	}
	if got := dayBox(imp, 0); got != "all 2 photos" {
		t.Fatalf("Dec 1 after Dec 3's box: %q", got)
	}
	if got := imp.Find("id:import-summary").Text; !strings.HasPrefix(got, "2 photos, 1 video · ") {
		t.Fatalf("Dec 3 unticked: bottom bar says %q", got)
	}
}

func TestImportTickingAHighlightedRange(t *testing.T) {
	_, imp, _ := openPicking(t, nil)
	ticked := func(step string, names ...string) {
		t.Helper()
		imp.Settle()
		if got, _ := tickedTiles(imp); !slices.Equal(got, names) {
			t.Fatalf("%s: ticked %q, want %q", step, got, names)
		}
	}
	all := []string{"DSC00001.png", "DSC00002.png", "DSC00003.png", "DSC00004.png", "DSC00005.ARW", "C0001.MP4"}
	ticked("at first", all...)

	// A highlighted tile's box takes the highlight with it.
	imp.Press("label:DSC00002.png")
	imp.PressWith("label:DSC00004.png", core.Modifiers{Shift: true})
	imp.Press("label:Import DSC00003.png")
	ticked("box of a highlighted tile", "DSC00001.png", "DSC00005.ARW", "C0001.MP4")
	if got := highlightedTiles(imp); !slices.Equal(got, []string{"DSC00002.png", "DSC00003.png", "DSC00004.png"}) {
		t.Fatalf("the box changed the highlight: %q", got)
	}

	// Another tile's box takes only itself.
	imp.Press("label:Import C0001.MP4")
	ticked("box of another tile", "DSC00001.png", "DSC00005.ARW")

	// Space ticks from the tile the highlight moved to last, here unticked:
	// every highlighted tile is ticked.
	imp.Key("space")
	ticked("space", "DSC00001.png", "DSC00002.png", "DSC00003.png", "DSC00004.png", "DSC00005.ARW")
	imp.Key("space")
	ticked("space again", "DSC00001.png", "DSC00005.ARW")

	// With one tile highlighted, Space ticks it alone.
	imp.Key("right")
	imp.Key("right")
	imp.Key("space")
	ticked("space on one", "DSC00001.png", "DSC00005.ARW", "C0001.MP4")
}

func TestImportTickAllUnderAFilter(t *testing.T) {
	_, imp, _ := openPicking(t, nil)
	summary := func(step, want string) {
		t.Helper()
		imp.Settle()
		if got := imp.Find("id:import-summary").Text; !strings.HasPrefix(got, want) {
			t.Fatalf("%s: bottom bar says %q, want %q…", step, got, want)
		}
	}
	summary("at first", "5 photos, 1 video · ")

	// Untick All takes only what is listed.
	imp.Press("id:import-kind:raw")
	imp.Press("id:import-kind:jpeg")
	summary("Video alone", "1 video · ")
	imp.Press("id:import-untick-all")
	summary("Video alone, unticked", "Nothing to import")

	// Filters never change a tick: the photos are as they were.
	imp.Press("id:import-kind:raw")
	imp.Press("id:import-kind:jpeg")
	summary("everything listed", "5 photos · ")
	if got, _ := tickedTiles(imp); slices.Contains(got, "C0001.MP4") || len(got) != 5 {
		t.Fatalf("ticked %q, want the photos alone", got)
	}

	// Under JPEG alone, Untick All unticks the pair too, which its JPEG
	// lists, and Tick All brings back only what is listed.
	imp.Press("id:import-kind:raw")
	imp.Press("id:import-kind:video")
	imp.Press("id:import-untick-all")
	summary("JPEG alone, unticked", "Nothing to import")
	imp.Press("id:import-kind:raw")
	imp.Press("id:import-kind:video")
	summary("everything listed after", "Nothing to import")
	imp.Press("id:import-kind:jpeg")
	imp.Press("id:import-tick-all")
	summary("RAW and Video, ticked", "1 photo, 1 video · ")
	imp.Press("id:import-kind:jpeg")
	if got, _ := tickedTiles(imp); !slices.Equal(got, []string{"DSC00005.ARW", "C0001.MP4"}) {
		t.Fatalf("ticked %q, want the pair and the clip", got)
	}
}

func TestImportNothingNew(t *testing.T) {
	_, imp, _ := openPicking(t, nil, "DSC00001.png", "DSC00002.png", "DSC00003.png", "DSC00004.png", "DSC00005.ARW", "C0001.MP4")
	imp.WaitFor("id:import-nothing-new", time.Second)
	if got := allText(imp.Find("id:import-nothing-new")); got != "Everything here is already imported Show All" {
		t.Fatalf("nothing new says %q", got)
	}
	if got := filterCounts(imp); got != "New 0* | All 6 | RAW 0* | JPEG 0* | Video 0*" {
		t.Fatalf("filter bar %q", got)
	}
	if got := imp.Find("id:import-summary").Text; got != "Nothing to import" {
		t.Fatalf("bottom bar says %q", got)
	}
	// The bottom bar stays at the bottom, under the message.
	pane, bar, msg := imp.Find("id:import-pane"), imp.Find("id:import-bottom-bar"), imp.Find("id:import-nothing-new")
	if barEnd, paneEnd := onScreen(bar).Y+bar.Frame.Size.Height, onScreen(pane).Y+pane.Frame.Size.Height; barEnd != paneEnd || onScreen(bar).Y < onScreen(msg).Y+msg.Frame.Size.Height {
		t.Fatalf("the bottom bar ends at %v, the pane at %v, the message at %v", barEnd, paneEnd, onScreen(msg).Y+msg.Frame.Size.Height)
	}

	// Show All lists it all, greyed and unticked, each box live.
	imp.Press("id:import-show-all")
	imp.WaitForGone("id:import-nothing-new", time.Second)
	imp.Settle()
	ticked, greyed, dead := tileBoxes(imp)
	if len(ticked) != 0 || len(greyed) != 6 || len(dead) != 0 {
		t.Fatalf("ticked %q, greyed %q, dead %q; want all six greyed and unticked, each box live", ticked, greyed, dead)
	}
	if !imp.Find("id:import-status:all").Props.Checked {
		t.Fatal("Show All didn't choose All")
	}
}

func TestImportTicksSurviveAPlanAndResetWithARead(t *testing.T) {
	photos := newDir(t, "Photos")
	_, imp, plans := openPicking(t, map[string]string{"import.photoDestinations": persistedJSON(t, []string{photos})})
	imp.Press("label:Import DSC00002.png")
	imp.Settle()

	// DSC00001.png is in the folder the By date layout puts it in.
	src := ""
	for _, it := range plans.last().planned {
		if it.Item.Name == "DSC00001.png" {
			src = it.Item.Main().Path
		}
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	day := filepath.Join(photos, "2026-12-01")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(day, "DSC00001.png"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	n := plans.count()
	imp.Press("id:import-layout")
	imp.WaitFor("id:import-layout:date", time.Second)
	imp.Press("id:import-layout:date")
	imp.WaitUntil(time.Second, func() bool { return plans.count() > n && plans.last().layout.Kind == importer.LayoutDate })
	imp.Settle()

	// It lost its tick, wholly at its target; DSC00002.png kept being
	// unticked.
	if got := tileNames(imp); slices.Contains(got, "DSC00001.png") {
		t.Fatalf("New lists %q, with DSC00001.png that is already there", got)
	}
	imp.Press("id:import-status:all")
	imp.Settle()
	ticked, greyed, dead := tileBoxes(imp)
	if want := []string{"DSC00003.png", "DSC00004.png", "DSC00005.ARW", "C0001.MP4"}; !slices.Equal(ticked, want) || !slices.Equal(greyed, []string{"DSC00001.png"}) || !slices.Equal(dead, []string{"DSC00001.png"}) {
		t.Fatalf("after the plan: ticked %q, greyed %q, dead %q; want %q ticked and DSC00001.png greyed, its box dead", ticked, greyed, dead, want)
	}

	// Reading the card again ticks everything new again.
	imp.Press("id:import-subfolders")
	imp.Press("id:import-subfolders")
	imp.WaitFor("id:import-filter-bar", time.Second)
	imp.WaitUntil(time.Second, func() bool {
		ticked, _ := tickedTiles(imp)
		return slices.Contains(ticked, "DSC00002.png")
	})
	ticked, greyed = tickedTiles(imp)
	if want := []string{"DSC00002.png", "DSC00003.png", "DSC00004.png", "DSC00005.ARW", "C0001.MP4"}; !slices.Equal(ticked, want) || !slices.Equal(greyed, []string{"DSC00001.png"}) {
		t.Fatalf("read again: ticked %q, greyed %q; want %q ticked", ticked, greyed, want)
	}
}
