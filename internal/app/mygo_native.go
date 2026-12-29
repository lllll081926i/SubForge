// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/ass"
)

// AttachUIContext binds MyGo's live ui.Context so Store notifications can safely trigger
// native floating Toasts and cross-goroutine updates via ctx.Post.
func (s *Store) AttachUIContext(ctx *ui.Context) {
	s.mu.Lock()
	s.uiCtx = ctx
	s.mu.Unlock()
}

// DetachUIContext clears the bound MyGo ui.Context when the root view unmounts.
func (s *Store) DetachUIContext() {
	s.mu.Lock()
	s.uiCtx = nil
	s.mu.Unlock()
}

// DispatchUI executes fn on MyGo's UI thread via ctx.Post when a live UI context is attached,
// or runs fn directly in headless/unit-test environments.
func (s *Store) DispatchUI(fn func()) {
	if fn == nil {
		return
	}
	select {
	case <-s.closing:
		return
	default:
	}
	s.mu.Lock()
	ctx := s.uiCtx
	s.mu.Unlock()
	if ctx != nil {
		ctx.Post(fn)
		return
	}
	fn()
}

// FlushActiveEdit commits any unsaved text currently typed in EditText into the active event
// before switching rows, saving, exporting, undoing, or running batch FX.
func (s *Store) FlushActiveEdit() {
	if s.Doc == nil || s.EditText == nil || s.SelectedID == nil || !s.editLiveDirty {
		return
	}
	s.editLiveDirty = false
	cur := s.EditText.Peek()
	id := s.SelectedID.Peek()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil {
		return
	}
	if s.editOrigID == id && s.editOrigText != cur {
		orig := s.editOrigText
		ev.RawText = orig
		s.UpdateActiveText(cur)
		s.editOrigText = cur
		return
	}
	if ev.RawText != cur {
		s.UpdateActiveText(cur)
		s.editOrigID = id
		s.editOrigText = cur
	}
}

// ShowNativeToast displays a non-blocking MyGo floating toast (thread-safe from any goroutine).
func (s *Store) ShowNativeToast(title, desc, kind string, undoAction bool) {
	s.mu.Lock()
	ctx := s.uiCtx
	s.mu.Unlock()
	if ctx == nil {
		return
	}
	t := ui.Toast{
		ID:          "subforge-action",
		Title:       title,
		Description: desc,
		Type:        kind,
		Timeout:     3200 * time.Millisecond,
	}
	if undoAction {
		t.Action = "撤销"
		t.OnAction = func() { s.Undo() }
	}
	ctx.Post(func() {
		ctx.AddToast(t)
	})
}

// InvalidateVideoFrameCache forces the next RefreshVideoFrame to re-decode YUV (e.g. after HDR toggle or new video).
func (s *Store) InvalidateVideoFrameCache() {
	s.lastVideoFrame = -1
	s.lastYUV = nil
}

// ReorderTableRows moves dragged subtitle table rows to destination index inside an undoable transaction.
func (s *Store) ReorderTableRows(rows []int, to int) {
	s.FlushActiveEdit()
	if len(rows) == 0 || len(s.Doc.Events) == 0 {
		return
	}
	// Only reorder when table is in default document order and unfiltered
	if s.FilterMode.Peek() != "all" || s.TableSort.Peek().Column != "" {
		s.Notify("切换到「全部」并恢复默认排序后，即可拖动字幕")
		return
	}
	_ = s.History.Commit(s.Doc, "拖拽重排字幕行", func(d *ass.Document) error {
		d.Events = ui.MoveItems(d.Events, rows, to)
		return nil
	})
	s.RefreshDerived()
	s.Notify(fmt.Sprintf("已调整 %d 行字幕顺序", len(rows)))
}

// DeleteSelectedEvents removes all currently selected subtitle rows (undoable, keeps at least 1 row).
func (s *Store) DeleteSelectedEvents() int {
	s.FlushActiveEdit()
	ids := s.SelectedSet.PeekKeys()
	if len(ids) == 0 {
		if id := s.SelectedID.Peek(); id != 0 {
			ids = []uint64{id}
		}
	}
	if len(ids) == 0 || len(s.Doc.Events) <= 1 {
		return 0
	}
	delSet := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		delSet[id] = true
	}
	deleted := 0
	first := -1
	_ = s.History.Commit(s.Doc, "删除选中字幕行", func(d *ass.Document) error {
		kept := make([]*ass.Event, 0, len(d.Events))
		for _, ev := range d.Events {
			if delSet[ev.ID] && len(d.Events)-deleted > 1 {
				if first < 0 {
					first = len(kept)
				}
				deleted++
				continue
			}
			kept = append(kept, ev)
		}
		d.Events = kept
		return nil
	})
	if deleted > 0 && len(s.Doc.Events) > 0 {
		id := s.Doc.Events[min(first, len(s.Doc.Events)-1)].ID
		s.SelectedSet.Replace(id)
		s.SelectEvent(id)
		s.RefreshDerived()
		s.Notify(fmt.Sprintf("已删除 %d 行字幕 · Ctrl+Z 撤销", deleted))
	}
	return deleted
}

// HandleDroppedFiles processes native OS drag-and-drop files onto the SubForge window:
// - .ass / .ssa / .srt / .vtt / .lrc -> auto-import subtitle project
// - .sup -> reverse-inspect Scenarist BD/UHD compliance
// - .mp4 / .mkv / .mov / .m2ts / .ts / .webm -> open local video source
func (s *Store) HandleDroppedFiles(files []string) {
	if len(files) == 0 {
		return
	}
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f))
		switch ext {
		case ".ass", ".ssa", ".srt", ".vtt", ".lrc":
			_, _, _ = s.ImportSubtitleFromFile(f)
		case ".sup":
			if err := s.InspectExternalSUP(f); err != nil {
				s.Notify("无法检查蓝光字幕 · " + err.Error())
			}
		case ".mp4", ".mkv", ".mov", ".m2ts", ".ts", ".webm", ".avi":
			s.loadVideo(f)
		default:
			s.Notify("暂不支持拖放文件类型: " + ext)
		}
	}
}

// ASSColorToStyle parses an ASS color string (&HAABBGGRR or &HBBGGRR&) into a MyGo style.Color.
func ASSColorToStyle(assCol string) style.Color {
	hex := strings.TrimSpace(assCol)
	hex = strings.TrimPrefix(strings.ToUpper(hex), "&H")
	hex = strings.TrimSuffix(hex, "&")
	if len(hex) == 6 {
		hex = "00" + hex
	}
	if len(hex) != 8 {
		return style.Hex("#FFFFFF")
	}
	val, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return style.Hex("#FFFFFF")
	}
	a := uint8(255 - ((val >> 24) & 0xFF))
	b := uint8((val >> 16) & 0xFF)
	g := uint8((val >> 8) & 0xFF)
	r := uint8(val & 0xFF)
	return style.RGBA(r, g, b, float32(a)/255.0)
}

// StyleToASSColor converts a MyGo style.Color back into canonical ASS &HAABBGGRR notation.
func StyleToASSColor(c style.Color) string {
	assAlpha := 255 - c.A
	return fmt.Sprintf("&H%02X%02X%02X%02X", assAlpha, c.B, c.G, c.R)
}

func sortEventRows(rows []EventRow, order ui.SortOrder) {
	if order.Column == "" || len(rows) <= 1 {
		return
	}
	sort.SliceStable(rows, func(i, j int) bool {
		var less bool
		switch order.Column {
		case "idx":
			less = rows[i].Index < rows[j].Index
		case "start":
			less = rows[i].StartMS < rows[j].StartMS
		case "end":
			less = rows[i].EndMS < rows[j].EndMS
		case "cps":
			less = rows[i].CPS < rows[j].CPS
		case "style":
			less = rows[i].Style < rows[j].Style
		case "actor":
			less = rows[i].Actor < rows[j].Actor
		case "status":
			less = rows[i].StatusTag < rows[j].StatusTag
		case "text":
			less = rows[i].RawText < rows[j].RawText
		default:
			less = rows[i].Index < rows[j].Index
		}
		if order.Descending {
			return !less
		}
		return less
	})
}
