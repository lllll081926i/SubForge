// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/subforge/subforge/internal/ass"
)

// RunShiftTimes executes Aegisub's Shift Times dialog (Ctrl+I) inside an undoable transaction.
func (s *Store) RunShiftTimes() int {
	deltaMS, _ := strconv.ParseInt(strings.TrimSpace(s.ShiftDeltaMS.Peek()), 10, 64)
	deltaFrames, _ := strconv.ParseInt(strings.TrimSpace(s.ShiftDeltaFrames.Peek()), 10, 64)
	opts := ass.ShiftTimesOptions{
		DeltaMS:       deltaMS,
		DeltaFrames:   deltaFrames,
		FPS:           s.Video.Meta().FPS(),
		Backward:      s.ShiftBackward.Peek(),
		SelectionMode: s.ShiftSelMode.Peek(),
		BoundaryMode:  s.ShiftBoundMode.Peek(),
		SelectedIDs:   s.ActiveTargetIDs(),
	}
	moved := 0
	s.mu.Lock()
	_ = s.History.Commit(s.Doc, "批量偏移时间轴 (Shift Times)", func(d *ass.Document) error {
		moved = ass.ShiftTimes(d, opts)
		return nil
	})
	s.mu.Unlock()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("⏱ 时间偏移完成：已更新 %d 行字幕", moved))
	return moved
}

// RunTimingPostProcessor runs Aegisub's 3-stage Timing Post-Processor (Lead-in/out + Adjacent + Keyframes).
func (s *Store) RunTimingPostProcessor() ass.TPPReport {
	meta := s.Video.Meta()
	opts := ass.TPPOptions{
		EnableLeadInOut: s.TPPEnableLead.Peek(),
		LeadInMS:        int64(s.TPPLeadIn.Peek()),
		LeadOutMS:       int64(s.TPPLeadOut.Peek()),
		EnableAdjacent:  s.TPPEnableGap.Peek(),
		AdjacentGapMS:   int64(s.TPPGap.Peek()),
		AdjacentBias:    s.TPPBias.Peek(),
		EnableKeyframes: s.TPPEnableKF.Peek(),
		KeyframesMS:     meta.KeyframesMS,
		VideoDurationMS: meta.DurationMS,
		KFStartBeforeMS: int64(s.TPPKFBefore.Peek()),
		KFStartAfterMS:  int64(s.TPPKFAfter.Peek()),
		KFEndBeforeMS:   int64(s.TPPKFAfter.Peek()),
		KFEndAfterMS:    int64(s.TPPKFBefore.Peek()),
	}
	var rep ass.TPPReport
	s.mu.Lock()
	_ = s.History.Commit(s.Doc, "Aegisub 时间轴后处理 (TPP)", func(d *ass.Document) error {
		rep = ass.TimingPostProcess(d, opts)
		return nil
	})
	s.mu.Unlock()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 时间轴后处理完成：前导 %d · 后延 %d · 桥接间隙 %d · 关键帧吸附 %d",
		rep.LeadInAdjusted, rep.LeadOutAdjusted, rep.AdjacentBridged, rep.KeyframesSnapped))
	return rep
}

// RunResampleResolution scales all styles, margins, \pos, \move, \org, \clip, \fs, \bord, \shad
// to the target resolution in ScriptPlayResX/Y inside an undoable transaction.
func (s *Store) RunResampleResolution() ass.ResampleReport {
	dstX, _ := strconv.Atoi(strings.TrimSpace(s.ScriptPlayResX.Peek()))
	dstY, _ := strconv.Atoi(strings.TrimSpace(s.ScriptPlayResY.Peek()))
	var rep ass.ResampleReport
	s.mu.Lock()
	_ = s.History.Commit(s.Doc, fmt.Sprintf("分辨率重采样 → %dx%d", dstX, dstY), func(d *ass.Document) error {
		rep = ass.ResampleResolution(d, dstX, dstY)
		return nil
	})
	s.mu.Unlock()
	s.LoadScriptPropertiesToEditor()
	s.CheckVideoScriptSync()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 分辨率重采样完成：%s → %s（缩放 %d 样式 / %d 含标签行）",
		rep.SrcRes, rep.DstRes, rep.StylesScaled, rep.EventsTouched))
	return rep
}

// RunSelectLines executes conditional batch selection (Regex / Duration / CPS / Comments).
func (s *Store) RunSelectLines() (int, error) {
	maxDur, _ := strconv.ParseInt(strings.TrimSpace(s.SelectMaxDurMS.Peek()), 10, 64)
	minCPS, _ := strconv.ParseFloat(strings.TrimSpace(s.SelectMinCPS.Peek()), 64)
	opts := ass.SelectLinesOptions{
		Pattern:       s.SelectPattern.Peek(),
		UseRegex:      s.SelectRegex.Peek(),
		Field:         s.SelectField.Peek(),
		Action:        s.SelectAction.Peek(),
		MaxDurationMS: maxDur,
		MinCPS:        minCPS,
		OnlyComments:  s.SelectOnlyComments.Peek(),
	}
	res, err := ass.SelectLines(s.Doc, opts, s.ActiveTargetIDs())
	if err != nil {
		s.Notify("条件选行正则错误: " + err.Error())
		return 0, err
	}
	ids := make([]uint64, 0, len(res))
	for _, ev := range s.Doc.Events {
		if res[ev.ID] {
			ids = append(ids, ev.ID)
		}
	}
	s.SelectedSet.Replace(ids...)
	if len(ids) > 0 {
		s.SelectEvent(ids[0])
	}
	s.Notify(fmt.Sprintf("✓ 条件选行完成：已选中 %d 行字幕", len(ids)))
	return len(ids), nil
}

// JoinSelectedLines merges multi-selected subtitle rows into a single row.
func (s *Store) JoinSelectedLines(keepFirst bool) int {
	mode := "concatenate"
	if keepFirst {
		mode = "keep_first"
	}
	sel := s.ActiveTargetIDs()
	removed := 0
	s.mu.Lock()
	_ = s.History.Commit(s.Doc, "合并选中字幕行", func(d *ass.Document) error {
		removed = ass.JoinEvents(d, sel, mode)
		return nil
	})
	s.mu.Unlock()
	if removed == 0 {
		s.Notify("请先按住 Shift/Ctrl 选中至少 2 行再合并")
		return 0
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 已合并 %d 行字幕", removed+1))
	return removed
}

// OpenTranslationAssistant initializes Aegisub's line-by-line Translation Assistant modal.
func (s *Store) OpenTranslationAssistant() {
	_, ev := s.Doc.FindEventByID(s.SelectedID.Peek())
	if ev != nil {
		s.TransOriginal.Set(ass.StripTags(ev.RawText))
		s.TransDraft.Set("")
	}
	s.TransModalOpen.Set(true)
}

// CommitTranslationAndNext writes the translated text while preserving leading ASS override tags,
// and immediately jumps to the next subtitle row (classic Aegisub Translation Assistant workflow).
func (s *Store) CommitTranslationAndNext() {
	draft := strings.TrimSpace(s.TransDraft.Peek())
	id := s.SelectedID.Peek()
	if draft != "" {
		s.mu.Lock()
		_ = s.History.Commit(s.Doc, "翻译助手提交译文", func(d *ass.Document) error {
			if _, ev := d.FindEventByID(id); ev != nil {
				prefix := ""
				if strings.HasPrefix(ev.RawText, "{") {
					if end := strings.IndexByte(ev.RawText, '}'); end > 0 {
						prefix = ev.RawText[:end+1]
					}
				}
				if s.TransKeepBilingual.Peek() {
					origPlain := ass.StripTags(ev.RawText)
					ev.RawText = prefix + draft + `\N{\fs36}` + origPlain
				} else {
					ev.RawText = prefix + draft
				}
			}
			return nil
		})
		s.mu.Unlock()
		s.RefreshDerived()
	}
	s.SelectRelativeEvent(1)
	if _, nextEv := s.Doc.FindEventByID(s.SelectedID.Peek()); nextEv != nil {
		s.TransOriginal.Set(ass.StripTags(nextEv.RawText))
		s.TransDraft.Set("")
	}
	s.Notify("🌐 已提交译文并自动跳转下一行")
}

// CommitVisualRotateZ updates \frz and optional \org(ox,oy) from the interactive Rotate tool.
func (s *Store) CommitVisualRotateZ(angleDeg, orgX, orgY float64) {
	angleDeg = math.Round(angleDeg*10) / 10
	id := s.SelectedID.Peek()
	s.FXRotateZ.Set(angleDeg)
	s.mu.Lock()
	_ = s.History.Commit(s.Doc, fmt.Sprintf("旋转 \\frz%.1f", angleDeg), func(d *ass.Document) error {
		if _, ev := d.FindEventByID(id); ev != nil {
			ev.RawText = ass.SetOrReplaceTag(ev.RawText, "frz", fmt.Sprintf("%.1f", angleDeg))
			ev.RawText = ass.SetOrReplaceTag(ev.RawText, "org", fmt.Sprintf("(%.0f,%.0f)", orgX, orgY))
		}
		return nil
	})
	s.mu.Unlock()
	if _, ev := s.Doc.FindEventByID(id); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("↻ 已写入旋转: \\frz%.1f \\org(%.0f,%.0f)", angleDeg, orgX, orgY))
}

// CommitVisualScale updates \fscx and \fscy from the interactive Visual Scale tool.
func (s *Store) CommitVisualScale(scaleX, scaleY float64) {
	if scaleX < 10 {
		scaleX = 10
	}
	if scaleY < 10 {
		scaleY = 10
	}
	scaleX = math.Round(scaleX*10) / 10
	scaleY = math.Round(scaleY*10) / 10
	id := s.SelectedID.Peek()
	s.mu.Lock()
	_ = s.History.Commit(s.Doc, fmt.Sprintf("视觉缩放 %.0f%%×%.0f%%", scaleX, scaleY), func(d *ass.Document) error {
		if _, ev := d.FindEventByID(id); ev != nil {
			ev.RawText = ass.SetOrReplaceTag(ev.RawText, "fscx", fmt.Sprintf("%.1f", scaleX))
			ev.RawText = ass.SetOrReplaceTag(ev.RawText, "fscy", fmt.Sprintf("%.1f", scaleY))
		}
		return nil
	})
	s.mu.Unlock()
	if _, ev := s.Doc.FindEventByID(id); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("⤢ 已写入缩放: \\fscx%.1f\\fscy%.1f", scaleX, scaleY))
}
