// SPDX-License-Identifier: GPL-3.0-or-later
package pgs

import (
	"bytes"
	"encoding/binary"
)

var transparentRow [3840 * 4]byte

// Rect represents a screen region in video pixel coordinates.
type Rect struct {
	X, Y, W, H int
}

func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }
func (r Rect) Area() int   { return r.W * r.H }
func (r Rect) Right() int  { return r.X + r.W }
func (r Rect) Bottom() int { return r.Y + r.H }

func (r Rect) Intersects(o Rect) bool {
	if r.Empty() || o.Empty() {
		return false
	}
	return r.X < o.Right() && o.X < r.Right() && r.Y < o.Bottom() && o.Y < r.Bottom()
}

func (r Rect) Inside(canvasW, canvasH int) bool {
	return r.X >= 0 && r.Y >= 0 && r.Right() <= canvasW && r.Bottom() <= canvasH
}

// CropRegion holds a cropped RGBA slice and its screen placement.
type CropRegion struct {
	Rect Rect
	RGBA []byte
}

// SplitIntoBDWindows crops transparent borders from a full-frame RGBA canvas using a single
// 64-bit row-major pass (zero column-major cache thrashing!) and evaluates BOTH horizontal
// (top/bottom) and vertical (left/right) transparent gaps to find the minimum-area pair of
// strictly non-overlapping Blu-ray Composition Windows (>= 8x8 per BD-ROM Part 3).
func SplitIntoBDWindows(rgba []byte, width, height int) []CropRegion {
	if width <= 0 || height <= 0 || len(rgba) < width*height*4 {
		return nil
	}

	// Stack-allocated 1D row/column bounds for up to 4K UHD (zero heap allocations!)
	var rowMinBuf, rowMaxBuf [2160]int16
	var colMinBuf, colMaxBuf [3840]int16
	var rowMin, rowMax, colMin, colMax []int16
	if height <= len(rowMinBuf) {
		rowMin = rowMinBuf[:height]
		rowMax = rowMaxBuf[:height]
	} else {
		rowMin = make([]int16, height)
		rowMax = make([]int16, height)
	}
	if width <= len(colMinBuf) {
		colMin = colMinBuf[:width]
		colMax = colMaxBuf[:width]
	} else {
		colMin = make([]int16, width)
		colMax = make([]int16, width)
	}
	for y := 0; y < height; y++ {
		rowMin[y] = 32767
		rowMax[y] = -1
	}
	for x := 0; x < width; x++ {
		colMin[x] = 32767
		colMax[x] = -1
	}

	// Single row-major pass: 64-bit alpha mask skips transparent runs 8 pixels/branch!
	const alphaMask64 = uint64(0xFF000000FF000000)
	minX, minY := width, height
	maxX, maxY := -1, -1
	rowBytes := width * 4

	for y := 0; y < height; y++ {
		row := rgba[y*rowBytes : (y+1)*rowBytes]
		if rowBytes <= len(transparentRow) && bytes.Equal(row, transparentRow[:rowBytes]) {
			continue
		}
		rMin, rMax := width, -1
		x := 0
		// Fast 8-pixel (32-byte) transparent skip loop
		for x+8 <= width {
			off := x * 4
			w0 := binary.LittleEndian.Uint64(row[off:])
			w1 := binary.LittleEndian.Uint64(row[off+8:])
			w2 := binary.LittleEndian.Uint64(row[off+16:])
			w3 := binary.LittleEndian.Uint64(row[off+24:])
			if ((w0 | w1 | w2 | w3) & alphaMask64) == 0 {
				x += 8
				continue
			}
			for k := 0; k < 8; k++ {
				if row[off+k*4+3] != 0 {
					px := x + k
					if px < rMin {
						rMin = px
					}
					if px > rMax {
						rMax = px
					}
					if int16(y) < colMin[px] {
						colMin[px] = int16(y)
					}
					if int16(y) > colMax[px] {
						colMax[px] = int16(y)
					}
				}
			}
			x += 8
		}
		for ; x < width; x++ {
			if row[x*4+3] != 0 {
				if x < rMin {
					rMin = x
				}
				if x > rMax {
					rMax = x
				}
				if int16(y) < colMin[x] {
					colMin[x] = int16(y)
				}
				if int16(y) > colMax[x] {
					colMax[x] = int16(y)
				}
			}
		}
		if rMax >= 0 {
			rowMin[y] = int16(rMin)
			rowMax[y] = int16(rMax)
			if rMin < minX {
				minX = rMin
			}
			if rMax > maxX {
				maxX = rMax
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}

	if maxX < minX || maxY < minY {
		return nil
	}
	bbox := Rect{X: minX, Y: minY, W: maxX - minX + 1, H: maxY - minY + 1}

	bestArea := bbox.Area()
	var bestPair [2]Rect
	hasPair := false

	// 1. Widest horizontal gap (O(H) over 1D rowMax!)
	hGapStart, hGapLen := findWidestGap1D(rowMax, bbox.Y, bbox.Bottom())
	if hGapLen >= 24 {
		topBox := tightBoxFromRows(rowMin, rowMax, bbox.Y, hGapStart)
		botBox := tightBoxFromRows(rowMin, rowMax, hGapStart+hGapLen, bbox.Bottom())
		topBox = ensureMinBDWindow(topBox, width, height)
		botBox = ensureMinBDWindow(botBox, width, height)
		if !topBox.Empty() && !botBox.Empty() && !topBox.Intersects(botBox) {
			area := topBox.Area() + botBox.Area()
			if area < int(float64(bbox.Area())*0.85) && area < bestArea {
				bestArea = area
				bestPair = [2]Rect{topBox, botBox}
				hasPair = true
			}
		}
	}

	// 2. Widest vertical gap (O(W) over 1D colMax — ZERO column-major memory reads!)
	vGapStart, vGapLen := findWidestGap1D(colMax, bbox.X, bbox.Right())
	if vGapLen >= 24 {
		leftBox := tightBoxFromCols(colMin, colMax, bbox.X, vGapStart)
		rightBox := tightBoxFromCols(colMin, colMax, vGapStart+vGapLen, bbox.Right())
		leftBox = ensureMinBDWindow(leftBox, width, height)
		rightBox = ensureMinBDWindow(rightBox, width, height)
		if !leftBox.Empty() && !rightBox.Empty() && !leftBox.Intersects(rightBox) {
			area := leftBox.Area() + rightBox.Area()
			if area < int(float64(bbox.Area())*0.85) && area < bestArea {
				bestArea = area
				bestPair = [2]Rect{leftBox, rightBox}
				hasPair = true
			}
		}
	}

	if hasPair {
		return []CropRegion{
			{Rect: bestPair[0], RGBA: extractRGBA(rgba, width, bestPair[0])},
			{Rect: bestPair[1], RGBA: extractRGBA(rgba, width, bestPair[1])},
		}
	}

	// Fallback: if single bbox is huge (> 1.6 MiB raw pixels), split into 2 halves
	if bbox.Area() > 1600000 {
		midY := bbox.Y + bbox.H/2
		topBox := ensureMinBDWindow(tightBoxFromRows(rowMin, rowMax, bbox.Y, midY), width, height)
		botBox := ensureMinBDWindow(tightBoxFromRows(rowMin, rowMax, midY, bbox.Bottom()), width, height)
		if !topBox.Empty() && !botBox.Empty() && !topBox.Intersects(botBox) {
			return []CropRegion{
				{Rect: topBox, RGBA: extractRGBA(rgba, width, topBox)},
				{Rect: botBox, RGBA: extractRGBA(rgba, width, botBox)},
			}
		}
	}

	bbox = ensureMinBDWindow(bbox, width, height)
	return []CropRegion{{Rect: bbox, RGBA: extractRGBA(rgba, width, bbox)}}
}

func findWidestGap1D(maxArr []int16, start, end int) (gapStart, gapLen int) {
	bestStart, bestLen := -1, 0
	curStart, curLen := -1, 0
	for i := start; i < end; i++ {
		if maxArr[i] < 0 {
			if curStart < 0 {
				curStart = i
			}
			curLen++
		} else {
			if curLen > bestLen {
				bestStart, bestLen = curStart, curLen
			}
			curStart, curLen = -1, 0
		}
	}
	if curLen > bestLen {
		bestStart, bestLen = curStart, curLen
	}
	return bestStart, bestLen
}

func tightBoxFromRows(rowMin, rowMax []int16, y0, y1 int) Rect {
	minX, minY := 32767, y1
	maxX, maxY := -1, -1
	for y := y0; y < y1; y++ {
		if rowMax[y] >= 0 {
			if int(rowMin[y]) < minX {
				minX = int(rowMin[y])
			}
			if int(rowMax[y]) > maxX {
				maxX = int(rowMax[y])
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	if maxX < minX || maxY < minY {
		return Rect{}
	}
	return Rect{X: minX, Y: minY, W: maxX - minX + 1, H: maxY - minY + 1}
}

func tightBoxFromCols(colMin, colMax []int16, x0, x1 int) Rect {
	minX, minY := x1, 32767
	maxX, maxY := -1, -1
	for x := x0; x < x1; x++ {
		if colMax[x] >= 0 {
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if int(colMin[x]) < minY {
				minY = int(colMin[x])
			}
			if int(colMax[x]) > maxY {
				maxY = int(colMax[x])
			}
		}
	}
	if maxX < minX || maxY < minY {
		return Rect{}
	}
	return Rect{X: minX, Y: minY, W: maxX - minX + 1, H: maxY - minY + 1}
}

// ensureMinBDWindow enforces the BD-ROM Part 3 / Scenarist minimum 8x8 object/window size.
func ensureMinBDWindow(r Rect, canvasW, canvasH int) Rect {
	if r.Empty() {
		return r
	}
	const minDim = 8
	if r.W < minDim && canvasW >= minDim {
		r.W = minDim
		if r.X+r.W > canvasW {
			r.X = canvasW - r.W
		}
	}
	if r.H < minDim && canvasH >= minDim {
		r.H = minDim
		if r.Y+r.H > canvasH {
			r.Y = canvasH - r.H
		}
	}
	return r
}

func extractRGBA(src []byte, strideW int, r Rect) []byte {
	dst := make([]byte, r.W*r.H*4)
	rowLen := r.W * 4
	for y := 0; y < r.H; y++ {
		srcOff := ((r.Y+y)*strideW + r.X) * 4
		dstOff := y * rowLen
		copy(dst[dstOff:dstOff+rowLen], src[srcOff:srcOff+rowLen])
	}
	return dst
}
