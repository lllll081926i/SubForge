// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/pgs"
)

func (s *Store) recentProjectsPath() string {
	dir := s.DataDir
	if dir == "" {
		dir = ResolveAppDataDir()
	}
	return filepath.Join(dir, "recent_projects.json")
}

func loadRecentProjectsFile(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var list []string
	if err := json.Unmarshal(b, &list); err != nil {
		return nil
	}
	return list
}

// RecordRecentProject adds path to the MRU recent-projects list (max 8 entries) and persists it.
func (s *Store) RecordRecentProject(path string) {
	p := strings.TrimSpace(path)
	if p == "" {
		return
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	cur := s.RecentProjects.Peek()
	out := make([]string, 0, 8)
	out = append(out, p)
	for _, existing := range cur {
		if existing != p && len(out) < 8 {
			out = append(out, existing)
		}
	}
	s.RecentProjects.Set(out)
	if b, err := json.MarshalIndent(out, "", "  "); err == nil {
		_ = os.WriteFile(s.recentProjectsPath(), b, 0o644)
	}
}

// SaveProject writes the active ASS project atomically to ActiveFilePath (or invokes SaveProjectAs if unsaved).
func (s *Store) SaveProject() (string, error) {
	s.FlushActiveEdit()
	target := strings.TrimSpace(s.ActiveFilePath.Peek())
	if target == "" {
		return s.SaveProjectAs()
	}
	return s.writeProjectToPath(target)
}

// SaveProjectAs prompts a native OS Save dialog (with graceful fallback to exports/<title>.ass in headless mode)
// and writes the active ASS project atomically.
func (s *Store) SaveProjectAs() (string, error) {
	s.FlushActiveEdit()
	base := strings.TrimSuffix(filepath.Base(s.ProjectTitle.Peek()), filepath.Ext(s.ProjectTitle.Peek()))
	if base == "" {
		base = "subforge_project"
	}
	defaultName := filepath.Join("exports", base+".ass")
	path, err := SaveFileDialog("保存 ASS 字幕工程", defaultName, ".ass", []FileFilter{
		{Name: "ASS 特效字幕 (*.ass)", Pattern: "*.ass"},
		{Name: "所有文件 (*.*)", Pattern: "*.*"},
	})
	if err != nil {
		return "", err
	}
	return s.writeProjectToPath(path)
}

func (s *Store) writeProjectToPath(path string) (string, error) {
	if !strings.HasSuffix(strings.ToLower(path), ".ass") {
		path += ".ass"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(s.Doc.String()), 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	s.savedRevision = s.Doc.Version
	s.ActiveFilePath.Set(path)
	s.ProjectTitle.Set(filepath.Base(path))
	s.IsDirty.Set(false)
	s.RecordRecentProject(path)
	s.Notify("已保存 · " + path)
	return path, nil
}

// NewBlankProject initializes a clean 1920x1080 SDR bilingual-ready ASS document with one editable starter line.
func (s *Store) NewBlankProject() {
	if !s.CanReplace() {
		return
	}
	doc := ass.NewDocument(1920, 1080)
	ass.ApplyBilingualPreset(doc, ass.PresetZHTopENBot, ass.RangeSDR, 1.0)
	doc.Events = []*ass.Event{
		{ID: ass.NewEventID(), Layer: 0, StartMS: 1000, EndMS: 4000, Style: "Default", Actor: "", RawText: ""},
	}
	s.installDocument(doc, "未命名.ass", "", false)
	s.SelectedID.Set(doc.Events[0].ID)
	s.SelectedSet.Replace(doc.Events[0].ID)
	s.EditText.Set(doc.Events[0].RawText)
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify("已新建字幕")
}

// StartBatchExportAsync launches multi-format/multi-resolution/multi-style export asynchronously
// so heavy 4K SUP rendering never blocks the 120fps GUI thread and streams live progress to the UI.
func (s *Store) StartBatchExportAsync() {
	if s.ExportBusy.Peek() {
		return
	}
	s.FlushActiveEdit()
	var styles []string
	if s.BatchStyleCurrent.Peek() {
		styles = append(styles, "current")
	}
	if s.BatchStyleZHEn.Peek() {
		styles = append(styles, "zh_top_en_bot")
	}
	if s.BatchStyleZHJa.Peek() {
		styles = append(styles, "zh_top_ja_bot")
	}
	if s.BatchStyleZHOnly.Peek() {
		styles = append(styles, "zh_only")
	}
	if len(styles) == 0 {
		styles = []string{"current"}
	}
	base := strings.TrimSuffix(filepath.Base(s.ProjectTitle.Peek()), filepath.Ext(s.ProjectTitle.Peek()))
	if base == "" {
		base = "subforge_sub"
	}
	outDir := strings.TrimSpace(s.BatchOutDir.Peek())
	if outDir == "" {
		outDir = filepath.Join("exports", "batch_release")
	}
	snap := s.Doc.Clone()
	opts := BatchExportOptions{
		FilterMode:         s.Renderer.FilterMode(),
		OutDir:             outDir,
		BaseName:           base,
		ExportASS:          s.BatchFmtASS.Peek(),
		ExportSUP:          s.BatchFmtSUP.Peek(),
		ExportSRT:          s.BatchFmtSRT.Peek(),
		ExportVTT:          s.BatchFmtVTT.Peek(),
		Res720p:            s.BatchRes720p.Peek(),
		Res1080p:           s.BatchRes1080p.Peek(),
		Res4K:              s.BatchRes4K.Peek(),
		RangeSDR:           s.BatchRangeSDR.Peek(),
		RangeHDR:           s.BatchRangeHDR.Peek(),
		HDRScale:           s.SUPHDRScale.Peek() / 100.0,
		StyleVariants:      styles,
		IncludeTraditional: s.BatchIncludeTC.Peek(),
		SRTKeepHTML:        s.IOKeepHTML.Peek(),
		SRTMergeBilingual:  s.IOMergeBiling.Peek(),
		SRTUTF8BOM:         s.IOUTF8BOM.Peek(),
		SRT16x9SafeWrap:    true,
		OnProgress: func(done, total int, fname string) {
			pct := float64(done) / float64(max(1, total))
			msg := fmt.Sprintf("正在导出 %d/%d · %s", done, total, fname)
			s.DispatchUI(func() {
				s.ExportProgress.Set(pct)
				s.ExportProgressText.Set(msg)
				tasks := append([]BatchTask(nil), s.BatchTasks.Peek()...)
				if len(tasks) > 0 && tasks[len(tasks)-1].Status == "执行中" {
					tasks[len(tasks)-1].Status = "已完成"
				}
				tasks = append(tasks, BatchTask{Name: fname, Status: "执行中"})
				s.BatchTasks.Set(tasks)
			})
		},
	}
	s.mu.Lock()
	s.batchCancel = make(chan struct{})
	s.mu.Unlock()
	opts.ShouldCancel = func() bool {
		s.mu.Lock()
		ch := s.batchCancel
		s.mu.Unlock()
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}

	s.ExportBusy.Set(true)
	s.ExportProgress.Set(0.05)
	s.ExportProgressText.Set("正在准备导出…")
	s.BatchTasks.Set([]BatchTask{{Name: "准备导出", Status: "执行中"}})

	go func() {
		rep, err := RunBatchExport(snap, opts)
		s.DispatchUI(func() {
			s.ExportBusy.Set(false)
			if err != nil {
				s.ExportProgress.Set(0)
				s.ExportProgressText.Set("")
				status := "失败"
				if errors.Is(err, pgs.ErrBatchCancelled) {
					status = "已取消"
				}
				tasks := append([]BatchTask(nil), s.BatchTasks.Peek()...)
				if len(tasks) > 0 {
					tasks[len(tasks)-1].Status = status
					tasks[len(tasks)-1].Detail = err.Error()
				}
				for i := range tasks {
					if tasks[i].Status == "排队中" {
						tasks[i].Status = "未执行"
					}
				}
				s.BatchTasks.Set(tasks)
				s.BatchLastSummary.Set("无法导出 · " + err.Error())
				s.Notify(s.BatchLastSummary.Peek())
				return
			}
			s.ExportProgress.Set(1.0)
			summary := fmt.Sprintf("已导出 %d 个文件到 %s", rep.TotalFiles, rep.OutDir)
			for _, note := range rep.Notes {
				if strings.Contains(note, "超过两行") || strings.Contains(note, "缺少") {
					summary += " · " + note
					break
				}
			}
			s.ExportProgressText.Set(summary)
			s.BatchLastSummary.Set(summary)
			tasks := append([]BatchTask(nil), s.BatchTasks.Peek()...)
			if len(tasks) > 0 && tasks[len(tasks)-1].Status == "执行中" {
				tasks[len(tasks)-1].Status = "已完成"
			}
			s.BatchTasks.Set(tasks)
			s.Notify(summary)
			s.ShowNativeToast("导出完成", summary, "", false)
		})
	}()
}

// CancelBatchExport 请求当前导出在完成正在写入的文件后停止。
func (s *Store) CancelBatchExport() {
	s.mu.Lock()
	ch := s.batchCancel
	s.mu.Unlock()
	if ch == nil || !s.ExportBusy.Peek() {
		return
	}
	select {
	case <-ch:
	default:
		close(ch)
	}
	s.Notify("已请求取消导出，正在收尾当前文件…")
}

func (s *Store) CanReplace() bool {
	s.FlushActiveEdit()
	return !s.IsDirty.Peek() || s.ConfirmChange == nil || s.ConfirmChange()
}
func (s *Store) installDocument(doc *ass.Document, title, path string, dirty bool) {
	s.StopPlayback()
	s.CancelASR()
	s.ASRProgress.Set(0)
	s.ASRStage.Set("就绪")
	s.Doc = doc
	w, h := doc.PlayRes()
	s.TSPosX.Set(float64(w) / 2)
	s.TSPosY.Set(float64(h) / 2)
	s.TSOrgX.Set(float64(w) / 2)
	s.TSOrgY.Set(float64(h) / 2)
	s.ActiveHandle = -1
	s.VectorClipPoints = nil
	s.QuadCorners = [4][2]float64{{0.35 * float64(w), 0.38 * float64(h)}, {0.65 * float64(w), 0.36 * float64(h)}, {0.64 * float64(w), 0.58 * float64(h)}, {0.34 * float64(w), 0.60 * float64(h)}}
	s.ClipRect = [4]float64{float64(w) / 6, float64(h) / 5, float64(w) * 5 / 6, float64(h) * 4 / 5}
	s.IOExportPath.Set("")
	s.IOImportPath.Set(path)
	s.BatchLastSummary.Set("选择要保存的字幕版本")
	s.History = ass.NewHistory(120)
	s.Folds = nil
	s.editLiveDirty = false
	s.SelectedSet.Clear()
	s.SelectedID.Set(0)
	s.EditText.Set("")
	s.ActiveFilePath.Set(path)
	s.ProjectTitle.Set(title)
	s.savedRevision = doc.Version
	if dirty {
		s.savedRevision = ^uint64(0)
	}
	s.IsDirty.Set(dirty)
	s.SUPReport.Set(nil)
	s.SUPDisplaySets = nil
	s.ASRSegments.Set(nil)
	s.SUPInspectSummary.Set("")
	s.SUPAutoFixed.Set(false)
	s.SyncActiveEventMetaSignals(nil)
	s.PreviewPresetKey.Set("")
	s.LoadScriptPropertiesToEditor()
}
func (s *Store) SaveFromUI(as bool) bool {
	var err error
	if as {
		_, err = s.SaveProjectAs()
	} else {
		_, err = s.SaveProject()
	}
	if err != nil && !errors.Is(err, ErrDialogCancelled) {
		s.Notify("保存失败：" + err.Error())
		s.ShowNativeToast("保存失败", err.Error(), "error", false)
	}
	return err == nil
}
func (s *Store) StartAutosave() {
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-s.closing:
				return
			case <-tick.C:
				s.DispatchUI(func() {
					if s.IsDirty.Peek() {
						if _, err := s.TriggerAutosave(); err != nil {
							s.Notify("自动保存失败：" + err.Error())
						}
					}
				})
			}
		}
	}()
}
func (s *Store) RecoverSnapshot() {
	doc, _, err := s.Autosave.RecoverLatest()
	if err != nil {
		s.Notify("还没有自动保存的字幕")
		return
	}
	if !s.CanReplace() {
		return
	}
	s.installDocument(doc, "恢复的工程.ass", "", true)
	s.reconcileSelectionAfterHistory()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify("已恢复上次自动保存，请另存为新文件")
}
