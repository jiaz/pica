package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/rawengine"
)

// TestRawLibraryBundledOnMac verifies that macOS builds bundle libpica_raw.dylib
// inside Contents/Frameworks and load it with a matching ABI.
func TestRawLibraryBundledOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("verifies bundled macOS library: nsgo test -target macos")
	}
	e := rawengine.NewNative()
	defer e.Close()
	if !e.Available() {
		t.Fatalf("libpica_raw.dylib is not available in macOS build (err=%v)", rawengine.LoadError())
	}
	p := rawengine.LibraryPath()
	if !strings.HasSuffix(p, filepath.Join("Contents", "Frameworks", "libpica_raw.dylib")) {
		t.Fatalf("libpica_raw loaded from %q, want bundled Contents/Frameworks/libpica_raw.dylib", p)
	}
}

// wallpapers is macOS's own folder of HEIC photos: 6016 pixels square, in
// Display P3, on every Mac, the CI runners included.
const wallpapers = "/System/Library/Desktop Pictures"

// TestSystemDecodesHEICOnMac opens macOS's wallpapers in a real window:
// ImageIO decodes HEIC, which Go can't, and the photo shows fitted.
// Run it with nsgo test -target macos; headless it has nothing to decode.
func TestSystemDecodesHEICOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("decodes with the platform: nsgo test -target macos")
	}
	photo := filepath.Join(wallpapers, "Mac Blue.heic")
	if _, err := os.Stat(photo); err != nil {
		t.Skip("no wallpapers on this Mac")
	}
	// A real platform drops nothing a test makes up: open it as a launch does.
	launchPath = photo
	t.Cleanup(func() { launchPath = "" })
	// A 900×600 stage under the top bar.
	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600+titleBarHeight))
	shown(t, app, "Mac Blue.heic")
	if f := app.Find("id:photo:Mac Blue.heic").Frame; f.Size.Width != 600 || f.Size.Height != 600 || f.Origin.X != 150 {
		t.Fatalf("frame = %+v, want 600×600 at x 150", f)
	}
	app.Screenshot("heic")
	start := time.Now()
	app.Key("right")
	shown(t, app, "Mac Pink.heic")
	t.Logf("next photo shown after %v", time.Since(start))
	app.Screenshot("heic-next")
}
