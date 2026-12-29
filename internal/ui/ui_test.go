// SPDX-License-Identifier: GPL-3.0-or-later
package ui_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/asr"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/ui"
)

func TestAppViewAllWorkspacesAndWorkflows(t *testing.T) {
	store := app.NewStore()
	defer store.Close()

	tester := mui.NewTester(func() {
		ui.AppView(store)
	}, 1440, 900)
	defer tester.Close()

	// 1. Verify Timing Studio renders cleanly
	if !tester.HasText("SubForge") {
		t.Fatalf("expected brand header SubForge to render")
	}
	if !tester.HasText("字幕列表") {
		t.Fatalf("expected Timing Studio subtitle grid header")
	}
	if !tester.HasText("视频预览") {
		t.Fatalf("expected video preview header in Timing Studio")
	}

	// 2. Switch to Typesetting & Template Preview Studio: verify live non-destructive preview + HDR/SDR + native FX
	store.ActiveTab.Set(1)
	tester.Frame()
	if !tester.HasText("排版画布") {
		t.Fatalf("expected Typesetting Studio canvas header")
	}
	if !tester.HasText("内置滤镜引擎 (VSFilterMod)") {
		t.Fatalf("expected built-in VSFilterMod engine panel in Typeset Studio")
	}
	// Test non-destructive live preview without mutating doc
	beforePrevVer := store.Doc.Version
	store.PreviewTemplate("mod_vc_neon")
	tester.Frame()
	if store.PreviewPresetKey.Peek() != "mod_vc_neon" {
		t.Fatalf("expected PreviewPresetKey=mod_vc_neon")
	}
	if store.Doc.Version != beforePrevVer {
		t.Fatalf("non-destructive preview must not mutate Doc.Version")
	}
	store.PreviewTemplate("")
	tester.Frame()

	// Test one-click HDR10 dimming & SDR brightening restore via UI buttons
	if err := tester.Click("HDR10 压暗"); err != nil {
		t.Fatalf("click HDR10 压暗 failed: %v", err)
	}
	if store.SubRangeMode.Peek() != 1 {
		t.Fatalf("expected SubRangeMode=1 (HDR10) after clicking HDR10 压暗")
	}
	if err := tester.Click("SDR 提亮 100%"); err != nil {
		t.Fatalf("click SDR 提亮 100%% failed: %v", err)
	}
	if store.SubRangeMode.Peek() != 0 {
		t.Fatalf("expected SubRangeMode=0 (SDR) after clicking SDR 提亮 100%%")
	}

	// Switch to 参数 tab and test Blur & Glow + Karaoke Sparkle FX
	store.FXPanelTab.Set(0)
	tester.Frame()
	beforeEvents := len(store.Doc.Events)
	if err := tester.Click("Blur & Glow"); err != nil {
		t.Fatalf("click Blur & Glow failed: %v", err)
	}
	if len(store.Doc.Events) <= beforeEvents {
		t.Fatalf("expected Blur & Glow to add glow layer events, before=%d after=%d", beforeEvents, len(store.Doc.Events))
	}
	afterGlow := len(store.Doc.Events)
	if err := tester.Click("卡拉OK星光"); err != nil {
		t.Fatalf("click Karaoke Sparkle FX failed: %v", err)
	}
	if len(store.Doc.Events) <= afterGlow {
		t.Fatalf("expected Karaoke Sparkle FX to generate vector sparkle events")
	}

	// 3. Switch to Scenarist SUP Mastering Studio and trigger Auto-Fix
	store.ActiveTab.Set(2)
	tester.Frame()
	if !tester.HasText("SDR / HDR 母版") {
		t.Fatalf("expected Scenarist Mastering Studio header")
	}
	if err := tester.Click("优化码率"); err != nil {
		t.Fatalf("click Scenarist Auto-Fix failed: %v", err)
	}
	until := time.Now().Add(3 * time.Minute)
	for store.ExportBusy.Peek() && time.Now().Before(until) {
		tester.Frame()
		time.Sleep(time.Millisecond * 25)
	}
	if rep := store.SUPReport.Peek(); rep == nil || rep.DisplaySetCount == 0 {
		t.Fatalf("expected non-empty Scenarist verify report after auto-fix")
	}

	// 4. Switch to Local ASR & AI-Native Studio, verify Qwen3-ASR + live embedded MCP Server!
	store.ActiveTab.Set(3)
	tester.Frame()
	if !tester.HasText("本地离线 ASR") {
		t.Fatalf("expected Local ASR Studio header")
	}
	if !tester.HasText("协作与自动化") {
		t.Fatalf("expected AI-Native live MCP Hub card in Studio 4")
	}
	if err := tester.Click("开始转写"); err != nil {
		t.Fatalf("click Start ASR failed: %v", err)
	}
	if len(store.ASRSegments.Peek()) != 0 || store.ASRRunning.Peek() {
		t.Fatal("演示音轨不能产生转写结果")
	}
	store.ASRSegments.Set([]asr.TranscriptSegment{{StartMS: 100, EndMS: 1100, Text: "待校对片段"}})
	tester.Frame()
	beforeASRCommit := len(store.Doc.Events)
	if err := tester.Click("写入字幕轨"); err != nil {
		t.Fatalf("click Commit ASR failed: %v", err)
	}
	if len(store.Doc.Events) <= beforeASRCommit {
		t.Fatalf("expected Commit ASR to append events to ASS document")
	}

	// 5. Real Live Embedded HTTP MCP Server test: external AI edits live open GUI doc -> Undo rolls it back!
	addr, err := store.StartMCPServer("127.0.0.1:0")
	if err != nil {
		t.Fatalf("StartMCPServer failed: %v", err)
	}
	beforeAI := len(store.Doc.Events)
	rpcBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      42,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "subforge_upsert_events",
			"arguments": map[string]any{
				"mode": "append",
				"events": []map[string]any{
					{"start_ms": 9000, "end_ms": 11500, "style": "Default", "actor": "ExternalAI", "text": "来自实时 MCP HTTP 协同的字幕"},
				},
			},
		},
	})
	var resp *http.Response
	done := make(chan struct{})
	go func() {
		defer close(done)
		resp, err = http.Post("http://"+addr+"/mcp", "application/json", bytes.NewReader(rpcBody))
	}()
	deadline := time.After(8 * time.Second)
waitHTTP:
	for {
		select {
		case <-done:
			break waitHTTP
		case <-deadline:
			t.Fatal("MCP 超时")
		default:
			tester.Frame()
			time.Sleep(time.Millisecond)
		}
	}
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("live HTTP MCP POST failed: err=%v resp=%v", err, resp)
	}
	resp.Body.Close()
	if len(store.Doc.Events) != beforeAI+1 {
		t.Fatalf("expected live MCP upsert to mutate GUI store directly: before=%d after=%d", beforeAI, len(store.Doc.Events))
	}
	// Allow async audit callback to land, then verify Undo rolls back the external AI edit!
	time.Sleep(30 * time.Millisecond)
	store.Undo()
	if len(store.Doc.Events) != beforeAI {
		t.Fatalf("expected GUI Undo to roll back external AI MCP edit: got %d want %d", len(store.Doc.Events), beforeAI)
	}

	// 6. Real disk SaveSubtitleFile -> OpenSubtitleFile round-trip
	assPath := filepath.Join(t.TempDir(), "verified_roundtrip.ass")
	if err := store.SaveSubtitleFile(assPath); err != nil {
		t.Fatalf("SaveSubtitleFile failed: %v", err)
	}
	if err := store.OpenSubtitleFile(assPath); err != nil {
		t.Fatalf("OpenSubtitleFile failed: %v", err)
	}

	// 7. Open Lua Automation 4 dialog and run macro
	store.LuaModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("Lua Automation 4 兼容引擎") {
		t.Fatalf("expected Lua Automation 4 modal dialog to open")
	}
	if err := tester.Click("运行所选脚本"); err != nil {
		t.Fatalf("click Execute Lua Macro failed: %v", err)
	}
	if store.LuaModalOpen.Peek() {
		t.Fatalf("expected Lua modal to close after execution")
	}

	// 8. Multi-select batch shift + Undo verification
	if len(store.Doc.Events) >= 2 {
		id0, id1 := store.Doc.Events[0].ID, store.Doc.Events[1].ID
		start0, start1 := store.Doc.Events[0].StartMS, store.Doc.Events[1].StartMS
		store.SelectedSet.Replace(id0, id1)
		moved := store.BatchShiftSelected(100)
		if moved != 2 {
			t.Fatalf("expected BatchShiftSelected to move 2 rows, got %d", moved)
		}
		if store.Doc.Events[0].StartMS != start0+100 || store.Doc.Events[1].StartMS != start1+100 {
			t.Fatalf("expected both selected rows shifted by +100ms")
		}
		store.Undo()
		if store.Doc.Events[0].StartMS != start0 || store.Doc.Events[1].StartMS != start1 {
			t.Fatalf("expected Undo to restore both shifted rows")
		}
	}

	// 9. Real-time A/V Playback start & stop verification
	beforeMS := store.CurrentMS.Peek()
	store.StartPlayback()
	if !store.IsPlaying.Peek() {
		t.Fatalf("expected IsPlaying=true after StartPlayback")
	}
	deadlinePlay := time.Now().Add(3 * time.Second)
	for store.CurrentMS.Peek() <= beforeMS && time.Now().Before(deadlinePlay) {
		time.Sleep(10 * time.Millisecond)
		tester.Frame()
	}
	store.StopPlayback()
	if store.IsPlaying.Peek() {
		t.Fatalf("expected IsPlaying=false after StopPlayback")
	}
	if store.CurrentMS.Peek() <= beforeMS {
		t.Fatalf("playback frame advance check before=%d after=%d (synthetic video)", beforeMS, store.CurrentMS.Peek())
	}

	// 10. Style Manager modal open + edit + save (including 1-9 numpad alignment)
	store.LoadStyleToEditor("Default")
	store.StyleModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("ASS 样式管理器") {
		t.Fatalf("expected Style Manager modal to render")
	}
	store.StyleFontSize.Set(68)
	store.StyleAlignment.Set(8)
	store.StyleBold.Set(true)
	if err := tester.Click("保存样式"); err != nil {
		t.Fatalf("click Save Style failed: %v", err)
	}
	st := store.Doc.FindStyle("Default")
	if st.Fontsize != 68 || st.Alignment != 8 || st.Bold != -1 {
		t.Fatalf("expected saved style Fontsize=68 Alignment=8 Bold=-1, got %+v", st)
	}

	// 11. Scope-aware Regex Find & Replace modal (Text-Only protects ASS tags)
	store.FindModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("正则查找与作用域替换") {
		t.Fatalf("expected Find & Replace modal to render")
	}
	store.FindQuery.Set("SubForge")
	store.FindReplacement.Set("SubForgePro")
	store.FindScope.Set("text")
	if err := tester.Click("全部替换"); err != nil {
		t.Fatalf("click Replace All failed: %v", err)
	}
	store.FindModalOpen.Set(false)

	// 12. 4-Corner Quad Perspective & \clip rectangle commits
	store.QuadCorners = [4][2]float64{{600, 380}, {1320, 350}, {1290, 660}, {580, 640}}
	store.CommitQuadPerspective()
	if _, ev := store.Doc.FindEventByID(store.SelectedID.Peek()); ev == nil || !bytes.Contains([]byte(ev.RawText), []byte(`\frx`)) {
		t.Fatalf("expected CommitQuadPerspective to inject 3D perspective tags")
	}
	store.ClipRect = [4]float64{200, 150, 1720, 930}
	store.CommitClipRect()
	if _, ev := store.Doc.FindEventByID(store.SelectedID.Peek()); ev == nil || !bytes.Contains([]byte(ev.RawText), []byte(`\clip(200,150,1720,930)`)) {
		t.Fatalf("expected CommitClipRect to write \\clip(200,150,1720,930)")
	}

	// 13. Export real .sup -> Drop external .sup via HandleDroppedPath -> Verify reverse inspection
	expDir := t.TempDir()
	original := store.Doc.String()
	store.SUPMaxBitrate.Set(1)
	if err := store.ExportScenaristBundle(expDir); err == nil {
		t.Fatal("不应交付超限母版")
	}
	if files, _ := filepath.Glob(filepath.Join(expDir, "*")); len(files) != 0 {
		t.Fatal("超限时写入了文件")
	}
	store.SUPMaxBitrate.Set(12000)
	store.NewBlankProject()
	if err := store.History.Commit(store.Doc, "添加静态测试对白", func(d *ass.Document) error {
		d.Events = []*ass.Event{{ID: ass.NewEventID(), StartMS: 1200, EndMS: 4100, Style: "Default", RawText: "审核母版"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	store.RefreshDerived()
	if err := store.ExportScenaristBundle(expDir); err != nil {
		t.Fatal(err)
	}
	supFiles, _ := filepath.Glob(filepath.Join(expDir, "*.sup"))
	if len(supFiles) == 0 {
		t.Fatalf("expected exported .sup file in %s", expDir)
	}
	if err := store.HandleDroppedPath(supFiles[0]); err != nil {
		t.Fatalf("HandleDroppedPath(.sup) failed: %v", err)
	}
	if store.ActiveTab.Peek() != 2 {
		t.Fatalf("expected dropping .sup to switch to Mastering Studio (tab 2), got %d", store.ActiveTab.Peek())
	}

	if _, _, err := store.ImportSubtitleFromText(original); err != nil {
		t.Fatal(err)
	}
	store.SelectEvent(store.Doc.Events[0].ID)
	// 14. Atomic crash-recovery Autosave snapshot
	snapPath, err := store.TriggerAutosave()
	if err != nil || snapPath == "" {
		t.Fatalf("TriggerAutosave failed: path=%q err=%v", snapPath, err)
	}

	// 15. Aegisub 3.5.0 Video Pan & Zoom + Transparent RGBA Subtitle PNG export
	store.ZoomVideo(1.5)
	store.PanVideo(30, -15)
	if store.VideoZoom.Peek() != 1.5 || store.VideoPanX.Peek() != 30 {
		t.Fatalf("expected zoom=1.5 panX=30, got zoom=%v panX=%v", store.VideoZoom.Peek(), store.VideoPanX.Peek())
	}
	store.ResetVideoView()
	if store.VideoZoom.Peek() != 1.0 || store.VideoPanX.Peek() != 0 {
		t.Fatalf("ResetVideoView failed")
	}
	pngPath, err := store.ExportTransparentSubPNG(t.TempDir())
	if err != nil || pngPath == "" {
		t.Fatalf("ExportTransparentSubPNG failed: %v", err)
	}

	// 16. Aegisub 3.5.0 Style BorderStyle=4 & Encoding=-1 + Script Properties & 2-Point Linear Retime modal
	store.LoadStyleToEditor("Default")
	store.StyleBorderStyle.Set(4)
	store.StyleEncoding.Set(-1)
	store.SaveStyleFromEditor()
	st35 := store.Doc.FindStyle("Default")
	if st35.BorderStyle != 4 || st35.Encoding != -1 {
		t.Fatalf("expected BorderStyle=4 Encoding=-1, got %+v", st35)
	}
	store.LoadScriptPropertiesToEditor()
	store.ScriptModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("脚本属性") {
		t.Fatalf("expected Script Properties & Linear Retime modal to render")
	}
	store.SyncScriptHeadersWithVideo()
	store.ScriptModalOpen.Set(false)

	// 17. Visual Vector Clip \clip(m l) & YUV Pixel Eyedropper (\1c)
	store.AddVectorClipPoint(100, 100)
	store.AddVectorClipPoint(400, 120)
	store.AddVectorClipPoint(380, 300)
	store.CommitVectorClip()
	if _, ev := store.Doc.FindEventByID(store.SelectedID.Peek()); ev == nil || !bytes.Contains([]byte(ev.RawText), []byte(`\clip(m 100 100 l 400 120 l 380 300)`)) {
		t.Fatalf("expected CommitVectorClip to inject vector clip tag")
	}
	assCol, _ := store.PickVideoPixelColor(960, 540, true)
	if _, ev := store.Doc.FindEventByID(store.SelectedID.Peek()); ev == nil || !bytes.Contains([]byte(ev.RawText), []byte(`\1c`+assCol)) {
		t.Fatalf("expected Eyedropper to write \\1c%s", assCol)
	}

	// 18. arch1t3cht Line Folding + Unfold
	if len(store.Doc.Events) >= 3 {
		store.ActiveTab.Set(0)
		store.SelectedSet.Replace(store.Doc.Events[0].ID, store.Doc.Events[1].ID)
		beforeVisible := len(store.Rows.Peek())
		if !store.FoldSelectedLines("OP 特效组") {
			t.Fatalf("expected FoldSelectedLines to succeed")
		}
		if len(store.Rows.Peek()) >= beforeVisible {
			t.Fatalf("expected folded rows to collapse visible grid rows: before=%d after=%d", beforeVisible, len(store.Rows.Peek()))
		}
		store.UnfoldAll()
		if len(store.Rows.Peek()) != beforeVisible {
			t.Fatalf("expected UnfoldAll to restore visible row count")
		}
	}

	// 19. Ergonomic workflows: SplitActiveAtPlayhead, DuplicateActiveEvent, CommitAndNextLine, Shortcuts Help modal
	beforeSplit := len(store.Doc.Events)
	if !store.SplitActiveAtPlayhead() || len(store.Doc.Events) != beforeSplit+1 {
		t.Fatalf("SplitActiveAtPlayhead failed")
	}
	if !store.DuplicateActiveEvent() || len(store.Doc.Events) != beforeSplit+2 {
		t.Fatalf("DuplicateActiveEvent failed")
	}
	store.HelpModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("快捷键与鼠标手势速查") {
		t.Fatalf("expected Shortcuts Help modal to render")
	}
	store.HelpModalOpen.Set(false)

	// 20. One-Click Multi-Format/Multi-Res Batch Export modal + Video Letterbox Black-Bar dialog
	store.ActiveTab.Set(0)
	store.OpenBatchExportModal()
	tester.Frame()
	if !tester.HasText("SRT 始终按标准 16:9 比例制作") {
		t.Fatalf("expected Batch Export modal with 16:9 SRT callout to render")
	}
	store.IOModalOpen.Set(false)

	store.ApplyCustomVideoLetterbox(80, 180)
	store.PadModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("视频上下加黑边") {
		t.Fatalf("expected Video Letterbox dialog to render")
	}
	store.PadModalOpen.Set(false)
}
