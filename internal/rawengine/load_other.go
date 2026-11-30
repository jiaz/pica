//go:build !darwin && !linux && !windows

package rawengine

func openSharedLib(string) (uintptr, error) { return 0, ErrUnavailable }
func libFileName() string                   { return "" }
func bundledLibPath(string) string          { return "" }
func defaultDataDirs() []string             { return nil }
func defaultCacheDir() string               { return "" }
