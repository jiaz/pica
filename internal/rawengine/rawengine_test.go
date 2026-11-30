package rawengine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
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

func TestPreferFullDirect(t *testing.T) {
	if !PreferFullDirect("DSCF0001.RAF") {
		t.Error("PreferFullDirect(RAF) = false, want true")
	}
	if !PreferFullDirect("IMG_1234.DNG") {
		t.Error("PreferFullDirect(DNG) = false, want true")
	}
	if PreferFullDirect("DSC0001.ARW") {
		t.Error("PreferFullDirect(ARW) = true, want false")
	}
	if PreferFullDirect("IMG_0001.CR3") {
		t.Error("PreferFullDirect(CR3) = true, want false")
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
	t.Logf("%s -> fit=%dx%d full=%dx%d isFull=%v gpu=%v profile=%q",
		filepath.Base(sample), f1.Image.Rect.Dx(), f1.Image.Rect.Dy(),
		f1.FullWidth, f1.FullHeight, f1.Full, f1.OnGPU, f1.Profile)

	e.Evict("")
}
