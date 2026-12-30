// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

type Appearance int

const (
	Light Appearance = iota
	Dark
	System
)

// LayoutConfig stores all user-adjusted split divider ratios, pane orientations,
// collapsible states, and density preferences, persisted to disk automatically.
type LayoutConfig struct {
	Preset              string     `json:"preset"`
	TimingTopPct        float32    `json:"timing_top_pct"`
	TimingLeftPct       float32    `json:"timing_left_pct"`
	TimingSwapLR        bool       `json:"timing_swap_lr"`
	TimingSwapTB        bool       `json:"timing_swap_tb"`
	HideVideo           bool       `json:"hide_video"`
	HideAudio           bool       `json:"hide_audio"`
	TypesetRightWidth   float32    `json:"typeset_right_width"`
	TypesetCodeHeight   float32    `json:"typeset_code_height"`
	TypesetSwapLR       bool       `json:"typeset_swap_lr"`
	HideFXPanel         bool       `json:"hide_fx_panel"`
	MasteringTopPct     float32    `json:"mastering_top_pct"`
	MasteringRightWidth float32    `json:"mastering_right_width"`
	ASRLeftWidth        float32    `json:"asr_left_width"`
	Appearance          Appearance `json:"appearance"`
	CompactDensity      bool       `json:"compact_density"`
}

func DefaultLayoutConfig() LayoutConfig {
	return LayoutConfig{
		Preset:              "classic",
		TimingTopPct:        50,
		TimingLeftPct:       48,
		TimingSwapLR:        false,
		TimingSwapTB:        false,
		HideVideo:           false,
		HideAudio:           false,
		TypesetRightWidth:   360,
		TypesetCodeHeight:   132,
		TypesetSwapLR:       false,
		HideFXPanel:         false,
		MasteringTopPct:     54,
		MasteringRightWidth: 420,
		ASRLeftWidth:        460,
		CompactDensity:      false,
	}
}

// LayoutSignals holds reactive MyGo signals bound directly to Split/SplitPercent/Collapsed widgets
// so dragging any pane divider stays persisted across tab switches and restarts.
type LayoutSignals struct {
	ConfigPath          string
	ModalOpen           *ui.Signal[bool]
	Preset              *ui.Signal[string]
	TimingTopPct        *ui.Signal[float32]
	TimingLeftPct       *ui.Signal[float32]
	TimingSwapLR        *ui.Signal[bool]
	TimingSwapTB        *ui.Signal[bool]
	HideVideo           *ui.Signal[bool]
	HideAudio           *ui.Signal[bool]
	TypesetRightWidth   *ui.Signal[float32]
	TypesetCodeHeight   *ui.Signal[float32]
	TypesetSwapLR       *ui.Signal[bool]
	HideFXPanel         *ui.Signal[bool]
	MasteringTopPct     *ui.Signal[float32]
	MasteringRightWidth *ui.Signal[float32]
	ASRLeftWidth        *ui.Signal[float32]
	Appearance          *ui.Signal[Appearance]
	CompactDensity      *ui.Signal[bool]
}

func NewLayoutSignals(configPath string) *LayoutSignals {
	cfg := DefaultLayoutConfig()
	ls := &LayoutSignals{
		ConfigPath:          configPath,
		ModalOpen:           ui.NewSignal(false),
		Preset:              ui.NewSignal(cfg.Preset),
		TimingTopPct:        ui.NewSignal(cfg.TimingTopPct),
		TimingLeftPct:       ui.NewSignal(cfg.TimingLeftPct),
		TimingSwapLR:        ui.NewSignal(cfg.TimingSwapLR),
		TimingSwapTB:        ui.NewSignal(cfg.TimingSwapTB),
		HideVideo:           ui.NewSignal(cfg.HideVideo),
		HideAudio:           ui.NewSignal(cfg.HideAudio),
		TypesetRightWidth:   ui.NewSignal(cfg.TypesetRightWidth),
		TypesetCodeHeight:   ui.NewSignal(cfg.TypesetCodeHeight),
		TypesetSwapLR:       ui.NewSignal(cfg.TypesetSwapLR),
		HideFXPanel:         ui.NewSignal(cfg.HideFXPanel),
		MasteringTopPct:     ui.NewSignal(cfg.MasteringTopPct),
		MasteringRightWidth: ui.NewSignal(cfg.MasteringRightWidth),
		ASRLeftWidth:        ui.NewSignal(cfg.ASRLeftWidth),
		Appearance:          ui.NewSignal(cfg.Appearance),
		CompactDensity:      ui.NewSignal(cfg.CompactDensity),
	}
	_ = ls.Load()
	return ls
}

func (l *LayoutSignals) Snapshot() LayoutConfig {
	return LayoutConfig{
		Preset:              l.Preset.Peek(),
		TimingTopPct:        l.TimingTopPct.Peek(),
		TimingLeftPct:       l.TimingLeftPct.Peek(),
		TimingSwapLR:        l.TimingSwapLR.Peek(),
		TimingSwapTB:        l.TimingSwapTB.Peek(),
		HideVideo:           l.HideVideo.Peek(),
		HideAudio:           l.HideAudio.Peek(),
		TypesetRightWidth:   l.TypesetRightWidth.Peek(),
		TypesetCodeHeight:   l.TypesetCodeHeight.Peek(),
		TypesetSwapLR:       l.TypesetSwapLR.Peek(),
		HideFXPanel:         l.HideFXPanel.Peek(),
		MasteringTopPct:     l.MasteringTopPct.Peek(),
		MasteringRightWidth: l.MasteringRightWidth.Peek(),
		ASRLeftWidth:        l.ASRLeftWidth.Peek(),
		Appearance:          l.Appearance.Peek(),
		CompactDensity:      l.CompactDensity.Peek(),
	}
}

func (l *LayoutSignals) Apply(cfg LayoutConfig) {
	// Migrate legacy 0..1 fractions cleanly to 0..100 percentages
	normPct := func(v float32) float32 {
		if v > 0 && v <= 1.0 {
			return v * 100
		}
		return v
	}
	if v := normPct(cfg.TimingTopPct); v >= 15 && v <= 85 {
		l.TimingTopPct.Set(v)
	}
	if v := normPct(cfg.TimingLeftPct); v >= 15 && v <= 85 {
		l.TimingLeftPct.Set(v)
	}
	if cfg.TypesetRightWidth >= 220 && cfg.TypesetRightWidth <= 700 {
		l.TypesetRightWidth.Set(cfg.TypesetRightWidth)
	}
	if cfg.TypesetCodeHeight >= 80 && cfg.TypesetCodeHeight <= 360 {
		l.TypesetCodeHeight.Set(cfg.TypesetCodeHeight)
	}
	if v := normPct(cfg.MasteringTopPct); v >= 20 && v <= 80 {
		l.MasteringTopPct.Set(v)
	}
	if cfg.MasteringRightWidth >= 260 && cfg.MasteringRightWidth <= 640 {
		l.MasteringRightWidth.Set(cfg.MasteringRightWidth)
	}
	if cfg.ASRLeftWidth >= 300 && cfg.ASRLeftWidth <= 720 {
		l.ASRLeftWidth.Set(cfg.ASRLeftWidth)
	}
	if cfg.Preset != "" {
		l.Preset.Set(cfg.Preset)
	}
	l.TimingSwapLR.Set(cfg.TimingSwapLR)
	l.TimingSwapTB.Set(cfg.TimingSwapTB)
	l.HideVideo.Set(cfg.HideVideo)
	l.HideAudio.Set(cfg.HideAudio)
	l.TypesetSwapLR.Set(cfg.TypesetSwapLR)
	l.HideFXPanel.Set(cfg.HideFXPanel)
	if cfg.Appearance >= Light && cfg.Appearance <= System {
		l.Appearance.Set(cfg.Appearance)
	}
	l.CompactDensity.Set(cfg.CompactDensity)
}

// Save writes the user's current layout atomically to disk.
func (l *LayoutSignals) Save() error {
	if l == nil || l.ConfigPath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(l.ConfigPath), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(l.Snapshot(), "", "  ")
	if err != nil {
		return err
	}
	tmp := l.ConfigPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, l.ConfigPath)
}

// Load restores saved layout preferences from disk if present.
func (l *LayoutSignals) Load() error {
	if l == nil || l.ConfigPath == "" {
		return nil
	}
	raw, err := os.ReadFile(l.ConfigPath)
	if err != nil {
		return err
	}
	var cfg LayoutConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	l.Apply(cfg)
	return nil
}

// ApplyLayoutPreset switches to one of 5 curated studio layouts and saves it.
func (s *Store) ApplyLayoutPreset(preset string) {
	cfg := s.Layout.Snapshot()
	cfg.Preset = preset
	switch preset {
	case "classic":
		cfg = s.defaultLayout()
	case "swapped":
		cfg.TimingSwapLR = true
		cfg.TimingSwapTB = false
		cfg.TimingLeftPct = 52
		cfg.HideVideo = false
		cfg.HideAudio = false
		cfg.TypesetSwapLR = true
	case "grid_top":
		cfg.TimingSwapTB = true
		cfg.TimingTopPct = 50
		cfg.HideVideo = false
		cfg.HideAudio = false
	case "audio_focus":
		cfg.HideVideo = true
		cfg.HideAudio = false
		cfg.TimingSwapTB = false
		cfg.TimingTopPct = 44
	case "cinema":
		cfg.HideVideo = false
		cfg.HideAudio = true
		cfg.TimingSwapTB = false
		cfg.TimingTopPct = 62
	}
	s.Layout.Apply(cfg)
	if err := s.Layout.Save(); err != nil {
		s.Notify("无法保存布局 · " + err.Error())
	}
}

// ResetLayout restores the default layout and persists it.
func (s *Store) ResetLayout() {
	s.Layout.Apply(s.defaultLayout())
	if err := s.Layout.Save(); err != nil {
		s.Notify("无法保存布局 · " + err.Error())
		return
	}
	s.Notify("已恢复默认布局")
}

// 布局预设只调整面板，保留用户选择的外观。
func (s *Store) defaultLayout() LayoutConfig {
	cfg := DefaultLayoutConfig()
	cfg.Appearance = s.Layout.Appearance.Peek()
	return cfg
}

func (s *Store) SetAppearance(mode Appearance) {
	if mode < Light || mode > System || s.Layout.Appearance.Peek() == mode {
		return
	}
	s.Layout.Appearance.Set(mode)
	if err := s.Layout.Save(); err != nil {
		s.Notify("已切换外观，但没有保存到下次启动")
	}
}
