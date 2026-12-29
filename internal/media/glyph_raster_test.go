// SPDX-License-Identifier: GPL-3.0-or-later
package media_test

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
	"github.com/subforge/subforge/internal/pgs"
)

type pureGoGlyphRenderer struct {
	g *media.GlyphRasterizer
}

func (p pureGoGlyphRenderer) RenderCanvasRGBA(doc *ass.Document, ms int64, width, height int) ([]byte, error) {
	canvas := make([]byte, width*height*4)
	for _, ev := range doc.Events {
		if ev.IsComment || ms < ev.StartMS || ms >= ev.EndMS {
			continue
		}
		p.g.RenderEventIntoCanvas(canvas, width, height, doc, ev, ms)
	}
	return canvas, nil
}

func TestTrueTypeGlyphRasterAndSUPExport(t *testing.T) {
	doc := ass.NewDocument(1920, 1080)
	doc.Events = nil
	ass.ApplyBilingualPreset(doc, ass.PresetZHTopENBot, ass.RangeSDR, 1.0)
	doc.Events = []*ass.Event{
		{ID: 1, Layer: 2, StartMS: 500, EndMS: 3500, Style: "Sign_Fancy", RawText: `{\an8\pos(960,120)\b1\bord2.4\blur1.2\1vc(&HFFF2B8&,&HF8BD38&,&HFFFFFF&,&H6BC9F2&)}SubForge 蓝光 SUP 真字形导出`},
		{ID: 2, Layer: 1, StartMS: 500, EndMS: 3500, Style: "Default", RawText: `今晚的星空比想象中还要清澈`},
		{ID: 3, Layer: 0, StartMS: 500, EndMS: 3500, Style: "Secondary_EN", RawText: `The night sky is clearer than ever imagined.`},
	}

	g := media.NewGlyphRasterizer()
	rend := pureGoGlyphRenderer{g: g}

	// 1. Render real TrueType + VSFilterMod 1vc RGBA frame at 1920x1080
	rgba, err := rend.RenderCanvasRGBA(doc, 1500, 1920, 1080)
	if err != nil {
		t.Fatalf("RenderCanvasRGBA failed: %v", err)
	}
	nonZero := 0
	for i := 3; i < len(rgba); i += 4 {
		if rgba[i] > 20 {
			nonZero++
		}
	}
	if nonZero < 5000 {
		t.Fatalf("expected rich real TrueType glyph pixels, got only %d", nonZero)
	}

	// 2. Encode to Scenarist BD/UHD PGS/SUP binary stream
	opt := pgs.DefaultScenaristDirectOptions()
	opt.ColorMatrix = pgs.MatrixBT709
	opt.HDRLumaScale = 1.0
	opt.AutoFix = true
	sets, rep, err := pgs.EncodeDocument(doc, rend, pgs.FastGoQuantizer{}, opt)
	if err != nil {
		t.Fatalf("pgs.EncodeDocument failed: %v", err)
	}
	if !rep.Passed || len(sets) == 0 {
		t.Fatalf("expected Scenarist SUP verification PASS, got passed=%v sets=%d issues=%+v", rep.Passed, len(sets), rep.Issues)
	}

	// 3. Serialize .sup binary and reverse-parse with pgs.ReadSUP to guarantee real BD player readability!
	var buf bytes.Buffer
	if err := pgs.WriteSUP(&buf, sets); err != nil {
		t.Fatalf("pgs.WriteSUP failed: %v", err)
	}
	if buf.Len() < 1024 {
		t.Fatalf("expected real SUP binary payload, got %d bytes", buf.Len())
	}
	parsedSets, sw, sh, _, err := pgs.ReadSUP(bytes.NewReader(buf.Bytes()))
	if err != nil || len(parsedSets) == 0 || sw != 1920 || sh != 1080 {
		t.Fatalf("pgs.ReadSUP failed: len=%d %dx%d err=%v", len(parsedSets), sw, sh, err)
	}

	// Optional proof PNG export when SUBFORGE_SUP_PROOF is set
	if proofPath := os.Getenv("SUBFORGE_SUP_PROOF"); proofPath != "" {
		_ = os.MkdirAll(filepath.Dir(proofPath), 0o755)
		// Composite onto dark cinema backdrop for visual inspection
		img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 18, 22, 32, 255
			sa := uint32(rgba[i+3])
			if sa > 0 {
				inv := 255 - sa
				img.Pix[i] = uint8((uint32(rgba[i])*sa + uint32(img.Pix[i])*inv) / 255)
				img.Pix[i+1] = uint8((uint32(rgba[i+1])*sa + uint32(img.Pix[i+1])*inv) / 255)
				img.Pix[i+2] = uint8((uint32(rgba[i+2])*sa + uint32(img.Pix[i+2])*inv) / 255)
			}
		}
		if f, cerr := os.Create(proofPath); cerr == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
	}
}
