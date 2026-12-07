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
	return jpegWithExifThumbData(t, makeJPEG(t, mainW, mainH), makeJPEG(t, thumbW, thumbH), ori)
}

// jpegWithExifThumbData is jpegWithExifThumb with the two pictures given.
func jpegWithExifThumbData(t *testing.T, mainJPG, thumbJPG []byte, ori uint16) []byte {
	t.Helper()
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

func TestStatsAndSetMaxBytesPrunesOnShrink(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "thumbs")
	c := New(cacheDir, 10_000)

	if st := c.Stats(); st.Files != 0 || st.Bytes != 0 {
		t.Fatalf("empty Stats() = %+v, want zero", st)
	}

	keys := []string{
		"11aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"22bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"33cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
	}
	payload := bytes.Repeat([]byte("x"), 500)
	base := time.Now().Add(-3 * time.Hour)
	for i, k := range keys {
		c.writeDisk(k, payload)
		ts := base.Add(time.Duration(i) * time.Hour)
		_ = os.Chtimes(c.filePath(k), ts, ts)
	}

	if st := c.Stats(); st.Files != 3 || st.Bytes != 1500 {
		t.Fatalf("Stats() = %+v, want 3 files / 1500 bytes", st)
	}

	// Shrinking below current usage triggers background pruning to <= 80% of new budget.
	c.SetMaxBytes(1000)
	if got := c.MaxBytes(); got != 1000 {
		t.Fatalf("MaxBytes() = %d, want 1000", got)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st := c.Stats(); st.Files == 1 && st.Bytes == 500 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("after shrinking limit, Stats() = %+v, want 1 file / 500 bytes", c.Stats())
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

func makeISOBMFFBox(typ string, payload []byte) []byte {
	b := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(b[0:4], uint32(len(b)))
	copy(b[4:8], typ)
	copy(b[8:], payload)
	return b
}

func makeSyntheticCR3(t *testing.T, thmbJPEG, prvwJPEG []byte, orientation uint16) []byte {
	t.Helper()
	// ftyp: major brand "crx "
	ftyp := makeISOBMFFBox("ftyp", []byte("crx \x00\x00\x00\x01crx isom"))

	// CMT1: minimal little-endian TIFF with IFD0 Orientation tag
	cmt1Payload := make([]byte, 26)
	copy(cmt1Payload[0:4], []byte{'I', 'I', 0x2a, 0x00})
	binary.LittleEndian.PutUint32(cmt1Payload[4:8], 8)
	binary.LittleEndian.PutUint16(cmt1Payload[8:10], 1)
	binary.LittleEndian.PutUint16(cmt1Payload[10:12], 0x0112)
	binary.LittleEndian.PutUint16(cmt1Payload[12:14], 3)
	binary.LittleEndian.PutUint32(cmt1Payload[14:18], 1)
	binary.LittleEndian.PutUint16(cmt1Payload[18:20], orientation)
	cmt1 := makeISOBMFFBox("CMT1", cmt1Payload)

	// THMB: 16B header + JPEG
	thmbPayload := make([]byte, 16+len(thmbJPEG))
	binary.BigEndian.PutUint16(thmbPayload[4:6], 160)
	binary.BigEndian.PutUint16(thmbPayload[6:8], 120)
	binary.BigEndian.PutUint32(thmbPayload[8:12], uint32(len(thmbJPEG)))
	copy(thmbPayload[16:], thmbJPEG)
	thmb := makeISOBMFFBox("THMB", thmbPayload)

	// Build preview uuid box to know its exact size.
	prvwPayload := make([]byte, 16+len(prvwJPEG))
	binary.BigEndian.PutUint16(prvwPayload[6:8], 800)
	binary.BigEndian.PutUint16(prvwPayload[8:10], 600)
	binary.BigEndian.PutUint32(prvwPayload[12:16], uint32(len(prvwJPEG)))
	copy(prvwPayload[16:], prvwJPEG)
	prvwBox := makeISOBMFFBox("PRVW", prvwPayload)

	prvwUUIDPayload := make([]byte, 24+len(prvwBox))
	copy(prvwUUIDPayload[0:16], cr3PreviewUUID[:])
	copy(prvwUUIDPayload[24:], prvwBox)
	prvwUUID := makeISOBMFFBox("uuid", prvwUUIDPayload)

	// CTBO with 1 entry (index 2 -> preview uuid offset right after ftyp+moov).
	ctboSize := 8 + 4 + 20
	metaUUIDSize := 8 + 16 + len(cmt1) + ctboSize + len(thmb)
	moovSize := 8 + metaUUIDSize
	prvwOff := uint64(len(ftyp) + moovSize)

	ctboPayload := make([]byte, 4+20)
	binary.BigEndian.PutUint32(ctboPayload[0:4], 1)
	binary.BigEndian.PutUint32(ctboPayload[4:8], 2)
	binary.BigEndian.PutUint64(ctboPayload[8:16], prvwOff)
	binary.BigEndian.PutUint64(ctboPayload[16:24], uint64(len(prvwUUID)))
	ctbo := makeISOBMFFBox("CTBO", ctboPayload)

	var metaPayload []byte
	metaPayload = append(metaPayload, cr3MetaUUID[:]...)
	metaPayload = append(metaPayload, cmt1...)
	metaPayload = append(metaPayload, ctbo...)
	metaPayload = append(metaPayload, thmb...)
	metaUUID := makeISOBMFFBox("uuid", metaPayload)
	moov := makeISOBMFFBox("moov", metaUUID)

	var out []byte
	out = append(out, ftyp...)
	out = append(out, moov...)
	out = append(out, prvwUUID...)
	// Trailing fake RAW mdat (unparseable if anything tried full decode).
	out = append(out, make([]byte, 300<<10)...)
	return out
}

func TestCR3StripAndGridExtractTHMBAndPRVWWithOrientation(t *testing.T) {
	dir := t.TempDir()
	thmbJPEG := makeJPEG(t, 160, 120)
	prvwJPEG := makeJPEG(t, 800, 600)
	cr3 := filepath.Join(dir, "sample.CR3")
	if err := os.WriteFile(cr3, makeSyntheticCR3(t, thmbJPEG, prvwJPEG, 6), 0o644); err != nil {
		t.Fatal(err)
	}

	c := New(filepath.Join(dir, "cache"), DefaultMaxBytes)

	// TierStrip reads only the 128 KiB header and returns the upright THMB JPEG.
	stripRes, err := c.GetFast(cr3, TierStrip)
	if err != nil {
		t.Fatalf("CR3 TierStrip: %v", err)
	}
	if stripRes.PreviewOnly {
		t.Fatal("CR3 TierStrip should not set PreviewOnly")
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(stripRes.Data)); err != nil || cfg.Width != 160 || cfg.Height != 120 {
		t.Fatalf("CR3 strip decoded = %+v, err=%v; want 160x120 JPEG", cfg, err)
	}

	// TierGrid (non-preview) seeks directly via CTBO[2] to PRVW without reading mdat.
	gridRes, err := c.Get(cr3, TierGrid)
	if err != nil {
		t.Fatalf("CR3 TierGrid: %v", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(gridRes.Data))
	if err != nil {
		t.Fatalf("decode CR3 grid JPEG: %v", err)
	}
	if runtime.GOOS == "darwin" {
		// Orientation 6 rotates 800x600 into portrait 384x512.
		if max(cfg.Width, cfg.Height) != GridMaxPixels || cfg.Height <= cfg.Width {
			t.Fatalf("CR3 grid on darwin = %dx%d, want portrait with long side %d", cfg.Width, cfg.Height, GridMaxPixels)
		}
	} else if max(cfg.Width, cfg.Height) < GridMaxPixels {
		t.Fatalf("CR3 grid on non-darwin = %dx%d, want >= %d", cfg.Width, cfg.Height, GridMaxPixels)
	}
}

func TestSaveFromBytesPersistsGridCacheAndDeduplicates(t *testing.T) {
	dir := t.TempDir()
	photo := filepath.Join(dir, "shot.arw")
	if err := os.WriteFile(photo, make([]byte, 1024), 0o644); err != nil {
		t.Fatal(err)
	}
	preview := makeJPEG(t, 1200, 800)
	c := New(filepath.Join(dir, "cache"), DefaultMaxBytes)

	if !c.SaveFromBytes(photo, preview) {
		t.Fatal("first SaveFromBytes = false, want true")
	}
	if c.SaveFromBytes(photo, preview) {
		t.Fatal("second SaveFromBytes = true, want false (already cached)")
	}
	for _, tier := range []Tier{TierGrid, TierStrip} {
		data, ok := c.ReadCached(photo, tier)
		if !ok || len(data) == 0 {
			t.Fatalf("ReadCached(tier=%d) missed after SaveFromBytes", tier)
		}
	}
}

func TestCarryGivesACopyTheOriginalsThumbnails(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, size int, mod time.Time) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
		return p
	}
	shot := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	from := write("card/DSC00001.ARW", 4096, shot)
	to := write("photos/2026-12-03/DSC00001.ARW", 4096, shot)
	c := New(filepath.Join(dir, "cache"), DefaultMaxBytes)
	cache := func(tag, path string, data []byte) {
		t.Helper()
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		c.writeDisk(cacheKey(tag, filepath.Clean(path), st.Size(), st.ModTime().UnixNano()), data)
	}
	cached := func(tag, path string) string {
		t.Helper()
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := c.readDisk(cacheKey(tag, filepath.Clean(path), st.Size(), st.ModTime().UnixNano()))
		return string(data)
	}

	// Nothing cached for the original: nothing carried.
	if c.Carry(from, to) {
		t.Fatal("Carry with nothing cached = true")
	}
	if _, ok := c.ReadCached(to, TierStrip); ok {
		t.Fatal("the copy has a thumbnail from nowhere")
	}

	// Its grid thumbnail and filmstrip thumbnail go to the copy as they are,
	// and the grid takes the copy's from the cache.
	cache("g", from, []byte("grid thumbnail"))
	cache(stripTag, from, []byte("strip thumbnail"))
	if !c.Carry(from, to) {
		t.Fatal("Carry = false")
	}
	if got := cached("g", to); got != "grid thumbnail" {
		t.Fatalf("the copy's grid thumbnail is %q", got)
	}
	if got := cached(stripTag, to); got != "strip thumbnail" {
		t.Fatalf("the copy's filmstrip thumbnail is %q", got)
	}
	if res, err := c.GetFast(to, TierGrid); err != nil || string(res.Data) != "grid thumbnail" || res.PreviewOnly {
		t.Fatalf("GetFast(copy) = %q, %v, %v", res.Data, res.PreviewOnly, err)
	}

	// A thumbnail the copy already has stays.
	again := write("photos/2026-12-03/DSC00001-1.ARW", 4096, shot)
	cache("g", again, []byte("its own"))
	if !c.Carry(from, again) {
		t.Fatal("Carry onto a copy with a thumbnail = false")
	}
	if got := cached("g", again); got != "its own" {
		t.Fatalf("the copy's own thumbnail became %q", got)
	}

	// A file of another size isn't a copy.
	other := write("photos/2026-12-03/DSC00002.ARW", 2048, shot)
	if c.Carry(from, other) {
		t.Fatal("Carry onto a file of another size = true")
	}
	if _, ok := c.ReadCached(other, TierStrip); ok {
		t.Fatal("a file of another size took the thumbnail")
	}

	// A cache that can't be written carries nothing, and says so.
	locked := write("photos/2026-12-03/DSC00003.ARW", 4096, shot)
	var dirs []string
	_ = filepath.WalkDir(c.dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	for _, d := range dirs {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, d := range dirs {
			_ = os.Chmod(d, 0o755)
		}
	})
	if c.Carry(from, locked) {
		t.Fatal("Carry into a read-only cache = true")
	}

	// Nothing is carried without a cache, or without both files.
	var none *Cache
	if none.Carry(from, to) || New("", 0).Carry(from, to) || c.Carry(from, filepath.Join(dir, "missing.ARW")) {
		t.Fatal("Carry without a cache or a copy = true")
	}
}

func TestGridThumbFromFullImageIsUprightReadAsBytesOrFromPath(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ImageIO thumbnailer runs on darwin")
	}
	dir := t.TempDir()
	photo := filepath.Join(dir, "portrait.jpg")
	// Stored 1600x1000 with orientation 6: upright it is 1000x1600.
	if err := os.WriteFile(photo, jpegWithExifThumb(t, 1600, 1000, 160, 120, 6), 0o644); err != nil {
		t.Fatal(err)
	}
	size := func(data []byte) (int, int) {
		t.Helper()
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Width, cfg.Height
	}

	fromBytes, side, err := encodeThumbFromFileData(photo, GridMaxPixels)
	if err != nil {
		t.Fatalf("encodeThumbFromFileData err = %v", err)
	}
	if w, h := size(fromBytes); w != 320 || h != GridMaxPixels || side != GridMaxPixels {
		t.Fatalf("thumb from bytes = %dx%d (side %d), want 320x512", w, h, side)
	}
	fromPath, _, err := encodeThumbFromFile(photo, GridMaxPixels, true)
	if err != nil {
		t.Fatalf("encodeThumbFromFile err = %v", err)
	}
	if !bytes.Equal(fromBytes, fromPath) {
		t.Fatal("thumb read as bytes differs from the one ImageIO opened from the path")
	}

	// The grid's 512px upgrade takes the bytes route for a file this size...
	res, err := New(filepath.Join(dir, "cache"), DefaultMaxBytes).UpgradeGrid(photo)
	if err != nil {
		t.Fatalf("UpgradeGrid err = %v", err)
	}
	if !bytes.Equal(res.Data, fromBytes) {
		t.Fatal("UpgradeGrid thumb differs from the one read as bytes")
	}

	// ...and ImageIO opens a file above maxInMemorySource from its path.
	prev := maxInMemorySource
	maxInMemorySource = 1 << 10
	t.Cleanup(func() { maxInMemorySource = prev })
	if _, _, err := encodeThumbFromFileData(photo, GridMaxPixels); err == nil {
		t.Fatal("encodeThumbFromFileData read a file above maxInMemorySource")
	}
	res, err = New(filepath.Join(dir, "cache-large"), DefaultMaxBytes).UpgradeGrid(photo)
	if err != nil {
		t.Fatalf("UpgradeGrid above maxInMemorySource err = %v", err)
	}
	if w, h := size(res.Data); w != 320 || h != GridMaxPixels {
		t.Fatalf("thumb above maxInMemorySource = %dx%d, want 320x512", w, h)
	}
}

func TestGridThumbOfUndecodableFileFails(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ImageIO thumbnailer runs on darwin")
	}
	dir := t.TempDir()
	junk := filepath.Join(dir, "junk.png")
	if err := os.WriteFile(junk, bytes.Repeat([]byte("not an image "), 40<<10), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(filepath.Join(dir, "cache"), DefaultMaxBytes)
	if _, err := c.UpgradeGrid(junk); err == nil {
		t.Fatal("UpgradeGrid of an undecodable file returned a thumbnail")
	}
	if _, ok := c.ReadCached(junk, TierGrid); ok {
		t.Fatal("an undecodable file left a thumbnail in the disk cache")
	}
}
