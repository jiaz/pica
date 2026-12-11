//go:build darwin

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/exiftest"
)

// These tests check docs/requirements.md's formats, orientation,
// animation and color in real windows, with macOS's own decoders:
//
//	go tool nsgo test -target macos -run 'OnMac'
//
// They make their pictures with sips, which every Mac has, and with
// cwebp and ImageMagick (magick) where they are installed, skipping what
// a missing tool would make.

// onMac skips a test that needs the platform's decoders.
func onMac(t *testing.T) {
	t.Helper()
	if nsgotest.Target() != "macos" {
		t.Skip("decodes with the platform: nsgo test -target macos")
	}
}

// showLoaded opens path in a w×h window and waits until its picture has
// loaded, or it says it can't show it; ok says it loaded.
func showLoaded(t *testing.T, path string, w, h core.Points) (app *nsgotest.App, ok bool) {
	t.Helper()
	var mu sync.Mutex
	loaded := false
	onPhotoLoad = func(p string) {
		if p == path {
			mu.Lock()
			loaded = true
			mu.Unlock()
		}
	}
	launchPath = path
	t.Cleanup(func() { onPhotoLoad, launchPath = nil, "" })
	start := time.Now()
	defer func() {
		t.Logf("%s: loaded %v after the window's root started", filepath.Base(path), time.Since(start).Round(time.Millisecond))
	}()
	app = nsgotest.Start(t, Root, nsgotest.Size(w, h))
	sel := "id:photo:" + filepath.Base(path)
	app.WaitUntil(10*time.Second, func() bool {
		mu.Lock()
		done := loaded
		mu.Unlock()
		if done {
			v := app.Query(sel)
			return len(v) == 1 && v[0].Style.Opacity == 1
		}
		return app.Exists("id:message")
	})
	mu.Lock()
	defer mu.Unlock()
	return app, loaded
}

// halves is a w×h picture, its left half a and its right half b.
func halves(w, h int, a, b color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := a
			if x >= w/2 {
				c = b
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

var (
	red  = color.RGBA{220, 40, 40, 255}
	blue = color.RGBA{40, 60, 220, 255}
)

func writePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, name string, args ...string) bool {
	t.Helper()
	if _, err := exec.LookPath(name); err != nil {
		return false
	}
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return true
}

// pixelAt returns the pixel at the fraction (fx, fy) of the photo's
// frame, from a capture of the window, in sRGB.
func pixelAt(t *testing.T, app *nsgotest.App, name string, fx, fy float64) color.RGBA {
	t.Helper()
	img := app.Capture()
	if img == nil {
		t.Fatal("no capture")
	}
	// Where the photo is in the window: below the macOS top bar.
	f := app.Find("id:photo:" + name).WindowFrame()
	// The stage fills the window's width while no panel shows.
	scale := float64(img.Bounds().Dx()) / float64(app.Find("id:stage").Frame.Size.Width)
	x := int((float64(f.Origin.X) + fx*float64(f.Size.Width)) * scale)
	y := int((float64(f.Origin.Y) + fy*float64(f.Size.Height)) * scale)
	r, g, b, _ := img.At(img.Bounds().Min.X+x, img.Bounds().Min.Y+y).RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}
}

func near8(a, b uint8, tol int) bool {
	d := int(a) - int(b)
	return d >= -tol && d <= tol
}

func reddish(c color.RGBA) bool   { return c.R > 150 && c.B < 120 }
func bluish(c color.RGBA) bool    { return c.B > 150 && c.R < 120 }
func ratio(f image.Point) float64 { return float64(f.X) / float64(f.Y) }

// TestFormatsOnMac opens each format of the requirements' table, made
// from the same 1200×600 picture, and checks it decodes and fits at 2:1.
func TestFormatsOnMac(t *testing.T) {
	onMac(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "source.png")
	writePNG(t, src, halves(1200, 600, red, blue))

	files := map[string]bool{} // path → made
	for _, f := range []struct{ ext, sips string }{
		{"jpg", "jpeg"}, {"png", "png"}, {"gif", "gif"}, {"bmp", "bmp"}, {"tiff", "tiff"},
		{"heic", "heic"}, {"avif", "avif"}, {"jp2", "jp2"}, {"psd", "psd"},
	} {
		out := filepath.Join(dir, "photo."+f.ext)
		files[out] = run(t, "sips", "-s", "format", f.sips, src, "--out", out)
	}
	webp := filepath.Join(dir, "photo.webp")
	files[webp] = run(t, "cwebp", "-quiet", src, "-o", webp)
	svg := filepath.Join(dir, "photo.svg")
	if err := os.WriteFile(svg, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="600"><rect width="600" height="600" fill="#dc2828"/><rect x="600" width="600" height="600" fill="#283cdc"/></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	files[svg] = true
	// Camera RAW: Pica can't make one, so a folder of real ones is given.
	if raws := os.Getenv("PICA_RAW_SAMPLES"); raws != "" {
		found, _ := filepath.Glob(filepath.Join(raws, "*"))
		for _, f := range found {
			files[f] = true
		}
	}

	for path, made := range files {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			if !made {
				t.Skip("the tool that makes it isn't installed")
			}
			app, ok := showLoaded(t, path, 600, 400)
			if !ok {
				t.Fatalf("%s didn't load:\n%s", name, app.Dump())
			}
			f := frameOf(app, name)
			if f.Size.Width < 599 && f.Size.Height < 399 {
				t.Errorf("%s shows at %+v: it should fill the 600×400 window along one side", name, f.Size)
			}
			if filepath.Dir(path) == dir {
				if r := ratio(image.Pt(int(f.Size.Width*100), int(f.Size.Height*100))); r < 1.98 || r > 2.02 {
					t.Errorf("%s shows at %+v, want 2:1", name, f.Size)
				}
				if c := pixelAt(t, app, name, 0.25, 0.5); !reddish(c) {
					t.Errorf("%s's left half shows %v, want red", name, c)
				}
			}
			t.Logf("%s: %v × %v points", name, f.Size.Width, f.Size.Height)
		})
	}
}

// TestOrientationOnMac opens a JPEG stored on its side, its EXIF saying
// to turn it a quarter clockwise: it shows upright, taller than wide,
// its stored left half on top.
func TestOrientationOnMac(t *testing.T) {
	onMac(t)
	data, err := exiftest.OrientedJPEG(halves(400, 200, red, blue), 6)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sideways.jpg")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	app, ok := showLoaded(t, path, 600, 600)
	if !ok {
		t.Fatalf("didn't load:\n%s", app.Dump())
	}
	f := frameOf(app, "sideways.jpg")
	if r := float64(f.Size.Height / f.Size.Width); r < 1.98 || r > 2.02 {
		t.Fatalf("shows at %+v, want 1:2 upright", f.Size)
	}
	if top, bottom := pixelAt(t, app, "sideways.jpg", 0.5, 0.25), pixelAt(t, app, "sideways.jpg", 0.5, 0.75); !reddish(top) || !bluish(bottom) {
		t.Fatalf("top %v, bottom %v: want red over blue", top, bottom)
	}
}

// animated writes a two-frame animation, red then blue, 150 ms each, in
// the format ext names, and says whether it could.
func animated(t *testing.T, dir, ext string) (string, bool) {
	t.Helper()
	path := filepath.Join(dir, "anim."+ext)
	frames := []color.RGBA{red, blue}
	if ext == "gif" {
		pal := color.Palette{red, blue}
		g := &gif.GIF{}
		for i := range frames {
			img := image.NewPaletted(image.Rect(0, 0, 200, 100), pal)
			for p := range img.Pix {
				img.Pix[p] = uint8(i)
			}
			g.Image, g.Delay = append(g.Image, img), append(g.Delay, 15)
		}
		var b bytes.Buffer
		if err := gif.EncodeAll(&b, g); err != nil {
			t.Fatal(err)
		}
		return path, os.WriteFile(path, b.Bytes(), 0o644) == nil
	}
	var pngs []string
	for i, c := range frames {
		p := filepath.Join(dir, "frame"+string(rune('0'+i))+".png")
		writePNG(t, p, halves(200, 100, c, c))
		pngs = append(pngs, p)
	}
	prefix := map[string]string{"png": "apng:", "webp": "webp:"}[ext]
	args := append([]string{"-delay", "15", "-loop", "0"}, pngs...)
	return path, run(t, "magick", append(args, prefix+path)...)
}

// TestAnimationPlaysOnMac shows animated GIF, APNG and WebP pictures and
// watches both frames come up.
func TestAnimationPlaysOnMac(t *testing.T) {
	onMac(t)
	for _, ext := range []string{"gif", "png", "webp"} {
		t.Run(ext, func(t *testing.T) {
			path, made := animated(t, t.TempDir(), ext)
			if !made {
				t.Skip("magick isn't installed")
			}
			app, ok := showLoaded(t, path, 400, 300)
			if !ok {
				t.Fatalf("didn't load:\n%s", app.Dump())
			}
			sawRed, sawBlue := false, false
			for end := time.Now().Add(2 * time.Second); time.Now().Before(end) && !(sawRed && sawBlue); {
				c := pixelAt(t, app, filepath.Base(path), 0.5, 0.5)
				sawRed, sawBlue = sawRed || reddish(c), sawBlue || bluish(c)
				time.Sleep(40 * time.Millisecond)
			}
			if !sawRed || !sawBlue {
				t.Fatalf("frames seen: red %v, blue %v; want both", sawRed, sawBlue)
			}
		})
	}
}

// TestColorProfileOnMac shows a picture whose pixels are in ROMM RGB
// (ProPhoto), a profile far wider than sRGB, and checks the window shows
// it as ColorSync converts it to sRGB, as Preview does; the same pixels
// without a profile would show far duller.
func TestColorProfileOnMac(t *testing.T) {
	onMac(t)
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.png")
	c := color.RGBA{60, 150, 90, 255}
	writePNG(t, plain, halves(300, 200, c, c))
	tagged := filepath.Join(dir, "tagged.png")
	expected := filepath.Join(dir, "expected.png")
	run(t, "sips", "-e", "/System/Library/ColorSync/Profiles/ROMM RGB.icc", plain, "--out", tagged)
	run(t, "sips", "-m", "/System/Library/ColorSync/Profiles/sRGB Profile.icc", tagged, "--out", expected)
	f, err := os.Open(expected)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(150, 100).RGBA()
	want := color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}
	if near8(want.G, c.G, 15) && near8(want.R, c.R, 15) {
		t.Fatalf("ROMM RGB %v converts to sRGB %v, too close to tell apart", c, want)
	}

	app, ok := showLoaded(t, tagged, 600, 400)
	if !ok {
		t.Fatalf("didn't load:\n%s", app.Dump())
	}
	got := pixelAt(t, app, "tagged.png", 0.5, 0.5)
	if !near8(got.R, want.R, 8) || !near8(got.G, want.G, 8) || !near8(got.B, want.B, 8) {
		t.Fatalf("shows %v; ColorSync makes it %v in sRGB (unmanaged it would be %v)", got, want, c)
	}
	t.Logf("ROMM RGB %v shows as %v; ColorSync's sRGB %v", c, got, want)
}

// TestInfoPanelInvalidUTF8OnMac verifies that malformed non-UTF-8 EXIF
// strings never reach CoreText and crash NSGo's apple.utf16Offsets.
func TestInfoPanelInvalidUTF8OnMac(t *testing.T) {
	onMac(t)
	path, err := exiftest.PhoneJPEG(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// 7-byte non-UTF-8 model ("Cam123\xff") mirrors the crash in apple.utf16Offsets.
	patched := bytes.Replace(raw, []byte("Apple\x00"), []byte("\x00\x00\x00\x00\x00\x00"), 1)
	patched = bytes.Replace(patched, []byte("iPhone 15 Pro\x00"), []byte("Cam123\xff\x00\x00\x00\x00\x00\x00\x00"), 1)
	if err := os.WriteFile(path, patched, 0o644); err != nil {
		t.Fatal(err)
	}
	app, ok := showLoaded(t, path, 800, 600)
	if !ok {
		t.Fatalf("photo didn't load:\n%s", app.Dump())
	}
	app.Key("i")
	slidePanels(app)
	app.WaitFor("text:Cam123", 2*time.Second)
}
