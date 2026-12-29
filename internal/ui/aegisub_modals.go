// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
)

// layoutConfigDialog lets users pick curated layout presets, swap panes left/right or top/bottom,
// collapse panes, switch compact/comfortable density, and save/reset their personal workspace layout.
func layoutConfigDialog(store *app.Store) {
	mui.Dialog(store.Layout.ModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(620))

		DialogHeader("工作区布局", func() {
			Pill("拖动分隔线调整，双击还原", ColSuccess)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() {
				_ = store.Layout.Save()
				store.Layout.ModalOpen.Set(false)
			})
		})

		// 5 Curated Presets (flat section)
		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Text("常用布局").Style(StyleSectionLabel)
			presets := []struct {
				id, label string
			}{
				{"classic", "经典布局"},
				{"swapped", "左右互换"},
				{"grid_top", "字幕表置顶"},
				{"audio_focus", "专注打轴"},
				{"cinema", "大画面"},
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
			mui.Text("面板位置与显示").Style(StyleSectionLabel)
			mui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
				mui.Column().Style(s.Grow(1), s.Gap(8)).Children(func() {
					mui.Switch(store.Layout.TimingSwapLR, "交换视频和波形的位置")
					mui.Switch(store.Layout.TimingSwapTB, "把字幕列表放在上方")
					mui.Switch(store.Layout.HideVideo, "隐藏视频")
					mui.Switch(store.Layout.HideAudio, "隐藏波形")
				})
				HairlineV()
				mui.Column().Style(s.Grow(1), s.Gap(8)).Children(func() {
					mui.Switch(store.Layout.TypesetSwapLR, "交换画布和工具栏的位置")
					mui.Switch(store.Layout.HideFXPanel, "隐藏排版工具栏")
					mui.Switch(store.Layout.CompactDensity, "紧凑布局")
					mui.Text(func() string {
						return fmt.Sprintf("当前比例: 上下 %.0f%% · 左右 %.0f%%",
							store.Layout.TimingTopPct.Get(), store.Layout.TimingLeftPct.Get())
					}).Style(StyleMono)
				})
			})
		})

		DialogFooter(s.SpaceBetween, func() {
			mui.Button("恢复默认").Style(StyleWarnBtn).OnClick(func() {
				store.ResetLayout()
			})
			mui.Button("保存布局").Style(StyleAccentBtn).OnClick(func() {
				if err := store.Layout.Save(); err != nil {
					store.Notify("无法保存布局 · " + err.Error())
					return
				}
				store.Notify("已保存布局")
				store.Layout.ModalOpen.Set(false)
			})
		})
	})
}

// shiftTimesDialog implements Aegisub's iconic Shift Times dialog (Ctrl+I).
func shiftTimesDialog(store *app.Store) {
	mui.Dialog(store.ShiftModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(540))

		DialogHeader("调整字幕时间", func() {
			Pill("Ctrl+I", ColAccent)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.ShiftModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				mui.Text("偏移量").Style(StyleMuted)
				mui.TextInput(store.ShiftAmount).Style(StyleMonoInput, s.Width(88))
				mui.Segmented(store.ShiftUnit, "毫秒", "帧").Label("时间单位")
				mui.Box().Style(s.Grow(1))
				for _, item := range []struct {
					name     string
					backward bool
				}{{"提前", true}, {"延后", false}} {
					mui.Dynamic(func() {
						style := StyleGhostBtn
						if store.ShiftBackward.Get() == item.backward {
							style = StyleAccentBtn
						}
						mui.Button(item.name).Style(style).OnClick(func() { store.ShiftBackward.Set(item.backward) })
					})
				}
			})
			mui.Dynamic(func() {
				if !store.ValidShiftAmount() {
					mui.Text("输入大于零的整数").Style(StyleMuted)
				}
			})
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text("调整范围").Style(StyleMuted)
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
				mui.Text("调整时间点").Style(StyleMuted)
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
			mui.Button("应用偏移").Style(StyleAccentBtn).OnClick(func() {
				if store.RunShiftTimes() > 0 {
					store.ShiftModalOpen.Set(false)
				}
			})
		})
	})
}

// tppDialog implements Aegisub's 3-stage Timing Post-Processor (Lead-in/out + Adjacent + Keyframe Snap).
func tppDialog(store *app.Store) {
	mui.Dialog(store.TPPModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(580))

		DialogHeader("微调时间轴", func() {
			Pill("对齐画面和对白", ColPurple)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.TPPModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Switch(store.TPPEnableLead, "延长显示时间")
			sliderRow("提前开始", store.TPPLeadIn, 0, 300, "%.0f ms")
			sliderRow("延后结束", store.TPPLeadOut, 0, 500, "%.0f ms")
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Switch(store.TPPEnableGap, "消除相邻字幕间的短暂停顿")
			sliderRow("最长间隔", store.TPPGap, 0, 800, "%.0f ms")
			sliderRow("延长前句 ← 分配比例 → 提前后句", store.TPPBias, 0, 1, "%.2f")
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Switch(store.TPPEnableKF, "对齐到镜头切换处")
			sliderRow("关键帧前", store.TPPKFBefore, 0, 400, "%.0f ms")
			sliderRow("关键帧后", store.TPPKFAfter, 0, 400, "%.0f ms")
		})

		DialogFooter(s.End, func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() { store.TPPModalOpen.Set(false) })
			mui.Button("应用调整").Style(StyleAccentBtn).OnClick(func() {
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

		DialogHeader("按条件选行", func() {
			Pill("按内容、时长或语速筛选", ColAccent)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.SelectModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Text("包含文字（可留空）").Style(StyleSectionLabel)
			mui.TextInput(store.SelectPattern).Style(StyleMonoInput, s.Width(s.Fill))
			mui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				mui.Switch(store.SelectRegex, "正则表达式")
				mui.Switch(store.SelectOnlyComments, "仅匹配注释行")
			})
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				mui.Text("最长时长（毫秒，0 不限）").Style(StyleMuted)
				mui.TextInput(store.SelectMaxDurMS).Style(StyleMonoInput, s.Width(76))
				mui.Text("最低语速（字/秒，0 不限）").Style(StyleMuted)
				mui.TextInput(store.SelectMinCPS).Style(StyleMonoInput, s.Width(76))
			})
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text("选择方式").Style(StyleMuted)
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
			mui.Button("选中匹配行").Style(StyleAccentBtn).OnClick(func() {
				if _, err := store.RunSelectLines(); err == nil {
					store.SelectModalOpen.Set(false)
				}
			})
		})
	})
}

// translationAssistantDialog implements Aegisub's iconic line-by-line Translation Assistant.
func translationAssistantDialog(store *app.Store) {
	mui.Dialog(store.TransModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(600))

		DialogHeader("逐行翻译", func() {
			Pill("保留行首样式", ColSuccess)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.TransModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(4), s.Background(ColAccentSoft)).Children(func() {
			mui.Text("当前行原文").Style(StyleSectionLabel)
			mui.Text(store.TransOriginal).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(ColText))
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Text("译文").Style(StyleSectionLabel)
			mui.TextArea(store.TransDraft).Style(
				StyleInput,
				s.Width(s.Fill),
				s.Height(84),
				s.Padding(8),
				s.FontSize(13),
			)
			mui.Switch(store.TransKeepBilingual, "保留原文，放在译文下方")
		})

		DialogFooter(s.SpaceBetween, func() {
			mui.Row().Style(s.Gap(6)).Children(func() {
				mui.Button("上一行").Style(StyleGhostBtn).OnClick(func() {
					store.SelectRelativeEvent(-1)
					store.OpenTranslationAssistant()
				})
				mui.Button("跳过").Style(StyleGhostBtn).OnClick(func() {
					store.SelectRelativeEvent(1)
					store.OpenTranslationAssistant()
				})
			})
			mui.Button("确认并继续").Disabled(func() bool { return strings.TrimSpace(store.TransDraft.Get()) == "" }).Style(StyleAccentBtn).OnClick(func() {
				store.CommitTranslationAndNext()
			})
		})
	})
}
