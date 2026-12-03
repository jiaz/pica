package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/jiaz/pica/internal/icons"
	"github.com/jiaz/pica/locales"
)

const (
	// startupLast opens the last browsed folder on launch (default).
	startupLast = "last"
	// startupFolder opens the configured default folder (Pictures by default).
	startupFolder = "folder"
	// startupEmpty opens the empty welcome screen on launch.
	startupEmpty = "empty"

	// pairPreferJPEG shows the JPEG/HEIF file first for grouped pairs (default).
	pairPreferJPEG = "jpeg"
	// pairPreferRAW shows the RAW file first for grouped pairs.
	pairPreferRAW = "raw"

	// defaultCacheLimitMB is the default persistent disk thumbnail cache limit.
	defaultCacheLimitMB = 512
)

var cacheLimitPresets = []int{256, 512, 1024, 2048}

func normalizePairPrefer(pref string) string {
	if pref == pairPreferRAW {
		return pairPreferRAW
	}
	return pairPreferJPEG
}

func normalizeCacheLimitMB(mb int) int {
	if slices.Contains(cacheLimitPresets, mb) {
		return mb
	}
	return defaultCacheLimitMB
}

func (v *viewer) applyCacheLimit(mb int) {
	v.src.thumbs.SetMaxBytes(int64(normalizeCacheLimitMB(mb)) << 20)
}

func (v *viewer) setCacheLimitMB(mb int) {
	mb = normalizeCacheLimitMB(mb)
	_ = v.cacheLimitMB.Set(mb)
	v.applyCacheLimit(mb)
}

func (v *viewer) refreshCacheStats() {
	v.cacheStatsGen++
	gen := v.cacheStatsGen
	thumbs := v.src.thumbs
	go func() {
		st := thumbs.Stats()
		v.cx.Post(func() {
			if gen != v.cacheStatsGen {
				return
			}
			v.cx.Batch(func() {
				v.cacheStats.Set(st)
				v.cacheStatsLoaded.Set(true)
			})
		})
	}()
}

func (v *viewer) cacheUsageText(cx *core.Scope) string {
	if !v.cacheStatsLoaded.Get() {
		return locales.SettingsCacheCalculating(cx)
	}
	st := v.cacheStats.Get()
	if st.Files == 0 {
		return locales.SettingsCacheEmpty(cx)
	}
	return locales.SettingsCacheSummary(cx, fileSize(st.Bytes), st.Files)
}

func cachePresetLabel(cx *core.Scope, mb int) string {
	if mb >= 1024 && mb%1024 == 0 {
		return locales.SettingsCacheSizeGB(cx, strconv.Itoa(mb/1024))
	}
	return locales.SettingsCacheSizeMB(cx, strconv.Itoa(mb))
}

// rememberDir persists dir as the last opened folder for future launches.
func (v *viewer) rememberDir(dir string) {
	if dir == "" {
		return
	}
	clean := filepath.Clean(dir)
	if core.Untracked(v.cx, v.lastDir.Get) != clean {
		_ = v.lastDir.Set(clean)
	}
}

// picturesDir returns the user's Pictures folder, or "" when unavailable.
func (v *viewer) picturesDir(cx *core.Scope) string {
	dir, err := desktop.UserDir(cx, desktop.PicturesDir)
	if err != nil {
		return ""
	}
	return dir
}

// effectiveStartupFolder returns the user's chosen default startup folder,
// falling back to the system Pictures folder.
func (v *viewer) effectiveStartupFolder(cx *core.Scope) string {
	if custom := v.startupFolder.Get(); custom != "" {
		return custom
	}
	return v.picturesDir(cx)
}

// openStartup opens the configured startup directory when the app launches
// without an explicit photo or folder argument. Missing or unreadable saved
// directories fall back silently to the empty welcome screen.
func (v *viewer) openStartup() {
	mode := core.Untracked(v.cx, v.startupMode.Get)
	var target string
	switch mode {
	case startupEmpty:
		return
	case startupFolder:
		target = core.Untracked(v.cx, v.startupFolder.Get)
		if target == "" {
			target = v.picturesDir(v.cx)
		}
	default: // startupLast
		target = core.Untracked(v.cx, v.lastDir.Get)
	}
	if target == "" {
		return
	}
	// Open quietly so a deleted/unavailable saved folder falls back to the
	// empty screen instead of flashing an error dialog on launch.
	v.openPath(target, true)
}

// openSettings opens the Settings window (or focuses it if already open).
// On platforms where desktop.OpenWindow is unavailable, it falls back to an
// in-window modal dialog.
func (v *viewer) openSettings() {
	v.closeMenus()
	v.refreshCacheStats()
	v.refreshLensfunStatus()
	w := desktop.OpenWindow(v.cx, desktop.WindowOptions{
		Key:    "settings",
		Title:  locales.SettingsTitle(v.cx),
		Width:  520,
		Height: 730,
		Parent: desktop.CurrentWindow(v.cx),
		Constraints: desktop.WindowConstraints{
			MinWidth:   460,
			MinHeight:  440,
			NoMaximize: true,
		},
	}, v.settingsWindow)
	if w == nil {
		v.settingsModal.Set(true)
	}
}

// settingsWindow is the root view of the standalone Settings window.
func (v *viewer) settingsWindow(cx *core.Scope) core.Node {
	cx.SetAppearance(core.AppearanceDark)
	cx.OnKey("escape", func() { desktop.CloseWindow(cx) })
	cx.OnKey("mod+w", func() { desktop.CloseWindow(cx) })
	return core.View{
		TestID: "settings-window",
		StyleFunc: func() core.Style {
			return core.Style{
				FlexGrow:   1,
				Background: ui.ColorsOf(cx).Background(),
			}
		},
		Children: []core.Node{
			core.Scroll{
				Style: core.Style{FlexGrow: 1},
				Children: []core.Node{
					core.View{
						Style:    core.Style{Padding: core.All(20), Gap: 20},
						Children: []core.Node{v.settingsContent(cx)},
					},
				},
			},
		},
	}
}

// settingsDialog is the in-window modal fallback when the platform doesn't
// support secondary desktop windows.
func (v *viewer) settingsDialog(cx *core.Scope) core.Node {
	return ui.Dialog{
		TestID:       "settings-dialog",
		Open:         v.settingsModal.Get,
		OnOpenChange: func(open bool, _ base.Reason) { v.settingsModal.Set(open) },
		TitleFunc:    func() string { return locales.SettingsTitle(cx) },
		Style:        core.Style{Width: core.Pt(460)},
		Children:     []core.Node{v.settingsContent(cx)},
		Footer: []core.Node{
			ui.Button{
				TextFunc: func() string { return locales.SettingsClose(cx) },
				OnPress:  func() { v.settingsModal.Set(false) },
			},
		},
	}
}

// chooseStartupFolder asks the user for a default folder to open on launch.
func (v *viewer) chooseStartupFolder(cx *core.Scope) {
	cx.PickDirectories(core.PickDirectoriesOptions{
		Title: locales.SettingsDefaultFolderPickerTitle(cx),
	}, func(dirs []core.Directory, err error) {
		if err == nil && len(dirs) > 0 && dirs[0].Path != "" {
			clean := filepath.Clean(dirs[0].Path)
			_ = v.startupFolder.Set(clean)
			_ = v.startupMode.Set(startupFolder)
		}
	})
}

// settingsContent renders the Startup and Interface preference sections,
// shared between the standalone Settings window and its modal fallback.
func (v *viewer) settingsContent(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	isMode := func(want string) func() bool {
		return func() bool {
			m := v.startupMode.Get()
			if m != startupLast && m != startupFolder && m != startupEmpty {
				m = startupLast
			}
			return m == want
		}
	}
	setMode := func(mode string) func() {
		return func() { _ = v.startupMode.Set(mode) }
	}
	radioCheck := func(active func() bool) core.Node {
		return core.View{
			Style: core.Style{
				Width:          core.Pt(18),
				Height:         core.Pt(18),
				CornerRadius:   9,
				BorderWidth:    1.5,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				if active() {
					return core.Style{
						Background:  colors.AccentFill(),
						BorderColor: colors.AccentFill(),
					}
				}
				return core.Style{
					BorderColor: colors.Faint(),
					Background:  core.Transparent,
				}
			},
			Children: []core.Node{
				core.Show{
					When: active,
					Then: func(cx *core.Scope) core.Node {
						return ui.Icon(icons.Check, 11, colors.OnAccent)
					},
				},
			},
		}
	}

	folderControls := core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
		Children: []core.Node{
			core.Show{
				When: func() bool { return v.startupFolder.Get() != "" },
				Then: func(cx *core.Scope) core.Node {
					return ui.Button{
						TestID:   "settings-reset-folder",
						TextFunc: func() string { return locales.SettingsUsePictures(cx) },
						Variant:  ui.ButtonGhost,
						Size:     ui.SizeSmall,
						OnPress: func() {
							_ = v.startupFolder.Set("")
							_ = v.startupMode.Set(startupFolder)
						},
					}
				},
			},
			ui.Button{
				TestID:   "settings-choose-folder",
				TextFunc: func() string { return locales.SettingsChooseFolder(cx) },
				Variant:  ui.ButtonSecondary,
				Size:     ui.SizeSmall,
				OnPress:  func() { v.chooseStartupFolder(cx) },
			},
		},
	}

	startupSection := base.RadioGroup{
		TestID: "settings-startup-group",
		Label:  locales.SettingsStartupSection(cx),
		Children: []core.Node{
			ui.FormSection{
				TitleFunc:  func() string { return locales.SettingsStartupSection(cx) },
				FooterFunc: func() string { return locales.SettingsStartupFooter(cx) },
				Children: []core.Node{
					ui.FormRow{
						TestID:    "settings-startup-last",
						Role:      core.RoleRadio,
						TitleFunc: func() string { return locales.SettingsStartupLast(cx) },
						DetailFunc: func() string {
							if d := v.lastDir.Get(); d != "" {
								return validUTF8(homeAbbreviated(d))
							}
							return locales.SettingsStartupLastEmpty(cx)
						},
						Leading:      radioCheck(isMode(startupLast)),
						LeadingWidth: 20,
						Checked:      isMode(startupLast),
						OnPress:      setMode(startupLast),
					},
					ui.FormRow{
						TestID:    "settings-startup-folder",
						Role:      core.RoleRadio,
						TitleFunc: func() string { return locales.SettingsStartupFolder(cx) },
						DetailFunc: func() string {
							if d := v.effectiveStartupFolder(cx); d != "" {
								return validUTF8(homeAbbreviated(d))
							}
							return locales.SettingsStartupFolderHint(cx)
						},
						Leading:      radioCheck(isMode(startupFolder)),
						LeadingWidth: 20,
						Checked:      isMode(startupFolder),
						OnPress:      setMode(startupFolder),
						Control:      folderControls,
					},
					ui.FormRow{
						TestID:       "settings-startup-empty",
						Role:         core.RoleRadio,
						TitleFunc:    func() string { return locales.SettingsStartupEmpty(cx) },
						DetailFunc:   func() string { return locales.SettingsStartupEmptyDetail(cx) },
						Leading:      radioCheck(isMode(startupEmpty)),
						LeadingWidth: 20,
						Checked:      isMode(startupEmpty),
						OnPress:      setMode(startupEmpty),
					},
				},
			},
		},
	}

	curPairPrefer := func() string {
		return normalizePairPrefer(v.pairPrefer.Get())
	}
	pairPreferOption := func(testID, value string, label func() string) core.Node {
		active := func() bool { return curPairPrefer() == value }
		return base.Button{
			TestID:    testID,
			LabelFunc: label,
			Selected:  active,
			OnPress:   func(core.PressEvent) { v.setPairPrefer(value) },
			Style: core.Style{
				Height:         core.Pt(24),
				Padding:        core.Symmetric(0, 10),
				CornerRadius:   6,
				BorderCurve:    core.BorderCurveContinuous,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				if active() {
					return core.Style{
						Background:   colors.AccentFill(),
						FocusVisible: ui.FocusRing(cx, -2),
					}
				}
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: label,
					MaxLines:    1,
					StyleFunc: func() core.Style {
						col := colors.Muted()
						weight := core.FontWeightNormal
						if active() {
							col = colors.OnAccent()
							weight = core.FontWeightMedium
						}
						return core.Style{
							FontSize:   12,
							FontWeight: weight,
							Color:      col,
						}
					},
				},
			},
		}
	}
	pairPreferControl := core.View{
		TestID: "settings-pair-prefer",
		StyleFunc: func() core.Style {
			return core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          2,
				Padding:      core.All(2),
				CornerRadius: 8,
				BorderCurve:  core.BorderCurveContinuous,
				Background:   ui.Alpha(colors.Text(), 0.06),
			}
		},
		Children: []core.Node{
			pairPreferOption("settings-pair-prefer-jpeg", pairPreferJPEG, func() string { return locales.SettingsInterfacePairPreferJpeg(cx) }),
			pairPreferOption("settings-pair-prefer-raw", pairPreferRAW, func() string { return locales.SettingsInterfacePairPreferRaw(cx) }),
		},
	}

	interfaceSection := ui.FormSection{
		TitleFunc: func() string { return locales.SettingsInterfaceSection(cx) },
		Children: []core.Node{
			ui.FormRow{
				TitleFunc:  func() string { return locales.SettingsInterfaceSidebar(cx) },
				DetailFunc: func() string { return locales.SettingsInterfaceSidebarDetail(cx) },
				Control: ui.Switch{
					TestID:    "settings-switch-sidebar",
					LabelFunc: func() string { return locales.SettingsInterfaceSidebar(cx) },
					Checked:   v.sidebarShown.Get,
					OnChange:  func(on bool) { _ = v.sidebarShown.Set(on) },
				},
			},
			ui.FormRow{
				TitleFunc:  func() string { return locales.SettingsInterfaceToolbar(cx) },
				DetailFunc: func() string { return locales.SettingsInterfaceToolbarDetail(cx) },
				Control: ui.Switch{
					TestID:    "settings-switch-toolbar",
					LabelFunc: func() string { return locales.SettingsInterfaceToolbar(cx) },
					Checked:   v.toolbarPinned.Get,
					OnChange: func(on bool) {
						_ = v.toolbarPinned.Set(on)
						if on {
							v.cancelToolbarHide()
						}
					},
				},
			},
			ui.FormRow{
				TitleFunc:  func() string { return locales.SettingsInterfaceFilmstrip(cx) },
				DetailFunc: func() string { return locales.SettingsInterfaceFilmstripDetail(cx) },
				Control: ui.Switch{
					TestID:    "settings-switch-filmstrip",
					LabelFunc: func() string { return locales.SettingsInterfaceFilmstrip(cx) },
					Checked:   v.stripShown.Get,
					OnChange:  func(on bool) { _ = v.stripShown.Set(on) },
				},
			},
			ui.FormRow{
				TitleFunc:  func() string { return locales.SettingsInterfaceInspector(cx) },
				DetailFunc: func() string { return locales.SettingsInterfaceInspectorDetail(cx) },
				Control: ui.Switch{
					TestID:    "settings-switch-info",
					LabelFunc: func() string { return locales.SettingsInterfaceInspector(cx) },
					Checked:   v.infoShown.Get,
					OnChange:  func(on bool) { _ = v.infoShown.Set(on) },
				},
			},
			ui.FormRow{
				TitleFunc:  func() string { return locales.SettingsInterfaceGroupPairs(cx) },
				DetailFunc: func() string { return locales.SettingsInterfaceGroupPairsDetail(cx) },
				Control: ui.Switch{
					TestID:    "settings-switch-group-pairs",
					LabelFunc: func() string { return locales.SettingsInterfaceGroupPairs(cx) },
					Checked:   v.groupPairs.Get,
					OnChange:  v.setGroupPairs,
				},
			},
			// Use core.Each so ui.FormSection attaches and hides the hairline
			// cleanly as this conditional row appears and disappears.
			core.Each(
				func() []bool {
					if v.groupPairs.Get() {
						return []bool{true}
					}
					return nil
				},
				func(bool) string { return "pair-prefer" },
				func(cx *core.Scope, _ func() bool, _ func() int) core.Node {
					return ui.FormRow{
						TestID:     "settings-pair-prefer-row",
						TitleFunc:  func() string { return locales.SettingsInterfacePairPrefer(cx) },
						DetailFunc: func() string { return locales.SettingsInterfacePairPreferDetail(cx) },
						Control:    pairPreferControl,
					}
				},
			),
		},
	}

	curLimit := func() int {
		return normalizeCacheLimitMB(v.cacheLimitMB.Get())
	}
	presetButtons := make([]core.Node, 0, len(cacheLimitPresets))
	for _, mb := range cacheLimitPresets {
		mb := mb
		active := func() bool { return curLimit() == mb }
		presetButtons = append(presetButtons, base.Button{
			TestID:    "settings-cache-" + strconv.Itoa(mb),
			LabelFunc: func() string { return cachePresetLabel(cx, mb) },
			Selected:  active,
			OnPress:   func(core.PressEvent) { v.setCacheLimitMB(mb) },
			Style: core.Style{
				Height:         core.Pt(24),
				Padding:        core.Symmetric(0, 8),
				CornerRadius:   6,
				BorderCurve:    core.BorderCurveContinuous,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
			},
			StyleFunc: func() core.Style {
				if active() {
					return core.Style{
						Background:   colors.AccentFill(),
						FocusVisible: ui.FocusRing(cx, -2),
					}
				}
				return core.Style{
					Hover:        &core.Style{Background: ui.Alpha(colors.Text(), 0.08)},
					Active:       &core.Style{Background: ui.Alpha(colors.Text(), 0.14)},
					FocusVisible: ui.FocusRing(cx, -2),
				}
			},
			Children: []core.Node{
				core.Text{
					ContentFunc: func() string { return cachePresetLabel(cx, mb) },
					MaxLines:    1,
					StyleFunc: func() core.Style {
						col := colors.Muted()
						weight := core.FontWeightNormal
						if active() {
							col = colors.OnAccent()
							weight = core.FontWeightMedium
						}
						return core.Style{
							FontSize:    12,
							FontWeight:  weight,
							FontVariant: core.FontTabularNums,
							Color:       col,
						}
					},
				},
			},
		})
	}
	cacheLimitControl := core.View{
		TestID: "settings-cache-presets",
		StyleFunc: func() core.Style {
			return core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          2,
				Padding:      core.All(2),
				CornerRadius: 8,
				BorderCurve:  core.BorderCurveContinuous,
				Background:   ui.Alpha(colors.Text(), 0.06),
			}
		},
		Children: presetButtons,
	}

	cacheSection := ui.FormSection{
		TitleFunc:  func() string { return locales.SettingsCacheSection(cx) },
		FooterFunc: func() string { return locales.SettingsCacheFooter(cx) },
		Children: []core.Node{
			ui.FormRow{
				TestID:     "settings-cache-usage",
				TitleFunc:  func() string { return locales.SettingsCacheUsage(cx) },
				DetailFunc: func() string { return v.cacheUsageText(cx) },
				Control: ui.Button{
					TestID:   "settings-clear-cache",
					TextFunc: func() string { return locales.SettingsClearCache(cx) },
					Variant:  ui.ButtonSecondary,
					Size:     ui.SizeSmall,
					OnPress:  v.clearCache,
				},
			},
			ui.FormRow{
				TestID:     "settings-cache-limit",
				TitleFunc:  func() string { return locales.SettingsCacheLimit(cx) },
				DetailFunc: func() string { return locales.SettingsCacheLimitDetail(cx) },
				Control:    cacheLimitControl,
			},
		},
	}

	lensfunControl := core.Show{
		When: func() bool { return v.lensfunState != nil && v.lensfunState.Get().busy },
		Then: func(cx *core.Scope) core.Node {
			return ui.Button{
				TestID:   "settings-lensfun-cancel",
				TextFunc: func() string { return locales.InspectorLensfunCancel(cx) },
				Variant:  ui.ButtonSecondary,
				Size:     ui.SizeSmall,
				OnPress:  v.cancelLensfunDownload,
			}
		},
		Else: func(cx *core.Scope) core.Node {
			return core.Show{
				When: func() bool { return v.lensfunState != nil && v.lensfunState.Get().installed },
				Then: func(cx *core.Scope) core.Node {
					return core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							ui.Button{
								TestID:   "settings-lensfun-remove",
								TextFunc: func() string { return locales.SettingsLensfunRemove(cx) },
								Variant:  ui.ButtonGhost,
								Size:     ui.SizeSmall,
								OnPress:  v.removeLensfunDatabase,
							},
							ui.Button{
								TestID:   "settings-lensfun-update",
								TextFunc: func() string { return locales.SettingsLensfunUpdate(cx) },
								Variant:  ui.ButtonSecondary,
								Size:     ui.SizeSmall,
								OnPress:  v.startLensfunDownload,
							},
						},
					}
				},
				Else: func(cx *core.Scope) core.Node {
					return ui.Button{
						TestID:   "settings-lensfun-download",
						TextFunc: func() string { return locales.SettingsLensfunDownload(cx) },
						Variant:  ui.ButtonSecondary,
						Size:     ui.SizeSmall,
						OnPress:  v.startLensfunDownload,
					}
				},
			}
		},
	}

	lensSection := ui.FormSection{
		TitleFunc:  func() string { return locales.SettingsLensSection(cx) },
		FooterFunc: func() string { return locales.SettingsLensFooter(cx) },
		Children: []core.Node{
			ui.FormRow{
				TestID:    "settings-lensfun-row",
				TitleFunc: func() string { return locales.SettingsLensfunTitle(cx) },
				DetailFunc: func() string {
					if v.lensfunState == nil {
						return locales.SettingsLensfunNotInstalled(cx)
					}
					st := v.lensfunState.Get()
					if st.busy {
						return lensfunDownloadingText(cx, st)
					}
					if st.err != "" {
						return validUTF8(st.err)
					}
					if st.installed {
						return locales.SettingsLensfunInstalled(cx, st.manifest.Lenses, st.manifest.Date())
					}
					return locales.SettingsLensfunNotInstalled(cx)
				},
				Control: lensfunControl,
			},
		},
	}

	return core.View{
		Style:    core.Style{Gap: 18},
		Children: []core.Node{startupSection, interfaceSection, cacheSection, lensSection},
	}
}

// isExistingDir reports whether path names an existing directory.
func isExistingDir(path string) bool {
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}
