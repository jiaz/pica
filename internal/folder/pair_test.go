package folder

import (
	"slices"
	"testing"
)

func TestGroupPairsCollapsesRAWAndProcessed(t *testing.T) {
	f := Folder{
		Dir: "/photos",
		Names: []string{
			"DSC0001.ARW",
			"DSC0001.JPG",
			"DSC0002.RAF",
			"DSC0003.CR3",
			"dsc0003.jpg",
			"IMG_0004.DNG",
			"IMG_0004.HEIC",
			"standalone.png",
		},
	}

	g, idx := f.GroupPairs("DSC0001.ARW", PreferProcessed, nil)
	wantNames := []string{
		"DSC0001.JPG",
		"DSC0002.RAF",
		"dsc0003.jpg",
		"IMG_0004.HEIC",
		"standalone.png",
	}
	if !slices.Equal(g.Names, wantNames) {
		t.Fatalf("Names = %q, want %q", g.Names, wantNames)
	}
	if idx != 0 || g.Names[idx] != "DSC0001.JPG" {
		t.Fatalf("selected DSC0001.ARW mapped to idx=%d (%q), want 0 (DSC0001.JPG)", idx, g.Names[idx])
	}
	if got := g.Companion("DSC0001.JPG"); got != "DSC0001.ARW" {
		t.Errorf("Companion(DSC0001.JPG) = %q, want DSC0001.ARW", got)
	}
	if got := g.Companion("dsc0003.jpg"); got != "DSC0003.CR3" {
		t.Errorf("Companion(dsc0003.jpg) = %q, want DSC0003.CR3", got)
	}
	if got := g.Companion("IMG_0004.HEIC"); got != "IMG_0004.DNG" {
		t.Errorf("Companion(IMG_0004.HEIC) = %q, want IMG_0004.DNG", got)
	}
	if got := g.Companion("DSC0002.RAF"); got != "" {
		t.Errorf("Companion(unpaired RAW) = %q, want empty", got)
	}
	if got := g.Companion("standalone.png"); got != "" {
		t.Errorf("Companion(standalone.png) = %q, want empty", got)
	}
	// BinarySearch Index still works on the grouped folder.
	if got := g.Index("IMG_0004.HEIC"); got != 3 {
		t.Errorf("Index(IMG_0004.HEIC) = %d, want 3", got)
	}
}

func TestGroupPairsPreferRAW(t *testing.T) {
	f := Folder{
		Dir: "/photos",
		Names: []string{
			"DSC0001.ARW",
			"DSC0001.JPG",
			"DSC0002.RAF",
			"DSC0003.CR3",
			"dsc0003.jpg",
			"IMG_0004.DNG",
			"IMG_0004.HEIC",
			"standalone.png",
		},
	}

	g, idx := f.GroupPairs("dsc0003.jpg", PreferRAW, nil)
	wantNames := []string{
		"DSC0001.ARW",
		"DSC0002.RAF",
		"DSC0003.CR3",
		"IMG_0004.DNG",
		"standalone.png",
	}
	if !slices.Equal(g.Names, wantNames) {
		t.Fatalf("Names = %q, want %q", g.Names, wantNames)
	}
	if idx != 2 || g.Names[idx] != "DSC0003.CR3" {
		t.Fatalf("selected dsc0003.jpg mapped to idx=%d (%q), want 2 (DSC0003.CR3)", idx, g.Names[idx])
	}
	if got := g.Companion("DSC0001.ARW"); got != "DSC0001.JPG" {
		t.Errorf("Companion(DSC0001.ARW) = %q, want DSC0001.JPG", got)
	}
	if got := g.Companion("DSC0003.CR3"); got != "dsc0003.jpg" {
		t.Errorf("Companion(DSC0003.CR3) = %q, want dsc0003.jpg", got)
	}
	if got := g.Companion("IMG_0004.DNG"); got != "IMG_0004.HEIC" {
		t.Errorf("Companion(IMG_0004.DNG) = %q, want IMG_0004.HEIC", got)
	}
}

func TestGroupPairsSwappedAndSwapPairInPlace(t *testing.T) {
	f := Folder{
		Dir:   "/photos",
		Names: []string{"DSC0001.ARW", "DSC0001.BMP", "DSC0001.JPG", "DSC0002.ARW", "DSC0002.JPG"},
	}

	g, idx := f.GroupPairs("DSC0001.JPG", PreferProcessed, nil)
	if want := []string{"DSC0001.BMP", "DSC0001.JPG", "DSC0002.JPG"}; !slices.Equal(g.Names, want) || idx != 1 {
		t.Fatalf("initial grouped Names=%q idx=%d, want %q idx=1", g.Names, idx, want)
	}

	// Swap DSC0001.JPG in place to DSC0001.ARW: index stays 1, Companion flips, Index still finds it.
	swapped, next, ok := g.SwapPair(1)
	if !ok || next != "DSC0001.ARW" {
		t.Fatalf("SwapPair(1) = (%q, %v), want (DSC0001.ARW, true)", next, ok)
	}
	if want := []string{"DSC0001.BMP", "DSC0001.ARW", "DSC0002.JPG"}; !slices.Equal(swapped.Names, want) {
		t.Fatalf("swapped Names = %q, want %q", swapped.Names, want)
	}
	if got := swapped.Companion("DSC0001.ARW"); got != "DSC0001.JPG" {
		t.Fatalf("Companion(DSC0001.ARW) = %q, want DSC0001.JPG", got)
	}
	if got := swapped.Index("DSC0001.ARW"); got != 1 {
		t.Fatalf("Index(DSC0001.ARW) = %d, want 1", got)
	}
	// Unpaired index returns false.
	if _, _, ok := swapped.SwapPair(0); ok {
		t.Fatal("SwapPair on unpaired BMP should return false")
	}

	// GroupPairs with swapped map preserves per-stem override.
	re, ridx := f.GroupPairs("DSC0001.ARW", PreferProcessed, map[string]bool{PairStem("DSC0001.ARW"): true})
	if want := []string{"DSC0001.ARW", "DSC0001.BMP", "DSC0002.JPG"}; !slices.Equal(re.Names, want) || ridx != 0 {
		t.Fatalf("regrouped with swapped map = %q idx=%d, want %q idx=0", re.Names, ridx, want)
	}
	if got := re.Companion("DSC0001.ARW"); got != "DSC0001.JPG" {
		t.Fatalf("regrouped Companion(DSC0001.ARW) = %q, want DSC0001.JPG", got)
	}
}

func TestGroupPairsNoPairsReturnsNilPairsMap(t *testing.T) {
	f := Folder{
		Dir:   "/photos",
		Names: []string{"a.jpg", "b.png", "c.arw"},
	}
	g, idx := f.GroupPairs("b.png", PreferProcessed, nil)
	if !slices.Equal(g.Names, f.Names) {
		t.Fatalf("Names = %q, want %q", g.Names, f.Names)
	}
	if idx != 1 {
		t.Fatalf("idx = %d, want 1", idx)
	}
	if g.Pairs != nil {
		t.Fatalf("Pairs = %v, want nil", g.Pairs)
	}
}

func TestGroupPairsSelectionPreservation(t *testing.T) {
	f := Folder{
		Dir:   "/photos",
		Names: []string{"a.arw", "a.jpg", "b.arw", "b.jpg", "c.png"},
	}
	if g, idx := f.GroupPairs("b.arw", PreferProcessed, nil); idx != 1 || g.Names[idx] != "b.jpg" {
		t.Fatalf("GroupPairs(b.arw) = idx %d (%q), want 1 (b.jpg)", idx, g.Names[idx])
	}
	if g, idx := f.GroupPairs("c.png", PreferProcessed, nil); idx != 2 || g.Names[idx] != "c.png" {
		t.Fatalf("GroupPairs(c.png) = idx %d (%q), want 2 (c.png)", idx, g.Names[idx])
	}
	if g, idx := f.GroupPairs("", PreferProcessed, nil); idx != 0 || g.Names[idx] != "a.jpg" {
		t.Fatalf("GroupPairs('') = idx %d (%q), want 0 (a.jpg)", idx, g.Names[idx])
	}
}

func TestWithoutPrimaryRevealsCompanionWhenRegrouped(t *testing.T) {
	raw := Folder{
		Dir:   "/photos",
		Names: []string{"a.arw", "a.jpg", "b.jpg"},
	}
	afterTrash := raw.Without("a.jpg")
	g, idx := afterTrash.GroupPairs("", PreferProcessed, nil)
	if want := []string{"a.arw", "b.jpg"}; !slices.Equal(g.Names, want) || idx != 0 {
		t.Fatalf("after trashing a.jpg: Names = %q idx = %d, want %q idx 0", g.Names, idx, want)
	}
	if g.Companion("a.arw") != "" {
		t.Fatalf("Companion(a.arw) = %q, want empty", g.Companion("a.arw"))
	}

	afterTrashRAW := raw.Without("a.arw")
	g2, idx2 := afterTrashRAW.GroupPairs("", PreferRAW, nil)
	if want := []string{"a.jpg", "b.jpg"}; !slices.Equal(g2.Names, want) || idx2 != 0 {
		t.Fatalf("after trashing a.arw: Names = %q idx = %d, want %q idx 0", g2.Names, idx2, want)
	}
	if g2.Companion("a.jpg") != "" {
		t.Fatalf("Companion(a.jpg) = %q, want empty", g2.Companion("a.jpg"))
	}
}
