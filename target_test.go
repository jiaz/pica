package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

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
	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600))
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
