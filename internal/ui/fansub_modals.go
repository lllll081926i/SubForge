// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ass"
)

// bilingualMergeDialog provides automatic language detection (ZH/EN/JA/KO), global time-offset
// compensation, 1:N cue overlap alignment, and one-click bilingual merge (dual-track or inline \N).
func bilingualMergeDialog(store *app.Store) {
	mui.Dialog(store.BilingualModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(660))

		DialogHeader("合并双语字幕", func() {
			Pill("按时间对齐两种语言", ColAccent)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.BilingualModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Text("字幕顺序").Style(StyleSectionLabel)
			mui.Segmented(store.BilingualPreset, "上中下英", "上中下日", "上英下中", "上日下中", "上中下外").Label("双语预设")

			mui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Wrap(true)).Children(func() {
				mui.Checkbox(store.BilingAutoShift, "自动校准时间差（最多 15 秒）")
				mui.Checkbox(store.BilingSnapPrimary, "以中文字幕的时间为准")
				mui.Checkbox(store.BilingInlineMode, "把两种语言放在同一条字幕里")
			})
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text("第二份字幕（留空则使用当前文件中的双语字幕）").Style(StyleSectionLabel)
			})
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				mui.Text("文件路径").Style(StyleMuted)
				mui.TextInput(store.BilingFileB).
					Placeholder("选择字幕文件或输入路径").
					Style(StyleInput, s.Grow(1))
				mui.Button("浏览…").Tooltip("选择第二份字幕").Style(StyleFlatBtn).OnClick(func() { store.BrowseOpenBilingualSecond() })
			})
			mui.TextArea(store.BilingPasteB).
				Placeholder("也可以在这里粘贴字幕内容").
				Style(StyleInput, s.Width(s.Fill), s.Height(130), s.Font("monospace"), s.FontSize(12))
		})

		DialogFooter(s.SpaceBetween, func() {
			mui.Button("只对齐当前字幕").Style(StyleGhostBtn).OnClick(func() {
				store.MergeBilingualInCurrentDoc()
				store.BilingualModalOpen.Set(false)
			})
			mui.Row().Style(s.Gap(8)).Children(func() {
				mui.Button("取消").Style(StyleGhostBtn).OnClick(func() { store.BilingualModalOpen.Set(false) })
				mui.Button("对齐并合并").Style(StyleAccentBtn).OnClick(func() {
					if _, err := store.MergeBilingualWithSecondSource(); err == nil {
						store.BilingualModalOpen.Set(false)
					}
				})
			})
		})
	})
}

// textPolishDialog exposes real Chinese & bilingual fansubbing text micro-tools:
// dialogue punctuation-to-space, Pangu CJK/Latin spacing, SDH removal, dual-speaker dashes,
// width/ellipsis normalization, smart semantic auto line-break (\N), overlong cue split, S2T/T2S, and text QC.
func textPolishDialog(store *app.Store) {
	mui.Dialog(store.PolishModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(680))

		DialogHeader("整理字幕", func() {
			mui.Dynamic(func() {
				n := len(store.TextIssues.Get())
				if n == 0 {
					Pill("未发现问题", ColSuccess)
				} else {
					Pill(fmt.Sprintf("%d 项建议", n), ColWarning)
				}
			})
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.PolishModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Text("选择要调整的内容").Style(StyleSectionLabel)

			mui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
				mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					mui.Checkbox(store.PolishPunctSpace, "把中文逗号和句号换成空格，去掉行尾句号")
					mui.Checkbox(store.PolishDropExclaim, "同时去掉感叹号")
					mui.Checkbox(store.PolishPangu, "在中文与英文、数字之间加空格")
					mui.Checkbox(store.PolishSDH, "去掉音效和说话人标注")
				})
				mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					mui.Checkbox(store.PolishDualSpeaker, "统一双人对白的破折号")
					mui.Checkbox(store.PolishWidthEllip, "统一半角字母、数字和标点")
					mui.Checkbox(store.PolishAutoBreak, "自动换行，保留完整的英文单词")
					mui.Checkbox(store.PolishAutoSplit, "把长句拆成两条字幕，按字数分配时间")
				})
			})
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(12), s.Gap(8)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
				mui.Column().Style(s.Grow(1)).Children(func() {
					sliderRow("中文每行最多", store.PolishMaxZH, 10, 26, "%.0f 字")
				})
				mui.Column().Style(s.Grow(1)).Children(func() {
					sliderRow("英文每行最多", store.PolishMaxEN, 28, 60, "%.0f 字符")
				})
			})
		})
		HairlineH()

		// Live diagnostic preview of top text issues found in the active script
		mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(10), s.Gap(6)).Children(func() {
			mui.Text("检查结果").Style(StyleSectionLabel)
			mui.Dynamic(func() {
				issues := store.TextIssues.Get()
				if len(issues) == 0 {
					mui.Text("未发现需要整理的内容").Style(s.FontSize(12), s.TextColor(ColSuccess))
					return
				}
				limit := min(4, len(issues))
				for i := 0; i < limit; i++ {
					it := issues[i]
					col := ColWarning
					if it.Severity == "tip" {
						col = ColAccent
					}
					mui.Row().Style(
						s.Width(s.Fill),
						s.PaddingX(10),
						s.PaddingY(5),
						s.Background(col.Alpha(0.07)),
						s.Radius(5),
						s.Align(s.Center),
						s.Justify(s.SpaceBetween),
						s.Gap(8),
					).Children(func() {
						mui.Text(it.Title).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(col))
						mui.Text(it.Detail).Style(s.FontSize(11), s.TextColor(ColTextMuted))
					})
				}
				if len(issues) > limit {
					mui.Textf("还有 %d 项建议", len(issues)-limit).Style(StyleMuted)
				}
			})
		})

		DialogFooter(s.SpaceBetween, func() {
			mui.Row().Style(s.Gap(6)).Children(func() {
				mui.Button("去标点改空格").Style(StyleFlatBtn).OnClick(func() {
					store.QuickDialoguePunctToSpace()
				})
				mui.Button("智能断句").Style(StyleFlatBtn).OnClick(func() {
					store.QuickAutoBreakLines()
				})
				VSep()
				mui.Button("简→繁").Tooltip("简体转繁体中文（保留 ASS 标签与两岸词表）").Style(StyleFlatBtn).OnClick(func() {
					store.ConvertZHScript(true)
				})
				mui.Button("繁→简").Tooltip("繁体转简体中文（保留 ASS 标签与两岸词表）").Style(StyleFlatBtn).OnClick(func() {
					store.ConvertZHScript(false)
				})
			})
			mui.Row().Style(s.Gap(8)).Children(func() {
				mui.Button("仅处理选中行").Style(StyleGhostBtn).OnClick(func() {
					store.RunTextPolish(true)
					store.PolishModalOpen.Set(false)
				})
				mui.Button("应用整理").Style(StyleAccentBtn).OnClick(func() {
					store.RunTextPolish(false)
					store.PolishModalOpen.Set(false)
				})
			})
		})
	})
}

// suppress unused import if ass is referenced dynamically
var _ = ass.LangZH
