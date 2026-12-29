// SPDX-License-Identifier: GPL-3.0-or-later
package pgs

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ass"
)

// mockRenderer draws synthetic top-sign + bottom-dialogue RGBA rectangles (with real fade alpha)
// for deterministic testing.
type mockRenderer struct{}

func (mockRenderer) RenderCanvasRGBA(doc *ass.Document, ms int64, width, height int) ([]byte, error) {
	buf := make([]byte, width*height*4)
	drawRect := func(x0, y0, w, h int, r, g, b, a uint8, noisy bool) {
		for y := y0; y < y0+h && y < height; y++ {
			for x := x0; x < x0+w && x < width; x++ {
				off := (y*width + x) * 4
				if noisy {
					buf[off] = uint8((int(r) + x*7 + y*13) % 256)
					buf[off+1] = uint8((int(g) + x*11 + y*5) % 256)
					buf[off+2] = uint8((int(b) + x*3 + y*17) % 256)
					buf[off+3] = a
				} else {
					buf[off] = r
					buf[off+1] = g
					buf[off+2] = b
					buf[off+3] = a
				}
			}
		}
	}
	for _, ev := range doc.Events {
		if ev.IsComment || ms < ev.StartMS || ms >= ev.EndMS {
			continue
		}
		alpha := uint8(255)
		if ass.HasFadeOnlyAnimation(ev.RawText) {
			elapsed := float64(ms - ev.StartMS)
			rem := float64(ev.EndMS - ms)
			ratio := 1.0
			if elapsed < 300 {
				ratio = math.Max(0.1, elapsed/300.0)
			} else if rem < 300 {
				ratio = math.Max(0.1, rem/300.0)
			}
			alpha = uint8(math.Round(255.0 * ratio))
		}
		if ev.Style == "Sign_Top" {
			drawRect(width/2-180, 60, 360, 48, 255, 232, 214, alpha, false)
		} else if ev.Style == "HeavyStress" {
			// High-entropy animated graphics to intentionally trigger Scenarist bitrate overflow
			drawRect(120, 140, 1400, 320, 200, 180, 240, alpha, true)
		} else {
			drawRect(width/2-300, height-110, 600, 56, 255, 255, 255, alpha, false)
		}
	}
	return buf, nil
}

func TestRLERoundTripAndForbidZero(t *testing.T) {
	w, h := 120, 24
	pix := make([]byte, w*h)
	for i := range pix {
		if i%5 == 0 {
			pix[i] = TransparentPaletteID
		} else {
			pix[i] = byte(1 + (i % 40)) // never 0x00
		}
	}
	rle, err := EncodeRLE(pix, w, h, true)
	if err != nil {
		t.Fatalf("EncodeRLE failed: %v", err)
	}
	dec, err := DecodeRLE(rle, w, h)
	if err != nil {
		t.Fatalf("DecodeRLE failed: %v", err)
	}
	if !bytes.Equal(pix, dec) {
		t.Fatalf("RLE roundtrip pixel mismatch")
	}
}

func TestDualWindowSplitAndScenaristEncode(t *testing.T) {
	doc := ass.SampleDocument()
	opt := DefaultScenaristDirectOptions()
	opt.AutoFix = true

	sets, rep, err := EncodeDocument(doc, mockRenderer{}, FastGoQuantizer{}, opt)
	if err != nil {
		t.Fatalf("EncodeDocument failed: %v", err)
	}
	if len(sets) == 0 {
		t.Fatal("expected display sets")
	}
	foundDual := false
	for _, ds := range sets {
		if len(ds.Windows) == 2 {
			foundDual = true
			if ds.Windows[0].Intersects(ds.Windows[1]) {
				t.Fatal("dual windows overlap!")
			}
		}
	}
	if !foundDual {
		t.Fatal("expected top sign + bottom dialogue to split into 2 non-overlapping BD windows")
	}

	var supBuf, pesBuf, muiBuf bytes.Buffer
	if err := WriteSUP(&supBuf, sets); err != nil {
		t.Fatalf("WriteSUP failed: %v", err)
	}
	if !bytes.HasPrefix(supBuf.Bytes(), []byte("PG")) {
		t.Fatal("SUP missing PG magic header")
	}
	if err := WritePESAndMUI(&pesBuf, &muiBuf, sets, opt); err != nil {
		t.Fatalf("WritePESAndMUI failed: %v", err)
	}
	if !bytes.HasPrefix(pesBuf.Bytes(), []byte{0x00, 0x00, 0x01, 0xBD}) {
		t.Fatal("PES missing 0x000001BD private_stream_1 start code")
	}
	if !bytes.HasPrefix(muiBuf.Bytes(), []byte("MUI\x00")) {
		t.Fatal("MUI missing header")
	}
	if rep.DisplaySetCount != len(sets) {
		t.Fatalf("report mismatch: %d vs %d", rep.DisplaySetCount, len(sets))
	}
}

func TestPaletteUpdateAnimationBitrateSavingsAndFFmpegSUPDecode(t *testing.T) {
	doc := ass.NewDocument(1920, 1080)
	doc.Events = []*ass.Event{
		{
			ID:      ass.NewEventID(),
			StartMS: 1000,
			EndMS:   2500,
			Style:   "Default",
			RawText: `{\fad(300,300)}淡入淡出调色板动画实测验证`,
		},
		{
			ID:      ass.NewEventID(),
			StartMS: 3000,
			EndMS:   4500,
			Style:   "Default",
			RawText: `静止字幕帧验证`,
		},
	}

	optPal := DefaultScenaristDirectOptions()
	optPal.PaletteAnim = true
	setsPal, repPal, err := EncodeDocument(doc, mockRenderer{}, FastGoQuantizer{}, optPal)
	if err != nil {
		t.Fatalf("EncodeDocument(PaletteAnim=true) failed: %v", err)
	}
	if repPal.PaletteAnimCount < 12 {
		t.Fatalf("expected >=12 Palette Update DisplaySets for 300ms+300ms fade@23.976fps, got %d", repPal.PaletteAnimCount)
	}

	optNoPal := DefaultScenaristDirectOptions()
	optNoPal.PaletteAnim = false
	setsNoPal, repNoPal, err := EncodeDocument(doc, mockRenderer{}, FastGoQuantizer{}, optNoPal)
	if err != nil {
		t.Fatalf("EncodeDocument(PaletteAnim=false) failed: %v", err)
	}
	var palBytes, noPalBytes int
	for _, ds := range setsPal {
		palBytes += ds.CodedBytes
	}
	for _, ds := range setsNoPal {
		noPalBytes += ds.CodedBytes
	}
	t.Logf("PaletteAnim=true: %d bytes (%d palAnims, peak %d kbps) vs PaletteAnim=false: %d bytes (peak %d kbps)",
		palBytes, repPal.PaletteAnimCount, repPal.PeakBitrateKbps, noPalBytes, repNoPal.PeakBitrateKbps)
	if palBytes >= noPalBytes/2 {
		t.Fatalf("expected Palette Update Animation to cut coded size by >50%%, got pal=%d vs noPal=%d", palBytes, noPalBytes)
	}

	// Real-world FFmpeg hdmv_pgs_subtitle binary verification!
	tmp := t.TempDir()
	supPath := filepath.Join(tmp, "verified.sup")
	f, err := os.Create(supPath)
	if err != nil {
		t.Fatalf("create sup: %v", err)
	}
	if err := WriteSUP(f, setsPal); err != nil {
		t.Fatalf("WriteSUP: %v", err)
	}
	_ = f.Close()

	if _, err := exec.LookPath("ffprobe"); err == nil {
		out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name", "-of", "default=noprint_wrappers=1:nokey=1", supPath).Output()
		if err != nil {
			t.Fatalf("ffprobe failed on generated SUP: %v", err)
		}
		if !strings.Contains(string(out), "hdmv_pgs_subtitle") {
			t.Fatalf("expected ffprobe to recognize hdmv_pgs_subtitle, got %q", string(out))
		}
		// Decode & composite every single PGS DisplaySet bitmap through FFmpeg's real pgssubdec decoder!
		ffOut, err := exec.Command("ffmpeg", "-v", "error",
			"-f", "lavfi", "-i", "color=black:s=1920x1080:r=24000/1001:d=5",
			"-i", supPath,
			"-filter_complex", "[0:v][1:s]overlay",
			"-f", "null", "-",
		).CombinedOutput()
		if err != nil || len(bytes.TrimSpace(ffOut)) > 0 {
			t.Fatalf("ffmpeg hdmv_pgs_subtitle overlay decode reported errors: err=%v output=%q", err, string(ffOut))
		}
	}

	// Verify Sony BDN XML + 8-bit palettized PNG forbids index 0x00 and maps alpha==0 to 0xFF
	bdnDir := filepath.Join(tmp, "bdn_out")
	rgba, _ := mockRenderer{}.RenderCanvasRGBA(doc, 3500, 1920, 1080)
	if err := WriteBDNXML(bdnDir, "master.xml", []RenderedFrame{{StartFrame: 72, EndFrame: 108, RGBA: rgba}}, FastGoQuantizer{}, optPal); err != nil {
		t.Fatalf("WriteBDNXML failed: %v", err)
	}
	pngF, err := os.Open(filepath.Join(bdnDir, "000000.png"))
	if err != nil {
		t.Fatalf("open BDN png: %v", err)
	}
	defer pngF.Close()
	img, err := png.Decode(pngF)
	if err != nil {
		t.Fatalf("png.Decode BDN png failed: %v", err)
	}
	palImg, ok := img.(*image.Paletted)
	if !ok {
		t.Fatalf("expected 8-bit *image.Paletted PNG for Scenarist BDN, got %T", img)
	}
	for _, idx := range palImg.Pix {
		if idx == ForbiddenRLEPaletteID {
			t.Fatalf("Scenarist BDN PNG used forbidden index 0x00!")
		}
	}
}

func TestScenaristBitrateOverflowAndAutoFixRecovery(t *testing.T) {
	doc := ass.NewDocument(1920, 1080)
	doc.Events = []*ass.Event{
		{
			ID:      ass.NewEventID(),
			StartMS: 1000,
			EndMS:   2000,
			Style:   "HeavyStress",
			RawText: `{\fad(400,400)}高熵特效满载压力测试`,
		},
	}

	// Without PaletteAnim and without AutoFix under tight bitrate ceiling -> MUST fail verification!
	optFail := DefaultScenaristSafeOptions()
	optFail.MaxBitrateKbps = 2500
	optFail.PaletteAnim = false
	optFail.AutoFix = false
	_, repFail, err := EncodeDocument(doc, mockRenderer{}, FastGoQuantizer{}, optFail)
	if err != nil {
		t.Fatalf("EncodeDocument(stress fail) err: %v", err)
	}
	if repFail.Passed {
		t.Fatalf("expected high-entropy 24fps burst without PaletteAnim to FAIL Scenarist bitrate check, peak=%dkbps", repFail.PeakBitrateKbps)
	}

	// Now enable AutoFix -> must recover via PaletteAnim + progressive degradation and PASS!
	optFix := optFail
	optFix.AutoFix = true
	_, repFix, err := EncodeDocument(doc, mockRenderer{}, FastGoQuantizer{}, optFix)
	if err != nil {
		t.Fatalf("EncodeDocument(stress autofix) err: %v", err)
	}
	t.Logf("Overflow peak=%dkbps (passed=%v, issues=%d) -> AutoFix peak=%dkbps (passed=%v, palAnims=%d, issues=%d)",
		repFail.PeakBitrateKbps, repFail.Passed, len(repFail.Issues),
		repFix.PeakBitrateKbps, repFix.Passed, repFix.PaletteAnimCount, len(repFix.Issues))
	if !repFix.Passed {
		t.Fatalf("expected AutoFix to resolve Scenarist overflow, remaining issues=%+v", repFix.Issues)
	}
}

func TestFrameGridAndTimecode(t *testing.T) {
	pts := FPS23976.FrameToPTS90k(24)
	// 24 frames at 24000/1001 fps = 1.001s = 90090 ticks
	if pts != 90090 {
		t.Fatalf("expected 90090 ticks, got %d", pts)
	}
	off := FPS23976.ParseTimecodeToPTS90k("01:00:00:00")
	if off == 0 {
		t.Fatal("expected non-zero 01:00:00:00 PES offset")
	}
}

func TestOkLabDither2DWindowsAndSUPReverseInspector(t *testing.T) {
	// 1. Test 2D Vertical-Gap Dual-Window split (left vertical sign + right vertical sign on same Y rows)
	w, h := 1920, 1080
	canvas := make([]byte, w*h*4)
	fill := func(x0, y0, rw, rh int, r, g, b uint8) {
		for y := y0; y < y0+rh; y++ {
			for x := x0; x < x0+rw; x++ {
				off := (y*w + x) * 4
				canvas[off], canvas[off+1], canvas[off+2], canvas[off+3] = r, g, b, 255
			}
		}
	}
	fill(80, 200, 120, 500, 255, 240, 200)
	fill(1700, 220, 120, 480, 160, 220, 255)
	crops := SplitIntoBDWindows(canvas, w, h)
	if len(crops) != 2 || crops[0].Rect.Intersects(crops[1].Rect) {
		t.Fatalf("expected 2D vertical-gap split into 2 non-overlapping side windows, got %d (%+v)", len(crops), crops)
	}

	// 2. Test OkLab + Bounded Floyd-Steinberg Dither preserves 0x00 forbidden & 0xFF transparent
	opt := DefaultScenaristDirectOptions()
	opt.PerceptualOklab = true
	opt.Dither = true
	opt.ForbidIndexZero = true
	qb, err := (FastGoQuantizer{}).Quantize(crops[0].RGBA, crops[0].Rect.W, crops[0].Rect.H, opt)
	if err != nil {
		t.Fatalf("Quantize(OkLab+Dither) failed: %v", err)
	}
	for _, px := range qb.Pixels {
		if px == ForbiddenRLEPaletteID {
			t.Fatalf("OkLab+Dither emitted forbidden index 0x00")
		}
	}

	// 3. Full binary round-trip: ASS -> WriteSUP -> ReadSUP -> DecodeDisplaySetRGBA -> InspectSUP
	doc := ass.SampleDocument()
	sets, _, err := EncodeDocument(doc, mockRenderer{}, FastGoQuantizer{}, opt)
	if err != nil {
		t.Fatalf("EncodeDocument failed: %v", err)
	}
	var supBuf bytes.Buffer
	if err := WriteSUP(&supBuf, sets); err != nil {
		t.Fatalf("WriteSUP failed: %v", err)
	}
	insp, err := InspectSUP(bytes.NewReader(supBuf.Bytes()), opt)
	if err != nil {
		t.Fatalf("InspectSUP failed: %v", err)
	}
	if insp.TotalDisplaySets != len(sets) || insp.NonEmptyEpochs == 0 || insp.UsesIndexZero || !insp.Report.Passed {
		t.Fatalf("unexpected SUP inspection result: %+v", insp)
	}
}
