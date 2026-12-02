package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

// windowFile is where the window's frame is kept between runs; "" keeps
// none, as in tests.
var windowFile string

// windowConfigDirName returns the per-app directory name used under the user's
// config directory so side-by-side variants such as "Pica Preview" keep their
// own window geometry without overwriting stable Pica's.
func windowConfigDirName(appName string) string {
	if name := strings.TrimSpace(appName); name != "" {
		return name
	}
	return "Pica"
}

// windowFilePath returns where this user's window frame is kept.
func windowFilePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, windowConfigDirName(core.App().Name), "window.json")
}

// loadFrame reads the frame the window last had, or false for none.
func loadFrame(path string) (core.WindowFrame, bool) {
	if path == "" {
		return core.WindowFrame{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return core.WindowFrame{}, false
	}
	var f core.WindowFrame
	if json.Unmarshal(data, &f) != nil || f.Width < 200 || f.Height < 150 {
		return core.WindowFrame{}, false
	}
	return f, true
}

// saveFrame keeps f for the next run.
func saveFrame(path string, f core.WindowFrame) error {
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// keepFrame saves the window's frame as the app quits: its last regular
// one, not full screen's.
func keepFrame(cx *core.Scope) {
	if windowFile == "" {
		return
	}
	cx.OnQuit(func(context.Context) {
		if f := desktop.Frame(cx); f.Width > 0 && f.Height > 0 {
			_ = saveFrame(windowFile, f)
		}
	})
}
