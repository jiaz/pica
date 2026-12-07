package rawmaster

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/rendercache"
)

// inner develops a gray photo of fullW×fullH and records its requests.
type inner struct {
	mu           sync.Mutex
	reqs         []rawengine.Request
	evicts       int
	fullW, fullH int
	err          error
}

func (f *inner) Available() bool { return true }
func (f *inner) Warmup()         {}
func (f *inner) Close()          {}

func (f *inner) Evict(string) {
	f.mu.Lock()
	f.evicts++
	f.mu.Unlock()
}

func (f *inner) Render(ctx context.Context, req rawengine.Request) (rawengine.Frame, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return rawengine.Frame{}, err
	}
	if err := ctx.Err(); err != nil {
		return rawengine.Frame{}, err
	}
	w, h := f.fullW, f.fullH
	if req.MaxEdge > 0 && max(w, h) > req.MaxEdge {
		if w >= h {
			w, h = req.MaxEdge, h*req.MaxEdge/w
		} else {
			w, h = w*req.MaxEdge/h, req.MaxEdge
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:], []byte{150, 120, 90, 255})
	}
	profile := req.Profile
	if profile == "" {
		profile = "Adobe Color"
	}
	return rawengine.Frame{
		Image: img, FullWidth: f.fullW, FullHeight: f.fullH, Full: req.Full,
		Camera: "Sony ILCE-7M5", Profile: profile,
		Profiles:       []rawengine.ProfileOption{{Name: "Adobe Color", Group: 1}, {Name: "Adobe Standard", Group: 1}},
		LensCorrection: req.LensCorrection, LensProfile: "Adobe (Sony FE 20-70mm F4 G)", LensSource: rawengine.LensSourceAdobe,
	}, nil
}

func (f *inner) calls() []rawengine.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]rawengine.Request(nil), f.reqs...)
}

type fixture struct {
	t     *testing.T
	photo string
	dir   string
	env   rendercache.Env
	inner *inner
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if !rendercache.Supported() {
		t.Skip("masters are macOS only")
	}
	photo := filepath.Join(t.TempDir(), "DSC01471.ARW")
	if err := os.WriteFile(photo, []byte("raw sensor data"), 0o644); err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, photo: photo, dir: t.TempDir(), env: rendercache.Env{Engine: "e1"}, inner: &inner{fullW: 7008, fullH: 4672}}
}

// engine opens the cache as a new session would.
func (f *fixture) engine() *Engine {
	env := f.env
	return New(f.inner, rendercache.New(f.dir, 0), func() rendercache.Env { return env })
}

func (f *fixture) render(e *Engine, req rawengine.Request) rawengine.Frame {
	f.t.Helper()
	if req.Path == "" {
		req.Path = f.photo
	}
	frame, err := e.Render(context.Background(), req)
	if err != nil {
		f.t.Fatal(err)
	}
	e.stores.Wait()
	return frame
}

func TestAMissDevelopsTheMasterAndAHitReusesIt(t *testing.T) {
	f := newFixture(t)
	e := f.engine()
	frame := f.render(e, rawengine.Request{MaxEdge: 2560, Profile: "", LensCorrection: true})
	calls := f.inner.calls()
	if len(calls) != 1 || calls[0].MaxEdge != rendercache.MasterEdge || !calls[0].Full {
		t.Fatalf("a miss asked the engine for %+v, want one full-resolution decode at %d", calls, rendercache.MasterEdge)
	}
	if b := frame.Image.Bounds(); b.Dx() != 2560 || b.Dy() < 1706 || b.Dy() > 1707 || frame.Full {
		t.Fatalf("miss frame %v full=%v, want 2560×1707 shrunk from the master", b, frame.Full)
	}
	if f.inner.evicts != 0 {
		t.Fatalf("developing the master evicted the engine's decode %d times; it keeps it for a profile switch or a deeper zoom", f.inner.evicts)
	}

	// A new session: the master serves it, and the engine is not asked.
	e2 := f.engine()
	hit := f.render(e2, rawengine.Request{MaxEdge: 1600, LensCorrection: true})
	if n := len(f.inner.calls()); n != 1 {
		t.Fatalf("a hit asked the engine (%d calls)", n)
	}
	if b := hit.Image.Bounds(); b.Dx() != 1600 || b.Dy() < 1066 || b.Dy() > 1067 {
		t.Fatalf("hit frame %v, want 1600×1067", b)
	}
	if hit.FullWidth != 7008 || hit.FullHeight != 4672 || hit.Camera != "Sony ILCE-7M5" || hit.Profile != "Adobe Color" ||
		len(hit.Profiles) != 2 || hit.Profiles[1].Name != "Adobe Standard" || !hit.LensCorrection ||
		hit.LensSource != rawengine.LensSourceAdobe || hit.LensProfile == "" || hit.Full {
		t.Fatalf("hit frame describes %+v, want what the development said", hit)
	}
	r, g, b, _ := hit.Image.At(10, 10).RGBA()
	if d := max(absDiff(r>>8, 150), absDiff(g>>8, 120), absDiff(b>>8, 90)); d > 3 {
		t.Fatalf("hit color %d,%d,%d, want about 150,120,90", r>>8, g>>8, b>>8)
	}
	// Zooming up to the master's size is served from it as well.
	z := f.render(e2, rawengine.Request{MaxEdge: 4096, Full: true, LensCorrection: true})
	if n := len(f.inner.calls()); n != 1 || z.Image.Bounds().Dx() != 4096 {
		t.Fatalf("a zoom within the master asked the engine (%d calls) or got %v", n, z.Image.Bounds())
	}
}

func absDiff(a, b uint32) uint32 {
	if a > b {
		return a - b
	}
	return b - a
}

func TestDeepZoomsGoToTheEngine(t *testing.T) {
	f := newFixture(t)
	e := f.engine()
	for _, req := range []rawengine.Request{
		{MaxEdge: 0, Full: true},                          // exactly full size
		{MaxEdge: rendercache.MasterEdge + 1, Full: true}, // past the master
	} {
		req.Path = f.photo
		frame := f.render(e, req)
		last := f.inner.calls()[len(f.inner.calls())-1]
		if last != req || frame.Full != req.Full {
			t.Errorf("request %+v went to the engine as %+v", req, last)
		}
	}
	if st := rendercache.New(f.dir, 0).Stats(); st.Files != 0 {
		t.Fatalf("deep zooms stored %d masters", st.Files)
	}
}

func TestEachSettingAndEnvironmentHasItsOwnMaster(t *testing.T) {
	f := newFixture(t)
	f.render(f.engine(), rawengine.Request{MaxEdge: 1000, LensCorrection: true})
	misses := func() int { return len(f.inner.calls()) }
	f.render(f.engine(), rawengine.Request{MaxEdge: 1000, Profile: "Adobe Standard", LensCorrection: true})
	f.render(f.engine(), rawengine.Request{MaxEdge: 1000})
	if misses() != 3 {
		t.Fatalf("another profile or lens correction reused a master (%d developments, want 3)", misses())
	}
	f.render(f.engine(), rawengine.Request{MaxEdge: 1000, Profile: "adobe standard", LensCorrection: true})
	if misses() != 3 {
		t.Fatal("a profile named in other case developed again")
	}
	f.env = rendercache.Env{Engine: "e2"}
	f.render(f.engine(), rawengine.Request{MaxEdge: 1000, LensCorrection: true})
	if misses() != 4 {
		t.Fatal("a new engine reused a master")
	}
	// A rewritten file is another photo.
	if err := os.WriteFile(f.photo, []byte("raw sensor data, edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.render(f.engine(), rawengine.Request{MaxEdge: 1000, LensCorrection: true})
	if misses() != 5 {
		t.Fatal("a rewritten file reused its old master")
	}
}

func TestInvalidateEnvRecomputesIt(t *testing.T) {
	f := newFixture(t)
	n := 0
	e := New(f.inner, rendercache.New(f.dir, 0), func() rendercache.Env {
		n++
		return rendercache.Env{Engine: "e1", Data: string(rune('a' + n))}
	})
	f.render(e, rawengine.Request{MaxEdge: 1000})
	f.render(e, rawengine.Request{MaxEdge: 1000})
	if n != 1 || len(f.inner.calls()) != 1 {
		t.Fatalf("environment computed %d times, %d developments; want 1 and 1", n, len(f.inner.calls()))
	}
	e.InvalidateEnv()
	f.render(e, rawengine.Request{MaxEdge: 1000})
	if n != 2 || len(f.inner.calls()) != 2 {
		t.Fatalf("after InvalidateEnv: environment computed %d times, %d developments; want 2 and 2", n, len(f.inner.calls()))
	}
}

func TestAnUnreadableMasterIsDevelopedAgain(t *testing.T) {
	f := newFixture(t)
	f.render(f.engine(), rawengine.Request{MaxEdge: 1000})
	c := rendercache.New(f.dir, 0)
	fp, _ := c.Fingerprint(f.photo)
	key := rendercache.KeyFor(f.env, fp, rendercache.Settings{})
	entry, ok := c.Get(key)
	if !ok {
		t.Fatal("no master stored")
	}
	// Keep the metadata, break the picture.
	if err := c.PutJPEG(key, []byte{0xFF, 0xD8, 0xFF, 0xD9}, entry.Meta); err != nil {
		t.Fatal(err)
	}
	frame := f.render(f.engine(), rawengine.Request{MaxEdge: 1000})
	if len(f.inner.calls()) != 2 || frame.Image.Bounds().Dx() != 1000 {
		t.Fatalf("an unreadable master was not developed again (%d developments)", len(f.inner.calls()))
	}
}

func TestFailuresStoreNothing(t *testing.T) {
	f := newFixture(t)
	f.inner.err = errors.New("decode failed")
	e := f.engine()
	if _, err := e.Render(context.Background(), rawengine.Request{Path: f.photo, MaxEdge: 1000}); err == nil {
		t.Fatal("an engine error was swallowed")
	}
	f.inner.err = nil
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.Render(ctx, rawengine.Request{Path: f.photo, MaxEdge: 1000}); !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled render returned %v, want context.Canceled", err)
	}
	e.stores.Wait()
	if st := rendercache.New(f.dir, 0).Stats(); st.Files != 0 {
		t.Fatalf("failures stored %d masters", st.Files)
	}
	// A missing photo falls through to the engine, which reports it.
	f.inner.err = os.ErrNotExist
	if _, err := e.Render(context.Background(), rawengine.Request{Path: filepath.Join(f.dir, "gone.arw"), MaxEdge: 1000}); err == nil {
		t.Fatal("a missing photo rendered")
	}
}

func TestProbeTellsAboutCachedMastersWithoutReading(t *testing.T) {
	f := newFixture(t)
	e := f.engine()
	if e.Probe(f.photo, "", true, rawengine.LensAlignmentLightroom) {
		t.Fatal("Probe before anything is known said cached")
	}
	f.render(e, rawengine.Request{MaxEdge: 1000, LensCorrection: true})
	if !e.Probe(f.photo, "", true, rawengine.LensAlignmentLightroom) {
		t.Fatal("Probe after the master was stored said not cached")
	}
	if e.Probe(f.photo, "Adobe Standard", true, rawengine.LensAlignmentLightroom) ||
		e.Probe(f.photo, "", false, rawengine.LensAlignmentLightroom) ||
		e.Probe(f.photo, "", true, rawengine.LensAlignmentCamera) {
		t.Fatal("Probe said cached for settings never developed")
	}
	// A new session knows once its environment is computed, without reading
	// the photo: Probe trusts what it remembers.
	e2 := f.engine()
	if e2.Probe(f.photo, "", true, rawengine.LensAlignmentLightroom) {
		t.Fatal("Probe said cached before the environment was known")
	}
	e2.Warmup()
	deadline := time.Now().Add(5 * time.Second)
	for !e2.Probe(f.photo, "", true, rawengine.LensAlignmentLightroom) {
		if time.Now().After(deadline) {
			t.Fatal("Probe never said cached after Warmup computed the environment")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWithoutACacheFramesComeFromTheEngine(t *testing.T) {
	in := &inner{fullW: 3000, fullH: 2000}
	e := New(in, nil, func() rendercache.Env { return rendercache.Env{} })
	if e.Masters() {
		t.Fatal("an engine without a cache serves masters")
	}
	req := rawengine.Request{Path: "x.arw", MaxEdge: 1000}
	if _, err := e.Render(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if calls := in.calls(); len(calls) != 1 || calls[0] != req {
		t.Fatalf("engine got %+v, want the request as it was", calls)
	}
	if e.Probe("x.arw", "", false, rawengine.LensAlignmentLightroom) {
		t.Fatal("Probe without a cache said cached")
	}
}

var _ rawengine.Engine = (*Engine)(nil)

func TestDefaultEnvStampsOnlyWhatTheEngineReads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dirs := rawengine.DataDirs()
	if len(dirs) == 0 || !strings.HasPrefix(dirs[0], home) {
		t.Skip("data folders are not under HOME here")
	}
	data := dirs[0]
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(data, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	base := DefaultEnv()
	write("window.json", `{"x":1}`)
	if DefaultEnv() != base {
		t.Fatal("Pica's window.json changed the environment")
	}
	write("camera-profiles/Sony ILCE-7M5 Custom.dcp", "dcp")
	withProfile := DefaultEnv()
	if withProfile.Data == base.Data {
		t.Fatal("installing a camera profile left the environment")
	}
	write("lensfun/db/slr-sony.xml", "<lensdatabase/>")
	if DefaultEnv().Data == withProfile.Data {
		t.Fatal("installing the Lensfun database left the environment")
	}
	if base.Pica != Version {
		t.Fatalf("Env.Pica = %q, want %q", base.Pica, Version)
	}
}

// keeper is an inner engine that can hold a photo ready: ready names the one
// it holds, and it records what it is asked to keep.
type keeper struct {
	*inner
	kmu   sync.Mutex
	ready string
	kept  []string
	keeps []time.Duration
}

func (k *keeper) Keep(path string, d time.Duration) {
	k.kmu.Lock()
	k.kept, k.keeps = append(k.kept, path), append(k.keeps, d)
	k.kmu.Unlock()
}

func (k *keeper) Ready(path string) bool {
	k.kmu.Lock()
	defer k.kmu.Unlock()
	return path != "" && k.ready == path
}

func (f *fixture) keeperEngine() (*Engine, *keeper) {
	k := &keeper{inner: f.inner}
	env := f.env
	return New(k, rendercache.New(f.dir, 0), func() rendercache.Env { return env }), k
}

func TestAReadyPhotosCachedMasterIsStillRead(t *testing.T) {
	f := newFixture(t)
	e, k := f.keeperEngine()
	f.render(e, rawengine.Request{MaxEdge: 2560, LensCorrection: true})
	k.ready = f.photo
	// Reading a master takes about as long as developing a ready photo, and
	// less once the GPU has idled.
	f.render(e, rawengine.Request{MaxEdge: 2560, LensCorrection: true})
	if n := len(f.inner.calls()); n != 1 {
		t.Fatalf("a hit on a ready photo developed again (%d developments)", n)
	}
	// Another profile of it is a miss, developed and stored as any other.
	f.render(e, rawengine.Request{MaxEdge: 2560, Profile: "Adobe Standard", LensCorrection: true})
	if n := len(f.inner.calls()); n != 2 {
		t.Fatalf("%d developments after another profile, want 2", n)
	}
	if got := rendercache.New(f.dir, 0).Stats().Files; got != 2 {
		t.Fatalf("%d masters, want 2", got)
	}
}

func TestPrimeReadiesAPhotoAndKeepsIt(t *testing.T) {
	f := newFixture(t)
	e, k := f.keeperEngine()
	req := rawengine.Request{Path: f.photo, Profile: "Adobe Standard", LensCorrection: true}

	if err := e.Prime(context.Background(), req, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	calls := f.inner.calls()
	if len(calls) != 1 {
		t.Fatalf("Prime developed %d times, want 1", len(calls))
	}
	if got := calls[0]; got.MaxEdge != rendercache.MasterEdge || !got.Full || got.Profile != "Adobe Standard" || !got.LensCorrection {
		t.Fatalf("Prime developed %+v, want the photo's master as asked", got)
	}
	if len(k.kept) != 1 || k.kept[0] != f.photo || k.keeps[0] != 30*time.Second {
		t.Fatalf("kept %v for %v, want the photo for 30s", k.kept, k.keeps)
	}
	e.stores.Wait()
	if got := rendercache.New(f.dir, 0).Stats().Files; got != 0 {
		t.Fatalf("Prime stored %d masters, want none", got)
	}

	// Ready already: kept on, with nothing developed.
	k.ready = f.photo
	if err := e.Prime(context.Background(), req, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	if n := len(f.inner.calls()); n != 1 {
		t.Fatalf("Prime developed a ready photo (%d developments)", n)
	}
	if len(k.kept) != 2 || k.keeps[1] != 4*time.Second {
		t.Fatalf("kept for %v, want 30s then 4s", k.keeps)
	}

	e.Keep("", 0)
	if len(k.kept) != 3 || k.kept[2] != "" {
		t.Fatalf("Keep did not reach the engine: %v", k.kept)
	}
}

func TestPrimeHonorsSmallerMaxEdge(t *testing.T) {
	f := newFixture(t)
	e, _ := f.keeperEngine()
	req := rawengine.Request{Path: f.photo, MaxEdge: 256, Profile: "Adobe Standard", LensCorrection: true}
	if err := e.Prime(context.Background(), req, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	calls := f.inner.calls()
	if len(calls) != 1 {
		t.Fatalf("Prime developed %d times, want 1", len(calls))
	}
	if got := calls[0]; got.MaxEdge != 256 || !got.Full || got.Profile != "Adobe Standard" || !got.LensCorrection {
		t.Fatalf("Prime developed %+v, want Full render at MaxEdge 256", got)
	}
	e.stores.Wait()
	if got := rendercache.New(f.dir, 0).Stats().Files; got != 0 {
		t.Fatalf("Prime stored %d masters, want none", got)
	}
}

func TestPrimeDoesNothingWhereTheEngineHoldsNoPhoto(t *testing.T) {
	f := newFixture(t)
	e := f.engine()
	if err := e.Prime(context.Background(), rawengine.Request{Path: f.photo}, time.Second); err != nil {
		t.Fatal(err)
	}
	e.Keep(f.photo, time.Second)
	if n := len(f.inner.calls()); n != 0 {
		t.Fatalf("Prime developed %d times on an engine that holds no photo", n)
	}
	if e.Holds() {
		t.Fatal("Holds on an engine that holds no photo")
	}
	if held, _ := f.keeperEngine(); !held.Holds() {
		t.Fatal("no Holds on an engine that holds one")
	}
}

func TestDevelopReadsAndWritesNoMaster(t *testing.T) {
	f := newFixture(t)
	e := f.engine()
	// A cached master of the profile is not what Develop reads.
	f.render(e, rawengine.Request{MaxEdge: 2560, Profile: "Adobe Standard", LensCorrection: true})

	frame, err := e.Develop(context.Background(), rawengine.Request{Path: f.photo, MaxEdge: 1600, Profile: "Adobe Standard", LensCorrection: true})
	if err != nil {
		t.Fatal(err)
	}
	e.stores.Wait()
	calls := f.inner.calls()
	if len(calls) != 2 {
		t.Fatalf("%d developments, want the master's and Develop's", len(calls))
	}
	if got := calls[1]; got.MaxEdge != 1600 || !got.Full || got.Profile != "Adobe Standard" || !got.LensCorrection {
		t.Fatalf("Develop asked the engine for %+v, want 1600 pixels from the full decode as asked", got)
	}
	if b := frame.Image.Bounds(); max(b.Dx(), b.Dy()) != 1600 || frame.Full {
		t.Fatalf("Develop returned %v, Full %v; want 1600 pixels, not Full", b, frame.Full)
	}
	if got := rendercache.New(f.dir, 0).Stats().Files; got != 1 {
		t.Fatalf("%d masters after Develop, want the one stored before", got)
	}

	// A full-size request is Full.
	frame, err = e.Develop(context.Background(), rawengine.Request{Path: f.photo, Full: true, LensCorrection: true})
	if err != nil {
		t.Fatal(err)
	}
	if !frame.Full {
		t.Fatal("a full-size Develop is not Full")
	}
}

func TestStoreMasterStoresOnlyWhatIsMissing(t *testing.T) {
	f := newFixture(t)
	e := f.engine()
	req := rawengine.Request{Path: f.photo, MaxEdge: 1600, Profile: "Adobe Standard", LensCorrection: true}
	if err := e.StoreMaster(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	e.stores.Wait()
	calls := f.inner.calls()
	if len(calls) != 1 || calls[0].MaxEdge != rendercache.MasterEdge || !calls[0].Full || calls[0].Profile != "Adobe Standard" {
		t.Fatalf("StoreMaster developed %+v, want the profile's master once", calls)
	}
	if got := rendercache.New(f.dir, 0).Stats().Files; got != 1 {
		t.Fatalf("%d masters, want 1", got)
	}
	// Cached now: nothing to develop.
	if err := e.StoreMaster(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if n := len(f.inner.calls()); n != 1 {
		t.Fatalf("StoreMaster developed a cached master (%d developments)", n)
	}
	// And a later Render reads it.
	f.render(e, req)
	if n := len(f.inner.calls()); n != 1 {
		t.Fatalf("the stored master was not read (%d developments)", n)
	}
}
