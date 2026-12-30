package ui_test

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"

	"github.com/subforge/subforge/internal/ui"
)

func TestStudioContrast(t *testing.T) {
	channel := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	for _, dark := range []bool{false, true} {
		theme := ui.StudioTheme(dark)
		luminance := func(c s.Color) float64 {
			c = theme.Resolve(c)
			return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
		}
		check := func(fg, bg s.Color) {
			t.Helper()
			a, b := luminance(fg), luminance(bg)
			if ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05); ratio < 4.5 {
				t.Errorf("深色=%t 前景 %v 与背景 %v 的对比度只有 %.2f", dark, theme.Resolve(fg), theme.Resolve(bg), ratio)
			}
		}
		for _, bg := range []s.Color{ui.ColCanvas, ui.ColSidebar, ui.ColCard, ui.ColSelection, ui.ColElevated} {
			for _, fg := range []s.Color{ui.ColText, ui.ColTextMuted, ui.ColToolText, ui.ColAccent, ui.ColWarning, ui.ColDanger, ui.ColSuccess} {
				check(fg, bg)
			}
		}
		check(ui.ColAccentText, ui.ColAccent)
		check(ui.ColAccentText, ui.ColAccentHover)
	}
}
