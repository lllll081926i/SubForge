// SPDX-License-Identifier: GPL-3.0-or-later
package fx

import (
	"math"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ass"
)

func TestEasingCurvesAndMotionPresets(t *testing.T) {
	curves := []EasingCurve{EaseLinear, EaseOutExpo, EaseInOutCubic, EaseOutBack, EaseInQuad}
	for _, c := range curves {
		pts := SampleEasingCurve(c, 32)
		if len(pts) != 32 {
			t.Fatalf("expected 32 samples, got %d", len(pts))
		}
		if math.Abs(pts[0]) > 1e-6 || math.Abs(pts[len(pts)-1]-1.0) > 1e-6 {
			t.Fatalf("curve %s endpoints invalid: start=%f end=%f", c, pts[0], pts[len(pts)-1])
		}
	}
	// Elastic overshoot must briefly exceed 1.0 before settling at 1.0
	hasOvershoot := false
	for _, y := range SampleEasingCurve(EaseOutBack, 40) {
		if y > 1.02 {
			hasOvershoot = true
			break
		}
	}
	if !hasOvershoot {
		t.Fatalf("expected EaseOutBack to exhibit elastic overshoot > 1.02")
	}

	doc := ass.SampleDocument()
	id := doc.Events[0].ID
	if n := ApplyMotionPreset(doc, map[uint64]bool{id: true}, MotionElasticPop, 340, EaseOutBack); n != 1 {
		t.Fatalf("ApplyMotionPreset(MotionElasticPop) expected 1, got %d", n)
	}
	if !strings.Contains(doc.Events[0].RawText, `\fscx106`) {
		t.Fatalf("expected elastic overshoot tag in %q", doc.Events[0].RawText)
	}
	if n := ApplyMotionPreset(doc, map[uint64]bool{id: true}, MotionCinemaSlide, 300, EaseOutExpo); n != 1 || !strings.Contains(doc.Events[0].RawText, `\move(`) {
		t.Fatalf("MotionCinemaSlide failed: %q", doc.Events[0].RawText)
	}
	if n := ApplyMotionPreset(doc, map[uint64]bool{id: true}, MotionFocusPull, 320, EaseOutExpo); n != 1 || !strings.Contains(doc.Events[0].RawText, `\blur14`) {
		t.Fatalf("MotionFocusPull failed: %q", doc.Events[0].RawText)
	}
}
