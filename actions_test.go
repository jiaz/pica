package main

import (
	"errors"
	"image"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestRotateTurnsTheViewAndFitsItTurned(t *testing.T) {
	app := zoomed(t) // a.png, 2000×1000, fitted at 400×200 in 400×400
	app.Key("]")
	v := app.Find("id:photo:a.png")
	// Turned, it is 1000×2000: fitted at 200×400. Its view is laid out
	// unturned, 400×200, around the same center, and turned 90°.
	if f := v.Frame; f.Size.Width != 400 || f.Size.Height != 200 || f.Origin.X != 0 || f.Origin.Y != 100 {
		t.Fatalf("turned frame = %+v, want 400×200 at 0, 100", f)
	}
	if r := v.Style.Transform.Rotate; r != 90 {
		t.Fatalf("rotation = %v, want 90", r)
	}
	app.Key("1") // actual size of the turned photo: taller than wide
	if f := app.Find("id:photo:a.png").Frame; f.Size.Width != 2000 || f.Origin.Y != (400-1000)/2 {
		t.Fatalf("turned at actual size: frame = %+v, want 2000×1000 laid out unturned", f)
	}
	app.Key("[")
	if r := app.Find("id:photo:a.png").Style.Transform.Rotate; r != 0 {
		t.Fatalf("turned back: rotation = %v, want 0", r)
	}
	fitted(t, app, "a.png")
	// The file stays turned as the user left it while they look around.
	app.Key("[")
	app.Key("right")
	shown(t, app, "b.png")
	app.Key("left")
	shown(t, app, "a.png")
	if r := app.Find("id:photo:a.png").Style.Transform.Rotate; r != 270 {
		t.Fatalf("back on a.png: rotation = %v, want 270", r)
	}
}

func TestTrashShowsTheNextPhoto(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(400, 400))
	dir := photos(t, app, image.Pt(10, 10), image.Pt(10, 10), image.Pt(10, 10))
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "b.png")))
	shown(t, app, "b.png")
	app.Key("mod+backspace")
	shown(t, app, "c.png")
	if want := []string{filepath.Join(dir, "b.png")}; !slices.Equal(app.TrashedFiles, want) {
		t.Fatalf("trashed %q, want %q", app.TrashedFiles, want)
	}
	app.Key("mod+backspace") // the last: the one before shows
	shown(t, app, "a.png")
	app.Key("mod+backspace")
	app.WaitFor("text:Open a photo", time.Second)
}

func TestTrashThatFailsSaysSo(t *testing.T) {
	app := nsgotest.Start(t, Root, nsgotest.Size(400, 400), nsgotest.PendingAlerts())
	dir := photos(t, app, image.Pt(10, 10), image.Pt(10, 10))
	app.TrashFile = func(string) (string, error) { return "", errors.New("read-only volume") }
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")
	app.Key("mod+backspace")
	if a := app.Alerts(); len(a) != 1 || a[0].Title != "Pica couldn't move “a.png” to the Trash." || a[0].Message != "read-only volume" {
		t.Fatalf("alerts = %+v", a)
	}
	app.Answer(0)
	shown(t, app, "a.png")
}

func TestCopyPutsThePhotoOnTheClipboard(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("copies the file and its image on macOS")
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(400, 400))
	dir := photos(t, app, image.Pt(10, 10))
	path := filepath.Join(dir, "a.png")
	app.DropFiles("id:stage", fileURL(path))
	shown(t, app, "a.png")
	app.Key("mod+c")
	app.WaitUntil(time.Second, func() bool { return len(app.ClipboardItems) == 1 })
	reps := app.ClipboardItems[0].Representations
	if len(reps) != 2 || reps[0].Type != "public.file-url" || string(reps[0].Data) != fileURL(path) || reps[1].Type != "public.png" {
		t.Fatalf("clipboard = %+v", reps)
	}
}

func TestCopyPathCopiesPhotoPathViaShortcutMenuAndGrid(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses manual clock advancement")
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(800, 600))

	// With no photo open, shortcut is a no-op and no toast mounts.
	app.Key("mod+alt+c")
	if app.Clipboard != "" {
		t.Fatalf("empty window copied %q, want empty", app.Clipboard)
	}
	if app.Exists("id:copy-toast") {
		t.Fatal("copy toast mounted with no photo open")
	}

	dir := photos(t, app, image.Pt(10, 10), image.Pt(10, 10), image.Pt(10, 10))
	aPath := filepath.Join(dir, "a.png")
	bPath := filepath.Join(dir, "b.png")
	cPath := filepath.Join(dir, "c.png")
	app.DropFiles("id:stage", fileURL(aPath))
	shown(t, app, "a.png")

	// Shortcut copies current photo's full path and shows toast briefly.
	app.Key("mod+alt+c")
	if app.Clipboard != aPath {
		t.Fatalf("mod+alt+c clipboard = %q, want %q", app.Clipboard, aPath)
	}
	toast := app.WaitFor("id:copy-toast", time.Second)
	if toast.Style.Opacity != 1 {
		t.Fatalf("copy toast opacity = %v, want 1", toast.Style.Opacity)
	}
	if got := app.Find("id:copy-toast-text").Text; got != "Copied File Path" {
		t.Fatalf("copy toast text = %q, want Copied File Path", got)
	}
	app.Advance(copyNoticeDuration + time.Millisecond)
	if op := app.Find("id:copy-toast").Style.Opacity; op != 0 {
		t.Fatalf("copy toast did not fade out: opacity = %v", op)
	}

	// Step to b.png and invoke Edit > Copy File Path from the application menu.
	app.Key("right")
	shown(t, app, "b.png")
	app.ChooseMenu("Edit", "Copy File Path")
	if app.Clipboard != bPath {
		t.Fatalf("Edit > Copy File Path clipboard = %q, want %q", app.Clipboard, bPath)
	}
	if op := app.Find("id:copy-toast").Style.Opacity; op != 1 {
		t.Fatalf("copy toast did not reappear: opacity = %v", op)
	}

	// Step in Grid view and invoke Photo > Copy File Path.
	app.Key("g")
	app.WaitFor("id:grid", time.Second)
	app.Key("right")
	app.ChooseMenu("Photo", "Copy File Path")
	if app.Clipboard != cPath {
		t.Fatalf("grid Photo > Copy File Path clipboard = %q, want %q", app.Clipboard, cPath)
	}
}
