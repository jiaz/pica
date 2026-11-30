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

	g, idx := f.GroupPairs("DSC0001.ARW")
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

func TestGroupPairsNoPairsReturnsNilPairsMap(t *testing.T) {
	f := Folder{
		Dir:   "/photos",
		Names: []string{"a.jpg", "b.png", "c.arw"},
	}
	g, idx := f.GroupPairs("b.png")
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
	if g, idx := f.GroupPairs("b.arw"); idx != 1 || g.Names[idx] != "b.jpg" {
		t.Fatalf("GroupPairs(b.arw) = idx %d (%q), want 1 (b.jpg)", idx, g.Names[idx])
	}
	if g, idx := f.GroupPairs("c.png"); idx != 2 || g.Names[idx] != "c.png" {
		t.Fatalf("GroupPairs(c.png) = idx %d (%q), want 2 (c.png)", idx, g.Names[idx])
	}
	if g, idx := f.GroupPairs(""); idx != 0 || g.Names[idx] != "a.jpg" {
		t.Fatalf("GroupPairs('') = idx %d (%q), want 0 (a.jpg)", idx, g.Names[idx])
	}
}

func TestWithoutPrimaryRevealsCompanionWhenRegrouped(t *testing.T) {
	raw := Folder{
		Dir:   "/photos",
		Names: []string{"a.arw", "a.jpg", "b.jpg"},
	}
	afterTrash := raw.Without("a.jpg")
	g, idx := afterTrash.GroupPairs("")
	if want := []string{"a.arw", "b.jpg"}; !slices.Equal(g.Names, want) || idx != 0 {
		t.Fatalf("after trashing a.jpg: Names = %q idx = %d, want %q idx 0", g.Names, idx, want)
	}
	if g.Companion("a.arw") != "" {
		t.Fatalf("Companion(a.arw) = %q, want empty", g.Companion("a.arw"))
	}
}
