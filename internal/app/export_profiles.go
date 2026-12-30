// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ExportProfile 保存一组可复用的批量导出选择。它只记录界面选项，不包含字幕内容。
type ExportProfile struct {
	Name         string `json:"name"`
	OutDir       string `json:"out_dir"`
	FmtASS       bool   `json:"fmt_ass"`
	FmtSUP       bool   `json:"fmt_sup"`
	FmtSRT       bool   `json:"fmt_srt"`
	FmtVTT       bool   `json:"fmt_vtt"`
	Res720p      bool   `json:"res_720p"`
	Res1080p     bool   `json:"res_1080p"`
	Res4K        bool   `json:"res_4k"`
	RangeSDR     bool   `json:"range_sdr"`
	RangeHDR     bool   `json:"range_hdr"`
	StyleCurrent bool   `json:"style_current"`
	StyleZHEn    bool   `json:"style_zh_en"`
	StyleZHJa    bool   `json:"style_zh_ja"`
	StyleZHOnly  bool   `json:"style_zh_only"`
	IncludeTC    bool   `json:"include_traditional"`
}

func (s *Store) exportProfilesPath() string { return filepath.Join(s.DataDir, "export_profiles.json") }

func loadExportProfiles(path string) []ExportProfile {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var profiles []ExportProfile
	if json.Unmarshal(b, &profiles) != nil {
		return nil
	}
	return profiles
}

func (s *Store) saveExportProfiles() error {
	if err := os.MkdirAll(s.DataDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.ExportProfiles.Peek(), "", "  ")
	if err != nil {
		return err
	}
	tmp := s.exportProfilesPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.exportProfilesPath())
}

func (s *Store) currentExportProfile(name string) ExportProfile {
	return ExportProfile{Name: strings.TrimSpace(name), OutDir: s.BatchOutDir.Peek(), FmtASS: s.BatchFmtASS.Peek(), FmtSUP: s.BatchFmtSUP.Peek(), FmtSRT: s.BatchFmtSRT.Peek(), FmtVTT: s.BatchFmtVTT.Peek(), Res720p: s.BatchRes720p.Peek(), Res1080p: s.BatchRes1080p.Peek(), Res4K: s.BatchRes4K.Peek(), RangeSDR: s.BatchRangeSDR.Peek(), RangeHDR: s.BatchRangeHDR.Peek(), StyleCurrent: s.BatchStyleCurrent.Peek(), StyleZHEn: s.BatchStyleZHEn.Peek(), StyleZHJa: s.BatchStyleZHJa.Peek(), StyleZHOnly: s.BatchStyleZHOnly.Peek(), IncludeTC: s.BatchIncludeTC.Peek()}
}

// SaveExportProfile 保存当前选择。重名方案会覆盖原方案，避免出现两个看不出区别的版本。
func (s *Store) SaveExportProfile() error {
	name := strings.TrimSpace(s.BatchProfileName.Peek())
	if name == "" {
		return fmt.Errorf("请先填写方案名称")
	}
	p := s.currentExportProfile(name)
	profiles := append([]ExportProfile(nil), s.ExportProfiles.Peek()...)
	found := false
	for i := range profiles {
		if profiles[i].Name == name {
			profiles[i] = p
			found = true
			break
		}
	}
	if !found {
		profiles = append(profiles, p)
	}
	s.ExportProfiles.Set(profiles)
	return s.saveExportProfiles()
}

func (s *Store) ApplyExportProfile(p ExportProfile) {
	s.BatchProfileName.Set(p.Name)
	s.BatchOutDir.Set(p.OutDir)
	s.BatchFmtASS.Set(p.FmtASS)
	s.BatchFmtSUP.Set(p.FmtSUP)
	s.BatchFmtSRT.Set(p.FmtSRT)
	s.BatchFmtVTT.Set(p.FmtVTT)
	s.BatchRes720p.Set(p.Res720p)
	s.BatchRes1080p.Set(p.Res1080p)
	s.BatchRes4K.Set(p.Res4K)
	s.BatchRangeSDR.Set(p.RangeSDR)
	s.BatchRangeHDR.Set(p.RangeHDR)
	s.BatchStyleCurrent.Set(p.StyleCurrent)
	s.BatchStyleZHEn.Set(p.StyleZHEn)
	s.BatchStyleZHJa.Set(p.StyleZHJa)
	s.BatchStyleZHOnly.Set(p.StyleZHOnly)
	s.BatchIncludeTC.Set(p.IncludeTC)
	s.RefreshConvertPreview()
}

func (s *Store) DeleteExportProfile(name string) error {
	profiles := make([]ExportProfile, 0, len(s.ExportProfiles.Peek()))
	for _, p := range s.ExportProfiles.Peek() {
		if p.Name != name {
			profiles = append(profiles, p)
		}
	}
	s.ExportProfiles.Set(profiles)
	return s.saveExportProfiles()
}
