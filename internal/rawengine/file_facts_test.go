package rawengine_test

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/jiaz/pica/internal/exiftest"
	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/rawengine/rawenginetest"
)

func TestMain(m *testing.M) { rawenginetest.Main(m) }

func TestReadExifOfAPhonePhoto(t *testing.T) {
	rawenginetest.Require(t)
	path, err := exiftest.PhoneJPEG(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ex, err := rawengine.ReadExif(path)
	if err != nil {
		t.Fatal(err)
	}
	if ex.Make != "Apple" || ex.Model != "iPhone 15 Pro" || ex.Lens != "iPhone 15 Pro back triple camera 6.86mm f/1.78" {
		t.Errorf("camera = %q %q, lens %q", ex.Make, ex.Model, ex.Lens)
	}
	if ex.FocalLength != 50 || ex.FocalLength35 != 75 || ex.Aperture < 1.79 || ex.Aperture > 1.81 {
		t.Errorf("focal lengths %v, %v, aperture %v; want 50, 75, 1.8", ex.FocalLength, ex.FocalLength35, ex.Aperture)
	}
	if ex.ExposureTime != 1.0/125 || ex.ISO != 200 || ex.BiasNum != -2 || ex.BiasDen != 3 {
		t.Errorf("exposure %v, ISO %d, bias %d/%d; want 1/125, 200, -2/3", ex.ExposureTime, ex.ISO, ex.BiasNum, ex.BiasDen)
	}
	if !ex.HasFlash || ex.Flash != 0x10 {
		t.Errorf("flash %#x (has %v), want 0x10", ex.Flash, ex.HasFlash)
	}
	if ex.Taken != "2026:11:20 14:30:05.517" || ex.Offset != "-08:00" {
		t.Errorf("taken %q %q", ex.Taken, ex.Offset)
	}
	if !ex.Located || ex.Lat < 47.609 || ex.Lat > 47.611 || ex.Lon < -122.201 || ex.Lon > -122.199 {
		t.Errorf("place %v, %v (located %v), want 47.61, -122.2", ex.Lat, ex.Lon, ex.Located)
	}
}

func TestAFileWithoutFactsReadsAsNone(t *testing.T) {
	rawenginetest.Require(t)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "plain.jpg")
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := rawengine.ReadExif(path); !errors.Is(err, rawengine.ErrNoFacts) {
		t.Errorf("ReadExif = %v, want ErrNoFacts", err)
	}
	if _, err := rawengine.ReadEmbeddedPreview(path, 0); !errors.Is(err, rawengine.ErrNoFacts) {
		t.Errorf("ReadEmbeddedPreview = %v, want ErrNoFacts", err)
	}
}

// TestFactsOfRealRAWs reads the EXIF and previews of the RAWs in
// PICA_RAW_TEST_DIR: each has a camera, a largest preview that is a JPEG at
// least as large as a smaller one, and an orientation.
func TestFactsOfRealRAWs(t *testing.T) {
	dir := os.Getenv("PICA_RAW_TEST_DIR")
	if dir == "" {
		t.Skip("set PICA_RAW_TEST_DIR to a folder of RAW files")
	}
	rawenginetest.Require(t)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !rawengine.IsRAW(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		t.Run(e.Name(), func(t *testing.T) {
			ex, err := rawengine.ReadExif(path)
			if err != nil || ex.Model == "" {
				t.Errorf("ReadExif = %+v, %v", ex, err)
			}
			largest, err := rawengine.ReadEmbeddedPreview(path, 0)
			if errors.Is(err, rawengine.ErrNoFacts) {
				t.Skip("not read in pieces")
			}
			if err != nil || !largest.Largest || largest.Orientation < 1 || largest.Orientation > 8 {
				t.Fatalf("largest = %d bytes, largest %v, orientation %d, %v", len(largest.Data), largest.Largest, largest.Orientation, err)
			}
			big, err := jpeg.DecodeConfig(bytes.NewReader(largest.Data))
			if err != nil {
				t.Fatalf("largest isn't a JPEG: %v", err)
			}
			t.Logf("%s %s, lens %q, ISO %d, %.0f mm (%.0f), taken %s%s; largest %dx%d, orientation %d",
				ex.Make, ex.Model, ex.Lens, ex.ISO, ex.FocalLength, ex.FocalLength35, ex.Taken, ex.Offset,
				big.Width, big.Height, largest.Orientation)
			small, err := rawengine.ReadEmbeddedPreview(path, 256)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(small.Data))
			if err != nil || max(cfg.Width, cfg.Height) > max(big.Width, big.Height) || small.Largest != (len(small.Data) == len(largest.Data)) {
				t.Errorf("for 256 px: %dx%d (largest %v) of %dx%d, %v", cfg.Width, cfg.Height, small.Largest, big.Width, big.Height, err)
			}
		})
	}
}
