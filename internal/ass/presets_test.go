// SPDX-License-Identifier: GPL-3.0-or-later
package ass_test

import (
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ass"
)

func TestHDRSDRBidirectionalMasteringAndDualBuild(t *testing.T) {
	doc := ass.SampleDocument()
	// Install 上中下英 preset in SDR first
	prep := ass.ApplyBilingualPreset(doc, ass.PresetZHTopENBot, ass.RangeSDR, 1.0)
	if prep.StylesUpserted < 8 {
		t.Fatalf("expected >=8 styles upserted, got %d", prep.StylesUpserted)
	}
	zh := doc.FindStyle("Default")
	en := doc.FindStyle("Secondary_EN")
	if zh.PrimaryColour != ass.ColorZHWhiteASS {
		t.Fatalf("expected Default Chinese white %s, got %s", ass.ColorZHWhiteASS, zh.PrimaryColour)
	}
	if en.PrimaryColour != ass.ColorForeignOchreASS {
		t.Fatalf("expected Secondary_EN bright ochre %s, got %s", ass.ColorForeignOchreASS, en.PrimaryColour)
	}
	if zh.MarginV <= en.MarginV {
		t.Fatalf("expected 上中下英 (Default MarginV %d > Secondary_EN MarginV %d)", zh.MarginV, en.MarginV)
	}
	if zh.Outline < 1.0 || zh.Outline > 2.2 {
		t.Fatalf("expected subtle outline on Chinese style, got %.2f", zh.Outline)
	}

	// 1. One-click SDR -> HDR10 (72% / 203 nits)
	hdrRep := ass.ApplyDynamicRangeMode(doc, ass.RangeHDR10, 0.72)
	if hdrRep.NewMode != ass.RangeHDR10 || doc.YCbCrMatrix() != "TV.2020" {
		t.Fatalf("expected HDR10 TV.2020, got %+v matrix=%s", hdrRep, doc.YCbCrMatrix())
	}
	r, g, b, _, ok := ass.ParseASSColor(doc.FindStyle("Default").PrimaryColour)
	if !ok || r < 175 || r > 192 || r != g || g != b {
		t.Fatalf("expected HDR10 dimmed white ~184, got (%d,%d,%d)", r, g, b)
	}

	// 2. Re-applying HDR10 at 72% must be idempotent (no double-darkening!)
	_ = ass.ApplyDynamicRangeMode(doc, ass.RangeHDR10, 0.72)
	r2, _, _, _, _ := ass.ParseASSColor(doc.FindStyle("Default").PrimaryColour)
	if r2 != r {
		t.Fatalf("expected idempotent HDR10 calibration, got %d -> %d", r, r2)
	}

	// 3. One-click HDR10 -> SDR brighten restore (back to pure 255 white & TV.709!)
	sdrRep := ass.ApplyDynamicRangeMode(doc, ass.RangeSDR, 1.0)
	if sdrRep.NewMode != ass.RangeSDR || doc.YCbCrMatrix() != "TV.709" {
		t.Fatalf("expected SDR TV.709 restore, got %+v", sdrRep)
	}
	r3, g3, b3, _, _ := ass.ParseASSColor(doc.FindStyle("Default").PrimaryColour)
	if r3 < 252 || g3 < 252 || b3 < 252 {
		t.Fatalf("expected SDR brighten restore to ~255 white, got (%d,%d,%d)", r3, g3, b3)
	}

	// 4. Dual HDR + SDR builder
	sdrDoc, hdrDoc := ass.BuildDualHDRSDRDocuments(doc, 0.70)
	if sdrDoc.YCbCrMatrix() != "TV.709" || hdrDoc.YCbCrMatrix() != "TV.2020" {
		t.Fatalf("dual build matrix mismatch: sdr=%s hdr=%s", sdrDoc.YCbCrMatrix(), hdrDoc.YCbCrMatrix())
	}
	sr, _, _, _, _ := ass.ParseASSColor(sdrDoc.FindStyle("Default").PrimaryColour)
	hr, _, _, _, _ := ass.ParseASSColor(hdrDoc.FindStyle("Default").PrimaryColour)
	if sr <= hr+50 {
		t.Fatalf("expected SDR white (%d) significantly brighter than HDR dimmed (%d)", sr, hr)
	}
}

func TestBilingualPresetsAndASSTagTemplates(t *testing.T) {
	doc := ass.SampleDocument()

	// Verify 上中下日 vs 上日下中 vertical placement
	ass.ApplyBilingualPreset(doc, ass.PresetZHTopJABot, ass.RangeSDR, 1.0)
	if doc.FindStyle("Default").MarginV <= doc.FindStyle("Secondary_JA").MarginV {
		t.Fatalf("expected 上中下日 Default above Secondary_JA")
	}
	ass.ApplyBilingualPreset(doc, ass.PresetJATopZHBot, ass.RangeSDR, 1.0)
	if doc.FindStyle("Secondary_JA").MarginV <= doc.FindStyle("Default").MarginV {
		t.Fatalf("expected 上日下中 Secondary_JA above Default")
	}

	// Verify all 17 ASS tag templates (花字 / 特效 / 翻译 / 歌词 / 卡拉OK) apply cleanly
	target := map[uint64]bool{doc.Events[0].ID: true}
	for _, p := range ass.ASSTagPresetCatalog() {
		doc.Events[0].RawText = "测试字幕行\nTest Subtitle Line"
		n, name := ass.ApplyTagPresetToEvents(doc, target, p.ID)
		if n != 1 || name == "" {
			t.Fatalf("preset %s failed to apply: n=%d name=%q", p.ID, n, name)
		}
		if doc.Events[0].Style != p.StyleName {
			t.Fatalf("preset %s expected style %s, got %s", p.ID, p.StyleName, doc.Events[0].Style)
		}
		if p.Category == ass.TagCatKaraoke && !ass.HasKaraokeTags(doc.Events[0].RawText) {
			t.Fatalf("karaoke preset %s did not inject karaoke tags: %s", p.ID, doc.Events[0].RawText)
		}
		if p.ID == "tl_bilingual_inline" && (!strings.Contains(doc.Events[0].RawText, `\N`) || !strings.Contains(doc.Events[0].RawText, "6BC9F2")) {
			t.Fatalf("bilingual inline preset missing bright ochre / newline: %s", doc.Events[0].RawText)
		}
	}
}

func TestVSFilterModEngineAndFansubLint(t *testing.T) {
	doc := ass.SampleDocument()
	doc.SetScriptInfo("ScaledBorderAndShadow", "no")
	doc.SetScriptInfo("YCbCr Matrix", "TV.709")
	doc.Events[0].StartMS = 0
	doc.Events[0].EndMS = 200
	doc.Events[0].RawText = `{\1vc(&HFFFFFF&,&HF8BD38&,&HFFFFFF&,&H6BC9F2&)\fsc120\jitter(3,3,2,2,40,1)\fad(180,180)}Mod测试\n第二行`

	// 1. Parse VSFilterMod tags
	st := ass.ParseVSFilterModTags(doc.Events[0].RawText)
	if !st.HasModTags || !st.HasPrimaryVC || !st.HasUniformFSC || !st.HasJitter {
		t.Fatalf("expected VSFilterMod tags parsed, got %+v", st)
	}
	if st.UniformFSC != 120 {
		t.Fatalf("expected fsc=120, got %.1f", st.UniformFSC)
	}
	compat := ass.AnalyzeModCompatibility(doc)
	if compat.EventsUsingMod != 1 {
		t.Fatalf("expected 1 event using Mod, got %d", compat.EventsUsingMod)
	}

	// 2. HDR scaling must also scale \1vc 4-corner colors
	ass.ApplyDynamicRangeMode(doc, ass.RangeHDR10, 0.72)
	stHDR := ass.ParseVSFilterModTags(doc.Events[0].RawText)
	if stHDR.PrimaryVC[0].R > 195 {
		t.Fatalf("expected \\1vc white scaled down for HDR10, got R=%d", stHDR.PrimaryVC[0].R)
	}

	// 3. Fansub linter catches ScaledBorderAndShadow, fad overflow, soft newline, and strict libass Mod tags
	issues := ass.LintFansubDocument(doc, ass.RangeHDR10, ass.FilterEngineLibassStrict)
	if len(issues) < 4 {
		t.Fatalf("expected >=4 fansub lint issues, got %d: %+v", len(issues), issues)
	}

	// 4. One-click AutoFix repairs all auto-fixable issues including transpiling Mod -> standard libass
	fixed, actions := ass.AutoFixFansubIssues(doc, ass.RangeHDR10, ass.FilterEngineLibassStrict)
	if fixed == 0 || len(actions) == 0 {
		t.Fatalf("expected auto-fixes applied, got fixed=%d", fixed)
	}
	if strings.Contains(doc.Events[0].RawText, `\1vc`) || strings.Contains(doc.Events[0].RawText, `\jitter`) {
		t.Fatalf("expected strict libass auto-fix to transpile Mod tags: %s", doc.Events[0].RawText)
	}
	if !strings.Contains(doc.Events[0].RawText, `\fscx120\fscy120`) {
		t.Fatalf("expected \\fsc120 expanded to \\fscx120\\fscy120: %s", doc.Events[0].RawText)
	}

	// 5. Non-destructive preview doc must work for both layout: and tag presets without touching user doc
	prevDoc := ass.BuildNonDestructivePreviewDoc("mod_vc_neon", ass.PresetZHTopJABot, ass.RangeHDR10, 0.72, "")
	if len(prevDoc.Events) != 1 || !strings.Contains(prevDoc.Events[0].RawText, `\1vc`) {
		t.Fatalf("expected non-destructive preview doc with \\1vc, got %+v", prevDoc.Events)
	}
	layoutPrev := ass.BuildNonDestructivePreviewDoc("layout:zh_top_ja_bot", ass.PresetZHTopJABot, ass.RangeSDR, 1.0, "")
	if len(layoutPrev.Events) != 2 || layoutPrev.FindStyle("Secondary_JA").PrimaryColour != ass.ColorForeignOchreASS {
		t.Fatalf("expected bilingual layout preview with ochre JA style")
	}
}

