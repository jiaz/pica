package importer

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestPlanWithNoDestinationJudgesByHistory(t *testing.T) {
	src := t.TempDir()
	day := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	writeTestFile(t, filepath.Join(src, "DSC00001.JPG"), []byte("imported before"), day)
	writeTestFile(t, filepath.Join(src, "DSC00002.JPG"), []byte("never imported"), day)
	writeTestFile(t, filepath.Join(src, "C0001.MP4"), []byte("a clip"), day)
	items, err := Scan(context.Background(), src, ScanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	hist, err := LoadHistory("")
	if err != nil {
		t.Fatal(err)
	}
	byName := func(planned []PlannedItem, name string) PlannedFile {
		t.Helper()
		for _, it := range planned {
			if it.Item.Name == name {
				return it.Main()
			}
		}
		t.Fatalf("no item %s", name)
		return PlannedFile{}
	}
	for _, it := range items {
		if it.Name == "DSC00001.JPG" {
			if err := hist.Add(it.Fingerprint()); err != nil {
				t.Fatal(err)
			}
		}
	}

	// No destination at all: no folder is read, and nothing has a target.
	planned, err := planWithFS(context.Background(), items, Destinations{}, Layout{}, hist, failingFS{t: t})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]Status{"DSC00001.JPG": StatusAlreadyImported, "DSC00002.JPG": StatusNew, "C0001.MP4": StatusNew} {
		if pf := byName(planned, name); pf.Status != want || pf.Target != "" {
			t.Errorf("%s = %v at %q, want %v with no target", name, pf.Status, pf.Target, want)
		}
	}

	// A videos folder alone: the clip is planned into it, the photos by
	// history alone.
	videos := t.TempDir()
	writeTestFile(t, filepath.Join(videos, "2026-12-06", "C0001.MP4"), []byte("a clip"), day)
	planned, err = Plan(context.Background(), items, Destinations{Videos: videos}, Layout{Kind: LayoutDate}, hist)
	if err != nil {
		t.Fatal(err)
	}
	if pf := byName(planned, "C0001.MP4"); pf.Status != StatusAlreadyThere || pf.Target != filepath.Join(videos, "2026-12-06", "C0001.MP4") {
		t.Errorf("clip = %v at %q, want already there in the videos folder", pf.Status, pf.Target)
	}
	if pf := byName(planned, "DSC00002.JPG"); pf.Status != StatusNew || pf.Target != "" {
		t.Errorf("photo = %v at %q, want new with no target", pf.Status, pf.Target)
	}
}

// failingFS fails the test on any folder read or open: planning with no
// destination reads nothing.
type failingFS struct {
	osFS
	t *testing.T
}

func (f failingFS) ReadDir(name string) ([]os.DirEntry, error) {
	f.t.Errorf("read %s", name)
	return nil, os.ErrNotExist
}

func (f failingFS) Open(name string) (fileReader, error) {
	f.t.Errorf("opened %s", name)
	return nil, os.ErrNotExist
}

func TestPlanTellsImportedFromThere(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("RAW extensions are enabled on darwin")
	}
	src := t.TempDir()
	dst := t.TempDir()
	day := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	dir := filepath.Join(dst, "2026-12-06")
	write := func(path, content string) { writeTestFile(t, path, []byte(content), day) }

	write(filepath.Join(src, "DSC00001.JPG"), "imported, still there")
	write(filepath.Join(dir, "DSC00001.JPG"), "imported, still there")
	write(filepath.Join(src, "DSC00002.JPG"), "imported as -2, still there")
	write(filepath.Join(dir, "DSC00002.JPG"), "another camera's photo")
	write(filepath.Join(dir, "DSC00002-2.JPG"), "imported as -2, still there")
	write(filepath.Join(src, "DSC00003.JPG"), "imported, deleted since")
	write(filepath.Join(src, "DSC00004.JPG"), "imported, deleted, name taken")
	write(filepath.Join(dir, "DSC00004.JPG"), "a different photo")
	write(filepath.Join(src, "DSC00005.ARW"), "raw imported, still there")
	write(filepath.Join(dir, "DSC00005.ARW"), "raw imported, still there")
	write(filepath.Join(src, "DSC00005.JPG"), "jpeg imported, deleted since")

	items, err := Scan(context.Background(), src, ScanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	hist, err := LoadHistory("")
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		for _, f := range it.Files {
			if err := hist.Add(f.Fingerprint); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Files in history are judged by name and size: no target is opened.
	planned, err := planWithFS(context.Background(), items, Destinations{Photos: dst}, Layout{Kind: LayoutDate}, hist, noOpenFS{t: t})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]PlannedFile{}
	canCopy := map[string]bool{}
	for _, it := range planned {
		canCopy[it.Item.Name] = it.CanCopy()
		for _, f := range it.Files {
			files[f.File.Name] = f
		}
	}
	for name, want := range map[string]struct {
		status Status
		target string
	}{
		"DSC00001.JPG": {StatusAlreadyThere, "DSC00001.JPG"},
		"DSC00002.JPG": {StatusAlreadyThere, "DSC00002-2.JPG"},
		"DSC00003.JPG": {StatusAlreadyImported, "DSC00003.JPG"},
		"DSC00004.JPG": {StatusAlreadyImported, "DSC00004-2.JPG"},
		"DSC00005.ARW": {StatusAlreadyThere, "DSC00005.ARW"},
		"DSC00005.JPG": {StatusAlreadyImported, "DSC00005.JPG"},
	} {
		if f := files[name]; f.Status != want.status || f.Target != filepath.Join(dir, want.target) {
			t.Errorf("%s = %v at %s, want %v at %s", name, f.Status, filepath.Base(f.Target), want.status, want.target)
		}
	}
	for name, want := range map[string]bool{"DSC00001.JPG": false, "DSC00002.JPG": false, "DSC00003.JPG": true, "DSC00004.JPG": true, "DSC00005.ARW": true} {
		if canCopy[name] != want {
			t.Errorf("%s can be copied = %v, want %v", name, canCopy[name], want)
		}
	}
}

// noOpenFS fails the test on any file opened: folders may be read.
type noOpenFS struct {
	osFS
	t *testing.T
}

func (f noOpenFS) Open(name string) (fileReader, error) {
	f.t.Errorf("opened %s", name)
	return nil, os.ErrNotExist
}
