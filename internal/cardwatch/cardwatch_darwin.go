//go:build darwin

package cardwatch

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

// The volfs events EVFILT_FS reports, from <sys/mount.h>; x/sys/unix has
// the filter but not these.
const (
	vqMount   = 0x0008
	vqUnmount = 0x0010
)

// volumesDir is where macOS mounts volumes other than the startup disk.
const volumesDir = "/Volumes"

// wakeIdent is the EVFILT_USER event a watcher's stop triggers to end its
// goroutine's wait.
const wakeIdent = 1

// Watch calls report with the volumes mounted under /Volumes: once at
// once, then after every mount or unmount that changes them. It calls
// report on a goroutine of its own, one call at a time, until stop, which
// returns once report will not be called again.
func Watch(report func([]Volume)) (stop func(), err error) {
	kq, err := unix.Kqueue()
	if err != nil {
		return nil, fmt.Errorf("cardwatch: kqueue: %w", err)
	}
	changes := []unix.Kevent_t{
		{Ident: 0, Filter: unix.EVFILT_FS, Flags: unix.EV_ADD | unix.EV_CLEAR, Fflags: vqMount | vqUnmount},
		{Ident: wakeIdent, Filter: unix.EVFILT_USER, Flags: unix.EV_ADD | unix.EV_CLEAR},
	}
	if _, err := unix.Kevent(kq, changes, nil, nil); err != nil {
		unix.Close(kq)
		return nil, fmt.Errorf("cardwatch: kevent: %w", err)
	}
	done := make(chan struct{})
	go watch(kq, report, done)
	var once sync.Once
	return func() {
		once.Do(func() {
			wake := []unix.Kevent_t{{Ident: wakeIdent, Filter: unix.EVFILT_USER, Fflags: unix.NOTE_TRIGGER}}
			_, _ = unix.Kevent(kq, wake, nil, nil)
			<-done
			unix.Close(kq)
		})
	}, nil
}

// watch reports the volumes, then waits for mount events until woken.
func watch(kq int, report func([]Volume), done chan<- struct{}) {
	defer close(done)
	var last []Volume
	publish := func(first bool) {
		vols, err := List()
		if err != nil || (!first && slices.Equal(vols, last)) {
			return
		}
		last = vols
		report(vols)
	}
	publish(true)
	events := make([]unix.Kevent_t, 4)
	for {
		n, err := unix.Kevent(kq, nil, events, nil)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return
		}
		mounts := false
		for _, e := range events[:n] {
			if e.Filter == unix.EVFILT_USER {
				return
			}
			mounts = true
		}
		if mounts {
			publish(false)
		}
	}
}

// List returns the volumes mounted under /Volumes now, by mount point. It
// asks only local volumes for fresh sizes and takes what the kernel last
// knew of network shares (MNT_NOWAIT), so a share that stopped answering
// doesn't hold it up, and it looks for a DCIM folder only on local exFAT
// and FAT volumes, and only on those Finder shows unless HiddenCards.
func List() ([]Volume, error) { return list(HiddenCards) }

func list(hiddenCards bool) ([]Volume, error) {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, fmt.Errorf("cardwatch: getfsstat: %w", err)
	}
	buf := make([]unix.Statfs_t, n+8)
	n, err = unix.Getfsstat(buf, unix.MNT_NOWAIT)
	if err != nil {
		return nil, fmt.Errorf("cardwatch: getfsstat: %w", err)
	}
	var vols []Volume
	for _, s := range buf[:n] {
		on := cstr(s.Mntonname[:])
		if filepath.Dir(on) != volumesDir {
			continue
		}
		v := Volume{
			Path:     on,
			Name:     filepath.Base(on),
			FSType:   cstr(s.Fstypename[:]),
			Local:    s.Flags&unix.MNT_LOCAL != 0,
			ReadOnly: s.Flags&unix.MNT_RDONLY != 0,
			Hidden:   s.Flags&unix.MNT_DONTBROWSE != 0,
			Total:    s.Blocks * uint64(s.Bsize),
			Free:     s.Bavail * uint64(s.Bsize),
		}
		if v.Local {
			// The kernel's copy can still be empty right after a mount; a
			// local disk answers statfs at once.
			var fresh unix.Statfs_t
			if unix.Statfs(on, &fresh) == nil {
				v.Total = fresh.Blocks * uint64(fresh.Bsize)
				v.Free = fresh.Bavail * uint64(fresh.Bsize)
				v.ReadOnly = fresh.Flags&unix.MNT_RDONLY != 0
			}
			if cardFS(v.FSType) && (!v.Hidden || hiddenCards) {
				v.Card = isDir(filepath.Join(on, "DCIM"))
			}
		}
		vols = append(vols, v)
	}
	slices.SortFunc(vols, func(a, b Volume) int { return strings.Compare(a.Path, b.Path) })
	return vols, nil
}

// Eject unmounts the volume at path and ejects its disk, with
// /usr/sbin/diskutil, as Finder's Eject does. It wraps ErrBusy when an app
// still uses the volume, and ErrGone when nothing is mounted there.
func Eject(path string) error {
	out, err := exec.Command("/usr/sbin/diskutil", "eject", path).CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	switch {
	case busy(msg):
		return fmt.Errorf("%w: %s", ErrBusy, msg)
	case strings.Contains(msg, "find disk"):
		return fmt.Errorf("%w: %s", ErrGone, msg)
	case msg == "":
		return fmt.Errorf("cardwatch: eject %s: %w", path, err)
	}
	return fmt.Errorf("cardwatch: eject %s: %s", path, msg)
}

// busy reports whether diskutil said the unmount failed because something
// uses the volume: "Unmount of disk4 failed: at least one volume could not
// be unmounted", "Unmount was dissented by PID …".
func busy(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "dissent") ||
		strings.Contains(m, "could not be unmounted") ||
		strings.Contains(m, "resource busy") ||
		strings.Contains(m, "in use")
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// cstr is the string a C char array holds, up to its NUL.
func cstr(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}
