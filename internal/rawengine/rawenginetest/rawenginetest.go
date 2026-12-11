// Package rawenginetest gives a package's tests libpica_raw, which headless
// tests have no bundle to find it in: PICA_RAW_LIB when set, the bundled
// library in a target test, else the macOS build
// internal/rawengine/nsgo-natives.yaml names, as the app bundles it. That is
// a file staged beside it (CI stages the library it built from a changed
// native/pica-raw-ffi, scripts/raw-ffi.sh stage-local-macos) or a release
// download, fetched once into the user's cache and checked against its
// SHA-256. A Cargo build in native/pica-raw-ffi, which rawengine finds
// otherwise, may be stale: name it in PICA_RAW_LIB to test it.
//
// A package whose tests read photos through libpica_raw calls Main from its
// TestMain, before anything loads the library, and Require in each test that
// needs it.
package rawenginetest

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jiaz/pica/internal/rawengine"
)

var (
	readyOnce sync.Once
	readyErr  error
)

// Main readies the library and runs m's tests.
func Main(m *testing.M) {
	if err := Ready(); err != nil {
		fmt.Fprintln(os.Stderr, "rawenginetest:", err)
	}
	os.Exit(m.Run())
}

// Ready points PICA_RAW_LIB at the manifest's library when rawengine finds
// none, fetching it first if it isn't cached. It does so once.
func Ready() error {
	readyOnce.Do(func() { readyErr = ready() })
	return readyErr
}

// Require skips t unless libpica_raw loads and reads EXIF and previews; on
// CI (CI set, as GitLab and GitHub Actions set it), where it must, it fails
// t instead.
func Require(t testing.TB) {
	t.Helper()
	err := Ready()
	if err == nil {
		err = rawengine.FileFactsError()
	}
	if err == nil {
		return
	}
	if os.Getenv("CI") != "" {
		t.Fatalf("libpica_raw: %v", err)
	}
	t.Skipf("libpica_raw: %v (build native/pica-raw-ffi or set PICA_RAW_LIB)", err)
}

func ready() error {
	if os.Getenv("PICA_RAW_LIB") != "" {
		return nil
	}
	cargo := filepath.Join("native", "pica-raw-ffi", "target")
	if p := rawengine.FindLibrary(); p != "" && !strings.Contains(p, cargo) {
		return nil
	}
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return fmt.Errorf("no prebuilt library for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	manifest, err := findManifest()
	if err != nil {
		return err
	}
	url, path, sum, err := macEntry(manifest)
	if err != nil {
		return err
	}
	lib := ""
	switch {
	case path != "":
		lib = filepath.Join(filepath.Dir(manifest), path)
	default:
		if lib, err = fetch(url, sum); err != nil {
			return err
		}
	}
	return os.Setenv("PICA_RAW_LIB", lib)
}

// findManifest finds internal/rawengine/nsgo-natives.yaml above the working
// directory, which is the package's under go test.
func findManifest() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		p := filepath.Join(dir, "internal", "rawengine", "nsgo-natives.yaml")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("internal/rawengine/nsgo-natives.yaml not found above the working directory")
		}
		dir = parent
	}
}

// macEntry reads the macos_arm64 library's url or path and its SHA-256 from
// the manifest, as scripts/raw-ffi.sh writes it.
func macEntry(manifest string) (url, path, sum string, err error) {
	data, err := os.ReadFile(manifest)
	if err != nil {
		return "", "", "", err
	}
	in := false
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " "))
		switch {
		case indent == 2 && strings.HasSuffix(trimmed, ":"):
			in = trimmed == "macos_arm64:"
		case !in:
		case strings.HasPrefix(trimmed, "url:"):
			url = strings.TrimSpace(strings.TrimPrefix(trimmed, "url:"))
		case strings.HasPrefix(trimmed, "path:"):
			path = strings.TrimSpace(strings.TrimPrefix(trimmed, "path:"))
		case strings.HasPrefix(trimmed, "sha256:"):
			sum = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "sha256:")), `"`)
		}
	}
	if (url == "" && path == "") || len(sum) != 64 {
		return "", "", "", fmt.Errorf("%s names no macos_arm64 library", manifest)
	}
	return url, path, sum, nil
}

// fetch returns the cached library of SHA-256 sum, downloading it from url
// the first time.
func fetch(url, sum string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "pica", "raw-ffi", sum)
	lib := filepath.Join(dir, "libpica_raw.dylib")
	if got, err := fileSum(lib); err == nil && got == sum {
		return lib, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return "", fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: %s", url, resp.Status)
	}
	tmp, err := os.CreateTemp(dir, "libpica_raw-*.dylib")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), resp.Body); err != nil {
		tmp.Close()
		return "", fmt.Errorf("download %s: %w", url, err)
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return "", fmt.Errorf("download %s: SHA-256 %s, want %s", url, got, sum)
	}
	if err := os.Rename(tmp.Name(), lib); err != nil {
		return "", err
	}
	return lib, nil
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
