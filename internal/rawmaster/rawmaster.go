// Package rawmaster develops RAW photos through the disk cache of masters
// (package rendercache), behind the same rawengine.Engine the viewer uses.
//
// A request up to rendercache.MasterEdge pixels is served from the photo's
// master: a hit decodes the master and shrinks it to the request with vImage's
// high-quality resampling (about 40 ms); a miss develops the master from the
// full-resolution decode, shrinks it for the request, and stores it in the
// background. The engine keeps the photo's decode, as before, so switching
// its profile or zooming past the master develops again without decoding. A larger request (a deep zoom), and every request where masters
// are unsupported, goes to the engine as before.
//
// A miss costs half a second because the engine opens and decodes the photo
// and readies its renderer for it. A photo the engine holds ready (Prime, or
// its last development while Keep holds it) skips all three: a miss on
// another profile or lens correction of it then develops in 45–85 ms, the
// longer once the GPU has idled for a second or two.
//
// Frames shrunk from a master report Full false, so the viewer treats them as
// it treats any frame smaller than the photo: sharp at their size, refined
// once zooming goes 1.25 times past them.
package rawmaster

import (
	"context"
	"image"
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/rendercache"
)

// storeWait is how long Close waits for masters still being stored.
const storeWait = 2 * time.Second

// Engine serves RAW frames from masters in a cache, developing them with an
// inner engine. Its methods are safe for concurrent use.
type Engine struct {
	inner rawengine.Engine
	cache *rendercache.Cache
	envFn func() rendercache.Env

	mu    sync.Mutex
	env   rendercache.Env
	envOK bool

	stores sync.WaitGroup
}

// New serves inner's frames from masters in cache, keyed with the
// environment envFn computes (once, and again after InvalidateEnv). A nil
// cache, or a platform without masters, leaves inner's frames as they are.
func New(inner rawengine.Engine, cache *rendercache.Cache, envFn func() rendercache.Env) *Engine {
	return &Engine{inner: inner, cache: cache, envFn: envFn}
}

// Masters reports whether e serves frames from masters.
func (e *Engine) Masters() bool { return e.cache != nil && rendercache.Supported() }

// Available reports whether the inner engine can develop RAW photos.
func (e *Engine) Available() bool { return e.inner.Available() }

// Warmup readies the inner engine and computes the environment in the
// background, so the first lookup does not wait for it.
func (e *Engine) Warmup() {
	e.inner.Warmup()
	if e.Masters() {
		go e.environment()
	}
}

// Evict releases the inner engine's decodes other than keepPath's.
func (e *Engine) Evict(keepPath string) { e.inner.Evict(keepPath) }

// Close waits briefly for masters still being stored, then closes the inner
// engine.
func (e *Engine) Close() {
	done := make(chan struct{})
	go func() {
		e.stores.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(storeWait):
	}
	e.inner.Close()
}

// InvalidateEnv makes the next lookup compute the environment again, after
// something it stamps (the Lensfun database, installed profiles) changed.
func (e *Engine) InvalidateEnv() {
	e.mu.Lock()
	e.envOK = false
	e.mu.Unlock()
}

// environment returns the environment, computing it the first time.
func (e *Engine) environment() rendercache.Env {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.envOK {
		e.env = e.envFn()
		e.envOK = true
	}
	return e.env
}

// Probe reports whether path's master for profile, lens correction, and lens
// distortion alignment is most likely cached, from what is remembered and
// without reading the photo: cheap enough for the UI thread to decide what to
// show while it loads. It is false until the environment is known.
func (e *Engine) Probe(path, profile string, lensCorrection bool, lensAlignment rawengine.LensAlignment) bool {
	if !e.Masters() {
		return false
	}
	e.mu.Lock()
	env, ok := e.env, e.envOK
	e.mu.Unlock()
	if !ok {
		return false
	}
	fp, ok := e.cache.Remembered(path)
	if !ok {
		return false
	}
	return e.cache.Has(rendercache.KeyFor(env, fp, settings(profile, lensCorrection, lensAlignment)))
}

func settings(profile string, lens bool, align rawengine.LensAlignment) rendercache.Settings {
	return rendercache.Settings{Profile: profile, LensCorrection: lens, LensAlignment: uint8(align)}
}

// Render returns req's frame: from the photo's master when req fits in one,
// else from the inner engine.
func (e *Engine) Render(ctx context.Context, req rawengine.Request) (rawengine.Frame, error) {
	if !e.Masters() || req.MaxEdge <= 0 || req.MaxEdge > rendercache.MasterEdge {
		return e.inner.Render(ctx, req)
	}
	fp, err := e.cache.Fingerprint(req.Path)
	if err != nil {
		return e.inner.Render(ctx, req)
	}
	key := rendercache.KeyFor(e.environment(), fp, settings(req.Profile, req.LensCorrection, req.LensAlignment))
	if entry, ok := e.cache.Get(key); ok {
		if err := ctx.Err(); err != nil {
			return rawengine.Frame{}, err
		}
		if img, err := rendercache.DecodeFit(entry.Data, req.MaxEdge); err == nil {
			return frameOf(img, entry.Meta), nil
		}
		e.cache.Remove(key) // unreadable: develop it again
	}
	master, err := e.inner.Render(ctx, masterRequest(req))
	if err != nil {
		return master, err
	}
	fit, err := rendercache.Shrink(master.Image, req.MaxEdge)
	if err != nil {
		return rawengine.Frame{}, err
	}
	e.store(key, master)
	frame := master
	frame.Image = fit
	frame.Full = false
	return frame, nil
}

// Develop returns req's frame straight from the inner engine, reading and
// writing no master: a look tried on the photo the engine holds ready
// develops in 16–28 ms, where reading a cached master takes 60–65 ms. The
// inner engine develops it from the photo's full-resolution decode, decoding
// the photo first when it does not hold it, so the photo stays ready for the
// next look. The frame reports Full only when req asks for it, as a frame of
// req's size from a master would.
func (e *Engine) Develop(ctx context.Context, req rawengine.Request) (rawengine.Frame, error) {
	in := req
	in.Full = true
	frame, err := e.inner.Render(ctx, in)
	if err != nil {
		return frame, err
	}
	frame.Full = frame.Full && req.Full
	return frame, nil
}

// StoreMaster develops req's photo's master for req's profile and lens
// settings and stores it, unless it is cached already: what a look chosen
// from frames Develop made still needs, so the photo opens with it next
// time. It does nothing without masters.
func (e *Engine) StoreMaster(ctx context.Context, req rawengine.Request) error {
	if !e.Masters() {
		return nil
	}
	fp, err := e.cache.Fingerprint(req.Path)
	if err != nil {
		return err
	}
	key := rendercache.KeyFor(e.environment(), fp, settings(req.Profile, req.LensCorrection, req.LensAlignment))
	if e.cache.Has(key) {
		return nil
	}
	master, err := e.inner.Render(ctx, masterRequest(req))
	if err != nil {
		return err
	}
	e.store(key, master)
	return nil
}

// masterRequest is the development of req's photo that its master holds.
func masterRequest(req rawengine.Request) rawengine.Request {
	return rawengine.Request{
		Path:           req.Path,
		MaxEdge:        rendercache.MasterEdge,
		Full:           true,
		Profile:        req.Profile,
		LensCorrection: req.LensCorrection,
		LensAlignment:  req.LensAlignment,
	}
}

// keeper returns the inner engine when it can hold a photo ready to develop
// its master again at once.
func (e *Engine) keeper() rawengine.Keeper {
	if k, ok := e.inner.(rawengine.Keeper); ok && e.Masters() {
		return k
	}
	return nil
}

// Holds reports whether e can hold a photo ready (Prime, Keep).
func (e *Engine) Holds() bool { return e.keeper() != nil }

// Keep holds path ready, once it is, until d passes; an empty path or a d of
// 0 ends that. It does nothing where the inner engine cannot hold a photo.
func (e *Engine) Keep(path string, d time.Duration) {
	if k := e.keeper(); k != nil {
		k.Keep(path, d)
	}
}

// Prime makes req's photo ready and holds it so until keep passes, for a
// change of its profile or lens correction that may follow: unless it is
// ready already, the inner engine opens and decodes it at full resolution and
// runs one GPU render whose frame is dropped. When req.MaxEdge is positive
// and smaller than rendercache.MasterEdge, that warmup render runs at
// req.MaxEdge instead of 4096 so callers such as the profile browser ready
// the full-resolution decode and denoised GPU buffer without allocating
// 4096-pixel sampling and output buffers. It does nothing where the inner
// engine cannot hold a photo.
func (e *Engine) Prime(ctx context.Context, req rawengine.Request, keep time.Duration) error {
	k := e.keeper()
	if k == nil {
		return nil
	}
	k.Keep(req.Path, keep)
	if k.Ready(req.Path) {
		return ctx.Err()
	}
	preq := masterRequest(req)
	if req.MaxEdge > 0 && req.MaxEdge < preq.MaxEdge {
		preq.MaxEdge = req.MaxEdge
	}
	_, err := e.inner.Render(ctx, preq)
	return err
}

// store encodes and writes master in the background.
func (e *Engine) store(key rendercache.Key, master rawengine.Frame) {
	profiles := make([]rendercache.Profile, len(master.Profiles))
	for i, p := range master.Profiles {
		profiles[i] = rendercache.Profile{Name: p.Name, Group: uint8(p.Group)}
	}
	meta := rendercache.Meta{
		FullWidth:      master.FullWidth,
		FullHeight:     master.FullHeight,
		Camera:         master.Camera,
		Profile:        master.Profile,
		Profiles:       profiles,
		LensCorrection: master.LensCorrection,
		LensAlignment:  uint8(master.LensAlignment),
		LensProfile:    master.LensProfile,
		LensSource:     uint8(master.LensSource),
	}
	e.stores.Add(1)
	go func() {
		defer e.stores.Done()
		if err := e.cache.Put(key, master.Image, meta); err != nil {
			log.Printf("rawmaster: storing a master: %v", err)
		}
	}()
}

// frameOf is a frame shrunk from a master, described by its Meta.
func frameOf(img *image.RGBA, m rendercache.Meta) rawengine.Frame {
	profiles := make([]rawengine.ProfileOption, len(m.Profiles))
	for i, p := range m.Profiles {
		profiles[i] = rawengine.ProfileOption{Name: p.Name, Group: rawengine.ProfileGroup(p.Group)}
	}
	return rawengine.Frame{
		Image:          img,
		FullWidth:      m.FullWidth,
		FullHeight:     m.FullHeight,
		Camera:         m.Camera,
		Profile:        m.Profile,
		Profiles:       profiles,
		LensCorrection: m.LensCorrection,
		LensAlignment:  rawengine.LensAlignment(m.LensAlignment),
		LensProfile:    m.LensProfile,
		LensSource:     rawengine.LensSource(m.LensSource),
	}
}

// Version names Pica's own changes to how RAW photos develop, outside the
// engine library (whose digest the environment already holds): raise it when
// one changes, and every master is developed again.
const Version = "1"

// DefaultEnv stamps the installed engine library, the Adobe Camera Raw
// folders the engine reads (its profiles, lens profiles and settings, where
// Adobe's looks live), and the engine's data folders' camera-profiles,
// lens-profiles and lensfun subfolders: only what the engine reads, so other
// files kept there (Pica's window.json, say) leave masters valid.
func DefaultEnv() rendercache.Env {
	var env rendercache.Env
	if lib := rawengine.LibraryPath(); lib != "" {
		env.Engine, _ = rendercache.FileDigest(lib)
	}
	const adobe = "/Library/Application Support/Adobe/CameraRaw"
	env.Adobe = rendercache.TreeStamp(
		filepath.Join(adobe, "CameraProfiles"),
		filepath.Join(adobe, "LensProfiles"),
		filepath.Join(adobe, "Settings"),
	)
	var data []string
	for _, d := range rawengine.DataDirs() {
		data = append(data, filepath.Join(d, "camera-profiles"), filepath.Join(d, "lens-profiles"), filepath.Join(d, "lensfun"))
	}
	env.Data = rendercache.TreeStamp(data...)
	env.Pica = Version
	return env
}
