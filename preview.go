package main

import (
	"os"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

// winCaptionButtonsWidth is the width of Windows 11's three flush 46 pt
// system caption buttons (Minimize, Maximize/Restore, Close).
const winCaptionButtonsWidth core.Points = 138

// previewOSOverride, when non-empty, overrides the platform chrome for
// dev-time cross-platform preview (via PICA_PREVIEW_OS or preview tests).
var previewOSOverride core.OS

func init() {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("PICA_PREVIEW_OS"))) {
	case "windows", "win":
		previewOSOverride = core.OSWindows
	case "macos", "mac", "darwin":
		previewOSOverride = core.OSMacOS
	case "linux":
		previewOSOverride = core.OSLinux
	}
}

// effectiveOS returns the platform whose window chrome should be rendered:
// the explicit dev preview override when set, otherwise the host OS.
func effectiveOS(cx *core.Scope) core.OS {
	if previewOSOverride != "" {
		return previewOSOverride
	}
	return cx.Env().OS()
}

// simulatingWindows reports whether Windows chrome is being previewed on a
// non-Windows host (e.g. PICA_PREVIEW_OS=windows on macOS).
func simulatingWindows(cx *core.Scope) bool {
	return effectiveOS(cx) == core.OSWindows && cx.Env().OS() != core.OSWindows
}

// simulatingLinux reports whether Linux chrome is being previewed on a
// non-Linux host (e.g. PICA_PREVIEW_OS=linux on macOS).
func simulatingLinux(cx *core.Scope) bool {
	return effectiveOS(cx) == core.OSLinux && cx.Env().OS() != core.OSLinux
}

// drawsCaptionButtons reports whether Pica draws its own full-height
// Windows-style caption buttons in the title bar: true on Linux (where GTK
// hides system decorations and draws no window controls under TitleBarHidden)
// and when previewing Windows chrome on a non-Windows host.
func drawsCaptionButtons(cx *core.Scope) bool {
	return effectiveOS(cx) == core.OSLinux || simulatingWindows(cx)
}

// winCaptionRight returns the right-edge clearance reserved for Windows-style
// caption buttons: the platform's reported inset on Windows, or the standard
// 138 pt slot when Pica draws the caption buttons itself (Linux and previews).
func winCaptionRight(cx *core.Scope) core.Points {
	if r := desktop.TitleBar(cx).Right; r > 0 {
		return r
	}
	if drawsCaptionButtons(cx) {
		return winCaptionButtonsWidth
	}
	return 0
}
