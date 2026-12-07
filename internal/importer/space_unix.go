//go:build unix

package importer

import (
	"errors"
	"math"

	"golang.org/x/sys/unix"
)

// FreeBytes returns the free bytes available to the current user at path.
// It fails when path does not exist (for example, an unmounted share).
func FreeBytes(path string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	if st.Bsize <= 0 {
		return 0, nil
	}
	bsize := uint64(st.Bsize)
	avail := uint64(st.Bavail)
	if avail > uint64(math.MaxInt64)/bsize {
		return math.MaxInt64, nil
	}
	return int64(avail * bsize), nil
}

func isNoSpace(err error) bool {
	return errors.Is(err, ErrNoSpace) || errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT)
}
