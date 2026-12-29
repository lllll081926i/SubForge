// SPDX-License-Identifier: GPL-3.0-or-later
package fx

import (
	"fmt"
	"math"
	"strings"

	"github.com/subforge/subforge/internal/ass"
)

// EasingCurve defines an After Effects-style interpolation curve for subtitle keyframe animations.
type EasingCurve string

const (
	EaseLinear     EasingCurve = "linear"      // 线性匀速 (accel=1.0)
	EaseOutExpo    EasingCurve = "ease_out"    // AE 经典疾出缓停 (accel=0.32)
	EaseInOutCubic EasingCurve = "ease_in_out" // 丝滑缓入缓出
	EaseOutBack    EasingCurve = "elastic_pop" // 弹性过冲回弹
	EaseInQuad     EasingCurve = "ease_in"     // 渐加速 (accel=2.2)
)

// MotionPresetID identifies a one-click PR/AE-grade subtitle motion preset.
type MotionPresetID string

const (
	MotionElasticPop  MotionPresetID = "elastic_pop"  // 弹性缩放弹出 (\fscx78 -> 106 -> 100)
	MotionCinemaSlide MotionPresetID = "cinema_slide" // 电影底部丝滑推入 (\move + \fad)
	MotionFocusPull   MotionPresetID = "focus_pull"   // 焦外模糊聚焦淡入 (\blur14 -> \blur0.6)
	MotionSmoothZoom  MotionPresetID = "smooth_zoom"  // 电影缓停微缩放 (\fscx92 -> 100)
	MotionLetterTrack MotionPresetID = "letter_track" // 电影片名缓扩字距 (\fsp0 -> \fsp8)
)

// EvaluateEasing evaluates curve at normalized time t in [0, 1].
func EvaluateEasing(curve EasingCurve, t float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	switch curve {
	case EaseOutExpo:
		return 1.0 - math.Pow(2.0, -9.0*t)
	case EaseInOutCubic:
		if t < 0.5 {
			return 4 * t * t * t
		}
		return 1 - math.Pow(-2*t+2, 3)/2
	case EaseOutBack:
		const c1 = 1.70158
		const c3 = c1 + 1
		return 1 + c3*math.Pow(t-1, 3) + c1*math.Pow(t-1, 2)
	case EaseInQuad:
		return t * t
	default:
		return t
	}
}

// ASSAccelForCurve maps an EasingCurve to its closest ASS \t(t1,t2,accel,...) exponent.
func ASSAccelForCurve(curve EasingCurve) float64 {
	switch curve {
	case EaseOutExpo:
		return 0.32
	case EaseOutBack:
		return 0.42
	case EaseInQuad:
		return 2.20
	case EaseInOutCubic:
		return 0.65
	default:
		return 1.0
	}
}

// SampleEasingCurve returns n normalized output values y(t) across t in [0, 1] for GPU curve preview rendering.
func SampleEasingCurve(curve EasingCurve, n int) []float64 {
	if n < 2 {
		n = 2
	}
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		t := float64(i) / float64(n-1)
		out[i] = EvaluateEasing(curve, t)
	}
	return out
}

// ApplyMotionPreset injects AE-grade keyframed ASS motion tags (\t, \move, \fad, \blur, \fscx/\fscy, \fsp)
// onto all target events in doc using the selected EasingCurve and durationMS.
func ApplyMotionPreset(doc *ass.Document, targetIDs map[uint64]bool, preset MotionPresetID, durationMS int, curve EasingCurve) int {
	if doc == nil {
		return 0
	}
	if durationMS < 80 {
		durationMS = 320
	}
	if durationMS > 2000 {
		durationMS = 2000
	}
	accel := ASSAccelForCurve(curve)
	pw, ph := doc.PlayRes()
	if pw <= 0 || ph <= 0 {
		pw, ph = 1920, 1080
	}

	applied := 0
	for _, ev := range doc.Events {
		if ev.IsComment || (len(targetIDs) > 0 && !targetIDs[ev.ID]) {
			continue
		}
		dur := int(ev.DurationMS())
		if dur <= 0 {
			dur = 2000
		}
		animMS := min(durationMS, max(80, dur/2))
		fadeOut := min(220, max(80, dur/5))

		// Preserve existing \pos if present; otherwise place near style's natural anchor
		x, y, hasPos := ass.ExtractPos(ev.RawText)
		if !hasPos {
			x = float64(pw) * 0.5
			y = float64(ph) * 0.88
		}

		var tag string
		switch preset {
		case MotionElasticPop:
			t1 := int(math.Round(float64(animMS) * 0.65))
			tag = fmt.Sprintf(`{\fscx76\fscy76\fad(90,%d)\t(0,%d,0.35,\fscx106\fscy106)\t(%d,%d,0.75,\fscx100\fscy100)}`,
				fadeOut, t1, t1, animMS)
		case MotionCinemaSlide:
			offsetY := math.Max(18, float64(ph)*0.026)
			tag = fmt.Sprintf(`{\move(%.0f,%.0f,%.0f,%.0f,0,%d)\fad(%d,%d)}`,
				x, y+offsetY, x, y, animMS, min(180, animMS), fadeOut)
		case MotionFocusPull:
			tag = fmt.Sprintf(`{\blur14\fad(%d,%d)\t(0,%d,%.2f,\blur0.6)}`,
				min(200, animMS), fadeOut, animMS, accel)
		case MotionSmoothZoom:
			tag = fmt.Sprintf(`{\fscx92\fscy92\fad(%d,%d)\t(0,%d,%.2f,\fscx100\fscy100)}`,
				min(180, animMS), fadeOut, animMS, accel)
		case MotionLetterTrack:
			tag = fmt.Sprintf(`{\fsp0\fad(%d,%d)\t(0,%d,%.2f,\fsp6)}`,
				min(200, animMS), fadeOut, min(dur, animMS*2), accel)
		default:
			continue
		}

		plain := strings.TrimSpace(ass.StripTags(ev.RawText))
		if plain == "" {
			continue
		}
		ev.RawText = tag + strings.ReplaceAll(plain, "\n", `\N`)
		applied++
	}
	if applied > 0 {
		doc.BumpVersion()
	}
	return applied
}
