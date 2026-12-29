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

		DialogHeader("中英 / 双语自动识别、对齐与合并", func() {
			Pill("自动识语种 · 漂移补偿 · 1:N 对齐", ColAccent)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.BilingualModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Text("目标双语排版预设（中文纯白微描边 · 外语亮土黄 #F2C96B 微描边）").Style(StyleSectionLabel)
			mui.Segmented(store.BilingualPreset, "上中下英", "上中下日", "上英下中", "上日下中", "上中下外").Label("双语预设")

			mui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Wrap(true)).Children(func() {
				mui.Checkbox(store.BilingAutoShift, "自动检测并补偿时间轴漂移 (±15s)")
				mui.Checkbox(store.BilingSnapPrimary, "副语种起止时间贴齐主中文字幕")
				mui.Checkbox(store.BilingInlineMode, "合并为单行 \\N 字幕（不选则生成双轨独立样式）")
			})
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text("第二份外语 / 中文字幕（支持 .srt / .ass / .vtt / .lrc，留空则自动合并当前工程内多语种行）").Style(StyleSectionLabel)
			})
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				mui.Text("文件路径").Style(StyleMuted)
				mui.TextInput(store.BilingFileB).
					Placeholder("输入英文/日文或中文字幕文件路径（如 en.srt），或下方直接粘贴文本…").
					Style(StyleInput, s.Grow(1))
				mui.Button("浏览…").Tooltip("从电脑选择第二份字幕文件").Style(StyleFlatBtn).OnClick(func() { store.BrowseOpenBilingualSecond() })
			})
			mui.TextArea(store.BilingPasteB).
				Placeholder("也可直接粘贴第二份 SRT / ASS / VTT 字幕内容，引擎将自动识别中/外语顺序并按时间重叠对齐合并…").
				Style(StyleInput, s.Width(s.Fill), s.Height(130), s.Font("monospace"), s.FontSize(12))
		})

		DialogFooter(s.SpaceBetween, func() {
			mui.Button("仅对齐当前工程内双语行").Style(StyleGhostBtn).OnClick(func() {
				store.MergeBilingualInCurrentDoc()
				store.BilingualModalOpen.Set(false)
			})
			mui.Row().Style(s.Gap(8)).Children(func() {
				mui.Button("取消").Style(StyleGhostBtn).OnClick(func() { store.BilingualModalOpen.Set(false) })
				mui.Button("✨ 自动识别并对齐合并").Style(StyleAccentBtn).OnClick(func() {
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

		DialogHeader("智能断句、对白标点规范与字幕圈实用小工具", func() {
			mui.Dynamic(func() {
				n := len(store.TextIssues.Get())
				if n == 0 {
					Pill("文本规范全绿", ColSuccess)
				} else {
					Pill(fmt.Sprintf("检出 %d 项可优化", n), ColWarning)
				}
			})
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.PolishModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Text("字幕圈高频文本处理规则（自动保护所有 ASS {...} 特效标签、时间 10:30 与小数 3.14）").Style(StyleSectionLabel)

			mui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
				mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					mui.Checkbox(store.PolishPunctSpace, "中文对白去标点改空格（逗号/句号改空格，去行尾句号）")
					mui.Checkbox(store.PolishDropExclaim, "极简风格：连感叹号 ！ 也改空格（仅留问号 ？）")
					mui.Checkbox(store.PolishPangu, "盘古之白：中英文/数字间自动补空格（保护 15px）")
					mui.Checkbox(store.PolishSDH, "清洗 SDH 听障与音效标注（[MUSIC] / (sighs) / 角色名:）")
				})
				mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					mui.Checkbox(store.PolishDualSpeaker, "双人对话规范破折号（>> / - → 「— 」）")
					mui.Checkbox(store.PolishWidthEllip, "全角字母数字转半角 · 省略号统一 … · 合并重复标点")
					mui.Checkbox(store.PolishAutoBreak, "智能语义自动断行（\\N 居中平衡，不劈裂英文词）")
					mui.Checkbox(store.PolishAutoSplit, "超长对白自动拆成两条字幕（按字数分配时间轴）")
				})
			})
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(12), s.Gap(8)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
				mui.Column().Style(s.Grow(1)).Children(func() {
					sliderRow("中文单行字数上限 (双语推荐 16)", store.PolishMaxZH, 10, 26, "%.0f 字")
				})
				mui.Column().Style(s.Grow(1)).Children(func() {
					sliderRow("英文单行字符上限 (推荐 42)", store.PolishMaxEN, 28, 60, "%.0f 字符")
				})
			})
		})
		HairlineH()

		// Live diagnostic preview of top text issues found in the active script
		mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(10), s.Gap(6)).Children(func() {
			mui.Text("当前工程自动检查报告").Style(StyleSectionLabel)
			mui.Dynamic(func() {
				issues := store.TextIssues.Get()
				if len(issues) == 0 {
					mui.Text("✓ 当前字幕未检出冗余标点、超长未断句、缺失盘古之白或 SDH 残留。").Style(s.FontSize(12), s.TextColor(ColSuccess))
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
					mui.Textf("…另有 %d 项待优化，点击下方按钮可一键事务级整理（支持 Ctrl+Z 撤销）", len(issues)-limit).Style(StyleMuted)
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
				mui.Button("✨ 一键整理全文").Style(StyleAccentBtn).OnClick(func() {
					store.RunTextPolish(false)
					store.PolishModalOpen.Set(false)
				})
			})
		})
	})
}

// suppress unused import if ass is referenced dynamically
var _ = ass.LangZH
