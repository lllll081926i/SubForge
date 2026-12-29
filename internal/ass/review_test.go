package ass

import (
	"strings"
	"testing"
	"time"
)

func TestRevisionAndRecoveryIsolation(t *testing.T) {
	doc := SampleDocument()
	h := NewHistory(8)
	if err := h.Commit(doc, "修改", func(d *Document) error { d.Events[0].RawText = "修改"; return nil }); err != nil {
		t.Fatal(err)
	}
	v := doc.Version
	if _, ok := h.Undo(doc); !ok || doc.Version <= v {
		t.Fatal("撤销未递增修订")
	}
	v = doc.Version
	if _, ok := h.Redo(doc); !ok || doc.Version <= v {
		t.Fatal("重做未递增修订")
	}
	a := NewAutosaveManager(t.TempDir(), 1)
	for _, key := range []string{"字幕乙", "字幕甲", "字幕乙", "A"} {
		doc.Events[0].RawText = key
		if _, err := a.SaveSnapshot(doc, key); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	current, _, err := a.RecoverLatest()
	if err != nil || current.Events[0].RawText != "A" || len(a.listSnapshots()) != 3 {
		t.Fatal("未按工程保留最新快照", err, a.listSnapshots())
	}
}
func TestMalformedLineAndFormatting(t *testing.T) {
	_, err := Parse(strings.NewReader("[Events]\nDialogue: 0,bad,0:00:09.10,Default,,0,0,0,,x\n"))
	if err == nil || !strings.Contains(err.Error(), "第 2 行") {
		t.Fatal(err)
	}
	body := wrapVisible("<i>"+strings.Repeat("测", 56)+"</i>", 18, 42)
	if len(strings.Split(body, "\n")) != 4 || strings.ReplaceAll(body, "\n", "") != "<i>"+strings.Repeat("测", 56)+"</i>" {
		t.Fatal(body)
	}
	doc := NewDocument(1920, 1080)
	for i, raw := range []string{"注释", "你好世界", "Hello world"} {
		doc.Events = append(doc.Events, &Event{ID: uint64(i + 1), IsComment: i == 0, StartMS: 1000, EndMS: 1800, Style: "Default", RawText: raw})
	}
	MergeInDocumentBilingual(doc, BilingualMergeOptions{})
	seen := map[uint64]bool{}
	for _, ev := range doc.Events {
		if seen[ev.ID] || ev.ID == 0 {
			t.Fatal("合并后事件 ID 重复")
		}
		seen[ev.ID] = true
	}
	if len(seen) != 3 {
		t.Fatalf("合并后少行 %d", len(seen))
	}
}
