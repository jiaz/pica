//go:build !darwin

package cardwatch

import "errors"

// Watch reports no volumes on this platform: it calls report once with
// none.
func Watch(report func([]Volume)) (stop func(), err error) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		report(nil)
	}()
	return func() { <-done }, nil
}

// List returns no volumes on this platform.
func List() ([]Volume, error) { return nil, nil }

// Eject is not available on this platform.
func Eject(path string) error { return errors.ErrUnsupported }
