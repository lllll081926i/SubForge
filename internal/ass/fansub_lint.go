// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"fmt"
	"math"
	"strings"
)

// FansubIssue captures a real-world fansubbing / ASS FX compatibility or quality defect
// distilled from community best practices (ACGRip / VCB-Studio / Aegisub / VSFilterMod vs libass).
type FansubIssue struct {
	RuleID      string `json:"rule_id"`
	Severity    string `json:"severity"` // "error" | "warn" | "tip"
	EventID     uint64 `json:"event_id"` // 0 for document-level header issues
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	FixHint     string `json:"fix_hint"`
	AutoFixable bool   `json:"auto_fixable"`
}

// LintFansubDocument audits an ASS document against fansubbing & ASS FX forum best practices.
func LintFansubDocument(doc *Document, expectedRange DynamicRangeMode, filterMode FilterEngineMode) []FansubIssue {
	if doc == nil {
		return nil
	}
	var issues []FansubIssue

	// 1. ScaledBorderAndShadow: yes (prevents border/shadow thickness drift across 720p/1080p/4K)
	if !strings.EqualFold(strings.TrimSpace(doc.GetScriptInfo("ScaledBorderAndShadow")), "yes") {
		issues = append(issues, FansubIssue{
			RuleID:      "SCALED_BORDER_OFF",
			Severity:    "warn",
			Title:       "未开启 ScaledBorderAndShadow: yes",
			Detail:      "未按脚本分辨率比例缩放描边与阴影，在 4K/720p 播放时描边会严重偏细或偏粗",
			FixHint:     "写入 ScaledBorderAndShadow: yes",
			AutoFixable: true,
		})
	}

	// 2. YCbCr Matrix vs SDR / HDR dynamic range alignment
	mat := strings.TrimSpace(doc.YCbCrMatrix())
	wantMat := "TV.709"
	if expectedRange == RangeHDR10 || expectedRange == RangeHLG {
		wantMat = "TV.2020"
	}
	if !strings.EqualFold(mat, wantMat) {
		issues = append(issues, FansubIssue{
			RuleID:      "YCBCR_RANGE_MISMATCH",
			Severity:    "warn",
			Title:       fmt.Sprintf("色彩矩阵与 %s 模式不匹配", strings.ToUpper(string(expectedRange))),
			Detail:      fmt.Sprintf("当前 YCbCr Matrix=%q，但目标片源为 %s（推荐 %s），易导致色彩偏色", mat, strings.ToUpper(string(expectedRange)), wantMat),
			FixHint:     fmt.Sprintf("同步 YCbCr Matrix 为 %s", wantMat),
			AutoFixable: true,
		})
	}

	// 3. Per-event checks distilled from ACGRip / 極彩花夢 / Aegisub FX forums
	for _, ev := range doc.Events {
		if ev.IsComment {
			continue
		}
		raw := ev.RawText

		// 3a. Unbalanced override braces { }
		if strings.Count(raw, "{") != strings.Count(raw, "}") {
			issues = append(issues, FansubIssue{
				RuleID:      "UNBALANCED_BRACES",
				Severity:    "error",
				EventID:     ev.ID,
				Title:       "特效标签大括号不匹配",
				Detail:      "存在未闭合的 { 或 }，将导致后续整行特效代码暴露为明文",
				FixHint:     "自动补全闭合大括号",
				AutoFixable: true,
			})
		}

		// 3b. Unstable soft newline \n or hard space \h
		if strings.Contains(raw, `\n`) {
			issues = append(issues, FansubIssue{
				RuleID:      "SOFT_NEWLINE_UNSTABLE",
				Severity:    "tip",
				EventID:     ev.ID,
				Title:       "包含不稳定软换行 \\n",
				Detail:      "在 WrapStyle!=2 时 \\n 会退化为空格，字幕组规范建议统一使用硬换行 \\N",
				FixHint:     "将 \\n 替换为 \\N",
				AutoFixable: true,
			})
		}

		if !strings.ContainsRune(raw, '{') {
			continue
		}

		tokens := ParseTokens(raw)
		hasDrawing := false
		hasAN := false
		for _, tok := range tokens {
			if !tok.IsBlock {
				continue
			}
			for _, t := range tok.Tags {
				switch t.Name {
				case "p":
					if strings.TrimSpace(t.Args) != "" && strings.TrimSpace(t.Args) != "0" {
						hasDrawing = true
					}
				case "an", "a":
					hasAN = true
				case "fad":
					nums := parseParenFloats(t.Args)
					if len(nums) >= 2 && ev.DurationMS() > 0 && int64(nums[0]+nums[1]) > ev.DurationMS() {
						issues = append(issues, FansubIssue{
							RuleID:      "FADE_EXCEEDS_DURATION",
							Severity:    "warn",
							EventID:     ev.ID,
							Title:       "\\fad 淡入+淡出时长超出本行持续时间",
							Detail:      fmt.Sprintf("\\fad(%.0f,%.0f) 总计 %.0fms > 行时长 %dms，渲染时会发生透明度突跳闪烁", nums[0], nums[1], nums[0]+nums[1], ev.DurationMS()),
							FixHint:     "按比例压缩 \\fad 时长至行时长内",
							AutoFixable: true,
						})
					}
				case "t":
					if strings.Contains(t.Args, `\fs`) && !strings.Contains(t.Args, `\fsc`) && !strings.Contains(t.Args, `\fsp`) {
						issues = append(issues, FansubIssue{
							RuleID:      "ANIMATED_FS_HINTING",
							Severity:    "warn",
							EventID:     ev.ID,
							Title:       "\\t 动画中使用了 \\fs（字体微调抖动坑）",
							Detail:      "在 \\t 中动态修改 \\fs 会触发字体 Hinting 轮廓重算导致文字抖动，特效圈规范建议改用 \\fscx/\\fscy",
							FixHint:     "改用 \\fscx/\\fscy 实现平滑无抖动缩放",
							AutoFixable: false,
						})
					}
				case "fsc":
					if strings.TrimSpace(t.Args) != "" && filterMode == FilterEngineLibassStrict {
						issues = append(issues, FansubIssue{
							RuleID:      "VSFILTERMOD_FSC_TRAP",
							Severity:    "warn",
							EventID:     ev.ID,
							Title:       "\\fsc<数值> 在 libass 下行为异常",
							Detail:      "\\fsc" + t.Args + " 在 VSFilterMod 中为等比缩放，但在 libass 中会直接重置缩放为样式默认",
							FixHint:     fmt.Sprintf("一键展开为 \\fscx%s\\fscy%s", t.Args, t.Args),
							AutoFixable: true,
						})
					}
				default:
					if IsVSFilterModTag(t.Name, t.Args) && filterMode == FilterEngineLibassStrict {
						issues = append(issues, FansubIssue{
							RuleID:      "VSFILTERMOD_ONLY_TAG",
							Severity:    "warn",
							EventID:     ev.ID,
							Title:       "包含 VSFilterMod 专属标签 \\" + t.Name,
							Detail:      "标准 libass 播放器无法直接渲染此扩展标签；建议切回 SubForge 内置 Mod 引擎、导出 PGS/SUP 图形字幕，或一键转译",
							FixHint:     "转译为标准 ASS 或导出蓝光 SUP 图形字幕",
							AutoFixable: true,
						})
					}
				}
			}
		}
		if hasDrawing && !hasAN {
			issues = append(issues, FansubIssue{
				RuleID:      "DRAWING_MISSING_AN",
				Severity:    "warn",
				EventID:     ev.ID,
				Title:       "矢量绘图 \\p1 缺少显式 \\an 对齐",
				Detail:      "未显式写入 \\an7 的矢量绘图行容易因样式对齐变更发生整体错位",
				FixHint:     "自动补全 \\an7",
				AutoFixable: true,
			})
		}
	}

	return issues
}

// AutoFixFansubIssues repairs all auto-fixable fansubbing defects in one click.
func AutoFixFansubIssues(doc *Document, expectedRange DynamicRangeMode, filterMode FilterEngineMode) (int, []string) {
	if doc == nil {
		return 0, nil
	}
	fixed := 0
	var actions []string

	if !strings.EqualFold(strings.TrimSpace(doc.GetScriptInfo("ScaledBorderAndShadow")), "yes") {
		doc.SetScriptInfo("ScaledBorderAndShadow", "yes")
		fixed++
		actions = append(actions, "开启 ScaledBorderAndShadow: yes")
	}

	wantMat := "TV.709"
	if expectedRange == RangeHDR10 || expectedRange == RangeHLG {
		wantMat = "TV.2020"
	}
	if !strings.EqualFold(strings.TrimSpace(doc.YCbCrMatrix()), wantMat) {
		doc.SetScriptInfo("YCbCr Matrix", wantMat)
		fixed++
		actions = append(actions, "同步 YCbCr Matrix="+wantMat)
	}

	fadFixed := 0
	braceFixed := 0
	softBreakFixed := 0
	drawANFixed := 0

	for _, ev := range doc.Events {
		if ev.IsComment {
			continue
		}
		// Fix unbalanced braces
		opens := strings.Count(ev.RawText, "{")
		closes := strings.Count(ev.RawText, "}")
		if opens > closes {
			ev.RawText += strings.Repeat("}", opens-closes)
			braceFixed++
		}
		// Replace \n with \N
		if strings.Contains(ev.RawText, `\n`) {
			ev.RawText = strings.ReplaceAll(ev.RawText, `\n`, `\N`)
			softBreakFixed++
		}

		if !strings.ContainsRune(ev.RawText, '{') {
			continue
		}
		tokens := ParseTokens(ev.RawText)
		evMut := false
		hasDraw := false
		hasAN := false
		for i := range tokens {
			if !tokens[i].IsBlock {
				continue
			}
			for j := range tokens[i].Tags {
				t := &tokens[i].Tags[j]
				switch t.Name {
				case "p":
					if strings.TrimSpace(t.Args) != "" && strings.TrimSpace(t.Args) != "0" {
						hasDraw = true
					}
				case "an", "a":
					hasAN = true
				case "fad":
					nums := parseParenFloats(t.Args)
					dur := float64(ev.DurationMS())
					if len(nums) >= 2 && dur > 20 && nums[0]+nums[1] > dur {
						scale := (dur - 10) / (nums[0] + nums[1])
						t.Args = fmt.Sprintf("(%d,%d)", int(math.Max(0, math.Floor(nums[0]*scale))), int(math.Max(0, math.Floor(nums[1]*scale))))
						evMut = true
						fadFixed++
					}
				}
			}
		}
		if hasDraw && !hasAN {
			for i := range tokens {
				if tokens[i].IsBlock {
					tokens[i].Tags = append([]Tag{{Name: "an", Args: "7"}}, tokens[i].Tags...)
					evMut = true
					drawANFixed++
					break
				}
			}
		}
		if evMut {
			ev.RawText = SerializeTokens(tokens)
		}
	}

	if fadFixed > 0 {
		fixed += fadFixed
		actions = append(actions, fmt.Sprintf("修正 %d 行 \\fad 超时闪烁", fadFixed))
	}
	if braceFixed > 0 {
		fixed += braceFixed
		actions = append(actions, fmt.Sprintf("修复 %d 行未闭合大括号", braceFixed))
	}
	if softBreakFixed > 0 {
		fixed += softBreakFixed
		actions = append(actions, fmt.Sprintf("规范 %d 行软换行 \\n→\\N", softBreakFixed))
	}
	if drawANFixed > 0 {
		fixed += drawANFixed
		actions = append(actions, fmt.Sprintf("为 %d 行矢量绘图补全 \\an7", drawANFixed))
	}

	if filterMode == FilterEngineLibassStrict {
		if n := TranspileModToStandardASS(doc); n > 0 {
			fixed += n
			actions = append(actions, fmt.Sprintf("转译 %d 行 VSFilterMod 标签为标准 libass", n))
		}
	}

	if fixed > 0 {
		doc.BumpVersion()
	}
	return fixed, actions
}
