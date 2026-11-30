package thumbcache

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/evanoberholster/imagemeta"

	"github.com/jiaz/pica/internal/exiftest"
)

func makeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 120, A: 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// jpegWithExifThumb builds a JPEG carrying an APP1 Exif header with IFD0
// Orientation and an IFD1 embedded JPEG thumbnail, padded past smallFileCutoff.
func jpegWithExifThumb(t *testing.T, mainW, mainH, thumbW, thumbH int, ori uint16) []byte {
	t.Helper()
	mainJPG := makeJPEG(t, mainW, mainH)
	thumbJPG := makeJPEG(t, thumbW, thumbH)

	// Build a minimal little-endian TIFF for APP1:
	// Header (8) + IFD0 (2 + 12 + 4 = 18) + IFD1 (2 + 24 + 4 = 30) + thumbJPG.
	ifd0Off := uint32(8)
	ifd1Off := ifd0Off + 2 + 12 + 4
	thumbOff := ifd1Off + 2 + 24 + 4

	var tiff bytes.Buffer
	tiff.WriteString("II*\x00")
	_ = binary.Write(&tiff, binary.LittleEndian, ifd0Off)
	// IFD0: 1 entry (Orientation)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3)) // SHORT
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, ori)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0))
	_ = binary.Write(&tiff, binary.LittleEndian, ifd1Off)
	// IFD1: 2 entries (JPEGInterchangeFormat, JPEGInterchangeFormatLength)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0201))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(4)) // LONG
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, thumbOff)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0202))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(4)) // LONG
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(len(thumbJPG)))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))
	tiff.Write(thumbJPG)

	app1 := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write([]byte{0xff, 0xd8, 0xff, 0xe1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(app1)+2))
	out.Write(app1)
	out.Write(mainJPG[2:])
	// Pad trailing bytes beyond smallFileCutoff so the cache exercises disk paths.
	if pad := smallFileCutoff + 1024 - out.Len(); pad > 0 {
		out.Write(make([]byte, pad))
	}
	return out.Bytes()
}

func TestStripExtractsJPEGExifThumbWithOrientationAndCachesOnDisk(t *testing.T) {
	dir := t.TempDir()
	photo := filepath.Join(dir, "DSC00001.JPG")
	if err := os.WriteFile(photo, jpegWithExifThumb(t, 1200, 800, 160, 120, 6), 0o644); err != nil {
		t.Fatal(err)
	}

	c := New(filepath.Join(dir, "cache"), DefaultMaxBytes)
	res, err := c.Get(photo, TierStrip)
	if err != nil {
		t.Fatalf("Get(TierStrip) err = %v", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(res.Data))
	if err != nil || cfg.Width != 160 || cfg.Height != 120 {
		t.Fatalf("strip thumb = %dx%d, err=%v; want 160x120", cfg.Width, cfg.Height, err)
	}
	ex, err := imagemeta.Decode(bytes.NewReader(res.Data))
	if err != nil || uint16(ex.IFD0.Orientation) != 6 {
		t.Fatalf("strip thumb orientation = %v (err=%v), want 6", ex.IFD0.Orientation, err)
	}

	// Second call must hit disk cache directly.
	cached, ok := c.ReadCached(photo, TierStrip)
	if !ok || !bytes.Equal(cached, res.Data) {
		t.Fatalf("ReadCached(TierStrip) ok=%v len=%d, want hit matching %d bytes", ok, len(cached), len(res.Data))
	}

	// Changing mtime invalidates the cache key.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(photo, later, later); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.ReadCached(photo, TierStrip); ok {
		t.Fatal("ReadCached hit after mtime changed")
	}
}

func TestSmallNonRAWFilesUseOriginal(t *testing.T) {
	dir := t.TempDir()
	tiny := filepath.Join(dir, "tiny.jpg")
	if err := os.WriteFile(tiny, makeJPEG(t, 64, 64), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(filepath.Join(dir, "cache"), DefaultMaxBytes)
	if _, err := c.Get(tiny, TierStrip); !errors.Is(err, ErrUseOriginal) {
		t.Fatalf("Get(tiny) err = %v, want ErrUseOriginal", err)
	}
}

func TestRAWTierReturnsFullPreviewAndPersistsGridCache(t *testing.T) {
	dir := t.TempDir()
	rawPath := filepath.Join(dir, "DSC00001.ARW")
	if err := os.WriteFile(rawPath, exiftest.TIFFWithJPEG(makeJPEG(t, 1200, 800), 6), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(filepath.Join(dir, "cache"), DefaultMaxBytes)
	res, err := c.Get(rawPath, TierStrip)
	if err != nil {
		t.Fatalf("Get(ARW) err = %v", err)
	}
	if len(res.Data) == 0 {
		t.Fatal("empty thumbnail bytes")
	}
	if len(res.FullPreview) == 0 {
		t.Fatal("expected FullPreview for single-preview ARW")
	}
	// On macOS, the persisted thumbnail is downscaled to <= GridMaxPixels (512).
	if runtime.GOOS == "darwin" {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(res.Data))
		if err != nil {
			t.Fatal(err)
		}
		if max(cfg.Width, cfg.Height) > GridMaxPixels {
			t.Fatalf("downscaled RAW thumb = %dx%d, want <= %d", cfg.Width, cfg.Height, GridMaxPixels)
		}
	}
	// Grid cache satisfies both TierGrid and TierStrip on subsequent reads.
	if _, ok := c.ReadCached(rawPath, TierGrid); !ok {
		t.Fatal("expected grid disk cache hit for ARW")
	}
	if _, ok := c.ReadCached(rawPath, TierStrip); !ok {
		t.Fatal("expected strip disk cache hit reusing grid entry")
	}
}

func TestGridGenerates512pxThumbOnDarwin(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ImageIO thumbnailer runs on darwin")
	}
	dir := t.TempDir()
	photo := filepath.Join(dir, "big.jpg")
	if err := os.WriteFile(photo, jpegWithExifThumb(t, 1600, 1000, 160, 120, 1), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(filepath.Join(dir, "cache"), DefaultMaxBytes)
	res, err := c.Get(photo, TierGrid)
	if err != nil {
		t.Fatalf("Get(TierGrid) err = %v", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(res.Data))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != GridMaxPixels || cfg.Height != 320 {
		t.Fatalf("grid thumb = %dx%d, want 512x320", cfg.Width, cfg.Height)
	}
	// Strip now hits the cached 512px grid entry directly.
	if got, ok := c.ReadCached(photo, TierStrip); !ok || !bytes.Equal(got, res.Data) {
		t.Fatal("TierStrip should reuse TierGrid disk entry")
	}
}

func TestGridUsesMPFPreviewWithoutFullDecodeAndProgressiveFallback(t *testing.T) {
	dir := t.TempDir()
	// 1. Non-MPF JPEG with EXIF thumbnail: GetFast returns PreviewOnly=true
	// immediately, then UpgradeGrid produces the crisp 512px grid thumbnail.
	noMPF := filepath.Join(dir, "nompf.jpg")
	if err := os.WriteFile(noMPF, jpegWithExifThumb(t, 1600, 1000, 160, 120, 6), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(filepath.Join(dir, "cache"), DefaultMaxBytes)
	fast, err := c.GetFast(noMPF, TierGrid)
	if err != nil {
		t.Fatalf("GetFast(noMPF) err = %v", err)
	}
	if !fast.PreviewOnly {
		t.Fatal("expected PreviewOnly=true for non-MPF JPEG with EXIF thumb")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(fast.Data))
	if err != nil || cfg.Width != 160 || cfg.Height != 120 {
		t.Fatalf("fast preview = %dx%d (err=%v), want 160x120", cfg.Width, cfg.Height, err)
	}
	if runtime.GOOS == "darwin" {
		up, err := c.UpgradeGrid(noMPF)
		if err != nil || up.PreviewOnly {
			t.Fatalf("UpgradeGrid err=%v PreviewOnly=%v", err, up.PreviewOnly)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(up.Data))
		if err != nil || max(cfg.Width, cfg.Height) != GridMaxPixels {
			t.Fatalf("upgraded grid = %dx%d (err=%v), want long side %d", cfg.Width, cfg.Height, err, GridMaxPixels)
		}
	}

	// 2. MPF JPEG carrying an embedded 1000x600 Full HD preview (0x010002):
	// GetFast extracts the MPF preview directly without PreviewOnly.
	mpfPath := filepath.Join(dir, "mpf.jpg")
	if err := os.WriteFile(mpfPath, jpegWithMPFPreview(t, 1600, 1000, 1000, 600, 6), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := c.GetFast(mpfPath, TierGrid)
	if err != nil {
		t.Fatalf("GetFast(mpf) err = %v", err)
	}
	if res.PreviewOnly {
		t.Fatal("expected PreviewOnly=false when MPF preview is present")
	}
	if _, ok := c.ReadCached(mpfPath, TierGrid); !ok {
		t.Fatal("expected MPF grid thumbnail to be persisted to grid disk cache")
	}
}

// jpegWithMPFPreview builds a JPEG with APP1 Orientation and an APP2 MPF
// table pointing to an embedded Full HD (0x010002) preview appended at EOF.
func jpegWithMPFPreview(t *testing.T, mainW, mainH, prevW, prevH int, ori uint16) []byte {
	t.Helper()
	mainJPG := makeJPEG(t, mainW, mainH)
	prevJPG := makeJPEG(t, prevW, prevH)

	// APP1 Exif with IFD0 Orientation only.
	var exifTiff bytes.Buffer
	exifTiff.WriteString("II*\x00")
	_ = binary.Write(&exifTiff, binary.LittleEndian, uint32(8))
	_ = binary.Write(&exifTiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&exifTiff, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&exifTiff, binary.LittleEndian, uint16(3))
	_ = binary.Write(&exifTiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&exifTiff, binary.LittleEndian, ori)
	_ = binary.Write(&exifTiff, binary.LittleEndian, uint16(0))
	_ = binary.Write(&exifTiff, binary.LittleEndian, uint32(0))
	app1 := append([]byte("Exif\x00\x00"), exifTiff.Bytes()...)

	// Layout: SOI (2) + APP1 (4 + len(app1)) + APP2 MPF (4 + 4 + mpfTiffLen)
	// + main scan + padding + prevJPG.
	// mpfTiff: 8-byte header + IFD (2 + 2*12 + 4 = 30) + 2 MP entries (32) = 70 bytes.
	const mpfTiffLen = 70
	mpfBase := 2 + (4 + len(app1)) + 4 + 4 // offset of "II*\x00" inside APP2
	body := mainJPG[2:]
	padLen := max(0, smallFileCutoff+1024-(mpfBase+mpfTiffLen+len(body)))
	prevAbsOff := mpfBase + mpfTiffLen + len(body) + padLen
	relOff := uint32(prevAbsOff - mpfBase)

	var mpfTiff bytes.Buffer
	mpfTiff.WriteString("II*\x00")
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(8))
	// 2 IFD entries: NumberOfImages (0xb001), MPEntry (0xb002)
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint16(2))
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint16(0xb001))
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint16(4)) // LONG
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(2))
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint16(0xb002))
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint16(7)) // UNDEFINED
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(32))
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(38)) // entries offset
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(0))  // next IFD
	// Entry 0: primary image
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(0xa0030000))
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(prevAbsOff))
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(0))
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(0))
	// Entry 1: Full HD preview (0x010002)
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(0x40010002))
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(len(prevJPG)))
	_ = binary.Write(&mpfTiff, binary.LittleEndian, relOff)
	_ = binary.Write(&mpfTiff, binary.LittleEndian, uint32(0))

	app2 := append([]byte("MPF\x00"), mpfTiff.Bytes()...)

	var out bytes.Buffer
	out.Write([]byte{0xff, 0xd8})
	out.Write([]byte{0xff, 0xe1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(app1)+2))
	out.Write(app1)
	out.Write([]byte{0xff, 0xe2})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(app2)+2))
	out.Write(app2)
	out.Write(body)
	if padLen > 0 {
		out.Write(make([]byte, padLen))
	}
	out.Write(prevJPG)
	return out.Bytes()
}

func TestPruneRemovesOldestEntriesAboveBudget(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "thumbs")
	c := New(cacheDir, 1000)

	// Write three 500-byte entries with staggered mtimes.
	keys := []string{
		"01aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"02bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"03cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
	}
	payload := bytes.Repeat([]byte("x"), 500)
	base := time.Now().Add(-3 * time.Hour)
	for i, k := range keys {
		c.writeDisk(k, payload)
		ts := base.Add(time.Duration(i) * time.Hour)
		_ = os.Chtimes(c.filePath(k), ts, ts)
	}

	c.Prune()

	// Total was 1500 > 1000, target is 800, so oldest two (keys[0], keys[1]) are removed and newest stays.
	if _, err := os.Stat(c.filePath(keys[0])); !os.IsNotExist(err) {
		t.Errorf("oldest entry should have been pruned")
	}
	if _, err := os.Stat(c.filePath(keys[2])); err != nil {
		t.Errorf("newest entry should have been kept: %v", err)
	}
}

func TestClearRemovesCachedThumbnailsImmediately(t *testing.T) {
	dir := t.TempDir()
	photo := filepath.Join(dir, "DSC00001.JPG")
	if err := os.WriteFile(photo, jpegWithExifThumb(t, 1200, 800, 160, 120, 1), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(filepath.Join(dir, "thumbs"), DefaultMaxBytes)
	if _, err := c.Get(photo, TierStrip); err != nil {
		t.Fatalf("Get err = %v", err)
	}
	if _, ok := c.ReadCached(photo, TierStrip); !ok {
		t.Fatal("expected disk cache hit before Clear")
	}

	done := make(chan int, 1)
	c.Clear(func(files int, _ int64) { done <- files })

	// Immediately after Clear returns, cache lookups must already miss.
	if _, ok := c.ReadCached(photo, TierStrip); ok {
		t.Fatal("expected disk cache miss immediately after Clear")
	}
	select {
	case n := <-done:
		if n != 1 {
			t.Fatalf("removed files = %d, want 1", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Clear cleanup")
	}
}

// TestRealFolderSamples benchmarks cold vs disk-cached strip and grid
// thumbnails on a real folder when PICA_THUMB_SAMPLES is set.
func TestRealFolderSamples(t *testing.T) {
	dir := os.Getenv("PICA_THUMB_SAMPLES")
	if dir == "" {
		t.Skip("PICA_THUMB_SAMPLES not set")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var raws, jpgs []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		switch filepath.Ext(e.Name()) {
		case ".ARW", ".arw", ".CR3", ".cr3", ".RAF", ".raf":
			if len(raws) < 18 {
				raws = append(raws, p)
			}
		case ".JPG", ".jpg", ".JPEG", ".jpeg":
			if len(jpgs) < 18 {
				jpgs = append(jpgs, p)
			}
		}
	}
	sample := append(raws, jpgs...)
	if len(sample) == 0 {
		t.Skip("no ARW/JPG files in PICA_THUMB_SAMPLES")
	}
	c := New(filepath.Join(t.TempDir(), "thumbs"), DefaultMaxBytes)
	runBatch := func(label string, tier Tier, fast bool) {
		start := time.Now()
		jobs := make(chan string, len(sample))
		for _, p := range sample {
			jobs <- p
		}
		close(jobs)
		done := make(chan int64, 8)
		for range 8 {
			go func() {
				var total int64
				for p := range jobs {
					var res Result
					var err error
					if fast {
						res, err = c.GetFast(p, tier)
					} else {
						res, err = c.Get(p, tier)
					}
					if err == nil {
						total += int64(len(res.Data))
					}
				}
				done <- total
			}()
		}
		var total int64
		for range 8 {
			total += <-done
		}
		t.Logf("%s (%d files): %v (total cached payload %.1f KB)", label, len(sample), time.Since(start).Round(time.Millisecond), float64(total)/1024)
	}
	runBatch("Strip COLD", TierStrip, true)
	runBatch("Strip DISK-HIT", TierStrip, true)
	runBatch("Grid COLD (MPF + ARW)", TierGrid, true)
	runBatch("Grid DISK-HIT", TierGrid, true)
}
