package meta

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jiaz/pica/internal/exiftest"
	"github.com/jiaz/pica/internal/rawengine/rawenginetest"
)

func TestMain(m *testing.M) { rawenginetest.Main(m) }

func TestReadPhoneJPEG(t *testing.T) {
	rawenginetest.Require(t)
	path, err := exiftest.PhoneJPEG(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	in, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if in.Camera != "iPhone 15 Pro" && in.Camera != "Apple iPhone 15 Pro" {
		t.Errorf("Camera = %q", in.Camera)
	}
	if in.Lens != "iPhone 15 Pro back triple camera 6.86mm f/1.78" {
		t.Errorf("Lens = %q", in.Lens)
	}
	if in.FocalLength != 50 || in.FocalLength35 != 75 {
		t.Errorf("focal lengths = %v, %v; want 50, 75", in.FocalLength, in.FocalLength35)
	}
	if in.Aperture < 1.79 || in.Aperture > 1.81 {
		t.Errorf("Aperture = %v, want 1.8", in.Aperture)
	}
	if in.Exposure != "1/125" || in.ISO != 200 || in.Bias != "-2/3" {
		t.Errorf("exposure = %q, ISO %d, bias %q; want 1/125, 200, -2/3", in.Exposure, in.ISO, in.Bias)
	}
	if in.Flash != FlashNotFired {
		t.Errorf("Flash = %v, want not fired", in.Flash)
	}
	want := time.Date(2026, 11, 20, 14, 30, 5, 517e6, time.FixedZone("", -8*3600))
	if !in.Taken.Equal(want) || !in.Zoned {
		t.Errorf("Taken = %v (zoned %v), want %v", in.Taken, in.Zoned, want)
	}
	if _, off := in.Taken.Zone(); off != -8*3600 || in.Taken.Hour() != 14 {
		t.Errorf("Taken = %v, want 14:30 at -08:00", in.Taken)
	}
	if !in.Located || in.Lat < 47.609 || in.Lat > 47.611 || in.Lon < -122.201 || in.Lon > -122.199 {
		t.Errorf("place = %v, %v (located %v), want 47.61, -122.2", in.Lat, in.Lon, in.Located)
	}
	if in.Profile != "Display P3" {
		t.Errorf("Profile = %q, want Display P3", in.Profile)
	}
}

// TestReadSonyARW reads the lens a Sony RAW file names after its maker note.
func TestReadSonyARW(t *testing.T) {
	rawenginetest.Require(t)
	path, err := exiftest.SonyARW(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	in, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if in.Camera != "Sony ILCE-7M5" {
		t.Errorf("Camera = %q, want Sony ILCE-7M5", in.Camera)
	}
	if in.Lens != "FE 40mm F2.5 G" {
		t.Errorf("Lens = %q, want FE 40mm F2.5 G", in.Lens)
	}
}

func TestReadWithoutMetadata(t *testing.T) {
	var img bytes.Buffer
	if err := jpeg.Encode(&img, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "plain.jpg")
	if err := os.WriteFile(path, img.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	in, err := Read(path)
	if err != nil || in != (Info{}) {
		t.Fatalf("Read(plain.jpg) = %+v, %v; want nothing", in, err)
	}
	if _, err := Read(filepath.Join(t.TempDir(), "missing.jpg")); err == nil {
		t.Fatal("Read(missing) gave no error")
	}
}

func TestCamera(t *testing.T) {
	for _, c := range [][3]string{
		{"Canon", "Canon EOS R5", "Canon EOS R5"},
		{"NIKON CORPORATION", "NIKON Z 8", "NIKON Z 8"},
		{"FUJIFILM", "X-T5", "FUJIFILM X-T5"},
		{"", "X100VI", "X100VI"},
		{"Sony", "", "Sony"},
		{"Canon\xae", "EOS R5\xff", "Canon EOS R5"},
		{"Nikon\x00\xff", "Z8\x00garbage\xfe", "Nikon Z8"},
	} {
		if got := camera(c[0], c[1]); got != c[2] {
			t.Errorf("camera(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestReadSanitizesInvalidUTF8EXIF(t *testing.T) {
	rawenginetest.Require(t)
	path, err := exiftest.PhoneJPEG(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Replace "iPhone 15 Pro" with a string whose trailing bytes are invalid
	// UTF-8, which would panic NSGo's Apple CoreText UTF-16 offset table.
	patched := bytes.Replace(raw, []byte("iPhone 15 Pro\x00"), []byte("Cam\xff\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"), 1)
	if bytes.Equal(raw, patched) {
		t.Fatal("failed to patch model bytes in fixture JPEG")
	}
	if err := os.WriteFile(path, patched, 0o644); err != nil {
		t.Fatal(err)
	}
	in, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if !utf8.ValidString(in.Camera) || !utf8.ValidString(in.Lens) || !utf8.ValidString(in.Profile) {
		t.Fatalf("invalid UTF-8 survived meta.Read: %+v", in)
	}
	if in.Camera != "Apple Cam" {
		t.Fatalf("Camera = %q, want %q", in.Camera, "Apple Cam")
	}
}

func TestCoordinates(t *testing.T) {
	if got := Coordinates(47.61, -122.2); got != "47.6100° N, 122.2000° W" {
		t.Fatalf("Coordinates = %q", got)
	}
	if got := Coordinates(-33.8688, 151.2093); got != "33.8688° S, 151.2093° E" {
		t.Fatalf("Coordinates = %q", got)
	}
}
