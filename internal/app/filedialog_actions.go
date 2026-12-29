// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/subforge/subforge/internal/media"
	"github.com/subforge/subforge/internal/pgs"
)

// ErrDialogCancelled is returned when the user dismisses the native file chooser.
var ErrDialogCancelled = errors.New("file dialog cancelled")

// FileFilter describes one entry in the native file picker dropdown.
type FileFilter struct {
	Name    string
	Pattern string // semicolon-separated glob list, e.g. "*.ass;*.srt;*.sup"
}

var (
	VideoFileFilters = []FileFilter{
		{Name: "视频媒体 (*.mkv;*.mp4;*.m2ts;*.mov;*.avi;*.webm)", Pattern: "*.mkv;*.mp4;*.m2ts;*.mov;*.avi;*.webm;*.ts"},
		{Name: "所有文件 (*.*)", Pattern: "*.*"},
	}
	SubtitleFileFilters = []FileFilter{
		{Name: "字幕文件 (*.ass;*.ssa;*.srt;*.vtt;*.lrc;*.sup)", Pattern: "*.ass;*.ssa;*.srt;*.vtt;*.lrc;*.sup;*.txt"},
		{Name: "所有文件 (*.*)", Pattern: "*.*"},
	}
	SUPFileFilters = []FileFilter{
		{Name: "Blu-ray PGS 图形字幕 (*.sup)", Pattern: "*.sup"},
		{Name: "所有文件 (*.*)", Pattern: "*.*"},
	}
)

// BrowseOpenVideo opens a native OS file picker and loads the selected video + audio track.
func (s *Store) BrowseOpenVideo() {
	path, err := OpenFileDialog("打开视频片源", VideoFileFilters)
	if err != nil {
		if !errors.Is(err, ErrDialogCancelled) {
			s.Notify(err.Error())
		}
		return
	}
	if err := s.OpenVideoFile(path, media.HWAccelAuto); err != nil {
		s.Notify("加载视频失败: " + err.Error())
	}
}

// BrowseOpenSubtitle opens a native OS file picker and loads the selected ASS/SRT/VTT/LRC/SUP file.
func (s *Store) BrowseOpenSubtitle() {
	path, err := OpenFileDialog("打开字幕文件", SubtitleFileFilters)
	if err != nil {
		if !errors.Is(err, ErrDialogCancelled) {
			s.Notify(err.Error())
		}
		return
	}
	s.IOImportPath.Set(path)
	s.HandleDroppedFiles([]string{path})
}

// BrowseOpenBilingualSecond chooses the secondary subtitle file for bilingual auto-alignment & merge.
func (s *Store) BrowseOpenBilingualSecond() {
	path, err := OpenFileDialog("选择第二语种字幕文件 (英文/日文/中文)", SubtitleFileFilters)
	if err != nil {
		if !errors.Is(err, ErrDialogCancelled) {
			s.Notify(err.Error())
		}
		return
	}
	s.BilingFileB.Set(path)
	s.Notify("已选择第二语种字幕: " + filepath.Base(path))
}

// BrowseSaveExportSubtitle chooses an output path for ASS/SRT/VTT/LRC/TXT export in the I/O modal.
func (s *Store) BrowseSaveExportSubtitle() {
	ext := ".srt"
	switch s.IOTargetFmt.Peek() {
	case 0:
		ext = ".ass"
	case 1:
		ext = ".srt"
	case 2:
		ext = ".vtt"
	case 3:
		ext = ".lrc"
	case 4:
		ext = ".txt"
	}
	base := strings.TrimSuffix(filepath.Base(s.ProjectTitle.Peek()), filepath.Ext(s.ProjectTitle.Peek()))
	if base == "" {
		base = "subforge_out"
	}
	path, err := SaveFileDialog("选择字幕导出路径", base+ext, ext, SubtitleFileFilters)
	if err != nil {
		if !errors.Is(err, ErrDialogCancelled) {
			s.Notify(err.Error())
		}
		return
	}
	s.IOExportPath.Set(path)
}

// BrowseExportSUP opens a native Save dialog and exports a verified Blu-ray .sup file
// (and optional sibling .pes + .mui Scenarist mastering pair).
func (s *Store) BrowseExportSUP(alsoWriteScenarist bool) {
	base := strings.TrimSuffix(filepath.Base(s.ProjectTitle.Peek()), filepath.Ext(s.ProjectTitle.Peek()))
	if base == "" {
		base = "subforge_out"
	}
	defaultName := filepath.Join("exports", base+".sup")
	path, err := SaveFileDialog("导出 Blu-ray .sup 图形字幕", defaultName, ".sup", SUPFileFilters)
	if err != nil {
		if errors.Is(err, ErrDialogCancelled) {
			return
		}
		// Headless / fallback path when no desktop picker is available
		path = defaultName
	}
	if _, err := s.ExportSingleSUPFile(path, alsoWriteScenarist); err != nil {
		s.Notify("导出 .sup 失败: " + err.Error())
	}
}

// ExportSingleSUPFile encodes the current ASS document directly into a Blu-ray PGS .sup file
// (using AutoFix so Scenarist buffer/bitrate/epoch constraints pass cleanly), and optionally
// writes sibling .pes + .mui files for Scenarist BD/UHD import.
func (s *Store) ExportSingleSUPFile(supPath string, alsoWriteScenarist bool) (*pgs.VerifyReport, error) {
	s.FlushActiveEdit()
	supPath = strings.TrimSpace(supPath)
	if supPath == "" {
		base := strings.TrimSuffix(filepath.Base(s.ProjectTitle.Peek()), filepath.Ext(s.ProjectTitle.Peek()))
		if base == "" {
			base = "subforge_out"
		}
		supPath = filepath.Join("exports", base+".sup")
	}
	if !strings.HasSuffix(strings.ToLower(supPath), ".sup") {
		supPath += ".sup"
	}
	if err := os.MkdirAll(filepath.Dir(supPath), 0o755); err != nil {
		return nil, err
	}

	opt := s.CurrentPGOptions(true)
	sets, rep, err := pgs.EncodeDocument(s.Doc, s.Renderer, pgs.FastGoQuantizer{}, opt)
	if err != nil {
		return nil, err
	}
	s.SUPDisplaySets = sets
	s.SUPReport.Set(rep)
	s.SUPAutoFixed.Set(rep.Passed)

	supF, err := os.Create(supPath)
	if err != nil {
		return nil, err
	}
	writeErr := pgs.WriteSUP(supF, sets)
	closeErr := supF.Close()
	if writeErr != nil {
		return rep, writeErr
	}
	if closeErr != nil {
		return rep, closeErr
	}

	extra := ""
	if alsoWriteScenarist {
		stem := strings.TrimSuffix(supPath, filepath.Ext(supPath))
		pesF, err := os.Create(stem + ".pes")
		if err != nil {
			return rep, err
		}
		muiF, err := os.Create(stem + ".mui")
		if err != nil {
			_ = pesF.Close()
			return rep, err
		}
		err = pgs.WritePESAndMUI(pesF, muiF, sets, opt)
		_ = pesF.Close()
		_ = muiF.Close()
		if err != nil {
			return rep, err
		}
		extra = " + .pes/.mui"
	}

	status := "PASS"
	if !rep.Passed {
		status = fmt.Sprintf("%d 项提示", len(rep.Issues))
	}
	s.Notify(fmt.Sprintf("✓ 已导出 Blu-ray SUP 字幕%s → %s (%d DisplaySets · 峰值 %d kbps · 大金 %s)",
		extra, supPath, rep.DisplaySetCount, rep.PeakBitrateKbps, status))
	return rep, nil
}
