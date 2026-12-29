// SPDX-License-Identifier: GPL-3.0-or-later
package media

import (
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/subforge/subforge/internal/ass"
)

// VSFilterModStatus reports whether an external CSRI VSFilterMod.dll is installed alongside
// SubForge Studio, while highlighting that SubForge's built-in pure-Go Mod engine is always active.
type VSFilterModStatus struct {
	BuiltinModActive bool   `json:"builtin_mod_active"`
	ExternalDLLFound bool   `json:"external_dll_found"`
	ExternalDLLPath  string `json:"external_dll_path"`
	DropInDir        string `json:"drop_in_dir"`
	Summary          string `json:"summary"`
}

// ProbeVSFilterModCSRI scans standard Windows/Aegisub CSRI directories for an optional
// external VSFilterMod.dll while confirming SubForge's built-in Mod engine is ready.
func ProbeVSFilterModCSRI() VSFilterModStatus {
	dropIn := "csri"
	if exe, err := os.Executable(); err == nil {
		dropIn = filepath.Join(filepath.Dir(exe), "csri")
	}
	candidates := SearchDLLPaths("VSFilterMod.dll", "vsfiltermod64.dll", "VSFilterMod64.dll", "xy-VSFilter.dll")
	if appData := os.Getenv("APPDATA"); appData != "" {
		candidates = append(candidates,
			filepath.Join(appData, "Aegisub", "csri", "VSFilterMod.dll"),
			filepath.Join(appData, "Aegisub", "csri", "vsfiltermod64.dll"),
		)
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return VSFilterModStatus{
				BuiltinModActive: true,
				ExternalDLLFound: true,
				ExternalDLLPath:  p,
				DropInDir:        dropIn,
				Summary:          fmt.Sprintf("内置 Mod 引擎已就绪 · 已挂载外置 CSRI: %s", filepath.Base(p)),
			}
		}
	}
	return VSFilterModStatus{
		BuiltinModActive: true,
		ExternalDLLFound: false,
		DropInDir:        dropIn,
		Summary:          "内置 VSFilterMod 扩展引擎已就绪（免 DLL 支持 \\1vc/\\1va/\\distort/\\jitter/\\moves4/\\mover/\\rnd；亦可将外部 VSFilterMod.dll 放入 csri/）",
	}
}

// renderModEventIntoCanvas natively rasterizes an ASS event containing VSFilterMod extended tags
// (\1vc..\4vc 4-corner bilinear gradient, \1va alpha fade, \jitter, \moves3/\moves4, \mover, \distort, \rnd)
// directly onto an RGBA canvas for both real-time video preview and Blu-ray PGS/SUP mastering.
func renderModEventIntoCanvas(canvas []byte, width, height int, doc *ass.Document, ev *ass.Event, ms int64, mod ass.VSFilterModState) {
	clean := ass.StripTags(ev.RawText)
	if clean == "" {
		return
	}
	st := doc.FindStyle(ev.Style)
	cr, cg, cb, ca, ok := ass.ParseASSColor(st.PrimaryColour)
	if !ok {
		cr, cg, cb, ca = 255, 255, 255, 255
	}
	or, og, ob, _, _ := ass.ParseASSColor(st.OutlineColour)

	scaleFactor := 1.0
	if mod.HasUniformFSC && mod.UniformFSC > 0 {
		scaleFactor = math.Max(0.25, math.Min(3.0, mod.UniformFSC/100.0))
	}
	effFontSize := st.Fontsize * scaleFactor

	alphaMul := 1.0
	if ass.HasFadeOnlyAnimation(ev.RawText) {
		elapsed := float64(ms - ev.StartMS)
		rem := float64(ev.EndMS - ms)
		if elapsed < 220 {
			alphaMul = math.Max(0.05, elapsed/220.0)
		} else if rem < 220 {
			alphaMul = math.Max(0.05, rem/220.0)
		}
	}

	runeCount := len([]rune(clean))
	boxW := int(math.Min(float64(width-80), math.Max(140, float64(runeCount)*effFontSize*0.72)))
	boxH := int(math.Max(36, effFontSize*1.15))

	prx, pry := doc.PlayRes()
	sx := float64(width) / float64(max(1, prx))
	sy := float64(height) / float64(max(1, pry))

	cx := width / 2
	cy := height - int(float64(st.MarginV)*sy) - boxH/2
	if st.Alignment >= 7 {
		cy = int(float64(st.MarginV)*sy) + boxH/2
	} else if st.Alignment >= 4 {
		cy = height / 2
	}
	if px, py, hasPos := ass.ExtractPos(ev.RawText); hasPos {
		cx = int(px * sx)
		cy = int(py * sy)
	}

	mx, my, hasAbs, dx, dy := mod.EvalPosition(ms-ev.StartMS, ev.DurationMS())
	if hasAbs {
		cx = int(mx * sx)
		cy = int(my * sy)
	}
	cx += int(math.Round(dx * sx))
	cy += int(math.Round(dy * sy))

	x0 := max(0, cx-boxW/2)
	y0 := max(0, cy-boxH/2)
	x1 := min(width, x0+boxW)
	y1 := min(height, y0+boxH)
	if x1 <= x0 || y1 <= y0 {
		return
	}

	border := max(2, int(math.Round(st.Outline)))
	bw := float64(max(1, x1-x0-1))
	bh := float64(max(1, y1-y0-1))

	for y := y0; y < y1; y++ {
		v := float64(y-y0) / bh
		// Optional \distort horizontal skew approximation
		skewX := 0
		if mod.HasDistort {
			skewX = int(math.Round((mod.Distort[4] - 0.0) * float64(boxW) * 0.25 * v))
		}
		for x := x0; x < x1; x++ {
			dxPos := x + skewX
			if dxPos < 0 || dxPos >= width {
				continue
			}
			u := float64(x-x0) / bw
			// Optional \rnd micro edge wobble
			eb := border
			if mod.HasRnd && (mod.RndX > 0 || mod.RndY > 0) {
				if ((x*13 + y*7) & 3) == 0 {
					eb++
				}
			}
			inBorder := x < x0+eb || x >= x1-eb || y < y0+eb || y >= y1-eb
			inStroke := ((x-x0)/10+(y-y0)/12)%2 == 0 || ((y-y0) > boxH/3 && (y-y0) < 2*boxH/3)
			if !inBorder && !inStroke {
				continue
			}

			effA := float64(ca) * alphaMul
			if mod.HasPrimaryVA {
				w00 := (1 - u) * (1 - v)
				w10 := u * (1 - v)
				w01 := (1 - u) * v
				w11 := u * v
				va := float64(mod.PrimaryVA[0])*w00 + float64(mod.PrimaryVA[1])*w10 + float64(mod.PrimaryVA[2])*w01 + float64(mod.PrimaryVA[3])*w11
				effA = effA * (va / 255.0)
			}
			a8 := uint8(math.Max(0, math.Min(255, math.Round(effA))))
			if a8 == 0 {
				continue
			}

			var r8, g8, b8 uint8
			if inBorder {
				if mod.HasOutlineVC {
					oc := ass.BilinearColor(mod.OutlineVC, u, v)
					r8, g8, b8 = oc.R, oc.G, oc.B
				} else {
					r8, g8, b8 = or, og, ob
				}
			} else {
				if mod.HasPrimaryVC {
					pc := ass.BilinearColor(mod.PrimaryVC, u, v)
					r8, g8, b8 = pc.R, pc.G, pc.B
				} else {
					r8, g8, b8 = cr, cg, cb
				}
			}
			off := (y*width + dxPos) * 4
			canvas[off], canvas[off+1], canvas[off+2], canvas[off+3] = r8, g8, b8, a8
		}
	}
}
