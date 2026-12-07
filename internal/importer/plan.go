package importer

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const planWorkers = 8

// PlannedFile pairs a scanned source File with its destination path and status.
type PlannedFile struct {
	ItemIndex int
	File      File
	Kind      ItemKind
	Day       Day
	Target    string
	Status    Status
	Renamed   bool // true when a -2, -3, ... suffix was added to avoid a collision
}

// PlannedItem pairs a scanned Item with the PlannedFile for each of its files.
type PlannedItem struct {
	Item  Item
	Files []PlannedFile
}

// Main returns the planned primary file of the item, or a zero PlannedFile if
// Files is empty.
func (p PlannedItem) Main() PlannedFile {
	if len(p.Files) == 0 {
		return PlannedFile{}
	}
	return p.Files[0]
}

// Fingerprint returns the fingerprint of the item's main file.
func (p PlannedItem) Fingerprint() Fingerprint {
	return p.Item.Fingerprint()
}

// HasNew reports whether any file in the item has StatusNew.
func (p PlannedItem) HasNew() bool {
	for _, f := range p.Files {
		if f.Status == StatusNew {
			return true
		}
	}
	return false
}

// CanCopy reports whether any of the item's main (non-sidecar) files is not
// already at its target: new, or imported before and missing from its target
// now. Only such an item can be ticked; sidecars travel with a main file.
func (p PlannedItem) CanCopy() bool {
	for _, f := range p.Files {
		if !f.File.Role.IsSidecar() && f.Status != StatusAlreadyThere {
			return true
		}
	}
	return false
}

// Status summarizes the item's status: StatusNew if any file is new, else
// StatusAlreadyImported if any file is in history, else StatusAlreadyThere.
func (p PlannedItem) Status() Status {
	hasImported := false
	for _, f := range p.Files {
		switch f.Status {
		case StatusNew:
			return StatusNew
		case StatusAlreadyImported:
			hasImported = true
		}
	}
	if hasImported {
		return StatusAlreadyImported
	}
	return StatusAlreadyThere
}

// Plan computes destination paths and statuses for every file of items under
// dest, layout, and history. Destination directory listings and same-size
// fingerprint checks run with bounded concurrency so planning stays gentle on
// network shares and cheap to repeat when destination or layout changes.
// A file whose content already sits at its target is StatusAlreadyThere, and
// one in history that is missing from its target is StatusAlreadyImported:
// it can be copied again, so it gets a free target like a new file. A file in
// history counts as there when its target folder holds its name, or its name
// with a -N suffix an earlier import gave it, at its size; its target is never
// opened. Items whose kind has no destination root (dest.For returns "") are
// judged by history alone: no folder is read for them, and their files get no
// Target.
func Plan(ctx context.Context, items []Item, dest Destinations, layout Layout, history *History) ([]PlannedItem, error) {
	return planWithFS(ctx, items, dest, layout, history, osFS{})
}

type existingEntry struct {
	path string
	size int64
}

func planWithFS(ctx context.Context, items []Item, dest Destinations, layout Layout, history *History, fsys fileSystem) ([]PlannedItem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	fsys = defaultFS(fsys)

	itemDirs := make([]string, len(items))
	dirSet := make(map[string]struct{})
	var uniqueDirs []string
	for i, it := range items {
		root := dest.For(it.Kind)
		if root == "" {
			continue
		}
		dir := filepath.Join(root, layout.Subdir(it.Day))
		itemDirs[i] = dir
		if _, ok := dirSet[dir]; !ok {
			dirSet[dir] = struct{}{}
			uniqueDirs = append(uniqueDirs, dir)
		}
	}

	// Read each unique target directory once, with bounded concurrency.
	dirIndex, err := readTargetDirs(ctx, fsys, uniqueDirs)
	if err != nil {
		return nil, err
	}

	// Collect unique existing target files whose size matches a non-history
	// source file. Targets with a different size are never opened.
	fpTargets := make(map[string]int64)
	var fpPaths []string
	for i, it := range items {
		entries := dirIndex[itemDirs[i]]
		if len(entries) == 0 {
			continue
		}
		for _, f := range it.Files {
			if history.Has(f.Fingerprint) {
				continue
			}
			ex, ok := entries[strings.ToLower(f.Name)]
			if !ok || ex.size != f.Size {
				continue
			}
			if _, queued := fpTargets[ex.path]; !queued {
				fpTargets[ex.path] = ex.size
				fpPaths = append(fpPaths, ex.path)
			}
		}
	}

	targetFPs, err := fingerprintTargets(ctx, fsys, fpPaths, fpTargets)
	if err != nil {
		return nil, err
	}

	reserved := make(map[string]bool)
	reserveKey := func(dir, name string) string {
		return dir + "\x00" + strings.ToLower(name)
	}

	out := make([]PlannedItem, len(items))
	for i, it := range items {
		if dest.For(it.Kind) == "" {
			out[i] = historyOnly(i, it, history)
			continue
		}
		dir := itemDirs[i]
		entries := dirIndex[dir]
		pfiles := make([]PlannedFile, len(it.Files))
		collision := false

		for j, f := range it.Files {
			pf := PlannedFile{
				ItemIndex: i,
				File:      f,
				Kind:      it.Kind,
				Day:       it.Day,
				Target:    filepath.Join(dir, f.Name),
			}
			if history.Has(f.Fingerprint) {
				if there, ok := importedThere(entries, f); ok {
					pf.Status = StatusAlreadyThere
					pf.Target = there
					pf.Renamed = filepath.Base(there) != f.Name
					pfiles[j] = pf
					continue
				}
				pf.Status = StatusAlreadyImported
				key := reserveKey(dir, f.Name)
				if _, taken := entries[strings.ToLower(f.Name)]; taken || reserved[key] {
					collision = true
				}
				pfiles[j] = pf
				continue
			}
			key := reserveKey(dir, f.Name)
			if reserved[key] {
				pf.Status = StatusNew
				collision = true
				pfiles[j] = pf
				continue
			}
			if ex, ok := entries[strings.ToLower(f.Name)]; ok {
				if ex.size == f.Size {
					if tfp, ok := targetFPs[ex.path]; ok && tfp == f.Fingerprint {
						pf.Status = StatusAlreadyThere
						pfiles[j] = pf
						continue
					}
				}
				pf.Status = StatusNew
				collision = true
				pfiles[j] = pf
				continue
			}
			pf.Status = StatusNew
			pfiles[j] = pf
		}

		if collision {
			suffix := 2
			for {
				free := true
				for j := range pfiles {
					if pfiles[j].Status == StatusAlreadyThere {
						continue
					}
					cand := withSuffix(pfiles[j].File.Name, suffix)
					if reserved[reserveKey(dir, cand)] {
						free = false
						break
					}
					if _, exists := entries[strings.ToLower(cand)]; exists {
						free = false
						break
					}
				}
				if free {
					break
				}
				suffix++
			}
			for j := range pfiles {
				if pfiles[j].Status == StatusAlreadyThere {
					continue
				}
				cand := withSuffix(pfiles[j].File.Name, suffix)
				pfiles[j].Target = filepath.Join(dir, cand)
				pfiles[j].Renamed = true
			}
		}

		for _, pf := range pfiles {
			reserved[reserveKey(dir, filepath.Base(pf.Target))] = true
		}
		out[i] = PlannedItem{Item: it, Files: pfiles}
	}
	return out, nil
}

// importedThere looks in a target folder's entries for a file in history: its
// name, then its name with each -N suffix while one exists, at its size.
func importedThere(entries map[string]existingEntry, f File) (string, bool) {
	name := f.Name
	for suffix := 1; ; suffix++ {
		if suffix > 1 {
			name = withSuffix(f.Name, suffix)
		}
		ex, ok := entries[strings.ToLower(name)]
		if !ok {
			if suffix > 1 {
				return "", false
			}
			continue
		}
		if ex.size == f.Size {
			return ex.path, true
		}
	}
}

// historyOnly plans the item at index i with no destination: a file is
// already imported when history holds it, and new otherwise.
func historyOnly(i int, it Item, history *History) PlannedItem {
	pfiles := make([]PlannedFile, len(it.Files))
	for j, f := range it.Files {
		pfiles[j] = PlannedFile{ItemIndex: i, File: f, Kind: it.Kind, Day: it.Day, Status: StatusNew}
		if history.Has(f.Fingerprint) {
			pfiles[j].Status = StatusAlreadyImported
		}
	}
	return PlannedItem{Item: it, Files: pfiles}
}

func readTargetDirs(ctx context.Context, fsys fileSystem, dirs []string) (map[string]map[string]existingEntry, error) {
	result := make(map[string]map[string]existingEntry, len(dirs))
	if len(dirs) == 0 {
		return result, nil
	}
	planCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu       sync.Mutex
		firstErr error
	)
	setErr := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
			cancel()
		}
		mu.Unlock()
	}

	jobs := make(chan string)
	workers := min(planWorkers, len(dirs))
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for dir := range jobs {
				if planCtx.Err() != nil {
					return
				}
				entries, err := fsys.ReadDir(dir)
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						continue
					}
					setErr(err)
					return
				}
				m := make(map[string]existingEntry, len(entries))
				for _, e := range entries {
					full := filepath.Join(dir, e.Name())
					size := int64(-1)
					if !e.IsDir() {
						if info, ierr := e.Info(); ierr == nil {
							size = info.Size()
						}
					}
					m[strings.ToLower(e.Name())] = existingEntry{path: full, size: size}
				}
				mu.Lock()
				result[dir] = m
				mu.Unlock()
			}
		})
	}
	for _, d := range dirs {
		select {
		case jobs <- d:
		case <-planCtx.Done():
			break
		}
		if planCtx.Err() != nil {
			break
		}
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return result, ctx.Err()
}

func fingerprintTargets(ctx context.Context, fsys fileSystem, paths []string, sizes map[string]int64) (map[string]Fingerprint, error) {
	out := make(map[string]Fingerprint, len(paths))
	if len(paths) == 0 {
		return out, nil
	}
	planCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu       sync.Mutex
		firstErr error
	)
	setErr := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
			cancel()
		}
		mu.Unlock()
	}

	jobs := make(chan string)
	workers := min(planWorkers, len(paths))
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			buf := make([]byte, 2*fingerprintSpan)
			for p := range jobs {
				if planCtx.Err() != nil {
					return
				}
				f, err := fsys.Open(p)
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						continue
					}
					setErr(err)
					return
				}
				fp, err := fingerprintReader(f, sizes[p], buf)
				_ = f.Close()
				if err != nil {
					// A shrunk file cannot match the source size; treat as mismatch.
					if errors.Is(err, os.ErrNotExist) || errors.Is(err, io.ErrUnexpectedEOF) {
						continue
					}
					setErr(err)
					return
				}
				mu.Lock()
				out[p] = fp
				mu.Unlock()
			}
		})
	}
	for _, p := range paths {
		select {
		case jobs <- p:
		case <-planCtx.Done():
			break
		}
		if planCtx.Err() != nil {
			break
		}
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return out, ctx.Err()
}

// RequiredBytes returns the total byte count needed to copy files.
func RequiredBytes(files []PlannedFile) int64 {
	var total int64
	for _, f := range files {
		total += f.File.Size
	}
	return total
}

// RequiredBytesFor returns the total byte count in files belonging to kind.
func RequiredBytesFor(files []PlannedFile, kind ItemKind) int64 {
	var total int64
	for _, f := range files {
		if f.Kind == kind {
			total += f.File.Size
		}
	}
	return total
}

func withSuffix(name string, suffix int) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	return stem + "-" + strconv.Itoa(suffix) + ext
}
