// SPDX-License-Identifier: GPL-3.0-or-later
// Package mcp implements SubForge's AI-Native Model Context Protocol (MCP) server
// and JSON Function-Calling tool registry, enabling external AI agents (Claude,
// Gemini, Cursor, Antigravity, Codex, custom LLM pipelines) to directly author
// ASS subtitles, run Qwen3-ASR, apply native FX, run QC, verify Scenarist BD
// compliance, and export .sup / .pes+.mui / BDN XML masters.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/subforge/subforge/internal/asr"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/fx"
	"github.com/subforge/subforge/internal/lua"
	"github.com/subforge/subforge/internal/media"
	"github.com/subforge/subforge/internal/pgs"
)

const (
	ProtocolVersion = "2025-03-26"
	ServerName      = "subforge-mcp"
	ServerVersion   = "1.0.0"
)

// ToolDef describes an AI-Native tool exposed via MCP and JSON function-calling schemas.
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ResourceDef describes a readable MCP resource.
type ResourceDef struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

// PromptDef describes a built-in MCP prompt workflow for AI agents.
type PromptDef struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// RPCRequest is a JSON-RPC 2.0 request envelope.
type RPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// RPCResponse is a JSON-RPC 2.0 response envelope.
type RPCResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *RPCError `json:"error,omitempty"`
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Server hosts a stateful, undo-capable SubForge workspace controllable by external AI agents.
type Server struct {
	mu       sync.Mutex
	doc      *ass.Document
	history  *ass.History
	renderer *media.ASSRenderer
	luaEng   *lua.Engine
	asrEng   *asr.Engine
	audio    *media.AudioTrack
	docPath  string
	owned    bool
	onAudit  func(action string)
	onMutate func(action string)
}

// NewServer creates a self-contained AI-Native MCP Server initialized with a working ASS workspace.
func NewServer(doc *ass.Document, modelsDir, scriptsDir string) *Server {
	if doc == nil {
		doc = ass.SampleDocument()
	}
	return &Server{
		doc:      doc,
		history:  ass.NewHistory(100),
		renderer: media.NewASSRenderer(1920, 1080),
		luaEng:   lua.NewEngine(scriptsDir),
		asrEng:   asr.NewEngine(modelsDir),
		audio:    media.NewDemoAudioTrack(16.0),
		owned:    true,
	}
}

// NewAttachedServer attaches the MCP Server directly to a live SubForge desktop Store's
// ASS Document, Undo History, and native engines so external AI edits appear live in the GUI.
func NewAttachedServer(doc *ass.Document, history *ass.History, renderer *media.ASSRenderer, luaEng *lua.Engine, asrEng *asr.Engine, audio *media.AudioTrack, onMutate func(action string)) *Server {
	return &Server{
		doc:      doc,
		history:  history,
		renderer: renderer,
		luaEng:   luaEng,
		asrEng:   asrEng,
		audio:    audio,
		owned:    false,
		onMutate: onMutate,
	}
}

// SetAuditCallback registers an optional hook notified whenever an external AI invokes a tool.
func (s *Server) SetAuditCallback(fn func(action string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onAudit = fn
}

func (s *Server) Close() {
	if !s.owned {
		return
	}
	if s.renderer != nil {
		_ = s.renderer.Close()
	}
	if s.luaEng != nil {
		_ = s.luaEng.Close()
	}
}

// Tools returns the full AI-Native tool catalog (12 tools covering the entire SubForge pipeline).
func (s *Server) Tools() []ToolDef {
	return []ToolDef{
		{
			Name:        "subforge_open_project",
			Description: "Load an existing .ass/.srt/.lrc subtitle file into the active SubForge workspace, or create a new blank/sample ASS project.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":   map[string]any{"type": "string", "description": "Path to .ass/.srt/.lrc file (optional if create_new=true)"},
					"create_new": map[string]any{"type": "boolean", "description": "Create a clean 1920x1080 ASS document"},
					"title":  map[string]any{"type": "string", "description": "Optional project title"},
				},
			},
		},
		{
			Name:        "subforge_get_document",
			Description: "Inspect the active ASS document's Script Info, Styles, and Dialogue/FX events as structured JSON.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"style_filter": map[string]any{"type": "string", "description": "Optional style name filter"},
					"offset":       map[string]any{"type": "integer", "description": "Start row offset (default 0)"},
					"limit":        map[string]any{"type": "integer", "description": "Max rows to return (default 200)"},
				},
			},
		},
		{
			Name:        "subforge_upsert_events",
			Description: "Directly create, append, or replace subtitle events in the active ASS document inside an undoable transaction. Enables external AI agents to directly author, translate, or retime subtitles.",
			InputSchema: map[string]any{
				"type": "object",
				"required": []string{"events"},
				"properties": map[string]any{
					"mode": map[string]any{"type": "string", "enum": []string{"append", "replace_all", "update_by_id"}, "description": "How to apply the events (default append)"},
					"events": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"id":       map[string]any{"type": "integer"},
								"layer":    map[string]any{"type": "integer"},
								"start_ms": map[string]any{"type": "integer"},
								"end_ms":   map[string]any{"type": "integer"},
								"style":    map[string]any{"type": "string"},
								"actor":    map[string]any{"type": "string"},
								"text":     map[string]any{"type": "string", "description": "Subtitle text with optional ASS override tags"},
							},
						},
					},
				},
			},
		},
		{
			Name:        "subforge_apply_fx",
			Description: "Run SubForge's built-in native replacements for popular Aegisub scripts and maxed-out FX (glow, colorize, fade, hydra, fbf, cleanup, centertimes, linebreak, typewriter, rgb_glitch, neon_pulse, clip_wipe, karaoke_sparkle, split_bilingual).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"fx"},
				"properties": map[string]any{
					"fx":          map[string]any{"type": "string", "enum": []string{"glow", "colorize", "fade", "hydra", "fbf", "cleanup", "centertimes", "linebreak", "typewriter", "rgb_glitch", "neon_pulse", "clip_wipe", "karaoke_sparkle", "split_bilingual"}},
					"event_ids":   map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Target event IDs (empty = all events)"},
					"blur":        map[string]any{"type": "number"},
					"border":      map[string]any{"type": "number"},
					"color_start": map[string]any{"type": "string", "description": "Hex color e.g. #F8FAFC"},
					"color_end":   map[string]any{"type": "string", "description": "Hex color e.g. #38BDF8"},
					"fade_in_ms":  map[string]any{"type": "integer"},
					"fade_out_ms": map[string]any{"type": "integer"},
					"fps":         map[string]any{"type": "number"},
				},
			},
		},
		{
			Name:        "subforge_probe_video",
			Description: "Probe any local MKV/MP4/M2TS video file for codec, 8/10/12-bit depth, HDR10/HLG/BT.2020 metadata, CFR/VFR exact timecode table, keyframes, chapters, hardware decode acceleration, and audio/subtitle streams.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Path to video file"},
				},
			},
		},
		{
			Name:        "subforge_run_qc",
			Description: "Run automated subtitle QC diagnostics (reading speed CPS, line length, overlaps, 1-frame flickers, malformed ASS tags) so an AI agent can iteratively inspect and fix issues.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"fps": map[string]any{"type": "number", "description": "Video frame rate (default 23.976)"},
				},
			},
		},
		{
			Name:        "subforge_check_fonts",
			Description: "Analyze all referenced font families and unique glyph counts across Styles and inline \\fn tags (assfonts / FontCollector diagnostic).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "subforge_run_local_asr",
			Description: "Run local offline ASR (defaulting to Qwen3-ASR-0.6B/1.7B + Qwen3-ForcedAligner-0.6B with built-in optimal inference configuration) and optionally commit directly into the ASS project.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"model_id":           map[string]any{"type": "string", "description": "e.g. qwen3-asr-0.6b-int8 (default), qwen3-asr-1.7b-int8, sensevoice-small-int8, whisper-large-v3-turbo-q8"},
					"device":             map[string]any{"type": "string", "description": "DirectML / CUDA / Vulkan / CPU"},
					"prompt":             map[string]any{"type": "string", "description": "Context glossary / character names for Qwen3-ASR biasing"},
					"use_forced_aligner": map[string]any{"type": "boolean", "description": "Enable Qwen3-ForcedAligner-0.6B word-level alignment (default true)"},
					"karaoke":            map[string]any{"type": "boolean", "description": "Emit \\k word-level karaoke tags"},
					"commit_to_doc":      map[string]any{"type": "boolean", "description": "Append generated cues to ASR_Track in active ASS document"},
				},
			},
		},
		{
			Name:        "subforge_verify_scenarist_sup",
			Description: "Run the streaming HDMV PGS encoder and Virtual Scenarist BD/UHD PG Decoder Verifier (1 MiB Coded Buffer, 4 MiB Object Buffer, 90 kHz frame grid, max 2 Windows, forbidden 0x00 index).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"profile":   map[string]any{"type": "string", "enum": []string{"direct", "safe", "bd", "4k"}},
					"hdr_scale": map[string]any{"type": "number", "description": "HDR luminance dimming 0.40..1.00 (default 0.75)"},
					"auto_fix":  map[string]any{"type": "boolean", "description": "Apply Scenarist Auto-Fix degradation if buffer overflows"},
				},
			},
		},
		{
			Name:        "subforge_export_scenarist_sup",
			Description: "Export Scenarist BD/UHD mastering outputs (.sup, .pes + .mui, and optional Sony BDN XML + 8-bit palettized PNGs) directly from the active ASS document without intermediate PNG disk drop.",
			InputSchema: map[string]any{
				"type": "object",
				"required": []string{"out_dir"},
				"properties": map[string]any{
					"out_dir":    map[string]any{"type": "string"},
					"base_name":  map[string]any{"type": "string"},
					"profile":    map[string]any{"type": "string", "enum": []string{"direct", "safe", "bd", "4k"}},
					"hdr_scale":  map[string]any{"type": "number"},
					"pes_offset": map[string]any{"type": "string", "description": "Default 01:00:00:00"},
					"auto_fix":   map[string]any{"type": "boolean"},
					"write_bdn":  map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "subforge_run_lua_macro",
			Description: "Run a trusted Automation 4 macro (such as kara-templater) inside SubForge's CVE-2026-92705 trust-guarded LuaJIT 2.1 runtime.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"macro": map[string]any{"type": "string", "description": "Macro ID (default kara-templater)"},
					"blur":  map[string]any{"type": "number"},
					"color": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "subforge_undo_redo",
			Description: "Undo or Redo the last transactional edit made by either the user or an AI agent.",
			InputSchema: map[string]any{
				"type": "object",
				"required": []string{"action"},
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "enum": []string{"undo", "redo"}},
				},
			},
		},
		{
			Name:        "subforge_save_project",
			Description: "Save the active ASS document losslessly to .ass or export to .srt.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Destination .ass or .srt file path"},
				},
			},
		},
		{
			Name:        "subforge_inspect_sup",
			Description: "Reverse-parse an external Blu-ray HDMV PGS (.sup) file and audit it against the Virtual Scenarist BD/UHD PG Decoder model (1 MiB Coded Buffer, 4 MiB Object Buffer, 90 kHz grid, max 2 Windows, forbidden 0x00 index, palette animations).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"path"},
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Path to external .sup file"},
					"profile": map[string]any{"type": "string", "enum": []string{"direct", "safe", "bd", "4k"}},
				},
			},
		},
		{
			Name:        "subforge_find_replace",
			Description: "Perform scope-aware literal or regex Find & Replace across the active ASS document (protecting ASS override tags when scope='text') inside an undoable transaction.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"pattern", "replacement"},
				"properties": map[string]any{
					"pattern":     map[string]any{"type": "string", "description": "Search literal or RE2 regular expression"},
					"replacement": map[string]any{"type": "string", "description": "Replacement string (supports $1 captures in regex mode)"},
					"regex":       map[string]any{"type": "boolean", "description": "Interpret pattern as regex (default false)"},
					"scope":       map[string]any{"type": "string", "enum": []string{"text", "tags", "all"}, "description": "Target scope: text (tag-safe, default), tags, or all"},
				},
			},
		},
		{
			Name:        "subforge_export_transparent_png",
			Description: "Render only the active ASS subtitles at timestamp ms with a lossless 32-bit transparent background PNG (Aegisub 3.5.0 feature).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"out_path"},
				"properties": map[string]any{
					"out_path": map[string]any{"type": "string", "description": "Destination .png file path"},
					"ms":       map[string]any{"type": "integer", "description": "Timestamp in milliseconds (default 2000)"},
					"width":    map[string]any{"type": "integer", "description": "Optional render width (defaults to script PlayResX)"},
					"height":   map[string]any{"type": "integer", "description": "Optional render height (defaults to script PlayResY)"},
				},
			},
		},
		{
			Name:        "subforge_timing_postprocess",
			Description: "Run TypesettingTools/Aegisub 3.5+ timing post-processing: 'clean_ai' (remove 0ms ghost lines, merge micro-gaps, enforce min duration), 'linear_stretch' (2-point proportional sync for PAL speedup/drift), or 'sync_video' (sync PlayRes/LayoutRes/YCbCr Matrix).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"mode"},
				"properties": map[string]any{
					"mode":            map[string]any{"type": "string", "enum": []string{"clean_ai", "linear_stretch", "sync_video"}},
					"min_duration_ms": map[string]any{"type": "integer", "description": "For clean_ai (default 600)"},
					"merge_gap_ms":    map[string]any{"type": "integer", "description": "For clean_ai (default 120)"},
					"src_start_ms":    map[string]any{"type": "integer", "description": "For linear_stretch"},
					"src_end_ms":      map[string]any{"type": "integer", "description": "For linear_stretch"},
					"dst_start_ms":    map[string]any{"type": "integer", "description": "For linear_stretch"},
					"dst_end_ms":      map[string]any{"type": "integer", "description": "For linear_stretch"},
					"video_width":     map[string]any{"type": "integer", "description": "For sync_video"},
					"video_height":    map[string]any{"type": "integer", "description": "For sync_video"},
					"video_matrix":    map[string]any{"type": "string", "description": "For sync_video (e.g. bt709, bt2020nc)"},
				},
			},
		},
		{
			Name:        "subforge_timing_post_processor",
			Description: "Run Aegisub's 3-stage Timing Post-Processor (Lead-in/Lead-out, adjacent gap bridging with bias, and asymmetric keyframe snapping including final video frame).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"lead_in_ms":      map[string]any{"type": "integer", "description": "Default 50"},
					"lead_out_ms":     map[string]any{"type": "integer", "description": "Default 120"},
					"adjacent_gap_ms": map[string]any{"type": "integer", "description": "Bridge gaps <= this ms (default 280)"},
					"adjacent_bias":   map[string]any{"type": "number", "description": "0.0..1.0 (default 0.8)"},
					"keyframes_ms":    map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
				},
			},
		},
		{
			Name:        "subforge_resample_resolution",
			Description: "Resample the entire ASS script (all Styles, margins, \\pos, \\move, \\org, rectangular & vector \\clip, \\fs, \\bord, \\shad) from current PlayRes to target resolution.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"width", "height"},
				"properties": map[string]any{
					"width":  map[string]any{"type": "integer", "description": "Target PlayResX (e.g. 1920 or 3840)"},
					"height": map[string]any{"type": "integer", "description": "Target PlayResY (e.g. 1080 or 2160)"},
				},
			},
		},
		{
			Name:        "subforge_convert_subtitle",
			Description: "Bidirectionally convert any subtitle file (ASS/SSA/SRT/WebVTT/LRC, auto-decoding UTF-8/UTF-16 BOM) into ASS, SRT, WebVTT, LRC, or plain text with chronological sorting, drawing-line filtering, optional HTML formatting, and bilingual overlap merging.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"in_path", "out_path"},
				"properties": map[string]any{
					"in_path":         map[string]any{"type": "string", "description": "Input file path (.ass/.ssa/.srt/.vtt/.lrc)"},
					"out_path":        map[string]any{"type": "string", "description": "Output file path (.ass/.srt/.vtt/.lrc/.txt)"},
					"target_format":   map[string]any{"type": "string", "enum": []string{"ass", "srt", "vtt", "lrc", "txt"}},
					"keep_html":       map[string]any{"type": "boolean", "description": "Preserve <i>/<b>/<u> formatting when exporting SRT/VTT"},
					"merge_bilingual": map[string]any{"type": "boolean", "description": "Merge identical-timestamp bilingual cues"},
					"utf8_bom":        map[string]any{"type": "boolean", "description": "Write UTF-8 BOM for Windows NLE compatibility"},
				},
			},
		},
		{
			Name:        "subforge_apply_hdr_sdr_mode",
			Description: "One-click reversible SDR <-> HDR10/HLG subtitle calibration (supports HDR dimming to 203 nits BT.2020, brightening HDR subtitles back to 100% SDR BT.709, and dual HDR+SDR ASS export).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"mode"},
				"properties": map[string]any{
					"mode":      map[string]any{"type": "string", "enum": []string{"sdr", "hdr10", "hlg", "dual_export"}, "description": "Target dynamic range or dual_export"},
					"hdr_scale": map[string]any{"type": "number", "description": "HDR luma scale 0.40..1.00 (default 0.72 for HDR10, 0.78 for HLG)"},
					"out_dir":   map[string]any{"type": "string", "description": "Output directory when mode=dual_export (default exports)"},
					"base_name": map[string]any{"type": "string", "description": "Base filename when mode=dual_export"},
				},
			},
		},
		{
			Name:        "subforge_apply_style_preset",
			Description: "Apply built-in bilingual style packs (zh_top_en_bot 上中下英, zh_top_ja_bot 上中下日, en_top_zh_bot, ja_top_zh_bot, zh_top_other_bot; pure white Chinese + bright ochre #F2C96B foreign with subtle outline), apply ASS/VSFilterMod tag templates (fancy/vsfiltermod/fx/tl_note/lyrics/karaoke), or run fansubbing best-practice auto-fix / Mod->libass transpilation.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"layout_preset":  map[string]any{"type": "string", "enum": []string{"zh_top_en_bot", "zh_top_ja_bot", "en_top_zh_bot", "ja_top_zh_bot", "zh_top_other_bot"}},
					"tag_preset":     map[string]any{"type": "string", "description": "e.g. fancy_neon, fancy_gold, mod_vc_neon, mod_distort_sign, mod_jitter_shake, mod_moves4_bezier, fx_3d_sign, tl_top_note, tl_bilingual_inline, lyrics_foreign, karaoke_kf_smooth"},
					"event_ids":      map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Optional target event IDs (empty = all dialogue lines)"},
					"fansub_autofix": map[string]any{"type": "boolean", "description": "Run community fansub linter & one-click auto-fixer"},
					"transpile_mod":  map[string]any{"type": "boolean", "description": "Transpile VSFilterMod extended tags into standard libass ASSv4+"},
				},
			},
		},
		{
			Name:        "subforge_merge_bilingual",
			Description: "Automatically detect Chinese vs English/Japanese/foreign tracks, estimate and compensate constant time drift (±15s), align 1:1 and 1:N cues by overlap, and merge into a bilingual ASS script (either dual-track white/ochre styles or single-line \\N).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"second_path":     map[string]any{"type": "string", "description": "Optional path to second subtitle file (.srt/.ass/.vtt/.lrc); omit to align mixed tracks in current document"},
					"second_content":  map[string]any{"type": "string", "description": "Optional inline SRT/ASS text for second track"},
					"layout_preset":   map[string]any{"type": "string", "enum": []string{"zh_top_en_bot", "zh_top_ja_bot", "en_top_zh_bot", "ja_top_zh_bot", "zh_top_other_bot"}},
					"inline_mode":     map[string]any{"type": "boolean", "description": "true = single-line \\N merge; false = dual-track Default + Secondary_* (default)"},
					"auto_shift":      map[string]any{"type": "boolean", "description": "Estimate and compensate global time offset between tracks (default true)"},
					"snap_to_primary": map[string]any{"type": "boolean", "description": "Snap secondary cue boundaries to primary Chinese cue (default true)"},
				},
			},
		},
		{
			Name:        "subforge_polish_subtitles",
			Description: "Run Chinese & bilingual fansubbing text micro-tools and quality check: dialogue punctuation-to-space (commas/periods -> spaces, strip trailing period), Pangu CJK/Latin spacing, SDH removal, dual-speaker dashes, full/half-width & ellipsis normalization, smart semantic auto line-break (\\N), and overlong cue splitting.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"check_only":             map[string]any{"type": "boolean", "description": "Only inspect and return text quality issues without modifying the document"},
					"dialogue_punct_space":   map[string]any{"type": "boolean", "description": "Replace Chinese dialogue commas/periods with spaces and strip trailing periods (default true)"},
					"strict_drop_exclaim":    map[string]any{"type": "boolean", "description": "Also replace exclamation marks with spaces (minimalist fansub style)"},
					"pangu_spacing":          map[string]any{"type": "boolean", "description": "Insert half-width spaces between CJK and Latin/numbers (default true)"},
					"strip_sdh":              map[string]any{"type": "boolean", "description": "Remove [MUSIC], (sighs), SPEAKER: hearing-impaired annotations (default true)"},
					"normalize_dual_speaker": map[string]any{"type": "boolean", "description": "Normalize >> / - dialogue markers to '— ' (default true)"},
					"auto_line_break":        map[string]any{"type": "boolean", "description": "Smart semantic \\N wrapping without splitting English words (default true)"},
					"auto_split_long_cues":   map[string]any{"type": "boolean", "description": "Split overlong lines into 2 timed consecutive cues"},
					"max_zh_chars":           map[string]any{"type": "integer", "description": "Max Chinese characters per line (default 16)"},
					"max_en_chars":           map[string]any{"type": "integer", "description": "Max English characters per line (default 42)"},
				},
			},
		},
		{
			Name:        "subforge_convert_zh_script",
			Description: "Convert Simplified Chinese to Traditional Chinese (s2t) or Traditional to Simplified (t2s) across the active document with regional term localization (软件↔軟體, 视频↔影片, 默认↔預設, etc.), strictly preserving all ASS {...} override tags and \\N line breaks.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"direction": map[string]any{"type": "string", "enum": []string{"s2t", "t2s"}, "description": "Conversion direction: s2t (Simplified -> Traditional) or t2s (Traditional -> Simplified)"},
				},
				"required": []string{"direction"},
			},
		},
		{
			Name:        "subforge_collect_fonts",
			Description: "Scan all styles and inline \\fn overrides in the active ASS document, resolve real system TTF/OTF/TTC font files, copy them into out_dir with a fonts_manifest.txt report, and optionally UU-encode/embed them into the ASS [Fonts] section.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"out_dir":      map[string]any{"type": "string", "description": "Output directory for collected font files and fonts_manifest.txt"},
					"embed_in_doc": map[string]any{"type": "boolean", "description": "Also embed resolved fonts (<=8 MB) into the ASS [Fonts] section"},
				},
			},
		},
		{
			Name:        "subforge_batch_export",
			Description: "One-click multi-format (ASS / Blu-ray SUP / canonical 16:9 SRT / WebVTT), multi-resolution (720p / 1080p / 4K), and multi-style (SDR/HDR10, current/zh_top_en_bot/zh_top_ja_bot/zh_only, SC/TC) batch export. Note: SRT is always normalized to canonical 16:9 and emitted once per style/script.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"out_dir":             map[string]any{"type": "string", "description": "Output directory"},
					"base_name":           map[string]any{"type": "string", "description": "Output filename prefix"},
					"export_ass":          map[string]any{"type": "boolean"},
					"export_sup":          map[string]any{"type": "boolean"},
					"export_srt":          map[string]any{"type": "boolean"},
					"export_vtt":          map[string]any{"type": "boolean"},
					"res_720p":            map[string]any{"type": "boolean"},
					"res_1080p":           map[string]any{"type": "boolean"},
					"res_4k":              map[string]any{"type": "boolean"},
					"range_sdr":           map[string]any{"type": "boolean"},
					"range_hdr":           map[string]any{"type": "boolean"},
					"style_variants":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"include_traditional": map[string]any{"type": "boolean"},
				},
			},
		},
	}
}

func (s *Server) Resources() []ResourceDef {
	return []ResourceDef{
		{
			URI:         "subforge://project/current.ass",
			Name:        "Active ASS Subtitle Document",
			Description: "Full lossless ASS v4+ text of the currently loaded project",
			MimeType:    "text/plain",
		},
		{
			URI:         "subforge://asr/catalog",
			Name:        "Local ASR Model Catalog & Optimal Configs",
			Description: "Available local Qwen3-ASR / SenseVoice / Whisper models with auto-tuned Windows inference recipes",
			MimeType:    "application/json",
		},
		{
			URI:         "subforge://scenarist/profiles",
			Name:        "Scenarist BD/UHD PGS Compliance Profiles",
			Description: "Hardware decoder constraints and profiles for 大金过水 mastering",
			MimeType:    "application/json",
		},
	}
}

func (s *Server) Prompts() []PromptDef {
	return []PromptDef{
		{
			Name:        "asr_to_polished_ass",
			Description: "Transcribe audio using Qwen3-ASR-0.6B + ForcedAligner, run QC, clean tags, and refine line breaks.",
		},
		{
			Name:        "make_scenarist_bd_master",
			Description: "Audit the active ASS script against Scenarist BD/UHD 1 MiB/4 MiB PG buffer rules, auto-fix overflows, and export .pes+.mui+.sup.",
		},
		{
			Name:        "translate_and_qc",
			Description: "Read active events, translate dialogue while preserving ASS override tags, upsert back, and verify zero QC errors.",
		},
	}
}

// HandleRPC processes a single JSON-RPC 2.0 MCP message and returns the response (or nil for notifications).
func (s *Server) HandleRPC(ctx context.Context, req RPCRequest) *RPCResponse {
	if req.JSONRPC == "" {
		req.JSONRPC = "2.0"
	}
	// JSON-RPC notifications have no ID and expect no response.
	if req.Method == "notifications/initialized" || (req.ID == nil && strings.HasPrefix(req.Method, "notifications/")) {
		return nil
	}

	switch req.Method {
	case "initialize":
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": ProtocolVersion,
				"capabilities": map[string]any{
					"tools":     map[string]any{"listChanged": false},
					"resources": map[string]any{"subscribe": false, "listChanged": false},
					"prompts":   map[string]any{"listChanged": false},
				},
				"serverInfo": map[string]any{
					"name":    ServerName,
					"version": ServerVersion,
				},
			},
		}

	case "ping":
		return &RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}

	case "tools/list":
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": s.Tools()},
		}

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcErr(req.ID, -32602, "invalid tools/call params: "+err.Error())
		}
		res, err := s.CallTool(ctx, params.Name, params.Arguments)
		if err != nil {
			return &RPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"isError": true,
					"content": []map[string]any{{"type": "text", "text": err.Error()}},
				},
			}
		}
		payload, _ := json.MarshalIndent(res, "", "  ")
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(payload)}},
				"structuredContent": res,
			},
		}

	case "resources/list":
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"resources": s.Resources()},
		}

	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcErr(req.ID, -32602, "invalid resources/read params: "+err.Error())
		}
		text, mime, err := s.readResource(params.URI)
		if err != nil {
			return rpcErr(req.ID, -32002, err.Error())
		}
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"contents": []map[string]any{{
					"uri":      params.URI,
					"mimeType": mime,
					"text":     text,
				}},
			},
		}

	case "prompts/list":
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"prompts": s.Prompts()},
		}

	case "prompts/get":
		var params struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(req.Params, &params)
		return &RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"description": "SubForge AI-Native workflow prompt: " + params.Name,
				"messages": []map[string]any{{
					"role": "user",
					"content": map[string]any{
						"type": "text",
						"text": fmt.Sprintf("Execute SubForge workflow %q using subforge_* tools. Always verify QC and Scenarist BD compliance before final export.", params.Name),
					},
				}},
			},
		}

	default:
		return rpcErr(req.ID, -32601, "method not found: "+req.Method)
	}
}

func (s *Server) readResource(uri string) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch uri {
	case "subforge://project/current.ass":
		var b strings.Builder
		if err := s.doc.Write(&b); err != nil {
			return "", "", err
		}
		return b.String(), "text/plain", nil
	case "subforge://asr/catalog":
		type item struct {
			Model          asr.ModelSpec       `json:"model"`
			OptimalDML     asr.InferenceConfig `json:"optimal_directml"`
			OptimalCUDA    asr.InferenceConfig `json:"optimal_cuda"`
		}
		var out []item
		for _, m := range s.asrEng.Catalog() {
			out = append(out, item{
				Model:       m,
				OptimalDML:  asr.OptimalInferenceConfig(m.ID, asr.DeviceDirectML, 8),
				OptimalCUDA: asr.OptimalInferenceConfig(m.ID, asr.DeviceCUDA, 8),
			})
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		return string(b), "application/json", nil
	case "subforge://scenarist/profiles":
		b, _ := json.MarshalIndent(map[string]any{
			"coded_buffer_bytes":  pgs.MaxCodedDataBufferBytes,
			"object_buffer_bytes": pgs.MaxDecodedObjectBufferBytes,
			"max_windows":         pgs.MaxWindowsPerEpoch,
			"forbidden_index":     "0x00",
			"transparent_index":   "0xFF",
			"profiles":            []string{"direct", "safe", "bd", "4k"},
		}, "", "  ")
		return string(b), "application/json", nil
	default:
		return "", "", fmt.Errorf("unknown resource URI %q", uri)
	}
}

// CallTool executes any registered AI-Native SubForge tool directly.
func (s *Server) CallTool(ctx context.Context, name string, rawArgs json.RawMessage) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.onAudit != nil {
		s.onAudit("MCP Tool: " + name)
	}

	switch name {
	case "subforge_open_project":
		var args struct {
			Path      string `json:"path"`
			CreateNew bool   `json:"create_new"`
			Title     string `json:"title"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		if args.CreateNew {
			doc := ass.SampleDocument()
			doc.Events = nil
			if args.Title != "" {
				doc.ScriptInfo = append(doc.ScriptInfo, ass.KVLine{Key: "Title", Value: args.Title})
			}
			s.doc = doc
			s.docPath = args.Path
			return map[string]any{"status": "created", "events": 0}, nil
		}
		if args.Path == "" {
			s.doc = ass.SampleDocument()
			return map[string]any{"status": "loaded_sample", "events": len(s.doc.Events)}, nil
		}
		f, err := os.Open(args.Path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		var doc *ass.Document
		switch strings.ToLower(filepath.Ext(args.Path)) {
		case ".srt":
			doc, err = ass.ParseSRT(f)
		case ".lrc":
			doc, err = ass.ParseLRC(f)
		default:
			doc, err = ass.Parse(f)
		}
		if err != nil {
			return nil, err
		}
		s.doc = doc
		s.docPath = args.Path
		return map[string]any{"status": "opened", "path": args.Path, "events": len(s.doc.Events), "styles": len(s.doc.Styles)}, nil

	case "subforge_get_document":
		var args struct {
			StyleFilter string `json:"style_filter"`
			Offset      int    `json:"offset"`
			Limit       int    `json:"limit"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		if args.Limit <= 0 {
			args.Limit = 200
		}
		if args.Limit > 2000 {
			args.Limit = 2000
		}
		if args.Offset < 0 {
			args.Offset = 0
		}
		type evDTO struct {
			ID      uint64 `json:"id"`
			Layer   int    `json:"layer"`
			StartMS int64  `json:"start_ms"`
			EndMS   int64  `json:"end_ms"`
			Style   string `json:"style"`
			Actor   string `json:"actor"`
			Text    string `json:"text"`
		}
		var rows []evDTO
		for _, ev := range s.doc.Events {
			if args.StyleFilter != "" && ev.Style != args.StyleFilter {
				continue
			}
			rows = append(rows, evDTO{
				ID: ev.ID, Layer: ev.Layer, StartMS: ev.StartMS, EndMS: ev.EndMS,
				Style: ev.Style, Actor: ev.Actor, Text: ev.RawText,
			})
		}
		total := len(rows)
		start := min(args.Offset, total)
		rem := total - start
		end := start + min(rem, args.Limit)
		styles := make([]string, 0, len(s.doc.Styles))
		for _, st := range s.doc.Styles {
			styles = append(styles, st.Name)
		}
		return map[string]any{
			"path":         s.docPath,
			"total_events": total,
			"styles":       styles,
			"events":       rows[start:end],
		}, nil

	case "subforge_upsert_events":
		var args struct {
			Mode   string `json:"mode"`
			Events []struct {
				ID      uint64 `json:"id"`
				Layer   int    `json:"layer"`
				StartMS int64  `json:"start_ms"`
				EndMS   int64  `json:"end_ms"`
				Style   string `json:"style"`
				Actor   string `json:"actor"`
				Text    string `json:"text"`
			} `json:"events"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, err
		}
		if args.Mode == "" {
			args.Mode = "append"
		}
		applied := 0
		err := s.history.Commit(s.doc, "AI Upsert Events ("+args.Mode+")", func(d *ass.Document) error {
			if args.Mode == "replace_all" {
				d.Events = nil
			}
			for _, in := range args.Events {
				style := in.Style
				if style == "" {
					style = "Default"
				}
				if args.Mode == "update_by_id" && in.ID != 0 {
					if _, target := d.FindEventByID(in.ID); target != nil {
						target.Layer = in.Layer
						if in.EndMS > in.StartMS {
							target.StartMS = in.StartMS
							target.EndMS = in.EndMS
						}
						target.Style = style
						target.Actor = in.Actor
						target.RawText = in.Text
						applied++
						continue
					}
				}
				id := in.ID
				if id == 0 {
					id = ass.NewEventID()
				}
				d.Events = append(d.Events, &ass.Event{
					ID:      id,
					Layer:   in.Layer,
					StartMS: in.StartMS,
					EndMS:   in.EndMS,
					Style:   style,
					Actor:   in.Actor,
					RawText: in.Text,
				})
				applied++
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		s.notifyMutated(fmt.Sprintf("AI 写入 %d 行字幕 (%s)", applied, args.Mode))
		return map[string]any{"applied": applied, "total_events": len(s.doc.Events)}, nil

	case "subforge_apply_fx":
		var args struct {
			FX         string   `json:"fx"`
			EventIDs   []uint64 `json:"event_ids"`
			Blur       float64  `json:"blur"`
			Border     float64  `json:"border"`
			ColorStart string   `json:"color_start"`
			ColorEnd   string   `json:"color_end"`
			FadeInMS   int      `json:"fade_in_ms"`
			FadeOutMS  int      `json:"fade_out_ms"`
			FPS        float64  `json:"fps"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, err
		}
		if args.FPS <= 0 {
			args.FPS = 23.976
		}
		sel := map[uint64]bool{}
		if len(args.EventIDs) == 0 {
			for _, ev := range s.doc.Events {
				sel[ev.ID] = true
			}
		} else {
			for _, id := range args.EventIDs {
				sel[id] = true
			}
		}
		affected := 0
		_ = s.history.Commit(s.doc, "AI Apply FX: "+args.FX, func(d *ass.Document) error {
			switch args.FX {
			case "glow":
				if args.Blur <= 0 {
					args.Blur = 3.0
				}
				if args.Border <= 0 {
					args.Border = 4.0
				}
				if args.ColorEnd == "" {
					args.ColorEnd = "#38BDF8"
				}
				affected = fx.ApplyBlurAndGlow(d, sel, args.Blur, args.Border, args.ColorEnd)
			case "colorize":
				if args.ColorStart == "" {
					args.ColorStart = "#F8FAFC"
				}
				if args.ColorEnd == "" {
					args.ColorEnd = "#38BDF8"
				}
				affected = fx.ApplyColorizeGradient(d, sel, args.ColorStart, args.ColorEnd)
			case "fade":
				if args.FadeInMS <= 0 {
					args.FadeInMS = 250
				}
				if args.FadeOutMS <= 0 {
					args.FadeOutMS = 250
				}
				affected = fx.ApplyFadeWorks(d, sel, args.FadeInMS, args.FadeOutMS)
			case "hydra":
				tags := map[string]string{}
				if args.Blur > 0 {
					tags["blur"] = fmt.Sprintf("%.1f", args.Blur)
				}
				if args.Border > 0 {
					tags["bord"] = fmt.Sprintf("%.1f", args.Border)
				}
				affected = fx.ApplyHYDRA(d, sel, tags)
			case "fbf":
				affected = fx.BakeFBF(d, sel, args.FPS)
			case "cleanup":
				affected = fx.ScriptCleanup(d)
			case "centertimes":
				affected = fx.CenterTimes(d, args.FPS)
			case "linebreak":
				for _, ev := range d.Events {
					if sel[ev.ID] {
						ev.RawText = fx.BalanceLineBreak(ev.RawText, 24)
						affected++
					}
				}
			case "typewriter":
				affected = fx.ApplyTypewriter(d, sel, 55)
			case "rgb_glitch":
				affected = fx.ApplyRGBGlitch(d, sel, 4.0)
			case "neon_pulse":
				affected = fx.ApplyNeonPulse(d, sel, args.ColorEnd)
			case "clip_wipe":
				affected = fx.ApplyClipWipe(d, sel, 450)
			case "karaoke_sparkle":
				affected = fx.ApplyKaraokeSparkleFX(d, sel, args.ColorEnd)
			case "split_bilingual":
				affected = fx.SplitBilingual(d, sel, "Default", "Secondary_Sub")
			}
			return nil
		})
		s.notifyMutated("AI FX: " + args.FX)
		return map[string]any{"fx": args.FX, "affected": affected, "total_events": len(s.doc.Events)}, nil

	case "subforge_probe_video":
		var args struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil || args.Path == "" {
			return nil, fmt.Errorf("path is required")
		}
		vd, err := media.OpenVideo(args.Path)
		if err != nil {
			return nil, err
		}
		defer vd.Close()
		m := vd.Meta()
		return map[string]any{
			"path":             m.Path,
			"container":        m.Container,
			"codec":            m.Codec,
			"profile":          m.Profile,
			"pixel_format":     m.PixelFormat,
			"bit_depth":        m.BitDepth,
			"width":            m.Width,
			"height":           m.Height,
			"fps":              m.FPS(),
			"is_vfr":           m.IsVFR,
			"frame_count":      m.FrameCount,
			"duration_ms":      m.DurationMS,
			"keyframe_count":   len(m.KeyframesMS),
			"is_hdr":           m.IsHDR,
			"hdr_format":       m.HDRFormat,
			"color_matrix":     m.ColorMatrix,
			"hw_accel":         m.HWAccel,
			"available_hw":     m.AvailableHW,
			"audio_streams":    m.AudioStreams,
			"subtitle_streams": m.SubtitleStreams,
			"chapters":         m.Chapters,
		}, nil

	case "subforge_run_qc":
		var args struct {
			FPS float64 `json:"fps"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		if args.FPS <= 0 {
			args.FPS = 23.976
		}
		issues := fx.RunQC(s.doc, args.FPS)
		return map[string]any{"issue_count": len(issues), "issues": issues}, nil

	case "subforge_check_fonts":
		usages := fx.AnalyzeFonts(s.doc)
		return map[string]any{"font_count": len(usages), "fonts": usages}, nil

	case "subforge_run_local_asr":
		if s.asrEng == nil || s.audio == nil {
			return nil, fmt.Errorf("ASR engine or audio track is not initialized")
		}
		var args struct {
			ModelID          string `json:"model_id"`
			Device           string `json:"device"`
			Prompt           string `json:"prompt"`
			UseForcedAligner *bool  `json:"use_forced_aligner"`
			Karaoke          bool   `json:"karaoke"`
			CommitToDoc      bool   `json:"commit_to_doc"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		if args.ModelID == "" {
			args.ModelID = "qwen3-asr-0.6b-int8"
		}
		dev := mapDevice(args.Device)
		aligner := true
		if args.UseForcedAligner != nil {
			aligner = *args.UseForcedAligner
		}
		opt := asr.TranscribeOptions{
			ModelID:          args.ModelID,
			Device:           dev,
			EnableVAD:        true,
			EnableDiarize:    true,
			WordTimestamps:   args.Karaoke,
			UseForcedAligner: aligner,
			Prompt:           args.Prompt,
			TargetStyle:      "ASR_Track",
		}
		opt, cfg := asr.ResolveOptions(opt)
		segs, err := s.asrEng.Transcribe(ctx, s.audio.Samples, s.audio.SampleRate, opt, nil)
		if err != nil {
			return nil, err
		}
		committed := 0
		if args.CommitToDoc {
			newEvents := asr.BuildASSEvents(segs, opt)
			_ = s.history.Commit(s.doc, "AI Local ASR Commit", func(d *ass.Document) error {
				d.Events = append(d.Events, newEvents...)
				return nil
			})
			committed = len(newEvents)
		}
		return map[string]any{
			"model_id":         opt.ModelID,
			"optimal_config":   cfg,
			"config_summary":   cfg.Summary(),
			"segment_count":    len(segs),
			"committed_events": committed,
			"segments":         segs,
		}, nil

	case "subforge_verify_scenarist_sup":
		if s.renderer == nil {
			return nil, fmt.Errorf("subtitle renderer is not initialized")
		}
		var args struct {
			Profile  string  `json:"profile"`
			HDRScale float64 `json:"hdr_scale"`
			AutoFix  bool    `json:"auto_fix"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		opt := buildPGSOptions(args.Profile, args.HDRScale, "01:00:00:00", args.AutoFix)
		_, rep, err := pgs.EncodeDocument(s.doc, s.renderer, pgs.FastGoQuantizer{}, opt)
		if err != nil {
			return nil, err
		}
		return rep, nil

	case "subforge_export_scenarist_sup":
		if s.renderer == nil {
			return nil, fmt.Errorf("subtitle renderer is not initialized")
		}
		var args struct {
			OutDir    string  `json:"out_dir"`
			BaseName  string  `json:"base_name"`
			Profile   string  `json:"profile"`
			HDRScale  float64 `json:"hdr_scale"`
			PESOffset string  `json:"pes_offset"`
			AutoFix   *bool   `json:"auto_fix"`
			WriteBDN  bool    `json:"write_bdn"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, err
		}
		if args.OutDir == "" {
			args.OutDir = "exports"
		}
		if args.BaseName == "" {
			args.BaseName = "subforge_ai_master"
		}
		if strings.ContainsAny(args.BaseName, `/\`) || strings.Contains(args.BaseName, "..") || args.BaseName == "." {
			return nil, fmt.Errorf("invalid base_name %q: path separators and '..' are not allowed", args.BaseName)
		}
		autoFix := true
		if args.AutoFix != nil {
			autoFix = *args.AutoFix
		}
		opt := buildPGSOptions(args.Profile, args.HDRScale, args.PESOffset, autoFix)
		sets, rep, err := pgs.EncodeDocument(s.doc, s.renderer, pgs.FastGoQuantizer{}, opt)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(args.OutDir, 0o755); err != nil {
			return nil, err
		}
		supPath := filepath.Join(args.OutDir, args.BaseName+".sup")
		pesPath := filepath.Join(args.OutDir, args.BaseName+".pes")
		muiPath := filepath.Join(args.OutDir, args.BaseName+".mui")
		supF, err := os.Create(supPath)
		if err != nil {
			return nil, err
		}
		err = pgs.WriteSUP(supF, sets)
		_ = supF.Close()
		if err != nil {
			return nil, err
		}
		pesF, err := os.Create(pesPath)
		if err != nil {
			return nil, err
		}
		muiF, err := os.Create(muiPath)
		if err != nil {
			_ = pesF.Close()
			return nil, err
		}
		err = pgs.WritePESAndMUI(pesF, muiF, sets, opt)
		_ = pesF.Close()
		_ = muiF.Close()
		if err != nil {
			return nil, err
		}
		files := []string{supPath, pesPath, muiPath}
		if args.WriteBDN {
			bdnDir := filepath.Join(args.OutDir, args.BaseName+"_bdn")
			timeline := pgs.SampleTimeline(s.doc, opt)
			var frames []pgs.RenderedFrame
			for i := 0; i+1 < len(timeline); i++ {
				midMS := int64((float64(timeline[i]) + 0.5) * 1000.0 / opt.FrameRate.Float64())
				if rgba, rerr := s.renderer.RenderCanvasRGBA(s.doc, midMS, opt.CanvasWidth, opt.CanvasHeight); rerr == nil && len(rgba) > 0 {
					frames = append(frames, pgs.RenderedFrame{StartFrame: timeline[i], EndFrame: timeline[i+1], RGBA: rgba})
				}
			}
			if err := pgs.WriteBDNXML(bdnDir, args.BaseName+".xml", frames, pgs.FastGoQuantizer{}, opt); err != nil {
				return nil, err
			}
			files = append(files, filepath.Join(bdnDir, args.BaseName+".xml"))
		}
		return map[string]any{
			"passed": rep.Passed,
			"files":  files,
			"report": rep,
		}, nil

	case "subforge_run_lua_macro":
		if s.luaEng == nil {
			return nil, fmt.Errorf("Lua engine is not initialized")
		}
		var args struct {
			Blur  float64 `json:"blur"`
			Color string  `json:"color"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		if args.Blur <= 0 {
			args.Blur = 2.0
		}
		if args.Color == "" {
			args.Color = "#38BDF8"
		}
		var count int
		_ = s.history.Commit(s.doc, "AI Run Lua Macro", func(d *ass.Document) error {
			count = s.luaEng.RunKaraTemplater(d, args.Blur, args.Color)
			return nil
		})
		return map[string]any{"generated_events": count, "total_events": len(s.doc.Events)}, nil

	case "subforge_undo_redo":
		var args struct {
			Action string `json:"action"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		if args.Action == "redo" {
			label, ok := s.history.Redo(s.doc)
			return map[string]any{"ok": ok, "label": label}, nil
		}
		label, ok := s.history.Undo(s.doc)
		return map[string]any{"ok": ok, "label": label}, nil

	case "subforge_save_project":
		var args struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil || args.Path == "" {
			return nil, fmt.Errorf("path is required")
		}
		if err := os.MkdirAll(filepath.Dir(args.Path), 0o755); err != nil {
			return nil, err
		}
		f, err := os.Create(args.Path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if strings.EqualFold(filepath.Ext(args.Path), ".srt") {
			if err := s.doc.WriteSRT(f); err != nil {
				return nil, err
			}
		} else {
			if err := s.doc.Write(f); err != nil {
				return nil, err
			}
		}
		s.docPath = args.Path
		return map[string]any{"saved": args.Path, "events": len(s.doc.Events)}, nil

	case "subforge_inspect_sup":
		var args struct {
			Path    string `json:"path"`
			Profile string `json:"profile"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil || args.Path == "" {
			return nil, fmt.Errorf("path is required")
		}
		f, err := os.Open(args.Path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		opt := buildPGSOptions(args.Profile, 0.75, "01:00:00:00", false)
		return pgs.InspectSUP(f, opt)

	case "subforge_find_replace":
		var args struct {
			Pattern     string `json:"pattern"`
			Replacement string `json:"replacement"`
			Regex       bool   `json:"regex"`
			Scope       string `json:"scope"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil || args.Pattern == "" {
			return nil, fmt.Errorf("pattern is required")
		}
		if args.Scope == "" {
			args.Scope = "text"
		}
		var changed, count int
		var rerr error
		_ = s.history.Commit(s.doc, "AI Find & Replace: "+args.Pattern, func(d *ass.Document) error {
			changed, count, rerr = ass.FindReplace(d, ass.FindReplaceOptions{
				Pattern:     args.Pattern,
				Replacement: args.Replacement,
				UseRegex:    args.Regex,
				Scope:       ass.FindReplaceScope(args.Scope),
			})
			return rerr
		})
		if rerr != nil {
			return nil, rerr
		}
		s.notifyMutated(fmt.Sprintf("AI Find & Replace (%d lines / %d hits)", changed, count))
		return map[string]any{
			"changed_lines": changed,
			"replacements":  count,
			"scope":         args.Scope,
		}, nil

	case "subforge_export_transparent_png":
		if s.renderer == nil {
			return nil, fmt.Errorf("subtitle renderer is not initialized")
		}
		var args struct {
			OutPath string `json:"out_path"`
			MS      int64  `json:"ms"`
			Width   int    `json:"width"`
			Height  int    `json:"height"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil || args.OutPath == "" {
			return nil, fmt.Errorf("out_path is required")
		}
		if args.MS == 0 {
			args.MS = 2000
		}
		w, h := args.Width, args.Height
		if w <= 0 || h <= 0 {
			w, h = s.doc.PlayRes()
		}
		if w > 7680 || h > 4320 {
			return nil, fmt.Errorf("PNG export resolution %dx%d exceeds 8K safety cap (7680x4320)", w, h)
		}
		if err := media.SaveTransparentSubtitlePNG(s.doc, s.renderer, args.MS, w, h, args.OutPath); err != nil {
			return nil, err
		}
		return map[string]any{"path": args.OutPath, "ms": args.MS, "width": w, "height": h, "transparent": true}, nil

	case "subforge_timing_postprocess":
		var args struct {
			Mode          string `json:"mode"`
			MinDurationMS int64  `json:"min_duration_ms"`
			MergeGapMS    int64  `json:"merge_gap_ms"`
			SrcStartMS    int64  `json:"src_start_ms"`
			SrcEndMS      int64  `json:"src_end_ms"`
			DstStartMS    int64  `json:"dst_start_ms"`
			DstEndMS      int64  `json:"dst_end_ms"`
			VideoWidth    int    `json:"video_width"`
			VideoHeight   int    `json:"video_height"`
			VideoMatrix   string `json:"video_matrix"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil || args.Mode == "" {
			return nil, fmt.Errorf("mode is required")
		}
		switch args.Mode {
		case "clean_ai":
			if args.MinDurationMS <= 0 {
				args.MinDurationMS = 600
			}
			if args.MergeGapMS <= 0 {
				args.MergeGapMS = 120
			}
			var rep ass.TimingCleanupReport
			_ = s.history.Commit(s.doc, "AI Timing Cleanup", func(d *ass.Document) error {
				rep = ass.CleanFragmentedTimings(d, args.MinDurationMS, args.MergeGapMS)
				return nil
			})
			s.notifyMutated("AI Clean Fragmented Timings")
			return rep, nil
		case "linear_stretch":
			var moved int
			_ = s.history.Commit(s.doc, "AI Linear Stretch Timing", func(d *ass.Document) error {
				moved = ass.LinearStretchTiming(d, args.SrcStartMS, args.SrcEndMS, args.DstStartMS, args.DstEndMS, nil)
				return nil
			})
			s.notifyMutated("AI 2-Point Linear Stretch")
			return map[string]any{"moved": moved}, nil
		case "sync_video":
			_ = s.history.Commit(s.doc, "AI Sync Script Headers", func(d *ass.Document) error {
				ass.SyncWithVideo(d, args.VideoWidth, args.VideoHeight, args.VideoMatrix)
				return nil
			})
			s.notifyMutated("AI Sync PlayRes/LayoutRes/Matrix")
			pw, ph := s.doc.PlayRes()
			lw, lh := s.doc.LayoutRes()
			return map[string]any{
				"play_res":   fmt.Sprintf("%dx%d", pw, ph),
				"layout_res": fmt.Sprintf("%dx%d", lw, lh),
				"matrix":     s.doc.YCbCrMatrix(),
			}, nil
		default:
			return nil, fmt.Errorf("unknown mode %q", args.Mode)
		}

	case "subforge_timing_post_processor":
		var args struct {
			LeadInMS      int64   `json:"lead_in_ms"`
			LeadOutMS     int64   `json:"lead_out_ms"`
			AdjacentGapMS int64   `json:"adjacent_gap_ms"`
			AdjacentBias  float64 `json:"adjacent_bias"`
			KeyframesMS   []int64 `json:"keyframes_ms"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		opt := ass.DefaultTPPOptions(args.KeyframesMS, 0)
		if args.LeadInMS > 0 {
			opt.LeadInMS = args.LeadInMS
		}
		if args.LeadOutMS > 0 {
			opt.LeadOutMS = args.LeadOutMS
		}
		if args.AdjacentGapMS > 0 {
			opt.AdjacentGapMS = args.AdjacentGapMS
		}
		if args.AdjacentBias > 0 {
			opt.AdjacentBias = args.AdjacentBias
		}
		var rep ass.TPPReport
		_ = s.history.Commit(s.doc, "AI Timing Post-Processor", func(d *ass.Document) error {
			rep = ass.TimingPostProcess(d, opt)
			return nil
		})
		s.notifyMutated("AI Timing Post-Processor (TPP)")
		return rep, nil

	case "subforge_resample_resolution":
		var args struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil || args.Width <= 0 || args.Height <= 0 {
			return nil, fmt.Errorf("width and height > 0 are required")
		}
		var rep ass.ResampleReport
		_ = s.history.Commit(s.doc, fmt.Sprintf("AI Resample %dx%d", args.Width, args.Height), func(d *ass.Document) error {
			rep = ass.ResampleResolution(d, args.Width, args.Height)
			return nil
		})
		s.notifyMutated(fmt.Sprintf("AI Resample -> %dx%d", args.Width, args.Height))
		return rep, nil

	case "subforge_convert_subtitle":
		var args struct {
			InPath         string `json:"in_path"`
			OutPath        string `json:"out_path"`
			TargetFormat   string `json:"target_format"`
			KeepHTML       bool   `json:"keep_html"`
			MergeBilingual bool   `json:"merge_bilingual"`
			UTF8BOM        bool   `json:"utf8_bom"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil || args.InPath == "" || args.OutPath == "" {
			return nil, fmt.Errorf("in_path and out_path are required")
		}
		return ass.ConvertSubtitleFile(args.InPath, args.OutPath, ass.ConvertOptions{
			TargetFormat: ass.SubtitleFormat(strings.ToLower(strings.TrimSpace(args.TargetFormat))),
			PlayResX:     1920,
			PlayResY:     1080,
			SRT: ass.SRTExportOptions{
				KeepBasicFormatting: args.KeepHTML,
				MergeOverlaps:       args.MergeBilingual,
				UTF8BOM:             args.UTF8BOM,
			},
		})

	case "subforge_apply_hdr_sdr_mode":
		var args struct {
			Mode     string  `json:"mode"`
			HDRScale float64 `json:"hdr_scale"`
			OutDir   string  `json:"out_dir"`
			BaseName string  `json:"base_name"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
		mode := strings.ToLower(strings.TrimSpace(args.Mode))
		if mode == "dual_export" {
			outDir := args.OutDir
			if outDir == "" {
				outDir = "exports"
			}
			if err := os.MkdirAll(outDir, 0o755); err != nil {
				return nil, err
			}
			base := strings.TrimSpace(args.BaseName)
			if base == "" {
				base = "subforge_sub"
			}
			base = filepath.Base(base)
			scale := args.HDRScale
			if scale < 0.40 || scale > 1.0 {
				scale = 0.72
			}
			sdrDoc, hdrDoc := ass.BuildDualHDRSDRDocuments(s.doc, scale)
			sdrPath := filepath.Join(outDir, base+"_SDR_BT709.ass")
			hdrPath := filepath.Join(outDir, base+"_HDR_BT2020.ass")
			if err := os.WriteFile(sdrPath, []byte(sdrDoc.String()), 0o644); err != nil {
				return nil, err
			}
			if err := os.WriteFile(hdrPath, []byte(hdrDoc.String()), 0o644); err != nil {
				return nil, err
			}
			return map[string]any{"mode": "dual_export", "sdr_path": sdrPath, "hdr_path": hdrPath, "hdr_scale": scale}, nil
		}
		target := ass.RangeSDR
		switch mode {
		case "hdr10", "hdr", "pq":
			target = ass.RangeHDR10
		case "hlg":
			target = ass.RangeHLG
		}
		var rep ass.DynamicRangeReport
		_ = s.history.Commit(s.doc, "AI HDR/SDR Calibration ("+string(target)+")", func(d *ass.Document) error {
			rep = ass.ApplyDynamicRangeMode(d, target, args.HDRScale)
			return nil
		})
		s.notifyMutated("AI Dynamic Range -> " + string(target))
		return rep, nil

	case "subforge_apply_style_preset":
		var args struct {
			LayoutPreset  string   `json:"layout_preset"`
			TagPreset     string   `json:"tag_preset"`
			EventIDs      []uint64 `json:"event_ids"`
			FansubAutoFix bool     `json:"fansub_autofix"`
			TranspileMod  bool     `json:"transpile_mod"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		res := map[string]any{}
		_ = s.history.Commit(s.doc, "AI Style & Tag Preset", func(d *ass.Document) error {
			if args.LayoutPreset != "" {
				mode, scale := ass.DetectDocumentRange(d)
				res["layout_report"] = ass.ApplyBilingualPreset(d, ass.BilingualPresetID(args.LayoutPreset), mode, scale)
			}
			if args.TagPreset != "" {
				var sel map[uint64]bool
				if len(args.EventIDs) > 0 {
					sel = make(map[uint64]bool, len(args.EventIDs))
					for _, id := range args.EventIDs {
						sel[id] = true
					}
				}
				n, name := ass.ApplyTagPresetToEvents(d, sel, args.TagPreset)
				res["tag_preset_applied"] = n
				res["tag_preset_name"] = name
			}
			if args.FansubAutoFix {
				mode, _ := ass.DetectDocumentRange(d)
				fm := ass.FilterEngineSubForgeMod
				if args.TranspileMod {
					fm = ass.FilterEngineLibassStrict
				}
				fixed, actions := ass.AutoFixFansubIssues(d, mode, fm)
				res["fansub_fixed"] = fixed
				res["fansub_actions"] = actions
			} else if args.TranspileMod {
				res["mod_transpiled"] = ass.TranspileModToStandardASS(d)
			}
			return nil
		})
		s.notifyMutated("AI Style/Tag Preset")
		return res, nil

	case "subforge_merge_bilingual":
		var args struct {
			SecondPath    string `json:"second_path"`
			SecondContent string `json:"second_content"`
			LayoutPreset  string `json:"layout_preset"`
			InlineMode    bool   `json:"inline_mode"`
			AutoShift     *bool  `json:"auto_shift"`
			SnapToPrimary *bool  `json:"snap_to_primary"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		autoShift := true
		if args.AutoShift != nil {
			autoShift = *args.AutoShift
		}
		snapPrimary := true
		if args.SnapToPrimary != nil {
			snapPrimary = *args.SnapToPrimary
		}
		opts := ass.BilingualMergeOptions{
			LayoutPreset:    ass.BilingualPresetID(args.LayoutPreset),
			InlineMode:      args.InlineMode,
			AutoShiftOffset: autoShift,
			KeepUnmatched:   true,
			SnapToPrimary:   snapPrimary,
		}
		var secondDoc *ass.Document
		if strings.TrimSpace(args.SecondPath) != "" {
			f, err := os.Open(args.SecondPath)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			d2, _, err := ass.ParseAuto(args.SecondPath, f)
			if err != nil {
				return nil, err
			}
			secondDoc = d2
		} else if strings.TrimSpace(args.SecondContent) != "" {
			d2, _, err := ass.ParseAuto("", strings.NewReader(args.SecondContent))
			if err != nil {
				return nil, err
			}
			secondDoc = d2
		}
		var rep ass.BilingualMergeReport
		_ = s.history.Commit(s.doc, "AI Bilingual Auto-Align & Merge", func(d *ass.Document) error {
			if secondDoc != nil {
				merged, r := ass.MergeTwoDocumentsBilingual(d, secondDoc, opts)
				rep = r
				d.Styles = merged.Styles
				d.ScriptInfo = merged.ScriptInfo
				d.Events = merged.Events
				d.BumpVersion()
			} else {
				rep = ass.MergeInDocumentBilingual(d, opts)
			}
			return nil
		})
		s.notifyMutated("AI Bilingual Merge")
		return rep, nil

	case "subforge_polish_subtitles":
		var args struct {
			CheckOnly            bool  `json:"check_only"`
			DialoguePunctSpace   *bool `json:"dialogue_punct_space"`
			StrictDropExclaim    bool  `json:"strict_drop_exclaim"`
			PanguSpacing         *bool `json:"pangu_spacing"`
			StripSDH             *bool `json:"strip_sdh"`
			NormalizeDualSpeaker *bool `json:"normalize_dual_speaker"`
			AutoLineBreak        *bool `json:"auto_line_break"`
			AutoSplitLongCues    bool  `json:"auto_split_long_cues"`
			MaxZHChars           int   `json:"max_zh_chars"`
			MaxENChars           int   `json:"max_en_chars"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		opts := ass.DefaultFansubPolishOptions()
		if args.DialoguePunctSpace != nil {
			opts.DialoguePunctToSpace = *args.DialoguePunctSpace
		}
		opts.StrictDropExclaim = args.StrictDropExclaim
		if args.PanguSpacing != nil {
			opts.PanguSpacing = *args.PanguSpacing
		}
		if args.StripSDH != nil {
			opts.StripSDH = *args.StripSDH
		}
		if args.NormalizeDualSpeaker != nil {
			opts.NormalizeDualSpeaker = *args.NormalizeDualSpeaker
		}
		if args.AutoLineBreak != nil {
			opts.AutoLineBreak = *args.AutoLineBreak
		}
		opts.AutoSplitLongCues = args.AutoSplitLongCues
		if args.MaxZHChars > 0 {
			opts.MaxZHCharsPerLine = args.MaxZHChars
		}
		if args.MaxENChars > 0 {
			opts.MaxENCharsPerLine = args.MaxENChars
		}
		if args.CheckOnly {
			issues := ass.CheckSubtitleTextQuality(s.doc, opts.MaxZHCharsPerLine, opts.MaxENCharsPerLine)
			return map[string]any{"issue_count": len(issues), "issues": issues}, nil
		}
		var rep ass.TextPolishReport
		_ = s.history.Commit(s.doc, "AI Fansub Text Polish & Auto-Break", func(d *ass.Document) error {
			rep = ass.PolishDocumentText(d, nil, opts)
			return nil
		})
		s.notifyMutated("AI Subtitle Polish & Auto-Break")
		remaining := ass.CheckSubtitleTextQuality(s.doc, opts.MaxZHCharsPerLine, opts.MaxENCharsPerLine)
		return map[string]any{"report": rep, "remaining_issues": len(remaining)}, nil

	case "subforge_convert_zh_script":
		var args struct {
			Direction string `json:"direction"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		dir := strings.ToLower(strings.TrimSpace(args.Direction))
		toTrad := dir != "t2s"
		var changed int
		_ = s.history.Commit(s.doc, "AI ZH Script Convert ("+dir+")", func(d *ass.Document) error {
			changed = ass.ConvertDocumentZHScript(d, nil, toTrad)
			return nil
		})
		s.notifyMutated("AI ZH Script Convert")
		return map[string]any{"direction": dir, "modified_events": changed}, nil

	case "subforge_collect_fonts":
		var args struct {
			OutDir     string `json:"out_dir"`
			EmbedInDoc bool   `json:"embed_in_doc"`
		}
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		var rep fx.FontCollectReport
		var ferr error
		if args.EmbedInDoc {
			_ = s.history.Commit(s.doc, "AI Collect & Embed Fonts", func(d *ass.Document) error {
				rep, ferr = fx.CollectAndExportFonts(d, args.OutDir, true)
				return ferr
			})
		} else {
			rep, ferr = fx.CollectAndExportFonts(s.doc, args.OutDir, false)
		}
		if ferr != nil {
			return nil, ferr
		}
		s.notifyMutated("AI Collect Fonts")
		return rep, nil

	case "subforge_batch_export":
		var args pgs.BatchExportOptions
		// Sensible defaults for AI callers
		args.ExportASS = true
		args.ExportSUP = false
		args.ExportSRT = true
		args.Res720p = true
		args.Res1080p = true
		args.RangeSDR = true
		args.SRTKeepHTML = true
		args.SRTMergeBilingual = true
		args.SRTUTF8BOM = true
		args.SRT16x9SafeWrap = true
		if len(rawArgs) > 0 {
			if err := json.Unmarshal(rawArgs, &args); err != nil {
				return nil, fmt.Errorf("invalid arguments: %w", err)
			}
		}
		factory := func(w, h int) (pgs.FrameRenderer, func()) {
			r := media.NewASSRenderer(w, h)
			return r, func() { _ = r.Close() }
		}
		return pgs.RunBatchExport(s.doc, factory, args)

	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

// ServeStdio runs the MCP JSON-RPC 2.0 loop over newline-delimited stdin/stdout
// (standard transport for Claude Desktop, Cursor, Antigravity, Gemini CLI, Codex).
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	enc := json.NewEncoder(w)
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req RPCRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcErr(nil, -32700, "parse error: "+err.Error()))
			continue
		}
		if resp := s.HandleRPC(ctx, req); resp != nil {
			if err := enc.Encode(resp); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func isLoopbackHost(hostport string) bool {
	if hostport == "" {
		return true
	}
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(host), "[]")
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// HTTPHandler exposes the MCP server over HTTP (POST /mcp for JSON-RPC, GET /tools.json for OpenAI/Gemini tool schemas, GET /health).
// Hardened with loopback Host/Origin CSRF & DNS-rebinding guards, Content-Type enforcement, and a 4 MiB request cap.
func (s *Server) HTTPHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":   "ok",
			"server":   ServerName,
			"version":  ServerVersion,
			"protocol": ProtocolVersion,
			"tools":    len(s.Tools()),
		})
	})
	mux.HandleFunc("/tools.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s.OpenAIFunctionSchemas())
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST JSON-RPC 2.0 required", http.StatusMethodNotAllowed)
			return
		}
		// DNS-rebinding & cross-origin CSRF protection
		if r.Host != "" && !isLoopbackHost(r.Host) {
			http.Error(w, "forbidden host: loopback only", http.StatusForbidden)
			return
		}
		if orig := r.Header.Get("Origin"); orig != "" {
			if u, err := url.Parse(orig); err != nil || !isLoopbackHost(u.Host) {
				http.Error(w, "forbidden origin: loopback only", http.StatusForbidden)
				return
			}
		}
		if ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type"))); ct != "" && !strings.HasPrefix(ct, "application/json") {
			http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		var req RPCRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(rpcErr(nil, -32700, "invalid JSON: "+err.Error()))
			return
		}
		resp := s.HandleRPC(r.Context(), req)
		w.Header().Set("Content-Type", "application/json")
		if resp == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		_ = json.NewEncoder(w).Encode(resp)
	})
	return mux
}

// OpenAIFunctionSchemas exports all SubForge tools in OpenAI/Gemini/Anthropic-compatible function-calling format.
func (s *Server) OpenAIFunctionSchemas() []map[string]any {
	tools := s.Tools()
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.InputSchema,
			},
		})
	}
	return out
}

func (s *Server) notifyMutated(action string) {
	if s.onMutate != nil {
		go s.onMutate(action)
	}
}

func rpcErr(id any, code int, msg string) *RPCResponse {
	return &RPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &RPCError{Code: code, Message: msg},
	}
}

func mapDevice(s string) asr.AccelDevice {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "cuda":
		return asr.DeviceCUDA
	case "vulkan":
		return asr.DeviceVulkan
	case "cpu":
		return asr.DeviceCPU
	default:
		return asr.DeviceDirectML
	}
}

func buildPGSOptions(profile string, hdrScale float64, pesOffset string, autoFix bool) pgs.EncodeOptions {
	opt := pgs.DefaultScenaristDirectOptions()
	switch strings.ToLower(profile) {
	case "safe":
		opt = pgs.DefaultScenaristSafeOptions()
	case "bd":
		opt.Profile = pgs.ProfileBluRayStandardSUP
	case "4k":
		opt.Profile = pgs.ProfileStreaming4KSUP
		opt.CanvasWidth, opt.CanvasHeight = 3840, 2160
	}
	if hdrScale >= 0.4 && hdrScale <= 1.0 {
		opt.HDRLumaScale = hdrScale
	}
	if pesOffset != "" {
		opt.PESOffsetTC = pesOffset
	}
	opt.AutoFix = autoFix
	return opt
}
