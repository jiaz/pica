package pick

import (
	"crypto/sha256"
	"slices"
	"testing"
	"time"

	"github.com/jiaz/pica/internal/importer"
)

func fp(tag string) importer.Fingerprint {
	return importer.Fingerprint(sha256.Sum256([]byte(tag)))
}

type fileSpec struct {
	name   string
	role   importer.FileRole
	size   int64
	status importer.Status
}

func makeItem(idx int, kind importer.ItemKind, day importer.Day, specs ...fileSpec) importer.PlannedItem {
	files := make([]importer.File, len(specs))
	pfiles := make([]importer.PlannedFile, len(specs))
	for i, s := range specs {
		f := importer.File{
			Path:        "/card/DCIM/100MSDCF/" + s.name,
			Name:        s.name,
			Role:        s.role,
			Size:        s.size,
			ModTime:     day.Time(),
			Fingerprint: fp(s.name),
		}
		files[i] = f
		pfiles[i] = importer.PlannedFile{
			ItemIndex: idx,
			File:      f,
			Kind:      kind,
			Day:       day,
			Target:    "/dest/" + day.String() + "/" + s.name,
			Status:    s.status,
		}
	}
	return importer.PlannedItem{
		Item: importer.Item{
			Kind:  kind,
			Name:  specs[0].name,
			Taken: day.Time(),
			Day:   day,
			Files: files,
		},
		Files: pfiles,
	}
}

func fileNames(files []importer.PlannedFile) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.File.Name
	}
	return out
}

func sampleDeck() []importer.PlannedItem {
	d5 := importer.Day{Year: 2026, Month: time.December, Day: 5}
	d6 := importer.Day{Year: 2026, Month: time.December, Day: 6}
	return []importer.PlannedItem{
		// 0: New RAW+JPEG pair with XMP sidecar (Dec 5).
		makeItem(0, importer.KindPhoto, d5,
			fileSpec{"DSC00001.ARW", importer.RoleRAW, 40, importer.StatusNew},
			fileSpec{"DSC00001.JPG", importer.RoleProcessed, 10, importer.StatusNew},
			fileSpec{"DSC00001.XMP", importer.RoleSidecar, 2, importer.StatusNew},
		),
		// 1: New RAW-only photo (Dec 5).
		makeItem(1, importer.KindPhoto, d5,
			fileSpec{"DSC00002.ARW", importer.RoleRAW, 35, importer.StatusNew},
		),
		// 2: New processed still (PNG counts as JPEG/processed still) (Dec 5).
		makeItem(2, importer.KindPhoto, d5,
			fileSpec{"DSC00003.PNG", importer.RoleProcessed, 8, importer.StatusNew},
		),
		// 3: New video with Sony M01.XML and WAV sidecars (Dec 5).
		makeItem(3, importer.KindVideo, d5,
			fileSpec{"C0001.MP4", importer.RoleVideo, 200, importer.StatusNew},
			fileSpec{"C0001M01.XML", importer.RoleSidecar, 1, importer.StatusNew},
			fileSpec{"C0001.WAV", importer.RoleSidecar, 5, importer.StatusNew},
		),
		// 4: Already-imported RAW+JPEG pair (Dec 6).
		makeItem(4, importer.KindPhoto, d6,
			fileSpec{"DSC00004.ARW", importer.RoleRAW, 42, importer.StatusAlreadyImported},
			fileSpec{"DSC00004.JPG", importer.RoleProcessed, 11, importer.StatusAlreadyImported},
		),
		// 5: Partial pair: RAW already there, JPEG new, XMP already there (Dec 6).
		makeItem(5, importer.KindPhoto, d6,
			fileSpec{"DSC00005.ARW", importer.RoleRAW, 44, importer.StatusAlreadyThere},
			fileSpec{"DSC00005.JPG", importer.RoleProcessed, 12, importer.StatusNew},
			fileSpec{"DSC00005.XMP", importer.RoleSidecar, 2, importer.StatusAlreadyThere},
		),
		// 6: Already-there video with .THM sidecar (Dec 6).
		makeItem(6, importer.KindVideo, d6,
			fileSpec{"C0002.MOV", importer.RoleVideo, 150, importer.StatusAlreadyThere},
			fileSpec{"C0002.THM", importer.RoleSidecar, 3, importer.StatusAlreadyThere},
		),
	}
}

func TestImportSetAllFacetCombinations(t *testing.T) {
	items := sampleDeck()
	marks := DefaultMarks(items)

	// Default marks: items with at least one new file are ticked (0,1,2,3,5);
	// items 4 and 6 are unticked.
	for i, want := range []bool{true, true, true, true, false, true, false} {
		if got := marks.IsTicked(items[i].Fingerprint()); got != want {
			t.Fatalf("default marks[%d] = %v, want %v", i, got, want)
		}
	}

	// Exhaustively check all 2 (Status) × 8 (Kind subsets) = 16 combinations.
	type combo struct {
		status OptionID
		kinds  []OptionID
		want   []string
	}
	cases := []combo{
		// Status = New (DSC00005.ARW and DSC00005.XMP are already there, so excluded).
		{StatusNew, nil, nil},
		{StatusNew, []OptionID{KindRAW}, []string{"DSC00001.ARW", "DSC00001.XMP", "DSC00002.ARW"}},
		{StatusNew, []OptionID{KindJPEG}, []string{"DSC00001.JPG", "DSC00001.XMP", "DSC00003.PNG", "DSC00005.JPG"}},
		{StatusNew, []OptionID{KindVideo}, []string{"C0001.MP4", "C0001M01.XML", "C0001.WAV"}},
		{StatusNew, []OptionID{KindRAW, KindJPEG}, []string{"DSC00001.ARW", "DSC00001.JPG", "DSC00001.XMP", "DSC00002.ARW", "DSC00003.PNG", "DSC00005.JPG"}},
		{StatusNew, []OptionID{KindRAW, KindVideo}, []string{"DSC00001.ARW", "DSC00001.XMP", "DSC00002.ARW", "C0001.MP4", "C0001M01.XML", "C0001.WAV"}},
		{StatusNew, []OptionID{KindJPEG, KindVideo}, []string{"DSC00001.JPG", "DSC00001.XMP", "DSC00003.PNG", "C0001.MP4", "C0001M01.XML", "C0001.WAV", "DSC00005.JPG"}},
		{StatusNew, []OptionID{KindRAW, KindJPEG, KindVideo}, []string{"DSC00001.ARW", "DSC00001.JPG", "DSC00001.XMP", "DSC00002.ARW", "DSC00003.PNG", "C0001.MP4", "C0001M01.XML", "C0001.WAV", "DSC00005.JPG"}},

		// Status = All (the imported pair, item 4, starts unticked; files already there are never returned).
		{StatusAll, nil, nil},
		{StatusAll, []OptionID{KindRAW}, []string{"DSC00001.ARW", "DSC00001.XMP", "DSC00002.ARW"}},
		{StatusAll, []OptionID{KindJPEG}, []string{"DSC00001.JPG", "DSC00001.XMP", "DSC00003.PNG", "DSC00005.JPG"}},
		{StatusAll, []OptionID{KindVideo}, []string{"C0001.MP4", "C0001M01.XML", "C0001.WAV"}},
		{StatusAll, []OptionID{KindRAW, KindJPEG}, []string{"DSC00001.ARW", "DSC00001.JPG", "DSC00001.XMP", "DSC00002.ARW", "DSC00003.PNG", "DSC00005.JPG"}},
		{StatusAll, []OptionID{KindRAW, KindVideo}, []string{"DSC00001.ARW", "DSC00001.XMP", "DSC00002.ARW", "C0001.MP4", "C0001M01.XML", "C0001.WAV"}},
		{StatusAll, []OptionID{KindJPEG, KindVideo}, []string{"DSC00001.JPG", "DSC00001.XMP", "DSC00003.PNG", "C0001.MP4", "C0001M01.XML", "C0001.WAV", "DSC00005.JPG"}},
		{StatusAll, []OptionID{KindRAW, KindJPEG, KindVideo}, []string{"DSC00001.ARW", "DSC00001.JPG", "DSC00001.XMP", "DSC00002.ARW", "DSC00003.PNG", "C0001.MP4", "C0001M01.XML", "C0001.WAV", "DSC00005.JPG"}},
	}

	f := DefaultFilter()
	before := marks.Clone()
	for _, tc := range cases {
		f.Set(FacetStatus, tc.status)
		f.Set(FacetKind, tc.kinds...)
		got := fileNames(ImportSet(items, marks, f))
		if len(got) == 0 && len(tc.want) == 0 {
			continue
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("status=%s kinds=%v: got %v, want %v", tc.status, tc.kinds, got, tc.want)
		}
	}

	// Filtering must never change a mark.
	for _, it := range items {
		if marks.Get(it.Fingerprint()) != before.Get(it.Fingerprint()) {
			t.Fatalf("filter changed mark for %s", it.Item.Name)
		}
	}

	// Even if a mark is set directly on an already-there video, ImportSet never includes it under New or All.
	marks.SetTicked(items[6].Fingerprint(), true)
	f.Set(FacetKind, KindVideo)
	for _, st := range []OptionID{StatusNew, StatusAll} {
		f.Set(FacetStatus, st)
		if got := fileNames(ImportSet(items, marks, f)); !slices.Equal(got, []string{"C0001.MP4", "C0001M01.XML", "C0001.WAV"}) {
			t.Fatalf("status=%s video got %v", st, got)
		}
	}

	// Ticked, the imported pair (item 4) is copied again under All, never under New.
	marks.SetTicked(items[4].Fingerprint(), true)
	f.Set(FacetKind, KindRAW)
	f.Set(FacetStatus, StatusAll)
	if got := fileNames(ImportSet(items, marks, f)); !slices.Equal(got, []string{"DSC00001.ARW", "DSC00001.XMP", "DSC00002.ARW", "DSC00004.ARW"}) {
		t.Fatalf("ticked imported pair under All, RAW: got %v", got)
	}
	f.Set(FacetStatus, StatusNew)
	if got := fileNames(ImportSet(items, marks, f)); !slices.Equal(got, []string{"DSC00001.ARW", "DSC00001.XMP", "DSC00002.ARW"}) {
		t.Fatalf("ticked imported pair under New, RAW: got %v", got)
	}

	// Half-imported pair with a NEW sidecar: sidecar follows only when a new main file passes.
	d6 := importer.Day{Year: 2026, Month: time.December, Day: 6}
	halfNewSidecar := []importer.PlannedItem{
		makeItem(0, importer.KindPhoto, d6,
			fileSpec{"DSC00099.ARW", importer.RoleRAW, 40, importer.StatusNew},
			fileSpec{"DSC00099.JPG", importer.RoleProcessed, 10, importer.StatusAlreadyThere},
			fileSpec{"DSC00099.XMP", importer.RoleSidecar, 2, importer.StatusNew},
		),
	}
	hm := DefaultMarks(halfNewSidecar)
	hf := DefaultFilter()
	for _, st := range []OptionID{StatusNew, StatusAll} {
		hf.Set(FacetStatus, st)
		hf.Set(FacetKind, KindRAW, KindJPEG)
		if got := fileNames(ImportSet(halfNewSidecar, hm, hf)); !slices.Equal(got, []string{"DSC00099.ARW", "DSC00099.XMP"}) {
			t.Fatalf("half-pair status=%s raw+jpeg got %v, want ARW+XMP", st, got)
		}
		hf.Set(FacetKind, KindJPEG)
		if got := fileNames(ImportSet(halfNewSidecar, hm, hf)); len(got) != 0 {
			t.Fatalf("half-pair status=%s jpeg-only got %v, want empty", st, got)
		}
	}

	// Summarize aggregates only what will really be copied (excluding DSC00005.XMP).
	s := Summarize(ImportSet(items, DefaultMarks(items), DefaultFilter()))
	wantSummary := Summary{Items: 5, Photos: 4, Videos: 1, Files: 9, Bytes: 40 + 10 + 2 + 35 + 8 + 200 + 1 + 5 + 12}
	if s != wantSummary {
		t.Fatalf("Summarize = %+v, want %+v", s, wantSummary)
	}
}

func TestCrossFacetCountsAndPluggableFailedFacet(t *testing.T) {
	items := sampleDeck()
	f := DefaultFilter()

	assertCounts := func(id FacetID, want []OptionCount) {
		t.Helper()
		got := f.Counts(items, id)
		if !slices.Equal(got, want) {
			t.Fatalf("Counts(%s) = %+v, want %+v", id, got, want)
		}
	}

	// Under Status=New, Kind={RAW,JPEG,Video}:
	// New items: 0,1,2,3,5 (5 total). All items: 7 total.
	// New RAW items: 0,1 (2; item 5's RAW is already there).
	// New JPEG items: 0,2,5 (3).
	// New Video items: 3 (1).
	assertCounts(FacetStatus, []OptionCount{
		{ID: StatusNew, Count: 5, Chosen: true},
		{ID: StatusAll, Count: 7, Chosen: false},
	})
	assertCounts(FacetKind, []OptionCount{
		{ID: KindRAW, Count: 2, Chosen: true},
		{ID: KindJPEG, Count: 3, Chosen: true},
		{ID: KindVideo, Count: 1, Chosen: true},
	})

	// Turn off RAW and JPEG so only Video is active:
	// Status counts reflect Kind={Video} (1 new video, 2 total videos).
	// Kind counts still reflect Status=New (2 RAW, 3 JPEG, 1 Video).
	f.Toggle(FacetKind, KindRAW)
	f.Toggle(FacetKind, KindJPEG)
	assertCounts(FacetStatus, []OptionCount{
		{ID: StatusNew, Count: 1, Chosen: true},
		{ID: StatusAll, Count: 2, Chosen: false},
	})
	assertCounts(FacetKind, []OptionCount{
		{ID: KindRAW, Count: 2, Chosen: false},
		{ID: KindJPEG, Count: 3, Chosen: false},
		{ID: KindVideo, Count: 1, Chosen: true},
	})

	// Switch to Status=All (with Kind restored to all three):
	f.Toggle(FacetStatus, StatusAll)
	f.Set(FacetKind, KindRAW, KindJPEG, KindVideo)
	assertCounts(FacetKind, []OptionCount{
		{ID: KindRAW, Count: 4, Chosen: true},  // items 0,1,4,5
		{ID: KindJPEG, Count: 4, Chosen: true}, // items 0,2,4,5
		{ID: KindVideo, Count: 2, Chosen: true},
	})

	// Plug in a third Failed facet without touching StatusFacet or KindFacet.
	const (
		facetFailed FacetID  = "failed"
		optFailed   OptionID = "failed"
	)
	failedPaths := map[string]bool{
		"/card/DCIM/100MSDCF/DSC00001.ARW": true,
		"/card/DCIM/100MSDCF/C0001.MP4":    true,
	}
	f.AddFacet(Facet{
		ID:      facetFailed,
		Mode:    ModeMulti,
		Options: []OptionID{optFailed},
		Match: func(_ importer.PlannedItem, file importer.PlannedFile, chosen Chosen) bool {
			if !chosen[optFailed] {
				return true
			}
			return failedPaths[file.File.Path]
		},
	})
	assertCounts(facetFailed, []OptionCount{
		{ID: optFailed, Count: 2, Chosen: false},
	})

	// Enable Failed filter: only failed files (plus their sidecars) survive ImportSet,
	// and Kind counts update under Failed=on.
	f.Toggle(facetFailed, optFailed)
	assertCounts(FacetKind, []OptionCount{
		{ID: KindRAW, Count: 1, Chosen: true},
		{ID: KindJPEG, Count: 0, Chosen: true},
		{ID: KindVideo, Count: 1, Chosen: true},
	})
	got := fileNames(ImportSet(items, DefaultMarks(items), f))
	want := []string{"DSC00001.ARW", "DSC00001.XMP", "C0001.MP4", "C0001M01.XML", "C0001.WAV"}
	if !slices.Equal(got, want) {
		t.Fatalf("failed ImportSet = %v, want %v", got, want)
	}

	// RemoveFacet restores normal matching cleanly.
	f.RemoveFacet(facetFailed)
	if len(f.Facets()) != 2 {
		t.Fatalf("Facets len = %d, want 2", len(f.Facets()))
	}
}

func TestDaysGroupingAndListedTickActions(t *testing.T) {
	items := sampleDeck()
	// Shuffle day order in input to verify GroupByDay sorts oldest-first.
	reordered := append(slices.Clone(items[4:]), items[:4]...)
	marks := DefaultMarks(items)
	f := DefaultFilter()

	days := GroupByDay(reordered, marks, f)
	if len(days) != 2 {
		t.Fatalf("got %d days, want 2", len(days))
	}
	d5, d6 := days[0], days[1]
	if d5.Day.String() != "2026-12-05" || d5.Photos != 3 || d5.Videos != 1 || d5.Ticked != 4 || d5.State != TickAll || d5.NextTick() {
		t.Fatalf("unexpected Dec 5 group: %+v", d5)
	}
	if d6.Day.String() != "2026-12-06" || d6.Photos != 1 || d6.Videos != 0 || d6.Ticked != 1 || d6.State != TickAll {
		t.Fatalf("unexpected Dec 6 group: %+v", d6)
	}

	// Narrow filter to Video only and untick Dec 5: Dec 5's hidden photos stay ticked!
	f.Set(FacetKind, KindVideo)
	marks.TickDay(items, f, d5.Day, false)
	if marks.IsTicked(items[3].Fingerprint()) {
		t.Fatal("expected C0001.MP4 to be unticked")
	}
	for _, idx := range []int{0, 1, 2} {
		if !marks.IsTicked(items[idx].Fingerprint()) {
			t.Fatalf("unlisted photo %d should stay ticked", idx)
		}
	}

	// Restore all kinds: Dec 5 is now TickSome (3 of 4 ticked).
	f.Set(FacetKind, KindRAW, KindJPEG, KindVideo)
	days = GroupByDay(items, marks, f)
	if days[0].State != TickSome || days[0].TickedPhotos != 3 || days[0].TickedVideos != 0 || !days[0].NextTick() {
		t.Fatalf("expected TickSome on Dec 5, got %+v", days[0])
	}

	// DayGroup.SetTicked(true) re-ticks Dec 5.
	days[0].SetTicked(&marks, true)
	days = GroupByDay(items, marks, f)
	if days[0].State != TickAll {
		t.Fatalf("expected TickAll after DayGroup.SetTicked, got %+v", days[0].State)
	}

	// UntickAll / TickAll act ONLY on what is listed.
	f.Set(FacetKind, KindRAW)
	marks.UntickAll(items, f)
	if marks.IsTicked(items[0].Fingerprint()) || marks.IsTicked(items[1].Fingerprint()) {
		t.Fatal("listed RAW items should be unticked")
	}
	if !marks.IsTicked(items[2].Fingerprint()) || !marks.IsTicked(items[3].Fingerprint()) || !marks.IsTicked(items[5].Fingerprint()) {
		t.Fatal("unlisted PNG/Video/partial-JPEG items must remain ticked")
	}
	// Under Kind=RAW, Dec 5 now shows TickNone.
	days = GroupByDay(items, marks, f)
	if len(days) != 1 || days[0].State != TickNone {
		t.Fatalf("expected 1 day with TickNone, got %+v", days)
	}

	marks.TickAll(items, f)
	if !marks.IsTicked(items[0].Fingerprint()) || !marks.IsTicked(items[1].Fingerprint()) {
		t.Fatal("listed RAW items should be re-ticked")
	}
	if marks.IsTicked(items[4].Fingerprint()) {
		t.Fatal("unlisted already-imported RAW item 4 must remain unticked")
	}
}

func TestImportedItemsCanBeTickedToCopyAgain(t *testing.T) {
	d4 := importer.Day{Year: 2026, Month: time.December, Day: 4}
	d6 := importer.Day{Year: 2026, Month: time.December, Day: 6}
	items := []importer.PlannedItem{
		// 0: a pair imported before and missing from its target now.
		makeItem(0, importer.KindPhoto, d4,
			fileSpec{"DSC00010.ARW", importer.RoleRAW, 40, importer.StatusAlreadyImported},
			fileSpec{"DSC00010.JPG", importer.RoleProcessed, 10, importer.StatusAlreadyImported},
		),
		// 1: a clip already at its target.
		makeItem(1, importer.KindVideo, d4,
			fileSpec{"C0010.MP4", importer.RoleVideo, 100, importer.StatusAlreadyThere},
		),
		// 2: a photo imported before, missing now.
		makeItem(2, importer.KindPhoto, d6,
			fileSpec{"DSC00011.JPG", importer.RoleProcessed, 10, importer.StatusAlreadyImported},
		),
		// 3: half a pair there: its RAW at its target, its JPEG new.
		makeItem(3, importer.KindPhoto, d6,
			fileSpec{"DSC00012.ARW", importer.RoleRAW, 40, importer.StatusAlreadyThere},
			fileSpec{"DSC00012.JPG", importer.RoleProcessed, 10, importer.StatusNew},
		),
		// 4: new.
		makeItem(4, importer.KindPhoto, d6,
			fileSpec{"DSC00013.JPG", importer.RoleProcessed, 10, importer.StatusNew},
		),
		// 5: half a pair imported: its RAW imported and missing, its JPEG new.
		makeItem(5, importer.KindPhoto, d6,
			fileSpec{"DSC00014.ARW", importer.RoleRAW, 40, importer.StatusAlreadyImported},
			fileSpec{"DSC00014.JPG", importer.RoleProcessed, 10, importer.StatusNew},
		),
		// 6: a photo wholly at its target, with a sidecar that is not.
		makeItem(6, importer.KindPhoto, d6,
			fileSpec{"DSC00015.JPG", importer.RoleProcessed, 10, importer.StatusAlreadyThere},
			fileSpec{"DSC00015.XMP", importer.RoleSidecar, 1, importer.StatusNew},
		),
	}
	ticked := func(m Marks) []int {
		var out []int
		for i, it := range items {
			if m.IsTicked(it.Fingerprint()) {
				out = append(out, i)
			}
		}
		return out
	}

	// Only items with something new start ticked.
	if got := ticked(DefaultMarks(items)); !slices.Equal(got, []int{3, 4, 5, 6}) {
		t.Fatalf("default ticks = %v, want [3 4 5 6]", got)
	}

	all := DefaultFilter()
	all.Set(FacetStatus, StatusAll)
	newOnly := DefaultFilter()

	// Tick All ticks what can be copied among what is listed: under New, the
	// new items; under All, the imported ones too, never what is wholly there.
	var marks Marks
	marks.TickAll(items, newOnly)
	if got := ticked(marks); !slices.Equal(got, []int{3, 4, 5}) {
		t.Fatalf("Tick All under New = %v, want [3 4 5]", got)
	}
	marks.TickAll(items, all)
	if got := ticked(marks); !slices.Equal(got, []int{0, 2, 3, 4, 5}) {
		t.Fatalf("Tick All under All = %v, want [0 2 3 4 5]", got)
	}

	// The item and day helpers refuse what is wholly there.
	var direct Marks
	direct.SetTickedItems(items, true)
	direct.TickDay(items, all, d4, true)
	if got := ticked(direct); !slices.Equal(got, []int{0, 2, 3, 4, 5}) {
		t.Fatalf("item and day helpers ticked %v, want [0 2 3 4 5]", got)
	}

	// A day's box counts what can be ticked: a forced mark on the clip at its
	// target counts for nothing.
	marks.SetTicked(items[1].Fingerprint(), true)
	days := GroupByDay(items, marks, all)
	if days[0].Photos != 1 || days[0].Videos != 1 || days[0].Ticked != 1 || days[0].TickedVideos != 0 || days[0].State != TickAll {
		t.Fatalf("Dec 4 = %+v, want 1 photo and 1 video, 1 ticked, all", days[0])
	}
	if days[1].Photos != 5 || days[1].Ticked != 4 || days[1].State != TickAll {
		t.Fatalf("Dec 6 = %+v, want 5 photos, 4 ticked, all", days[1])
	}
	marks.SetTicked(items[2].Fingerprint(), false)
	if d := GroupByDay(items, marks, all)[1]; d.Ticked != 3 || d.State != TickSome {
		t.Fatalf("Dec 6 with the imported photo unticked = %+v, want 3 ticked, some", d)
	}
	marks.SetTicked(items[2].Fingerprint(), true)

	// Ticked under All, an imported item is copied; under New it never is.
	if got := fileNames(ImportSet(items, marks, all)); !slices.Equal(got, []string{
		"DSC00010.ARW", "DSC00010.JPG", "DSC00011.JPG", "DSC00012.JPG", "DSC00013.JPG", "DSC00014.ARW", "DSC00014.JPG",
	}) {
		t.Fatalf("set under All = %v", got)
	}
	if got := fileNames(ImportSet(items, marks, newOnly)); !slices.Equal(got, []string{"DSC00012.JPG", "DSC00013.JPG", "DSC00014.JPG"}) {
		t.Fatalf("set under New = %v", got)
	}
	// Unticked, nothing of an imported item is copied under All.
	marks.SetTickedItems(items[:1], false)
	if got := fileNames(ImportSet(items, marks, all)); slices.Contains(got, "DSC00010.ARW") || slices.Contains(got, "DSC00010.JPG") {
		t.Fatalf("an unticked imported pair is in the set: %v", got)
	}
	// What is wholly there never is, even ticked by force: its sidecar has no
	// main file to travel with.
	marks.SetTicked(items[6].Fingerprint(), true)
	if got := fileNames(ImportSet(items, marks, all)); slices.Contains(got, "DSC00015.XMP") || slices.Contains(got, "C0010.MP4") {
		t.Fatalf("a file already there is in the set: %v", got)
	}
}

func TestHighlightGestures(t *testing.T) {
	// 10 items in a 4-column grid:
	// row 0: a b c d
	// row 1: e f g h
	// row 2: i j
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	const cols = 4
	var hl Highlight[string]

	assertSel := func(label string, want ...string) {
		t.Helper()
		got := hl.Ordered(ids)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: ordered = %v, want %v", label, got, want)
		}
	}

	// Empty arrows start at first (Right/Down) or last (Left/Up).
	hl.Arrow(ids, cols, DirRight)
	assertSel("empty right", "a")
	hl.Clear()
	hl.Arrow(ids, cols, DirUp)
	assertSel("empty up", "j")
	hl.Clear()

	// Click + ShiftClick forward, shrink, then reverse across anchor.
	hl.Click(ids, "c")
	assertSel("click c", "c")
	hl.ShiftClick(ids, "f")
	assertSel("shift-click f", "c", "d", "e", "f")
	hl.ShiftClick(ids, "d")
	assertSel("shift-click d (shrink)", "c", "d")
	hl.ShiftClick(ids, "a")
	assertSel("shift-click a (reverse)", "a", "b", "c")
	if a, ok := hl.Anchor(); !ok || a != "c" {
		t.Fatalf("anchor = %q (%v), want c", a, ok)
	}

	// CommandClick adds and removes individual items.
	hl.Click(ids, "b")
	hl.CommandClick(ids, "e")
	hl.CommandClick(ids, "i")
	assertSel("cmd-click add", "b", "e", "i")
	hl.CommandClick(ids, "i")
	assertSel("cmd-click remove focus", "b", "e")
	if f, ok := hl.Focus(); !ok || f != "e" {
		t.Fatalf("focus after removing i = %q (%v), want e", f, ok)
	}
	hl.CommandClick(ids, "b")
	hl.CommandClick(ids, "e")
	if !hl.Empty() {
		t.Fatalf("expected empty after removing all, got %v", hl.Ordered(ids))
	}

	// Vertical arrows stop on first/last row and clamp onto partial last row.
	hl.Click(ids, "b")
	hl.Arrow(ids, cols, DirUp)
	assertSel("top row up stays", "b")
	hl.Arrow(ids, cols, DirRight)
	assertSel("right to c", "c")
	hl.Arrow(ids, cols, DirDown)
	assertSel("down to g", "g")
	hl.Arrow(ids, cols, DirDown)
	assertSel("down from g clamps to j on short last row", "j")
	hl.Arrow(ids, cols, DirDown)
	assertSel("last row down stays", "j")
	hl.Arrow(ids, cols, DirLeft)
	assertSel("left to i", "i")
	hl.Arrow(ids, cols, DirUp)
	assertSel("up to e", "e")

	// ShiftArrow extends and shrinks by row and column around anchor.
	hl.Click(ids, "b")
	hl.ShiftArrow(ids, cols, DirDown)
	assertSel("shift-down from b", "b", "c", "d", "e", "f")
	hl.ShiftArrow(ids, cols, DirRight)
	assertSel("shift-right to g", "b", "c", "d", "e", "f", "g")
	hl.ShiftArrow(ids, cols, DirLeft)
	assertSel("shift-left back to f", "b", "c", "d", "e", "f")
	hl.ShiftArrow(ids, cols, DirUp)
	assertSel("shift-up back to b", "b")
	hl.ShiftArrow(ids, cols, DirLeft)
	assertSel("shift-left across anchor to a", "a", "b")

	// SelectAll, Prune, Clone, Clear.
	hl.SelectAll(ids)
	if hl.Len() != len(ids) {
		t.Fatalf("SelectAll len = %d, want %d", hl.Len(), len(ids))
	}
	snap := hl.Clone()
	hl.Prune([]string{"b", "d", "z"})
	assertSel("pruned", "b", "d")
	if snap.Len() != len(ids) {
		t.Fatal("Clone was mutated by Prune")
	}
	hl.Clear()
	if !hl.Empty() || hl.Len() != 0 {
		t.Fatal("Clear did not reset highlight")
	}
}

func TestToggleAtHighlightedRangeAndUnrelatedItem(t *testing.T) {
	items := sampleDeck()[:5]
	ids := make([]importer.Fingerprint, len(items))
	for i, it := range items {
		ids[i] = it.Fingerprint()
	}

	var marks Marks
	marks.SetTicked(ids[0], true)
	marks.SetTicked(ids[1], false)
	marks.SetTicked(ids[2], true)
	marks.SetTicked(ids[3], false)
	marks.SetTicked(ids[4], true)

	// Highlight range [0..2] (mixed: true, false, true).
	var hl Highlight[importer.Fingerprint]
	hl.Click(ids, ids[0])
	hl.ShiftClick(ids, ids[2])

	// Toggling at ids[0] (currently true) sets ALL highlighted [0..2] to false.
	if got := marks.ToggleAt(ids[0], hl); got != false {
		t.Fatalf("ToggleAt(ids[0]) = %v, want false", got)
	}
	for _, i := range []int{0, 1, 2} {
		if marks.IsTicked(ids[i]) {
			t.Fatalf("item %d should be unticked", i)
		}
	}
	if marks.IsTicked(ids[3]) || !marks.IsTicked(ids[4]) {
		t.Fatal("non-highlighted items must remain untouched")
	}

	// Make range mixed again (0=false, 1=true, 2=false) and toggle at ids[0] (false) -> all true.
	marks.SetTicked(ids[1], true)
	if got := marks.ToggleAt(ids[0], hl); got != true {
		t.Fatalf("ToggleAt(ids[0]) = %v, want true", got)
	}
	for _, i := range []int{0, 1, 2} {
		if !marks.IsTicked(ids[i]) {
			t.Fatalf("item %d should be ticked", i)
		}
	}

	// Toggling at ids[3] (NOT highlighted) changes ONLY ids[3].
	if got := marks.ToggleAt(ids[3], hl); got != true {
		t.Fatalf("ToggleAt(ids[3]) = %v, want true", got)
	}
	if !marks.IsTicked(ids[3]) {
		t.Fatal("ids[3] should now be ticked")
	}
	for _, i := range []int{0, 1, 2, 4} {
		if !marks.IsTicked(ids[i]) {
			t.Fatalf("item %d should remain ticked", i)
		}
	}
}
