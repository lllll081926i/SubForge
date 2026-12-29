# SubForge Studio

**GPL-3.0-or-later** · Zero-CGO Go + MyGo v1.0 Native GPU Subtitle & Blu-ray Scenarist SUP Mastering Workstation for Windows x64 (+ Cross-Platform AI-Native CLI).

SubForge Studio is a ground-up modern redesign of Aegisub built with pure Go (`CGO_ENABLED=0`) and [MyGo v1.0](https://github.com/egoist/mygo), unifying professional ASS/VSFilterMod typesetting, Premiere-style multi-track NLE timing & K-Timing karaoke, After Effects easing curves & safe-frame snap guides, **one-click multi-format/multi-resolution (720p/1080p/4K) batch export with canonical 16:9 SRT**, **video vertical letterbox padding (16:9 / 16:10 / 4:3 / custom)**, SDR/HDR10/HLG dual mastering, **Scenarist BD/UHD ("大金过水") `.sup` / `.pes` + `.mui` / BDN XML mastering**, local **Qwen3-ASR** transcription, **Lua Automation 4**, and an **AI-Native MCP Server (27 tools)**.

---

## Key Capabilities

### 1. One-Click Multi-Format × Multi-Resolution (720p / 1080p / 4K) × Multi-Style Batch Export
- **Single-Click Release Matrix (`Ctrl+Shift+E` / `subforge-cli batch-export` / MCP `subforge_batch_export`)**: Generate release packages across **ASS**, **Blu-ray `.sup`**, **SRT**, and **WebVTT** × **720p HD (1280×720)**, **1080p FHD (1920×1080)**, **4K UHD (3840×2160)** × multiple styles (`Current`, `上中下英`, `上中下日`, `纯中文单语`) × **SDR BT.709 / HDR10 BT.2020** × **SC / TC** in one background job with real-time progress reporting.
- **Canonical 16:9 SRT Rule (`internal/ass/formats.go`)**: SRT subtitles are **always** authored in resolution-independent canonical **16:9** proportions with 16:9-safe line wrapping (never redundantly duplicated across 720p/1080p/4K).
- **Automatic Proportional Resampling**: Each ASS and Blu-ray `.sup` target cleanly resamples `PlayRes`, font sizes, outlines, margins, and `\pos`/`\move`/`\clip` coordinates for pixel-accurate output at 720p, 1080p, and 4K.

### 2. Video Vertical Letterbox Padding (`16:9` / `16:10` / `4:3` / Manual Asymmetric)
- **Built-in Letterbox Engine (`internal/media/letterbox.go`)**: Automatically or manually pad narrow CinemaScope/anamorphic videos (e.g., `2.39:1` `1920×804`) with pure studio-black (`Y=16, U=128, V=128`) top/bottom mattes to **16:9**, **16:10**, **4:3**, or asymmetric custom heights (e.g. `+60px` top / `+220px` bottom for clean bilingual subtitles in the lower matte).
- **Live Preview + Instant Cycle (`Ctrl+L`) + `PlayRes` Sync**: Works seamlessly on both FFmpeg hardware decode (`pad` filtergraph) and pure-Go fallback preview, with one-click synchronization of padded canvas height into ASS `PlayResY`.

### 3. Real TrueType/OpenType `.sup` Export & Scenarist BD/UHD Mastering ("大金过水")
- **Built-in Pure-Go TrueType/OpenType Glyph Rasterizer (`internal/media/glyph_raster.go`)**: Renders crisp antialiased CJK + Latin glyphs directly from Windows/Linux system fonts (`msyh.ttc`, `NotoSansCJK`, etc.) and embedded ASS `[Fonts]` with real circular outlines, drop shadows, Gaussian blur, karaoke sweep, and **VSFilterMod** tags (`\1vc`/`\3vc` 4-corner gradients, `\1va`, `\distort`, `\jitter`, `\moves3`/`\moves4`, `\mover`, `\fsc`, `\fsvp`, `\rnd`) — zero external DLL required to export production Blu-ray `.sup`!
- **Optional External CSRI / libass Acceleration (`internal/media/csri_abi.go`)**: Automatically detects and calls 64-bit `csri/VSFilterMod.dll` or `libs/libass.dll` via zero-CGO `purego` C ABI when placed beside the binary.
- **Scenarist BD/UHD Virtual Verifier & Auto-Fix (`internal/pgs/`)**: Simulates the Blu-ray PGS hardware decoder (1 MiB Coded Data Buffer, 4 MiB Object Buffer, 90 kHz DTS/PTS clock, 2-window limit, 16 Mbps peak bitrate, palette animation, index-0 transparency rule) and writes compliant `.sup`, `.pes` + `.mui` (with `01:00:00:00` timecode offset), and Sony BDN XML + 8-bit PNGs.
- **One-Click `.sup` Export (`Ctrl+Shift+S`)**: Direct native Save dialog in the Mastering Studio, Import/Export modal, `工具` menu, Command Palette (`Ctrl+K`), and `subforge-cli ass2sup`.

### 4. SDR / HDR10 / HLG Bidirectional Mastering & Bilingual Presets
- **Source vs. Subtitle Range Separation**: Independent SDR BT.709 / HDR10 PQ / HLG source indicator and subtitle brightness calibration (e.g., 203-nit HDR10 dimming at 72% + `TV.2020`, or one-click HDR→SDR brightening back to pure white `TV.709`).
- **Dual HDR + SDR Export**: Export `_SDR_BT709.ass` and `_HDR_BT2020.ass` simultaneously in one click.
- **Fansub-Standard Bilingual Presets**: `上中下英`, `上中下日`, `上英下中`, `上日下中`, `上中下外` — pure white Chinese with subtle outline (`#FFFFFF`) and bright warm ochre foreign lines (`#F2C96B`), plus complete styles for fancy signs (`Sign_Fancy`), FX (`FX_Special`), TL notes (`Note_TL`), lyrics (`Lyrics_CN`/`Lyrics_Foreign`), and karaoke (`Karaoke_Main`).
- **28 Built-in ASS / VSFilterMod Templates + Live Non-Destructive Preview**: Hover/click any template to preview live on the video stage without modifying your script.
- **Persistent Custom Templates & Multi-Language Preview Text**: Save selected lines (including full `[V4+ Styles]` definition and detected ZH/EN/JA/KO sample text) as reusable custom templates that auto-upsert styles across projects.

### 5. Fansubbing Text Micro-Tools, Bilingual Merge, S2T/T2S & Font Collector
- **Automatic Bilingual Detection, Drift Compensation & 1:N Alignment**: Auto-detects Chinese vs. English/Japanese/Korean tracks, estimates global timing offset (±15 s), aligns 1:1 and 1:N cues by overlap, and merges into dual-track or inline `\N` bilingual ASS.
- **Chinese Fansub Text Hygiene**: Dialogue commas/periods → spaces (protecting `10:30`, `3.14`, `?`, `!`, and all `{...}` ASS tags), Pangu CJK/Latin spacing, SDH removal (`[MUSIC]`, `(sighs)`, `SPEAKER:`), dual-speaker `— ` dashes, width/ellipsis normalization, smart semantic auto line-break (`\N`), and overlong cue splitting.
- **Built-in Simplified ↔ Traditional Chinese (`internal/ass/zh_convert.go`)**: ASS-tag-safe S2T / T2S conversion with regional term localization (`软件↔軟體`, `视频↔影片`, `默认↔預設`, etc.).
- **Real SFNT Font Diagnostics & Font Collector/Exporter (`internal/fx/font_collector.go`)**: Scans all styles & `\fn` tags against OpenType `name`/`cmap` tables to detect missing glyphs ("tofu"), copies real `.ttf`/`.otf`/`.ttc` packages + `fonts_manifest.txt` for MKVToolNix muxing, and supports ASS `[Fonts]` 6-bit UU-embedding.

### 6. Premiere Pro / After Effects Commercial Studio UX
- **Minimalist Modern Light Flat-Hairline UI**: Edge-to-edge pure white `#FFFFFF` / `#FAFAFB` surfaces separated by 1px `#E5E7EB` hairlines, draggable persistent split panes, layout presets, and silky-smooth GPU paint-only transitions.
- **Premiere-Style Interactive Multi-Track NLE Timeline**: Toggleable multi-track view with timecode ruler, style color-coded lanes (dialogue / sign / karaoke), Premiere clip accent edges, red playhead needle, and click-to-select/scrub.
- **After Effects Easing Curve Studio & Magnetic Safe Guides (`internal/fx/easing.go`, `internal/ui/typeset.go`)**: Dedicated `动效` tab with live GPU Bezier curve preview (`疾出缓停` / `弹性回弹` / `缓入缓出` / `线性`), 5 keyframe motion presets (`弹性弹出`, `电影推入`, `焦外聚焦`, `缓停缩放`, `片名扩字距`), plus Action Safe (93%) & Title Safe (90%) dashed guides and ±16px magnetic center snap guides on the Typeset stage.
- **96-Frame True LRU Video Cache + Drift-Compensated A/V Sync**: Native hardware decode (`D3D11VA` / `CUDA` / `QSV` / `VAAPI` / `Vulkan`), HDR→SDR tone-mapping preview, wall-clock synced playback, zoomable 1×–32× waveform/spectrogram with visual K-Timing (`K轴`), and live active-line character/duration/CPS badge.
- **Commercial Project Workflow & Shortcuts**: Native Windows `comdlg32.dll` Open/Save dialogs, `%APPDATA%\SubForge` isolation + `portable.flag` USB mode, Project Save (`Ctrl+S`), Save As (`Ctrl+Shift+A`), Recent Projects menu, and one-press studio navigation (`Ctrl+1..4`, `Ctrl+L`, `Ctrl+J`, `Ctrl+Y`, `Ctrl+Shift+E`, `Ctrl+Shift+S`, `F1`).

### 7. Local Qwen3-ASR & AI-Native MCP Server (27 Tools)
- **Qwen3-ASR-0.6B Optimal Recipe Engine**: Auto-tunes provider (DirectML / CUDA / Vulkan / CPU), threads, VAD, context glossary prompt, singing mode, and `Qwen3-ForcedAligner-0.6B` word/character timestamps. Supports real video/audio extraction (`subforge-cli asr -in movie.mkv`) and local OpenAI-compatible HTTP ASR endpoints.
- **AI-Native MCP Server (`subforge-cli mcp`)**: Exposes **27 tools** (including `subforge_batch_export`), 3 resources, and guided prompts over `stdio` or HTTP (`127.0.0.1:7410`) for Claude Desktop, Cursor, Antigravity, Gemini CLI, and OpenAI/Gemini tool-calling (`subforge-cli schema`).

---

## Building from Source (Zero-CGO)

Requires Go 1.24+. All targets compile cleanly with `CGO_ENABLED=0`:

```bash
# Windows x64 Desktop GUI
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w -H=windowsgui" -o dist/subforge.exe ./cmd/subforge

# Windows x64 CLI & MCP Server
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o dist/subforge-cli.exe ./cmd/subforge-cli

# Linux CLI & MCP Server
CGO_ENABLED=0 go build -ldflags="-s -w" -o dist/subforge-cli ./cmd/subforge-cli
```

---

## CLI Quick Reference

```bash
# Inspect / initialize optional DLL & Qwen3-ASR model directories
./dist/subforge-cli setup
./dist/subforge-cli doctor

# One-click Multi-Format × Multi-Resolution (720p/1080p/4K) × Multi-Style Batch Export
# (SRT is always generated once in canonical 16:9 proportions)
./dist/subforge-cli batch-export -in ep01.ass -out exports/release -ass -sup -srt -720p -1080p -4k -styles current,zh_en

# Export verified Blu-ray .sup + Scenarist .pes/.mui + BDN XML
./dist/subforge-cli ass2sup -in ep01.ass -out exports/ -profile direct -autofix

# Reverse-inspect any existing .sup file against Scenarist BD/UHD rules
./dist/subforge-cli inspect-sup -in exports/ep01.sup -profile safe

# Merge Chinese + English subtitles with auto language detection & drift compensation
./dist/subforge-cli merge-bilingual -a zh.srt -b en.srt -layout zh_top_en_bot -out merged.ass

# Fansub text polish (dialogue punct -> space, Pangu, SDH cleanup, semantic \N break)
./dist/subforge-cli polish -in merged.ass -out polished.ass

# Simplified <-> Traditional Chinese conversion (ASS-tag-safe + regional terms)
./dist/subforge-cli zh -in polished.ass -dir s2t -out trad.ass

# Collect & package fonts (optional -embed into ASS [Fonts])
./dist/subforge-cli fonts -in polished.ass -export exports/fonts_pack

# Dual HDR10 + SDR ASS export
./dist/subforge-cli hdr-sdr -in polished.ass -mode dual -scale 0.72 -out exports/

# Local Qwen3-ASR transcription directly from a real video/audio file
./dist/subforge-cli asr -in movie.mkv -model qwen3-asr-0.6b-int8 -device directml -out asr.ass

# Start AI-Native MCP Server (27 tools) over stdio or HTTP
./dist/subforge-cli mcp --stdio -in ep01.ass
./dist/subforge-cli mcp --http 127.0.0.1:7410 -in ep01.ass
```

---

## License

SubForge Studio is licensed under the **GNU General Public License v3.0 or later (`GPL-3.0-or-later`)**. See [LICENSE](LICENSE) for the complete official license text.
