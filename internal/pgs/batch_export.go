// SPDX-License-Identifier: GPL-3.0-or-later
package pgs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/subforge/subforge/internal/ass"
)

var ErrBatchCancelled = errors.New("批量导出已取消")

// ExportResolutionSpec describes one target output resolution for ASS and Blu-ray SUP export.
type ExportResolutionSpec struct {
	Label  string // "720p" | "1080p" | "4K"
	Width  int
	Height int
}

var (
	ResSpec720p  = ExportResolutionSpec{Label: "720p", Width: 1280, Height: 720}
	ResSpec1080p = ExportResolutionSpec{Label: "1080p", Width: 1920, Height: 1080}
	ResSpec4K    = ExportResolutionSpec{Label: "4K", Width: 3840, Height: 2160}
)

// BatchExportOptions configures one-click multi-format, multi-resolution (720p/1080p/4K),
// and multi-style (SDR/HDR10, bilingual/Chinese-only, SC/TC) subtitle export.
//
// Important domain rule: SRT carries no resolution header and is ALWAYS normalized to canonical 16:9
// proportions (emitted once per style/script variant as *_16x9_*.srt, never duplicated per 720p/1080p/4K).
type BatchExportOptions struct {
	FilterMode ass.FilterEngineMode `json:"-"`
	OutDir     string               `json:"out_dir"`
	BaseName   string               `json:"base_name"`

	// Formats
	ExportASS bool `json:"export_ass"`
	ExportSUP bool `json:"export_sup"`
	ExportSRT bool `json:"export_srt"` // Always canonical 16:9!
	ExportVTT bool `json:"export_vtt"`

	// Resolutions (applied to ASS & SUP)
	Res720p  bool `json:"res_720p"`
	Res1080p bool `json:"res_1080p"`
	Res4K    bool `json:"res_4k"`

	// Dynamic range variants (applied to ASS & SUP)
	RangeSDR bool    `json:"range_sdr"`
	RangeHDR bool    `json:"range_hdr"`
	HDRScale float64 `json:"hdr_scale"` // e.g. 0.72 (203 nits)

	// Style & language variants:
	// "current" = keep current style, "zh_top_en_bot" = 上中下英, "zh_top_ja_bot" = 上中下日, "zh_only" = 纯中文单语
	StyleVariants      []string `json:"style_variants"`
	IncludeTraditional bool     `json:"include_traditional"` // Also export Traditional Chinese (_TC)

	// SRT 16:9 formatting
	SRTKeepHTML       bool `json:"srt_keep_html"`
	SRTMergeBilingual bool `json:"srt_merge_bilingual"`
	SRTUTF8BOM        bool `json:"srt_utf8_bom"`
	SRT16x9SafeWrap   bool `json:"srt_16x9_safe_wrap"`

	// Optional progress callback invoked before/after each exported artifact (ignored in JSON).
	OnProgress   func(done, total int, currentFile string) `json:"-"`
	ShouldCancel func() bool                               `json:"-"`
}

// BatchExportItem describes a single artifact produced by RunBatchExport.
type BatchExportItem struct {
	Path            string `json:"path"`
	Format          string `json:"format"`        // "ass" | "sup" | "srt" | "vtt"
	Resolution      string `json:"resolution"`    // "720p" | "1080p" | "4K" | "16:9通用"
	Aspect          string `json:"aspect"`        // "16:9"
	StyleVariant    string `json:"style_variant"` // "current" | "zh_top_en_bot" | "zh_top_ja_bot" | "zh_only"
	DynamicRange    string `json:"dynamic_range"` // "SDR" | "HDR10" | "Universal"
	Script          string `json:"script"`        // "SC" | "TC"
	SizeBytes       int64  `json:"size_bytes"`
	ScenaristPassed *bool  `json:"scenarist_passed,omitempty"`
	PeakBitrateKbps int    `json:"peak_bitrate_kbps,omitempty"`
}

// BatchExportReport summarizes an entire multi-format / multi-resolution / multi-style export run.
type BatchExportReport struct {
	OutDir     string            `json:"out_dir"`
	TotalFiles int               `json:"total_files"`
	Items      []BatchExportItem `json:"items"`
	Notes      []string          `json:"notes,omitempty"`
}

// RendererFactory creates a FrameRenderer for (width, height) and returns an optional cleanup func.
type RendererFactory func(width, height int) (FrameRenderer, func())

// RunBatchExport executes a clean, deterministic multi-format/multi-resolution/multi-style batch export
// from srcDoc without mutating srcDoc.
func RunBatchExport(srcDoc *ass.Document, newRenderer RendererFactory, opts BatchExportOptions) (*BatchExportReport, error) {
	if srcDoc == nil {
		return nil, fmt.Errorf("nil source document")
	}
	if strings.TrimSpace(opts.OutDir) == "" {
		opts.OutDir = filepath.Join("exports", "batch_release")
	}
	if strings.TrimSpace(opts.BaseName) == "" {
		opts.BaseName = "subforge_sub"
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return nil, err
	}
	if !opts.ExportASS && !opts.ExportSUP && !opts.ExportSRT && !opts.ExportVTT {
		return nil, fmt.Errorf("请至少选择一种导出格式 (ASS / SUP / SRT / WebVTT)")
	}
	if opts.ExportSUP && newRenderer == nil {
		return nil, fmt.Errorf("SUP export requires a FrameRenderer factory")
	}
	if opts.HDRScale < 0.40 || opts.HDRScale > 1.00 {
		opts.HDRScale = 0.72
	}

	var resList []ExportResolutionSpec
	if opts.Res720p {
		resList = append(resList, ResSpec720p)
	}
	if opts.Res1080p {
		resList = append(resList, ResSpec1080p)
	}
	if opts.Res4K {
		resList = append(resList, ResSpec4K)
	}
	if len(resList) == 0 && (opts.ExportASS || opts.ExportSUP) {
		resList = []ExportResolutionSpec{ResSpec1080p}
	}

	type rangeSpec struct {
		label string
		mode  ass.DynamicRangeMode
		scale float64
	}
	var ranges []rangeSpec
	if opts.RangeSDR {
		ranges = append(ranges, rangeSpec{label: "SDR", mode: ass.RangeSDR, scale: 1.0})
	}
	if opts.RangeHDR {
		ranges = append(ranges, rangeSpec{label: "HDR10", mode: ass.RangeHDR10, scale: opts.HDRScale})
	}
	if len(ranges) == 0 {
		ranges = []rangeSpec{{label: "SDR", mode: ass.RangeSDR, scale: 1.0}}
	}

	styles := opts.StyleVariants
	if len(styles) == 0 {
		styles = []string{"current"}
	}

	styles = append([]string(nil), styles...)
	for i, k := range styles {
		switch k {
		case "zh_en":
			styles[i] = "zh_top_en_bot"
		case "zh_ja":
			styles[i] = "zh_top_ja_bot"
		case "current", "zh_only", "zh_top_en_bot", "zh_top_ja_bot", "en_top_zh_bot", "ja_top_zh_bot", "zh_top_other_bot":
		default:
			return nil, fmt.Errorf("无法识别样式 %q", k)
		}
	}
	scripts := []string{"SC"}
	if opts.IncludeTraditional {
		scripts = append(scripts, "TC")
	}

	rep := &BatchExportReport{OutDir: opts.OutDir}
	if opts.ExportSRT {
		rep.Notes = append(rep.Notes, "SRT 始终按标准 16:9 比例与安全折行规范导出（分辨率无关，每套样式仅生成一份 *_16x9_*.srt）")
	}
	plannedTotal := 0
	if opts.ExportSRT {
		plannedTotal += len(styles) * len(scripts)
	}
	if opts.ExportVTT {
		plannedTotal += len(styles) * len(scripts)
	}
	if opts.ExportASS {
		plannedTotal += len(styles) * len(scripts) * len(ranges) * len(resList)
	}
	if opts.ExportSUP {
		plannedTotal += len(styles) * len(scripts) * len(ranges) * len(resList)
	}
	emitProgress := func(label string) error {
		if opts.ShouldCancel != nil && opts.ShouldCancel() {
			return ErrBatchCancelled
		}
		if opts.OnProgress != nil && plannedTotal > 0 {
			opts.OnProgress(len(rep.Items), plannedTotal, label)
		}
		return nil
	}

	for _, styleKey := range styles {
		styleTag := sanitizeBatchToken(styleKey)
		if styleTag == "" {
			styleTag = "current"
		}
		for _, sc := range scripts {
			baseVariant := prepareBatchStyleAndScriptVariant(srcDoc, styleKey, sc == "TC")

			if len(baseVariant.Events) == 0 {
				return rep, fmt.Errorf("样式 %s 没有可导出的字幕", styleKey)
			}
			var cueDoc *ass.Document
			if opts.ExportSRT || opts.ExportVTT {
				cueDoc = ass.PrepareSRT16x9Document(baseVariant)
			}
			// 1. Canonical 16:9 SRT (emitted once per style/script, NEVER duplicated across 720p/1080p/4K!)
			if opts.ExportSRT {
				fname := fmt.Sprintf("%s_%s_16x9_%s.srt", opts.BaseName, styleTag, sc)
				full := filepath.Join(opts.OutDir, fname)
				srtOpts := ass.SRTExportOptions{
					KeepBasicFormatting: opts.SRTKeepHTML,
					MergeOverlaps:       opts.SRTMergeBilingual,
					UTF8BOM:             opts.SRTUTF8BOM,
					Enforce16x9SafeWrap: opts.SRT16x9SafeWrap,
					MaxZHPerLine:        18,
					MaxENPerLine:        42,
				}
				f, err := os.Create(full)
				if err != nil {
					return rep, err
				}
				srtOpts.WarnLongCue = func(n int) {
					rep.Notes = append(rep.Notes, fmt.Sprintf("%s 有 %d 条字幕超过两行，请复核", fname, n))
				}
				werr := cueDoc.WriteSRTWithOptions(f, srtOpts)
				_ = f.Close()
				if werr != nil {
					return rep, werr
				}
				var sz int64
				if st, err := os.Stat(full); err == nil {
					sz = st.Size()
				}
				rep.Items = append(rep.Items, BatchExportItem{
					Path:         full,
					Format:       "srt",
					Resolution:   "16:9通用",
					Aspect:       "16:9",
					StyleVariant: styleTag,
					DynamicRange: "Universal",
					Script:       sc,
					SizeBytes:    sz,
				})
				if err := emitProgress(fname); err != nil {
					return rep, err
				}
			}

			// 2. Canonical 16:9 WebVTT
			if opts.ExportVTT {
				fname := fmt.Sprintf("%s_%s_16x9_%s.vtt", opts.BaseName, styleTag, sc)
				full := filepath.Join(opts.OutDir, fname)
				vttOpts := ass.SRTExportOptions{
					KeepBasicFormatting: opts.SRTKeepHTML,
					MergeOverlaps:       opts.SRTMergeBilingual,
					UTF8BOM:             opts.SRTUTF8BOM,
					Enforce16x9SafeWrap: opts.SRT16x9SafeWrap,
				}
				f, err := os.Create(full)
				if err != nil {
					return rep, err
				}
				werr := cueDoc.WriteVTT(f, vttOpts)
				_ = f.Close()
				if werr != nil {
					return rep, werr
				}
				var sz int64
				if st, err := os.Stat(full); err == nil {
					sz = st.Size()
				}
				rep.Items = append(rep.Items, BatchExportItem{
					Path:         full,
					Format:       "vtt",
					Resolution:   "16:9通用",
					Aspect:       "16:9",
					StyleVariant: styleTag,
					DynamicRange: "Universal",
					Script:       sc,
					SizeBytes:    sz,
				})
				if err := emitProgress(fname); err != nil {
					return rep, err
				}
			}

			// 3. Resolution-aware ASS & Blu-ray SUP (720p / 1080p / 4K × SDR / HDR10)
			if opts.ExportASS || opts.ExportSUP {
				for _, rng := range ranges {
					rangeDoc := baseVariant.Clone()
					ass.ApplyDynamicRangeMode(rangeDoc, rng.mode, rng.scale)

					for _, res := range resList {
						resDoc := rangeDoc.Clone()
						ass.ResampleResolution(resDoc, res.Width, res.Height)
						resDoc.SetScriptInfo("LayoutResX", fmt.Sprintf("%d", res.Width))
						resDoc.SetScriptInfo("LayoutResY", fmt.Sprintf("%d", res.Height))

						if opts.ExportASS {
							fname := fmt.Sprintf("%s_%s_%s_%s_%s.ass", opts.BaseName, styleTag, rng.label, res.Label, sc)
							full := filepath.Join(opts.OutDir, fname)
							f, err := os.OpenFile(full, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
							if err != nil {
								return rep, err
							}
							err = resDoc.Write(f)
							if closeErr := f.Close(); err == nil {
								err = closeErr
							}
							if err != nil {
								return rep, err
							}
							var sz int64
							if st, err := os.Stat(full); err == nil {
								sz = st.Size()
							}
							rep.Items = append(rep.Items, BatchExportItem{
								Path:         full,
								Format:       "ass",
								Resolution:   res.Label,
								Aspect:       "16:9",
								StyleVariant: styleTag,
								DynamicRange: rng.label,
								Script:       sc,
								SizeBytes:    sz,
							})
							if err := emitProgress(fname); err != nil {
								return rep, err
							}
						}

						if opts.ExportSUP {
							fname := fmt.Sprintf("%s_%s_%s_%s_%s.sup", opts.BaseName, styleTag, rng.label, res.Label, sc)
							full := filepath.Join(opts.OutDir, fname)
							pgOpt := DefaultScenaristDirectOptions()
							pgOpt.CanvasWidth = res.Width
							pgOpt.CanvasHeight = res.Height
							pgOpt.AutoFix = true
							if res.Width >= 3840 {
								pgOpt.Profile = ProfileStreaming4KSUP
							}
							if rng.mode == ass.RangeHDR10 || rng.mode == ass.RangeHLG {
								pgOpt.HDRLumaScale = 1
								pgOpt.ColorMatrix = MatrixBT2020
							} else {
								pgOpt.HDRLumaScale = 1.0
								pgOpt.ColorMatrix = MatrixBT709
							}
							rend, cleanup := newRenderer(res.Width, res.Height)
							sets, verRep, err := EncodeDocument(resDoc, rend, FastGoQuantizer{}, pgOpt)
							if cleanup != nil {
								cleanup()
							}
							if err != nil {
								return rep, fmt.Errorf("encode SUP %s: %w", fname, err)
							}
							if verRep == nil || !verRep.Passed {
								return rep, fmt.Errorf("%s 未通过母版校验，已停止导出", fname)
							}
							for _, issue := range verRep.Issues {
								if issue.Code == "FONT_GLYPH" {
									rep.Notes = append(rep.Notes, fname+" · "+issue.Message)
									break
								}
							}
							supF, err := os.Create(full)
							if err != nil {
								return rep, err
							}
							werr := WriteSUP(supF, sets)
							_ = supF.Close()
							if werr != nil {
								return rep, werr
							}
							var sz int64
							if st, err := os.Stat(full); err == nil {
								sz = st.Size()
							}
							passed := verRep != nil && verRep.Passed
							peak := 0
							if verRep != nil {
								peak = verRep.PeakBitrateKbps
							}
							rep.Items = append(rep.Items, BatchExportItem{
								Path:            full,
								Format:          "sup",
								Resolution:      res.Label,
								Aspect:          "16:9",
								StyleVariant:    styleTag,
								DynamicRange:    rng.label,
								Script:          sc,
								SizeBytes:       sz,
								ScenaristPassed: &passed,
								PeakBitrateKbps: peak,
							})
							if err := emitProgress(fname); err != nil {
								return rep, err
							}
						}
					}
				}
			}
		}
	}

	rep.TotalFiles = len(rep.Items)
	return rep, nil
}

func prepareBatchStyleAndScriptVariant(src *ass.Document, styleKey string, toTraditional bool) *ass.Document {
	d := src.Clone()
	mode, scale := ass.DetectDocumentRange(d)
	switch styleKey {
	case "zh_top_en_bot", "zh_top_ja_bot", "en_top_zh_bot", "ja_top_zh_bot", "zh_top_other_bot":
		ass.ApplyBilingualPreset(d, ass.BilingualPresetID(styleKey), mode, scale)
	case "zh_only":
		ass.ApplyBilingualPreset(d, ass.PresetZHTopENBot, mode, scale)
		kept := make([]*ass.Event, 0, len(d.Events))
		for _, ev := range d.Events {
			if ev.IsComment {
				continue
			}
			plain := ass.StripTags(ev.RawText)
			if strings.Contains(ev.RawText, `\N`) {
				parts := strings.Split(ev.RawText, `\N`)
				var zhParts []string
				for _, p := range parts {
					if ass.DetectLineLanguage(ass.StripTags(p)) == ass.LangZH {
						zhParts = append(zhParts, strings.TrimSpace(p))
					}
				}
				if len(zhParts) > 0 {
					ev.RawText = strings.Join(zhParts, `\N`)
					ev.Style = "Default"
					kept = append(kept, ev)
					continue
				}
			}
			lang := ass.DetectLineLanguage(plain)
			if lang == ass.LangZH {
				if strings.HasPrefix(ev.Style, "Secondary_") {
					ev.Style = "Default"
				}
				kept = append(kept, ev)
			}
		}
		d.Events = kept
	}
	if toTraditional {
		ass.ConvertDocumentZHScript(d, nil, true)
	}
	return d
}

func sanitizeBatchToken(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
