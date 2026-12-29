package pgs

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ass"
)

type intervalRenderer struct{}

func (intervalRenderer) RenderCanvasRGBA(doc *ass.Document, ms int64, w, h int) ([]byte, error) {
	pix := make([]byte, w*h*4)
	for _, ev := range doc.Events {
		if ms >= ev.StartMS && ms < ev.EndMS {
			for y := 20; y < 40; y++ {
				for x := 20; x < 80; x++ {
					i := (y*w + x) * 4
					pix[i] = 255
					pix[i+3] = 255
				}
			}
		}
	}
	return pix, nil
}
func TestReviewFrameBoundariesAndStructure(t *testing.T) {
	doc := ass.NewDocument(1920, 1080)
	doc.Events = []*ass.Event{{ID: 1, StartMS: 1200, EndMS: 4100, RawText: "第一句"}, {ID: 2, StartMS: 7100, EndMS: 7500, RawText: "第二句"}}
	opt := DefaultScenaristSafeOptions()
	sets, rep, err := EncodeDocument(doc, intervalRenderer{}, nil, opt)
	if err != nil || !rep.Passed || len(sets) < 4 || sets[0].FrameIndex != 29 {
		t.Fatal("帧取样异常", err, rep)
	}
	if DisplaySetAt(sets, 0) != -1 || DisplaySetAt(sets, 1300) != 0 || DisplaySetAt(sets, 5600) != -1 {
		t.Fatal("母版对比预览的清屏时间错误")
	}
	preview, err := DecodePreview(sets, 0, opt)
	if err != nil || preview[4*(opt.CanvasWidth*30+30)+3] == 0 {
		t.Fatal("母版对比预览未还原字幕", err)
	}
	var sup bytes.Buffer
	if err := WriteSUP(&sup, sets); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{nil, sup.Bytes()[:sup.Len()-13], sup.Bytes()[:sup.Len()-1]} {
		if _, err := InspectSUP(bytes.NewReader(bad), opt); err == nil {
			t.Fatal("接受了空文件或截断的显示集")
		}
	}
	out := t.TempDir()
	if err := WriteDocumentBDN(out, "gap.xml", doc, intervalRenderer{}, opt); err != nil {
		t.Fatal(err)
	}
	xml, err := os.ReadFile(filepath.Join(out, "gap.xml"))
	pngs, _ := filepath.Glob(filepath.Join(out, "*.png"))
	if err != nil || !strings.Contains(string(xml), "NumberofEvents=\"2\"") || strings.Count(string(xml), "<Event ") != 2 || len(pngs) != 2 {
		t.Fatal("BDN 事件与图片不一致", err, len(pngs))
	}
	for _, tag := range []string{"{\\moves3(1,1,2,2,3,3)}", "{\\jitter(2,2,2,2)}"} {
		doc.Events[0].RawText = tag + "test"
		if len(SampleTimeline(doc, opt)) < 30 {
			t.Fatal("未逐帧采样", tag)
		}
	}
}
func TestDegradeNeverExtendsAcrossGaps(t *testing.T) {
	var frames []RenderedFrame
	for i, f := range []int64{10, 80, 150} {
		frames = append(frames, RenderedFrame{StartFrame: f, EndFrame: f + 2, EventIDs: []uint64{uint64(i + 1)}})
	}
	rep := &VerifyReport{Issues: []ComplianceIssue{{Code: "PG_BITRATE_OVERFLOW", FrameIndex: 10}, {Code: "PG_BITRATE_OVERFLOW", FrameIndex: 150}}}
	got := autoDegradeRendered(frames, rep, DefaultScenaristSafeOptions())
	if len(got) != 3 || got[1].EndFrame != 82 || got[2].StartFrame != 150 {
		t.Fatal("降帧改变独立字幕", got)
	}
}

func TestPreviewPaletteUpdate(t *testing.T) {
	doc := ass.NewDocument(1920, 1080)
	doc.Events = []*ass.Event{{ID: 1, StartMS: 1000, EndMS: 2500, Style: "Default", RawText: "{\\fad(300,300)}字幕"}}
	opt := DefaultScenaristDirectOptions()
	opt.PaletteAnim = true
	sets, _, err := EncodeDocument(doc, mockRenderer{}, nil, opt)
	if err != nil {
		t.Fatal(err)
	}
	alpha := func(ms int64) byte {
		i := DisplaySetAt(sets, ms)
		if i < 0 || !sets[i].IsPalAnim {
			t.Fatal("未定位调色板更新帧", ms)
		}
		b, err := DecodePreview(sets, i, opt)
		if err != nil {
			t.Fatal(err)
		}
		return b[4*((opt.CanvasHeight-90)*opt.CanvasWidth+opt.CanvasWidth/2)+3]
	}
	a, b := alpha(1100), alpha(1600)
	if a == 0 || a >= b || b < 245 {
		t.Fatalf("调色板动画未正确解码 %d / %d", a, b)
	}
}

func TestBatchLanguageAndHDRPalette(t *testing.T) {
	doc := ass.NewDocument(1920, 1080)
	doc.Events = []*ass.Event{{ID: 1, StartMS: 1000, EndMS: 2600, Style: "Default", RawText: "Hello world"}}
	for _, variant := range []string{"zh_only", "unsupported"} {
		dir := t.TempDir()
		if _, err := RunBatchExport(doc, nil, BatchExportOptions{OutDir: dir, StyleVariants: []string{variant}, ExportSRT: true}); err == nil {
			t.Fatal("接受了错误的变体", variant)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatal("产生了错误的文件", files, err)
		}
	}
	doc.Events[0].RawText = "你好世界\\NHello world"
	dir := t.TempDir()
	rep, err := RunBatchExport(doc, nil, BatchExportOptions{OutDir: dir, StyleVariants: []string{"zh_only", "zh_en"}, ExportSRT: true})
	if err != nil || len(rep.Items) != 2 || rep.Items[1].StyleVariant != "zh_top_en_bot" {
		t.Fatal(rep, err)
	}
	body, err := os.ReadFile(rep.Items[0].Path)
	if err != nil || !strings.Contains(string(body), "你好世界") || strings.Contains(string(body), "Hello") {
		t.Fatal(string(body), err)
	}

	doc.Events[0].RawText = "独立对白"
	rep, err = RunBatchExport(doc, func(w, h int) (FrameRenderer, func()) { return intervalRenderer{}, nil }, BatchExportOptions{
		OutDir: dir, ExportSUP: true, RangeHDR: true, HDRScale: 0.72, Res720p: true,
	})
	if err != nil || len(rep.Items) != 1 {
		t.Fatal(rep, err)
	}
	sup, err := os.ReadFile(rep.Items[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	sets, _, _, _, err := ReadSUP(bytes.NewReader(sup))
	if err != nil {
		t.Fatal(err)
	}
	// 测试画面已采用固定的红色像素。量化时不得再次乘以 0.72。
	want, _, _ := RGBToYCbCr(255, 0, 0, MatrixBT2020, 1)
	for _, seg := range sets[0].Segments {
		if seg.Type != SegPDS {
			continue
		}
		for i := 2; i+5 <= len(seg.Body); i += 5 {
			if seg.Body[i+4] == 255 {
				if seg.Body[i+1] != want {
					t.Fatalf("HDR 亮度错误 %d，预期 %d", seg.Body[i+1], want)
				}
				return
			}
		}
	}
	t.Fatal("调色板没有不透明颜色")
}
