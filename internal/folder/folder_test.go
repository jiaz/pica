package folder

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLessOrdersAsFinder(t *testing.T) {
	want := []string{"a.jpg", "B.jpg", "c.jpg", "IMG_2.jpg", "img_09.jpg", "IMG_10.jpg", "IMG_100.jpg", "IMG_100a.jpg", "z.jpg"}
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortFunc(got, compare)
	if !slices.Equal(got, want) {
		t.Fatalf("sorted %q, want %q", got, want)
	}
}

func TestCompareIsTotal(t *testing.T) {
	for _, pair := range [][2]string{{"a.jpg", "A.jpg"}, {"img1.jpg", "img01.jpg"}} {
		a, b := pair[0], pair[1]
		if compare(a, b) == 0 || compare(a, b) != -compare(b, a) {
			t.Errorf("compare(%q, %q) = %d, compare(%q, %q) = %d", a, b, compare(a, b), b, a, compare(b, a))
		}
	}
}

func TestSupported(t *testing.T) {
	for _, name := range []string{"a.JPG", "b.jpeg", "c.png", "d.gif", "e.webp", "f.svg"} {
		if !Supported(name) {
			t.Errorf("Supported(%q) = false", name)
		}
	}
	for _, name := range []string{"notes.txt", "movie.mov", "noext", "archive.zip"} {
		if Supported(name) {
			t.Errorf("Supported(%q) = true", name)
		}
	}
}

func write(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadKeepsPicturesInOrder(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "IMG_10.jpg", "IMG_2.png", ".hidden.jpg", "notes.txt")
	if err := os.Mkdir(filepath.Join(dir, "sub.jpg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "IMG_2.png"), filepath.Join(dir, "link.jpg")); err != nil {
		t.Fatal(err)
	}
	f, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"IMG_2.png", "IMG_10.jpg", "link.jpg"}; !slices.Equal(f.Names, want) {
		t.Fatalf("Names = %q, want %q", f.Names, want)
	}
	if got := f.Index("IMG_10.jpg"); got != 1 {
		t.Errorf("Index(IMG_10.jpg) = %d, want 1", got)
	}
	if got := f.Index("missing.jpg"); got != -1 {
		t.Errorf("Index(missing.jpg) = %d, want -1", got)
	}
}

func TestOpenFile(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.jpg", "b.jpg", "c.jpg", "readme.txt")
	f, i, err := Open(filepath.Join(dir, "b.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if f.Len() != 3 || i != 1 || f.Path(i) != filepath.Join(dir, "b.jpg") {
		t.Fatalf("Open(b.jpg) = %q at %d", f.Names, i)
	}
	// A file the user chose shows even when its name says nothing.
	f, i, err = Open(filepath.Join(dir, "readme.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if f.Names[i] != "readme.txt" || f.Len() != 4 {
		t.Fatalf("Open(readme.txt) = %q at %d", f.Names, i)
	}
}

func TestOpenFolder(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "b.jpg", "a.jpg")
	f, i, err := Open(dir)
	if err != nil || i != 0 || f.Names[0] != "a.jpg" {
		t.Fatalf("Open(dir) = %q at %d, %v", f.Names, i, err)
	}
	empty := t.TempDir()
	if _, _, err := Open(empty); !errors.Is(err, ErrNoPictures) {
		t.Fatalf("Open(empty) error = %v, want ErrNoPictures", err)
	}
}

func TestWithout(t *testing.T) {
	f := Folder{Dir: "/x", Names: []string{"a.jpg", "b.jpg", "c.jpg"}}
	g := f.Without("b.jpg")
	if !slices.Equal(g.Names, []string{"a.jpg", "c.jpg"}) || f.Len() != 3 {
		t.Fatalf("Without(b.jpg) = %q, original %q", g.Names, f.Names)
	}
}
