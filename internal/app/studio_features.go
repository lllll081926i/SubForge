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
	s.Notify(fmt.Sprintf("✓ 已批量平移 %d 行字幕 (%+dms)", moved, deltaMS))
	return moved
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

	startMS := s.CurrentMS.Peek()
	meta := s.Video.Meta()
	startFrame := meta.FrameIndexAt(startMS)
	fps := meta.FPS()
	if fps <= 0 {
		fps = 23.976
	}
	frameDur := time.Duration(float64(time.Second) / fps)

	// Start synced PCM audio from startMS (guarded by s.mu)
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

	playOrigin := time.Now()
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
				s.DispatchUI(func() { s.IsPlaying.Set(false) })
			}
		}()
		stream, err := s.Video.OpenStream(startFrame)
		if err != nil {
			msg := "实时播放启动失败: " + err.Error()
			s.DispatchUI(func() { s.Notify(msg) })
			return
		}
		defer stream.Close()

		ticker := time.NewTicker(frameDur)
		defer ticker.Stop()

		var cachedSnap *ass.Document
		var cachedVer uint64
		frameMS := int64(float64(1000.0) / fps)
		if frameMS < 16 {
			frameMS = 16
		}

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				fr, ferr := stream.NextFrame()
				if ferr != nil || fr == nil {
					return
				}
				// Wall-clock A/V sync: if video decoding lags behind audio clock by >2 frames,
				// fast-forward up to 4 frames to keep subtitles and picture tightly locked to audio.
				targetMS := startMS + time.Since(playOrigin).Milliseconds()
				for skips := 0; skips < 4 && fr.PTSMS+frameMS*2 < targetMS; skips++ {
					nextFr, nerr := stream.NextFrame()
					if nerr != nil || nextFr == nil {
						break
					}
					fr = nextFr
				}
				var rgba []byte
				if s.Renderer != nil && s.SubBitmap != nil {
					// Only clone Doc when its Version actually changed (0 clones/sec during playback!)
					s.mu.Lock()
					curVer := s.Doc.Version
					if cachedSnap == nil || curVer != cachedVer {
						cachedSnap = s.Doc.Clone()
						cachedVer = curVer
					}
					snap := cachedSnap
					s.mu.Unlock()
					if buf, rerr := s.Renderer.RenderCanvasRGBA(snap, fr.PTSMS, fr.Width, fr.Height); rerr == nil {
						rgba = buf
					}
				}
				frame := fr
				subPix := rgba
				s.DispatchUI(func() {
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
		}
	}(gen)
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
	s.Notify(fmt.Sprintf("🎤 已调整第 %d 音节分界点 → %s", idx+1, ass.FormatTimestamp(targetMS)))
	return true
}

// RunFindReplace executes scope-aware regex Find & Replace in an undoable transaction.
func (s *Store) RunFindReplace() (int, int, error) {
	q := s.FindQuery.Peek()
	if q == "" {
		return 0, 0, nil
	}
	var changed, count int
	var rerr error
	_ = s.History.Commit(s.Doc, "查找替换: "+q, func(d *ass.Document) error {
		changed, count, rerr = ass.FindReplace(d, ass.FindReplaceOptions{
			Pattern:     q,
			Replacement: s.FindReplacement.Peek(),
			UseRegex:    s.FindRegex.Peek(),
			Scope:       ass.FindReplaceScope(s.FindScope.Peek()),
		})
		return rerr
	})
	if rerr != nil {
		s.Notify("正则错误: " + rerr.Error())
		return 0, 0, rerr
	}
	if _, ev := s.Doc.FindEventByID(s.SelectedID.Peek()); ev != nil {
		s.EditText.Set(ev.RawText)
	}
	s.RefreshDerived()
	s.RefreshVideoFrame()
	s.Notify(fmt.Sprintf("✓ 查找替换完成：%d 行 / %d 处匹配已更新", changed, count))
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
	s.Notify("✓ 样式已更新: " + name)
}

// CommitQuadPerspective solves 3D ASS perspective tags from the 4 interactive canvas handles.
func (s *Store) CommitQuadPerspective() {
	id := s.SelectedID.Peek()
	res := fx.QuadToPerspective(s.QuadCorners, 1920, 1080)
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
	s.Notify(fmt.Sprintf("✓ 四角透视已更新: \\pos(%.0f,%.0f) \\frx%.1f \\fry%.1f \\frz%.1f", res.PosX, res.PosY, res.FRX, res.FRY, res.FRZ))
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
	s.Notify("✓ 矢量蒙版已更新: \\clip" + clipVal)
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
	s.SUPReport.Set(insp.Report)
	s.SUPInspectSummary.Set(fmt.Sprintf("已逆向体检 %s · %dx%d · %d DisplaySets · %d 调色板动画 · 最大 %d 窗 · 含0x00=%v · PASS=%v",
		filepath.Base(path), insp.CanvasWidth, insp.CanvasHeight, insp.TotalDisplaySets,
		insp.PaletteOnlyCount, insp.MaxWindowsUsed, insp.UsesIndexZero, insp.Report.Passed))
	s.ActiveTab.Set(2)
	s.Notify("✓ 外部 SUP 逆向体检完成: " + filepath.Base(path))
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
	p, err := s.Autosave.SaveSnapshot(s.Doc, s.ProjectTitle.Peek())
	if err == nil {
		s.Notify("💾 自动备份快照已写入: " + filepath.Base(p))
	}
	return p, err
}

// RunVLMSignTypeset sends the current decoded video frame to a local/cloud VLM to generate ASS signs.
func (s *Store) RunVLMSignTypeset() (int, error) {
	ms := s.CurrentMS.Peek()
	fi := s.Video.Meta().FrameIndexAt(ms)
	frame, err := s.Video.DecodeFrame(fi)
	if err != nil {
		return 0, err
	}
	cfg := ai.CopilotConfig{
		Endpoint: s.CopilotEndpoint.Peek(),
		Model:    s.CopilotModel.Peek(),
		APIKey:   s.CopilotAPIKey.Peek(),
	}
	signs, err := ai.GenerateSignsFromYUV(context.Background(), frame, 1920, 1080, ms, ms+3000, cfg)
	if err != nil {
		msg := "VLM 看图打屏幕字失败: " + err.Error()
		s.DispatchUI(func() { s.Notify(msg) })
		return 0, err
	}
	done := make(chan struct{})
	s.DispatchUI(func() {
		defer close(done)
		_ = s.History.Commit(s.Doc, "VLM 看图生成屏幕字", func(d *ass.Document) error {
			d.Events = append(d.Events, signs...)
			return nil
		})
		s.RefreshDerived()
		s.RefreshVideoFrame()
		s.Notify(fmt.Sprintf("✓ VLM 看图识别完成：已生成 %d 条屏幕字初稿", len(signs)))
	})
	<-done
	return len(signs), nil
}

// RunLLMPolishSelected sends selected lines to the configured LLM for glossary & CPS polishing.
func (s *Store) RunLLMPolishSelected() (int, error) {
	sel := s.ActiveTargetIDs()
	var targets []*ass.Event
	s.mu.Lock()
	for _, ev := range s.Doc.Events {
		if sel[ev.ID] && !ev.IsComment {
			targets = append(targets, ev.Clone())
		}
	}
	s.mu.Unlock()
	if len(targets) == 0 {
		return 0, nil
	}
	cfg := ai.CopilotConfig{
		Endpoint: s.CopilotEndpoint.Peek(),
		Model:    s.CopilotModel.Peek(),
		APIKey:   s.CopilotAPIKey.Peek(),
	}
	polished, err := ai.PolishSubtitles(context.Background(), targets, s.ASRContextPrompt.Peek(), 18.0, cfg)
	if err != nil {
		msg := "AI 润色失败: " + err.Error()
		s.DispatchUI(func() { s.Notify(msg) })
		return 0, err
	}
	updated := 0
	done := make(chan struct{})
	s.DispatchUI(func() {
		defer close(done)
		_ = s.History.Commit(s.Doc, "AI 语义润色与 CPS 优化", func(d *ass.Document) error {
			for _, p := range polished {
				if _, ev := d.FindEventByID(p.ID); ev != nil && p.Text != "" {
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
		s.Notify(fmt.Sprintf("✓ AI 润色完成：已优化 %d 行字幕", updated))
	})
	<-done
	return updated, nil
}
