// SPDX-License-Identifier: GPL-3.0-or-later
package pgs

import (
	"image/color"
	"math"
	"sort"
	"sync"
)

// PaletteEntry is a single YCrCbA entry in a PGS Palette Definition Segment (PDS).
type PaletteEntry struct {
	ID    byte
	Y     byte
	Cr    byte
	Cb    byte
	Alpha byte
}

// QuantizedBitmap holds an 8-bit palettized subtitle bitmap plus its PGS palette.
type QuantizedBitmap struct {
	Width   int
	Height  int
	Pixels  []byte // len == Width * Height
	Palette []PaletteEntry
	RGBA    []color.NRGBA // Indexed RGBA for BDN PNG export / preview
}

// Quantizer allows swapping between the built-in Pure Go median-cut quantizer
// and optional purego libimagequant.dll for heavy glow/gradient typesetting.
type Quantizer interface {
	Quantize(rgba []byte, width, height int, opt EncodeOptions) (*QuantizedBitmap, error)
}

// FastGoQuantizer implements a high-speed, zero-dependency OkLab + O(N) counting-sort
// median-cut quantizer tailored for Blu-ray Scenarist PGS:
//   - Maps all alpha==0 pixels strictly to TransparentPaletteID (0xFF).
//   - Forbids palette index 0x00 when opt.ForbidIndexZero is true (prevents Scenarist RLE overflow).
//   - O(U) exact-palette fast path when unique colors <= maxColors (skips OkLab & dither).
//   - Precomputed sRGB->linear LUT + bit-hack float32 cbrt + L-sorted binary-search OkLab lookup.
//   - 2-row rolling int16 bounded Floyd-Steinberg dithering (~30 KB L1-resident vs 66 MB float64).
type FastGoQuantizer struct{}

type rgbaKey uint32

type colorCount struct {
	r, g, b, a uint8
	count      int32
}

type colorBox struct {
	items []colorCount
	rMin  uint8
	rMax  uint8
	gMin  uint8
	gMax  uint8
	bMin  uint8
	bMax  uint8
	aMin  uint8
	aMax  uint8
	span  int
	ch    int
	total int64
}

func (b *colorBox) recompute() {
	if len(b.items) == 0 {
		b.span = 0
		b.total = 0
		return
	}
	rMin, gMin, bMin, aMin := uint8(255), uint8(255), uint8(255), uint8(255)
	rMax, gMax, bMax, aMax := uint8(0), uint8(0), uint8(0), uint8(0)
	var tot int64
	for i := range b.items {
		c := &b.items[i]
		tot += int64(c.count)
		if c.r < rMin {
			rMin = c.r
		}
		if c.r > rMax {
			rMax = c.r
		}
		if c.g < gMin {
			gMin = c.g
		}
		if c.g > gMax {
			gMax = c.g
		}
		if c.b < bMin {
			bMin = c.b
		}
		if c.b > bMax {
			bMax = c.b
		}
		if c.a < aMin {
			aMin = c.a
		}
		if c.a > aMax {
			aMax = c.a
		}
	}
	b.rMin, b.rMax = rMin, rMax
	b.gMin, b.gMax = gMin, gMax
	b.bMin, b.bMax = bMin, bMax
	b.aMin, b.aMax = aMin, aMax
	b.total = tot

	// Weight alpha span slightly higher to preserve clean anti-aliased subtitle edges
	rSpan := int(rMax) - int(rMin)
	gSpan := int(gMax) - int(gMin)
	bSpan := int(bMax) - int(bMin)
	aSpan := (int(aMax) - int(aMin)) * 3 / 2

	b.ch, b.span = 0, rSpan
	if gSpan > b.span {
		b.ch, b.span = 1, gSpan
	}
	if bSpan > b.span {
		b.ch, b.span = 2, bSpan
	}
	if aSpan > b.span {
		b.ch, b.span = 3, aSpan
	}
}

func (b *colorBox) average() color.NRGBA {
	var sr, sg, sb, sa, total int64
	for i := range b.items {
		c := &b.items[i]
		w := int64(c.count)
		sr += int64(c.r) * w
		sg += int64(c.g) * w
		sb += int64(c.b) * w
		sa += int64(c.a) * w
		total += w
	}
	if total == 0 {
		return color.NRGBA{}
	}
	return color.NRGBA{
		R: uint8(sr / total),
		G: uint8(sg / total),
		B: uint8(sb / total),
		A: uint8(sa / total),
	}
}

// Precomputed exact sRGB -> linear float32 LUT (initialized once).
var srgbLinLUT [256]float32

func init() {
	for i := 0; i < 256; i++ {
		u := float64(i) / 255.0
		if u <= 0.04045 {
			srgbLinLUT[i] = float32(u / 12.92)
		} else {
			srgbLinLUT[i] = float32(math.Pow((u+0.055)/1.055, 2.4))
		}
	}
}

type oklabEntry struct {
	L, a, b, alphaW float32
	slot            byte
}

type lookupCacheSlot struct {
	key  uint32
	slot byte
}

var cachePool = sync.Pool{
	New: func() any {
		return new([4096]lookupCacheSlot)
	},
}

type hist5554 struct {
	counts [1 << 19]int32 // 5-bit R, 5-bit G, 5-bit B, 4-bit A (incrementally cleared via active)
	active []uint32
}

var hist5554Pool = sync.Pool{
	New: func() any {
		return &hist5554{
			active: make([]uint32, 0, 4096),
		}
	},
}

func (FastGoQuantizer) Quantize(rgba []byte, width, height int, opt EncodeOptions) (*QuantizedBitmap, error) {
	nPix := width * height
	pixels := make([]byte, nPix)
	for i := range pixels {
		pixels[i] = TransparentPaletteID
	}

	startSlot := 0
	if opt.ForbidIndexZero {
		startSlot = 1
	}
	maxColors := int(TransparentPaletteID) - startSlot // 254 when index 0x00 forbidden, 255 otherwise

	var palRGBA [256]color.NRGBA
	var palEntries []PaletteEntry
	if opt.FullPalette {
		palEntries = make([]PaletteEntry, 256)
		for i := 0; i < 256; i++ {
			palEntries[i] = PaletteEntry{ID: byte(i), Y: 16, Cr: 128, Cb: 128, Alpha: 0}
		}
	}

	// 1. L1-resident stack open-addressed table for exact <=maxColors fast path (ZERO Go map / ZERO heap!)
	var exactKeys [512]uint32
	var exactSlots [512]byte
	var exactColors [256]uint32
	exactCount := 0
	overflowed := false

	for i := 0; i < nPix; i++ {
		off := i * 4
		a := rgba[off+3]
		if a == 0 {
			continue
		}
		k := uint32(rgba[off]) | uint32(rgba[off+1])<<8 | uint32(rgba[off+2])<<16 | uint32(a)<<24
		h := ((k * 2654435761) >> 23) & 511
		for {
			ek := exactKeys[h]
			if ek == k {
				pixels[i] = exactSlots[h]
				break
			}
			if ek == 0 {
				if exactCount >= maxColors {
					overflowed = true
					break
				}
				slot := byte(startSlot + exactCount)
				exactKeys[h] = k
				exactSlots[h] = slot
				exactColors[exactCount] = k
				exactCount++
				pixels[i] = slot
				break
			}
			h = (h + 1) & 511
		}
		if overflowed {
			break
		}
	}

	// FAST PATH: 0 visible pixels or <= maxColors exact RGBA colors (100% lossless, zero heap map!)
	if !overflowed {
		if !opt.FullPalette {
			palEntries = make([]PaletteEntry, 0, exactCount+1)
		}
		for i := 0; i < exactCount; i++ {
			k := exactColors[i]
			r := uint8(k & 0xFF)
			g := uint8((k >> 8) & 0xFF)
			b := uint8((k >> 16) & 0xFF)
			a := uint8((k >> 24) & 0xFF)
			sIdx := byte(startSlot + i)
			palRGBA[sIdx] = color.NRGBA{R: r, G: g, B: b, A: a}
			y, cr, cb := RGBToYCbCr(r, g, b, opt.ColorMatrix, opt.HDRLumaScale)
			pe := PaletteEntry{ID: sIdx, Y: y, Cr: cr, Cb: cb, Alpha: a}
			if opt.FullPalette {
				palEntries[sIdx] = pe
			} else {
				palEntries = append(palEntries, pe)
			}
		}
		if !opt.FullPalette {
			palEntries = append(palEntries, PaletteEntry{ID: TransparentPaletteID, Y: 16, Cr: 128, Cb: 128, Alpha: 0})
		}
		return &QuantizedBitmap{
			Width:   width,
			Height:  height,
			Pixels:  pixels,
			Palette: palEntries,
			RGBA:    palRGBA[:],
		}, nil
	}

	// 2. Gradient/Glow path (> maxColors): pooled 19-bit (5-5-5-4) flat-array histogram (ZERO Go map!)
	hb := hist5554Pool.Get().(*hist5554)
	active := hb.active[:0]
	counts := &hb.counts
	defer func() {
		for _, k := range active {
			counts[k] = 0
		}
		hb.active = active[:0]
		hist5554Pool.Put(hb)
	}()

	for i := 0; i < nPix; i++ {
		off := i * 4
		a := rgba[off+3]
		if a == 0 {
			continue
		}
		k19 := uint32(rgba[off]>>3)<<14 | uint32(rgba[off+1]>>3)<<9 | uint32(rgba[off+2]>>3)<<4 | uint32(a>>4)
		if counts[k19] == 0 {
			active = append(active, k19)
		}
		counts[k19]++
	}

	if !opt.FullPalette {
		palEntries = make([]PaletteEntry, 0, min(len(active)+2, 256))
	}

	items := make([]colorCount, len(active))
	for i, k19 := range active {
		r5 := uint8((k19 >> 14) & 31)
		g5 := uint8((k19 >> 9) & 31)
		b5 := uint8((k19 >> 4) & 31)
		a4 := uint8(k19 & 15)
		items[i] = colorCount{
			r:     (r5 << 3) | (r5 >> 2),
			g:     (g5 << 3) | (g5 >> 2),
			b:     (b5 << 3) | (b5 >> 2),
			a:     (a4 << 4) | a4,
			count: counts[k19],
		}
	}
	scratch := make([]colorCount, len(items))

	boxes := make([]colorBox, 1, maxColors)
	boxes[0].items = items
	boxes[0].recompute()

	for len(boxes) < maxColors {
		bestIdx := -1
		bestSpan := 0
		for i := range boxes {
			if len(boxes[i].items) < 2 {
				continue
			}
			if boxes[i].span > bestSpan {
				bestSpan = boxes[i].span
				bestIdx = i
			}
		}
		if bestIdx < 0 || bestSpan == 0 {
			break
		}
		box := boxes[bestIdx]
		n := len(box.items)
		ch := box.ch

		// O(N + 256) stable counting sort on the chosen uint8 channel!
		var cHist [256]int
		for i := 0; i < n; i++ {
			cHist[channelVal(&box.items[i], ch)]++
		}
		sum := 0
		var offsets [256]int
		for v := 0; v < 256; v++ {
			offsets[v] = sum
			sum += cHist[v]
		}
		tmp := scratch[:n]
		for i := 0; i < n; i++ {
			v := channelVal(&box.items[i], ch)
			tmp[offsets[v]] = box.items[i]
			offsets[v]++
		}
		copy(box.items, tmp)

		// Weighted median split by pixel count
		half := box.total / 2
		var acc int64
		mid := n / 2
		for i := 0; i < n-1; i++ {
			acc += int64(box.items[i].count)
			if acc >= half {
				mid = i + 1
				break
			}
		}
		if mid <= 0 {
			mid = 1
		}
		if mid >= n {
			mid = n - 1
		}

		left := colorBox{items: box.items[:mid]}
		right := colorBox{items: box.items[mid:]}
		left.recompute()
		right.recompute()
		boxes[bestIdx] = left
		boxes = append(boxes, right)
	}

	// 3. Emit chosen palette entries + L-sorted OkLab search table
	usedCount := len(boxes)
	usedRGB := make([]color.NRGBA, usedCount)
	okTable := make([]oklabEntry, usedCount)

	for i, box := range boxes {
		slot := byte(startSlot + i)
		avg := box.average()
		usedRGB[i] = avg
		palRGBA[slot] = avg
		L, oa, ob := srgbToOklab32(avg.R, avg.G, avg.B)
		okTable[i] = oklabEntry{
			L:      L,
			a:      oa,
			b:      ob,
			alphaW: float32(avg.A) * (1.3416408 / 255.0),
			slot:   slot,
		}
		y, cr, cb := RGBToYCbCr(avg.R, avg.G, avg.B, opt.ColorMatrix, opt.HDRLumaScale)
		pe := PaletteEntry{ID: slot, Y: y, Cr: cr, Cb: cb, Alpha: avg.A}
		if opt.FullPalette {
			palEntries[slot] = pe
		} else {
			palEntries = append(palEntries, pe)
		}
	}
	if !opt.FullPalette {
		palEntries = append(palEntries, PaletteEntry{ID: TransparentPaletteID, Y: 16, Cr: 128, Cb: 128, Alpha: 0})
	}

	// Sort okTable by L ascending for O(log K) early-exit nearest-neighbor search!
	sort.Slice(okTable, func(i, j int) bool {
		return okTable[i].L < okTable[j].L
	})

	useOklab := opt.PerceptualOklab

	// 4. Map pixels:
	// - Non-dither path: precompute slot ONCE per active 5-5-5-4 bin into counts[k19], then O(1) remap!
	// - Dither path: 2-row rolling int32 fixed-point bounded Floyd-Steinberg dithering.
	if !opt.Dither || width <= 1 || height <= 1 {
		for _, k19 := range active {
			r5 := uint8((k19 >> 14) & 31)
			g5 := uint8((k19 >> 9) & 31)
			b5 := uint8((k19 >> 4) & 31)
			a4 := uint8(k19 & 15)
			r := (r5 << 3) | (r5 >> 2)
			g := (g5 << 3) | (g5 >> 2)
			b := (b5 << 3) | (b5 >> 2)
			a := (a4 << 4) | a4
			var best byte
			if useOklab {
				best = nearestOklabSorted(okTable, r, g, b, a)
			} else {
				best = nearestRGBFast(usedRGB, startSlot, r, g, b, a)
			}
			counts[k19] = int32(best)
		}
		for i := 0; i < nPix; i++ {
			off := i * 4
			a := rgba[off+3]
			if a == 0 {
				pixels[i] = TransparentPaletteID
				continue
			}
			k19 := uint32(rgba[off]>>3)<<14 | uint32(rgba[off+1]>>3)<<9 | uint32(rgba[off+2]>>3)<<4 | uint32(a>>4)
			pixels[i] = byte(counts[k19])
		}
	} else {
		cache := cachePool.Get().(*[4096]lookupCacheSlot)
		clear(cache[:])
		defer cachePool.Put(cache)

		nearestSlot := func(r, g, b, a uint8) byte {
			key := uint32(r) | uint32(g)<<8 | uint32(b)<<16 | uint32(a)<<24
			h := (key * 2654435761) >> 20
			if cache[h].key == key && key != 0 {
				return cache[h].slot
			}
			var bestSlot byte
			if useOklab {
				bestSlot = nearestOklabSorted(okTable, r, g, b, a)
			} else {
				bestSlot = nearestRGBFast(usedRGB, startSlot, r, g, b, a)
			}
			cache[h] = lookupCacheSlot{key: key, slot: bestSlot}
			return bestSlot
		}

		// Fixed-point x16 rolling 2-row error buffer (~30 KB for 1920px vs 66 MB float64!)
		stride := (width + 2) * 4
		curErr := make([]int32, stride)
		nxtErr := make([]int32, stride)

		for y := 0; y < height; y++ {
			clear(nxtErr)
			rowOff := y * width
			for x := 0; x < width; x++ {
				idx := rowOff + x
				off := idx * 4
				origA := rgba[off+3]
				if origA == 0 {
					pixels[idx] = TransparentPaletteID
					continue
				}
				eOff := (x + 1) * 4
				r := clampInt255(int(rgba[off]) + int(curErr[eOff]>>4))
				g := clampInt255(int(rgba[off+1]) + int(curErr[eOff+1]>>4))
				b := clampInt255(int(rgba[off+2]) + int(curErr[eOff+2]>>4))
				a := clampInt255(int(origA) + int(curErr[eOff+3]>>4))
				if a == 0 {
					a = 1
				}

				slot := nearestSlot(r, g, b, a)
				pixels[idx] = slot
				chosen := palRGBA[slot]

				// Bounded error diffusion (clamped to +-28 to prevent mosquito noise on clean outlines)
				er := clampErrInt32(int32(r) - int32(chosen.R))
				eg := clampErrInt32(int32(g) - int32(chosen.G))
				eb := clampErrInt32(int32(b) - int32(chosen.B))
				ea := clampErrInt32(int32(a)-int32(chosen.A)) / 2

				if x+1 < width && rgba[off+7] != 0 {
					n := eOff + 4
					curErr[n] += er * 7
					curErr[n+1] += eg * 7
					curErr[n+2] += eb * 7
					curErr[n+3] += ea * 7
				}
				if y+1 < height {
					below := (idx + width) * 4
					if x > 0 && rgba[below-1] != 0 {
						n := eOff - 4
						nxtErr[n] += er * 3
						nxtErr[n+1] += eg * 3
						nxtErr[n+2] += eb * 3
						nxtErr[n+3] += ea * 3
					}
					if rgba[below+3] != 0 {
						nxtErr[eOff] += er * 5
						nxtErr[eOff+1] += eg * 5
						nxtErr[eOff+2] += eb * 5
						nxtErr[eOff+3] += ea * 5
					}
					if x+1 < width && rgba[below+7] != 0 {
						n := eOff + 4
						nxtErr[n] += er
						nxtErr[n+1] += eg
						nxtErr[n+2] += eb
						nxtErr[n+3] += ea
					}
				}
			}
			curErr, nxtErr = nxtErr, curErr
		}
	}

	return &QuantizedBitmap{
		Width:   width,
		Height:  height,
		Pixels:  pixels,
		Palette: palEntries,
		RGBA:    palRGBA[:],
	}, nil
}

func channelVal(c *colorCount, ch int) uint8 {
	switch ch {
	case 0:
		return c.r
	case 1:
		return c.g
	case 2:
		return c.b
	default:
		return c.a
	}
}

func nearestRGBFast(usedRGB []color.NRGBA, startSlot int, r, g, b, a uint8) byte {
	bestSlot := byte(startSlot)
	bestDist := int32(1 << 30)
	ri, gi, bi, ai := int32(r), int32(g), int32(b), int32(a)
	for i := range usedRGB {
		c := usedRGB[i]
		dr := ri - int32(c.R)
		dg := gi - int32(c.G)
		db := bi - int32(c.B)
		da := ai - int32(c.A)
		d := dr*dr*2 + dg*dg*4 + db*db + da*da*5
		if d < bestDist {
			bestDist = d
			bestSlot = byte(startSlot + i)
			if d == 0 {
				break
			}
		}
	}
	return bestSlot
}

// nearestOklabSorted performs exact O(log K) nearest-neighbor search in L-sorted OkLab space
// by binary-searching the nearest lightness L and expanding outward with exact squared-L pruning.
func nearestOklabSorted(table []oklabEntry, r, g, b, a uint8) byte {
	n := len(table)
	if n == 0 {
		return TransparentPaletteID
	}
	pL, pa, pb := srgbToOklab32(r, g, b)
	pAW := float32(a) * (1.3416408 / 255.0)

	// Binary search first index where table[idx].L >= pL
	lo, hi := 0, n
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if table[mid].L < pL {
			lo = mid + 1
		} else {
			hi = mid
		}
	}

	bestDist := float32(1e30)
	bestSlot := table[0].slot
	left := lo - 1
	right := lo

	for left >= 0 || right < n {
		if right < n {
			e := &table[right]
			dL := pL - e.L
			dL2 := dL * dL
			if dL2 >= bestDist {
				right = n // all further right entries have even larger dL^2
			} else {
				da := pa - e.a
				db := pb - e.b
				dA := pAW - e.alphaW
				d := dL2 + da*da + db*db + dA*dA
				if d < bestDist {
					bestDist = d
					bestSlot = e.slot
				}
				right++
			}
		}
		if left >= 0 {
			e := &table[left]
			dL := pL - e.L
			dL2 := dL * dL
			if dL2 >= bestDist {
				left = -1 // all further left entries have even larger dL^2
			} else {
				da := pa - e.a
				db := pb - e.b
				dA := pAW - e.alphaW
				d := dL2 + da*da + db*db + dA*dA
				if d < bestDist {
					bestDist = d
					bestSlot = e.slot
				}
				left--
			}
		}
	}
	return bestSlot
}

// srgbToOklab32 converts 8-bit sRGB to Björn Ottosson's perceptual OkLab color space
// using precomputed sRGB->linear LUT and IEEE-754 bit-hack float32 cube root (<1e-6 error).
func srgbToOklab32(r8, g8, b8 uint8) (L, a, b float32) {
	lr := srgbLinLUT[r8]
	lg := srgbLinLUT[g8]
	lb := srgbLinLUT[b8]

	l := 0.41222147*lr + 0.53633254*lg + 0.05144599*lb
	m := 0.21190350*lr + 0.68069955*lg + 0.10739696*lb
	s := 0.08830246*lr + 0.28171884*lg + 0.62997870*lb

	l_ := cbrt32Fast(l)
	m_ := cbrt32Fast(m)
	s_ := cbrt32Fast(s)

	L = 0.21045426*l_ + 0.79361779*m_ - 0.00407205*s_
	a = 1.97799850*l_ - 2.42859221*m_ + 0.45059371*s_
	b = 0.02590404*l_ + 0.78277177*m_ - 0.80867577*s_
	return
}

func cbrt32Fast(x float32) float32 {
	if x <= 0 {
		return 0
	}
	// IEEE-754 bit-hack initial guess + 2 float32 Newton steps (<1e-6 relative error)
	y := math.Float32frombits(math.Float32bits(x)/3 + 0x2a517d47)
	y = (2*y + x/(y*y)) * (1.0 / 3.0)
	y = (2*y + x/(y*y)) * (1.0 / 3.0)
	return y
}

func clampInt255(v int) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}

func clampErrInt32(e int32) int32 {
	if e > 28 {
		return 28
	}
	if e < -28 {
		return -28
	}
	return e
}
