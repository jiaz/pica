package thumbcache

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testJPEG is a w by h JPEG.
func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 0x80, 0xff})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestClipLengthRidesInTheThumbnail(t *testing.T) {
	pic := testJPEG(t, 64, 36)
	if got := ClipLength(pic); got != 0 {
		t.Fatalf("a plain JPEG's length = %v", got)
	}
	with := withClipLength(pic, 8*time.Second+250*time.Millisecond)
	if got := ClipLength(with); got != 8*time.Second+250*time.Millisecond {
		t.Fatalf("length = %v, want 8.25s", got)
	}
	if _, err := jpeg.Decode(bytes.NewReader(with)); err != nil {
		t.Fatalf("the thumbnail with its length is no JPEG: %v", err)
	}
	if got := withClipLength(pic, 0); !bytes.Equal(got, pic) {
		t.Fatal("a clip with no length changed its thumbnail")
	}
	if got := withClipLength([]byte("not a jpeg"), time.Second); string(got) != "not a jpeg" {
		t.Fatalf("a non-JPEG became %q", got)
	}
	// A comment of another kind, or a cut-off one, is no length.
	other := append([]byte{0xFF, 0xD8, 0xFF, 0xFE, 0, 7, 'h', 'e', 'l', 'l', 'o'}, pic[2:]...)
	if got := ClipLength(other); got != 0 {
		t.Fatalf("another comment's length = %v", got)
	}
	if got := ClipLength(with[:10]); got != 0 {
		t.Fatalf("a cut-off thumbnail's length = %v", got)
	}
}

func TestAClipWithNoFrameIsReadAgainNotCached(t *testing.T) {
	dir := t.TempDir()
	c := New(filepath.Join(dir, "cache"), 1<<20)
	clip := filepath.Join(dir, "a.mp4")
	if err := os.WriteFile(clip, []byte("no frames"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := c.Clip(clip, false)
	if !errors.Is(err, ErrNoFrame) || got.Frame != nil || got.Size != 9 {
		t.Fatalf("Clip = %+v, %v; want no frame, its size 9", got, err)
	}
	if _, err := c.Clip(clip, true); !errors.Is(err, ErrNotCached) {
		t.Fatalf("from disk alone: %v, want ErrNotCached", err)
	}
	if st := c.Stats(); st.Files != 0 {
		t.Fatalf("cached %d files for a clip with no frame", st.Files)
	}
	// Get and GetFast say the same, rather than offer the clip as a picture.
	if _, err := c.GetFast(clip, TierGrid); !errors.Is(err, ErrNoFrame) {
		t.Fatalf("GetFast = %v, want ErrNoFrame", err)
	}
}

func TestASavedClipThumbnailIsServedWithItsLength(t *testing.T) {
	dir := t.TempDir()
	c := New(filepath.Join(dir, "cache"), 1<<20)
	clip := filepath.Join(dir, "C0001.MP4")
	if err := os.WriteFile(clip, bytes.Repeat([]byte("v"), 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	if !c.SaveClip(clip, testJPEG(t, 640, 360), 8*time.Second) {
		t.Fatal("SaveClip stored nothing")
	}
	got, err := c.Clip(clip, true)
	if err != nil || len(got.Frame) == 0 || got.Length != 8*time.Second || got.Size != 4096 {
		t.Fatalf("Clip = %d bytes, %v, %d, %v; want a frame, 8s, 4096", len(got.Frame), got.Length, got.Size, err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(got.Frame))
	if err != nil || max(cfg.Width, cfg.Height) > GridMaxPixels {
		t.Fatalf("frame is %dx%d (%v), want a JPEG of at most %d px", cfg.Width, cfg.Height, err, GridMaxPixels)
	}
	if res, err := c.Get(clip, TierStrip); err != nil || !bytes.Equal(res.Data, got.Frame) {
		t.Fatalf("the filmstrip's thumbnail is not the grid's: %v", err)
	}
	if c.SaveClip(clip, testJPEG(t, 32, 18), time.Second) {
		t.Fatal("SaveClip replaced a clip's thumbnail")
	}

	// A copy carries the frame and its length.
	cp := filepath.Join(dir, "copy", "C0001.MP4")
	if err := os.MkdirAll(filepath.Dir(cp), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cp, bytes.Repeat([]byte("v"), 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	if !c.Carry(clip, cp) {
		t.Fatal("Carry carried nothing")
	}
	if got, err := c.Clip(cp, true); err != nil || got.Length != 8*time.Second {
		t.Fatalf("the copy's thumbnail: %v, %v; want 8s", got.Length, err)
	}

	// A picture ImageIO can't read is no thumbnail.
	other := filepath.Join(dir, "C0002.MP4")
	if err := os.WriteFile(other, []byte("v"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c.SaveClip(other, []byte("not a picture"), time.Second) {
		t.Fatal("SaveClip stored a thumbnail that is no picture")
	}
}
