// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/fx"
)

func typesetStudioView(store *app.Store) {
	mui.Dynamic(func() {
		swapLR := store.Layout.TypesetSwapLR.Get()
		hideFX := store.Layout.HideFXPanel.Get()
		if hideFX {
			typesetCanvasAndCode(store)
			return
		}
		if swapLR {
			mui.Split(store.Layout.TypesetRightWidth,
				func() { nativeFXInspector(store) },
				func() { typesetCanvasAndCode(store) },
			).Gap(1).Handle(6).Limits(mui.SplitLimits{FirstMin: 280, SecondMin: 420}).Reset(360).Style(s.Width(s.Fill), s.Height(s.Fill))
		} else {
			mui.Split(store.Layout.TypesetRightWidth,
				func() { typesetCanvasAndCode(store) },
				func() { nativeFXInspector(store) },
			).Second().Gap(1).Handle(6).Limits(mui.SplitLimits{FirstMin: 420, SecondMin: 280}).Reset(360).Style(s.Width(s.Fill), s.Height(s.Fill))
		}
	})
}

func typesetCanvasAndCode(store *app.Store) {
	mui.SplitVertical(store.Layout.TypesetCodeHeight,
		func() {
			mui.Column().Style(StylePane).Children(func() {
				PaneHeader("排版画布", func() {
					mui.Segmented(store.TSTool, "\\pos", "透视", "矩形遮罩", "矢量遮罩", "吸管", "旋转", "缩放").Label("排版工具")
				})

				canvas := mui.Box().Style(
					s.Width(s.Fill),
					s.Grow(1),
					s.Shrink(1),
					s.MinHeight(0),
					s.Background(ColMediaWell),
					s.Overflow(s.Clip),
				)
				var boxW, boxH float32 = 800, 450
				dragRev := mui.NewSignal(0)

				canvas.Draw(func(p *mui.Painter, r mui.Rect) {
					boxW, boxH = max(float32(1), r.W), max(float32(1), r.H)
					p.Image(store.VideoBitmap, r, mui.Contain)
					p.Image(store.SubBitmap, r, mui.Contain)

					toScreen := func(nx, ny float64) (float32, float32) {
						return r.X + float32(nx/1920.0)*r.W, r.Y + float32(ny/1080.0)*r.H
					}

					// AE-style subtle Action Safe (93%) & Title Safe (90%) reference guides
					p.StrokeDashed(mui.Rect{X: r.X + r.W*0.035, Y: r.Y + r.H*0.035, W: r.W * 0.93, H: r.H * 0.93}, s.Hex("#FFFFFF").Alpha(0.14), 4, 1)
					p.StrokeDashed(mui.Rect{X: r.X + r.W*0.05, Y: r.Y + r.H*0.05, W: r.W * 0.90, H: r.H * 0.90}, s.Hex("#FFFFFF").Alpha(0.20), 2, 1)

					switch store.TSTool.Peek() {
					case 0:
						posX, posY := store.TSPosX.Peek(), store.TSPosY.Peek()
						px, py := toScreen(posX, posY)
						// Magnetic center snap guide lines (light up cobalt when aligned to X=960 or Y=540)
						if math.Abs(posX-960.0) <= 2.0 {
							cx, _ := toScreen(960, 0)
							p.Line(cx, r.Y, cx, r.Y+r.H, 1.2, ColAccent.Alpha(0.85))
						}
						if math.Abs(posY-540.0) <= 2.0 {
							_, cy := toScreen(0, 540)
							p.Line(r.X, cy, r.X+r.W, cy, 1.2, ColAccent.Alpha(0.85))
						}
						p.Line(px-14, py, px+14, py, 1.5, s.Hex("#38BDF8"))
						p.Line(px, py-14, px, py+14, 1.5, s.Hex("#38BDF8"))
						p.Fill(mui.Rect{X: px - 5, Y: py - 5, W: 10, H: 10}, s.Hex("#38BDF8"), 5)
						p.Border(mui.Rect{X: px - 6, Y: py - 6, W: 12, H: 12}, s.Hex("#FFFFFF"), 1.5, 6)

					case 1:
						quad := make([][2]float32, 5)
						for i := 0; i < 4; i++ {
							sx, sy := toScreen(store.QuadCorners[i][0], store.QuadCorners[i][1])
							quad[i] = [2]float32{sx, sy}
						}
						quad[4] = quad[0]
						p.StrokePolyline(quad, 2, s.Hex("#A78BFA"))
						for i := 0; i < 4; i++ {
							pt := quad[i]
							col := s.Hex("#A78BFA")
							rad := float32(6)
							if store.ActiveHandle == i {
								col = s.Hex("#38BDF8")
								rad = 8
							}
							p.Fill(mui.Rect{X: pt[0] - rad, Y: pt[1] - rad, W: rad * 2, H: rad * 2}, col, rad)
							p.Border(mui.Rect{X: pt[0] - rad - 1, Y: pt[1] - rad - 1, W: (rad + 1) * 2, H: (rad + 1) * 2}, s.Hex("#FFFFFF"), 1.5, rad+1)
						}

					case 2:
						x1, y1 := toScreen(store.ClipRect[0], store.ClipRect[1])
						x2, y2 := toScreen(store.ClipRect[2], store.ClipRect[3])
						lx, rx := min(x1, x2), max(x1, x2)
						ty, by := min(y1, y2), max(y1, y2)
						rect := mui.Rect{X: lx, Y: ty, W: max(float32(2), rx-lx), H: max(float32(2), by-ty)}
						p.Fill(rect, s.Hex("#4ADE80").Alpha(0.12), 0)
						p.Border(rect, s.Hex("#4ADE80"), 2, 2)
						corners := [4][2]float32{{x1, y1}, {x2, y1}, {x2, y2}, {x1, y2}}
						for i, pt := range corners {
							col := s.Hex("#4ADE80")
							rad := float32(6)
							if store.ActiveHandle == i {
								col = s.Hex("#FBBF24")
								rad = 8
							}
							p.Fill(mui.Rect{X: pt[0] - rad, Y: pt[1] - rad, W: rad * 2, H: rad * 2}, col, 3)
							p.Border(mui.Rect{X: pt[0] - rad - 1, Y: pt[1] - rad - 1, W: (rad + 1) * 2, H: (rad + 1) * 2}, s.Hex("#FFFFFF"), 1.2, 3)
						}

					case 3:
						pts := store.VectorClipPoints
						if len(pts) > 0 {
							poly := make([][2]float32, 0, len(pts)+1)
							for _, pt := range pts {
								sx, sy := toScreen(pt[0], pt[1])
								poly = append(poly, [2]float32{sx, sy})
							}
							if len(poly) >= 3 {
								poly = append(poly, poly[0])
							}
							if len(poly) >= 2 {
								p.StrokePolyline(poly, 2, s.Hex("#FBBF24"))
							}
							for _, pt := range poly[:len(pts)] {
								p.Fill(mui.Rect{X: pt[0] - 5, Y: pt[1] - 5, W: 10, H: 10}, s.Hex("#FBBF24"), 5)
								p.Border(mui.Rect{X: pt[0] - 6, Y: pt[1] - 6, W: 12, H: 12}, s.Hex("#FFFFFF"), 1.2, 6)
							}
						}

					case 4:
						px, py := toScreen(store.TSPosX.Peek(), store.TSPosY.Peek())
						p.Border(mui.Rect{X: px - 12, Y: py - 12, W: 24, H: 24}, s.Hex("#38BDF8"), 2, 12)
						p.Fill(mui.Rect{X: px - 3, Y: py - 3, W: 6, H: 6}, s.Hex(store.EyedropperHex.Peek()), 3)
					}
					drawPreviewBadgeOnCanvas(p, r, store)
				})

				canvas.OnPointer(func(ev mui.PointerEvent) {
					clamp := func(v, lo, hi float64) float64 {
						if v < lo {
							return lo
						}
						if v > hi {
							return hi
						}
						return v
					}
					nx := clamp(float64(ev.X/boxW)*1920.0, 0, 1920)
					ny := clamp(float64(ev.Y/boxH)*1080.0, 0, 1080)
					tool := store.TSTool.Peek()

					switch tool {
					case 0:
						if ev.Kind == mui.PointerPress || (ev.Kind == mui.PointerMove && ev.Button >= 0) {
							// Magnetic center snapping (±16px to horizontal/vertical centerlines)
							if math.Abs(nx-960.0) <= 16.0 {
								nx = 960.0
							}
							if math.Abs(ny-540.0) <= 16.0 {
								ny = 540.0
							}
							store.TSPosX.Set(nx)
							store.TSPosY.Set(ny)
						}
						if ev.Kind == mui.PointerPress || ev.Kind == mui.PointerRelease {
							store.ApplyNativeFX("hydra")
						}

					case 1:
						if ev.Kind == mui.PointerPress {
							bestIdx, bestDist := -1, 1e9
							for i := 0; i < 4; i++ {
								sx := float32(store.QuadCorners[i][0]/1920.0) * boxW
								sy := float32(store.QuadCorners[i][1]/1080.0) * boxH
								d := math.Hypot(float64(ev.X-sx), float64(ev.Y-sy))
								if d < bestDist {
									bestDist = d
									bestIdx = i
								}
							}
							if bestDist <= 28 {
								store.ActiveHandle = bestIdx
								store.QuadCorners[bestIdx] = [2]float64{nx, ny}
							} else {
								cx := (store.QuadCorners[0][0] + store.QuadCorners[1][0] + store.QuadCorners[2][0] + store.QuadCorners[3][0]) / 4
								cy := (store.QuadCorners[0][1] + store.QuadCorners[1][1] + store.QuadCorners[2][1] + store.QuadCorners[3][1]) / 4
								dx, dy := nx-cx, ny-cy
								for i := 0; i < 4; i++ {
									store.QuadCorners[i][0] = clamp(store.QuadCorners[i][0]+dx, 0, 1920)
									store.QuadCorners[i][1] = clamp(store.QuadCorners[i][1]+dy, 0, 1080)
								}
								store.ActiveHandle = 4
							}
							dragRev.Update(func(v int) int { return v + 1 })
						} else if ev.Kind == mui.PointerMove && store.ActiveHandle >= 0 {
							if store.ActiveHandle < 4 {
								store.QuadCorners[store.ActiveHandle] = [2]float64{nx, ny}
							}
							dragRev.Update(func(v int) int { return v + 1 })
						} else if ev.Kind == mui.PointerRelease && store.ActiveHandle >= 0 {
							store.ActiveHandle = -1
							store.CommitQuadPerspective()
							dragRev.Update(func(v int) int { return v + 1 })
						}

					case 2:
						if ev.Kind == mui.PointerPress {
							corners := [4][2]float64{
								{store.ClipRect[0], store.ClipRect[1]},
								{store.ClipRect[2], store.ClipRect[1]},
								{store.ClipRect[2], store.ClipRect[3]},
								{store.ClipRect[0], store.ClipRect[3]},
							}
							bestIdx, bestDist := 0, 1e9
							for i, c := range corners {
								sx := float32(c[0]/1920.0) * boxW
								sy := float32(c[1]/1080.0) * boxH
								d := math.Hypot(float64(ev.X-sx), float64(ev.Y-sy))
								if d < bestDist {
									bestDist = d
									bestIdx = i
								}
							}
							store.ActiveHandle = bestIdx
							updateClipCorner(&store.ClipRect, bestIdx, nx, ny)
							dragRev.Update(func(v int) int { return v + 1 })
						} else if ev.Kind == mui.PointerMove && store.ActiveHandle >= 0 {
							updateClipCorner(&store.ClipRect, store.ActiveHandle, nx, ny)
							dragRev.Update(func(v int) int { return v + 1 })
						} else if ev.Kind == mui.PointerRelease && store.ActiveHandle >= 0 {
							store.ActiveHandle = -1
							store.CommitClipRect()
							dragRev.Update(func(v int) int { return v + 1 })
						}

					case 3:
						if ev.Kind == mui.PointerPress {
							store.AddVectorClipPoint(nx, ny)
							dragRev.Update(func(v int) int { return v + 1 })
						}

					case 4:
						if ev.Kind == mui.PointerMove {
							store.TSPosX.Set(nx)
							store.TSPosY.Set(ny)
							store.PickVideoPixelColor(nx, ny, false)
						} else if ev.Kind == mui.PointerPress {
							store.TSPosX.Set(nx)
							store.TSPosY.Set(ny)
							store.PickVideoPixelColor(nx, ny, true)
							dragRev.Update(func(v int) int { return v + 1 })
						}

					case 5:
						ox, oy := store.TSOrgX.Peek(), store.TSOrgY.Peek()
						if ev.Kind == mui.PointerPress && (ev.Mods&mui.Shift != 0) {
							store.TSOrgX.Set(nx)
							store.TSOrgY.Set(ny)
							dragRev.Update(func(v int) int { return v + 1 })
						} else if ev.Kind == mui.PointerPress || (ev.Kind == mui.PointerMove && ev.Button >= 0) {
							ang := -math.Atan2(ny-oy, nx-ox) * 180.0 / math.Pi
							store.FXRotateZ.Set(math.Round(ang*10) / 10)
							dragRev.Update(func(v int) int { return v + 1 })
						} else if ev.Kind == mui.PointerRelease {
							store.CommitVisualRotateZ(store.FXRotateZ.Peek(), store.TSOrgX.Peek(), store.TSOrgY.Peek())
						}

					case 6:
						cx, cy := store.TSPosX.Peek(), store.TSPosY.Peek()
						if ev.Kind == mui.PointerPress || (ev.Kind == mui.PointerMove && ev.Button >= 0) {
							sx := max(20.0, math.Abs(nx-cx)/2.0)
							sy := max(20.0, math.Abs(ny-cy)/1.2)
							store.TSScaleX.Set(math.Round(sx))
							store.TSScaleY.Set(math.Round(sy))
							dragRev.Update(func(v int) int { return v + 1 })
						} else if ev.Kind == mui.PointerRelease {
							store.CommitVisualScale(store.TSScaleX.Peek(), store.TSScaleY.Peek())
						}
					}
				})

				mui.Watch(func() string {
					return fmt.Sprintf("%.0f:%.0f:%d:%d:%d:%s:%.1f:%s:%d",
						store.TSPosX.Get(), store.TSPosY.Get(), store.TSTool.Get(), store.DocVersion.Get(),
						dragRev.Get(), store.EyedropperHex.Get(), store.FXRotateZ.Get(),
						store.PreviewPresetKey.Get(), store.SubRangeMode.Get())
				}, func(_, _ string) { canvas.Repaint() })

				HairlineH()
				mui.DynamicOn(store.TSTool.Get, func(tool int) {
					mui.Row().Style(
						s.Width(s.Fill),
						s.Height(42),
						s.Shrink(0),
						s.Background(ColSidebar),
						s.PaddingX(16),
						s.Align(s.Center),
						s.Justify(s.SpaceBetween),
						s.Gap(8),
					).Children(func() {
						switch tool {
						case 0:
							mui.Text(func() string {
								return fmt.Sprintf("位置 \\pos(%.0f, %.0f)", store.TSPosX.Get(), store.TSPosY.Get())
							}).Style(StyleMono)
							mui.Button("居中 (960,540)").Style(StyleGhostBtn).OnClick(func() {
								store.TSPosX.Set(960)
								store.TSPosY.Set(540)
								store.ApplyNativeFX("hydra")
							})
						case 1:
							mui.Text("拖拽四个紫色顶点贴合透视面，自动求解 \\frx / \\fry / \\frz").Style(StyleMuted)
							mui.Button("应用透视").Style(StyleAccentBtn).OnClick(func() { store.CommitQuadPerspective() })
						case 2:
							mui.Text("拖拽绿色选框角点调整矩形遮罩 \\clip").Style(StyleMuted)
							mui.Button("应用遮罩").Style(StyleAccentBtn).OnClick(func() { store.CommitClipRect() })
						case 3:
							mui.Text("点击画面依次添加多边形顶点，生成矢量 \\clip").Style(StyleMuted)
							mui.Row().Style(s.Gap(6)).Children(func() {
								mui.Button("清空").Style(StyleGhostBtn).OnClick(func() {
									store.ClearVectorClip()
									dragRev.Update(func(v int) int { return v + 1 })
								})
								mui.Button("写入矢量遮罩").Style(StyleAccentBtn).OnClick(func() { store.CommitVectorClip() })
							})
						case 4:
							mui.Text(func() string {
								return fmt.Sprintf("取色 \\1c · %s (%s)", store.EyedropperHex.Get(), store.EyedropperASS.Get())
							}).Style(StyleMono)
							mui.Button("导出透明 PNG").Style(StyleGhostBtn).OnClick(func() { _, _ = store.ExportTransparentSubPNG("exports") })
						case 5:
							mui.Text(func() string {
								return fmt.Sprintf("旋转 \\frz%.1f° · 原点 \\org(%.0f, %.0f)", store.FXRotateZ.Get(), store.TSOrgX.Get(), store.TSOrgY.Get())
							}).Style(StyleMono)
							mui.Button("写入旋转").Style(StyleAccentBtn).OnClick(func() {
								store.CommitVisualRotateZ(store.FXRotateZ.Peek(), store.TSOrgX.Peek(), store.TSOrgY.Peek())
							})
						case 6:
							mui.Text(func() string {
								return fmt.Sprintf("缩放 \\fscx%.0f \\fscy%.0f", store.TSScaleX.Get(), store.TSScaleY.Get())
							}).Style(StyleMono)
							mui.Button("写入缩放").Style(StyleAccentBtn).OnClick(func() {
								store.CommitVisualScale(store.TSScaleX.Peek(), store.TSScaleY.Peek())
							})
						}
					})
				})
			})
		},
		func() {
			mui.Column().Style(StylePane).Children(func() {
				PaneHeader("ASS 标签代码", func() {
					mui.Button("应用代码").Style(StyleAccentBtn).OnClick(func() {
						store.UpdateActiveText(store.EditText.Peek())
						store.Notify("✓ 已更新排版标签代码")
					})
				})
				mui.TextArea(store.EditText).Style(
					s.Width(s.Fill),
					s.Grow(1),
					s.Background(ColCanvas),
					s.BorderWidth(0),
					s.Radius(0),
					s.PaddingX(16),
					s.PaddingY(12),
					s.Font("monospace"),
					s.FontSize(13),
					s.TextColor(ColText),
				)
			})
		},
	).Second().Gap(1).Handle(6).Limits(mui.SplitLimits{FirstMin: 260, SecondMin: 96}).Reset(132).Style(s.Width(s.Fill), s.Height(s.Fill))
}

func updateClipCorner(r *[4]float64, corner int, x, y float64) {
	switch corner {
	case 0:
		r[0], r[1] = x, y
	case 1:
		r[2], r[1] = x, y
	case 2:
		r[2], r[3] = x, y
	case 3:
		r[0], r[3] = x, y
	}
}

func nativeFXInspector(store *app.Store) {
	mui.Column().Style(StyleInspectorPane).Children(func() {
		PaneHeader("模板预览与 FX 工坊", nil)

		mui.Row().Style(s.Width(s.Fill), s.PaddingX(14), s.PaddingY(10), s.Background(ColCanvas)).Children(func() {
			mui.Segmented(store.FXPanelTab, "参数", "动效", "模板", "体检").Label("FX 分组")
		})
		HairlineH()

		mui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Background(ColCanvas), s.Overflow(s.Scroll)).Children(func() {
			mui.DynamicOn(store.FXPanelTab.Get, func(tab int) {
				switch tab {
				case 0:
					mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
						sliderRow("字号 \\fs", store.FXFontSize, 20, 140, "%.0f px")
						sliderRow("描边 \\bord", store.FXBorder, 0, 12, "%.1f")
						sliderRow("高斯模糊 \\blur", store.FXBlur, 0, 15, "%.1f")
						sliderRow("Z 轴旋转 \\frz", store.FXRotateZ, -180, 180, "%.0f°")
						sliderRow("淡入 \\fad", store.FXFadeIn, 0, 1500, "%.0f ms")
						sliderRow("淡出 \\fad", store.FXFadeOut, 0, 1500, "%.0f ms")
						mui.Checkbox(store.FXGlowOn, "启用双层外发光 (Blur & Glow)")
					})
					HairlineH()
					mui.Row().Style(s.Width(s.Fill), s.Padding(14), s.Gap(8)).Children(func() {
						mui.Button("写入参数 (HYDRA)").Style(StyleAccentBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("hydra") })
						mui.Button("仅淡入淡出").Style(StyleGhostBtn).OnClick(func() { store.ApplyNativeFX("fade") })
					})
					HairlineH()
					mui.Column().Style(s.Width(s.Fill), s.Padding(14), s.Gap(8)).Children(func() {
						mui.Text("一键进阶 FX").Style(StyleSectionLabel)
						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("Blur & Glow").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("glow") })
							mui.Button("逐字渐变").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("colorize") })
						})
						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("打字机").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("typewriter") })
							mui.Button("RGB故障").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("rgb_glitch") })
							mui.Button("卡拉OK星光").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("karaoke_sparkle") })
						})
						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("双语拆轨").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("split_bilingual") })
							mui.Button("FBF烘焙").Style(StyleWarnBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("fbf") })
						})
					})

				case 1:
					// Dedicated AE-Grade Motion Easing Curve & Keyframe Studio
					mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
						mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
							mui.Text("AE 缓动曲线与关键帧动效").Style(StyleSectionLabel)
							Pill("GPU 实时采样", ColAccent)
						})
						mui.Segmented(store.MotionCurveIdx, "疾出缓停", "弹性回弹", "缓入缓出", "线性").Label("缓动曲线")

						curveBox := mui.Box().Style(
							s.Width(s.Fill),
							s.Height(116),
							s.Background(ColWaveCanvas),
							s.BorderColor(ColBorder),
							s.BorderWidth(1),
							s.Radius(8),
							s.Overflow(s.Clip),
						)
						curveBox.Draw(func(p *mui.Painter, r mui.Rect) {
							padX, padY := float32(16), float32(16)
							gw, gh := max(float32(10), r.W-padX*2), max(float32(10), r.H-padY*2)
							// Subtle 4x4 AE graph grid
							for i := 0; i <= 4; i++ {
								gx := r.X + padX + gw*float32(i)/4
								p.Line(gx, r.Y+padY, gx, r.Y+padY+gh, 1, ColBorder.Alpha(0.75))
							}
							for j := 0; j <= 4; j++ {
								gy := r.Y + padY + gh*float32(j)/4
								p.Line(r.X+padX, gy, r.X+padX+gw, gy, 1, ColBorder.Alpha(0.75))
							}
							// Baseline y=0 and target y=1 reference hairlines
							yZero := r.Y + padY + gh*(1.0-float32(0.12/1.32))
							yOne := r.Y + padY + gh*(1.0-float32(1.12/1.32))
							p.Line(r.X+padX, yZero, r.X+padX+gw, yZero, 1, ColBorderStrong.Alpha(0.75))
							p.Line(r.X+padX, yOne, r.X+padX+gw, yOne, 1, ColSuccess.Alpha(0.45))

							samples := fx.SampleEasingCurve(store.ActiveMotionCurve(), 48)
							pts := make([][2]float32, len(samples))
							for i, yv := range samples {
								normY := (yv + 0.12) / 1.32
								px := r.X + padX + gw*float32(i)/float32(len(samples)-1)
								py := r.Y + padY + gh*(1.0-float32(normY))
								pts[i] = [2]float32{px, py}
							}
							p.StrokePolyline(pts, 2.4, ColAccent)
							// Start and end keyframe dots
							p0, p1 := pts[0], pts[len(pts)-1]
							p.Fill(mui.Rect{X: p0[0] - 4, Y: p0[1] - 4, W: 8, H: 8}, ColAccent, 4)
							p.Fill(mui.Rect{X: p1[0] - 4, Y: p1[1] - 4, W: 8, H: 8}, ColSuccess, 4)
						})
						mui.Watch(store.MotionCurveIdx.Get, func(_, _ int) { curveBox.Repaint() })

						mui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween)).Children(func() {
							mui.Text("0% 起点 (入场)").Style(s.FontSize(10), s.TextColor(ColAccent))
							mui.Text("支持 \\t 分段过冲 / 回弹烘焙").Style(s.FontSize(10), s.TextColor(ColTextMuted))
							mui.Text("100% 终点").Style(s.FontSize(10), s.TextColor(ColSuccess))
						})

						sliderRow("动效时长", store.MotionDurMS, 120, 1000, "%.0f ms")
					})
					HairlineH()
					mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
						mui.Text("一键写入 AE 级动效预设 (支持 Ctrl+Z 撤销)").Style(StyleSectionLabel)
						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("弹性弹出").Tooltip("两段式过冲回弹缩放入场 (108% -> 100%)").Style(StyleAccentBtn, s.Grow(1)).OnClick(func() { store.ApplyAEMotionPreset(fx.MotionElasticPop) })
							mui.Button("电影推入").Tooltip("从下方柔滑移入并同步淡入").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyAEMotionPreset(fx.MotionCinemaSlide) })
						})
						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("焦外聚焦").Tooltip("高斯模糊 \\blur 由虚化到清晰锐利").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyAEMotionPreset(fx.MotionFocusPull) })
							mui.Button("缓停缩放").Tooltip("电影片头轻柔缓停缩放").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyAEMotionPreset(fx.MotionSmoothZoom) })
						})
						mui.Button("片名扩字距 (Tracking In)").Tooltip("电影主标题级字间距 \\fsp 缓动展开").Style(StyleGhostBtn, s.Width(s.Fill)).OnClick(func() { store.ApplyAEMotionPreset(fx.MotionLetterTrack) })
					})

				case 2:
					// Built-in Live Non-Destructive Template Gallery (SDR/HDR + Mod + Bilingual + 花字/特效/译注/歌词/卡拉OK)
					templateGalleryPanel(store)

				case 3:
					mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
						mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
							mui.Text("字幕圈规范与滤镜体检").Style(StyleSectionLabel)
							mui.Dynamic(func() {
								iss := store.FansubIssues.Get()
								if len(iss) == 0 {
									Pill("全部规范通过", ColSuccess)
								} else {
									Pill(fmt.Sprintf("%d 项建议", len(iss)), ColWarning)
								}
							})
						})
						mui.Text(store.ModCSRIStatus).Style(s.FontSize(11), s.TextColor(ColTextMuted))
						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("一键体检修复").Style(StyleAccentBtn, s.Grow(1)).OnClick(func() { store.RunFansubAutoFix() })
							mui.Button("Mod→libass 转译").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.TranspileModForLibass() })
						})
						mui.Dynamic(func() {
							iss := store.FansubIssues.Get()
							limit := min(4, len(iss))
							for i := 0; i < limit; i++ {
								it := iss[i]
								col := ColWarning
								if it.Severity == "error" {
									col = ColDanger
								}
								mui.Column().Style(s.Width(s.Fill), s.PaddingX(10), s.PaddingY(6), s.Background(col.Alpha(0.07)), s.Radius(5), s.Gap(2)).Children(func() {
									mui.Text(it.Title).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(col))
									mui.Text(it.Detail).Style(s.FontSize(10), s.TextColor(ColTextMuted))
								})
							}
						})
					})
					HairlineH()
					mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
						mui.Text("多模态 AI 副驾驶").Style(StyleSectionLabel)
						mui.Button("VLM 看图自动打屏幕字").Style(StyleAccentBtn, s.Width(s.Fill)).OnClick(func() {
							go func() { _, _ = store.RunVLMSignTypeset() }()
						})
						mui.Button("AI 语义润色 & 控语速").Style(StyleGhostBtn, s.Width(s.Fill)).OnClick(func() {
							go func() { _, _ = store.RunLLMPolishSelected() }()
						})
					})
					HairlineH()
					mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
						mui.Text("工程质量校对").Style(StyleSectionLabel)
						mui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							mui.Button("中英双语对齐合并").Style(StyleAccentBtn, s.Grow(1)).OnClick(func() { store.BilingualModalOpen.Set(true) })
							mui.Button("断句/去标点小工具").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.PolishModalOpen.Set(true) })
						})
						mui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							mui.Button("Sushi 声纹对轴").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("sushi") })
							mui.Button("SFNT 缺字诊断").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("fonts") })
						})
						mui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							mui.Button("📦 打包导出字体").Tooltip("收集工程所需 TTF/OTF 字体并生成清单至 exports/fonts_pack").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() {
								_, _ = store.ExportCollectedFonts("exports/fonts_pack", false)
							})
							mui.Button("导出透明 PNG").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { _, _ = store.ExportTransparentSubPNG("exports") })
						})
					})
				}
			})
		})
	})
}

func sliderRow(label string, sig *mui.Signal[float64], lo, hi float64, unitFmt string) {
	mui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		mui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween)).Children(func() {
			mui.Text(label).Style(StyleMuted)
			mui.Text(func() string { return fmt.Sprintf(unitFmt, sig.Get()) }).Style(StyleMono)
		})
		mui.Slider(sig, lo, hi).Style(s.Width(s.Fill))
	})
}
