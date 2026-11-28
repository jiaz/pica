package folder

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestParent(t *testing.T) {
	root := filepath.Clean(string(filepath.Separator))
	if p, ok := Parent(root); ok || p != "" {
		t.Fatalf("Parent(%q) = (%q, %v), want empty/false", root, p, ok)
	}
	if p, ok := Parent(""); ok || p != "" {
		t.Fatalf("Parent(\"\") = (%q, %v), want empty/false", p, ok)
	}
	sub := filepath.Join(t.TempDir(), "a", "b")
	p, ok := Parent(sub)
	if !ok || p != filepath.Dir(sub) {
		t.Fatalf("Parent(%q) = (%q, %v), want %q", sub, p, ok, filepath.Dir(sub))
	}
}

func TestSubdirsNaturalOrderSkipsHiddenAndFiles(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"Trip 10", "trip 2", "Alpha", ".hidden"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "photo.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(root, "LinkDir")); err != nil {
		t.Fatal(err)
	}
	fileTarget := filepath.Join(root, "photo.jpg")
	if err := os.Symlink(fileTarget, filepath.Join(root, "LinkFile")); err != nil {
		t.Fatal(err)
	}

	got, err := Subdirs(root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range got {
		names = append(names, e.Name)
	}
	want := []string{"Alpha", "LinkDir", "trip 2", "Trip 10"}
	if !slices.Equal(names, want) {
		t.Fatalf("Subdirs = %q, want %q", names, want)
	}
}

func TestAncestors(t *testing.T) {
	base := t.TempDir()
	leaf := filepath.Join(base, "2026", "Kyoto")
	chain := Ancestors(leaf)
	if len(chain) < 3 {
		t.Fatalf("Ancestors(%q) too short: %+v", leaf, chain)
	}
	last := chain[len(chain)-1]
	prev := chain[len(chain)-2]
	if last.Path != leaf || last.Name != "Kyoto" {
		t.Fatalf("last ancestor = %+v, want Kyoto at %q", last, leaf)
	}
	if prev.Path != filepath.Join(base, "2026") || prev.Name != "2026" {
		t.Fatalf("parent ancestor = %+v, want 2026", prev)
	}
}

func TestReadNeighborsAndSiblingStep(t *testing.T) {
	parent := t.TempDir()
	for _, d := range []string{"Day 1", "Day 2", "Day 10"} {
		if err := os.Mkdir(filepath.Join(parent, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	day2 := filepath.Join(parent, "Day 2")
	for _, child := range []string{"Morning", "Evening"} {
		if err := os.Mkdir(filepath.Join(day2, child), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	n := ReadNeighbors(day2)
	if n.Dir != day2 || n.Parent != parent {
		t.Fatalf("ReadNeighbors Dir/Parent = (%q, %q), want (%q, %q)", n.Dir, n.Parent, day2, parent)
	}
	var sibs, kids []string
	for _, e := range n.Siblings {
		sibs = append(sibs, e.Name)
	}
	for _, e := range n.Children {
		kids = append(kids, e.Name)
	}
	if !slices.Equal(sibs, []string{"Day 1", "Day 2", "Day 10"}) {
		t.Fatalf("Siblings = %q, want [Day 1 Day 2 Day 10]", sibs)
	}
	if !slices.Equal(kids, []string{"Evening", "Morning"}) {
		t.Fatalf("Children = %q, want [Evening Morning]", kids)
	}

	if prev, ok := SiblingStep(day2, n.Siblings, -1); !ok || prev != filepath.Join(parent, "Day 1") {
		t.Fatalf("SiblingStep(-1) = (%q, %v), want Day 1", prev, ok)
	}
	if next, ok := SiblingStep(day2, n.Siblings, 1); !ok || next != filepath.Join(parent, "Day 10") {
		t.Fatalf("SiblingStep(+1) = (%q, %v), want Day 10", next, ok)
	}
	if _, ok := SiblingStep(filepath.Join(parent, "Day 1"), n.Siblings, -1); ok {
		t.Fatal("SiblingStep(-1) at first sibling should return false")
	}
	if _, ok := SiblingStep(filepath.Join(parent, "Day 10"), n.Siblings, 1); ok {
		t.Fatal("SiblingStep(+1) at last sibling should return false")
	}
}
