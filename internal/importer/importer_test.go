package importer

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jiaz/pica/internal/rawengine/rawenginetest"
)

// TestMain gives the tests that read a photo's EXIF date libpica_raw.
func TestMain(m *testing.M) { rawenginetest.Main(m) }

func writeTestFile(t *testing.T, path string, data []byte, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if !mtime.IsZero() {
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
}

// exifJPEG builds a minimal 4x4 JPEG carrying EXIF DateTimeOriginal and an
// optional OffsetTimeOriginal (omit when offset == "").
func exifJPEG(t *testing.T, dateTimeOrig, offset string) []byte {
	t.Helper()
	type tagEntry struct {
		tag, typ uint16
		count    uint32
		data     []byte
	}
	le := binary.LittleEndian
	ascii := func(tag uint16, s string) tagEntry {
		b := append([]byte(s), 0)
		return tagEntry{tag, 2, uint32(len(b)), b}
	}
	long := func(tag uint16, v uint32) tagEntry {
		return tagEntry{tag, 4, 1, le.AppendUint32(nil, v)}
	}
	buildIFD := func(out []byte, entries []tagEntry) []byte {
		at := uint32(len(out))
		dataOff := at + 2 + uint32(len(entries))*12 + 4
		var tail []byte
		out = le.AppendUint16(out, uint16(len(entries)))
		for _, e := range entries {
			out = le.AppendUint16(out, e.tag)
			out = le.AppendUint16(out, e.typ)
			out = le.AppendUint32(out, e.count)
			if len(e.data) <= 4 {
				out = append(out, append(bytes.Clone(e.data), make([]byte, 4-len(e.data))...)...)
				continue
			}
			out = le.AppendUint32(out, dataOff+uint32(len(tail)))
			tail = append(tail, e.data...)
			if len(tail)%2 == 1 {
				tail = append(tail, 0)
			}
		}
		out = le.AppendUint32(out, 0)
		return append(out, tail...)
	}

	exifEntries := []tagEntry{ascii(0x9003, dateTimeOrig)}
	if offset != "" {
		exifEntries = append(exifEntries, ascii(0x9011, offset))
	}
	head := []byte("II*\x00\x08\x00\x00\x00")
	exifAt := uint32(len(buildIFD(bytes.Clone(head), []tagEntry{long(0x8769, 0)})))
	tiff := buildIFD(buildIFD(bytes.Clone(head), []tagEntry{long(0x8769, exifAt)}), exifEntries)

	var enc bytes.Buffer
	if err := jpeg.Encode(&enc, image.NewGray(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	raw := enc.Bytes()
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	var out bytes.Buffer
	out.Write(raw[:2]) // SOI
	out.Write([]byte{0xff, 0xe1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(app1)+2))
	out.Write(app1)
	out.Write(raw[2:])
	return out.Bytes()
}

func makeBox(typ string, payload []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(8+len(payload)))
	b.WriteString(typ)
	b.Write(payload)
	return b.Bytes()
}

func makeBox64(typ string, payload []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(1))
	b.WriteString(typ)
	_ = binary.Write(&b, binary.BigEndian, uint64(16+len(payload)))
	b.Write(payload)
	return b.Bytes()
}

func makeBoxToEOF(typ string, payload []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(0))
	b.WriteString(typ)
	b.Write(payload)
	return b.Bytes()
}

func makeMVHDv0(timescale, duration uint32) []byte {
	p := make([]byte, 20)
	p[0] = 0 // version 0
	binary.BigEndian.PutUint32(p[12:16], timescale)
	binary.BigEndian.PutUint32(p[16:20], duration)
	return makeBox("mvhd", p)
}

func makeMVHDv1(timescale uint32, duration uint64) []byte {
	p := make([]byte, 32)
	p[0] = 1 // version 1
	binary.BigEndian.PutUint32(p[20:24], timescale)
	binary.BigEndian.PutUint64(p[24:32], duration)
	return makeBox("mvhd", p)
}

func TestReadMP4Duration(t *testing.T) {
	ftyp := makeBox("ftyp", []byte("isom\x00\x00\x02\x00"))
	mdat := makeBox("mdat", make([]byte, 512))

	cases := []struct {
		name string
		data []byte
		want time.Duration
	}{
		{
			name: "v0_moov_first",
			data: bytes.Join([][]byte{ftyp, makeBox("moov", makeMVHDv0(1000, 42500)), mdat}, nil),
			want: 42500 * time.Millisecond,
		},
		{
			name: "v0_moov_after_mdat",
			data: bytes.Join([][]byte{ftyp, mdat, makeBox("moov", append(makeBox("udta", []byte("hi")), makeMVHDv0(30000, 90000)...))}, nil),
			want: 3 * time.Second,
		},
		{
			name: "v1_64bit_boxes",
			data: bytes.Join([][]byte{ftyp, makeBox64("mdat", make([]byte, 64)), makeBox64("moov", makeMVHDv1(600, 600*7200+300))}, nil),
			want: 2*time.Hour + 500*time.Millisecond,
		},
		{
			name: "moov_size_zero_to_eof",
			data: bytes.Join([][]byte{ftyp, mdat, makeBoxToEOF("moov", makeMVHDv0(24000, 120000))}, nil),
			want: 5 * time.Second,
		},
		{
			name: "indeterminate_v0",
			data: bytes.Join([][]byte{ftyp, makeBox("moov", makeMVHDv0(1000, math.MaxUint32))}, nil),
			want: 0,
		},
		{
			name: "indeterminate_v1",
			data: bytes.Join([][]byte{ftyp, makeBox("moov", makeMVHDv1(1000, math.MaxUint64))}, nil),
			want: 0,
		},
		{
			name: "zero_timescale",
			data: bytes.Join([][]byte{ftyp, makeBox("moov", makeMVHDv0(0, 5000))}, nil),
			want: 0,
		},
		{
			name: "no_moov",
			data: bytes.Join([][]byte{ftyp, mdat}, nil),
			want: 0,
		},
		{
			name: "truncated_mvhd",
			data: bytes.Join([][]byte{ftyp, makeBox("moov", makeBox("mvhd", make([]byte, 12)))}, nil),
			want: 0,
		},
		{
			name: "corrupt_box_size",
			data: []byte{0, 0, 0, 4, 'm', 'o', 'o', 'v', 0, 0, 0, 0, 0, 0, 0, 0},
			want: 0,
		},
		{
			name: "not_mp4",
			data: []byte("plain text file content"),
			want: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := bytes.NewReader(tc.data)
			got := readMP4Duration(r, int64(len(tc.data)))
			if got != tc.want {
				t.Fatalf("readMP4Duration = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFingerprintSpans(t *testing.T) {
	// Small file (< 128 KiB): changing a byte in the middle changes the fingerprint.
	smallA := bytes.Repeat([]byte{'a'}, 80<<10)
	smallB := bytes.Clone(smallA)
	smallB[40<<10] = 'b'
	fpSmallA, err := fingerprintReader(bytes.NewReader(smallA), int64(len(smallA)), nil)
	if err != nil {
		t.Fatal(err)
	}
	fpSmallB, err := fingerprintReader(bytes.NewReader(smallB), int64(len(smallB)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if fpSmallA == fpSmallB {
		t.Fatal("small files differing in the middle had the same fingerprint")
	}

	// Large file (> 128 KiB): first 64 KiB, last 64 KiB, and size define it.
	bigA := bytes.Repeat([]byte{'x'}, 200<<10)
	bigMid := bytes.Clone(bigA)
	bigMid[100<<10] = 'y'
	bigHead := bytes.Clone(bigA)
	bigHead[0] = 'z'
	bigTail := bytes.Clone(bigA)
	bigTail[len(bigTail)-1] = 'w'
	bigLonger := append(bytes.Clone(bigA), 'x')

	fpA, _ := fingerprintReader(bytes.NewReader(bigA), int64(len(bigA)), nil)
	fpMid, _ := fingerprintReader(bytes.NewReader(bigMid), int64(len(bigMid)), nil)
	fpHead, _ := fingerprintReader(bytes.NewReader(bigHead), int64(len(bigHead)), nil)
	fpTail, _ := fingerprintReader(bytes.NewReader(bigTail), int64(len(bigTail)), nil)
	fpLonger, _ := fingerprintReader(bytes.NewReader(bigLonger), int64(len(bigLonger)), nil)

	if fpA != fpMid {
		t.Fatal("expected bytes outside first/last 64 KiB not to affect fingerprint")
	}
	if fpA == fpHead || fpA == fpTail || fpA == fpLonger {
		t.Fatal("expected head, tail, and size changes to change fingerprint")
	}

	// Empty file succeeds and round-trips through hex string.
	fpEmpty, err := fingerprintReader(bytes.NewReader(nil), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseFingerprint(fpEmpty.String())
	if err != nil || parsed != fpEmpty {
		t.Fatalf("ParseFingerprint round-trip = %v, %v; want %v", parsed, err, fpEmpty)
	}
}

func TestScanGroupingSidecarsSkippedAndSubfolders(t *testing.T) {
	rawenginetest.Require(t)
	if runtime.GOOS != "darwin" {
		t.Skip("RAW extensions are enabled on darwin")
	}
	card := filepath.Join(t.TempDir(), "UNTITLED")
	t1 := time.Date(2026, 12, 5, 10, 0, 0, 0, time.Local)
	t2 := time.Date(2026, 12, 5, 11, 0, 0, 0, time.Local)
	t3 := time.Date(2026, 12, 6, 9, 0, 0, 0, time.Local)
	t4 := time.Date(2026, 12, 6, 9, 30, 0, 0, time.Local)

	// Root-level photo so Subfolders=false returns something.
	writeTestFile(t, filepath.Join(card, "ROOT_0001.JPG"), exifJPEG(t, "2026:12:05 08:00:00", ""), t1)
	// Dot files and dot directories are skipped.
	writeTestFile(t, filepath.Join(card, "._ROOT_0001.JPG"), []byte("appledouble"), t1)
	writeTestFile(t, filepath.Join(card, ".Spotlight-V100", "hidden.jpg"), []byte("hidden"), t1)

	// Paired RAW + JPEG with XMP sidecar.
	dcim := filepath.Join(card, "DCIM", "100MSDCF")
	writeTestFile(t, filepath.Join(dcim, "DSC00001.ARW"), []byte("raw-bytes-1"), t1)
	writeTestFile(t, filepath.Join(dcim, "DSC00001.JPG"), exifJPEG(t, "2026:12:05 10:15:00", ""), t1)
	writeTestFile(t, filepath.Join(dcim, "DSC00001.XMP"), []byte("<xmp/>"), t1)
	// Single PNG with same stem as pair does NOT fold into RAW+JPEG pair.
	writeTestFile(t, filepath.Join(dcim, "DSC00001.PNG"), []byte("png-bytes"), t2)
	// Orphan sidecars must never become items.
	writeTestFile(t, filepath.Join(dcim, "ORPHAN.XMP"), []byte("<xmp/>"), t1)
	writeTestFile(t, filepath.Join(dcim, "ORPHAN.THM"), []byte("thm"), t1)
	writeTestFile(t, filepath.Join(dcim, "ORPHAN.WAV"), []byte("wav"), t1)
	writeTestFile(t, filepath.Join(dcim, "ORPHANM01.XML"), []byte("<xml/>"), t1)
	// Unsupported file ignored.
	writeTestFile(t, filepath.Join(dcim, "README.TXT"), []byte("ignore"), t1)

	// Sony M4ROOT clip with M01.XML, WAV, XMP, and THMBNL/C0001T01.JPG.
	m4root := filepath.Join(card, "PRIVATE", "M4ROOT")
	clipBytes := append(makeBox("ftyp", []byte("mp42\x00\x00\x00\x00")), makeBox("moov", makeMVHDv0(1000, 42000))...)
	writeTestFile(t, filepath.Join(m4root, "CLIP", "C0001.MP4"), clipBytes, t3)
	writeTestFile(t, filepath.Join(m4root, "CLIP", "C0001M01.XML"), []byte("<sony/>"), t3)
	writeTestFile(t, filepath.Join(m4root, "CLIP", "C0001.WAV"), []byte("voice"), t3)
	writeTestFile(t, filepath.Join(m4root, "CLIP", "C0001.XMP"), []byte("<xmp/>"), t3)
	// THMBNL and SUB under M4ROOT must be skipped as scan folders, while THMBNL
	// supplies C0001's ThumbPath.
	sonyThumb := filepath.Join(m4root, "THMBNL", "C0001T01.JPG")
	writeTestFile(t, sonyThumb, []byte("thumb-jpg"), t3)
	writeTestFile(t, filepath.Join(m4root, "SUB", "C0001S01.MP4"), clipBytes, t3)

	// Non-Sony clip with same-dir .THM thumbnail sidecar.
	writeTestFile(t, filepath.Join(dcim, "MVI_0002.MOV"), clipBytes, t4)
	thmPath := filepath.Join(dcim, "MVI_0002.THM")
	writeTestFile(t, thmPath, []byte("thm-jpeg"), t4)

	// Subfolders off: only ROOT_0001.JPG.
	flat, err := Scan(context.Background(), card, ScanOptions{Subfolders: false}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(flat) != 1 || flat[0].Name != "ROOT_0001.JPG" {
		t.Fatalf("flat scan = %+v, want only ROOT_0001.JPG", flat)
	}

	// Subfolders on: 5 items in chronological order.
	var lastProg ScanProgress
	var progCalls int
	items, err := Scan(context.Background(), card, DefaultScanOptions(), func(p ScanProgress) {
		if p.Done < lastProg.Done {
			t.Errorf("progress went backwards: %d -> %d", lastProg.Done, p.Done)
		}
		lastProg = p
		progCalls++
	})
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"ROOT_0001.JPG", "DSC00001.ARW", "DSC00001.PNG", "C0001.MP4", "MVI_0002.MOV"}
	if len(items) != len(wantNames) {
		var got []string
		for _, it := range items {
			got = append(got, it.Name)
		}
		t.Fatalf("got items %v, want %v", got, wantNames)
	}
	for i, want := range wantNames {
		if items[i].Name != want {
			t.Errorf("items[%d].Name = %q, want %q", i, items[i].Name, want)
		}
	}

	// Total files: 1 (ROOT) + 3 (ARW+JPG+XMP) + 1 (PNG) + 4 (MP4+XML+WAV+XMP) + 2 (MOV+THM) = 11.
	if lastProg.Total != 11 || lastProg.Done != 11 || progCalls != 12 {
		t.Fatalf("progress = %+v (%d calls), want 11/11 (12 calls)", lastProg, progCalls)
	}

	pair := items[1]
	if !pair.IsPair() || pair.Kind != KindPhoto {
		t.Fatalf("expected DSC00001 to be a photo pair, got %+v", pair)
	}
	if len(pair.Files) != 3 || pair.Files[0].Role != RoleRAW || pair.Files[1].Role != RoleProcessed || pair.Files[2].Role != RoleSidecar {
		t.Fatalf("unexpected pair files: %+v", pair.Files)
	}
	// Pair got EXIF DateTimeOriginal from its JPG companion when ARW had none.
	if pair.Day != (Day{2026, 12, 5}) || pair.Taken.Hour() != 10 || pair.Taken.Minute() != 15 {
		t.Fatalf("pair Taken/Day = %v / %v, want 2026-12-05 10:15", pair.Taken, pair.Day)
	}

	sonyClip := items[3]
	if sonyClip.Kind != KindVideo || sonyClip.Duration != 42*time.Second || sonyClip.ThumbPath != sonyThumb {
		t.Fatalf("sonyClip = kind=%v dur=%v thumb=%q, want video 42s %q", sonyClip.Kind, sonyClip.Duration, sonyClip.ThumbPath, sonyThumb)
	}
	if len(sonyClip.Files) != 4 {
		t.Fatalf("sonyClip has %d files, want 4: %+v", len(sonyClip.Files), sonyClip.Files)
	}

	canonClip := items[4]
	if canonClip.ThumbPath != thmPath || len(canonClip.Files) != 2 {
		t.Fatalf("canonClip = thumb=%q files=%d, want %q and 2", canonClip.ThumbPath, len(canonClip.Files), thmPath)
	}
}

func TestScanDaysAroundMidnightNoTimezoneShift(t *testing.T) {
	rawenginetest.Require(t)
	dir := t.TempDir()
	// Shot at 00:15 in Tokyo (+09:00): in UTC and US Pacific this instant is the
	// previous calendar day (Dec 5), so the day MUST stay 2026-12-06.
	writeTestFile(t, filepath.Join(dir, "DSC00001.JPG"), exifJPEG(t, "2026:12:06 00:15:00", "+09:00"), time.Now())
	// Shot at 23:50 in Honolulu (-10:00): in UTC this instant is Dec 7, so the
	// day MUST stay 2026-12-06.
	writeTestFile(t, filepath.Join(dir, "DSC00002.JPG"), exifJPEG(t, "2026:12:06 23:50:00", "-10:00"), time.Now())
	// Shot at 23:59 with no OffsetTimeOriginal: must stay 2026-12-05.
	writeTestFile(t, filepath.Join(dir, "DSC00003.JPG"), exifJPEG(t, "2026:12:05 23:59:59", ""), time.Now())
	// Plain JPEG with no EXIF: falls back to local modification time.
	var plain bytes.Buffer
	if err := jpeg.Encode(&plain, image.NewGray(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	localMTime := time.Date(2026, 12, 7, 0, 5, 0, 0, time.Local)
	writeTestFile(t, filepath.Join(dir, "DSC00004.JPG"), plain.Bytes(), localMTime)

	items, err := Scan(context.Background(), dir, ScanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		name string
		day  Day
	}{
		{"DSC00003.JPG", Day{2026, 12, 5}},
		{"DSC00001.JPG", Day{2026, 12, 6}},
		{"DSC00002.JPG", Day{2026, 12, 6}},
		{"DSC00004.JPG", Day{2026, 12, 7}},
	}
	if len(items) != len(want) {
		t.Fatalf("got %d items, want %d", len(items), len(want))
	}
	for i, w := range want {
		if items[i].Name != w.name || items[i].Day != w.day {
			t.Errorf("items[%d] = (%s, %s), want (%s, %s)", i, items[i].Name, items[i].Day, w.name, w.day)
		}
	}
}

func TestScanStableOrderByTimeThenNaturalName(t *testing.T) {
	rawenginetest.Require(t)
	dir := t.TempDir()
	same := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	for _, name := range []string{"IMG_10.JPG", "IMG_2.JPG", "IMG_1.JPG"} {
		writeTestFile(t, filepath.Join(dir, name), exifJPEG(t, "2026:12:06 12:00:00", ""), same)
	}
	items, err := Scan(context.Background(), dir, ScanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{items[0].Name, items[1].Name, items[2].Name}
	want := []string{"IMG_1.JPG", "IMG_2.JPG", "IMG_10.JPG"}
	if !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestHistoryTornLineAndConcurrency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "history.log")
	h, err := LoadHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	if h.Len() != 0 {
		t.Fatalf("empty history len = %d", h.Len())
	}

	fp1, _ := fingerprintReader(bytes.NewReader([]byte("one")), 3, nil)
	fp2, _ := fingerprintReader(bytes.NewReader([]byte("two")), 3, nil)
	fp3, _ := fingerprintReader(bytes.NewReader([]byte("three")), 5, nil)

	if err := h.Add(fp1); err != nil {
		t.Fatal(err)
	}
	// Duplicate add is a no-op.
	if err := h.Add(fp1); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash leaving a torn last line without trailing newline.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(fp2.String()[:23])
	_ = f.Close()

	reloaded, err := LoadHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Has(fp1) || reloaded.Has(fp2) || reloaded.Len() != 1 {
		t.Fatalf("reloaded = has1:%v has2:%v len:%d, want true false 1", reloaded.Has(fp1), reloaded.Has(fp2), reloaded.Len())
	}

	// Appending after a torn line must stay readable on the next load.
	if err := reloaded.Add(fp3); err != nil {
		t.Fatal(err)
	}
	reloaded2, err := LoadHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded2.Has(fp1) || !reloaded2.Has(fp3) || reloaded2.Has(fp2) || reloaded2.Len() != 2 {
		t.Fatalf("after append: has1:%v has2:%v has3:%v len:%d", reloaded2.Has(fp1), reloaded2.Has(fp2), reloaded2.Has(fp3), reloaded2.Len())
	}

	// Also verify a full-length 64-hex line without '\n' is treated as torn.
	tornFull := filepath.Join(t.TempDir(), "torn-full.log")
	if err := os.WriteFile(tornFull, []byte(fp1.String()+"\n"+fp2.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	hTorn, err := LoadHistory(tornFull)
	if err != nil {
		t.Fatal(err)
	}
	if !hTorn.Has(fp1) || hTorn.Has(fp2) {
		t.Fatalf("torn 64-char line without newline was not ignored")
	}

	// Concurrent reads and writes must be race-free.
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 10 {
				data := fmt.Appendf(nil, "g%d-i%d", g, i)
				fp, _ := fingerprintReader(bytes.NewReader(data), int64(len(data)), nil)
				_ = reloaded2.Add(fp)
				if !reloaded2.Has(fp) {
					t.Errorf("missing just-added fingerprint %s", fp)
				}
			}
		})
	}
	wg.Wait()
	if reloaded2.Len() != 82 {
		t.Fatalf("concurrent len = %d, want 82", reloaded2.Len())
	}
}

func TestPlanLayoutsHistoryAlreadyThereAndCollisions(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("RAW extensions are enabled on darwin")
	}
	src := t.TempDir()
	photosDest := filepath.Join(t.TempDir(), "Photos")
	videosDest := filepath.Join(t.TempDir(), "Videos")
	dayTime := time.Date(2026, 12, 6, 14, 0, 0, 0, time.Local)

	// Item 0: pair where ARW already exists with DIFFERENT size (must NOT be opened).
	writeTestFile(t, filepath.Join(src, "DCIM", "100MSDCF", "DSC00001.ARW"), []byte("new-raw-content-1234"), dayTime)
	writeTestFile(t, filepath.Join(src, "DCIM", "100MSDCF", "DSC00001.JPG"), []byte("new-jpg-content"), dayTime)
	writeTestFile(t, filepath.Join(src, "DCIM", "100MSDCF", "DSC00001.XMP"), []byte("<xmp/>"), dayTime)

	// Item 1: photo with same content as existing destination file (AlreadyThere).
	sameBytes := []byte("identical-photo-data")
	writeTestFile(t, filepath.Join(src, "DCIM", "100MSDCF", "DSC00002.JPG"), sameBytes, dayTime)

	// Item 2: photo in history (AlreadyImported; destination must not be opened).
	histBytes := []byte("already-in-history")
	writeTestFile(t, filepath.Join(src, "DCIM", "100MSDCF", "DSC00003.JPG"), histBytes, dayTime)

	// Item 3: photo with SAME size as existing target, DIFFERENT content -> -2.
	writeTestFile(t, filepath.Join(src, "DCIM", "100MSDCF", "DSC00004.JPG"), []byte("aaaa-same-len"), dayTime)

	// Item 4: duplicate filename in a second subfolder -> intra-plan collision -> -2.
	writeTestFile(t, filepath.Join(src, "DCIM", "100MSDCF", "DSC00005.JPG"), []byte("first-five"), dayTime)
	writeTestFile(t, filepath.Join(src, "DCIM", "101MSDCF", "DSC00005.JPG"), []byte("second-five"), dayTime)

	// Item 5: video clip routed to separate videos destination.
	writeTestFile(t, filepath.Join(src, "PRIVATE", "M4ROOT", "CLIP", "C0001.MP4"), []byte("clip-bytes"), dayTime)

	// Seed destination under year/date layout.
	destDay := filepath.Join(photosDest, "2026", "2026-12-06")
	diffSizePath := filepath.Join(destDay, "DSC00001.ARW")
	writeTestFile(t, diffSizePath, []byte("short"), dayTime)
	// Also occupy -2.JPG so the whole DSC00001 item must advance together to -3!
	writeTestFile(t, filepath.Join(destDay, "DSC00001-2.JPG"), []byte("taken"), dayTime)
	samePath := filepath.Join(destDay, "DSC00002.JPG")
	writeTestFile(t, samePath, sameBytes, dayTime)
	histDestPath := filepath.Join(destDay, "DSC00003.JPG")
	writeTestFile(t, histDestPath, histBytes, dayTime)
	sameLenDiffPath := filepath.Join(destDay, "DSC00004.JPG")
	writeTestFile(t, sameLenDiffPath, []byte("bbbb-same-len"), dayTime)

	items, err := Scan(context.Background(), src, DefaultScanOptions(), nil)
	if err != nil {
		t.Fatal(err)
	}

	hist, _ := LoadHistory("")
	fpHist, _ := FileFingerprint(filepath.Join(src, "DCIM", "100MSDCF", "DSC00003.JPG"))
	_ = hist.Add(fpHist)

	var opened []string
	var openMu sync.Mutex
	spy := &faultFS{
		onOpen: func(name string) {
			openMu.Lock()
			opened = append(opened, name)
			openMu.Unlock()
		},
	}

	dest := Destinations{Photos: photosDest, Videos: videosDest}
	planned, err := planWithFS(context.Background(), items, dest, Layout{Kind: LayoutYearDate}, hist, spy)
	if err != nil {
		t.Fatal(err)
	}

	// Only same-size non-history targets (DSC00002 and DSC00004) may be opened.
	if slices.Contains(opened, diffSizePath) {
		t.Fatalf("Plan opened target with different size: %s", diffSizePath)
	}
	if slices.Contains(opened, histDestPath) {
		t.Fatalf("Plan opened target already in history: %s", histDestPath)
	}
	if !slices.Contains(opened, samePath) || !slices.Contains(opened, sameLenDiffPath) {
		t.Fatalf("expected same-size targets to be opened, got %v", opened)
	}

	byName := make(map[string][]PlannedItem)
	for _, pi := range planned {
		byName[pi.Item.Name] = append(byName[pi.Item.Name], pi)
	}

	// DSC00001 pair + XMP all share suffix -3.
	p1 := byName["DSC00001.ARW"][0]
	wantP1 := []string{"DSC00001-3.ARW", "DSC00001-3.JPG", "DSC00001-3.XMP"}
	for i, w := range wantP1 {
		pf := p1.Files[i]
		if filepath.Base(pf.Target) != w || pf.Status != StatusNew || !pf.Renamed {
			t.Errorf("DSC00001[%d] = (%s, %v, renamed=%v), want (%s, new, true)", i, pf.Target, pf.Status, pf.Renamed, w)
		}
	}

	if got := byName["DSC00002.JPG"][0].Files[0].Status; got != StatusAlreadyThere {
		t.Errorf("DSC00002 status = %v, want already_there", got)
	}
	if got := byName["DSC00003.JPG"][0].Files[0]; got.Status != StatusAlreadyThere || got.Target != histDestPath {
		t.Errorf("DSC00003 = %v at %s, want already there at %s", got.Status, got.Target, histDestPath)
	}
	p4 := byName["DSC00004.JPG"][0].Files[0]
	if filepath.Base(p4.Target) != "DSC00004-2.JPG" || p4.Status != StatusNew || !p4.Renamed {
		t.Errorf("DSC00004 = (%s, %v, renamed=%v), want DSC00004-2.JPG new renamed", p4.Target, p4.Status, p4.Renamed)
	}
	p5 := byName["DSC00005.JPG"]
	if len(p5) != 2 || filepath.Base(p5[0].Files[0].Target) != "DSC00005.JPG" || filepath.Base(p5[1].Files[0].Target) != "DSC00005-2.JPG" {
		t.Errorf("intra-plan DSC00005 targets = %s, %s", p5[0].Files[0].Target, p5[1].Files[0].Target)
	}
	clipTarget := byName["C0001.MP4"][0].Files[0].Target
	if clipTarget != filepath.Join(videosDest, "2026", "2026-12-06", "C0001.MP4") {
		t.Errorf("video target = %s", clipTarget)
	}

	// Re-plan with LayoutDate and videos with photos (Videos == "").
	pDate, err := Plan(context.Background(), items, Destinations{Photos: photosDest}, Layout{Kind: LayoutDate}, hist)
	if err != nil {
		t.Fatal(err)
	}
	for _, pi := range pDate {
		if pi.Item.Name == "C0001.MP4" {
			want := filepath.Join(photosDest, "2026-12-06", "C0001.MP4")
			if pi.Files[0].Target != want {
				t.Errorf("LayoutDate video target = %s, want %s", pi.Files[0].Target, want)
			}
		}
	}

	// Re-plan with LayoutFolder.
	pFolder, err := Plan(context.Background(), items, dest, Layout{Kind: LayoutFolder, FolderName: "Kyoto Trip"}, hist)
	if err != nil {
		t.Fatal(err)
	}
	for _, pi := range pFolder {
		if pi.Item.Name == "DSC00002.JPG" {
			want := filepath.Join(photosDest, "Kyoto Trip", "DSC00002.JPG")
			if pi.Files[0].Target != want || pi.Files[0].Status != StatusNew {
				t.Errorf("LayoutFolder target = %s (%v), want %s (new)", pi.Files[0].Target, pi.Files[0].Status, want)
			}
		}
	}
}

func TestRunSuccessStalePartCleanupAndRenameRecheck(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local)
	mtime := time.Date(2026, 12, 6, 16, 45, 12, 0, time.Local)

	data1 := bytes.Repeat([]byte("photo-one-"), 5000)
	data2 := bytes.Repeat([]byte("photo-two-"), 3000)
	writeTestFile(t, filepath.Join(src, "DSC00001.JPG"), data1, mtime)
	writeTestFile(t, filepath.Join(src, "DSC00002.JPG"), data2, mtime)

	items, err := Scan(context.Background(), src, ScanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	histPath := filepath.Join(t.TempDir(), "history.log")
	hist, err := LoadHistory(histPath)
	if err != nil {
		t.Fatal(err)
	}
	planned, err := Plan(context.Background(), items, Destinations{Photos: dst}, Layout{Kind: LayoutDate}, hist)
	if err != nil {
		t.Fatal(err)
	}
	files := []PlannedFile{planned[0].Files[0], planned[1].Files[0]}

	if got, want := RequiredBytes(files), int64(len(data1)+len(data2)); got != want {
		t.Fatalf("RequiredBytes = %d, want %d", got, want)
	}
	free, err := FreeBytes(dst)
	if err != nil || free <= 0 {
		t.Fatalf("FreeBytes(%s) = %d, %v", dst, free, err)
	}
	if _, err := FreeBytes(filepath.Join(dst, "missing-volume")); err == nil {
		t.Fatal("expected FreeBytes on missing path to fail")
	}

	// Pre-populate stale (>1h) and fresh (<1h) .part files, plus a late-arriving
	// file taking DSC00002.JPG after Plan ran.
	targetDir := filepath.Dir(files[0].Target)
	stalePart := filepath.Join(targetDir, ".pica-import-old.part")
	freshPart := filepath.Join(targetDir, ".pica-import-fresh.part")
	writeTestFile(t, stalePart, []byte("stale"), now.Add(-2*time.Hour))
	writeTestFile(t, freshPart, []byte("fresh"), now.Add(-10*time.Minute))
	writeTestFile(t, files[1].Target, []byte("raced-file"), now)

	var finished []RunProgress
	var started int
	opts := DefaultRunOptions()
	opts.History = hist
	opts.SourceRoot = src
	opts.DestRoots = []string{dst}
	opts.Now = func() time.Time { return now }

	res, err := Run(context.Background(), files, opts, func(p RunProgress) {
		switch p.Event {
		case EventFileStarted:
			started++
		case EventFileFinished:
			finished = append(finished, p)
		}
	})
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if len(res.Copied) != 2 || len(res.Failed) != 0 || started != 2 || len(finished) != 2 {
		t.Fatalf("unexpected result: copied=%d failed=%d started=%d finished=%d", len(res.Copied), len(res.Failed), started, len(finished))
	}

	if _, err := os.Stat(stalePart); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale .part was not removed: %v", err)
	}
	if _, err := os.Stat(freshPart); err != nil {
		t.Fatalf("fresh .part should be kept: %v", err)
	}
	_ = os.Remove(freshPart)
	assertNoPartFiles(t, dst)

	// Verify content and mtime of DSC00001.JPG.
	got1, err := os.ReadFile(files[0].Target)
	if err != nil || !bytes.Equal(got1, data1) {
		t.Fatalf("DSC00001 mismatch: err=%v len=%d", err, len(got1))
	}
	st1, err := os.Stat(files[0].Target)
	if err != nil {
		t.Fatal(err)
	}
	if st1.ModTime().Truncate(time.Second) != mtime.Truncate(time.Second) {
		t.Fatalf("mtime = %v, want %v", st1.ModTime(), mtime)
	}

	// DSC00002.JPG must NOT have been overwritten; new copy renamed to -2.
	raced, _ := os.ReadFile(files[1].Target)
	if string(raced) != "raced-file" {
		t.Fatalf("existing file was overwritten: %q", raced)
	}
	wantTarget2 := filepath.Join(targetDir, "DSC00002-2.JPG")
	if res.Copied[1].Target != wantTarget2 || finished[1].Target != wantTarget2 {
		t.Fatalf("copied target2 = %q (progress %q), want %q", res.Copied[1].Target, finished[1].Target, wantTarget2)
	}
	got2, err := os.ReadFile(wantTarget2)
	if err != nil || !bytes.Equal(got2, data2) {
		t.Fatalf("DSC00002-2 mismatch: err=%v", err)
	}

	// Both fingerprints persisted in history.
	hist2, err := LoadHistory(histPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, pf := range files {
		if !hist2.Has(pf.File.Fingerprint) {
			t.Errorf("history missing %s", pf.File.Name)
		}
	}
}

func TestRunFaultsLeaveNoPartFiles(t *testing.T) {
	setup := func(t *testing.T, count int) (src, dst string, files []PlannedFile, hist *History) {
		t.Helper()
		src = t.TempDir()
		dst = t.TempDir()
		mt := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
		for i := range count {
			name := fmt.Sprintf("DSC%05d.JPG", i+1)
			payload := bytes.Repeat([]byte{byte('A' + i)}, 16<<10)
			writeTestFile(t, filepath.Join(src, name), payload, mt)
		}
		items, err := Scan(context.Background(), src, ScanOptions{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		hist, _ = LoadHistory(filepath.Join(t.TempDir(), "history.log"))
		planned, err := Plan(context.Background(), items, Destinations{Photos: dst}, Layout{Kind: LayoutDate}, hist)
		if err != nil {
			t.Fatal(err)
		}
		for _, pi := range planned {
			files = append(files, pi.Files...)
		}
		return src, dst, files, hist
	}

	t.Run("mid_file_read_error_continues", func(t *testing.T) {
		src, dst, files, hist := setup(t, 2)
		fs := &faultFS{
			wrapOpen: func(name string, r fileReader) fileReader {
				if name == files[0].File.Path {
					return &failAfterReader{r: r, limit: 4096, err: errors.New("bad sector")}
				}
				return r
			},
		}
		opts := RunOptions{Verify: true, History: hist, SourceRoot: src, DestRoots: []string{dst}, fs: fs}
		res, err := Run(context.Background(), files, opts, nil)
		if err != nil {
			t.Fatalf("unexpected fatal err: %v", err)
		}
		if len(res.Failed) != 1 || len(res.Copied) != 1 || res.Copied[0].File.File.Name != "DSC00002.JPG" {
			t.Fatalf("got copied=%d failed=%d, want 1/1", len(res.Copied), len(res.Failed))
		}
		if hist.Has(files[0].File.Fingerprint) || !hist.Has(files[1].File.Fingerprint) {
			t.Fatal("history should contain only the succeeded file")
		}
		assertNoPartFiles(t, dst)
	})

	t.Run("write_error_continues", func(t *testing.T) {
		src, dst, files, hist := setup(t, 2)
		fs := &faultFS{
			wrapCreate: func(name string, w fileWriter) fileWriter {
				if strings.Contains(name, "DSC00001") {
					return &failAfterWriter{w: w, limit: 2048, err: errors.New("transient io error")}
				}
				return w
			},
		}
		opts := RunOptions{Verify: true, History: hist, SourceRoot: src, DestRoots: []string{dst}, fs: fs}
		res, err := Run(context.Background(), files, opts, nil)
		if err != nil {
			t.Fatalf("unexpected fatal err: %v", err)
		}
		if len(res.Failed) != 1 || len(res.Copied) != 1 {
			t.Fatalf("got copied=%d failed=%d, want 1/1", len(res.Copied), len(res.Failed))
		}
		assertNoPartFiles(t, dst)
	})

	t.Run("no_space_stops_run", func(t *testing.T) {
		src, dst, files, hist := setup(t, 3)
		fs := &faultFS{
			wrapCreate: func(name string, w fileWriter) fileWriter {
				if strings.Contains(name, "DSC00002") {
					return &failAfterWriter{w: w, limit: 1024, err: ErrNoSpace}
				}
				return w
			},
		}
		opts := RunOptions{Verify: true, History: hist, SourceRoot: src, DestRoots: []string{dst}, fs: fs}
		res, err := Run(context.Background(), files, opts, nil)
		if !errors.Is(err, ErrNoSpace) {
			t.Fatalf("err = %v, want ErrNoSpace", err)
		}
		if len(res.Copied) != 1 || len(res.Failed) != 1 {
			t.Fatalf("got copied=%d failed=%d, want 1/1", len(res.Copied), len(res.Failed))
		}
		assertNoPartFiles(t, dst)
	})

	t.Run("cancel_mid_file_stops_and_cleans", func(t *testing.T) {
		src, dst, files, hist := setup(t, 2)
		ctx, cancel := context.WithCancel(context.Background())
		fs := &faultFS{
			wrapOpen: func(name string, r fileReader) fileReader {
				if name == files[1].File.Path {
					return &hookReader{r: r, afterRead: func() { cancel() }}
				}
				return r
			},
		}
		opts := RunOptions{Verify: true, History: hist, SourceRoot: src, DestRoots: []string{dst}, fs: fs}
		res, err := Run(ctx, files, opts, nil)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if len(res.Copied) != 1 {
			t.Fatalf("copied = %d, want 1", len(res.Copied))
		}
		assertNoPartFiles(t, dst)
	})

	t.Run("verify_mismatch_passes_on_retry", func(t *testing.T) {
		src, dst, files, hist := setup(t, 1)
		var verifyCalls atomic.Int32
		fs := &faultFS{
			wrapNoCache: func(name string, r fileReader) fileReader {
				if verifyCalls.Add(1) == 1 {
					return &corruptOnceReader{r: r}
				}
				return r
			},
		}
		opts := RunOptions{Verify: true, History: hist, SourceRoot: src, DestRoots: []string{dst}, fs: fs}
		res, err := Run(context.Background(), files, opts, nil)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(res.Copied) != 1 || !res.Copied[0].Retried || !res.Copied[0].Verified || verifyCalls.Load() != 2 {
			t.Fatalf("unexpected retry result: %+v calls=%d", res.Copied, verifyCalls.Load())
		}
		if !hist.Has(files[0].File.Fingerprint) {
			t.Fatal("expected retried file in history")
		}
		assertNoPartFiles(t, dst)
	})

	t.Run("verify_mismatch_fails_twice", func(t *testing.T) {
		src, dst, files, hist := setup(t, 2)
		var verifyCalls atomic.Int32
		fs := &faultFS{
			wrapNoCache: func(name string, r fileReader) fileReader {
				if strings.Contains(name, "DSC00001") {
					verifyCalls.Add(1)
					return &corruptOnceReader{r: r}
				}
				return r
			},
		}
		opts := RunOptions{Verify: true, History: hist, SourceRoot: src, DestRoots: []string{dst}, fs: fs}
		res, err := Run(context.Background(), files, opts, nil)
		if err != nil {
			t.Fatalf("unexpected fatal err: %v", err)
		}
		if verifyCalls.Load() != 2 || len(res.Failed) != 1 || !errors.Is(res.Failed[0].Err, ErrVerifyMismatch) {
			t.Fatalf("got calls=%d failed=%+v", verifyCalls.Load(), res.Failed)
		}
		if len(res.Copied) != 1 || res.Copied[0].File.File.Name != "DSC00002.JPG" {
			t.Fatalf("expected second file to succeed, got %+v", res.Copied)
		}
		if hist.Has(files[0].File.Fingerprint) {
			t.Fatal("failed file must not enter history")
		}
		assertNoPartFiles(t, dst)
	})

	t.Run("source_root_gone_stops_run", func(t *testing.T) {
		src, dst, files, hist := setup(t, 3)
		var pulled atomic.Bool
		fs := &faultFS{
			statErr: func(name string) error {
				if pulled.Load() && name == src {
					return os.ErrNotExist
				}
				return nil
			},
			wrapOpen: func(name string, r fileReader) fileReader {
				if name == files[1].File.Path {
					pulled.Store(true)
					return &failAfterReader{r: r, limit: 512, err: os.ErrNotExist}
				}
				return r
			},
		}
		opts := RunOptions{Verify: true, History: hist, SourceRoot: src, DestRoots: []string{dst}, fs: fs}
		res, err := Run(context.Background(), files, opts, nil)
		if !errors.Is(err, ErrSourceGone) {
			t.Fatalf("err = %v, want ErrSourceGone", err)
		}
		if len(res.Copied) != 1 {
			t.Fatalf("copied = %d, want 1", len(res.Copied))
		}
		assertNoPartFiles(t, dst)
	})

	t.Run("dest_root_gone_stops_run", func(t *testing.T) {
		src, dst, files, hist := setup(t, 3)
		var dropped atomic.Bool
		fs := &faultFS{
			statErr: func(name string) error {
				if dropped.Load() && name == dst {
					return os.ErrNotExist
				}
				return nil
			},
			wrapCreate: func(name string, w fileWriter) fileWriter {
				if strings.Contains(name, "DSC00002") {
					dropped.Store(true)
					return &failAfterWriter{w: w, limit: 512, err: errors.New("share disconnected")}
				}
				return w
			},
		}
		opts := RunOptions{Verify: true, History: hist, SourceRoot: src, DestRoots: []string{dst}, fs: fs}
		res, err := Run(context.Background(), files, opts, nil)
		if !errors.Is(err, ErrDestGone) {
			t.Fatalf("err = %v, want ErrDestGone", err)
		}
		if len(res.Copied) != 1 {
			t.Fatalf("copied = %d, want 1", len(res.Copied))
		}
		assertNoPartFiles(t, dst)
	})

	t.Run("dest_root_missing_before_mkdir", func(t *testing.T) {
		src, dst, files, hist := setup(t, 1)
		if err := os.RemoveAll(dst); err != nil {
			t.Fatal(err)
		}
		opts := RunOptions{Verify: true, History: hist, SourceRoot: src, DestRoots: []string{dst}}
		_, err := Run(context.Background(), files, opts, nil)
		if !errors.Is(err, ErrDestGone) {
			t.Fatalf("err = %v, want ErrDestGone", err)
		}
		if _, serr := os.Stat(dst); !errors.Is(serr, os.ErrNotExist) {
			t.Fatalf("Run recreated missing dest root %s", dst)
		}
	})

	t.Run("no_verify_skips_readback", func(t *testing.T) {
		src, dst, files, hist := setup(t, 1)
		var noCacheCalls atomic.Int32
		fs := &faultFS{
			wrapNoCache: func(name string, r fileReader) fileReader {
				noCacheCalls.Add(1)
				return r
			},
		}
		opts := RunOptions{Verify: false, History: hist, SourceRoot: src, DestRoots: []string{dst}, fs: fs}
		res, err := Run(context.Background(), files, opts, nil)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if noCacheCalls.Load() != 0 || len(res.Copied) != 1 || res.Copied[0].Verified {
			t.Fatalf("expected unverified copy without OpenNoCache, calls=%d copied=%+v", noCacheCalls.Load(), res.Copied)
		}
		if !hist.Has(files[0].File.Fingerprint) {
			t.Fatal("expected fingerprint in history")
		}
		assertNoPartFiles(t, dst)
	})
}

func TestEdgeCasesPartialPairDotRootAndSonyClipFlat(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("RAW extensions are enabled on darwin")
	}
	dayTime := time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local)

	// Dot-prefixed scan root itself must still be scanned; dot children skipped.
	dotRoot := filepath.Join(t.TempDir(), ".hidden-root")
	writeTestFile(t, filepath.Join(dotRoot, "DSC00001.JPG"), []byte("visible"), dayTime)
	writeTestFile(t, filepath.Join(dotRoot, ".DSC00001.JPG"), []byte("hidden"), dayTime)
	items, err := Scan(context.Background(), dotRoot, ScanOptions{Subfolders: false}, nil)
	if err != nil || len(items) != 1 || items[0].Name != "DSC00001.JPG" {
		t.Fatalf("dotRoot scan = %+v, %v", items, err)
	}

	// Opening PRIVATE/M4ROOT/CLIP directly (Subfolders=false) still resolves ../THMBNL.
	m4root := filepath.Join(t.TempDir(), "PRIVATE", "M4ROOT")
	clipDir := filepath.Join(m4root, "CLIP")
	thumbPath := filepath.Join(m4root, "THMBNL", "C0007T01.JPG")
	writeTestFile(t, filepath.Join(clipDir, "C0007.MP4"), []byte("clip"), dayTime)
	writeTestFile(t, thumbPath, []byte("thumb"), dayTime)
	clips, err := Scan(context.Background(), clipDir, ScanOptions{Subfolders: false}, nil)
	if err != nil || len(clips) != 1 || clips[0].ThumbPath != thumbPath {
		t.Fatalf("flat CLIP scan = %+v, %v; want thumb %q", clips, err, thumbPath)
	}

	// Pair where RAW is already at target (same content) and JPEG is absent: no rename.
	src := t.TempDir()
	dst := t.TempDir()
	rawBytes := []byte("same-raw-bytes")
	jpgBytes := []byte("brand-new-jpg")
	writeTestFile(t, filepath.Join(src, "DSC00010.ARW"), rawBytes, dayTime)
	writeTestFile(t, filepath.Join(src, "DSC00010.JPG"), jpgBytes, dayTime)
	destDay := filepath.Join(dst, "2026-12-06")
	writeTestFile(t, filepath.Join(destDay, "DSC00010.ARW"), rawBytes, dayTime)

	pairItems, err := Scan(context.Background(), src, ScanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	planned, err := Plan(context.Background(), pairItems, Destinations{Photos: dst}, Layout{Kind: LayoutDate}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(planned) != 1 || !planned[0].HasNew() || planned[0].Status() != StatusNew {
		t.Fatalf("unexpected planned pair: %+v", planned)
	}
	pfRaw, pfJpg := planned[0].Files[0], planned[0].Files[1]
	if pfRaw.Status != StatusAlreadyThere || pfRaw.Renamed {
		t.Errorf("RAW = (%v, renamed=%v), want already_there false", pfRaw.Status, pfRaw.Renamed)
	}
	if pfJpg.Status != StatusNew || pfJpg.Renamed || filepath.Base(pfJpg.Target) != "DSC00010.JPG" {
		t.Errorf("JPG = (%v, renamed=%v, %s), want new false DSC00010.JPG", pfJpg.Status, pfJpg.Renamed, pfJpg.Target)
	}

	// Passing the half-imported pair to Run skips DSC00010.ARW (already there)
	// and copies only DSC00010.JPG (renamed to -2 because of the late file).
	writeTestFile(t, filepath.Join(destDay, "DSC00010.JPG"), []byte("late-jpg"), dayTime)
	res, err := Run(context.Background(), planned[0].Files, DefaultRunOptions(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Copied) != 1 || filepath.Base(res.Copied[0].Target) != "DSC00010-2.JPG" {
		t.Fatalf("half-imported pair Run copied = %+v, want only DSC00010-2.JPG", res.Copied)
	}
	if _, err := os.Stat(filepath.Join(destDay, "DSC00010-2.ARW")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("already-there RAW should not have been copied to -2: %v", err)
	}
	assertNoPartFiles(t, dst)

	// Rename-time collision on a fully new pair keeps both files on the same -2 suffix.
	srcNew := t.TempDir()
	dstNew := t.TempDir()
	writeTestFile(t, filepath.Join(srcNew, "DSC00011.ARW"), []byte("new-raw"), dayTime)
	writeTestFile(t, filepath.Join(srcNew, "DSC00011.JPG"), []byte("new-jpg"), dayTime)
	newPairItems, err := Scan(context.Background(), srcNew, ScanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	newPlanned, err := Plan(context.Background(), newPairItems, Destinations{Photos: dstNew}, Layout{Kind: LayoutDate}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dstNewDay := filepath.Join(dstNew, "2026-12-06")
	writeTestFile(t, filepath.Join(dstNewDay, "DSC00011.ARW"), []byte("late-raw"), dayTime)
	writeTestFile(t, filepath.Join(dstNewDay, "DSC00011.JPG"), []byte("late-jpg"), dayTime)
	resNew, err := Run(context.Background(), newPlanned[0].Files, DefaultRunOptions(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resNew.Copied) != 2 || filepath.Base(resNew.Copied[0].Target) != "DSC00011-2.ARW" || filepath.Base(resNew.Copied[1].Target) != "DSC00011-2.JPG" {
		t.Fatalf("pair rename targets = %+v; want -2 for both", resNew.Copied)
	}
	assertNoPartFiles(t, dstNew)

	// Cancelled Scan returns context.Canceled immediately.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Scan(cctx, src, ScanOptions{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Scan err = %v, want context.Canceled", err)
	}
}

func TestRunCopiesWhatIsNotThereAndSkipsWhatIs(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	dayTime := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	destDay := filepath.Join(dst, "2026-12-06")

	oldHist := []byte("already-in-history-bytes")
	oldThere := []byte("already-on-disk-bytes-12345")
	brandNew := []byte("fresh-photo")
	histThere := []byte("imported-and-still-there")
	writeTestFile(t, filepath.Join(src, "DSC00001.JPG"), oldHist, dayTime)
	writeTestFile(t, filepath.Join(src, "DSC00002.JPG"), oldThere, dayTime)
	writeTestFile(t, filepath.Join(src, "DSC00003.JPG"), brandNew, dayTime)
	writeTestFile(t, filepath.Join(src, "DSC00004.JPG"), histThere, dayTime)
	writeTestFile(t, filepath.Join(destDay, "DSC00002.JPG"), oldThere, dayTime)
	writeTestFile(t, filepath.Join(destDay, "DSC00004.JPG"), histThere, dayTime)

	items, err := Scan(context.Background(), src, ScanOptions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	hist, err := LoadHistory(filepath.Join(t.TempDir(), "history.log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 3} {
		if err := hist.Add(items[i].Fingerprint()); err != nil {
			t.Fatal(err)
		}
	}
	planned, err := Plan(context.Background(), items, Destinations{Photos: dst}, Layout{Kind: LayoutDate}, hist)
	if err != nil {
		t.Fatal(err)
	}
	// Imported before and missing now; there but never imported; new;
	// imported before and still there.
	mixed := []PlannedFile{planned[0].Files[0], planned[1].Files[0], planned[2].Files[0], planned[3].Files[0]}
	want := []Status{StatusAlreadyImported, StatusAlreadyThere, StatusNew, StatusAlreadyThere}
	for i, pf := range mixed {
		if pf.Status != want[i] {
			t.Fatalf("%s = %v, want %v", pf.File.Name, pf.Status, want[i])
		}
	}

	var events []RunProgress
	opts := DefaultRunOptions()
	opts.History = hist
	opts.SourceRoot = src
	opts.DestRoots = []string{dst}
	res, err := Run(context.Background(), mixed, opts, func(p RunProgress) {
		events = append(events, p)
	})
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if len(res.Copied) != 2 || res.Copied[0].File.File.Name != "DSC00001.JPG" || res.Copied[1].File.File.Name != "DSC00003.JPG" || len(res.Failed) != 0 {
		t.Fatalf("unexpected result: copied=%+v failed=%+v", res.Copied, res.Failed)
	}
	wantBytes := int64(len(oldHist) + len(brandNew))
	if res.BytesDone != wantBytes {
		t.Fatalf("BytesDone = %d, want %d", res.BytesDone, wantBytes)
	}
	for _, ev := range events {
		if ev.FilesTotal != 2 || ev.BytesTotal != wantBytes {
			t.Fatalf("event totals = %d files / %d bytes, want 2 / %d", ev.FilesTotal, ev.BytesTotal, wantBytes)
		}
	}
	if got, err := os.ReadFile(filepath.Join(destDay, "DSC00001.JPG")); err != nil || string(got) != string(oldHist) {
		t.Fatalf("the file imported before was not copied again: %q, %v", got, err)
	}
	for _, name := range []string{"DSC00002-2.JPG", "DSC00004-2.JPG"} {
		if _, err := os.Stat(filepath.Join(destDay, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a file already there was copied again as %s: %v", name, err)
		}
	}
	if hist.Has(items[1].Fingerprint()) || !hist.Has(items[2].Fingerprint()) {
		t.Fatal("history should gain only the newly copied file")
	}

	// A list of files all already there does nothing, emits no events, and
	// creates no directories.
	unusedDst := filepath.Join(t.TempDir(), "unused")
	onlyThere := []PlannedFile{mixed[1], mixed[3]}
	onlyThere[0].Target = filepath.Join(unusedDst, "2026-12-06", "DSC00002.JPG")
	onlyThere[1].Target = filepath.Join(unusedDst, "2026-12-06", "DSC00004.JPG")
	called := false
	resThere, err := Run(context.Background(), onlyThere, DefaultRunOptions(), func(RunProgress) { called = true })
	if err != nil || called || len(resThere.Copied) != 0 || len(resThere.Failed) != 0 || resThere.BytesDone != 0 {
		t.Fatalf("all-there Run = %+v, %v, called=%v", resThere, err, called)
	}
	if _, err := os.Stat(unusedDst); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("all-there Run created target folder: %v", err)
	}
}

func TestCountMatchesScanWithoutReadingFiles(t *testing.T) {
	t0 := time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local)

	// Build several distinct trees: empty, dot/orphan/skipped-only, rich mixed card.
	empty := t.TempDir()

	ignoredOnly := t.TempDir()
	writeTestFile(t, filepath.Join(ignoredOnly, ".DS_Store"), []byte("x"), t0)
	writeTestFile(t, filepath.Join(ignoredOnly, ".hidden", "IMG_0001.JPG"), []byte("x"), t0)
	writeTestFile(t, filepath.Join(ignoredOnly, "DCIM", "100MSDCF", "ORPHAN.XMP"), []byte("x"), t0)
	writeTestFile(t, filepath.Join(ignoredOnly, "DCIM", "100MSDCF", "ORPHAN.THM"), []byte("x"), t0)
	writeTestFile(t, filepath.Join(ignoredOnly, "DCIM", "100MSDCF", "ORPHAN.WAV"), []byte("x"), t0)
	writeTestFile(t, filepath.Join(ignoredOnly, "DCIM", "100MSDCF", "ORPHANM01.XML"), []byte("x"), t0)
	writeTestFile(t, filepath.Join(ignoredOnly, "PRIVATE", "M4ROOT", "THMBNL", "C0001T01.JPG"), []byte("x"), t0)
	writeTestFile(t, filepath.Join(ignoredOnly, "PRIVATE", "M4ROOT", "SUB", "C0001S01.MP4"), []byte("x"), t0)

	rich := t.TempDir()
	writeTestFile(t, filepath.Join(rich, "ROOT_1.JPG"), []byte("j"), t0)
	writeTestFile(t, filepath.Join(rich, "._ROOT_1.JPG"), []byte("dot"), t0)
	dcim := filepath.Join(rich, "DCIM", "100MSDCF")
	// RAW+JPEG pair + XMP -> 1 photo on darwin (1 JPEG on !darwin).
	writeTestFile(t, filepath.Join(dcim, "DSC00001.ARW"), []byte("raw1"), t0)
	writeTestFile(t, filepath.Join(dcim, "DSC00001.JPG"), []byte("jpg1"), t0)
	writeTestFile(t, filepath.Join(dcim, "DSC00001.XMP"), []byte("xmp1"), t0)
	// Same-stem PNG does not pair with the RAW+JPEG.
	writeTestFile(t, filepath.Join(dcim, "DSC00001.PNG"), []byte("png1"), t0)
	// Second RAW sharing stem becomes its own tile on darwin.
	writeTestFile(t, filepath.Join(dcim, "DSC00001.DNG"), []byte("dng1"), t0)
	// Unpaired JPEG + unpaired RAW.
	writeTestFile(t, filepath.Join(dcim, "DSC00002.JPG"), []byte("jpg2"), t0)
	writeTestFile(t, filepath.Join(dcim, "DSC00003.ARW"), []byte("raw3"), t0)
	// Videos with sidecars and skipped Sony folders.
	m4 := filepath.Join(rich, "PRIVATE", "M4ROOT")
	writeTestFile(t, filepath.Join(m4, "CLIP", "C0001.MP4"), []byte("mp4"), t0)
	writeTestFile(t, filepath.Join(m4, "CLIP", "C0001M01.XML"), []byte("xml"), t0)
	writeTestFile(t, filepath.Join(m4, "CLIP", "C0001.WAV"), []byte("wav"), t0)
	writeTestFile(t, filepath.Join(m4, "THMBNL", "C0001T01.JPG"), []byte("thumb"), t0)
	writeTestFile(t, filepath.Join(m4, "SUB", "C0001S01.MP4"), []byte("proxy"), t0)
	writeTestFile(t, filepath.Join(dcim, "MVI_0002.MOV"), []byte("mov"), t0)
	writeTestFile(t, filepath.Join(dcim, "MVI_0002.THM"), []byte("thm"), t0)

	for _, tc := range []struct {
		name string
		root string
	}{
		{"empty", empty},
		{"ignored_only", ignoredOnly},
		{"rich", rich},
	} {
		for _, sub := range []bool{false, true} {
			var opens atomic.Int32
			spy := &faultFS{onOpen: func(string) { opens.Add(1) }}
			got, err := Count(context.Background(), tc.root, ScanOptions{Subfolders: sub, fs: spy})
			if err != nil {
				t.Fatalf("%s sub=%v: Count error: %v", tc.name, sub, err)
			}
			if opens.Load() != 0 {
				t.Fatalf("%s sub=%v: Count opened %d files, want 0", tc.name, sub, opens.Load())
			}
			items, err := Scan(context.Background(), tc.root, ScanOptions{Subfolders: sub}, nil)
			if err != nil {
				t.Fatalf("%s sub=%v: Scan error: %v", tc.name, sub, err)
			}
			var want Counts
			for _, it := range items {
				if it.Kind == KindVideo {
					want.Videos++
				} else {
					want.Photos++
				}
			}
			if got != want || got.Total() != len(items) {
				t.Fatalf("%s sub=%v: Count = %+v, want %+v (len %d)", tc.name, sub, got, want, len(items))
			}
		}
	}

	// Verify expected rich darwin totals explicitly (pair collapses ARW+JPG to 1 photo).
	if runtime.GOOS == "darwin" {
		got, err := Count(context.Background(), rich, DefaultScanOptions())
		if err != nil {
			t.Fatal(err)
		}
		if want := (Counts{Photos: 6, Videos: 2}); got != want {
			t.Fatalf("rich darwin Count = %+v, want %+v", got, want)
		}
	}

	// Cancelled context returns immediately.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Count(cctx, rich, DefaultScanOptions()); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Count err = %v, want context.Canceled", err)
	}
}

func assertNoPartFiles(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.IsDir() && strings.HasPrefix(d.Name(), partPrefix) && strings.HasSuffix(d.Name(), partSuffix) {
			t.Errorf("leftover part file: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type faultFS struct {
	osFS
	onOpen      func(name string)
	statErr     func(name string) error
	wrapOpen    func(name string, r fileReader) fileReader
	wrapNoCache func(name string, r fileReader) fileReader
	wrapCreate  func(name string, w fileWriter) fileWriter
}

func (f *faultFS) Stat(name string) (os.FileInfo, error) {
	if f.statErr != nil {
		if err := f.statErr(name); err != nil {
			return nil, err
		}
	}
	return f.osFS.Stat(name)
}

func (f *faultFS) Open(name string) (fileReader, error) {
	if f.onOpen != nil {
		f.onOpen(name)
	}
	r, err := f.osFS.Open(name)
	if err != nil {
		return nil, err
	}
	if f.wrapOpen != nil {
		return f.wrapOpen(name, r), nil
	}
	return r, nil
}

func (f *faultFS) OpenNoCache(name string) (fileReader, error) {
	r, err := f.osFS.OpenNoCache(name)
	if err != nil {
		return nil, err
	}
	if f.wrapNoCache != nil {
		return f.wrapNoCache(name, r), nil
	}
	return r, nil
}

func (f *faultFS) Create(name string) (fileWriter, error) {
	w, err := f.osFS.Create(name)
	if err != nil {
		return nil, err
	}
	if f.wrapCreate != nil {
		return f.wrapCreate(name, w), nil
	}
	return w, nil
}

type failAfterReader struct {
	r     fileReader
	limit int
	read  int
	err   error
}

func (f *failAfterReader) Read(p []byte) (int, error) {
	if f.read >= f.limit {
		return 0, f.err
	}
	if len(p) > f.limit-f.read {
		p = p[:f.limit-f.read]
	}
	n, err := f.r.Read(p)
	f.read += n
	if err != nil {
		return n, err
	}
	if f.read >= f.limit {
		return n, f.err
	}
	return n, nil
}

func (f *failAfterReader) ReadAt(p []byte, off int64) (int, error) { return f.r.ReadAt(p, off) }
func (f *failAfterReader) Close() error                            { return f.r.Close() }
func (f *failAfterReader) Stat() (os.FileInfo, error)              { return f.r.Stat() }

type hookReader struct {
	r         fileReader
	afterRead func()
}

func (h *hookReader) Read(p []byte) (int, error) {
	if len(p) > 4096 {
		p = p[:4096]
	}
	n, err := h.r.Read(p)
	if h.afterRead != nil {
		h.afterRead()
	}
	return n, err
}

func (h *hookReader) ReadAt(p []byte, off int64) (int, error) { return h.r.ReadAt(p, off) }
func (h *hookReader) Close() error                            { return h.r.Close() }
func (h *hookReader) Stat() (os.FileInfo, error)              { return h.r.Stat() }

type corruptOnceReader struct {
	r       fileReader
	flipped bool
}

func (c *corruptOnceReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 && !c.flipped {
		p[0] ^= 0xff
		c.flipped = true
	}
	return n, err
}

func (c *corruptOnceReader) ReadAt(p []byte, off int64) (int, error) { return c.r.ReadAt(p, off) }
func (c *corruptOnceReader) Close() error                            { return c.r.Close() }
func (c *corruptOnceReader) Stat() (os.FileInfo, error)              { return c.r.Stat() }

type failAfterWriter struct {
	w       fileWriter
	limit   int
	written int
	err     error
}

func (f *failAfterWriter) Write(p []byte) (int, error) {
	if f.written >= f.limit {
		return 0, f.err
	}
	if len(p) > f.limit-f.written {
		p = p[:f.limit-f.written]
	}
	n, err := f.w.Write(p)
	f.written += n
	if err != nil {
		return n, err
	}
	if f.written >= f.limit {
		return n, f.err
	}
	return n, nil
}

func (f *failAfterWriter) Close() error { return f.w.Close() }
func (f *failAfterWriter) Sync() error  { return f.w.Sync() }

// An import copies the same eight kinds of clip as video it always has; the
// list lives in folder, which the main window lists clips by too.
func TestIsVideoTakesTheEightCameraClipKinds(t *testing.T) {
	for _, name := range []string{"a.mp4", "a.MOV", "a.m4v", "a.mts", "a.M2TS", "a.avi", "a.mxf", "a.CRM"} {
		if !IsVideo(name) || IsPhoto(name) {
			t.Errorf("%q: IsVideo %v, IsPhoto %v; want a video", name, IsVideo(name), IsPhoto(name))
		}
	}
	for _, name := range []string{"a.jpg", "a.m4a", "a.mkv", "a.webm", "a.xml", "a"} {
		if IsVideo(name) {
			t.Errorf("IsVideo(%q) = true", name)
		}
	}
}
