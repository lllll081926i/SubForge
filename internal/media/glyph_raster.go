// SPDX-License-Identifier: GPL-3.0-or-later
package media

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/subforge/subforge/internal/ass"
)

// GlyphRasterizer renders real TrueType/OpenType CJK, Japanese, and Latin glyphs
// with true ASS outline stroke dilation, drop shadow, Gaussian blur, karaoke sweep,
// and full VSFilterMod extensions (\1vc..\4vc, \1va, \distort, \jitter, \moves3/\moves4, \mover, \rnd).
// Used both for zero-DLL fallback preview/PGS-SUP mastering and for native VSFilterMod rendering.
type GlyphRasterizer struct {
	mu          sync.Mutex
	docFonts    map[string]*sfnt.Font
	fontSource  *ass.EmbeddedFont
	memFonts    map[string]*sfnt.Font
	diskFonts   map[string]*sfnt.Font
	defaultCJK  *sfnt.Font
	defaultLat  *sfnt.Font
	scannedDisk bool
	faceCache   map[faceKey]font.Face
}

type faceKey struct {
	fontPtr *sfnt.Font
	sizeQ   int // size in quarter-pixels for tight cache hit rate
}

func NewGlyphRasterizer() *GlyphRasterizer {
	return &GlyphRasterizer{
		memFonts:  make(map[string]*sfnt.Font),
		diskFonts: make(map[string]*sfnt.Font),
		faceCache: make(map[faceKey]font.Face),
	}
}

// AddMemoryFont registers an embedded TTF/OTF/TTC font (e.g. from ASS [Fonts]).
func (g *GlyphRasterizer) AddMemoryFont(name string, data []byte) {
	if len(data) == 0 {
		return
	}
	f := parseSFNTFont(data)
	if f == nil {
		return
	}
	g.mu.Lock()
	g.memFonts[strings.ToLower(strings.TrimSpace(name))] = f
	g.mu.Unlock()
}

func parseSFNTFont(data []byte) *sfnt.Font {
	if f, err := opentype.Parse(data); err == nil {
		return f
	}
	if coll, err := opentype.ParseCollection(data); err == nil && coll.NumFonts() > 0 {
		if f, err := coll.Font(0); err == nil {
			return f
		}
	}
	return nil
}

func (g *GlyphRasterizer) ensureDiskFontsLocked() {
	if g.scannedDisk {
		return
	}
	g.scannedDisk = true

	var cjkCandidates, latCandidates []string
	if runtime.GOOS == "windows" {
		winFonts := filepath.Join(os.Getenv("WINDIR"), "Fonts")
		if winFonts == "Fonts" {
			winFonts = `C:\Windows\Fonts`
		}
		cjkCandidates = []string{
			filepath.Join("fonts", "NotoSansCJK-Regular.ttc"),
			filepath.Join(winFonts, "msyh.ttc"),
			filepath.Join(winFonts, "msyhbd.ttc"),
			filepath.Join(winFonts, "simhei.ttf"),
			filepath.Join(winFonts, "simsun.ttc"),
			filepath.Join(winFonts, "yugothm.ttc"),
			filepath.Join(winFonts, "meiryo.ttc"),
		}
		latCandidates = []string{
			filepath.Join(winFonts, "segoeui.ttf"),
			filepath.Join(winFonts, "arial.ttf"),
			filepath.Join(winFonts, "calibri.ttf"),
		}
	} else {
		cjkCandidates = []string{
			filepath.Join("fonts", "NotoSansCJK-Regular.ttc"),
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
			"/usr/share/fonts/opentype/ipafont-gothic/ipagp.ttf",
			"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
		}
		latCandidates = []string{
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
			"/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
			"/usr/share/fonts/truetype/freefont/FreeSans.ttf",
		}
	}

	loadFirst := func(paths []string) *sfnt.Font {
		for _, p := range paths {
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			if f := parseSFNTFont(data); f != nil {
				base := strings.ToLower(strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)))
				g.diskFonts[base] = f
				return f
			}
		}
		return nil
	}

	g.defaultCJK = loadFirst(cjkCandidates)
	g.defaultLat = loadFirst(latCandidates)
	if g.defaultCJK == nil {
		g.defaultCJK = g.defaultLat
	}
	if g.defaultLat == nil {
		g.defaultLat = g.defaultCJK
	}
}

func (g *GlyphRasterizer) resolveFontLocked(fontName string, preferCJK bool) *sfnt.Font {
	g.ensureDiskFontsLocked()
	key := strings.ToLower(strings.TrimSpace(fontName))
	if f := g.docFonts[key]; f != nil {
		return f
	}
	if f := g.memFonts[key]; f != nil {
		return f
	}
	if f := g.diskFonts[key]; f != nil {
		return f
	}
	// Direct lookup in ./fonts/
	for _, ext := range []string{".ttf", ".otf", ".ttc"} {
		if data, err := os.ReadFile(filepath.Join("fonts", fontName+ext)); err == nil {
			if f := parseSFNTFont(data); f != nil {
				g.diskFonts[key] = f
				return f
			}
		}
	}
	if preferCJK && g.defaultCJK != nil {
		return g.defaultCJK
	}
	if g.defaultLat != nil && !preferCJK {
		return g.defaultLat
	}
	return g.defaultCJK
}

// 整行使用同一字体，保证测量宽度、卡拉 OK 进度和字形一致。
func (g *GlyphRasterizer) fontForTextLocked(name, text string) (*sfnt.Font, string) {
	nonASCII := strings.IndexFunc(text, func(r rune) bool { return r > 127 }) >= 0
	f := g.resolveFontLocked(name, nonASCII)
	if f == nil {
		return nil, "没有可用字体"
	}
	missing := func(face *sfnt.Font) rune {
		var buf sfnt.Buffer
		for _, r := range text {
			if unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Variation_Selector, r) {
				continue
			}
			if index, err := face.GlyphIndex(&buf, r); err != nil || index == 0 {
				return r
			}
		}
		return 0
	}
	if r := missing(f); r != 0 {
		if g.defaultCJK != nil && f != g.defaultCJK && missing(g.defaultCJK) == 0 {
			return g.defaultCJK, fmt.Sprintf("%s 缺少 %U，整行已切换备用字体", name, r)
		}
		return f, fmt.Sprintf("当前字体缺少 %U，字幕可能显示为方框", r)
	}
	return f, ""
}

func (g *GlyphRasterizer) getFaceLocked(f *sfnt.Font, sizePx float64) font.Face {
	if f == nil {
		return nil
	}
	if sizePx < 8 {
		sizePx = 8
	}
	if sizePx > 240 {
		sizePx = 240
	}
	q := int(math.Round(sizePx * 4))
	k := faceKey{fontPtr: f, sizeQ: q}
	if fc, ok := g.faceCache[k]; ok {
		return fc
	}
	// Evict cache if it grows too large across varied sizes
	if len(g.faceCache) > 64 {
		for oldK, oldF := range g.faceCache {
			_ = oldF.Close()
			delete(g.faceCache, oldK)
		}
	}
	fc, err := opentype.NewFace(f, &opentype.FaceOptions{
		Size:    float64(q) / 4.0,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil
	}
	g.faceCache[k] = fc
	return fc
}

// RenderEventIntoCanvas rasterizes a single ASS event (with full standard overrides AND
// VSFilterMod extensions) with real antialiased TrueType/OpenType glyphs directly onto canvas.
func (g *GlyphRasterizer) RenderEventIntoCanvas(canvas []byte, width, height int, doc *ass.Document, ev *ass.Event, ms int64) bool {
	if g == nil || doc == nil || ev == nil || ev.IsComment {
		return false
	}
	clean := ass.StripTags(ev.RawText)
	if clean == "" {
		return false
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.syncDocumentFonts(doc)
	st := doc.FindStyle(ev.Style)
	mod := ass.ParseVSFilterModTags(ev.RawText)

	prx, pry := doc.PlayRes()
	sx := float64(width) / float64(max(1, prx))
	sy := float64(height) / float64(max(1, pry))

	// Resolve effective typography & inline overrides
	fontName := st.Fontname
	fontSize := st.Fontsize
	outline := st.Outline
	shadow := st.Shadow
	blur := 0.0
	align := st.Alignment
	if align < 1 || align > 9 {
		align = 2
	}

	cr, cg, cb, ca, ok := ass.ParseASSColor(st.PrimaryColour)
	if !ok {
		cr, cg, cb, ca = 255, 255, 255, 255
	}
	sr, sg, sb, sa, ok2 := ass.ParseASSColor(st.SecondaryColour)
	if !ok2 {
		sr, sg, sb, sa = cr, cg, cb, ca
	}
	or, og, ob, oa, ok3 := ass.ParseASSColor(st.OutlineColour)
	if !ok3 {
		or, og, ob, oa = 16, 20, 26, 220
	}
	shr, shg, shb, sha, ok4 := ass.ParseASSColor(st.BackColour)
	if !ok4 {
		shr, shg, shb, sha = 0, 0, 0, 150
	}

	var fadIn, fadOut float64
	hasMove := false
	var mvX1, mvY1, mvX2, mvY2 float64
	var mvT1, mvT2 int64
	var spans []glyphSpan
	var start, duration int64
	start = ev.StartMS
	var sweep bool

	tokens := ass.ParseTokens(ev.RawText)
	for _, tok := range tokens {
		if !tok.IsBlock {
			spans = append(spans, glyphSpan{ass.StripTags(tok.Text), [4]byte{cr, cg, cb, ca}, [4]byte{sr, sg, sb, sa}, start, duration, sweep})
			continue
		}
		for _, t := range tok.Tags {
			switch t.Name {
			case "fn":
				if s := strings.TrimSpace(t.Args); s != "" {
					fontName = s
				}
			case "fs":
				if v, err := strconv.ParseFloat(strings.TrimSpace(t.Args), 64); err == nil && v > 0 {
					fontSize = v
				}
			case "bord":
				if v, err := strconv.ParseFloat(strings.TrimSpace(t.Args), 64); err == nil && v >= 0 {
					outline = v
				}
			case "shad":
				if v, err := strconv.ParseFloat(strings.TrimSpace(t.Args), 64); err == nil && v >= 0 {
					shadow = v
				}
			case "blur", "be":
				if v, err := strconv.ParseFloat(strings.TrimSpace(t.Args), 64); err == nil && v >= 0 {
					blur = v
				}
			case "an":
				if v, err := strconv.Atoi(strings.TrimSpace(t.Args)); err == nil && v >= 1 && v <= 9 {
					align = v
				}
			case "c", "1c":
				if r, g, b, _, ok := ass.ParseASSColor(t.Args); ok {
					cr, cg, cb = r, g, b
				}
			case "2c":
				if r, g, b, _, ok := ass.ParseASSColor(t.Args); ok {
					sr, sg, sb = r, g, b
				}
			case "3c":
				if r, g, b, _, ok := ass.ParseASSColor(t.Args); ok {
					or, og, ob = r, g, b
				}
			case "4c":
				if r, g, b, _, ok := ass.ParseASSColor(t.Args); ok {
					shr, shg, shb = r, g, b
				}
			case "fad":
				if len(t.Params) >= 2 {
					fadIn, _ = strconv.ParseFloat(t.Params[0], 64)
					fadOut, _ = strconv.ParseFloat(t.Params[1], 64)
				}
			case "move":
				if len(t.Params) >= 4 {
					mvX1, _ = strconv.ParseFloat(t.Params[0], 64)
					mvY1, _ = strconv.ParseFloat(t.Params[1], 64)
					mvX2, _ = strconv.ParseFloat(t.Params[2], 64)
					mvY2, _ = strconv.ParseFloat(t.Params[3], 64)
					if len(t.Params) >= 6 {
						mvT1, _ = strconv.ParseInt(t.Params[4], 10, 64)
						mvT2, _ = strconv.ParseInt(t.Params[5], 10, 64)
					}
					hasMove = true
				}
			case "k", "kf", "K", "ko":
				start += duration
				cs, _ := strconv.ParseInt(t.Args, 10, 64)
				duration = max(0, cs*10)
				sweep = t.Name == "kf" || t.Name == "K"
			}
		}
	}

	if mod.HasUniformFSC && mod.UniformFSC > 0 {
		fontSize *= math.Max(0.25, math.Min(3.0, mod.UniformFSC/100.0))
	}

	// Fade envelope
	alphaMul := 1.0
	if fadIn > 0 {
		elapsed := float64(ms - ev.StartMS)
		if elapsed < fadIn {
			alphaMul = math.Min(alphaMul, math.Max(0.0, elapsed/fadIn))
		}
	}
	if fadOut > 0 {
		rem := float64(ev.EndMS - ms)
		if rem < fadOut {
			alphaMul = math.Min(alphaMul, math.Max(0.0, rem/fadOut))
		}
	}
	if alphaMul <= 0.01 {
		return true
	}

	sf, _ := g.fontForTextLocked(fontName, clean)
	if sf == nil {
		return false
	}

	scaledFontSize := fontSize * sy * 0.88
	face := g.getFaceLocked(sf, scaledFontSize)
	if face == nil {
		return false
	}

	lines := strings.Split(clean, "\n")
	metrics := face.Metrics()
	ascent := metrics.Ascent.Ceil()
	descent := metrics.Descent.Ceil()
	lineH := max(12, ascent+descent+max(2, int(scaledFontSize*0.18)))

	lineWidths := make([]int, len(lines))
	maxLineW := 0
	for i, ln := range lines {
		w := font.MeasureString(face, ln).Ceil()
		lineWidths[i] = w
		if w > maxLineW {
			maxLineW = w
		}
	}
	if maxLineW <= 0 {
		return true
	}

	bordPx := int(math.Round(outline * sy))
	if outline > 0 && bordPx < 1 {
		bordPx = 1
	}
	if bordPx > 10 {
		bordPx = 10
	}
	shadPx := int(math.Round(shadow * sy))
	if shadPx > 12 {
		shadPx = 12
	}
	blurPx := int(math.Round(blur * sy))
	if blurPx > 6 {
		blurPx = 6
	}

	pad := bordPx + shadPx + blurPx + 4
	maskW := maxLineW + pad*2
	maskH := len(lines)*lineH + pad*2
	if maskW > width {
		maskW = width
	}
	if maskH > height {
		maskH = height
	}

	// Rasterize antialiased glyph alpha into tight bounding box
	glyphMask := image.NewAlpha(image.Rect(0, 0, maskW, maskH))
	drawer := font.Drawer{
		Dst:  glyphMask,
		Src:  image.Opaque,
		Face: face,
	}
	for i, ln := range lines {
		lx := pad
		switch align {
		case 2, 5, 8: // Center
			lx = (maskW - lineWidths[i]) / 2
		case 3, 6, 9: // Right
			lx = maskW - pad - lineWidths[i]
		}
		if lx < 0 {
			lx = 0
		}
		ly := pad + i*lineH + ascent
		drawer.Dot = fixed.P(lx, ly)
		drawer.DrawString(ln)
	}

	// Compute real dilated circular outline mask when outline > 0
	var outlineMask []uint8
	if bordPx > 0 {
		outlineMask = dilateAlphaCircular(glyphMask.Pix, maskW, maskH, bordPx)
		if blurPx > 0 {
			outlineMask = boxBlurAlpha(outlineMask, maskW, maskH, blurPx)
		}
	} else if blurPx > 0 {
		blurred := boxBlurAlpha(glyphMask.Pix, maskW, maskH, blurPx)
		copy(glyphMask.Pix, blurred)
	}

	// Determine destination anchor position (honoring \an, \pos, \move, \moves3/\moves4, \mover, \jitter, \fsvp)
	var anchorX, anchorY float64
	switch align {
	case 1, 4, 7:
		anchorX = float64(st.MarginL) * sx
	case 3, 6, 9:
		anchorX = float64(width) - float64(st.MarginR)*sx
	default:
		anchorX = float64(width) / 2.0
	}
	switch align {
	case 7, 8, 9:
		anchorY = float64(st.MarginV) * sy
	case 4, 5, 6:
		anchorY = float64(height) / 2.0
	default:
		anchorY = float64(height) - float64(st.MarginV)*sy
	}

	if px, py, hasPos := ass.ExtractPos(ev.RawText); hasPos {
		anchorX = px * sx
		anchorY = py * sy
	}
	if hasMove {
		t1, t2 := mvT1, mvT2
		if t2 <= t1 {
			t1, t2 = 0, max(1, ev.DurationMS())
		}
		u := math.Max(0, math.Min(1, float64(ms-ev.StartMS-t1)/float64(max(1, t2-t1))))
		anchorX = (mvX1 + (mvX2-mvX1)*u) * sx
		anchorY = (mvY1 + (mvY2-mvY1)*u) * sy
	}
	if mod.HasModTags {
		mx, my, hasAbs, dx, dy := mod.EvalPosition(ms-ev.StartMS, ev.DurationMS())
		if hasAbs {
			anchorX = mx * sx
			anchorY = my * sy
		}
		anchorX += dx * sx
		anchorY += dy * sy
	}

	// Convert anchor to top-left of mask box based on \an alignment
	var dstX0, dstY0 int
	switch align {
	case 1, 4, 7:
		dstX0 = int(math.Round(anchorX)) - pad
	case 3, 6, 9:
		dstX0 = int(math.Round(anchorX)) - maskW + pad
	default:
		dstX0 = int(math.Round(anchorX)) - maskW/2
	}
	switch align {
	case 7, 8, 9:
		dstY0 = int(math.Round(anchorY)) - pad
	case 4, 5, 6:
		dstY0 = int(math.Round(anchorY)) - maskH/2
	default:
		dstY0 = int(math.Round(anchorY)) - maskH + pad
	}

	// 1. Composite Drop Shadow (shifted by +shadPx, +shadPx)
	if shadPx > 0 && sha > 0 {
		src := outlineMask
		if src == nil {
			src = glyphMask.Pix
		}
		compositeMaskFlat(canvas, width, height, src, maskW, maskH, dstX0+shadPx, dstY0+shadPx,
			shr, shg, shb, uint8(math.Round(float64(sha)*alphaMul)))
	}

	// 2. Composite Outline Stroke (supports VSFilterMod \3vc 4-corner gradient!)
	if outlineMask != nil && oa > 0 {
		compositeMaskStyled(canvas, width, height, outlineMask, maskW, maskH, dstX0, dstY0,
			or, og, ob, oa, alphaMul, mod.HasOutlineVC, mod.OutlineVC, mod.HasPrimaryVA, mod.PrimaryVA, mod.HasDistort, mod.Distort, mod.HasRnd)
	}

	// 3. Composite Glyph Fill (supports VSFilterMod \1vc 4-corner gradient, \1va alpha gradient & Karaoke sweep!)
	if ca > 0 {
		if duration > 0 || len(spans) > 1 && !mod.HasPrimaryVC {
			compositeSpans(canvas, width, height, glyphMask.Pix, maskW, maskH, dstX0, dstY0, alphaMul, spans, ms, face, pad, align, lineH, lineWidths)
		} else {
			compositeMaskStyled(canvas, width, height, glyphMask.Pix, maskW, maskH, dstX0, dstY0,
				cr, cg, cb, ca, alphaMul, mod.HasPrimaryVC, mod.PrimaryVC, mod.HasPrimaryVA, mod.PrimaryVA, mod.HasDistort, mod.Distort, mod.HasRnd)
		}
	}

	return true
}

func dilateAlphaCircular(src []uint8, w, h, radius int) []uint8 {
	dst := make([]uint8, len(src))
	type offset struct{ dx, dy int }
	var offsets []offset
	r2 := radius * radius
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			if dx*dx+dy*dy <= r2 {
				offsets = append(offsets, offset{dx, dy})
			}
		}
	}
	for y := 0; y < h; y++ {
		rowOff := y * w
		for x := 0; x < w; x++ {
			v := src[rowOff+x]
			if v == 0 {
				continue
			}
			for _, o := range offsets {
				nx, ny := x+o.dx, y+o.dy
				if nx >= 0 && nx < w && ny >= 0 && ny < h {
					idx := ny*w + nx
					if v > dst[idx] {
						dst[idx] = v
					}
				}
			}
		}
	}
	return dst
}

func boxBlurAlpha(src []uint8, w, h, radius int) []uint8 {
	if radius <= 0 {
		return src
	}
	tmp := make([]uint8, len(src))
	dst := make([]uint8, len(src))
	diam := radius*2 + 1
	// Horizontal pass
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			sum := 0
			for dx := -radius; dx <= radius; dx++ {
				nx := x + dx
				if nx < 0 {
					nx = 0
				} else if nx >= w {
					nx = w - 1
				}
				sum += int(src[row+nx])
			}
			tmp[row+x] = uint8(sum / diam)
		}
	}
	// Vertical pass
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sum := 0
			for dy := -radius; dy <= radius; dy++ {
				ny := y + dy
				if ny < 0 {
					ny = 0
				} else if ny >= h {
					ny = h - 1
				}
				sum += int(tmp[ny*w+x])
			}
			dst[y*w+x] = uint8(sum / diam)
		}
	}
	return dst
}

func compositeMaskFlat(canvas []byte, cw, ch int, mask []uint8, mw, mh, dstX, dstY int, cr, cg, cb, ca uint8) {
	if ca == 0 {
		return
	}
	for y := 0; y < mh; y++ {
		py := dstY + y
		if py < 0 || py >= ch {
			continue
		}
		mRow := y * mw
		for x := 0; x < mw; x++ {
			cov := uint32(mask[mRow+x])
			if cov == 0 {
				continue
			}
			px := dstX + x
			if px < 0 || px >= cw {
				continue
			}
			sa := (cov*uint32(ca)*257 + 32768) >> 16
			blendPixelStraight(canvas, (py*cw+px)*4, cr, cg, cb, uint8(sa))
		}
	}
}

func compositeMaskStyled(canvas []byte, cw, ch int, mask []uint8, mw, mh, dstX, dstY int,
	cr, cg, cb, ca uint8, alphaMul float64,
	hasVC bool, vc [4]color.NRGBA,
	hasVA bool, va [4]uint8,
	hasDistort bool, distort [6]float64,
	hasRnd bool,
) {
	fw := float64(max(1, mw-1))
	fh := float64(max(1, mh-1))
	for y := 0; y < mh; y++ {
		py := dstY + y
		if py < 0 || py >= ch {
			continue
		}
		v := float64(y) / fh
		skewX := 0
		if hasDistort {
			skewX = int(math.Round(distort[4] * float64(mw) * 0.22 * v))
		}
		mRow := y * mw
		for x := 0; x < mw; x++ {
			cov := uint32(mask[mRow+x])
			if cov == 0 {
				continue
			}
			rx := x + skewX
			if hasRnd && cov < 220 {
				rx += ((x*7 + y*13) % 3) - 1
			}
			px := dstX + rx
			if px < 0 || px >= cw {
				continue
			}
			u := float64(x) / fw
			effA := float64(ca) * alphaMul
			if hasVA {
				w00 := (1 - u) * (1 - v)
				w10 := u * (1 - v)
				w01 := (1 - u) * v
				w11 := u * v
				vaVal := float64(va[0])*w00 + float64(va[1])*w10 + float64(va[2])*w01 + float64(va[3])*w11
				effA *= vaVal / 255.0
			}
			sa := (cov*uint32(math.Max(0, math.Min(255, math.Round(effA))))*257 + 32768) >> 16
			if sa == 0 {
				continue
			}
			r8, g8, b8 := cr, cg, cb
			if hasVC {
				c := ass.BilinearColor(vc, u, v)
				r8, g8, b8 = c.R, c.G, c.B
			}
			blendPixelStraight(canvas, (py*cw+px)*4, r8, g8, b8, uint8(sa))
		}
	}
}

type glyphSpan struct {
	text               string
	primary, secondary [4]byte
	start, duration    int64
	sweep              bool
}

// 根据同一字体的实际字宽定位颜色边界。每个音节拥有独立起点和时长。
func compositeSpans(canvas []byte, cw, ch int, mask []byte, mw, mh, dx, dy int, alpha float64, spans []glyphSpan, ms int64, face font.Face, pad, align, lineH int, widths []int) {
	colors := make([][4]byte, mw*len(widths))
	line := 0
	offset := func() int {
		switch align {
		case 2, 5, 8:
			return max(0, (mw-widths[line])/2)
		case 3, 6, 9:
			return max(0, mw-pad-widths[line])
		}
		return pad
	}
	x := fixed.I(offset())
	for _, run := range spans {
		for i, text := range strings.Split(run.text, "\n") {
			if i > 0 {
				line++
				if line >= len(widths) {
					return
				}
				x = fixed.I(offset())
			}
			end := x + font.MeasureString(face, text)
			split := end.Round()
			if run.duration > 0 {
				if ms < run.start {
					split = x.Round()
				} else if run.sweep && ms < run.start+run.duration {
					split = x.Round() + int(int64((end-x).Round())*(ms-run.start)/run.duration)
				}
			}
			for j := max(0, x.Round()); j < min(mw, end.Round()); j++ {
				c := run.primary
				if j >= split {
					c = run.secondary
				}
				colors[line*mw+j] = c
			}
			x = end
		}
	}
	for y := 0; y < mh; y++ {
		if y+dy < 0 || y+dy >= ch {
			continue
		}
		row := min(len(widths)-1, max(0, (y-pad)/lineH))
		for x := 0; x < mw; x++ {
			cov := mask[y*mw+x]
			if cov == 0 || x+dx < 0 || x+dx >= cw {
				continue
			}
			c := colors[row*mw+x]
			blendPixelStraight(canvas, ((y+dy)*cw+x+dx)*4, c[0], c[1], c[2], byte(math.Round(float64(cov)*float64(c[3])*alpha/255)))
		}
	}
}

// ASS 字体每个字符携带六位数据，字符值偏移 33。
func decodeFont(lines []string) []byte {
	var data []byte
	var acc uint32
	var bits uint
	for _, ln := range lines {
		for _, v := range []byte(ln) {
			if v < 33 || v > 96 {
				return nil
			}
			acc = acc<<6 | uint32(v-33)
			bits += 6
			if bits >= 8 {
				bits -= 8
				data = append(data, byte(acc>>bits))
			}
		}
	}
	return data
}

func (g *GlyphRasterizer) syncDocumentFonts(doc *ass.Document) {
	var src *ass.EmbeddedFont
	if len(doc.Fonts) > 0 {
		src = &doc.Fonts[0]
	}
	if src == g.fontSource {
		return
	}
	g.fontSource = src
	g.docFonts = make(map[string]*sfnt.Font)
	for key, face := range g.faceCache {
		_ = face.Close()
		delete(g.faceCache, key)
	}
	for _, item := range doc.Fonts {
		f := parseSFNTFont(decodeFont(item.Lines))
		if f == nil {
			continue
		}
		family, _ := f.Name(nil, sfnt.NameIDFamily)
		full, _ := f.Name(nil, sfnt.NameIDFull)
		for _, name := range []string{family, full, strings.TrimSuffix(item.FileName, filepath.Ext(item.FileName))} {
			if name != "" {
				g.docFonts[strings.ToLower(name)] = f
			}
		}
	}
}

func blendPixelStraight(canvas []byte, off int, r, g, b, sa uint8) {
	if sa == 0 {
		return
	}
	da := uint32(canvas[off+3])
	if da == 0 {
		canvas[off], canvas[off+1], canvas[off+2], canvas[off+3] = r, g, b, sa
		return
	}
	if sa == 255 {
		canvas[off], canvas[off+1], canvas[off+2], canvas[off+3] = r, g, b, 255
		return
	}
	s32 := uint32(sa)
	inv := 255 - s32
	daScaled := (da*inv*257 + 32768) >> 16
	outA := s32 + daScaled
	if outA > 0 {
		canvas[off] = uint8((uint32(r)*s32 + uint32(canvas[off])*daScaled) / outA)
		canvas[off+1] = uint8((uint32(g)*s32 + uint32(canvas[off+1])*daScaled) / outA)
		canvas[off+2] = uint8((uint32(b)*s32 + uint32(canvas[off+2])*daScaled) / outA)
		canvas[off+3] = uint8(outA)
	}
}
