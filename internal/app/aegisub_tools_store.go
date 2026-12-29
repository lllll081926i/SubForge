// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/subforge/subforge/internal/ass"
)

func (s *Store) ValidShiftAmount() bool {
	n, err := strconv.ParseInt(strings.TrimSpace(s.ShiftAmount.Get()), 10, 32)
	return err == nil && n > 0
}

func (s *Store) RunShiftTimes() int {
	if !s.ValidShiftAmount() {
		return 0
	}
	s.FlushActiveEdit()
	deltaMS, _ := strconv.ParseInt(strings.TrimSpace(s.ShiftAmount.Peek()), 10, 32)
	var deltaFrames int64
	if s.ShiftUnit.Peek() == 1 {
		deltaFrames, deltaMS = deltaMS, 0
	}
	if s.ShiftSelMode.Peek() != "all" && len(s.ActiveTargetIDs()) == 0 {
		s.Notify("先选择要调整的字幕")
		return 0
	}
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
	_ = s.History.Commit(s.Doc, "调整字幕时间", func(d *ass.Document) error {
		moved = ass.ShiftTimes(d, opts)
		return nil
	})
	s.mu.Unlock()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("已调整 %d 行字幕", moved))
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
	_ = s.History.Commit(s.Doc, "微调时间轴", func(d *ass.Document) error {
		rep = ass.TimingPostProcess(d, opts)
		return nil
	})
	s.mu.Unlock()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("提前 %d 处，延后 %d 处，消除 %d 处间隔，吸附 %d 处",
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
	s.Notify(fmt.Sprintf("%s → %s · 已调整 %d 个样式和 %d 行字幕",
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
	s.Notify(fmt.Sprintf("已选中 %d 行", len(ids)))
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
		s.Notify("选择两行以上即可合并")
		return 0
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("已合并 %d 行字幕", removed+1))
	return removed
}

// OpenTranslationAssistant initializes Aegisub's line-by-line Translation Assistant modal.
func (s *Store) OpenTranslationAssistant() {
	s.FlushActiveEdit()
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
	if draft == "" {
		return
	}
	s.FlushActiveEdit()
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
	s.SelectRelativeEvent(1)
	if s.SelectedID.Peek() == id {
		s.TransDraft.Set("")
		s.TransModalOpen.Set(false)
		s.Notify("已译完最后一句")
		return
	}
	if _, nextEv := s.Doc.FindEventByID(s.SelectedID.Peek()); nextEv != nil {
		s.TransOriginal.Set(ass.StripTags(nextEv.RawText))
		s.TransDraft.Set("")
	}
	s.Notify("已更新译文")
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
	s.Notify(fmt.Sprintf("已旋转 %.1f° · 中心 %.0f, %.0f", angleDeg, orgX, orgY))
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
	s.Notify(fmt.Sprintf("已缩放 · 水平 %.1f%%，垂直 %.1f%%", scaleX, scaleY))
}

// 拖动只更新位置。松开时将整次移动记为一次编辑。
func (s *Store) CommitPosition() {
	s.FlushActiveEdit()
	args := fmt.Sprintf("(%.0f,%.0f)", s.TSPosX.Peek(), s.TSPosY.Peek())
	ids := s.ActiveTargetIDs()
	updates := make(map[uint64]string)
	for _, ev := range s.Doc.Events {
		if !ids[ev.ID] || ev.IsComment {
			continue
		}
		text := ass.SetOrReplaceTag(ev.RawText, "pos", args)
		if text != ev.RawText {
			updates[ev.ID] = text
		}
	}
	if len(updates) == 0 {
		return
	}
	_ = s.History.Commit(s.Doc, "移动字幕", func(d *ass.Document) error {
		for _, ev := range d.Events {
			if text, ok := updates[ev.ID]; ok {
				ev.RawText = text
			}
		}
		return nil
	})
	if text, ok := updates[s.SelectedID.Peek()]; ok {
		s.EditText.Set(text)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
}
