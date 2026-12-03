// Package lensfun downloads, verifies, installs, and removes the community
// Lensfun lens correction database (CC BY-SA 3.0) in the exact on-disk layout
// watched live by rawmakase-model's lensfun::installed::Handle.
//
// Nothing is bundled or downloaded automatically; installation happens only
// when explicitly requested by the user.
package lensfun

import (
	"archive/tar"
	"bytes"
	"compress/bzip2"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// VersionsURL is Lensfun's official update metadata endpoint.
	VersionsURL = "https://lensfun.github.io/db/versions.json"
	// ArchiveURL is Lensfun's official format-2 XML database archive.
	ArchiveURL = "https://lensfun.github.io/db/version_2.tar.bz2"

	// FormatVersion is the Lensfun XML database format supported by rawmakase-core.
	FormatVersion = 2

	// ManifestFile is the manifest filename read by rawmakase-model's Handle.
	ManifestFile = "installed.json"

	// Safety limits matching rawmakase-install.
	MaxVersionsBytes = 64 << 10
	MaxArchiveBytes  = 8 << 20
	MaxUnpackedBytes = 32 << 20
	MaxFiles         = 200
)

// Manifest records the installed Lensfun database version and provenance.
// Its JSON field names match rawmakase_model::lens::lensfun::installed::Manifest.
type Manifest struct {
	Version    int64  `json:"version"`
	URL        string `json:"url"`
	Bytes      uint64 `json:"bytes"`
	SHA256     string `json:"sha256"`
	Downloaded string `json:"downloaded"`
	Lenses     int    `json:"lenses"`
	Cameras    int    `json:"cameras"`
}

// Date formats the database version timestamp as YYYY-MM-DD (UTC).
func (m Manifest) Date() string {
	if m.Version <= 0 {
		return ""
	}
	return time.Unix(m.Version, 0).UTC().Format("2006-01-02")
}

// Status returns the currently installed Lensfun manifest in dir, if present
// and its version folder exists.
func Status(dir string) (Manifest, bool) {
	if dir == "" {
		return Manifest{}, false
	}
	data, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return Manifest{}, false
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil || m.Version <= 0 {
		return Manifest{}, false
	}
	verDir := filepath.Join(dir, strconv.FormatInt(m.Version, 10))
	st, err := os.Stat(verDir)
	if err != nil || !st.IsDir() {
		return Manifest{}, false
	}
	return m, true
}

// Install downloads the latest Lensfun format-2 database into dir.
// It returns (manifest, updated, err), where updated is false if dir already
// has a version >= the latest published version.
func Install(ctx context.Context, dir string, onProgress func(done, total int64)) (Manifest, bool, error) {
	client := &http.Client{Timeout: 60 * time.Second}
	return InstallFrom(ctx, client, VersionsURL, ArchiveURL, dir, onProgress)
}

// InstallFrom downloads and installs a Lensfun database from explicit URLs.
// Non-loopback URLs must use HTTPS.
func InstallFrom(
	ctx context.Context,
	client *http.Client,
	versionsURL, archiveURL, dir string,
	onProgress func(done, total int64),
) (Manifest, bool, error) {
	if dir == "" {
		return Manifest{}, false, errors.New("lensfun: empty install directory")
	}
	if err := checkURL(versionsURL); err != nil {
		return Manifest{}, false, err
	}
	if err := checkURL(archiveURL); err != nil {
		return Manifest{}, false, err
	}
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}

	verBytes, err := fetch(ctx, client, versionsURL, MaxVersionsBytes, nil)
	if err != nil {
		return Manifest{}, false, fmt.Errorf("fetch versions.json: %w", err)
	}
	expectedVersion, err := parseVersions(verBytes)
	if err != nil {
		return Manifest{}, false, err
	}
	if cur, ok := Status(dir); ok && cur.Version >= expectedVersion {
		return cur, false, nil
	}

	archiveBytes, err := fetch(ctx, client, archiveURL, MaxArchiveBytes, onProgress)
	if err != nil {
		return Manifest{}, false, fmt.Errorf("download archive: %w", err)
	}
	unpacked, err := unpackArchive(ctx, archiveBytes)
	if err != nil {
		return Manifest{}, false, err
	}
	if unpacked.version != expectedVersion {
		return Manifest{}, false, fmt.Errorf("lensfun archive dated %d, want %d", unpacked.version, expectedVersion)
	}

	sum := sha256.Sum256(archiveBytes)
	manifest := Manifest{
		Version:    unpacked.version,
		URL:        archiveURL,
		Bytes:      uint64(len(archiveBytes)),
		SHA256:     hex.EncodeToString(sum[:]),
		Downloaded: time.Now().UTC().Format("2006-01-02 15:04:05"),
		Lenses:     unpacked.lenses,
		Cameras:    unpacked.cameras,
	}
	if err := publish(dir, unpacked, manifest); err != nil {
		return Manifest{}, false, err
	}
	return manifest, true, nil
}

// Remove deletes the installed Lensfun manifest and version directories from dir.
func Remove(dir string) error {
	if dir == "" {
		return nil
	}
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := os.Remove(filepath.Join(dir, ManifestFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() {
			continue
		}
		if isVersionDir(name) || strings.HasPrefix(name, ".staging-") {
			_ = os.RemoveAll(filepath.Join(dir, name))
		}
	}
	return nil
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		if host == "127.0.0.1" || host == "localhost" || host == "::1" {
			return nil
		}
	}
	return fmt.Errorf("lensfun URL %q must use https", raw)
}

func fetch(ctx context.Context, client *http.Client, rawURL string, maxBytes int64, onProgress func(done, total int64)) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Pica")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	total := resp.ContentLength
	if total > maxBytes {
		return nil, fmt.Errorf("response exceeds %d byte limit", maxBytes)
	}

	var buf bytes.Buffer
	if total > 0 {
		buf.Grow(int(total))
	}
	limited := io.LimitReader(resp.Body, maxBytes+1)
	chunk := make([]byte, 32<<10)
	var done int64
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, rerr := limited.Read(chunk)
		if n > 0 {
			done += int64(n)
			if done > maxBytes {
				return nil, fmt.Errorf("response exceeds %d byte limit", maxBytes)
			}
			buf.Write(chunk[:n])
			if onProgress != nil {
				onProgress(done, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, rerr
		}
	}
	return buf.Bytes(), nil
}

func parseVersions(data []byte) (int64, error) {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || len(raw) < 2 {
		return 0, errors.New("lensfun versions.json has invalid format")
	}
	var ts int64
	if err := json.Unmarshal(raw[0], &ts); err != nil || ts <= 0 {
		return 0, errors.New("lensfun versions.json has invalid timestamp")
	}
	var formats []int
	if err := json.Unmarshal(raw[1], &formats); err != nil {
		return 0, errors.New("lensfun versions.json has invalid formats list")
	}
	hasFmt := false
	for _, f := range formats {
		if f == FormatVersion {
			hasFmt = true
			break
		}
	}
	if !hasFmt {
		return 0, fmt.Errorf("lensfun does not offer format %d", FormatVersion)
	}
	return ts, nil
}

type unpackedDB struct {
	version int64
	files   []unpackedFile
	lenses  int
	cameras int
}

type unpackedFile struct {
	name string
	data []byte
}

func unpackArchive(ctx context.Context, archive []byte) (unpackedDB, error) {
	bz := bzip2.NewReader(bytes.NewReader(archive))
	tr := tar.NewReader(io.LimitReader(bz, MaxUnpackedBytes+(1<<20)))

	var out unpackedDB
	var totalBytes int64
	var fileCount int
	var hasStated bool
	var statedVersion int64

	for {
		if err := ctx.Err(); err != nil {
			return unpackedDB{}, err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return unpackedDB{}, fmt.Errorf("read lensfun archive: %w", err)
		}
		fileCount++
		if fileCount > MaxFiles {
			return unpackedDB{}, errors.New("lensfun archive exceeds file limit")
		}
		name, ok := plainArchiveName(hdr.Name)
		if !ok {
			return unpackedDB{}, fmt.Errorf("lensfun archive contains invalid path %q", hdr.Name)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			return unpackedDB{}, fmt.Errorf("lensfun archive contains non-regular entry %q", name)
		}
		if hdr.Size < 0 || totalBytes+hdr.Size > MaxUnpackedBytes {
			return unpackedDB{}, errors.New("lensfun archive exceeds unpacked size limit")
		}
		data, err := io.ReadAll(io.LimitReader(tr, hdr.Size+1))
		if err != nil {
			return unpackedDB{}, fmt.Errorf("read %s: %w", name, err)
		}
		if int64(len(data)) != hdr.Size {
			return unpackedDB{}, fmt.Errorf("truncated archive entry %s", name)
		}
		totalBytes += hdr.Size

		if name == "timestamp.txt" {
			ts, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
			if err != nil || ts <= 0 {
				return unpackedDB{}, errors.New("lensfun archive has invalid timestamp.txt")
			}
			statedVersion = ts
			hasStated = true
			continue
		}
		if !strings.HasSuffix(strings.ToLower(name), ".xml") {
			return unpackedDB{}, fmt.Errorf("lensfun archive contains unexpected file %q", name)
		}
		lenses, cameras, err := inspectLensfunXML(data)
		if err != nil {
			return unpackedDB{}, fmt.Errorf("invalid lensfun XML %s: %w", name, err)
		}
		out.lenses += lenses
		out.cameras += cameras
		if mtime := hdr.ModTime.Unix(); mtime > out.version {
			out.version = mtime
		}
		out.files = append(out.files, unpackedFile{name: name, data: data})
	}

	if len(out.files) == 0 || out.lenses == 0 {
		return unpackedDB{}, errors.New("lensfun archive contains no lens profiles")
	}
	if hasStated && statedVersion != out.version {
		return unpackedDB{}, fmt.Errorf("lensfun timestamp.txt (%d) disagrees with file dates (%d)", statedVersion, out.version)
	}
	if out.version <= 0 {
		return unpackedDB{}, errors.New("lensfun archive files are undated")
	}
	return out, nil
}

func plainArchiveName(raw string) (string, bool) {
	name := strings.TrimPrefix(raw, "./")
	if name == "" || name == "." || name == ".." {
		return "", false
	}
	if strings.ContainsAny(name, `/\`) {
		return "", false
	}
	return name, true
}

func inspectLensfunXML(data []byte) (lenses, cameras int, err error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var sawRoot bool
	for {
		tok, derr := dec.Token()
		if derr == io.EOF {
			break
		}
		if derr != nil {
			return 0, 0, derr
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "lensdatabase":
			sawRoot = true
		case "lens":
			lenses++
		case "camera":
			cameras++
		}
	}
	if !sawRoot {
		return 0, 0, errors.New("missing <lensdatabase> element")
	}
	return lenses, cameras, nil
}

func publish(dir string, db unpackedDB, manifest Manifest) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	verName := strconv.FormatInt(manifest.Version, 10)
	verDir := filepath.Join(dir, verName)
	staging := filepath.Join(dir, fmt.Sprintf(".staging-%d-%d", os.Getpid(), time.Now().UnixNano()))
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(staging)
		}
	}()

	for _, f := range db.files {
		if err := os.WriteFile(filepath.Join(staging, f.name), f.data, 0o644); err != nil {
			return err
		}
	}

	if _, err := os.Stat(verDir); errors.Is(err, os.ErrNotExist) {
		if err := os.Rename(staging, verDir); err != nil {
			return err
		}
		cleanup = false
	} else {
		// Version folder already exists; replace atomically after removing stale copy.
		_ = os.RemoveAll(verDir)
		if err := os.Rename(staging, verDir); err != nil {
			return err
		}
		cleanup = false
	}

	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	tmpManifest := filepath.Join(dir, fmt.Sprintf(".%s.%d.tmp", ManifestFile, os.Getpid()))
	if err := os.WriteFile(tmpManifest, manifestBytes, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpManifest, filepath.Join(dir, ManifestFile)); err != nil {
		_ = os.Remove(tmpManifest)
		return err
	}

	// Clean up older version folders.
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() && isVersionDir(name) && name != verName {
				_ = os.RemoveAll(filepath.Join(dir, name))
			}
		}
	}
	return nil
}

func isVersionDir(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < '0' || name[i] > '9' {
			return false
		}
	}
	return true
}
