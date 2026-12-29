// SPDX-License-Identifier: GPL-3.0-or-later
package pgs

import (
	"encoding/binary"
	"fmt"
	"io"
	"sort"
)

// SUPInspection summarizes a reverse-parsed external Blu-ray .sup file and its Scenarist compliance.
type SUPInspection struct {
	CanvasWidth      int           `json:"canvas_width"`
	CanvasHeight     int           `json:"canvas_height"`
	FrameRateCode    byte          `json:"frame_rate_code"`
	TotalDisplaySets int           `json:"total_display_sets"`
	NonEmptyEpochs   int           `json:"non_empty_epochs"`
	PaletteOnlyCount int           `json:"palette_only_count"`
	MaxWindowsUsed   int           `json:"max_windows_used"`
	UsesIndexZero    bool          `json:"uses_index_zero"`
	Report           *VerifyReport `json:"report"`
}

// ReadSUP parses a standard Blu-ray HDMV PGS (.sup) binary stream into DisplaySets.
func ReadSUP(r io.Reader) ([]DisplaySet, int, int, byte, error) {
	var sets []DisplaySet
	var cur DisplaySet
	inDS := false
	pending := map[uint16]int{}
	visible := false
	canvasW, canvasH := 1920, 1080
	fpsCode := byte(0x10)
	hdr := make([]byte, 13)

	for {
		_, err := io.ReadFull(r, hdr)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, 0, 0, fmt.Errorf("read PGS header: %w", err)
		}
		if hdr[0] != 'P' || hdr[1] != 'G' {
			return nil, 0, 0, 0, fmt.Errorf("invalid PGS magic 0x%02X%02X (expected 'PG')", hdr[0], hdr[1])
		}
		pts := uint64(binary.BigEndian.Uint32(hdr[2:6]))
		dts := uint64(binary.BigEndian.Uint32(hdr[6:10]))
		segType := hdr[10]
		segLen := int(binary.BigEndian.Uint16(hdr[11:13]))
		body := make([]byte, segLen)
		if segLen > 0 {
			if _, err := io.ReadFull(r, body); err != nil {
				return nil, 0, 0, 0, fmt.Errorf("read PGS segment 0x%02X body: %w", segType, err)
			}
		}

		seg := Segment{PTS: pts, DTS: dts, Type: segType, Body: body}
		if !inDS && segType != SegPCS {
			return nil, 0, 0, 0, fmt.Errorf("显示集缺少 PCS")
		}
		if inDS && segType == SegPCS {
			return nil, 0, 0, 0, fmt.Errorf("显示集缺少 END")
		}
		if !inDS {
			cur = DisplaySet{PTS: pts, DTS: dts}
			inDS = true
		}
		cur.Segments = append(cur.Segments, seg)
		cur.CodedBytes += 13 + segLen

		switch segType {
		case SegPCS:
			if len(body) < 11 {
				return nil, 0, 0, 0, fmt.Errorf("PCS 数据不完整")
			}
			if len(body) >= 11 {
				canvasW = int(binary.BigEndian.Uint16(body[0:2]))
				canvasH = int(binary.BigEndian.Uint16(body[2:4]))
				fpsCode = body[4]
				cur.CompState = body[7]
				cur.IsPalAnim = (body[8] == 0x80)
				cur.PTS = pts
				cur.DTS = dts
			}
		case SegWDS:
			if len(body) >= 1 {
				nWin := int(body[0])
				pos := 1
				for i := 0; i < nWin && pos+9 <= len(body); i++ {
					x := int(binary.BigEndian.Uint16(body[pos+1 : pos+3]))
					y := int(binary.BigEndian.Uint16(body[pos+3 : pos+5]))
					w := int(binary.BigEndian.Uint16(body[pos+5 : pos+7]))
					h := int(binary.BigEndian.Uint16(body[pos+7 : pos+9]))
					cur.Windows = append(cur.Windows, Rect{X: x, Y: y, W: w, H: h})
					pos += 9
				}
			}
		case SegODS:
			if len(body) < 4 {
				return nil, 0, 0, 0, fmt.Errorf("ODS 数据不完整")
			}
			id := binary.BigEndian.Uint16(body)
			remain, ok := pending[id]
			if body[3]&128 != 0 {
				if ok || len(body) < 11 {
					return nil, 0, 0, 0, fmt.Errorf("ODS 起始片段异常")
				}
				remain = int(body[4])<<16 | int(body[5])<<8 | int(body[6])
				remain -= len(body) - 7
			} else if !ok {
				return nil, 0, 0, 0, fmt.Errorf("ODS 缺少首片")
			} else {
				remain -= len(body) - 4
			}
			if body[3]&64 != 0 {
				if remain != 0 {
					return nil, 0, 0, 0, fmt.Errorf("ODS 长度不匹配")
				}
				delete(pending, id)
				visible = true
			} else {
				pending[id] = remain
			}
			if len(body) >= 11 && (body[3]&0x80 != 0) {
				w := int(binary.BigEndian.Uint16(body[7:9]))
				h := int(binary.BigEndian.Uint16(body[9:11]))
				cur.ObjectBytes += w * h
			}
		case SegEND:
			if len(pending) > 0 {
				return nil, 0, 0, 0, fmt.Errorf("ODS 缺少末片")
			}
			sets = append(sets, cur)
			cur = DisplaySet{}
			inDS = false
		}
	}
	if inDS || !visible {
		return nil, 0, 0, 0, fmt.Errorf("SUP 为空或末尾缺少 END")
	}
	return sets, canvasW, canvasH, fpsCode, nil
}

// DisplaySetAt 返回当前时刻的显示集。清屏或首句之前返回 -1。
func DisplaySetAt(sets []DisplaySet, ms int64) int {
	if ms < 0 {
		return -1
	}
	i := sort.Search(len(sets), func(i int) bool { return sets[i].PTS > uint64(ms)*90 }) - 1
	if i < 0 || len(sets[i].Windows) == 0 {
		return -1
	}
	return i
}

// DecodePreview 还原编码器生成的调色板动画。增量帧复用最近的对象数据。
func DecodePreview(sets []DisplaySet, i int, opt EncodeOptions) ([]byte, error) {
	if i < 0 || i >= len(sets) {
		return nil, fmt.Errorf("无效的显示集索引")
	}
	ds := sets[i]
	if ds.IsPalAnim {
		j := i - 1
		for j >= 0 && sets[j].IsPalAnim {
			j--
		}
		if j < 0 || len(sets[j].Windows) == 0 {
			return nil, fmt.Errorf("调色板更新缺少基础画面")
		}
		ds.Segments = append([]Segment(nil), ds.Segments...)
		for _, seg := range sets[j].Segments {
			if seg.Type == SegODS {
				ds.Segments = append(ds.Segments, seg)
			}
		}
	}
	pixels, _, err := DecodeDisplaySetRGBA(ds, opt.CanvasWidth, opt.CanvasHeight, opt.ColorMatrix)
	return pixels, err
}

// DecodeDisplaySetRGBA decodes an EpochStart DisplaySet's PDS + ODS segments back into
// a full-canvas RGBA image (for SUP reverse preview or feeding into a VLM/OCR pipeline).
func DecodeDisplaySetRGBA(ds DisplaySet, canvasW, canvasH int, matrix ColorMatrix) ([]byte, bool, error) {
	if canvasW <= 0 || canvasH <= 0 {
		canvasW, canvasH = 1920, 1080
	}
	// 1. Parse Palette (PDS)
	var pal [256][4]uint8
	for _, seg := range ds.Segments {
		if seg.Type != SegPDS || len(seg.Body) < 2 {
			continue
		}
		for pos := 2; pos+5 <= len(seg.Body); pos += 5 {
			id := seg.Body[pos]
			y, cr, cb, a := seg.Body[pos+1], seg.Body[pos+2], seg.Body[pos+3], seg.Body[pos+4]
			r, g, b := yCbCrToRGB(y, cr, cb, matrix)
			pal[id] = [4]uint8{r, g, b, a}
		}
	}

	// 2. Parse object placement coordinates from PCS
	type objPlacement struct {
		objID uint16
		x, y  int
	}
	var placements []objPlacement
	for _, seg := range ds.Segments {
		if seg.Type != SegPCS || len(seg.Body) < 11 {
			continue
		}
		nObj := int(seg.Body[10])
		pos := 11
		for i := 0; i < nObj && pos+8 <= len(seg.Body); i++ {
			id := binary.BigEndian.Uint16(seg.Body[pos : pos+2])
			cropFlag := seg.Body[pos+3]
			x := int(binary.BigEndian.Uint16(seg.Body[pos+4 : pos+6]))
			y := int(binary.BigEndian.Uint16(seg.Body[pos+6 : pos+8]))
			placements = append(placements, objPlacement{objID: id, x: x, y: y})
			pos += 8
			if cropFlag&0x80 != 0 {
				pos += 8
			}
		}
	}

	// 3. Reassemble fragmented ODS streams per ObjectID
	type objData struct {
		w, h int
		rle  []byte
	}
	objs := map[uint16]*objData{}
	for _, seg := range ds.Segments {
		if seg.Type != SegODS || len(seg.Body) < 4 {
			continue
		}
		id := binary.BigEndian.Uint16(seg.Body[0:2])
		seqFlag := seg.Body[3]
		od := objs[id]
		if od == nil {
			od = &objData{}
			objs[id] = od
		}
		if seqFlag&0x80 != 0 && len(seg.Body) >= 11 {
			od.w = int(binary.BigEndian.Uint16(seg.Body[7:9]))
			od.h = int(binary.BigEndian.Uint16(seg.Body[9:11]))
			od.rle = append(od.rle, seg.Body[11:]...)
		} else {
			od.rle = append(od.rle, seg.Body[4:]...)
		}
	}

	canvas := make([]byte, canvasW*canvasH*4)
	usesZero := false
	for _, pl := range placements {
		od := objs[pl.objID]
		if od == nil || od.w <= 0 || od.h <= 0 {
			continue
		}
		pix, err := DecodeRLE(od.rle, od.w, od.h)
		if err != nil {
			return nil, false, err
		}
		for y := 0; y < od.h; y++ {
			dy := pl.y + y
			if dy < 0 || dy >= canvasH {
				continue
			}
			for x := 0; x < od.w; x++ {
				dx := pl.x + x
				if dx < 0 || dx >= canvasW {
					continue
				}
				id := pix[y*od.w+x]
				if id == 0x00 {
					usesZero = true
				}
				c := pal[id]
				off := (dy*canvasW + dx) * 4
				canvas[off], canvas[off+1], canvas[off+2], canvas[off+3] = c[0], c[1], c[2], c[3]
			}
		}
	}
	return canvas, usesZero, nil
}

func odsUsesIndexZero(ds DisplaySet) bool {
	// Fast zero-alloc scan over single-packet ODS segments (99% of objects)
	var fragMap map[uint16][]byte
	for _, seg := range ds.Segments {
		if seg.Type != SegODS || len(seg.Body) < 4 {
			continue
		}
		seqFlag := seg.Body[3]
		if seqFlag == 0xC0 && len(seg.Body) >= 11 {
			if RLEUsesIndexZero(seg.Body[11:]) {
				return true
			}
			continue
		}
		if fragMap == nil {
			fragMap = make(map[uint16][]byte, 2)
		}
		id := binary.BigEndian.Uint16(seg.Body[0:2])
		if seqFlag&0x80 != 0 && len(seg.Body) >= 11 {
			fragMap[id] = append(fragMap[id], seg.Body[11:]...)
		} else {
			fragMap[id] = append(fragMap[id], seg.Body[4:]...)
		}
	}
	for _, rle := range fragMap {
		if RLEUsesIndexZero(rle) {
			return true
		}
	}
	return false
}

// InspectSUP reverse-parses an external .sup file and runs our full Virtual Scenarist Compliance Verifier
// using zero-alloc RLE scanning (~500x faster than full-canvas decoding).
func InspectSUP(r io.Reader, opt EncodeOptions) (*SUPInspection, error) {
	sets, w, h, fpsCode, err := ReadSUP(r)
	if err != nil {
		return nil, err
	}
	opt.CanvasWidth = w
	opt.CanvasHeight = h
	rep := VerifyDisplaySets(sets, opt)
	insp := &SUPInspection{
		CanvasWidth:      w,
		CanvasHeight:     h,
		FrameRateCode:    fpsCode,
		TotalDisplaySets: len(sets),
		Report:           rep,
	}
	for _, ds := range sets {
		if len(ds.Windows) > insp.MaxWindowsUsed {
			insp.MaxWindowsUsed = len(ds.Windows)
		}
		if ds.IsPalAnim {
			insp.PaletteOnlyCount++
		}
		if ds.ObjectBytes > 0 {
			insp.NonEmptyEpochs++
			if !insp.UsesIndexZero && odsUsesIndexZero(ds) {
				insp.UsesIndexZero = true
			}
		}
	}
	return insp, nil
}

func yCbCrToRGB(y8, cr8, cb8 uint8, matrix ColorMatrix) (r, g, b uint8) {
	y := (float64(y8) - 16.0) * (255.0 / 219.0)
	cb := (float64(cb8) - 128.0) * (255.0 / 224.0)
	cr := (float64(cr8) - 128.0) * (255.0 / 224.0)
	var rf, gf, bf float64
	switch matrix {
	case MatrixBT601:
		rf = y + 1.402*cr
		gf = y - 0.344136*cb - 0.714136*cr
		bf = y + 1.772*cb
	case MatrixBT2020:
		rf = y + 1.4746*cr
		gf = y - 0.16455*cb - 0.57135*cr
		bf = y + 1.8814*cb
	default: // BT.709
		rf = y + 1.5748*cr
		gf = y - 0.187324*cb - 0.468124*cr
		bf = y + 1.8556*cb
	}
	clamp := func(v float64) uint8 {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(v + 0.5)
	}
	return clamp(rf), clamp(gf), clamp(bf)
}
