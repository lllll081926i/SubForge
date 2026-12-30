// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
)

// importConvertDialog provides a unified, streamlined sheet with 2 tabs:
//  0. 导入与单文件互转 (ASS / SSA / SRT 16:9 / WebVTT / LRC / TXT)
//  1. 一键多格式/多分辨率/多样式批量导出 (720p / 1080p / 4K · ASS / SUP / 恒定16:9 SRT / VTT · SDR/HDR10 · 简/繁)
func importConvertDialog(store *app.Store) {
	mui.Dialog(store.IOModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(710))

		mui.Watch(store.IOActiveMode.Get, func(mode, _ int) {
			if mode == 0 {
				store.RefreshConvertPreview()
			}
		})
		mui.Watch(store.IOTargetFmt.Get, func(_, _ int) { store.RefreshConvertPreview() })
		mui.Watch(store.IOUTF8BOM.Get, func(_, _ bool) { store.RefreshConvertPreview() })
		mui.Watch(store.IOKeepHTML.Get, func(_, _ bool) { store.RefreshConvertPreview() })
		mui.Watch(store.IOMergeBiling.Get, func(_, _ bool) { store.RefreshConvertPreview() })

		DialogHeader("导入和导出", func() {
			segments(store.IOActiveMode, "单个文件", "批量导出").Label("导入导出模式")
			iconButton("x", "关闭").OnClick(func() { store.IOModalOpen.Set(false) })
		})

		mui.Dynamic(func() {
			if store.IOActiveMode.Get() == 1 {
				batchExportSheetBody(store)
				return
			}
			singleImportConvertBody(store)
		})
	})
}

func singleImportConvertBody(store *app.Store) {
	// Section 1: Import from File or Pasted Text (auto-detects UTF-8/UTF-16 BOM & format)
	mui.Column().Style(s.Width(s.Fill), s.PaddingX(20), s.PaddingY(14), s.Gap(10)).Children(func() {
		mui.Text("打开字幕文件或粘贴字幕内容").Style(StyleSectionLabel)
		mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			mui.TextInput(store.IOImportPath).Placeholder("字幕文件路径").Style(StyleMonoInput, s.Grow(1))
			mui.Button("浏览…").Tooltip("选择字幕文件").Style(StyleFlatBtn).OnClick(func() {
				store.BrowseSubtitleForImport()
			})
			mui.Button("打开文件").Style(StyleGhostBtn).OnClick(func() {
				if store.IOImportPath.Peek() == "" {
					store.BrowseSubtitleForImport()
					return
				}
				if _, _, err := store.ImportSubtitleFromFile(store.IOImportPath.Peek()); err == nil {
					store.IOModalOpen.Set(false)
				}
			})
		})
		mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Stretch)).Children(func() {
			mui.TextArea(store.IOPasteText).Placeholder("在这里粘贴带时间的字幕").Style(
				StyleMonoInput,
				s.Grow(1),
				s.Height(60),
				s.Padding(8),
				s.FontSize(11),
			)
			mui.Button("导入文本").Style(StyleGhostBtn).OnClick(func() {
				if _, _, err := store.ImportSubtitleFromText(store.IOPasteText.Peek()); err == nil {
					store.IOPasteText.Set("")
					store.IOModalOpen.Set(false)
				}
			})
		})
	})
	HairlineH()

	// Section 2: Export & Bidirectional Conversion (Current Project -> Target Format)
	mui.Column().Style(s.Width(s.Fill), s.PaddingX(20), s.PaddingY(14), s.Gap(10)).Children(func() {
		mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			mui.Text("导出当前字幕").Style(StyleSectionLabel)
			segments(store.IOTargetFmt, "ASS", "SRT", "WebVTT", "LRC", "TXT").Label("目标格式")
		})

		mui.Dynamic(func() {
			if f := store.IOTargetFmt.Get(); f != 1 && f != 2 {
				return
			}
			mui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
				mui.Checkbox(store.IOKeepHTML, "保留粗体、斜体和下划线")
				mui.Checkbox(store.IOMergeBiling, "合并同时段双语行")
				mui.Checkbox(store.IOUTF8BOM, "写入 UTF-8 BOM")
			})
		})

		// Live Conversion Preview
		mui.Box().Style(
			s.Width(s.Fill),
			s.Height(108),
			s.Background(ColWaveCanvas),
			s.BorderColor(ColBorder),
			s.BorderWidth(1),
			s.Radius(6),
			s.Padding(10),
			s.Overflow(s.Scroll),
		).Children(func() {
			mui.Text(store.IOPreviewText).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(ColText))
		})

		mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			mui.Text("保存到").Style(StyleMuted)
			mui.TextInput(store.IOExportPath).Style(StyleMonoInput, s.Grow(1))
			mui.Button("浏览…").Tooltip("选择保存位置").Style(StyleFlatBtn).OnClick(func() { store.BrowseSaveExportSubtitle() })
		})
	})

	DialogFooter(s.SpaceBetween, func() {
		mui.Row().Style(s.Gap(6)).Children(func() {
			mui.Button("导出蓝光字幕…").Tooltip("保存为 SUP 图形字幕").Style(StyleGhostBtn).OnClick(func() {
				store.IOModalOpen.Set(false)
				store.BrowseExportSUP(false)
			})
			mui.Button("批量导出").Tooltip("同时导出多种格式和分辨率").Style(StyleFlatBtn).OnClick(func() {
				store.IOActiveMode.Set(1)
			})
		})
		mui.Row().Style(s.Gap(8)).Children(func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() { store.IOModalOpen.Set(false) })
			mui.Button("导出文件").Style(StyleAccentBtn).OnClick(func() {
				if _, err := store.ExportCurrentSubtitleFromModal(); err == nil {
					store.IOModalOpen.Set(false)
				}
			})
		})
	})
}

func batchExportSheetBody(store *app.Store) {
	mui.Column().Style(s.Width(s.Fill), s.PaddingX(20), s.PaddingY(14), s.Gap(10)).Children(func() {
		mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			mui.Text("输出方案").Style(StyleSectionLabel)
			mui.TextInput(store.BatchProfileName).Placeholder("方案名称").Style(StyleMonoInput, s.Width(150))
			mui.Button("保存方案").Tooltip("保存当前批量导出选择").Style(StyleGhostBtn).OnClick(func() {
				if err := store.SaveExportProfile(); err != nil {
					store.Notify(err.Error())
				} else {
					store.Notify("已保存输出方案 · " + store.BatchProfileName.Peek())
				}
			})
			menuButton("加载方案", func(m *mui.Menu) {
				profiles := store.ExportProfiles.Peek()
				if len(profiles) == 0 {
					m.Item("还没有保存的方案")
					return
				}
				for _, profile := range profiles {
					p := profile
					m.Item(p.Name).OnClick(func() { store.ApplyExportProfile(p); store.Notify("已加载输出方案 · " + p.Name) })
				}
			}).Style(StyleFlatBtn)
		})
		HairlineH()
		// Formats (clean 2x2 aligned grid)
		mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			mui.Text("文件格式").Style(StyleSectionLabel)
			Pill("SRT 和 WebVTT 不区分分辨率", ColAccent)
		})
		mui.Row().Style(s.Width(s.Fill), s.Gap(24)).Children(func() {
			mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
				mui.Checkbox(store.BatchFmtASS, "ASS 样式字幕")
				mui.Checkbox(store.BatchFmtSUP, "SUP 蓝光字幕")
			})
			mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
				mui.Checkbox(store.BatchFmtSRT, "SRT 通用字幕")
				mui.Checkbox(store.BatchFmtVTT, "WebVTT 网页字幕")
			})
		})
	})
	HairlineH()

	mui.Column().Style(s.Width(s.Fill), s.PaddingX(20), s.PaddingY(12), s.Gap(10)).Children(func() {
		mui.Text("分辨率").Style(StyleSectionLabel)
		mui.Row().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
			mui.Checkbox(store.BatchRes720p, "720p HD (1280×720)")
			mui.Checkbox(store.BatchRes1080p, "1080p FHD (1920×1080)")
			mui.Checkbox(store.BatchRes4K, "4K UHD (3840×2160)")
		})
	})
	HairlineH()

	mui.Column().Style(s.Width(s.Fill), s.PaddingX(20), s.PaddingY(12), s.Gap(10)).Children(func() {
		mui.Text("字幕版本").Style(StyleSectionLabel)
		mui.Row().Style(s.Width(s.Fill), s.Gap(24)).Children(func() {
			mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
				mui.Checkbox(store.BatchStyleCurrent, "当前样式")
				mui.Checkbox(store.BatchStyleZHEn, "中文在上，英语在下")
			})
			mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
				mui.Checkbox(store.BatchStyleZHJa, "中文在上，日语在下")
				mui.Checkbox(store.BatchStyleZHOnly, "仅中文")
			})
		})
		mui.Row().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
			mui.Checkbox(store.BatchRangeSDR, "SDR")
			mui.Checkbox(store.BatchRangeHDR, "HDR10")
			mui.Checkbox(store.BatchIncludeTC, "另存一份繁体版")
		})
	})
	HairlineH()

	mui.Column().Style(s.Width(s.Fill), s.PaddingX(20), s.PaddingY(12), s.Gap(8)).Children(func() {
		mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			mui.Text("保存到").Style(StyleMuted)
			mui.TextInput(store.BatchOutDir).Style(StyleMonoInput, s.Grow(1))
			mui.Button("选择文件夹…").Style(StyleGhostBtn).OnClick(func() {
				if store.ChooseExportFolder != nil {
					store.ChooseExportFolder()
				}
			})
		})
		mui.Dynamic(func() {
			if store.ExportBusy.Get() {
				mui.ProgressBar(store.ExportProgress).Style(s.Width(s.Fill), s.Height(6), s.Radius(3))
				mui.Text(store.ExportProgressText).Style(s.FontSize(11), s.TextColor(ColAccent))
				mui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
					for _, task := range store.BatchTasks.Get() {
						color := ColTextMuted
						if task.Status == "执行中" {
							color = ColAccent
						}
						if task.Status == "失败" {
							color = ColDanger
						}
						mui.Text(task.Status+" · "+task.Name).Style(s.FontSize(10), s.TextColor(color), s.NoWrap(true))
					}
				})
				return
			}
			est := estimateBatchFileCount(store)
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text(store.BatchLastSummary.Get()).Style(s.FontSize(11), s.TextColor(ColTextMuted))
				Pill(fmt.Sprintf("预计输出 %d 个文件", est), ColSuccess)
			})
			if len(store.BatchTasks.Get()) > 0 {
				mui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
					for _, task := range store.BatchTasks.Get() {
						color := ColTextMuted
						if task.Status == "失败" {
							color = ColDanger
						}
						mui.Text(task.Status+" · "+task.Name).Style(s.FontSize(10), s.TextColor(color), s.NoWrap(true))
					}
				})
			}
		})
	})

	DialogFooter(s.SpaceBetween, func() {
		mui.Button("返回单个文件").Style(StyleFlatBtn).OnClick(func() { store.IOActiveMode.Set(0) })
		mui.Row().Style(s.Gap(8)).Children(func() {
			mui.Dynamic(func() {
				if store.ExportBusy.Get() {
					mui.Button("取消导出").Style(StyleWarnBtn).OnClick(store.CancelBatchExport)
					return
				}
				mui.Button("关闭").Style(StyleGhostBtn).OnClick(func() { store.IOModalOpen.Set(false) })
			})
			mui.Dynamic(func() {
				if store.ExportBusy.Get() {
					mui.Text("正在导出…").Style(StyleMuted)
				} else {
					if estimateBatchFileCount(store) == 0 {
						mui.Text("选择一种文件格式").Style(StyleMuted)
						return
					}
					mui.Button("开始导出").Style(StyleAccentBtn).OnClick(func() {
						store.StartBatchExportAsync()
					})
				}
			})
		})
	})
}

func estimateBatchFileCount(store *app.Store) int {
	styles := 0
	if store.BatchStyleCurrent.Get() {
		styles++
	}
	if store.BatchStyleZHEn.Get() {
		styles++
	}
	if store.BatchStyleZHJa.Get() {
		styles++
	}
	if store.BatchStyleZHOnly.Get() {
		styles++
	}
	if styles == 0 {
		styles = 1
	}
	scripts := 1
	if store.BatchIncludeTC.Get() {
		scripts = 2
	}
	resCount := 0
	if store.BatchRes720p.Get() {
		resCount++
	}
	if store.BatchRes1080p.Get() {
		resCount++
	}
	if store.BatchRes4K.Get() {
		resCount++
	}
	if resCount == 0 {
		resCount = 1
	}
	ranges := 0
	if store.BatchRangeSDR.Get() {
		ranges++
	}
	if store.BatchRangeHDR.Get() {
		ranges++
	}
	if ranges == 0 {
		ranges = 1
	}
	total := 0
	if store.BatchFmtSRT.Get() {
		total += styles * scripts
	}
	if store.BatchFmtVTT.Get() {
		total += styles * scripts
	}
	if store.BatchFmtASS.Get() {
		total += styles * scripts * ranges * resCount
	}
	if store.BatchFmtSUP.Get() {
		total += styles * scripts * ranges * resCount
	}
	return total
}
