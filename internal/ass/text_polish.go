// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
)

// TextPolishOptions selects which Chinese/bilingual fansubbing text micro-tools to run.
type TextPolishOptions struct {
	DialoguePunctToSpace bool // 中文对话去标点改空格（逗号/句号/分号/冒号改空格、去行尾句号逗号，保护 ？/！/时间/小数）
	StrictDropExclaim    bool // 极简字幕组风格：连感叹号 ！ 也一并去除（仅留问号？）
	PanguSpacing         bool // 中英/中数盘古之白自动加空格（如 "使用SubForge" -> "使用 SubForge"，保护 "15px"）
	StripSDH             bool // 去除听障/音效标注 [MUSIC] / (sighs) / ♪...♪ / SPEAKER:
	NormalizeDualSpeaker bool // 规范双人对话破折号（>> / - -> "— "，单人对话自动去孤立 >>）
	NormalizeWidthPunct  bool // 全角字母数字转半角、统一省略号为 …、折叠连续重复感叹号/问号与多余空格
	AutoLineBreak        bool // 智能语义自动断行 (\N)，避免孤字与劈裂英文单词
	AutoSplitLongCues    bool // 超长对白自动按语义拆分为前后两条连续字幕并按字数比例分配时间轴
	MaxZHCharsPerLine    int  // 中文单行字数上限（默认 16，适配双语横屏与主流规范）
	MaxENCharsPerLine    int  // 英文单行字符上限（默认 42）
}

// DefaultFansubPolishOptions returns the most popular Chinese fansubbing text-polish recipe.
func DefaultFansubPolishOptions() TextPolishOptions {
	return TextPolishOptions{
		DialoguePunctToSpace: true,
		PanguSpacing:         true,
		StripSDH:             true,
		NormalizeDualSpeaker: true,
		NormalizeWidthPunct:  true,
		AutoLineBreak:        true,
		AutoSplitLongCues:    false,
		MaxZHCharsPerLine:    16,
		MaxENCharsPerLine:    42,
	}
}

// TextPolishReport summarizes a batch subtitle text polish / auto-break run.
type TextPolishReport struct {
	LinesModified  int `json:"lines_modified"`
	LinesWrapped   int `json:"lines_wrapped"`
	LinesSplit     int `json:"lines_split"`
	SDHRemoved     int `json:"sdh_removed"`
	EmptyRemoved   int `json:"empty_removed"`
	PunctCleaned   int `json:"punct_cleaned"`
	PanguFixed     int `json:"pangu_fixed"`
	SpeakerFixed   int `json:"speaker_fixed"`
}

// TextCheckIssue describes a subtitle typography / punctuation / line-breaking issue.
type TextCheckIssue struct {
	RuleID   string `json:"rule_id"`
	EventID  uint64 `json:"event_id"`
	Severity string `json:"severity"` // "warn" | "tip"
	Title    string `json:"title"`
	Detail   string `json:"detail"`
}

var (
	reSDHBrackets  = regexp.MustCompile(`(\[[^\]\n]{1,40}\]|\([^)\n]{1,40}\)|（[^）\n]{1,30}）|♪[^♪\n]*♪|♫[^♫\n]*♫)`)
	reSDHSpeaker   = regexp.MustCompile(`^[A-Z][A-Z0-9 .'-]{1,18}:\s+`)
	reTimeOrRatio  = regexp.MustCompile(`\b\d{1,2}:\d{2}(:\d{2})?\b`)
	reMultiEllip   = regexp.MustCompile(`\.{3,}|。{2,}|…{2,}`)
	reMultiBang    = regexp.MustCompile(`[！!]{2,}`)
	reMultiQuest   = regexp.MustCompile(`[？?]{2,}`)
	reMultiSpace   = regexp.MustCompile(`[ \t]{2,}`)
	reENPunctSpace = regexp.MustCompile(`([,;!?])([A-Za-z])`)
)

// CheckSubtitleTextQuality audits all dialogue lines against Chinese/bilingual subtitle
// norms (dialogue punctuation, line length / auto-break need, Pangu spacing, SDH remnants,
// full-width digits/letters, and repeated punctuation).
func CheckSubtitleTextQuality(doc *Document, maxZH, maxEN int) []TextCheckIssue {
	if doc == nil {
		return nil
	}
	if maxZH <= 0 {
		maxZH = 16
	}
	if maxEN <= 0 {
		maxEN = 42
	}
	var issues []TextCheckIssue
	for _, ev := range doc.Events {
		if ev.IsComment {
			continue
		}
		plain := strings.TrimSpace(StripTags(ev.RawText))
		if plain == "" {
			continue
		}
		// Skip signs/notes/lyrics for dialogue-only punctuation checks
		isDialogue := isDialogueStyle(ev.Style)
		lang := DetectLineLanguage(ev.RawText)

		// 1. Dialogue punctuation check (Chinese lines with trailing period/comma or mid-sentence comma)
		if isDialogue && lang == LangZH {
			for _, seg := range strings.Split(plain, "\n") {
				s := strings.TrimSpace(seg)
				if strings.HasSuffix(s, "。") || strings.HasSuffix(s, "，") || strings.ContainsAny(s, "，；") {
					issues = append(issues, TextCheckIssue{
						RuleID:   "ZH_DIALOGUE_PUNCT",
						EventID:  ev.ID,
						Severity: "tip",
						Title:    "中文对白含逗号/行尾句号",
						Detail:   fmt.Sprintf("「%s」建议使用空格替代句中逗号并省略行尾句号", truncateRunes(s, 24)),
					})
					break
				}
			}
		}

		// 2. Overlong line check (needs auto-break or cue split)
		for _, seg := range strings.Split(plain, "\n") {
			s := strings.TrimSpace(seg)
			segLang := DetectLineLanguage(s)
			rc := len([]rune(s))
			if segLang == LangZH && rc > maxZH+2 {
				issues = append(issues, TextCheckIssue{
					RuleID:   "LINE_NEEDS_BREAK",
					EventID:  ev.ID,
					Severity: "warn",
					Title:    fmt.Sprintf("中文单行超长 (%d字 > %d字)", rc, maxZH),
					Detail:   fmt.Sprintf("「%s」建议执行智能自动断句或拆条", truncateRunes(s, 24)),
				})
				break
			}
			if segLang == LangEN && rc > maxEN+4 {
				issues = append(issues, TextCheckIssue{
					RuleID:   "LINE_NEEDS_BREAK",
					EventID:  ev.ID,
					Severity: "warn",
					Title:    fmt.Sprintf("英文单行超长 (%d字符 > %d)", rc, maxEN),
					Detail:   fmt.Sprintf("「%s」建议智能断行避免折成 3 行", truncateRunes(s, 28)),
				})
				break
			}
		}

		// 3. SDH hearing-impaired remnants
		if reSDHBrackets.MatchString(plain) || reSDHSpeaker.MatchString(plain) {
			issues = append(issues, TextCheckIssue{
				RuleID:   "SDH_REMNANT",
				EventID:  ev.ID,
				Severity: "tip",
				Title:    "包含听障/音效标注 (SDH)",
				Detail:   fmt.Sprintf("「%s」含方括号/括号音效或说话人前缀，可一键清洗", truncateRunes(plain, 24)),
			})
		}

		// 4. Missing Pangu spacing between Chinese & Latin/numbers
		if lang == LangZH && applyPanguSpacing(plain) != plain {
			issues = append(issues, TextCheckIssue{
				RuleID:   "MISSING_PANGU_SPACE",
				EventID:  ev.ID,
				Severity: "tip",
				Title:    "中英文/数字混排缺少盘古之白",
				Detail:   fmt.Sprintf("「%s」建议在中英文之间补齐半角空格提升观感", truncateRunes(plain, 24)),
			})
		}

		// 5. Repeated punctuation / malformed ellipsis
		if reMultiBang.MatchString(plain) || reMultiQuest.MatchString(plain) || strings.Contains(plain, "....") {
			issues = append(issues, TextCheckIssue{
				RuleID:   "REPEATED_PUNCT",
				EventID:  ev.ID,
				Severity: "tip",
				Title:    "标点重复或省略号不规范",
				Detail:   fmt.Sprintf("「%s」建议规范为单一标点或标准省略号 …", truncateRunes(plain, 24)),
			})
		}
	}
	return issues
}

// PolishDocumentText applies the selected fansubbing text micro-tools safely while preserving
// all ASS {...} override tag blocks verbatim.
func PolishDocumentText(doc *Document, targetIDs map[uint64]bool, opts TextPolishOptions) TextPolishReport {
	if doc == nil {
		return TextPolishReport{}
	}
	if opts.MaxZHCharsPerLine <= 0 {
		opts.MaxZHCharsPerLine = 16
	}
	if opts.MaxENCharsPerLine <= 0 {
		opts.MaxENCharsPerLine = 42
	}

	var rep TextPolishReport
	newEvents := make([]*Event, 0, len(doc.Events))

	for _, ev := range doc.Events {
		if ev.IsComment || (targetIDs != nil && !targetIDs[ev.ID]) {
			newEvents = append(newEvents, ev)
			continue
		}

		orig := ev.RawText
		isDialogue := isDialogueStyle(ev.Style)
		tokens := ParseTokens(ev.RawText)

		// Process plain-text tokens while keeping every {...} override tag block untouched
		evModified := false
		for i := range tokens {
			if tokens[i].IsBlock {
				continue
			}
			t := tokens[i].Text
			if t == "" {
				continue
			}
			// Preserve explicit \N / \n / \h escapes by splitting on \N
			subLines := strings.Split(t, `\N`)
			for si, seg := range subLines {
				cur := seg
				lang := DetectLineLanguage(cur)

				if opts.StripSDH {
					cleaned := stripSDHSegment(cur)
					if cleaned != cur {
						cur = cleaned
						rep.SDHRemoved++
					}
				}
				if opts.NormalizeDualSpeaker {
					norm := normalizeDualSpeakerSegment(cur)
					if norm != cur {
						cur = norm
						rep.SpeakerFixed++
					}
				}
				if opts.NormalizeWidthPunct {
					cur = normalizeWidthAndEllipsis(cur, lang)
				}
				if opts.DialoguePunctToSpace && isDialogue && lang == LangZH {
					cleaned := dialoguePunctToSpace(cur, opts.StrictDropExclaim)
					if cleaned != cur {
						cur = cleaned
						rep.PunctCleaned++
					}
				}
				if opts.PanguSpacing && lang == LangZH {
					spaced := applyPanguSpacing(cur)
					if spaced != cur {
						cur = spaced
						rep.PanguFixed++
					}
				}
				subLines[si] = cur
			}
			rebuilt := strings.Join(subLines, `\N`)
			if rebuilt != t {
				tokens[i].Text = rebuilt
				evModified = true
			}
		}

		if evModified {
			ev.RawText = SerializeTokens(tokens)
		}

		// Drop event if SDH stripping made it completely empty
		if opts.StripSDH && strings.TrimSpace(StripTags(ev.RawText)) == "" {
			rep.EmptyRemoved++
			continue
		}

		// Optional smart auto-split into 2 consecutive cues for very long lines
		if opts.AutoSplitLongCues && ev.DurationMS() >= 1600 && !strings.Contains(ev.RawText, `\N`) {
			if left, right, ok := splitOverlongEvent(ev, opts.MaxZHCharsPerLine*2, opts.MaxENCharsPerLine*2); ok {
				if opts.AutoLineBreak {
					if wrapped, did := autoBreakEventText(left.RawText, opts.MaxZHCharsPerLine, opts.MaxENCharsPerLine); did {
						left.RawText = wrapped
						rep.LinesWrapped++
					}
					if wrapped, did := autoBreakEventText(right.RawText, opts.MaxZHCharsPerLine, opts.MaxENCharsPerLine); did {
						right.RawText = wrapped
						rep.LinesWrapped++
					}
				}
				newEvents = append(newEvents, left, right)
				rep.LinesSplit++
				rep.LinesModified++
				continue
			}
		}

		// Optional smart semantic auto line-break (\N)
		if opts.AutoLineBreak {
			if wrapped, did := autoBreakEventText(ev.RawText, opts.MaxZHCharsPerLine, opts.MaxENCharsPerLine); did {
				ev.RawText = wrapped
				rep.LinesWrapped++
				evModified = true
			}
		}

		if ev.RawText != orig || evModified {
			rep.LinesModified++
		}
		newEvents = append(newEvents, ev)
	}

	// Reassign clean unique IDs if cues were split
	if rep.LinesSplit > 0 {
		maxID := uint64(0)
		for _, ev := range newEvents {
			if ev.ID > maxID {
				maxID = ev.ID
			}
		}
		seen := make(map[uint64]bool, len(newEvents))
		for _, ev := range newEvents {
			if ev.ID == 0 || seen[ev.ID] {
				maxID++
				ev.ID = maxID
			}
			seen[ev.ID] = true
		}
	}

	if rep.LinesModified > 0 || rep.EmptyRemoved > 0 || rep.LinesSplit > 0 {
		doc.Events = newEvents
		doc.BumpVersion()
	}
	return rep
}

func isDialogueStyle(style string) bool {
	s := strings.ToLower(strings.TrimSpace(style))
	if s == "" || s == "default" || strings.HasPrefix(s, "secondary") || strings.HasPrefix(s, "asr") || strings.Contains(s, "dialog") || strings.Contains(s, "main") {
		return true
	}
	return false
}

// dialoguePunctToSpace implements standard Chinese fansubbing dialogue punctuation rules:
//   - Mid-line commas/semicolons/periods/colons -> single ASCII space (protecting 10:30 times & 3.14 decimals)
//   - Trailing period/comma/semicolon/ideographic comma -> stripped cleanly
//   - Question mark ？ / exclamation mark ！ / ellipsis … / quotes / book titles preserved cleanly
func dialoguePunctToSpace(s string, dropExclaim bool) string {
	// Protect timestamps like 10:30 temporarily
	var protected []string
	masked := reTimeOrRatio.ReplaceAllStringFunc(s, func(m string) string {
		idx := len(protected)
		protected = append(protected, m)
		return fmt.Sprintf("\x00T%d\x00", idx)
	})

	runes := []rune(masked)
	var b strings.Builder
	b.Grow(len(masked))

	for i, r := range runes {
		prevIsDigit := i > 0 && unicode.IsDigit(runes[i-1])
		nextIsDigit := i+1 < len(runes) && unicode.IsDigit(runes[i+1])
		switch r {
		case '，', '；', '。', '：':
			b.WriteByte(' ')
		case ',', ';':
			if !(prevIsDigit && nextIsDigit) {
				b.WriteByte(' ')
			} else {
				b.WriteRune(r)
			}
		case ':':
			if !(prevIsDigit && nextIsDigit) {
				b.WriteByte(' ')
			} else {
				b.WriteRune(r)
			}
		case '.':
			// Keep decimal points (3.14) and ellipsis (handled earlier)
			if prevIsDigit && nextIsDigit {
				b.WriteRune(r)
			} else if i+1 < len(runes) && runes[i+1] == '.' || (i > 0 && runes[i-1] == '.') {
				b.WriteRune(r)
			} else {
				b.WriteByte(' ')
			}
		case '！', '!':
			if dropExclaim {
				b.WriteByte(' ')
			} else {
				b.WriteRune('！')
			}
		case '?':
			b.WriteRune('？')
		default:
			b.WriteRune(r)
		}
	}

	out := reMultiSpace.ReplaceAllString(strings.TrimSpace(b.String()), " ")
	// Strip trailing commas/ideographic commas/periods
	out = strings.TrimRight(out, " ，,。.;；、")
	// Restore protected timestamps
	for idx, orig := range protected {
		out = strings.ReplaceAll(out, fmt.Sprintf("\x00T%d\x00", idx), orig)
	}
	return strings.TrimSpace(out)
}

// applyPanguSpacing inserts clean half-width spaces between CJK characters and Latin/digits
// (e.g. "使用SubForge" -> "使用 SubForge", "第2季" -> "第 2 季"), while keeping "15px"/"60fps" glued.
func applyPanguSpacing(s string) string {
	runes := []rune(s)
	if len(runes) < 2 {
		return s
	}
	isCJK := func(r rune) bool {
		return unicode.Is(unicode.Han, r) || unicode.In(r, unicode.Hiragana, unicode.Katakana)
	}
	isAlphaNum := func(r rune) bool {
		return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
	}

	var b strings.Builder
	b.Grow(len(s) + 8)
	for i, r := range runes {
		if i > 0 {
			prev := runes[i-1]
			if (isCJK(prev) && isAlphaNum(r)) || (isAlphaNum(prev) && isCJK(r)) {
				b.WriteByte(' ')
			}
		}
		b.WriteRune(r)
	}
	return reMultiSpace.ReplaceAllString(b.String(), " ")
}

func stripSDHSegment(s string) string {
	out := strings.TrimSpace(reSDHBrackets.ReplaceAllString(s, ""))
	out = reSDHSpeaker.ReplaceAllString(out, "")
	out = reMultiSpace.ReplaceAllString(strings.TrimSpace(out), " ")
	return out
}

func normalizeDualSpeakerSegment(s string) string {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(t, ">>") {
		rest := strings.TrimSpace(strings.TrimPrefix(t, ">>"))
		return "— " + rest
	}
	if strings.HasPrefix(t, "-- ") || strings.HasPrefix(t, "- ") {
		rest := strings.TrimSpace(strings.TrimLeft(t, "- "))
		return "— " + rest
	}
	return s
}

func normalizeWidthAndEllipsis(s string, lang LangCode) string {
	// Convert full-width ASCII alphanumeric (０-９, Ａ-Ｚ, ａ-ｚ) to half-width
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r >= 0xFF10 && r <= 0xFF19 { // Full-width digits
			b.WriteRune(r - 0xFEE0)
		} else if (r >= 0xFF21 && r <= 0xFF3A) || (r >= 0xFF41 && r <= 0xFF5A) { // Full-width Latin
			b.WriteRune(r - 0xFEE0)
		} else if r == '\u3000' { // Ideographic space -> standard space
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if lang == LangZH || lang == LangJA {
		out = reMultiEllip.ReplaceAllString(out, "…")
		out = reMultiBang.ReplaceAllString(out, "！")
		out = reMultiQuest.ReplaceAllString(out, "？")
		out = strings.ReplaceAll(out, "?!", "？！")
		out = strings.ReplaceAll(out, "!?", "！？")
	} else {
		out = reMultiEllip.ReplaceAllString(out, "...")
		out = reMultiBang.ReplaceAllString(out, "!")
		out = reMultiQuest.ReplaceAllString(out, "?")
		out = reENPunctSpace.ReplaceAllString(out, "$1 $2")
	}
	return reMultiSpace.ReplaceAllString(strings.TrimSpace(out), " ")
}

// autoBreakEventText wraps an overlong single-line ASS event at the best semantic boundary
// using \N while preserving leading {...} override tags.
func autoBreakEventText(raw string, maxZH, maxEN int) (string, bool) {
	if strings.Contains(raw, `\N`) {
		return raw, false // Already explicitly broken or bilingual
	}
	// Separate optional leading override tag block from body
	prefix := ""
	body := raw
	if strings.HasPrefix(raw, "{") {
		if end := strings.IndexByte(raw, '}'); end > 0 {
			prefix = raw[:end+1]
			body = raw[end+1:]
		}
	}
	if strings.ContainsRune(body, '{') {
		return raw, false // Complex inline tags mid-sentence: leave untouched for safety
	}

	lang := DetectLineLanguage(body)
	runes := []rune(strings.TrimSpace(body))
	limit := maxEN
	if lang == LangZH || lang == LangJA || lang == LangKO {
		limit = maxZH
	}
	if len(runes) <= limit {
		return raw, false
	}

	splitIdx := findSemanticSplitPoint(runes, lang)
	if splitIdx <= 1 || splitIdx >= len(runes)-1 {
		return raw, false
	}
	line1 := strings.TrimSpace(string(runes[:splitIdx]))
	line2 := strings.TrimSpace(string(runes[splitIdx:]))
	if line1 == "" || line2 == "" {
		return raw, false
	}
	return prefix + line1 + `\N` + line2, true
}

func splitOverlongEvent(ev *Event, maxZHTotal, maxENTotal int) (*Event, *Event, bool) {
	prefix := ""
	body := ev.RawText
	if strings.HasPrefix(body, "{") {
		if end := strings.IndexByte(body, '}'); end > 0 {
			prefix = body[:end+1]
			body = body[end+1:]
		}
	}
	if strings.ContainsRune(body, '{') {
		return nil, nil, false
	}
	lang := DetectLineLanguage(body)
	runes := []rune(strings.TrimSpace(body))
	limit := maxENTotal
	if lang == LangZH || lang == LangJA || lang == LangKO {
		limit = maxZHTotal
	}
	if len(runes) <= limit {
		return nil, nil, false
	}
	splitIdx := findSemanticSplitPoint(runes, lang)
	if splitIdx <= 2 || splitIdx >= len(runes)-2 {
		return nil, nil, false
	}
	t1 := strings.TrimSpace(string(runes[:splitIdx]))
	t2 := strings.TrimSpace(string(runes[splitIdx:]))
	if t1 == "" || t2 == "" {
		return nil, nil, false
	}

	dur := ev.DurationMS()
	ratio := float64(len([]rune(t1))) / float64(len([]rune(t1))+len([]rune(t2)))
	midMS := ev.StartMS + int64(math.Round(float64(dur)*ratio))
	if midMS <= ev.StartMS+400 || midMS >= ev.EndMS-400 {
		midMS = (ev.StartMS + ev.EndMS) / 2
	}

	e1 := ev.Clone()
	e1.EndMS = midMS
	e1.RawText = prefix + t1

	e2 := ev.Clone()
	e2.ID = 0 // Reassigned cleanly by caller
	e2.StartMS = midMS
	e2.RawText = prefix + t2
	return e1, e2, true
}

// findSemanticSplitPoint picks the most natural, visually balanced break point near the middle.
func findSemanticSplitPoint(runes []rune, lang LangCode) int {
	n := len(runes)
	mid := float64(n) / 2.0
	bestIdx := -1
	bestScore := -1e9

	if lang == LangEN || lang == LangOther {
		for i := 2; i < n-2; i++ {
			if runes[i] != ' ' {
				continue
			}
			dist := math.Abs(float64(i) - mid)
			score := 100.0 - dist*3.0
			prev := runes[i-1]
			if prev == ',' || prev == ';' || prev == '?' || prev == '!' || prev == '.' {
				score += 45.0
			}
			if score > bestScore {
				bestScore = score
				bestIdx = i + 1
			}
		}
		return bestIdx
	}

	// CJK semantic break scoring: prioritize spaces, punctuation, and natural clause markers
	zhClauseStarters := map[string]bool{
		"但是": true, "不过": true, "所以": true, "因为": true, "如果": true,
		"虽然": true, "而且": true, "然后": true, "可是": true, "否则": true,
		"只要": true, "除非": true, "其实": true, "只是": true,
	}
	for i := 3; i < n-2; i++ {
		// Never split in the middle of an embedded English word or number
		if unicode.Is(unicode.Latin, runes[i-1]) && unicode.Is(unicode.Latin, runes[i]) {
			continue
		}
		if unicode.IsDigit(runes[i-1]) && unicode.IsDigit(runes[i]) {
			continue
		}
		dist := math.Abs(float64(i) - mid)
		score := 60.0 - dist*4.0
		prev := runes[i-1]
		if prev == ' ' {
			score += 55.0
		} else if prev == '，' || prev == '。' || prev == '？' || prev == '！' || prev == '；' || prev == '…' || prev == '、' {
			score += 50.0
		}
		if i+1 < n && zhClauseStarters[string(runes[i:i+2])] {
			score += 38.0
		}
		// Avoid stranding closing punctuation at the start of line 2
		cur := runes[i]
		if cur == '？' || cur == '！' || cur == '”' || cur == '」' || cur == '》' || cur == '…' {
			score -= 80.0
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	return bestIdx
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}
