//go:build darwin

package rendercache

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jiaz/pica/internal/rawengine"
)

// TestCacheSpeedOnRAWs times masters on real RAW files: reading the file
// the first time (on a NAS, the network's share of a first view), today's
// first render, a master's first development (a miss) and later hits, both in
// a new session (fingerprint read again) and when stepping back (fingerprint
// remembered). After the first read the file comes from the system's cache. It runs when PICA_RENDER_BENCH lists RAW files (separated as
// in PATH) and writes its report to PICA_RENDER_BENCH_OUT; it finds the RAW
// engine as Pica does, or at PICA_RAW_LIB.
func TestCacheSpeedOnRAWs(t *testing.T) {
	files := filepath.SplitList(os.Getenv("PICA_RENDER_BENCH"))
	out := os.Getenv("PICA_RENDER_BENCH_OUT")
	if len(files) == 0 || out == "" {
		t.Skip("set PICA_RENDER_BENCH to RAW files and PICA_RENDER_BENCH_OUT to a report path")
	}
	e := rawengine.NewNative()
	defer e.Close()
	if !e.Available() {
		t.Fatalf("RAW engine unavailable: %v", rawengine.LoadError())
	}
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	render := func(path string, edge int, full bool) (rawengine.Frame, time.Duration) {
		t0 := time.Now()
		f, err := e.Render(context.Background(), rawengine.Request{Path: path, MaxEdge: edge, Full: full, LensCorrection: true})
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return f, time.Since(t0)
	}

	home, _ := os.UserHomeDir()
	t0 := time.Now()
	engine, err := FileDigest(rawengine.LibraryPath())
	if err != nil {
		t.Fatal(err)
	}
	tEngine := time.Since(t0)
	t0 = time.Now()
	adobe := TreeStamp("/Library/Application Support/Adobe/CameraRaw", filepath.Join(home, "Library/Application Support/Adobe/CameraRaw"))
	tAdobe := time.Since(t0)
	t0 = time.Now()
	data := TreeStamp(filepath.Join(home, "Library/Application Support/Pica"), filepath.Join(home, "Library/Application Support/RAWmakase"))
	tData := time.Since(t0)
	env := Env{Engine: engine, Adobe: adobe, Data: data, Pica: "speed-test"}

	report, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer report.Close()
	fmt.Fprintf(report, "# once per session: engine digest %.1f ms, Adobe stamp %.1f ms, Pica data stamp %.1f ms\n", ms(tEngine), ms(tAdobe), ms(tData))
	fmt.Fprintln(report, "photo\tfirst_read_ms\ttoday_first_ms\tmiss_fingerprint_ms\tmiss_develop_ms\tmiss_store_ms\tmiss_total_ms\tmaster_kb\tmaster_px\thit_new_session_ms\thit_stepping_back_ms\thit_fingerprint_ms\thit_read_ms\thit_decode2560_ms\thit_decode_full_ms")

	dir := t.TempDir()
	for _, path := range files {
		t0 := time.Now()
		if _, err := os.ReadFile(path); err != nil {
			t.Fatal(err)
		}
		tRead := time.Since(t0)

		// Today: a half-size development at a 2560-pixel fit.
		e.Evict("")
		_, today := render(path, 2560, false)

		// A miss: the first time the photo shows.
		e.Evict("")
		c := New(dir, 0)
		t0 = time.Now()
		fp, err := c.Fingerprint(path)
		if err != nil {
			t.Fatal(err)
		}
		k := KeyFor(env, fp, Settings{LensCorrection: true})
		if _, ok := c.Get(k); ok {
			t.Fatalf("%s: hit before the first development", path)
		}
		tFP := time.Since(t0)
		frame, tDevelop := render(path, MasterEdge, true)
		t0 = time.Now()
		if err := c.Put(k, frame.Image, Meta{FullWidth: frame.FullWidth, FullHeight: frame.FullHeight, Camera: frame.Camera, Profile: frame.Profile}); err != nil {
			t.Fatal(err)
		}
		tStore := time.Since(t0)

		// A hit in a new session: nothing remembered but the files on disk.
		hit := func(c *Cache) (fpT, readT, decT time.Duration, entry Entry) {
			t0 := time.Now()
			fp, err := c.Fingerprint(path)
			if err != nil {
				t.Fatal(err)
			}
			fpT = time.Since(t0)
			t0 = time.Now()
			entry, ok := c.Get(KeyFor(env, fp, Settings{LensCorrection: true}))
			if !ok {
				t.Fatalf("%s: miss after the master was stored", path)
			}
			readT = time.Since(t0)
			t0 = time.Now()
			if _, err := DecodeFit(entry.Data, 2560); err != nil {
				t.Fatal(err)
			}
			decT = time.Since(t0)
			return fpT, readT, decT, entry
		}
		c2 := New(dir, 0)
		fpNew, readNew, decNew, entry := hit(c2)
		fpBack, readBack, decBack, _ := hit(c2)
		t0 = time.Now()
		if _, err := DecodeFit(entry.Data, 0); err != nil {
			t.Fatal(err)
		}
		tFull := time.Since(t0)

		fmt.Fprintf(report, "%s\t%.0f\t%.0f\t%.1f\t%.0f\t%.0f\t%.0f\t%d\t%dx%d\t%.1f\t%.1f\t%.1f\t%.1f\t%.1f\t%.1f\n",
			filepath.Base(path), ms(tRead), ms(today), ms(tFP), ms(tDevelop), ms(tStore), ms(tFP+tDevelop+tStore),
			len(entry.Data)/1024, entry.Meta.Width, entry.Meta.Height,
			ms(fpNew+readNew+decNew), ms(fpBack+readBack+decBack), ms(fpNew), ms(readNew), ms(decNew), ms(tFull))
	}
}
