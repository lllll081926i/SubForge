// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
	"github.com/subforge/subforge/internal/pgs"
)

// 界面与 MCP 共用导出选项和结果。
type (
	BatchExportOptions = pgs.BatchExportOptions
	BatchExportItem    = pgs.BatchExportItem
	BatchExportReport  = pgs.BatchExportReport
)

// RunBatchExport executes multi-format/multi-resolution/multi-style batch export using SubForge's
// built-in pure-Go TrueType/VSFilterMod renderer.
func RunBatchExport(srcDoc *ass.Document, opts BatchExportOptions) (*BatchExportReport, error) {
	factory := func(w, h int) (pgs.FrameRenderer, func()) {
		r := media.NewASSRenderer(w, h)
		r.SetFilterMode(opts.FilterMode)
		return r, func() { _ = r.Close() }
	}
	return pgs.RunBatchExport(srcDoc, factory, opts)
}

// RunBatchExportFromModal executes one-click multi-format/multi-resolution/multi-style export
// using the Store's reactive BatchExport signals.
func (s *Store) RunBatchExportFromModal() (*BatchExportReport, error) {
	s.FlushActiveEdit()
	var styles []string
	if s.BatchStyleCurrent.Peek() {
		styles = append(styles, "current")
	}
	if s.BatchStyleZHEn.Peek() {
		styles = append(styles, "zh_top_en_bot")
	}
	if s.BatchStyleZHJa.Peek() {
		styles = append(styles, "zh_top_ja_bot")
	}
	if s.BatchStyleZHOnly.Peek() {
		styles = append(styles, "zh_only")
	}
	if len(styles) == 0 {
		styles = []string{"current"}
	}

	base := strings.TrimSuffix(filepath.Base(s.ProjectTitle.Peek()), filepath.Ext(s.ProjectTitle.Peek()))
	if base == "" {
		base = "subforge_sub"
	}
	outDir := strings.TrimSpace(s.BatchOutDir.Peek())
	if outDir == "" {
		outDir = filepath.Join("exports", "batch_release")
	}

	rep, err := RunBatchExport(s.Doc, BatchExportOptions{
		FilterMode:         s.Renderer.FilterMode(),
		OutDir:             outDir,
		BaseName:           base,
		ExportASS:          s.BatchFmtASS.Peek(),
		ExportSUP:          s.BatchFmtSUP.Peek(),
		ExportSRT:          s.BatchFmtSRT.Peek(),
		ExportVTT:          s.BatchFmtVTT.Peek(),
		Res720p:            s.BatchRes720p.Peek(),
		Res1080p:           s.BatchRes1080p.Peek(),
		Res4K:              s.BatchRes4K.Peek(),
		RangeSDR:           s.BatchRangeSDR.Peek(),
		RangeHDR:           s.BatchRangeHDR.Peek(),
		HDRScale:           s.SUPHDRScale.Peek() / 100.0,
		StyleVariants:      styles,
		IncludeTraditional: s.BatchIncludeTC.Peek(),
		SRTKeepHTML:        s.IOKeepHTML.Peek(),
		SRTMergeBilingual:  s.IOMergeBiling.Peek(),
		SRTUTF8BOM:         s.IOUTF8BOM.Peek(),
		SRT16x9SafeWrap:    true,
	})
	if err != nil {
		s.Notify("一键多格式导出失败: " + err.Error())
		return nil, err
	}
	s.BatchLastSummary.Set(fmt.Sprintf("✓ 已生成 %d 个字幕文件至 %s（SRT 已强制 16:9 规范）", rep.TotalFiles, rep.OutDir))
	s.Notify(fmt.Sprintf("✓ 一键多格式批量导出完成：共 %d 个文件 → %s", rep.TotalFiles, rep.OutDir))
	s.ShowNativeToast("批量多格式导出完成", fmt.Sprintf("已生成 %d 个文件（720p/1080p/4K · 16:9 SRT）→ %s", rep.TotalFiles, rep.OutDir), "", false)
	return rep, nil
}
