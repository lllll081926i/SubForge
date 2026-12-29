// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"math"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/media"
)

// videoLetterboxDialog lets users add symmetric (16:9 / 16:10 / 4:3) or asymmetric manual
// top/bottom black bars to narrow CinemaScope videos so subtitles sit cleanly inside the black mattes.
func videoLetterboxDialog(store *app.Store) {
	mui.Dialog(store.PadModalOpen, func(panel mui.Element) {
		panel.Style(StyleDialogSheet, s.Width(580))

		DialogHeader("视频上下加黑边 · 比例补齐 (16:9 / 16:10 / 手动)", func() {
			mui.Dynamic(func() {
				Pill(store.VideoPadSummary.Get(), ColAccent)
			})
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.PadModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
			mui.Text("针对超宽/窄画面片源（如 2.39:1 电影 1920×804），上下补齐黑边让中英双语字幕稳落黑边区而不遮挡画面").Style(StyleMuted)

			// Live source -> effective resolution banner
			mui.Box().Style(
				s.Width(s.Fill),
				s.Background(ColWaveCanvas),
				s.BorderColor(ColBorder),
				s.BorderWidth(1),
				s.Radius(8),
				s.PaddingX(14),
				s.PaddingY(10),
			).Children(func() {
				mui.Dynamic(func() {
					_ = store.VideoPadMode.Get()
					top := int(math.Round(store.VideoPadTopPx.Get()))
					bot := int(math.Round(store.VideoPadBottomPx.Get()))
					meta := store.Video.Meta()
					effW, effH, rTop, rBot := store.Video.EffectiveResolution()
					ratio := float64(effW) / float64(max(1, effH))
					mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						mui.Textf("原始片源 %d×%d  →  补黑边后 %d×%d (%.2f:1)", meta.Width, meta.Height, effW, effH, ratio).
							Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ColText))
						mui.Textf("上 +%dpx / 下 +%dpx", max(rTop, top), max(rBot, bot)).Style(StyleMono)
					})
				})
			})

			// Quick Aspect Ratio Presets
			mui.Text("一键比例预设").Style(StyleSectionLabel)
			mui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
				presets := []struct {
					label string
					mode  media.LetterboxMode
				}{
					{"原始比例", media.LetterboxNone},
					{"补齐 16:9", media.Letterbox16x9},
					{"补齐 16:10", media.Letterbox16x10},
					{"补齐 4:3", media.Letterbox4x3},
				}
				for _, p := range presets {
					pr := p
					mui.Dynamic(func() {
						active := store.VideoPadMode.Get() == string(pr.mode)
						st := StyleGhostBtn
						if active {
							st = StyleAccentBtn
						}
						mui.Button(pr.label).Style(st).OnClick(func() {
							store.SetVideoLetterboxPreset(pr.mode)
						})
					})
				}
				mui.Button("电影底部加宽 (+60/+220)").
					Tooltip("顶部留薄黑边、底部留大黑边专放中英双语字幕").
					Style(StyleGhostBtn).
					OnClick(func() { store.ApplyCustomVideoLetterbox(60, 220) })
			})
		})
		HairlineH()

		// Manual Top & Bottom Sliders (supports symmetric or asymmetric padding)
		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Text("手动精确调节黑边高度（支持上下非对称，底部可单独加宽放双语字幕）").Style(StyleSectionLabel)
			sliderRow("顶部黑边高度 (Top Pad)", store.VideoPadTopPx, 0, 400, "%.0f px")
			sliderRow("底部黑边高度 (Bottom Pad)", store.VideoPadBottomPx, 0, 400, "%.0f px")
		})

		DialogFooter(s.SpaceBetween, func() {
			mui.Button("🔄 同步黑边画布至脚本 PlayRes").
				Tooltip("将 ASS PlayRes / LayoutRes 重采样为加黑边后的有效分辨率，使字幕落入底部黑边").
				Style(StyleGhostBtn).
				OnClick(func() { store.SyncScriptToLetterboxedVideo() })
			mui.Row().Style(s.Gap(8)).Children(func() {
				mui.Button("复位原画").Style(StyleFlatBtn).OnClick(func() {
					store.SetVideoLetterboxPreset(media.LetterboxNone)
				})
				mui.Button("应用手动黑边").Style(StyleAccentBtn).OnClick(func() {
					store.ApplyCustomVideoLetterbox(
						int(math.Round(store.VideoPadTopPx.Peek())),
						int(math.Round(store.VideoPadBottomPx.Peek())),
					)
					store.PadModalOpen.Set(false)
				})
			})
		})
	})
}
