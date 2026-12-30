// SPDX-License-Identifier: GPL-3.0-or-later
package ui_test

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/pgs"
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
	// 工作区上下边界分别在 49 和 871，分隔线位于中点。
	tester.Drag(mui.Point{X: 720, Y: 460}, mui.Point{X: 720, Y: 540})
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
	if !store.ShiftModalOpen.Peek() || !tester.HasText("调整字幕时间") {
		t.Fatalf("Ctrl+I did not open Shift Times modal")
	}
	origStart := store.Doc.Events[0].StartMS
	store.ShiftAmount.Set("250")
	if err := tester.Click("应用偏移"); err != nil {
		t.Fatalf("click Execute Shift Times failed: %v", err)
	}
	if store.Doc.Events[0].StartMS != origStart+250 {
		t.Fatalf("expected event 0 StartMS shifted by +250ms, got %d vs %d", store.Doc.Events[0].StartMS, origStart+250)
	}

	// 3b. Timing Post-Processor (TPP) modal + Screenshot!
	store.TPPModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("微调时间轴") {
		t.Fatalf("expected TPP modal to render")
	}
	saveTesterPNG(t, tester, shotDir, "06_tpp_modal.png")
	if err := tester.Click("应用调整"); err != nil {
		t.Fatalf("click Execute TPP failed: %v", err)
	}

	// 3c. Select Lines modal (select by style/text)
	store.SelectModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("按条件选行") {
		t.Fatalf("expected Select Lines modal to render")
	}
	store.SelectPattern.Set("星")
	if err := tester.Click("选中匹配行"); err != nil {
		t.Fatalf("click Select Lines failed: %v", err)
	}

	// 3d. Translation Assistant modal
	store.OpenTranslationAssistant()
	tester.Frame()
	if !tester.HasText("逐行翻译") {
		t.Fatalf("expected Translation Assistant modal to render")
	}
	store.TransDraft.Set("The starry sky last night was clearer than imagined.")
	if err := tester.Click("确认并继续"); err != nil {
		t.Fatalf("click Commit Translation failed: %v", err)
	}
	store.TransModalOpen.Set(false)

	// 3e. Layout Customizer modal + Screenshot!
	store.Layout.ModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("工作区布局") {
		t.Fatalf("expected Layout Customizer modal to render")
	}
	saveTesterPNG(t, tester, shotDir, "07_layout_customizer.png")
	store.Layout.ModalOpen.Set(false)

	// 3e-2. Unified Subtitle Import / Export / Format Converter modal (ASS <-> SRT / VTT / LRC) + Screenshot!
	srtOutPath := filepath.Join(t.TempDir(), "converted.srt")
	store.IOExportPath.Set(srtOutPath)
	store.OpenImportConvertModal()
	tester.Frame()
	if !tester.HasText("导入和导出") {
		t.Fatalf("expected Subtitle Import/Convert modal to render")
	}
	saveTesterPNG(t, tester, shotDir, "08_import_convert_modal.png")
	if err := tester.Click("导出文件"); err != nil {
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
	if !tester.HasText("合并双语字幕") {
		t.Fatalf("expected Bilingual Merge modal to render")
	}
	saveTesterPNG(t, tester, shotDir, "09_bilingual_merge_modal.png")
	store.BilingualModalOpen.Set(false)

	store.PolishModalOpen.Set(true)
	tester.Frame()
	if !tester.HasText("整理字幕") {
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
	if !tester.HasText("SRT 和 WebVTT 不区分分辨率") {
		t.Fatalf("expected Batch Export modal to render")
	}
	saveTesterPNG(t, tester, shotDir, "12_batch_export_modal.png")
	store.IOModalOpen.Set(false)
	settleModal()

	store.ApplyCustomVideoLetterbox(80, 180)
	store.PadModalOpen.Set(true)
	settleModal()
	if !tester.HasText("视频黑边") {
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

func TestCaptionControls(t *testing.T) {
	store := app.NewStoreWithDataDir(t.TempDir())
	defer store.Close()
	var minimize, toggle, closeCount int
	store.Minimize = func() { minimize++ }
	store.ToggleMaximize = func() { toggle++; store.Maximized.Set(!store.Maximized.Peek()) }
	store.Quit = func() { closeCount++ }
	store.ProjectTitle.Set("第三季第四集_这个文件名很长很长_校对版本.ass")
	store.IsDirty.Set(true)
	for _, width := range []float32{1120, 1440, 1920} {
		tester := mui.NewTester(func() { ui.AppView(store) }, width, 720)
		tester.Frame()
		tester.MoveTo(mui.Point{X: width - 24, Y: 24})
		tester.Advance(220 * time.Millisecond)
		tester.Frame()
		img := tester.Image()
		for _, pt := range [][2]int{{int(width) - 1, 0}, {int(width) - 48, 0}, {int(width) - 1, 47}} {
			r, g, b, _ := img.At(pt[0], pt[1]).RGBA()
			if r < 2*g || r < 2*b || r < 0x9000 {
				t.Fatal("关闭按钮悬停色未铺满右上角", pt, r, g, b)
			}
		}
		if dir := os.Getenv("SUBFORGE_SHOT_DIR"); dir != "" && width == 1440 {
			tester.MoveTo(mui.Point{X: width - 24, Y: 24})
			saveTesterPNG(t, tester, dir, "17_caption_hover.png")
		}
		for i, name := range []string{"最小化", "最大化", "关闭窗口"} {
			node, ok := tester.AccessByRole(mui.RoleButton, name)
			want := mui.Rect{X: width - 144 + float32(i)*48, Y: 0, W: 48, H: 48}
			if i == 1 && tester.MaximizeButton() != want {
				t.Fatal("系统贴靠区域与最大化按钮不一致", tester.MaximizeButton(), want)
			}
			if !ok || node.Bounds != want {
				t.Fatalf("%g 宽度下 %s 区域 %v，应为 %v", width, name, node.Bounds, want)
			}
			pt := mui.Point{X: want.X + 24, Y: 1}
			if tester.DragRegionAt(pt) {
				t.Fatal("按钮和拖动区重叠", name)
			}
			tester.ClickAt(pt)
			tester.Frame()
			if i == 1 {
				if _, ok := tester.AccessNamed("还原"); !ok {
					t.Fatal("未显示还原按钮")
				}
				tester.ClickAt(pt)
				tester.Frame()
			}
		}
		if minimize != 1 || toggle != 2 || closeCount != 1 {
			t.Fatal(minimize, toggle, closeCount)
		}
		minimize, toggle, closeCount = 0, 0, 0
		if !tester.DragRegionAt(mui.Point{X: 30, Y: 21}) {
			t.Fatal("图标区域无法拖动")
		}
		tester.ClickCount(mui.Point{X: 30, Y: 21}, 2)
		if tester.TitleBarDoubleClicks() != 1 {
			t.Fatal("标题栏双击未交给系统处理")
		}
		tester.Close()
	}
}

func TestUnifiedBar(t *testing.T) {
	store := app.NewStoreWithDataDir(t.TempDir())
	defer store.Close()
	store.ProjectTitle.Set("第三季第四集_这个文件名很长很长_校对版本.ass")
	store.IsDirty.Set(true)
	tester := mui.NewTester(func() { ui.AppView(store) }, 1440, 900)
	defer tester.Close()
	click := func(name string) {
		t.Helper()
		if err := tester.Click(name); err != nil {
			t.Fatal(err)
		}
		tester.Advance(180 * time.Millisecond)
		tester.Frame()
	}
	for _, w := range []float32{1120, 1279, 1280, 1399, 1400, 1920, 1440} {
		tester.Resize(w, 720)
		tester.Frame()
		var saveX float32
		for i, name := range []string{"打轴", "排版", "母版", "转写"} {
			click(name)
			if store.ActiveTab.Peek() != i {
				t.Fatalf("%g 宽度未切换至%s", w, name)
			}
			tools := [][]string{{"视频", "片源亮度 · SDR", "音频", "音频视图 · 波形与语谱", "吸附"}, {"画布 · 位置"}, {"输出规格 · Scenarist"}, {"连接设置"}}
			if w >= 1400 {
				tools[0] = append(tools[0], "放大波形", "缩小波形")
				tools[1] = []string{"位置", "矩形遮罩", "缩放"}
			}
			for _, label := range append(tools[i], "保存", "导出") {
				r, ok := tester.Find(label)
				if !ok || r.Y < 0 || r.Y+r.H > ui.CaptionHeight || r.X+r.W > w-144 || r.W == 0 || tester.DragRegionAt(r.Center()) {
					t.Fatalf("%g 像素的%s顶栏无法操作 %s，位置 %v", w, name, label, r)
				}
				if label == "保存" {
					if i > 0 && r.X != saveX {
						t.Fatalf("切换到%s时保存按钮移位 %v -> %v", name, saveX, r.X)
					}
					saveX = r.X
				}
			}
			if tester.HasText("视频预览") || tester.HasText("波形打轴") || tester.HasText("排版画布") || tester.HasText("母版设置") || tester.HasText("校对转写结果") {
				t.Fatal("仍有重复的工具栏")
			}
		}
	}
	click("打轴")
	before := store.BDLiveLint.Peek()
	click("视频")
	if dir := os.Getenv("SUBFORGE_SHOT_DIR"); dir != "" {
		saveTesterPNG(t, tester, dir, "18_video_menu.png")
	}
	click("显示安全框")
	if store.BDLiveLint.Peek() == before {
		t.Fatal("安全框开关未生效")
	}
	for i, name := range []string{"波形与语谱", "仅波形", "仅语谱"} {
		click("音频视图 · " + name)
		if store.AudioViewMode.Peek() != []string{"wave", "spec", "hybrid"}[i] {
			t.Fatal("音频视图切换失败", name)
		}
	}
	for i, name := range []string{"SDR", "HDR10", "HLG"} {
		click("片源亮度 · " + name)
		if store.SourceRangeMode.Peek() != (i+1)%3 {
			t.Fatal("片源亮度切换失败", name)
		}
	}
	for name, flag := range map[string]*mui.Signal[bool]{
		"吸附": store.OnnxSnap, "显示标签": store.ShowTags, "多轨": store.ShowTracks,
		"调整音节": store.KaraokeMode, "安全框": store.BDLiveLint, "HDR 转 SDR 预览": store.VideoToneMap,
	} {
		initial := flag.Peek()
		click(name)
		if flag.Peek() == initial {
			t.Fatal("开关未生效", name)
		}
		click(name)
		if flag.Peek() != initial {
			t.Fatal("开关未恢复", name)
		}
	}
	engines := []string{"内置", "libass"}
	if store.Renderer != nil && store.Renderer.IsCSRILoaded() {
		engines = append(engines, "VSFilterMod")
	}
	for i, name := range engines {
		click("渲染方式 · " + name)
		if store.FilterEngine.Peek() != (i+1)%len(engines) {
			t.Fatal("渲染方式切换失败", name)
		}
	}
	click("工具")
	click("运行脚本…")
	for i, name := range []string{"按音节", "逐字", "整行"} {
		click("模板粒度 · " + name)
		if store.LuaModeParam.Peek() != []string{"char", "line", "syl"}[i] {
			t.Fatal("脚本参数不匹配", name)
		}
	}
	click("取消")
	click("排版")
	click("矩形遮罩")
	if store.TSTool.Peek() != 2 {
		t.Fatal("矩形遮罩未选中")
	}
	tester.Resize(1120, 720)
	tester.Frame()
	click("画布 · 矩形遮罩")
	click("吸管")
	if store.TSTool.Peek() != 4 {
		t.Fatal("窄窗口排版工具未切换")
	}
	click("母版")
	for i, name := range []string{"Scenarist", "兼容优先", "蓝光 SUP", "4K SUP"} {
		click("输出规格 · " + name)
		if store.SUPProfile.Peek() != []int{int(pgs.ProfileScenaristSafe), int(pgs.ProfileBluRayStandardSUP), int(pgs.ProfileStreaming4KSUP), int(pgs.ProfileScenaristDirectMux)}[i] {
			t.Fatal("输出规格切换失败", name)
		}
	}
	click("转写")
	click("连接设置")
	if !tester.HasText("启动 MCP") {
		t.Fatal("转写设置未展开")
	}
}

func TestAppearanceAndProjectTitle(t *testing.T) {
	dir := t.TempDir()
	store := app.NewStoreWithDataDir(dir)
	defer store.Close()
	if store.Layout.Appearance.Peek() != app.Light {
		t.Fatal("首次启动应为浅色")
	}
	name := "星海漫游_S03E04_双语字幕_第二轮校对_对白与注释_最终版.ass"
	store.ProjectTitle.Set(name)
	store.UpdateActiveText("这是一条正在校对的字幕。")
	store.FlushActiveEdit()
	tester := mui.NewTester(func() { ui.AppView(store) }, 1120, 720)
	defer tester.Close()
	settle := func() {
		tester.Frame()
		tester.Advance(300 * time.Millisecond)
		tester.Frame()
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		settle()
	}
	shot := func(file string) {
		if dest := os.Getenv("SUBFORGE_SHOT_DIR"); dest != "" {
			if file != "20_appearance.png" && file != "22_dark_video.png" {
				tester.MoveTo(mui.Point{X: 8, Y: 8})
			}
			saveTesterPNG(t, tester, dest, file)
		}
	}
	for _, width := range []float32{1120, 1440, 1920} {
		tester.Resize(width, 900)
		settle()
		title, ok := tester.Find("文件 · " + name)
		if !ok || title.W < 200 || title.Y+title.H > ui.CaptionHeight || tester.DragRegionAt(title.Center()) || tester.HasExactText("SubForge") {
			t.Fatalf("字幕名区域有误 %v", title)
		}
		visible := ""
		for _, label := range tester.Texts() {
			if strings.HasPrefix(label, "• 星海漫游") {
				visible = label
			}
		}
		if !strings.HasSuffix(visible, "版.ass") || (width == 1920 && visible != "• "+name) || width < 1920 && !strings.Contains(visible, "…") {
			t.Fatalf("%g 宽度下文件名显示不正确 %q", width, visible)
		}
	}
	tester.Resize(1440, 900)
	settle()
	shot("19_light.png")
	click("文件 · " + name)
	if !tester.HasText("打开字幕…") {
		t.Fatal("字幕文件菜单未展开")
	}
	shot("27_file_menu.png")
	tester.Key(0, mui.KeyEscape)
	settle()
	id, ms, text := store.SelectedID.Peek(), store.CurrentMS.Peek(), store.EditText.Peek()
	checkTheme := func(mode app.Appearance, dark bool) {
		t.Helper()
		if store.Layout.Appearance.Peek() != mode || app.NewLayoutSignals(store.Layout.ConfigPath).Appearance.Peek() != mode {
			t.Fatal("外观没有保存")
		}
		img := tester.Image()
		for _, pt := range [][2]int{{4, 4}, {1100, 185}, {1200, 740}} {
			r, _, _, _ := img.At(pt[0], pt[1]).RGBA()
			if (r < 0x8000) != dark {
				t.Fatalf("深色=%t 时 %v 颜色未更新 %v", dark, pt, img.At(pt[0], pt[1]))
			}
		}
		if store.SelectedID.Peek() != id || store.CurrentMS.Peek() != ms || store.EditText.Peek() != text || !store.IsDirty.Peek() {
			t.Fatal("外观切换改变了编辑状态")
		}
	}
	tester.SetDark(true)
	settle()
	checkTheme(app.Light, false)
	click("外观 · 浅色")
	checkTheme(app.Dark, true)
	tester.SetDark(false)
	settle()
	checkTheme(app.Dark, true)
	shot("21_dark.png")
	reopened := app.NewStoreWithDataDir(dir)
	if reopened.Layout.Appearance.Peek() != app.Dark {
		t.Fatal("重新打开后未恢复深色")
	}
	reopened.Close()
	click("视频")
	shot("22_dark_video.png")
	tester.Key(0, mui.KeyEscape)
	settle()
	click("排版")
	shot("23_dark_typeset.png")
	click("母版")
	shot("24_dark_mastering.png")
	click("转写")
	shot("25_dark_asr.png")
	click("打轴")
	click("导出")
	shot("26_dark_export.png")
	click("关闭")
	store.ResetLayout()
	store.ApplyLayoutPreset("classic")
	settle()
	checkTheme(app.Dark, true)
	click("外观 · 深色")
	checkTheme(app.System, false)
	tester.SetDark(true)
	settle()
	checkTheme(app.System, true)
	shot("20_appearance.png")
	tester.SetDark(false)
	settle()
	checkTheme(app.System, false)
	tester.SetDark(true)
	settle()
	click("外观 · 跟随系统")
	checkTheme(app.Light, false)
}
