package importer

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jiaz/pica/internal/folder"
	"github.com/jiaz/pica/internal/meta"
)

const scanWorkers = 8

// ScanOptions configures how Scan walks a source directory.
type ScanOptions struct {
	// Subfolders walks every directory below root when true; when false, only
	// files directly inside root are considered.
	Subfolders bool

	fs fileSystem // optional test seam
}

// DefaultScanOptions returns the default options for Scan (including subfolders).
func DefaultScanOptions() ScanOptions {
	return ScanOptions{Subfolders: true}
}

// ScanProgress reports file inspection progress during Scan.
type ScanProgress struct {
	Done  int
	Total int
}

// Counts holds the number of photo and video items (tiles) in a source folder.
type Counts struct {
	Photos int
	Videos int
}

// Total returns Photos + Videos.
func (c Counts) Total() int {
	return c.Photos + c.Videos
}

// Count walks root and counts photo and video items under the same listing,
// skipping, pairing, and sidecar rules as Scan, reading only directory listings
// and never opening any file.
func Count(ctx context.Context, root string, opts ScanOptions) (Counts, error) {
	items, _, err := listItems(ctx, defaultFS(opts.fs), root, opts, nil)
	if err != nil {
		return Counts{}, err
	}
	var c Counts
	for _, it := range items {
		if it.Kind == KindVideo {
			c.Videos++
		} else {
			c.Photos++
		}
	}
	return c, nil
}

// Scan walks root, groups supported photos (pairing same-stem RAW + JPEG/HEIF)
// and video clips with their same-directory sidecars, computes per-file
// fingerprints, reads photo EXIF capture times and MP4/MOV lengths with bounded
// concurrency, and returns items ordered by time taken, then name.
func Scan(ctx context.Context, root string, opts ScanOptions, progress func(ScanProgress)) ([]Item, error) {
	fsys := defaultFS(opts.fs)
	items, totalFiles, err := listItems(ctx, fsys, root, opts, newThumbLookup(fsys))
	if err != nil {
		return nil, err
	}

	if progress != nil {
		progress(ScanProgress{Done: 0, Total: totalFiles})
	}
	if len(items) == 0 {
		return nil, nil
	}

	scanCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		progMu   sync.Mutex
		done     int
		errMu    sync.Mutex
		firstErr error
	)
	setErr := func(err error) {
		errMu.Lock()
		if firstErr == nil {
			firstErr = err
			cancel()
		}
		errMu.Unlock()
	}
	reportFile := func() {
		if progress == nil {
			return
		}
		progMu.Lock()
		done++
		d := done
		progress(ScanProgress{Done: d, Total: totalFiles})
		progMu.Unlock()
	}

	workers := min(scanWorkers, len(items))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			buf := make([]byte, 2*fingerprintSpan)
			for idx := range jobs {
				if scanCtx.Err() != nil {
					return
				}
				if err := inspectItem(scanCtx, fsys, &items[idx], buf, reportFile); err != nil {
					setErr(err)
					return
				}
			}
		})
	}

	for i := range items {
		select {
		case jobs <- i:
		case <-scanCtx.Done():
			break
		}
		if scanCtx.Err() != nil {
			break
		}
	}
	close(jobs)
	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	slices.SortStableFunc(items, compareItems)
	return items, nil
}

type listedDir struct {
	path    string
	entries []os.DirEntry
}

func listItems(ctx context.Context, fsys fileSystem, root string, opts ScanOptions, thmbnl *thumbLookup) ([]Item, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	st, err := fsys.Stat(root)
	if err != nil {
		return nil, 0, err
	}
	if !st.IsDir() {
		return nil, 0, fmt.Errorf("importer: %s is not a directory", root)
	}

	var dirs []listedDir
	if opts.Subfolders {
		if err := collectDirs(ctx, fsys, root, &dirs); err != nil {
			return nil, 0, err
		}
	} else {
		entries, err := fsys.ReadDir(root)
		if err != nil {
			return nil, 0, err
		}
		dirs = []listedDir{{path: root, entries: entries}}
	}

	var items []Item
	totalFiles := 0
	for _, d := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		rel, err := filepath.Rel(root, d.path)
		if err != nil || rel == "." {
			rel = ""
		}
		dirItems := groupDir(d.path, rel, d.entries, thmbnl)
		for _, it := range dirItems {
			totalFiles += len(it.Files)
		}
		items = append(items, dirItems...)
	}
	return items, totalFiles, nil
}

func collectDirs(ctx context.Context, fsys fileSystem, dir string, out *[]listedDir) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := fsys.ReadDir(dir)
	if err != nil {
		return err
	}
	*out = append(*out, listedDir{path: dir, entries: entries})
	var subdirs []string
	parentIsM4ROOT := strings.EqualFold(filepath.Base(dir), "M4ROOT")
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !e.IsDir() {
			continue
		}
		if parentIsM4ROOT && (strings.EqualFold(name, "THMBNL") || strings.EqualFold(name, "SUB")) {
			continue
		}
		subdirs = append(subdirs, name)
	}
	slices.SortFunc(subdirs, compareNames)
	for _, name := range subdirs {
		if err := collectDirs(ctx, fsys, filepath.Join(dir, name), out); err != nil {
			return err
		}
	}
	return nil
}

func groupDir(dir, rel string, entries []os.DirEntry, thmbnl *thumbLookup) []Item {
	var names []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || e.IsDir() {
			continue
		}
		// Skip non-regular entries (devices, sockets, FIFOs, symlinks).
		if !e.Type().IsRegular() {
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil
	}
	slices.SortFunc(names, compareNames)

	type photoPair struct {
		raw       string
		processed string
	}
	pairByStem := make(map[string]*photoPair)
	var photoNames []string
	var videoNames []string
	var sonyXML []string
	var videoSidecars []string // .THM, .WAV
	var xmpSidecars []string

	for _, name := range names {
		switch {
		case IsPhoto(name):
			photoNames = append(photoNames, name)
			isProc := folder.IsProcessed(name)
			isRaw := !isProc && folder.IsRAW(name)
			if isProc || isRaw {
				stem := folder.PairStem(name)
				if stem != "" {
					p := pairByStem[stem]
					if p == nil {
						p = &photoPair{}
						pairByStem[stem] = p
					}
					if isRaw && p.raw == "" {
						p.raw = name
					} else if isProc && p.processed == "" {
						p.processed = name
					}
				}
			}
		case IsVideo(name):
			videoNames = append(videoNames, name)
		default:
			lower := strings.ToLower(name)
			ext := lowerExt(name)
			switch {
			case strings.HasSuffix(lower, "m01.xml") && len(lower) > len("m01.xml"):
				sonyXML = append(sonyXML, name)
			case ext == "thm" || ext == "wav":
				videoSidecars = append(videoSidecars, name)
			case ext == "xmp":
				xmpSidecars = append(xmpSidecars, name)
			}
		}
	}

	if len(photoNames) == 0 && len(videoNames) == 0 {
		return nil
	}

	pairedCompanion := make(map[string]string) // raw -> processed
	pairedHidden := make(map[string]bool)      // processed names folded into a pair
	for _, p := range pairByStem {
		if p.raw != "" && p.processed != "" {
			pairedCompanion[p.raw] = p.processed
			pairedHidden[p.processed] = true
		}
	}

	var items []Item
	photoByStem := make(map[string]int)
	for _, name := range photoNames {
		if pairedHidden[name] {
			continue
		}
		var files []File
		if comp, ok := pairedCompanion[name]; ok {
			files = []File{
				newFile(dir, rel, name, RoleRAW),
				newFile(dir, rel, comp, RoleProcessed),
			}
		} else {
			role := RoleProcessed
			if folder.IsRAW(name) {
				role = RoleRAW
			}
			files = []File{newFile(dir, rel, name, role)}
		}
		idx := len(items)
		items = append(items, Item{
			Kind:   KindPhoto,
			Name:   name,
			Dir:    dir,
			RelDir: rel,
			Files:  files,
		})
		stem := folder.PairStem(name)
		if _, exists := photoByStem[stem]; !exists {
			photoByStem[stem] = idx
		} else if len(files) == 2 && len(items[photoByStem[stem]].Files) == 1 {
			// Prefer the paired tile if a stem has an extra unpaired photo file.
			photoByStem[stem] = idx
		}
	}

	videoByStem := make(map[string]int)
	for _, name := range videoNames {
		idx := len(items)
		items = append(items, Item{
			Kind:   KindVideo,
			Name:   name,
			Dir:    dir,
			RelDir: rel,
			Files:  []File{newFile(dir, rel, name, RoleVideo)},
		})
		stem := folder.PairStem(name)
		if _, exists := videoByStem[stem]; !exists {
			videoByStem[stem] = idx
		}
	}

	attachSidecar := func(idx int, name string) {
		items[idx].Files = append(items[idx].Files, newFile(dir, rel, name, RoleSidecar))
	}
	for _, name := range sonyXML {
		lower := strings.ToLower(name)
		stem := lower[:len(lower)-len("m01.xml")]
		if idx, ok := videoByStem[stem]; ok {
			attachSidecar(idx, name)
		}
	}
	for _, name := range videoSidecars {
		stem := folder.PairStem(name)
		if idx, ok := videoByStem[stem]; ok {
			attachSidecar(idx, name)
		}
	}
	for _, name := range xmpSidecars {
		stem := folder.PairStem(name)
		if idx, ok := photoByStem[stem]; ok {
			attachSidecar(idx, name)
		} else if idx, ok := videoByStem[stem]; ok {
			attachSidecar(idx, name)
		}
	}

	// Keep sidecars sorted naturally after the main file(s), and resolve video
	// camera thumbnails (<M4ROOT>/THMBNL/<stem>T01.JPG, or same-dir .THM).
	for i := range items {
		it := &items[i]
		sideStart := 0
		for sideStart < len(it.Files) && !it.Files[sideStart].Role.IsSidecar() {
			sideStart++
		}
		if len(it.Files)-sideStart > 1 {
			slices.SortFunc(it.Files[sideStart:], func(a, b File) int {
				return compareNames(a.Name, b.Name)
			})
		}
		if it.Kind == KindVideo && thmbnl != nil {
			stem := folder.PairStem(it.Name)
			if p := thmbnl.sonyThumb(dir, stem); p != "" {
				it.ThumbPath = p
			} else {
				for _, f := range it.Files[sideStart:] {
					if lowerExt(f.Name) == "thm" {
						it.ThumbPath = f.Path
						break
					}
				}
			}
		}
	}
	return items
}

func newFile(dir, rel, name string, role FileRole) File {
	return File{
		Path:   filepath.Join(dir, name),
		Name:   name,
		RelDir: rel,
		Role:   role,
	}
}

func inspectItem(ctx context.Context, fsys fileSystem, it *Item, buf []byte, reportFile func()) error {
	for i := range it.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		f := &it.Files[i]
		r, err := fsys.Open(f.Path)
		if err != nil {
			return err
		}
		st, err := r.Stat()
		if err != nil {
			_ = r.Close()
			return err
		}
		f.Size = st.Size()
		f.ModTime = st.ModTime()
		fp, err := fingerprintReader(r, f.Size, buf)
		if err != nil {
			_ = r.Close()
			return err
		}
		f.Fingerprint = fp
		if f.Role == RoleVideo && hasMP4Duration(f.Name) {
			it.Duration = readMP4Duration(r, f.Size)
		}
		if err := r.Close(); err != nil {
			return err
		}
		if it.Kind == KindPhoto && !f.Role.IsSidecar() && it.Taken.IsZero() {
			if in, err := meta.Read(f.Path); err == nil && !in.Taken.IsZero() {
				it.Taken = in.Taken
			}
		}
		reportFile()
	}
	if it.Taken.IsZero() && len(it.Files) > 0 {
		it.Taken = it.Files[0].ModTime.In(time.Local)
	}
	it.Day = DayOf(it.Taken)
	return nil
}

// thumbLookup caches case-folded listings of M4ROOT/THMBNL directories during
// a single Scan so checking thumbnails for many clips reads THMBNL once.
type thumbLookup struct {
	fs    fileSystem
	cache map[string]map[string]string // m4root dir -> lower filename -> full path
}

func newThumbLookup(fsys fileSystem) *thumbLookup {
	return &thumbLookup{
		fs:    fsys,
		cache: make(map[string]map[string]string),
	}
}

func (t *thumbLookup) sonyThumb(clipDir, lowerStem string) string {
	var m4root string
	switch {
	case strings.EqualFold(filepath.Base(filepath.Dir(clipDir)), "M4ROOT"):
		m4root = filepath.Dir(clipDir)
	case strings.EqualFold(filepath.Base(clipDir), "M4ROOT"):
		m4root = clipDir
	default:
		return ""
	}
	files, ok := t.cache[m4root]
	if !ok {
		files = t.loadDir(m4root)
		t.cache[m4root] = files
	}
	return files[lowerStem+"t01.jpg"]
}

func (t *thumbLookup) loadDir(m4root string) map[string]string {
	entries, err := t.fs.ReadDir(m4root)
	if err != nil {
		return nil
	}
	var thmbnlDir string
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), "THMBNL") {
			thmbnlDir = filepath.Join(m4root, e.Name())
			break
		}
	}
	if thmbnlDir == "" {
		return nil
	}
	thumbs, err := t.fs.ReadDir(thmbnlDir)
	if err != nil {
		return nil
	}
	out := make(map[string]string, len(thumbs))
	for _, e := range thumbs {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		out[strings.ToLower(e.Name())] = filepath.Join(thmbnlDir, e.Name())
	}
	return out
}

func compareItems(a, b Item) int {
	if c := compareWallClock(a.Taken, b.Taken); c != 0 {
		return c
	}
	if c := compareNames(a.Name, b.Name); c != 0 {
		return c
	}
	if c := strings.Compare(a.RelDir, b.RelDir); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Kind, b.Kind); c != 0 {
		return c
	}
	return strings.Compare(a.Main().Path, b.Main().Path)
}

// compareWallClock orders timestamps by their own calendar date and clock time
// without converting across time zones, matching DayOf and keeping days in
// strictly non-decreasing order.
func compareWallClock(a, b time.Time) int {
	if c := DayOf(a).Compare(DayOf(b)); c != 0 {
		return c
	}
	ah, am, as := a.Clock()
	bh, bm, bs := b.Clock()
	if c := cmp.Compare(ah, bh); c != 0 {
		return c
	}
	if c := cmp.Compare(am, bm); c != 0 {
		return c
	}
	if c := cmp.Compare(as, bs); c != 0 {
		return c
	}
	return cmp.Compare(a.Nanosecond(), b.Nanosecond())
}

func compareNames(a, b string) int {
	if folder.Less(a, b) {
		return -1
	}
	if folder.Less(b, a) {
		return 1
	}
	return strings.Compare(a, b)
}
