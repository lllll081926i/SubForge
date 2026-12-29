// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"strings"
	"testing"
)

func TestAegisub35ResolutionMatrixSyncAndHardening(t *testing.T) {
	// 1. Aspect ratio matches (1280x720 script vs 1920x1080 video, both 16:9 TV.709) -> Aegisub 3.5 should NOT nag!
	doc := NewDocument(1280, 720)
	doc.SetLayoutRes(1280, 720)
	doc.SetYCbCrMatrix("TV.709")
	m := CheckResolutionAndMatrixSync(doc, 1920, 1080, "bt709")
	if m.NeedsSync {
		t.Fatalf("expected matching 16:9 aspect ratio & TV.709 not to nag, got %+v", m)
	}

	// 2. HDR BT.2020 video vs TV.709 script -> should flag MatrixMismatch
	m2 := CheckResolutionAndMatrixSync(doc, 3840, 2160, "bt2020nc")
	if !m2.NeedsSync || !m2.MatrixMismatch || m2.VideoMatrix != "TV.2020" {
		t.Fatalf("expected BT.2020 matrix mismatch, got %+v", m2)
	}
	SyncWithVideo(doc, 3840, 2160, "bt2020nc")
	if lx, ly := doc.LayoutRes(); lx != 3840 || ly != 2160 || doc.YCbCrMatrix() != "TV.2020" {
		t.Fatalf("SyncWithVideo failed: layout=%dx%d matrix=%s", lx, ly, doc.YCbCrMatrix())
	}

	// 3. CVE-2026-92705 NUL-byte smuggling & automation script extraction
	malicious := "[Script Info]\nTitle: Test\x00Hidden\n[Aegisub Project Garbage]\nAutomation Scripts: evil.exe\x00.lua|safe_macro.lua|bad.bat\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:03.00,Default,,0,0,0,,Hello\n"
	parsed, err := Parse(strings.NewReader(malicious))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if strings.Contains(parsed.GetScriptInfo("Title"), "\x00") {
		t.Fatalf("embedded NUL byte was not sanitized")
	}
	scripts := parsed.ReferencedAutomationScripts()
	if len(scripts) != 2 || scripts[0] != "evil.exe.lua" || scripts[1] != "safe_macro.lua" {
		t.Fatalf("unexpected sanitized automation script list: %+v", scripts)
	}
}

func TestLinearStretchAndCleanFragmentedTimings(t *testing.T) {
	doc := NewDocument(1920, 1080)
	doc.Events = []*Event{
		{ID: NewEventID(), StartMS: 10000, EndMS: 12000, Style: "Default", RawText: "Line 1"},
		{ID: NewEventID(), StartMS: 20000, EndMS: 22000, Style: "Default", RawText: "Line 2"},
	}
	// Stretch [10s..20s] -> [12s..24s] (scale 1.2x)
	moved := LinearStretchTiming(doc, 10000, 20000, 12000, 24000, nil)
	if moved != 2 {
		t.Fatalf("expected 2 events stretched, got %d", moved)
	}
	if doc.Events[0].StartMS != 12000 || doc.Events[1].StartMS != 24000 || doc.Events[0].EndMS != 14400 {
		t.Fatalf("unexpected stretched timestamps: ev0=%d..%d ev1=%d..%d",
			doc.Events[0].StartMS, doc.Events[0].EndMS, doc.Events[1].StartMS, doc.Events[1].EndMS)
	}

	// Clean fragmented AI timings (0ms ghost, short flash, tiny gap)
	doc2 := NewDocument(1920, 1080)
	doc2.Events = []*Event{
		{ID: NewEventID(), StartMS: 1000, EndMS: 1000, Style: "Default", RawText: "Ghost"},
		{ID: NewEventID(), StartMS: 2000, EndMS: 2150, Style: "Default", RawText: "Uh"},
		{ID: NewEventID(), StartMS: 2200, EndMS: 2400, Style: "Default", RawText: "okay"},
		{ID: NewEventID(), StartMS: 5000, EndMS: 5150, Style: "Default", RawText: "Short"},
	}
	rep := CleanFragmentedTimings(doc2, 600, 100)
	if rep.RemovedZeroLines != 1 || rep.MergedAdjacent != 1 || rep.ExtendedShort < 2 {
		t.Fatalf("unexpected cleanup report: %+v", rep)
	}
	if len(doc2.Events) != 2 || doc2.Events[0].RawText != "Uh okay" || doc2.Events[1].DurationMS() < 600 {
		t.Fatalf("unexpected cleaned events: %+v", doc2.Events)
	}
}
