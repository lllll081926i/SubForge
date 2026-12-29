// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/subforge/subforge/internal/ass"
)

func (s *Store) targetFormatFromIndex(idx int) ass.SubtitleFormat {
	switch idx {
	case 0:
		return ass.FormatASS
	case 1:
		return ass.FormatSRT
	case 2:
		return ass.FormatVTT
	case 3:
		return ass.FormatLRC
	case 4:
		return ass.FormatTXT
	default:
		return ass.FormatSRT
	}
}

func (s *Store) srtExportOptions() ass.SRTExportOptions {
	return ass.SRTExportOptions{
		KeepBasicFormatting: s.IOKeepHTML.Peek(),
		MergeOverlaps:       s.IOMergeBiling.Peek(),
		UTF8BOM:             s.IOUTF8BOM.Peek(),
		Enforce16x9SafeWrap: true,
		MaxZHPerLine:        18,
		MaxENPerLine:        42,
	}
}

// OpenImportConvertModal refreshes the live converted preview and opens the unified Subtitle IO dialog.
func (s *Store) OpenImportConvertModal() {
	s.IOActiveMode.Set(0)
	s.RefreshConvertPreview()
	s.IOModalOpen.Set(true)
}

// OpenBatchExportModal opens the unified Subtitle IO dialog directly on the Batch Multi-Format/Res/Style tab.
func (s *Store) OpenBatchExportModal() {
	s.IOActiveMode.Set(1)
	s.IOModalOpen.Set(true)
}

// RefreshConvertPreview renders a snippet preview of the current project in the selected target format
// and automatically aligns the suggested output file extension.
func (s *Store) RefreshConvertPreview() {
	target := s.targetFormatFromIndex(s.IOTargetFmt.Peek())
	curPath := strings.TrimSpace(s.IOExportPath.Peek())
	if curPath == "" {
		curPath = "exports/subtitle." + string(target)
	} else {
		ext := filepath.Ext(curPath)
		base := strings.TrimSuffix(curPath, ext)
		curPath = base + "." + string(target)
	}
	s.IOExportPath.Set(curPath)

	var buf bytes.Buffer
	opts := s.srtExportOptions()
	switch target {
	case ass.FormatSRT:
		_ = s.Doc.WriteSRTWithOptions(&buf, opts)
	case ass.FormatVTT:
		_ = s.Doc.WriteVTT(&buf, opts)
	case ass.FormatLRC:
		_ = s.Doc.WriteLRC(&buf)
	case ass.FormatTXT:
		_ = s.Doc.WritePlainText(&buf, false)
	default:
		_ = s.Doc.Write(&buf)
	}
	preview := strings.TrimPrefix(buf.String(), "\uFEFF")
	if pr := []rune(preview); len(pr) > 500 {
		preview = string(pr[:500]) + "\n..."
	}
	s.IOPreviewText.Set(preview)
}

// ImportSubtitleFromFile loads an .ass / .ssa / .srt / .vtt / .lrc file into the studio (undoable).
func (s *Store) ImportSubtitleFromFile(path string) (ass.SubtitleFormat, int, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", 0, fmt.Errorf("请输入要导入的字幕文件路径")
	}
	f, err := os.Open(path)
	if err != nil {
		s.Notify("导入失败: " + err.Error())
		return "", 0, err
	}
	defer f.Close()

	parsed, fmtKind, err := ass.ParseAuto(path, f)
	if err != nil {
		s.Notify("字幕解析失败: " + err.Error())
		return "", 0, err
	}
	fk, cnt, rerr := s.replaceDocumentWithImported(filepath.Base(path), fmtKind, parsed)
	if rerr == nil {
		s.RecordRecentProject(path)
		if fmtKind == ass.FormatASS {
			s.ActiveFilePath.Set(path)
			s.IsDirty.Set(false)
		}
	}
	return fk, cnt, rerr
}

// ImportSubtitleFromText auto-detects and imports pasted ASS/SRT/VTT/LRC text directly into the studio.
func (s *Store) ImportSubtitleFromText(raw string) (ass.SubtitleFormat, int, error) {
	if strings.TrimSpace(raw) == "" {
		err := fmt.Errorf("请先粘贴 ASS / SRT / VTT / LRC 字幕内容")
		s.Notify(err.Error())
		return "", 0, err
	}
	parsed, fmtKind, err := ass.ParseAuto("pasted.srt", strings.NewReader(raw))
	if err != nil {
		s.Notify("解析失败: " + err.Error())
		return "", 0, err
	}
	return s.replaceDocumentWithImported("imported."+string(fmtKind), fmtKind, parsed)
}

func (s *Store) replaceDocumentWithImported(name string, fmtKind ass.SubtitleFormat, parsed *ass.Document) (ass.SubtitleFormat, int, error) {
	if parsed == nil || len(parsed.Events) == 0 {
		err := fmt.Errorf("未识别到有效字幕行 (%s)", strings.ToUpper(string(fmtKind)))
		s.Notify(err.Error())
		return fmtKind, 0, err
	}
	_ = s.History.Commit(s.Doc, "导入字幕 ("+strings.ToUpper(string(fmtKind))+")", func(d *ass.Document) error {
		d.SectionOrder = append([]string(nil), parsed.SectionOrder...)
		d.RawSections = make(map[string][]string, len(parsed.RawSections))
		for k, v := range parsed.RawSections {
			d.RawSections[k] = append([]string(nil), v...)
		}
		d.ScriptInfo = append([]ass.KVLine(nil), parsed.ScriptInfo...)
		d.Styles = append([]ass.Style(nil), parsed.Styles...)
		d.Events = make([]*ass.Event, len(parsed.Events))
		for i, ev := range parsed.Events {
			d.Events[i] = ev.Clone()
		}
		return nil
	})
	s.Folds = nil
	s.ProjectTitle.Set(name)
	firstID := s.Doc.Events[0].ID
	s.SelectedSet.Clear()
	s.SelectedSet.Add(firstID)
	s.SelectedID.Set(firstID)
	s.EditText.Set(s.Doc.Events[0].RawText)
	s.CurrentMS.Set((s.Doc.Events[0].StartMS + s.Doc.Events[0].EndMS) / 2)
	s.CheckVideoScriptSync()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.RefreshConvertPreview()
	s.Notify(fmt.Sprintf("已导入 %s (%s · %d 行，可随时 Ctrl+Z 撤销)", name, strings.ToUpper(string(fmtKind)), len(s.Doc.Events)))
	return fmtKind, len(s.Doc.Events), nil
}

// ExportCurrentSubtitle writes the current studio document into ASS, SRT, VTT, LRC, or TXT.
func (s *Store) ExportCurrentSubtitle(outPath string, target ass.SubtitleFormat) (int, error) {
	s.FlushActiveEdit()
	outPath = strings.TrimSpace(outPath)
	if outPath == "" {
		outPath = filepath.Join("exports", "subtitle."+string(target))
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		s.Notify("创建目录失败: " + err.Error())
		return 0, err
	}

	var buf bytes.Buffer
	opts := s.srtExportOptions()
	var err error
	switch target {
	case ass.FormatSRT:
		err = s.Doc.WriteSRTWithOptions(&buf, opts)
	case ass.FormatVTT:
		err = s.Doc.WriteVTT(&buf, opts)
	case ass.FormatLRC:
		err = s.Doc.WriteLRC(&buf)
	case ass.FormatTXT:
		err = s.Doc.WritePlainText(&buf, false)
	default:
		target = ass.FormatASS
		err = s.Doc.Write(&buf)
	}
	if err != nil {
		s.Notify("导出失败: " + err.Error())
		return 0, err
	}
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		s.Notify("写入失败: " + err.Error())
		return 0, err
	}
	s.Notify(fmt.Sprintf("已导出 %s 格式至 %s (%d 行)", strings.ToUpper(string(target)), outPath, len(s.Doc.Events)))
	return len(s.Doc.Events), nil
}

// ExportCurrentSubtitleFromModal exports using the current modal target format & output path signals.
func (s *Store) ExportCurrentSubtitleFromModal() (int, error) {
	target := s.targetFormatFromIndex(s.IOTargetFmt.Peek())
	return s.ExportCurrentSubtitle(s.IOExportPath.Peek(), target)
}

// SortAllEventsChronologically orders all events by (StartMS, EndMS) inside an undoable transaction.
func (s *Store) SortAllEventsChronologically() int {
	_ = s.History.Commit(s.Doc, "按时间顺序重排字幕", func(d *ass.Document) error {
		sort.SliceStable(d.Events, func(i, j int) bool {
			if d.Events[i].StartMS != d.Events[j].StartMS {
				return d.Events[i].StartMS < d.Events[j].StartMS
			}
			return d.Events[i].EndMS < d.Events[j].EndMS
		})
		return nil
	})
	s.RefreshDerived()
	s.Notify(fmt.Sprintf("已按开始时间重排全部 %d 行字幕", len(s.Doc.Events)))
	return len(s.Doc.Events)
}
