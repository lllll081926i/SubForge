// SPDX-License-Identifier: GPL-3.0-or-later
package media

import (
	"bufio"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"

	"github.com/subforge/subforge/internal/ass"
)

// FrameBounds describes the exact previous and current video frame time windows
// around a given millisecond timestamp (used by TypesettingTools/Aegisub 3.5.0's
// reworked video-position audio marker & safe midpoint snapping).
type FrameBounds struct {
	FrameIndex  int   `json:"frame_index"`
	PrevStartMS int64 `json:"prev_start_ms"`
	CurrStartMS int64 `json:"curr_start_ms"`
	CurrEndMS   int64 `json:"curr_end_ms"`
	PrevMidMS   int64 `json:"prev_mid_ms"`
	CurrMidMS   int64 `json:"curr_mid_ms"`
}

// FrameBoundsAt returns exact frame boundaries and safe midpoints (VFR-aware via FramePTSMS,
// falling back to exact rational CFR when no per-frame table is loaded).
func (m VideoMeta) FrameBoundsAt(ms int64) FrameBounds {
	fi := int(m.FrameIndexAt(ms))
	if fi < 0 {
		fi = 0
	}
	var prevStart, currStart, currEnd int64
	if len(m.FramePTSMS) >= 2 {
		if fi >= len(m.FramePTSMS) {
			fi = len(m.FramePTSMS) - 1
		}
		currStart = m.FramePTSMS[fi]
		if fi > 0 {
			prevStart = m.FramePTSMS[fi-1]
		} else {
			prevStart = max(int64(0), currStart-42)
		}
		if fi+1 < len(m.FramePTSMS) {
			currEnd = m.FramePTSMS[fi+1]
		} else {
			currEnd = currStart + max(int64(16), currStart-prevStart)
		}
	} else {
		fps := m.FPS()
		if fps <= 0 {
			fps = 23.976
		}
		frameDur := 1000.0 / fps
		currStart = int64(math.Round(float64(fi) * frameDur))
		currEnd = int64(math.Round(float64(fi+1) * frameDur))
		if fi > 0 {
			prevStart = int64(math.Round(float64(fi-1) * frameDur))
		} else {
			prevStart = 0
		}
	}
	return FrameBounds{
		FrameIndex:  fi,
		PrevStartMS: prevStart,
		CurrStartMS: currStart,
		CurrEndMS:   currEnd,
		PrevMidMS:   (prevStart + currStart) / 2,
		CurrMidMS:   (currStart + currEnd) / 2,
	}
}

// SaveTransparentSubtitlePNG renders only the subtitle overlay at timestamp ms with a
// fully transparent background into a lossless 32-bit straight-alpha NRGBA PNG (Aegisub 3.5.0 feature).
func SaveTransparentSubtitlePNG(doc *ass.Document, rend *ASSRenderer, ms int64, w, h int, outPath string) error {
	if rend == nil {
		return fmt.Errorf("subtitle renderer is nil")
	}
	if w <= 0 || h <= 0 {
		w, h = doc.PlayRes()
	}
	rgba, err := rend.RenderCanvasRGBA(doc, ms, w, h)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	// RenderCanvasRGBA outputs non-premultiplied (straight) RGBA; using image.NRGBA prevents white-halo artifacts.
	img := &image.NRGBA{
		Pix:    rgba,
		Stride: w * 4,
		Rect:   image.Rect(0, 0, w, h),
	}
	bw := bufio.NewWriterSize(f, 256*1024)
	enc := &png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(bw, img); err != nil {
		return err
	}
	return bw.Flush()
}

// SampleVideoPixelColor samples the exact decoded I420 YUV video pixel at script canvas
// coordinate (nx, ny) and returns both ASS BGR format (&HBBGGRR&) and web hex (#RRGGBB).
func SampleVideoPixelColor(yuv *FrameYUV, nx, ny float64, canvasW, canvasH int) (assColor string, hexRGB string, r, g, b uint8) {
	if yuv == nil || yuv.Width <= 0 || yuv.Height <= 0 || len(yuv.Y) == 0 {
		return "&HFFFFFF&", "#FFFFFF", 255, 255, 255
	}
	if canvasW <= 0 {
		canvasW = 1920
	}
	if canvasH <= 0 {
		canvasH = 1080
	}
	px := int(math.Round(nx / float64(canvasW) * float64(yuv.Width-1)))
	py := int(math.Round(ny / float64(canvasH) * float64(yuv.Height-1)))
	if px < 0 {
		px = 0
	}
	if px >= yuv.Width {
		px = yuv.Width - 1
	}
	if py < 0 {
		py = 0
	}
	if py >= yuv.Height {
		py = yuv.Height - 1
	}

	yIdx := py*yuv.StrideY + px
	uvIdx := (py/2)*yuv.StrideUV + (px / 2)
	if yIdx >= len(yuv.Y) || uvIdx >= len(yuv.U) || uvIdx >= len(yuv.V) {
		return "&HFFFFFF&", "#FFFFFF", 255, 255, 255
	}

	// BT.709 Limited Range YCbCr -> RGB
	Y := float64(yuv.Y[yIdx]) - 16.0
	Cb := float64(yuv.U[uvIdx]) - 128.0
	Cr := float64(yuv.V[uvIdx]) - 128.0

	rf := 1.164383*Y + 1.792741*Cr
	gf := 1.164383*Y - 0.213249*Cb - 0.532909*Cr
	bf := 1.164383*Y + 2.112402*Cb

	clamp8 := func(v float64) uint8 {
		if v <= 0 {
			return 0
		}
		if v >= 255 {
			return 255
		}
		return uint8(math.Round(v))
	}
	r, g, b = clamp8(rf), clamp8(gf), clamp8(bf)
	assColor = fmt.Sprintf("&H%02X%02X%02X&", b, g, r)
	hexRGB = fmt.Sprintf("#%02X%02X%02X", r, g, b)
	return assColor, hexRGB, r, g, b
}
