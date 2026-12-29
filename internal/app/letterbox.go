// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"fmt"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
)

// SetVideoLetterboxPreset applies a preset vertical black-bar padding mode (none, 16:9, 16:10, 4:3)
// so narrow CinemaScope videos (e.g. 2.39:1 1920x804) gain clean top/bottom mattes for subtitles.
func (s *Store) SetVideoLetterboxPreset(mode media.LetterboxMode) {
	if s.Video == nil {
		return
	}
	if mode == "" {
		mode = media.LetterboxNone
	}
	meta := s.Video.Meta()
	cfg := media.LetterboxConfig{Mode: mode}
	topPx, botPx, effW, effH := media.ComputeLetterboxPadding(meta.Width, meta.Height, cfg)
	cfg.TopPx = topPx
	cfg.BottomPx = botPx

	s.Video.SetLetterbox(cfg)
	s.VideoPadMode.Set(string(mode))
	s.VideoPadTopPx.Set(float64(topPx))
	s.VideoPadBottomPx.Set(float64(botPx))
	s.updateVideoPadSummary()
	s.InvalidateVideoFrameCache()
	s.RefreshVideoFrame()

	if mode == media.LetterboxNone {
		s.Notify(fmt.Sprintf("已恢复原始视频比例 (%d×%d)", meta.Width, meta.Height))
	} else if topPx == 0 && botPx == 0 {
		s.Notify(fmt.Sprintf("当前视频 (%d×%d) 高度已满足 %s 比例，无需补黑边（可点击「手动加黑边」自定义上下黑边）", meta.Width, meta.Height, mode))
	} else {
		s.Notify(fmt.Sprintf("✓ 已为视频上下补黑边至 %s → %d×%d（上 +%dpx / 下 +%dpx）", mode, effW, effH, topPx, botPx))
	}
}

// ApplyCustomVideoLetterbox applies explicit top & bottom black-bar heights (supports asymmetric mattes).
func (s *Store) ApplyCustomVideoLetterbox(topPx, bottomPx int) {
	if s.Video == nil {
		return
	}
	if topPx < 0 {
		topPx = 0
	}
	if bottomPx < 0 {
		bottomPx = 0
	}
	mode := media.LetterboxCustom
	if topPx == 0 && bottomPx == 0 {
		mode = media.LetterboxNone
	}
	cfg := media.LetterboxConfig{
		Mode:     mode,
		TopPx:    topPx,
		BottomPx: bottomPx,
	}
	s.Video.SetLetterbox(cfg)
	effW, effH, rTop, rBot := s.Video.EffectiveResolution()
	s.VideoPadMode.Set(string(mode))
	s.VideoPadTopPx.Set(float64(rTop))
	s.VideoPadBottomPx.Set(float64(rBot))
	s.updateVideoPadSummary()
	s.InvalidateVideoFrameCache()
	s.RefreshVideoFrame()

	if mode == media.LetterboxNone {
		s.Notify("已清除上下黑边，恢复原画比例")
	} else {
		s.Notify(fmt.Sprintf("✓ 已手动添加上下黑边：上 +%dpx / 下 +%dpx → 有效画面 %d×%d", rTop, rBot, effW, effH))
	}
}

// CycleVideoLetterboxPreset cycles none -> 16:9 -> 16:10 -> 4:3 -> none (bound to Ctrl+L).
func (s *Store) CycleVideoLetterboxPreset() {
	order := []media.LetterboxMode{
		media.LetterboxNone,
		media.Letterbox16x9,
		media.Letterbox16x10,
		media.Letterbox4x3,
	}
	cur := media.LetterboxMode(s.VideoPadMode.Peek())
	nextIdx := 1
	for i, m := range order {
		if m == cur {
			nextIdx = (i + 1) % len(order)
			break
		}
	}
	s.SetVideoLetterboxPreset(order[nextIdx])
}

// SyncScriptToLetterboxedVideo synchronizes ASS PlayRes/LayoutRes to the padded effective video
// resolution (so bottom subtitles sit directly inside the lower black bar) inside an undoable transaction.
func (s *Store) SyncScriptToLetterboxedVideo() {
	if s.Video == nil {
		return
	}
	effW, effH, topPx, botPx := s.Video.EffectiveResolution()
	if effW <= 0 || effH <= 0 {
		return
	}
	_ = s.History.Commit(s.Doc, "同步黑边后分辨率至脚本", func(d *ass.Document) error {
		ass.ResampleResolution(d, effW, effH)
		d.SetScriptInfo("LayoutResX", fmt.Sprintf("%d", effW))
		d.SetScriptInfo("LayoutResY", fmt.Sprintf("%d", effH))
		return nil
	})
	s.CheckVideoScriptSync()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 已将脚本 PlayRes 同步为黑边后画布 %d×%d（上 +%d / 下 +%dpx）", effW, effH, topPx, botPx))
}

func (s *Store) updateVideoPadSummary() {
	if s.Video == nil {
		return
	}
	cfg := s.Video.Letterbox()
	_, _, topPx, botPx := s.Video.EffectiveResolution()
	switch cfg.Mode {
	case "", media.LetterboxNone:
		s.VideoPadSummary.Set("原画")
	case media.LetterboxCustom:
		if topPx == 0 && botPx == 0 {
			s.VideoPadSummary.Set("原画")
		} else {
			s.VideoPadSummary.Set("黑边")
		}
	default:
		s.VideoPadSummary.Set(string(cfg.Mode))
	}
	s.VideoInfoSummary.Set(s.formatEffectiveVideoSummary())
}

func (s *Store) formatEffectiveVideoSummary() string {
	meta := s.Video.Meta()
	base := formatVideoSummary(meta)
	effW, effH, topPx, botPx := s.Video.EffectiveResolution()
	if topPx > 0 || botPx > 0 {
		return fmt.Sprintf("%s · 黑边→%d×%d(+%d/+%d)", base, effW, effH, topPx, botPx)
	}
	return base
}
