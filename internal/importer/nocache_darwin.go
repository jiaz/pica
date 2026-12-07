//go:build darwin

package importer

import (
	"os"

	"golang.org/x/sys/unix"
)

func openNoCache(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	raw, err := f.SyscallConn()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	var fcntlErr error
	if err := raw.Control(func(fd uintptr) {
		_, fcntlErr = unix.FcntlInt(fd, unix.F_NOCACHE, 1)
	}); err != nil {
		_ = f.Close()
		return nil, err
	}
	if fcntlErr != nil {
		_ = f.Close()
		return nil, fcntlErr
	}
	return f, nil
}
