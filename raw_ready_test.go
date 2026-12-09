package main

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/jiaz/pica/internal/rawengine"
)

// fakeReadyEngine is a fakeRawEngine that can hold a photo ready: it records
// what it is asked to make ready and to keep.
type fakeReadyEngine struct {
	*fakeRawEngine
	rmu    sync.Mutex
	primed []rawengine.Request
	kept   []string // the photo of each Prime and Keep, "" where one ends
	keeps  []time.Duration
}

func (f *fakeReadyEngine) Holds() bool { return true }

func (f *fakeReadyEngine) Prime(_ context.Context, req rawengine.Request, keep time.Duration) error {
	f.rmu.Lock()
	defer f.rmu.Unlock()
	f.primed = append(f.primed, req)
	f.kept, f.keeps = append(f.kept, filepath.Base(req.Path)), append(f.keeps, keep)
	return nil
}

func (f *fakeReadyEngine) Keep(path string, d time.Duration) {
	f.rmu.Lock()
	defer f.rmu.Unlock()
	name := ""
	if path != "" {
		name = filepath.Base(path)
	}
	f.kept, f.keeps = append(f.kept, name), append(f.keeps, d)
}

// lastKept is the photo last kept, "" once it was let go, and for how long.
func (f *fakeReadyEngine) lastKept() (string, time.Duration) {
	f.rmu.Lock()
	defer f.rmu.Unlock()
	if len(f.kept) == 0 {
		return "", 0
	}
	return f.kept[len(f.kept)-1], f.keeps[len(f.keeps)-1]
}

func (f *fakeReadyEngine) primes() []rawengine.Request {
	f.rmu.Lock()
	defer f.rmu.Unlock()
	return append([]rawengine.Request(nil), f.primed...)
}

func newFakeReadyEngine() *fakeReadyEngine {
	return &fakeReadyEngine{fakeRawEngine: &fakeRawEngine{
		fullW:  4608,
		fullH:  3072,
		camera: "Sony ILCE-7M4",
		profiles: []rawengine.ProfileOption{
			{Name: "Adobe Color", Group: rawengine.ProfileAdobe},
			{Name: "Adobe Vivid", Group: rawengine.ProfileAdobe},
			{Name: "Camera FL", Group: rawengine.ProfileCamera},
		},
	}}
}

// readyTimes sets how long a photo is held ready while the test runs.
func readyTimes(t *testing.T, afterSwitch, browserOpen time.Duration) {
	a, b := rawReadyAfterSwitch, rawReadyBrowserOpen
	rawReadyAfterSwitch, rawReadyBrowserOpen = afterSwitch, browserOpen
	t.Cleanup(func() { rawReadyAfterSwitch, rawReadyBrowserOpen = a, b })
}

// asked reports whether the engine was asked to develop name with profile.
func (f *fakeRawEngine) asked(name, profile string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requests {
		if filepath.Base(r.Path) == name && r.Profile == profile {
			return true
		}
	}
	return false
}

func TestOpeningTheProfileBrowserReadiesThePhoto(t *testing.T) {
	eng := newFakeReadyEngine()
	readyTimes(t, 20*time.Second, 40*time.Second)
	app := startRawFolder(t, eng)
	if got := eng.primes(); len(got) != 0 {
		t.Fatalf("a photo was readied before anything asked for another profile: %+v", got)
	}

	app.Key("p")
	app.WaitFor("id:profile:Camera FL", 2*time.Second)
	app.WaitUntil(2*time.Second, func() bool { return len(eng.primes()) > 0 })
	primes := eng.primes()
	if len(primes) != 1 || filepath.Base(primes[0].Path) != "a.arw" || !primes[0].LensCorrection || primes[0].MaxEdge != browseThumbEdge {
		t.Fatalf("opening the profile browser readied %+v, want a.arw once at thumbnail edge %d", primes, browseThumbEdge)
	}
	if name, d := eng.lastKept(); name != "a.arw" || d != 40*time.Second {
		t.Fatalf("under its open browser the photo is kept %q for %v, want a.arw for 40s", name, d)
	}

	app.Press("id:profile:Camera FL")
	app.WaitUntil(2*time.Second, func() bool { return eng.asked("a.arw", "Camera FL") })
	// Once the browser closes the photo stays ready a while for the next
	// change.
	app.Key("escape")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:basic-profile-value").Text == "Camera FL"
	})
	app.WaitUntil(2*time.Second, func() bool {
		name, d := eng.lastKept()
		return name == "a.arw" && d == 20*time.Second
	})
}

func TestNeighboursWaitWhileAPhotoIsHeldReady(t *testing.T) {
	eng := newFakeReadyEngine()
	readyTimes(t, 400*time.Millisecond, time.Minute)
	app := startRawFolder(t, eng)
	app.WaitUntil(2*time.Second, func() bool { return eng.asked("b.arw", "") })

	app.Key("p")
	app.WaitFor("id:profile:Camera FL", 2*time.Second)
	app.Press("id:profile:Camera FL")
	app.Key("escape")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Find("id:basic-profile-value").Text == "Camera FL"
	})
	// Developing b.arw now would take the engine from a.arw.
	pause(app, 150*time.Millisecond)
	if eng.asked("b.arw", "Camera FL") {
		t.Fatal("a neighbour was developed while the photo was held ready")
	}
	if name, _ := eng.lastKept(); name != "a.arw" {
		t.Fatalf("the photo held ready is %q, want a.arw", name)
	}

	// Once the hold ends the photo is let go and its neighbours follow.
	app.WaitUntil(3*time.Second, func() bool { return eng.asked("b.arw", "Camera FL") })
	if name, _ := eng.lastKept(); name != "" {
		t.Fatalf("after the hold the engine still keeps %q", name)
	}
}

func TestSteppingAwayLetsTheReadyPhotoGo(t *testing.T) {
	eng := newFakeReadyEngine()
	readyTimes(t, time.Minute, time.Minute)
	app := startRawFolder(t, eng)

	app.Key("p")
	app.WaitFor("id:profile:Camera FL", 2*time.Second)
	if name, _ := eng.lastKept(); name != "a.arw" {
		t.Fatalf("the photo held ready is %q, want a.arw", name)
	}
	app.Key("escape")
	app.Key("right")
	shown(t, app, "b.arw")
	app.WaitUntil(2*time.Second, func() bool {
		name, _ := eng.lastKept()
		return name == ""
	})
	// Its neighbours are developed again.
	app.WaitUntil(2*time.Second, func() bool { return eng.asked("c.arw", "") })
}

func TestHoveringProfileFieldReadiesAtThumbnailEdge(t *testing.T) {
	eng := newFakeReadyEngine()
	readyTimes(t, 20*time.Second, 40*time.Second)
	app := startRawFolder(t, eng)
	app.Key("i")
	app.WaitFor("id:basic-profile-field", 2*time.Second)

	app.Hover("id:basic-profile-field")
	app.WaitUntil(2*time.Second, func() bool { return len(eng.primes()) == 1 })
	got := eng.primes()[0]
	if filepath.Base(got.Path) != "a.arw" || got.MaxEdge != browseThumbEdge {
		t.Fatalf("hovering Profile field primed %+v, want a.arw at MaxEdge %d", got, browseThumbEdge)
	}
}

func TestMenuProfileSwitchReadiesAtMasterEdge(t *testing.T) {
	eng := newFakeReadyEngine()
	readyTimes(t, 20*time.Second, 40*time.Second)
	var v *viewer
	onViewerCreated = func(x *viewer) { v = x }
	t.Cleanup(func() { onViewerCreated = nil })
	app := startRawFolder(t, eng)

	// Non-browser pick (menu bar path): after the frame arrives while the
	// photo is held ready, Prime keeps MaxEdge 0 (master edge) for the next
	// 4096 master render.
	v.cx.Post(func() { v.setRawProfile("Camera FL") })
	app.WaitUntil(2*time.Second, func() bool { return len(eng.primes()) == 1 })
	got := eng.primes()[0]
	if filepath.Base(got.Path) != "a.arw" || got.MaxEdge != 0 {
		t.Fatalf("non-browser switch primed %+v, want a.arw at MaxEdge 0 (master)", got)
	}
}

// pause lets d pass with the app running.
func pause(app *nsgotest.App, d time.Duration) {
	until := time.Now().Add(d)
	app.WaitUntil(d+2*time.Second, func() bool { return time.Now().After(until) })
}
