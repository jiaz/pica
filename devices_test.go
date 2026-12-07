package main

import (
	"fmt"
	"image"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/cardwatch"
)

// fakeVolumes stands in for the system's volumes in headless tests: a test
// says what is mounted, and ejecting takes a volume away unless ejectErr
// says it fails.
type fakeVolumes struct {
	mu       sync.Mutex
	report   func([]cardwatch.Volume)
	vols     []cardwatch.Volume
	ejected  []string
	ejectErr error
}

// useFakeVolumes hands the viewer fakeVolumes' volumes for this test.
func useFakeVolumes(t *testing.T) *fakeVolumes {
	t.Helper()
	f := &fakeVolumes{}
	watch, eject := watchVolumes, ejectVolume
	watchVolumes, ejectVolume = f.watch, f.eject
	t.Cleanup(func() { watchVolumes, ejectVolume = watch, eject })
	return f
}

func (f *fakeVolumes) watch(report func([]cardwatch.Volume)) (func(), error) {
	f.mu.Lock()
	f.report = report
	vols := slices.Clone(f.vols)
	f.mu.Unlock()
	report(vols)
	return func() {
		f.mu.Lock()
		f.report = nil
		f.mu.Unlock()
	}, nil
}

func (f *fakeVolumes) started() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.report != nil
}

// set mounts vols, and only them, reporting them to a started watcher.
func (f *fakeVolumes) set(vols ...cardwatch.Volume) {
	f.mu.Lock()
	f.vols = slices.Clone(vols)
	report := f.report
	f.mu.Unlock()
	if report != nil {
		report(vols)
	}
}

func (f *fakeVolumes) eject(path string) error {
	f.mu.Lock()
	f.ejected = append(f.ejected, path)
	err := f.ejectErr
	rest := slices.DeleteFunc(slices.Clone(f.vols), func(v cardwatch.Volume) bool { return v.Path == path })
	f.mu.Unlock()
	if err != nil {
		return err
	}
	f.set(rest...)
	return nil
}

func (f *fakeVolumes) ejects() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.ejected)
}

// fakeCardDir builds a folder that looks like a card named UNTITLED, its
// DCIM holding one folder of photos per entry of folders (none in an entry
// of 0), and returns it as a mounted card. Photos are numbered DSC00001.png
// on across the folders in name order.
func fakeCardDir(t *testing.T, app *nsgotest.App, folders map[string]int) cardwatch.Volume {
	t.Helper()
	root := filepath.Join(t.TempDir(), "UNTITLED")
	dcim := filepath.Join(root, "DCIM")
	if err := os.MkdirAll(dcim, 0o755); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, name := range slices.Sorted(maps.Keys(folders)) {
		dir := filepath.Join(dcim, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for range folders[name] {
			n++
			writeTestPhoto(t, app, dir, fmt.Sprintf("DSC%05d.png", n), image.Pt(400, 300))
		}
	}
	return cardwatch.Volume{Path: root, Name: "UNTITLED", FSType: "exfat", Local: true, Total: 64 << 30, Free: 32 << 30, Card: true}
}

// startWithSidebar starts the app with its Folders sidebar open and the
// volume watcher started, as it is volumeWatchDelay after an empty window
// opens.
func startWithSidebar(t *testing.T, f *fakeVolumes) *nsgotest.App {
	t.Helper()
	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 640), nsgotest.Idiom(core.IdiomDesktop),
		nsgotest.Storage(map[string]string{"sidebar.shown": persistedJSON(t, true)}))
	app.WaitFor("id:sidebar", time.Second)
	if f.started() {
		t.Fatal("the volume watcher started with the window, before anything showed")
	}
	app.Advance(volumeWatchDelay)
	app.WaitUntil(time.Second, f.started)
	return app
}

// insertCard mounts card, alone, and waits for its row.
func insertCard(t *testing.T, app *nsgotest.App, f *fakeVolumes, card cardwatch.Volume) {
	t.Helper()
	f.set(card)
	app.WaitFor("id:sidebar-device:"+card.Name, time.Second)
}

func TestDevicesSectionShowsWhileACardIsIn(t *testing.T) {
	f := useFakeVolumes(t)
	app := startWithSidebar(t, f)
	if app.Exists("id:sidebar-devices") {
		t.Fatal("Devices shows with no card in")
	}

	card := fakeCardDir(t, app, map[string]int{"100MSDCF": 1})
	share := cardwatch.Volume{Path: "/Volumes/Photos", Name: "Photos", FSType: "smbfs"}
	stick := cardwatch.Volume{Path: "/Volumes/STICK", Name: "STICK", FSType: "exfat", Local: true}
	f.set(card, share, stick)
	app.WaitFor("id:sidebar-device:UNTITLED", time.Second)
	devices := app.Find("id:sidebar-devices").Frame.Origin.Y
	if places := app.Find("id:sidebar-places").Frame.Origin.Y; devices >= places {
		t.Fatalf("Devices (y=%v) should sit above Places (y=%v)", devices, places)
	}
	if app.Exists("id:sidebar-device:Photos") || app.Exists("id:sidebar-device:STICK") {
		t.Fatal("Devices lists a volume that isn't a card")
	}
	if got := app.Find("id:sidebar-eject:UNTITLED").Props.Label; got != "Eject “UNTITLED”" {
		t.Fatalf("Eject button label = %q", got)
	}

	// A share and a stick with no DCIM aren't cards.
	f.set(share, stick)
	app.WaitForGone("id:sidebar-devices", time.Second)
}

func TestCardRowOpensItsFirstFolderWithPhotos(t *testing.T) {
	f := useFakeVolumes(t)
	app := startWithSidebar(t, f)
	insertCard(t, app, f, fakeCardDir(t, app, map[string]int{"100MSDCF": 0, "101MSDCF": 2, "102MSDCF": 1}))

	app.Press("id:sidebar-device:UNTITLED")
	shown(t, app, "DSC00001.png")
	if got := app.Find("id:nav-folder").Text; got != "101MSDCF" {
		t.Fatalf("nav-folder = %q, want 101MSDCF", got)
	}
	app.WaitUntil(time.Second, func() bool { return app.Find("id:sidebar-device:UNTITLED").Props.Selected })

	// Another folder on the card keeps the row selected.
	app.WaitFor("id:sidebar-dir:102MSDCF", time.Second)
	app.Press("id:sidebar-dir:102MSDCF")
	shown(t, app, "DSC00003.png")
	if !app.Find("id:sidebar-device:UNTITLED").Props.Selected {
		t.Fatal("the card's row is not selected while one of its folders shows")
	}

	// A folder off the card doesn't.
	other := photos(t, app, image.Pt(400, 300))
	app.DropFiles("id:stage", fileURL(other))
	shown(t, app, "a.png")
	if app.Find("id:sidebar-device:UNTITLED").Props.Selected {
		t.Fatal("the card's row is selected while another folder shows")
	}
}

func TestCardWithoutPhotoFoldersOpensDCIM(t *testing.T) {
	f := useFakeVolumes(t)
	app := startWithSidebar(t, f)
	insertCard(t, app, f, fakeCardDir(t, app, map[string]int{"100MSDCF": 0}))

	app.Press("id:sidebar-device:UNTITLED")
	app.WaitFor("text:There are no photos in “DCIM”.", time.Second)
	app.WaitUntil(time.Second, func() bool { return app.Find("id:sidebar-device:UNTITLED").Props.Selected })
}

func TestEjectLeavesTheCardsFolder(t *testing.T) {
	f := useFakeVolumes(t)
	app := startWithSidebar(t, f)
	card := fakeCardDir(t, app, map[string]int{"100MSDCF": 2})
	insertCard(t, app, f, card)
	app.Press("id:sidebar-device:UNTITLED")
	shown(t, app, "DSC00001.png")

	app.Press("id:sidebar-eject:UNTITLED")
	app.WaitForGone("id:sidebar-devices", time.Second)
	if got := f.ejects(); !slices.Equal(got, []string{card.Path}) {
		t.Fatalf("ejected %q, want %q", got, card.Path)
	}
	app.WaitForGone("id:photo:DSC00001.png", time.Second)
	app.WaitForGone("id:nav-folder", time.Second)
}

func TestEjectFromTheContextMenu(t *testing.T) {
	f := useFakeVolumes(t)
	app := startWithSidebar(t, f)
	card := fakeCardDir(t, app, map[string]int{"100MSDCF": 1})
	insertCard(t, app, f, card)

	app.RightClick("id:sidebar-device:UNTITLED")
	app.WaitFor("id:sidebar-ctx-reveal", time.Second)
	app.Press("id:sidebar-ctx-eject")
	app.WaitForGone("id:sidebar-devices", time.Second)
	if got := f.ejects(); !slices.Equal(got, []string{card.Path}) {
		t.Fatalf("ejected %q, want %q", got, card.Path)
	}
}

func TestEjectingACardInUseSaysSo(t *testing.T) {
	f := useFakeVolumes(t)
	f.ejectErr = fmt.Errorf("%w: Unmount was dissented by PID 1", cardwatch.ErrBusy)
	app := startWithSidebar(t, f)
	insertCard(t, app, f, fakeCardDir(t, app, map[string]int{"100MSDCF": 1}))

	app.Press("id:sidebar-eject:UNTITLED")
	app.WaitFor("text:“UNTITLED” is in use and wasn't ejected", time.Second)
	if !app.Exists("id:sidebar-device:UNTITLED") {
		t.Fatal("the row went though the card is still in")
	}
	app.Advance(ejectNoticeDuration)
	app.WaitUntil(time.Second, func() bool { return app.Find("id:copy-toast").Style.Opacity == 0 })

	f.ejectErr = fmt.Errorf("cardwatch: eject: %s", "the disk could not be ejected")
	app.Press("id:sidebar-eject:UNTITLED")
	app.WaitFor("text:“UNTITLED” wasn't ejected", time.Second)
}

func TestPulledCardLeavesItsFolder(t *testing.T) {
	f := useFakeVolumes(t)
	app := startWithSidebar(t, f)
	insertCard(t, app, f, fakeCardDir(t, app, map[string]int{"100MSDCF": 2}))
	app.Press("id:sidebar-device:UNTITLED")
	shown(t, app, "DSC00001.png")

	f.set()
	app.WaitForGone("id:sidebar-devices", time.Second)
	app.WaitForGone("id:photo:DSC00001.png", time.Second)
	app.Key("Right")
	app.Key("g")
}

func TestFirstPhotoStartsTheVolumeWatcher(t *testing.T) {
	f := useFakeVolumes(t)
	app := nsgotest.Start(t, Root, nsgotest.Size(1000, 640), nsgotest.Idiom(core.IdiomDesktop))
	dir := photos(t, app, image.Pt(400, 300))
	app.DropFiles("id:stage", fileURL(filepath.Join(dir, "a.png")))
	shown(t, app, "a.png")
	app.WaitUntil(time.Second, f.started)
}
