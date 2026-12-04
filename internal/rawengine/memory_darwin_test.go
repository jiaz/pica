//go:build darwin

package rawengine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// memModeEnv names the development a child process of TestEngineMemoryOnRAWs
// measures.
const memModeEnv = "PICA_RAW_MEM_MODE"

// memSettle is how long the engine is left alone before its footprint is
// read: Metal gives freed GPU memory back a second or two after it is freed.
const memSettle = 3 * time.Second

// memModes are the developments measured: the half-size decode fitted to
// 2560 px, as frames were developed before masters, and a master: the
// full-size decode fitted to 4096 px (rendercache.MasterEdge).
var memModes = []struct {
	name string
	req  Request
}{
	{"half 2560", Request{MaxEdge: 2560}},
	{"full 4096", Request{MaxEdge: 4096, Full: true}},
}

// TestEngineMemoryOnRAWs measures the engine's physical footprint (the memory
// Activity Monitor shows) on real RAW files, outside the viewer: each mode in
// a process of its own, so neither inherits what the other left. In each, it
// develops the photos one after another, as the viewer does, reading the
// footprint once a photo is developed and again after the engine has been
// idle for a moment; then after Evict, and after Close. It runs when
// PICA_RAW_MEM lists RAW files (separated as in PATH), writes its report to
// PICA_RAW_MEM_OUT, and finds the RAW engine at PICA_RAW_LIB.
func TestEngineMemoryOnRAWs(t *testing.T) {
	files := filepath.SplitList(os.Getenv("PICA_RAW_MEM"))
	out := os.Getenv("PICA_RAW_MEM_OUT")
	if len(files) == 0 || out == "" {
		t.Skip("set PICA_RAW_MEM to RAW files and PICA_RAW_MEM_OUT to a report path")
	}
	if err := LoadError(); err != nil {
		t.Fatalf("RAW engine: %v", err)
	}
	if mode := os.Getenv(memModeEnv); mode != "" {
		measureEngineMemory(t, mode, files, out)
		return
	}
	report, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer report.Close()
	fmt.Fprintf(report, "# %s\nmode\tstate\tphoto\tfootprint (MB)\tdeveloped in (ms)\n", LibraryPath())
	for _, m := range memModes {
		part := filepath.Join(t.TempDir(), "part.tsv")
		cmd := exec.Command(os.Args[0], "-test.run=^TestEngineMemoryOnRAWs$", "-test.count=1")
		cmd.Env = append(os.Environ(), memModeEnv+"="+m.name, "PICA_RAW_MEM_OUT="+part)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", m.name, err, b)
		}
		b, err := os.ReadFile(part)
		if err != nil {
			t.Fatal(err)
		}
		report.Write(b)
	}
}

// measureEngineMemory writes mode's measurements on files to out, in a
// process of its own.
func measureEngineMemory(t *testing.T, mode string, files []string, out string) {
	var req Request
	for _, m := range memModes {
		if m.name == mode {
			req = m.req
		}
	}
	if req.MaxEdge == 0 {
		t.Fatalf("unknown mode %q", mode)
	}
	report, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer report.Close()
	row := func(state, photo string, took time.Duration) {
		ms := ""
		if took > 0 {
			ms = strconv.FormatInt(took.Milliseconds(), 10)
		}
		if photo != "" {
			photo = filepath.Base(photo)
		}
		fmt.Fprintf(report, "%s\t%s\t%s\t%.0f\t%s\n", mode, state, photo, physFootprint(t), ms)
	}
	e := NewNative()
	defer e.Close()
	for _, p := range files {
		req.Path, req.LensCorrection = p, true
		t0 := time.Now()
		if _, err := e.Render(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		row("developed", p, time.Since(t0))
		time.Sleep(memSettle)
		row("idle", p, 0)
	}
	e.Evict("")
	time.Sleep(memSettle)
	row("evicted", "", 0)
	e.Close()
	time.Sleep(memSettle)
	row("closed", "", 0)
}

// physFootprint returns the process's physical footprint in MB.
func physFootprint(t *testing.T) float64 {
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
