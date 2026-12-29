// SPDX-License-Identifier: GPL-3.0-or-later
package ass_test

import (
	"strings"
	"testing"
	"time"

	"github.com/subforge/subforge/internal/ass"
)

func TestFindReplaceScopesAndRegex(t *testing.T) {
	doc := ass.NewDocument(1920, 1080)
	doc.Events = []*ass.Event{
		{ID: ass.NewEventID(), StartMS: 0, EndMS: 2000, Style: "Default", RawText: `{\blur2\fnBlurFont}blur is cool`},
		{ID: ass.NewEventID(), StartMS: 2000, EndMS: 4000, Style: "Sign", RawText: `{\pos(100,200)}Chapter 12: Star`},
	}

	// Text-only replace must NOT touch \blur2 or \fnBlurFont tags!
	changed, count, err := ass.FindReplace(doc, ass.FindReplaceOptions{
		Pattern:       "blur",
		Replacement:   "glow",
		CaseSensitive: false,
		Scope:         ass.ScopeTextOnly,
	})
	if err != nil || changed != 1 || count != 1 {
		t.Fatalf("ScopeTextOnly failed: changed=%d count=%d err=%v", changed, count, err)
	}
	if doc.Events[0].RawText != `{\blur2\fnBlurFont}glow is cool` {
		t.Fatalf("ScopeTextOnly corrupted tags: got %q", doc.Events[0].RawText)
	}

	// Tags-only regex replace modifies \blur2 -> \blur4 without touching visible text
	changed, count, err = ass.FindReplace(doc, ass.FindReplaceOptions{
		Pattern:     `\\blur\d+`,
		Replacement: `\blur4`,
		UseRegex:    true,
		Scope:       ass.ScopeTagsOnly,
	})
	if err != nil || changed != 1 || count != 1 {
		t.Fatalf("ScopeTagsOnly failed: changed=%d count=%d err=%v", changed, count, err)
	}
	if !strings.Contains(doc.Events[0].RawText, `\blur4`) {
		t.Fatalf("expected \\blur4 in tags, got %q", doc.Events[0].RawText)
	}
}

func TestAutosaveAtomicAndPrune(t *testing.T) {
	dir := t.TempDir()
	mgr := ass.NewAutosaveManager(dir, 2)
	doc := ass.SampleDocument()

	for i := 0; i < 4; i++ {
		if _, err := mgr.SaveSnapshot(doc, "EP01 BD"); err != nil {
			t.Fatalf("SaveSnapshot %d failed: %v", i, err)
		}
		time.Sleep(5 * time.Millisecond)
	}

	rec, path, err := mgr.RecoverLatest()
	if err != nil || rec == nil || len(rec.Events) != len(doc.Events) {
		t.Fatalf("RecoverLatest failed: path=%q err=%v", path, err)
	}
}
