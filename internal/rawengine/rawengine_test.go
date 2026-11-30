package rawengine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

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

	f1, err := e.Render(context.Background(), Request{Path: sample, MaxEdge: 1200})
	if err != nil {
		t.Fatalf("half/fit render failed: %v", err)
	}
	if f1.Image == nil || f1.Image.Rect.Dx() == 0 || f1.Image.Rect.Dy() == 0 {
		t.Fatalf("empty rendered image: %+v", f1)
	}
	if f1.FullWidth <= 0 || f1.FullHeight <= 0 {
		t.Fatalf("invalid full dimensions: %dx%d", f1.FullWidth, f1.FullHeight)
	}
	t.Logf("%s (%s) -> fit=%dx%d full=%dx%d isFull=%v gpu=%v profile=%q (%d profiles: %v)",
		filepath.Base(sample), f1.Camera, f1.Image.Rect.Dx(), f1.Image.Rect.Dy(),
		f1.FullWidth, f1.FullHeight, f1.Full, f1.OnGPU, f1.Profile, len(f1.Profiles), f1.Profiles)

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
			f2, err := e.Render(context.Background(), Request{Path: sample, MaxEdge: 1200, Profile: alt})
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
