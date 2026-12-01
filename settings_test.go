package main

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/thumbcache"
)

// persistedJSON formats a value the way core.NewPersisted stores it so tests
// can seed storage across simulated launches.
func persistedJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(struct {
		Version int `json:"version"`
		Value   any `json:"value"`
	}{Value: v})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestStartupLastFolderOpensRememberedDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Kyoto")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Pre-create a photo before starting the app so startup opens it immediately.
	tmp := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} })
	writeTestPhoto(t, tmp, dir, "a.png", image.Pt(400, 300))

	app := nsgotest.Start(t, Root,
		nsgotest.Size(800, 600),
		nsgotest.Storage(map[string]string{
			"startup.mode":    persistedJSON(t, startupLast),
			"startup.lastDir": persistedJSON(t, dir),
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(filepath.Join(dir, "a.png")): {Width: 400, Height: 300},
	}
	shown(t, app, "a.png")
	app.Surface("title:a.png")
}

func TestStartupMissingLastFolderFallsBackToEmpty(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "DeletedAlbum")
	app := nsgotest.Start(t, Root,
		nsgotest.Size(800, 600),
		nsgotest.Storage(map[string]string{
			"startup.mode":    persistedJSON(t, startupLast),
			"startup.lastDir": persistedJSON(t, missing),
		}),
	)
	app.Find("text:Open a photo")
	if app.Exists("id:message") {
		t.Fatal("missing saved startup folder should fall back silently to empty window")
	}
}

func TestStartupDefaultFolderOpensPicturesOrCustomDir(t *testing.T) {
	pics := filepath.Join(t.TempDir(), "Pictures")
	custom := filepath.Join(t.TempDir(), "Favorites")
	if err := os.MkdirAll(pics, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(custom, 0o755); err != nil {
		t.Fatal(err)
	}
	helper := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} })
	writeTestPhoto(t, helper, pics, "from-pics.png", image.Pt(400, 300))
	writeTestPhoto(t, helper, custom, "from-custom.png", image.Pt(400, 300))

	// Default folder with no custom override opens system Pictures.
	appPics := nsgotest.Start(t, Root,
		nsgotest.Size(800, 600),
		nsgotest.UserDirs(map[core.StandardDir]string{core.PicturesDir: pics}),
		nsgotest.Storage(map[string]string{
			"startup.mode": persistedJSON(t, startupFolder),
		}),
	)
	appPics.ImageSizes = map[string]core.Size{
		fileURL(filepath.Join(pics, "from-pics.png")): {Width: 400, Height: 300},
	}
	shown(t, appPics, "from-pics.png")

	// Default folder with custom path opens that custom folder instead.
	appCustom := nsgotest.Start(t, Root,
		nsgotest.Size(800, 600),
		nsgotest.UserDirs(map[core.StandardDir]string{core.PicturesDir: pics}),
		nsgotest.Storage(map[string]string{
			"startup.mode":   persistedJSON(t, startupFolder),
			"startup.folder": persistedJSON(t, custom),
		}),
	)
	appCustom.ImageSizes = map[string]core.Size{
		fileURL(filepath.Join(custom, "from-custom.png")): {Width: 400, Height: 300},
	}
	shown(t, appCustom, "from-custom.png")
}

func TestStartupEmptyIgnoresSavedLastFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Kyoto")
	helper := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} })
	writeTestPhoto(t, helper, dir, "a.png", image.Pt(400, 300))

	app := nsgotest.Start(t, Root,
		nsgotest.Size(800, 600),
		nsgotest.Storage(map[string]string{
			"startup.mode":    persistedJSON(t, startupEmpty),
			"startup.lastDir": persistedJSON(t, dir),
		}),
	)
	app.Find("text:Open a photo")
}

func TestLaunchPathOverridesStartupFolder(t *testing.T) {
	saved := filepath.Join(t.TempDir(), "Saved")
	opened := filepath.Join(t.TempDir(), "Opened")
	helper := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} })
	writeTestPhoto(t, helper, saved, "old.png", image.Pt(400, 300))
	openedPhoto := writeTestPhoto(t, helper, opened, "new.png", image.Pt(400, 300))

	prev := launchPath
	launchPath = openedPhoto
	t.Cleanup(func() { launchPath = prev })

	app := nsgotest.Start(t, Root,
		nsgotest.Size(800, 600),
		nsgotest.Storage(map[string]string{
			"startup.mode":    persistedJSON(t, startupLast),
			"startup.lastDir": persistedJSON(t, saved),
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(openedPhoto): {Width: 400, Height: 300},
	}
	shown(t, app, "new.png")
}

func TestSettingsWindowControlsStartupAndInterfacePreferences(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless multi-window test with mocked directory picker")
	}
	pics := filepath.Join(t.TempDir(), "Pictures")
	custom := filepath.Join(t.TempDir(), "CustomPhotos")
	if err := os.MkdirAll(pics, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(custom, 0o755); err != nil {
		t.Fatal(err)
	}

	app := nsgotest.Start(t, Root,
		nsgotest.Size(900, 600),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}),
		nsgotest.UserDirs(map[core.StandardDir]string{core.PicturesDir: pics}),
	)
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory {
		return []core.Directory{{Name: filepath.Base(custom), Path: custom}}
	}

	// Open standalone Settings window with Cmd+,.
	app.Key("mod+,")
	settings := app.Surface("title:Settings")
	settings.Find("id:settings-window")

	// Default startup option is "Last opened folder".
	if !settings.Find("id:settings-startup-last").Props.Checked {
		t.Fatal("default startup option should be Last opened folder")
	}

	// Switch to Empty window, then choose a custom default folder.
	settings.Press("id:settings-startup-empty")
	if !settings.Find("id:settings-startup-empty").Props.Checked {
		t.Fatal("Empty window option did not check")
	}
	settings.Press("id:settings-choose-folder")
	if !settings.Find("id:settings-startup-folder").Props.Checked {
		t.Fatal("choosing a default folder should select Default folder mode")
	}
	settings.WaitFor("id:settings-reset-folder", time.Second)
	settings.Press("id:settings-reset-folder")
	settings.WaitForGone("id:settings-reset-folder", time.Second)

	// Interface toggles update the main window live.
	settings.Press("id:settings-switch-sidebar")
	app.WaitFor("id:sidebar", time.Second)
	settings.Press("id:settings-switch-sidebar")
	app.WaitForGone("id:sidebar", time.Second)

	// Closing the Settings window returns to just the main window.
	if !settings.Close() {
		t.Fatal("Close() did not close Settings window")
	}
	if n := len(app.Surfaces()); n != 1 {
		t.Fatalf("after Close: got %d open surfaces, want 1", n)
	}
}

func TestSettingsThumbnailCacheLimitAndClear(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless test with isolated temporary thumbnail cache")
	}
	cacheDir := filepath.Join(t.TempDir(), "thumbs")
	cache := thumbcache.New(cacheDir, thumbcache.DefaultMaxBytes)

	// Seed two cached thumbnail files directly in the isolated cache dir.
	for _, rel := range []string{"aa/aa01.jpg", "bb/bb02.jpg"} {
		p := filepath.Join(cacheDir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, 4096), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	prevDefault := defaultThumbCache
	defaultThumbCache = func() *thumbcache.Cache { return cache }
	t.Cleanup(func() { defaultThumbCache = prevDefault })

	app := nsgotest.Start(t, Root,
		nsgotest.Size(900, 600),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}),
	)

	// Default cache limit is 512 MB.
	if got := cache.MaxBytes(); got != 512<<20 {
		t.Fatalf("default cache MaxBytes = %d, want %d", got, 512<<20)
	}

	app.Key("mod+,")
	settings := app.Surface("title:Settings")
	settings.Find("id:settings-window")
	if !settings.Find("id:settings-cache-512").Props.Selected {
		t.Fatal("512 MB cache preset should be selected by default")
	}

	// Disk usage reports the two seeded thumbnails.
	settings.WaitFor("text:8 KB (2 thumbnails)", time.Second)

	// Switching cache limit to 1 GB updates the underlying cache budget live.
	settings.Press("id:settings-cache-1024")
	if !settings.Find("id:settings-cache-1024").Props.Selected {
		t.Fatal("1 GB cache preset should be selected after press")
	}
	if got := cache.MaxBytes(); got != 1024<<20 {
		t.Fatalf("cache MaxBytes after pressing 1 GB = %d, want %d", got, 1024<<20)
	}

	// Pressing Clear Cache empties the disk cache and updates the status readout.
	settings.Press("id:settings-clear-cache")
	settings.WaitFor("text:No cached thumbnails", time.Second)
	if st := cache.Stats(); st.Files != 0 {
		t.Fatalf("cache.Stats() after Clear Cache = %+v, want 0 files", st)
	}

	// Persisted limit applies automatically on the next launch.
	cache2 := thumbcache.New(filepath.Join(t.TempDir(), "thumbs2"), thumbcache.DefaultMaxBytes)
	defaultThumbCache = func() *thumbcache.Cache { return cache2 }
	_ = nsgotest.Start(t, Root,
		nsgotest.Size(900, 600),
		nsgotest.Storage(map[string]string{
			"cache.maxMB": persistedJSON(t, 2048),
		}),
	)
	if got := cache2.MaxBytes(); got != 2048<<20 {
		t.Fatalf("restored cache MaxBytes = %d, want %d", got, 2048<<20)
	}
}

func TestGroupRawJpegTogglesLiveAndShowsPairedFileInInfo(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless multi-window test with synthetic RAW + JPEG files")
	}
	dir := filepath.Join(t.TempDir(), "Shoot")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	helper := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} })
	jpgA := writeTestPhoto(t, helper, dir, "DSC0001.JPG", image.Pt(600, 400))
	arwA := filepath.Join(dir, "DSC0001.ARW")
	if err := os.WriteFile(arwA, []byte("raw"), 0o644); err != nil {
		t.Fatal(err)
	}
	jpgB := writeTestPhoto(t, helper, dir, "DSC0002.JPG", image.Pt(600, 400))

	app := nsgotest.Start(t, Root,
		nsgotest.Size(900, 600),
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(jpgA): {Width: 600, Height: 400},
		fileURL(arwA): {Width: 600, Height: 400},
		fileURL(jpgB): {Width: 600, Height: 400},
	}

	// Open the folder ungrouped by default: 3 items (DSC0001.ARW, DSC0001.JPG, DSC0002.JPG).
	app.DropFiles("id:stage", fileURL(jpgA))
	shown(t, app, "DSC0001.JPG")
	app.WaitFor("id:nav-position", time.Second)
	if got := app.Find("id:nav-position").Text; got != "2 / 3" {
		t.Fatalf("ungrouped nav position = %q, want 2 / 3", got)
	}

	// Open Info panel: no Paired file row yet.
	app.Key("i")
	app.WaitFor("id:info", time.Second)
	if app.Exists("text:Paired file") {
		t.Fatal("Paired file row should not show when Group RAW + JPEG is off")
	}

	// Toggle Group RAW + JPEG on in Settings: collapses to 2 items, reveals the
	// Default in pair option (JPEG selected), and shows companion RAW in Info.
	app.Key("mod+,")
	settings := app.Surface("title:Settings")
	if settings.Exists("id:settings-pair-prefer-row") {
		t.Fatal("Default in pair option should be hidden while Group RAW + JPEG is off")
	}
	settings.Press("id:settings-switch-group-pairs")
	settings.WaitFor("id:settings-pair-prefer-row", time.Second)
	if !settings.Find("id:settings-pair-prefer-jpeg").Props.Selected {
		t.Fatal("JPEG should be selected by default in Default in pair")
	}
	if settings.Find("id:settings-pair-prefer-raw").Props.Selected {
		t.Fatal("RAW should not be selected by default in Default in pair")
	}
	app.WaitUntil(time.Second, func() bool {
		return app.Find("id:nav-position").Text == "1 / 2"
	})
	app.WaitFor("text:Paired file", time.Second)
	app.WaitFor("text:DSC0001.ARW", time.Second)

	// Choosing RAW as the default switches the grouped pair live to DSC0001.ARW
	// with DSC0001.JPG as its paired file.
	settings.Press("id:settings-pair-prefer-raw")
	if !settings.Find("id:settings-pair-prefer-raw").Props.Selected {
		t.Fatal("RAW should be selected after pressing settings-pair-prefer-raw")
	}
	shown(t, app, "DSC0001.ARW")
	app.WaitUntil(time.Second, func() bool {
		return app.Find("id:info-name").Text == "DSC0001.ARW"
	})
	app.WaitFor("text:DSC0001.JPG", time.Second)

	// Switching default back to JPEG restores DSC0001.JPG live.
	settings.Press("id:settings-pair-prefer-jpeg")
	shown(t, app, "DSC0001.JPG")
	app.WaitUntil(time.Second, func() bool {
		return app.Find("id:info-name").Text == "DSC0001.JPG"
	})

	// Stepping right skips DSC0001.ARW and lands directly on DSC0002.JPG.
	app.Key("right")
	shown(t, app, "DSC0002.JPG")
	if got := app.Find("id:nav-position").Text; got != "2 / 2" {
		t.Fatalf("grouped next nav position = %q, want 2 / 2", got)
	}

	// Toggling off hides Default in pair and ungroups live while keeping DSC0002.JPG selected.
	settings.Press("id:settings-switch-group-pairs")
	settings.WaitForGone("id:settings-pair-prefer-row", time.Second)
	app.WaitUntil(time.Second, func() bool {
		return app.Find("id:nav-position").Text == "3 / 3"
	})
	if got := app.Find("id:info-name").Text; got != "DSC0002.JPG" {
		t.Fatalf("after ungrouping, info-name = %q, want DSC0002.JPG", got)
	}
}

func TestGroupRawJpegPreferRAWPersistsAndTrashRevealsJPEG(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless test with mocked Trash")
	}
	dir := filepath.Join(t.TempDir(), "Shoot")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	helper := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} })
	jpgA := writeTestPhoto(t, helper, dir, "DSC0001.JPG", image.Pt(600, 400))
	arwA := filepath.Join(dir, "DSC0001.ARW")
	if err := os.WriteFile(arwA, []byte("raw"), 0o644); err != nil {
		t.Fatal(err)
	}
	jpgB := writeTestPhoto(t, helper, dir, "DSC0002.JPG", image.Pt(600, 400))

	app := nsgotest.Start(t, Root,
		nsgotest.Size(900, 600),
		nsgotest.Storage(map[string]string{
			"view.groupRawJpeg":       persistedJSON(t, true),
			"view.groupRawJpegPrefer": persistedJSON(t, pairPreferRAW),
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(jpgA): {Width: 600, Height: 400},
		fileURL(arwA): {Width: 600, Height: 400},
		fileURL(jpgB): {Width: 600, Height: 400},
	}

	// Dropping the paired JPEG maps to its preferred primary RAW.
	app.DropFiles("id:stage", fileURL(jpgA))
	shown(t, app, "DSC0001.ARW")
	app.WaitUntil(time.Second, func() bool {
		return app.Find("id:nav-position").Text == "1 / 2"
	})

	// Trashing the RAW removes only the RAW and reveals its companion JPEG.
	app.Key("mod+backspace")
	app.WaitUntil(time.Second, func() bool {
		return len(app.TrashedFiles) == 1
	})
	if app.TrashedFiles[0] != arwA {
		t.Fatalf("trashed %q, want %q", app.TrashedFiles[0], arwA)
	}
	app.WaitUntil(time.Second, func() bool {
		return app.Exists("id:photo:DSC0001.JPG")
	})
}

func TestGroupRawJpegTrashRevealsCompanionRAW(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless test with mocked Trash")
	}
	dir := filepath.Join(t.TempDir(), "Shoot")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	helper := nsgotest.Start(t, func(*core.Scope) core.Node { return core.View{} })
	jpgA := writeTestPhoto(t, helper, dir, "DSC0001.JPG", image.Pt(600, 400))
	arwA := filepath.Join(dir, "DSC0001.ARW")
	if err := os.WriteFile(arwA, []byte("raw"), 0o644); err != nil {
		t.Fatal(err)
	}
	jpgB := writeTestPhoto(t, helper, dir, "DSC0002.JPG", image.Pt(600, 400))

	app := nsgotest.Start(t, Root,
		nsgotest.Size(900, 600),
		nsgotest.Storage(map[string]string{
			"view.groupRawJpeg": persistedJSON(t, true),
		}),
	)
	app.ImageSizes = map[string]core.Size{
		fileURL(jpgA): {Width: 600, Height: 400},
		fileURL(arwA): {Width: 600, Height: 400},
		fileURL(jpgB): {Width: 600, Height: 400},
	}

	// Dropping the paired RAW directly maps to its primary JPEG.
	app.DropFiles("id:stage", fileURL(arwA))
	shown(t, app, "DSC0001.JPG")
	app.WaitUntil(time.Second, func() bool {
		return app.Find("id:nav-position").Text == "1 / 2"
	})

	// Trashing the JPEG removes only the JPEG and reveals its companion RAW.
	app.Key("mod+backspace")
	app.WaitUntil(time.Second, func() bool {
		return len(app.TrashedFiles) == 1
	})
	if app.TrashedFiles[0] != jpgA {
		t.Fatalf("trashed %q, want %q", app.TrashedFiles[0], jpgA)
	}
	app.WaitUntil(time.Second, func() bool {
		return app.Exists("id:photo:DSC0001.ARW")
	})
}
func TestSettingsWindowClosesOnEscapeAndCmdWOnMac(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("real macOS window close test")
	}
	app := nsgotest.Start(t, Root, nsgotest.Size(900, 600))

	app.Key("mod+,")
	settings := app.Surface("title:Settings")
	settings.Find("id:settings-window")
	settings.Key("escape")
	app.WaitUntil(2*time.Second, func() bool { return len(app.Surfaces()) == 1 })

	app.Key("mod+,")
	settings = app.Surface("title:Settings")
	settings.Find("id:settings-window")
	settings.Key("mod+w")
	app.WaitUntil(2*time.Second, func() bool { return len(app.Surfaces()) == 1 })
}
