//go:build darwin

package thumbcache

import (
	"bytes"
	"errors"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestClipFramesFromAVFoundation reads the clips ./scripts/gen-clips.sh
// writes, in the folder PICA_CLIPS names: each one macOS plays gives its
// first frame, upright and at most 512 px, and its length; each one it
// can't gives no frame and stores nothing.
func TestClipFramesFromAVFoundation(t *testing.T) {
	dir := os.Getenv("PICA_CLIPS")
	if dir == "" {
		t.Skip("set PICA_CLIPS to a folder ./scripts/gen-clips.sh wrote")
	}
	c := New(t.TempDir(), 64<<20)
	for _, tc := range []struct {
		name          string
		length        time.Duration
		width, height int
	}{
		{"IMG_0002.mp4", 8 * time.Second, 512, 288},
		{"IMG_0004.MOV", 10 * time.Second, 512, 288},
		{"IMG_0010.m4v", 4 * time.Second, 512, 288},
		{"IMG_0011.MTS", 3 * time.Second, 512, 288},
	} {
		start := time.Now()
		got, err := c.Clip(filepath.Join(dir, tc.name), false)
		took := time.Since(start)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(got.Frame))
		if err != nil || cfg.Width != tc.width || cfg.Height != tc.height {
			t.Errorf("%s: frame %dx%d (%v), want %dx%d", tc.name, cfg.Width, cfg.Height, err, tc.width, tc.height)
		}
		if d := got.Length - tc.length; d < -50*time.Millisecond || d > 50*time.Millisecond {
			t.Errorf("%s: length %v, want %v", tc.name, got.Length, tc.length)
		}
		if again, err := c.Clip(filepath.Join(dir, tc.name), true); err != nil || again.Length != got.Length {
			t.Errorf("%s: from the cache %v, %v", tc.name, again.Length, err)
		}
		t.Logf("%s: %d bytes, %v, in %v", tc.name, len(got.Frame), got.Length, took)
	}
	for _, name := range []string{"IMG_0006.mp4", "IMG_0007.mov", "IMG_0008.mp4", "IMG_0012.avi"} {
		if got, err := c.Clip(filepath.Join(dir, name), false); !errors.Is(err, ErrNoFrame) || got.Frame != nil {
			t.Errorf("%s: %d bytes, %v; want no frame", name, len(got.Frame), err)
		}
	}
	if st := c.Stats(); st.Files != 4 {
		t.Errorf("cached %d thumbnails, want the 4 with frames", st.Files)
	}
}
