package importer

import (
	"context"
	"os"
	"path/filepath"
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
