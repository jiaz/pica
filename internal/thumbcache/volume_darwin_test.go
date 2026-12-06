//go:build darwin

package thumbcache

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestGridThumbsOnVolume times 512px grid thumbnails on real photos, four at
// a time as the viewer builds them: building them, reading the same files
// again with ordinary reads, and building them a second time into an empty
// thumbnail cache. On a network volume the second and third steps show
// whether the system kept the files in its cache after the first: served from
// memory they take a fraction of the first step, fetched again they take as
// long as it did. It runs when PICA_THUMB_BENCH lists photos (separated as in
// PATH) and writes its report to PICA_THUMB_BENCH_OUT.
func TestGridThumbsOnVolume(t *testing.T) {
	files := filepath.SplitList(os.Getenv("PICA_THUMB_BENCH"))
	out := os.Getenv("PICA_THUMB_BENCH_OUT")
	if len(files) == 0 || out == "" {
		t.Skip("set PICA_THUMB_BENCH to photos and PICA_THUMB_BENCH_OUT to a report path")
	}
	const workers = 4

	var total int64
	for _, path := range files {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		total += st.Size()
	}
	mb := float64(total) / 1e6

	each := func(do func(path string) error) time.Duration {
		jobs := make(chan string)
		errs := make(chan error, len(files))
		var wg sync.WaitGroup
		t0 := time.Now()
		for range workers {
			wg.Go(func() {
				for path := range jobs {
					if err := do(path); err != nil {
						errs <- fmt.Errorf("%s: %w", path, err)
					}
				}
			})
		}
		for _, path := range files {
			jobs <- path
		}
		close(jobs)
		wg.Wait()
		d := time.Since(t0)
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
		return d
	}
	build := func() time.Duration {
		c := New(t.TempDir(), 0)
		return each(func(path string) error {
			_, err := c.UpgradeGrid(path)
			return err
		})
	}
	read := func() time.Duration {
		return each(func(path string) error {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			buf := make([]byte, 1<<20)
			for {
				if _, err := f.Read(buf); err != nil {
					if err == io.EOF {
						return nil
					}
					return err
				}
			}
		})
	}

	first := build()
	again := read()
	second := build()

	report, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer report.Close()
	line := func(step string, d time.Duration) {
		fmt.Fprintf(report, "%-34s %7.0f ms  %8.1f MB/s\n", step, float64(d.Microseconds())/1000, mb/d.Seconds())
	}
	fmt.Fprintf(report, "%d photos, %.1f MB, %d at a time\n", len(files), mb, workers)
	line("build 512px thumbnails", first)
	line("read the files again", again)
	line("build 512px thumbnails again", second)
}
