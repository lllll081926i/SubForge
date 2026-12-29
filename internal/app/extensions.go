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
	vfr := "CFR"
	if m.IsVFR {
		vfr = "VFR"
	}
	return fmt.Sprintf("%s %d-bit · %dx%d · %.3ffps (%s) · %s/%s · HW=%s · %d KF",
		strings.ToUpper(m.Codec), m.BitDepth, m.Width, m.Height, m.FPS(), vfr,
		m.HDRFormat, m.ColorMatrix, m.HWAccel, len(m.KeyframesMS),
	)
}

// OpenSubtitleFile loads a real .ass/.ssa/.srt/.lrc file from disk into the active studio.
func (s *Store) OpenSubtitleFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	var doc *ass.Document
	switch strings.ToLower(filepath.Ext(path)) {
	case ".srt", ".vtt":
		doc, err = ass.ParseSRT(f)
	case ".lrc":
		doc, err = ass.ParseLRC(f)
	default:
		doc, err = ass.Parse(f)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.Doc = doc
	s.History = ass.NewHistory(120)
	s.mu.Unlock()

	if len(doc.Events) > 0 {
		s.SelectedID.Set(doc.Events[0].ID)
		s.EditText.Set(doc.Events[0].RawText)
		s.CurrentMS.Set(doc.Events[0].StartMS)
	}
	s.ProjectTitle.Set(fmt.Sprintf("%s · %d 行字幕", filepath.Base(path), len(doc.Events)))
	s.Folds = nil
	s.LoadScriptPropertiesToEditor()
	s.CheckVideoScriptSync()
	s.RefreshDerived()
	s.RefreshVideoFrame()
	if refs := doc.ReferencedAutomationScripts(); len(refs) > 0 {
		s.Notify(fmt.Sprintf("🛡 CVE-2026-92705 防护：已拦截 %d 个字幕附带脚本（%s），未自动加载", len(refs), strings.Join(refs, ", ")))
	} else {
		s.Notify("✓ 已加载字幕文件: " + filepath.Base(path))
	}
	return nil
}

// SaveSubtitleFile writes the current ASS document losslessly to .ass or exports .srt.
func (s *Store) SaveSubtitleFile(path string) error {
	s.FlushActiveEdit()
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
	s.Notify("✓ 已保存字幕文件: " + path)
	return nil
}

// OpenVideoFile probes and opens a real MKV/MP4/M2TS video with native hardware acceleration,
// extracts its real audio stream for waveform/FFT/ASR, and updates the GPU preview pipeline.
func (s *Store) OpenVideoFile(path string, hw media.HWAccelMode) error {
	vd, err := media.OpenVideoWithHWAccel(path, hw)
	if err != nil {
		return err
	}
	vd.SetToneMapHDR(s.VideoToneMap.Peek())
	old := s.Video
	s.Video = vd
	if old != nil {
		_ = old.Close()
	}

	m := vd.Meta()
	s.VideoInfoSummary.Set(formatVideoSummary(m))
	s.ProjectTitle.Set(fmt.Sprintf("%s · %dx%d · %.3ffps", filepath.Base(path), m.Width, m.Height, m.FPS()))
	if m.IsHDR {
		if strings.Contains(strings.ToLower(m.ColorTransfer), "arib") || strings.Contains(strings.ToLower(m.HDRFormat), "hlg") {
			s.SourceRangeMode.Set(2) // HLG
		} else {
			s.SourceRangeMode.Set(1) // HDR10 PQ
		}
	} else {
		s.SourceRangeMode.Set(0) // SDR BT.709
	}

	// Extract real 16 kHz mono PCM from first audio stream if available
	if len(m.AudioStreams) > 0 {
		if pcm, aerr := media.ExtractPCM16kMono(path); aerr == nil && len(pcm) > 0 {
			s.Audio = media.NewAudioTrack(16000, pcm)
		}
	}
	s.InvalidateVideoFrameCache()
	s.CheckVideoScriptSync()
	s.RefreshVideoFrame()
	s.RefreshDerived()
	s.Notify("✓ 已解析片源: " + formatVideoSummary(m))
	return nil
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
	srv := mcp.NewAttachedServer(s.Doc, s.History, s.Renderer, s.Lua, s.ASR, s.Audio, func(action string) {
		act := action
		s.DispatchUI(func() {
			s.RefreshDerived()
			s.RefreshVideoFrame()
			entry := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), act)
			s.MCPAuditLog.Update(func(prev []string) []string {
				next := append([]string{entry}, prev...)
				if len(next) > 20 {
					next = next[:20]
				}
				return next
			})
			s.Notify("🤖 外部 AI 操作已同步: " + act)
		})
	})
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
	s.MCPStatus.Set(fmt.Sprintf("🟢 运行中 http://%s/mcp (20 项工具 · 与当前窗口实时双向同步)", actualAddr))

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
	s.MCPStatus.Set("已停止 · 点击「启动实时 MCP 服务」即可开放外部 AI 实时协同")
}
