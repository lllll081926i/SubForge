// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"
	"image"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/pgs"
)

func watchMasteringOptions(store *app.Store) {
	type options struct {
		profile, mode, engine   int
		brightness, bitrate     float64
		forbid, palette, dither bool
		offset                  string
	}
	mui.Watch(func() options {
		return options{
			store.SUPProfile.Get(), store.SubRangeMode.Get(), store.FilterEngine.Get(),
			store.SUPHDRScale.Get(), store.SUPMaxBitrate.Get(),
			store.SUPForbidZero.Get(), store.SUPPaletteAnim.Get(), store.SUPDither.Get(),
			store.SUPPESOffset.Get(),
		}
	}, func(_, _ options) { store.InvalidateMasteringOptions() })
}

func masteringStudioView(store *app.Store) {
	mui.SplitVerticalPercent(store.Layout.MasteringTopPct,
		func() {
			mui.Split(store.Layout.MasteringRightWidth,
				func() { splitCurtainPreviewCard(store) },
				func() { scenaristConfigCard(store) },
			).Second().Gap(1).Handle(6).Limits(mui.SplitLimits{FirstMin: 360, SecondMin: 340}).Reset(420).Style(s.Width(s.Fill), s.Height(s.Fill))
		},
		func() {
			scenaristVerifierCard(store)
		},
	).Gap(1).Handle(6).Limits(mui.SplitLimits{FirstMin: 260, SecondMin: 200}).Reset(56).Style(s.Width(s.Fill), s.Height(s.Fill))
}

func splitCurtainPreviewCard(store *app.Store) {
	mui.Column().Style(StylePane).Children(func() {
		PaneHeader("字幕对比", func() {
			mui.Text(func() string {
				sub := store.SubRangeMode.Get()
				modeLbl := "SDR BT.709 100%"
				if sub == 1 {
					modeLbl = fmt.Sprintf("HDR10 %.0f%%", store.SUPHDRScale.Get())
				} else if sub == 2 {
					modeLbl = fmt.Sprintf("HLG BT.2020 %.0f%%", store.SUPHDRScale.Get())
				}
				if store.SUPReport.Get() == nil || len(store.SUPDisplaySets) == 0 {
					return modeLbl
				}
				return fmt.Sprintf("%.0f%% · %s", store.SUPSplitCurtain.Get(), modeLbl)
			}).Style(s.FontSize(12), s.Font("monospace"), s.TextColor(ColTextMuted))
		})

		canvas := mui.Box().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Shrink(1),
			s.MinHeight(0),
			s.Background(ColMediaWell),
			s.Overflow(s.Clip),
		)
		var canvasW float32 = 760
		var lastReport *pgs.VerifyReport
		var decoded *mui.Bitmap
		lastIndex := -1
		canvas.Draw(func(p *mui.Painter, r mui.Rect) {
			canvasW = max(float32(1), r.W)
			splitX := r.X + float32(store.SUPSplitCurtain.Peek()/100.0)*r.W

			p.Image(store.VideoBitmap, r, mui.Contain)
			report := store.SUPReport.Peek()
			sets := store.SUPDisplaySets
			if report == nil || len(sets) == 0 {
				p.Image(store.SubBitmap, r, mui.Contain)
				return
			}
			index := pgs.DisplaySetAt(sets, store.CurrentMS.Peek())
			if report != lastReport || index != lastIndex {
				lastReport, lastIndex = report, index
				decoded = nil
				if index >= 0 {
					opt := store.CurrentPGOptions(false)
					pixels, err := pgs.DecodePreview(sets, index, opt)
					if err == nil {
						decoded = mui.NewBitmap(&image.NRGBA{Pix: pixels, Stride: opt.CanvasWidth * 4, Rect: image.Rect(0, 0, opt.CanvasWidth, opt.CanvasHeight)})
					}
				}
			}
			p.Clip(mui.Rect{X: r.X, Y: r.Y, W: splitX - r.X, H: r.H}, 0, func() {
				p.Image(store.SubBitmap, r, mui.Contain)
			})
			p.Clip(mui.Rect{X: splitX, Y: r.Y, W: r.X + r.W - splitX, H: r.H}, 0, func() {
				if decoded != nil {
					p.Image(decoded, r, mui.Contain)
				}
			})

			p.Line(splitX, r.Y, splitX, r.Y+r.H, 1.5, s.Hex("#FFFFFF"))
			p.Fill(mui.Rect{X: splitX - 8, Y: r.Y + r.H/2 - 14, W: 16, H: 28}, ColAccent, 8)
		})

		var curtainDragging bool
		canvas.OnPointer(func(ev mui.PointerEvent) {
			updatePct := func(x float32) {
				pct := float64(x/canvasW) * 100.0
				if pct < 5 {
					pct = 5
				}
				if pct > 95 {
					pct = 95
				}
				store.SUPSplitCurtain.Set(pct)
			}
			switch ev.Kind {
			case mui.PointerPress:
				curtainDragging = true
				updatePct(ev.X)
			case mui.PointerMove:
				if curtainDragging {
					updatePct(ev.X)
				}
			case mui.PointerRelease:
				curtainDragging = false
			}
		})

		type curtainKey struct {
			split   float64
			hdr     float64
			docVer  int
			subMode int
			ms      int64
			report  *pgs.VerifyReport
		}
		mui.Watch(func() curtainKey {
			return curtainKey{store.SUPSplitCurtain.Get(), store.SUPHDRScale.Get(), store.DocVersion.Get(), store.SubRangeMode.Get(), store.CurrentMS.Get(), store.SUPReport.Get()}
		}, func(_, _ curtainKey) { canvas.Repaint() })

		HairlineH()
		mui.Row().Style(
			s.Width(s.Fill),
			s.Height(42),
			s.Shrink(0),
			s.Background(ColSidebar),
			s.PaddingX(16),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
		).Children(func() {
			mui.Dynamic(func() {
				if store.SUPReport.Get() == nil || len(store.SUPDisplaySets) == 0 {
					mui.Text("检查母版后，拖动分隔线对比导出效果").Style(StyleMuted)
					return
				}
				mui.Text("左侧 · 原字幕").Style(StyleMuted)
				mui.Row().Style(s.Width(220), s.Align(s.Center), s.Gap(8)).Children(func() {
					mui.Slider(store.SUPSplitCurtain, 5, 95).Style(s.Grow(1))
				})
				mui.Text("右侧 · 蓝光字幕").Style(StyleMuted)
			})
		})
	})
}

func scenaristConfigCard(store *app.Store) {
	mui.Column().Style(StyleInspectorPane).Children(func() {
		PaneHeader("母版设置", func() {
			mui.Text("蓝光字幕").Style(StyleMuted)
		})

		mui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Background(ColCanvas), s.Overflow(s.Scroll)).Children(func() {
			mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(7), s.Gap(7)).Children(func() {
				mui.Segmented(
					store.SUPProfile,
					"Scenarist",
					"兼容优先",
					"蓝光",
					"4K",
				).Label("输出规格")

				mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
					mui.Text("字幕亮度").Style(StyleMuted)
					mui.Segmented(store.SubRangeMode, "SDR BT.709", "HDR10", "HLG").
						Label("字幕动态范围").
						OnChange(func() {
							switch store.SubRangeMode.Peek() {
							case 1:
								store.ApplySubtitleRange(ass.RangeHDR10, store.SUPHDRScale.Peek())
							case 2:
								store.ApplySubtitleRange(ass.RangeHLG, 78)
							default:
								store.ApplySubtitleRange(ass.RangeSDR, 100)
							}
						})
				})
			})
			HairlineH()

			mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(7), s.Gap(7)).Children(func() {
				sliderRow("HDR 字幕亮度", store.SUPHDRScale, 40, 100, "%.0f%%")
				sliderRow("码率上限", store.SUPMaxBitrate, 4000, 16000, "%.0f kbps")
				mui.Switch(store.SUPForbidZero, "保留调色板首位")
				mui.Switch(store.SUPPaletteAnim, "优化淡入淡出")
				mui.Switch(store.SUPDither, "平滑颜色渐变")

				mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
					mui.Text("PES 起始时间码").Style(StyleMuted)
					mui.TextInput(store.SUPPESOffset).Style(StyleMonoInput, s.Width(116))
				})
			})
			HairlineH()

			mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(7), s.Gap(7)).Children(func() {
				mui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					mui.Button("检查母版").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() {
						store.StartMastering("", false, false)
					})
					mui.Button("优化码率").Style(StyleWarnBtn, s.Grow(1)).OnClick(func() {
						store.StartMastering("", false, true)
					})
				})
				mui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					mui.Button("导出 SUP…").Tooltip("检查并导出蓝光字幕").Style(StyleAccentBtn, s.Grow(1)).OnClick(func() {
						store.BrowseExportSUP(false)
					})
					mui.Button("导出母版…").Tooltip("同时生成 SUP、PES 和 MUI 文件").Style(StyleGhostBtn).OnClick(func() {
						store.BrowseExportSUP(true)
					})
					mui.Button("导出双版").Tooltip("分别保存 HDR 和 SDR 字幕").Style(StyleFlatBtn).OnClick(func() {
						if _, _, err := store.ExportDualHDRSDR("exports"); err != nil {
							store.Notify("双版导出失败: " + err.Error())
						}
					})
				})
			})
		})
	})
}

func scenaristVerifierCard(store *app.Store) {
	mui.Column().Style(StylePane).Children(func() {
		PaneHeader("检查结果", func() {
			mui.Dynamic(func() {
				rep := store.SUPReport.Get()
				if rep == nil {
					Pill("待检查", ColTextMuted)
					return
				}
				if rep.Passed && len(rep.Issues) > 0 {
					Pill(fmt.Sprintf("%d 项建议", len(rep.Issues)), ColWarning)
				} else if rep.Passed {
					Pill("检查通过", ColSuccess)
				} else {
					Pill(fmt.Sprintf("%d 项待处理", len(rep.Issues)), ColDanger)
				}
			})
		})

		mui.Dynamic(func() {
			rep := store.SUPReport.Get()
			if rep == nil {
				return
			}
			codedKB := float64(rep.MaxCodedBufferBytes) / 1024.0
			objKB := float64(rep.MaxObjectBufferBytes) / 1024.0
			bufColor := ColSuccess
			if codedKB > 850 {
				bufColor = ColWarning
			}
			if codedKB > 1024 {
				bufColor = ColDanger
			}
			limitKbps := max(4000.0, store.SUPMaxBitrate.Get())
			rateColor := ColSuccess
			if rep.PeakBitrateKbps > int(limitKbps) {
				rateColor = ColDanger
			}
			mui.Row().Style(s.Width(s.Fill), s.Shrink(0), s.Background(ColCanvas), s.Align(s.Stretch)).Children(func() {
				MetricCellWithMeter("编码缓冲峰值", fmt.Sprintf("%.1f KB", codedKB), bufColor,
					codedKB, 1024, &mui.MeterLevels{Warning: 780, Critical: 960})
				HairlineV()
				MetricCellWithMeter("解码缓冲峰值", fmt.Sprintf("%.1f KB", objKB), ColAccent,
					objKB, 4096, &mui.MeterLevels{Warning: 3200, Critical: 3900, NormalColor: ColAccent})
				HairlineV()
				MetricCellWithMeter("峰值码率", fmt.Sprintf("%d kbps", rep.PeakBitrateKbps), rateColor,
					float64(rep.PeakBitrateKbps), limitKbps, &mui.MeterLevels{Warning: limitKbps * 0.75, Critical: limitKbps * 0.95})
				HairlineV()
				MetricCell("画面更新 / 调色板动画", fmt.Sprintf("%d / %d", rep.DisplaySetCount, rep.PaletteAnimCount), ColPurple)
			})
			HairlineH()
		})

		mui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(0)).Children(func() {
			chart := mui.Box().Style(
				s.Grow(1),
				s.Height(s.Fill),
				s.Background(ColWaveCanvas),
			)
			chart.Draw(func(p *mui.Painter, r mui.Rect) {
				rep := store.SUPReport.Peek()
				if rep == nil || len(rep.BitrateTimeline) == 0 {
					return
				}
				limit := float64(max(1, int(store.SUPMaxBitrate.Peek())))
				maxY := max(limit*1.25, float64(rep.PeakBitrateKbps)*1.1)

				p.Line(r.X+16, r.Y+r.H-14, r.X+r.W-16, r.Y+r.H-14, 1, ColBorderStrong)
				limY := r.Y + r.H - float32(limit/maxY)*(r.H-28) - 14
				p.Line(r.X+16, limY, r.X+r.W-16, limY, 1.2, ColDanger.Alpha(0.65))

				// Peak-bucket downsample when DisplaySet count exceeds 180 bars
				tl := rep.BitrateTimeline
				n := len(tl)
				buckets := min(180, n)
				bw := (r.W - 32) / float32(max(1, buckets))
				for i := 0; i < buckets; i++ {
					s0 := i * n / buckets
					s1 := max(s0+1, (i+1)*n/buckets)
					peak := 0
					for j := s0; j < s1; j++ {
						if tl[j].BitrateKbps > peak {
							peak = tl[j].BitrateKbps
						}
					}
					h := float32(float64(peak)/maxY) * (r.H - 28)
					if h < 3 {
						h = 3
					}
					col := ColAccent
					if float64(peak) > limit {
						col = ColDanger
					} else if float64(peak) > limit*0.75 {
						col = ColWarning
					}
					p.Fill(mui.Rect{
						X: r.X + 16 + float32(i)*bw,
						Y: r.Y + r.H - 14 - h,
						W: max(float32(2), bw-1.5),
						H: h,
					}, col, 2)
				}
			})
			type chartKey struct {
				dsCount int
				peak    int
				issues  int
				maxRate float64
			}
			mui.Watch(func() chartKey {
				rep := store.SUPReport.Get()
				mr := store.SUPMaxBitrate.Get()
				if rep == nil {
					return chartKey{maxRate: mr}
				}
				return chartKey{rep.DisplaySetCount, rep.PeakBitrateKbps, len(rep.Issues), mr}
			}, func(_, _ chartKey) { chart.Repaint() })

			HairlineV()

			mui.Column().Style(
				s.Width(420),
				s.Shrink(0),
				s.Height(s.Fill),
				s.Background(ColCanvas),
				s.Overflow(s.Scroll),
			).Children(func() {
				mui.Dynamic(func() {
					rep := store.SUPReport.Get()
					if rep == nil {
						msg := "点击「检查母版」查看码率和兼容性。"
						if store.ExportBusy.Get() {
							msg = "正在检查母版…"
						}
						mui.Column().Style(s.Padding(18)).Children(func() {
							mui.Text(msg).Style(StyleMuted)
						})
						return
					}
					if len(rep.Issues) == 0 && rep.Passed {
						mui.Column().Style(s.Padding(18), s.Gap(8)).Children(func() {
							mui.Text("码率和缓冲区用量均符合当前规格。").Style(s.FontSize(12), s.TextColor(ColSuccess))
							mui.Text(store.SUPInspectSummary).Style(StyleMuted)
						})
						return
					}
					for _, iss := range rep.Issues {
						issue := iss
						badgeCol := ColWarning
						if issue.Severity == pgs.DiagError {
							badgeCol = ColDanger
						}
						mui.Row().Style(
							s.Width(s.Fill),
							s.PaddingX(16),
							s.PaddingY(12),
							s.Align(s.Center),
							s.Justify(s.SpaceBetween),
							s.Gap(8),
						).Children(func() {
							mui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
								mui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
									Pill(issue.Code, badgeCol)
									mui.Text(issue.Message).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ColText))
								})
								if issue.Suggestion != "" {
									mui.Text(issue.Suggestion).Style(StyleMuted)
								}
							})
							if len(issue.EventIDs) > 0 {
								targetID := issue.EventIDs[0]
								mui.Button("查看字幕").Style(StyleGhostBtn).OnClick(func() {
									store.SelectEvent(targetID)
									store.ActiveTab.Set(0)
								})
							}
						})
						HairlineH()
					}
				})
			})
		})
	})
}
