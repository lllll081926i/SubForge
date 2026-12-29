// SPDX-License-Identifier: GPL-3.0-or-later
package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/mcp"
)

func TestMCPStdioAndEndToEndAIAgentWorkflow(t *testing.T) {
	srv := mcp.NewServer(nil, t.TempDir(), t.TempDir())
	defer srv.Close()

	// 1. Test stdio initialize + tools/list
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"subforge://asr/catalog"}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 JSON-RPC responses, got %d: %s", len(lines), out.String())
	}
	if !strings.Contains(lines[1], "subforge_export_scenarist_sup") {
		t.Fatalf("expected tools/list to include subforge_export_scenarist_sup")
	}
	if !strings.Contains(lines[2], "qwen3-asr-0.6b-int8") {
		t.Fatalf("expected asr catalog resource to include Qwen3-ASR-0.6B")
	}

	// 2. External AI creates subtitles directly -> runs QC -> runs Qwen3-ASR -> exports Scenarist SUP+PES+MUI -> saves ASS
	upsertArgs, _ := json.Marshal(map[string]any{
		"mode": "replace_all",
		"events": []map[string]any{
			{"start_ms": 1000, "end_ms": 3400, "style": "Default", "actor": "AI", "text": "欢迎使用 SubForge AI-Native 字幕引擎"},
			{"start_ms": 3800, "end_ms": 6200, "style": "Default", "actor": "AI", "text": "支持外部 AI 直接创作字幕与大金过水导出"},
		},
	})
	if _, err := srv.CallTool(context.Background(), "subforge_upsert_events", upsertArgs); err != nil {
		t.Fatalf("subforge_upsert_events failed: %v", err)
	}

	asrArgs, _ := json.Marshal(map[string]any{
		"model_id":           "qwen3-asr-0.6b-int8",
		"device":             "cuda",
		"prompt":             "星海, 观星台",
		"use_forced_aligner": true,
		"karaoke":            true,
		"commit_to_doc":      true,
	})
	asrRes, err := srv.CallTool(context.Background(), "subforge_run_local_asr", asrArgs)
	if err != nil {
		t.Fatalf("subforge_run_local_asr failed: %v", err)
	}
	asrMap := asrRes.(map[string]any)
	if asrMap["committed_events"].(int) == 0 {
		t.Fatalf("expected Qwen3-ASR tool to commit events")
	}

	outDir := filepath.Join(t.TempDir(), "ai_exports")
	expArgs, _ := json.Marshal(map[string]any{
		"out_dir":   outDir,
		"base_name": "ai_ep01",
		"profile":   "direct",
		"auto_fix":  true,
		"write_bdn": false,
	})
	expRes, err := srv.CallTool(context.Background(), "subforge_export_scenarist_sup", expArgs)
	if err != nil {
		t.Fatalf("subforge_export_scenarist_sup failed: %v", err)
	}
	expMap := expRes.(map[string]any)
	if !expMap["passed"].(bool) {
		t.Fatalf("expected Scenarist verification to pass after AI export")
	}

	// 2b. Test subforge_inspect_sup on the real exported .sup file
	supPath := filepath.Join(outDir, "ai_ep01.sup")
	inspArgs, _ := json.Marshal(map[string]any{"path": supPath, "profile": "safe"})
	if _, err := srv.CallTool(context.Background(), "subforge_inspect_sup", inspArgs); err != nil {
		t.Fatalf("subforge_inspect_sup failed: %v", err)
	}

	// 2c. Test subforge_find_replace (text-only scope)
	frArgs, _ := json.Marshal(map[string]any{
		"pattern":     "SubForge",
		"replacement": "SubForgeStudio",
		"regex":       false,
		"scope":       "text",
	})
	frRes, err := srv.CallTool(context.Background(), "subforge_find_replace", frArgs)
	if err != nil {
		t.Fatalf("subforge_find_replace failed: %v", err)
	}
	if frRes.(map[string]any)["replacements"].(int) == 0 {
		t.Fatalf("expected subforge_find_replace to replace at least 1 occurrence")
	}

	// 2d. Test subforge_export_transparent_png (Aegisub 3.5.0 transparent PNG snapshot)
	pngPath := filepath.Join(t.TempDir(), "mcp_sub_transparent.png")
	pngArgs, _ := json.Marshal(map[string]any{"out_path": pngPath, "ms": 2000, "width": 640, "height": 360})
	if _, err := srv.CallTool(context.Background(), "subforge_export_transparent_png", pngArgs); err != nil {
		t.Fatalf("subforge_export_transparent_png failed: %v", err)
	}

	// 2e. Test subforge_timing_postprocess (sync_video + clean_ai)
	syncArgs, _ := json.Marshal(map[string]any{"mode": "sync_video", "video_width": 3840, "video_height": 2160, "video_matrix": "bt2020nc"})
	syncRes, err := srv.CallTool(context.Background(), "subforge_timing_postprocess", syncArgs)
	if err != nil || syncRes.(map[string]any)["matrix"] != "TV.2020" {
		t.Fatalf("subforge_timing_postprocess(sync_video) failed: res=%v err=%v", syncRes, err)
	}

	// 2f. Test subforge_timing_post_processor & subforge_resample_resolution
	tppArgs, _ := json.Marshal(map[string]any{"lead_in_ms": 50, "lead_out_ms": 120, "adjacent_gap_ms": 300})
	if _, err := srv.CallTool(context.Background(), "subforge_timing_post_processor", tppArgs); err != nil {
		t.Fatalf("subforge_timing_post_processor failed: %v", err)
	}
	resArgs, _ := json.Marshal(map[string]any{"width": 1920, "height": 1080})
	if _, err := srv.CallTool(context.Background(), "subforge_resample_resolution", resArgs); err != nil {
		t.Fatalf("subforge_resample_resolution failed: %v", err)
	}

	// 2g. Test subforge_convert_subtitle (tool #20)
	convDir := t.TempDir()
	inSRT := filepath.Join(convDir, "in.srt")
	outASS := filepath.Join(convDir, "out.ass")
	_ = os.WriteFile(inSRT, []byte("1\n00:00:01,000 --> 00:00:03,000\nHello SubForge\n"), 0o644)
	convArgs, _ := json.Marshal(map[string]any{"in_path": inSRT, "out_path": outASS, "target_format": "ass"})
	if _, err := srv.CallTool(context.Background(), "subforge_convert_subtitle", convArgs); err != nil {
		t.Fatalf("subforge_convert_subtitle failed: %v", err)
	}

	// 2h. Test subforge_apply_style_preset (#22) & subforge_apply_hdr_sdr_mode (#21)
	presetArgs, _ := json.Marshal(map[string]any{
		"layout_preset":  "zh_top_ja_bot",
		"tag_preset":     "mod_vc_neon",
		"fansub_autofix": true,
	})
	if _, err := srv.CallTool(context.Background(), "subforge_apply_style_preset", presetArgs); err != nil {
		t.Fatalf("subforge_apply_style_preset failed: %v", err)
	}
	hdrArgs, _ := json.Marshal(map[string]any{"mode": "hdr10", "hdr_scale": 0.72})
	if _, err := srv.CallTool(context.Background(), "subforge_apply_hdr_sdr_mode", hdrArgs); err != nil {
		t.Fatalf("subforge_apply_hdr_sdr_mode(hdr10) failed: %v", err)
	}
	dualArgs, _ := json.Marshal(map[string]any{"mode": "dual_export", "out_dir": t.TempDir(), "base_name": "ep01"})
	if _, err := srv.CallTool(context.Background(), "subforge_apply_hdr_sdr_mode", dualArgs); err != nil {
		t.Fatalf("subforge_apply_hdr_sdr_mode(dual_export) failed: %v", err)
	}

	// 2i. Test subforge_merge_bilingual (#23) & subforge_polish_subtitles (#24)
	mergeArgs, _ := json.Marshal(map[string]any{
		"second_content": "1\n00:00:01,000 --> 00:00:03,400\nWelcome to SubForge AI-Native engine.\n",
		"layout_preset":  "zh_top_en_bot",
		"auto_shift":     true,
	})
	if _, err := srv.CallTool(context.Background(), "subforge_merge_bilingual", mergeArgs); err != nil {
		t.Fatalf("subforge_merge_bilingual failed: %v", err)
	}
	polishArgs, _ := json.Marshal(map[string]any{
		"dialogue_punct_space": true,
		"pangu_spacing":        true,
		"auto_line_break":      true,
	})
	if _, err := srv.CallTool(context.Background(), "subforge_polish_subtitles", polishArgs); err != nil {
		t.Fatalf("subforge_polish_subtitles failed: %v", err)
	}

	// 2j. Test subforge_convert_zh_script (#25) & subforge_collect_fonts (#26)
	zhArgs, _ := json.Marshal(map[string]any{"direction": "s2t"})
	if _, err := srv.CallTool(context.Background(), "subforge_convert_zh_script", zhArgs); err != nil {
		t.Fatalf("subforge_convert_zh_script failed: %v", err)
	}
	fontArgs, _ := json.Marshal(map[string]any{"out_dir": filepath.Join(t.TempDir(), "mcp_fonts"), "embed_in_doc": false})
	if _, err := srv.CallTool(context.Background(), "subforge_collect_fonts", fontArgs); err != nil {
		t.Fatalf("subforge_collect_fonts failed: %v", err)
	}

	// 2k. Test subforge_batch_export (#27 — 720p/1080p ASS + canonical 16:9 SRT)
	batchArgs, _ := json.Marshal(map[string]any{
		"out_dir":    filepath.Join(t.TempDir(), "mcp_batch"),
		"base_name":  "ep01",
		"export_ass": true,
		"export_sup": false,
		"export_srt": true,
		"res_720p":   true,
		"res_1080p":  true,
		"res_4k":     false,
		"range_sdr":  true,
	})
	if _, err := srv.CallTool(context.Background(), "subforge_batch_export", batchArgs); err != nil {
		t.Fatalf("subforge_batch_export failed: %v", err)
	}

	// 3. Test HTTP MCP + /tools.json endpoint (verify 27 tools)
	if len(srv.Tools()) != 27 {
		t.Fatalf("expected 27 MCP tools, got %d", len(srv.Tools()))
	}
	ts := httptest.NewServer(srv.HTTPHandler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/tools.json")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET /tools.json failed: err=%v status=%v", err, resp)
	}
	resp.Body.Close()
}
