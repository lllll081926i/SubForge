// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ass"
)

// AppView constructs the root native GPU studio window for SubForge, leveraging MyGo v1.0's
// OnFileDrop, ToastViewport, PopoverMenuButton, Tooltips, TabPanels, and GPU animations.
func AppView(store *app.Store) {
	// Bind live MyGo context for thread-safe native floating Toasts and cross-goroutine updates
	store.AttachUIContext(mui.Current())
	mui.OnCleanup(func() { store.DetachUIContext() })
	watchMasteringOptions(store)

	mui.Themed(StudioTheme()).
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(ColCanvas)).
		OnFileDrop(func(files []string) { store.HandleDroppedFiles(files) }).
		Children(func() {
			// Native floating Toast viewport (bottom-right, non-blocking, auto-dismiss + Undo button)
			mui.ToastViewport(func(v mui.Element) {
				v.Style(s.AlignSelf(s.End), s.Margin(0, 20, 42, 0))
			})

			// Global studio keyboard shortcuts (Aegisub muscle memory + modern IDE speed)
			mui.Shortcut(mui.Cmd, mui.KeyK, func() {
				store.CommandState.Open.Update(func(v bool) bool { return !v })
			})
			mui.Shortcut(0, mui.KeyF1, func() {
				store.HelpModalOpen.Update(func(v bool) bool { return !v })
			})
			mui.Shortcut(mui.Cmd, mui.KeyZ, func() { store.Undo() })
			mui.Shortcut(mui.Cmd|mui.Shift, mui.KeyZ, func() { store.Redo() })
			mui.Shortcut(mui.Cmd, mui.KeyY, func() { store.Redo() }) // Windows muscle memory
			mui.Shortcut(mui.Cmd, mui.Key1, func() { store.ActiveTab.Set(0) })
			mui.Shortcut(mui.Cmd, mui.Key2, func() { store.ActiveTab.Set(1) })
			mui.Shortcut(mui.Cmd, mui.Key3, func() { store.ActiveTab.Set(2) })
			mui.Shortcut(mui.Cmd, mui.Key4, func() { store.ActiveTab.Set(3) })
			mui.Shortcut(mui.Cmd, mui.KeyL, func() { store.CycleVideoLetterboxPreset() })
			mui.Shortcut(mui.Cmd, mui.KeyJ, func() { store.JoinSelectedLines(false) })
			mui.Shortcut(mui.Cmd|mui.Shift, mui.KeyE, func() { store.OpenBatchExportModal() })
			mui.Shortcut(mui.Cmd|mui.Shift, mui.KeyS, func() { store.BrowseExportSUP(false) })
			// Ctrl+F opens native inline FindBar in Timing Studio; Ctrl+H opens full Regex Replace sheet
			mui.Shortcut(mui.Cmd, mui.KeyF, func() {
				if store.ActiveTab.Peek() == 0 {
					store.InlineFindOpen.Set(true)
				} else {
					store.FindModalOpen.Update(func(v bool) bool { return !v })
				}
			})
			mui.Shortcut(mui.Cmd, mui.KeyH, func() {
				store.FindModalOpen.Update(func(v bool) bool { return !v })
			})
			mui.Shortcut(mui.Cmd, mui.KeyI, func() {
				store.ShiftModalOpen.Update(func(v bool) bool { return !v })
			})
			mui.Shortcut(mui.Cmd, mui.KeyO, store.BrowseOpenSubtitle)
			mui.Shortcut(mui.Cmd|mui.Shift, mui.KeyO, store.BrowseOpenVideo)
			mui.Shortcut(mui.Cmd, mui.KeyQ, func() {
				if store.Quit != nil {
					store.Quit()
				}
			})
			mui.Shortcut(mui.Cmd, mui.KeyS, func() { store.SaveFromUI(false) })
			mui.Shortcut(mui.Cmd|mui.Shift, mui.KeyA, func() { store.SaveFromUI(true) })
			mui.Shortcut(mui.Cmd, mui.KeyEnter, func() { store.CommitAndNextLine() })
			mui.Shortcut(mui.Cmd, mui.KeyN, func() { store.InsertNewLineAfterActive() })
			mui.Shortcut(mui.Cmd, mui.KeyB, func() { store.SplitActiveAtPlayhead() })
			mui.Shortcut(mui.Cmd, mui.KeyD, func() { store.DuplicateActiveEvent() })
			mui.Shortcut(mui.Cmd, mui.KeySlash, func() { store.ToggleCommentSelected() })
			mui.Shortcut(mui.Cmd, mui.KeyBracketLeft, func() { store.SnapBoundaryToFrameMid(false, false) })
			mui.Shortcut(mui.Cmd, mui.KeyBracketRight, func() { store.SnapBoundaryToFrameMid(true, true) })
			mui.Shortcut(mui.Cmd, mui.Key0, func() { store.ResetVideoView() })
			mui.Shortcut(mui.Cmd, mui.KeyEqual, func() { store.ZoomVideo(1.25) })
			mui.Shortcut(mui.Cmd, mui.KeyMinus, func() { store.ZoomVideo(0.8) })
			mui.Shortcut(mui.Alt, mui.KeyUp, func() { store.SelectRelativeEvent(-1) })
			mui.Shortcut(mui.Alt, mui.KeyDown, func() { store.SelectRelativeEvent(1) })
			mui.Shortcut(mui.Alt, mui.KeyLeft, func() { store.StepVideoFrames(-1) })
			mui.Shortcut(mui.Alt, mui.KeyRight, func() { store.StepVideoFrames(1) })
			mui.Shortcut(mui.Cmd|mui.Shift, mui.KeySpace, func() { store.InsertEditToken(`\h`) })
			mui.Shortcut(mui.Shift, mui.KeyEnter, func() {
				if store.SoftNewlineMode.Peek() {
					store.InsertEditToken(`\n`)
				} else {
					store.InsertEditToken(`\N`)
				}
			})
			mui.Shortcut(0, mui.KeySpace, func() { store.TogglePlayback() })
			mui.Shortcut(0, mui.KeyQ, func() { store.AuditionSnippet("Q") })
			mui.Shortcut(0, mui.KeyW, func() { store.AuditionSnippet("W") })
			mui.Shortcut(0, mui.KeyE, func() { store.AuditionSnippet("E") })
			mui.Shortcut(0, mui.KeyR, func() { store.AuditionSnippet("R") })

			mui.Column().Style(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Background(ColCanvas),
			).Children(func() {
				connections := mui.NewSignal(store.MCPEnabled.Peek())
				topStudioBar(store, connections)
				HairlineH()

				// Flush edge-to-edge workspace powered by native MyGo TabPanels
				mui.TabPanels(
					store.ActiveTab,
					func() { studioPanel(func() { timingStudioView(store) }) },
					func() { studioPanel(func() { typesetStudioView(store) }) },
					func() { studioPanel(func() { masteringStudioView(store) }) },
					func() { studioPanel(func() { asrStudioView(store, connections) }) },
				).Style(
					s.Width(s.Fill),
					s.Grow(1),
					s.Shrink(1),
					s.MinHeight(0),
					s.Overflow(s.Clip),
					s.Background(ColBorder),
					s.Padding(0),
				)

				HairlineH()
				bottomStatusBar(store)
			})

			// Command Palette (Ctrl+K)
			command.Palette(store.CommandState, store.CommandItems(), func(id string) {
				store.ExecuteCommand(id)
			})

			// Studio Modal Dialogs (smooth GPU Enter/Exit animated sheets)
			importConvertDialog(store)
			videoLetterboxDialog(store)
			bilingualMergeDialog(store)
			textPolishDialog(store)
			luaAutomationDialog(store)
			styleManagerDialog(store)
			findReplaceDialog(store)
			scriptPropertiesDialog(store)
			shortcutsHelpDialog(store)
			layoutConfigDialog(store)
			shiftTimesDialog(store)
			tppDialog(store)
			selectLinesDialog(store)
			translationAssistantDialog(store)
		})
}

func topStudioBar(store *app.Store, connections *mui.Signal[bool]) {
	size := mui.Current().Size()
	wide := mui.NewMemo(func() bool { return size.Get().Width >= 1280 })
	fullTools := mui.NewMemo(func() bool { return size.Get().Width >= 1400 })
	mui.Row().DragWindow().Style(
		s.Width(s.Fill), s.Height(CaptionHeight), s.Shrink(0), s.Background(ColSidebar),
		s.Padding(0, 0, 0, 16), s.Align(s.Center),
	).Children(func() {
		mui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			mui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
				studioMark()
				mui.Text("SubForge").Style(s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(ColText))
			})
			VSep()
			mui.Dynamic(func() {
				title := store.ProjectTitle.Get()
				width := float32(148)
				if !wide.Get() {
					width = 116
				}
				if store.IsDirty.Get() {
					title = "• " + title
				}
				// 给下拉箭头和两侧留白留出固定宽度，按字形边界截断长文件名。
				layout := mui.Current().ShapeText(title, s.FontSize(13), 0)
				if layout.Width > width-34 {
					end := layout.PositionAt(width-54, 0).Index
					title = strings.TrimSpace(string(layout.Runes[:end])) + "…"
				}
				mui.PopoverMenuButton(title, func(m *mui.Menu) {
					m.Item("导入与转换…").OnClick(store.OpenImportConvertModal)
					m.Item("新建字幕").OnClick(func() { store.NewBlankProject() })
					m.Item("恢复上次自动保存").OnClick(store.RecoverSnapshot)
					m.Item("打开字幕…").Shortcut(mui.Cmd, mui.KeyO).OnClick(func() { store.BrowseOpenSubtitle() })
					m.Item("打开视频…").Shortcut(mui.Cmd|mui.Shift, mui.KeyO).OnClick(func() { store.BrowseOpenVideo() })
					m.Separator()
					m.Item("保存").Shortcut(mui.Cmd, mui.KeyS).OnClick(func() { store.SaveFromUI(false) })
					m.Item("另存为…").Shortcut(mui.Cmd|mui.Shift, mui.KeyA).OnClick(func() { store.SaveFromUI(true) })
					m.Item("批量导出…").Shortcut(mui.Cmd|mui.Shift, mui.KeyE).OnClick(func() { store.OpenBatchExportModal() })
					m.Item("导出蓝光字幕…").Shortcut(mui.Cmd|mui.Shift, mui.KeyS).OnClick(func() { store.BrowseExportSUP(false) })
					if recents := store.RecentProjects.Peek(); len(recents) > 0 {
						m.Separator()
						for _, rp := range recents {
							p := rp
							m.Item("最近：" + shortBaseName(p)).Subtitle(p).OnClick(func() {
								_, _, _ = store.ImportSubtitleFromFile(p)
							})
						}
					}
					m.Separator()
					m.Item("退出").Shortcut(mui.Cmd, mui.KeyQ).OnClick(func() {
						if store.Quit != nil {
							store.Quit()
						}
					})
				}).Tooltip("文件 · "+store.ProjectTitle.Get()).
					Style(barButton, s.Width(width), s.Justify(s.Start), s.Overflow(s.Clip))
			})
			mui.DynamicOn(wide.Get, func(show bool) {
				if show {
					VSep()
					mui.Button("↶").Label("撤销").Tooltip("撤销  Ctrl+Z").Style(barButton, s.FontSize(17)).OnClick(store.Undo)
					mui.Button("↷").Label("重做").Tooltip("重做  Ctrl+Y").Style(barButton, s.FontSize(17)).OnClick(store.Redo)
				}
			})
		})
		mui.Box().Style(s.Width(18))
		mui.Row().Style(s.Align(s.Center), s.Gap(2), s.Padding(3), s.Background(ColWaveCanvas), s.Radius(9)).Children(func() {
			for i, name := range []string{"打轴", "排版", "母版", "转写"} {
				mui.Dynamic(func() {
					active := store.ActiveTab.Get() == i
					btn := mui.Button(name).Tooltip(fmt.Sprintf("%s工作区  Ctrl+%d", name, i+1)).Style(barButton, s.FontWeight(s.Semibold), s.PaddingX(12)).OnClick(func() { store.ActiveTab.Set(i) })
					if active {
						btn.Style(s.Background(ColAccentSoft), s.TextColor(ColAccent), s.Enter(s.Scale(0.96)), AnimModal)
					}
				})
			}
		})
		mui.Box().Style(s.Width(18))
		mui.Toolbar(func() {
			mui.DynamicOn(store.ActiveTab.Get, func(tab int) {
				switch tab {
				case 0:
					timingTools(store, fullTools)
				case 1:
					typesetTools(store, fullTools)
				case 2:
					masteringTools(store, fullTools)
				case 3:
					transcriptionTools(store, connections, fullTools)
				}
			})
		}).Label("工作区工具").Style(s.Grow(1), s.Padding(0), s.Gap(5))
		// 保留可拖动的空白，避免贴近保存和导出时误触。
		mui.Box().Style(s.Width(32), s.Shrink(0))
		mui.Row().Style(s.Align(s.Center), s.Gap(5), s.Shrink(0)).Children(func() {
			mui.DynamicOn(wide.Get, func(show bool) {
				if show {
					mui.Button("导入").Tooltip("导入字幕、粘贴文本或转换文件").Style(barButton).OnClick(store.OpenImportConvertModal)
				}
			})
			mui.PopoverMenuButton("工具", func(m *mui.Menu) {
				if !wide.Peek() {
					m.Item("撤销").Shortcut(mui.Cmd, mui.KeyZ).OnClick(store.Undo)
					m.Item("重做").Shortcut(mui.Cmd, mui.KeyY).OnClick(store.Redo)
					m.Item("导入与转换…").OnClick(store.OpenImportConvertModal)
					m.Separator()
				}
				m.Item("合并双语字幕…").OnClick(func() { store.BilingualModalOpen.Set(true) })
				m.Item("整理字幕…").Subtitle("断句、标点、空格和简繁转换").OnClick(func() { store.PolishModalOpen.Set(true) })
				m.Item("微调时间轴…").OnClick(func() { store.TPPModalOpen.Set(true) })
				m.Item("调整时间…").Shortcut(mui.Cmd, mui.KeyI).OnClick(func() { store.ShiftModalOpen.Set(true) })
				m.Item("逐行翻译…").OnClick(store.OpenTranslationAssistant)
				m.Item("按条件选行…").OnClick(func() { store.ExecuteCommand("modal:select") })
				m.Separator()
				m.Item("脚本属性…").OnClick(func() { store.ExecuteCommand("modal:script") })
				m.Item("管理样式…").OnClick(func() {
					store.LoadStyleToEditor(store.StyleSelectedName.Peek())
					store.StyleModalOpen.Set(true)
				})
				m.Item("打包字体").OnClick(func() { _, _ = store.ExportCollectedFonts("exports/fonts_pack", false) })
				m.Item("运行脚本…").OnClick(func() { store.LuaModalOpen.Set(true) })
				m.Separator()
				m.Item("工作区布局").OnClick(func() { store.Layout.ModalOpen.Set(true) })
				m.Item("快捷键速查").Shortcut(0, mui.KeyF1).OnClick(func() { store.HelpModalOpen.Set(true) })
			}).Tooltip("字幕工具").Style(barButton)
			mui.Button("搜索").
				Tooltip("搜索命令  Ctrl+K").
				Style(barButton).
				OnClick(func() { store.CommandState.Open.Set(true) })
			mui.Button("保存").Tooltip("保存工程  Ctrl+S").Style(StyleGhostBtn, s.Height(30)).OnClick(func() { store.SaveFromUI(false) })
			mui.Button("导出").Tooltip("批量导出  Ctrl+Shift+E").Style(StyleAccentBtn, s.Height(30)).OnClick(store.OpenBatchExportModal)
		})
		mui.Box().Style(s.Width(14), s.Shrink(0))
		captionControls(store)
	})
}

func shortBaseName(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if idx := strings.LastIndexByte(p, '/'); idx >= 0 {
		return p[idx+1:]
	}
	return p
}

func bottomStatusBar(store *app.Store) {
	mui.Row().Style(
		s.Width(s.Fill),
		s.Height(28),
		s.Shrink(0),
		s.Background(ColSidebar),
		s.PaddingX(20),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(12),
	).Children(func() {
		mui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			mui.Dynamic(func() {
				if store.ExportBusy.Get() {
					mui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(ColAccent))
					mui.Text(store.ExportProgressText).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(ColAccent))
					return
				}
				mui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(ColTextMuted))
				mui.Text(func() string {
					msg := []rune(store.ToastText.Get())
					if len(msg) > 52 {
						return string(msg[:51]) + "…"
					}
					return string(msg)
				}).Tooltip(store.ToastText).Style(s.FontSize(11), s.TextColor(ColTextMuted))
			})
		})

		mui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			mui.Dynamic(func() {
				sub := store.SubRangeMode.Get()
				lbl := "SDR · 内置"
				if sub == 1 {
					lbl = fmt.Sprintf("HDR10 %.0f%% · 内置", store.SUPHDRScale.Get())
				} else if sub == 2 {
					lbl = fmt.Sprintf("HLG %.0f%% · 内置", store.SUPHDRScale.Get())
				}
				if store.FilterEngine.Get() == 2 {
					lbl = strings.Replace(lbl, "内置", "VSFilterMod", 1)
				}
				if store.FilterEngine.Get() == 1 {
					lbl = strings.Replace(lbl, "内置", "libass", 1)
				}
				mui.PopoverMenuButton(lbl, func(m *mui.Menu) {
					m.Item("SDR 字幕").Subtitle("标准亮度 · BT.709").OnClick(func() { store.ApplySubtitleRange(ass.RangeSDR, 100) })
					m.Item("HDR10 字幕").Subtitle("使用母版页设置的亮度").OnClick(func() { store.ApplySubtitleRange(ass.RangeHDR10, store.SUPHDRScale.Peek()) })
					m.Item("HLG 字幕 · 78%").OnClick(func() { store.ApplySubtitleRange(ass.RangeHLG, 78) })
					m.Item("导出 HDR 和 SDR 两版字幕").OnClick(func() { store.ExecuteCommand("range:dual") })
					m.Separator()
					m.Item("中文在上，英语在下").OnClick(func() { store.ApplyBilingualStylePreset(ass.PresetZHTopENBot) })
					m.Item("中文在上，日语在下").OnClick(func() { store.ApplyBilingualStylePreset(ass.PresetZHTopJABot) })
					m.Item("英语在上，中文在下").OnClick(func() { store.ExecuteCommand("preset:en_zh") })
					m.Item("日语在上，中文在下").OnClick(func() { store.ExecuteCommand("preset:ja_zh") })
					m.Separator()
					m.Item("内置渲染").OnClick(func() { store.SetFilterEngine(0) })
					m.Item("libass").OnClick(func() { store.SetFilterEngine(1) })
					m.Item("VSFilterMod").OnClick(func() { store.SetFilterEngine(2) })
				}).Tooltip("字幕亮度、双语样式和渲染方式").Style(StyleFlatBtn)
			})
			VSep()
			mui.Button("布局").Tooltip("调整工作区布局").Style(StyleFlatBtn).OnClick(func() { store.Layout.ModalOpen.Set(true) })
			mui.Button("快捷键").Tooltip("快捷键  F1").Style(StyleFlatBtn).OnClick(func() { store.HelpModalOpen.Set(true) })
		})
	})
}

func studioMark() {
	mark := mui.Box().Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(ColAccent))
	mark.Draw(func(p *mui.Painter, r mui.Rect) {
		for i, h := range []float32{7, 15, 10, 18, 7} {
			p.Fill(mui.Rect{X: r.X + 5 + float32(i)*4, Y: r.Y + (r.H-h)/2, W: 2.5, H: h}, ColAccentText, 1.25)
		}
	})
}
func studioPanel(build func()) {
	mui.Column().Style(StylePane, s.Enter(s.Y(5), s.Opacity(0.4)), AnimModal).Children(build)
}
