//go:build darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// perfPhotos writes n 24-megapixel JPEGs (6016×4000) into a new folder,
// made by sips from macOS's wallpapers and linked under more names, and
// returns their paths in order.
func perfPhotos(t *testing.T, n int) []string {
	t.Helper()
	sources, _ := filepath.Glob(filepath.Join(wallpapers, "*.heic"))
	if len(sources) == 0 {
		t.Skip("no wallpapers on this Mac")
	}
	dir := t.TempDir()
	var made []string
	for i, src := range sources {
		out := filepath.Join(dir, fmt.Sprintf("src%02d.jpg", i))
		if b, err := exec.Command("sips", "-s", "format", "jpeg", "-z", "4000", "6016", src, "--out", out).CombinedOutput(); err != nil {
			t.Fatalf("sips: %v\n%s", err, b)
		}
		made = append(made, out)
	}
	paths := make([]string, n)
	for i := range n {
		paths[i] = filepath.Join(dir, fmt.Sprintf("IMG_%04d.jpg", i+1))
		if err := os.Link(made[i%len(made)], paths[i]); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range made {
		os.Remove(m)
	}
	return paths
}

// footprint returns the process's physical footprint in MB, the memory
// Activity Monitor shows: resident memory also counts freed pages malloc
// keeps for reuse, which come and go by hundreds of MB.
func footprint(t *testing.T) float64 {
	out, err := exec.Command("footprint", "-p", strconv.Itoa(os.Getpid())).CombinedOutput()
	if err != nil {
		t.Fatalf("footprint: %v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if _, rest, ok := strings.Cut(line, "phys_footprint:"); ok {
			f := strings.Fields(rest)
			if len(f) >= 2 {
				v, _ := strconv.ParseFloat(f[0], 64)
				switch f[1] {
				case "KB":
					return v / 1024
				case "GB":
					return v * 1024
				}
				return v
			}
		}
	}
	t.Fatalf("footprint said no phys_footprint:\n%s", out)
	return 0
}

func cpuTime() time.Duration {
	var ru syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// TestPerformanceOnMac measures the targets of docs/requirements.md that
// a test inside the app can: how soon the first photo shows, that the
// next one is decoded before moving to it, a jump's time, memory while
// moving through a folder, and CPU while idle. It logs what it measures
// and fails only past twice a target, as machines differ.
//
//	go tool nsgo test -target macos -run TestPerformanceOnMac
func TestPerformanceOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("measures the platform's decoding: nsgo test -target macos")
	}
	if testing.Short() {
		t.Skip("skipping performance targets in -short mode")
	}
	const n = 60
	paths := perfPhotos(t, n)

	var mu sync.Mutex
	loaded := map[string]time.Time{}
	onPhotoLoad = func(p string) {
		mu.Lock()
		defer mu.Unlock()
		if _, ok := loaded[p]; !ok {
			loaded[p] = time.Now()
		}
	}
	when := func(p string) (time.Time, bool) {
		mu.Lock()
		defer mu.Unlock()
		at, ok := loaded[p]
		return at, ok
	}
	launchPath = paths[0]
	t.Cleanup(func() { onPhotoLoad, launchPath = nil, "" })

	start := time.Now()
	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800))
	app.WaitUntil(5*time.Second, func() bool { _, ok := when(paths[0]); return ok })
	first, _ := when(paths[0])
	t.Logf("first photo decoded and shown %v after the window's root started", first.Sub(start).Round(time.Millisecond))
	if first.Sub(start) > 600*time.Millisecond {
		t.Errorf("first photo took %v, target 300 ms", first.Sub(start))
	}

	// The neighbors decode ahead, so moving to one shows a decoded picture.
	app.WaitUntil(5*time.Second, func() bool {
		_, a := when(paths[1])
		_, b := when(paths[2])
		return a && b
	})
	before := time.Now()
	app.Key("right")
	shown(t, app, filepath.Base(paths[1]))
	if at, _ := when(paths[1]); !at.Before(before) {
		t.Errorf("the next photo decoded after moving to it")
	}
	t.Logf("the next photo was decoded %v before moving to it", before.Sub(mustWhen(when, paths[1])).Round(time.Millisecond))

	// A jump decodes the photo then.
	before = time.Now()
	app.Key("end")
	app.WaitUntil(5*time.Second, func() bool { _, ok := when(paths[n-1]); return ok })
	jump := mustWhen(when, paths[n-1]).Sub(before)
	t.Logf("jump to the last photo: decoded and shown after %v", jump.Round(time.Millisecond))
	if jump > 300*time.Millisecond {
		t.Errorf("a jump took %v, target 150 ms", jump)
	}

	// Memory stays flat moving through the folder: it rises and falls
	// with decoding, so look at its range, not its last value.
	app.Key("home")
	var samples []string
	low, high := 1e9, 0.0
	for i := 1; i < n; i++ {
		app.Key("right")
		app.WaitUntil(5*time.Second, func() bool { _, ok := when(paths[i]); return ok })
		if i%10 == 0 {
			mb := footprint(t)
			low, high = min(low, mb), max(high, mb)
			samples = append(samples, fmt.Sprintf("%d: %.0f MB", i, mb))
		}
	}
	t.Logf("memory every 10 photos: %s", strings.Join(samples, ", "))
	if high > 512 {
		t.Errorf("memory reached %.0f MB moving through %d photos (%.0f–%.0f MB)", high, n, low, high)
	}

	// Idle, the app does nothing.
	app.Settle()
	cpu, wall := cpuTime(), time.Now()
	time.Sleep(2 * time.Second)
	idle := float64(cpuTime()-cpu) / float64(time.Since(wall)) * 100
	t.Logf("CPU while idle: %.2f%% of a core", idle)
	if idle > 2 {
		t.Errorf("idle CPU %.2f%%, target ~0", idle)
	}
}

func mustWhen(when func(string) (time.Time, bool), p string) time.Time {
	at, _ := when(p)
	return at
}
