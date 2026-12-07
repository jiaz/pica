package main

import (
	"context"
	"image"
	"image/color"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/rawengine"
)

// fakeBrowseEngine is a fakeReadyEngine that develops frames straight from
// the photo (Develop) and stores masters on its own (StoreMaster), as
// rawmaster.Engine does; it records both apart from Render, which stands for
// developing through a master. Each image it makes has its profile's color
// in its corner pixel.
type fakeBrowseEngine struct {
	*fakeReadyEngine
	bmu       sync.Mutex
	developed []rawengine.Request
	stored    []rawengine.Request
	// hold, when set, keeps each Develop until it closes or the request is
	// canceled.
	hold                  chan struct{}
	inFlight, maxInFlight int
}

// browseProfiles are the profiles fakeBrowseEngine's photos offer, in the
// engine's order; the first is their own.
var browseProfiles = []rawengine.ProfileOption{
	{Name: "Adobe Color", Group: rawengine.ProfileAdobe},
	{Name: "Adobe Landscape", Group: rawengine.ProfileAdobe},
	{Name: "Adobe Neutral", Group: rawengine.ProfileAdobe},
	{Name: "Adobe Portrait", Group: rawengine.ProfileAdobe},
	{Name: "Adobe Standard", Group: rawengine.ProfileAdobe},
	{Name: "Adobe Vivid", Group: rawengine.ProfileAdobe},
	{Name: "Camera FL", Group: rawengine.ProfileCamera},
	{Name: "Camera IN", Group: rawengine.ProfileCamera},
	{Name: "Camera NT", Group: rawengine.ProfileCamera},
	{Name: "Camera SH", Group: rawengine.ProfileCamera},
	{Name: "Camera ST", Group: rawengine.ProfileCamera},
	{Name: "Camera VV2", Group: rawengine.ProfileCamera},
}

func newFakeBrowseEngine() *fakeBrowseEngine {
	f := &fakeBrowseEngine{fakeReadyEngine: newFakeReadyEngine()}
	f.profiles = browseProfiles
	f.renderImg = func(w, h int) *image.RGBA { return image.NewRGBA(image.Rect(0, 0, w, h)) }
	return f
}

func (f *fakeBrowseEngine) Render(ctx context.Context, req rawengine.Request) (rawengine.Frame, error) {
	fr, err := f.fakeRawEngine.Render(ctx, req)
	if err == nil {
		paintLook(fr)
	}
	return fr, err
}

// paintLook colors fr's corner pixel for its profile.
func paintLook(fr rawengine.Frame) {
	i := profileIndex(browseProfiles, fr.Profile)
	fr.Image.SetRGBA(0, 0, color.RGBA{R: uint8(10 + i), G: 77, B: 1, A: 255})
}

func (f *fakeBrowseEngine) Develop(ctx context.Context, req rawengine.Request) (rawengine.Frame, error) {
	f.bmu.Lock()
	f.developed = append(f.developed, req)
	f.inFlight++
	f.maxInFlight = max(f.maxInFlight, f.inFlight)
	hold := f.hold
	f.bmu.Unlock()
	defer func() {
		f.bmu.Lock()
		f.inFlight--
		f.bmu.Unlock()
	}()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
		}
	}
	if err := ctx.Err(); err != nil {
		return rawengine.Frame{}, err
	}
	fr := f.frameFor(req)
	paintLook(fr)
	return fr, nil
}

// StoreMaster waits as Develop does, and records req once stored.
func (f *fakeBrowseEngine) StoreMaster(ctx context.Context, req rawengine.Request) error {
	f.bmu.Lock()
	hold := f.hold
	f.bmu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	f.bmu.Lock()
	f.stored = append(f.stored, req)
	f.bmu.Unlock()
	return nil
}

// holdDevelops keeps every Develop from now until release.
func (f *fakeBrowseEngine) holdDevelops() (release func()) {
	ch := make(chan struct{})
	f.bmu.Lock()
	f.hold = ch
	f.bmu.Unlock()
	return func() {
		f.bmu.Lock()
		f.hold = nil
		f.bmu.Unlock()
		close(ch)
	}
}

func (f *fakeBrowseEngine) developments() []rawengine.Request {
	f.bmu.Lock()
	defer f.bmu.Unlock()
	return append([]rawengine.Request(nil), f.developed...)
}

// developedNames are the profiles Develop was asked for, in order, with
// thumbnails (small requests) left out unless thumbs.
func (f *fakeBrowseEngine) developedNames(thumbs bool) []string {
	var names []string
	for _, r := range f.developments() {
		if thumbs || r.MaxEdge == 0 || r.MaxEdge > 512 {
			names = append(names, r.Profile)
		}
	}
	return names
}

func (f *fakeBrowseEngine) storedNames() []string {
	f.bmu.Lock()
	defer f.bmu.Unlock()
	var names []string
	for _, r := range f.stored {
		names = append(names, r.Profile)
	}
	return names
}

// lookOf is the profile img was developed with, from its corner pixel.
func (f *fakeBrowseEngine) lookOf(img *image.RGBA) string {
	if img == nil || img.Rect.Empty() {
		return ""
	}
	c := img.RGBAAt(0, 0)
	if i := int(c.R) - 10; c.G == 77 && c.B == 1 && i >= 0 && i < len(browseProfiles) {
		return browseProfiles[i].Name
	}
	return ""
}

// rendered reports whether Render, developing through a master, was asked
// for profile on any photo.
func (f *fakeBrowseEngine) rendered(profile string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requests {
		if strings.EqualFold(r.Profile, profile) {
			return true
		}
	}
	return false
}

// startBrowsing opens a.arw among rawFolder with eng developing them, and
// returns the viewer.
func startBrowsing(t *testing.T, eng rawengine.Engine) (*nsgotest.App, *viewer) {
	t.Helper()
	var v *viewer
	onViewerCreated = func(nv *viewer) { v = nv }
	t.Cleanup(func() { onViewerCreated = nil })
	app := startRawFolder(t, eng)
	return app, v
}

// do runs fn on the UI thread, as an event would, and lets the app settle.
func do(app *nsgotest.App, fn func()) {
	app.Post(fn)
	app.Settle()
}

// stageLook is the profile the stage shows a.arw in.
func stageLook(app *nsgotest.App, eng *fakeBrowseEngine) string {
	return eng.lookOf(photoSource(app, "a.arw").Pixels)
}

// openBrowser opens the profile browser on a.arw and waits for the photo to
// be readied.
func openBrowser(t *testing.T, app *nsgotest.App, v *viewer, eng *fakeBrowseEngine) {
	t.Helper()
	do(app, v.openProfileBrowser)
	app.WaitUntil(2*time.Second, func() bool { return len(eng.primes()) > 0 })
}

// highlight highlights name with the pointer and waits for the stage to show
// it.
func highlight(t *testing.T, app *nsgotest.App, v *viewer, eng *fakeBrowseEngine, name string) {
	t.Helper()
	do(app, func() { v.highlightProfile(name, false) })
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == name })
}

func TestAHighlightShowsItsProfileWithoutChoosingIt(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, v, eng)
	chosen := v.rawFrames[v.currentUntracked()]

	highlight(t, app, v, eng, "Camera FL")
	got := eng.developedNames(false)
	if len(got) != 1 || got[0] != "Camera FL" {
		t.Fatalf("highlighting asked the engine for %v, want Camera FL once", got)
	}
	var req rawengine.Request
	for _, r := range eng.developments() {
		if r.Profile == "Camera FL" && r.MaxEdge > 512 {
			req = r
		}
	}
	if filepath.Base(req.Path) != "a.arw" || req.MaxEdge != chosen.edge || req.Full != chosen.full || !req.LensCorrection {
		t.Fatalf("the highlight developed %+v, want a.arw at its frame's %d pixels, Full %v, as it is corrected", req, chosen.edge, chosen.full)
	}
	// Nothing is chosen, saved, or developed for another photo or a master.
	if name := v.rawProfileName(v.currentUntracked()); name != "Adobe Color" {
		t.Fatalf("the photo's profile became %q", name)
	}
	if p := v.rawCameraPref["Sony ILCE-7M4"]; p != "" {
		t.Fatalf("the camera's profile was saved as %q", p)
	}
	if eng.rendered("Camera FL") {
		t.Fatal("a photo was developed through a master with the highlighted profile")
	}
	if s := eng.storedNames(); len(s) != 0 {
		t.Fatalf("masters were stored: %v", s)
	}
	// Each highlight keeps the photo ready for the next.
	if name, d := eng.lastKept(); name != "a.arw" || d != time.Minute {
		t.Fatalf("the photo is kept %q for %v, want a.arw for a minute", name, d)
	}
}

func TestLeavingTheListShowsTheChosenFrameWithoutDeveloping(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, v, eng)
	chosen := photoSource(app, "a.arw")

	highlight(t, app, v, eng, "Camera FL")
	developed, rendered := len(eng.developments()), eng.count()
	do(app, func() { v.clearProfileHighlight(true) })
	if got := photoSource(app, "a.arw"); got.Version != chosen.Version || stageLook(app, eng) != "Adobe Color" {
		t.Fatal("the stage does not show the chosen frame once the pointer left the list")
	}
	pause(app, 100*time.Millisecond)
	if len(eng.developments()) != developed || eng.count() != rendered {
		t.Fatal("the chosen profile was developed again")
	}

	// A highlight the keys moved stays when the pointer leaves the list.
	do(app, func() { v.moveProfileHighlight(1) })
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Adobe Landscape" })
	do(app, func() { v.clearProfileHighlight(true) })
	if hl := v.pb.hl.GetUntracked(); hl.name != "Adobe Landscape" || !hl.byKeys {
		t.Fatalf("the highlight is %+v after the pointer left the list, want Adobe Landscape by keys", hl)
	}
}

func TestGoingBackToARecentHighlightDevelopsNothing(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, v, eng)

	highlight(t, app, v, eng, "Camera FL")
	highlight(t, app, v, eng, "Camera NT")
	n := len(eng.developedNames(false))
	do(app, func() { v.highlightProfile("Camera FL", false) })
	if got := stageLook(app, eng); got != "Camera FL" {
		t.Fatalf("going back, the stage shows %q in the next frame, want Camera FL", got)
	}
	do(app, func() { v.highlightProfile("Adobe Color", false) })
	if got := stageLook(app, eng); got != "Adobe Color" {
		t.Fatalf("on the chosen row, the stage shows %q in the next frame, want Adobe Color", got)
	}
	pause(app, 100*time.Millisecond)
	if got := eng.developedNames(false); len(got) != n {
		t.Fatalf("going back developed %v", got[n:])
	}
}

func TestArrowKeysMoveTheHighlightAndStopAtTheEnds(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, v, eng)
	hl := func() string { return v.pb.hl.GetUntracked().name }

	// From the chosen row, the first.
	do(app, func() { v.moveProfileHighlight(-1) })
	if hl() != "Adobe Color" {
		t.Fatalf("up from the first row highlighted %q", hl())
	}
	do(app, func() { v.moveProfileHighlight(1) })
	if hl() != "Adobe Landscape" || !v.pb.hl.GetUntracked().byKeys {
		t.Fatalf("down highlighted %+v, want Adobe Landscape by keys", v.pb.hl.GetUntracked())
	}
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Adobe Landscape" })
	for range len(browseProfiles) + 2 {
		do(app, func() { v.moveProfileHighlight(1) })
	}
	if hl() != "Camera VV2" {
		t.Fatalf("down past the end highlighted %q, want the last, Camera VV2", hl())
	}
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Camera VV2" })
	do(app, func() { v.moveProfileHighlight(-1) })
	if hl() != "Camera ST" {
		t.Fatalf("up from the last highlighted %q, want Camera ST", hl())
	}
}

func TestChoosingAHighlightKeepsItsFrameAndSavesThePreference(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, v, eng)

	highlight(t, app, v, eng, "Camera FL")
	shown := photoSource(app, "a.arw")
	do(app, v.chooseHighlightedProfile)
	pause(app, 150*time.Millisecond)

	if got := photoSource(app, "a.arw"); got.Version != shown.Version || stageLook(app, eng) != "Camera FL" {
		t.Fatal("choosing swapped the frame on the stage")
	}
	if name := v.rawProfileName(v.currentUntracked()); name != "Camera FL" {
		t.Fatalf("the photo's profile is %q, want Camera FL", name)
	}
	if p := v.rawCameraPref["Sony ILCE-7M4"]; p != "Camera FL" {
		t.Fatalf("the camera's profile is %q, want Camera FL", p)
	}
	if eng.asked("a.arw", "Camera FL") {
		t.Fatal("the chosen profile was developed again for the photo")
	}
	if got := eng.storedNames(); len(got) != 1 || got[0] != "Camera FL" {
		t.Fatalf("stored masters %v, want Camera FL's", got)
	}
	if hl := v.pb.hl.GetUntracked().name; hl != "Camera FL" || !v.pb.open.GetUntracked() {
		t.Fatalf("after choosing, the highlight is %q and open %v; want Camera FL, open", hl, v.pb.open.GetUntracked())
	}
}

func TestClosingRightAfterChoosingStillStoresTheMaster(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, v, eng)
	highlight(t, app, v, eng, "Camera FL")
	release := eng.holdDevelops()

	do(app, func() {
		v.chooseHighlightedProfile()
		v.closeProfileBrowser()
	})
	pause(app, 50*time.Millisecond)
	release()
	app.WaitUntil(2*time.Second, func() bool { return len(eng.storedNames()) > 0 })
	if got := eng.storedNames(); len(got) != 1 || got[0] != "Camera FL" {
		t.Fatalf("stored masters %v, want Camera FL's", got)
	}
	if got := stageLook(app, eng); got != "Camera FL" {
		t.Fatalf("after choosing and closing the stage shows %q, want Camera FL", got)
	}
}

func TestChoosingARowNotYetDevelopedPicksIt(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, v, eng)

	do(app, func() { v.chooseProfile("Camera NT") })
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Camera NT" })
	app.WaitUntil(2*time.Second, func() bool { return v.rawProfileName(v.currentUntracked()) == "Camera NT" })
	if p := v.rawCameraPref["Sony ILCE-7M4"]; p != "Camera NT" {
		t.Fatalf("the camera's profile is %q, want Camera NT", p)
	}
	if hl := v.pb.hl.GetUntracked().name; hl != "Camera NT" {
		t.Fatalf("the highlight is %q, want Camera NT", hl)
	}
}

func TestASweepLeavesAtMostOneRequestWaiting(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, v, eng)
	app.WaitUntil(2*time.Second, func() bool { return len(eng.developments()) > 0 }) // a thumbnail
	release := eng.holdDevelops()

	// The pointer crosses ten rows between two frames.
	do(app, func() {
		for _, o := range browseProfiles[1:11] {
			v.highlightProfile(o.Name, false)
		}
	})
	pause(app, 100*time.Millisecond)
	// The first row's development is canceled, and only the last row waits.
	if got := eng.developedNames(false); strings.Join(got, ",") != "Adobe Landscape,Camera ST" {
		t.Fatalf("the sweep asked the engine for %v, want the first row, canceled, then the last", got)
	}
	// One row at a time, each canceled by the next.
	for _, o := range browseProfiles[1:6] {
		do(app, func() { v.highlightProfile(o.Name, false) })
	}
	release()
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Adobe Vivid" })
	if n := eng.maxInFlight; n > 1 {
		t.Fatalf("%d developments waited on the engine at once, want at most 1", n)
	}
	pause(app, 100*time.Millisecond)
	if got := stageLook(app, eng); got != "Adobe Vivid" {
		t.Fatalf("after the sweep the stage shows %q, want Adobe Vivid", got)
	}
}

func TestThumbnailsComeInViewFirstAndNeverAheadOfAHighlight(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	var mu sync.Mutex
	var arrived []string
	onProfileThumb = func(_, name string) {
		mu.Lock()
		arrived = append(arrived, name)
		mu.Unlock()
	}
	t.Cleanup(func() { onProfileThumb = nil })
	release := eng.holdDevelops()

	do(app, func() { v.setProfileThumbsInView(6, 8) })
	openBrowser(t, app, v, eng)
	app.WaitUntil(2*time.Second, func() bool { return len(eng.developments()) == 1 })
	first := eng.developments()[0]
	if first.Profile != "Camera FL" || first.MaxEdge != browseThumbEdge || filepath.Base(first.Path) != "a.arw" || !first.LensCorrection {
		t.Fatalf("the first thumbnail asked for %+v, want Camera FL, the first row in view, at %d pixels", first, browseThumbEdge)
	}
	// A highlight goes before the thumbnail in flight.
	do(app, func() { v.highlightProfile("Adobe Neutral", false) })
	app.WaitUntil(2*time.Second, func() bool { return len(eng.developments()) == 2 })
	if got := eng.developments()[1]; got.Profile != "Adobe Neutral" || got.MaxEdge <= 512 {
		t.Fatalf("after a highlight the engine was asked for %+v, want the highlight", got)
	}
	release()
	app.WaitUntil(2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(arrived) == len(browseProfiles)
	})
	want := []string{"Camera FL", "Camera IN", "Camera NT", "Adobe Color", "Adobe Landscape", "Adobe Neutral"}
	mu.Lock()
	got := append([]string(nil), arrived[:len(want)]...)
	mu.Unlock()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("thumbnails arrived in the order %v, want %v first", got, want)
	}
	if src, ok := v.profileThumb("Camera SH"); !ok || src.Pixels == nil || eng.lookOf(src.Pixels) != "Camera SH" {
		t.Fatal("Camera SH's row has no thumbnail of its look")
	}
}

func TestSteppingDropsTheHighlightAndKeepsTheBrowserOpen(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, v, eng)
	highlight(t, app, v, eng, "Camera FL")

	app.Key("right")
	shown(t, app, "b.arw")
	if hl := v.pb.hl.GetUntracked().name; hl != "" {
		t.Fatalf("after stepping the highlight is %q", hl)
	}
	if !v.pb.open.GetUntracked() {
		t.Fatal("stepping closed the browser")
	}
	// The new photo's thumbnails follow.
	app.WaitUntil(2*time.Second, func() bool {
		for _, r := range eng.developments() {
			if filepath.Base(r.Path) == "b.arw" && r.MaxEdge == browseThumbEdge {
				return true
			}
		}
		return false
	})
	if _, ok := v.profileThumb("Camera FL"); ok && v.pb.key.path != v.currentUntracked() {
		t.Fatal("a.arw's thumbnails show for b.arw")
	}
}

func TestClosingTheBrowserDropsTheHighlight(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, v, eng)
	highlight(t, app, v, eng, "Camera FL")

	do(app, v.closeProfileBrowser)
	if got := stageLook(app, eng); got != "Adobe Color" {
		t.Fatalf("after closing the stage shows %q, want the chosen Adobe Color", got)
	}
	if hl := v.pb.hl.GetUntracked().name; hl != "" {
		t.Fatalf("after closing the highlight is %q", hl)
	}
}

func TestTheGridDropsTheHighlightAndDevelopsNothingForTheBrowser(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, v, eng)
	highlight(t, app, v, eng, "Camera FL")
	app.WaitUntil(2*time.Second, func() bool {
		_, ok := v.profileThumb("Camera VV2")
		return ok
	})

	do(app, v.toggleGrid)
	n := len(eng.developments())
	do(app, func() { v.highlightProfile("Camera NT", false) })
	pause(app, 100*time.Millisecond)
	if hl := v.pb.hl.GetUntracked().name; hl != "" {
		t.Fatalf("in the grid the highlight is %q", hl)
	}
	if got := eng.developments(); len(got) != n {
		t.Fatalf("in the grid the browser developed %+v", got[n:])
	}
}
