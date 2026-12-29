// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
)

// ZoomVideo adjusts the interactive video canvas zoom factor (0.5x .. 4.0x, Aegisub 3.5.0).
func (s *Store) ZoomVideo(factor float64) {
	z := s.VideoZoom.Peek() * factor
	if z < 0.5 {
		z = 0.5
	}
	if z > 4.0 {
		z = 4.0
	}
	s.VideoZoom.Set(z)
}

// SetVideoZoom sets an exact zoom multiplier (e.g. 0.5, 1.0, 2.0).
func (s *Store) SetVideoZoom(z float64) {
	if z < 0.5 {
		z = 0.5
	}
	if z > 4.0 {
		z = 4.0
	}
	s.VideoZoom.Set(z)
	if z == 1.0 {
		s.VideoPanX.Set(0)
		s.VideoPanY.Set(0)
	}
}

// PanVideo shifts the zoomed video viewport by (dx, dy) screen pixels.
func (s *Store) PanVideo(dx, dy float64) {
	s.VideoPanX.Set(s.VideoPanX.Peek() + dx)
	s.VideoPanY.Set(s.VideoPanY.Peek() + dy)
}

// ResetVideoView resets video zoom to 100% and pan offset to (0, 0).
func (s *Store) ResetVideoView() {
	s.VideoZoom.Set(1.0)
	s.VideoPanX.Set(0)
	s.VideoPanY.Set(0)
}

// CheckVideoScriptSync compares script PlayRes/LayoutRes/YCbCr Matrix against the loaded video
// using TypesettingTools/Aegisub 3.5.0 smart rules.
func (s *Store) CheckVideoScriptSync() ass.SyncMismatch {
	m := s.Video.Meta()
	mismatch := ass.CheckResolutionAndMatrixSync(s.Doc, m.Width, m.Height, m.ColorMatrix)
	if mismatch.NeedsSync {
		s.ResSyncWarning.Set("⚠ " + mismatch.Summary)
	} else {
		s.ResSyncWarning.Set("")
	}
	return mismatch
}

// SyncScriptHeadersWithVideo updates PlayRes, LayoutRes, and YCbCr Matrix in an undoable transaction
// (respecting active vertical letterbox padding when set).
func (s *Store) SyncScriptHeadersWithVideo() {
	m := s.Video.Meta()
	effW, effH, _, _ := s.Video.EffectiveResolution()
	if effW <= 0 || effH <= 0 {
		effW, effH = m.Width, m.Height
	}
	_ = s.History.Commit(s.Doc, "同步片源分辨率与色彩矩阵", func(d *ass.Document) error {
		ass.SyncWithVideo(d, effW, effH, m.ColorMatrix)
		return nil
	})
	s.LoadScriptPropertiesToEditor()
	s.CheckVideoScriptSync()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 已同步脚本头至 %dx%d · %s", effW, effH, s.Doc.YCbCrMatrix()))
}

// LoadScriptPropertiesToEditor populates the Script Properties / LayoutRes / Matrix modal signals.
func (s *Store) LoadScriptPropertiesToEditor() {
	pw, ph := s.Doc.PlayRes()
	lw, lh := s.Doc.LayoutRes()
	s.ScriptPlayResX.Set(strconv.Itoa(pw))
	s.ScriptPlayResY.Set(strconv.Itoa(ph))
	s.ScriptLayoutResX.Set(strconv.Itoa(lw))
	s.ScriptLayoutResY.Set(strconv.Itoa(lh))
	mat := s.Doc.YCbCrMatrix()
	if mat == "" {
		mat = "TV.709"
	}
	s.ScriptYCbCrMatrix.Set(mat)
	if len(s.Doc.Events) >= 2 {
		s.RetimeSrcStart.Set(ass.FormatTimestamp(s.Doc.Events[0].StartMS))
		s.RetimeSrcEnd.Set(ass.FormatTimestamp(s.Doc.Events[len(s.Doc.Events)-1].EndMS))
		s.RetimeDstStart.Set(ass.FormatTimestamp(s.Doc.Events[0].StartMS))
		s.RetimeDstEnd.Set(ass.FormatTimestamp(s.Doc.Events[len(s.Doc.Events)-1].EndMS))
	}
}

// SaveScriptPropertiesFromEditor commits PlayResX/Y, LayoutResX/Y, and YCbCr Matrix changes.
func (s *Store) SaveScriptPropertiesFromEditor() {
	pw, _ := strconv.Atoi(strings.TrimSpace(s.ScriptPlayResX.Peek()))
	ph, _ := strconv.Atoi(strings.TrimSpace(s.ScriptPlayResY.Peek()))
	lw, _ := strconv.Atoi(strings.TrimSpace(s.ScriptLayoutResX.Peek()))
	lh, _ := strconv.Atoi(strings.TrimSpace(s.ScriptLayoutResY.Peek()))
	mat := strings.TrimSpace(s.ScriptYCbCrMatrix.Peek())
	_ = s.History.Commit(s.Doc, "更新脚本属性 (PlayRes/LayoutRes/Matrix)", func(d *ass.Document) error {
		if pw > 0 && ph > 0 {
			d.SetPlayRes(pw, ph)
		}
		if lw > 0 && lh > 0 {
			d.SetLayoutRes(lw, lh)
		}
		if mat != "" {
			d.SetYCbCrMatrix(mat)
		}
		return nil
	})
	s.CheckVideoScriptSync()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 脚本属性已保存: PlayRes %dx%d · LayoutRes %dx%d · %s", pw, ph, lw, lh, mat))
}

// ExportTransparentSubPNG saves the current frame's libass subtitle overlay with transparent
// background to a lossless 32-bit RGBA PNG (Aegisub 3.5.0 feature).
func (s *Store) ExportTransparentSubPNG(outDir string) (string, error) {
	if outDir == "" {
		outDir = "exports"
	}
	ms := s.CurrentMS.Peek()
	w, h := s.Doc.PlayRes()
	name := fmt.Sprintf("sub_transparent_%dms_%d.png", ms, time.Now().Unix())
	outPath := filepath.Join(outDir, name)
	if err := media.SaveTransparentSubtitlePNG(s.Doc, s.Renderer, ms, w, h, outPath); err != nil {
		s.Notify("透明字幕 PNG 导出失败: " + err.Error())
		return "", err
	}
	s.Notify("🖼 已导出透明背景字幕 PNG: " + outPath)
	return outPath, nil
}

// PickVideoPixelColor samples the decoded video frame under (nx, ny) in PlayRes coordinates,
// updates Eyedropper signals, and optionally writes \1c&HBBGGRR& to the active line.
func (s *Store) PickVideoPixelColor(nx, ny float64, applyToLine bool) (string, string) {
	yuv := s.lastYUV
	if yuv == nil && s.Video != nil {
		fi := s.Video.Meta().FrameIndexAt(s.CurrentMS.Peek())
		yuv, _ = s.Video.DecodeFrame(fi)
		s.lastYUV = yuv
	}
	w, h := s.Doc.PlayRes()
	assCol, hexRGB, _, _, _ := media.SampleVideoPixelColor(yuv, nx, ny, w, h)
	s.EyedropperASS.Set(assCol)
	s.EyedropperHex.Set(hexRGB)
	if applyToLine {
		id := s.SelectedID.Peek()
		_ = s.History.Commit(s.Doc, "吸管取色 "+hexRGB, func(d *ass.Document) error {
			if _, ev := d.FindEventByID(id); ev != nil {
				ev.RawText = ass.SetOrReplaceTag(ev.RawText, "1c", assCol)
			}
			return nil
		})
		if _, ev := s.Doc.FindEventByID(id); ev != nil {
			s.EditText.Set(ev.RawText)
		}
		s.RefreshDerived()
		s.RefreshVideoFrame()
		s.Notify(fmt.Sprintf("💧 吸管已取色 %s → 已写入 \\1c%s", hexRGB, assCol))
	}
	return assCol, hexRGB
}

// AddVectorClipPoint appends a polygon vertex in PlayRes coordinates for visual \clip(m x y l ...).
func (s *Store) AddVectorClipPoint(nx, ny float64) {
	s.VectorClipPoints = append(s.VectorClipPoints, [2]float64{nx, ny})
}

// ClearVectorClip resets the interactive vector clip polygon vertices.
func (s *Store) ClearVectorClip() {
	s.VectorClipPoints = nil
	s.Notify("已清空矢量 \\clip 顶点")
}

// CommitVectorClip writes \clip(m x0 y0 l x1 y1 ...) from the interactive polygon vertices to the active line.
func (s *Store) CommitVectorClip() {
	if len(s.VectorClipPoints) < 3 {
		s.Notify("矢量 \\clip 至少需要 3 个顶点")
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "(m %.0f %.0f", s.VectorClipPoints[0][0], s.VectorClipPoints[0][1])
	for _, pt := range s.VectorClipPoints[1:] {
		fmt.Fprintf(&b, " l %.0f %.0f", pt[0], pt[1])
	}
	b.WriteByte(')')
	clipVal := b.String()

	id := s.SelectedID.Peek()
	_ = s.History.Commit(s.Doc, "应用矢量 \\clip 蒙版", func(d *ass.Document) error {
		if _, ev := d.FindEventByID(id); ev != nil {
			ev.RawText = ass.SetOrReplaceTag(ev.RawText, "clip", clipVal)
		}
		return nil
	})
	if _, ev := s.Doc.FindEventByID(id); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 矢量蒙版已写入 (%d 顶点): \\clip%s", len(s.VectorClipPoints), clipVal))
}

// ToggleCommentSelected toggles Dialogue <-> Comment for all multi-selected rows (Ctrl+/).
func (s *Store) ToggleCommentSelected() int {
	sel := s.ActiveTargetIDs()
	toggled := 0
	_ = s.History.Commit(s.Doc, "切换注释状态", func(d *ass.Document) error {
		for _, ev := range d.Events {
			if sel[ev.ID] {
				ev.IsComment = !ev.IsComment
				toggled++
			}
		}
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 已切换 %d 行注释/对白状态", toggled))
	return toggled
}

// FoldSelectedLines groups the currently selected rows into a collapsible arch1t3cht-style fold.
func (s *Store) FoldSelectedLines(name string) bool {
	sel := s.ActiveTargetIDs()
	var ids []uint64
	for _, ev := range s.Doc.Events {
		if sel[ev.ID] {
			ids = append(ids, ev.ID)
		}
	}
	if len(ids) < 2 {
		s.Notify("请先按住 Shift/Ctrl 选中至少 2 行再执行折叠")
		return false
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("折叠组 #%d", len(s.Folds)+1)
	}
	s.Folds = append(s.Folds, ass.FoldGroup{
		ID:        fmt.Sprintf("fold-%d", time.Now().UnixNano()),
		Name:      name,
		EventIDs:  ids,
		Collapsed: true,
	})
	s.RefreshDerived()
	s.Notify(fmt.Sprintf("📁 已折叠 %d 行字幕为「%s」", len(ids), name))
	return true
}

// ToggleFold expands or collapses an existing fold group by ID.
func (s *Store) ToggleFold(foldID string) {
	for i := range s.Folds {
		if s.Folds[i].ID == foldID {
			s.Folds[i].Collapsed = !s.Folds[i].Collapsed
			s.RefreshDerived()
			return
		}
	}
}

// UnfoldAll clears/expands all active line folds.
func (s *Store) UnfoldAll() {
	s.Folds = nil
	s.RefreshDerived()
	s.Notify("📂 已展开全部折叠行")
}

// CleanAITimings removes 0ms ghost lines, enforces minimum readable duration, and merges tiny gaps.
func (s *Store) CleanAITimings() ass.TimingCleanupReport {
	var rep ass.TimingCleanupReport
	_ = s.History.Commit(s.Doc, "清理碎片化 AI 时间轴", func(d *ass.Document) error {
		rep = ass.CleanFragmentedTimings(d, 600, 120)
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 碎轴清理完成: 删除 %d 条 0ms 幽灵行 · 合并 %d 条微碎片 · 延长 %d 条闪现行",
		rep.RemovedZeroLines, rep.MergedAdjacent, rep.ExtendedShort))
	return rep
}

// ApplyLinearStretchFromInputs executes 2-point proportional retiming from modal inputs (Issue #405).
func (s *Store) ApplyLinearStretchFromInputs() (int, error) {
	ss, err := ass.ParseTimestamp(s.RetimeSrcStart.Peek())
	if err != nil {
		return 0, fmt.Errorf("源起点格式错误: %w", err)
	}
	se, err := ass.ParseTimestamp(s.RetimeSrcEnd.Peek())
	if err != nil {
		return 0, fmt.Errorf("源终点格式错误: %w", err)
	}
	ds, err := ass.ParseTimestamp(s.RetimeDstStart.Peek())
	if err != nil {
		return 0, fmt.Errorf("目标起点格式错误: %w", err)
	}
	de, err := ass.ParseTimestamp(s.RetimeDstEnd.Peek())
	if err != nil {
		return 0, fmt.Errorf("目标终点格式错误: %w", err)
	}
	moved := 0
	_ = s.History.Commit(s.Doc, "两点比例线性拉伸对轴", func(d *ass.Document) error {
		moved = ass.LinearStretchTiming(d, ss, se, ds, de, nil)
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 两点线性对轴完成：已按比例重排 %d 行时间轴", moved))
	return moved, nil
}

// InsertEditToken appends \h (hard space), \N (hard break), or \n (soft wrap) to the active edit box
// and immediately commits it (Aegisub 3.5.0 Ctrl+Shift+Space / Shift+Enter workflow).
func (s *Store) InsertEditToken(tok string) {
	cur := s.EditText.Peek()
	updated := cur + tok
	s.EditText.Set(updated)
	s.UpdateActiveText(updated)
	s.Notify("已插入 ASS 标记: " + tok)
}

// SnapBoundaryToFrameMid snaps the active line's Start or End to the safe midpoint of the
// previous or current video frame (Aegisub 3.5.0 reworked audio position marker).
func (s *Store) SnapBoundaryToFrameMid(prevFrame bool, isEnd bool) {
	fb := s.Video.Meta().FrameBoundsAt(s.CurrentMS.Peek())
	targetMS := fb.CurrMidMS
	label := "当前帧中点"
	if prevFrame {
		targetMS = fb.PrevMidMS
		label = "前一帧中点"
	}
	s.SetActiveEventBoundary(targetMS, isEnd)
	s.Notify(fmt.Sprintf("✓ 已吸附至%s (%s，避免 10ms 舍入跨帧)", label, ass.FormatTimestamp(targetMS)))
}

// CommitAndNextLine commits the current edit box text (if modified) and smoothly moves
// selection + playhead to the next subtitle row (Aegisub's iconic Enter typing flow).
func (s *Store) CommitAndNextLine() {
	s.UpdateActiveText(s.EditText.Peek())
	s.SelectRelativeEvent(1)
}

// SelectRelativeEvent moves the active selection forward (+1) or backward (-1) in the visible rows.
func (s *Store) SelectRelativeEvent(delta int) {
	rows := s.Rows.Peek()
	if len(rows) == 0 {
		return
	}
	curID := s.SelectedID.Peek()
	idx := 0
	for i, r := range rows {
		if r.ID == curID {
			idx = i
			break
		}
	}
	next := idx + delta
	if next < 0 {
		next = 0
	}
	if next >= len(rows) {
		next = len(rows) - 1
	}
	targetID := rows[next].ID
	s.SelectedSet.Replace(targetID)
	s.SelectEvent(targetID)
}

// StepVideoFrames advances or rewinds the video playhead by exact frame count.
func (s *Store) StepVideoFrames(deltaFrames int64) {
	meta := s.Video.Meta()
	fps := meta.FPS()
	if fps <= 0 {
		fps = 23.976
	}
	stepMS := int64(float64(deltaFrames) * 1000.0 / fps)
	ms := max(int64(0), s.CurrentMS.Peek()+stepMS)
	s.CurrentMS.Set(ms)
	s.RefreshVideoFrame()
}

// SplitActiveAtPlayhead splits the currently selected line into two sequential lines at the
// current video playhead (or at the line midpoint if playhead is outside the line).
func (s *Store) SplitActiveAtPlayhead() bool {
	id := s.SelectedID.Peek()
	idx, ev := s.Doc.FindEventByID(id)
	if ev == nil || ev.DurationMS() < 200 {
		s.Notify("当前行时长不足 200ms，无法切分")
		return false
	}
	splitMS := s.CurrentMS.Peek()
	if splitMS <= ev.StartMS+80 || splitMS >= ev.EndMS-80 {
		splitMS = (ev.StartMS + ev.EndMS) / 2
	}
	var secondID uint64
	_ = s.History.Commit(s.Doc, "按播放指针切分字幕行", func(d *ass.Document) error {
		if idx >= len(d.Events) || d.Events[idx].ID != id {
			idx, _ = d.FindEventByID(id)
		}
		if idx < 0 {
			return nil
		}
		first := d.Events[idx]
		second := first.Clone()
		second.ID = ass.NewEventID()
		secondID = second.ID
		first.EndMS = splitMS
		second.StartMS = splitMS
		d.Events = append(d.Events[:idx+1], append([]*ass.Event{second}, d.Events[idx+1:]...)...)
		return nil
	})
	s.RefreshDerived()
	if secondID != 0 {
		s.SelectedSet.Replace(secondID)
		s.SelectEvent(secondID)
	}
	s.Notify(fmt.Sprintf("✂ 已在 %s 切分为两行", ass.FormatTimestamp(splitMS)))
	return true
}

// DuplicateActiveEvent clones the active subtitle line immediately below it (Ctrl+D).
func (s *Store) DuplicateActiveEvent() bool {
	id := s.SelectedID.Peek()
	idx, ev := s.Doc.FindEventByID(id)
	if ev == nil {
		return false
	}
	var dupID uint64
	_ = s.History.Commit(s.Doc, "复制当前行", func(d *ass.Document) error {
		if idx >= len(d.Events) || d.Events[idx].ID != id {
			idx, _ = d.FindEventByID(id)
		}
		if idx < 0 {
			return nil
		}
		cp := d.Events[idx].Clone()
		cp.ID = ass.NewEventID()
		dupID = cp.ID
		d.Events = append(d.Events[:idx+1], append([]*ass.Event{cp}, d.Events[idx+1:]...)...)
		return nil
	})
	s.RefreshDerived()
	if dupID != 0 {
		s.SelectedSet.Replace(dupID)
		s.SelectEvent(dupID)
	}
	s.Notify("📋 已复制当前字幕行 (Ctrl+D)")
	return true
}
