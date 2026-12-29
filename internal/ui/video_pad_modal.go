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

		DialogHeader("视频黑边", func() {
			mui.Dynamic(func() {
				Pill(store.VideoPadSummary.Get(), ColAccent)
			})
			mui.Button("关闭").Style(StyleFlatBtn).OnClick(func() { store.PadModalOpen.Set(false) })
		})

		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
			mui.Text("在画面上下留出字幕空间。可以单独加宽底部。").Style(StyleMuted)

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
						mui.Textf("%d×%d  →  %d×%d (%.2f:1)", meta.Width, meta.Height, effW, effH, ratio).
							Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ColText))
						mui.Textf("上 +%dpx / 下 +%dpx", max(rTop, top), max(rBot, bot)).Style(StyleMono)
					})
				})
			})

			// Quick Aspect Ratio Presets
			mui.Text("画面比例").Style(StyleSectionLabel)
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
				mui.Button("加宽底部").
					Tooltip("上方 60 像素，下方 220 像素").
					Style(StyleGhostBtn).
					OnClick(func() { store.ApplyCustomVideoLetterbox(60, 220) })
			})
		})
		HairlineH()

		// Manual Top & Bottom Sliders (supports symmetric or asymmetric padding)
		mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			mui.Text("自定义高度").Style(StyleSectionLabel)
			sliderRow("顶部", store.VideoPadTopPx, 0, 400, "%.0f px")
			sliderRow("底部", store.VideoPadBottomPx, 0, 400, "%.0f px")
		})

		DialogFooter(s.SpaceBetween, func() {
			mui.Button("让字幕匹配新画面").
				Tooltip("根据加黑边后的画面调整字幕位置和字号").
				Style(StyleGhostBtn).
				OnClick(func() { store.SyncScriptToLetterboxedVideo() })
			mui.Row().Style(s.Gap(8)).Children(func() {
				mui.Button("恢复原比例").Style(StyleFlatBtn).OnClick(func() {
					store.SetVideoLetterboxPreset(media.LetterboxNone)
				})
				mui.Button("应用黑边").Style(StyleAccentBtn).OnClick(func() {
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
