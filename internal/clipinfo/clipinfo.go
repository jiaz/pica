// Package clipinfo reads what a clip's file says about it: its length, the
// size of its picture as it plays, and when it was recorded, for the info
// panel. On macOS it asks AVFoundation, which reads every kind of clip the
// stage plays; elsewhere it reads nothing.
package clipinfo

import (
	"errors"
	"math"
	"time"
)

// Info is what a clip's file says about it. A field the file doesn't give
// is zero.
type Info struct {
	// Length is how long the clip plays.
	Length time.Duration
	// Width and Height are its picture's size as it plays, turned upright
	// as its track says; zero for a clip with only sound.
	Width, Height int
	// Recorded is when it was recorded, in the time zone the clip gives:
	// QuickTime's creation date (com.apple.quicktime.creationdate), which
	// iPhones and many cameras write with their zone. Zero when the clip
	// gives none with a zone: a date without one could be off by hours.
	Recorded time.Time
}

// ErrUnreadable is a file the platform can't read as a clip.
var ErrUnreadable = errors.New("clipinfo: not a clip the platform reads")

// Read reads the clip at path. It blocks while the platform opens the
// file, so it runs off the main thread.
func Read(path string) (Info, error) { return read(path) }

// creationDateLayouts are the ways QuickTime's creation date is written
// with a zone: "2026-12-05T10:31:22-0800" as an iPhone writes it, and
// RFC 3339.
var creationDateLayouts = []string{
	"2006-01-02T15:04:05-0700",
	"2006-01-02T15:04:05Z0700",
	time.RFC3339,
	time.RFC3339Nano,
}

// parseCreationDate reads a QuickTime creation date that has its zone.
func parseCreationDate(s string) (time.Time, bool) {
	for _, layout := range creationDateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// upright is a track's natural size w by h as it plays after its
// preferred transform's a, b, c and d: a quarter turn swaps the sides.
func upright(w, h, a, b, c, d float64) (int, int) {
	x := math.Abs(a*w + c*h)
	y := math.Abs(b*w + d*h)
	return int(math.Round(x)), int(math.Round(y))
}
