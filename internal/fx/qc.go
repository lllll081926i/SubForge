// SPDX-License-Identifier: GPL-3.0-or-later
package fx

import (
	"fmt"
	"unicode/utf8"

	"github.com/subforge/subforge/internal/ass"
)

type QCSeverity string

const (
	QCSeverityWarn  QCSeverity = "WARN"
	QCSeverityError QCSeverity = "ERROR"
)

type QCIssue struct {
	EventID  uint64
	RowIndex int
	Severity QCSeverity
	Code     string
	Message  string
}

type eventTextStats struct {
	unbalancedBrace bool
	isDrawing       bool
	nonSpaceRunes   int
	maxLineRunes    int
}

// scanEventTextStats performs a single-pass, zero-allocation scan of an ASS RawText line,
// checking brace balance (including inverted `}{`), detecting `\p1..9` vector drawings,
// counting visible non-whitespace runes for CPS, and computing the longest line length.
func scanEventTextStats(raw string) eventTextStats {
	var st eventTextStats
	depth := 0
	curLine := 0
	n := len(raw)

	for i := 0; i < n; {
		c := raw[i]
		if c == '{' {
			depth++
			if depth > 1 {
				st.unbalancedBrace = true
			}
			i++
			continue
		}
		if c == '}' {
			depth--
			if depth < 0 {
				st.unbalancedBrace = true
				depth = 0
			}
			i++
			continue
		}
		if depth > 0 {
			// Detect \p1 .. \p9 vector drawing mode inside override block
			if c == '\\' && i+2 < n && raw[i+1] == 'p' {
				d := raw[i+2]
				if d >= '1' && d <= '9' {
					// Ensure it's not \pos, \pbo, etc. (next byte after digits must not be alpha)
					j := i + 3
					for j < n && raw[j] >= '0' && raw[j] <= '9' {
						j++
					}
					if j >= n || !((raw[j] >= 'a' && raw[j] <= 'z') || (raw[j] >= 'A' && raw[j] <= 'Z')) {
						st.isDrawing = true
					}
				}
			}
			i++
			continue
		}

		// Handle ASS line breaks (\N, \n) and hard space (\h)
		if c == '\\' && i+1 < n {
			nx := raw[i+1]
			if nx == 'N' || nx == 'n' {
				if curLine > st.maxLineRunes {
					st.maxLineRunes = curLine
				}
				curLine = 0
				i += 2
				continue
			}
			if nx == 'h' {
				curLine++
				i += 2
				continue
			}
		}

		if c < utf8.RuneSelf {
			if c == '\n' {
				if curLine > st.maxLineRunes {
					st.maxLineRunes = curLine
				}
				curLine = 0
			} else if c != '\r' {
				curLine++
				if c != ' ' && c != '\t' {
					st.nonSpaceRunes++
				}
			}
			i++
		} else {
			_, size := utf8.DecodeRuneInString(raw[i:])
			curLine++
			st.nonSpaceRunes++
			i += size
		}
	}
	if depth != 0 {
		st.unbalancedBrace = true
	}
	if curLine > st.maxLineRunes {
		st.maxLineRunes = curLine
	}
	return st
}

// RunQC audits an ASS document for common fansub/Blu-ray mastering defects (unanimated QC + BD checks).
func RunQC(doc *ass.Document, fps float64) []QCIssue {
	if doc == nil {
		return nil
	}
	if fps <= 0 {
		fps = 23.976
	}
	minFrameMS := int64(3000.0 / fps) // ~3 frames (~125ms)
	var issues []QCIssue

	for i, ev := range doc.Events {
		if ev.IsComment {
			continue
		}
		dur := ev.EndMS - ev.StartMS
		// 1. Invalid or ultra-short duration (breaks Scenarist BD min display interval)
		if dur <= 0 {
			issues = append(issues, QCIssue{
				EventID: ev.ID, RowIndex: i, Severity: QCSeverityError,
				Code: "QC_ZERO_DURATION", Message: "结束时间早于或等于开始时间",
			})
		} else if dur < minFrameMS {
			issues = append(issues, QCIssue{
				EventID: ev.ID, RowIndex: i, Severity: QCSeverityWarn,
				Code: "QC_TOO_SHORT_BD", Message: fmt.Sprintf("持续仅 %dms (<3帧)，大金过水易报最小间隔错误", dur),
			})
		}

		stats := scanEventTextStats(ev.RawText)

		// 2. Unclosed or inverted brace syntax check
		if stats.unbalancedBrace {
			issues = append(issues, QCIssue{
				EventID: ev.ID, RowIndex: i, Severity: QCSeverityError,
				Code: "QC_UNBALANCED_BRACE", Message: "ASS 特效标签花括号 { } 未闭合或顺序错误",
			})
		}

		// 3. Overlong single line & high CPS check (skip ASS \p1 vector drawings)
		if !stats.isDrawing {
			if dur > 0 {
				cps := float64(stats.nonSpaceRunes) * 1000.0 / float64(dur)
				if cps > 20.0 {
					issues = append(issues, QCIssue{
						EventID: ev.ID, RowIndex: i, Severity: QCSeverityWarn,
						Code: "QC_HIGH_CPS", Message: fmt.Sprintf("阅读语速偏快 (%.1f CPS > 20)，建议适当延长或精简", cps),
					})
				}
			}
			if stats.maxLineRunes > 30 {
				issues = append(issues, QCIssue{
					EventID: ev.ID, RowIndex: i, Severity: QCSeverityWarn,
					Code: "QC_LINE_TOO_LONG", Message: fmt.Sprintf("单行过长 (%d 字)，建议使用平衡断行", stats.maxLineRunes),
				})
			}
		}

		// 4. Same-style dialogue overlap check
		if i > 0 {
			prev := doc.Events[i-1]
			if !prev.IsComment && prev.Style == ev.Style && prev.Layer == ev.Layer && ev.StartMS < prev.EndMS {
				issues = append(issues, QCIssue{
					EventID: ev.ID, RowIndex: i, Severity: QCSeverityWarn,
					Code: "QC_STYLE_OVERLAP", Message: fmt.Sprintf("与上一行 #%d 时间重叠 %dms", i, prev.EndMS-ev.StartMS),
				})
			}
		}
	}
	return issues
}

// ComputeLineCPS calculates visible characters per second (excluding ASS tags & whitespace).
func ComputeLineCPS(ev *ass.Event) float64 {
	if ev == nil || ev.EndMS <= ev.StartMS {
		return 0
	}
	stats := scanEventTextStats(ev.RawText)
	if stats.isDrawing {
		return 0
	}
	return float64(stats.nonSpaceRunes) * 1000.0 / float64(ev.EndMS-ev.StartMS)
}
