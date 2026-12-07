//go:build darwin

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// writeGradientJPEG writes a 1200×800 JPEG shading from c0 at its top left
// to c1 at its bottom right.
func writeGradientJPEG(t *testing.T, path string, c0, c1 color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	for y := range 800 {
		for x := range 1200 {
			f := float64(x+y) / 2000.0
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(float64(c0.R)*(1-f) + float64(c1.R)*f),
				G: uint8(float64(c0.G)*(1-f) + float64(c1.G)*f),
				B: uint8(float64(c0.B)*(1-f) + float64(c1.B)*f),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// repoFile finds rel in the repository: the test runs in the package's
// folder headless, and inside the test app's bundle under .nsgo with
// -target.
func repoFile(t *testing.T, rel string) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		p := filepath.Join(dir, rel)
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no %s above the test's folder", rel)
		}
		dir = parent
	}
}

// TestCardDevicesOnMac puts a card in a real window: it attaches a card
// image (scripts/fake-card.sh, hidden from Finder) while a photo of another
// folder shows, sees its row come under Devices, opens its photos from the
// row, ejects it with the row's button and sees the row go. It skips when
// this Mac can't attach disk images. With PICA_EVIDENCE_DIR set it saves
// the sidebar with the card in (devices-card.png) and a recording of it all
// (devices.mp4).
func TestCardDevicesOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("mounts a disk image in a real window: -target macos")
	}
	script := repoFile(t, "scripts/fake-card.sh")
	cardPhotos := t.TempDir()
	writeGradientJPEG(t, filepath.Join(cardPhotos, "1.jpg"), color.RGBA{46, 84, 128, 255}, color.RGBA{214, 160, 96, 255})
	writeGradientJPEG(t, filepath.Join(cardPhotos, "2.jpg"), color.RGBA{52, 112, 86, 255}, color.RGBA{200, 196, 120, 255})
	writeGradientJPEG(t, filepath.Join(cardPhotos, "3.jpg"), color.RGBA{108, 64, 120, 255}, color.RGBA{232, 150, 110, 255})
	img := filepath.Join(t.TempDir(), "card.dmg")
	if out, err := exec.Command(script, "create", "-c", "3", "-p", cardPhotos, img).CombinedOutput(); err != nil {
		t.Skipf("cannot build a card image: %v\n%s", err, out)
	}
	local := filepath.Join(t.TempDir(), "Photos", "2026-12-05", "IMG_0001.JPG")
	writeGradientJPEG(t, local, color.RGBA{40, 72, 112, 255}, color.RGBA{180, 190, 200, 255})
	writeGradientJPEG(t, filepath.Join(filepath.Dir(local), "IMG_0002.JPG"), color.RGBA{70, 90, 60, 255}, color.RGBA{220, 200, 150, 255})

	launchPath = local
	t.Cleanup(func() { launchPath = "" })
	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800),
		nsgotest.Storage(map[string]string{"sidebar.shown": persistedJSON(t, true)}))
	shown(t, app, "IMG_0001.JPG")
	app.WaitFor("id:sidebar-places", 5*time.Second)

	out := os.Getenv("PICA_EVIDENCE_DIR")
	var rec *previewRecorder
	if out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		app.Settle()
		rec = newPreviewRecorder(t, app)
		rec.frame(time.Second)
	}

	attached, err := exec.Command(script, "attach", img).Output()
	mnt := strings.TrimSpace(string(attached))
	if err != nil || mnt == "" {
		t.Skipf("cannot attach a card image: %v", err)
	}
	t.Cleanup(func() {
		if _, err := os.Stat(mnt); err == nil {
			_ = exec.Command(script, "detach", img).Run()
		}
	})
	name := filepath.Base(mnt)
	row := "id:sidebar-device:" + name
	app.WaitFor(row, 10*time.Second)
	if rec != nil {
		rec.burst(8, 40*time.Millisecond)
		rec.frame(1200 * time.Millisecond)
		if err := os.WriteFile(filepath.Join(out, "devices-card.png"), app.CapturePNG(), 0o644); err != nil {
			t.Fatal(err)
		}
		app.Hover(row)
		rec.frame(600 * time.Millisecond)
	}

	app.Press(row)
	shown(t, app, "DSC00001.JPG")
	if got := app.Find("id:nav-folder").Text; got != "100MSDCF" {
		t.Fatalf("nav-folder = %q, want 100MSDCF", got)
	}
	if !app.Find(row).Props.Selected {
		t.Fatal("the card's row is not selected while its photos show")
	}
	if rec != nil {
		rec.burst(8, 40*time.Millisecond)
		rec.frame(1500 * time.Millisecond)
		if err := os.WriteFile(filepath.Join(out, "devices-browsing.png"), app.CapturePNG(), 0o644); err != nil {
			t.Fatal(err)
		}
		app.Hover("id:sidebar-eject:" + name)
		rec.burst(10, 60*time.Millisecond)
		rec.frame(800 * time.Millisecond)
	}

	app.Press("id:sidebar-eject:" + name)
	app.WaitForGone(row, 10*time.Second)
	app.WaitUntil(10*time.Second, func() bool {
		_, err := os.Stat(mnt)
		return os.IsNotExist(err)
	})
	app.WaitForGone("id:photo:DSC00001.JPG", 5*time.Second)
	if rec != nil {
		rec.burst(10, 40*time.Millisecond)
		rec.frame(1500 * time.Millisecond)
		rec.encodeMP4(filepath.Join(out, "devices.mp4"))
	}
}

// TestCardPillOnMac attaches a fake card image (12 photos including 3 RAW+JPEG
// pairs and 1 video clip) while a photo shows with the sidebar closed, verifies
// the floating stage pill appears with the paired tile count ("· 12 photos, 1 video"),
// clicks Import…, verifies the pill vanishes, and verifies the Import window
// opens on that card. Skips where disk images cannot be built or attached.
// With PICA_EVIDENCE_DIR set it writes card-pill-before.png, card-pill-after.png,
// card-pill-import.png, and card-pill.mp4.
func TestCardPillOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("mounts a disk image in a real window: -target macos")
	}
	img := fakeCardImage(t, "-c", "12", "-d", "2", "-r", "3", "-v")
	useTempThumbs(t)

	local := filepath.Join(t.TempDir(), "Photos", "2026-12-05", "IMG_0001.JPG")
	writeGradientJPEG(t, local, color.RGBA{44, 82, 124, 255}, color.RGBA{204, 174, 128, 255})
	writeGradientJPEG(t, filepath.Join(filepath.Dir(local), "IMG_0002.JPG"), color.RGBA{56, 102, 86, 255}, color.RGBA{214, 198, 138, 255})

	launchPath = local
	t.Cleanup(func() { launchPath = "" })
	app := nsgotest.Start(t, Root, nsgotest.Size(1200, 800),
		nsgotest.Storage(map[string]string{"sidebar.shown": persistedJSON(t, false)}))
	shown(t, app, "IMG_0001.JPG")

	out := os.Getenv("PICA_EVIDENCE_DIR")
	var rec *previewRecorder
	var imp *nsgotest.Surface
	if out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		app.Settle()
		before := app.CapturePNG()
		writePreviewPNG(t, out, "card-pill-before.png", before)
		mi, err := png.DecodeConfig(bytes.NewReader(before))
		if err != nil {
			t.Fatal(err)
		}
		rec = newPreviewRecorder(t, app)
		rec.capture = func() []byte {
			if imp != nil {
				return padPNG(t, imp.CapturePNG(), mi.Width, mi.Height)
			}
			return app.CapturePNG()
		}
		rec.frame(900 * time.Millisecond)
	}

	mnt := attachFakeCard(t, img)
	name := filepath.Base(mnt)
	app.WaitFor("id:card-pill", 10*time.Second)
	if got := app.Find("id:card-pill-name").Text; got != name {
		t.Fatalf("pill name = %q, want %q", got, name)
	}
	if got := app.Find("id:card-pill-counts").Text; got != "· 12 photos, 1 video" {
		t.Fatalf("pill counts = %q, want %q", got, "· 12 photos, 1 video")
	}
	if rec != nil {
		rec.burst(8, 40*time.Millisecond)
		rec.frame(1400 * time.Millisecond)
		writePreviewPNG(t, out, "card-pill-after.png", app.CapturePNG())
		app.Hover("id:card-pill-import")
		rec.frame(800 * time.Millisecond)
	}

	app.Press("id:card-pill-import")
	app.WaitForGone("id:card-pill", 5*time.Second)
	imp = app.Surface("title:Import")
	imp.WaitFor("id:import-day >> nth=0", 15*time.Second)
	imp.WaitUntil(15*time.Second, func() bool { return thumbsShown(imp, 6) })
	if got := imp.Find("id:import-source-name").Text; got != name {
		t.Fatalf("import source = %q, want %q", got, name)
	}
	imp.WaitUntil(5*time.Second, func() bool {
		return imp.Exists("id:import-summary") && strings.HasPrefix(imp.Find("id:import-summary").Text, "12 photos, 1 video · ")
	})
	if rec != nil {
		rec.burst(6, 60*time.Millisecond)
		rec.frame(1600 * time.Millisecond)
		writePreviewPNG(t, out, "card-pill-import.png", imp.CapturePNG())
		rec.encodeMP4(filepath.Join(out, "card-pill.mp4"))
	}
}
