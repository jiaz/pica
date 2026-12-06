//go:build darwin

package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jiaz/pica/internal/folder"
)

// systemCacheHold is what holdInSystemCache read and holds open, as a warm
// suite's JSON records it under "system_cache". Its speed tells where the
// bytes came from: files the system already had arrive at memory speed, the
// rest at the link's.
type systemCacheHold struct {
	Files       int     `json:"files"`
	MB          float64 `json:"mb"`
	ReadSeconds float64 `json:"read_seconds"`
	MBPerSecond float64 `json:"mb_per_s"`

	open []*os.File
}

// holdInSystemCache reads every picture in dirs with ordinary reads and
// keeps the files open until the test ends, so the system has their bytes in
// memory for all of it. macOS keeps a file on a network volume in its cache
// for as long as a descriptor on it is open. With none open, a file read
// with ordinary reads stays about two minutes, and one ImageIO opened from
// its path goes as soon as ImageIO is done with it.
//
// The benchmark's warm tiers (cache-cold, disk-warm, ram-hot) call it before
// the window opens: their numbers are decoding and Pica's own caches, and
// nas-cold alone times the transfer. A picture linked from several of dirs is
// read once.
func holdInSystemCache(t *testing.T, dirs ...string) systemCacheHold {
	t.Helper()
	var paths []string
	seen := map[string]bool{}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		f, err := folder.Read(dir)
		if err != nil {
			t.Fatalf("system cache: %v", err)
		}
		for i := range f.Len() {
			path, err := filepath.EvalSymlinks(f.Path(i))
			if err != nil {
				t.Fatalf("system cache: %v", err)
			}
			if !seen[path] {
				seen[path] = true
				paths = append(paths, path)
			}
		}
	}

	const workers = 8
	held := make([]*os.File, len(paths))
	sizes := make([]int64, len(paths))
	errs := make([]error, len(paths))
	t.Cleanup(func() {
		for _, f := range held {
			if f != nil {
				f.Close()
			}
		}
	})
	jobs := make(chan int)
	var wg sync.WaitGroup
	start := time.Now()
	for range workers {
		wg.Go(func() {
			buf := make([]byte, 1<<20)
			for i := range jobs {
				held[i], sizes[i], errs[i] = openAndRead(paths[i], buf)
			}
		})
	}
	for i := range paths {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	took := time.Since(start)
	if err := errors.Join(errs...); err != nil {
		t.Fatalf("system cache: %v", err)
	}

	var total int64
	for _, n := range sizes {
		total += n
	}
	mb := float64(total) / 1e6
	hold := systemCacheHold{
		Files:       len(held),
		MB:          round2(mb),
		ReadSeconds: round2(took.Seconds()),
		MBPerSecond: round2(mb / max(took.Seconds(), 1e-3)),
		open:        held,
	}
	t.Logf("system cache: holding %d files (%.1f MB), read in %.1f s (%.0f MB/s)",
		hold.Files, hold.MB, hold.ReadSeconds, hold.MBPerSecond)
	return hold
}

// freshenFolder lists dir as the viewer does, just before a warm tier times
// opening it. A benchmark folder holds links to pictures on a network
// volume, and listing one stats each link's target. macOS keeps those
// attributes for seconds to a minute, whether the file is open or not: 80
// links took 221 ms to stat once they had expired and 0.3 ms before
// (2026-12-06). A folder of the pictures themselves lists from its directory
// alone, so a warm tier opens a folder with its links' attributes fresh, as
// it does with their bytes (holdInSystemCache).
func freshenFolder(t *testing.T, dir string) {
	t.Helper()
	if _, err := folder.Read(dir); err != nil {
		t.Fatalf("freshen %s: %v", dir, err)
	}
}

// openAndRead reads the file at path to its end through buf and returns it
// still open, with how many bytes it read.
func openAndRead(path string, buf []byte) (*os.File, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	var n int64
	for {
		m, err := f.Read(buf)
		n += int64(m)
		if err == io.EOF {
			return f, n, nil
		}
		if err != nil {
			f.Close()
			return nil, n, err
		}
	}
}

func TestHoldInSystemCacheReadsEachPictureOnceAndKeepsItOpen(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, dir := range []string{a, b} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path string, size int) {
		t.Helper()
		if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(a, "one.jpg"), 3<<20)
	write(filepath.Join(a, "two.jpg"), 10)
	write(filepath.Join(a, "notes.txt"), 10)
	write(filepath.Join(b, "three.jpg"), 0)
	if err := os.Symlink(filepath.Join(a, "one.jpg"), filepath.Join(b, "linked.jpg")); err != nil {
		t.Fatal(err)
	}

	var held []*os.File
	t.Run("during the test", func(t *testing.T) {
		hold := holdInSystemCache(t, a, "", b)
		held = hold.open
		if hold.Files != 3 || len(held) != 3 {
			t.Fatalf("holding %d files (%d open), want the 3 pictures", hold.Files, len(held))
		}
		if want := round2(float64(3<<20+10) / 1e6); hold.MB != want {
			t.Errorf("holding %.2f MB, want %.2f", hold.MB, want)
		}
		var total int64
		for _, f := range held {
			at, err := f.Seek(0, io.SeekCurrent)
			if err != nil {
				t.Fatalf("%s is closed during the test: %v", f.Name(), err)
			}
			info, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			if at != info.Size() {
				t.Errorf("%s read to %d of %d bytes", f.Name(), at, info.Size())
			}
			total += at
		}
		if want := int64(3<<20 + 10); total != want {
			t.Errorf("read %d bytes, want %d", total, want)
		}
	})
	for _, f := range held {
		if _, err := f.Stat(); !errors.Is(err, os.ErrClosed) {
			t.Errorf("%s is open after the test: %v", f.Name(), err)
		}
	}
}
