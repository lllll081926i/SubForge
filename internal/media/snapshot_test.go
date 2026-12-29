// SPDX-License-Identifier: GPL-3.0-or-later
package media

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/subforge/subforge/internal/ass"
)

func TestFrameBoundsTransparentPNGAndEyedropper(t *testing.T) {
	// 1. FrameBoundsAt (CFR 23.976fps)
	meta := VideoMeta{Width: 1920, Height: 1080, FPSNum: 24000, FPSDen: 1001, DurationMS: 10000}
	fb := meta.FrameBoundsAt(1000)
	if fb.CurrStartMS <= fb.PrevStartMS || fb.CurrEndMS <= fb.CurrStartMS {
		t.Fatalf("invalid frame bounds: %+v", fb)
	}
	if fb.PrevMidMS <= fb.PrevStartMS || fb.PrevMidMS >= fb.CurrStartMS {
		t.Fatalf("PrevMidMS not inside previous frame: %+v", fb)
	}
	if fb.CurrMidMS <= fb.CurrStartMS || fb.CurrMidMS >= fb.CurrEndMS {
		t.Fatalf("CurrMidMS not inside current frame: %+v", fb)
	}

	// 2. Transparent subtitle-only PNG export (Aegisub 3.5.0)
	doc := ass.SampleDocument()
	rend := NewASSRenderer(640, 360)
	defer rend.Close()
	pngPath := filepath.Join(t.TempDir(), "sub_transparent.png")
	if err := SaveTransparentSubtitlePNG(doc, rend, 2000, 640, 360, pngPath); err != nil {
		t.Fatalf("SaveTransparentSubtitlePNG failed: %v", err)
	}
	f, err := os.Open(pngPath)
	if err != nil {
		t.Fatalf("open PNG failed: %v", err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode PNG failed: %v", err)
	}
	if img.Bounds().Dx() != 640 || img.Bounds().Dy() != 360 {
		t.Fatalf("unexpected PNG size: %v", img.Bounds())
	}
	// Corner pixel (0,0) must be transparent (alpha == 0)
	_, _, _, a := img.At(0, 0).RGBA()
	if a != 0 {
		t.Fatalf("expected transparent corner pixel alpha=0, got %d", a)
	}

	// 3. BT.709 YUV Eyedropper color sampling
	dec := NewDemoVideoDecoder()
	defer dec.Close()
	yuv, err := dec.DecodeFrame(5)
	if err != nil {
		t.Fatalf("DecodeFrame failed: %v", err)
	}
	assCol, hexCol, _, _, _ := SampleVideoPixelColor(yuv, 960, 540, 1920, 1080)
	if len(assCol) != 9 || assCol[:2] != "&H" || assCol[8] != '&' || len(hexCol) != 7 || hexCol[0] != '#' {
		t.Fatalf("unexpected eyedropper color formats: ass=%q hex=%q", assCol, hexCol)
	}
}
