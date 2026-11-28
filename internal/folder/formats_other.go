//go:build !darwin

package folder

// Elsewhere NSGo decodes the common formats in Go.
var extensions = set(common)
