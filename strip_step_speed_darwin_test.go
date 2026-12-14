//go:build darwin

package main

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jiaz/pica/internal/folder"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestStripSteppingSpeedOnMac steps through photos never read with the
// filmstrip open, pausing 400, 800 and 1500 ms on each, and times each step
// to its photo on screen, counting the steps that land on a photo decoded
// ahead. PICA_STRIP_STEP=<dir>:<index> names the folder and the photo to start
// at (photos after it are read: start each run elsewhere, as macOS keeps a
// file it read in its cache for a while); PICA_STRIP_STEP_OUT names a file a
// line of JSON is appended to.
func TestStripSteppingSpeedOnMac(t *testing.T) {
	spec := os.Getenv("PICA_STRIP_STEP")
	if spec == "" {
		t.Skip("PICA_STRIP_STEP names a folder of photos never read and where to start")
	}
	i := strings.LastIndex(spec, ":")
	if i < 0 {
		t.Fatalf("PICA_STRIP_STEP=%q: want <dir>:<index>", spec)
	}
	start, err := strconv.Atoi(spec[i+1:])
	if err != nil {
		t.Fatalf("PICA_STRIP_STEP=%q: %v", spec, err)
	}
	f, err := folder.Read(spec[:i])
	if err != nil || start >= f.Len() {
		t.Fatalf("folder.Read(%q): len=%d err=%v", spec[:i], f.Len(), err)
	}

	var vRef *viewer
	var mu sync.Mutex
	loaded := map[string]time.Time{}
	onViewerCreated = func(v *viewer) { vRef = v }
	onPhotoLoad = func(p string) {
		mu.Lock()
		if _, ok := loaded[p]; !ok {
			loaded[p] = time.Now()
		}
		mu.Unlock()
	}
	launchPath = f.Path(start)
	t.Cleanup(func() { onViewerCreated, onPhotoLoad, launchPath = nil, nil, "" })
	app := nsgotest.Start(t, Root, nsgotest.Size(1440, 900), nsgotest.Measure(),
		nsgotest.Storage(perfBaseStorage(map[string]string{"strip.shown": "true"})))
	app.WaitUntil(20*time.Second, func() bool { return vRef != nil && vRef.isLoaded(vRef.currentUntracked()) })

	type dwellResult struct {
		DwellMs    int       `json:"dwell_ms"`
		StepMs     []float64 `json:"step_ms"`
		Prefetched int       `json:"prefetched"`
	}
	var results []dwellResult
	for _, dwell := range []int{400, 800, 1500} {
		r := dwellResult{DwellMs: dwell}
		for range 8 {
			time.Sleep(time.Duration(dwell) * time.Millisecond)
			want := vRef.index.GetUntracked() + 1
			next := vRef.folder.GetUntracked().Path(want)
			mu.Lock()
			_, ahead := loaded[next]
			mu.Unlock()
			if ahead {
				r.Prefetched++
			}
			t0 := time.Now()
			postNow(vRef, func() { vRef.step(1) })
			waitCond(t, 10*time.Second, "step", func() bool {
				return vRef.index.GetUntracked() == want && vRef.isLoaded(vRef.currentUntracked())
			})
			r.StepMs = append(r.StepMs, round2(durMs(time.Since(t0))))
		}
		t.Logf("[strip step %d ms] steps=%v prefetched=%d/8", dwell, r.StepMs, r.Prefetched)
		results = append(results, r)
	}
	if out := os.Getenv("PICA_STRIP_STEP_OUT"); out != "" {
		line, _ := json.Marshal(map[string]any{"start": start, "dwells": results})
		w, err := os.OpenFile(out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(append(line, '\n'))
		_ = w.Close()
	}
}
