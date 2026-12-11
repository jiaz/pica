package rawpreview

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/jiaz/pica/internal/exiftest"
	"github.com/jiaz/pica/internal/rawengine/rawenginetest"
)

// TestMain gives the tests libpica_raw, which finds previews first.
func TestMain(m *testing.M) { rawenginetest.Main(m) }

func jpegOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func orientation(t *testing.T, data []byte) uint16 {
	t.Helper()
	o := JPEGOrientation(data)
	if o == 0 {
		t.Fatal("the JPEG says no orientation")
	}
	return o
}

func size(t *testing.T, data []byte) image.Point {
	t.Helper()
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return image.Pt(cfg.Width, cfg.Height)
}

func TestTIFFBasedRAWShowsItsPreviewUpright(t *testing.T) {
	// A small preview still shows: ImageIO can't read the file itself.
	path := write(t, "DSC_0001.NEF", exiftest.TIFFWithJPEG(jpegOf(t, 640, 480), 6))
	data, err := Preview(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := size(t, data); got != image.Pt(640, 480) {
		t.Errorf("preview is %v, want 640×480", got)
	}
	if got := orientation(t, data); got != 6 {
		t.Errorf("preview's orientation = %d, want the RAW's 6", got)
	}
}

func TestUprightRAWKeepsItsPreviewAsItIs(t *testing.T) {
	preview := jpegOf(t, 640, 480)
	data, err := Preview(write(t, "IMG_0001.CR2", exiftest.TIFFWithJPEG(preview, 1)))
	if err != nil || !bytes.Equal(data, preview) {
		t.Fatalf("Preview = %d bytes, %v; want the embedded JPEG as it is", len(data), err)
	}
}

// raf builds a Fujifilm RAF whose header points at preview.
func raf(preview []byte) []byte {
	head := make([]byte, 92)
	copy(head, "FUJIFILMCCD-RAW 0201FF383501")
	binary.BigEndian.PutUint32(head[84:], uint32(len(head)))
	binary.BigEndian.PutUint32(head[88:], uint32(len(preview)))
	return append(head, preview...)
}

func TestRAFShowsALargePreviewOnly(t *testing.T) {
	big := jpegOf(t, 3000, 2000)
	data, err := Preview(write(t, "DSCF0001.RAF", raf(big)))
	if err != nil || !bytes.Equal(data, big) {
		t.Fatalf("Preview = %d bytes, %v; want the 3000×2000 JPEG", len(data), err)
	}
	// ImageIO reads RAF well: a preview smaller than MinSide doesn't stand
	// in for it.
	if _, err := Preview(write(t, "DSCF0002.RAF", raf(jpegOf(t, 1600, 1066)))); !errors.Is(err, ErrNone) {
		t.Fatalf("a 1600-pixel RAF preview: err = %v, want ErrNone", err)
	}
	// A RAF whose embedded JPEG carries >64 KiB of APP1 metadata before SOF0
	// (like real Fujifilm X-Trans RAFs at ~76 KiB) must still find the preview.
	padded := insertPaddingAPP1(big, 70<<10)
	if data, err := Preview(write(t, "DSCF0003.RAF", raf(padded))); err != nil || !bytes.Equal(data, padded) {
		t.Fatalf("RAF with >64KiB APP1 header: got %d bytes, err=%v; want preview", len(data), err)
	}
}

func TestEnginePreviewShowsPreviewsOfEngineMinSideOrMore(t *testing.T) {
	for _, c := range []struct {
		name  string
		file  []byte
		alone bool
	}{
		{"DSCF0001.RAF", raf(jpegOf(t, 1600, 1066)), false},
		{"DSCF0002.RAF", raf(jpegOf(t, 3000, 2000)), true},
		{"DSC_0001.NEF", exiftest.TIFFWithJPEG(jpegOf(t, 1616, 1080), 1), true},
	} {
		data, alone, err := EnginePreview(write(t, c.name, c.file))
		if err != nil || len(data) == 0 || alone != c.alone {
			t.Errorf("EnginePreview(%s) = %d bytes, alone=%v, err=%v; want the preview, alone=%v", c.name, len(data), alone, err, c.alone)
		}
	}
	if _, _, err := EnginePreview(write(t, "IMG_0001.JPG", jpegOf(t, 100, 100))); !errors.Is(err, ErrNone) {
		t.Errorf("EnginePreview of a JPEG: err = %v, want ErrNone", err)
	}
	if _, _, err := EnginePreview(write(t, "DSCF0003.RAF", raf(jpegOf(t, 640, 426)))); !errors.Is(err, ErrNone) {
		t.Errorf("EnginePreview of a RAF with a 640 px preview: err = %v, want ErrNone", err)
	}
}

func insertPaddingAPP1(jpg []byte, padBytes int) []byte {
	var out bytes.Buffer
	out.Write(jpg[:2])
	for rem := padBytes; rem > 0; {
		chunk := min(rem, 60000)
		out.Write([]byte{0xff, 0xe1})
		_ = binary.Write(&out, binary.BigEndian, uint16(chunk+2))
		out.Write(make([]byte, chunk))
		rem -= chunk
	}
	out.Write(jpg[2:])
	return out.Bytes()
}

func TestOtherFilesHaveNoPreview(t *testing.T) {
	for _, name := range []string{"photo.jpg", "photo.heic", "broken.nef"} {
		data := jpegOf(t, 10, 10)
		if name == "broken.nef" {
			data = []byte("II*\x00garbage")
		}
		if _, err := Preview(write(t, name, data)); !errors.Is(err, ErrNone) {
			t.Errorf("Preview(%s) err = %v, want ErrNone", name, err)
		}
	}
	if Is("photo.jpg") || !Is("DSC_0001.NEF") || !Is("x.raf") {
		t.Error("Is tells RAW files apart wrong")
	}
}

// TestRealRAWFiles reads the RAW files in PICA_RAW_SAMPLES, when set.
func TestRealRAWFiles(t *testing.T) {
	dir := os.Getenv("PICA_RAW_SAMPLES")
	if dir == "" {
		t.Skip("PICA_RAW_SAMPLES names no folder of RAW files")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, f := range files {
		data, err := Preview(f)
		switch {
		case errors.Is(err, ErrNone):
			t.Logf("%s: shown by ImageIO", filepath.Base(f))
		case err != nil:
			t.Errorf("%s: %v", filepath.Base(f), err)
		default:
			t.Logf("%s: preview %v", filepath.Base(f), size(t, data))
		}
		if thumb, err := Thumbnail(f, 512); err == nil {
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(thumb))
			if err != nil || cfg.ColorModel == color.GrayModel {
				t.Errorf("%s: its thumbnail is grayscale or unreadable (%v)", filepath.Base(f), err)
			}
		}
	}
}

func TestThumbnailIsTheSmallestBigEnough(t *testing.T) {
	// Two previews in one NEF: a TIFF can only point at one with its IFD0,
	// so test the choice through RAF's one and NEF's one.
	data, err := Thumbnail(write(t, "a.nef", exiftest.TIFFWithJPEG(jpegOf(t, 640, 480), 8)), 512)
	if err != nil || size(t, data) != image.Pt(640, 480) || orientation(t, data) != 8 {
		t.Fatalf("Thumbnail(a.nef) = %v, %v", err, len(data))
	}
	// Smaller than minSide, it still shows: it is the largest there is.
	if data, err := Thumbnail(write(t, "b.raf", raf(jpegOf(t, 300, 200))), 512); err != nil || size(t, data) != image.Pt(300, 200) {
		t.Fatalf("Thumbnail(b.raf) = %v", err)
	}
	if _, err := Thumbnail(write(t, "c.png", jpegOf(t, 10, 10)), 512); !errors.Is(err, ErrNone) {
		t.Fatalf("Thumbnail(c.png) err = %v, want ErrNone", err)
	}
}

func TestExtractThumbnailReportsFullEligibility(t *testing.T) {
	// TIFF-based RAW with a single preview: thumbnail is also the full preview.
	nef := write(t, "single.nef", exiftest.TIFFWithJPEG(jpegOf(t, 1616, 1080), 6))
	data, isFull, err := ExtractThumbnail(nef, 512)
	if err != nil || !isFull || size(t, data) != image.Pt(1616, 1080) || orientation(t, data) != 6 {
		t.Fatalf("ExtractThumbnail(single.nef) = %d bytes, isFull=%v, err=%v", len(data), isFull, err)
	}
	// RAF with a small preview (< MinSide): usable as thumbnail, not as full preview.
	smallRAF := write(t, "small.raf", raf(jpegOf(t, 1600, 1066)))
	data, isFull, err = ExtractThumbnail(smallRAF, 512)
	if err != nil || isFull || size(t, data) != image.Pt(1600, 1066) {
		t.Fatalf("ExtractThumbnail(small.raf) = %d bytes, isFull=%v, err=%v", len(data), isFull, err)
	}
	// RAF with a large preview (>= MinSide): usable as both.
	bigRAF := write(t, "big.raf", raf(jpegOf(t, 3000, 2000)))
	data, isFull, err = ExtractThumbnail(bigRAF, 512)
	if err != nil || !isFull || size(t, data) != image.Pt(3000, 2000) {
		t.Fatalf("ExtractThumbnail(big.raf) = %d bytes, isFull=%v, err=%v", len(data), isFull, err)
	}
}

func TestGrayscaleJPEGsAreNeverThePhoto(t *testing.T) {
	// An iPhone DNG carries a grayscale semantic matte beside its preview:
	// a RAW whose only JPEG is grayscale has none to show.
	var gray bytes.Buffer
	if err := jpeg.Encode(&gray, image.NewGray(image.Rect(0, 0, 3000, 2000)), nil); err != nil {
		t.Fatal(err)
	}
	path := write(t, "IMG_0001.DNG", exiftest.TIFFWithJPEG(gray.Bytes(), 1))
	if _, err := Preview(path); !errors.Is(err, ErrNone) {
		t.Errorf("Preview of a grayscale-only DNG: err = %v, want ErrNone", err)
	}
	if _, err := Thumbnail(path, 512); !errors.Is(err, ErrNone) {
		t.Errorf("Thumbnail of a grayscale-only DNG: err = %v, want ErrNone", err)
	}
}
