// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/subforge/subforge/internal/ass"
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
		if errors.Is(err, ErrDialogCancelled) {
			return "", err
		}
		path = defaultName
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
	s.ActiveFilePath.Set(path)
	s.ProjectTitle.Set(filepath.Base(path))
	s.IsDirty.Set(false)
	s.RecordRecentProject(path)
	s.Notify("✓ 已保存工程 → " + path)
	s.ShowNativeToast("已保存工程", filepath.Base(path), "", false)
	return path, nil
}

// NewBlankProject initializes a clean 1920x1080 SDR bilingual-ready ASS document with one editable starter line.
func (s *Store) NewBlankProject() {
	s.StopPlayback()
	doc := ass.NewDocument(1920, 1080)
	ass.ApplyBilingualPreset(doc, ass.PresetZHTopENBot, ass.RangeSDR, 1.0)
	doc.Events = []*ass.Event{
		{ID: ass.NewEventID(), Layer: 0, StartMS: 1000, EndMS: 4000, Style: "Default", Actor: "", RawText: "在此输入第一条字幕"},
	}
	s.Doc = doc
	s.History = ass.NewHistory(120)
	s.Folds = nil
	s.ActiveFilePath.Set("")
	s.ProjectTitle.Set("Untitled.ass")
	s.IsDirty.Set(false)
	s.SelectedID.Set(doc.Events[0].ID)
	s.SelectedSet.Replace(doc.Events[0].ID)
	s.EditText.Set(doc.Events[0].RawText)
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify("✓ 已新建空白 1080p 双语工程")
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
			})
		},
	}

	s.ExportBusy.Set(true)
	s.ExportProgress.Set(0.05)
	s.ExportProgressText.Set("正在初始化多规格导出管线…")

	go func() {
		rep, err := RunBatchExport(snap, opts)
		s.DispatchUI(func() {
			s.ExportBusy.Set(false)
			if err != nil {
				s.ExportProgress.Set(0)
				s.ExportProgressText.Set("")
				s.Notify("一键多格式导出失败: " + err.Error())
				return
			}
			s.ExportProgress.Set(1.0)
			summary := fmt.Sprintf("✓ 已生成 %d 个文件至 %s（SRT 恒定 16:9）", rep.TotalFiles, rep.OutDir)
			s.ExportProgressText.Set(summary)
			s.BatchLastSummary.Set(summary)
			s.Notify(summary)
			s.ShowNativeToast("批量多格式导出完成", summary, "", false)
		})
	}()
}
