// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ass"
)

// styleManagerDialog renders the native ASS Style Manager modal (font, size, outline, shadow,
// bold/italic, and 1-9 numpad alignment grid) backed by undoable Store transactions.
func styleManagerDialog(store *app.Store) {
	mui.Dialog(store.StyleModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(620))

		DialogHeader("ASS 样式管理器 · Style Manager", func() {
			Pill("事务可撤销", ColAccent)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() {
				store.StyleModalOpen.Set(false)
			})
		})

		// Existing styles quick switcher + fansub presets
		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text("快速套用字幕组双语预设").Style(StyleSectionLabel)
				mui.Row().Style(s.Gap(4)).Children(func() {
					mui.Button("上中下英").Style(StyleFlatBtn).OnClick(func() { store.ApplyBilingualStylePreset(ass.PresetZHTopENBot) })
					mui.Button("上中下日").Style(StyleFlatBtn).OnClick(func() { store.ApplyBilingualStylePreset(ass.PresetZHTopJABot) })
					mui.Button("中白微描边").Style(StyleFlatBtn).OnClick(func() {
						store.StylePrimaryColor.Set(ass.ColorZHWhiteASS)
						store.StyleOutlineColor.Set(ass.ColorSubtleOutline)
						store.StyleOutline.Set(1.6)
						store.StyleShadow.Set(0.7)
					})
					mui.Button("外语亮土黄").Style(StyleFlatBtn).OnClick(func() {
						store.StylePrimaryColor.Set(ass.ColorForeignOchreASS)
						store.StyleOutlineColor.Set(ass.ColorSubtleOutline)
						store.StyleOutline.Set(1.4)
						store.StyleShadow.Set(0.6)
					})
				})
			})
			mui.Text("选择已有样式或输入新样式名").Style(StyleSectionLabel)
			mui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
				mui.Dynamic(func() {
					_ = store.DocVersion.Get()
					active := store.StyleSelectedName.Get()
					for _, st := range store.Doc.Styles {
						name := st.Name
						btnStyle := StyleGhostBtn
						if name == active {
							btnStyle = StyleAccentBtn
						}
						mui.Button(name).Style(btnStyle).OnClick(func() {
							store.LoadStyleToEditor(name)
						})
					}
				})
			})
			mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				mui.Text("样式名").Style(StyleMuted)
				mui.TextInput(store.StyleSelectedName).Style(StyleInput, s.Grow(1))
				mui.Text("字体").Style(StyleMuted)
				mui.TextInput(store.StyleFontName).Style(StyleInput, s.Grow(1))
			})
		})
		HairlineH()

		// Typography metrics, Scale, Spacing & Bold/Italic
		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
			sliderRow("字号 (Fontsize)", store.StyleFontSize, 16, 140, "%.1f px")
			sliderRow("描边宽度 (Outline)", store.StyleOutline, 0, 12, "%.2f px")
			sliderRow("阴影深度 (Shadow)", store.StyleShadow, 0, 12, "%.2f px")
			mui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				mui.Column().Style(s.Grow(1)).Children(func() {
					sliderRow("横向缩放 ScaleX", store.StyleScaleX, 50, 200, "%.0f%%")
				})
				mui.Column().Style(s.Grow(1)).Children(func() {
					sliderRow("字距 Spacing", store.StyleSpacing, -10, 20, "%.1f")
				})
			})
			mui.Watch(store.StylePrimaryCol.Get, func(c, _ s.Color) {
				hex := app.StyleToASSColor(c)
				if store.StylePrimaryColor.Peek() != hex {
					store.StylePrimaryColor.Set(hex)
				}
			})
			mui.Watch(store.StylePrimaryColor.Get, func(hex, _ string) {
				c := app.ASSColorToStyle(hex)
				if store.StylePrimaryCol.Peek() != c {
					store.StylePrimaryCol.Set(c)
				}
			})
			mui.Watch(store.StyleOutlineCol.Get, func(c, _ s.Color) {
				hex := app.StyleToASSColor(c)
				if store.StyleOutlineColor.Peek() != hex {
					store.StyleOutlineColor.Set(hex)
				}
			})
			mui.Watch(store.StyleOutlineColor.Get, func(hex, _ string) {
				c := app.ASSColorToStyle(hex)
				if store.StyleOutlineCol.Peek() != c {
					store.StyleOutlineCol.Set(c)
				}
			})
			mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				mui.Text("主色").Style(StyleMuted)
				mui.ColorWell(store.StylePrimaryCol).Label("主色选择器").Tooltip("点击打开原生拾色器")
				mui.TextInput(store.StylePrimaryColor).Style(StyleMonoInput, s.Width(104))
				mui.Text("描边色").Style(StyleMuted)
				mui.ColorWell(store.StyleOutlineCol).Label("描边色选择器").Tooltip("点击打开原生拾色器")
				mui.TextInput(store.StyleOutlineColor).Style(StyleMonoInput, s.Width(104))
				mui.Checkbox(store.StyleBold, "粗体")
				mui.Checkbox(store.StyleItalic, "斜体")
			})

			mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					mui.Text("边框:").Style(StyleMuted)
					for _, bs := range []struct {
						val   int
						label string
					}{{1, "1 描边阴影"}, {3, "3 逐行底盒"}, {4, "4 整行黑框"}} {
						opt := bs
						mui.Dynamic(func() {
							st := StyleGhostBtn
							if store.StyleBorderStyle.Get() == opt.val {
								st = StyleAccentBtn
							}
							mui.Button(opt.label).Style(st).OnClick(func() { store.StyleBorderStyle.Set(opt.val) })
						})
					}
				})
				mui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					mui.Text("编码:").Style(StyleMuted)
					for _, enc := range []struct {
						val   int
						label string
					}{{1, "1 默认"}, {-1, "-1 RTL"}} {
						opt := enc
						mui.Dynamic(func() {
							st := StyleGhostBtn
							if store.StyleEncoding.Get() == opt.val {
								st = StyleAccentBtn
							}
							mui.Button(opt.label).Style(st).OnClick(func() { store.StyleEncoding.Set(opt.val) })
						})
					}
				})
			})
		})
		HairlineH()

		// 1-9 Numpad Alignment Grid (ASS \an1..\an9)
		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(6)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				mui.Text("对齐锚点九宫格 (ASS \\an1–\\an9)").Style(StyleSectionLabel)
				mui.Text(func() string {
					return fmt.Sprintf("当前: \\an%d", store.StyleAlignment.Get())
				}).Style(StyleMono)
			})
			rows := [3][3]int{{7, 8, 9}, {4, 5, 6}, {1, 2, 3}}
			labels := map[int]string{
				7: "7 左上", 8: "8 中上", 9: "9 右上",
				4: "4 左中", 5: "5 正中", 6: "6 右中",
				1: "1 左下", 2: "2 中下", 3: "3 右下",
			}
			for _, row := range rows {
				r := row
				mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					for _, num := range r {
						n := num
						mui.Dynamic(func() {
							st := StyleGhostBtn
							if store.StyleAlignment.Get() == n {
								st = StyleAccentBtn
							}
							mui.Button(labels[n]).Style(st, s.Grow(1)).OnClick(func() {
								store.StyleAlignment.Set(n)
							})
						})
					}
				})
			}
		})

		DialogFooter(s.End, func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() {
				store.StyleModalOpen.Set(false)
			})
			mui.Button("保存样式").Style(StyleAccentBtn).OnClick(func() {
				store.SaveStyleFromEditor()
				store.StyleModalOpen.Set(false)
			})
		})
	})
}

// scriptPropertiesDialog edits Aegisub 3.5.0 PlayRes / LayoutRes / YCbCr Matrix headers
// and provides 2-Point Proportional Linear Retiming.
func scriptPropertiesDialog(store *app.Store) {
	mui.Dialog(store.ScriptModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(600))

		DialogHeader("脚本属性 (PlayRes / LayoutRes / 色彩矩阵) & 两点线性对轴", func() {
			Pill("Aegisub 3.5 规范", ColAccent)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() {
				store.ScriptModalOpen.Set(false)
			})
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				mui.Text("脚本分辨率与 YCbCr 色彩矩阵").Style(StyleSectionLabel)
				mui.Button("一键同步片源参数").Style(StyleAccentBtn).OnClick(func() {
					store.SyncScriptHeadersWithVideo()
				})
			})
			mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				mui.Text("PlayRes:").Style(StyleMuted)
				mui.TextInput(store.ScriptPlayResX).Style(StyleMonoInput, s.Width(76))
				mui.Text("×").Style(StyleMuted)
				mui.TextInput(store.ScriptPlayResY).Style(StyleMonoInput, s.Width(76))
				mui.Text("LayoutRes:").Style(StyleMuted)
				mui.TextInput(store.ScriptLayoutResX).Style(StyleMonoInput, s.Width(76))
				mui.Text("×").Style(StyleMuted)
				mui.TextInput(store.ScriptLayoutResY).Style(StyleMonoInput, s.Width(76))
			})
			mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text("YCbCr Matrix").Style(StyleMuted)
				mui.Select(store.ScriptYCbCrMatrix, []string{"TV.709", "PC.709", "TV.2020", "TV.601", "PC.601", "None"}).Label("色彩矩阵")
				mui.Row().Style(s.Gap(6)).Children(func() {
					mui.Button("重采样坐标/字号").Style(StyleWarnBtn).OnClick(func() {
						store.RunResampleResolution()
					})
					mui.Button("仅保存头").Style(StyleAccentBtn).OnClick(func() {
						store.SaveScriptPropertiesFromEditor()
					})
				})
			})
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Text("两点比例线性拉伸对轴 (适配 PAL 25↔23.976fps / 整体漂移字幕)").Style(StyleSectionLabel)
			mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				mui.Text("原首行:").Style(StyleMuted)
				mui.TextInput(store.RetimeSrcStart).Style(StyleMonoInput, s.Grow(1))
				mui.Text("原末行:").Style(StyleMuted)
				mui.TextInput(store.RetimeSrcEnd).Style(StyleMonoInput, s.Grow(1))
			})
			mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				mui.Text("目标首行:").Style(StyleMuted)
				mui.TextInput(store.RetimeDstStart).Style(StyleMonoInput, s.Grow(1))
				mui.Text("目标末行:").Style(StyleMuted)
				mui.TextInput(store.RetimeDstEnd).Style(StyleMonoInput, s.Grow(1))
			})
		})

		DialogFooter(s.SpaceBetween, func() {
			mui.Button("清理 0ms 幽灵行 / AI 碎轴").Style(StyleGhostBtn).OnClick(func() {
				store.CleanAITimings()
			})
			mui.Button("执行两点比例拉伸").Style(StyleAccentBtn).OnClick(func() {
				if _, err := store.ApplyLinearStretchFromInputs(); err != nil {
					store.Notify("线性拉伸失败: " + err.Error())
				}
			})
		})
	})
}

// findReplaceDialog renders the scope-aware Regex Find & Replace modal (Text-Only / Tags-Only / All).
func findReplaceDialog(store *app.Store) {
	mui.Dialog(store.FindModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(560))

		DialogHeader("正则查找与作用域替换 · Find & Replace", func() {
			Pill("保护 ASS 标签", ColSuccess)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() {
				store.FindModalOpen.Set(false)
			})
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Text("查找内容 (支持 Go/RE2 正则表达式)").Style(StyleSectionLabel)
			mui.TextInput(store.FindQuery).Style(StyleMonoInput, s.Width(s.Fill))

			mui.Text("替换为 (正则模式支持 $1 / ${name} 捕获组)").Style(StyleSectionLabel)
			mui.TextInput(store.FindReplacement).Style(StyleMonoInput, s.Width(s.Fill))

			mui.Switch(store.FindRegex, "启用正则表达式 (Regex)")

			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				mui.Text("替换作用域").Style(StyleMuted)
				mui.Row().Style(s.Gap(6)).Children(func() {
					scopes := []struct {
						id    string
						label string
					}{
						{"text", "仅正文 (保护标签)"},
						{"tags", "仅 ASS 标签"},
						{"all", "全部内容"},
					}
					for _, sc := range scopes {
						item := sc
						mui.Dynamic(func() {
							st := StyleGhostBtn
							if store.FindScope.Get() == item.id {
								st = StyleAccentBtn
							}
							mui.Button(item.label).Style(st).OnClick(func() {
								store.FindScope.Set(item.id)
							})
						})
					}
				})
			})
		})

		DialogFooter(s.End, func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() {
				store.FindModalOpen.Set(false)
			})
			mui.Button("全部替换").Style(StyleAccentBtn).OnClick(func() {
				_, _, _ = store.RunFindReplace()
			})
		})
	})
}

// shortcutsHelpDialog provides a clean, scannable 1-page keyboard & mouse cheatsheet (F1).
func shortcutsHelpDialog(store *app.Store) {
	mui.Dialog(store.HelpModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(680))

		DialogHeader("快捷键与鼠标手势速查 · 极简顺手工作流", func() {
			Pill("F1 随时唤出", ColAccent)
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() {
				store.HelpModalOpen.Set(false)
			})
		})

		mui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
			mui.Column().Style(s.Grow(1), s.Padding(16), s.Gap(6)).Children(func() {
				mui.Text("打轴、播放与视频画面").Style(StyleSectionLabel)
				mui.Text("Space / 单击画面 播放 / 暂停 (音画同步)\nAlt + ← / →    后退 / 前进 1 帧\nAlt + ↑ / ↓    切换上一行 / 下一行\nCtrl + [ / ]   当前帧中点设为起点 / 终点\nQ / W / E / R  经典 Aegisub 片段试听\n滚轮(画面/波形) 丝滑缩放画面 / 波形时间窗\n波形拖拽       左键拖起止边 / 右键定终点\n多轨时间轴     拖主体平移 / 拖左右边裁剪").Style(StyleMono)
			})
			HairlineV()
			mui.Column().Style(s.Grow(1), s.Padding(16), s.Gap(6)).Children(func() {
				mui.Text("编辑、导出与全局导航").Style(StyleSectionLabel)
				mui.Text("Ctrl + 1/2/3/4     秒切 4 大工作区\nCtrl + S / Shift+A 保存 / 另存工程\nCtrl + N / Enter   新建行 / 确认下一行\nCtrl + B / D / J   切分 / 复制 / 合并行\nCtrl + L / I       黑边 / 偏移\nCtrl + /           切换注释\nCtrl + Z / Y       撤销 / 重做 (含 Shift+Z)\nCtrl + O           打开字幕\nCtrl + Shift + O   打开视频\nCtrl + Q           退出工作台\nCtrl + Shift + E   一键多格式批量导出\nCtrl + Shift + S   直接导出 .sup 字幕\nCtrl + F / H / K   搜索 / 替换 / 命令面板").Style(StyleMono)
			})
		})
	})
}
