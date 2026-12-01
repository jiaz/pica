package main

import (
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestFrameRoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Pica", "window.json")
	if _, ok := loadFrame(path); ok {
		t.Fatal("a frame loaded before one was saved")
	}
	want := core.WindowFrame{X: 40, Y: 60, Move: true, Width: 1300, Height: 900}
	if err := saveFrame(path, want); err != nil {
		t.Fatal(err)
	}
	if got, ok := loadFrame(path); !ok || got != want {
		t.Fatalf("loadFrame = %+v, %v; want %+v", got, ok, want)
	}
	// A frame too small to use is ignored.
	if err := saveFrame(path, core.WindowFrame{Width: 10, Height: 10}); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadFrame(path); ok {
		t.Fatal("a 10×10 frame loaded")
	}
}

func TestWindowConfigDirName(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "Pica"},
		{"   ", "Pica"},
		{"Pica", "Pica"},
		{"Pica Preview", "Pica Preview"},
	}
	for _, tc := range cases {
		if got := windowConfigDirName(tc.in); got != tc.want {
			t.Errorf("windowConfigDirName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
