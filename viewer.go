package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/updater"

	"github.com/jiaz/pica/internal/cardwatch"
	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/histogram"
	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/internal/rawengine"
	"github.com/jiaz/pica/internal/thumbcache"
	"github.com/jiaz/pica/internal/viewport"
	"github.com/jiaz/pica/locales"
)

const (
	// ahead is how many photos on each side of the current one stay decoded
	// before a browsing direction is established (e.g. when a folder opens).
	ahead = 2
	// aheadForward and aheadBack shift the 5-photo prefetch window toward the
	// direction the user is stepping, decoding 3 photos ahead while keeping
	// the same flat memory footprint.
	aheadForward = 3
	aheadBack    = 1
	// scrubSettleDelay waits briefly after the last rapid key-repeat step
	// before mounting a full-resolution stage image, avoiding hundreds of
	// wasted full-file NAS downloads while sweeping through a folder.
	scrubSettleDelay = 120 * time.Millisecond
)

// onPhotoLoad, when set, hears each photo's view finish loading its
// picture, on the engine goroutine: the performance test times it.
var onPhotoLoad func(path string)

// notice is what shows instead of a photo: nothing, or why there is none.
type notice struct {
	kind noticeKind
	name string
}

type noticeKind uint8

const (
	noticeNone noticeKind = iota
	noticeCannotOpen
	noticeNoPictures
)

// copyNoticeKind is what the brief notice pill at the bottom of the stage
// says: a path was copied, or a card wasn't ejected.
type copyNoticeKind uint8

const (
	copyNoticeNone copyNoticeKind = iota
	copyNoticeFilePath
	copyNoticeFolderPath
	copyNoticeEjectBusy
	copyNoticeEjectFailed
)

// failed reports whether the notice says something didn't happen.
func (k copyNoticeKind) failed() bool {
	return k == copyNoticeEjectBusy || k == copyNoticeEjectFailed
}

// viewer shows one photo of a folder at a time, fitted to the window or
// zoomed, with its neighbors decoded ahead under it, fitted.
type viewer struct {
	cx        *core.Scope
	rawFolder *folder.Folder               // ungrouped folder listing; nil until a photo opens
	folder    *core.Signal[*folder.Folder] // displayed folder (possibly paired); nil until a photo opens
	dir       *core.Signal[string]         // current browsed directory, even if it has no photos
	index     *core.Signal[int]
	notice    *core.Signal[notice]
	stage     *core.Signal[viewport.Size] // the room photos show in
	zoom      *core.Signal[viewport.View] // the current photo's; fitted again for each photo

	// gesture is the zoom a pinch or a drag began from, and stageDragging
	// suppresses waking the floating toolbar during an active gesture.
	gesture       viewport.View
	stageDragging bool

	// sizes are the upright pixel sizes of the photos whose pictures have
	// loaded, as their loads said, and broken the ones that can't be
	// shown; changes bumps when either changes. All three belong to the
	// engine goroutine.
	sizes   map[string]viewport.Size
	broken  map[string]bool
	changes *core.Signal[uint64]
	// turns are the quarter turns clockwise each photo shows rotated by,
	// for this run; changes bumps with them too.
	turns map[string]int
	// loaded are the photos whose views show their decoded picture.
	loaded map[string]bool
	// previous is the photo that showed before a move to one not decoded
	// yet, which stays on screen until that one is: a jump never shows an
	// empty stage. "" when there is none.
	previous string
	// navDir records the user's current browsing direction: +1 forward,
	// -1 backward, 0 neutral (just opened a folder).
	navDir    int
	lastStep  time.Time // last goTo timestamp, for detecting rapid key-repeat scrubbing
	fastSteps int
	scrubbing *core.Signal[bool]
	scrubStop func() bool
	// firstLogged says the first photo's time to show was logged.
	firstLogged    bool
	firstRawLogged bool
	// src says what each photo's views show: a RAW's embedded preview.
	src      *sources
	cacheGen *core.Signal[uint64] // bumped on debug cache clear to remount grid/strip cold

	// Progressive RAW rendering state (raw.go).
	raw                 rawengine.Engine
	rawWarmed           bool
	rawFrames           map[string]rawRender
	rawOrder            []string // LRU order for rawFrames (oldest first)
	rawBytes            int      // total RGBA bytes held in rawFrames
	rawFailed           map[string]bool
	rawSignals          map[string]*core.Signal[uint64]
	rawSync             *core.Signal[uint64]
	rawHeroBusy         *core.Signal[bool]
	rawLensCorrection   *core.Persisted[bool]   // automatic RAW lens correction, kept between runs
	rawLensAlign        *core.Persisted[string] // lens distortion alignment ("lightroom" or "camera")
	rawLensfunGen       uint64                  // bumped when Lensfun DB is installed, updated, or removed
	lensfunState        *core.Signal[lensfunUIState]
	lensfunLoaded       bool
	lensfunGen          uint64
	lensfunCancel       context.CancelFunc
	rawCameraProfiles   *core.Persisted[string] // JSON map[camera]profile persisted between runs
	rawCameraPref       map[string]string
	rawPathCamera       map[string]string
	rawFolderCamera     map[string]string
	rawProfileOf        map[string]string
	rawVersion          uint64
	rawStop             func() bool
	rawTimerGen         uint64
	rawTimerKey         rawJobKey
	rawCancel           context.CancelFunc
	rawJobGen           uint64
	rawInFlight         rawJobKey
	rawInFlightPrefetch bool
	// rawHeld is the current photo that last decided whether its embedded
	// preview waits for its cached master (rawPreviewHeld), until rawHoldUntil;
	// rawHoldTick changes when a hold ends, so the photo shows its preview.
	rawHeld      string
	rawHoldUntil time.Time
	rawHoldTick  *core.Signal[uint64]
	rawHoldStop  func() bool
	// rawReady is the current RAW photo the engine holds ready to develop
	// again at once (holdRawReady), until rawReadyStop's timer ends that;
	// rawPriming is the photo being made ready. rawBrowserWasOpen is the
	// profile browser's state when syncRawReady last ran.
	rawReady          string
	rawReadyGen       uint64
	rawReadyStop      func() bool
	rawPriming        string
	rawPrimeGen       uint64
	rawPrimeCancel    context.CancelFunc
	rawBrowserWasOpen bool
	// pb is the profile browser's state (profile_browser.go).
	pb profileBrowser

	opening uint64 // the latest open, so an older one finishing late is dropped

	// infoShown says whether the right inspector sidebar shows, kept between
	// runs; details are the photos' metadata read for its Info section, and
	// inspectorSectionsPref remembers each section's expand/collapse state.
	infoShown             *core.Persisted[bool]
	inspectorSectionsPref *core.Persisted[string]
	inspectorSectionSaved map[string]bool
	inspectorSectionOpen  map[string]*core.Signal[bool]
	stripShown            *core.Persisted[bool]   // the filmstrip, kept between runs
	sidebarShown          *core.Persisted[bool]   // the folder sidebar, kept between runs
	groupPairs            *core.Persisted[bool]   // group matching RAW + JPEG/HEIF pairs
	pairPrefer            *core.Persisted[string] // default file shown for grouped pairs ("jpeg" or "raw")
	pairSwapped           map[string]bool         // stems flipped from pairPrefer in the open folder
	gridShown             *core.Signal[bool]
	gridKept              *core.Signal[string] // the folder whose grid stays built while hidden (gridMounted)
	gridWidth             float64
	gridHeight            float64
	gridAreaW, gridAreaH  float64 // the room the grid takes when it shows: its last layout's, or the window's since it hid
	gridScroll            gridScrollState
	details               map[string]details
	detailsRead           *core.Signal[uint64]

	// sidebarPanel, infoPanel and stripPanel are the folder sidebar, the
	// inspector and the filmstrip on screen, sliding as they are toggled;
	// panelArea is the window's content, whose layout their slides animate.
	sidebarPanel, infoPanel, stripPanel *panel
	panelArea                           *core.Ref

	// Lightroom-style Histogram & clipping warning state (histogram.go).
	histCache          map[histKey]*histEntry
	histOrder          []histKey
	histGen            uint64
	histInFlight       histKey
	histSync           *core.Signal[uint64]
	histHoverZone      *core.Signal[histogram.TonalZone]
	histHoverBin       *core.Signal[int]
	histGraphWidth     float64
	histProbe          *core.Signal[histRGBProbe]
	histShadowClip     *core.Signal[bool]
	histHighlightClip  *core.Signal[bool]
	histClipHover      *core.Signal[uint8]
	histClipOverlayKey histOverlayKey
	histClipOverlaySrc core.ImageSource
	histClipVersion    uint64

	// Folder browsing and startup preferences.
	neighbors            *core.Signal[folder.Neighbors]
	neighborsGen         uint64
	neighborsLoading     string // directory currently being read by syncNeighbors/stepSibling
	neighborsStale       bool   // cached neighbors may miss newly created folders
	openingDir           string // directory currently being listed by openDir
	openedDir            string
	openedSubdirs        []folder.Entry
	standardPlaces       *core.Signal[[]place]
	standardPlacesLoaded bool
	pinnedFolders        *core.Persisted[[]string]
	sidebarDrag          *core.Signal[sidebarFolderDrag]
	placesInAppDropOver  *core.Signal[bool]
	placesRowDropOver    *core.Signal[bool]
	placesFileDropOver   *core.Signal[bool]
	sidebarDragEnded     bool
	startupMode          *core.Persisted[string]
	startupFolder        *core.Persisted[string]
	lastDir              *core.Persisted[string]
	cacheLimitMB         *core.Persisted[int]
	cacheStats           *core.Signal[thumbcache.Stats]
	cacheStatsLoaded     *core.Signal[bool]
	cacheStatsGen        uint64
	settingsModal        *core.Signal[bool]
	releaseNotesModal    *core.Signal[bool]

	// Floating HUD state: toolbarPinned keeps both floating pills visible
	// between runs; toolbarPlace is where the photo toolbar sits
	// (toolbarFloating or toolbarTopBar); toolbarActive is transient pointer
	// activity, held open while either pill is hovered, focused, or has a
	// menu open.
	toolbarPinned     *core.Persisted[bool]
	toolbarPlace      *core.Persisted[string]
	toolbarActive     *core.Signal[bool]
	toolbarHover      *core.Signal[bool]
	navHover          *core.Signal[bool]
	toolbarMenuOpen   *core.Signal[bool]
	pairMenuOpen      *core.Signal[bool]
	navMenuOpen       *core.Signal[bool]
	appMenuOpen       *core.Signal[bool]
	contextMenuOpen   *core.Signal[bool]
	toolbarFocused    *core.Signal[bool]
	navFocused        *core.Signal[bool]
	toolbarHideStop   func() bool
	copyNoticeVisible *core.Signal[bool]
	copyNoticeKind    *core.Signal[copyNoticeKind]
	copyNoticeName    *core.Signal[string] // the card a notice names
	copyNoticeStop    func() bool

	// Mounted volumes and the camera cards among them (devices.go).
	volumes            *core.Signal[[]cardwatch.Volume]
	volumeStop         func()
	volumeWatchStarted bool
	volumeWatchTimer   func() bool
	ejecting           map[string]bool    // mount points being ejected
	volumesListed      *core.Signal[bool] // the watcher has reported once

	// Stage card-detected pill (devices.go).
	cardPill        *core.Signal[cardPillState]
	cardPillVisible *core.Signal[bool]
	cardPillPending string // card root currently being counted off the main thread
	cardPillHover   bool
	cardPillStop    func() bool
	cardPillUnmount func() bool
	cardPillCancel  context.CancelFunc
	cardPillGen     uint64

	// The Import window (import.go): its state while it is open, the
	// source it opens on, and its dialog where no window opens.
	imp         *importWindow
	importStart string
	// gridOpening is the opening (opening's count) that shows its folder
	// as a grid once listed.
	gridOpening uint64
	importModal *core.Signal[bool]
	// importing is the import running, as the main window shows it, and
	// quitAfterImport the quit waiting for it to stop (import_follow.go).
	importing       *core.Signal[importFollow]
	quitAfterImport func(quit bool)

	// Clips (clip.go): whether they play muted, kept between runs; the
	// player playing, nil when none; where the current clip is; the
	// current clip's player; and when it was last scrubbed.
	clipMuted   *core.Persisted[bool]
	clipPlaying *core.Signal[*core.Ref]
	clipTime    *core.Signal[clipTime]
	clipRef     *core.Ref
	clipSeekAt  time.Time
}

func newViewer(cx *core.Scope) *viewer {
	panelArea := &core.Ref{}
	v := &viewer{
		cx:        cx,
		folder:    core.NewSignal[*folder.Folder](cx, nil),
		dir:       core.NewSignal(cx, ""),
		index:     core.NewSignal(cx, 0),
		notice:    core.NewSignal(cx, notice{}),
		stage:     core.NewSignal(cx, viewport.Size{}),
		zoom:      core.NewSignal(cx, viewport.View{}),
		sizes:     map[string]viewport.Size{},
		broken:    map[string]bool{},
		turns:     map[string]int{},
		loaded:    map[string]bool{},
		scrubbing: core.NewSignal(cx, false),
		src:       newSources(cx),
		cacheGen:  core.NewSignal(cx, uint64(0)),

		infoShown:           core.NewPersisted(cx, "info.shown", false, core.PersistOptions{}),
		stripShown:          core.NewPersisted(cx, "strip.shown", false, core.PersistOptions{}),
		sidebarShown:        core.NewPersisted(cx, "sidebar.shown", false, core.PersistOptions{}),
		groupPairs:          core.NewPersisted(cx, "view.groupRawJpeg", false, core.PersistOptions{}),
		pairPrefer:          core.NewPersisted(cx, "view.groupRawJpegPrefer", pairPreferJPEG, core.PersistOptions{}),
		gridShown:           core.NewSignal(cx, false),
		gridKept:            core.NewSignal(cx, ""),
		panelArea:           panelArea,
		sidebarPanel:        newPanel(cx, panelArea),
		infoPanel:           newPanel(cx, panelArea),
		stripPanel:          newPanel(cx, panelArea),
		details:             map[string]details{},
		detailsRead:         core.NewSignal(cx, uint64(0)),
		changes:             core.NewSignal(cx, uint64(0)),
		neighbors:           core.NewSignalFunc(cx, folder.Neighbors{}, nil),
		standardPlaces:      core.NewSignalFunc[[]place](cx, nil, nil),
		pinnedFolders:       core.NewPersisted[[]string](cx, "sidebar.pinnedFolders", nil, core.PersistOptions{}),
		sidebarDrag:         core.NewSignal(cx, sidebarFolderDrag{}),
		placesInAppDropOver: core.NewSignal(cx, false),
		placesRowDropOver:   core.NewSignal(cx, false),
		placesFileDropOver:  core.NewSignal(cx, false),
		startupMode:         core.NewPersisted(cx, "startup.mode", startupLast, core.PersistOptions{}),
		startupFolder:       core.NewPersisted(cx, "startup.folder", "", core.PersistOptions{}),
		lastDir:             core.NewPersisted(cx, "startup.lastDir", "", core.PersistOptions{}),
		cacheLimitMB:        core.NewPersisted(cx, "cache.maxMB", defaultCacheLimitMB, core.PersistOptions{}),
		cacheStats:          core.NewSignal(cx, thumbcache.Stats{}),
		cacheStatsLoaded:    core.NewSignal(cx, false),
		settingsModal:       core.NewSignal(cx, false),
		importModal:         core.NewSignal(cx, false),
		releaseNotesModal:   core.NewSignal(cx, false),

		toolbarPinned:     core.NewPersisted(cx, "toolbar.pinned", false, core.PersistOptions{}),
		toolbarPlace:      core.NewPersisted(cx, "toolbar.placement", toolbarFloating, core.PersistOptions{}),
		toolbarActive:     core.NewSignal(cx, false),
		toolbarHover:      core.NewSignal(cx, false),
		navHover:          core.NewSignal(cx, false),
		toolbarMenuOpen:   core.NewSignal(cx, false),
		pairMenuOpen:      core.NewSignal(cx, false),
		navMenuOpen:       core.NewSignal(cx, false),
		appMenuOpen:       core.NewSignal(cx, false),
		contextMenuOpen:   core.NewSignal(cx, false),
		toolbarFocused:    core.NewSignal(cx, false),
		navFocused:        core.NewSignal(cx, false),
		copyNoticeVisible: core.NewSignal(cx, false),
		copyNoticeKind:    core.NewSignal(cx, copyNoticeNone),
		copyNoticeName:    core.NewSignal(cx, ""),
	}
	v.initRaw()
	v.initClips()
	v.initProfileBrowser()
	v.initInspector()
	v.initHistogram()
	v.initDevices()
	v.initImportFollow()
	cx.Cleanup(v.cancelToolbarHide)
	cx.Cleanup(v.cancelCopyNotice)
	cx.Cleanup(v.cancelScrubSettle)
	v.applyCacheLimit(core.Untracked(cx, v.cacheLimitMB.Get))
	if onViewerCreated != nil {
		onViewerCreated(v)
	}
	return v
}

// open shows the photo path names, with its folder to move through; a
// folder opens at its first photo. The folder is read off the engine.
func (v *viewer) open(path string) { v.openPath(path, false) }

// readFolder lists a folder openDir opens; tests replace it to hold a read.
var readFolder = folder.Read

// openDir opens a known directory (e.g. from the sidebar, nav menu, or
// folder picker) with immediate visual feedback: it purges stale thumbnail
// jobs, pauses background workers so os.ReadDir gets uncontested SMB access,
// highlights the target directory right away, and reads the directory in a
// single ReadDir pass.
func (v *viewer) openDir(dir string) {
	mark("open")
	clean := filepath.Clean(dir)
	if abs, err := filepath.Abs(dir); err == nil {
		clean = filepath.Clean(abs)
	}
	v.opening++
	n := v.opening
	v.openingDir = clean
	v.resyncRaw() // a RAW of the folder left stops developing
	v.src.setActiveDir(clean)
	v.src.setOpening(true)
	v.dir.Set(clean)
	go func() {
		t0 := time.Now()
		f, err := readFolder(clean)
		readDur := time.Since(t0)
		if err == nil && f.Len() == 0 {
			err = folder.ErrNoPictures
		}
		v.cx.Post(func() {
			if n != v.opening {
				return
			}
			if onFolderRead != nil && err == nil {
				onFolderRead(clean, f.Len(), readDur)
			}
			v.openingDir = ""
			v.src.setOpening(false)
			switch {
			case errors.Is(err, folder.ErrNoPictures):
				v.openedDir, v.openedSubdirs = clean, f.Subdirs
				v.rawFolder = nil
				v.pairSwapped = nil
				v.gridScroll = gridScrollState{}
				v.src.setActiveDir("")
				v.cx.Batch(func() {
					v.folder.Set(nil)
					v.dir.Set(clean)
					v.index.Set(0)
					v.gridShown.Set(false)
					v.notice.Set(notice{noticeNoPictures, filepath.Base(clean)})
				})
				v.rememberDir(clean)
			case err != nil:
				v.src.setActiveDir("")
				v.notice.Set(notice{noticeCannotOpen, filepath.Base(clean)})
			default:
				mark("listed")
				v.openedDir, v.openedSubdirs = clean, f.Subdirs
				v.show(&f, 0)
				if v.gridOpening == n {
					v.gridShown.Set(true)
				}
			}
			v.syncNeighbors()
		})
	}()
}

// openDirInGrid opens dir as openDir does, showing it as a grid once it
// is listed.
func (v *viewer) openDirInGrid(dir string) {
	v.openDir(dir)
	v.gridOpening = v.opening
}

// openPath opens path; when quiet is true (used for automatic startup folders),
// a missing or unreadable path leaves the empty screen without an error notice.
func (v *viewer) openPath(path string, quiet bool) {
	mark("open")
	v.opening++
	n := v.opening
	v.openingDir = ""
	if !quiet {
		v.src.setOpening(true)
	}
	go func() {
		if quiet && !isExistingDir(path) {
			return
		}
		// A file shows at once, alone, while its folder is listed, which
		// takes a while for a large one.
		alone := false
		abs, absErr := filepath.Abs(path)
		if absErr == nil {
			if info, err := os.Stat(abs); err == nil && info.Mode().IsRegular() {
				alone = true
				f := folder.Folder{Dir: filepath.Dir(abs), Names: []string{filepath.Base(abs)}}
				v.cx.Post(func() {
					if n == v.opening {
						v.show(&f, 0)
					}
				})
			}
		}
		t0 := time.Now()
		f, i, err := folder.Open(path)
		readDur := time.Since(t0)
		v.cx.Post(func() {
			if n != v.opening {
				return
			}
			if onFolderRead != nil && err == nil {
				onFolderRead(f.Dir, f.Len(), readDur)
			}
			if !quiet {
				v.src.setOpening(false)
			}
			switch {
			case err != nil && alone:
				// The file shows alone; its folder can't be listed.
			case errors.Is(err, folder.ErrNoPictures):
				dir := path
				if absErr == nil {
					dir = filepath.Clean(abs)
				}
				v.openedDir, v.openedSubdirs = dir, f.Subdirs
				v.rawFolder = nil
				v.pairSwapped = nil
				v.gridScroll = gridScrollState{}
				v.src.setActiveDir("")
				v.cx.Batch(func() {
					v.folder.Set(nil)
					v.dir.Set(dir)
					v.index.Set(0)
					v.gridShown.Set(false)
					v.notice.Set(notice{noticeNoPictures, filepath.Base(dir)})
				})
				if !quiet {
					v.rememberDir(dir)
				}
				v.syncNeighbors()
			case err != nil:
				if !quiet {
					v.notice.Set(notice{noticeCannotOpen, filepath.Base(path)})
				}
			case alone:
				mark("listed")
				// The same photo, now among its folder's: its zoom stays unless
				// RAW + JPEG grouping maps an opened file to its paired primary.
				v.openedDir, v.openedSubdirs = filepath.Clean(f.Dir), f.Subdirs
				v.rawFolder = &f
				v.pairSwapped = nil
				selected := ""
				if i >= 0 && i < f.Len() {
					selected = f.Names[i]
				}
				prevPath := v.currentUntracked()
				disp, idx := v.displayedFolder(&f, selected)
				changed := disp != nil && idx >= 0 && idx < disp.Len() && disp.Path(idx) != prevPath
				if changed {
					v.previous = ""
				}
				v.cx.Batch(func() {
					v.folder.Set(disp)
					v.dir.Set(f.Dir)
					v.index.Set(idx)
					if changed {
						v.zoom.Set(viewport.View{})
					}
				})
				v.rememberDir(f.Dir)
				v.syncNeighbors()
			default:
				mark("listed")
				v.openedDir, v.openedSubdirs = filepath.Clean(f.Dir), f.Subdirs
				v.show(&f, i)
				v.syncNeighbors()
			}
		})
	}()
}

func (v *viewer) folderPairPrefer() folder.PairPrefer {
	if normalizePairPrefer(core.Untracked(v.cx, v.pairPrefer.Get)) == pairPreferRAW {
		return folder.PreferRAW
	}
	return folder.PreferProcessed
}

// displayedFolder applies the Group RAW + JPEG preference to raw, returning
// the folder to display and the index corresponding to selected.
func (v *viewer) displayedFolder(raw *folder.Folder, selected string) (*folder.Folder, int) {
	if raw == nil {
		return nil, 0
	}
	if core.Untracked(v.cx, v.groupPairs.Get) {
		grouped, idx := raw.GroupPairs(selected, v.folderPairPrefer(), v.pairSwapped)
		return &grouped, idx
	}
	idx := 0
	if selected != "" {
		if i := raw.Index(selected); i >= 0 {
			idx = i
		}
	}
	return raw, idx
}

// regroupOpenFolder rebuilds the displayed folder from rawFolder in place
// after a grouping setting changes without re-reading disk.
func (v *viewer) regroupOpenFolder() {
	if v.rawFolder == nil {
		return
	}
	prevPath := v.currentUntracked()
	selected := ""
	if f := v.folder.GetUntracked(); f != nil {
		if i := v.index.GetUntracked(); i >= 0 && i < f.Len() {
			selected = f.Names[i]
		}
	}
	disp, idx := v.displayedFolder(v.rawFolder, selected)
	if disp == nil || disp.Len() == 0 {
		return
	}
	changed := disp.Path(idx) != prevPath
	if changed {
		if v.isLoaded(prevPath) {
			v.previous = prevPath
		} else {
			v.previous = ""
		}
	}
	v.cx.Batch(func() {
		v.folder.Set(disp)
		v.index.Set(idx)
		if changed {
			v.zoom.Set(viewport.View{})
		}
	})
}

// setGroupPairs updates whether matching RAW + JPEG/HEIF pairs are collapsed
// into one item, re-grouping the open folder in place without re-reading disk.
func (v *viewer) setGroupPairs(on bool) {
	_ = v.groupPairs.Set(on)
	v.pairSwapped = nil
	v.regroupOpenFolder()
}

func (v *viewer) toggleGroupPairs() {
	v.setGroupPairs(!core.Untracked(v.cx, v.groupPairs.Get))
}

// setPairPrefer updates whether grouped RAW + JPEG/HEIF pairs show JPEG/HEIF
// or RAW by default, clearing per-photo pair overrides and updating the open
// folder in place.
func (v *viewer) setPairPrefer(pref string) {
	pref = normalizePairPrefer(pref)
	if normalizePairPrefer(core.Untracked(v.cx, v.pairPrefer.Get)) == pref && len(v.pairSwapped) == 0 {
		return
	}
	_ = v.pairPrefer.Set(pref)
	v.pairSwapped = nil
	v.regroupOpenFolder()
}

// pairInfo returns the currently shown filename and its paired companion
// filename for path, or ok=false when path is not part of a grouped pair.
func (v *viewer) pairInfo(path string) (active, companion string, ok bool) {
	f := v.folder.Get()
	if path == "" || f == nil {
		return "", "", false
	}
	base := filepath.Base(path)
	comp := f.Companion(base)
	if comp == "" {
		return "", "", false
	}
	return base, comp, true
}

// pairFiles returns the processed (JPEG/HEIF) and RAW filenames for a grouped
// pair, along with whether path is currently showing the RAW file.
func (v *viewer) pairFiles(path string) (processed, raw string, isRAW, ok bool) {
	active, comp, ok := v.pairInfo(path)
	if !ok {
		return "", "", false, false
	}
	if folder.IsRAW(active) {
		return comp, active, true, true
	}
	return active, comp, false, true
}

// canSwitchPair reports whether path has a paired RAW or JPEG/HEIF companion
// that can be toggled in place.
func (v *viewer) canSwitchPair(path string) bool {
	_, _, ok := v.pairInfo(path)
	return ok
}

// togglePairFile swaps the current grouped photo between its JPEG/HEIF and RAW
// files in place without changing its index in the folder.
func (v *viewer) togglePairFile() bool {
	f := v.folder.GetUntracked()
	if f == nil || f.Len() == 0 {
		return false
	}
	i := v.index.GetUntracked()
	swapped, nextName, ok := f.SwapPair(i)
	if !ok {
		return false
	}
	prevPath := v.currentUntracked()
	nextPath := swapped.Path(i)
	stem := folder.PairStem(nextName)
	if v.pairSwapped == nil {
		v.pairSwapped = map[string]bool{}
	}
	if v.pairSwapped[stem] {
		delete(v.pairSwapped, stem)
	} else {
		v.pairSwapped[stem] = true
	}
	v.fastSteps = 0
	v.cancelScrubSettle()
	if !v.gridShown.GetUntracked() && !v.isLoaded(nextPath) && !v.broken[nextPath] {
		v.src.setHeroBusy(true)
	}
	if v.isLoaded(prevPath) {
		v.previous = prevPath
	} else {
		v.previous = ""
	}
	v.cx.Batch(func() {
		v.folder.Set(&swapped)
		v.zoom.Set(viewport.View{})
	})
	return true
}

// selectPairRAW switches the current grouped pair to its RAW file (wantRAW=true)
// or its JPEG/HEIF file (wantRAW=false), doing nothing if already showing it.
func (v *viewer) selectPairRAW(wantRAW bool) {
	p := v.currentUntracked()
	if p == "" {
		return
	}
	if folder.IsRAW(filepath.Base(p)) == wantRAW {
		return
	}
	v.togglePairFile()
}

// togglePairFileFromKey toggles RAW ↔ JPEG for the current photo from the
// keyboard shortcut, briefly waking the HUD so the active format badge shows.
func (v *viewer) togglePairFileFromKey() {
	if v.gridShown.GetUntracked() {
		return
	}
	if v.togglePairFile() {
		v.toolbarActive.Set(true)
		v.scheduleToolbarHide(toolbarIdleDelay)
	}
}

// show shows the i-th photo of raw, fitted, applying RAW + JPEG grouping when enabled.
func (v *viewer) show(raw *folder.Folder, i int) {
	v.rawFolder = raw
	v.pairSwapped = nil
	selected := ""
	if raw != nil && i >= 0 && i < raw.Len() {
		selected = raw.Names[i]
	}
	f, idx := v.displayedFolder(raw, selected)
	v.navDir = 0
	v.lastStep = time.Time{}
	v.fastSteps = 0
	v.cancelScrubSettle()
	v.clearStageProbe()
	if f != nil {
		if f.Dir != v.gridScroll.dir {
			v.gridScroll = gridScrollState{}
		}
		v.src.setActiveDir(f.Dir)
	} else {
		v.gridScroll = gridScrollState{}
	}
	// Pause background thumbnail workers synchronously before the reactive
	// flush mounts new filmstrip cells so the hero photo gets the SMB pipe first.
	if v.gridShown.GetUntracked() {
		v.src.setHeroBusy(false)
	} else if f != nil && idx >= 0 && idx < f.Len() {
		p := f.Path(idx)
		if !v.isLoaded(p) && !v.broken[p] {
			v.src.setHeroBusy(true)
		}
	}
	v.cx.Batch(func() {
		v.notice.Set(notice{})
		v.folder.Set(f)
		v.dir.Set(f.Dir)
		v.index.Set(idx)
		v.zoom.Set(viewport.View{})
	})
	v.rememberDir(f.Dir)
}

// pick asks for a photo, or a clip where folders list them, to open.
func (v *viewer) pick() {
	exts := folder.ListedExtensions()
	types := make([]string, 0, len(exts))
	for _, ext := range exts {
		types = append(types, "."+ext)
	}
	slices.Sort(types)
	title := locales.PickerTitle(v.cx)
	if folder.ListsClips() {
		title = locales.PickerTitleClips(v.cx)
	}
	v.cx.PickFiles(core.PickFilesOptions{Types: types, Title: title}, func(files []core.File, err error) {
		if err == nil && len(files) > 0 && files[0].Path != "" {
			v.open(files[0].Path)
		}
	})
}

// pickFolder asks for a folder to open. NSGo's file picker can't choose
// a folder, so folders have a picker of their own.
func (v *viewer) pickFolder() {
	v.cx.PickDirectories(core.PickDirectoriesOptions{Title: locales.FolderPickerTitle(v.cx)}, func(dirs []core.Directory, err error) {
		if err == nil && len(dirs) > 0 && dirs[0].Path != "" {
			v.openDir(dirs[0].Path)
		}
	})
}

// current returns the path of the photo shown, "" when none is.
func (v *viewer) current() string {
	f := v.folder.Get()
	if f == nil || v.notice.Get().kind != noticeNone {
		return ""
	}
	return f.Path(v.index.Get())
}

// inspected is the photo the Inspector shows: the current one, or, while
// it is closed and hidden, the one it showed as it hid, so a closed
// Inspector follows no step and catches up as it opens.
func (v *viewer) inspected() string {
	if v.infoPanel.hidden.Get() {
		p, _ := v.infoPanel.marked.(string)
		return p
	}
	return v.current()
}

// currentUntracked returns the current photo's path without subscribing.
func (v *viewer) currentUntracked() string {
	f := v.folder.GetUntracked()
	if f == nil || v.notice.GetUntracked().kind != noticeNone {
		return ""
	}
	i := v.index.GetUntracked()
	if i < 0 || i >= f.Len() {
		return ""
	}
	return f.Path(i)
}

// windowRange returns the inclusive [lo, hi] indices around i to keep decoded,
// leaning toward v.navDir once the user starts stepping through the folder.
func (v *viewer) windowRange(f *folder.Folder, i int) (lo, hi int) {
	back, fwd := ahead, ahead
	switch {
	case v.navDir > 0:
		back, fwd = aheadBack, aheadForward
	case v.navDir < 0:
		back, fwd = aheadForward, aheadBack
	}
	return max(0, i-back), min(f.Len()-1, i+fwd)
}

// window returns the current photo and its neighbors, the ones kept
// decoded. New unloaded neighbors join once the current photo shows so they
// don't slow its decoding down, while already-decoded neighbors inside the
// new window stay mounted so jumping or fast-stepping never discards work.
// Clips are left out: the current one plays in a player of its own
// (clipWindow).
func (v *viewer) window() []string {
	return slices.DeleteFunc(v.photoWindow(), isClip)
}

func (v *viewer) photoWindow() []string {
	f := v.folder.Get()
	if f == nil {
		return nil
	}
	i := v.index.Get()
	v.changes.Get()
	lo, hi := v.windowRange(f, i)
	if v.gridShown.Get() {
		// Keep already-decoded photos mounted under the grid so leaving grid
		// with Escape is instant, without starting new full-res downloads or
		// RAW decodes hidden behind the grid when switching folders.
		var kept []string
		for j := lo; j <= hi; j++ {
			if p := f.Path(j); v.isLoaded(p) {
				kept = append(kept, p)
			}
		}
		return kept
	}
	if p := f.Path(i); !v.isLoaded(p) && !v.broken[p] {
		deferHero := v.scrubbing.Get()
		paths := make([]string, 0, hi-lo+2)
		prevInWindow := false
		for j := lo; j <= hi; j++ {
			q := f.Path(j)
			if (!deferHero && q == p) || v.isLoaded(q) {
				paths = append(paths, q)
				if q == v.previous {
					prevInWindow = true
				}
			}
		}
		if !prevInWindow && v.previous != "" && v.previous != p && v.isLoaded(v.previous) {
			paths = append(paths, v.previous)
		}
		return paths
	}
	// Neighbors not decoded yet wait while a filmstrip cell waits for its
	// thumbnail: both read from the same disk or server, and a photo's full
	// file would hold up the strip's small reads.
	hold := v.stripShown.Get() && v.src.stripWaiting()
	paths := make([]string, 0, hi-lo+1)
	for j := lo; j <= hi; j++ {
		if q := f.Path(j); !hold || j == i || v.isLoaded(q) {
			paths = append(paths, q)
		}
	}
	return paths
}

func (v *viewer) armScrubSettle() {
	if v.scrubStop != nil {
		v.scrubStop()
	}
	v.scrubbing.Set(true)
	v.scrubStop = v.cx.AfterFunc(scrubSettleDelay, func() {
		v.scrubStop = nil
		v.fastSteps = 0
		if !v.gridShown.GetUntracked() {
			if p := v.currentUntracked(); p != "" && !v.isLoaded(p) && !v.broken[p] {
				if _, ok := v.src.cachedThumb(p); ok {
					// Keep the scrubbed photo's thumbnail steady until full-res
					// loads instead of flipping back to an old pre-scrub photo.
					v.previous = ""
				}
				v.src.setHeroBusy(true)
			}
		}
		v.scrubbing.Set(false)
	})
}

func (v *viewer) cancelScrubSettle() {
	if v.scrubStop != nil {
		v.scrubStop()
		v.scrubStop = nil
	}
	if v.scrubbing.GetUntracked() {
		v.scrubbing.Set(false)
	}
}

// closeGrid leaves grid view and prepares the stage for the selected photo:
// if it isn't decoded at full resolution yet, clear any stale previous photo
// from before grid view (so the stage shows this photo's cached thumbnail
// immediately instead of flashing an unrelated photo) and pause thumbnail
// workers before the filmstrip remounts.
func (v *viewer) closeGrid() {
	if !v.gridShown.GetUntracked() {
		return
	}
	v.fastSteps = 0
	v.cancelScrubSettle()
	if p := v.currentUntracked(); p != "" && !v.isLoaded(p) && !v.broken[p] {
		v.previous = ""
		v.src.setHeroBusy(true)
	}
	v.gridShown.Set(false)
}

// goTo shows the i-th photo of the folder, clamped to it.
func (v *viewer) goTo(i int) {
	f := v.folder.GetUntracked()
	if f == nil || f.Len() == 0 {
		return
	}
	cur := v.index.GetUntracked()
	next := min(max(i, 0), f.Len()-1)
	if next > cur {
		v.navDir = 1
	} else if next < cur {
		v.navDir = -1
	}
	now := time.Now()
	if !v.gridShown.GetUntracked() {
		p := f.Path(next)
		unloaded := !v.isLoaded(p) && !v.broken[p]
		fast := !v.lastStep.IsZero() && now.Sub(v.lastStep) < stripAnimateMinGap
		if fast && unloaded {
			v.fastSteps++
		} else {
			v.fastSteps = 0
		}
		if v.fastSteps >= 2 {
			// Holding an arrow key across unloaded photos: skip mounting
			// intermediate full-res downloads that would clog SMB and let
			// filmstrip thumbnail workers run at full speed until key-up.
			if _, ok := v.src.cachedThumb(p); ok {
				v.previous = ""
			}
			v.armScrubSettle()
			v.src.setHeroBusy(false)
		} else {
			v.cancelScrubSettle()
			if unloaded {
				v.src.setHeroBusy(true)
			}
		}
	}
	v.lastStep = now
	v.clearStageProbe()
	if !v.scrubbing.GetUntracked() {
		// A clip's player goes as soon as it is left, so it can't stay on
		// screen while the next photo decodes.
		if shown := v.shown(); isClip(shown) {
			v.previous = ""
		} else if shown != "" {
			v.previous = shown
		}
	}
	v.cx.Batch(func() {
		v.index.Set(next)
		v.zoom.Set(viewport.View{})
	})
}

// isLoaded reports whether path has a ready picture to show — either from its
// platform ImageView OnLoad or from a developed RAW pixel frame in memory
// (NSGo paints ImageSource{Pixels} synchronously without firing OnLoad).
func (v *viewer) isLoaded(path string) bool {
	if path == "" {
		return false
	}
	if v.loaded[path] {
		return true
	}
	rr, ok := v.rawFrames[path]
	return ok && rr.src.Pixels != nil
}

// shown returns the photo on screen: the current one once it shows its
// picture or can't, else the one that showed before it, if it still shows.
func (v *viewer) shown() string {
	p := v.current()
	v.changes.Get()
	if p == "" || v.isLoaded(p) || v.broken[p] {
		return p
	}
	if v.isLoaded(v.previous) {
		return v.previous
	}
	return p
}

func (v *viewer) step(d int) { v.goTo(v.index.GetUntracked() + d) }

func (v *viewer) first() { v.goTo(0) }

func (v *viewer) last() {
	if f := v.folder.GetUntracked(); f != nil {
		v.goTo(f.Len() - 1)
	}
}

// bindKeys binds the keys that move through the folder.
func (v *viewer) bindKeys() {
	for key, fn := range map[string]func(){
		"right":       func() { v.step(1) },
		"space":       func() { v.step(1) },
		"left":        func() { v.step(-1) },
		"shift+space": func() { v.step(-1) },
		"home":        v.first,
		"end":         v.last,
	} {
		v.cx.OnKeyWith(key, core.KeyOptions{Repeat: true}, fn)
	}
}

// validUTF8 replaces invalid UTF-8 sequences so platform text engines
// never receive malformed bytes from filenames or metadata.
func validUTF8(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }

// title is the window's: the photo's name, the browsed folder's name, or the app's.
func (v *viewer) title() string {
	if p := v.current(); p != "" {
		return validUTF8(filepath.Base(p))
	}
	if d := v.dir.Get(); d != "" {
		base := filepath.Base(d)
		if base == "" || base == string(filepath.Separator) {
			return validUTF8(d)
		}
		return validUTF8(base)
	}
	return locales.AppName(v.cx)
}

// followTitle titles the window after the current photo or folder. A
// change after the first comes a frame after the commit that made it, so a
// step's commit carries the photo and not the window's title: on macOS,
// setting it lays the title bar out again, a millisecond or two of the main
// thread, for a title the window's own bar hides and only the Window menu,
// Mission Control and VoiceOver show. Steps faster than frames set it once.
func (v *viewer) followTitle(cx *core.Scope) {
	started, armed := false, false
	var latest string
	cx.Effect(func() {
		latest = v.title()
		if !started {
			started = true
			cx.SetTitle(latest)
			return
		}
		if armed {
			return
		}
		armed = true
		// Armed from a post, under cx, rather than under this effect, whose
		// next run would dispose of the frame callback.
		cx.Post(func() {
			cx.RequestAnimationFrame(func(time.Time) {
				armed = false
				cx.SetTitle(latest)
			})
		})
	})
}

// view is the window's content: on Windows, a dedicated full-width title bar
// sits above the sidebar and stage; on macOS, the sidebar runs full height
// under the window controls, and a top bar spans the stage and the Inspector
// beside it (the window drag strip, the title, the view switch, "•••" and
// the Inspector toggle), a zoomed photo running under it and the Inspector below it; one
// sidebar toggle floats over the sidebar and the bar.
func (v *viewer) view() core.Node {
	v.cx.Effect(v.readDetails)
	v.cx.Effect(v.syncNeighbors)
	v.cx.Effect(v.syncHeroPriority)
	v.cx.Effect(v.syncRawUpgrade)
	v.cx.Effect(v.syncRawReady)
	v.cx.Effect(v.syncProfileBrowser)
	v.cx.Effect(v.syncHistogram)
	v.cx.Effect(v.keepGrid)
	v.cx.Effect(func() {
		if v.importModal.Get() {
			v.dismissCardPill()
		}
	})
	v.sidebarPanel.follow(v.cx, v.sidebarShown.Get, v.sidebarShown.Get)
	v.infoPanel.follow(v.cx, func() bool { return v.infoShown.Get() && v.current() != "" }, v.infoShown.Get)
	// The filmstrip's cells load the thumbnails of the folder they show, so a
	// closed filmstrip stays built for its folder only, as the grid does.
	v.stripPanel.keep = func() any {
		if f := v.folder.Get(); f != nil {
			return f.Dir
		}
		return ""
	}
	v.stripPanel.mark = func() any { return v.index.Get() }
	v.infoPanel.mark = func() any { return v.current() }
	v.stripPanel.follow(v.cx, func() bool { return v.stripShown.Get() && !v.gridShown.Get() && v.folder.Get() != nil }, v.stripShown.Get)
	return core.View{
		Ref: v.panelArea,
		StyleFunc: func() core.Style {
			s := core.Style{FlexGrow: 1}
			if dedicatedTitleBar(v.cx) {
				s.Background = ui.ColorsOf(v.cx).Background()
			}
			if linuxChrome(v.cx) && !v.cx.Env().FullScreen() {
				s.BorderWidth = 1
				s.BorderColor = ui.Alpha(ui.ColorsOf(v.cx).Text(), 0.10)
			}
			return s
		},
		Children: []core.Node{
			core.Show{When: func() bool { return v.usesWindowsTitleBar(v.cx) }, Then: v.topTitleBar},
			core.View{Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0), Direction: core.Row}, Children: []core.Node{
				v.sidebarPanel.slot("sidebar-slot", panelLeft, sidebarWidth, v.sidebar),
				// On macOS the top bar runs across the stage and the
				// Inspector, which sits under it.
				core.View{
					TestID: "main-area",
					Style:  core.Style{FlexGrow: 1, MinWidth: core.Pt(0), Direction: core.Row},
					Children: []core.Node{
						core.View{Style: core.Style{FlexGrow: 1, MinWidth: core.Pt(0)}, OnLayout: func(b core.Bounds) {
							v.gridAreaW, v.gridAreaH = float64(b.Size.Width), float64(b.Size.Height)
						}, Children: []core.Node{
							// The stage sits below the top bar, and what a
							// zoomed photo has past its top edge shows under
							// the bar, clipped at the window's top.
							core.View{
								TestID: "stage-area",
								StyleFunc: func() core.Style {
									return core.Style{FlexGrow: 1, MinHeight: core.Pt(0), Overflow: core.Hidden, Background: ui.ColorsOf(v.cx).Background()}
								},
								Children: []core.Node{
									// The room the top bar takes above the stage.
									core.View{StyleFunc: func() core.Style {
										var h core.Points
										if v.topBarReserved(v.cx) {
											h = titleBarTop(v.cx)
										}
										return core.Style{Height: core.Pt(h), FlexShrink: core.NoShrink}
									}},
									core.View{Style: core.Style{FlexGrow: 1, MinHeight: core.Pt(0)}, Children: []core.Node{
										v.stageContextMenu(v.cx, v.stageView()),
										v.topScrim(v.cx),
										core.Show{When: func() bool { return v.current() != "" && !v.gridShown.Get() && !v.toolbarInTopBar() }, Then: v.toolbar},
									}},
								},
							},
							v.stripPanel.slot("filmstrip-slot", panelBottom, stripHeight, v.strip),
							core.Show{When: v.gridMounted, Then: v.grid},
							core.Show{When: func() bool { return v.copyNoticeKind.Get() != copyNoticeNone }, Then: v.copyFeedback},
							core.Show{When: func() bool { return v.cardPill.Get().shown() }, Then: v.cardPillView},
						}},
						v.infoPanel.slot("right-sidebar-slot", panelRight, rightSidebarWidth, v.rightSidebar),
						core.Show{When: func() bool { return !v.usesWindowsTitleBar(v.cx) }, Then: v.topDragBar},
						core.Show{When: func() bool { return !v.usesWindowsTitleBar(v.cx) && (v.current() != "" || v.dir.Get() != "") }, Then: v.navBar},
						core.Show{When: func() bool { return !v.usesWindowsTitleBar(v.cx) && v.current() != "" }, Then: v.inspectorToggleBar},
					},
				},
				// One sidebar toggle over both, sliding with the sidebar.
				// Windows' and Linux's full-screen sidebar has its own.
				core.Show{When: func() bool {
					return !v.usesWindowsTitleBar(v.cx) && (!dedicatedTitleBar(v.cx) || !v.sidebarPanel.open.Get())
				}, Then: v.sidebarToggleBar},
			}},
			v.settingsDialog(v.cx),
			v.releaseNotesDialog(v.cx),
			v.importDialog(v.cx),
		}}
}

// handleFileDrop opens the first local file or folder URI dropped onto the window.
func (v *viewer) handleFileDrop(uris []string) {
	if len(uris) > 0 {
		if p := pathOf(uris[0]); p != "" {
			v.open(p)
		}
	}
}

// stageView is the stage the photos show on, with what shows instead of
// them.
func (v *viewer) stageView() core.Node {
	cx := v.cx
	return core.View{
		TestID: "stage",
		StyleFunc: func() core.Style {
			s := core.Style{FlexGrow: 1, Overflow: core.Hidden, Background: ui.ColorsOf(cx).Background()}
			if v.topBarReserved(cx) {
				// The stage area clips it at the window's top, under the bar.
				s.Overflow = core.Visible
			}
			return s
		},
		OnLayout: func(b core.Bounds) {
			v.stage.Set(viewport.Size{W: float64(b.Size.Width), H: float64(b.Size.Height)})
		},
		OnMouseEnter: v.wakeToolbar,
		OnMouseMove: func(e core.MouseEvent) {
			v.wakeToolbar(e)
			v.updateStageProbe(e)
		},
		OnMouseLeave: func(e core.MouseEvent) {
			v.stageMouseLeave(e)
			v.clearStageProbe()
		},
		OnPinch:       v.pinch,
		OnWheel:       v.wheel,
		OnPan:         v.drag,
		PanActivation: core.PanActivation{ActiveOffsetX: 3, ActiveOffsetY: 3},
		OnPress:       v.press,
		OnFileDrop:    v.handleFileDrop,
		Children: []core.Node{
			core.Show{When: v.hasStagePlaceholder, Then: v.stagePlaceholder},
			core.Each(v.window, func(p string) string { return p }, v.photo),
			core.Each(v.clipWindow, func(p string) string { return p }, v.clipView),
			v.stageClippingOverlay(cx),
			core.Show{When: func() bool { return v.folder.Get() == nil && v.notice.Get().kind == noticeNone }, Then: v.empty},
			core.Show{When: v.shownBroken, Then: v.message},
		},
	}
}

// hasStagePlaceholder reports whether an already-in-memory thumbnail can stand
// in for the current photo while its full-resolution image decodes on top.
// It stays off during grid view and while a previous photo is already holding
// the stage during a single-photo jump.
func (v *viewer) hasStagePlaceholder() bool {
	if v.gridShown.Get() {
		return false
	}
	p := v.current()
	v.changes.Get()
	if p == "" || v.isLoaded(p) || v.broken[p] {
		return false
	}
	if !v.scrubbing.Get() && v.previous != "" && v.isLoaded(v.previous) {
		return false
	}
	_, ok := v.src.cachedThumb(p)
	return ok
}

// stagePlaceholder renders the current photo's cached thumbnail fitted to the
// stage behind the loading full-resolution photo, eliminating blank flashes
// when opening a photo from the grid.
func (v *viewer) stagePlaceholder(cx *core.Scope) core.Node {
	return core.Image{
		TestID: "stage-placeholder",
		SourceFunc: func() core.ImageSource {
			src, _ := v.src.cachedThumb(v.current())
			return src
		},
		ResizeMode:   core.Contain,
		FadeDuration: time.Nanosecond,
		OnLoad: func(core.Size) {
			if onStagePlaceholder != nil {
				if p := v.currentUntracked(); p != "" {
					onStagePlaceholder(p)
				}
			}
		},
		StyleFunc: func() core.Style {
			stage := v.stage.Get()
			v.changes.Get()
			turns := v.turnsOf(v.current())
			w, h := stage.W, stage.H
			left, top := 0.0, 0.0
			if turns%2 != 0 {
				w, h = stage.H, stage.W
				left = (stage.W - w) / 2
				top = (stage.H - h) / 2
			}
			return core.Style{
				Transform: core.Transform{Rotate: float32(90 * turns)},
				Position:  core.Absolute,
				Left:      core.Pt(core.Points(left)),
				Top:       core.Pt(core.Points(top)),
				Width:     core.Pt(core.Points(w)),
				Height:    core.Pt(core.Points(h)),
			}
		},
	}
}

// shownBroken says whether something stands in for a photo: an error
// opening, or a current photo that can't be shown.
func (v *viewer) shownBroken() bool {
	if v.notice.Get().kind != noticeNone {
		return true
	}
	v.changes.Get()
	p := v.current()
	return p != "" && v.broken[p]
}

// syncHeroPriority pauses background thumbnail workers while the active
// single-photo view is still loading its preview or initial Stage 1 RAW
// development, giving the hero photo uncontested I/O.
func (v *viewer) syncHeroPriority() {
	if v.gridShown.Get() || v.scrubbing.Get() {
		v.src.setHeroBusy(false)
		return
	}
	p := v.current()
	v.changes.Get()
	rawBusy := v.rawHeroBusy != nil && v.rawHeroBusy.Get()
	v.src.setHeroBusy((p != "" && !v.isLoaded(p) && !v.broken[p]) || rawBusy)
}

// photo is one photo of the window, mounted at once so the platform starts
// decoding it: at the stage's size, which is the size it shows fitted,
// until its picture loads and says its own. It shows while it is the photo
// on screen (shown), and decodes either way.
func (v *viewer) photo(cx *core.Scope, item func() string, _ func() int) core.Node {
	path := item()
	// The decoded picture goes with the view.
	cx.Cleanup(func() { delete(v.loaded, path) })
	return core.Image{
		TestID: "photo:" + filepath.Base(path),
		SourceFunc: func() core.ImageSource {
			if src, ok := v.rawSource(path); ok {
				return src
			}
			if v.rawPreviewHeld(path) {
				return core.ImageSource{} // its cached master shows in a moment
			}
			src, _ := v.src.of(path, sourceFull)
			return src
		},
		ResizeMode:   core.Contain,
		FadeDuration: time.Nanosecond, // shown at once, never faded in
		LabelFunc:    func() string { return validUTF8(filepath.Base(path)) },
		StyleFunc:    func() core.Style { return v.photoStyle(path) },
		OnLoad: func(px core.Size) {
			if px.Width <= 0 || px.Height <= 0 {
				if rawengine.IsRAW(path) && v.raw != nil && v.raw.Available() && !v.rawFailed[path] {
					return
				}
				v.broken[path] = true
				v.changes.Update(func(n uint64) uint64 { return n + 1 })
				return
			}
			if v.current() == path {
				v.logFirstPhoto()
				v.warmupRaw()
				v.startVolumeWatch()
			}
			if !v.hasRawFrame(path) {
				v.sizes[path] = viewport.Size{W: float64(px.Width), H: float64(px.Height)}
			}
			delete(v.broken, path)
			v.loaded[path] = true
			v.changes.Update(func(n uint64) uint64 { return n + 1 })
			if onPhotoLoad != nil {
				onPhotoLoad(path)
			}
		},
		OnError: func(error) {
			if rawengine.IsRAW(path) && v.raw != nil && v.raw.Available() && !v.rawFailed[path] {
				return
			}
			v.broken[path] = true
			v.changes.Update(func(n uint64) uint64 { return n + 1 })
		},
	}
}

// photoStyle places the photo at path: the current one as it is zoomed,
// its neighbors fitted and hidden.
func (v *viewer) photoStyle(path string) core.Style {
	v.changes.Get()
	if _, known := v.sizes[path]; !known {
		// Until its picture says its size: the stage, hidden.
		stage := v.stage.Get()
		return core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0),
			Width: core.Pt(core.Points(stage.W)), Height: core.Pt(core.Points(stage.H)), Opacity: core.Alpha(0)}
	}
	current := v.current() == path
	view := viewport.View{}
	if current {
		view = v.zoom.Get()
	}
	turns := v.turnsOf(path)
	r := rotated(v.stageOf(path).Frame(view), turns)
	s := core.Style{
		Transform: core.Transform{Rotate: float32(90 * turns)},
		Position:  core.Absolute,
		Left:      core.Pt(core.Points(r.X)), Top: core.Pt(core.Points(r.Y)),
		Width: core.Pt(core.Points(r.W)), Height: core.Pt(core.Points(r.H)),
	}
	if v.shown() != path || (!current && v.hasStagePlaceholder()) {
		s.Opacity = core.Alpha(0)
	}
	return s
}

// empty is the window with no photo: how to open one.
func (v *viewer) empty(cx *core.Scope) core.Node {
	return core.View{
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
		Style:   center,
		Children: []core.Node{
			core.Text{ContentFunc: func() string { return locales.EmptyTitle(cx) }, Style: core.Style{FontSize: 20, FontWeight: core.FontWeightSemibold}},
			core.Text{ContentFunc: func() string { return locales.EmptyHint(cx) }, StyleFunc: func() core.Style {
				return core.Style{Color: ui.ColorsOf(cx).Muted()}
			}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8, Margin: core.Edges{Top: 8}}, Children: []core.Node{
				ui.Button{TestID: "empty-open", TextFunc: func() string { return locales.OpenButton(cx) }, OnPress: v.pick},
				ui.Button{TextFunc: func() string { return locales.OpenFolderButton(cx) }, OnPress: v.pickFolder, Variant: ui.ButtonSecondary},
			}},
		},
	}
}

// message says why no photo shows, paired with a subtle empty-state icon.
func (v *viewer) message(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{
			Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0),
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 12, Padding: core.All(24),
		},
		Children: []core.Node{
			core.View{
				TestID: "message-icon",
				StyleFunc: func() core.Style {
					return core.Style{
						Width:          core.Pt(56),
						Height:         core.Pt(56),
						CornerRadius:   16,
						BorderCurve:    core.BorderCurveContinuous,
						BorderWidth:    1,
						BorderColor:    ui.Alpha(colors.Text(), 0.08),
						Background:     ui.Alpha(colors.Text(), 0.045),
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
					}
				},
				Children: []core.Node{iconViewOf(func() *core.SVG {
					if v.clipCannotPlay() {
						return icons.Film()
					}
					return icons.ImageOff()
				}, 24, colors.Muted)},
			},
			core.Show{When: v.clipCannotPlay, Then: v.cannotPlay, Else: func(cx *core.Scope) core.Node {
				return v.messageText(cx)
			}},
		},
	}
}

// clipCannotPlay says whether the current item is a clip that can't play.
func (v *viewer) clipCannotPlay() bool {
	v.changes.Get()
	p := v.currentClip()
	return p != "" && v.broken[p]
}

// messageText says why no photo shows.
func (v *viewer) messageText(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Text{
		TestID: "message",
		ContentFunc: func() string {
			switch n := v.notice.Get(); n.kind {
			case noticeNoPictures:
				return locales.NoPictures(cx, validUTF8(n.name))
			case noticeCannotOpen:
				return locales.CannotOpen(cx, validUTF8(n.name))
			}
			return locales.CannotShow(cx, validUTF8(filepath.Base(v.current())))
		},
		StyleFunc: func() core.Style {
			return core.Style{
				FontSize:   15,
				FontWeight: core.FontWeightMedium,
				Color:      colors.Muted(),
			}
		},
	}
}

// center fills the stage and centers what it holds.
var center = core.Style{
	Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0),
	AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 6, Padding: core.All(24),
}

// menu is the application menu.
func (v *viewer) menu(tr locales.Messages) []desktop.MenuItem {
	none := v.folder.Get() == nil
	noPhoto := v.current() == ""
	noDir := v.dir.Get() == ""
	noParent := v.parentDir() == ""
	appMenu := []desktop.MenuItem{{Role: desktop.MenuAbout}}
	// A release updates itself (NSGo's updater); dev builds and tests don't, so they leave the
	// item out, as NSGo's default menu does.
	if updater.CapabilityOf(v.cx).Managed == updater.ManagedSelf {
		appMenu = append(appMenu, desktop.MenuItem{Label: tr.MenuCheckForUpdates(), OnSelect: func() { updater.Check(v.cx) }})
	}
	appMenu = append(appMenu, []desktop.MenuItem{
		{Label: tr.MenuReleaseNotes(), OnSelect: v.openReleaseNotes}, {Separator: true},
		{Label: tr.MenuSettings(), Shortcut: "mod+,", OnSelect: v.openSettings}, {Separator: true},
		{Role: desktop.MenuHide}, {Role: desktop.MenuHideOthers}, {Role: desktop.MenuShowAll}, {Separator: true},
		{Role: desktop.MenuQuit},
	}...)
	return []desktop.MenuItem{
		{Label: tr.AppName(), Items: appMenu},
		{Label: tr.MenuFile(), Items: []desktop.MenuItem{
			{Label: tr.MenuOpen(), Shortcut: "mod+o", OnSelect: v.pick},
			{Label: tr.MenuOpenFolder(), Shortcut: "mod+shift+o", OnSelect: v.pickFolder},
			{Separator: true},
			{Label: tr.MenuImport(), Shortcut: "mod+shift+i", OnSelect: func() {
				v.dismissCardPill()
				v.openImport("")
			}},
			{Separator: true},
			{Role: desktop.MenuClose},
		}},
		{Label: tr.MenuEdit(), Items: []desktop.MenuItem{
			{Role: desktop.MenuUndo}, {Role: desktop.MenuRedo}, {Separator: true},
			{Role: desktop.MenuCut}, {Role: desktop.MenuCopy, OnSelect: v.copyPhoto},
			{Label: tr.MenuCopyPath(), Shortcut: "mod+alt+c", Disabled: noPhoto, OnSelect: v.copyPath},
			{Role: desktop.MenuPaste}, {Role: desktop.MenuSelectAll},
		}},
		{Label: tr.MenuView(), Items: v.viewMenu(tr)},
		{Label: tr.MenuPhoto(), Items: v.photoMenu(tr)},
		{Label: tr.MenuGo(), Items: []desktop.MenuItem{
			{Label: tr.MenuNext(), Shortcut: "right", Disabled: none, OnSelect: func() { v.step(1) }},
			{Label: tr.MenuPrevious(), Shortcut: "left", Disabled: none, OnSelect: func() { v.step(-1) }},
			{Separator: true},
			{Label: tr.MenuFirst(), Shortcut: "home", Disabled: none, OnSelect: v.first},
			{Label: tr.MenuLast(), Shortcut: "end", Disabled: none, OnSelect: v.last},
			{Separator: true},
			{Label: tr.MenuParentFolder(), Shortcut: "mod+up", Disabled: noParent, OnSelect: v.openParent},
			{Label: tr.MenuPrevFolder(), Shortcut: "mod+alt+left", Disabled: noDir, OnSelect: func() { v.stepSibling(-1) }},
			{Label: tr.MenuNextFolder(), Shortcut: "mod+alt+right", Disabled: noDir, OnSelect: func() { v.stepSibling(1) }},
		}},
		{Label: tr.MenuWindow(), Items: []desktop.MenuItem{
			{Role: desktop.MenuMinimize}, {Role: desktop.MenuZoom}, {Role: desktop.MenuToggleFullScreen}, {Separator: true},
			{Role: desktop.MenuBringAllToFront},
		}},
	}
}

// fileURL returns the file: URL of a local path, as Image sources take it.
func fileURL(path string) string {
	p := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/x is file:///C:/x
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// pathOf returns the local path a dropped file: URL names, folders
// included, or "".
func pathOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") {
		return ""
	}
	p := u.Path
	if runtime.GOOS == "windows" {
		p = strings.TrimPrefix(p, "/")
	}
	return filepath.FromSlash(p)
}
