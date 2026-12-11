package rawenginetest

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacEntryReadsTheReleaseOrTheStagedLibrary(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	for _, tc := range []struct{ name, entry, url, path string }{
		{"release", "      url: https://example.org/libpica_raw-macos-arm64.dylib\n", "https://example.org/libpica_raw-macos-arm64.dylib", ""},
		{"staged", "      path: .ci-local/libpica_raw.dylib\n", "", ".ci-local/libpica_raw.dylib"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := filepath.Join(t.TempDir(), "nsgo-natives.yaml")
			data := "version: 2\nlibraries:\n  macos_arm64:\n    - name: libpica_raw.dylib\n" + tc.entry +
				"      sha256: \"" + sum + "\"\n  windows_x64:\n    - name: pica_raw.dll\n      url: https://example.org/other.dll\n      sha256: \"" + strings.Repeat("cd", 32) + "\"\n"
			if err := os.WriteFile(manifest, []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
			url, path, got, err := macEntry(manifest)
			if err != nil || url != tc.url || path != tc.path || got != sum {
				t.Errorf("macEntry = %q, %q, %q, %v", url, path, got, err)
			}
		})
	}
}

func TestFetchKeepsOnlyALibraryOfTheRightSum(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	body := []byte("not really a library")
	h := sha256.Sum256(body)
	sum := hex.EncodeToString(h[:])
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write(body)
	}))
	defer srv.Close()

	if _, err := fetch(srv.URL, strings.Repeat("0", 64)); err == nil {
		t.Fatal("a download of another sum was kept")
	}
	lib, err := fetch(srv.URL, sum)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(lib); string(got) != string(body) {
		t.Errorf("cached %q", got)
	}
	if _, err := fetch(srv.URL, sum); err != nil || hits != 2 {
		t.Errorf("fetching it again downloaded it again (%d downloads, %v)", hits, err)
	}
}
