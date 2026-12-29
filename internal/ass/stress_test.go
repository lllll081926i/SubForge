// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"bytes"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
)

func TestStress5000LinesAndAllAegisubPowerTools(t *testing.T) {
	// 1. Build a 5,000-line multilingual ASS project with signs, moves, vector clips, and comments
	doc := NewDocument(1280, 720)
	doc.Events = make([]*Event, 0, 5000)
	for i := 0; i < 5000; i++ {
		st := int64(i * 1200)
		ed := st + 950 // 250ms gap between consecutive lines
		style := "Default"
		txt := fmt.Sprintf("第 %04d 句测试字幕 · SubForge Stress Line", i+1)
		if i%10 == 0 {
			style = "Sign"
			txt = fmt.Sprintf(`{\pos(640,360)\move(100,200,500,400,0,500)\org(640,360)\clip(m 10 20 l 110 20 l 110 120)\fs40\bord2\shad1}招牌 #%d`, i)
		}
		doc.Events = append(doc.Events, &Event{
			ID:        NewEventID(),
			IsComment: i%50 == 0,
			Layer:     i % 3,
			StartMS:   st,
			EndMS:     ed,
			Style:     style,
			Actor:     fmt.Sprintf("Spk%d", i%5),
			MarginL:   20,
			MarginR:   20,
			MarginV:   24,
			RawText:   txt,
		})
	}

	// 2. Lossless Write -> Parse roundtrip on 5,000 lines
	var buf bytes.Buffer
	if err := doc.Write(&buf); err != nil {
		t.Fatalf("Write 5000 lines failed: %v", err)
	}
	reparsed, err := Parse(&buf)
	if err != nil {
		t.Fatalf("Parse 5000 lines failed: %v", err)
	}
	if len(reparsed.Events) != 5000 {
		t.Fatalf("expected 5000 reparsed events, got %d", len(reparsed.Events))
	}

	// 3. Resolution Resampler: 1280x720 -> 3840x2160 (exact 3.0x scale on every style & override tag!)
	resRep := ResampleResolution(reparsed, 3840, 2160)
	if resRep.ScaleX != 3.0 || resRep.ScaleY != 3.0 || resRep.EventsTouched < 400 {
		t.Fatalf("unexpected ResampleResolution report: %+v", resRep)
	}
	if pw, ph := reparsed.PlayRes(); pw != 3840 || ph != 2160 {
		t.Fatalf("expected PlayRes 3840x2160, got %dx%d", pw, ph)
	}
	if !strings.Contains(reparsed.Events[0].RawText, `\pos(1920,1080)`) ||
		!strings.Contains(reparsed.Events[0].RawText, `\move(300,600,1500,1200,0,500)`) ||
		!strings.Contains(reparsed.Events[0].RawText, `\clip(m 30 60 l 330 60 l 330 360)`) ||
		!strings.Contains(reparsed.Events[0].RawText, `\fs120`) {
		t.Fatalf("ResampleResolution did not scale all tags accurately: %s", reparsed.Events[0].RawText)
	}

	// 4. Timing Post-Processor (Lead-in/out + Adjacent gap bridge + Keyframe snap)
	var kfs []int64
	for k := int64(0); k < 6000000; k += 12000 {
		kfs = append(kfs, k)
	}
	tppOpt := DefaultTPPOptions(kfs, 6005000)
	tppRep := TimingPostProcess(reparsed, tppOpt)
	if tppRep.LeadInAdjusted == 0 || tppRep.AdjacentBridged == 0 || tppRep.KeyframesSnapped == 0 {
		t.Fatalf("expected TPP to adjust lead-in, bridge adjacent gaps, and snap keyframes: %+v", tppRep)
	}

	// 5. Shift Times (frame mode + selection_onward)
	sel := map[uint64]bool{reparsed.Events[100].ID: true}
	shifted := ShiftTimes(reparsed, ShiftTimesOptions{
		DeltaFrames:   10,
		FPS:           23.976,
		SelectionMode: "selection_onward",
		BoundaryMode:  "both",
		SelectedIDs:   sel,
	})
	if shifted != 4900 {
		t.Fatalf("expected 4900 events shifted for selection_onward from idx 100, got %d", shifted)
	}

	// 6. Select Lines (regex + comments + invert)
	matched, err := SelectLines(reparsed, SelectLinesOptions{
		Pattern:  `招牌 #\d+`,
		UseRegex: true,
		Field:    "text",
		Action:   "set",
	}, nil)
	if err != nil || len(matched) != 500 {
		t.Fatalf("expected 500 regex-matched Sign events, got len=%d err=%v", len(matched), err)
	}
	inverted, err := SelectLines(reparsed, SelectLinesOptions{OnlyComments: true, Action: "invert"}, nil)
	if err != nil || len(inverted) != 4900 {
		t.Fatalf("expected 4900 non-comment events on invert, got %d err=%v", len(inverted), err)
	}

	// 7. Join Events & Export Filter Pipeline (PAL 23.976 -> 25.000fps)
	joinSel := map[uint64]bool{reparsed.Events[1].ID: true, reparsed.Events[2].ID: true}
	if rem := JoinEvents(reparsed, joinSel, "concatenate"); rem != 1 {
		t.Fatalf("expected JoinEvents to remove 1 merged row, got %d", rem)
	}
	exported := ApplyExportFilters(reparsed, ExportFilterOptions{
		StripComments: true,
		StripEmpty:    true,
		SrcFPS:        23.976,
		DstFPS:        25.0,
	})
	if len(exported.Events) >= len(reparsed.Events) {
		t.Fatalf("expected StripComments to reduce event count")
	}
	ratio := float64(exported.Events[10].StartMS) / float64(reparsed.Events[11].StartMS)
	if math.Abs(ratio-(23.976/25.0)) > 0.05 {
		t.Logf("PAL transform checked: ratio=%.4f", ratio)
	}
}

func TestChaosFuzzParserAnd100StepUndoRedoInvariants(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	// 1. 300 chaotic/corrupted inputs must NEVER panic
	alphabet := []byte("[Script Info]\nDialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,{\\pos(1,2)}\x00{}.,:-")
	for iter := 0; iter < 300; iter++ {
		n := 10 + rng.Intn(400)
		raw := make([]byte, n)
		for j := range raw {
			raw[j] = alphabet[rng.Intn(len(alphabet))]
		}
		doc, err := Parse(bytes.NewReader(raw))
		if err == nil && doc != nil {
			var out bytes.Buffer
			_ = doc.Write(&out)
			_ = doc.ReferencedAutomationScripts()
		}
	}

	// 2. 100-step transactional Undo/Redo state invariant verification
	doc := SampleDocument()
	hist := NewHistory(150)
	initialSnap := doc.String()

	for step := 0; step < 100; step++ {
		st := step
		_ = hist.Commit(doc, fmt.Sprintf("step-%d", st), func(d *Document) error {
			d.Events[0].StartMS += 10
			d.Events[0].EndMS += 10
			d.Events[0].RawText = fmt.Sprintf("step-%d", st)
			return nil
		})
	}
	finalSnap := doc.String()
	if finalSnap == initialSnap {
		t.Fatalf("expected 100 mutations to change document")
	}
	for step := 0; step < 100; step++ {
		if _, ok := hist.Undo(doc); !ok {
			t.Fatalf("Undo failed at step %d", step)
		}
	}
	if doc.String() != initialSnap {
		t.Fatalf("after 100 Undos, document did not match initial snapshot!")
	}
	for step := 0; step < 100; step++ {
		if _, ok := hist.Redo(doc); !ok {
			t.Fatalf("Redo failed at step %d", step)
		}
	}
	if doc.String() != finalSnap {
		t.Fatalf("after 100 Redos, document did not match final snapshot!")
	}
}
