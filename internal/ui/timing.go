// SPDX-License-Identifier: GPL-3.0-or-later
package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
)

type videoWatchKey struct {
	ms      int64
	docVer  int
	lint    bool
	zoom    float64
	panX    float64
	panY    float64
	preview string
	srcMode int
	padInfo string
}

type waveWatchKey struct {
	ms       int64
	selID    uint64
	docVer   int
	viewMode string
	zoom     float64
	karaoke  bool
}

type findWatchKey struct {
	query string
	idx   int
}

type waveCacheKey struct {
	audio       *media.AudioTrack
	viewMode    string
	w, h        int
	kfCount     int
	viewStartMS int64
	viewEndMS   int64
}

func computeWaveViewport(store *app.Store) (int64, int64) {
	if store.Audio == nil || store.Audio.DurationMS() <= 0 {
		return 0, 1000
	}
	total := store.Audio.DurationMS()
	zoom := store.WaveZoom.Peek()
	if zoom <= 1.01 {
		return 0, total
	}
	win := int64(float64(total) / zoom)
	if win < 1500 {
		win = min(total, int64(1500))
	}
	center := store.CurrentMS.Peek()
	if _, ev := store.Doc.FindEventByID(store.SelectedID.Peek()); ev != nil {
		// Keep selected event centered when playhead is inside or near it
		if center >= ev.StartMS-500 && center <= ev.EndMS+500 {
			center = (ev.StartMS + ev.EndMS) / 2
		}
	}
	start := center - win/2
	if start < 0 {
		start = 0
	}
	end := start + win
	if end > total {
		end = total
		start = max(int64(0), end-win)
	}
	// Quantize viewport origin to 50ms steps so backdrop bitmap caches across minor playhead ticks!
	if start > 0 && end < total {
		start = (start / 50) * 50
		end = min(total, start+win)
	}
	return start, max(start+1, end)
}

// renderWaveBackdropBitmap pre-renders the static spectrogram, waveform bars, and scene keyframes
// for the active [viewStartMS, viewEndMS] viewport into an offscreen RGBA image so 60/120fps playhead
// ticks emit only 1 GPU textured quad + overlay lines.
func renderWaveBackdropBitmap(audio *media.AudioTrack, kfs []int64, viewMode string, viewStartMS, viewEndMS int64, w, h int) *image.RGBA {
	if w < 16 {
		w = 16
	}
	if h < 16 {
		h = 16
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	// Fill background matching ColWaveCanvas (#F8FAFC)
	bg := color.RGBA{0x10, 0x15, 0x1D, 0xFF}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = bg.R
		img.Pix[i+1] = bg.G
		img.Pix[i+2] = bg.B
		img.Pix[i+3] = bg.A
	}
	if audio == nil || audio.DurationMS() <= 0 || viewEndMS <= viewStartMS {
		return img
	}
	fillRectBlend := func(x0, y0, x1, y1 int, r, g, b uint8, alpha float64) {
		if x0 < 0 {
			x0 = 0
		}
		if y0 < 0 {
			y0 = 0
		}
		if x1 > w {
			x1 = w
		}
		if y1 > h {
			y1 = h
		}
		if x0 >= x1 || y0 >= y1 || alpha <= 0 {
			return
		}
		if alpha > 1 {
			alpha = 1
		}
		a := uint32(alpha * 255)
		inv := 255 - a
		for y := y0; y < y1; y++ {
			off := (y*w + x0) * 4
			for x := x0; x < x1; x++ {
				img.Pix[off] = uint8((uint32(r)*a + uint32(img.Pix[off])*inv) / 255)
				img.Pix[off+1] = uint8((uint32(g)*a + uint32(img.Pix[off+1])*inv) / 255)
				img.Pix[off+2] = uint8((uint32(b)*a + uint32(img.Pix[off+2])*inv) / 255)
				img.Pix[off+3] = 0xFF
				off += 4
			}
		}
	}

	totalDur := float64(audio.DurationMS())
	winDur := float64(viewEndMS - viewStartMS)
	fStart := float64(viewStartMS) / totalDur
	fEnd := float64(viewEndMS) / totalDur

	if (viewMode == "hybrid" || viewMode == "spec") && audio.SpecCols > 0 && audio.SpecBins > 0 {
		colStart := max(0, int(fStart*float64(audio.SpecCols)))
		colEnd := min(audio.SpecCols, max(colStart+1, int(math.Ceil(fEnd*float64(audio.SpecCols)))))
		spanCols := colEnd - colStart
		cols := min(240, max(1, spanCols))
		bins := min(24, audio.SpecBins)
		specTop := 0
		specH := h
		if viewMode == "hybrid" {
			specTop = int(float64(h) * 0.56)
			specH = h - specTop
			fillRectBlend(0, specTop, w, specTop+1, 0x30, 0x3C, 0x4A, 1.0)
		}
		for c := 0; c < cols; c++ {
			srcCol := colStart + c*spanCols/cols
			if srcCol >= audio.SpecCols {
				srcCol = audio.SpecCols - 1
			}
			x0 := c * w / cols
			x1 := max(x0+1, (c+1)*w/cols)
			for b := 0; b < bins; b++ {
				srcBin := b * audio.SpecBins / bins
				idx := srcCol*audio.SpecBins + srcBin
				if idx >= len(audio.Spectrogram) {
					continue
				}
				mag := float64(audio.Spectrogram[idx])
				if mag < 0.08 {
					continue
				}
				y1 := specTop + specH - (b * specH / bins)
				y0 := specTop + specH - ((b + 1) * specH / bins)
				if mag > 0.6 {
					fillRectBlend(x0, y0, x1, y1, 0xF5, 0x9E, 0x0B, min(0.75, mag*0.8))
				} else {
					fillRectBlend(x0, y0, x1, y1, 0x79, 0x86, 0xFF, min(0.55, mag*0.65))
				}
			}
		}
	}

	if (viewMode == "hybrid" || viewMode == "wave") && len(audio.PeaksMax) > 0 {
		waveH := h
		if viewMode == "hybrid" {
			waveH = int(float64(h) * 0.56)
		}
		midY := waveH / 2
		fillRectBlend(0, midY, w, midY+1, 0x30, 0x3C, 0x4A, 1.0)
		for x := w / 10; x < w; x += max(1, w/10) {
			fillRectBlend(x, 0, x+1, h, 0x49, 0x63, 0x76, 0.22)
		}
		pkStart := max(0, int(fStart*float64(len(audio.PeaksMax))))
		pkEnd := min(len(audio.PeaksMax), max(pkStart+1, int(math.Ceil(fEnd*float64(len(audio.PeaksMax))))))
		pkSpan := pkEnd - pkStart
		buckets := min(w/2, max(1, pkSpan))
		for i := 0; i < buckets; i++ {
			srcIdx := pkStart + i*pkSpan/buckets
			if srcIdx >= len(audio.PeaksMax) {
				srcIdx = len(audio.PeaksMax) - 1
			}
			pk := math.Max(math.Abs(float64(audio.PeaksMax[srcIdx])), math.Abs(float64(audio.PeaksMin[srcIdx])))
			amp := int(math.Min(1.0, pk) * float64(waveH) * 0.38)
			if amp < 1 {
				amp = 1
			}
			x0 := i * w / buckets
			x1 := max(x0+1, (i+1)*w/buckets-1)
			fillRectBlend(x0, midY-amp, x1, midY+amp, 0x56, 0xDD, 0xC9, 0.87)
		}
	}

	for _, kf := range kfs {
		if kf <= viewStartMS || kf >= viewEndMS {
			continue
		}
		x := int(float64(kf-viewStartMS) / winDur * float64(w))
		fillRectBlend(x, 0, x+1, h, 0xF5, 0xB7, 0x66, 0.48)
	}
	return img
}

func timingStudioView(store *app.Store) {
	mui.Dynamic(func() {
		swapLR := store.Layout.TimingSwapLR.Get()
		swapTB := store.Layout.TimingSwapTB.Get()
		hideVid := store.Layout.HideVideo.Get()
		hideAud := store.Layout.HideAudio.Get()

		mediaPane := func() {
			if hideVid && hideAud {
				mui.Box().Style(StylePane, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					mui.Button("恢复显示视频与波形面板").Style(StyleAccentBtn).OnClick(func() {
						store.Layout.HideVideo.Set(false)
						store.Layout.HideAudio.Set(false)
					})
				})
				return
			}
			if hideVid {
				audioAndEditorCard(store)
				return
			}
			if hideAud {
				videoPreviewCard(store)
				return
			}
			leftPane := func() { videoPreviewCard(store) }
			rightPane := func() { audioAndEditorCard(store) }
			if swapLR {
				leftPane, rightPane = rightPane, leftPane
			}
			mui.SplitPercent(store.Layout.TimingLeftPct, leftPane, rightPane).
				Gap(1).Handle(6).
				Limits(mui.SplitLimits{FirstMin: 300, SecondMin: 320}).
				Reset(48).
				Style(s.Width(s.Fill), s.Height(s.Fill))
		}

		gridPane := func() { subtitleGridCard(store) }
		topPane, botPane := mediaPane, gridPane
		if swapTB {
			topPane, botPane = gridPane, mediaPane
		}

		mui.SplitVerticalPercent(store.Layout.TimingTopPct, topPane, botPane).
			Gap(1).Handle(6).
			Limits(mui.SplitLimits{FirstMin: 260, SecondMin: 200}).
			Reset(50).
			Style(s.Width(s.Fill), s.Height(s.Fill))
	})
}

func videoPreviewCard(store *app.Store) {
	mui.Column().Style(StylePane).Children(func() {
		// Unified airy header bar with GPU-rolled frame/timecode & native tooltips
		mui.Row().Style(
			s.Width(s.Fill),
			s.Height(40),
			s.Shrink(0),
			s.Background(ColSidebar),
			s.PaddingX(16),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(10),
		).Children(func() {
			mui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				mui.Text("视频预览").Style(StyleTitle, s.Shrink(0))
				mui.Button("打开").Tooltip("打开视频或拖入窗口").Style(StyleFlatBtn).OnClick(func() {
					store.BrowseOpenVideo()
				})
				mui.Text(func() string {
					ms := store.CurrentMS.Get()
					return ass.FormatTimestamp(ms)
				}).ContentTransition(NumRoll).Style(s.FontSize(12), s.Font("monospace"), s.TextColor(ColTextMuted))
			})
			mui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				mui.Dynamic(func() {
					src := store.SourceRangeMode.Get()
					lbl := "SDR"
					st := StyleFlatBtn
					if src == 1 {
						lbl = "HDR10"
						st = StyleWarnBtn
					} else if src == 2 {
						lbl = "HLG"
						st = StyleWarnBtn
					}
					mui.PopoverMenuButton(lbl, func(m *mui.Menu) {
						m.Item("片源：SDR (BT.709)").OnClick(func() { store.SetSourceRangeMode(0) })
						m.Item("片源：HDR10 (PQ · BT.2020)").OnClick(func() { store.SetSourceRangeMode(1) })
						m.Item("片源：HLG (BT.2020)").OnClick(func() { store.SetSourceRangeMode(2) })
						m.Separator()
						tmLbl := "开启 HDR → SDR 色调映射预览"
						if store.VideoToneMap.Peek() {
							tmLbl = "已开启 HDR 转 SDR 预览"
						}
						m.Item(tmLbl).OnClick(func() { store.VideoToneMap.Update(func(v bool) bool { return !v }) })
					}).Tooltip("切换片源动态范围 (SDR / HDR10 / HLG) 与 HDR 色调映射预览").Style(st)
				})
				mui.Dynamic(func() {
					lbl := store.VideoPadSummary.Get()
					st := StyleFlatBtn
					if store.VideoPadMode.Get() != "none" {
						st = StyleGhostBtn
					}
					mui.PopoverMenuButton(lbl, func(m *mui.Menu) {
						m.Item("原始比例 (无黑边)").OnClick(func() { store.SetVideoLetterboxPreset(media.LetterboxNone) })
						m.Item("补齐 16:9 (宽屏上下加黑边)").Subtitle("2.39:1 宽银幕自动补黑边至 16:9").OnClick(func() { store.SetVideoLetterboxPreset(media.Letterbox16x9) })
						m.Item("补齐 16:10 (上下加黑边)").OnClick(func() { store.SetVideoLetterboxPreset(media.Letterbox16x10) })
						m.Item("补齐 4:3 (上下加黑边)").OnClick(func() { store.SetVideoLetterboxPreset(media.Letterbox4x3) })
						m.Separator()
						m.Item("手动调节上下黑边像素…").Subtitle("支持底部单独加宽放双语字幕").OnClick(func() { store.PadModalOpen.Set(true) })
						m.Item("让字幕匹配新画面").OnClick(func() { store.SyncScriptToLetterboxedVideo() })
					}).Tooltip("窄画面视频上下补黑边至 16:9 / 16:10 / 4:3 或手动微调 (Ctrl+L)").Style(st)
				})
				mui.Dynamic(func() {
					zLbl := fmt.Sprintf("%.0f%%", store.VideoZoom.Get()*100)
					mui.PopoverMenuButton(zLbl, func(m *mui.Menu) {
						m.Item("放大画面 (+25%)").Shortcut(mui.Cmd, mui.KeyEqual).OnClick(func() { store.ZoomVideo(1.25) })
						m.Item("缩小画面 (-20%)").Shortcut(mui.Cmd, mui.KeyMinus).OnClick(func() { store.ZoomVideo(0.8) })
						m.Item("复位 100% 与平移").Shortcut(mui.Cmd, mui.Key0).OnClick(func() { store.ResetVideoView() })
					}).Tooltip("画面缩放与平移控制（滚轮可直接缩放，Alt+拖动平移）").Style(StyleFlatBtn)
				})
				VSep()
				mui.Switch(store.BDLiveLint, "安全框").Tooltip("显示字幕安全区域")
			})
		})
		HairlineH()

		mui.Watch(store.VideoToneMap.Get, func(on, _ bool) {
			if store.Video != nil {
				store.Video.SetToneMapHDR(on)
				store.InvalidateVideoFrameCache()
				store.RefreshVideoFrame()
			}
		})

		// Edge-to-edge neutral dark cinema viewport (native GPU UpdateYUV direct upload)
		canvas := mui.Box().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Shrink(1),
			s.MinHeight(0),
			s.Background(ColMediaWell),
			s.Cursor(s.CursorPointer),
			s.Overflow(s.Clip),
		).ContextMenu(func(m *mui.Menu) {
			m.Item("打开视频…").OnClick(func() { store.BrowseOpenVideo() })
			m.Item("视频黑边…").OnClick(func() { store.PadModalOpen.Set(true) })
			m.Separator()
			m.Item("切换 HDR → SDR 色调映射预览").OnClick(func() { store.VideoToneMap.Update(func(v bool) bool { return !v }) })
			m.Item("复位 100% 画面缩放与平移").Shortcut(mui.Cmd, mui.Key0).OnClick(func() { store.ResetVideoView() })
		})
		var panDragging bool
		var lastPanX, lastPanY float32
		colSafeDashed := s.Hex("#FFFFFF").Alpha(0.24)
		colWin0 := s.Hex("#4ADE80").Alpha(0.75)
		colWin1 := s.Hex("#A78BFA").Alpha(0.75)
		canvas.Draw(func(p *mui.Painter, r mui.Rect) {
			z := float32(store.VideoZoom.Peek())
			if z <= 0 {
				z = 1
			}
			px := float32(store.VideoPanX.Peek())
			py := float32(store.VideoPanY.Peek())
			vr := mui.Rect{
				X: r.X + (r.W-r.W*z)/2 + px,
				Y: r.Y + (r.H-r.H*z)/2 + py,
				W: r.W * z,
				H: r.H * z,
			}
			p.Clip(r, 0, func() {
				p.Image(store.VideoBitmap, vr, mui.Contain)
				p.Image(store.SubBitmap, vr, mui.Contain)

				if store.BDLiveLint.Peek() {
					safe := mui.Rect{
						X: vr.X + vr.W*0.05,
						Y: vr.Y + vr.H*0.05,
						W: vr.W * 0.90,
						H: vr.H * 0.90,
					}
					p.StrokeDashed(safe, colSafeDashed, 2, 1)

					win0 := mui.Rect{X: vr.X + vr.W*0.14, Y: vr.Y + vr.H*0.76, W: vr.W * 0.72, H: vr.H * 0.16}
					win1 := mui.Rect{X: vr.X + vr.W*0.58, Y: vr.Y + vr.H*0.08, W: vr.W * 0.34, H: vr.H * 0.14}
					p.Border(win0, colWin0, 1.5, 2)
					p.Border(win1, colWin1, 1.5, 2)
				}
				drawPreviewBadgeOnCanvas(p, r, store)
			})
		})
		canvas.OnPointer(func(ev mui.PointerEvent) {
			if ev.Kind == mui.PointerPress && (ev.Button == 2 || (ev.Mods&mui.Alt != 0)) {
				panDragging = true
				lastPanX, lastPanY = ev.X, ev.Y
			} else if ev.Kind == mui.PointerPress && ev.Button == 0 && (ev.Mods&mui.Alt == 0) {
				// Ergonomic YouTube/Premiere click-to-play/pause on video canvas
				store.TogglePlayback()
			} else if ev.Kind == mui.PointerMove && panDragging {
				store.PanVideo(float64(ev.X-lastPanX), float64(ev.Y-lastPanY))
				lastPanX, lastPanY = ev.X, ev.Y
			} else if ev.Kind == mui.PointerRelease {
				panDragging = false
			}
		})
		canvas.OnScroll(func(ev mui.ScrollEvent) bool {
			if ev.DY < 0 {
				store.ZoomVideo(1.15)
				return true
			} else if ev.DY > 0 {
				store.ZoomVideo(0.87)
				return true
			}
			return false
		})

		// Sleek 20px full-duration Video Timeline Seek Scrubber (jump instantly across any movie length)
		scrubber := mui.Box().Style(
			s.Width(s.Fill),
			s.Height(20),
			s.Shrink(0),
			s.Background(ColSidebar),
			s.Cursor(s.CursorPointer),
			s.Overflow(s.Clip),
		).Tooltip("拖动跳转")
		var scrubW float32 = 400
		var scrubDragging bool
		const scrubPad float32 = 16
		scrubber.Draw(func(p *mui.Painter, r mui.Rect) {
			scrubW = max(float32(10), r.W)
			trackW := max(float32(10), r.W-scrubPad*2)
			cy := r.Y + r.H/2
			dur := float64(max(int64(1), store.Video.Meta().DurationMS))
			ms := float64(store.CurrentMS.Peek())
			frac := float32(math.Max(0, math.Min(1, ms/dur)))

			// Base track rail
			p.Fill(mui.Rect{X: r.X + scrubPad, Y: cy - 2, W: trackW, H: 4}, ColBorderStrong, 2)

			// Active subtitle span highlight on full-movie rail
			if _, ev := store.Doc.FindEventByID(store.SelectedID.Peek()); ev != nil {
				sx0 := r.X + scrubPad + float32(math.Max(0, math.Min(1, float64(ev.StartMS)/dur)))*trackW
				sx1 := r.X + scrubPad + float32(math.Max(0, math.Min(1, float64(ev.EndMS)/dur)))*trackW
				p.Fill(mui.Rect{X: sx0, Y: cy - 3, W: max(float32(4), sx1-sx0), H: 6}, ColAccent.Alpha(0.32), 2)
			}

			// Scene keyframe micro-ticks
			for _, kf := range store.Video.Meta().KeyframesMS {
				kx := r.X + scrubPad + float32(math.Max(0, math.Min(1, float64(kf)/dur)))*trackW
				p.Line(kx, cy-4, kx, cy+4, 1, ColDanger.Alpha(0.35))
			}

			// Played progress fill + cobalt playhead knob
			p.Fill(mui.Rect{X: r.X + scrubPad, Y: cy - 2, W: trackW * frac, H: 4}, ColAccent, 2)
			tx := r.X + scrubPad + trackW*frac
			p.Fill(mui.Rect{X: tx - 5, Y: cy - 5, W: 10, H: 10}, ColAccent, 5)
		})
		scrubToX := func(x float32) {
			trackW := max(float32(10), scrubW-scrubPad*2)
			frac := float64(x-scrubPad) / float64(trackW)
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
			ms := int64(frac * float64(store.Video.Meta().DurationMS))
			store.CurrentMS.Set(ms)
			store.RefreshVideoFrame()
		}
		scrubber.OnPointer(func(ev mui.PointerEvent) {
			switch ev.Kind {
			case mui.PointerPress:
				if ev.Button == 0 {
					scrubDragging = true
					scrubToX(ev.X)
				}
			case mui.PointerMove:
				if scrubDragging {
					scrubToX(ev.X)
				}
			case mui.PointerRelease:
				scrubDragging = false
			}
		})

		// Zero-allocation comparable struct Watch key
		mui.Watch(func() videoWatchKey {
			return videoWatchKey{
				ms:      store.CurrentMS.Get(),
				docVer:  store.DocVersion.Get(),
				lint:    store.BDLiveLint.Get(),
				zoom:    store.VideoZoom.Get(),
				panX:    store.VideoPanX.Get(),
				panY:    store.VideoPanY.Get(),
				preview: store.PreviewPresetKey.Get(),
				srcMode: store.SourceRangeMode.Get(),
				padInfo: store.VideoPadSummary.Get(),
			}
		}, func(_, _ videoWatchKey) {
			canvas.Repaint()
			scrubber.Repaint()
		})

		HairlineH()
		mui.Row().Style(
			s.Width(s.Fill),
			s.Height(44),
			s.Shrink(0),
			s.Background(ColSidebar),
			s.PaddingX(16),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(8),
		).Children(func() {
			mui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				mui.Dynamic(func() {
					if store.IsPlaying.Get() {
						mui.Button("⏸ 暂停").Tooltip("暂停播放 (Space)").Style(StyleWarnBtn).OnClick(func() { store.TogglePlayback() })
					} else {
						mui.Button("▶ 播放").Tooltip("播放视频与音频 (Space)").Style(StyleAccentBtn).OnClick(func() { store.TogglePlayback() })
					}
				})
				mui.Button("◀1f").Tooltip("后退 1 帧 (Alt+←)").Style(StyleFlatBtn).OnClick(func() { store.StepVideoFrames(-1) })
				mui.Button("1f▶").Tooltip("前进 1 帧 (Alt+→)").Style(StyleFlatBtn).OnClick(func() { store.StepVideoFrames(1) })
				VSep()
				mui.Button("起点").Tooltip("当前帧安全中点设为起点 (Ctrl+[)").Style(StyleGhostBtn).OnClick(func() { store.SnapBoundaryToFrameMid(false, false) })
				mui.Button("终点").Tooltip("当前帧安全中点设为终点 (Ctrl+])").Style(StyleGhostBtn).OnClick(func() { store.SnapBoundaryToFrameMid(true, true) })
			})

			mui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				hints := map[string]string{
					"Q": "试听起点前 500ms (Q)",
					"W": "试听起点后 500ms (W)",
					"E": "试听终点前 500ms (E)",
					"R": "试听终点后 500ms (R)",
				}
				for _, key := range []string{"Q", "W", "E", "R"} {
					k := key
					mui.Button(k).Tooltip(hints[k]).Style(StyleFlatBtn).OnClick(func() { store.AuditionSnippet(k) })
				}
			})
		})
	})
}

func audioAndEditorCard(store *app.Store) {
	initAudIdx := 0
	switch store.AudioViewMode.Peek() {
	case "wave":
		initAudIdx = 1
	case "spec":
		initAudIdx = 2
	}
	audioModeIdx := mui.NewSignal(initAudIdx)
	mui.Watch(audioModeIdx.Get, func(idx, _ int) {
		modes := []string{"hybrid", "wave", "spec"}
		if idx >= 0 && idx < len(modes) {
			store.AudioViewMode.Set(modes[idx])
		}
	})

	mui.Column().Style(StylePane).Children(func() {
		PaneHeader("波形打轴", func() {
			mui.Segmented(audioModeIdx, "混合", "波形", "语谱").Label("音频视图")
			VSep()
			mui.Button("−").Tooltip("缩小波形").Style(StyleFlatBtn).OnClick(func() { store.ZoomWaveform(0.5) })
			mui.Button(func() string {
				return fmt.Sprintf("%.0f×", store.WaveZoom.Get())
			}).Tooltip("重置缩放").Style(StyleFlatBtn).OnClick(func() { store.ResetWaveformZoom() })
			mui.Button("+").Tooltip("放大波形").Style(StyleFlatBtn).OnClick(func() { store.ZoomWaveform(2.0) })
			VSep()
			mui.Switch(store.KaraokeMode, "音节").Tooltip("拖动分隔线调整音节时长")
			mui.Switch(store.OnnxSnap, "吸附").Tooltip("拖动时吸附到附近的关键帧")
		})

		waveCanvas := mui.Box().Style(
			s.Width(s.Fill),
			s.Height(168), s.MinHeight(64),
			s.Shrink(1),
			s.Background(ColWaveCanvas),
			s.Cursor(s.CursorCrosshair),
			s.Overflow(s.Clip),
		)

		var lastWaveWidth float32 = 600
		var cachedWaveKey waveCacheKey
		var cachedWaveBmp *mui.Bitmap
		selOverlayCol := ColAccent.Alpha(0.11)
		karaBandCol := ColWarning.Alpha(0.10)
		prevFrameCol := ColPurple.Alpha(0.12)
		currFrameCol := ColAccent.Alpha(0.16)

		waveCanvas.Draw(func(p *mui.Painter, r mui.Rect) {
			lastWaveWidth = max(float32(1), r.W)
			audio := store.Audio
			if audio == nil || audio.DurationMS() <= 0 {
				p.Text(p.ShapeText("当前视频没有可用音轨", s.Of(s.FontSize(13)), 240), r.X+18, r.Y+r.H/2-8, ColTextMuted)
				return
			}
			viewMode := store.AudioViewMode.Peek()
			viewStartMS, viewEndMS := computeWaveViewport(store)
			winDur := float64(viewEndMS - viewStartMS)
			msToX := func(ms int64) float32 {
				return r.X + float32(float64(ms-viewStartMS)/winDur)*r.W
			}
			kfs := store.Video.Meta().KeyframesMS

			// Rebuild cached offscreen backdrop bitmap ONLY when audio, mode, viewport, or dimensions change
			bw, bh := max(16, int(math.Round(float64(r.W)))), max(16, int(math.Round(float64(r.H))))
			key := waveCacheKey{audio: audio, viewMode: viewMode, w: bw, h: bh, kfCount: len(kfs), viewStartMS: viewStartMS, viewEndMS: viewEndMS}
			if cachedWaveBmp == nil || key != cachedWaveKey {
				img := renderWaveBackdropBitmap(audio, kfs, viewMode, viewStartMS, viewEndMS, bw, bh)
				if cachedWaveBmp == nil {
					cachedWaveBmp = mui.NewBitmap(img)
				} else {
					cachedWaveBmp.Update(img)
				}
				cachedWaveKey = key
			}
			p.Clip(r, 0, func() {
				p.Image(cachedWaveBmp, r, mui.Contain)
				p.Fill(mui.Rect{X: r.X, Y: r.Y, W: r.W, H: 19}, ColWaveCanvas.Alpha(0.95), 0)
				tick := int64(60000)
				for _, interval := range [...]int64{100, 200, 500, 1000, 2000, 5000, 10000, 15000, 30000} {
					if float64(interval)*float64(r.W) >= 72*winDur {
						tick = interval
						break
					}
				}
				labelStyle := s.Of(s.FontSize(10), s.Font("monospace"))
				for ms := (viewStartMS / tick) * tick; ms < viewEndMS; ms += tick {
					x := msToX(ms)
					p.Line(x, r.Y+3, x, r.Y+16, 1, ColBorderStrong)
					p.Text(p.ShapeText(fmt.Sprintf("%02d:%02d.%01d", ms/60000, ms/1000%60, ms/100%10), labelStyle, 64), x+5, r.Y+3, ColTextMuted)
					for i := 1; i < 4; i++ {
						xx := msToX(ms + int64(i)*tick/4)
						p.Line(xx, r.Y+15, xx, r.Y+19, 1, ColBorderStrong)
					}
				}

				if _, ev := store.Doc.FindEventByID(store.SelectedID.Peek()); ev != nil {
					x0 := msToX(ev.StartMS)
					x1 := msToX(ev.EndMS)
					if x1 > x0 {
						p.Fill(mui.Rect{X: x0, Y: r.Y, W: x1 - x0, H: r.H}, selOverlayCol, 0)
						p.Line(x0, r.Y, x0, r.Y+r.H, 2.0, ColSuccess)
						p.Line(x1, r.Y, x1, r.Y+r.H, 2.0, ColWarning)
						// Ergonomic top grab handles so users immediately see Start/End edges are draggable
						p.Fill(mui.Rect{X: x0 - 4, Y: r.Y, W: 8, H: 12}, ColSuccess, 3)
						p.Fill(mui.Rect{X: x1 - 4, Y: r.Y, W: 8, H: 12}, ColWarning, 3)

						// Visual Karaoke K-Timing syllable dividers
						if store.KaraokeMode.Peek() {
							ensured := ass.EnsureKaraokeSyllables(ev.RawText, ev.StartMS, ev.EndMS)
							_, syls := ass.ParseKaraokeSyllables(ensured, ev.StartMS, ev.EndMS)
							for i, syl := range syls {
								sx0 := msToX(syl.StartMS)
								sx1 := msToX(syl.EndMS)
								if i%2 == 1 && sx1 > sx0 {
									p.Fill(mui.Rect{X: sx0, Y: r.Y, W: sx1 - sx0, H: r.H}, karaBandCol, 0)
								}
								if i < len(syls)-1 {
									p.Line(sx1, r.Y, sx1, r.Y+r.H, 1.4, ColWarning)
								}
							}
						}
					}
				}

				fb := store.Video.Meta().FrameBoundsAt(store.CurrentMS.Peek())
				pxPrev := msToX(fb.PrevStartMS)
				pxCurr := msToX(fb.CurrStartMS)
				pxNext := msToX(fb.CurrEndMS)
				if pxCurr > pxPrev {
					p.Fill(mui.Rect{X: pxPrev, Y: r.Y, W: max(float32(2), pxCurr-pxPrev), H: r.H}, prevFrameCol, 0)
				}
				if pxNext > pxCurr {
					p.Fill(mui.Rect{X: pxCurr, Y: r.Y, W: max(float32(2), pxNext-pxCurr), H: r.H}, currFrameCol, 0)
				}
				p.Line(pxCurr, r.Y, pxCurr, r.Y+r.H, 1.8, ColText)
			})
		})

		// Coalesced waveform drag: smooth 120fps preview during move, 1 single Undo Commit on release!
		var waveDragging bool
		var dragIsEnd bool
		var dragOrigStart, dragOrigEnd int64
		computeWaveMS := func(x float32) int64 {
			viewStartMS, viewEndMS := computeWaveViewport(store)
			frac := float64(x) / float64(lastWaveWidth)
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
			ms := viewStartMS + int64(frac*float64(viewEndMS-viewStartMS))
			if store.OnnxSnap.Peek() && !store.KaraokeMode.Peek() {
				kfs := store.Video.Meta().KeyframesMS
				idx := sort.Search(len(kfs), func(i int) bool { return kfs[i] >= ms })
				if idx < len(kfs) && abs64(kfs[idx]-ms) <= 180 {
					ms = kfs[idx]
				} else if idx > 0 && abs64(ms-kfs[idx-1]) <= 180 {
					ms = kfs[idx-1]
				}
			}
			return ms
		}

		waveCanvas.OnPointer(func(ev mui.PointerEvent) {
			if store.Audio == nil || store.Audio.DurationMS() <= 0 {
				return
			}
			switch ev.Kind {
			case mui.PointerPress:
				if _, cur := store.Doc.FindEventByID(store.SelectedID.Peek()); cur != nil {
					ms := computeWaveMS(ev.X)
					// In Karaoke K-Timing mode, left-click inside active line adjusts nearest \k/\kf divider!
					if store.KaraokeMode.Peek() && ev.Button == 0 && (ev.Mods&mui.Shift == 0) && ms > cur.StartMS+20 && ms < cur.EndMS-20 {
						store.AdjustKaraokeSyllableBoundary(ms)
						store.CurrentMS.Set(ms)
						store.RefreshVideoFrame()
						return
					}
					dragOrigStart, dragOrigEnd = cur.StartMS, cur.EndMS
					waveDragging = true
					// Smart human edge detection: left-click within ±14px of End handle grabs End;
					// Right-click or Shift+Left-click always sets End like classic Aegisub.
					viewStartMS, viewEndMS := computeWaveViewport(store)
					winDur := float64(max(int64(1), viewEndMS-viewStartMS))
					xStart := float32(float64(cur.StartMS-viewStartMS)/winDur) * lastWaveWidth
					xEnd := float32(float64(cur.EndMS-viewStartMS)/winDur) * lastWaveWidth
					nearEnd := math.Abs(float64(ev.X-xEnd)) <= 14 && math.Abs(float64(ev.X-xEnd)) < math.Abs(float64(ev.X-xStart))
					dragIsEnd = ev.Button == 1 || (ev.Mods&mui.Shift != 0) || nearEnd
					store.PreviewActiveEventBoundary(ms, dragIsEnd)
					store.CurrentMS.Set(ms)
					store.RefreshVideoFrame()
				}
			case mui.PointerMove:
				if !waveDragging {
					return
				}
				ms := computeWaveMS(ev.X)
				store.PreviewActiveEventBoundary(ms, dragIsEnd)
				store.CurrentMS.Set(ms)
				store.RefreshVideoFrame()
			case mui.PointerRelease:
				if waveDragging {
					waveDragging = false
					store.CommitActiveEventBoundary(dragOrigStart, dragOrigEnd)
				}
			}
		})
		waveCanvas.OnScroll(func(ev mui.ScrollEvent) bool {
			if ev.DY < 0 {
				store.ZoomWaveform(1.25)
				return true
			} else if ev.DY > 0 {
				store.ZoomWaveform(0.8)
				return true
			}
			return false
		})

		mui.Watch(func() waveWatchKey {
			return waveWatchKey{
				ms:       store.CurrentMS.Get(),
				selID:    store.SelectedID.Get(),
				docVer:   store.DocVersion.Get(),
				viewMode: store.AudioViewMode.Get(),
				zoom:     store.WaveZoom.Get(),
				karaoke:  store.KaraokeMode.Get(),
			}
		}, func(_, _ waveWatchKey) {
			waveCanvas.Repaint()
		})

		HairlineH()
		mui.Row().Style(
			s.Width(s.Fill),
			s.Height(38),
			s.Shrink(0),
			s.Background(ColSidebar),
			s.PaddingX(14),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(6),
		).Children(func() {
			mui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				mui.Text("当前行").Style(StyleTitle)
				mui.Dynamic(func() {
					cps := store.ActiveLineCPS.Get()
					txt := ass.StripTags(store.EditText.Get())
					charCnt := len([]rune(strings.ReplaceAll(txt, "\n", "")))
					durSec := 0.0
					if _, ev := store.Doc.FindEventByID(store.SelectedID.Get()); ev != nil {
						durSec = float64(ev.DurationMS()) / 1000.0
					}
					col := ColTextMuted
					if cps > 20 {
						col = ColDanger
					} else if cps > 15 {
						col = ColWarning
					}
					mui.Box().Style(s.Background(col.Alpha(0.10)), s.Radius(999), s.PaddingX(8), s.PaddingY(2)).Children(func() {
						mui.Textf("%d字 · %.1fs · %.1f 字/秒", charCnt, durSec, cps).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(col))
					})
				})
			})
			mui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				mui.Button(`B`).Tooltip("插入粗体标签 {\\b1}").Style(StyleFlatBtn).OnClick(func() { store.InsertEditToken(`{\b1}`) })
				mui.Button(`I`).Tooltip("插入斜体标签 {\\i1}").Style(StyleFlatBtn).OnClick(func() { store.InsertEditToken(`{\i1}`) })
				mui.Button(`\N`).Tooltip("插入强制换行 \\N (Shift+Enter)").Style(StyleFlatBtn).OnClick(func() { store.InsertEditToken(`\N`) })
				mui.PopoverMenuButton("标签", func(m *mui.Menu) {
					m.Item("霓虹柔光").OnClick(func() { store.ApplyASSTagPreset("fancy_neon") })
					m.Item("鎏金标题").OnClick(func() { store.ApplyASSTagPreset("fancy_gold") })
					m.Item("弹性弹出").OnClick(func() { store.ApplyASSTagPreset("fancy_variety") })
					m.Separator()
					m.Item("四角渐变").OnClick(func() { store.ApplyASSTagPreset("mod_vc_neon") })
					m.Item("四点透视").OnClick(func() { store.ApplyASSTagPreset("mod_distort_sign") })
					m.Item("文字抖动").OnClick(func() { store.ApplyASSTagPreset("mod_jitter_shake") })
					m.Item("曲线飞入").OnClick(func() { store.ApplyASSTagPreset("mod_moves4_bezier") })
					m.Separator()
					m.Item("柔化屏幕文字").OnClick(func() { store.ApplyASSTagPreset("fx_screen_soft") })
					m.Item("透视与遮罩").OnClick(func() { store.ApplyASSTagPreset("fx_3d_sign") })
					m.Separator()
					m.Item("双语排版").OnClick(func() { store.ApplyASSTagPreset("tl_bilingual_inline") })
					m.Item("顶部译注").OnClick(func() { store.ApplyASSTagPreset("tl_top_note") })
					m.Separator()
					m.Item("歌词淡入").OnClick(func() { store.ApplyASSTagPreset("lyrics_top_fade") })
					m.Item("外语歌词").OnClick(func() { store.ApplyASSTagPreset("lyrics_foreign") })
					m.Item("卡拉OK：平滑扫色 (\\kf)").OnClick(func() { store.ApplyASSTagPreset("karaoke_kf_smooth") })
					m.Item("卡拉OK：逐字节拍 (\\k)").OnClick(func() { store.ApplyASSTagPreset("karaoke_k_step") })
					m.Item("卡拉OK：描边点亮 (\\ko)").OnClick(func() { store.ApplyASSTagPreset("karaoke_ko_outline") })
					m.Separator()
					m.Item("中文对白去标点改空格").OnClick(func() { store.QuickDialoguePunctToSpace() })
					m.Item("自动断句").OnClick(func() { store.QuickAutoBreakLines() })
					m.Item("合并双语字幕…").OnClick(func() { store.BilingualModalOpen.Set(true) })
					m.Item("用所选字幕预览").OnClick(func() { store.AddSelectedLanguagesToCustomPreviewText() })
				}).Tooltip("插入特效或整理文字").Style(StyleFlatBtn)
				mui.Button("注释").Tooltip("切换对白 / 注释行 (Ctrl+/)").Style(StyleFlatBtn).OnClick(func() { store.ToggleCommentSelected() })
				mui.Button("切分").Tooltip("按播放指针拆分为两行 (Ctrl+B)").Style(StyleFlatBtn).OnClick(func() { store.SplitActiveAtPlayhead() })
				mui.Button("复制").Tooltip("克隆当前行到下方 (Ctrl+D)").Style(StyleFlatBtn).OnClick(func() { store.DuplicateActiveEvent() })
				VSep()
				mui.Button("确认并继续").Tooltip("确认并编辑下一行  Ctrl+Enter").Style(StyleAccentBtn).OnClick(func() { store.CommitAndNextLine() })
			})
		})
		HairlineH()

		// Direct inline metadata bar: Style, Start/End timestamps, Actor, and Layer (zero modal hunting!)
		mui.Row().Style(
			s.Width(s.Fill),
			s.Height(36),
			s.Shrink(0),
			s.Background(ColCanvas),
			s.PaddingX(14),
			s.Align(s.Center),
			s.Gap(6),
		).Children(func() {
			mui.DynamicOn(store.DocVersion.Get, func(_ int) {
				mui.Select(store.EditStyle, store.StyleNameList()).Label("行样式").Style(s.Width(110), s.MinWidth(78), s.MaxWidth(110)).OnChange(func() {
					store.SetActiveLineStyle(store.EditStyle.Peek())
				})
			})
			mui.Text("起").Style(s.FontSize(11), s.TextColor(ColTextMuted))
			mui.TextInput(store.EditStartStr).
				Tooltip("开始时间（输入后回车或失焦生效）").
				Style(StyleMonoInput, s.Width(88), s.Shrink(0), s.PaddingX(5), s.PaddingY(3)).
				OnFocusLeave(func() { _ = store.CommitActiveLineTimes(store.EditStartStr.Peek(), store.EditEndStr.Peek()) }).
				OnKey(func(ev mui.KeyEvent) bool {
					if ev.Key == mui.KeyEnter {
						_ = store.CommitActiveLineTimes(store.EditStartStr.Peek(), store.EditEndStr.Peek())
						return true
					}
					return false
				})
			mui.Text("止").Style(s.FontSize(11), s.TextColor(ColTextMuted))
			mui.TextInput(store.EditEndStr).
				Tooltip("结束时间（输入后回车或失焦生效）").
				Style(StyleMonoInput, s.Width(88), s.Shrink(0), s.PaddingX(5), s.PaddingY(3)).
				OnFocusLeave(func() { _ = store.CommitActiveLineTimes(store.EditStartStr.Peek(), store.EditEndStr.Peek()) }).
				OnKey(func(ev mui.KeyEvent) bool {
					if ev.Key == mui.KeyEnter {
						_ = store.CommitActiveLineTimes(store.EditStartStr.Peek(), store.EditEndStr.Peek())
						return true
					}
					return false
				})
			mui.Text("角色").Style(s.Shrink(0), s.FontSize(11), s.TextColor(ColTextMuted))
			mui.TextInput(store.EditActor).
				Placeholder("角色/说话人").
				Style(StyleInput, s.Grow(1), s.MinWidth(70), s.PaddingX(6), s.PaddingY(3)).
				OnFocusLeave(func() { store.SetActiveLineActor(store.EditActor.Peek()) }).
				OnKey(func(ev mui.KeyEvent) bool {
					if ev.Key == mui.KeyEnter {
						store.SetActiveLineActor(store.EditActor.Peek())
						return true
					}
					return false
				})
			mui.Select(store.EditLayer, []string{"L0", "L1", "L2", "L3", "L4", "L5"}).Label("图层").Style(s.Width(72), s.MinWidth(56), s.MaxWidth(72)).OnChange(func() {
				store.SetActiveLineLayer(store.EditLayer.Peek())
			})
		})
		HairlineH()

		// Live 60fps typing preview: every keystroke immediately updates video subtitle + CPS;
		// leaving focus / switching lines / Ctrl+Enter / Ctrl+S commits 1 clean Undo step!
		mui.Watch(store.EditText.Get, func(next, _ string) {
			store.PreviewActiveTextLive(next)
		})

		mui.TextArea(store.EditText).
			Placeholder("输入字幕，Shift+Enter 换行").
			OnFocusLeave(func() { store.FlushActiveEdit() }).
			Style(
				s.Width(s.Fill),
				s.Grow(1),
				s.Shrink(1),
				s.MinHeight(62),
				s.Background(ColCanvas),
				s.BorderWidth(0),
				s.Radius(0),
				s.PaddingX(16),
				s.PaddingY(12),
				s.Font("monospace"),
				s.FontSize(15),
				s.TextColor(ColText),
			)
	})
}

func subtitleGridCard(store *app.Store) {
	initFilterIdx := 0
	switch store.FilterMode.Peek() {
	case "dialogue":
		initFilterIdx = 1
	case "fx":
		initFilterIdx = 2
	case "warn":
		initFilterIdx = 3
	}
	filterIdx := mui.NewSignal(initFilterIdx)
	mui.Watch(filterIdx.Get, func(idx, _ int) {
		modes := []string{"all", "dialogue", "fx", "warn"}
		if idx >= 0 && idx < len(modes) {
			store.FilterMode.Set(modes[idx])
			store.RefreshDerived()
		}
	})

	// Reactively re-sort table whenever user clicks any column header
	mui.Watch(store.TableSort.Get, func(_, _ mui.SortOrder) {
		store.RefreshDerived()
	})

	// Single MemoFunc for instant inline FindBar matches (eliminates duplicate O(N) ToLower scans!)
	findMatches := mui.NewMemoFunc(func() []uint64 {
		_ = store.DocVersion.Get()
		q := strings.ToLower(strings.TrimSpace(store.InlineFindQuery.Get()))
		if q == "" {
			return nil
		}
		var ids []uint64
		for _, row := range store.Rows.Peek() {
			if strings.Contains(strings.ToLower(row.RawText), q) || strings.Contains(strings.ToLower(ass.StripTags(row.RawText)), q) ||
				strings.Contains(strings.ToLower(row.Actor), q) ||
				strings.Contains(strings.ToLower(row.Style), q) {
				ids = append(ids, row.ID)
			}
		}
		return ids
	}, slices.Equal)

	// Jump to matching row in O(1) whenever inline FindBar query or index changes
	mui.Watch(func() findWatchKey {
		return findWatchKey{
			query: store.InlineFindQuery.Get(),
			idx:   store.InlineFindIndex.Get(),
		}
	}, func(_, _ findWatchKey) {
		matches := findMatches.Peek()
		targetIdx := store.InlineFindIndex.Peek()
		if len(matches) == 0 || targetIdx < 0 || targetIdx >= len(matches) {
			return
		}
		id := matches[targetIdx]
		store.SelectedSet.Clear()
		store.SelectedSet.Add(id)
		store.SelectEvent(id)
	})

	mui.Column().Style(StylePane).Children(func() {
		PaneHeader("字幕列表", func() {
			mui.Segmented(filterIdx, "全部", "对白", "特效", "待检查").Label("字幕筛选")
			VSep()
			mui.Button("+ 新行").Tooltip("在当前行后新建一条字幕 (Ctrl+N)").Style(StyleGhostBtn).OnClick(func() {
				store.InsertNewLineAfterActive()
			})
			mui.Button("查找").Tooltip("打开快捷查找栏 (Ctrl+F)").Style(StyleFlatBtn).OnClick(func() {
				store.InlineFindOpen.Update(func(v bool) bool { return !v })
			})
			mui.Button("替换").Tooltip("查找和替换  Ctrl+H").Style(StyleFlatBtn).OnClick(func() {
				store.FindModalOpen.Set(true)
			})
			mui.Button("样式").Tooltip("ASS 样式与颜色管理器").Style(StyleFlatBtn).OnClick(func() {
				store.LoadStyleToEditor(store.StyleSelectedName.Peek())
				store.StyleModalOpen.Set(true)
			})
			mui.Button("属性").Tooltip("分辨率 / 色彩矩阵 / 重采样 / 线性对轴").Style(StyleFlatBtn).OnClick(func() {
				store.LoadScriptPropertiesToEditor()
				store.ScriptModalOpen.Set(true)
			})
			VSep()
			mui.Switch(store.ShowTags, "显示标签").Tooltip("显示字幕中的 ASS 标签")
			mui.Switch(store.ShowTracks, "多轨").Tooltip("拖动字幕调整时间，拖动两端调整时长")
		})

		// Native MyGo inline FindBar (Ctrl+F, Safari/VS Code UX with Enter / Shift+Enter navigation!)
		mui.FindBar(store.InlineFindOpen, store.InlineFindQuery, func() int { return len(findMatches.Get()) }, store.InlineFindIndex)

		mui.Show(store.ShowTracks,
			func() { multiTrackTimelineCanvas(store) },
			func() {
				cols := []mui.TableColumn{
					{ID: "idx", Title: "#", Width: 44, Align: s.Center, Fixed: true, Sortable: true},
					{ID: "start", Title: "开始", Width: 96, Sortable: true},
					{ID: "end", Title: "结束", Width: 96, Sortable: true},
					{ID: "cps", Title: "字/秒", Width: 58, Align: s.Center, Sortable: true},
					{ID: "style", Title: "样式", Width: 104, Sortable: true},
					{ID: "actor", Title: "角色", Width: 92, Sortable: true},
					{ID: "status", Title: "状态", Width: 108, Sortable: true},
					{ID: "text", Title: "字幕内容", Sortable: true},
				}
				// Full MyGo virtualized Table: fixed 34px O(1) virtualization, live column Sort,
				// DragSelect, drag-to-Reorder, double-click OnActivate, and native right-click ContextMenu!
				tbl := mui.Table(store.Rows, func(r app.EventRow) uint64 { return r.ID }, cols, func(row app.EventRow, col int) {
					switch col {
					case 0:
						mui.Textf("%d", row.Index).Style(s.FontSize(12), s.Font("monospace"), s.TextColor(ColTextMuted))
					case 1:
						mui.Text(ass.FormatTimestamp(row.StartMS)).Style(StyleMono)
					case 2:
						mui.Text(ass.FormatTimestamp(row.EndMS)).Style(StyleMono)
					case 3:
						cpsCol := ColTextMuted
						if row.CPS > 20 {
							cpsCol = ColDanger
						} else if row.CPS > 15 {
							cpsCol = ColWarning
						}
						mui.Textf("%.1f", row.CPS).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(cpsCol))
					case 4:
						mui.Text(row.Style).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(ColAccent))
					case 5:
						mui.Text(row.Actor).Style(StyleMuted)
					case 6:
						if row.IsFoldHeader {
							fid := row.FoldID
							lbl := "▼ 折起"
							if row.FoldCollapsed {
								lbl = fmt.Sprintf("▶ 展开(%d)", row.FoldCount)
							}
							mui.Button(lbl).Style(StyleGhostBtn).OnClick(func() { store.ToggleFold(fid) })
						} else if row.HasBDError {
							Pill(row.StatusTag, ColDanger)
						} else if row.HasWarning {
							Pill(row.StatusTag, ColWarning)
						} else if row.IsComment {
							Pill("注释", ColTextMuted)
						} else {
							Pill(row.StatusTag, ColSuccess)
						}
					case 7:
						textCol := ColText
						if row.IsComment {
							textCol = ColTextMuted
						}
						mui.Text(func() string {
							if store.ShowTags.Get() || row.IsFoldHeader {
								return row.RawText
							}
							text := strings.ReplaceAll(ass.StripTags(row.RawText), "\n", "  /  ")
							if strings.TrimSpace(text) == "" && row.RawText != "" {
								return row.RawText
							}
							return text
						}).Style(s.FontSize(13), s.TextColor(textCol))
					}
				}).
					RowHeight(34).
					SelectMany(store.SelectedSet).
					DragSelect().
					Sort(store.TableSort).
					Reorder(func(rows []int, to int) { store.ReorderTableRows(rows, to) }).
					OnActivate(func(row app.EventRow) {
						store.SelectEvent(row.ID)
						store.TogglePlayback()
					}).
					ContextMenu(func(m *mui.Menu) {
						m.Item("播放或暂停").Shortcut(0, mui.KeySpace).OnClick(func() { store.TogglePlayback() })
						m.Item("试听本行").Disabled(store.Audio == nil).OnClick(func() { store.AuditionSnippet("line") })
						m.Item("按指针切分行").Shortcut(mui.Cmd, mui.KeyB).OnClick(func() { store.SplitActiveAtPlayhead() })
						m.Item("复制当前行").Shortcut(mui.Cmd, mui.KeyD).OnClick(func() { store.DuplicateActiveEvent() })
						m.Item("合并选中多行").OnClick(func() { store.JoinSelectedLines(false) })
						m.Separator()
						m.Item("切换注释 / 对白").Shortcut(mui.Cmd, mui.KeySlash).OnClick(func() { store.ToggleCommentSelected() })
						m.Item("折叠选中行").OnClick(func() { store.FoldSelectedLines("") })
						m.Item("批量时间偏移").Shortcut(mui.Cmd, mui.KeyI).OnClick(func() { store.ShiftModalOpen.Set(true) })
						m.Item("打开翻译助手").OnClick(func() { store.OpenTranslationAssistant() })
						m.Separator()
						m.Item("添加柔光").OnClick(func() { store.ApplyNativeFX("glow") })
						m.Item("删除选中行").Danger().OnClick(func() { store.DeleteSelectedEvents() })
					}).
					Style(s.Width(s.Fill), s.Grow(1), s.BorderWidth(0), s.Radius(0))
				_ = tbl

				// Deterministic selection sync: fires on EVERY selection change including 1-row -> 1-row clicks!
				mui.WatchFunc(func() []uint64 {
					keys := store.SelectedSet.Keys()
					slices.Sort(keys)
					return keys
				}, func(next, prev []uint64) {
					if len(next) == 0 {
						return
					}
					cur := store.SelectedID.Peek()
					// Prefer newly added ID not present in prev
					prevSet := make(map[uint64]bool, len(prev))
					for _, id := range prev {
						prevSet[id] = true
					}
					var primary uint64
					for _, id := range next {
						if !prevSet[id] {
							primary = id
							break
						}
					}
					if primary == 0 {
						if slices.Contains(next, cur) {
							return
						}
						primary = next[0]
					}
					if primary != 0 && primary != cur {
						store.SelectEvent(primary)
					}
				}, slices.Equal)
			},
		)
	})
}

func multiTrackTimelineCanvas(store *app.Store) {
	trackCanvas := mui.Box().Style(
		s.Width(s.Fill),
		s.Grow(1),
		s.Background(ColWaveCanvas),
		s.Cursor(s.CursorPointer),
		s.Overflow(s.Clip),
	)
	var lastRect mui.Rect
	const gutterW float32 = 40
	const rulerH float32 = 24
	const laneH float32 = 28
	const laneGap float32 = 8
	const padRight float32 = 16

	rulerTextStyle := s.Of(s.FontSize(10), s.Font("monospace"))
	laneTextStyle := s.Of(s.FontSize(10), s.Font("monospace"), s.FontWeight(s.Semibold))
	clipTextStyle := s.Of(s.FontSize(11))

	formatRulerTC := func(ms int64) string {
		sec := ms / 1000
		return fmt.Sprintf("%d:%02d", sec/60, sec%60)
	}

	trackCanvas.Draw(func(p *mui.Painter, r mui.Rect) {
		lastRect = r
		dur := float64(max(int64(1), store.Audio.DurationMS()))
		innerW := max(float32(10), r.W-gutterW-padRight)
		msToX := func(ms int64) float32 {
			return r.X + gutterW + float32(float64(ms)/dur)*innerW
		}

		// Top Premiere-style timecode ruler strip
		p.Fill(mui.Rect{X: r.X, Y: r.Y, W: r.W, H: rulerH}, ColSidebar, 0)
		p.Line(r.X, r.Y+rulerH, r.X+r.W, r.Y+rulerH, 1, ColBorder)
		stepMS := int64(2000)
		if dur > 60000 {
			stepMS = 10000
		} else if dur > 25000 {
			stepMS = 5000
		}
		for t := int64(0); float64(t) <= dur; t += stepMS {
			tx := msToX(t)
			p.Line(tx, r.Y+rulerH-8, tx, r.Y+rulerH, 1, ColBorderStrong)
			p.Line(tx, r.Y+rulerH, tx, r.Y+r.H, 1, ColBorder.Alpha(0.35))
			if tx+34 < r.X+r.W {
				tl := p.ShapeText(formatRulerTC(t), rulerTextStyle, 44)
				p.Text(tl, tx+3, r.Y+5, ColTextMuted)
			}
		}

		// Left track-header gutter (L0..L4)
		p.Fill(mui.Rect{X: r.X, Y: r.Y + rulerH, W: gutterW, H: r.H - rulerH}, ColSidebar, 0)
		p.Line(r.X+gutterW, r.Y, r.X+gutterW, r.Y+r.H, 1, ColBorder)

		// Subtle horizontal track lanes (L0..L4) + lane badges
		for lane := 0; lane < 5; lane++ {
			ly := r.Y + rulerH + 8 + float32(lane)*(laneH+laneGap)
			if lane%2 == 1 {
				p.Fill(mui.Rect{X: r.X + gutterW, Y: ly - 3, W: r.W - gutterW, H: laneH + 6}, ColCanvas.Alpha(0.55), 0)
			}
			p.Line(r.X, ly+laneH+3, r.X+r.W, ly+laneH+3, 1, ColBorder.Alpha(0.45))
			ll := p.ShapeText(fmt.Sprintf("L%d", lane), laneTextStyle, gutterW-6)
			p.Text(ll, r.X+11, ly+7, ColTextMuted)
		}

		// Semantic color-coded subtitle clips with readable text labels
		rows := store.Rows.Peek()
		selID := store.SelectedID.Peek()
		p.Clip(mui.Rect{X: r.X + gutterW, Y: r.Y + rulerH, W: r.W - gutterW, H: r.H - rulerH}, 0, func() {
			for _, row := range rows {
				lane := row.Layer
				if lane < 0 {
					lane = 0
				}
				if lane > 4 {
					lane = 4
				}
				y := r.Y + rulerH + 8 + float32(lane)*(laneH+laneGap)
				x0 := msToX(row.StartMS)
				x1 := msToX(row.EndMS)
				w := max(float32(20), x1-x0)

				border := ColAccent
				fill := ColAccent.Alpha(0.14)
				if row.HasBDError {
					border = ColDanger
					fill = ColDanger.Alpha(0.18)
				} else if strings.HasPrefix(row.Style, "Secondary_") || strings.Contains(row.Style, "Foreign") {
					border = ColWarning
					fill = ColWarning.Alpha(0.18)
				} else if strings.Contains(row.Style, "Sign") || strings.Contains(row.Style, "FX") || row.Style == "ASR_Track" {
					border = ColPurple
					fill = ColPurple.Alpha(0.16)
				} else if strings.Contains(row.Style, "Kara") {
					border = ColSuccess
					fill = ColSuccess.Alpha(0.16)
				}
				box := mui.Rect{X: x0, Y: y, W: w, H: laneH}
				p.Fill(box, fill, 5)
				// Left & right subtle trim edge bars
				p.Fill(mui.Rect{X: x0, Y: y, W: 3, H: laneH}, border, 2)
				strokeW := float32(1)
				if row.ID == selID {
					strokeW = 2.0
					p.Fill(box, border.Alpha(0.12), 5)
					p.Fill(mui.Rect{X: x0 + w - 3, Y: y, W: 3, H: laneH}, border, 2)
				}
				p.Border(box, border, strokeW, 5)

				// Readable clip subtitle text neatly clipped to clip width
				if w > 34 {
					label := strings.TrimSpace(ass.StripTags(row.RawText))
					if label == "" {
						label = row.Style
					}
					textRect := mui.Rect{X: x0 + 7, Y: y + 4, W: w - 12, H: laneH - 8}
					p.Clip(textRect, 0, func() {
						tl := p.ShapeText(label, clipTextStyle, w*2)
						p.Text(tl, x0+7, y+6, ColText)
					})
				}
			}
		})

		// Live Playhead vertical indicator + top diamond marker
		px := msToX(store.CurrentMS.Peek())
		if px >= r.X+gutterW {
			p.Line(px, r.Y+6, px, r.Y+r.H, 1.8, ColDanger)
			p.Fill(mui.Rect{X: px - 5, Y: r.Y + 4, W: 10, H: 10}, ColDanger, 5)
		}
	})

	// Interactive Premiere gestures: ruler scrub, clip slide, left/right edge trim (coalesced Undo!)
	type nleDragMode int
	const (
		nleNone nleDragMode = iota
		nleScrub
		nleSlide
		nleTrimLeft
		nleTrimRight
	)
	var dragMode nleDragMode
	var dragEventID uint64
	var dragPressMS int64
	var dragOrigStart, dragOrigEnd int64

	xToMS := func(x float32) int64 {
		dur := float64(max(int64(1), store.Audio.DurationMS()))
		innerW := max(float32(10), lastRect.W-gutterW-padRight)
		frac := float64(x-gutterW) / float64(innerW)
		if frac < 0 {
			frac = 0
		}
		if frac > 1 {
			frac = 1
		}
		return int64(frac * dur)
	}

	trackCanvas.OnPointer(func(ev mui.PointerEvent) {
		if store.Audio == nil || store.Audio.DurationMS() <= 0 || lastRect.W <= gutterW+20 {
			return
		}
		dur := float64(max(int64(1), store.Audio.DurationMS()))
		innerW := max(float32(10), lastRect.W-gutterW-padRight)
		msToLocalX := func(ms int64) float32 {
			return gutterW + float32(float64(ms)/dur)*innerW
		}

		switch ev.Kind {
		case mui.PointerPress:
			if ev.Button != 0 {
				return
			}
			clickMS := xToMS(ev.X)
			if ev.Y <= rulerH || ev.X < gutterW {
				dragMode = nleScrub
				store.CurrentMS.Set(clickMS)
				store.RefreshVideoFrame()
				return
			}
			// Hit-test subtitle clips in the clicked lane
			lane := int((ev.Y - rulerH - 8) / (laneH + laneGap))
			for _, row := range store.Rows.Peek() {
				rl := row.Layer
				if rl < 0 {
					rl = 0
				}
				if rl > 4 {
					rl = 4
				}
				if rl != lane {
					continue
				}
				x0 := msToLocalX(row.StartMS)
				x1 := max(x0+20, msToLocalX(row.EndMS))
				if ev.X >= x0-4 && ev.X <= x1+4 {
					store.SelectedSet.Clear()
					store.SelectedSet.Add(row.ID)
					store.SelectEvent(row.ID)
					dragEventID = row.ID
					dragPressMS = clickMS
					dragOrigStart, dragOrigEnd = row.StartMS, row.EndMS
					if ev.X <= x0+8 {
						dragMode = nleTrimLeft
					} else if ev.X >= x1-8 {
						dragMode = nleTrimRight
					} else {
						dragMode = nleSlide
					}
					return
				}
			}
			dragMode = nleScrub
			store.CurrentMS.Set(clickMS)
			store.RefreshVideoFrame()

		case mui.PointerMove:
			if dragMode == nleNone {
				return
			}
			curMS := xToMS(ev.X)
			switch dragMode {
			case nleScrub:
				store.CurrentMS.Set(curMS)
				store.RefreshVideoFrame()
			case nleSlide:
				delta := curMS - dragPressMS
				store.PreviewEventRange(dragEventID, dragOrigStart+delta, dragOrigEnd+delta)
				store.CurrentMS.Set(max(int64(0), dragOrigStart+delta))
				store.RefreshVideoFrame()
			case nleTrimLeft:
				ns := min(dragOrigEnd-100, curMS)
				store.PreviewEventRange(dragEventID, ns, dragOrigEnd)
				store.CurrentMS.Set(ns)
				store.RefreshVideoFrame()
			case nleTrimRight:
				ne := max(dragOrigStart+100, curMS)
				store.PreviewEventRange(dragEventID, dragOrigStart, ne)
				store.CurrentMS.Set(ne)
				store.RefreshVideoFrame()
			}

		case mui.PointerRelease:
			switch dragMode {
			case nleSlide:
				store.CommitEventRange(dragEventID, dragOrigStart, dragOrigEnd, "时间轴平移字幕")
			case nleTrimLeft:
				store.CommitEventRange(dragEventID, dragOrigStart, dragOrigEnd, "裁剪字幕起点")
			case nleTrimRight:
				store.CommitEventRange(dragEventID, dragOrigStart, dragOrigEnd, "裁剪字幕终点")
			}
			dragMode = nleNone
			dragEventID = 0
		}
	})

	type trackWatchKey struct {
		docVer int
		ms     int64
		selID  uint64
	}
	mui.Watch(func() trackWatchKey {
		return trackWatchKey{store.DocVersion.Get(), store.CurrentMS.Get(), store.SelectedID.Get()}
	}, func(_, _ trackWatchKey) { trackCanvas.Repaint() })
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
