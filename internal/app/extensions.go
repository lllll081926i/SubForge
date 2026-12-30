// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/mcp"
	"github.com/subforge/subforge/internal/media"
)

func formatVideoSummary(m media.VideoMeta) string {
	rate := "固定帧率"
	if m.IsVFR {
		rate = "可变帧率"
	}
	if len(m.FramePTSMS) == 0 && m.DecoderName != "示例画面" {
		rate = "估算"
	}
	dur := m.DurationMS / 1000
	return fmt.Sprintf("%s · %d:%02d:%02d\n%d×%d · %.3f fps（%s）· %s %d 位 · %s · %s\n%d 条音轨 · %d 条字幕轨 · %d 个关键帧 · %s 解码",
		filepath.Base(m.Path), dur/3600, dur/60%60, dur%60, m.Width, m.Height, m.FPS(), rate, strings.ToUpper(m.Codec), m.BitDepth, m.HDRFormat, m.ColorMatrix,
		len(m.AudioStreams), len(m.SubtitleStreams), len(m.KeyframesMS), strings.ToUpper(string(m.HWAccel)))
}

// OpenSubtitleFile loads a real .ass/.ssa/.srt/.lrc file from disk into the active studio.
func (s *Store) OpenSubtitleFile(path string) error {
	_, _, err := s.ImportSubtitleFromFile(path)
	return err
}

// SaveSubtitleFile writes the current ASS document losslessly to .ass or exports .srt.
func (s *Store) SaveSubtitleFile(path string) error {
	s.FlushActiveEdit()
	if strings.EqualFold(filepath.Ext(path), ".ass") {
		_, err := s.writeProjectToPath(path)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if strings.EqualFold(filepath.Ext(path), ".srt") {
		if err := s.Doc.WriteSRT(f); err != nil {
			return err
		}
	} else {
		if err := s.Doc.Write(f); err != nil {
			return err
		}
	}
	s.Notify("已保存 · " + path)
	return nil
}

type preparedVideo struct {
	decoder *media.VideoDecoder
	audio   *media.AudioTrack
	warning error
}

func preparePreview(ctx context.Context, path string, hw media.HWAccelMode, toneMap bool) (preparedVideo, error) {
	vd, err := media.OpenVideoPreview(ctx, path, hw)
	if err != nil {
		return preparedVideo{}, err
	}
	stop := context.AfterFunc(ctx, func() { _ = vd.Close() })
	vd.SetToneMapHDR(toneMap)
	_, err = vd.DecodeFrame(0)
	if !stop() {
		return preparedVideo{}, ctx.Err()
	}
	if err != nil {
		_ = vd.Close()
		return preparedVideo{}, err
	}
	return preparedVideo{decoder: vd, audio: media.NewAudioTrack(16000, nil)}, nil
}

func (p *preparedVideo) loadAudio(ctx context.Context) {
	m := p.decoder.Meta()
	if len(m.AudioStreams) == 0 {
		return
	}
	pcm, err := media.ExtractPCMContext(ctx, m.Path, 0, 16000, m.DurationMS)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		p.warning = fmt.Errorf("音轨读取失败 · %w", err)
	} else if len(pcm) == 0 {
		p.warning = fmt.Errorf("音轨没有可播放的内容")
	} else {
		p.audio = media.NewAudioTrack(16000, pcm)
	}
}

func prepareVideo(path string, hw media.HWAccelMode, toneMap bool) (preparedVideo, error) {
	ctx := context.Background()
	p, err := preparePreview(ctx, path, hw, toneMap)
	if err != nil {
		return p, err
	}
	p.decoder.IndexFrames(ctx)
	p.loadAudio(ctx)
	return p, nil
}

func (s *Store) OpenVideoFile(path string, hw media.HWAccelMode) error {
	if s.previewCancel != nil {
		s.previewCancel()
	}
	ready, err := prepareVideo(path, hw, s.VideoToneMap.Peek())
	if err != nil {
		return err
	}
	s.installVideo(path, ready)
	return nil
}

// 保留当前片源，直到新片源的首帧可用。
func (s *Store) loadVideo(path string) {
	if !s.hasUI() {
		if err := s.OpenVideoFile(path, media.HWAccelAuto); err != nil {
			s.Notify("无法打开视频 · " + err.Error())
		}
		return
	}
	if s.previewCancel != nil {
		s.previewCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.previewCancel = cancel
	tone := s.VideoToneMap.Peek()
	s.Notify("正在读取片源 · " + filepath.Base(path))
	go func() {
		ready, err := preparePreview(ctx, path, media.HWAccelAuto, tone)
		if err != nil {
			s.DispatchUI(func() {
				if ctx.Err() == nil {
					s.Notify("无法打开视频 · " + err.Error())
				}
			})
			return
		}
		stop := context.AfterFunc(ctx, func() { _ = ready.decoder.Close() })
		s.DispatchUI(func() {
			if !stop() {
				return
			}
			if ctx.Err() != nil {
				_ = ready.decoder.Close()
				return
			}
			s.installVideo(path, ready)
			s.finishVideoLoad(ready)
		})
	}()
}

func (s *Store) finishVideoLoad(p preparedVideo) {
	ctx, cancel := context.WithCancel(context.Background())
	s.mediaCancel = cancel
	v := p.decoder
	go func() {
		ok := v.IndexFrames(ctx)
		s.DispatchUI(func() {
			if ctx.Err() != nil || s.Video != v {
				return
			}
			s.VideoInfoSummary.Set(s.formatEffectiveVideoSummary())
			if !ok {
				s.Notify("未能读取完整时间码，暂按帧率定位")
				return
			}
			if s.IsPlaying.Peek() && v.Meta().IsVFR && s.CurrentMS.Peek() > 0 {
				s.StartPlayback()
			} else if !s.IsPlaying.Peek() && s.CurrentMS.Peek() > 0 {
				s.InvalidateVideoFrameCache()
				s.RefreshVideoFrame()
			}
			s.DocVersion.Update(func(n int) int { return n + 1 })
		})
	}()
	if len(v.Meta().AudioStreams) == 0 {
		return
	}
	s.LoadingAudio = true
	go func() {
		p.loadAudio(ctx)
		s.DispatchUI(func() {
			if ctx.Err() != nil || s.Video != v {
				return
			}
			s.LoadingAudio = false
			s.Audio = p.audio
			s.HasAudio.Set(len(p.audio.Samples) > 0)
			if p.warning != nil {
				s.Notify(p.warning.Error())
			}
			if s.IsPlaying.Peek() {
				s.playAudioFrom(s.CurrentMS.Peek())
			}
			s.DocVersion.Update(func(n int) int { return n + 1 })
		})
	}()
}

func (s *Store) installVideo(path string, ready preparedVideo) {
	if s.mediaCancel != nil {
		s.mediaCancel()
	}
	s.LoadingAudio = false
	s.FlushActiveEdit()
	vd := ready.decoder
	s.StopPlayback()
	s.CancelASR()
	s.ASRSegments.Set(nil)
	s.ASRProgress.Set(0)
	s.ASRStage.Set("就绪")
	s.Audio = ready.audio
	s.HasAudio.Set(ready.audio != nil && len(ready.audio.Samples) > 0)
	s.demoAudio = nil
	s.CurrentMS.Set(0)
	old := s.Video
	s.Video = vd
	if old != nil {
		_ = old.Close()
	}

	m := vd.Meta()
	s.VideoPadMode.Set(string(media.LetterboxNone))
	s.VideoPadTopPx.Set(0)
	s.VideoPadBottomPx.Set(0)
	s.updateVideoPadSummary()
	audioError := ready.warning
	if m.IsHDR {
		if strings.Contains(strings.ToLower(m.ColorTransfer), "arib") || strings.Contains(strings.ToLower(m.HDRFormat), "hlg") {
			s.SourceRangeMode.Set(2) // HLG
		} else {
			s.SourceRangeMode.Set(1) // HDR10 PQ
		}
	} else {
		s.SourceRangeMode.Set(0) // SDR BT.709
	}

	s.InvalidateVideoFrameCache()
	s.CheckVideoScriptSync()
	s.RefreshVideoFrame()
	s.RefreshDerived()
	if audioError != nil {
		s.Notify(audioError.Error())
	} else {
		s.Notify("已打开 " + filepath.Base(path))
	}
}

// NudgeActiveEvent shifts the active line's start/end boundaries by deltaMS inside an undoable transaction.
func (s *Store) NudgeActiveEvent(deltaStartMS, deltaEndMS int64) {
	id := s.SelectedID.Peek()
	_, ev := s.Doc.FindEventByID(id)
	if ev == nil {
		return
	}
	_ = s.History.Commit(s.Doc, "微调行时间", func(d *ass.Document) error {
		_, target := d.FindEventByID(id)
		if target == nil {
			return nil
		}
		ns := max(int64(0), target.StartMS+deltaStartMS)
		ne := max(ns+80, target.EndMS+deltaEndMS)
		target.StartMS, target.EndMS = ns, ne
		return nil
	})
	s.RefreshDerived()
	s.RefreshVideoFrame()
}

// StartMCPServer starts a real embedded local HTTP MCP Server directly attached to this Store's
// live ASS document and Undo History so external AI agents can edit the open project in real time.
func (s *Store) StartMCPServer(addr string) (string, error) {
	s.StopMCPServer()
	if strings.TrimSpace(addr) == "" {
		addr = "127.0.0.1:7410"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", err
	}
	srv := mcp.NewAttachedServer(s.Doc, s.History, s.Renderer, s.Lua, s.ASR, s.realAudio(), func(action string) {
		act := action
		s.DispatchUI(func() {
			entry := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), act)
			s.MCPAuditLog.Update(func(prev []string) []string {
				next := append([]string{entry}, prev...)
				if len(next) > 20 {
					next = next[:20]
				}
				return next
			})
			s.Notify("MCP · " + act)
		})
	})
	srv.WithWorkspace = s.withWorkspace
	httpSrv := &http.Server{
		Handler:           srv.HTTPHandler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	s.mu.Lock()
	s.mcpServer = srv
	s.mcpHTTP = httpSrv
	s.mcpListener = ln
	s.mu.Unlock()

	actualAddr := ln.Addr().String()
	s.MCPAddr.Set(actualAddr)
	s.MCPEnabled.Set(true)
	s.MCPStatus.Set(fmt.Sprintf("运行中 http://%s/mcp", actualAddr))

	go func() {
		_ = httpSrv.Serve(ln)
	}()
	return actualAddr, nil
}

// StopMCPServer gracefully shuts down the embedded live HTTP MCP server.
func (s *Store) StopMCPServer() {
	s.mu.Lock()
	httpSrv := s.mcpHTTP
	s.mcpHTTP = nil
	s.mcpListener = nil
	s.mcpServer = nil
	s.mu.Unlock()

	if httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
	}
	s.MCPEnabled.Set(false)
	s.MCPStatus.Set("未连接")
}

// 把外部操作排入与编辑器相同的事件队列，始终读取活动工程。
func (s *Store) withWorkspace(ctx context.Context, fn func(*mcp.Workspace) error) error {
	done := make(chan error, 1)
	s.DispatchUI(func() {
		select {
		case <-s.closing:
			done <- context.Canceled
			return
		default:
		}
		if ctx.Err() != nil {
			done <- ctx.Err()
			return
		}
		s.FlushActiveEdit()
		ws := &mcp.Workspace{Doc: s.Doc, History: s.History, Audio: s.realAudio(), Path: s.ActiveFilePath.Peek(), Endpoint: s.ASRLocalEndpoint.Peek()}
		before := s.Doc.Version
		if err := fn(ws); err != nil {
			done <- err
			return
		}
		if ws.Doc != s.Doc {
			if !s.CanReplace() {
				done <- ErrDialogCancelled
				return
			}
			path := ws.Path
			title := filepath.Base(path)
			if path == "" {
				title = "Untitled.ass"
			} else if !strings.EqualFold(filepath.Ext(path), ".ass") {
				path = ""
			}
			s.installDocument(ws.Doc, title, path, path == "")
			s.History = ws.History
		} else if before == s.Doc.Version {
			done <- nil
			return
		}
		s.reconcileSelectionAfterHistory()
		s.RefreshDerived()
		s.RefreshVideoFrame()
		done <- nil
	})
	select {
	case err := <-done:
		return err
	case <-s.closing:
		return context.Canceled
	case <-ctx.Done():
		return ctx.Err()
	}
}
