package importer

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	partPrefix   = ".pica-import-"
	partSuffix   = ".part"
	stalePartAge = time.Hour
	copyBufSize  = 2 << 20
)

// RunOptions configures Run.
type RunOptions struct {
	// Verify reopens each written copy (with F_NOCACHE on darwin), hashes it,
	// and compares against the source SHA-256. A single mismatch retries once;
	// a second mismatch fails that file.
	Verify bool
	// History receives each file's fingerprint immediately after it is renamed
	// into place. Optional.
	History *History
	// SourceRoot, when set, is checked on read errors to detect a pulled card
	// and stop the run with ErrSourceGone.
	SourceRoot string
	// DestRoots, when set, are checked on destination errors to detect a
	// dropped volume or share and stop the run with ErrDestGone.
	DestRoots []string
	// Now overrides the clock used for stale .part cleanup. Defaults to time.Now.
	Now func() time.Time

	fs fileSystem // optional test seam
}

// DefaultRunOptions returns RunOptions with verification enabled.
func DefaultRunOptions() RunOptions {
	return RunOptions{Verify: true}
}

// RunEvent identifies a progress notification emitted by Run.
type RunEvent uint8

const (
	EventFileStarted RunEvent = iota
	EventFileProgress
	EventFileFinished
	EventFileFailed
)

// RunProgress describes live progress during Run.
type RunProgress struct {
	Event       RunEvent
	File        PlannedFile
	Source      string
	Target      string // final target path (may gain a -N suffix if the planned name was taken)
	Err         error  // non-nil for EventFileFailed
	FilesDone   int
	FilesFailed int
	FilesTotal  int
	BytesDone   int64
	BytesTotal  int64
}

// CopiedFile records one file that completed copying (and verification when enabled).
type CopiedFile struct {
	File     PlannedFile
	Source   string
	Target   string
	Verified bool
	Retried  bool
}

// FailedFile records one file that could not be imported.
type FailedFile struct {
	File PlannedFile
	Err  error
}

// RunResult summarizes a completed or stopped Run.
type RunResult struct {
	Copied     []CopiedFile
	Failed     []FailedFile
	BytesDone  int64
	HistoryErr error // first non-fatal error appending to History after a copy landed
}

// Run copies files one at a time into their planned targets: new files, and
// files imported before that are missing from their targets now. Files
// already at their targets are skipped and left out of progress totals. Per-file errors are recorded in RunResult.Failed and the
// run continues. Run stops early and returns a non-nil error when ctx is
// cancelled, when a destination runs out of space (ErrNoSpace), or when
// SourceRoot (ErrSourceGone) or a matching entry of DestRoots (ErrDestGone)
// disappears. No .part file survives any ending.
func Run(ctx context.Context, files []PlannedFile, opts RunOptions, progress func(RunProgress)) (RunResult, error) {
	var res RunResult
	if err := ctx.Err(); err != nil {
		return res, err
	}
	toCopy := make([]PlannedFile, 0, len(files))
	for _, pf := range files {
		if pf.Status != StatusAlreadyThere {
			toCopy = append(toCopy, pf)
		}
	}
	if len(toCopy) == 0 {
		return res, nil
	}
	files = toCopy

	fsys := defaultFS(opts.fs)
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	if opts.SourceRoot != "" {
		if _, err := fsys.Stat(opts.SourceRoot); err != nil {
			return res, fmt.Errorf("%w: %v", ErrSourceGone, err)
		}
	}

	bytesTotal := RequiredBytes(files)
	cleanedDirs := make(map[string]bool)
	itemSuffix := make(map[int]int)
	buf := make([]byte, copyBufSize)

	emit := func(ev RunEvent, pf PlannedFile, target string, fileBytes int64, err error) {
		if progress == nil {
			return
		}
		progress(RunProgress{
			Event:       ev,
			File:        pf,
			Source:      pf.File.Path,
			Target:      target,
			Err:         err,
			FilesDone:   len(res.Copied),
			FilesFailed: len(res.Failed),
			FilesTotal:  len(files),
			BytesDone:   res.BytesDone + fileBytes,
			BytesTotal:  bytesTotal,
		})
	}

	for _, pf := range files {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		emit(EventFileStarted, pf, pf.Target, 0, nil)

		dir := filepath.Dir(pf.Target)
		if !cleanedDirs[dir] {
			if root := matchDestRoot(pf.Target, opts.DestRoots); root != "" {
				if _, err := fsys.Stat(root); err != nil {
					fatal := fmt.Errorf("%w: %v", ErrDestGone, err)
					res.Failed = append(res.Failed, FailedFile{File: pf, Err: fatal})
					emit(EventFileFailed, pf, pf.Target, 0, fatal)
					return res, fatal
				}
			}
			if err := fsys.MkdirAll(dir, 0o755); err != nil {
				if fatal := classifyDestError(ctx, fsys, pf.Target, opts.DestRoots, err); fatal != nil {
					if !isContextErr(fatal) {
						res.Failed = append(res.Failed, FailedFile{File: pf, Err: fatal})
						emit(EventFileFailed, pf, pf.Target, 0, fatal)
					}
					return res, fatal
				}
				res.Failed = append(res.Failed, FailedFile{File: pf, Err: err})
				emit(EventFileFailed, pf, pf.Target, 0, err)
				continue
			}
			cleanStaleParts(fsys, dir, now())
			cleanedDirs[dir] = true
		}

		finalTarget, retried, copiedBytes, srcErr, dstErr := copyAndVerify(
			ctx, fsys, pf, opts.Verify, itemSuffix, buf,
			func(written int64) {
				emit(EventFileProgress, pf, pf.Target, written, nil)
			},
		)
		if srcErr != nil {
			if fatal := classifySourceError(ctx, fsys, opts.SourceRoot, srcErr); fatal != nil {
				if !isContextErr(fatal) {
					res.Failed = append(res.Failed, FailedFile{File: pf, Err: fatal})
					emit(EventFileFailed, pf, pf.Target, 0, fatal)
				}
				return res, fatal
			}
			res.Failed = append(res.Failed, FailedFile{File: pf, Err: srcErr})
			emit(EventFileFailed, pf, pf.Target, 0, srcErr)
			continue
		}
		if dstErr != nil {
			if fatal := classifyDestError(ctx, fsys, pf.Target, opts.DestRoots, dstErr); fatal != nil {
				if !isContextErr(fatal) {
					res.Failed = append(res.Failed, FailedFile{File: pf, Err: fatal})
					emit(EventFileFailed, pf, pf.Target, 0, fatal)
				}
				return res, fatal
			}
			res.Failed = append(res.Failed, FailedFile{File: pf, Err: dstErr})
			emit(EventFileFailed, pf, pf.Target, 0, dstErr)
			continue
		}

		if opts.History != nil && !pf.File.Fingerprint.IsZero() {
			if err := opts.History.Add(pf.File.Fingerprint); err != nil {
				if isNoSpace(err) {
					res.Copied = append(res.Copied, CopiedFile{
						File:     pf,
						Source:   pf.File.Path,
						Target:   finalTarget,
						Verified: opts.Verify,
						Retried:  retried,
					})
					res.BytesDone += copiedBytes
					emit(EventFileFinished, pf, finalTarget, 0, nil)
					return res, fmt.Errorf("%w: %v", ErrNoSpace, err)
				}
				if res.HistoryErr == nil {
					res.HistoryErr = err
				}
			}
		}

		res.Copied = append(res.Copied, CopiedFile{
			File:     pf,
			Source:   pf.File.Path,
			Target:   finalTarget,
			Verified: opts.Verify,
			Retried:  retried,
		})
		res.BytesDone += copiedBytes
		emit(EventFileFinished, pf, finalTarget, 0, nil)
	}

	return res, nil
}

func cleanStaleParts(fsys fileSystem, dir string, now time.Time) {
	entries, err := fsys.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, partPrefix) || !strings.HasSuffix(name, partSuffix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) > stalePartAge {
			_ = fsys.Remove(filepath.Join(dir, name))
		}
	}
}

func copyAndVerify(
	ctx context.Context,
	fsys fileSystem,
	pf PlannedFile,
	verify bool,
	itemSuffix map[int]int,
	buf []byte,
	onWrite func(int64),
) (finalTarget string, retried bool, written int64, srcErr, dstErr error) {
	dir := filepath.Dir(pf.Target)
	partPath := filepath.Join(dir, partPrefix+filepath.Base(pf.Target)+partSuffix)

	maxAttempts := 1
	if verify {
		maxAttempts = 2
	}

	for attempt := range maxAttempts {
		if err := ctx.Err(); err != nil {
			return "", attempt > 0, 0, err, nil
		}
		sum, n, sErr, dErr := copyAttempt(ctx, fsys, pf, partPath, buf, onWrite)
		if sErr != nil || dErr != nil {
			_ = fsys.Remove(partPath)
			return "", attempt > 0, 0, sErr, dErr
		}
		if verify {
			ok, vErr := verifyPart(ctx, fsys, partPath, sum, n, buf)
			if vErr != nil {
				_ = fsys.Remove(partPath)
				return "", attempt > 0, 0, nil, vErr
			}
			if !ok {
				_ = fsys.Remove(partPath)
				if attempt+1 < maxAttempts {
					onWrite(0)
					continue
				}
				return "", attempt > 0, 0, nil, ErrVerifyMismatch
			}
		}

		target, rErr := resolveFreeTarget(fsys, pf, itemSuffix)
		if rErr != nil {
			_ = fsys.Remove(partPath)
			return "", attempt > 0, 0, nil, rErr
		}
		if err := fsys.Rename(partPath, target); err != nil {
			_ = fsys.Remove(partPath)
			return "", attempt > 0, 0, nil, err
		}
		return target, attempt > 0, n, nil, nil
	}
	_ = fsys.Remove(partPath)
	return "", true, 0, nil, ErrVerifyMismatch
}

func copyAttempt(
	ctx context.Context,
	fsys fileSystem,
	pf PlannedFile,
	partPath string,
	buf []byte,
	onWrite func(int64),
) (sum [32]byte, written int64, srcErr, dstErr error) {
	src, err := fsys.Open(pf.File.Path)
	if err != nil {
		return sum, 0, err, nil
	}
	defer src.Close()

	modTime := pf.File.ModTime
	if modTime.IsZero() {
		if st, serr := src.Stat(); serr == nil {
			modTime = st.ModTime()
		}
	}

	dst, err := fsys.Create(partPath)
	if err != nil {
		return sum, 0, nil, err
	}
	closed := false
	defer func() {
		if !closed {
			_ = dst.Close()
		}
	}()

	h := sha256.New()
	for {
		if err := ctx.Err(); err != nil {
			return sum, written, err, nil
		}
		nr, rerr := src.Read(buf)
		if nr > 0 {
			chunk := buf[:nr]
			h.Write(chunk)
			nw, werr := dst.Write(chunk)
			written += int64(nw)
			if werr != nil {
				return sum, written, nil, werr
			}
			if nw != nr {
				return sum, written, nil, io.ErrShortWrite
			}
			onWrite(written)
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return sum, written, rerr, nil
		}
	}

	if err := ctx.Err(); err != nil {
		return sum, written, err, nil
	}
	if err := dst.Sync(); err != nil {
		return sum, written, nil, err
	}
	closed = true
	if err := dst.Close(); err != nil {
		return sum, written, nil, err
	}
	if !modTime.IsZero() {
		if err := fsys.Chtimes(partPath, modTime, modTime); err != nil {
			return sum, written, nil, err
		}
	}
	return [32]byte(h.Sum(nil)), written, nil, nil
}

func verifyPart(ctx context.Context, fsys fileSystem, partPath string, want [32]byte, wantSize int64, buf []byte) (bool, error) {
	f, err := fsys.OpenNoCache(partPath)
	if err != nil {
		return false, err
	}
	defer f.Close()

	h := sha256.New()
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		nr, rerr := f.Read(buf)
		if nr > 0 {
			h.Write(buf[:nr])
			total += int64(nr)
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return false, rerr
		}
	}
	if total != wantSize {
		return false, nil
	}
	return [32]byte(h.Sum(nil)) == want, nil
}

func resolveFreeTarget(fsys fileSystem, pf PlannedFile, itemSuffix map[int]int) (string, error) {
	dir := filepath.Dir(pf.Target)
	baseName := pf.File.Name
	if baseName == "" {
		baseName = filepath.Base(pf.Target)
	}

	cand := pf.Target
	if s := itemSuffix[pf.ItemIndex]; s >= 2 {
		cand = filepath.Join(dir, withSuffix(baseName, s))
	}

	_, err := fsys.Stat(cand)
	if errors.Is(err, os.ErrNotExist) {
		return cand, nil
	}
	if err != nil {
		return "", err
	}

	suffix := max(2, itemSuffix[pf.ItemIndex]+1)
	if cur := parseSuffix(baseName, filepath.Base(cand)); cur >= suffix {
		suffix = cur + 1
	}
	for {
		next := filepath.Join(dir, withSuffix(baseName, suffix))
		_, err := fsys.Stat(next)
		if errors.Is(err, os.ErrNotExist) {
			itemSuffix[pf.ItemIndex] = suffix
			return next, nil
		}
		if err != nil {
			return "", err
		}
		suffix++
	}
}

func parseSuffix(origName, targetName string) int {
	ext := filepath.Ext(origName)
	stem := strings.TrimSuffix(origName, ext)
	tExt := filepath.Ext(targetName)
	if !strings.EqualFold(ext, tExt) {
		return 0
	}
	tStem := strings.TrimSuffix(targetName, tExt)
	if !strings.HasPrefix(tStem, stem+"-") {
		return 0
	}
	n, err := strconv.Atoi(tStem[len(stem)+1:])
	if err != nil || n < 2 {
		return 0
	}
	return n
}

func classifySourceError(ctx context.Context, fsys fileSystem, sourceRoot string, err error) error {
	if cerr := ctx.Err(); cerr != nil {
		return cerr
	}
	if isContextErr(err) {
		return err
	}
	if errors.Is(err, ErrSourceGone) {
		return err
	}
	if sourceRoot != "" {
		if _, serr := fsys.Stat(sourceRoot); serr != nil {
			return fmt.Errorf("%w: %v", ErrSourceGone, serr)
		}
	}
	return nil
}

func classifyDestError(ctx context.Context, fsys fileSystem, target string, destRoots []string, err error) error {
	if cerr := ctx.Err(); cerr != nil {
		return cerr
	}
	if isContextErr(err) {
		return err
	}
	if isNoSpace(err) {
		return fmt.Errorf("%w: %v", ErrNoSpace, err)
	}
	if errors.Is(err, ErrDestGone) {
		return err
	}
	if root := matchDestRoot(target, destRoots); root != "" {
		if _, serr := fsys.Stat(root); serr != nil {
			return fmt.Errorf("%w: %v", ErrDestGone, serr)
		}
	}
	return nil
}

func matchDestRoot(target string, roots []string) string {
	cleanTarget := filepath.Clean(target)
	var best string
	for _, r := range roots {
		if r == "" {
			continue
		}
		cr := filepath.Clean(r)
		if cleanTarget == cr || strings.HasPrefix(cleanTarget, cr+string(filepath.Separator)) {
			if len(cr) > len(best) {
				best = cr
			}
		}
	}
	return best
}

func isContextErr(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
