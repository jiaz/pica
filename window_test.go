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
