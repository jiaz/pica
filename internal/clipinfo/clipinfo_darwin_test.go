//go:build darwin

package clipinfo

import (
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestReadsClipsWithAVFoundation reads the clips ./scripts/gen-clips.sh
// writes (PICA_CLIPS): each one's length and picture size, no picture for
// sound alone, nothing from a file that isn't a clip; and, made with
// ffmpeg here, a phone's clip turned a quarter turn with its creation date.
func TestReadsClipsWithAVFoundation(t *testing.T) {
	dir := os.Getenv("PICA_CLIPS")
	if dir == "" {
		t.Skip("set PICA_CLIPS to a folder ./scripts/gen-clips.sh wrote")
	}
	for name, want := range map[string]Info{
		"IMG_0002.mp4": {Length: 8 * time.Second, Width: 1920, Height: 1080},
		"IMG_0004.MOV": {Length: 10 * time.Second, Width: 3840, Height: 2160},
		"IMG_0010.m4v": {Length: 4 * time.Second, Width: 1280, Height: 720},
		"IMG_0011.MTS": {Length: 3 * time.Second, Width: 1920, Height: 1080},
		"IMG_0008.mp4": {Length: 3 * time.Second},
	} {
		got, err := Read(filepath.Join(dir, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if d := got.Length - want.Length; d < -100*time.Millisecond || d > 100*time.Millisecond {
			t.Errorf("%s: %v long, want %v", name, got.Length, want.Length)
		}
		if got.Width != want.Width || got.Height != want.Height {
			t.Errorf("%s: %d × %d, want %d × %d", name, got.Width, got.Height, want.Width, want.Height)
		}
		if !got.Recorded.IsZero() {
			t.Errorf("%s: recorded %v, want none: it carries no creation date", name, got.Recorded)
		}
	}
	if got, err := Read(filepath.Join(dir, "IMG_0006.mp4")); !errors.Is(err, ErrUnreadable) {
		t.Errorf("a text file named .mp4: %+v, %v; want ErrUnreadable", got, err)
	}

	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg to make a phone's clip")
	}
	plain := filepath.Join(t.TempDir(), "plain.mov")
	phone := filepath.Join(t.TempDir(), "IMG_1234.MOV")
	for _, args := range [][]string{
		{"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=30", "-t", "2", "-c:v", "libx264", "-pix_fmt", "yuv420p", plain},
		{"-display_rotation:v:0", "90", "-i", plain, "-c", "copy", phone},
	} {
		if out, err := exec.Command(ffmpeg, append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg: %v: %s", err, out)
		}
	}
	withCreationDate(t, phone, "2026-12-05T10:31:22-0800")
	got, err := Read(phone)
	if err != nil {
		t.Fatal(err)
	}
	if got.Width != 360 || got.Height != 640 {
		t.Errorf("a clip turned a quarter turn: %d × %d, want 360 × 640", got.Width, got.Height)
	}
	want := time.Date(2026, 12, 5, 10, 31, 22, 0, time.FixedZone("", -8*3600))
	if _, off := got.Recorded.Zone(); !got.Recorded.Equal(want) || off != -8*3600 {
		t.Errorf("recorded %v, want %v in its own zone", got.Recorded, want)
	}
}

// withCreationDate gives the QuickTime file at path the creation date an
// iPhone writes: a meta box at the end of moov (hdlr mdta, keys, ilst).
// ffmpeg writes moov last, after the media, so no offset moves.
func withCreationDate(t *testing.T, path, date string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	box := func(kind string, parts ...[]byte) []byte {
		n := 8
		for _, p := range parts {
			n += len(p)
		}
		out := binary.BigEndian.AppendUint32(nil, uint32(n))
		out = append(out, kind...)
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	u32 := func(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
	key := "com.apple.quicktime.creationdate"
	meta := box("meta",
		box("hdlr", u32(0), u32(0), []byte("mdta"), make([]byte, 12), []byte{0}),
		box("keys", u32(0), u32(1), u32(uint32(8+len(key))), []byte("mdta"), []byte(key)),
		box("ilst", box("\x00\x00\x00\x01", box("data", u32(1), u32(0), []byte(date)))),
	)
	// The top-level boxes, to the last, which must be moov.
	at := 0
	for {
		size := int(binary.BigEndian.Uint32(b[at:]))
		if at+size == len(b) {
			if string(b[at+4:at+8]) != "moov" {
				t.Fatalf("%s ends with %q, not moov", path, b[at+4:at+8])
			}
			binary.BigEndian.PutUint32(b[at:], uint32(size+len(meta)))
			break
		}
		if size < 8 || at+size > len(b) {
			t.Fatalf("%s: a box of %d bytes at %d", path, size, at)
		}
		at += size
	}
	if err := os.WriteFile(path, append(b, meta...), 0o644); err != nil {
		t.Fatal(err)
	}
}
