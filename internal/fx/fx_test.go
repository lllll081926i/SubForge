// SPDX-License-Identifier: GPL-3.0-or-later
package fx_test

import (
	"math"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/fx"
)

func TestFXOperations(t *testing.T) {
	doc := ass.SampleDocument()
	before := len(doc.Events)
	id0 := doc.Events[0].ID

	if n := fx.ApplyBlurAndGlow(doc, map[uint64]bool{id0: true}, 3.0, 4.0, "#38BDF8"); n != 1 {
		t.Fatalf("expected 1 glow expansion, got %d", n)
	}
	if len(doc.Events) != before+1 {
		t.Fatalf("expected +1 event after glow, got %d", len(doc.Events))
	}

	if n := fx.ApplyColorizeGradient(doc, map[uint64]bool{doc.Events[1].ID: true}, "#FFFFFF", "#38BDF8"); n != 1 {
		t.Fatalf("expected 1 colorize, got %d", n)
	}
	if !strings.Contains(doc.Events[1].RawText, `\1c`) {
		t.Fatalf("expected \\1c gradient tags, got %q", doc.Events[1].RawText)
	}

	// Test advanced FX suite: Typewriter, RGB Glitch, Neon Pulse, Clip Wipe, Karaoke Sparkles, Bilingual Split
	advDoc := ass.NewDocument(1920, 1080)
	ev := &ass.Event{ID: ass.NewEventID(), StartMS: 1000, EndMS: 3500, Style: "Default", RawText: `星海就在前方\NThe stars await ahead`}
	advDoc.Events = []*ass.Event{ev}

	if n := fx.SplitBilingual(advDoc, nil, "CN", "EN"); n != 1 || len(advDoc.Events) != 2 {
		t.Fatalf("SplitBilingual failed: n=%d len=%d", n, len(advDoc.Events))
	}
	if n := fx.ApplyTypewriter(advDoc, map[uint64]bool{advDoc.Events[0].ID: true}, 50); n != 1 || !strings.Contains(advDoc.Events[0].RawText, `\alpha&HFF&`) {
		t.Fatalf("ApplyTypewriter failed: %q", advDoc.Events[0].RawText)
	}
	if n := fx.ApplyClipWipe(advDoc, map[uint64]bool{advDoc.Events[1].ID: true}, 400); n != 1 || !strings.Contains(advDoc.Events[1].RawText, `\clip(`) {
		t.Fatalf("ApplyClipWipe failed: %q", advDoc.Events[1].RawText)
	}
	if n := fx.ApplyRGBGlitch(advDoc, map[uint64]bool{advDoc.Events[1].ID: true}, 5.0); n != 1 || len(advDoc.Events) != 4 {
		t.Fatalf("ApplyRGBGlitch failed: n=%d len=%d", n, len(advDoc.Events))
	}
	if n := fx.ApplyNeonPulse(advDoc, map[uint64]bool{advDoc.Events[0].ID: true}, "#38BDF8"); n != 1 {
		t.Fatalf("ApplyNeonPulse failed: n=%d", n)
	}
	if n := fx.ApplyKaraokeSparkleFX(advDoc, map[uint64]bool{advDoc.Events[0].ID: true}, "#38BDF8"); n < 3 {
		t.Fatalf("ApplyKaraokeSparkleFX expected >=3 vector sparkles, got %d", n)
	}

	// Test Quad perspective & Mocha/AE tracking
	quad := [4][2]float64{{100, 100}, {500, 120}, {490, 260}, {110, 240}}
	pt := fx.QuadToPerspective(quad, 1920, 1080)
	tagged := pt.ApplyTo("招牌文字")
	if !strings.Contains(tagged, `\pos(`) || !strings.Contains(tagged, `\frz`) {
		t.Fatalf("expected perspective tags, got %q", tagged)
	}
}

func TestSushiAudioShiftAccuracy(t *testing.T) {
	sr := 16000
	durSec := 6
	src := make([]float32, sr*durSec)
	dst := make([]float32, sr*durSec)
	const trueShiftMS = 460
	shiftSamples := sr * trueShiftMS / 1000

	// Generate distinct multi-burst speech-like bursts + mild background noise
	bursts := [][2]int{{12000, 22000}, {32000, 44000}, {55000, 68000}}
	for _, b := range bursts {
		for i := b[0]; i < b[1]; i++ {
			v := float32(0.75 * math.Sin(2*math.Pi*320*float64(i)/float64(sr)) * math.Sin(2*math.Pi*4*float64(i)/float64(sr)))
			src[i] = v
			if i+shiftSamples < len(dst) {
				dst[i+shiftSamples] = v*0.92 + float32(0.03*math.Sin(float64(i)*0.17))
			}
		}
	}

	gotShift, conf := fx.ComputeAudioShiftMS(src, dst, sr, 2.0)
	if math.Abs(float64(gotShift-trueShiftMS)) > 20 || conf < 0.85 {
		t.Fatalf("Sushi shift mismatch: got %dms (conf %.2f), want ~%dms", gotShift, conf, trueShiftMS)
	}
}

func TestRealSFNTFontAndGlyphCoverageAnalysis(t *testing.T) {
	doc := ass.NewDocument(1920, 1080)
	stCJK := ass.DefaultStyle()
	stCJK.Name = "CJK"
	stCJK.Fontname = "Noto Sans CJK SC"
	stThai := ass.DefaultStyle()
	stThai.Name = "NoCJK"
	stThai.Fontname = "Loma"
	doc.Styles = []ass.Style{stCJK, stThai}
	doc.Events = []*ass.Event{
		{ID: ass.NewEventID(), StartMS: 0, EndMS: 2000, Style: "CJK", RawText: "星海字幕测试 2026"},
		{ID: ass.NewEventID(), StartMS: 2000, EndMS: 4000, Style: "NoCJK", RawText: "Hello 缺字测试"},
	}

	usages := fx.AnalyzeFonts(doc)
	if len(usages) != 2 {
		t.Fatalf("expected 2 font usages, got %d", len(usages))
	}
	for _, u := range usages {
		t.Logf("Font=%q path=%q missing=%v glyphs=%d missingGlyphs=%q coverage=%.1f%%",
			u.Family, u.ResolvedPath, u.Missing, u.UniqueGlyphs, string(u.MissingGlyphs), u.GlyphCoveragePct)
		if u.Family == "Noto Sans CJK SC" && !u.Missing {
			if u.GlyphCoveragePct < 99.0 {
				t.Fatalf("expected Noto Sans CJK SC to cover all CJK+ASCII glyphs, got %.1f%% missing=%q", u.GlyphCoveragePct, string(u.MissingGlyphs))
			}
		}
		if u.Family == "Loma" && !u.Missing {
			if len(u.MissingGlyphs) == 0 {
				t.Fatalf("expected Loma font (non-CJK) to flag missing Chinese glyphs via real SFNT cmap check")
			}
		}
	}
}
