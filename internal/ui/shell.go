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
				topStudioBar(store)
				HairlineH()

				// Flush edge-to-edge workspace powered by native MyGo TabPanels
				mui.TabPanels(
					store.ActiveTab,
					func() { studioPanel(func() { timingStudioView(store) }) },
					func() { studioPanel(func() { typesetStudioView(store) }) },
					func() { studioPanel(func() { masteringStudioView(store) }) },
					func() { studioPanel(func() { asrStudioView(store) }) },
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

func topStudioBar(store *app.Store) {
	mui.Row().Style(
		s.Width(s.Fill),
		s.Height(58),
		s.Shrink(0),
		s.Background(ColSidebar),
		s.PaddingX(20),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(16),
	).Children(func() {
		// Left: Clean brand wordmark + interactive Project & Recent Projects popover (Figma/PR style)
		mui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			mui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
				studioMark()
				mui.Text("SubForge").Style(s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(ColText))
			})
			VSep()
			mui.Dynamic(func() {
				title := store.ProjectTitle.Get()
				if rs := []rune(title); len(rs) > 14 {
					title = string(rs[:9]) + "…" + string(rs[len(rs)-4:])
				}
				if store.IsDirty.Get() {
					title = "• " + title
				}
				mui.PopoverMenuButton(title, func(m *mui.Menu) {
					m.Item("新建空白 1080p 双语工程").OnClick(func() { store.NewBlankProject() })
					m.Item("恢复最近快照…").OnClick(store.RecoverSnapshot)
					m.Item("打开本地字幕文件…").Shortcut(mui.Cmd, mui.KeyO).OnClick(func() { store.BrowseOpenSubtitle() })
					m.Item("打开本地视频片源…").Shortcut(mui.Cmd|mui.Shift, mui.KeyO).OnClick(func() { store.BrowseOpenVideo() })
					m.Separator()
					m.Item("退出工作台").Shortcut(mui.Cmd, mui.KeyQ).OnClick(func() {
						if store.Quit != nil {
							store.Quit()
						}
					})
					m.Item("保存工程 (.ass)").Shortcut(mui.Cmd, mui.KeyS).OnClick(func() { store.SaveFromUI(false) })
					m.Item("另存为 .ass…").Shortcut(mui.Cmd|mui.Shift, mui.KeyA).OnClick(func() { store.SaveFromUI(true) })
					m.Item("一键多格式批量导出…").Shortcut(mui.Cmd|mui.Shift, mui.KeyE).OnClick(func() { store.OpenBatchExportModal() })
					m.Item("直接导出 .sup 字幕…").Shortcut(mui.Cmd|mui.Shift, mui.KeyS).OnClick(func() { store.BrowseExportSUP(false) })
					if recents := store.RecentProjects.Peek(); len(recents) > 0 {
						m.Separator()
						for _, rp := range recents {
							p := rp
							m.Item("最近：" + shortBaseName(p)).Subtitle(p).OnClick(func() {
								_, _, _ = store.ImportSubtitleFromFile(p)
							})
						}
					}
				}).Tooltip("工程文件菜单（新建 / 保存 / 另存为 / 最近工程 · 也支持直接拖放文件到窗口）").
					Style(StyleFlatBtn, s.Font("monospace"), s.FontSize(12))
			})
		})

		mui.Row().Style(s.Align(s.Center), s.Gap(4), s.Padding(4), s.Background(ColWaveCanvas), s.Radius(10)).Children(func() {
			for i, name := range []string{"打轴", "排版", "母版", "转写"} {
				mui.Dynamic(func() {
					active := store.ActiveTab.Get() == i
					btn := mui.Button(name).Tooltip(fmt.Sprintf("%s工作区  Ctrl+%d", name, i+1)).Style(StyleFlatBtn, s.FontWeight(s.Semibold), s.FontSize(13), s.PaddingX(17), s.PaddingY(7)).OnClick(func() { store.ActiveTab.Set(i) })
					if active {
						btn.Style(s.Background(ColAccentSoft), s.TextColor(ColAccent), s.Enter(s.Scale(0.96)), AnimModal)
					}
				})
			}
		})
		// Right: Minimal high-signal action bar with native PopoverMenuButton & Tooltips
		mui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			mui.Dynamic(func() {
				sub := store.SubRangeMode.Get()
				lbl := "SDR · Mod"
				if sub == 1 {
					lbl = fmt.Sprintf("HDR10 %.0f%% · Mod", store.SUPHDRScale.Get())
				} else if sub == 2 {
					lbl = fmt.Sprintf("HLG %.0f%% · Mod", store.SUPHDRScale.Get())
				}
				if store.FilterEngine.Get() == 2 {
					lbl = strings.Replace(lbl, "Mod", "CSRI", 1)
				}
				if store.FilterEngine.Get() == 1 {
					lbl = strings.Replace(lbl, "Mod", "libass", 1)
				}
				mui.PopoverMenuButton(lbl, func(m *mui.Menu) {
					m.Item("提亮还原 SDR 字幕 (100% · BT.709)").Subtitle("适配 HDR 字幕提亮至 SDR 纯白").OnClick(func() { store.ApplySubtitleRange(ass.RangeSDR, 100) })
					m.Item("制作 HDR10 字幕 (203nit 压暗 · BT.2020)").Subtitle("护眼参考白，自动同步 TV.2020").OnClick(func() { store.ApplySubtitleRange(ass.RangeHDR10, store.SUPHDRScale.Peek()) })
					m.Item("制作 HLG 字幕 (78% · BT.2020)").OnClick(func() { store.ApplySubtitleRange(ass.RangeHLG, 78) })
					m.Item("导出 HDR + SDR 双版 ASS").OnClick(func() { _, _, _ = store.ExportDualHDRSDR("exports") })
					m.Separator()
					m.Item("预设：上中下英 (中白微描边 + 英亮土黄)").OnClick(func() { store.ApplyBilingualStylePreset(ass.PresetZHTopENBot) })
					m.Item("预设：上中下日 (中白微描边 + 日亮土黄)").OnClick(func() { store.ApplyBilingualStylePreset(ass.PresetZHTopJABot) })
					m.Item("预设：上英下中 / 上日下中").OnClick(func() { store.ApplyBilingualStylePreset(ass.PresetENTopZHBot) })
					m.Separator()
					m.Item("引擎：内置 VSFilterMod (免 DLL)").OnClick(func() { store.SetFilterEngine(0) })
					m.Item("引擎：标准 libass 严格兼容").OnClick(func() { store.SetFilterEngine(1) })
					m.Item("引擎：外置 CSRI VSFilterMod.dll").OnClick(func() { store.SetFilterEngine(2) })
				}).Tooltip("一键切换 SDR/HDR 字幕、双语样式预设与内置 VSFilterMod 滤镜引擎").Style(StyleGhostBtn)
			})
			mui.Button("导入").
				Tooltip("导入字幕、粘贴文本或转换单个文件").
				Style(StyleGhostBtn).
				OnClick(func() { store.OpenImportConvertModal() })
			VSep()
			mui.Button("↩").
				Tooltip("撤销 (Ctrl+Z)").
				Style(StyleFlatBtn).
				OnClick(func() { store.Undo() })
			mui.Button("↪").
				Tooltip("重做 (Ctrl+Y / Ctrl+Shift+Z)").
				Style(StyleFlatBtn).
				OnClick(func() { store.Redo() })
			mui.PopoverMenuButton("工具", func(m *mui.Menu) {
				m.Item("打开本地视频片源…").Subtitle("支持窄画面上下加黑边至 16:9 / 16:10").OnClick(func() { store.BrowseOpenVideo() })
				m.Item("视频上下加黑边…").OnClick(func() { store.PadModalOpen.Set(true) })
				m.Item("切换黑边比例").Shortcut(mui.Cmd, mui.KeyL).OnClick(store.CycleVideoLetterboxPreset)
				m.Item("一键多格式批量导出 (720p/1080p/4K)…").Shortcut(mui.Cmd|mui.Shift, mui.KeyE).OnClick(func() { store.OpenBatchExportModal() })
				m.Item("直接导出 Blu-ray .sup 字幕…").Shortcut(mui.Cmd|mui.Shift, mui.KeyS).OnClick(func() { store.BrowseExportSUP(false) })
				m.Separator()
				m.Item("中英 / 双语自动识别对齐合并").OnClick(func() { store.BilingualModalOpen.Set(true) })
				m.Item("智能断句、去标点与简繁转换").Subtitle("含 简→繁 / 繁→简 / 盘古之白 / SDH 清洗").OnClick(func() { store.PolishModalOpen.Set(true) })
				m.Item("时间轴后处理 (TPP)").OnClick(func() { store.TPPModalOpen.Set(true) })
				m.Item("批量偏移").Shortcut(mui.Cmd, mui.KeyI).OnClick(func() { store.ShiftModalOpen.Set(true) })
				m.Item("逐行翻译助手 / 条件选行").OnClick(func() { store.OpenTranslationAssistant() })
				m.Separator()
				m.Item("ASS 样式管理 / 脚本属性").OnClick(func() {
					store.LoadStyleToEditor(store.StyleSelectedName.Peek())
					store.StyleModalOpen.Set(true)
				})
				m.Item("收集并打包工程字体").OnClick(func() { _, _ = store.ExportCollectedFonts("exports/fonts_pack", false) })
				m.Item("Lua Automation 4 宏").OnClick(func() { store.LuaModalOpen.Set(true) })
				m.Separator()
				m.Item("工作区布局定制").OnClick(func() { store.Layout.ModalOpen.Set(true) })
				m.Item("快捷键速查").Shortcut(0, mui.KeyF1).OnClick(func() { store.HelpModalOpen.Set(true) })
			}).Tooltip("精简高效工具菜单（更多命令按 Ctrl+K 极速搜索）").Style(StyleFlatBtn)
			mui.Button("Ctrl K").
				Tooltip("全局命令面板 (Ctrl+K)").
				Style(StyleFlatBtn).
				OnClick(func() { store.CommandState.Open.Set(true) })
			mui.Button("保存").Tooltip("保存工程  Ctrl+S").Style(StyleGhostBtn).OnClick(func() { store.SaveFromUI(false) })
			mui.Button("导出").Tooltip("批量导出  Ctrl+Shift+E").Style(StyleAccentBtn).OnClick(store.OpenBatchExportModal)
		})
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
				mui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(ColSuccess))
				mui.Text(func() string {
					msg := []rune(store.ToastText.Get())
					if len(msg) > 66 {
						return string(msg[:65]) + "…"
					}
					return string(msg)
				}).Style(s.FontSize(11), s.TextColor(ColTextMuted))
			})
		})

		mui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			mui.Text(func() string {
				rep := store.SUPReport.Get()
				if rep == nil {
					return "母版待校验"
				}
				if rep.Passed {
					return fmt.Sprintf("母版通过 · %d kbps", rep.PeakBitrateKbps)
				}
				return fmt.Sprintf("母版 %d 项告警 · %d kbps", len(rep.Issues), rep.PeakBitrateKbps)
			}).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(ColTextMuted))

			VSep()
			mui.Button("布局").Tooltip("自定义拖拽与面板方向").Style(StyleFlatBtn).OnClick(func() { store.Layout.ModalOpen.Set(true) })
			mui.Button("快捷键").Tooltip("查看快捷键速查表 (F1)").Style(StyleFlatBtn).OnClick(func() { store.HelpModalOpen.Set(true) })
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
