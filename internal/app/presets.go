// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
	"github.com/subforge/subforge/internal/pgs"
)

func rangeModeFromIndex(idx int) ass.DynamicRangeMode {
	switch idx {
	case 1:
		return ass.RangeHDR10
	case 2:
		return ass.RangeHLG
	default:
		return ass.RangeSDR
	}
}

func rangeIndexFromMode(m ass.DynamicRangeMode) int {
	switch m {
	case ass.RangeHDR10:
		return 1
	case ass.RangeHLG:
		return 2
	default:
		return 0
	}
}

func bilingualPresetFromIndex(idx int) ass.BilingualPresetID {
	switch idx {
	case 1:
		return ass.PresetZHTopJABot
	case 2:
		return ass.PresetENTopZHBot
	case 3:
		return ass.PresetJATopZHBot
	case 4:
		return ass.PresetZHTopOtherBot
	default:
		return ass.PresetZHTopENBot
	}
}

func bilingualIndexFromPreset(p ass.BilingualPresetID) int {
	switch p {
	case ass.PresetZHTopJABot:
		return 1
	case ass.PresetENTopZHBot:
		return 2
	case ass.PresetJATopZHBot:
		return 3
	case ass.PresetZHTopOtherBot:
		return 4
	default:
		return 0
	}
}

func filterEngineFromIndex(idx int) ass.FilterEngineMode {
	switch idx {
	case 1:
		return ass.FilterEngineLibassStrict
	case 2:
		return ass.FilterEngineCSRIDLL
	default:
		return ass.FilterEngineSubForgeMod
	}
}

// ActiveSubRangeMode returns the currently active subtitle dynamic range mode.
func (s *Store) ActiveSubRangeMode() ass.DynamicRangeMode {
	return rangeModeFromIndex(s.SubRangeMode.Peek())
}

// ActiveSourceRangeMode returns the video source's dynamic range mode (SDR / HDR10 / HLG).
func (s *Store) ActiveSourceRangeMode() ass.DynamicRangeMode {
	return rangeModeFromIndex(s.SourceRangeMode.Peek())
}

// ActiveBilingualPreset returns the active bilingual style layout preset.
func (s *Store) ActiveBilingualPreset() ass.BilingualPresetID {
	return bilingualPresetFromIndex(s.BilingualPreset.Peek())
}

// ActiveFilterEngine returns the active ASS rendering engine mode.
func (s *Store) ActiveFilterEngine() ass.FilterEngineMode {
	return filterEngineFromIndex(s.FilterEngine.Peek())
}

// SetSourceRangeMode switches or simulates the video source dynamic range (0=SDR, 1=HDR10, 2=HLG).
func (s *Store) SetSourceRangeMode(idx int) {
	if idx < 0 || idx > 2 {
		idx = 0
	}
	s.SourceRangeMode.Set(idx)
	label := "SDR BT.709 片源"
	if idx == 1 {
		label = "HDR10 PQ (BT.2020) 片源"
	} else if idx == 2 {
		label = "HLG (BT.2020) 片源"
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	if idx != s.SubRangeMode.Peek() {
		s.Notify(fmt.Sprintf("已切换片源模式为 %s（当前字幕与片源动态范围不一致，可一键适配 HDR/SDR 字幕）", label))
	} else {
		s.Notify("已切换片源模式为 " + label)
	}
}

// SetFilterEngine switches between Built-in VSFilterMod Engine, Strict libass, and CSRI DLL Bridge.
func (s *Store) SetFilterEngine(idx int) {
	if idx < 0 || idx > 2 {
		idx = 0
	}
	s.SUPReport.Set(nil)
	s.SUPDisplaySets = nil
	s.FilterEngine.Set(idx)
	mode := filterEngineFromIndex(idx)
	if s.Renderer != nil {
		s.Renderer.SetFilterMode(mode)
	}
	csri := media.ProbeVSFilterModCSRI()
	s.ModCSRIStatus.Set(csri.Summary)
	s.RefreshDerived()
	s.RefreshVideoFrame()

	switch mode {
	case ass.FilterEngineLibassStrict:
		compat := ass.AnalyzeModCompatibility(s.Doc)
		if compat.EventsUsingMod > 0 {
			s.Notify(fmt.Sprintf("已切换为严格 libass 模式：检测到 %d 行含 VSFilterMod 标签（可一键转译兼容或导出 SUP）", compat.EventsUsingMod))
		} else {
			s.Notify("已切换为标准 libass / ASSv4+ 严格兼容模式")
		}
	case ass.FilterEngineCSRIDLL:
		if csri.ExternalDLLFound {
			s.Notify("✓ 已切换至外置 CSRI VSFilterMod.dll 桥接：" + filepath.Base(csri.ExternalDLLPath))
		} else {
			s.Notify("未发现外置 csri/VSFilterMod.dll，已自动由 SubForge 内置 Mod 引擎无缝接管渲染")
		}
	default:
		s.Notify("✓ 已启用 SubForge 内置 VSFilterMod 扩展引擎（免 DLL 支持 \\1vc/\\distort/\\jitter/\\moves4 等扩展标签）")
	}
}

// ApplySubtitleRange converts the entire ASS document between SDR (brightened 100% BT.709)
// and HDR10 / HLG (calibrated dimmed reference white BT.2020) cleanly and reversibly.
func (s *Store) ApplySubtitleRange(mode ass.DynamicRangeMode, lumaPct float64) ass.DynamicRangeReport {
	s.FlushActiveEdit()
	scale := lumaPct / 100.0
	if mode == ass.RangeSDR {
		scale = 1.0
	} else if scale < 0.40 || scale > 1.0 {
		if mode == ass.RangeHLG {
			scale = 0.78
		} else {
			scale = 0.72
		}
	}

	var rep ass.DynamicRangeReport
	label := "一键提亮还原 SDR 字幕 (100% · BT.709)"
	if mode == ass.RangeHDR10 {
		label = fmt.Sprintf("一键制作 HDR10 字幕 (%.0f%% · BT.2020)", scale*100)
	} else if mode == ass.RangeHLG {
		label = fmt.Sprintf("一键制作 HLG 字幕 (%.0f%% · BT.2020)", scale*100)
	}

	_ = s.History.Commit(s.Doc, label, func(d *ass.Document) error {
		rep = ass.ApplyDynamicRangeMode(d, mode, scale)
		return nil
	})

	s.SubRangeMode.Set(rangeIndexFromMode(rep.NewMode))
	if rep.NewMode != ass.RangeSDR {
		s.SUPHDRScale.Set(rep.NewScale * 100.0)
	}
	s.ScriptYCbCrMatrix.Set(rep.YCbCrMatrix)
	if _, ev := s.Doc.FindEventByID(s.SelectedID.Peek()); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.LoadStyleToEditor(s.StyleSelectedName.Peek())
	s.RefreshDerived()
	s.RefreshVideoFrame()

	if rep.NewMode == ass.RangeSDR {
		s.Notify(fmt.Sprintf("✓ 已一键提亮还原为 SDR 字幕 (100%% 纯白 · %s)：同步 %d 套样式 / %d 处行内色标", rep.YCbCrMatrix, rep.StylesScaled, rep.TagsScaled))
	} else {
		s.Notify(fmt.Sprintf("✓ 已一键制作 %s 字幕 (%.0f%% 参考白 · %s)：压暗 %d 套样式 / %d 处行内色标", strings.ToUpper(string(rep.NewMode)), rep.NewScale*100, rep.YCbCrMatrix, rep.StylesScaled, rep.TagsScaled))
	}
	return rep
}

// AutoMatchSourceRange aligns subtitle dynamic range (HDR dimming vs SDR brightening) to match the active video source.
func (s *Store) AutoMatchSourceRange() ass.DynamicRangeReport {
	src := s.ActiveSourceRangeMode()
	if src == ass.RangeSDR {
		return s.ApplySubtitleRange(ass.RangeSDR, 100)
	}
	pct := s.SUPHDRScale.Peek()
	if pct < 40 || pct > 98 {
		if src == ass.RangeHLG {
			pct = 78
		} else {
			pct = 72
		}
	}
	return s.ApplySubtitleRange(src, pct)
}

// ExportDualHDRSDR writes both a calibrated SDR (BT.709 100% bright) and HDR10 (BT.2020 dimmed) ASS pair in one click.
func (s *Store) ExportDualHDRSDR(outDir string) (sdrPath, hdrPath string, err error) {
	s.FlushActiveEdit()
	if outDir == "" {
		outDir = "exports"
	}
	if err = os.MkdirAll(outDir, 0o755); err != nil {
		return "", "", err
	}
	base := strings.TrimSuffix(filepath.Base(s.ProjectTitle.Peek()), filepath.Ext(s.ProjectTitle.Peek()))
	if idx := strings.Index(base, " · "); idx > 0 {
		base = strings.TrimSpace(base[:idx])
	}
	base = strings.TrimSuffix(base, filepath.Ext(base))
	if base == "" {
		base = "subforge_sub"
	}

	hdrScale := s.SUPHDRScale.Peek() / 100.0
	if hdrScale < 0.40 || hdrScale > 0.98 {
		hdrScale = 0.72
	}
	sdrDoc, hdrDoc := ass.BuildDualHDRSDRDocuments(s.Doc, hdrScale)

	sdrPath = filepath.Join(outDir, base+"_SDR_BT709.ass")
	hdrPath = filepath.Join(outDir, base+"_HDR_BT2020.ass")

	if err = os.WriteFile(sdrPath, []byte(sdrDoc.String()), 0o644); err != nil {
		return "", "", err
	}
	if err = os.WriteFile(hdrPath, []byte(hdrDoc.String()), 0o644); err != nil {
		return "", "", err
	}
	s.Notify(fmt.Sprintf("✓ 已一键导出 HDR+SDR 双版字幕：%s 与 %s", filepath.Base(sdrPath), filepath.Base(hdrPath)))
	return sdrPath, hdrPath, nil
}

// ApplyBilingualStylePreset installs the chosen bilingual layout preset (上中下英 / 上中下日 / 上英下中 / 上日下中 / 上中下外)
// with pure white Chinese + bright ochre (#F2C96B) foreign styling and all role styles (花字/特效/翻译/歌词/卡拉OK).
func (s *Store) ApplyBilingualStylePreset(preset ass.BilingualPresetID) ass.PresetReport {
	s.FlushActiveEdit()
	mode := s.ActiveSubRangeMode()
	scale := 1.0
	if mode != ass.RangeSDR {
		scale = s.SUPHDRScale.Peek() / 100.0
	}
	var rep ass.PresetReport
	_ = s.History.Commit(s.Doc, "应用双语样式预设: "+string(preset), func(d *ass.Document) error {
		rep = ass.ApplyBilingualPreset(d, preset, mode, scale)
		return nil
	})
	s.BilingualPreset.Set(bilingualIndexFromPreset(preset))
	s.PreviewPresetKey.Set("")
	s.LoadStyleToEditor("Default")
	s.RefreshDerived()
	s.RefreshVideoFrame()

	label := string(preset)
	for _, info := range ass.BilingualPresetCatalog() {
		if info.ID == preset {
			label = info.Name
			break
		}
	}
	s.Notify(fmt.Sprintf("✓ 已套用「%s」双语预设（中文纯白微描边 + 外语亮土黄 #F2C96B · 已装入 %d 套角色样式）", label, rep.StylesUpserted))
	return rep
}

// ApplyASSTagPreset applies any built-in 花字 / VSFilterMod特效 / 屏幕字 / 翻译 / 歌词 / 卡拉OK preset
// to all active/selected lines inside a single undoable transaction.
func (s *Store) ApplyASSTagPreset(presetID string) int {
	s.FlushActiveEdit()
	sel := s.ActiveTargetIDs()
	var n int
	var name string
	_ = s.History.Commit(s.Doc, "应用字幕标签预设: "+presetID, func(d *ass.Document) error {
		n, name = ass.ApplyTagPresetToEvents(d, sel, presetID)
		return nil
	})
	s.PreviewPresetKey.Set("")
	if _, ev := s.Doc.FindEventByID(s.SelectedID.Peek()); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	if n > 0 {
		s.Notify(fmt.Sprintf("✓ 已将「%s」应用至 %d 行字幕", name, n))
	} else {
		s.Notify("请先选择至少一条对白字幕行再应用预设")
	}
	return n
}

// PreviewTemplate toggles or sets non-destructive live preview of ANY layout or ASS/VSFilterMod template
// on the video canvas without mutating s.Doc. Passing "" cancels preview.
func (s *Store) PreviewTemplate(key string) {
	if s.PreviewPresetKey.Peek() == key && key != "" {
		// Toggle off on second click
		s.PreviewPresetKey.Set("")
		s.RefreshVideoFrame()
		s.Notify("已退出模板免应用预览，恢复当前工程实时画面")
		return
	}
	s.PreviewPresetKey.Set(key)
	s.RefreshVideoFrame()
	if key == "" {
		return
	}
	if strings.HasPrefix(key, "layout:") {
		lid := ass.BilingualPresetID(strings.TrimPrefix(key, "layout:"))
		for _, p := range ass.BilingualPresetCatalog() {
			if p.ID == lid {
				s.Notify("👁 免应用实时预览：「" + p.Name + "」（未修改工程，满意后点击「应用」）")
				return
			}
		}
	}
	if strings.HasPrefix(key, "custom:") {
		cid := strings.TrimPrefix(key, "custom:")
		if tpl, ok := s.FindCustomTemplate(cid); ok {
			s.Notify("👁 免应用实时预览自定义模板：「" + tpl.Name + "」（未修改工程，满意后点击「立即应用」）")
			return
		}
	}
	if p, ok := ass.FindASSTagPreset(key); ok {
		s.Notify("👁 免应用实时预览：「" + p.Name + "」（未修改工程，满意后点击「应用到选中行」）")
	}
}

// ApplyPreviewedTemplate commits whichever template is currently being live-previewed.
func (s *Store) ApplyPreviewedTemplate() {
	key := s.PreviewPresetKey.Peek()
	if key == "" {
		return
	}
	if strings.HasPrefix(key, "layout:") {
		s.ApplyBilingualStylePreset(ass.BilingualPresetID(strings.TrimPrefix(key, "layout:")))
		return
	}
	if strings.HasPrefix(key, "custom:") {
		s.ApplyCustomTemplate(strings.TrimPrefix(key, "custom:"))
		return
	}
	s.ApplyASSTagPreset(key)
}

// RunFansubAutoFix runs the community-forum-backed one-click autofixer inside an undoable transaction.
func (s *Store) RunFansubAutoFix() int {
	s.FlushActiveEdit()
	mode := s.ActiveSubRangeMode()
	fMode := s.ActiveFilterEngine()
	var fixed int
	var actions []string
	_ = s.History.Commit(s.Doc, "字幕圈规范一键体检修复", func(d *ass.Document) error {
		fixed, actions = ass.AutoFixFansubIssues(d, mode, fMode)
		return nil
	})
	if _, ev := s.Doc.FindEventByID(s.SelectedID.Peek()); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	if fixed == 0 {
		s.Notify("✓ 字幕圈规范体检通过：未发现需要自动修复的兼容性或标签问题")
	} else {
		s.Notify(fmt.Sprintf("✓ 一键修复 %d 处字幕圈常见问题：%s", fixed, strings.Join(actions, " · ")))
	}
	return fixed
}

// TranspileModForLibass converts VSFilterMod tags in the current script to standard libass ASSv4+.
func (s *Store) TranspileModForLibass() int {
	s.FlushActiveEdit()
	var n int
	_ = s.History.Commit(s.Doc, "将 VSFilterMod 标签转译为标准 libass", func(d *ass.Document) error {
		n = ass.TranspileModToStandardASS(d)
		return nil
	})
	if _, ev := s.Doc.FindEventByID(s.SelectedID.Peek()); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	if n == 0 {
		s.Notify("当前脚本不含需要转译的 VSFilterMod 扩展标签")
	} else {
		s.Notify(fmt.Sprintf("✓ 已将 %d 行 VSFilterMod 扩展标签转译为标准 libass 兼容代码", n))
	}
	return n
}

// syncColorMatrixToPGOptions ensures PGS/SUP mastering honors SDR (BT.709 100%) vs HDR (BT.2020 dimmed).
func (s *Store) syncColorMatrixToPGOptions(opt *pgs.EncodeOptions) {
	if s.ActiveSubRangeMode() == ass.RangeSDR {
		opt.ColorMatrix = pgs.MatrixBT709
		opt.HDRLumaScale = 1.0
	} else {
		opt.ColorMatrix = pgs.MatrixBT2020
		_, scale := ass.DetectDocumentRange(s.Doc)
		opt.HDRLumaScale = min(1.0, s.SUPHDRScale.Peek()/100.0/max(0.4, scale))
	}
}
