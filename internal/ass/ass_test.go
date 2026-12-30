// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseAndRoundTripLossless(t *testing.T) {
	input := "\uFEFF[Script Info]\n; Header comment\nTitle: Test\nPlayResX: 1920\nPlayResY: 1080\n\n" +
		"[Aegisub Project Garbage]\nLast Style Storage: Default\n\n" +
		"[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n" +
		"Style: Default,Arial,54,&H00FFFFFF,&H000000FF,&H00000000,&H80000000,-1,0,0,0,100,100,0,0,1,2,1,2,20,20,30,1\n\n" +
		"[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n" +
		"Dialogue: 0,0:00:01.25,0:00:04.50,Default,Alice,0,0,0,,{\\pos(960,540)\\fad(200,200)}Hello, world!\n" +
		"Comment: 1,0:00:05.00,0:00:06.00,Default,,0,0,0,template line,!retime(\"line\")!\n"

	doc, err := Parse(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if w, h := doc.PlayRes(); w != 1920 || h != 1080 {
		t.Fatalf("unexpected PlayRes %dx%d", w, h)
	}
	if len(doc.Events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(doc.Events))
	}
	if doc.Events[0].StartMS != 1250 || doc.Events[0].EndMS != 4500 {
		t.Fatalf("unexpected times: %d..%d", doc.Events[0].StartMS, doc.Events[0].EndMS)
	}
	if !strings.Contains(doc.Events[0].RawText, "Hello, world!") {
		t.Fatalf("comma inside text lost: %q", doc.Events[0].RawText)
	}
	if !doc.Events[1].IsComment {
		t.Fatalf("expected comment row")
	}
	if len(doc.RawSections["Aegisub Project Garbage"]) != 1 {
		t.Fatalf("lost garbage section")
	}
	var exact bytes.Buffer
	if err := doc.Write(&exact); err != nil || exact.String() != input {
		t.Fatalf("未修改文档没有原样写回: err=%v", err)
	}
	doc.SetScriptInfo("Title", "Changed")
	if exact.Len() == 0 {
		t.Fatal("原始数据为空")
	}

	out := doc.String()
	doc2, err := Parse(strings.NewReader(out))
	if err != nil {
		t.Fatalf("roundtrip Parse failed: %v", err)
	}
	if len(doc2.Events) != 2 || doc2.Events[0].RawText != doc.Events[0].RawText {
		t.Fatalf("roundtrip mismatch: %q vs %q", doc2.Events[0].RawText, doc.Events[0].RawText)
	}
}

func TestTagsAndCleanup(t *testing.T) {
	raw := `{\blur2}{\blur4\pos(100,200)\fad(100,150)}Test\NLine`
	cleaned := CleanRedundantTags(raw)
	if strings.Contains(cleaned, `\blur2`) || !strings.Contains(cleaned, `\blur4`) {
		t.Fatalf("expected deduplicated blur tag, got %q", cleaned)
	}
	x, y, ok := ExtractPos(cleaned)
	if !ok || x != 100 || y != 200 {
		t.Fatalf("ExtractPos failed: %v %v %v", x, y, ok)
	}
	if !HasFadeOnlyAnimation(cleaned) {
		t.Fatalf("expected fade-only animation")
	}
	if StripTags(cleaned) != "Test\nLine" {
		t.Fatalf("StripTags got %q", StripTags(cleaned))
	}
}

func TestUndoRedo(t *testing.T) {
	doc := SampleDocument()
	hist := NewHistory(10)
	orig := doc.Events[0].RawText
	if err := hist.Commit(doc, "edit", func(d *Document) error {
		d.Events[0].RawText = "Modified"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if doc.Events[0].RawText != "Modified" {
		t.Fatal("commit did not apply")
	}
	if _, ok := hist.Undo(doc); !ok || doc.Events[0].RawText != orig {
		t.Fatalf("undo failed: %q", doc.Events[0].RawText)
	}
	if _, ok := hist.Redo(doc); !ok || doc.Events[0].RawText != "Modified" {
		t.Fatalf("redo failed: %q", doc.Events[0].RawText)
	}
}

func TestSRTAndLRC(t *testing.T) {
	srt := "1\n00:00:01,500 --> 00:00:03,250\n<i>Line 1</i>\nLine 2\n\n"
	doc, err := ParseSRT(strings.NewReader(srt))
	if err != nil || len(doc.Events) != 1 || doc.Events[0].StartMS != 1500 {
		t.Fatalf("ParseSRT failed: %v, events=%d", err, len(doc.Events))
	}
	var out bytes.Buffer
	if err := doc.WriteSRT(&out); err != nil || !strings.Contains(out.String(), "00:00:01,500 --> 00:00:03,250") {
		t.Fatalf("WriteSRT failed: %v %q", err, out.String())
	}
}
