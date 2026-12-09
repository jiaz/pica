//go:build !darwin

package folder

// Elsewhere NSGo decodes the common formats in Go.
var extensions = set(common)

// listsClips: elsewhere a folder lists no clips, which Pica plays only on
// macOS.
const listsClips = false
