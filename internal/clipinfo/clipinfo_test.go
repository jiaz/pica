package clipinfo

import (
	"testing"
	"time"
)

func TestCreationDateNeedsItsZone(t *testing.T) {
	pst := time.FixedZone("", -8*3600)
	for s, want := range map[string]time.Time{
		"2026-12-05T10:31:22-0800":  time.Date(2026, 12, 5, 10, 31, 22, 0, pst),
		"2026-12-05T10:31:22-08:00": time.Date(2026, 12, 5, 10, 31, 22, 0, pst),
		"2026-12-05T18:31:22Z":      time.Date(2026, 12, 5, 18, 31, 22, 0, time.UTC),
	} {
		got, ok := parseCreationDate(s)
		if !ok || !got.Equal(want) {
			t.Errorf("parseCreationDate(%q) = %v, %v; want %v", s, got, ok, want)
		}
		if _, off := got.Zone(); ok && off != func() int { _, o := want.Zone(); return o }() {
			t.Errorf("parseCreationDate(%q) lost its zone: %v", s, got)
		}
	}
	for _, s := range []string{"", "2026-12-05 10:31:22", "2026-12-05T10:31:22", "yesterday"} {
		if got, ok := parseCreationDate(s); ok {
			t.Errorf("parseCreationDate(%q) = %v, want none: a date without its zone", s, got)
		}
	}
}

func TestUprightTurnsAQuarterTurnOnItsSide(t *testing.T) {
	for _, c := range []struct {
		name       string
		a, b, c, d float64
		w, h       int
	}{
		{"as recorded", 1, 0, 0, 1, 1920, 1080},
		{"a quarter turn", 0, 1, -1, 0, 1080, 1920},
		{"a half turn", -1, 0, 0, -1, 1920, 1080},
		{"three quarters", 0, -1, 1, 0, 1080, 1920},
	} {
		if w, h := upright(1920, 1080, c.a, c.b, c.c, c.d); w != c.w || h != c.h {
			t.Errorf("%s: %d × %d, want %d × %d", c.name, w, h, c.w, c.h)
		}
	}
}
