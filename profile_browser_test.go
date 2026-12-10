package main

import (
	"context"
	"errors"
	"image"
	"image/color"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"weak"

	"github.com/nsgo-dev/nsgo/core"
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
	// fail is a photo whose development fails, by its base name.
	fail string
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
	if f.fail != "" && filepath.Base(req.Path) == f.fail {
		return rawengine.Frame{}, errors.New("cannot develop " + f.fail)
	}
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

// openBrowser opens the profile browser with P and waits for its rows and
// for the photo to be readied.
func openBrowser(t *testing.T, app *nsgotest.App, eng *fakeBrowseEngine) {
	t.Helper()
	app.Key("p")
	app.WaitFor("id:profile:Camera VV2", 2*time.Second)
	app.WaitUntil(2*time.Second, func() bool { return len(eng.primes()) > 0 })
}

// highlight moves the pointer over name's row and waits for the stage to
// show it.
func highlight(t *testing.T, app *nsgotest.App, eng *fakeBrowseEngine, name string) {
	t.Helper()
	app.Hover("id:profile:" + name)
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == name })
}

// highlighted is the highlighted profile the browser's header names.
func highlighted(app *nsgotest.App) string {
	if !app.Exists("id:profile-browser-highlight") {
		return ""
	}
	return app.Find("id:profile-browser-highlight").Text
}

// checked are the rows with a check mark.
func checked(app *nsgotest.App) []string {
	var names []string
	for _, o := range browseProfiles {
		if app.Exists("id:profile-check:" + o.Name) {
			names = append(names, o.Name)
		}
	}
	return names
}

// rowsInView are the profiles whose rows show in the list, top to bottom.
func rowsInView(app *nsgotest.App) []string {
	list := app.Find("id:profile-browser-list")
	top, bottom := list.Offset.Y, list.Offset.Y+list.Frame.Size.Height
	var names []string
	for _, o := range browseProfiles {
		row := app.Find("id:profile:" + o.Name).Parent
		if y := row.Frame.Origin.Y; y+row.Frame.Size.Height > top && y < bottom {
			names = append(names, o.Name)
		}
	}
	return names
}

func TestOpeningTheBrowserListsTheProfilesWithTheChosenOneChecked(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, _ := startBrowsing(t, eng)

	// P shows the hidden sidebar with the browser open in it.
	app.Key("p")
	app.WaitFor("id:profile-browser", 2*time.Second)
	for _, id := range []string{"id:right-sidebar", "id:inspector-section:histogram", "id:profile-browser-back", "id:profile-group:ADOBE RAW", "id:profile-group:CAMERA MATCHING"} {
		if !app.Exists(id) {
			t.Fatalf("the open browser does not show %s", id)
		}
	}
	for _, o := range browseProfiles {
		if !app.Exists("id:profile:" + o.Name) {
			t.Fatalf("the browser lists no %s", o.Name)
		}
	}
	for _, id := range []string{"id:inspector-section:basic-adjustment", "id:inspector-section:lens-correction", "id:inspector-section:info"} {
		if app.Exists(id) {
			t.Fatalf("%s shows beside the open browser", id)
		}
	}
	if got := checked(app); len(got) != 1 || got[0] != "Adobe Color" {
		t.Fatalf("checked rows %v, want the chosen Adobe Color", got)
	}
	if got := highlighted(app); got != "" {
		t.Fatalf("the header names %q as highlighted before anything is", got)
	}

	// Closed, the sections show again, with the field naming the chosen
	// profile; a click on it opens the browser.
	app.Key("escape")
	app.WaitFor("id:basic-profile-field", time.Second)
	if app.Exists("id:profile-browser") || app.Find("id:basic-profile-value").Text != "Adobe Color" {
		t.Fatal("closing the browser does not show the Profile field with Adobe Color")
	}
	app.Press("id:basic-profile-field")
	app.WaitFor("id:profile-browser", time.Second)
	if got := checked(app); len(got) != 1 || got[0] != "Adobe Color" {
		t.Fatalf("reopened, checked rows %v, want Adobe Color", got)
	}
}

func TestTheBrowserOpensWithTheChosenRowInView(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, _ := startBrowsing(t, eng)
	openBrowser(t, app, eng)
	app.Press("id:profile:Camera VV2")
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Camera VV2" })
	app.Key("escape")
	app.WaitFor("id:basic-profile-field", time.Second)

	app.Key("p")
	app.WaitFor("id:profile-browser-list", time.Second)
	app.Settle()
	if got := rowsInView(app); !slices.Contains(got, "Camera VV2") {
		t.Fatalf("the browser opened with %v in view, want the chosen Camera VV2 among them", got)
	}
}

func TestAHighlightShowsItsProfileWithoutChoosingIt(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, eng)
	chosen := v.rawFrames[v.currentUntracked()]

	highlight(t, app, eng, "Camera FL")
	if got := highlighted(app); got != "Camera FL" {
		t.Fatalf("the header names %q, want Camera FL", got)
	}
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
	if got := checked(app); len(got) != 1 || got[0] != "Adobe Color" {
		t.Fatalf("checked rows %v, want Adobe Color still", got)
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
	app, _ := startBrowsing(t, eng)
	openBrowser(t, app, eng)
	chosen := photoSource(app, "a.arw")

	highlight(t, app, eng, "Camera FL")
	developed, rendered := len(eng.developedNames(false)), eng.countFor("a.arw")
	app.Hover("id:stage")
	if got := photoSource(app, "a.arw"); got.Version != chosen.Version || stageLook(app, eng) != "Adobe Color" {
		t.Fatal("the stage does not show the chosen frame once the pointer left the list")
	}
	if got := highlighted(app); got != "" {
		t.Fatalf("with the pointer off the list the header names %q", got)
	}
	pause(app, 100*time.Millisecond)
	if got := eng.developedNames(false); len(got) != developed || eng.countFor("a.arw") != rendered {
		t.Fatalf("the chosen profile was developed again: developed %v, renders %d (was %d)", got[developed:], eng.countFor("a.arw"), rendered)
	}

	// A highlight the keys moved stays as the pointer leaves the list for
	// the stage.
	highlight(t, app, eng, "Adobe Color")
	app.Key("down")
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Adobe Landscape" })
	app.HoverAt("id:stage", core.Point{X: 40, Y: 40})
	if got := highlighted(app); got != "Adobe Landscape" || stageLook(app, eng) != "Adobe Landscape" {
		t.Fatalf("with the pointer over the stage the highlight is %q, want Adobe Landscape", got)
	}
	// It moves when the pointer comes over a row.
	highlight(t, app, eng, "Camera NT")
}

func TestGoingBackToARecentHighlightDevelopsNothing(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, _ := startBrowsing(t, eng)
	openBrowser(t, app, eng)

	highlight(t, app, eng, "Camera FL")
	highlight(t, app, eng, "Camera NT")
	n := len(eng.developedNames(false))
	app.Hover("id:profile:Camera FL")
	if got := stageLook(app, eng); got != "Camera FL" {
		t.Fatalf("going back, the stage shows %q in the next frame, want Camera FL", got)
	}
	app.Hover("id:profile:Adobe Color")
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
	app, _ := startBrowsing(t, eng)
	openBrowser(t, app, eng)

	// From the chosen row, the first.
	app.Key("up")
	if got := highlighted(app); got != "Adobe Color" {
		t.Fatalf("up from the first row highlighted %q", got)
	}
	app.Key("down")
	if got := highlighted(app); got != "Adobe Landscape" {
		t.Fatalf("down highlighted %q, want Adobe Landscape", got)
	}
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Adobe Landscape" })
	for range len(browseProfiles) + 2 {
		app.Key("down")
	}
	if got := highlighted(app); got != "Camera VV2" {
		t.Fatalf("down past the end highlighted %q, want the last, Camera VV2", got)
	}
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Camera VV2" })
	if got := rowsInView(app); !slices.Contains(got, "Camera VV2") {
		t.Fatalf("the keys' highlight is not scrolled into view: %v show", got)
	}
	app.Key("up")
	if got := highlighted(app); got != "Camera ST" {
		t.Fatalf("up from the last highlighted %q, want Camera ST", got)
	}
}

func TestChoosingAHighlightKeepsItsFrameAndSavesThePreference(t *testing.T) {
	for _, how := range []string{"click", "return"} {
		t.Run(how, func(t *testing.T) {
			eng := newFakeBrowseEngine()
			readyTimes(t, time.Minute, time.Minute)
			app, v := startBrowsing(t, eng)
			openBrowser(t, app, eng)

			want := "Camera FL"
			if how == "click" {
				highlight(t, app, eng, want)
			} else {
				want = "Adobe Landscape"
				app.Key("down")
				app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == want })
			}
			shown := photoSource(app, "a.arw")
			if how == "click" {
				app.Press("id:profile:" + want)
			} else {
				app.Key("enter")
			}
			pause(app, 150*time.Millisecond)

			if got := photoSource(app, "a.arw"); got.Version != shown.Version || stageLook(app, eng) != want {
				t.Fatal("choosing swapped the frame on the stage")
			}
			if got := checked(app); len(got) != 1 || got[0] != want {
				t.Fatalf("checked rows %v, want %s", got, want)
			}
			if p := v.rawCameraPref["Sony ILCE-7M4"]; p != want {
				t.Fatalf("the camera's profile is %q, want %s", p, want)
			}
			if eng.asked("a.arw", want) {
				t.Fatal("the chosen profile was developed again for the photo")
			}
			if got := eng.storedNames(); len(got) != 0 {
				t.Fatalf("stored masters while browser still open = %v, want none", got)
			}
			if got := highlighted(app); got != want || !app.Exists("id:profile-browser") {
				t.Fatalf("after choosing the header names %q, open %v; want %s, open", got, app.Exists("id:profile-browser"), want)
			}
		})
	}
}

func TestClosingRightAfterChoosingStillStoresTheMaster(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, _ := startBrowsing(t, eng)
	openBrowser(t, app, eng)
	highlight(t, app, eng, "Camera FL")
	release := eng.holdDevelops()

	app.Press("id:profile:Camera FL")
	app.Key("escape")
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
	openBrowser(t, app, eng)

	// A press with no pointer over the list first, as a touch or
	// automation makes.
	app.Press("id:profile:Camera NT")
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Camera NT" })
	app.WaitUntil(2*time.Second, func() bool { return slices.Equal(checked(app), []string{"Camera NT"}) })
	if p := v.rawCameraPref["Sony ILCE-7M4"]; p != "Camera NT" {
		t.Fatalf("the camera's profile is %q, want Camera NT", p)
	}
	if got := highlighted(app); got != "Camera NT" {
		t.Fatalf("the highlight is %q, want Camera NT", got)
	}
}

func TestASweepLeavesAtMostOneRequestWaiting(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, eng)
	app.WaitUntil(2*time.Second, func() bool { return len(eng.developments()) > 0 }) // a thumbnail
	release := eng.holdDevelops()

	// The pointer crosses ten rows between two frames, faster than a
	// headless hover moves.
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
		app.Hover("id:profile:" + o.Name)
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
	app, _ := startBrowsing(t, eng)
	var mu sync.Mutex
	var arrived []string
	onProfileThumb = func(_, name string) {
		mu.Lock()
		arrived = append(arrived, name)
		mu.Unlock()
	}
	t.Cleanup(func() { onProfileThumb = nil })
	release := eng.holdDevelops()

	openBrowser(t, app, eng)
	app.WaitUntil(2*time.Second, func() bool { return len(eng.developments()) == 1 })
	first := eng.developments()[0]
	if first.Profile != "Adobe Color" || first.MaxEdge != browseThumbEdge || filepath.Base(first.Path) != "a.arw" || !first.LensCorrection {
		t.Fatalf("the first thumbnail asked for %+v, want Adobe Color, the top row, at %d pixels", first, browseThumbEdge)
	}
	// Scrolled to the end, the rows there come next.
	app.Scroll("id:profile-browser-list", 2000)
	inView := rowsInView(app)
	if slices.Contains(inView, "Adobe Landscape") || !slices.Contains(inView, "Camera VV2") {
		t.Fatalf("scrolled to the end, %v show", inView)
	}
	// A highlight goes before the thumbnail in flight.
	app.Hover("id:profile:Camera SH")
	app.WaitUntil(2*time.Second, func() bool { return len(eng.developments()) == 2 })
	if got := eng.developments()[1]; got.Profile != "Camera SH" || got.MaxEdge <= 512 {
		t.Fatalf("after a highlight the engine was asked for %+v, want the highlight", got)
	}
	release()
	app.WaitUntil(2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(arrived) == len(browseProfiles)
	})
	// The thumbnail in flight gave way to the highlight; then the rows in
	// view came first, top to bottom.
	mu.Lock()
	got := append([]string(nil), arrived[:len(inView)]...)
	mu.Unlock()
	if !slices.Equal(got, inView) {
		t.Fatalf("thumbnails arrived in the order %v, want the rows in view first, %v", got, inView)
	}
	if src := app.Find("id:profile-thumb:Camera SH").Image.Source; src.Pixels == nil || eng.lookOf(src.Pixels) != "Camera SH" {
		t.Fatal("Camera SH's row shows no thumbnail of its look")
	}
}

func TestSteppingDropsTheHighlightAndKeepsTheBrowserOpen(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, _ := startBrowsing(t, eng)
	openBrowser(t, app, eng)
	highlight(t, app, eng, "Camera FL")

	app.Key("right")
	shown(t, app, "b.arw")
	if got := highlighted(app); got != "" {
		t.Fatalf("after stepping the header names %q", got)
	}
	if !app.Exists("id:profile-browser") {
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
}

func TestEscapePAndTheHeaderButtonCloseTheBrowser(t *testing.T) {
	for _, how := range []string{"escape", "p", "header"} {
		t.Run(how, func(t *testing.T) {
			eng := newFakeBrowseEngine()
			readyTimes(t, time.Minute, time.Minute)
			app, _ := startBrowsing(t, eng)
			openBrowser(t, app, eng)
			app.Key("down")
			app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Adobe Landscape" })

			if how == "header" {
				app.Press("id:profile-browser-back")
			} else {
				app.Key(how)
			}
			if app.Exists("id:profile-browser") || !app.Exists("id:basic-profile-field") {
				t.Fatal("the browser did not close back to the sections")
			}
			if got := stageLook(app, eng); got != "Adobe Color" {
				t.Fatalf("after closing the stage shows %q, want the chosen Adobe Color", got)
			}
			// Opened again, nothing is highlighted.
			app.Key("p")
			app.WaitFor("id:profile-browser", time.Second)
			if got := highlighted(app); got != "" {
				t.Fatalf("reopened, the header names %q", got)
			}
		})
	}
}

func TestIAndHidingTheSidebarCloseTheBrowser(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, _ := startBrowsing(t, eng)
	openBrowser(t, app, eng)

	// I shows the sections again with Info expanded; the sidebar stays.
	app.Key("i")
	if app.Exists("id:profile-browser") || !app.Exists("id:right-sidebar") || !app.Exists("id:inspector-section-body:info") {
		t.Fatal("I did not close the browser to the sections with Info expanded")
	}

	// Hiding the sidebar closes the browser with it.
	app.Key("p")
	app.WaitFor("id:profile-browser", time.Second)
	app.Press("id:right-sidebar-toggle")
	app.WaitUntil(time.Second, func() bool { return !app.Exists("id:right-sidebar") })
	app.Press("id:right-sidebar-toggle")
	app.WaitFor("id:right-sidebar", time.Second)
	if app.Exists("id:profile-browser") {
		t.Fatal("the browser is open again with the sidebar")
	}
}

func TestTheGridDropsTheHighlightAndDevelopsNothingForTheBrowser(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, _ := startBrowsing(t, eng)
	openBrowser(t, app, eng)
	highlight(t, app, eng, "Camera FL")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:profile-thumb:Camera VV2").Image.Source.Pixels != nil
	})

	app.Key("g")
	app.WaitFor("id:grid", time.Second)
	n := len(eng.developments())
	app.Hover("id:profile:Camera NT")
	pause(app, 100*time.Millisecond)
	if got := highlighted(app); got != "" {
		t.Fatalf("in the grid the header names %q", got)
	}
	if got := eng.developments(); len(got) != n {
		t.Fatalf("in the grid the browser developed %+v", got[n:])
	}

	// The grid keeps its keys with the browser opened over it: Return
	// opens the photo.
	app.Key("p")
	app.Key("p")
	app.WaitFor("id:profile-browser", time.Second)
	app.Key("enter")
	app.WaitUntil(time.Second, func() bool { return !app.Exists("id:grid") })
}

func TestAPhotoWithoutProfilesShowsAMessage(t *testing.T) {
	eng := newFakeBrowseEngine()
	eng.fail = "f.arw"
	eng.blockOn, eng.block = "e.arw", make(chan struct{})
	readyTimes(t, time.Minute, time.Minute)
	app, _ := startBrowsing(t, eng)
	openBrowser(t, app, eng)

	// While its first frame develops.
	app.Key("end")
	app.Key("left")
	shown(t, app, "e.arw")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists("id:profile-browser-message") && app.Find("id:profile-browser-message").Text == "Loading…"
	})
	close(eng.block)
	app.WaitFor("id:profile:Camera VV2", 2*time.Second)

	// Once it cannot be developed.
	app.Key("right")
	shown(t, app, "f.arw")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists("id:profile-browser-message") && app.Find("id:profile-browser-message").Text == "No profiles for this photo"
	})
	if !app.Exists("id:profile-browser") {
		t.Fatal("the browser closed on a photo without profiles")
	}
}

func TestEvictedBrowseFramesAreCollected(t *testing.T) {
	t.Run("count", func(t *testing.T) {
		var v viewer
		var evicted []weak.Pointer[browseFrame]
		var kept []weak.Pointer[browseFrame]
		total := browseFrameCount + 4
		for i := range total {
			pix := make([]byte, 1024)
			f := &browseFrame{
				profile: browseProfiles[i].Name,
				src:     core.ImageSource{Pixels: &image.RGBA{Pix: pix, Stride: 64, Rect: image.Rect(0, 0, 16, 16)}},
				bytes:   len(pix),
			}
			v.keepBrowseFrame(f)
			wp := weak.Make(f)
			if i < total-browseFrameCount {
				evicted = append(evicted, wp)
			} else {
				kept = append(kept, wp)
			}
		}
		for range 4 {
			runtime.GC()
		}
		for i, wp := range evicted {
			if wp.Value() != nil {
				t.Fatalf("evicted frame %d is still reachable after GC", i)
			}
		}
		for i, wp := range kept {
			if wp.Value() == nil {
				t.Fatalf("kept frame %d was collected unexpectedly", i)
			}
		}
		runtime.KeepAlive(&v)
	})

	t.Run("budget", func(t *testing.T) {
		var v viewer
		const chunk = browseFrameBudget/2 + 1
		f1 := &browseFrame{profile: "P1", bytes: chunk}
		f2 := &browseFrame{profile: "P2", bytes: chunk}
		w1 := weak.Make(f1)
		w2 := weak.Make(f2)
		v.keepBrowseFrame(f1)
		v.keepBrowseFrame(f2)
		f1, f2 = nil, nil
		for range 4 {
			runtime.GC()
		}
		if w1.Value() != nil {
			t.Fatal("budget-evicted frame is still reachable after GC")
		}
		if w2.Value() == nil {
			t.Fatal("newest frame was collected unexpectedly")
		}
		runtime.KeepAlive(&v)
	})
}

func TestClosingStoresChosenMasterAcrossAllClosePaths(t *testing.T) {
	for _, how := range []string{"escape", "p", "header", "i", "sidebar"} {
		t.Run(how, func(t *testing.T) {
			eng := newFakeBrowseEngine()
			readyTimes(t, time.Minute, time.Minute)
			app, _ := startBrowsing(t, eng)
			openBrowser(t, app, eng)

			want := "Camera FL"
			highlight(t, app, eng, want)
			shownSrc := photoSource(app, "a.arw")
			app.Press("id:profile:" + want)
			pause(app, 120*time.Millisecond)
			if got := eng.storedNames(); len(got) != 0 {
				t.Fatalf("stored masters while open = %v, want none", got)
			}

			switch how {
			case "header":
				app.Press("id:profile-browser-back")
			case "sidebar":
				app.Press("id:right-sidebar-toggle")
			default:
				app.Key(how)
			}

			app.WaitUntil(2*time.Second, func() bool { return len(eng.storedNames()) > 0 })
			if got := eng.storedNames(); len(got) != 1 || got[0] != want {
				t.Fatalf("after closing via %s, stored masters = %v, want [%s]", how, got, want)
			}
			if name, _ := eng.lastKept(); name != "a.arw" {
				t.Fatalf("after closing via %s, photo held ready = %q, want a.arw", how, name)
			}
			if got := photoSource(app, "a.arw"); got.Version != shownSrc.Version || stageLook(app, eng) != want {
				t.Fatalf("closing via %s swapped stage frame (ver %d->%d, look %q)", how, shownSrc.Version, got.Version, stageLook(app, eng))
			}
		})
	}
}

func TestMultipleChoicesWhileOpenStoreOnlyTheLast(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, eng)

	for _, name := range []string{"Adobe Landscape", "Camera FL", "Camera NT"} {
		highlight(t, app, eng, name)
		app.Press("id:profile:" + name)
		pause(app, 80*time.Millisecond)
	}
	if got := eng.storedNames(); len(got) != 0 {
		t.Fatalf("stored masters while open = %v, want none", got)
	}
	if p := v.rawCameraPref["Sony ILCE-7M4"]; p != "Camera NT" {
		t.Fatalf("camera preference = %q, want Camera NT", p)
	}

	app.Key("escape")
	app.WaitUntil(2*time.Second, func() bool { return len(eng.storedNames()) > 0 })
	pause(app, 100*time.Millisecond)
	if got := eng.storedNames(); !slices.Equal(got, []string{"Camera NT"}) {
		t.Fatalf("stored masters after close = %v, want [Camera NT]", got)
	}
}

func TestSteppingBeforeCloseDropsPendingMasterStore(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, eng)

	highlight(t, app, eng, "Camera FL")
	app.Press("id:profile:Camera FL")
	pause(app, 80*time.Millisecond)

	// Step away without closing: a.arw must not be stored or re-decoded for StoreMaster.
	app.Key("right")
	shown(t, app, "b.arw")
	app.Key("escape")
	pause(app, 150*time.Millisecond)
	if got := eng.storedNames(); len(got) != 0 {
		t.Fatalf("stepping away still stored masters %v, want none", got)
	}
	if p := v.rawCameraPref["Sony ILCE-7M4"]; p != "Camera FL" {
		t.Fatalf("camera preference = %q, want Camera FL", p)
	}

	// Returning to a.arw keeps showing Camera FL (from LRU); if evicted, the
	// regular Render path requests Camera FL rather than an earlier profile.
	app.Key("left")
	shown(t, app, "a.arw")
	if got := stageLook(app, eng); got != "Camera FL" {
		t.Fatalf("returning to a.arw shows %q, want Camera FL", got)
	}
	var photoPath string
	done := false
	v.cx.Post(func() {
		photoPath = v.currentUntracked()
		delete(v.rawFrames, photoPath)
		v.rawSync.Update(func(n uint64) uint64 { return n + 1 })
		done = true
	})
	app.WaitUntil(2*time.Second, func() bool { return done })
	app.WaitUntil(2*time.Second, func() bool { return eng.asked("a.arw", "Camera FL") })
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Camera FL" })
	if got := eng.storedNames(); len(got) != 0 {
		t.Fatalf("returning to a.arw unexpectedly triggered StoreMaster %v", got)
	}
}

func TestEnteringGridBeforeCloseDropsPendingMasterStore(t *testing.T) {
	for _, when := range []string{"while_open", "during_in_flight_store"} {
		t.Run(when, func(t *testing.T) {
			eng := newFakeBrowseEngine()
			readyTimes(t, time.Minute, time.Minute)
			app, _ := startBrowsing(t, eng)
			openBrowser(t, app, eng)

			highlight(t, app, eng, "Camera FL")
			app.Press("id:profile:Camera FL")
			pause(app, 60*time.Millisecond)

			var release func()
			if when == "during_in_flight_store" {
				release = eng.holdDevelops()
				app.Key("escape")
				pause(app, 50*time.Millisecond)
			}

			app.Key("g")
			app.WaitFor("id:grid", time.Second)
			if release != nil {
				release()
			}
			pause(app, 150*time.Millisecond)
			if got := eng.storedNames(); len(got) != 0 {
				t.Fatalf("entering grid (%s) stored masters %v, want none", when, got)
			}

			// Leaving the grid back to a.arw must not backfill StoreMaster for it,
			// and must still display the chosen Camera FL look.
			app.Key("g")
			app.WaitUntil(time.Second, func() bool { return !app.Exists("id:grid") })
			if when == "while_open" {
				app.Key("escape")
			}
			pause(app, 150*time.Millisecond)
			if got := eng.storedNames(); len(got) != 0 {
				t.Fatalf("leaving grid (%s) stored masters %v, want none", when, got)
			}
			if got := stageLook(app, eng); got != "Camera FL" {
				t.Fatalf("stage after grid (%s) shows %q, want Camera FL", when, got)
			}
		})
	}
}

func TestShutdownBeforeCloseDropsPendingMasterStore(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, eng)

	highlight(t, app, eng, "Camera FL")
	app.Press("id:profile:Camera FL")
	pause(app, 60*time.Millisecond)

	// Start with a deferred store pending while open; shutting down drops it
	// immediately and never runs StoreMaster even if the browser closes next.
	done := false
	v.cx.Post(func() {
		v.closeRaw()
		done = true
	})
	app.WaitUntil(2*time.Second, func() bool { return done })
	if v.pb.store != "" {
		t.Fatalf("after closeRaw, pending store = %q, want empty", v.pb.store)
	}
	app.Key("escape")
	pause(app, 100*time.Millisecond)
	if got := eng.storedNames(); len(got) != 0 {
		t.Fatalf("shutdown stored masters %v, want none", got)
	}
}

func TestMenuPickClearsPendingBrowserMasterStore(t *testing.T) {
	eng := newFakeBrowseEngine()
	readyTimes(t, time.Minute, time.Minute)
	app, v := startBrowsing(t, eng)
	openBrowser(t, app, eng)

	highlight(t, app, eng, "Camera FL")
	app.Press("id:profile:Camera FL")
	pause(app, 60*time.Millisecond)

	// Picking another profile via the menu path supersedes the pending deferred store.
	v.cx.Post(func() { v.setRawProfile("Camera NT") })
	app.WaitUntil(2*time.Second, func() bool { return slices.Equal(checked(app), []string{"Camera NT"}) })
	app.Key("escape")
	app.WaitUntil(2*time.Second, func() bool { return stageLook(app, eng) == "Camera NT" })
	pause(app, 150*time.Millisecond)
	if got := eng.storedNames(); len(got) != 0 {
		t.Fatalf("superseded browser choice still stored %v, want none", got)
	}
}
