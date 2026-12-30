// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/ai"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/fx"
	"github.com/subforge/subforge/internal/media"
	"github.com/subforge/subforge/internal/pgs"
)

// ActiveTargetIDs returns all multi-selected row IDs (or the single SelectedID if set is empty).
func (s *Store) ActiveTargetIDs() map[uint64]bool {
	keys := s.SelectedSet.PeekKeys()
	out := make(map[uint64]bool, max(1, len(keys)))
	for _, k := range keys {
		out[k] = true
	}
	if len(out) == 0 {
		if id := s.SelectedID.Peek(); id != 0 {
			out[id] = true
		}
	}
	return out
}

// BatchShiftSelected shifts all multi-selected rows by deltaMS in one undoable transaction.
func (s *Store) BatchShiftSelected(deltaMS int64) int {
	sel := s.ActiveTargetIDs()
	moved := 0
	_ = s.History.Commit(s.Doc, fmt.Sprintf("批量平移 %+dms", deltaMS), func(d *ass.Document) error {
		for _, ev := range d.Events {
			if !sel[ev.ID] {
				continue
			}
			ev.StartMS = max(int64(0), ev.StartMS+deltaMS)
			ev.EndMS = max(ev.StartMS+80, ev.EndMS+deltaMS)
			moved++
		}
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("已批量平移 %d 行字幕 (%+dms)", moved, deltaMS))
	return moved
}

// 只在界面线程复制文档，播放线程持有只读快照。
func (s *Store) publishPlaybackDoc() {
	if !s.IsPlaying.Peek() {
		return
	}
	snap := s.Doc.Clone()
	s.mu.Lock()
	s.playbackDoc = snap
	s.mu.Unlock()
}

// TogglePlayback starts or stops real-time A/V synced playback using persistent VideoStream + mygo/audio.
func (s *Store) TogglePlayback() {
	if s.IsPlaying.Peek() {
		s.StopPlayback()
		return
	}
	s.StartPlayback()
}

func (s *Store) StartPlayback() {
	s.StopPlayback()
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.playGen++
	gen := s.playGen
	s.playCancel = cancel
	s.mu.Unlock()
	s.IsPlaying.Set(true)
	s.publishPlaybackDoc()
	video := s.Video

	startMS := s.CurrentMS.Peek()
	meta := s.Video.Meta()
	startFrame := meta.FrameIndexAt(startMS)
	go func(sessionGen uint64) {
		defer func() {
			s.mu.Lock()
			isCurrent := s.playGen == sessionGen
			var plToClose *audio.Player
			if isCurrent {
				plToClose = s.activeAudioPlayer
				s.activeAudioPlayer = nil
			}
			s.mu.Unlock()
			if plToClose != nil {
				plToClose.Close()
			}
			if isCurrent {
				s.DispatchUI(func() {
					if ctx.Err() == nil {
						s.IsPlaying.Set(false)
					}
				})
			}
		}()
		stream, err := video.OpenStreamContext(ctx, startFrame)
		if err != nil {
			s.DispatchUI(func() {
				if ctx.Err() == nil {
					s.Notify("无法开始播放 · " + err.Error())
				}
			})
			return
		}
		defer stream.Close()

		// 首帧就绪后启动音频。用绝对时间调度，避免变帧率视频随播放时间漂移。
		origin := make(chan time.Time, 1)
		s.DispatchUI(func() {
			if ctx.Err() != nil {
				return
			}
			s.VideoInfoSummary.Set(s.formatEffectiveVideoSummary())
			s.playAudioFrom(startMS)
			origin <- time.Now()
		})
		var playOrigin time.Time
		select {
		case <-ctx.Done():
			return
		case playOrigin = <-origin:
		}
		timer := time.NewTimer(0)
		defer timer.Stop()
		for ctx.Err() == nil {
			fr, err := stream.NextFrame()
			if err != nil || fr == nil {
				return
			}
			nowMS := startMS + time.Since(playOrigin).Milliseconds()
			m := video.Meta()
			if fr.FrameIndex+1 < m.FrameCount && m.TimeAtFrame(fr.FrameIndex+1) <= nowMS {
				continue
			}
			if delay := time.Until(playOrigin.Add(time.Duration(fr.PTSMS-startMS) * time.Millisecond)); delay > 0 {
				timer.Reset(delay)
				select {
				case <-ctx.Done():
					return
				case <-timer.C:
				}
			}
			var rgba []byte
			if s.Renderer != nil && s.SubBitmap != nil {
				s.mu.Lock()
				snap := s.playbackDoc
				current := s.playGen == sessionGen
				s.mu.Unlock()
				if !current {
					return
				}
				if buf, rerr := s.Renderer.RenderCanvasRGBA(snap, fr.PTSMS, fr.Width, fr.Height); rerr == nil {
					rgba = buf
				}
			}
			frame := fr
			subPix := rgba
			s.DispatchUI(func() {
				if ctx.Err() != nil {
					return
				}
				s.lastYUV = frame
				s.lastVideoFrame = frame.FrameIndex
				s.CurrentMS.Set(frame.PTSMS)
				s.VideoBitmap.UpdateYUV(&ui.YUVImage{
					Format:  ui.I420,
					Width:   frame.Width,
					Height:  frame.Height,
					Planes:  [3][]byte{frame.Y, frame.U, frame.V},
					Strides: [3]int{frame.StrideY, frame.StrideUV, frame.StrideUV},
					Matrix:  ui.BT709,
				})
				if subPix != nil && s.SubBitmap != nil {
					s.SubBitmap.Update(&image.RGBA{
						Pix:    subPix,
						Stride: frame.Width * 4,
						Rect:   image.Rect(0, 0, frame.Width, frame.Height),
					})
				}
			})
		}
	}(gen)
}

func (s *Store) playAudioFrom(startMS int64) {
	if s.Audio != nil && startMS < s.Audio.DurationMS() {
		dec := media.NewSegmentPCMDecoder(s.Audio, startMS, s.Audio.DurationMS())
		pl := audio.NewPlayer(dec)
		s.mu.Lock()
		if s.activeAudioPlayer != nil {
			s.activeAudioPlayer.Close()
		}
		s.activeAudioPlayer = pl
		s.mu.Unlock()
		pl.Play()
	}
}

func (s *Store) StopPlayback() {
	s.mu.Lock()
	s.playGen++
	cancel := s.playCancel
	s.playCancel = nil
	pl := s.activeAudioPlayer
	s.activeAudioPlayer = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if pl != nil {
		pl.Close()
	}
	s.IsPlaying.Set(false)
}

// ZoomWaveform scales the waveform/spectrogram horizontal zoom factor within [1.0, 32.0].
func (s *Store) ZoomWaveform(factor float64) {
	z := s.WaveZoom.Peek()
	if z < 1.0 {
		z = 1.0
	}
	z *= factor
	if z < 1.0 {
		z = 1.0
	}
	if z > 32.0 {
		z = 32.0
	}
	s.WaveZoom.Set(z)
}

// ResetWaveformZoom resets the waveform viewport back to 1× full overview.
func (s *Store) ResetWaveformZoom() {
	s.WaveZoom.Set(1.0)
}

// AdjustKaraokeSyllableBoundary snaps the active line's nearest \k/\kf/\ko syllable divider to targetMS.
func (s *Store) AdjustKaraokeSyllableBoundary(targetMS int64) bool {
	s.FlushActiveEdit()
	id := s.SelectedID.Peek()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil {
		return false
	}
	updated, idx, ok := ass.AdjustKaraokeBoundary(ev.RawText, ev.StartMS, ev.EndMS, targetMS)
	if !ok || updated == ev.RawText {
		return false
	}
	_ = s.History.Commit(s.Doc, "调整卡拉OK音节K轴", func(d *ass.Document) error {
		if _, target := d.FindEventByID(id); target != nil {
			target.RawText = updated
		}
		return nil
	})
	s.EditText.Set(updated)
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("第 %d 个音节 · %s", idx+1, ass.FormatTimestamp(targetMS)))
	return true
}

// RunFindReplace executes scope-aware regex Find & Replace in an undoable transaction.
func (s *Store) RunFindReplace() (int, int, error) {
	q := s.FindQuery.Peek()
	if q == "" {
		return 0, 0, nil
	}
	s.FlushActiveEdit()
	var changed, count int
	var rerr error
	_ = s.History.Commit(s.Doc, "查找替换: "+q, func(d *ass.Document) error {
		changed, count, rerr = ass.FindReplace(d, ass.FindReplaceOptions{
			Pattern:     q,
			Replacement: s.FindReplacement.Peek(),
			UseRegex:    s.FindRegex.Peek(),
			Scope:       ass.FindReplaceScope(s.FindScope.Peek()),
		})
		if rerr == nil && changed == 0 {
			return fmt.Errorf("没有匹配的字幕")
		}
		return rerr
	})
	if rerr == nil && changed == 0 {
		s.Notify("没有匹配的字幕")
		return 0, 0, nil
	}
	if rerr != nil {
		s.Notify("正则错误: " + rerr.Error())
		return 0, 0, rerr
	}
	if _, ev := s.Doc.FindEventByID(s.SelectedID.Peek()); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("已替换 %d 行中的 %d 处文字", changed, count))
	return changed, count, nil
}

// LoadStyleToEditor loads the named ASS Style into the Style Manager signals.
func (s *Store) LoadStyleToEditor(name string) {
	st := s.Doc.FindStyle(name)
	s.StyleSelectedName.Set(st.Name)
	s.StyleFontName.Set(st.Fontname)
	s.StyleFontSize.Set(st.Fontsize)
	s.StyleOutline.Set(st.Outline)
	s.StyleShadow.Set(st.Shadow)
	s.StyleAlignment.Set(st.Alignment)
	s.StyleBold.Set(st.Bold != 0)
	s.StyleItalic.Set(st.Italic != 0)
	s.StyleBorderStyle.Set(st.BorderStyle)
	s.StyleEncoding.Set(st.Encoding)
	s.StylePrimaryColor.Set(st.PrimaryColour)
	s.StyleOutlineColor.Set(st.OutlineColour)
	s.StylePrimaryCol.Set(ASSColorToStyle(st.PrimaryColour))
	s.StyleOutlineCol.Set(ASSColorToStyle(st.OutlineColour))
	s.StyleScaleX.Set(st.ScaleX)
	s.StyleScaleY.Set(st.ScaleY)
	s.StyleSpacing.Set(st.Spacing)
}

func boolToASSFlag(b bool) int {
	if b {
		return -1
	}
	return 0
}

// SaveStyleFromEditor writes Style Manager edits back into the ASS Document inside an Undo transaction.
func (s *Store) SaveStyleFromEditor() {
	name := s.StyleSelectedName.Peek()
	applyFields := func(dst *ass.Style) {
		dst.Fontname = s.StyleFontName.Peek()
		dst.Fontsize = s.StyleFontSize.Peek()
		dst.Outline = s.StyleOutline.Peek()
		dst.Shadow = s.StyleShadow.Peek()
		dst.Alignment = s.StyleAlignment.Peek()
		dst.Bold = boolToASSFlag(s.StyleBold.Peek())
		dst.Italic = boolToASSFlag(s.StyleItalic.Peek())
		dst.BorderStyle = s.StyleBorderStyle.Peek()
		dst.Encoding = s.StyleEncoding.Peek()
		if c := strings.TrimSpace(s.StylePrimaryColor.Peek()); c != "" {
			dst.PrimaryColour = c
		}
		if c := strings.TrimSpace(s.StyleOutlineColor.Peek()); c != "" {
			dst.OutlineColour = c
		}
		if sx := s.StyleScaleX.Peek(); sx > 0 {
			dst.ScaleX = sx
		}
		if sy := s.StyleScaleY.Peek(); sy > 0 {
			dst.ScaleY = sy
		}
		dst.Spacing = s.StyleSpacing.Peek()
	}
	_ = s.History.Commit(s.Doc, "更新样式: "+name, func(d *ass.Document) error {
		for i := range d.Styles {
			if d.Styles[i].Name == name {
				applyFields(&d.Styles[i])
				return nil
			}
		}
		st := ass.DefaultStyle()
		st.Name = name
		applyFields(&st)
		d.Styles = append(d.Styles, st)
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify("已更新样式 · " + name)
}

// CommitQuadPerspective solves 3D ASS perspective tags from the 4 interactive canvas handles.
func (s *Store) CommitQuadPerspective() {
	id := s.SelectedID.Peek()
	w, h := s.Doc.PlayRes()
	res := fx.QuadToPerspective(s.QuadCorners, float64(w), float64(h))
	_ = s.History.Commit(s.Doc, "四角透视变形", func(d *ass.Document) error {
		if _, ev := d.FindEventByID(id); ev != nil {
			ev.RawText = res.ApplyTo(ev.RawText)
		}
		return nil
	})
	if _, ev := s.Doc.FindEventByID(id); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify("已应用四角透视")
}

// CommitClipRect writes the interactive \clip(x1,y1,x2,y2) rectangle to the active line.
func (s *Store) CommitClipRect() {
	id := s.SelectedID.Peek()
	x1, y1, x2, y2 := s.ClipRect[0], s.ClipRect[1], s.ClipRect[2], s.ClipRect[3]
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	clipVal := fmt.Sprintf("(%.0f,%.0f,%.0f,%.0f)", x1, y1, x2, y2)
	_ = s.History.Commit(s.Doc, "更新 \\clip 遮罩", func(d *ass.Document) error {
		if _, ev := d.FindEventByID(id); ev != nil {
			ev.RawText = ass.SetOrReplaceTag(ev.RawText, "clip", clipVal)
		}
		return nil
	})
	if _, ev := s.Doc.FindEventByID(id); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify("已应用遮罩 · %d 个点 · %s" + clipVal)
}

// InspectExternalSUP reverse-parses an external .sup file and displays Scenarist compliance results.
func (s *Store) InspectExternalSUP(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	insp, err := pgs.InspectSUP(f, s.CurrentPGOptions(false))
	if err != nil {
		return err
	}
	s.setMasteringReport(nil, insp.Report, s.CurrentPGOptions(false))
	s.SUPInspectSummary.Set(fmt.Sprintf("%s · %d×%d · %d 次画面更新", filepath.Base(path), insp.CanvasWidth, insp.CanvasHeight, insp.TotalDisplaySets))
	s.ActiveTab.Set(2)
	s.Notify("已检查蓝光字幕 · " + filepath.Base(path))
	return nil
}

// HandleDroppedPath routes dragged-and-dropped files (.ass/.srt/.lrc, .mkv/.mp4/.m2ts, .sup) automatically.
func (s *Store) HandleDroppedPath(path string) error {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ass", ".ssa", ".srt", ".vtt", ".lrc":
		return s.OpenSubtitleFile(path)
	case ".sup", ".pgs":
		return s.InspectExternalSUP(path)
	case ".mkv", ".mp4", ".mov", ".m2ts", ".ts", ".webm", ".avi":
		if s.hasUI() {
			s.loadVideo(path)
			return nil
		}
		return s.OpenVideoFile(path, media.HWAccelAuto)
	default:
		return fmt.Errorf("不支持的文件格式: %s", filepath.Ext(path))
	}
}

// TriggerAutosave writes an atomic crash-recovery snapshot of the current project.
func (s *Store) TriggerAutosave() (string, error) {
	if s.Autosave == nil {
		return "", nil
	}
	return s.Autosave.SaveSnapshot(s.Doc, s.ProjectTitle.Peek())
}

func (s *Store) RunVLMSignTypeset() {
	s.FlushActiveEdit()
	doc, video, version := s.Doc, s.Video, s.Doc.Version
	w, h := doc.PlayRes()
	ms := s.CurrentMS.Peek()
	fi := video.Meta().FrameIndexAt(ms)
	cfg := ai.CopilotConfig{
		Endpoint: s.CopilotEndpoint.Peek(),
		Model:    s.CopilotModel.Peek(),
		APIKey:   s.CopilotAPIKey.Peek(),
	}
	go func() {
		frame, err := video.DecodeFrame(fi)
		if err != nil {
			s.DispatchUI(func() { s.Notify(err.Error()) })
			return
		}
		signs, err := ai.GenerateSignsFromYUV(context.Background(), frame, w, h, ms, ms+3000, cfg)
		if err != nil {
			msg := "无法识别画面文字 · " + err.Error()
			s.DispatchUI(func() { s.Notify(msg) })
			return
		}
		s.DispatchUI(func() {
			if s.Doc != doc || s.Video != video || doc.Version != version {
				s.Notify("工程已改变，未写入识别结果")
				return
			}
			if len(signs) == 0 {
				s.Notify("未识别到屏幕文字")
				return
			}
			_ = s.History.Commit(doc, "识别屏幕文字", func(d *ass.Document) error {
				for _, sign := range signs {
					sign.ID = ass.NewEventID()
				}
				d.Events = append(d.Events, signs...)
				return nil
			})
			s.RefreshDerived()
			s.RefreshVideoFrame()
			s.Notify(fmt.Sprintf("已识别 %d 处画面文字", len(signs)))
		})
	}()
}

func (s *Store) RunLLMPolishSelected() {
	s.FlushActiveEdit()
	doc, version := s.Doc, s.Doc.Version
	sel := s.ActiveTargetIDs()
	var targets []*ass.Event
	for _, ev := range s.Doc.Events {
		if sel[ev.ID] && !ev.IsComment {
			targets = append(targets, ev.Clone())
		}
	}
	if len(targets) == 0 {
		s.Notify("请先选择对白")
		return
	}
	prompt := s.ASRContextPrompt.Peek()
	cfg := ai.CopilotConfig{
		Endpoint: s.CopilotEndpoint.Peek(),
		Model:    s.CopilotModel.Peek(),
		APIKey:   s.CopilotAPIKey.Peek(),
	}
	go func() {
		polished, err := ai.PolishSubtitles(context.Background(), targets, prompt, 18.0, cfg)
		if err != nil {
			msg := "AI 润色失败: " + err.Error()
			s.DispatchUI(func() { s.Notify(msg) })
			return
		}
		s.DispatchUI(func() {
			if s.Doc != doc || doc.Version != version {
				s.Notify("字幕已改变，未覆盖本地编辑")
				return
			}
			allowed := map[uint64]string{}
			for _, ev := range targets {
				allowed[ev.ID] = ev.RawText
			}
			updated := 0
			_ = s.History.Commit(s.Doc, "AI 语义润色与 CPS 优化", func(d *ass.Document) error {
				for _, p := range polished {
					original, ok := allowed[p.ID]
					if _, ev := d.FindEventByID(p.ID); ok && ev != nil && ev.RawText == original && p.Text != "" {
						delete(allowed, p.ID)
						ev.RawText = p.Text
						updated++
					}
				}
				return nil
			})
			if _, ev := s.Doc.FindEventByID(s.SelectedID.Peek()); ev != nil {
				s.EditText.Set(ev.RawText)
			}
			s.RefreshDerived()
			s.RefreshVideoFrame()
			s.Notify(fmt.Sprintf("已润色 %d 行字幕", updated))
		})
	}()
}
