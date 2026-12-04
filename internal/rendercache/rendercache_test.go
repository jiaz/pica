package rendercache

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x * 7), uint8(y * 5), uint8(x ^ y), 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestKeyChangesWithEverythingThatChangesPixels(t *testing.T) {
	env := Env{Engine: "e1", Adobe: "a1", Data: "d1", Pica: "p1"}
	fp := Fingerprint{1}
	s := Settings{Profile: "Adobe Color", LensCorrection: true}
	base := KeyFor(env, fp, s)
	if KeyFor(env, fp, s) != base {
		t.Fatal("KeyFor is not deterministic")
	}
	// The profile is compared without case or surrounding space.
	if KeyFor(env, fp, Settings{Profile: "  adobe color ", LensCorrection: true}) != base {
		t.Fatal("profile case or spacing changed the key")
	}
	changed := map[string]Key{
		"engine":      KeyFor(Env{Engine: "e2", Adobe: "a1", Data: "d1", Pica: "p1"}, fp, s),
		"adobe":       KeyFor(Env{Engine: "e1", Adobe: "a2", Data: "d1", Pica: "p1"}, fp, s),
		"data":        KeyFor(Env{Engine: "e1", Adobe: "a1", Data: "d2", Pica: "p1"}, fp, s),
		"pica":        KeyFor(Env{Engine: "e1", Adobe: "a1", Data: "d1", Pica: "p2"}, fp, s),
		"fingerprint": KeyFor(env, Fingerprint{2}, s),
		"profile":     KeyFor(env, fp, Settings{Profile: "Adobe Standard", LensCorrection: true}),
		"default":     KeyFor(env, fp, Settings{LensCorrection: true}),
		"lens":        KeyFor(env, fp, Settings{Profile: "Adobe Color"}),
		"lensAlign":   KeyFor(env, fp, Settings{Profile: "Adobe Color", LensCorrection: true, LensAlignment: 1}),
		// Fields must not run together: "e1"+"a1" differs from "e"+"1a1".
		"boundary": KeyFor(Env{Engine: "e", Adobe: "1a1", Data: "d1", Pica: "p1"}, fp, s),
	}
	if KeyFor(env, fp, Settings{Profile: "Adobe Color", LensAlignment: 1}) != changed["lens"] {
		t.Fatal("LensAlignment changed the key when LensCorrection is false")
	}
	seen := map[Key]string{base: "base"}
	for what, k := range changed {
		if prev, ok := seen[k]; ok {
			t.Errorf("changing %s gives the same key as %s", what, prev)
		}
		seen[k] = what
	}
	if got := base.String(); len(got) != 64 || strings.ToLower(got) != got {
		t.Fatalf("Key.String() = %q, want 64 lowercase hex digits", got)
	}
}

func TestFingerprintFollowsContentNotName(t *testing.T) {
	dir := t.TempDir()
	c := New(t.TempDir(), 0)
	big := bytes.Repeat([]byte("0123456789abcdef"), 3*fingerprintSpan/16)
	a := filepath.Join(dir, "a.arw")
	writeFile(t, a, big)
	fa, err := c.Fingerprint(a)
	if err != nil {
		t.Fatal(err)
	}

	// A copy elsewhere, under another name and time, is the same photo.
	b := filepath.Join(dir, "renamed", "b.arw")
	_ = os.MkdirAll(filepath.Dir(b), 0o755)
	writeFile(t, b, big)
	if fb, _ := c.Fingerprint(b); fb != fa {
		t.Fatal("a copy of the file has another fingerprint")
	}

	// Rewriting its header or its end changes it, and so does its size.
	for name, edit := range map[string]func([]byte) []byte{
		"head": func(d []byte) []byte { d[10] ^= 1; return d },
		"tail": func(d []byte) []byte { d[len(d)-10] ^= 1; return d },
		"size": func(d []byte) []byte { return append(d, 0) },
	} {
		p := filepath.Join(dir, name+".arw")
		writeFile(t, p, edit(bytes.Clone(big)))
		if f, _ := c.Fingerprint(p); f == fa {
			t.Errorf("changing the file's %s left its fingerprint", name)
		}
	}

	// A file rewritten in place is read again once its modification time
	// changes, though its size is the same.
	edited := bytes.Clone(big)
	edited[0] ^= 1
	writeFile(t, a, edited)
	later := time.Now().Add(time.Minute)
	_ = os.Chtimes(a, later, later)
	if f, _ := c.Fingerprint(a); f == fa {
		t.Fatal("a file rewritten in place kept its remembered fingerprint")
	}

	// A file smaller than both ends together is read whole.
	small := filepath.Join(dir, "small.dng")
	writeFile(t, small, []byte("tiny"))
	if _, err := c.Fingerprint(small); err != nil {
		t.Fatalf("small file: %v", err)
	}
	if _, err := c.Fingerprint(dir); err == nil {
		t.Fatal("a folder has a fingerprint")
	}
}

func TestMetaTravelsInsideAValidJPEG(t *testing.T) {
	src := testJPEG(t, 40, 30)
	meta := Meta{Version: FormatVersion, Key: "ab12", FullWidth: 7008, FullHeight: 4672, Camera: "Sony ILCE-7M5",
		Profile: "Adobe Color", Profiles: []Profile{{"Adobe Color", 1}, {"Adobe Standard", 1}}, LensCorrection: true,
		LensProfile: "Adobe (Sony FE 20-70mm F4 G)", LensSource: 1}
	data, err := withMeta(src, meta)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
		t.Fatalf("a JPEG with its Meta no longer decodes: %v", err)
	}
	got, err := readMeta(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.FullWidth != 7008 || got.Profile != "Adobe Color" || len(got.Profiles) != 2 || got.LensSource != 1 {
		t.Fatalf("readMeta = %+v, want what was written", got)
	}
	if _, err := readMeta(src); !errors.Is(err, errNoMeta) {
		t.Fatalf("readMeta of a plain JPEG = %v, want errNoMeta", err)
	}
	if _, err := withMeta([]byte("not a jpeg"), meta); err == nil {
		t.Fatal("withMeta accepted data that is not a JPEG")
	}
	huge := meta
	huge.Camera = strings.Repeat("x", 70000)
	if _, err := withMeta(src, huge); err == nil {
		t.Fatal("withMeta accepted Meta beyond a JPEG segment")
	}
}

func TestGetReturnsWhatPutJPEGStored(t *testing.T) {
	c := New(t.TempDir(), 0)
	k := KeyFor(Env{Engine: "e"}, Fingerprint{9}, Settings{})
	if _, ok := c.Get(k); ok {
		t.Fatal("hit in an empty cache")
	}
	src := testJPEG(t, 40, 30)
	if err := c.PutJPEG(k, src, Meta{FullWidth: 400, FullHeight: 300, Camera: "Cam"}); err != nil {
		t.Fatal(err)
	}
	e, ok := c.Get(k)
	if !ok {
		t.Fatal("miss after PutJPEG")
	}
	if e.Meta.Version != FormatVersion || e.Meta.Key != k.String() || e.Meta.Created == 0 || e.Meta.Camera != "Cam" {
		t.Fatalf("Meta = %+v, want version, key and creation filled", e.Meta)
	}
	if _, err := jpeg.Decode(bytes.NewReader(e.Data)); err != nil {
		t.Fatalf("stored master does not decode: %v", err)
	}
	if _, ok := c.Get(KeyFor(Env{Engine: "other"}, Fingerprint{9}, Settings{})); ok {
		t.Fatal("hit for another key")
	}
	if st := c.Stats(); st.Files != 1 {
		t.Fatalf("Stats = %+v, want 1 file", st)
	}
	c.Remove(k)
	if _, ok := c.Get(k); ok {
		t.Fatal("hit after Remove")
	}
}

func TestGetDropsFilesThatAreNotItsMaster(t *testing.T) {
	c := New(t.TempDir(), 0)
	k := KeyFor(Env{}, Fingerprint{1}, Settings{})
	other := KeyFor(Env{}, Fingerprint{2}, Settings{})
	path := c.store.Path(k.String())
	_ = os.MkdirAll(filepath.Dir(path), 0o755)

	cases := map[string][]byte{
		"truncated": {0xFF, 0xD8, 0xFF},
		"no meta":   testJPEG(t, 8, 8),
	}
	stale, _ := withMeta(testJPEG(t, 8, 8), Meta{Version: FormatVersion, Key: other.String()})
	cases["another key"] = stale
	old, _ := withMeta(testJPEG(t, 8, 8), Meta{Version: FormatVersion + 1, Key: k.String()})
	cases["another version"] = old
	for name, data := range cases {
		writeFile(t, path, data)
		if _, ok := c.Get(k); ok {
			t.Errorf("%s: Get hit", name)
		}
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s: Get left the file", name)
		}
	}
}

func TestPutRejectsMastersLongerThanMasterEdge(t *testing.T) {
	c := New(t.TempDir(), 0)
	k := KeyFor(Env{}, Fingerprint{}, Settings{})
	if err := c.Put(k, image.NewRGBA(image.Rect(0, 0, MasterEdge+1, 10)), Meta{}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Put of a too-long master = %v, want ErrTooLarge", err)
	}
	if err := c.Put(k, image.NewRGBA(image.Rect(0, 0, 0, 0)), Meta{}); err == nil {
		t.Fatal("Put of an empty master succeeded")
	}
}

func TestFitSize(t *testing.T) {
	for _, tc := range []struct{ w, h, edge, dw, dh int }{
		{4096, 2731, 2560, 2560, 1707},
		{2731, 4096, 2560, 1707, 2560},
		{4096, 4096, 1000, 1000, 1000},
		{1000, 600, 2560, 1000, 600}, // already fits
		{1000, 600, 0, 1000, 600},    // no limit
		{5000, 1, 100, 100, 1},       // never 0 pixels
	} {
		if dw, dh := fitSize(tc.w, tc.h, tc.edge); dw != tc.dw || dh != tc.dh {
			t.Errorf("fitSize(%d, %d, %d) = %d×%d, want %d×%d", tc.w, tc.h, tc.edge, dw, dh, tc.dw, tc.dh)
		}
	}
}

func TestTreeStampChangesWhenItsFilesDo(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "Adobe Standard"), 0o755)
	writeFile(t, filepath.Join(root, "Adobe Standard", "Sony ILCE-7M5 Adobe Standard.dcp"), []byte("dcp"))
	base := TreeStamp(root)
	if TreeStamp(root) != base {
		t.Fatal("TreeStamp is not deterministic")
	}
	writeFile(t, filepath.Join(root, ".DS_Store"), []byte("finder"))
	if TreeStamp(root) != base {
		t.Fatal(".DS_Store changed the stamp")
	}
	added := filepath.Join(root, "Adobe Standard", "Sony ILCE-7M4 Adobe Standard.dcp")
	writeFile(t, added, []byte("dcp"))
	withAdded := TreeStamp(root)
	if withAdded == base {
		t.Fatal("adding a profile left the stamp")
	}
	later := time.Now().Add(time.Hour)
	_ = os.Chtimes(added, later, later)
	if TreeStamp(root) == withAdded {
		t.Fatal("replacing a profile left the stamp")
	}
	_ = os.Remove(added)
	if TreeStamp(root) != base {
		t.Fatal("removing the added profile did not restore the stamp")
	}
	missing := filepath.Join(root, "not-installed")
	if TreeStamp(root, missing) == TreeStamp(root) {
		t.Fatal("a missing root left no mark")
	}
	_ = os.MkdirAll(missing, 0o755)
	writeFile(t, filepath.Join(missing, "lensfun.xml"), []byte("db"))
	if TreeStamp(root, missing) == base {
		t.Fatal("a root appearing left the stamp")
	}
}

func TestFileDigest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "libpica_raw.dylib")
	writeFile(t, p, []byte("v1"))
	d1, err := FileDigest(p)
	if err != nil || len(d1) != 64 {
		t.Fatalf("FileDigest = %q, %v", d1, err)
	}
	writeFile(t, p, []byte("v2"))
	if d2, _ := FileDigest(p); d2 == d1 {
		t.Fatal("a new library has the old digest")
	}
	if _, err := FileDigest(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("FileDigest of a missing file succeeded")
	}
}

func TestANewSessionRemembersFingerprintsWithoutReading(t *testing.T) {
	dir, cache := t.TempDir(), t.TempDir()
	a := filepath.Join(dir, "a.arw")
	writeFile(t, a, bytes.Repeat([]byte("a"), 3*fingerprintSpan))
	st, _ := os.Stat(a)
	fp, err := New(cache, 0).Fingerprint(a)
	if err != nil {
		t.Fatal(err)
	}

	// Rewrite the file but keep its size and time: a new session that trusts
	// what it remembers returns the old fingerprint, so it did not read it.
	writeFile(t, a, bytes.Repeat([]byte("b"), 3*fingerprintSpan))
	_ = os.Chtimes(a, st.ModTime(), st.ModTime())
	c := New(cache, 0)
	if got, _ := c.Fingerprint(a); got != fp {
		t.Fatal("a new session read the file instead of remembering its fingerprint")
	}
	// Once its time changes, it is read again.
	later := st.ModTime().Add(time.Minute)
	_ = os.Chtimes(a, later, later)
	if got, _ := c.Fingerprint(a); got == fp {
		t.Fatal("a file with a new modification time kept its remembered fingerprint")
	}
}

func TestFingerprintLogKeepsOddPathsAndSkipsDamage(t *testing.T) {
	dir, cache := t.TempDir(), t.TempDir()
	odd := filepath.Join(dir, "tab\there\nnewline \"quoted\".arw")
	writeFile(t, odd, []byte("odd"))
	fp, err := New(cache, 0).Fingerprint(odd)
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(cache, fingerprintLog)
	f, _ := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("not a line\nzz\t1\t2\t\"x\"\n\n")
	f.Close()
	c := New(cache, 0)
	st, _ := os.Stat(odd)
	got, ok := c.fps.get(odd, st.Size(), st.ModTime().UnixNano())
	if !ok || got != fp {
		t.Fatal("a new session lost the fingerprint of a path with tabs, newlines and quotes")
	}
}

func TestFingerprintLogIsRewrittenAndBounded(t *testing.T) {
	dir, cache := t.TempDir(), t.TempDir()
	c := New(cache, 0)
	c.fps.limit = 8
	var paths []string
	for i := range 40 {
		p := filepath.Join(dir, fmt.Sprintf("p%02d.arw", i))
		writeFile(t, p, []byte(p))
		if _, err := c.Fingerprint(p); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if n := len(c.fps.memos); n > 8 {
		t.Fatalf("remembers %d paths, want at most the limit of 8", n)
	}
	data, _ := os.ReadFile(filepath.Join(cache, fingerprintLog))
	if lines := bytes.Count(data, []byte("\n")); lines > 2*8+64 {
		t.Fatalf("the log has %d lines for at most 8 paths", lines)
	}
	// Whatever is remembered or forgotten, every fingerprint stays right.
	fresh := New(t.TempDir(), 0)
	c2 := New(cache, 0)
	for _, p := range paths {
		want, _ := fresh.Fingerprint(p)
		if got, _ := c2.Fingerprint(p); got != want {
			t.Fatalf("%s: remembered fingerprint is wrong", p)
		}
	}
}

func TestClearKeepsFingerprintsWorking(t *testing.T) {
	dir, cache := t.TempDir(), t.TempDir()
	p := filepath.Join(dir, "a.arw")
	writeFile(t, p, []byte("photo"))
	c := New(filepath.Join(cache, "renders"), 0)
	fp, _ := c.Fingerprint(p)
	done := make(chan struct{})
	c.Clear(func(int, int64) { close(done) })
	<-done
	q := filepath.Join(dir, "b.arw")
	writeFile(t, q, []byte("other"))
	if _, err := c.Fingerprint(q); err != nil {
		t.Fatalf("fingerprint after Clear: %v", err)
	}
	if got, _ := c.Fingerprint(p); got != fp {
		t.Fatal("Clear changed a remembered fingerprint")
	}
}
