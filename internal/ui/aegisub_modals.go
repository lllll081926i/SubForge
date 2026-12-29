// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
)

// layoutConfigDialog lets users pick curated layout presets, swap panes left/right or top/bottom,
// collapse panes, switch compact/comfortable density, and save/reset their personal workspace layout.
func layoutConfigDialog(store *app.Store) {
	mui.Dialog(store.Layout.ModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(620))

		DialogHeader("工作区布局定制 · 所有分隔线支持鼠标拖拽与双击还原", func() {
			Pill("自动记忆习惯", ColSuccess)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() {
				_ = store.Layout.Save()
				store.Layout.ModalOpen.Set(false)
			})
		})

		// 5 Curated Presets (flat section)
		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Text("一键布局预设").Style(StyleSectionLabel)
			presets := []struct {
				id, label string
			}{
				{"classic", "经典布局"},
				{"swapped", "左右互换"},
				{"grid_top", "字幕表置顶"},
				{"audio_focus", "纯打轴聚焦"},
				{"cinema", "影院大屏"},
			}
			mui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
				for _, p := range presets {
					item := p
					mui.Dynamic(func() {
						st := StyleGhostBtn
						if store.Layout.Preset.Get() == item.id {
							st = StyleAccentBtn
						}
						mui.Button(item.label).Style(st).OnClick(func() {
							store.ApplyLayoutPreset(item.id)
						})
					})
				}
			})
		})
		HairlineH()

		// Custom orientation & visibility toggles (flat 2-column section separated by HairlineV)
		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Text("自由面板方向与显示控制").Style(StyleSectionLabel)
			mui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
				mui.Column().Style(s.Grow(1), s.Gap(8)).Children(func() {
					mui.Switch(store.Layout.TimingSwapLR, "打轴区：视频与波形左右互换")
					mui.Switch(store.Layout.TimingSwapTB, "打轴区：字幕表与音视频上下翻转")
					mui.Switch(store.Layout.HideVideo, "折叠视频预览面板")
					mui.Switch(store.Layout.HideAudio, "折叠音频波形面板")
				})
				HairlineV()
				mui.Column().Style(s.Grow(1), s.Gap(8)).Children(func() {
					mui.Switch(store.Layout.TypesetSwapLR, "排版区：画布与 FX 栏左右互换")
					mui.Switch(store.Layout.HideFXPanel, "折叠右侧 FX 工坊面板")
					mui.Switch(store.Layout.CompactDensity, "启用紧凑信息密度 (Compact)")
					mui.Text(func() string {
						return fmt.Sprintf("当前比例: 上下 %.0f%% · 左右 %.0f%%",
							store.Layout.TimingTopPct.Get(), store.Layout.TimingLeftPct.Get())
					}).Style(StyleMono)
				})
			})
		})

		DialogFooter(s.SpaceBetween, func() {
			mui.Button("↺ 重置默认布局").Style(StyleWarnBtn).OnClick(func() {
				store.ResetLayout()
			})
			mui.Button("💾 保存个人布局习惯").Style(StyleAccentBtn).OnClick(func() {
				_ = store.Layout.Save()
				store.Notify("✓ 已保存个人工作区布局至 .subforge_layout.json")
				store.Layout.ModalOpen.Set(false)
			})
		})
	})
}

// shiftTimesDialog implements Aegisub's iconic Shift Times dialog (Ctrl+I).
func shiftTimesDialog(store *app.Store) {
	mui.Dialog(store.ShiftModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(540))

		DialogHeader("批量时间轴偏移 · Shift Times (Ctrl+I)", func() {
			Pill("时间 / 帧双模式", ColAccent)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.ShiftModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				mui.Text("偏移毫秒 (ms)").Style(StyleMuted)
				mui.TextInput(store.ShiftDeltaMS).Style(StyleMonoInput, s.Width(100))
				mui.Text("或按帧数 (非0优先)").Style(StyleMuted)
				mui.TextInput(store.ShiftDeltaFrames).Style(StyleMonoInput, s.Width(80))
			})
			mui.Switch(store.ShiftBackward, "向前提前 (Backward / 负偏移)")
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text("作用行范围").Style(StyleMuted)
				mui.Row().Style(s.Gap(4)).Children(func() {
					for _, m := range []struct{ id, lbl string }{
						{"all", "全部行"}, {"selected", "仅选中行"}, {"selection_onward", "选中行及之后"},
					} {
						opt := m
						mui.Dynamic(func() {
							st := StyleGhostBtn
							if store.ShiftSelMode.Get() == opt.id {
								st = StyleAccentBtn
							}
							mui.Button(opt.lbl).Style(st).OnClick(func() { store.ShiftSelMode.Set(opt.id) })
						})
					}
				})
			})

			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text("影响边界").Style(StyleMuted)
				mui.Row().Style(s.Gap(4)).Children(func() {
					for _, m := range []struct{ id, lbl string }{
						{"both", "起点与终点"}, {"start_only", "仅起点"}, {"end_only", "仅终点"},
					} {
						opt := m
						mui.Dynamic(func() {
							st := StyleGhostBtn
							if store.ShiftBoundMode.Get() == opt.id {
								st = StyleAccentBtn
							}
							mui.Button(opt.lbl).Style(st).OnClick(func() { store.ShiftBoundMode.Set(opt.id) })
						})
					}
				})
			})
		})

		DialogFooter(s.End, func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() { store.ShiftModalOpen.Set(false) })
			mui.Button("⏱ 执行时间偏移").Style(StyleAccentBtn).OnClick(func() {
				store.RunShiftTimes()
				store.ShiftModalOpen.Set(false)
			})
		})
	})
}

// tppDialog implements Aegisub's 3-stage Timing Post-Processor (Lead-in/out + Adjacent + Keyframe Snap).
func tppDialog(store *app.Store) {
	mui.Dialog(store.TPPModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(580))

		DialogHeader("Aegisub 时间轴后处理 · Timing Post-Processor", func() {
			Pill("字幕组标准收尾", ColPurple)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.TPPModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Switch(store.TPPEnableLead, "1. 启用前导 / 后延缓冲 (Lead-in / Lead-out)")
			sliderRow("前导提前 Lead-in", store.TPPLeadIn, 0, 300, "%.0f ms")
			sliderRow("后延留白 Lead-out", store.TPPLeadOut, 0, 500, "%.0f ms")
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Switch(store.TPPEnableGap, "2. 自动桥接相邻小间隙 (Make Adjacent Continuous)")
			sliderRow("最大桥接间隙", store.TPPGap, 0, 800, "%.0f ms")
			sliderRow("桥接偏向 (0=延后前句, 1=提前后句)", store.TPPBias, 0, 1, "%.2f")
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Switch(store.TPPEnableKF, "3. 场景切镜关键帧吸附 (Keyframe Snapping)")
			sliderRow("关键帧前阈值", store.TPPKFBefore, 0, 400, "%.0f ms")
			sliderRow("关键帧后阈值", store.TPPKFAfter, 0, 400, "%.0f ms")
		})

		DialogFooter(s.End, func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() { store.TPPModalOpen.Set(false) })
			mui.Button("⚡ 执行时间轴后处理").Style(StyleAccentBtn).OnClick(func() {
				store.RunTimingPostProcessor()
				store.TPPModalOpen.Set(false)
			})
		})
	})
}

// selectLinesDialog implements Aegisub's conditional batch line selector (Regex / Duration / CPS / Comments).
func selectLinesDialog(store *app.Store) {
	mui.Dialog(store.SelectModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(560))

		DialogHeader("按条件批量选行 · Select Lines", func() {
			Pill("正则 / 时长 / CPS", ColAccent)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.SelectModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Text("匹配关键词或正则表达式 (留空则仅按时长/CPS筛选)").Style(StyleSectionLabel)
			mui.TextInput(store.SelectPattern).Style(StyleMonoInput, s.Width(s.Fill))
			mui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				mui.Switch(store.SelectRegex, "正则 Regex")
				mui.Switch(store.SelectOnlyComments, "仅匹配注释行")
			})
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				mui.Text("最大时长≤(ms,0不限)").Style(StyleMuted)
				mui.TextInput(store.SelectMaxDurMS).Style(StyleMonoInput, s.Width(76))
				mui.Text("最小 CPS≥(0不限)").Style(StyleMuted)
				mui.TextInput(store.SelectMinCPS).Style(StyleMonoInput, s.Width(76))
			})
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text("选区运算").Style(StyleMuted)
				mui.Row().Style(s.Gap(4)).Children(func() {
					for _, act := range []struct{ id, lbl string }{
						{"set", "新建"}, {"add", "追加"}, {"subtract", "排除"}, {"invert", "反选"},
					} {
						opt := act
						mui.Dynamic(func() {
							st := StyleGhostBtn
							if store.SelectAction.Get() == opt.id {
								st = StyleAccentBtn
							}
							mui.Button(opt.lbl).Style(st).OnClick(func() { store.SelectAction.Set(opt.id) })
						})
					}
				})
			})
		})

		DialogFooter(s.End, func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() { store.SelectModalOpen.Set(false) })
			mui.Button("🎯 立即筛选选中").Style(StyleAccentBtn).OnClick(func() {
				_, _ = store.RunSelectLines()
				store.SelectModalOpen.Set(false)
			})
		})
	})
}

// translationAssistantDialog implements Aegisub's iconic line-by-line Translation Assistant.
func translationAssistantDialog(store *app.Store) {
	mui.Dialog(store.TransModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(600))

		DialogHeader("逐行翻译助手 · Translation Assistant", func() {
			Pill("自动保留 ASS 标签", ColSuccess)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.TransModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(4), s.Background(ColAccentSoft)).Children(func() {
			mui.Text("当前行原文").Style(StyleSectionLabel)
			mui.Text(store.TransOriginal).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(ColText))
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Text("输入译文（提交后自动保留原行开头特效标签并跳至下一行）").Style(StyleSectionLabel)
			mui.TextArea(store.TransDraft).Style(
				StyleInput,
				s.Width(s.Fill),
				s.Height(84),
				s.Padding(8),
				s.FontSize(13),
			)
			mui.Switch(store.TransKeepBilingual, "输出双语字幕 (译文\\N原文)")
		})

		DialogFooter(s.SpaceBetween, func() {
			mui.Row().Style(s.Gap(6)).Children(func() {
				mui.Button("◀ 上一行").Style(StyleGhostBtn).OnClick(func() {
					store.SelectRelativeEvent(-1)
					store.OpenTranslationAssistant()
				})
				mui.Button("▶ 跳过下一行").Style(StyleGhostBtn).OnClick(func() {
					store.SelectRelativeEvent(1)
					store.OpenTranslationAssistant()
				})
			})
			mui.Button("↵ 提交译文并下一行").Style(StyleAccentBtn).OnClick(func() {
				store.CommitTranslationAndNext()
			})
		})
	})
}
