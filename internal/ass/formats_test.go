// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestSubtitleFormatsBidirectionalAndEdgeCases(t *testing.T) {
	// 1. UTF-16 LE BOM SRT with HTML formatting, <font color>, entities, 1-digit hour
	srtContent := "1\r\n0:00:01,50 --> 00:00:04,250\r\n<I>Hello</I> &amp; <font color=\"#FF8800\">World</font>\r\nLine 2\r\n\r\n" +
		"2\r\n00:00:05,000 --> 00:00:08,000\r\n<b>粗体测试</b>\r\n"
	u16 := utf16.Encode([]rune(srtContent))
	var utf16LE bytes.Buffer
	utf16LE.Write([]byte{0xFF, 0xFE})
	for _, r := range u16 {
		_ = binary.Write(&utf16LE, binary.LittleEndian, r)
	}

	doc, fmtDetected, err := ParseAuto("episode01.srt", bytes.NewReader(utf16LE.Bytes()))
	if err != nil {
		t.Fatalf("ParseAuto UTF-16 SRT failed: %v", err)
	}
	if fmtDetected != FormatSRT {
		t.Fatalf("expected FormatSRT, got %s", fmtDetected)
	}
	if len(doc.Events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(doc.Events))
	}
	if doc.Events[0].StartMS != 1500 || doc.Events[0].EndMS != 4250 {
		t.Fatalf("unexpected timestamps: %d -> %d", doc.Events[0].StartMS, doc.Events[0].EndMS)
	}
	if !strings.Contains(doc.Events[0].RawText, `{\i1}Hello{\i0} & {\c&H0088FF&}World{\c}\NLine 2`) {
		t.Fatalf("unexpected HTML->ASS conversion: %q", doc.Events[0].RawText)
	}

	// 2. WebVTT with short MM:SS.mmm timestamps, NOTE/STYLE blocks, and <v Speaker>
	vtt := "WEBVTT\n\nNOTE ignore this comment\nwith two lines\n\nSTYLE\n::cue { color: white; }\n\n01:02.500 --> 01:05.000 align:middle\n<v Alice>你好世界\n"
	vttDoc, vttFmt, err := ParseAuto("sample.vtt", strings.NewReader(vtt))
	if err != nil || vttFmt != FormatVTT {
		t.Fatalf("ParseAuto VTT failed: fmt=%s err=%v", vttFmt, err)
	}
	if len(vttDoc.Events) != 1 || vttDoc.Events[0].StartMS != 62500 || vttDoc.Events[0].Actor != "Alice" {
		t.Fatalf("unexpected VTT parse result: %+v", vttDoc.Events)
	}

	// 3. ASS -> SRT with out-of-order layers, vector drawing skip, bilingual overlap merge, basic HTML preservation
	assDoc := NewDocument(1920, 1080)
	assDoc.Events = []*Event{
		{ID: NewEventID(), StartMS: 5000, EndMS: 7000, Style: "Default", RawText: `{\i1}后一句{\i0}`},
		{ID: NewEventID(), StartMS: 1000, EndMS: 3000, Style: "Default", RawText: `第一行中文`},
		{ID: NewEventID(), StartMS: 1000, EndMS: 3000, Style: "Default", RawText: `First English Line`},
		{ID: NewEventID(), StartMS: 2000, EndMS: 4000, Style: "Sign", RawText: `{\p1}m 0 0 l 100 0 100 100{\p0}`},
		{ID: NewEventID(), IsComment: true, StartMS: 100, EndMS: 500, Style: "Default", RawText: `hidden comment`},
	}
	var srtOut bytes.Buffer
	if err := assDoc.WriteSRTWithOptions(&srtOut, SRTExportOptions{
		KeepBasicFormatting: true,
		MergeOverlaps:       true,
		UTF8BOM:             true,
	}); err != nil {
		t.Fatalf("WriteSRTWithOptions failed: %v", err)
	}
	s := srtOut.String()
	if !strings.HasPrefix(s, "\uFEFF") {
		t.Fatalf("expected UTF-8 BOM prefix")
	}
	if strings.Contains(s, "m 0 0") || strings.Contains(s, "hidden comment") {
		t.Fatalf("expected drawing & comment lines to be skipped in SRT: %s", s)
	}
	if !strings.Contains(s, "1\n00:00:01,000 --> 00:00:03,000\n第一行中文\nFirst English Line") {
		t.Fatalf("expected chronological sort & bilingual merge: %s", s)
	}
	if !strings.Contains(s, "<i>后一句</i>") {
		t.Fatalf("expected <i> formatting preserved: %s", s)
	}

	// 4. Legacy SSA v4 Alignment mapping (SSA 6 -> ASS 8 Top-Center) & newline sanitization on Write
	ssaRaw := "[Script Info]\nScriptType: v4.00\n\n[V4 Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, TertiaryColour, BackColour, Bold, Italic, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, AlphaLevel, Encoding\nStyle: Top,Arial,48,16777215,65535,0,0,0,0,1,2,1,6,10,10,10,0,1\n\n[Events]\nFormat: Marked, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: Marked=0,0:00:01.00,0:00:03.00,Top,A,0,0,0,,Line1\n"
	ssaDoc, ssaFmt, err := ParseAuto("old.ssa", strings.NewReader(ssaRaw))
	if err != nil || ssaFmt != FormatSSA {
		t.Fatalf("ParseAuto SSA failed: fmt=%s err=%v", ssaFmt, err)
	}
	if ssaDoc.Styles[0].Alignment != 8 {
		t.Fatalf("expected SSA alignment 6 -> ASS alignment 8, got %d", ssaDoc.Styles[0].Alignment)
	}
	// Verify literal newline in RawText is sanitized to \N on ASS Write
	ssaDoc.Events[0].RawText = "First\nSecond"
	if !strings.Contains(ssaDoc.String(), `First\NSecond`) {
		t.Fatalf("expected literal newline sanitized to \\N on ASS Write")
	}

	// 5. LRC multi-timestamp chronological sort fix
	lrc := "[00:10.00][01:00.00]Chorus\n[00:20.00]Verse 2\n"
	lrcDoc, err := ParseLRC(strings.NewReader(lrc))
	if err != nil || len(lrcDoc.Events) != 3 {
		t.Fatalf("ParseLRC failed: %v", err)
	}
	if lrcDoc.Events[0].StartMS != 10000 || lrcDoc.Events[0].EndMS != 20000 {
		t.Fatalf("expected first chorus cue to end at Verse 2 (20000ms), got %d -> %d", lrcDoc.Events[0].StartMS, lrcDoc.Events[0].EndMS)
	}

	// 6. Real file-to-file ConvertSubtitleFile (ASS -> SRT -> VTT -> ASS)
	dir := t.TempDir()
	assFile := filepath.Join(dir, "in.ass")
	srtFile := filepath.Join(dir, "out.srt")
	vttFile := filepath.Join(dir, "out.vtt")
	backASS := filepath.Join(dir, "back.ass")
	_ = os.WriteFile(assFile, []byte(assDoc.String()), 0o644)

	rep1, err := ConvertSubtitleFile(assFile, srtFile, ConvertOptions{TargetFormat: FormatSRT, SRT: SRTExportOptions{MergeOverlaps: true}})
	if err != nil || rep1.OutputEvents != 2 {
		t.Fatalf("ASS->SRT failed: rep=%+v err=%v", rep1, err)
	}
	rep2, err := ConvertSubtitleFile(srtFile, vttFile, ConvertOptions{TargetFormat: FormatVTT})
	if err != nil || rep2.OutputEvents != 2 {
		t.Fatalf("SRT->VTT failed: rep=%+v err=%v", rep2, err)
	}
	rep3, err := ConvertSubtitleFile(vttFile, backASS, ConvertOptions{TargetFormat: FormatASS, PlayResX: 1920, PlayResY: 1080})
	if err != nil || rep3.OutputEvents != 2 {
		t.Fatalf("VTT->ASS failed: rep=%+v err=%v", rep3, err)
	}
}

func TestSnapshotSourceAndTimePrecision(t *testing.T) {
	src := SampleDocument()
	src.Fonts = []EmbeddedFont{{FileName: "test.ttf", Lines: []string{"ABC"}}}
	src.RawSections["附加信息"] = []string{"原值"}
	src.SectionOrder = append(src.SectionOrder, "附加信息")
	raw := []byte{0xff, 0xfe}
	for _, ch := range utf16.Encode([]rune(src.String())) {
		raw = binary.LittleEndian.AppendUint16(raw, ch)
	}
	d, err := Parse(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	d.Events[0].LowConfWords = []string{"原文"}
	c := d.Clone()
	if !bytes.Equal([]byte(c.String()), raw) || strings.ContainsRune(c.RenderText(), 0) {
		t.Fatal("原始字节或渲染编码错误")
	}
	c.Events[0].LowConfWords[0] = "修正"
	c.Fonts[0].Lines[0] = "DEF"
	if !strings.Contains(c.String(), "DEF") || d.Events[0].LowConfWords[0] != "原文" || !bytes.Equal([]byte(d.String()), raw) {
		t.Fatal("快照未隔离")
	}
	c = d.Clone()
	c.RawSections["附加信息"][0] = "修改"
	if !strings.Contains(c.String(), "修改") {
		t.Fatal("额外区段修改未保存")
	}
	for ms, want := range map[int64]string{-1: "0:00:00.00", 59995: "0:01:00.00", 3599995: "1:00:00.00", 360000005: "100:00:00.01"} {
		if got := FormatTimestamp(ms); got != want {
			t.Fatalf("时间 %d 得到 %s", ms, got)
		}
	}
}
