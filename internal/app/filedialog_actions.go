// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/fx"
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
		{Name: "字幕文件 (*.ass;*.ssa;*.srt;*.vtt;*.lrc;*.sup)", Pattern: "*.ass;*.ssa;*.srt;*.vtt;*.lrc;*.sup"},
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
	s.loadVideo(path)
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

// 用户取消选择或文件读取失败时保留输入内容。
func (s *Store) BrowseSubtitleForImport() {
	path, err := OpenFileDialog("打开字幕", SubtitleFileFilters)
	if err != nil {
		if !errors.Is(err, ErrDialogCancelled) {
			s.Notify(err.Error())
		}
		return
	}
	s.IOImportPath.Set(path)
	if strings.EqualFold(filepath.Ext(path), ".sup") {
		err = s.InspectExternalSUP(path)
		if err != nil {
			s.Notify("无法检查蓝光字幕 · " + err.Error())
		}
	} else {
		_, _, err = s.ImportSubtitleFromFile(path)
	}
	if err == nil {
		s.IOModalOpen.Set(false)
	}
}

// BrowseOpenBilingualSecond chooses the secondary subtitle file for bilingual auto-alignment & merge.
func (s *Store) BrowseOpenBilingualSecond() {
	path, err := OpenFileDialog("选择第二份字幕", SubtitleFileFilters)
	if err != nil {
		if !errors.Is(err, ErrDialogCancelled) {
			s.Notify(err.Error())
		}
		return
	}
	s.BilingFileB.Set(path)
	s.Notify("已选择字幕 · " + filepath.Base(path))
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
	path, err := SaveFileDialog("导出字幕", base+ext, ext, []FileFilter{{Name: strings.ToUpper(ext[1:]) + " 文件 (*" + ext + ")", Pattern: "*" + ext}})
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
		s.Notify("无法选择导出路径：" + err.Error())
		return
	}
	if !strings.HasSuffix(strings.ToLower(path), ".sup") {
		path += ".sup"
	}
	s.StartMastering(path, alsoWriteScenarist, true)
}

// 在界面线程冻结字幕和参数。编码器拥有独立渲染器，避免阻塞播放与编辑。
func (s *Store) StartMastering(path string, bundle, autoFix bool) {
	if s.ExportBusy.Peek() {
		s.Notify("正在导出，请稍候")
		return
	}
	s.FlushActiveEdit()
	original := s.Doc
	snap := original.Clone()
	mode := s.Renderer.FilterMode()
	opt := s.CurrentPGOptions(autoFix)
	s.ExportBusy.Set(true)
	s.ExportProgress.Set(0)
	s.ExportProgressText.Set("正在检查母版…")
	s.SUPReport.Set(nil)
	s.SUPDisplaySets = nil
	go func() {
		r := media.NewASSRenderer(opt.CanvasWidth, opt.CanvasHeight)
		defer r.Close()
		r.SetFilterMode(mode)
		sets, rep, err := pgs.EncodeDocument(snap, r, pgs.FastGoQuantizer{}, opt)
		if err == nil && path != "" {
			err = writeMaster(path, bundle, sets, rep, opt)
		}
		s.DispatchUI(func() {
			s.ExportBusy.Set(false)
			s.ExportProgressText.Set("")
			current := original == s.Doc && snap.Version == original.Version && mode == s.Renderer.FilterMode() && opt == s.CurrentPGOptions(autoFix)
			if current && rep != nil {
				s.setMasteringReport(sets, rep, opt)
			}
			if err != nil {
				s.Notify("无法生成母版 · " + err.Error())
				return
			}
			if path != "" {
				msg := "已导出母版 · " + path
				for _, issue := range rep.Issues {
					if issue.Code == "FONT_GLYPH" {
						msg = "已导出，请复核缺字 · " + issue.Message
						break
					}
				}
				s.Notify(msg)
				return
			}
			if !current || rep == nil {
				s.Notify("字幕或设置已更改，请重新检查母版")
				return
			}
			if !rep.Passed {
				s.Notify(fmt.Sprintf("仍有 %d 项需要处理", len(rep.Issues)))
				return
			}
			s.Notify(fmt.Sprintf("检查通过 · 峰值 %d kbps", rep.PeakBitrateKbps))
		})
	}()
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
	s.setMasteringReport(sets, rep, opt)

	if err := writeMaster(supPath, alsoWriteScenarist, sets, rep, opt); err != nil {
		return rep, err
	}
	s.Notify("已导出字幕 · " + supPath)
	return rep, nil
}
func writeMaster(supPath string, alsoWriteScenarist bool, sets []pgs.DisplaySet, rep *pgs.VerifyReport, opt pgs.EncodeOptions) error {
	if err := os.MkdirAll(filepath.Dir(supPath), 0755); err != nil {
		return err
	}
	if !rep.Passed {
		return fmt.Errorf("还有 %d 项问题，母版未导出", len(rep.Issues))
	}
	supF, err := os.Create(supPath)
	if err != nil {
		return err
	}
	writeErr := pgs.WriteSUP(supF, sets)
	closeErr := supF.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}

	if alsoWriteScenarist {
		stem := strings.TrimSuffix(supPath, filepath.Ext(supPath))
		pesF, err := os.Create(stem + ".pes")
		if err != nil {
			return err
		}
		muiF, err := os.Create(stem + ".mui")
		if err != nil {
			_ = pesF.Close()
			return err
		}
		err = pgs.WritePESAndMUI(pesF, muiF, sets, opt)
		err = errors.Join(err, pesF.Close(), muiF.Close())
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) chooseReferenceAudio() {
	dst := s.realAudio()
	if dst == nil {
		s.Notify("打开带音轨的视频后，就可以按音轨对轴")
		return
	}
	path, err := OpenFileDialog("选择字幕原片的音频或视频", append([]FileFilter{{Name: "音频", Pattern: "*.wav;*.flac;*.mp3;*.m4a;*.aac;*.ogg"}}, VideoFileFilters...))
	if err != nil {
		if !errors.Is(err, ErrDialogCancelled) {
			s.Notify(err.Error())
		}
		return
	}
	s.FlushActiveEdit()
	doc, version := s.Doc, s.Doc.Version
	s.Notify("正在对比两条音轨…")
	go func() {
		src, err := media.ExtractPCM16kMono(path)
		shift, confidence := fx.ComputeAudioShiftMS(src, dst.Samples, dst.SampleRate, 2)
		s.DispatchUI(func() {
			if s.Doc != doc || doc.Version != version || dst != s.Audio {
				s.Notify("工程已改变，未应用偏移")
				return
			}
			if err != nil {
				s.Notify(err.Error())
				return
			}
			if confidence < 0.3 {
				s.Notify("两条音轨差异较大，字幕时间保持不变")
				return
			}
			if shift != 0 {
				_ = s.History.Commit(doc, "音轨对轴", func(d *ass.Document) error { fx.ShiftDocument(d, shift); return nil })
				s.RefreshDerived()
				s.RefreshVideoFrame()
			}
			s.Notify(fmt.Sprintf("对轴偏移 %+d ms · 相似度 %.0f%%", shift, confidence*100))
		})
	}()
}
