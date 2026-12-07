//go:build windows

package importer

import (
	"errors"
	"math"

	"golang.org/x/sys/windows"
)

// FreeBytes returns the free bytes available to the current user at path.
// It fails when path does not exist (for example, an unmounted share).
func FreeBytes(path string) (int64, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var avail uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, nil, nil); err != nil {
		return 0, err
	}
	if avail > math.MaxInt64 {
		return math.MaxInt64, nil
	}
	return int64(avail), nil
}

func isNoSpace(err error) bool {
	return errors.Is(err, ErrNoSpace) ||
		errors.Is(err, windows.ERROR_DISK_FULL) ||
		errors.Is(err, windows.ERROR_HANDLE_DISK_FULL)
}
