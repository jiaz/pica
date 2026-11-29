package main

import (
	"os"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/locales"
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

// winCaptionRight returns the right-edge clearance reserved for Windows 11
// caption buttons: the platform's reported inset on Windows, or the standard
// 138 pt slot when previewing Windows chrome on another OS.
func winCaptionRight(cx *core.Scope) core.Points {
	if r := desktop.TitleBar(cx).Right; r > 0 {
		return r
	}
	if simulatingWindows(cx) {
		return winCaptionButtonsWidth
	}
	return 0
}

// winSimulatedCaptionButtons renders interactive Windows 11 full-height
// caption buttons (46×40 pt, matching NSGo's windows/chrome.go) when
// previewing Windows chrome on a non-Windows host. Never mounted on Windows
// or macOS normal runs.
func (v *viewer) winSimulatedCaptionButtons(cx *core.Scope) core.Node {
	fg := core.RGB(0xb7b7b7)
	white := core.RGB(0xffffff)
	barHeight := func() core.Points { return max(windowsTitleBarHeight, desktop.TitleBar(cx).Top) }

	captionBtn := func(testID, label string, closeBtn bool, onPress func(), glyph func(core.Color) core.Node) core.Node {
		hoverBg := ui.Alpha(white, 0.08)
		activeBg := ui.Alpha(white, 0.14)
		if closeBtn {
			hoverBg = core.RGB(0xe81123)
			activeBg = core.RGB(0xc42b1c)
		}
		return base.Button{
			TestID:  testID,
			Label:   label,
			OnPress: func(core.PressEvent) { onPress() },
			Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
			StyleFunc: func() core.Style {
				return core.Style{
					Width:          core.Pt(46),
					Height:         core.Pt(barHeight()),
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
					Hover:          &core.Style{Background: hoverBg},
					Active:         &core.Style{Background: activeBg},
				}
			},
			Children: []core.Node{glyph(fg)},
		}
	}

	minGlyph := func(c core.Color) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(10), Height: core.Pt(1), Background: c}}
	}
	maxGlyph := func(c core.Color) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), BorderWidth: 1, BorderColor: c}}
	}
	closeGlyph := func(c core.Color) core.Node {
		return core.View{
			Style: core.Style{Width: core.Pt(10), Height: core.Pt(10), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			Children: []core.Node{
				core.View{Style: core.Style{Position: core.Absolute, Width: core.Pt(13), Height: core.Pt(1), Background: c, Transform: core.Transform{Rotate: 45}}},
				core.View{Style: core.Style{Position: core.Absolute, Width: core.Pt(13), Height: core.Pt(1), Background: c, Transform: core.Transform{Rotate: -45}}},
			},
		}
	}

	return core.View{
		TestID: "win-preview-caption-buttons",
		StyleFunc: func() core.Style {
			return core.Style{
				Position:  core.Absolute,
				Top:       core.Pt(0),
				Right:     core.Pt(0),
				Width:     core.Pt(winCaptionButtonsWidth),
				Height:    core.Pt(barHeight()),
				Direction: core.Row,
			}
		},
		Children: []core.Node{
			captionBtn("win-preview-min", locales.MenuWindow(cx), false, func() { desktop.MinimizeWindow(cx) }, minGlyph),
			captionBtn("win-preview-max", locales.MenuFullScreen(cx), false, func() { desktop.ToggleMaximize(cx) }, maxGlyph),
			captionBtn("win-preview-close", locales.SettingsClose(cx), true, func() { desktop.CloseWindow(cx) }, closeGlyph),
		},
	}
}
