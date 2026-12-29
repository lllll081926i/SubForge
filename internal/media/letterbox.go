// SPDX-License-Identifier: GPL-3.0-or-later
package media

import (
	"fmt"
	"math"
)

// LetterboxMode specifies vertical black-bar padding applied to narrow / CinemaScope videos
// (such as 2.39:1 1920x804 or 3840x1608 rips) to restore 16:9, 16:10, 4:3, or custom mattes.
type LetterboxMode string

const (
	LetterboxNone   LetterboxMode = "none"   // Original video aspect ratio (no black bars)
	Letterbox16x9   LetterboxMode = "16:9"   // Pad top & bottom to 16:9 (e.g. 1920x804 -> 1920x1080)
	Letterbox16x10  LetterboxMode = "16:10"  // Pad top & bottom to 16:10 (e.g. 1920x804 -> 1920x1200)
	Letterbox4x3    LetterboxMode = "4:3"    // Pad top & bottom to 4:3
	LetterboxCustom LetterboxMode = "custom" // Manual top & bottom black bar pixels (supports asymmetric bottom matte)
)

// LetterboxConfig holds vertical black-bar padding parameters in source-video pixels.
type LetterboxConfig struct {
	Mode     LetterboxMode `json:"mode"`
	TopPx    int           `json:"top_px"`
	BottomPx int           `json:"bottom_px"`
}

func roundEvenInt(v int) int {
	if v <= 0 {
		return 0
	}
	return (v + 1) &^ 1
}

// ComputeLetterboxPadding resolves the exact even top/bottom black-bar pixel heights and resulting
// effective canvas dimensions for a video of size (srcW, srcH).
func ComputeLetterboxPadding(srcW, srcH int, cfg LetterboxConfig) (topPx, bottomPx, effW, effH int) {
	if srcW <= 0 {
		srcW = 1920
	}
	if srcH <= 0 {
		srcH = 1080
	}
	effW = roundEvenInt(srcW)
	effH = roundEvenInt(srcH)

	switch cfg.Mode {
	case Letterbox16x9:
		targetH := roundEvenInt(int(math.Round(float64(effW) * 9.0 / 16.0)))
		if targetH > effH {
			delta := targetH - effH
			topPx = roundEvenInt(delta / 2)
			bottomPx = delta - topPx
			if bottomPx < 0 {
				bottomPx = 0
			}
			effH = effH + topPx + bottomPx
		}
	case Letterbox16x10:
		targetH := roundEvenInt(int(math.Round(float64(effW) * 10.0 / 16.0)))
		if targetH > effH {
			delta := targetH - effH
			topPx = roundEvenInt(delta / 2)
			bottomPx = delta - topPx
			if bottomPx < 0 {
				bottomPx = 0
			}
			effH = effH + topPx + bottomPx
		}
	case Letterbox4x3:
		targetH := roundEvenInt(int(math.Round(float64(effW) * 3.0 / 4.0)))
		if targetH > effH {
			delta := targetH - effH
			topPx = roundEvenInt(delta / 2)
			bottomPx = delta - topPx
			if bottomPx < 0 {
				bottomPx = 0
			}
			effH = effH + topPx + bottomPx
		}
	case LetterboxCustom:
		topPx = roundEvenInt(max(0, cfg.TopPx))
		bottomPx = roundEvenInt(max(0, cfg.BottomPx))
		effH = effH + topPx + bottomPx
	}
	return topPx, bottomPx, effW, effH
}

// BuildFFmpegLetterboxVF returns an FFmpeg video filter prefix ("pad=iw:ih+T+B:0:T:black")
// when vertical black bars are active, or "" when no padding is needed.
func BuildFFmpegLetterboxVF(srcW, srcH int, cfg LetterboxConfig) string {
	topPx, bottomPx, _, _ := ComputeLetterboxPadding(srcW, srcH, cfg)
	if topPx == 0 && bottomPx == 0 {
		return ""
	}
	return fmt.Sprintf("pad=iw:ih+%d+%d:0:%d:black", topPx, bottomPx, topPx)
}

// ApplyYUVLetterbox pads an I420 FrameYUV vertically with studio video black (Y=16, U=128, V=128)
// matching the proportional top/bottom black bars of cfg. When a preset target (16:9/16:10/4:3)
// already matches a 16:9 demo source, CinemaScope preview mattes are NOT fabricated unless padding > 0.
func ApplyYUVLetterbox(src *FrameYUV, srcW, srcH int, cfg LetterboxConfig) *FrameYUV {
	if src == nil || cfg.Mode == "" || cfg.Mode == LetterboxNone {
		return src
	}
	topSrc, botSrc, _, effH := ComputeLetterboxPadding(srcW, srcH, cfg)
	if topSrc == 0 && botSrc == 0 {
		return src
	}
	scale := float64(src.Height) / float64(max(1, srcH))
	padTop := roundEvenInt(int(math.Round(float64(topSrc) * scale)))
	padBot := roundEvenInt(int(math.Round(float64(botSrc) * scale)))
	if padTop == 0 && padBot == 0 {
		return src
	}

	// Keep preview height bounded cleanly while keeping exact aspect ratio via proportional matte
	outW := src.Width
	outH := src.Height + padTop + padBot
	if effH > 0 && outH > 960 {
		// Safety guard for extreme custom pixel inputs
		outH = 960
		padTop = min(padTop, outH/3)
		padBot = min(padBot, outH/3)
	}
	outW = roundEvenInt(outW)
	outH = roundEvenInt(outH)
	contentH := outH - padTop - padBot
	if contentH < 16 {
		return src
	}

	ySize := outW * outH
	hw, hh := outW/2, outH/2
	uvSize := hw * hh
	yBuf := make([]byte, ySize)
	uBuf := make([]byte, uvSize)
	vBuf := make([]byte, uvSize)
	for i := range yBuf {
		yBuf[i] = 16 // Studio black luma (BT.709 / BT.2020)
	}
	for i := range uBuf {
		uBuf[i] = 128
		vBuf[i] = 128
	}

	// Resample/copy source luma into [padTop, padTop+contentH)
	for y := 0; y < contentH; y++ {
		sy := y * src.Height / contentH
		if sy >= src.Height {
			sy = src.Height - 1
		}
		dstOff := (padTop + y) * outW
		srcOff := sy * src.StrideY
		copyLen := min(outW, src.Width)
		copy(yBuf[dstOff:dstOff+copyLen], src.Y[srcOff:srcOff+copyLen])
	}

	// Copy chroma planes into [padTop/2, (padTop+contentH)/2)
	uvTop := padTop / 2
	uvContentH := contentH / 2
	srcUVH := src.Height / 2
	for y := 0; y < uvContentH; y++ {
		sy := y * srcUVH / max(1, uvContentH)
		if sy >= srcUVH {
			sy = srcUVH - 1
		}
		dstOff := (uvTop + y) * hw
		srcOff := sy * src.StrideUV
		copyLen := min(hw, src.Width/2)
		copy(uBuf[dstOff:dstOff+copyLen], src.U[srcOff:srcOff+copyLen])
		copy(vBuf[dstOff:dstOff+copyLen], src.V[srcOff:srcOff+copyLen])
	}

	return &FrameYUV{
		FrameIndex: src.FrameIndex,
		PTSMS:      src.PTSMS,
		Width:      outW,
		Height:     outH,
		Y:          yBuf,
		U:          uBuf,
		V:          vBuf,
		StrideY:    outW,
		StrideUV:   hw,
	}
}
