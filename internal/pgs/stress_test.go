// SPDX-License-Identifier: GPL-3.0-or-later
package pgs

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
)

func TestPGSScenaristStressAndSUPRoundTrip(t *testing.T) {
	// Build a dense 30-cue mixed dialogue + dual-window sign + fade script
	doc := ass.NewDocument(1920, 1080)
	for i := 0; i < 15; i++ {
		base := int64(i * 1500)
		doc.Events = append(doc.Events,
			&ass.Event{
				ID: ass.NewEventID(), Layer: 0, StartMS: base + 100, EndMS: base + 1350,
				Style: "Default", RawText: fmt.Sprintf(`{\fad(150,150)}蓝光母版高密度压力测试第 %02d 句`, i+1),
			},
			&ass.Event{
				ID: ass.NewEventID(), Layer: 2, StartMS: base + 150, EndMS: base + 1300,
				Style: "Default", RawText: fmt.Sprintf(`{\an8\pos(1480,110)}屏幕注释 #%02d`, i+1),
			},
		)
	}

	opt := DefaultScenaristSafeOptions()
	opt.AutoFix = true
	opt.Dither = true
	opt.PerceptualOklab = true
	opt.PaletteAnim = true
	opt.ForbidIndexZero = true

	rend := media.NewASSRenderer(1920, 1080)
	defer rend.Close()

	sets, rep, err := EncodeDocument(doc, rend, FastGoQuantizer{}, opt)
	if err != nil {
		t.Fatalf("EncodeDocument stress failed: %v", err)
	}
	if !rep.Passed {
		t.Fatalf("expected Scenarist Auto-Fix to pass stress test, got issues=%+v", rep.Issues)
	}
	if len(sets) < 15 {
		t.Fatalf("expected >=15 DisplaySets, got %d", len(sets))
	}

	// Write full .sup -> Reverse Parse -> Re-Verify Scenarist compliance
	var supBuf bytes.Buffer
	if err := WriteSUP(&supBuf, sets); err != nil {
		t.Fatalf("WriteSUP failed: %v", err)
	}
	insp, err := InspectSUP(bytes.NewReader(supBuf.Bytes()), opt)
	if err != nil {
		t.Fatalf("InspectSUP round-trip failed: %v", err)
	}
	if insp.UsesIndexZero {
		t.Fatalf("Scenarist violation: exported SUP uses forbidden index 0x00")
	}
	if insp.MaxWindowsUsed > 2 {
		t.Fatalf("Scenarist violation: MaxWindowsUsed=%d > 2", insp.MaxWindowsUsed)
	}
	if !insp.Report.Passed {
		t.Fatalf("InspectSUP re-verification failed: %+v", insp.Report.Issues)
	}
	t.Logf("PGS stress PASS: %d bytes, %d DisplaySets, %d palette anims, maxWindows=%d, peak=%dkbps",
		supBuf.Len(), insp.TotalDisplaySets, insp.PaletteOnlyCount, insp.MaxWindowsUsed, insp.Report.PeakBitrateKbps)
}
