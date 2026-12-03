package lensfun

import (
	"archive/tar"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func makeTarBz2(t *testing.T, mtime time.Time, files map[string]string) []byte {
	t.Helper()
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	for name, body := range files {
		hdr := &tar.Header{
			Name:     name,
			Mode:     0o644,
			Size:     int64(len(body)),
			ModTime:  mtime,
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bzip2", "-c")
	cmd.Stdin = &tarBuf
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("bzip2 not available to build test fixture: %v", err)
	}
	return out
}

func TestParseVersions(t *testing.T) {
	ts, err := parseVersions([]byte(`[1730000000, [1, 2]]`))
	if err != nil || ts != 1730000000 {
		t.Fatalf("parseVersions = (%d, %v), want (1730000000, nil)", ts, err)
	}
	if _, err := parseVersions([]byte(`[1730000000, [1]]`)); err == nil {
		t.Fatal("expected error when format 2 is missing")
	}
	if _, err := parseVersions([]byte(`not json`)); err == nil {
		t.Fatal("expected error on invalid JSON")
	}
}

func TestInstallStatusUpdateAndRemove(t *testing.T) {
	const ts1 int64 = 1730000000
	const ts2 int64 = 1740000000
	xmlBody := `<lensdatabase version="2"><camera><maker>Canon</maker><model>EOS R6</model></camera><lens><maker>Canon</maker><model>RF 50mm</model></lens></lensdatabase>`

	archive1 := makeTarBz2(t, time.Unix(ts1, 0), map[string]string{
		"slr-canon.xml": xmlBody,
		"timestamp.txt": "1730000000\n",
	})
	archive2 := makeTarBz2(t, time.Unix(ts2, 0), map[string]string{
		"slr-canon.xml": xmlBody,
		"timestamp.txt": "1740000000\n",
	})

	curTS := ts1
	curArchive := archive1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/versions.json":
			if curTS == ts1 {
				_, _ = w.Write([]byte(`[1730000000, [1, 2]]`))
			} else {
				_, _ = w.Write([]byte(`[1740000000, [1, 2]]`))
			}
		case "/version_2.tar.bz2":
			_, _ = w.Write(curArchive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := filepath.Join(t.TempDir(), "lensfun")
	if _, ok := Status(dir); ok {
		t.Fatal("expected empty dir to report not installed")
	}

	var gotProgress bool
	m, updated, err := InstallFrom(context.Background(), srv.Client(), srv.URL+"/versions.json", srv.URL+"/version_2.tar.bz2", dir, func(done, _ int64) {
		if done > 0 {
			gotProgress = true
		}
	})
	if err != nil {
		t.Fatalf("InstallFrom failed: %v", err)
	}
	if !updated {
		t.Fatal("expected updated=true on fresh install")
	}
	if !gotProgress {
		t.Fatal("expected progress callback")
	}
	if m.Version != ts1 || m.Lenses != 1 || m.Cameras != 1 || m.SHA256 == "" {
		t.Fatalf("unexpected manifest: %+v", m)
	}

	st, ok := Status(dir)
	if !ok || st.Version != ts1 {
		t.Fatalf("Status = (%+v, %v), want version %d", st, ok, ts1)
	}

	// Re-installing same version is a no-op.
	m2, updated2, err := InstallFrom(context.Background(), srv.Client(), srv.URL+"/versions.json", srv.URL+"/version_2.tar.bz2", dir, nil)
	if err != nil || updated2 || m2.Version != ts1 {
		t.Fatalf("repeat InstallFrom = (%+v, %v, %v), want no-op", m2, updated2, err)
	}

	// Newer version replaces old version cleanly.
	curTS = ts2
	curArchive = archive2
	m3, updated3, err := InstallFrom(context.Background(), srv.Client(), srv.URL+"/versions.json", srv.URL+"/version_2.tar.bz2", dir, nil)
	if err != nil || !updated3 || m3.Version != ts2 {
		t.Fatalf("update InstallFrom = (%+v, %v, %v), want version %d", m3, updated3, err, ts2)
	}

	if err := Remove(dir); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if _, ok := Status(dir); ok {
		t.Fatal("Status should be false after Remove")
	}
}

func TestUnpackRejectsUnsafeEntries(t *testing.T) {
	now := time.Unix(1730000000, 0)
	traversal := makeTarBz2(t, now, map[string]string{
		"../evil.xml": `<lensdatabase version="2"><lens/></lensdatabase>`,
	})
	if _, err := unpackArchive(context.Background(), traversal); err == nil {
		t.Fatal("expected path traversal archive to be rejected")
	}

	nonXML := makeTarBz2(t, now, map[string]string{
		"script.sh": `#!/bin/sh`,
	})
	if _, err := unpackArchive(context.Background(), nonXML); err == nil {
		t.Fatal("expected non-XML archive to be rejected")
	}
}
