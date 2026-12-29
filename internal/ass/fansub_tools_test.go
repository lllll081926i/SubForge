// SPDX-License-Identifier: GPL-3.0-or-later
package ass_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ass"
)

func TestBilingualAutoDetectOffsetAlignAndMerge(t *testing.T) {
	// Deliberately pass English as docA and Chinese as docB, with +1200ms time drift
	// AND a 1:2 split English line to verify auto language detection + offset compensation + 1:N grouping!
	enDoc := ass.NewDocument(1920, 1080)
	enDoc.Events = []*ass.Event{
		{ID: 1, StartMS: 2200, EndMS: 3400, Style: "Default", RawText: "The night sky"},
		{ID: 2, StartMS: 3500, EndMS: 4900, Style: "Default", RawText: "is clearer than ever."},
		{ID: 3, StartMS: 6200, EndMS: 8800, Style: "Default", RawText: "Let's head to the observatory."},
		{ID: 4, StartMS: 10200, EndMS: 12600, Style: "Default", RawText: "We promised to meet here."},
	}
	zhDoc := ass.NewDocument(1920, 1080)
	zhDoc.Events = []*ass.Event{
		{ID: 1, StartMS: 1000, EndMS: 3800, Style: "Default", RawText: "昨晚的星空比想象中还要清澈"},
		{ID: 2, StartMS: 5000, EndMS: 7600, Style: "Default", RawText: "我们去观星台吧"},
		{ID: 3, StartMS: 9000, EndMS: 11400, Style: "Default", RawText: "这就是我们约定好的地方"},
	}

	// 1. Dual-track merge (上中下英)
	merged, rep := ass.MergeTwoDocumentsBilingual(enDoc, zhDoc, ass.BilingualMergeOptions{
		AutoShiftOffset: true,
		KeepUnmatched:   true,
		SnapToPrimary:   true,
	})
	if rep.PrimaryLang != ass.LangZH || rep.SecondaryLang != ass.LangEN {
		t.Fatalf("expected auto-detected ZH + EN, got %+v", rep)
	}
	if rep.EstimatedShiftMS > -1000 || rep.EstimatedShiftMS < -1400 {
		t.Fatalf("expected estimated shift around -1200ms, got %dms", rep.EstimatedShiftMS)
	}
	if rep.MatchedPairs != 3 {
		t.Fatalf("expected all 3 pairs matched after offset compensation, got %+v", rep)
	}
	if merged.FindStyle("Default").PrimaryColour != ass.ColorZHWhiteASS {
		t.Fatalf("expected pure white Default style")
	}
	if merged.FindStyle("Secondary_EN").PrimaryColour != ass.ColorForeignOchreASS {
		t.Fatalf("expected bright ochre Secondary_EN style")
	}
	// Verify 1:2 split English cues were cleanly joined on pair 1
	foundJoined := false
	for _, ev := range merged.Events {
		if ev.Style == "Secondary_EN" && strings.Contains(ev.RawText, "The night sky") && strings.Contains(ev.RawText, "clearer than ever") {
			foundJoined = true
		}
	}
	if !foundJoined {
		t.Fatalf("expected 1:2 split English cues joined cleanly on primary cue 1")
	}

	// 2. Inline \N merge mode
	inlineDoc, rep2 := ass.MergeTwoDocumentsBilingual(zhDoc, enDoc, ass.BilingualMergeOptions{
		AutoShiftOffset: true,
		InlineMode:      true,
	})
	if rep2.MatchedPairs != 3 || len(inlineDoc.Events) != 3 {
		t.Fatalf("expected 3 inline merged events, got %d (rep=%+v)", len(inlineDoc.Events), rep2)
	}
	if !strings.Contains(inlineDoc.Events[0].RawText, `\N`) || !strings.Contains(inlineDoc.Events[0].RawText, "6BC9F2") {
		t.Fatalf("expected inline merged line with bright ochre styling: %s", inlineDoc.Events[0].RawText)
	}

	// 3. In-document mixed ZH + EN merge
	mixed := ass.NewDocument(1920, 1080)
	mixed.Events = []*ass.Event{
		{ID: 1, StartMS: 1000, EndMS: 3000, Style: "Default", RawText: "你好世界"},
		{ID: 2, StartMS: 1050, EndMS: 2950, Style: "Default", RawText: "Hello world"},
	}
	rep3 := ass.MergeInDocumentBilingual(mixed, ass.BilingualMergeOptions{InlineMode: true})
	if rep3.MatchedPairs != 1 || len(mixed.Events) != 1 {
		t.Fatalf("expected in-doc merge to combine 2 mixed lines into 1, got %d (%+v)", len(mixed.Events), rep3)
	}
}

func TestFansubTextPolishAutoBreakAndCheck(t *testing.T) {
	doc := ass.NewDocument(1920, 1080)
	doc.Events = []*ass.Event{
		{ID: 1, StartMS: 0, EndMS: 3000, Style: "Default", RawText: `{\fad(150,150)}昨晚10:30的星空，比3.14倍想象中还要清澈呢。`},
		{ID: 2, StartMS: 3200, EndMS: 6000, Style: "Default", RawText: `欢迎使用SubForge制作第2季15px高清字幕！！！`},
		{ID: 3, StartMS: 6200, EndMS: 8000, Style: "Default", RawText: `[MUSIC] (sighs) JOHN: >> Hello,world...`},
		{ID: 4, StartMS: 8200, EndMS: 9000, Style: "Default", RawText: `[LAUGHTER]`},
		{ID: 5, StartMS: 9200, EndMS: 13000, Style: "Default", RawText: `只要我们一直沿着这条路走下去 但是绝对不能回头看 就一定能够到达目的地`},
	}

	// Pre-check detects punctuation, overlong line, SDH, Pangu spacing, and repeated punct
	issues := ass.CheckSubtitleTextQuality(doc, 16, 42)
	if len(issues) < 5 {
		t.Fatalf("expected >=5 text quality issues, got %d: %+v", len(issues), issues)
	}

	opts := ass.DefaultFansubPolishOptions()
	opts.AutoSplitLongCues = true
	rep := ass.PolishDocumentText(doc, nil, opts)
	if rep.PunctCleaned == 0 || rep.PanguFixed == 0 || rep.SDHRemoved == 0 || rep.EmptyRemoved != 1 {
		t.Fatalf("unexpected polish report: %+v", rep)
	}

	// Event 1: comma -> space, trailing 。 removed, 10:30 and 3.14 and {\fad(150,150)} preserved!
	e1 := doc.Events[0].RawText
	if !strings.HasPrefix(e1, `{\fad(150,150)}`) || !strings.Contains(e1, "10:30") || !strings.Contains(e1, "3.14") {
		t.Fatalf("tag/time/decimal corrupted: %s", e1)
	}
	if strings.Contains(e1, "，") || strings.HasSuffix(e1, "。") {
		t.Fatalf("expected dialogue comma/trailing period removed: %s", e1)
	}

	// Event 2: Pangu spacing + smart semantic \N break + collapsed repeated ！ + 15px preserved!
	e2 := doc.Events[1].RawText
	if !strings.Contains(e2, "使用 SubForge") || !strings.Contains(e2, "第 2 季") || !strings.Contains(e2, "15px") || strings.Contains(e2, "！！！") {
		t.Fatalf("expected Pangu spacing & single !: %s", e2)
	}

	// Event 3: SDH stripped + >> normalized to — + English comma space
	e3 := doc.Events[2].RawText
	if strings.Contains(e3, "[MUSIC]") || strings.Contains(e3, "JOHN:") || !strings.Contains(e3, "Hello, world") {
		t.Fatalf("expected SDH stripped & English normalized: %s", e3)
	}

	// Event 5 (34+ CJK chars, 3.8s): auto-split into 2 consecutive timed events!
	if rep.LinesSplit < 1 {
		t.Fatalf("expected overlong 34-char Chinese event to split into 2 cues, rep=%+v", rep)
	}
}

func TestCustomTemplateMultiLangCaptureAndPersistence(t *testing.T) {
	doc := ass.NewDocument(1920, 1080)
	doc.Events = []*ass.Event{
		{ID: 10, StartMS: 1000, EndMS: 3000, Style: "Default", RawText: `{\an5\1vc(&HFFF2B8&,&HF8BD38&,&HFFFFFF&,&H6BC9F2&)}星海之约`},
		{ID: 11, StartMS: 1000, EndMS: 3000, Style: "Secondary_EN", RawText: `Promise of the Starry Sea`},
		{ID: 12, StartMS: 1000, EndMS: 3000, Style: "Secondary_JA", RawText: `星海の約束`},
	}

	sel := map[uint64]bool{10: true, 11: true, 12: true}
	tpl, err := ass.CaptureCustomTemplateFromSelection(doc, sel, "剧场版流光双语", "")
	if err != nil {
		t.Fatalf("capture failed: %v", err)
	}
	if !tpl.RequiresMod || tpl.SampleByLang["zh"] != "星海之约" || tpl.SampleByLang["en"] != "Promise of the Starry Sea" || tpl.SampleByLang["ja"] != "星海の約束" {
		t.Fatalf("expected multi-lang capture + Mod flag, got %+v", tpl)
	}

	// Save & reload persistence
	path := filepath.Join(t.TempDir(), "custom_templates.json")
	lib := ass.NewCustomTemplateLibrary()
	lib.Templates = append(lib.Templates, tpl)
	lib.CustomPreviewTxt["zh"] = tpl.SampleByLang["zh"]
	lib.CustomPreviewTxt["en"] = tpl.SampleByLang["en"]
	if err := lib.Save(path); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	reloaded := ass.LoadCustomTemplateLibrary(path)
	if len(reloaded.Templates) != 1 || reloaded.CustomPreviewTxt["en"] != "Promise of the Starry Sea" {
		t.Fatalf("reload mismatch: %+v", reloaded)
	}

	// Non-destructive preview & apply
	prevDoc := ass.BuildCustomTemplatePreviewDoc(tpl, ass.PresetZHTopENBot, ass.RangeHDR10, 0.72)
	if len(prevDoc.Events) != 1 || !strings.Contains(prevDoc.Events[0].RawText, "星海之约") {
		t.Fatalf("unexpected custom template preview doc: %+v", prevDoc.Events)
	}
	n := ass.ApplyCustomTemplateToEvents(doc, map[uint64]bool{11: true}, tpl)
	if n != 1 || !strings.Contains(doc.Events[1].RawText, `\1vc`) {
		t.Fatalf("expected custom template applied to event 11: %s", doc.Events[1].RawText)
	}
}
