// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/pgs"
)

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
		PaneHeader("PGS 对比卷帘", func() {
			mui.Text(func() string {
				sub := store.SubRangeMode.Get()
				modeLbl := "SDR BT.709 100%"
				if sub == 1 {
					modeLbl = fmt.Sprintf("HDR10 BT.2020 %.0f%%", store.SUPHDRScale.Get())
				} else if sub == 2 {
					modeLbl = fmt.Sprintf("HLG BT.2020 %.0f%%", store.SUPHDRScale.Get())
				}
				return fmt.Sprintf("卷帘 %.0f%% · %s", store.SUPSplitCurtain.Get(), modeLbl)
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
		canvas.Draw(func(p *mui.Painter, r mui.Rect) {
			canvasW = max(float32(1), r.W)
			splitX := r.X + float32(store.SUPSplitCurtain.Peek()/100.0)*r.W

			p.Clip(mui.Rect{X: r.X, Y: r.Y, W: splitX - r.X, H: r.H}, 0, func() {
				p.Image(store.VideoBitmap, r, mui.Contain)
				p.Image(store.SubBitmap, r, mui.Contain)
			})

			p.Clip(mui.Rect{X: splitX, Y: r.Y, W: r.X + r.W - splitX, H: r.H}, 0, func() {
				p.Image(store.VideoBitmap, r, mui.Contain)
				p.Image(store.SubBitmap, r, mui.Contain)

				if store.SubRangeMode.Peek() != 0 {
					dimAlpha := float32(1.0-store.SUPHDRScale.Peek()/100.0) * 0.55
					if dimAlpha > 0 {
						p.Fill(r, s.Hex("#000000").Alpha(dimAlpha), 0)
					}
				}

				w0 := mui.Rect{X: r.X + r.W*0.14, Y: r.Y + r.H*0.75, W: r.W * 0.72, H: r.H * 0.17}
				w1 := mui.Rect{X: r.X + r.W*0.56, Y: r.Y + r.H*0.08, W: r.W * 0.36, H: r.H * 0.15}
				p.Border(w0, s.Hex("#4ADE80"), 1.8, 2)
				p.Border(w1, s.Hex("#38BDF8"), 1.8, 2)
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
		}
		mui.Watch(func() curtainKey {
			return curtainKey{store.SUPSplitCurtain.Get(), store.SUPHDRScale.Get(), store.DocVersion.Get(), store.SubRangeMode.Get()}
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
			mui.Text("左 · ASS / Mod 矢量原片").Style(StyleMuted)
			mui.Row().Style(s.Width(220), s.Align(s.Center), s.Gap(8)).Children(func() {
				mui.Slider(store.SUPSplitCurtain, 5, 95).Style(s.Grow(1))
			})
			mui.Text(func() string {
				if store.SubRangeMode.Get() == 0 {
					return "右 · 256色 PGS (SDR 提亮 100%)"
				}
				return "右 · 256色 PGS (HDR 压暗护眼)"
			}).Style(StyleMuted)
		})
	})
}

func scenaristConfigCard(store *app.Store) {
	mui.Column().Style(StyleInspectorPane).Children(func() {
		PaneHeader("大金过水与 SDR/HDR 母版", func() {
			Pill("Scenarist BD/UHD", ColSuccess)
		})

		mui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Background(ColCanvas), s.Overflow(s.Scroll)).Children(func() {
			mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(10), s.Gap(8)).Children(func() {
				mui.Segmented(
					store.SUPProfile,
					"大金直封",
					"防过水",
					"蓝光 SUP",
					"4K",
				).Label("大金合规档位")

				mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
					mui.Text("目标动态范围").Style(StyleMuted)
					mui.Segmented(store.SubRangeMode, "SDR BT.709", "HDR10 压暗", "HLG").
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

			mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(12), s.Gap(8)).Children(func() {
				sliderRow("HDR 亮度压暗系数 (203nit≈72%)", store.SUPHDRScale, 40, 100, "%.0f%%")
				sliderRow("PGS 码率上限 (Rx 漏桶)", store.SUPMaxBitrate, 4000, 16000, "%.0f kbps")
				mui.Switch(store.SUPForbidZero, "禁用调色板 0x00 (防编码失败)")
				mui.Switch(store.SUPPaletteAnim, "淡入淡出自动转为调色板动画")
				mui.Switch(store.SUPDither, "OkLab 感知量化 + 有界抖动")

				mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
					mui.Text("PES 首帧时间码偏移").Style(StyleMuted)
					mui.TextInput(store.SUPPESOffset).Style(StyleMonoInput, s.Width(116))
				})
			})
			HairlineH()

			mui.Column().Style(s.Width(s.Fill), s.PaddingX(16), s.PaddingY(12), s.Gap(8)).Children(func() {
				mui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					mui.Button("重新校验").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() {
						store.RunScenaristCheck(false)
					})
					mui.Button("智能过水降级").Style(StyleWarnBtn, s.Grow(1)).OnClick(func() {
						store.RunScenaristCheck(true)
					})
				})
				mui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					mui.Button("导出 .sup 字幕…").Tooltip("弹出保存对话框直接导出 Blu-ray .sup 图形字幕（内置 TrueType + VSFilterMod 渲染 + 大金过水）").Style(StyleAccentBtn, s.Grow(1)).OnClick(func() {
						store.BrowseExportSUP(false)
					})
					mui.Button("大金母版").Tooltip("导出完整 Scenarist BD/UHD 母版 (.pes + .mui + .sup) 至 exports/").Style(StyleGhostBtn).OnClick(func() {
						if err := store.ExportScenaristBundle("exports"); err != nil {
							store.Notify("导出失败: " + err.Error())
						}
					})
					mui.Button("HDR+SDR双版").Tooltip("同时导出 _SDR_BT709.ass 与 _HDR_BT2020.ass").Style(StyleFlatBtn).OnClick(func() {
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
		PaneHeader("大金解码器校验", func() {
			mui.Text("1 MiB 编码缓冲 · 4 MiB 对象缓冲 · 90 kHz").Style(StyleMuted)
			mui.Dynamic(func() {
				rep := store.SUPReport.Get()
				if rep == nil {
					Pill("未校验", ColTextMuted)
					return
				}
				if rep.Passed {
					Pill("SCENARIST PASS", ColSuccess)
				} else {
					Pill(fmt.Sprintf("%d 项风险", len(rep.Issues)), ColDanger)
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
				MetricCellWithMeter("编码缓冲峰值 (≤1024 KB)", fmt.Sprintf("%.1f KB", codedKB), bufColor,
					codedKB, 1024, &mui.MeterLevels{Warning: 780, Critical: 960})
				HairlineV()
				MetricCellWithMeter("解码对象缓冲 (≤4096 KB)", fmt.Sprintf("%.1f KB", objKB), ColAccent,
					objKB, 4096, &mui.MeterLevels{Warning: 3200, Critical: 3900, NormalColor: ColAccent})
				HairlineV()
				MetricCellWithMeter("瞬时峰值码率", fmt.Sprintf("%d kbps", rep.PeakBitrateKbps), rateColor,
					float64(rep.PeakBitrateKbps), limitKbps, &mui.MeterLevels{Warning: limitKbps * 0.75, Critical: limitKbps * 0.95})
				HairlineV()
				MetricCell("DisplaySet / 调色板动画", fmt.Sprintf("%d / %d", rep.DisplaySetCount, rep.PaletteAnimCount), ColPurple)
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
					if rep == nil || len(rep.Issues) == 0 {
						mui.Column().Style(s.Padding(18), s.Gap(8)).Children(func() {
							mui.Text("✓ 所有 DisplaySet 均满足 Scenarist BD/UHD 解码器模型约束。").Style(s.FontSize(12), s.TextColor(ColSuccess))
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
								mui.Button("定位行").Style(StyleGhostBtn).OnClick(func() {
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
