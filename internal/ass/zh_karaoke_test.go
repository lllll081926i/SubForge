// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"strings"
	"testing"
)

func TestConvertZHScript_PreservesTagsAndPhrases(t *testing.T) {
	in := `{\an2\1c&HFFFFFF&\fn微软雅黑}这个软件支持视频硬件加速\N默认设置非常清晰`
	trad := ConvertZHScript(in, true)
	if !strings.HasPrefix(trad, `{\an2\1c&HFFFFFF&\fn微软雅黑}`) {
		t.Fatalf("ASS tag block was modified: %q", trad)
	}
	if !strings.Contains(trad, "這個軟體支援影片硬體加速\\N預設設定非常清晰") {
		t.Fatalf("unexpected S2T output: %q", trad)
	}
	back := ConvertZHScript(trad, false)
	if !strings.Contains(back, "这个软件支持视频硬件加速\\N默认设置非常清晰") {
		t.Fatalf("unexpected T2S round-trip: %q", back)
	}
}

func TestAdjustKaraokeBoundary_PreservesTotalDuration(t *testing.T) {
	raw := `{\fad(150,150)}{\kf40}夜{\kf60}空{\kf50}星`
	prefix, syls := ParseKaraokeSyllables(raw, 1000, 2500)
	if prefix != `{\fad(150,150)}` || len(syls) != 3 {
		t.Fatalf("parse failed: prefix=%q syls=%+v", prefix, syls)
	}
	updated, idx, ok := AdjustKaraokeBoundary(raw, 1000, 2500, 1550)
	if !ok || idx != 0 {
		t.Fatalf("expected syllable 0 adjusted, got idx=%d ok=%v", idx, ok)
	}
	_, syls2 := ParseKaraokeSyllables(updated, 1000, 2500)
	if len(syls2) != 3 {
		t.Fatalf("expected 3 syllables after adjust, got %d", len(syls2))
	}
	totalBefore := syls[0].DurCS + syls[1].DurCS + syls[2].DurCS
	totalAfter := syls2[0].DurCS + syls2[1].DurCS + syls2[2].DurCS
	if totalBefore != totalAfter {
		t.Fatalf("total duration drifted: before=%d after=%d", totalBefore, totalAfter)
	}
	if syls2[0].DurCS != 55 || syls2[1].DurCS != 45 {
		t.Fatalf("expected 55/45 cs split, got %d/%d", syls2[0].DurCS, syls2[1].DurCS)
	}
}

func TestCustomTemplateStyleDefCrossDocSync(t *testing.T) {
	src := NewDocument(1920, 1080)
	customSt := DefaultStyle()
	customSt.Name = "MyNeonTitle"
	customSt.Fontname = "Noto Sans CJK SC"
	customSt.Fontsize = 64
	customSt.Outline = 3.2
	customSt.PrimaryColour = "&H0000D7FF"
	src.UpsertStyle(customSt)
	src.Events = []*Event{{ID: 1, StartMS: 0, EndMS: 2000, Style: "MyNeonTitle", RawText: `{\blur2}测试标题`}}

	tpl, err := CaptureCustomTemplateFromSelection(src, map[uint64]bool{1: true}, "金色标题", "")
	if err != nil {
		t.Fatalf("capture failed: %v", err)
	}
	if tpl.StyleDef == nil || tpl.StyleDef.Name != "MyNeonTitle" || tpl.StyleDef.Fontsize != 64 {
		t.Fatalf("expected full StyleDef captured, got %+v", tpl.StyleDef)
	}

	// Apply to a brand new document that does NOT have MyNeonTitle style
	dst := NewDocument(1920, 1080)
	dst.Events = []*Event{{ID: 10, StartMS: 500, EndMS: 2500, Style: "Default", RawText: "新工程台词"}}
	if n := ApplyCustomTemplateToEvents(dst, map[uint64]bool{10: true}, tpl); n != 1 {
		t.Fatalf("expected 1 applied, got %d", n)
	}
	gotSt := dst.FindStyle("MyNeonTitle")
	if gotSt.Name != "MyNeonTitle" || gotSt.Fontsize != 64 || gotSt.Outline != 3.2 {
		t.Fatalf("expected MyNeonTitle auto-upserted in target doc, got %+v", gotSt)
	}
}
