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
				canvas := mui.Box().Style(
					s.Width(s.Fill),
					s.Grow(1),
					s.Shrink(1),
					s.MinHeight(0),
					s.Background(ColMediaWell),
					s.Overflow(s.Clip),
				)
				var boxW, boxH float32 = 800, 450
				var padX, padY float32
				var moving bool
				dimensions := func() (float64, float64) {
					w, h := store.Doc.PlayRes()
					return float64(w), float64(h)
				}
				dragRev := mui.NewSignal(0)

				canvas.Draw(func(p *mui.Painter, r mui.Rect) {
					w, h := dimensions()
					vw, vh := store.SubBitmap.Size()
					scale := min(r.W/float32(max(vw, 1)), r.H/float32(max(vh, 1)))
					boxW, boxH = max(float32(1), float32(vw)*scale), max(float32(1), float32(vh)*scale)
					padX, padY = (r.W-boxW)/2, (r.H-boxH)/2
					r = mui.Rect{X: r.X + padX, Y: r.Y + padY, W: boxW, H: boxH}
					p.Image(store.VideoBitmap, r, mui.Contain)
					p.Image(store.SubBitmap, r, mui.Contain)

					toScreen := func(nx, ny float64) (float32, float32) {
						return r.X + float32(nx/w)*r.W, r.Y + float32(ny/h)*r.H
					}

					// AE-style subtle Action Safe (93%) & Title Safe (90%) reference guides
					p.StrokeDashed(mui.Rect{X: r.X + r.W*0.035, Y: r.Y + r.H*0.035, W: r.W * 0.93, H: r.H * 0.93}, s.Hex("#FFFFFF").Alpha(0.14), 4, 1)
					p.StrokeDashed(mui.Rect{X: r.X + r.W*0.05, Y: r.Y + r.H*0.05, W: r.W * 0.90, H: r.H * 0.90}, s.Hex("#FFFFFF").Alpha(0.20), 2, 1)

					switch store.TSTool.Peek() {
					case 0:
						posX, posY := store.TSPosX.Peek(), store.TSPosY.Peek()
						px, py := toScreen(posX, posY)
						// Magnetic center snap guide lines (light up cobalt when aligned to X=960 or Y=540)
						if math.Abs(posX-w/2) <= 2.0 {
							cx, _ := toScreen(w/2, 0)
							p.Line(cx, r.Y, cx, r.Y+r.H, 1.2, ColAccent.Alpha(0.85))
						}
						if math.Abs(posY-h/2) <= 2.0 {
							_, cy := toScreen(0, h/2)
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
					w, h := dimensions()
					ev.X -= padX
					ev.Y -= padY
					if ev.Kind == mui.PointerPress && (ev.X < 0 || ev.Y < 0 || ev.X > boxW || ev.Y > boxH) {
						return
					}
					nx := clamp(float64(ev.X/boxW)*w, 0, w)
					ny := clamp(float64(ev.Y/boxH)*h, 0, h)
					tool := store.TSTool.Peek()

					switch tool {
					case 0:
						if ev.Kind == mui.PointerPress {
							moving = true
						}
						if moving {
							// Magnetic center snapping (±16px to horizontal/vertical centerlines)
							if math.Abs(nx-w/2) <= 16.0 {
								nx = w / 2
							}
							if math.Abs(ny-h/2) <= 16.0 {
								ny = h / 2
							}
							store.TSPosX.Set(nx)
							store.TSPosY.Set(ny)
						}
						if moving && ev.Kind == mui.PointerRelease {
							moving = false
							store.CommitPosition()
						}

					case 1:
						if ev.Kind == mui.PointerPress {
							bestIdx, bestDist := -1, 1e9
							for i := 0; i < 4; i++ {
								sx := float32(store.QuadCorners[i][0]/w) * boxW
								sy := float32(store.QuadCorners[i][1]/h) * boxH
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
									store.QuadCorners[i][0] = clamp(store.QuadCorners[i][0]+dx, 0, w)
									store.QuadCorners[i][1] = clamp(store.QuadCorners[i][1]+dy, 0, h)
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
								sx := float32(c[0]/w) * boxW
								sy := float32(c[1]/h) * boxH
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
							mui.Button("移到画面中心").Style(StyleGhostBtn).OnClick(func() {
								w, h := dimensions()
								store.TSPosX.Set(w / 2)
								store.TSPosY.Set(h / 2)
								store.CommitPosition()
							})
						case 1:
							mui.Text("拖动四个角，让字幕贴合画面").Style(StyleMuted)
							mui.Button("应用透视").Style(StyleAccentBtn).OnClick(func() { store.CommitQuadPerspective() })
						case 2:
							mui.Text("拖动四角调整遮罩").Style(StyleMuted)
							mui.Button("应用遮罩").Style(StyleAccentBtn).OnClick(func() { store.CommitClipRect() })
						case 3:
							mui.Text("沿轮廓逐点单击，至少选择三个点").Style(StyleMuted)
							mui.Row().Style(s.Gap(6)).Children(func() {
								mui.Button("清空").Style(StyleGhostBtn).OnClick(func() {
									store.ClearVectorClip()
									dragRev.Update(func(v int) int { return v + 1 })
								})
								mui.Button("应用遮罩").Style(StyleAccentBtn).OnClick(func() { store.CommitVectorClip() })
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
							mui.Button("应用旋转").Style(StyleAccentBtn).OnClick(func() {
								store.CommitVisualRotateZ(store.FXRotateZ.Peek(), store.TSOrgX.Peek(), store.TSOrgY.Peek())
							})
						case 6:
							mui.Text(func() string {
								return fmt.Sprintf("缩放 \\fscx%.0f \\fscy%.0f", store.TSScaleX.Get(), store.TSScaleY.Get())
							}).Style(StyleMono)
							mui.Button("应用缩放").Style(StyleAccentBtn).OnClick(func() {
								store.CommitVisualScale(store.TSScaleX.Peek(), store.TSScaleY.Peek())
							})
						}
					})
				})
			})
		},
		func() {
			mui.Column().Style(StylePane).Children(func() {
				PaneHeader("ASS 标签", func() {
					mui.Button("应用标签").Style(StyleAccentBtn).OnClick(func() {
						store.UpdateActiveText(store.EditText.Peek())
						store.Notify("已更新标签")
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
		mui.Row().Style(s.Width(s.Fill), s.PaddingX(14), s.PaddingY(10), s.Background(ColCanvas)).Children(func() {
			segments(store.FXPanelTab, "参数", "动效", "模板", "检查").Label("FX 分组")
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
						mui.Checkbox(store.FXGlowOn, "双层外发光")
					})
					HairlineH()
					mui.Row().Style(s.Width(s.Fill), s.Padding(14), s.Gap(8)).Children(func() {
						mui.Button("应用参数").Style(StyleAccentBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("hydra") })
						mui.Button("仅淡入淡出").Style(StyleGhostBtn).OnClick(func() { store.ApplyNativeFX("fade") })
					})
					HairlineH()
					mui.Column().Style(s.Width(s.Fill), s.Padding(14), s.Gap(8)).Children(func() {
						mui.Text("常用特效").Style(StyleSectionLabel)
						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("柔光").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("glow") })
							mui.Button("逐字渐变").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("colorize") })
						})
						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("打字机").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("typewriter") })
							mui.Button("色彩分离").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("rgb_glitch") })
							mui.Button("星光歌词").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("karaoke_sparkle") })
						})
						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("双语拆轨").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("split_bilingual") })
							mui.Button("转为逐帧字幕").Style(StyleWarnBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("fbf") })
						})
					})

				case 1:
					// Dedicated AE-Grade Motion Easing Curve & Keyframe Studio
					mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
						mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
							mui.Text("动画曲线").Style(StyleSectionLabel)
							Pill("实时预览", ColAccent)
						})
						segments(store.MotionCurveIdx, "疾出缓停", "弹性回弹", "缓入缓出", "线性").Label("缓动曲线")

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
							mui.Text("开始").Style(s.FontSize(10), s.TextColor(ColAccent))

							mui.Text("结束").Style(s.FontSize(10), s.TextColor(ColSuccess))
						})

						sliderRow("动效时长", store.MotionDurMS, 120, 1000, "%.0f ms")
					})
					HairlineH()
					mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
						mui.Text("入场效果").Style(StyleSectionLabel)
						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("弹性弹出").Tooltip("放大后回弹到原始大小").Style(StyleAccentBtn, s.Grow(1)).OnClick(func() { store.ApplyAEMotionPreset(fx.MotionElasticPop) })
							mui.Button("电影推入").Tooltip("从下方移入并淡入").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyAEMotionPreset(fx.MotionCinemaSlide) })
						})
						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("焦外聚焦").Tooltip("从模糊到清晰").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyAEMotionPreset(fx.MotionFocusPull) })
							mui.Button("缓停缩放").Tooltip("逐渐放慢缩放速度").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyAEMotionPreset(fx.MotionSmoothZoom) })
						})
						mui.Button("展开字距").Tooltip("逐渐拉开字符间距").Style(StyleGhostBtn, s.Width(s.Fill)).OnClick(func() { store.ApplyAEMotionPreset(fx.MotionLetterTrack) })
					})

				case 2:
					// Built-in Live Non-Destructive Template Gallery (SDR/HDR + Mod + Bilingual + 花字/特效/译注/歌词/卡拉OK)
					templateGalleryPanel(store)

				case 3:
					mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
						mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
							mui.Text("字幕兼容性").Style(StyleSectionLabel)
							mui.Dynamic(func() {
								iss := store.FansubIssues.Get()
								if len(iss) == 0 {
									Pill("未发现问题", ColSuccess)
								} else {
									Pill(fmt.Sprintf("%d 项建议", len(iss)), ColWarning)
								}
							})
						})

						mui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							mui.Button("修复常见问题").Style(StyleAccentBtn, s.Grow(1)).OnClick(func() { store.RunFansubAutoFix() })
							mui.Button("转换为 libass 标签").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.TranspileModForLibass() })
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
						mui.Text("AI 辅助").Style(StyleSectionLabel)
						mui.Text("所选文字或当前画面会发送到转写页设置的 AI 服务。").Style(StyleMuted)
						mui.Button("识别画面文字").Style(StyleAccentBtn, s.Width(s.Fill)).OnClick(func() {
							store.RunVLMSignTypeset()
						})
						mui.Button("润色所选字幕").Style(StyleGhostBtn, s.Width(s.Fill)).OnClick(func() {
							store.RunLLMPolishSelected()
						})
					})
					HairlineH()
					mui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
						mui.Text("字幕检查").Style(StyleSectionLabel)
						mui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							mui.Button("合并双语字幕").Style(StyleAccentBtn, s.Grow(1)).OnClick(func() { store.BilingualModalOpen.Set(true) })
							mui.Button("整理字幕").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.PolishModalOpen.Set(true) })
						})
						mui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							mui.Button("按音轨对轴").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("sushi") })
							mui.Button("检查缺字").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { store.ApplyNativeFX("fonts") })
						})
						mui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							mui.Button("打包字体").Tooltip("将字体和清单保存到 exports/fonts_pack").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() {
								_, _ = store.ExportCollectedFonts("exports/fonts_pack", false)
							})
							mui.Button("导出透明 PNG").Style(StyleGhostBtn, s.Grow(1)).OnClick(func() { _, _ = store.ExportTransparentSubPNG("exports") })
						})
						mui.Dynamic(func() {
							usages := store.FontUsages.Get()
							if len(usages) == 0 {
								return
							}
							mui.Column().Style(s.Width(s.Fill), s.Gap(4), s.PaddingTop(4)).Children(func() {
								mui.Text("字体健康").Style(StyleSectionLabel)
								for _, usage := range usages {
									col := ColSuccess
									if usage.Missing || len(usage.MissingGlyphs) > 0 {
										col = ColWarning
									}
									missing := "覆盖完整"
									if len(usage.MissingGlyphs) > 0 {
										missing = fmt.Sprintf("缺少 %d 个字形 · %s", len(usage.MissingGlyphs), string(usage.MissingGlyphs[:min(8, len(usage.MissingGlyphs))]))
									}
									if usage.Missing {
										missing = "未找到字体文件"
									}
									mui.Text(fmt.Sprintf("%s · %.0f%% · %s", usage.Family, usage.GlyphCoveragePct, missing)).Style(s.FontSize(10), s.TextColor(col), s.NoWrap(true))
								}
							})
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
