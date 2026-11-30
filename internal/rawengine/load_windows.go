//go:build windows

package rawengine

import (
	"os"
	"path/filepath"
	"syscall"
)

func openSharedLib(path string) (uintptr, error) {
	h, err := syscall.LoadLibrary(path)
	if err != nil {
		return 0, err
	}
	return uintptr(h), nil
}

func libFileName() string {
	return "pica_raw.dll"
}

func bundledLibPath(exe string) string {
	return filepath.Join(filepath.Dir(exe), libFileName())
}

func defaultDataDirs() []string {
	var dirs []string
	if appData := os.Getenv("APPDATA"); appData != "" {
		dirs = append(dirs,
			filepath.Join(appData, "Pica"),
			filepath.Join(appData, "RAWmakase"),
		)
	}
	return dirs
}

func defaultCacheDir() string {
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "Pica", "raw")
	}
	return ""
}
