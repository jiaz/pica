package main

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/jiaz/pica/internal/rawengine"
)

const (
	// browseFrameCount and browseFrameBudget bound the frames kept for the
	// current photo's recent highlights, so going back and forth between two
	// profiles shows in the next frame without developing.
	browseFrameCount  = 4
	browseFrameBudget = 128 << 20
	// browseThumbEdge is a profile thumbnail's long edge in points; it is
	// developed at that times the pixel ratio.
	browseThumbEdge = 128
)

// Hooks for tests and speed measurements: a highlight's frame shown on the
// stage, and a profile's thumbnail arriving.
var (
	onHighlightShown func(path, profile string)
	onProfileThumb   func(path, profile string)
)

// rawDeveloper is an engine that develops frames straight from the photo it
// holds, reading and writing no master, and stores a master on its own
// (rawmaster.Engine). Engines without it develop highlights with Render.
type rawDeveloper interface {
	Develop(ctx context.Context, req rawengine.Request) (rawengine.Frame, error)
	StoreMaster(ctx context.Context, req rawengine.Request) error
}

// profileHighlight is the profile highlighted in the profile browser: the
// row under the pointer, or the one the arrow keys moved to. The stage shows
// it on the current photo; nothing is saved.
type profileHighlight struct {
	name   string // "" for none
	byKeys bool
}

// browseKey is what the browser's frames and thumbnails were developed for.
type browseKey struct {
	path           string
	lensCorrection bool
	lensAlignment  rawengine.LensAlignment
	lensfunGen     uint64
}

// browseFrame is a frame developed for a highlight.
type browseFrame struct {
	profile string
	src     core.ImageSource
	frame   rawengine.Frame
	bytes   int
}

type browseJobKind uint8

const (
	browseIdle browseJobKind = iota
	browseHighlight
	browseStore
	browseThumb
)

// browseJob is the one development the browser has in flight.
type browseJob struct {
	kind     browseJobKind
	path     string
	profile  string
	cancel   context.CancelFunc
	canceled bool
}

// profileBrowser is the state behind the sidebar's profile browser for the
// current RAW photo: whether it is open, the profile highlighted in it, the
// frames developed for highlights, and the rows' thumbnails. One worker
// develops for it: while open it serves the newest highlight first and then
// the next thumbnail; a chosen profile's 4096-pixel master waits until the
// browser closes so highlight and master GPU buffers do not coexist while
// browsing.
type profileBrowser struct {
	open *core.Signal[bool]
	hl   *core.Signal[profileHighlight]
	// shownTick changes when the highlight's frame on the stage does;
	// thumbTick when a thumbnail arrives.
	shownTick *core.Signal[uint64]
	thumbTick *core.Signal[uint64]

	key    browseKey
	wasOn  bool // the browser was open and settled on key.path when last synced
	shown  *browseFrame
	frames []*browseFrame // recent highlights' frames, oldest first
	thumbs map[string]core.ImageSource
	failed map[string]bool // profiles whose thumbnail could not be developed
	// inView is the range of profiles, in list order, whose rows show; their
	// thumbnails come first.
	inViewFrom, inViewTo int

	job   browseJob
	gen   uint64
	want  string // the highlight waiting to develop: at most one
	store string // a chosen profile whose master waits to be stored
}

// initProfileBrowser initializes the browser's state on v; it starts closed.
func (v *viewer) initProfileBrowser() {
	v.pb = profileBrowser{
		open:      core.NewSignal(v.cx, false),
		hl:        core.NewSignal(v.cx, profileHighlight{}),
		shownTick: core.NewSignal(v.cx, uint64(0)),
		thumbTick: core.NewSignal(v.cx, uint64(0)),
		thumbs:    map[string]core.ImageSource{},
		failed:    map[string]bool{},
		inViewTo:  -1,
	}
}

// profileBrowserOpen reports whether the profile browser is open.
func (v *viewer) profileBrowserOpen() bool {
	return v.pb.open != nil && v.pb.open.Get()
}

// openProfileBrowser opens the profile browser. It never waits for the
// engine: the photo is readied and thumbnails developed in the background.
func (v *viewer) openProfileBrowser() {
	if v.pb.open != nil && !v.pb.open.GetUntracked() {
		v.pb.open.Set(true)
	}
}

// closeProfileBrowser closes the profile browser and drops its highlight.
func (v *viewer) closeProfileBrowser() {
	if v.pb.open != nil && v.pb.open.GetUntracked() {
		v.pb.open.Set(false)
	}
}

// highlightedProfile is the profile highlighted in the browser, "" for none.
func (v *viewer) highlightedProfile() profileHighlight {
	if v.pb.hl == nil {
		return profileHighlight{}
	}
	return v.pb.hl.Get()
}

// browsing reports whether the browser may develop for path: open on it, the
// current photo, settled on the stage with a developed frame.
func (v *viewer) browsing(path string) bool {
	if v.pb.open == nil || !v.pb.open.GetUntracked() || v.raw == nil || path == "" {
		return false
	}
	if path != v.currentUntracked() || v.gridShown.GetUntracked() || v.scrubbing.GetUntracked() {
		return false
	}
	if !rawengine.IsRAW(path) || v.rawFailed[path] {
		return false
	}
	_, has := v.rawFrames[path]
	return has
}

// syncProfileBrowser is a reactive effect that keeps the browser's frames and
// thumbnails to the current photo and its lens settings, and drops its
// highlight when the photo changes, the browser closes, or the grid or a
// scrub takes the stage.
func (v *viewer) syncProfileBrowser() {
	open := v.pb.open.Get()
	path := v.current()
	grid := v.gridShown.Get()
	scrub := v.scrubbing.Get()
	key := browseKey{
		path:           path,
		lensCorrection: v.rawLensCorrectionEnabled(),
		lensAlignment:  v.rawLensAlignment(),
	}
	v.rawSync.Get()
	key.lensfunGen = v.rawLensfunGen
	on := open && !grid && !scrub

	switch {
	case key.path != v.pb.key.path:
		v.resetBrowser(true)
	case key != v.pb.key:
		// Another lens setting: the highlight stays and develops again.
		hl := v.pb.hl.GetUntracked().name
		v.resetBrowser(true)
		if on && hl != "" {
			v.pb.hl.Set(profileHighlight{name: hl})
			v.pb.want = hl
		}
	case on != v.pb.wasOn:
		v.resetBrowser(false)
		if on && v.pb.job.kind == browseStore {
			// Reopened before a deferred master finished storing: pause it
			// until the browser closes again so browsing avoids 4096 buffers.
			v.cancelBrowseJob()
		}
		if grid {
			v.dropPendingStore()
		}
	case grid && (v.pb.store != "" || v.pb.job.kind == browseStore):
		v.dropPendingStore()
	}
	v.pb.key = key
	v.pb.wasOn = on
	v.pumpBrowser()
}

// resetBrowser drops the highlight, the frames developed for highlights and
// the work in flight for them. With photo, for another photo or other lens
// settings, it drops the thumbnails and a chosen profile's master waiting to
// be stored too; else that master is still stored.
func (v *viewer) resetBrowser(photo bool) {
	pb := &v.pb
	if photo || pb.job.kind != browseStore {
		pb.gen++
		if pb.job.cancel != nil {
			pb.job.cancel()
		}
		pb.job = browseJob{}
	}
	if photo {
		pb.store = ""
	}
	pb.want = ""
	pb.frames = nil
	if pb.hl != nil && pb.hl.GetUntracked() != (profileHighlight{}) {
		pb.hl.Set(profileHighlight{})
	}
	v.setShownHighlight(nil)
	if photo && (len(pb.thumbs) > 0 || len(pb.failed) > 0) {
		clear(pb.thumbs)
		clear(pb.failed)
		pb.thumbTick.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// dropPendingStore forgets a deferred master store and cancels one already
// in flight, without clearing the browser's thumbnails or highlights.
func (v *viewer) dropPendingStore() {
	pb := &v.pb
	pb.store = ""
	if pb.job.kind == browseStore {
		pb.gen++
		if pb.job.cancel != nil {
			pb.job.cancel()
		}
		pb.job = browseJob{}
	}
}

// setShownHighlight sets the highlight frame the stage shows, nil for the
// chosen one.
func (v *viewer) setShownHighlight(f *browseFrame) {
	if v.pb.shown == f {
		return
	}
	v.pb.shown = f
	if v.pb.shownTick != nil {
		v.pb.shownTick.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// highlightSource returns the frame the stage shows for path's highlight in
// place of rr, its chosen frame: none when nothing is highlighted, or the
// chosen profile is.
func (v *viewer) highlightSource(path string, rr rawRender) (core.ImageSource, bool) {
	if v.pb.shownTick == nil {
		return core.ImageSource{}, false
	}
	v.pb.shownTick.Get()
	f := v.pb.shown
	if f == nil || v.pb.key.path != path || f.src.Pixels == nil {
		return core.ImageSource{}, false
	}
	if hl := v.pb.hl.Get().name; hl == "" || strings.EqualFold(hl, rr.profile) {
		return core.ImageSource{}, false
	}
	return f.src, true
}

// browseProfiles is the current photo's profiles while the browser can
// develop for it, with its chosen frame.
func (v *viewer) browseProfiles() (string, rawRender, []rawengine.ProfileOption, bool) {
	path := v.currentUntracked()
	if !v.browsing(path) {
		return "", rawRender{}, nil, false
	}
	rr := v.rawFrames[path]
	return path, rr, rr.profiles, len(rr.profiles) > 0
}

// highlightProfile shows name on the current photo, without choosing it: at
// once when its frame was developed a moment ago, or is the chosen one's,
// else once it develops, the stage keeping what it shows until then. byKeys
// says the arrow keys moved the highlight there.
func (v *viewer) highlightProfile(name string, byKeys bool) {
	path, rr, opts, ok := v.browseProfiles()
	if !ok || !hasProfileOption(opts, name) {
		return
	}
	pb := &v.pb
	cur := pb.hl.GetUntracked()
	next := profileHighlight{name: name, byKeys: byKeys}
	if cur == next {
		return
	}
	pb.hl.Set(next)
	v.renewBrowserHold(path)
	if strings.EqualFold(cur.name, name) {
		return // the same row, now moved to by the other means
	}
	switch f := v.browseFrameOf(name); {
	case strings.EqualFold(name, rr.profile):
		v.dropHighlightWork()
		v.setShownHighlight(nil)
	case f != nil:
		v.dropHighlightWork()
		v.setShownHighlight(f)
		if onHighlightShown != nil {
			onHighlightShown(path, name)
		}
	case pb.job.kind == browseHighlight && !pb.job.canceled && strings.EqualFold(pb.job.profile, name):
		pb.want = "" // developing already
	default:
		pb.want = name
	}
	v.pumpBrowser()
}

// dropHighlightWork forgets a highlight waiting to develop and stops the one
// developing.
func (v *viewer) dropHighlightWork() {
	v.pb.want = ""
	if v.pb.job.kind == browseHighlight {
		v.cancelBrowseJob()
	}
}

// clearProfileHighlight drops the highlight, and the stage shows the chosen
// profile again without developing. With pointerOnly it keeps a highlight
// the arrow keys moved: the pointer leaving the list does not drop it.
func (v *viewer) clearProfileHighlight(pointerOnly bool) {
	pb := &v.pb
	if pb.hl == nil {
		return
	}
	cur := pb.hl.GetUntracked()
	if cur.name == "" || (pointerOnly && cur.byKeys) {
		return
	}
	pb.hl.Set(profileHighlight{})
	v.dropHighlightWork()
	v.setShownHighlight(nil)
	v.pumpBrowser()
}

// moveProfileHighlight highlights the profile delta rows from the highlighted
// one, else from the chosen one, in list order, stopping at the ends. It
// returns the highlighted profile's index, -1 for none.
func (v *viewer) moveProfileHighlight(delta int) int {
	_, rr, opts, ok := v.browseProfiles()
	if !ok {
		return -1
	}
	from := profileIndex(opts, v.pb.hl.GetUntracked().name)
	if from < 0 {
		from = profileIndex(opts, rr.profile)
	}
	if from < 0 {
		from = 0
		if delta > 0 {
			delta-- // from nothing, the first row is the next one
		}
	}
	i := min(max(from+delta, 0), len(opts)-1)
	v.highlightProfile(opts[i].Name, true)
	return i
}

func profileIndex(opts []rawengine.ProfileOption, name string) int {
	if name == "" {
		return -1
	}
	return slices.IndexFunc(opts, func(o rawengine.ProfileOption) bool { return strings.EqualFold(o.Name, name) })
}

// chooseHighlightedProfile chooses the highlighted profile.
func (v *viewer) chooseHighlightedProfile() {
	if v.pb.hl == nil {
		return
	}
	if name := v.pb.hl.GetUntracked().name; name != "" {
		v.chooseProfile(name)
	}
}

// chooseProfile makes name the current photo's profile from the browser,
// which stays open with the highlight on its row. The frame developed for
// its highlight becomes the photo's frame as it is, so the stage changes
// nothing, then the camera's preference is saved; the profile's master is
// stored in the background once the browser closes. Without that frame it is
// a pick, as from the menu, and its highlight develops meanwhile.
func (v *viewer) chooseProfile(name string) {
	path, rr, opts, ok := v.browseProfiles()
	if !ok || !hasProfileOption(opts, name) {
		return
	}
	pb := &v.pb
	if cur := pb.hl.GetUntracked(); !strings.EqualFold(cur.name, name) {
		v.highlightProfile(name, cur.byKeys)
	}
	v.renewBrowserHold(path)
	if strings.EqualFold(rr.profile, name) {
		return
	}
	f := v.browseFrameOf(name)
	if f == nil {
		v.setRawProfile(name)
		return
	}
	v.installBrowseFrame(path, rr, f)
	v.saveRawProfile(path, rr.camera, name)
	pb.store = name
	v.pumpBrowser()
}

// installBrowseFrame makes f, a highlight's frame, path's frame in place of
// rr, keeping its image source so the stage swaps nothing.
func (v *viewer) installBrowseFrame(path string, rr rawRender, f *browseFrame) {
	fr := f.frame
	v.rawBytes += f.bytes - rr.bytes
	if v.rawBytes < 0 {
		v.rawBytes = 0
	}
	rr.src = f.src
	rr.edge = max(fr.Image.Rect.Dx(), fr.Image.Rect.Dy())
	rr.bytes = f.bytes
	rr.full = fr.Full
	rr.profile = fr.Profile
	if len(fr.Profiles) > 0 {
		rr.profiles = fr.Profiles
	}
	v.rawFrames[path] = rr
	v.touchRawFrame(path)
	v.notifyRaw(path)
}

// browseFrameOf is name's frame among the recent highlights', or nil.
func (v *viewer) browseFrameOf(name string) *browseFrame {
	for i := len(v.pb.frames) - 1; i >= 0; i-- {
		if f := v.pb.frames[i]; strings.EqualFold(f.profile, name) {
			v.pb.frames = append(append(v.pb.frames[:i:i], v.pb.frames[i+1:]...), f)
			return f
		}
	}
	return nil
}

// keepBrowseFrame adds f to the recent highlights' frames, dropping the
// oldest past browseFrameCount or browseFrameBudget; the newest stays.
// Evicted elements are shifted out and cleared so the backing array never
// retains unreachable pixel buffers.
func (v *viewer) keepBrowseFrame(f *browseFrame) {
	pb := &v.pb
	pb.frames = slices.DeleteFunc(pb.frames, func(g *browseFrame) bool { return strings.EqualFold(g.profile, f.profile) })
	pb.frames = append(pb.frames, f)
	total := 0
	for _, g := range pb.frames {
		total += g.bytes
	}
	for len(pb.frames) > 1 && (len(pb.frames) > browseFrameCount || total > browseFrameBudget) {
		total -= pb.frames[0].bytes
		copy(pb.frames, pb.frames[1:])
		pb.frames[len(pb.frames)-1] = nil
		pb.frames = pb.frames[:len(pb.frames)-1]
	}
}

// browseThumbPixels returns the profile thumbnail edge in physical pixels.
func (v *viewer) browseThumbPixels() int {
	return browseThumbEdge * max(int(v.cx.Env().PixelRatio()), 1)
}

// renewBrowserHold keeps the current photo ready under the browser for
// rawReadyBrowserOpen from now, priming it at thumbnail size when the engine
// let go of it.
func (v *viewer) renewBrowserHold(path string) {
	v.holdRawReadyAt(path, rawReadyBrowserOpen, v.rawReady != path, v.browseThumbPixels())
}

// setProfileThumbsInView says which profiles' rows show, as the range of
// their indexes in list order: their thumbnails develop first, top to
// bottom, then the rest's.
func (v *viewer) setProfileThumbsInView(from, to int) {
	if v.pb.inViewFrom == from && v.pb.inViewTo == to {
		return
	}
	v.pb.inViewFrom, v.pb.inViewTo = from, to
	v.pumpBrowser()
}

// profileThumb returns name's thumbnail on the current photo, once developed.
func (v *viewer) profileThumb(name string) (core.ImageSource, bool) {
	if v.pb.thumbTick == nil {
		return core.ImageSource{}, false
	}
	v.pb.thumbTick.Get()
	if v.pb.key.path != v.currentUntracked() {
		return core.ImageSource{}, false
	}
	src, ok := v.pb.thumbs[name]
	return src, ok
}

// nextThumb is the next profile whose thumbnail to develop, "" when none.
func (v *viewer) nextThumb(opts []rawengine.ProfileOption) string {
	pb := &v.pb
	want := func(i int) bool {
		n := opts[i].Name
		_, done := pb.thumbs[n]
		return !done && !pb.failed[n]
	}
	from, to := max(pb.inViewFrom, 0), min(pb.inViewTo, len(opts)-1)
	if pb.inViewTo < 0 {
		from, to = 0, len(opts)-1
	}
	for i := from; i <= to; i++ {
		if want(i) {
			return opts[i].Name
		}
	}
	for i := range opts {
		if want(i) {
			return opts[i].Name
		}
	}
	return ""
}

// thumbsSettled reports whether path has settled on the stage for its
// thumbnails to develop: not stepping fast, its own frame not developing,
// and the engine not readying it.
func (v *viewer) thumbsSettled(path string) bool {
	if v.fastSteps > 0 || v.rawPriming == path || v.rawTimerKey.path == path {
		return false
	}
	return !(v.rawInFlight.path == path && !v.rawInFlightPrefetch)
}

// yieldBrowser stops a thumbnail or a master being stored, which develop
// again later, so path's own frame goes first.
func (v *viewer) yieldBrowser(path string) {
	if j := v.pb.job; (j.kind == browseThumb || j.kind == browseStore) && j.path == path {
		v.cancelBrowseJob()
	}
}

func (v *viewer) cancelBrowseJob() {
	if v.pb.job.kind != browseIdle && !v.pb.job.canceled {
		v.pb.job.canceled = true
		v.pb.job.cancel()
	}
}

// pumpBrowser starts the browser's next development when none is in flight:
// while open, the newest highlight and then the next thumbnail; once closed,
// the master of the last chosen profile while its photo stays current on the
// stage. A highlight stops a thumbnail or a store in flight, and a newer
// highlight the one in flight; what it stops returns at once and develops
// again later.
func (v *viewer) pumpBrowser() {
	pb := &v.pb
	if pb.open == nil {
		return
	}
	if pb.job.kind != browseIdle {
		if pb.want != "" && (pb.job.kind != browseHighlight || !strings.EqualFold(pb.job.profile, pb.want)) {
			v.cancelBrowseJob()
		}
		return
	}
	path, rr, opts, browserOpen := v.browseProfiles()
	ok := browserOpen
	if !browserOpen && pb.store != "" {
		// Closed: only the master of the last choice is left to store.
		path = v.currentUntracked()
		rr, ok = v.rawFrames[path]
		ok = ok && path != "" && !v.gridShown.GetUntracked() && !v.scrubbing.GetUntracked()
		if ok && !strings.EqualFold(pb.store, rr.profile) {
			pb.store = ""
			ok = false
		}
	}
	if !ok || path != pb.key.path {
		return
	}
	req := rawengine.Request{
		Path:           path,
		LensCorrection: pb.key.lensCorrection,
		LensAlignment:  pb.key.lensAlignment,
	}
	switch {
	case pb.want != "":
		req.Profile = pb.want
		pb.want = ""
		// The size of the frame it replaces.
		req.Full = rr.full
		req.MaxEdge = rr.edge
		if fullLong := max(rr.fullWidth, rr.fullHeight); rr.full && fullLong > 0 && rr.edge >= fullLong {
			req.MaxEdge = 0
		}
		v.startBrowseJob(browseHighlight, req)
	case !browserOpen && pb.store != "":
		req.Profile = pb.store
		v.startBrowseJob(browseStore, req)
	default:
		if !v.thumbsSettled(path) {
			return
		}
		name := v.nextThumb(opts)
		if name == "" {
			return
		}
		if v.rawReadyEngine() != nil && v.rawReady != path {
			// The hold ended: ready the photo first.
			v.renewBrowserHold(path)
			if v.rawPriming == path {
				return
			}
		}
		req.Profile = name
		req.MaxEdge = v.browseThumbPixels()
		v.startBrowseJob(browseThumb, req)
	}
}

// startBrowseJob develops req in the background for the browser, as kind.
func (v *viewer) startBrowseJob(kind browseJobKind, req rawengine.Request) {
	ctx, cancel := context.WithCancel(context.Background())
	v.pb.job = browseJob{kind: kind, path: req.Path, profile: req.Profile, cancel: cancel}
	gen := v.pb.gen
	eng := v.raw
	go func() {
		var frame rawengine.Frame
		var err error
		dev, canDevelop := eng.(rawDeveloper)
		switch {
		case kind == browseStore && canDevelop:
			err = dev.StoreMaster(ctx, req)
		case kind == browseStore:
		case canDevelop:
			frame, err = dev.Develop(ctx, req)
		default:
			frame, err = eng.Render(ctx, req)
		}
		cancel()
		v.cx.Post(func() { v.browseJobDone(gen, kind, req, frame, err) })
	}()
}

// browseJobDone takes a browser development's result on the UI thread.
func (v *viewer) browseJobDone(gen uint64, kind browseJobKind, req rawengine.Request, frame rawengine.Frame, err error) {
	pb := &v.pb
	if gen != pb.gen {
		return
	}
	pb.job = browseJob{}
	switch {
	case errors.Is(err, context.Canceled):
	case err != nil:
		log.Printf("rawengine: %s, profile %q: %v", filepath.Base(req.Path), req.Profile, err)
		switch kind {
		case browseThumb:
			pb.failed[req.Profile] = true
		case browseStore:
			pb.store = ""
		}
	case kind == browseStore:
		if strings.EqualFold(pb.store, req.Profile) {
			pb.store = ""
		}
	case frame.Image == nil:
		if kind == browseThumb {
			pb.failed[req.Profile] = true
		}
	case kind == browseThumb:
		v.rawVersion++
		pb.thumbs[req.Profile] = core.ImageSource{Pixels: frame.Image, Version: v.rawVersion}
		pb.thumbTick.Update(func(n uint64) uint64 { return n + 1 })
		if onProfileThumb != nil {
			onProfileThumb(req.Path, req.Profile)
		}
	default:
		v.rawVersion++
		f := &browseFrame{
			profile: req.Profile,
			src:     core.ImageSource{Pixels: frame.Image, Version: v.rawVersion},
			frame:   frame,
			bytes:   len(frame.Image.Pix),
		}
		v.keepBrowseFrame(f)
		if strings.EqualFold(pb.hl.GetUntracked().name, req.Profile) {
			v.setShownHighlight(f)
			if onHighlightShown != nil {
				onHighlightShown(req.Path, req.Profile)
			}
		}
	}
	v.pumpBrowser()
}
