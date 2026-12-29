// SPDX-License-Identifier: GPL-3.0-or-later
package media

import (
	"strings"
	"testing"
)

func TestComputeLetterboxPadding_CinemaScopeTo16x9And16x10(t *testing.T) {
	// Typical 2.39:1 Blu-ray rip with cropped black bars: 1920x804
	top, bot, w, h := ComputeLetterboxPadding(1920, 804, LetterboxConfig{Mode: Letterbox16x9})
	if w != 1920 || h != 1080 || top != 138 || bot != 138 {
		t.Fatalf("1920x804 -> 16:9 expected 1920x1080 (+138/+138), got %dx%d (+%d/+%d)", w, h, top, bot)
	}

	// Pad 1920x804 -> 16:10 (1920x1200)
	top10, bot10, w10, h10 := ComputeLetterboxPadding(1920, 804, LetterboxConfig{Mode: Letterbox16x10})
	if w10 != 1920 || h10 != 1200 || top10 != 198 || bot10 != 198 {
		t.Fatalf("1920x804 -> 16:10 expected 1920x1200 (+198/+198), got %dx%d (+%d/+%d)", w10, h10, top10, bot10)
	}

	// Asymmetric custom black bars (thin top matte + generous bottom matte for bilingual subtitles)
	topC, botC, wC, hC := ComputeLetterboxPadding(1920, 804, LetterboxConfig{Mode: LetterboxCustom, TopPx: 60, BottomPx: 220})
	if wC != 1920 || hC != 1084 || topC != 60 || botC != 220 {
		t.Fatalf("custom expected 1920x1084 (+60/+220), got %dx%d (+%d/+%d)", wC, hC, topC, botC)
	}

	vf := BuildFFmpegLetterboxVF(1920, 804, LetterboxConfig{Mode: Letterbox16x9})
	if vf != "pad=iw:ih+138+138:0:138:black" {
		t.Fatalf("unexpected FFmpeg pad filter: %q", vf)
	}
}

func TestApplyYUVLetterbox_StudioBlackAndDecoderCacheInvalidation(t *testing.T) {
	vd := NewDemoVideoDecoder()
	defer vd.Close()

	fOrig, err := vd.DecodeFrame(0)
	if err != nil {
		t.Fatalf("DecodeFrame orig failed: %v", err)
	}
	if fOrig.Height != 360 {
		t.Fatalf("expected demo 360p height, got %d", fOrig.Height)
	}

	// Apply custom manual black bars (+120 top / +240 bottom on 1920x1080 -> 1920x1440)
	vd.SetLetterbox(LetterboxConfig{Mode: LetterboxCustom, TopPx: 120, BottomPx: 240})
	if vd.CacheLen() != 0 {
		t.Fatalf("expected LRU cache cleared on SetLetterbox")
	}
	fPad, err := vd.DecodeFrame(0)
	if err != nil {
		t.Fatalf("DecodeFrame padded failed: %v", err)
	}
	if fPad.Height <= fOrig.Height {
		t.Fatalf("expected padded frame taller than %d, got %d", fOrig.Height, fPad.Height)
	}
	// Top row (y=0) must be exact studio video black (Y=16, U=128, V=128)
	if fPad.Y[0] != 16 || fPad.U[0] != 128 || fPad.V[0] != 128 {
		t.Fatalf("expected studio black bar (16,128,128), got (%d,%d,%d)", fPad.Y[0], fPad.U[0], fPad.V[0])
	}
	// Bottom row must also be studio black
	lastY := fPad.Y[(fPad.Height-1)*fPad.StrideY]
	if lastY != 16 {
		t.Fatalf("expected studio black bottom bar Y=16, got %d", lastY)
	}
	if !strings.Contains(BuildFFmpegLetterboxVF(1920, 1080, vd.Letterbox()), "pad=iw:ih+120+240:0:120:black") {
		t.Fatalf("expected custom FFmpeg pad filter")
	}
}
