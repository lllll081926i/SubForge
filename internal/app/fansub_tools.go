// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/fx"
)

func (s *Store) customTemplatePath() string {
	dir := s.DataDir
	if dir == "" {
		dir = ResolveAppDataDir()
	}
	return filepath.Join(dir, "templates.json")
}

func (s *Store) persistCustomTemplateLib() {
	lib := &ass.CustomTemplateLibrary{
		Templates:        s.CustomTemplates.Peek(),
		CustomPreviewTxt: s.CustomPreviewTxt.Peek(),
	}
	_ = lib.Save(s.customTemplatePath())
}

// FindCustomTemplate looks up a saved user template by ID.
func (s *Store) FindCustomTemplate(id string) (ass.CustomTemplate, bool) {
	for _, t := range s.CustomTemplates.Peek() {
		if t.ID == id {
			return t, true
		}
	}
	return ass.CustomTemplate{}, false
}

// CaptureSelectionAsCustomTemplate captures the currently selected subtitle line(s)' style,
// ASS/VSFilterMod tags, and detected multi-language text as a persistent CustomTemplate.
func (s *Store) CaptureSelectionAsCustomTemplate() (ass.CustomTemplate, error) {
	s.FlushActiveEdit()
	sel := s.ActiveTargetIDs()
	name := strings.TrimSpace(s.CustomTplName.Peek())
	tpl, err := ass.CaptureCustomTemplateFromSelection(s.Doc, sel, name, "")
	if err != nil {
		s.Notify("保存自定义模板失败: " + err.Error())
		return ass.CustomTemplate{}, err
	}
	list := append([]ass.CustomTemplate{tpl}, s.CustomTemplates.Peek()...)
	s.CustomTemplates.Set(list)
	s.CustomTplName.Set("")
	// Also sync any captured languages into custom preview text slots
	if len(tpl.SampleByLang) > 0 {
		cur := copyLangMap(s.CustomPreviewTxt.Peek())
		for k, v := range tpl.SampleByLang {
			if strings.TrimSpace(v) != "" {
				cur[k] = v
			}
		}
		s.CustomPreviewTxt.Set(cur)
	}
	s.persistCustomTemplateLib()
	s.PreviewTemplate("custom:" + tpl.ID)
	s.Notify(fmt.Sprintf("✓ 已保存自定义模板「%s」并自动捕获所选语种预览文本", tpl.Name))
	return tpl, nil
}

// AddSelectedLanguagesToCustomPreviewText extracts all detected languages (中文/英文/日文/韩文/外语)
// from the currently selected subtitle lines and stores them as custom preview texts for the live preview stage.
func (s *Store) AddSelectedLanguagesToCustomPreviewText() int {
	s.FlushActiveEdit()
	sel := s.ActiveTargetIDs()
	captured := ass.CaptureSelectedLanguages(s.Doc, sel)
	if len(captured) == 0 {
		s.Notify("未在选中行中检测到有效文本")
		return 0
	}
	merged := copyLangMap(s.CustomPreviewTxt.Peek())
	var langs []string
	for _, k := range []string{"zh", "en", "ja", "ko", "other"} {
		if v := strings.TrimSpace(captured[k]); v != "" {
			merged[k] = v
			langs = append(langs, ass.LangDisplayName(ass.LangCode(k)))
		}
	}
	s.CustomPreviewTxt.Set(merged)
	s.persistCustomTemplateLib()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 已将当前选中行的 %s 添加为自定义预览文本", strings.Join(langs, " + ")))
	return len(langs)
}

// ClearCustomPreviewText resets custom preview text back to built-in demo sentences.
func (s *Store) ClearCustomPreviewText() {
	s.CustomPreviewTxt.Set(map[string]string{})
	s.persistCustomTemplateLib()
	s.RefreshVideoFrame()
	s.Notify("已清除自定义预览文本，恢复内置示例")
}

// DeleteCustomTemplate removes a saved custom template by ID.
func (s *Store) DeleteCustomTemplate(id string) {
	old := s.CustomTemplates.Peek()
	out := make([]ass.CustomTemplate, 0, len(old))
	for _, t := range old {
		if t.ID != id {
			out = append(out, t)
		}
	}
	s.CustomTemplates.Set(out)
	if s.PreviewPresetKey.Peek() == "custom:"+id {
		s.PreviewPresetKey.Set("")
	}
	s.persistCustomTemplateLib()
	s.RefreshVideoFrame()
	s.Notify("已删除自定义模板")
}

// ApplyCustomTemplate applies a saved CustomTemplate to all active/selected subtitle lines.
func (s *Store) ApplyCustomTemplate(id string) int {
	tpl, ok := s.FindCustomTemplate(id)
	if !ok {
		return 0
	}
	s.FlushActiveEdit()
	sel := s.ActiveTargetIDs()
	var n int
	_ = s.History.Commit(s.Doc, "应用自定义模板: "+tpl.Name, func(d *ass.Document) error {
		n = ass.ApplyCustomTemplateToEvents(d, sel, tpl)
		return nil
	})
	s.PreviewPresetKey.Set("")
	if _, ev := s.Doc.FindEventByID(s.SelectedID.Peek()); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 已将自定义模板「%s」应用至 %d 行字幕", tpl.Name, n))
	return n
}

// MergeBilingualInCurrentDoc automatically detects separate Chinese and English/Japanese/foreign
// lines inside the current document, aligns them by timestamp overlap/offset, and merges them.
func (s *Store) MergeBilingualInCurrentDoc() ass.BilingualMergeReport {
	s.FlushActiveEdit()
	opts := ass.BilingualMergeOptions{
		LayoutPreset:    s.ActiveBilingualPreset(),
		InlineMode:      s.BilingInlineMode.Peek(),
		AutoShiftOffset: s.BilingAutoShift.Peek(),
		KeepUnmatched:   true,
		SnapToPrimary:   s.BilingSnapPrimary.Peek(),
		RangeMode:       s.ActiveSubRangeMode(),
		HDRLumaScale:    s.SUPHDRScale.Peek() / 100.0,
	}
	var rep ass.BilingualMergeReport
	_ = s.History.Commit(s.Doc, "当前工程中英/双语自动对齐合并", func(d *ass.Document) error {
		rep = ass.MergeInDocumentBilingual(d, opts)
		return nil
	})
	s.reconcileSelectionAfterHistory()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 双语自动对齐完成：%s + %s · 匹配 %d 组（漂移补偿 %+dms）",
		ass.LangDisplayName(rep.PrimaryLang), ass.LangDisplayName(rep.SecondaryLang), rep.MatchedPairs, rep.EstimatedShiftMS))
	return rep
}

// MergeBilingualWithSecondSource loads a second subtitle file (or pasted SRT/ASS/VTT/LRC text),
// automatically detects which is Chinese and which is foreign, estimates time offset, aligns cues,
// and merges into the active document inside one undoable transaction.
func (s *Store) MergeBilingualWithSecondSource() (ass.BilingualMergeReport, error) {
	s.FlushActiveEdit()
	var secondDoc *ass.Document
	var err error

	path := strings.TrimSpace(s.BilingFileB.Peek())
	pasted := strings.TrimSpace(s.BilingPasteB.Peek())
	if path != "" {
		f, oerr := os.Open(path)
		if oerr != nil {
			s.Notify("打开第二份字幕失败: " + oerr.Error())
			return ass.BilingualMergeReport{}, oerr
		}
		defer f.Close()
		secondDoc, _, err = ass.ParseAuto(path, f)
	} else if pasted != "" {
		secondDoc, _, err = ass.ParseAuto("", strings.NewReader(pasted))
	} else {
		return s.MergeBilingualInCurrentDoc(), nil
	}
	if err != nil {
		s.Notify("解析第二份字幕失败: " + err.Error())
		return ass.BilingualMergeReport{}, err
	}

	opts := ass.BilingualMergeOptions{
		LayoutPreset:    s.ActiveBilingualPreset(),
		InlineMode:      s.BilingInlineMode.Peek(),
		AutoShiftOffset: s.BilingAutoShift.Peek(),
		KeepUnmatched:   true,
		SnapToPrimary:   s.BilingSnapPrimary.Peek(),
		RangeMode:       s.ActiveSubRangeMode(),
		HDRLumaScale:    s.SUPHDRScale.Peek() / 100.0,
	}
	var rep ass.BilingualMergeReport
	_ = s.History.Commit(s.Doc, "合并双语字幕并自动对齐", func(d *ass.Document) error {
		merged, r := ass.MergeTwoDocumentsBilingual(d, secondDoc, opts)
		rep = r
		d.Styles = merged.Styles
		d.ScriptInfo = merged.ScriptInfo
		d.Events = merged.Events
		d.BumpVersion()
		return nil
	})
	s.BilingualPreset.Set(bilingualIndexFromPreset(rep.LayoutPreset))
	s.reconcileSelectionAfterHistory()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 双语自动识别合并完成：%s + %s · 对齐 %d 组（自动补偿 %+dms · 共 %d 行）",
		ass.LangDisplayName(rep.PrimaryLang), ass.LangDisplayName(rep.SecondaryLang), rep.MatchedPairs, rep.EstimatedShiftMS, rep.TotalEvents))
	return rep, nil
}

// RunTextPolish executes the configured Chinese/bilingual fansubbing text micro-tools
// (dialogue punctuation-to-space, Pangu spacing, SDH removal, dual-speaker dashes, smart auto-break/split).
func (s *Store) RunTextPolish(selectedOnly bool) ass.TextPolishReport {
	s.FlushActiveEdit()
	opts := ass.TextPolishOptions{
		DialoguePunctToSpace: s.PolishPunctSpace.Peek(),
		StrictDropExclaim:    s.PolishDropExclaim.Peek(),
		PanguSpacing:         s.PolishPangu.Peek(),
		StripSDH:             s.PolishSDH.Peek(),
		NormalizeDualSpeaker: s.PolishDualSpeaker.Peek(),
		NormalizeWidthPunct:  s.PolishWidthEllip.Peek(),
		AutoLineBreak:        s.PolishAutoBreak.Peek(),
		AutoSplitLongCues:    s.PolishAutoSplit.Peek(),
		MaxZHCharsPerLine:    int(s.PolishMaxZH.Peek()),
		MaxENCharsPerLine:    int(s.PolishMaxEN.Peek()),
	}
	var target map[uint64]bool
	if selectedOnly {
		target = s.ActiveTargetIDs()
	}
	var rep ass.TextPolishReport
	_ = s.History.Commit(s.Doc, "智能断句与字幕标点规范整理", func(d *ass.Document) error {
		rep = ass.PolishDocumentText(d, target, opts)
		return nil
	})
	s.reconcileSelectionAfterHistory()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 字幕规范整理完成：修改 %d 行 · 标点改空格 %d · 盘古空格 %d · 断行 %d · 拆条 %d · 清除SDH %d",
		rep.LinesModified, rep.PunctCleaned, rep.PanguFixed, rep.LinesWrapped, rep.LinesSplit, rep.SDHRemoved))
	return rep
}

// QuickDialoguePunctToSpace runs a one-click Chinese dialogue punctuation-to-space pass across the script.
func (s *Store) QuickDialoguePunctToSpace() ass.TextPolishReport {
	s.FlushActiveEdit()
	opts := ass.TextPolishOptions{
		DialoguePunctToSpace: true,
		PanguSpacing:         true,
		NormalizeWidthPunct:  true,
		MaxZHCharsPerLine:    int(s.PolishMaxZH.Peek()),
		MaxENCharsPerLine:    int(s.PolishMaxEN.Peek()),
	}
	var rep ass.TextPolishReport
	_ = s.History.Commit(s.Doc, "中文对白去标点改空格", func(d *ass.Document) error {
		rep = ass.PolishDocumentText(d, nil, opts)
		return nil
	})
	s.reconcileSelectionAfterHistory()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 中文对白去标点改空格完成：整理 %d 行（逗号/句号改空格，保护时间小数与问号叹号）", rep.LinesModified))
	return rep
}

// QuickAutoBreakLines runs a one-click semantic auto-break pass across overlong lines.
func (s *Store) QuickAutoBreakLines() ass.TextPolishReport {
	s.FlushActiveEdit()
	opts := ass.TextPolishOptions{
		AutoLineBreak:     true,
		MaxZHCharsPerLine: int(s.PolishMaxZH.Peek()),
		MaxENCharsPerLine: int(s.PolishMaxEN.Peek()),
	}
	var rep ass.TextPolishReport
	_ = s.History.Commit(s.Doc, "一键智能语义断句", func(d *ass.Document) error {
		rep = ass.PolishDocumentText(d, nil, opts)
		return nil
	})
	s.reconcileSelectionAfterHistory()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 智能断句完成：平衡折行 %d 条超长字幕（中文≤%d字 / 英文≤%d字符）", rep.LinesWrapped, opts.MaxZHCharsPerLine, opts.MaxENCharsPerLine))
	return rep
}

// ConvertZHScript converts the active document between Simplified and Traditional Chinese
// while preserving all ASS override tags and regional vocabulary.
func (s *Store) ConvertZHScript(toTraditional bool) int {
	s.FlushActiveEdit()
	label := "繁体→简体转换"
	if toTraditional {
		label = "简体→繁体转换"
	}
	var changed int
	_ = s.History.Commit(s.Doc, label, func(d *ass.Document) error {
		changed = ass.ConvertDocumentZHScript(d, nil, toTraditional)
		return nil
	})
	s.reconcileSelectionAfterHistory()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ %s完成：已转换 %d 条字幕（完整保留 ASS 特效标签与两岸词表）", label, changed))
	return changed
}

// ExportCollectedFonts collects all fonts used in the script into outDir (with fonts_manifest.txt)
// and optionally embeds them into the ASS [Fonts] section.
func (s *Store) ExportCollectedFonts(outDir string, embedInDoc bool) (fx.FontCollectReport, error) {
	if strings.TrimSpace(outDir) == "" {
		outDir = filepath.Join("exports", "fonts_pack")
	}
	var rep fx.FontCollectReport
	var err error
	if embedInDoc {
		_ = s.History.Commit(s.Doc, "打包并内嵌字体至 [Fonts]", func(d *ass.Document) error {
			rep, err = fx.CollectAndExportFonts(d, outDir, true)
			return err
		})
	} else {
		rep, err = fx.CollectAndExportFonts(s.Doc, outDir, false)
	}
	if err != nil {
		s.Notify("字体打包导出失败: " + err.Error())
		return rep, err
	}
	s.RefreshDerived()
	s.Notify(fmt.Sprintf("✓ 字体收集完成：已打包 %d 个字体至 %s · 内嵌 %d 个 · 缺失 %d 个",
		len(rep.ExportedFiles), outDir, rep.EmbeddedCount, len(rep.MissingFonts)))
	return rep, nil
}

// ActiveMotionCurve maps the UI MotionCurveIdx signal to its corresponding AE EasingCurve.
func (s *Store) ActiveMotionCurve() fx.EasingCurve {
	switch s.MotionCurveIdx.Peek() {
	case 0:
		return fx.EaseOutExpo
	case 1:
		return fx.EaseOutBack
	case 2:
		return fx.EaseInOutCubic
	default:
		return fx.EaseLinear
	}
}

// ApplyAEMotionPreset applies an After Effects-style keyframed motion preset with the chosen easing curve.
func (s *Store) ApplyAEMotionPreset(preset fx.MotionPresetID) int {
	s.FlushActiveEdit()
	sel := s.ActiveTargetIDs()
	curve := s.ActiveMotionCurve()
	durMS := int(s.MotionDurMS.Peek())
	var applied int
	_ = s.History.Commit(s.Doc, "应用 AE 动效预设", func(d *ass.Document) error {
		applied = fx.ApplyMotionPreset(d, sel, preset, durMS, curve)
		return nil
	})
	if _, ev := s.Doc.FindEventByID(s.SelectedID.Peek()); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✨ 已应用 AE 动效预设 (%s · %dms) 至 %d 行", preset, durMS, applied))
	return applied
}

func copyLangMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in)+2)
	for k, v := range in {
		out[k] = v
	}
	return out
}
