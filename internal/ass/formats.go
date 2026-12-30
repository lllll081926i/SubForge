// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// SubtitleFormat identifies supported subtitle file formats for auto-import and bidirectional conversion.
type SubtitleFormat string

const (
	FormatASS SubtitleFormat = "ass"
	FormatSSA SubtitleFormat = "ssa"
	FormatSRT SubtitleFormat = "srt"
	FormatVTT SubtitleFormat = "vtt"
	FormatLRC SubtitleFormat = "lrc"
	FormatTXT SubtitleFormat = "txt"
)

// SRTExportOptions configures ASS -> SRT/VTT conversion quality.
// Note: SRT carries no PlayRes or aspect header and is always authored/rendered against canonical 16:9 proportions.
type SRTExportOptions struct {
	WarnLongCue         func(int) // 超过两行的字幕数量，由调用方提示用户复核。
	KeepBasicFormatting bool      // Preserve \i1/\b1/\u1 as <i>/<b>/<u>
	MergeOverlaps       bool      // Merge simultaneous lines (same start/end) into multi-line cues
	IncludeSpeakers     bool      // Prefix Actor/Speaker name (or <v Actor> in VTT)
	UTF8BOM             bool      // Prepend UTF-8 BOM for Windows legacy players / Premiere / Jianying
	Enforce16x9SafeWrap bool      // Enforce canonical 16:9 safe line-width wrapping (ZH<=18 / EN<=42)
	MaxZHPerLine        int       // Max CJK chars per line under 16:9 safe wrap (default 18)
	MaxENPerLine        int       // Max Latin chars per line under 16:9 safe wrap (default 42)
}

// ConvertOptions configures bidirectional file-to-file subtitle conversion.
type ConvertOptions struct {
	TargetFormat SubtitleFormat
	PlayResX     int
	PlayResY     int
	SRT          SRTExportOptions
}

// ConvertReport summarizes a subtitle format conversion.
type ConvertReport struct {
	InputFormat     SubtitleFormat `json:"input_format"`
	OutputFormat    SubtitleFormat `json:"output_format"`
	InputEvents     int            `json:"input_events"`
	OutputEvents    int            `json:"output_events"`
	OutputPath      string         `json:"output_path"`
	CanonicalAspect string         `json:"canonical_aspect,omitempty"` // "16:9" for SRT/VTT
}

// Matches both HH:MM:SS,mmm / H:MM:SS.mmm AND WebVTT short MM:SS.mmm (with 1-3 fractional digits).
var srtVTTTimeRe = regexp.MustCompile(`^(?:(\d{1,2}):)?(\d{1,2}):(\d{2})[,.](\d{1,3})\s*-->\s*(?:(\d{1,2}):)?(\d{1,2}):(\d{2})[,.](\d{1,3})`)
var lrcTimeRe = regexp.MustCompile(`\[(\d{1,2}):(\d{2})(?:\.(\d{1,3}))?\]`)
var fontColorRe = regexp.MustCompile(`(?i)<font[^>]*color\s*=\s*["']?#?([0-9a-f]{6})["']?[^>]*>`)
var vttVoiceRe = regexp.MustCompile(`(?i)<v(?:\.[^>\s]+)?\s+([^>]+)>`)
var htmlTagStripRe = regexp.MustCompile(`</?(?:c(?:\.[^>]*)?|ruby|rt|span|div|font|v(?:\s+[^>]*)?|\d{2}:\d{2}[^>]*)>`)
var drawingTagRe = regexp.MustCompile(`\\p[1-9]\d*`)

// DecodeSubtitleBytes transparently decodes UTF-8 (with or without BOM) and UTF-16 LE/BE BOM
// subtitle files (very common on Windows) and normalizes line endings to LF.
func DecodeSubtitleBytes(data []byte) string {
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		u16 := make([]uint16, (len(data)-2)/2)
		for i := range u16 {
			u16[i] = binary.LittleEndian.Uint16(data[2+i*2:])
		}
		return normalizeNewlines(string(utf16.Decode(u16)))
	}
	if len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF {
		u16 := make([]uint16, (len(data)-2)/2)
		for i := range u16 {
			u16[i] = binary.BigEndian.Uint16(data[2+i*2:])
		}
		return normalizeNewlines(string(utf16.Decode(u16)))
	}
	s := strings.TrimPrefix(string(data), "\uFEFF")
	return normalizeNewlines(s)
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

func sanitizeASSField(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, ",", ";")
	return s
}

func sanitizeASSText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", `\N`)
	s = strings.ReplaceAll(s, "\n", `\N`)
	s = strings.ReplaceAll(s, "\r", `\N`)
	return s
}

// DetectFormat inspects content magic first and falls back to filename extension.
func DetectFormat(filename, text string) SubtitleFormat {
	trimmed := strings.TrimSpace(strings.TrimPrefix(text, "\uFEFF"))
	upperHead := strings.ToUpper(trimmed)
	if len(upperHead) > 512 {
		upperHead = upperHead[:512]
	}
	if strings.Contains(upperHead, "[SCRIPT INFO]") || strings.Contains(upperHead, "[V4+ STYLES]") || strings.Contains(upperHead, "[EVENTS]") {
		if strings.Contains(upperHead, "[V4 STYLES]") && !strings.Contains(upperHead, "[V4+ STYLES]") {
			return FormatSSA
		}
		return FormatASS
	}
	if strings.HasPrefix(upperHead, "WEBVTT") {
		return FormatVTT
	}
	if strings.Contains(upperHead, "-->") {
		return FormatSRT
	}
	if lrcTimeRe.MatchString(upperHead) {
		return FormatLRC
	}
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".ass":
		return FormatASS
	case ".ssa":
		return FormatSSA
	case ".srt":
		return FormatSRT
	case ".vtt":
		return FormatVTT
	case ".lrc":
		return FormatLRC
	case ".txt":
		return FormatTXT
	}
	return FormatASS
}

// ParseAuto detects ASS/SSA/SRT/VTT/LRC automatically (including UTF-16 LE/BE BOM) and parses into a Document.
func ParseAuto(filename string, r io.Reader) (*Document, SubtitleFormat, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, "", err
	}
	text := DecodeSubtitleBytes(raw)
	fmtKind := DetectFormat(filename, text)
	switch fmtKind {
	case FormatSRT, FormatVTT:
		doc, err := ParseSRT(strings.NewReader(text))
		return doc, fmtKind, err
	case FormatLRC:
		doc, err := ParseLRC(strings.NewReader(text))
		return doc, fmtKind, err
	default:
		// 让 ASS 解析器拿到原始字节，保留 BOM、换行和未修改文件的精确写回能力。
		doc, err := Parse(bytes.NewReader(raw))
		return doc, fmtKind, err
	}
}

// ParseSRT imports SubRip (.srt) or WebVTT (.vtt) into a fresh ASS Document.
// Supports UTF-16 LE/BE BOM, HH:MM:SS,mmm, H:MM:SS.mmm, short MM:SS.mmm, NOTE/STYLE/REGION skipping,
// <v Speaker> extraction, HTML formatting (<i>/<b>/<u>/<s>/<font color>), and entity unescaping.
func ParseSRT(r io.Reader) (*Document, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	text := DecodeSubtitleBytes(raw)

	doc := NewDocument(1920, 1080)
	lines := strings.Split(text, "\n")

	i := 0
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		// Skip WebVTT header / NOTE / STYLE / REGION multi-line blocks
		if strings.HasPrefix(trimmed, "WEBVTT") ||
			strings.HasPrefix(trimmed, "NOTE") ||
			trimmed == "STYLE" ||
			trimmed == "REGION" {
			i++
			for i < len(lines) && strings.TrimSpace(lines[i]) != "" {
				i++
			}
			continue
		}

		m := srtVTTTimeRe.FindStringSubmatch(trimmed)
		if m == nil {
			i++
			continue
		}
		startMS := parseFlexSRTTime(m[1], m[2], m[3], m[4])
		endMS := parseFlexSRTTime(m[5], m[6], m[7], m[8])
		if endMS <= startMS {
			endMS = startMS + 1000
		}
		i++
		var textLines []string
		actor := ""
		for i < len(lines) && strings.TrimSpace(lines[i]) != "" {
			line := lines[i]
			if actor == "" {
				if vm := vttVoiceRe.FindStringSubmatch(line); len(vm) > 1 {
					actor = strings.TrimSpace(vm[1])
				}
			}
			textLines = append(textLines, convertBasicHTMLToASS(line))
			i++
		}
		joined := strings.TrimSpace(strings.Join(textLines, `\N`))
		if joined == "" {
			continue
		}
		doc.Events = append(doc.Events, &Event{
			ID:      NewEventID(),
			StartMS: startMS,
			EndMS:   endMS,
			Style:   "Default",
			Actor:   actor,
			RawText: joined,
		})
	}
	return doc, nil
}

// ParseVTT is an alias for ParseSRT (which handles full WebVTT including short timestamps, NOTE/STYLE blocks, and <v> tags).
func ParseVTT(r io.Reader) (*Document, error) {
	return ParseSRT(r)
}

type exportCue struct {
	startMS int64
	endMS   int64
	actor   string
	text    string
	origIdx int
}

func (d *Document) collectExportCues(opts SRTExportOptions, forVTT bool) []exportCue {
	cues := make([]exportCue, 0, len(d.Events))
	for i, ev := range d.Events {
		if ev.IsComment || isVectorDrawingEvent(ev.RawText) {
			continue
		}
		if ev.EndMS <= ev.StartMS {
			continue
		}
		var body string
		if opts.KeepBasicFormatting {
			body = assTextToBasicHTML(ev.RawText)
		} else {
			body = StripTags(ev.RawText)
		}
		body = strings.TrimSpace(body)
		if body == "" {
			continue
		}
		if opts.IncludeSpeakers && strings.TrimSpace(ev.Actor) != "" {
			if forVTT {
				body = fmt.Sprintf("<v %s>%s", strings.TrimSpace(ev.Actor), body)
			} else {
				body = fmt.Sprintf("%s: %s", strings.TrimSpace(ev.Actor), body)
			}
		}
		if opts.Enforce16x9SafeWrap {
			maxZH := opts.MaxZHPerLine
			if maxZH <= 0 {
				maxZH = 18
			}
			maxEN := opts.MaxENPerLine
			if maxEN <= 0 {
				maxEN = 42
			}
			// Normalize each visual line against canonical 16:9 broadcast safe bounds
			parts := strings.Split(body, "\n")
			wrappedParts := make([]string, 0, len(parts))
			for _, part := range parts {
				wrapped := wrapVisible(part, maxZH, maxEN)
				wrappedParts = append(wrappedParts, strings.ReplaceAll(wrapped, `\N`, "\n"))
			}
			body = strings.Join(wrappedParts, "\n")
		}
		cues = append(cues, exportCue{
			startMS: ev.StartMS,
			endMS:   ev.EndMS,
			actor:   ev.Actor,
			text:    body,
			origIdx: i,
		})
	}

	// Chronological sort (required by strict SRT/VTT players!)
	sort.SliceStable(cues, func(i, j int) bool {
		if cues[i].startMS != cues[j].startMS {
			return cues[i].startMS < cues[j].startMS
		}
		if cues[i].endMS != cues[j].endMS {
			return cues[i].endMS < cues[j].endMS
		}
		return cues[i].origIdx < cues[j].origIdx
	})

	if opts.MergeOverlaps && len(cues) > 1 {
		merged := make([]exportCue, 0, len(cues))
		for _, c := range cues {
			if len(merged) > 0 {
				last := &merged[len(merged)-1]
				if last.startMS == c.startMS && last.endMS == c.endMS {
					last.text += "\n" + c.text
					continue
				}
			}
			merged = append(merged, c)
		}
		cues = merged
	}
	if opts.Enforce16x9SafeWrap && opts.WarnLongCue != nil {
		n := 0
		for _, cue := range cues {
			if strings.Count(cue.text, "\n") >= 2 {
				n++
			}
		}
		if n != 0 {
			opts.WarnLongCue(n)
		}
	}
	return cues
}

// WriteSRT exports the document's non-comment dialogue events as clean, chronologically sorted SubRip (.srt).
func (d *Document) WriteSRT(w io.Writer) error {
	return d.WriteSRTWithOptions(w, SRTExportOptions{
		KeepBasicFormatting: false,
		MergeOverlaps:       false,
		UTF8BOM:             false,
	})
}

// WriteSRTWithOptions exports ASS events as SubRip (.srt) with optional basic HTML formatting,
// simultaneous bilingual cue merging, speaker prefixes, and UTF-8 BOM.
func (d *Document) WriteSRTWithOptions(w io.Writer, opts SRTExportOptions) error {
	bw := bufio.NewWriter(w)
	if opts.UTF8BOM {
		_, _ = bw.WriteString("\uFEFF")
	}
	cues := d.collectExportCues(opts, false)
	writeCues(bw, cues, false)
	return bw.Flush()
}

// WriteVTT exports the document as valid WebVTT (.vtt).
func (d *Document) WriteVTT(w io.Writer, opts SRTExportOptions) error {
	bw := bufio.NewWriter(w)
	if opts.UTF8BOM {
		_, _ = bw.WriteString("\uFEFF")
	}
	_, _ = bw.WriteString("WEBVTT\n\n")
	cues := d.collectExportCues(opts, true)
	writeCues(bw, cues, true)
	return bw.Flush()
}

// WriteLRC exports dialogue events as synchronized LRC lyrics.
func (d *Document) WriteLRC(w io.Writer) error {
	bw := bufio.NewWriter(w)
	cues := d.collectExportCues(SRTExportOptions{}, false)
	for _, c := range cues {
		flat := strings.ReplaceAll(c.text, "\n", " ")
		fmt.Fprintf(bw, "[%s]%s\n", formatLRCTime(c.startMS), flat)
	}
	return bw.Flush()
}

// WritePlainText exports clean dialogue text (for translation or proofreading).
func (d *Document) WritePlainText(w io.Writer, includeSpeakers bool) error {
	bw := bufio.NewWriter(w)
	cues := d.collectExportCues(SRTExportOptions{IncludeSpeakers: includeSpeakers}, false)
	for _, c := range cues {
		fmt.Fprintln(bw, strings.ReplaceAll(c.text, "\n", " "))
	}
	return bw.Flush()
}

// ParseLRC imports timed LRC lyrics into ASS events (supports multiple timestamps per line,
// properly sorting cues chronologically before computing end times).
func ParseLRC(r io.Reader) (*Document, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	text := DecodeSubtitleBytes(raw)

	doc := NewDocument(1920, 1080)
	type rawLine struct {
		ms   int64
		text string
	}
	var parsed []rawLine
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		matches := lrcTimeRe.FindAllStringSubmatchIndex(line, -1)
		if len(matches) == 0 {
			continue
		}
		body := strings.TrimSpace(line[matches[len(matches)-1][1]:])
		for _, m := range matches {
			sub := lrcTimeRe.FindStringSubmatch(line[m[0]:m[1]])
			min, _ := strconv.ParseInt(sub[1], 10, 64)
			sec, _ := strconv.ParseInt(sub[2], 10, 64)
			ms := parseFracMS(sub[3])
			parsed = append(parsed, rawLine{ms: (min*60+sec)*1000 + ms, text: body})
		}
	}
	// Crucial fix: sort chronologically so multi-timestamp chorus lines get accurate endMS!
	sort.SliceStable(parsed, func(i, j int) bool {
		return parsed[i].ms < parsed[j].ms
	})
	for i, item := range parsed {
		if item.text == "" {
			continue
		}
		endMS := item.ms + 4000
		if i+1 < len(parsed) && parsed[i+1].ms > item.ms {
			endMS = parsed[i+1].ms
		}
		doc.Events = append(doc.Events, &Event{
			ID:      NewEventID(),
			StartMS: item.ms,
			EndMS:   endMS,
			Style:   "Default",
			RawText: item.text,
		})
	}
	return doc, nil
}

// ConvertSubtitleFile converts any supported subtitle file (ASS/SSA/SRT/VTT/LRC) into ASS/SRT/VTT/LRC/TXT.
func ConvertSubtitleFile(inPath, outPath string, opts ConvertOptions) (*ConvertReport, error) {
	f, err := os.Open(inPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	doc, inFmt, err := ParseAuto(inPath, f)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", inPath, err)
	}
	if opts.PlayResX > 0 && opts.PlayResY > 0 && (inFmt == FormatSRT || inFmt == FormatVTT || inFmt == FormatLRC) {
		doc.SetScriptInfo("PlayResX", strconv.Itoa(opts.PlayResX))
		doc.SetScriptInfo("PlayResY", strconv.Itoa(opts.PlayResY))
	}

	target := opts.TargetFormat
	if target == "" {
		target = DetectFormat(outPath, "")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	outCount := len(doc.Events)
	switch target {
	case FormatSRT:
		if err := doc.WriteSRTWithOptions(&buf, opts.SRT); err != nil {
			return nil, err
		}
		outCount = len(doc.collectExportCues(opts.SRT, false))
	case FormatVTT:
		if err := doc.WriteVTT(&buf, opts.SRT); err != nil {
			return nil, err
		}
		outCount = len(doc.collectExportCues(opts.SRT, true))
	case FormatLRC:
		if err := doc.WriteLRC(&buf); err != nil {
			return nil, err
		}
		outCount = len(doc.collectExportCues(SRTExportOptions{}, false))
	case FormatTXT:
		if err := doc.WritePlainText(&buf, opts.SRT.IncludeSpeakers); err != nil {
			return nil, err
		}
		outCount = len(doc.collectExportCues(SRTExportOptions{}, false))
	default:
		target = FormatASS
		if err := doc.Write(&buf); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		return nil, err
	}
	aspect := ""
	if target == FormatSRT || target == FormatVTT {
		aspect = "16:9"
	}
	return &ConvertReport{
		InputFormat:     inFmt,
		OutputFormat:    target,
		InputEvents:     len(doc.Events),
		OutputEvents:    outCount,
		OutputPath:      outPath,
		CanonicalAspect: aspect,
	}, nil
}

// PrepareSRT16x9Document returns a cloned Document normalized to canonical 16:9 (1920x1080)
// for SRT authoring, ensuring non-16:9 CinemaScope or padded projects export clean 16:9 SRT cues.
func PrepareSRT16x9Document(src *Document) *Document {
	if src == nil {
		return NewDocument(1920, 1080)
	}
	d := src.Clone()
	// Always canonical 16:9 reference canvas for SRT authoring
	if pw, ph := d.PlayRes(); pw != 1920 || ph != 1080 {
		ResampleResolution(d, 1920, 1080)
	}
	return d
}

func parseFlexSRTTime(h, m, s, frac string) int64 {
	var hv int64
	if h != "" {
		hv, _ = strconv.ParseInt(h, 10, 64)
	}
	mv, _ := strconv.ParseInt(m, 10, 64)
	sv, _ := strconv.ParseInt(s, 10, 64)
	return ((hv*60+mv)*60+sv)*1000 + parseFracMS(frac)
}

func parseFracMS(frac string) int64 {
	if frac == "" {
		return 0
	}
	v, _ := strconv.ParseInt(frac, 10, 64)
	switch len(frac) {
	case 1:
		return v * 100
	case 2:
		return v * 10
	default:
		return v
	}
}

func writeCues(bw *bufio.Writer, cues []exportCue, vtt bool) {
	sep := byte(',')
	if vtt {
		sep = '.'
	}
	line := make([]byte, 0, 192)
	for i, c := range cues {
		line = line[:0]
		if !vtt {
			line = append(strconv.AppendInt(line, int64(i+1), 10), '\n')
		}
		line = appendCueTime(line, c.startMS, sep)
		line = appendCueTime(append(line, " --> "...), c.endMS, sep)
		line = append(append(line, '\n'), c.text...)
		line = append(line, '\n', '\n')
		if _, err := bw.Write(line); err != nil {
			return
		}
	}
}

func appendCueTime(dst []byte, ms int64, sep byte) []byte {
	ms = max(0, ms)
	hours := ms / 3600000
	if hours < 10 {
		dst = append(dst, '0')
	}
	dst = strconv.AppendInt(dst, hours, 10)
	dst = appendPair(append(dst, ':'), ms/60000%60)
	dst = appendPair(append(dst, ':'), ms/1000%60)
	return appendPair(append(dst, sep, '0'+byte(ms/100%10)), ms%100)
}

func formatLRCTime(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	csTotal := (ms + 5) / 10
	cs := csTotal % 100
	sTotal := csTotal / 100
	sec := sTotal % 60
	min := sTotal / 60
	return fmt.Sprintf("%02d:%02d.%02d", min, sec, cs)
}

func isVectorDrawingEvent(raw string) bool {
	for _, tok := range ParseTokens(raw) {
		if tok.IsBlock && drawingTagRe.MatchString(tok.Text) {
			return true
		}
	}
	return false
}

func assTextToBasicHTML(raw string) string {
	var b strings.Builder
	italic, bold, under := false, false, false
	for _, tok := range ParseTokens(raw) {
		if !tok.IsBlock {
			t := strings.ReplaceAll(tok.Text, `\N`, "\n")
			t = strings.ReplaceAll(t, `\n`, "\n")
			t = strings.ReplaceAll(t, `\h`, " ")
			b.WriteString(t)
			continue
		}
		for _, tg := range tok.Tags {
			switch tg.Name {
			case "i":
				if tg.Args == "1" && !italic {
					b.WriteString("<i>")
					italic = true
				} else if tg.Args == "0" && italic {
					b.WriteString("</i>")
					italic = false
				}
			case "b":
				if tg.Args != "" && tg.Args != "0" && !bold {
					b.WriteString("<b>")
					bold = true
				} else if tg.Args == "0" && bold {
					b.WriteString("</b>")
					bold = false
				}
			case "u":
				if tg.Args == "1" && !under {
					b.WriteString("<u>")
					under = true
				} else if tg.Args == "0" && under {
					b.WriteString("</u>")
					under = false
				}
			}
		}
	}
	if under {
		b.WriteString("</u>")
	}
	if bold {
		b.WriteString("</b>")
	}
	if italic {
		b.WriteString("</i>")
	}
	return b.String()
}

func convertBasicHTMLToASS(s string) string {
	// Convert <font color="#RRGGBB"> to ASS {\c&HBBGGRR&}
	s = fontColorRe.ReplaceAllStringFunc(s, func(match string) string {
		m := fontColorRe.FindStringSubmatch(match)
		if len(m) < 2 || len(m[1]) != 6 {
			return ""
		}
		rgb := strings.ToUpper(m[1])
		bgr := rgb[4:6] + rgb[2:4] + rgb[0:2]
		return `{\c&H` + bgr + `&}`
	})
	s = strings.NewReplacer(
		"</font>", `{\c}`, "</FONT>", `{\c}`,
		"<i>", `{\i1}`, "</i>", `{\i0}`, "<I>", `{\i1}`, "</I>", `{\i0}`,
		"<b>", `{\b1}`, "</b>", `{\b0}`, "<B>", `{\b1}`, "</B>", `{\b0}`,
		"<u>", `{\u1}`, "</u>", `{\u0}`, "<U>", `{\u1}`, "</U>", `{\u0}`,
		"<s>", `{\s1}`, "</s>", `{\s0}`, "<S>", `{\s1}`, "</S>", `{\s0}`,
	).Replace(s)
	s = htmlTagStripRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00A0", `\h`)
	return s
}

// 以可见字符计宽，保留格式标记的完整边界。
func wrapVisible(body string, zh, en int) string {
	var text []rune
	var spans []string
	for i := 0; i < len(body); {
		if body[i] == '<' {
			if j := strings.IndexByte(body[i:], '>'); j >= 0 {
				tag := body[i : i+j+1]
				if strings.HasPrefix(tag, "<v ") {
					spans = append(spans, tag)
					i += j + 1
					continue
				}
				switch tag {
				case "<i>", "<b>", "<u>", "</i>", "</b>", "</u>":
					spans = append(spans, tag)
					i += j + 1
					continue
				}
			}
		}
		r, n := utf8.DecodeRuneInString(body[i:])
		text = append(text, r)
		spans = append(spans, string(r))
		i += n
	}
	limit := en
	switch DetectLineLanguage(string(text)) {
	case LangZH, LangJA, LangKO:
		limit = zh
	}
	if len(text) <= limit || limit < 1 {
		return body
	}
	breaks := map[int]bool{}
	for pos := 0; len(text)-pos > limit; {
		n := limit
		for j := limit; j > limit/2; j-- {
			if strings.ContainsRune(" ，。？！、,.;:!?", text[pos+j-1]) {
				n = j
				break
			}
		}
		pos += n
		breaks[pos] = true
	}
	var b strings.Builder
	pos := 0
	for _, s := range spans {
		if breaks[pos] && !strings.HasPrefix(s, "</") {
			b.WriteByte('\n')
			delete(breaks, pos)
		}
		b.WriteString(s)
		if utf8.RuneCountInString(s) == 1 {
			pos++
		}
	}
	return b.String()
}
