package rawengine

import (
	"bytes"
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestNativesManifestDeclaresReleaseTargets fails if nsgo-natives.yaml drops
// libpica_raw for any desktop release target, preventing builds from silently
// shipping without GPU RAW rendering.
func TestNativesManifestDeclaresReleaseTargets(t *testing.T) {
	data, err := os.ReadFile("nsgo-natives.yaml")
	if err != nil {
		t.Fatalf("read nsgo-natives.yaml: %v", err)
	}
	type libEntry struct {
		name     string
		url      string
		path     string
		sha256   string
		licenses []string
	}
	parsed := map[string][]libEntry{}
	var inLibs bool
	var curTarget string
	var cur *libEntry
	flush := func() {
		if curTarget != "" && cur != nil {
			parsed[curTarget] = append(parsed[curTarget], *cur)
			cur = nil
		}
	}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if trimmed == "libraries:" {
			inLibs = true
			continue
		}
		if !inLibs {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			flush()
			inLibs = false
			continue
		}
		if indent == 2 && strings.Contains(trimmed, ":") {
			flush()
			key, rest, _ := strings.Cut(trimmed, ":")
			curTarget = strings.TrimSpace(key)
			if strings.TrimSpace(rest) == "[]" {
				parsed[curTarget] = nil
			}
			continue
		}
		if curTarget == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") {
			flush()
			cur = &libEntry{}
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
		}
		if cur == nil {
			continue
		}
		k, v, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch strings.TrimSpace(k) {
		case "name":
			cur.name = v
		case "url":
			cur.url = v
		case "path":
			cur.path = v
		case "sha256":
			cur.sha256 = v
		case "licenses":
			v = strings.TrimPrefix(v, "[")
			v = strings.TrimSuffix(v, "]")
			for _, item := range strings.Split(v, ",") {
				if s := strings.Trim(strings.TrimSpace(item), `"'`); s != "" {
					cur.licenses = append(cur.licenses, s)
				}
			}
		}
	}
	flush()

	required := map[string]string{
		"macos_arm64": "libpica_raw.dylib",
		"windows_x64": "pica_raw.dll",
		"linux_x64":   "libpica_raw.so",
	}
	for target, wantName := range required {
		entries := parsed[target]
		var found *libEntry
		for i := range entries {
			if entries[i].name == wantName {
				found = &entries[i]
				break
			}
		}
		if found == nil {
			t.Fatalf("nsgo-natives.yaml target %q is missing required library %q", target, wantName)
		}
		if (found.url == "") == (found.path == "") {
			t.Fatalf("nsgo-natives.yaml %s/%s must set exactly one of url or path", target, wantName)
		}
		if found.url != "" && !strings.HasPrefix(found.url, "https://") {
			t.Fatalf("nsgo-natives.yaml %s/%s url %q must use https://", target, wantName, found.url)
		}
		if found.path != "" {
			if _, err := os.Stat(found.path); err != nil {
				t.Fatalf("nsgo-natives.yaml %s/%s path %q missing: %v", target, wantName, found.path, err)
			}
		}
		if len(found.sha256) != 64 {
			t.Fatalf("nsgo-natives.yaml %s/%s sha256 %q must be 64 hex chars", target, wantName, found.sha256)
		}
		if _, err := hex.DecodeString(found.sha256); err != nil {
			t.Fatalf("nsgo-natives.yaml %s/%s sha256 %q is not valid hex: %v", target, wantName, found.sha256, err)
		}
		if len(found.licenses) == 0 {
			t.Fatalf("nsgo-natives.yaml %s/%s must declare license files", target, wantName)
		}
		for _, lic := range found.licenses {
			if _, err := os.Stat(lic); err != nil {
				t.Fatalf("nsgo-natives.yaml %s/%s license %q missing: %v", target, wantName, lic, err)
			}
		}
	}
}

func TestIsRAW(t *testing.T) {
	wantTrue := []string{
		"photo.ARW", "photo.arw", "photo.RAF", "photo.CR3", "photo.cr2",
		"photo.NEF", "photo.DNG", "photo.orf", "photo.rw2", "photo.pef",
	}
	for _, p := range wantTrue {
		if !IsRAW(p) {
			t.Errorf("IsRAW(%q) = false, want true", p)
		}
	}
	wantFalse := []string{"", "photo.jpg", "photo.jpeg", "photo.heic", "photo.png", "photo.webp", "photo.svg"}
	for _, p := range wantFalse {
		if IsRAW(p) {
			t.Errorf("IsRAW(%q) = true, want false", p)
		}
	}
}

func TestResolveFullDimensions(t *testing.T) {
	cases := []struct {
		name         string
		outW, outH   int
		rawW, rawH   int
		isFull       bool
		wantW, wantH int
		wantFull     bool
	}{
		{"sony_half", 3504, 2336, 7028, 4688, false, 7008, 4672, false},
		{"fuji_portrait_half", 2576, 3864, 7752, 5178, false, 5152, 7728, false},
		{"canon_half", 2544, 1696, 5118, 3412, false, 5088, 3392, false},
		{"iphone_proraw_linear_dng", 3024, 4032, 4032, 3024, false, 3024, 4032, true},
		{"already_full", 7008, 4672, 7028, 4688, true, 7008, 4672, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h, full := resolveFullDimensions(tc.outW, tc.outH, tc.rawW, tc.rawH, tc.isFull)
			if w != tc.wantW || h != tc.wantH || full != tc.wantFull {
				t.Fatalf("resolveFullDimensions(%d,%d,%d,%d,%v) = (%d,%d,%v), want (%d,%d,%v)",
					tc.outW, tc.outH, tc.rawW, tc.rawH, tc.isFull, w, h, full, tc.wantW, tc.wantH, tc.wantFull)
			}
		})
	}
}

func TestNativeEngineOptionalSmoke(t *testing.T) {
	e := NewNative()
	defer e.Close()
	if !e.Available() {
		t.Skip("libpica_raw not built or bundled; skipping native smoke test")
	}

	sample := os.Getenv("PICA_RAW_TEST_FILE")
	if sample == "" {
		t.Skip("PICA_RAW_TEST_FILE not set; native library loaded cleanly from " + LibraryPath())
	}

	f1, err := e.Render(context.Background(), Request{Path: sample, MaxEdge: 1200, LensCorrection: true})
	if err != nil {
		t.Fatalf("half/fit render failed: %v", err)
	}
	if f1.Image == nil || f1.Image.Rect.Dx() == 0 || f1.Image.Rect.Dy() == 0 {
		t.Fatalf("empty rendered image: %+v", f1)
	}
	if f1.FullWidth <= 0 || f1.FullHeight <= 0 {
		t.Fatalf("invalid full dimensions: %dx%d", f1.FullWidth, f1.FullHeight)
	}
	t.Logf("%s (%s) -> fit=%dx%d full=%dx%d isFull=%v gpu=%v profile=%q lens=%q (src=%d on=%v) (%d profiles: %v)",
		filepath.Base(sample), f1.Camera, f1.Image.Rect.Dx(), f1.Image.Rect.Dy(),
		f1.FullWidth, f1.FullHeight, f1.Full, f1.OnGPU, f1.Profile,
		f1.LensProfile, f1.LensSource, f1.LensCorrection, len(f1.Profiles), f1.Profiles)

	if f1.LensSource != LensSourceNone {
		t0 := time.Now()
		fOff, err := e.Render(context.Background(), Request{Path: sample, MaxEdge: 1200, LensCorrection: false})
		if err != nil {
			t.Fatalf("disable lens correction failed: %v", err)
		}
		if fOff.LensCorrection {
			t.Fatalf("LensCorrection = true, want false")
		}
		t.Logf("toggled lens correction off in %v (pixels changed=%v)", time.Since(t0).Round(time.Millisecond), !bytes.Equal(f1.Image.Pix, fOff.Image.Pix))
	}

	if len(f1.Profiles) > 1 {
		alt := ""
		for _, p := range f1.Profiles {
			if p.Name != f1.Profile {
				alt = p.Name
				break
			}
		}
		if alt != "" {
			t0 := time.Now()
			f2, err := e.Render(context.Background(), Request{Path: sample, MaxEdge: 1200, Profile: alt, LensCorrection: true})
			if err != nil {
				t.Fatalf("switch profile %q failed: %v", alt, err)
			}
			if f2.Profile != alt {
				t.Fatalf("active profile = %q, want %q", f2.Profile, alt)
			}
			if bytes.Equal(f1.Image.Pix, f2.Image.Pix) {
				t.Fatalf("switching profile from %q to %q produced identical pixels", f1.Profile, alt)
			}
			t.Logf("switched %q -> %q in %v (gpu=%v)", f1.Profile, f2.Profile, time.Since(t0).Round(time.Millisecond), f2.OnGPU)
		}
	}

	e.Evict("")
}
