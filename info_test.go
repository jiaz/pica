package main

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/clipinfo"
	"github.com/jiaz/pica/internal/exiftest"
	"github.com/jiaz/pica/internal/rawengine/rawenginetest"
)

func TestInfoPanelSaysWhatThePhotoSays(t *testing.T) {
	rawenginetest.Require(t)
	app := nsgotest.Start(t, Root, nsgotest.Size(800, 600))
	path, err := exiftest.PhoneJPEG(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app.ImageSizes = map[string]core.Size{fileURL(path): {Width: 4032, Height: 3024}}
	app.DropFiles("id:stage", fileURL(path))
	shown(t, app, "IMG_0001.jpg")
	if app.Exists("id:info") {
		t.Fatal("the info panel shows before it's asked for")
	}
	fit := frameOf(app, "IMG_0001.jpg")

	app.Key("i")
	app.WaitFor("text:Apple iPhone 15 Pro", time.Second)
	for _, want := range []string{
		"IMG_0001.jpg", homeAbbreviated(filepath.Dir(path)), "4032 × 3024 (12.2 MP)", "JPG", "Color profile", "Display P3",
		"50 mm (75 mm in 35 mm)", "ƒ/1.8", "1/125 s", "200", "−2/3 EV", "Did not fire",
		"November 20, 2026", "UTC−08:00", "47.6100° N, 122.2000° W",
	} {
		if !strings.Contains(strings.Join(app.Texts(), "\n"), want) {
			t.Errorf("the panel doesn't say %q:\n%s", want, strings.Join(app.Texts(), "\n"))
		}
	}
	// The photo fits the room left beside the panel.
	if f := frameOf(app, "IMG_0001.jpg"); f.Size.Width >= fit.Size.Width || f.Origin.X+f.Size.Width > 800-infoWidth {
		t.Fatalf("photo's frame beside the panel = %+v, before %+v", f, fit)
	}
	app.Key("i")
	app.WaitForGone("id:info", time.Second)
}

func TestInfoPanelFollowsThePhoto(t *testing.T) {
	app := nsgotest.Start(t, Root)
	dir := photos(t, app, image.Pt(10, 10), image.Pt(10, 10))
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")
	app.Key("i")
	app.WaitFor("id:info", time.Second)
	app.Key("right")
	app.WaitFor("id:info-name", time.Second)
	if got := app.Find("id:info-name").Text; got != "b.png" {
		t.Fatalf("the panel names %q, want b.png", got)
	}
	// The name is Info's first row, under File, not a header of its own.
	if !app.Exists("id:info >> id:info-name") || !app.Exists("id:info >> text:Name") {
		t.Fatal("the photo's name isn't a row of the Info section")
	}
	if app.Exists("id:right-sidebar-header") || app.Exists("id:right-sidebar-subtitle") {
		t.Fatal("the Inspector still has a header above its sections")
	}
}

func TestHomeAbbreviated(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	if got := homeAbbreviated(filepath.Join(home, "Pictures", "Trip")); got != filepath.Join("~", "Pictures", "Trip") {
		t.Fatalf("homeAbbreviated = %q", got)
	}
	if got := homeAbbreviated(home + "x"); got != home+"x" {
		t.Fatalf("homeAbbreviated(%q) = %q, want it unchanged", home+"x", got)
	}
}

func TestInfoPanelCopyPathButton(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600))
	dir := photos(t, app, image.Pt(10, 10))
	path := filepath.Join(dir, "a.png")
	app.DropFiles("id:stage", fileURL(path))
	shown(t, app, "a.png")
	app.Key("i")
	app.WaitFor("id:info-copy-path", time.Second)
	app.Press("id:info-copy-path")
	if app.Clipboard != path {
		t.Fatalf("info copy path button copied %q, want %q", app.Clipboard, path)
	}
	if got := app.WaitFor("id:copy-toast-text", time.Second).Text; got != "Copied File Path" {
		t.Fatalf("copy toast text = %q, want Copied File Path", got)
	}
}

func TestInfoPanelOnAClip(t *testing.T) {
	recorded := time.Date(2026, 12, 5, 10, 31, 22, 0, time.FixedZone("", -8*3600))
	prev := readClipInfo
	readClipInfo = func(p string) (clipinfo.Info, error) {
		if filepath.Base(p) == "b.mp4" {
			return clipinfo.Info{Length: 8 * time.Second, Width: 1920, Height: 1080, Recorded: recorded}, nil
		}
		return clipinfo.Info{}, clipinfo.ErrUnreadable
	}
	t.Cleanup(func() { readClipInfo = prev })
	app, dir, _ := clipApp(t)
	// c.MOV says nothing of itself: its file's modification time stands in.
	modified := time.Date(2026, 11, 20, 15, 4, 0, 0, time.Local)
	if err := os.Chtimes(filepath.Join(dir, "c.MOV"), modified, modified); err != nil {
		t.Fatal(err)
	}
	app.Key("i")
	app.WaitFor("id:info", time.Second)
	app.Key("right")
	arriveAtClip(t, app, "b.mp4")
	app.WaitFor("text:1920 × 1080", time.Second)
	texts := func() string { return strings.Join(app.Texts(), "\n") }
	for _, want := range []string{"b.mp4", "Size", fileSize(int64(len("not decoded headless"))), "Dimensions", "Length", "0:08", "MP4",
		"December 5, 2026", "UTC−08:00"} {
		if !strings.Contains(texts(), want) {
			t.Errorf("b.mp4: the panel doesn't say %q:\n%s", want, texts())
		}
	}
	// Nothing only a photo has.
	for _, not := range []string{"MP)", "Color profile", "CAMERA", "Paired file", "RAW profile"} {
		if strings.Contains(texts(), not) {
			t.Errorf("b.mp4: the panel says %q:\n%s", not, texts())
		}
	}
	app.Key("right")
	app.WaitFor("id:info-name", time.Second)
	app.WaitUntil(time.Second, func() bool { return app.Find("id:info-name").Text == "c.MOV" })
	app.WaitFor("text:November 20, 2026", time.Second)
	for _, want := range []string{"MOV", "Size"} {
		if !strings.Contains(texts(), want) {
			t.Errorf("c.MOV: the panel doesn't say %q:\n%s", want, texts())
		}
	}
	for _, not := range []string{"Dimensions", "Length", "UTC"} {
		if strings.Contains(texts(), not) {
			t.Errorf("c.MOV: the panel says %q, which its file doesn't give:\n%s", not, texts())
		}
	}
}
