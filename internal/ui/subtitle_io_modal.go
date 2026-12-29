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

		mui.Watch(store.IOTargetFmt.Get, func(_, _ int) { store.RefreshConvertPreview() })
		mui.Watch(store.IOKeepHTML.Get, func(_, _ bool) { store.RefreshConvertPreview() })
		mui.Watch(store.IOMergeBiling.Get, func(_, _ bool) { store.RefreshConvertPreview() })

		DialogHeader("字幕导入 / 格式互转与一键多规格导出", func() {
			mui.Segmented(store.IOActiveMode, "导入与单文件互转", "一键多格式批量导出").Label("导入导出模式")
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.IOModalOpen.Set(false) })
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
		mui.Text("导入字幕（自动识别 ASS / SSA / SRT / WebVTT / LRC 及 UTF-8 / UTF-16 编码）").Style(StyleSectionLabel)
		mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			mui.TextInput(store.IOImportPath).Style(StyleMonoInput, s.Grow(1))
			mui.Button("浏览…").Tooltip("打开系统文件选择框").Style(StyleFlatBtn).OnClick(func() {
				store.BrowseOpenSubtitle()
				store.IOModalOpen.Set(false)
			})
			mui.Button("打开导入").Style(StyleGhostBtn).OnClick(func() {
				if _, _, err := store.ImportSubtitleFromFile(store.IOImportPath.Peek()); err == nil {
					store.IOModalOpen.Set(false)
				}
			})
		})
		mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Stretch)).Children(func() {
			mui.TextArea(store.IOPasteText).Style(
				StyleMonoInput,
				s.Grow(1),
				s.Height(60),
				s.Padding(8),
				s.FontSize(11),
			)
			mui.Button("粘贴导入").Style(StyleGhostBtn).OnClick(func() {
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
			mui.Text("单文件格式互转（SRT 始终按标准 16:9 比例安全折行输出）").Style(StyleSectionLabel)
			mui.Segmented(store.IOTargetFmt, "ASS", "SRT (16:9)", "WebVTT", "LRC", "TXT").Label("目标格式")
		})

		mui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
			mui.Checkbox(store.IOKeepHTML, "保留基础样式 (<i>/<b>/<u>)")
			mui.Checkbox(store.IOMergeBiling, "合并同时段双语行")
			mui.Checkbox(store.IOUTF8BOM, "UTF-8 BOM (兼容剪映/PR)")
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
			mui.Text("输出路径").Style(StyleMuted)
			mui.TextInput(store.IOExportPath).Style(StyleMonoInput, s.Grow(1))
			mui.Button("浏览…").Tooltip("选择保存位置").Style(StyleFlatBtn).OnClick(func() { store.BrowseSaveExportSubtitle() })
		})
	})

	DialogFooter(s.SpaceBetween, func() {
		mui.Row().Style(s.Gap(6)).Children(func() {
			mui.Button("💿 直接导出 .sup…").Tooltip("将当前字幕渲染并导出为 Blu-ray PGS .sup 文件").Style(StyleGhostBtn).OnClick(func() {
				store.IOModalOpen.Set(false)
				store.BrowseExportSUP(false)
			})
			mui.Button("📦 多规格批量导出 →").Tooltip("一次生成 720p / 1080p / 4K · ASS / SUP / 16:9 SRT").Style(StyleFlatBtn).OnClick(func() {
				store.IOActiveMode.Set(1)
			})
		})
		mui.Row().Style(s.Gap(8)).Children(func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() { store.IOModalOpen.Set(false) })
			mui.Button("导出转换文件").Style(StyleAccentBtn).OnClick(func() {
				if _, err := store.ExportCurrentSubtitleFromModal(); err == nil {
					store.IOModalOpen.Set(false)
				}
			})
		})
	})
}

func batchExportSheetBody(store *app.Store) {
	mui.Column().Style(s.Width(s.Fill), s.PaddingX(20), s.PaddingY(14), s.Gap(10)).Children(func() {
		// Formats (clean 2x2 aligned grid)
		mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			mui.Text("1. 导出格式").Style(StyleSectionLabel)
			Pill("SRT 始终按标准 16:9 比例制作（不随分辨率重复）", ColAccent)
		})
		mui.Row().Style(s.Width(s.Fill), s.Gap(24)).Children(func() {
			mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
				mui.Checkbox(store.BatchFmtASS, "ASS 矢量特效字幕")
				mui.Checkbox(store.BatchFmtSUP, "Blu-ray .sup 图形字幕 (大金过水)")
			})
			mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
				mui.Checkbox(store.BatchFmtSRT, "SRT 通用字幕 (恒定 16:9)")
				mui.Checkbox(store.BatchFmtVTT, "WebVTT 网页字幕 (16:9)")
			})
		})
	})
	HairlineH()

	mui.Column().Style(s.Width(s.Fill), s.PaddingX(20), s.PaddingY(12), s.Gap(10)).Children(func() {
		mui.Text("2. 目标分辨率（自动等比缩放 ASS 字号/坐标 & 渲染对应画幅 .sup）").Style(StyleSectionLabel)
		mui.Row().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
			mui.Checkbox(store.BatchRes720p, "720p HD (1280×720)")
			mui.Checkbox(store.BatchRes1080p, "1080p FHD (1920×1080)")
			mui.Checkbox(store.BatchRes4K, "4K UHD (3840×2160)")
		})
	})
	HairlineH()

	mui.Column().Style(s.Width(s.Fill), s.PaddingX(20), s.PaddingY(12), s.Gap(10)).Children(func() {
		mui.Text("3. 样式模板、动态范围与简繁版本").Style(StyleSectionLabel)
		mui.Row().Style(s.Width(s.Fill), s.Gap(24)).Children(func() {
			mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
				mui.Checkbox(store.BatchStyleCurrent, "当前工程样式")
				mui.Checkbox(store.BatchStyleZHEn, "上中下英 (中白+英亮土黄)")
			})
			mui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
				mui.Checkbox(store.BatchStyleZHJa, "上中下日 (中白+日亮土黄)")
				mui.Checkbox(store.BatchStyleZHOnly, "纯中文单语精简版")
			})
		})
		mui.Row().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
			mui.Checkbox(store.BatchRangeSDR, "SDR BT.709 (100%)")
			mui.Checkbox(store.BatchRangeHDR, "HDR10 BT.2020 (203nit 压暗)")
			mui.Checkbox(store.BatchIncludeTC, "同步导出繁体 (_TC)")
		})
	})
	HairlineH()

	mui.Column().Style(s.Width(s.Fill), s.PaddingX(20), s.PaddingY(12), s.Gap(8)).Children(func() {
		mui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			mui.Text("输出目录").Style(StyleMuted)
			mui.TextInput(store.BatchOutDir).Style(StyleMonoInput, s.Grow(1))
		})
		mui.Dynamic(func() {
			if store.ExportBusy.Get() {
				mui.ProgressBar(store.ExportProgress).Style(s.Width(s.Fill), s.Height(6), s.Radius(3))
				mui.Text(store.ExportProgressText).Style(s.FontSize(11), s.TextColor(ColAccent))
				return
			}
			est := estimateBatchFileCount(store)
			mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				mui.Text(store.BatchLastSummary.Get()).Style(s.FontSize(11), s.TextColor(ColTextMuted))
				Pill(fmt.Sprintf("预计输出 %d 个文件", est), ColSuccess)
			})
		})
	})

	DialogFooter(s.SpaceBetween, func() {
		mui.Button("← 返回单文件导入/互转").Style(StyleFlatBtn).OnClick(func() { store.IOActiveMode.Set(0) })
		mui.Row().Style(s.Gap(8)).Children(func() {
			mui.Button("取消").Style(StyleGhostBtn).OnClick(func() { store.IOModalOpen.Set(false) })
			mui.Dynamic(func() {
				if store.ExportBusy.Get() {
					mui.Button("正在后台导出…").Style(StyleGhostBtn)
				} else {
					mui.Button("🚀 一键导出全部规格").Style(StyleAccentBtn).OnClick(func() {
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
