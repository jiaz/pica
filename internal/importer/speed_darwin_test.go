//go:build darwin

package importer

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestImportSpeedOnVolume measures Scan throughput (normalized per 1,000 files)
// and Run copy throughput with and without F_NOCACHE verification against cp -p
// on the same files. It skips unless PICA_IMPORT_BENCH=<source dir>:<dest dir>
// is set; when PICA_IMPORT_BENCH_OUT is also set, the report is written there.
func TestImportSpeedOnVolume(t *testing.T) {
	spec := os.Getenv("PICA_IMPORT_BENCH")
	parts := filepath.SplitList(spec)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		t.Skip("set PICA_IMPORT_BENCH=<source dir>:<dest dir>")
	}
	src, dst := parts[0], parts[1]

	ctx := context.Background()
	t0 := time.Now()
	items, err := Scan(ctx, src, DefaultScanOptions(), nil)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	scanDur := time.Since(t0)

	var fileCount int
	for _, it := range items {
		fileCount += len(it.Files)
	}
	if fileCount == 0 {
		t.Fatalf("no supported files found under %s", src)
	}

	benchDir, err := os.MkdirTemp(dst, "pica-import-bench-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer os.RemoveAll(benchDir)

	layout := Layout{Kind: LayoutYearDate}
	flatten := func(planned []PlannedItem) []PlannedFile {
		var out []PlannedFile
		for _, pi := range planned {
			out = append(out, pi.Files...)
		}
		return out
	}

	// Copy baseline: cp -p on the same files into their dated subfolders.
	cpRoot := filepath.Join(benchDir, "cp")
	cpPlanned, err := Plan(ctx, items, Destinations{Photos: cpRoot}, layout, nil)
	if err != nil {
		t.Fatalf("Plan(cp): %v", err)
	}
	cpFiles := flatten(cpPlanned)
	totalBytes := RequiredBytes(cpFiles)
	totalMB := float64(totalBytes) / 1e6

	for _, pf := range cpFiles {
		if err := os.MkdirAll(filepath.Dir(pf.Target), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t0 = time.Now()
	for _, pf := range cpFiles {
		if out, err := exec.Command("/bin/cp", "-p", pf.File.Path, pf.Target).CombinedOutput(); err != nil {
			t.Fatalf("cp -p %s: %v (%s)", pf.File.Path, err, out)
		}
	}
	cpDur := time.Since(t0)
	_ = os.RemoveAll(cpRoot)

	runBench := func(name string, verify bool) time.Duration {
		root := filepath.Join(benchDir, name)
		planned, err := Plan(ctx, items, Destinations{Photos: root}, layout, nil)
		if err != nil {
			t.Fatalf("Plan(%s): %v", name, err)
		}
		files := flatten(planned)
		hist, err := LoadHistory(filepath.Join(benchDir, name+".log"))
		if err != nil {
			t.Fatalf("LoadHistory(%s): %v", name, err)
		}
		opts := RunOptions{
			Verify:     verify,
			History:    hist,
			SourceRoot: src,
			DestRoots:  []string{benchDir},
		}
		t0 := time.Now()
		res, err := Run(ctx, files, opts, nil)
		d := time.Since(t0)
		if err != nil {
			t.Fatalf("Run(%s): %v", name, err)
		}
		if len(res.Failed) != 0 || len(res.Copied) != len(files) {
			t.Fatalf("Run(%s): copied=%d failed=%d want=%d", name, len(res.Copied), len(res.Failed), len(files))
		}
		_ = os.RemoveAll(root)
		return d
	}

	noVerifyDur := runBench("no-verify", false)
	verifyDur := runBench("verify", true)

	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	mbps := func(d time.Duration) float64 {
		if d <= 0 {
			return 0
		}
		return totalMB / d.Seconds()
	}
	scanPer1k := ms(scanDur) * 1000 / float64(fileCount)
	cpRate := mbps(cpDur)
	pct := func(rate float64) float64 {
		if cpRate <= 0 {
			return 0
		}
		return rate * 100 / cpRate
	}

	var report strings.Builder
	fmt.Fprintf(&report, "%d items, %d files, %.1f MB\n", len(items), fileCount, totalMB)
	fmt.Fprintf(&report, "%-24s %8.1f ms  (%7.1f ms / 1,000 files)\n", "scan", ms(scanDur), scanPer1k)
	fmt.Fprintf(&report, "%-24s %8.1f ms  %8.1f MB/s\n", "cp -p", ms(cpDur), cpRate)
	fmt.Fprintf(&report, "%-24s %8.1f ms  %8.1f MB/s  (%5.1f%% of cp -p)\n", "run (no verify)", ms(noVerifyDur), mbps(noVerifyDur), pct(mbps(noVerifyDur)))
	fmt.Fprintf(&report, "%-24s %8.1f ms  %8.1f MB/s  (%5.1f%% of cp -p)\n", "run (verify)", ms(verifyDur), mbps(verifyDur), pct(mbps(verifyDur)))

	t.Log("\n" + report.String())
	if outPath := os.Getenv("PICA_IMPORT_BENCH_OUT"); outPath != "" {
		if err := os.WriteFile(outPath, []byte(report.String()), 0o644); err != nil {
			t.Fatalf("write report: %v", err)
		}
	}
}
