// SPDX-License-Identifier: GPL-3.0-or-later
package ui_test

import (
	"testing"

	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ui"
)

func TestHumanErgonomicsWorkflow(t *testing.T) {
	store := app.NewStore()
	defer store.Close()

	tester := mui.NewTester(func() {
		ui.AppView(store)
	}, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// 1. Live typing preview + coalesced single Undo + verify typing space/q/w/e/r never triggers playback
	origText := store.Doc.Events[0].RawText
	store.EditText.Set("quiet world 实时预览测试")
	tester.Frame()
	if store.Doc.Events[0].RawText != "quiet world 实时预览测试" {
		t.Fatalf("expected live typing preview to sync into Doc event immediately, got %q", store.Doc.Events[0].RawText)
	}
	if store.IsPlaying.Peek() {
		t.Fatalf("typing into EditText must never trigger playback")
	}
	// Single Ctrl+Z must cleanly restore original text in one step!
	store.Undo()
	tester.Frame()
	if store.Doc.Events[0].RawText != origText || store.EditText.Peek() != origText {
		t.Fatalf("expected single Undo to restore %q, got doc=%q edit=%q", origText, store.Doc.Events[0].RawText, store.EditText.Peek())
	}

	// 2. Inline metadata editing: Style, Actor, Layer, Start/End timestamps (all Undoable!)
	store.SetActiveLineStyle("Sign_Top")
	if store.Doc.Events[0].Style != "Sign_Top" || store.EditStyle.Peek() != "Sign_Top" {
		t.Fatalf("SetActiveLineStyle failed: doc=%q edit=%q", store.Doc.Events[0].Style, store.EditStyle.Peek())
	}
	store.Undo()
	if store.Doc.Events[0].Style != "Default" {
		t.Fatalf("Undo SetActiveLineStyle failed: got %q", store.Doc.Events[0].Style)
	}

	store.SetActiveLineActor("主角")
	if store.Doc.Events[0].Actor != "主角" {
		t.Fatalf("SetActiveLineActor failed: got %q", store.Doc.Events[0].Actor)
	}
	store.SetActiveLineLayer("L3")
	if store.Doc.Events[0].Layer != 3 || store.EditLayer.Peek() != "L3" {
		t.Fatalf("SetActiveLineLayer failed: layer=%d edit=%q", store.Doc.Events[0].Layer, store.EditLayer.Peek())
	}
	if err := store.CommitActiveLineTimes("0:00:01.50", "0:00:04.50"); err != nil {
		t.Fatalf("CommitActiveLineTimes failed: %v", err)
	}
	if store.Doc.Events[0].StartMS != 1500 || store.Doc.Events[0].EndMS != 4500 {
		t.Fatalf("expected 1500..4500ms, got %d..%d", store.Doc.Events[0].StartMS, store.Doc.Events[0].EndMS)
	}
	store.Undo()

	// 3. One-click + 新行 (Ctrl+N) inserts right after active row and selects it
	beforeCount := len(store.Doc.Events)
	if err := tester.Click("+ 新行"); err != nil {
		t.Fatalf("click + 新行 failed: %v", err)
	}
	tester.Frame()
	if len(store.Doc.Events) != beforeCount+1 {
		t.Fatalf("expected + 新行 to add 1 event, got %d -> %d", beforeCount, len(store.Doc.Events))
	}
	store.Undo()
	if len(store.Doc.Events) != beforeCount {
		t.Fatalf("expected Undo to remove newly inserted row")
	}

	// 4. Premiere-style NLE clip slide & edge trim with coalesced Undo
	ev0 := store.Doc.Events[0]
	oStart, oEnd := ev0.StartMS, ev0.EndMS
	store.PreviewEventRange(ev0.ID, oStart+500, oEnd+500)
	store.CommitEventRange(ev0.ID, oStart, oEnd, "时间轴平移字幕")
	if store.Doc.Events[0].StartMS != oStart+500 || store.Doc.Events[0].EndMS != oEnd+500 {
		t.Fatalf("NLE clip slide failed: got %d..%d", store.Doc.Events[0].StartMS, store.Doc.Events[0].EndMS)
	}
	store.Undo()
	if store.Doc.Events[0].StartMS != oStart || store.Doc.Events[0].EndMS != oEnd {
		t.Fatalf("Undo NLE clip slide failed: got %d..%d want %d..%d", store.Doc.Events[0].StartMS, store.Doc.Events[0].EndMS, oStart, oEnd)
	}
}
