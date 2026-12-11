// Package cardwatch reports the volumes mounted under /Volumes, now and
// again after every mount and unmount, and says which of them are camera
// cards.
//
// On macOS a goroutine blocks in kevent on EVFILT_FS for the kernel's
// mount and unmount events and lists the volumes with getfsstat: no timer
// and no polling, so an idle app stays idle. Other platforms report no
// volumes.
package cardwatch

import (
	"errors"
	"path/filepath"
	"strings"
)

// Volume is a volume mounted under /Volumes.
type Volume struct {
	Path     string // its mount point, /Volumes/UNTITLED
	Name     string // the mount point's last element, as Finder names it
	FSType   string // the file system: "exfat", "msdos", "apfs", "smbfs", …
	Local    bool   // on a disk of this Mac rather than a network share
	ReadOnly bool
	Hidden   bool   // hidden from Finder: mounted nobrowse, as hdiutil attach -nobrowse does
	Total    uint64 // its size in bytes
	Free     uint64 // the bytes free for this user
	Card     bool   // a camera card: see IsCard and HiddenCards
}

// ErrBusy says a volume wasn't ejected because something uses it.
var ErrBusy = errors.New("cardwatch: volume in use")

// ErrGone says there was no volume to eject at the path.
var ErrGone = errors.New("cardwatch: no volume")

// IsCard reports whether a volume with this file system, mounted from a
// local disk, is a camera card: an exFAT or FAT one with a DCIM folder at
// its root.
func IsCard(fsType string, local, hasDCIM bool) bool {
	return local && hasDCIM && cardFS(fsType)
}

// HiddenCards lets a volume hidden from Finder be a camera card. Pica
// leaves it off: a camera's card mounts where Finder shows it, while the
// fake cards tests attach are hidden, and a test running anywhere on the
// Mac (a CI job, another checkout) would otherwise show its card in the
// Pica that is open. Tests that need their fake cards seen turn it on
// before they start.
var HiddenCards bool

// cardFS reports whether a camera formats cards with this file system.
func cardFS(fsType string) bool {
	switch strings.ToLower(fsType) {
	case "exfat", "msdos":
		return true
	}
	return false
}

// On reports whether path is the volume's mount point or inside it.
func (v Volume) On(path string) bool {
	if v.Path == "" || path == "" {
		return false
	}
	p := filepath.Clean(path)
	return p == v.Path || strings.HasPrefix(p, v.Path+string(filepath.Separator))
}
