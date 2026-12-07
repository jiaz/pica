//go:build !darwin

package importer

import "os"

func openNoCache(path string) (*os.File, error) {
	return os.Open(path)
}
