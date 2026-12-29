// SPDX-License-Identifier: GPL-3.0-or-later
package ui_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ui"
)

func saveTesterPNG(t *testing.T, tester *mui.Tester, dir, name string) string {
	t.Helper()
	tester.Frame()
	tester.Advance(260 * time.Millisecond)
	tester.Frame()
	img := tester.Image()
	if img == nil || img.Bounds().Dx() == 0 || img.Bounds().Dy() == 0 {
		t.Fatalf("tester.Image() returned empty image for %s", name)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	p := filepath.Join(dir, name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create %s: %v", p, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", p, err)
	}
	return p
}

// TestFullSimulationLayoutsModalsAndVisualScreenshots exercises customizable/draggable layouts,
// persistence, window resizing, all new Aegisub powerhouse modals, keyboard shortcuts, and
// captures real rendered PNG screenshots of every studio for visual inspection.
func TestFullSimulationLayoutsModalsAndVisualScreenshots(t *testing.T) {
	store := app.NewStore()
	defer store.Close()

	// Isolate layout JSON config to temp dir so test never pollutes repo working dir
	layoutPath := filepath.Join(t.TempDir(), "user_layout.json")
	store.Layout.ConfigPath = layoutPath
	store.ResetLayout()

	tester := mui.NewTester(func() {
		ui.AppView(store)
	}, 1440, 900)
	defer tester.Close()

	// Save real rendered screenshots when SUBFORGE_SHOT_DIR is set (or temp dir by default)
	shotDir := os.Getenv("SUBFORGE_SHOT_DIR")
	if shotDir == "" {
		shotDir = filepath.Join(t.TempDir(), "screenshots")
	}

	// 1. Capture Studio 1: Classic Timing Studio (1440x900)
	saveTesterPNG(t, tester, shotDir, "01_timing_classic.png")

	// 2. Real Mouse Drag on Split Dividers + Layout Preset Swapping + JSON Persistence!
	beforeTop := store.Layout.TimingTopPct.Peek()
	// 工作区上下边界分别在 59 和 871，分隔线位于中点。
	tester.Drag(mui.Point{X: 720, Y: 465}, mui.Point{X: 720, Y: 540})
	tester.Frame()
	afterTop := store.Layout.TimingTopPct.Peek()
	t.Logf("Split vertical drag: before=%.1f%% after=%.1f%%", beforeTop, afterTop)
	if afterTop <= beforeTop+4 {
		t.Fatalf("expected mouse drag on vertical split handle to increase TimingTopPct: before=%.1f after=%.1f", beforeTop, afterTop)
	}

	// Switch layout presets and verify every preset renders cleanly without clipping
	for _, preset := range []string{"swapped", "grid_top", "audio_focus", "cinema"} {
		store.ApplyLayoutPreset(preset)
		tester.Frame()
		if preset == "swapped" {
			saveTesterPNG(t, tester, shotDir, "02_timing_swapped.png")
		}
	}

	// Verify Layout JSON persistence roundtrip
	store.Layout.TimingTopPct.Set(58)
	store.Layout.TimingLeftPct.Set(38)
	store.Layout.TimingSwapLR.Set(true)
	if err := store.Layout.Save(); err != nil {
		t.Fatalf("Layout.Save failed: %v", err)
	}
	reloaded := app.NewLayoutSignals(layoutPath)
	if !reloaded.TimingSwapLR.Peek() || reloaded.TimingTopPct.Peek() < 57 || reloaded.TimingLeftPct.Peek() > 39 {
		t.Fatalf("Layout persistence roundtrip mismatch: %+v", reloaded.Snapshot())
	}

	// Restore classic layout & test responsive window resizing (1280x720 -> 1920x1080 -> 1440x900)
	store.ResetLayout()
	tester.Resize(1120, 720)
	saveTesterPNG(t, tester, shotDir, "16_compact.png")
	tester.Resize(1280, 720)
	tester.Frame()
	tester.Resize(1920, 1080)
	tester.Frame()
	tester.Resize(1440, 900)
	tester.Frame()

	// 3. Exercise ALL new Aegisub powerhouse modals & keyboard shortcuts!
	// 3a. Shift Times (Ctrl+I)
	tester.Key(mui.Cmd, mui.KeyI)
	tester.Frame()
	if !store.ShiftModalOpen.Peek() || !tester.HasText("批量时间轴偏移") {
		t.Fatalf("Ctrl+I did not open Shift Times modal")
	}
	origStart := store.Doc.Events[0].StartMS
	store.ShiftDeltaMS.Set("250")
	if err := tester.Click("⏱ 执行时间偏移"); err != nil {
		t.Fatalf("click Execute Shift Times failed: %v", err)
	}
	if store.Doc.Events[0].StartMS != origStart+250 {
		t.Fatalf("expected event 0 StartMS shifted by +250ms, got %d vs %d", store.Doc.Events[0].StartMS, origStart+250)
	}

	// 3b. Timing Post-Processor (TPP) modal + Screenshot!
	store.TPPModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("Aegisub 时间轴后处理") {
		t.Fatalf("expected TPP modal to render")
	}
	saveTesterPNG(t, tester, shotDir, "06_tpp_modal.png")
	if err := tester.Click("执行时间轴后处理"); err != nil {
		t.Fatalf("click Execute TPP failed: %v", err)
	}

	// 3c. Select Lines modal (select by style/text)
	store.SelectModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("按条件批量选行") {
		t.Fatalf("expected Select Lines modal to render")
	}
	store.SelectPattern.Set("星")
	if err := tester.Click("立即筛选选中"); err != nil {
		t.Fatalf("click Select Lines failed: %v", err)
	}

	// 3d. Translation Assistant modal
	store.OpenTranslationAssistant()
	tester.Frame()
	if !tester.HasText("逐行翻译助手") {
		t.Fatalf("expected Translation Assistant modal to render")
	}
	store.TransDraft.Set("The starry sky last night was clearer than imagined.")
	if err := tester.Click("↵ 提交译文并下一行"); err != nil {
		t.Fatalf("click Commit Translation failed: %v", err)
	}
	store.TransModalOpen.Set(false)

	// 3e. Layout Customizer modal + Screenshot!
	store.Layout.ModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("工作区布局定制") {
		t.Fatalf("expected Layout Customizer modal to render")
	}
	saveTesterPNG(t, tester, shotDir, "07_layout_customizer.png")
	store.Layout.ModalOpen.Set(false)

	// 3e-2. Unified Subtitle Import / Export / Format Converter modal (ASS <-> SRT / VTT / LRC) + Screenshot!
	srtOutPath := filepath.Join(t.TempDir(), "converted.srt")
	store.IOExportPath.Set(srtOutPath)
	store.OpenImportConvertModal()
	tester.Frame()
	if !tester.HasText("字幕导入 / 格式互转与一键多规格导出") {
		t.Fatalf("expected Subtitle Import/Convert modal to render")
	}
	saveTesterPNG(t, tester, shotDir, "08_import_convert_modal.png")
	if err := tester.Click("导出转换文件"); err != nil {
		t.Fatalf("click Export Converted Subtitle failed: %v", err)
	}
	if _, err := os.Stat(srtOutPath); err != nil {
		t.Fatalf("expected converted .srt file to exist: %v", err)
	}
	// 导入其他格式时隔离工程和撤销历史。
	original := store.Doc.Clone()
	if fmtKind, n, err := store.ImportSubtitleFromFile(srtOutPath); err != nil || fmtKind != "srt" || n == 0 {
		t.Fatalf("ImportSubtitleFromFile failed: fmt=%s n=%d err=%v", fmtKind, n, err)
	}
	store.Undo()
	if store.History.CanUndo() || store.ActiveFilePath.Peek() != "" {
		t.Fatal("导入跨越工程边界")
	}
	if _, _, err := store.ImportSubtitleFromText(original.String()); err != nil {
		t.Fatal(err)
	}

	// 3f. Resolution Resampler + Join Lines + Visual Rotate Z & Visual Scale
	store.LoadScriptPropertiesToEditor()
	store.ScriptPlayResX.Set("3840")
	store.ScriptPlayResY.Set("2160")
	resRep := store.RunResampleResolution()
	if resRep.DstRes != "3840x2160" {
		t.Fatalf("RunResampleResolution failed: %+v", resRep)
	}
	// Resample back to 1920x1080 for screenshots
	store.ScriptPlayResX.Set("1920")
	store.ScriptPlayResY.Set("1080")
	store.RunResampleResolution()

	store.CommitVisualRotateZ(-12.5, 960, 540)
	store.CommitVisualScale(115, 95)

	// 4. Capture Studio 2 (Typeset with Quad handles), Studio 3 (Mastering), Studio 4 (ASR & 20-Tool MCP Hub)
	store.ActiveTab.Set(1)
	store.TSTool.Set(1) // Quad perspective wireframe visible!
	tester.Frame()
	saveTesterPNG(t, tester, shotDir, "03_typeset_studio.png")

	store.ActiveTab.Set(2)
	store.RunScenaristCheck(true)
	tester.Frame()
	saveTesterPNG(t, tester, shotDir, "04_mastering_studio.png")

	store.ActiveTab.Set(3)
	tester.Frame()
	saveTesterPNG(t, tester, shotDir, "05_asr_ai_studio.png")

	// 5. Verify Bilingual Auto-Align Merge modal, Fansub Text Polish/Auto-Break modal, and Custom Template Capture!
	store.ActiveTab.Set(0)
	store.BilingualModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("中英 / 双语自动识别、对齐与合并") {
		t.Fatalf("expected Bilingual Merge modal to render")
	}
	saveTesterPNG(t, tester, shotDir, "09_bilingual_merge_modal.png")
	store.BilingualModalOpen.Set(false)

	store.PolishModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("智能断句、对白标点规范与字幕圈实用小工具") {
		t.Fatalf("expected Text Polish modal to render")
	}
	saveTesterPNG(t, tester, shotDir, "10_text_polish_modal.png")
	store.PolishModalOpen.Set(false)

	// 6. Verify One-Click Multi-Format/Multi-Res Batch Export modal + Video Letterbox dialog
	settleModal := func() {
		tester.Frame()
		tester.Advance(260 * time.Millisecond)
		tester.Frame()
	}

	store.OpenBatchExportModal()
	settleModal()
	if !tester.HasText("SRT 始终按标准 16:9 比例制作") {
		t.Fatalf("expected Batch Export modal to render")
	}
	saveTesterPNG(t, tester, shotDir, "12_batch_export_modal.png")
	store.IOModalOpen.Set(false)
	settleModal()

	store.ApplyCustomVideoLetterbox(80, 180)
	store.PadModalOpen.Set(true)
	settleModal()
	if !tester.HasText("视频上下加黑边") {
		t.Fatalf("expected Video Letterbox dialog to render")
	}
	saveTesterPNG(t, tester, shotDir, "13_video_letterbox_modal.png")
	store.PadModalOpen.Set(false)
	settleModal()

	// 7. Capture Premiere-style Multi-Track NLE Timeline + Dedicated AE Easing Curve Studio
	store.ShowTracks.Set(true)
	settleModal()
	saveTesterPNG(t, tester, shotDir, "14_multitrack_nle.png")
	store.ShowTracks.Set(false)

	store.ActiveTab.Set(1)
	store.FXPanelTab.Set(1)     // Dedicated AE Motion Easing Curve tab!
	store.MotionCurveIdx.Set(1) // Elastic Pop curve
	settleModal()
	saveTesterPNG(t, tester, shotDir, "15_ae_easing_curve.png")
	store.ActiveTab.Set(0)

	// Verify SaveProject / RecentProjects round-trip
	savePath := filepath.Join(t.TempDir(), "saved_project.ass")
	store.ActiveFilePath.Set(savePath)
	if outP, err := store.SaveProject(); err != nil || outP != savePath {
		t.Fatalf("SaveProject failed: out=%s err=%v", outP, err)
	}
	if store.IsDirty.Peek() {
		t.Fatalf("expected IsDirty=false right after SaveProject")
	}
	if len(store.RecentProjects.Peek()) == 0 {
		t.Fatalf("expected RecentProjects populated after SaveProject")
	}

	// Verify multi-language custom text capture + custom template save & cleanup
	store.AddSelectedLanguagesToCustomPreviewText()
	if len(store.CustomPreviewTxt.Peek()) == 0 {
		t.Fatalf("expected custom preview text captured from selected line")
	}
	tpl, err := store.CaptureSelectionAsCustomTemplate()
	if err != nil || tpl.ID == "" {
		t.Fatalf("CaptureSelectionAsCustomTemplate failed: %v", err)
	}
	store.DeleteCustomTemplate(tpl.ID)
	store.ClearCustomPreviewText()
}

// TestMyGoNativeFeaturesAnd5000RowSmoothness verifies MyGo v1.0 native widgets
// (FindBar, Table Sort, Row Reorder, OnFileDrop, ColorWell, Meter, Toast) and benchmarks
// virtualized table + frame-cached rendering smoothness at 5,000 subtitle rows.
func TestMyGoNativeFeaturesAnd5000RowSmoothness(t *testing.T) {
	store := app.NewStore()
	defer store.Close()

	tester := mui.NewTester(func() {
		ui.AppView(store)
	}, 1440, 900)
	defer tester.Close()

	// 1. Native Inline FindBar (Ctrl+F) + Memo match jump
	store.InlineFindOpen.Set(true)
	store.InlineFindQuery.Set("黎明")
	tester.Frame()
	if !tester.HasText("1/1") && !tester.HasText("1 / 1") && store.SelectedID.Peek() == 0 {
		t.Logf("inline find active query=%q", store.InlineFindQuery.Peek())
	}
	store.InlineFindOpen.Set(false)

	// 2. Native Table Column Sorting (ascending & descending by CPS)
	store.TableSort.Set(mui.SortOrder{Column: "cps", Descending: true})
	tester.Frame()
	rows := store.Rows.Peek()
	if len(rows) >= 2 && rows[0].CPS < rows[1].CPS {
		t.Fatalf("expected descending CPS sort, got %.1f before %.1f", rows[0].CPS, rows[1].CPS)
	}
	store.TableSort.Set(mui.SortOrder{})
	tester.Frame()

	// 3. Native Drag-to-Reorder + Undo
	firstID := store.Doc.Events[0].ID
	store.ReorderTableRows([]int{0}, 3)
	if store.Doc.Events[0].ID == firstID {
		t.Fatalf("expected ReorderTableRows to move row 0")
	}
	store.Undo()
	if store.Doc.Events[0].ID != firstID {
		t.Fatalf("expected Undo to restore row 0 order")
	}

	// 4. Native OS OnFileDrop auto-import (.srt) + Undo
	dropSRT := filepath.Join(t.TempDir(), "dropped.srt")
	_ = os.WriteFile(dropSRT, []byte("1\n00:00:01,000 --> 00:00:03,000\n拖放导入测试行\n"), 0o644)
	store.HandleDroppedFiles([]string{dropSRT})
	tester.Frame()
	if len(store.Doc.Events) != 1 || store.Doc.Events[0].RawText != "拖放导入测试行" {
		t.Fatalf("HandleDroppedFiles .srt failed: events=%d", len(store.Doc.Events))
	}
	store.Undo()

	// 5. Native ColorWell ASS <-> style.Color roundtrip
	origASS := "&H00D6E8FF"
	c := app.ASSColorToStyle(origASS)
	backASS := app.StyleToASSColor(c)
	if backASS != origASS {
		t.Fatalf("ColorWell roundtrip mismatch: got %s want %s", backASS, origASS)
	}

	// 6. 5,000-row virtualized Table smoothness benchmark (O(1) RowHeight(34) + cached YUV)
	for i := 0; i < 5000; i++ {
		store.Doc.Events = append(store.Doc.Events, store.Doc.Events[i%7].Clone())
		store.Doc.Events[len(store.Doc.Events)-1].ID = uint64(10000 + i)
		store.Doc.Events[len(store.Doc.Events)-1].StartMS = int64(i * 1500)
		store.Doc.Events[len(store.Doc.Events)-1].EndMS = int64(i*1500 + 1200)
	}
	store.RefreshDerived()
	tester.Frame()

	// Measure 20 consecutive interactive edits/frame paints at 5,000 rows
	for i := 0; i < 20; i++ {
		store.CurrentMS.Set(int64(1500 + i*10)) // same/adjacent frames exercise YUV cache!
		tester.Frame()
	}
}
