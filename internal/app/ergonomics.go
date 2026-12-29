// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/fx"
)

// SyncActiveEventMetaSignals refreshes inline Timing Studio metadata controls
// (Start/End timestamps, Style, Actor, Layer, CPS) to match the active event.
func (s *Store) SyncActiveEventMetaSignals(ev *ass.Event) {
	if ev == nil {
		if s.EditStartStr != nil {
			s.EditStartStr.Set("0:00:00.00")
			s.EditEndStr.Set("0:00:00.00")
			s.EditStyle.Set("Default")
			s.EditActor.Set("")
			s.EditLayer.Set("L0")
		}
		return
	}
	if s.EditStartStr == nil {
		return
	}
	s.EditStartStr.Set(ass.FormatTimestamp(ev.StartMS))
	s.EditEndStr.Set(ass.FormatTimestamp(ev.EndMS))
	st := ev.Style
	if st == "" {
		st = "Default"
	}
	s.EditStyle.Set(st)
	s.EditActor.Set(ev.Actor)
	layer := ev.Layer
	if layer < 0 {
		layer = 0
	}
	if layer > 9 {
		layer = 9
	}
	s.EditLayer.Set(fmt.Sprintf("L%d", layer))
	s.ActiveLineCPS.Set(fx.ComputeLineCPS(ev))
}

// StyleNameList returns all available ASS style names for inline dropdown pickers.
func (s *Store) StyleNameList() []string {
	if s.Doc == nil || len(s.Doc.Styles) == 0 {
		return []string{"Default"}
	}
	seen := make(map[string]bool, len(s.Doc.Styles))
	out := make([]string, 0, len(s.Doc.Styles))
	for _, st := range s.Doc.Styles {
		if st.Name != "" && !seen[st.Name] {
			seen[st.Name] = true
			out = append(out, st.Name)
		}
	}
	if len(out) == 0 {
		return []string{"Default"}
	}
	return out
}

// PreviewActiveTextLive updates the active subtitle line live as the user types,
// re-rendering the video preview and CPS counter at 60fps without spamming Undo.
// Call FlushActiveEdit() on line switch, focus leave, Ctrl+Enter, or Ctrl+S to
// coalesce the typed edits into a single clean Undo history entry.
func (s *Store) PreviewActiveTextLive(newText string) {
	if s.Doc == nil || s.SelectedID == nil {
		return
	}
	id := s.SelectedID.Peek()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil || ev.RawText == newText {
		return
	}
	if !s.editLiveDirty || s.editOrigID != id {
		s.editOrigID = id
		s.editOrigText = ev.RawText
	}
	ev.RawText = newText
	s.Doc.BumpVersion()
	s.publishPlaybackDoc()
	s.SUPReport.Set(nil)
	s.SUPDisplaySets = nil
	s.editLiveDirty = true
	cps := fx.ComputeLineCPS(ev)
	s.ActiveLineCPS.Set(cps)
	s.IsDirty.Set(true)

	// Lightweight in-place row mirror so the subtitle list stays live while typing
	rows := s.Rows.Peek()
	for i := range rows {
		if rows[i].ID == id && !rows[i].FoldCollapsed {
			cp := make([]EventRow, len(rows))
			copy(cp, rows)
			cp[i].RawText = newText
			cp[i].CPS = cps
			s.Rows.Set(cp)
			break
		}
	}
	s.RefreshVideoFrame()
	s.DocVersion.Update(func(v int) int { return v + 1 })
}

// InsertNewLineAfterActive creates a new dialogue line right after the selected row
// (or at the current playhead if empty), selects it, and readies it for immediate typing.
func (s *Store) InsertNewLineAfterActive() {
	s.FlushActiveEdit()
	var newID uint64
	_ = s.History.Commit(s.Doc, "新建字幕行", func(d *ass.Document) error {
		idx, cur := d.FindEventByID(s.SelectedID.Peek())
		var startMS, endMS int64
		styleName := "Default"
		layer := 0
		insertAt := len(d.Events)
		if cur != nil {
			startMS = cur.EndMS
			endMS = startMS + 2500
			if cur.Style != "" {
				styleName = cur.Style
			}
			layer = cur.Layer
			insertAt = idx + 1
		} else {
			startMS = max(int64(0), s.CurrentMS.Peek())
			endMS = startMS + 2500
		}
		if s.Audio != nil && s.Audio.DurationMS() > 0 && endMS > s.Audio.DurationMS() {
			endMS = s.Audio.DurationMS()
			if endMS <= startMS+100 {
				startMS = max(int64(0), endMS-1500)
			}
		}
		ev := &ass.Event{
			ID:      ass.NewEventID(),
			Layer:   layer,
			StartMS: startMS,
			EndMS:   endMS,
			Style:   styleName,
			RawText: "",
		}
		newID = ev.ID
		if insertAt >= len(d.Events) {
			d.Events = append(d.Events, ev)
		} else {
			d.Events = append(d.Events, nil)
			copy(d.Events[insertAt+1:], d.Events[insertAt:])
			d.Events[insertAt] = ev
		}
		return nil
	})
	s.RefreshDerived()
	if newID != 0 {
		s.SelectedSet.Clear()
		s.SelectedSet.Add(newID)
		s.SelectEvent(newID)
	}
	s.Notify("已新建字幕行（直接输入文本，Ctrl+Enter 确认下一行）")
}

// SetActiveLineStyle updates the selected event's (or multi-selected events') ASS Style with Undo.
func (s *Store) SetActiveLineStyle(styleName string) {
	styleName = strings.TrimSpace(styleName)
	if styleName == "" {
		return
	}
	targets := s.SelectedSet.Keys()
	if len(targets) == 0 {
		if id := s.SelectedID.Peek(); id != 0 {
			targets = []uint64{id}
		}
	}
	if len(targets) == 0 {
		return
	}
	changed := false
	for _, id := range targets {
		if _, ev := s.Doc.FindEventByID(id); ev != nil && ev.Style != styleName {
			changed = true
			break
		}
	}
	if !changed {
		return
	}
	s.FlushActiveEdit()
	_ = s.History.Commit(s.Doc, "更改行样式", func(d *ass.Document) error {
		for _, id := range targets {
			if _, ev := d.FindEventByID(id); ev != nil {
				ev.Style = styleName
			}
		}
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify("样式已切换为 " + styleName)
}

// SetActiveLineActor updates the selected event's Actor/Speaker field with Undo.
func (s *Store) SetActiveLineActor(actor string) {
	actor = strings.TrimSpace(actor)
	id := s.SelectedID.Peek()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil || ev.Actor == actor {
		return
	}
	s.FlushActiveEdit()
	_ = s.History.Commit(s.Doc, "修改角色名", func(d *ass.Document) error {
		if _, target := d.FindEventByID(id); target != nil {
			target.Actor = actor
		}
		return nil
	})
	s.RefreshDerived()
}

// SetActiveLineLayer updates the selected event's ASS Layer (0..9) with Undo.
func (s *Store) SetActiveLineLayer(layerLabel string) {
	clean := strings.TrimPrefix(strings.TrimSpace(strings.ToUpper(layerLabel)), "L")
	n, err := strconv.Atoi(clean)
	if err != nil || n < 0 {
		n = 0
	}
	if n > 9 {
		n = 9
	}
	id := s.SelectedID.Peek()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil || ev.Layer == n {
		return
	}
	s.FlushActiveEdit()
	_ = s.History.Commit(s.Doc, "修改图层", func(d *ass.Document) error {
		if _, target := d.FindEventByID(id); target != nil {
			target.Layer = n
		}
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
}

// CommitActiveLineTimes parses the inline Start / End timestamp boxes and updates the selected event.
func (s *Store) CommitActiveLineTimes(startStr, endStr string) error {
	id := s.SelectedID.Peek()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil {
		return nil
	}
	st, err := ass.ParseTimestamp(strings.TrimSpace(startStr))
	if err != nil {
		s.SyncActiveEventMetaSignals(ev)
		return fmt.Errorf("开始时间格式无效: %s", startStr)
	}
	en, err := ass.ParseTimestamp(strings.TrimSpace(endStr))
	if err != nil {
		s.SyncActiveEventMetaSignals(ev)
		return fmt.Errorf("结束时间格式无效: %s", endStr)
	}
	if st < 0 {
		st = 0
	}
	if en < st+100 {
		en = st + 100
	}
	if ev.StartMS == st && ev.EndMS == en {
		return nil
	}
	s.FlushActiveEdit()
	_ = s.History.Commit(s.Doc, "修改起止时间", func(d *ass.Document) error {
		if _, target := d.FindEventByID(id); target != nil {
			target.StartMS = st
			target.EndMS = en
		}
		return nil
	})
	s.CurrentMS.Set((st + en) / 2)
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("已更新时间轴 %s → %s", ass.FormatTimestamp(st), ass.FormatTimestamp(en)))
	return nil
}

// PreviewEventRange live-updates any event's start/end during a Premiere-style NLE clip slide or trim
// without pushing intermediate entries onto the Undo stack.
func (s *Store) PreviewEventRange(id uint64, newStartMS, newEndMS int64) {
	if s.Doc == nil {
		return
	}
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil {
		return
	}
	if newStartMS < 0 {
		shift := -newStartMS
		newStartMS = 0
		newEndMS += shift
	}
	if newEndMS < newStartMS+100 {
		newEndMS = newStartMS + 100
	}
	if ev.StartMS == newStartMS && ev.EndMS == newEndMS {
		return
	}
	ev.StartMS = newStartMS
	ev.EndMS = newEndMS
	if id == s.SelectedID.Peek() {
		s.SyncActiveEventMetaSignals(ev)
	}
	// Mirror into Rows so NLE clips redraw immediately
	rows := s.Rows.Peek()
	for i := range rows {
		if rows[i].ID == id {
			cp := make([]EventRow, len(rows))
			copy(cp, rows)
			cp[i].StartMS = newStartMS
			cp[i].EndMS = newEndMS
			cp[i].CPS = fx.ComputeLineCPS(ev)
			s.Rows.Set(cp)
			break
		}
	}
	s.DocVersion.Update(func(v int) int { return v + 1 })
}

// CommitEventRange coalesces a finished NLE clip slide or edge-trim drag into 1 Undo entry.
func (s *Store) CommitEventRange(id uint64, origStartMS, origEndMS int64, actionLabel string) {
	if s.Doc == nil {
		return
	}
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil {
		return
	}
	finalStart, finalEnd := ev.StartMS, ev.EndMS
	if finalStart == origStartMS && finalEnd == origEndMS {
		return
	}
	ev.StartMS, ev.EndMS = origStartMS, origEndMS
	_ = s.History.Commit(s.Doc, actionLabel, func(d *ass.Document) error {
		if _, target := d.FindEventByID(id); target != nil {
			target.StartMS = finalStart
			target.EndMS = finalEnd
		}
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("%s → %s ~ %s", actionLabel, ass.FormatTimestamp(finalStart), ass.FormatTimestamp(finalEnd)))
}
