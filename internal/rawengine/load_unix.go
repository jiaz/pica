//go:build darwin || linux

package rawengine

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/ebitengine/purego"
)

func openSharedLib(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
}

func libFileName() string {
	if runtime.GOOS == "darwin" {
		return "libpica_raw.dylib"
	}
	return "libpica_raw.so"
}

func bundledLibPath(exe string) string {
	dir := filepath.Dir(exe)
	if runtime.GOOS == "darwin" {
		return filepath.Join(dir, "..", "Frameworks", libFileName())
	}
	return filepath.Join(dir, libFileName())
}

func defaultDataDirs() []string {
	var dirs []string
	if runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			dirs = append(dirs,
				filepath.Join(home, "Library", "Application Support", "Pica"),
				filepath.Join(home, "Library", "Application Support", "RAWmakase"),
			)
		}
		return dirs
	}
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		dirs = append(dirs, filepath.Join(xdg, "pica"), filepath.Join(xdg, "rawmakase"))
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".local", "share", "pica"),
			filepath.Join(home, ".local", "share", "rawmakase"),
		)
	}
	return dirs
}

func defaultCacheDir() string {
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "pica", "raw")
	}
	return ""
}
