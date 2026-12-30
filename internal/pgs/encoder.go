// SPDX-License-Identifier: GPL-3.0-or-later
package pgs

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/subforge/subforge/internal/ass"
)

// Segment is a single serialized HDMV PGS segment (PCS, WDS, PDS, ODS, or END).
type Segment struct {
	PTS  uint64
	DTS  uint64
	Type byte
	Body []byte
}

// DisplaySet is a complete PGS display update terminated by an END segment.
type DisplaySet struct {
	FrameIndex  int64
	PTS         uint64
	DTS         uint64
	CompState   byte
	Windows     []Rect
	ObjectBytes int // Total uncompressed decoded pixels in this epoch
	CodedBytes  int // Total serialized bytes across all segments
	IsPalAnim   bool
	EventIDs    []uint64
	Segments    []Segment
}

// RenderedFrame represents one sampled frame from libass (or a synthetic renderer).
type RenderedFrame struct {
	StartFrame int64
	EndFrame   int64
	RGBA       []byte // Full canvas Width*Height*4 RGBA
	EventIDs   []uint64
	FadeOnly   bool
	alphaSum   uint64
}

// FrameRenderer renders an ASS document at a given millisecond timestamp into a full-canvas RGBA image.
type FrameRenderer interface {
	RenderCanvasRGBA(doc *ass.Document, ms int64, width, height int) ([]byte, error)
}

// 首个不早于目标毫秒的帧，起止均使用半开区间。
func firstFrame(f FrameRate, ms int64) int64 {
	if ms <= 0 {
		return 0
	}
	den := 1000 * f.Den
	return (ms*f.Num + den - 1) / den
}

func frameTime(f FrameRate, idx int64) int64 { return idx * 1000 * f.Den / f.Num }

// SampleTimeline computes the minimal set of video-frame-aligned timestamps needed to render doc.
// Static lines sample only at start/end; \fad(in,out) lines sample ONLY during active fade ramps + 1 plateau frame;
// continuous animations (\move/\t/\k) sample per video frame.
func SampleTimeline(doc *ass.Document, opt EncodeOptions) []int64 {
	fps := opt.FrameRate
	frameSet := make(map[int64]struct{})
	for _, ev := range doc.Events {
		if ev.IsComment || ev.EndMS <= ev.StartMS {
			continue
		}
		sf := firstFrame(fps, ev.StartMS)
		ef := firstFrame(fps, ev.EndMS)
		if ef <= sf {
			continue
		}
		if ass.HasFadeOnlyAnimation(ev.RawText) {
			if fadeInMS, fadeOutMS, ok := parseSimpleFadMS(ev.RawText); ok {
				inEndF := firstFrame(fps, ev.StartMS+fadeInMS)
				if inEndF > ef {
					inEndF = ef
				}
				outStartF := firstFrame(fps, ev.EndMS-fadeOutMS)
				if outStartF < sf {
					outStartF = sf
				}
				for f := sf; f <= inEndF; f++ {
					frameSet[f] = struct{}{}
				}
				// Ensure 1 full-opacity plateau keyframe right after fade-in
				if inEndF+1 < outStartF {
					frameSet[inEndF+1] = struct{}{}
				}
				for f := outStartF; f <= ef; f++ {
					frameSet[f] = struct{}{}
				}
				continue
			}
		}
		if ass.HasAnimationTags(ev.RawText) {
			for f := sf; f <= ef; f++ {
				frameSet[f] = struct{}{}
			}
		} else {
			frameSet[sf] = struct{}{}
			frameSet[ef] = struct{}{}
		}
	}

	frames := make([]int64, 0, len(frameSet))
	for f := range frameSet {
		frames = append(frames, f)
	}
	sort.Slice(frames, func(i, j int) bool { return frames[i] < frames[j] })
	return frames
}

func parseSimpleFadMS(raw string) (inMS, outMS int64, ok bool) {
	idx := strings.Index(raw, `\fad(`)
	if idx < 0 {
		return 0, 0, false
	}
	rest := raw[idx+5:]
	end := strings.IndexByte(rest, ')')
	if end <= 0 {
		return 0, 0, false
	}
	parts := strings.Split(rest[:end], ",")
	if len(parts) != 2 {
		return 0, 0, false
	}
	v1, err1 := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	v2, err2 := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if err1 != nil || err2 != nil || v1 < 0 || v2 < 0 {
		return 0, 0, false
	}
	return v1, v2, true
}

// cachedEpochPayload stores quantized crops + palette + RLE objects for a RenderedFrame so
// AutoFix passes never re-run SplitIntoBDWindows, Quantize, or EncodeRLE on surviving frames!
type cachedEpochPayload struct {
	alphaSum    uint64
	empty       bool
	crops       []CropRegion
	rects       []Rect
	totalPixels int
	palette     []PaletteEntry
	rles        [][]byte
}

// EncodeDocument renders, quantizes, optimizes, verifies (Virtual Scenarist), and builds PGS DisplaySets.
func EncodeDocument(doc *ass.Document, renderer FrameRenderer, quant Quantizer, opt EncodeOptions) ([]DisplaySet, *VerifyReport, error) {
	if err := ValidateFormat(opt); err != nil {
		return nil, nil, err
	}
	if quant == nil {
		quant = FastGoQuantizer{}
	}

	sampleFrames := SampleTimeline(doc, opt)
	if len(sampleFrames) == 0 {
		return nil, nil, fmt.Errorf("没有可编码的字幕")
	}

	render := renderer.RenderCanvasRGBA
	if reusable, ok := renderer.(interface {
		RenderCanvasInto(*ass.Document, int64, int, int, []byte) ([]byte, error)
	}); ok {
		scratch := make([]byte, opt.CanvasWidth*opt.CanvasHeight*4)
		render = func(doc *ass.Document, ms int64, w, h int) ([]byte, error) {
			return reusable.RenderCanvasInto(doc, ms, w, h, scratch)
		}
	}
	var rendered []RenderedFrame
	epochCache := make(map[int64]*cachedEpochPayload)
	visible := map[uint64]bool{}
	if opt.AutoFix {
		opt.ForbidIndexZero = true
	}
	for i := 0; i < len(sampleFrames); i++ {
		f := sampleFrames[i]
		ms := frameTime(opt.FrameRate, f)
		activeIDs, fadeOnly := activeEventsAt(doc, ms)
		if len(activeIDs) == 0 {
			continue
		}
		endF := f + 1
		if i+1 < len(sampleFrames) {
			endF = sampleFrames[i+1]
		}
		rgba, err := render(doc, ms, opt.CanvasWidth, opt.CanvasHeight)
		if err != nil {
			return nil, nil, fmt.Errorf("render frame %d (%dms): %w", f, ms, err)
		}
		rf := RenderedFrame{StartFrame: f, EndFrame: endF, RGBA: rgba, EventIDs: activeIDs, FadeOnly: fadeOnly}
		if len(rgba) != opt.CanvasWidth*opt.CanvasHeight*4 {
			return nil, nil, fmt.Errorf("第 %d 帧尺寸不匹配", f)
		}
		// 逐帧压缩，仅保留调色板、透明度总和及 RLE。
		payload, err := encodeFramePayload(rf, quant, opt)
		if err != nil {
			return nil, nil, err
		}
		if payload.empty {
			continue
		}
		rf.alphaSum = payload.alphaSum
		for _, id := range activeIDs {
			visible[id] = true
		}
		rf.RGBA = nil
		epochCache[f] = payload
		rendered = append(rendered, rf)
	}
	for _, ev := range doc.Events {
		if !ev.IsComment && ev.EndMS > ev.StartMS && strings.TrimSpace(ev.RawText) != "" && !visible[ev.ID] {
			return nil, nil, fmt.Errorf("第 %d 行没有可见帧，请检查时间和样式", ev.ID)
		}
	}
	if len(rendered) == 0 {
		return nil, nil, fmt.Errorf("字幕没有可见画面")
	}
	sets, err := buildDisplaySetsCached(rendered, quant, opt, epochCache)
	if err != nil {
		return nil, nil, err
	}
	report := VerifyDisplaySets(sets, opt)

	// One-click Smart Auto-Fix progressive degradation (reuses epochCache for <1ms re-assembly!)
	if opt.AutoFix && !report.Passed {
		curFrames := rendered
		optFixed := opt
		optFixed.PaletteAnim = true
		optFixed.ForbidIndexZero = true
		for pass := 0; pass < 4 && !report.Passed; pass++ {
			degraded := autoDegradeRendered(curFrames, report, optFixed)
			if len(degraded) == len(curFrames) && pass > 0 {
				break
			}
			curFrames = degraded
			sets2, err2 := buildDisplaySetsCached(curFrames, quant, optFixed, epochCache)
			if err2 != nil {
				break
			}
			sets = sets2
			report = VerifyDisplaySets(sets2, optFixed)
		}
	}

	if checker, ok := renderer.(interface {
		GlyphWarnings(*ass.Document) map[uint64]string
	}); ok {
		warnings := checker.GlyphWarnings(doc)
		for _, ev := range doc.Events {
			if msg := warnings[ev.ID]; msg != "" {
				report.Issues = append(report.Issues, ComplianceIssue{
					Severity: DiagWarning, Code: "FONT_GLYPH", EventIDs: []uint64{ev.ID},
					Message: msg, Suggestion: "请嵌入覆盖该字符的字体，并复核字幕画面。",
				})
			}
		}
	}
	return sets, report, nil
}

func activeEventsAt(doc *ass.Document, ms int64) ([]uint64, bool) {
	var ids []uint64
	fadeOnly := true
	for _, ev := range doc.Events {
		if ev.IsComment {
			continue
		}
		if ms >= ev.StartMS && ms < ev.EndMS {
			ids = append(ids, ev.ID)
			if !ass.HasFadeOnlyAnimation(ev.RawText) {
				fadeOnly = false
			}
		}
	}
	if len(ids) == 0 {
		fadeOnly = false
	}
	return ids, fadeOnly
}

// autoDegradeRendered locally decimates high-frequency animation bursts that overflow Coded Data Buffer or Bitrate.
func autoDegradeRendered(frames []RenderedFrame, report *VerifyReport, opt EncodeOptions) []RenderedFrame {
	overloaded := make(map[int64]bool)
	for _, iss := range report.Issues {
		if iss.Code == "PG_CODED_BUF_UNDERFLOW" || iss.Code == "PG_BITRATE_OVERFLOW" || iss.Code == "PG_DTS_PTS_COLLISION" {
			overloaded[iss.FrameIndex] = true
			overloaded[iss.FrameIndex-1] = true
			overloaded[iss.FrameIndex+1] = true
		}
	}
	if len(overloaded) == 0 {
		return frames
	}
	out := make([]RenderedFrame, 0, len(frames))
	skipped := false
	for i, rf := range frames {
		if !skipped && i > 0 && i+1 < len(frames) && overloaded[rf.StartFrame] &&
			frames[i-1].EndFrame == rf.StartFrame && rf.EndFrame == frames[i+1].StartFrame &&
			sameEventIDs(frames[i-1].EventIDs, rf.EventIDs) && sameEventIDs(rf.EventIDs, frames[i+1].EventIDs) {
			out[len(out)-1].EndFrame = rf.EndFrame
			skipped = true
			continue
		}
		skipped = false
		out = append(out, rf)
	}
	return out
}

func buildDisplaySets(frames []RenderedFrame, quant Quantizer, opt EncodeOptions) ([]DisplaySet, error) {
	return buildDisplaySetsCached(frames, quant, opt, nil)
}

func encodeFramePayload(rf RenderedFrame, quant Quantizer, opt EncodeOptions) (*cachedEpochPayload, error) {
	crops := SplitIntoBDWindows(rf.RGBA, opt.CanvasWidth, opt.CanvasHeight)
	if len(crops) == 0 {
		return &cachedEpochPayload{empty: true}, nil
	}
	var totalPixels int
	rects := make([]Rect, len(crops))
	for i, c := range crops {
		totalPixels += c.Rect.Area()
		rects[i] = c.Rect
	}

	var qAll *QuantizedBitmap
	var err error
	if len(crops) == 1 {
		qAll, err = quant.Quantize(crops[0].RGBA, crops[0].Rect.W, crops[0].Rect.H, opt)
	} else {
		combinedRGBA := make([]byte, 0, totalPixels*4)
		for _, c := range crops {
			combinedRGBA = append(combinedRGBA, c.RGBA...)
		}
		qAll, err = quant.Quantize(combinedRGBA, totalPixels, 1, opt)
	}
	if err != nil {
		return nil, err
	}

	rles := make([][]byte, len(crops))
	offset := 0
	strict := opt.Profile != ProfileStreaming4KSUP
	for objID, c := range crops {
		area := c.Rect.Area()
		pix := qAll.Pixels[offset : offset+area]
		offset += area
		rle, err := EncodeRLE(pix, c.Rect.W, c.Rect.H, strict)
		if err != nil {
			return nil, err
		}
		rles[objID] = rle
	}

	// Keep lightweight CropRegion descriptors without retaining raw RGBA once encoded
	var alphaSum uint64
	lightCrops := make([]CropRegion, len(crops))
	for i, c := range crops {
		if rf.FadeOnly {
			alphaSum += totalAlphaSum(c.RGBA)
		}
		lightCrops[i] = CropRegion{Rect: c.Rect}
	}
	return &cachedEpochPayload{
		alphaSum:    alphaSum,
		crops:       lightCrops,
		rects:       rects,
		totalPixels: totalPixels,
		palette:     qAll.Palette,
		rles:        rles,
	}, nil
}

func assembleEpochStartDS(frameIdx int64, pts uint64, compNum uint16, p *cachedEpochPayload, eventIDs []uint64, opt EncodeOptions) DisplaySet {
	decodeTicks := uint64(math.Ceil(float64(p.totalPixels) * float64(ClockRate90kHz) / float64(DecodeRatePixelsPerSec)))
	drawTicks := uint64(math.Ceil(float64(p.totalPixels) * float64(ClockRate90kHz) / float64(DrawRatePixelsPerSec)))
	totalPrep := decodeTicks + drawTicks
	var dts uint64
	if pts > totalPrep {
		dts = pts - totalPrep
	}

	var odsSegments []Segment
	for objID, c := range p.crops {
		odsSegments = append(odsSegments, fragmentODS(uint16(objID), c.Rect.W, c.Rect.H, p.rles[objID], pts, dts)...)
	}

	pcsBody := encodePCS(opt.CanvasWidth, opt.CanvasHeight, opt.FrameRate.PCSCode, compNum, CompEpochStart, false, 0, p.crops)
	wdsBody := encodeWDS(p.rects)
	pdsBody := encodePDS(0, 0, p.palette)

	segs := make([]Segment, 0, 4+len(odsSegments))
	segs = append(segs,
		Segment{PTS: pts, DTS: dts, Type: SegPCS, Body: pcsBody},
		Segment{PTS: pts, DTS: dts, Type: SegWDS, Body: wdsBody},
		Segment{PTS: pts, DTS: dts, Type: SegPDS, Body: pdsBody},
	)
	segs = append(segs, odsSegments...)
	segs = append(segs, Segment{PTS: pts, DTS: dts, Type: SegEND})

	coded := 0
	for _, s := range segs {
		coded += 13 + len(s.Body)
	}
	return DisplaySet{
		FrameIndex:  frameIdx,
		PTS:         pts,
		DTS:         dts,
		CompState:   CompEpochStart,
		Windows:     p.rects,
		ObjectBytes: p.totalPixels,
		CodedBytes:  coded,
		EventIDs:    eventIDs,
		Segments:    segs,
	}
}

func buildDisplaySetsCached(frames []RenderedFrame, quant Quantizer, opt EncodeOptions, cache map[int64]*cachedEpochPayload) ([]DisplaySet, error) {
	// Pre-plan independent non-fade frames and batch-encode them in parallel across all CPU cores!
	type workItem struct {
		idx int
		rf  RenderedFrame
	}
	var toEncode []workItem
	isBurstMember := make([]bool, len(frames))
	for i := 0; i < len(frames); {
		if opt.PaletteAnim && frames[i].FadeOnly {
			burstEnd := i
			for burstEnd+1 < len(frames) &&
				frames[burstEnd+1].FadeOnly &&
				sameEventIDs(frames[burstEnd+1].EventIDs, frames[i].EventIDs) &&
				frames[burstEnd+1].StartFrame <= frames[burstEnd].EndFrame {
				burstEnd++
			}
			if burstEnd > i {
				for k := i; k <= burstEnd; k++ {
					isBurstMember[k] = true
				}
				i = burstEnd + 1
				continue
			}
		}
		if cache == nil || cache[frames[i].StartFrame] == nil {
			toEncode = append(toEncode, workItem{idx: i, rf: frames[i]})
		}
		i++
	}

	if len(toEncode) > 0 {
		results := make([]*cachedEpochPayload, len(toEncode))
		errs := make([]error, len(toEncode))
		workers := runtime.GOMAXPROCS(0)
		if workers > len(toEncode) {
			workers = len(toEncode)
		}
		if workers <= 1 {
			for k, item := range toEncode {
				results[k], errs[k] = encodeFramePayload(item.rf, quant, opt)
			}
		} else {
			jobs := make(chan int, len(toEncode))
			for k := range toEncode {
				jobs <- k
			}
			close(jobs)
			var wg sync.WaitGroup
			wg.Add(workers)
			for w := 0; w < workers; w++ {
				go func() {
					defer wg.Done()
					for k := range jobs {
						results[k], errs[k] = encodeFramePayload(toEncode[k].rf, quant, opt)
					}
				}()
			}
			wg.Wait()
		}
		if cache == nil {
			cache = make(map[int64]*cachedEpochPayload, len(toEncode))
		}
		for k, item := range toEncode {
			if errs[k] != nil {
				return nil, errs[k]
			}
			cache[item.rf.StartFrame] = results[k]
		}
	}

	var sets []DisplaySet
	compNum := uint16(0)

	i := 0
	for i < len(frames) {
		rf := frames[i]

		// Contiguous FadeOnly burst -> HDMV PGS Palette Update Animation (saves >90% bitrate!)
		if opt.PaletteAnim && rf.FadeOnly {
			burstEnd := i
			for burstEnd+1 < len(frames) &&
				frames[burstEnd+1].FadeOnly &&
				sameEventIDs(frames[burstEnd+1].EventIDs, rf.EventIDs) &&
				frames[burstEnd+1].StartFrame <= frames[burstEnd].EndFrame {
				burstEnd++
			}
			if burstEnd > i {
				peakIdx := i
				peakAlpha := frames[i].alpha()
				for k := i + 1; k <= burstEnd; k++ {
					if a := frames[k].alpha(); a > peakAlpha {
						peakAlpha = a
						peakIdx = k
					}
				}
				if peakAlpha > 0 {
					peakPayload := cache[frames[peakIdx].StartFrame]
					if peakPayload == nil {
						var err error
						peakPayload, err = encodeFramePayload(frames[peakIdx], quant, opt)
						if err != nil {
							return nil, err
						}
						if cache != nil {
							cache[frames[peakIdx].StartFrame] = peakPayload
						}
					}
					if !peakPayload.empty {
						firstPTS := opt.FrameRate.FrameToPTS90k(frames[i].StartFrame)
						baseDS := assembleEpochStartDS(frames[i].StartFrame, firstPTS, compNum, peakPayload, rf.EventIDs, opt)
						r0 := float64(frames[i].alpha()) / float64(peakAlpha)
						replacePDSInDS(&baseDS, scalePaletteAlpha(peakPayload.palette, r0))
						compNum++
						sets = append(sets, baseDS)

						for k := i + 1; k <= burstEnd; k++ {
							ptsK := opt.FrameRate.FrameToPTS90k(frames[k].StartFrame)
							rk := float64(frames[k].alpha()) / float64(peakAlpha)
							palK := scalePaletteAlpha(peakPayload.palette, rk)
							dsK := buildPaletteUpdateDS(frames[k].StartFrame, ptsK, compNum, baseDS.Windows, palK, frames[k].EventIDs, opt)
							compNum++
							sets = append(sets, dsK)
						}

						lastFrame := frames[burstEnd]
						needClear := burstEnd == len(frames)-1 || frames[burstEnd+1].StartFrame > lastFrame.EndFrame
						if needClear {
							lastPTS := opt.FrameRate.FrameToPTS90k(lastFrame.StartFrame)
							clearPTS := opt.FrameRate.FrameToPTS90k(lastFrame.EndFrame)
							if clearPTS <= lastPTS {
								clearPTS = lastPTS + opt.FrameRate.FrameDurationPTS()
							}
							sets = append(sets, buildClearScreenDS(lastFrame.EndFrame, clearPTS, compNum, opt))
							compNum++
						}
						i = burstEnd + 1
						continue
					}
				}
			}
		}

		// Standard full Epoch Start Display Set (assembled from parallel cache in microseconds!)
		payload := cache[rf.StartFrame]
		if payload == nil {
			var err error
			payload, err = encodeFramePayload(rf, quant, opt)
			if err != nil {
				return nil, err
			}
			cache[rf.StartFrame] = payload
		}
		if payload.empty {
			i++
			continue
		}
		pts := opt.FrameRate.FrameToPTS90k(rf.StartFrame)
		ds := assembleEpochStartDS(rf.StartFrame, pts, compNum, payload, rf.EventIDs, opt)
		compNum++
		sets = append(sets, ds)

		needClear := i == len(frames)-1 || frames[i+1].StartFrame > rf.EndFrame
		if needClear {
			clearPTS := opt.FrameRate.FrameToPTS90k(rf.EndFrame)
			if clearPTS <= pts {
				clearPTS = pts + opt.FrameRate.FrameDurationPTS()
			}
			sets = append(sets, buildClearScreenDS(rf.EndFrame, clearPTS, compNum, opt))
			compNum++
		}
		i++
	}
	return sets, nil
}

func sameEventIDs(a, b []uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (r RenderedFrame) alpha() uint64 {
	if r.RGBA != nil {
		return totalAlphaSum(r.RGBA)
	}
	return r.alphaSum
}
func totalAlphaSum(rgba []byte) uint64 {
	var sum uint64
	for i := 3; i < len(rgba); i += 4 {
		sum += uint64(rgba[i])
	}
	return sum
}

func scalePaletteAlpha(base []PaletteEntry, ratio float64) []PaletteEntry {
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	out := make([]PaletteEntry, 0, len(base))
	for _, e := range base {
		if e.ID == TransparentPaletteID {
			out = append(out, e)
			continue
		}
		if e.Alpha == 0 {
			continue // Unreferenced slot already initialized to alpha=0 on EpochStart
		}
		e.Alpha = uint8(math.Round(float64(e.Alpha) * ratio))
		out = append(out, e)
	}
	return out
}

func replacePDSInDS(ds *DisplaySet, pal []PaletteEntry) {
	for i := range ds.Segments {
		if ds.Segments[i].Type == SegPDS {
			ds.Segments[i].Body = encodePDS(0, 0, pal)
			break
		}
	}
	coded := 0
	for _, s := range ds.Segments {
		coded += 13 + len(s.Body)
	}
	ds.CodedBytes = coded
}

func buildEpochStartDS(frameIdx int64, pts uint64, compNum uint16, crops []CropRegion, quant Quantizer, eventIDs []uint64, opt EncodeOptions) (DisplaySet, error) {
	ds, _, err := buildEpochStartDSWithPalette(frameIdx, pts, compNum, crops, quant, eventIDs, opt)
	return ds, err
}

func buildEpochStartDSWithPalette(frameIdx int64, pts uint64, compNum uint16, crops []CropRegion, quant Quantizer, eventIDs []uint64, opt EncodeOptions) (DisplaySet, []PaletteEntry, error) {
	// Quantize all crops into a shared palette (if 2 crops, combine their RGBA pixels for a unified palette)
	var totalPixels int
	var rects []Rect
	for _, c := range crops {
		totalPixels += c.Rect.Area()
		rects = append(rects, c.Rect)
	}

	// Calculate hardware decode + draw durations in 90kHz ticks (BD-ROM PG Decoder Model)
	decodeTicks := uint64(math.Ceil(float64(totalPixels) * float64(ClockRate90kHz) / float64(DecodeRatePixelsPerSec)))
	drawTicks := uint64(math.Ceil(float64(totalPixels) * float64(ClockRate90kHz) / float64(DrawRatePixelsPerSec)))
	totalPrep := decodeTicks + drawTicks
	var dts uint64
	if pts > totalPrep {
		dts = pts - totalPrep
	}

	// Build unified palette across crops
	combinedRGBA := make([]byte, 0, totalPixels*4)
	for _, c := range crops {
		combinedRGBA = append(combinedRGBA, c.RGBA...)
	}
	// Quantize combined strip (height=1, width=totalPixels) to get shared optimal palette
	qAll, err := quant.Quantize(combinedRGBA, totalPixels, 1, opt)
	if err != nil {
		return DisplaySet{}, nil, err
	}

	// Split quantized pixel indices back per crop and RLE encode each object
	var odsSegments []Segment
	offset := 0
	for objID, c := range crops {
		pix := qAll.Pixels[offset : offset+c.Rect.Area()]
		offset += c.Rect.Area()
		rle, err := EncodeRLE(pix, c.Rect.W, c.Rect.H, opt.Profile != ProfileStreaming4KSUP)
		if err != nil {
			return DisplaySet{}, nil, err
		}
		odsSegments = append(odsSegments, fragmentODS(uint16(objID), c.Rect.W, c.Rect.H, rle, pts, dts)...)
	}

	pcsBody := encodePCS(opt.CanvasWidth, opt.CanvasHeight, opt.FrameRate.PCSCode, compNum, CompEpochStart, false, 0, crops)
	wdsBody := encodeWDS(rects)
	pdsBody := encodePDS(0, 0, qAll.Palette)

	segs := make([]Segment, 0, 4+len(odsSegments))
	segs = append(segs,
		Segment{PTS: pts, DTS: dts, Type: SegPCS, Body: pcsBody},
		Segment{PTS: pts, DTS: dts, Type: SegWDS, Body: wdsBody},
		Segment{PTS: pts, DTS: dts, Type: SegPDS, Body: pdsBody},
	)
	segs = append(segs, odsSegments...)
	segs = append(segs, Segment{PTS: pts, DTS: dts, Type: SegEND})

	coded := 0
	for _, s := range segs {
		coded += 13 + len(s.Body)
	}

	return DisplaySet{
		FrameIndex:  frameIdx,
		PTS:         pts,
		DTS:         dts,
		CompState:   CompEpochStart,
		Windows:     rects,
		ObjectBytes: totalPixels,
		CodedBytes:  coded,
		EventIDs:    eventIDs,
		Segments:    segs,
	}, qAll.Palette, nil
}

func buildPaletteUpdateDS(frameIdx int64, pts uint64, compNum uint16, windows []Rect, pal []PaletteEntry, eventIDs []uint64, opt EncodeOptions) DisplaySet {
	crops := make([]CropRegion, len(windows))
	for i, r := range windows {
		crops[i] = CropRegion{Rect: r}
	}
	pcsBody := encodePCS(opt.CanvasWidth, opt.CanvasHeight, opt.FrameRate.PCSCode, compNum, CompNormal, true, 0, crops)
	pdsBody := encodePDS(0, byte((compNum%255)+1), pal)
	segs := []Segment{
		{PTS: pts, DTS: pts, Type: SegPCS, Body: pcsBody},
		{PTS: pts, DTS: pts, Type: SegPDS, Body: pdsBody},
		{PTS: pts, DTS: pts, Type: SegEND},
	}
	coded := 0
	for _, s := range segs {
		coded += 13 + len(s.Body)
	}
	return DisplaySet{
		FrameIndex: frameIdx,
		PTS:        pts,
		DTS:        pts,
		CompState:  CompNormal,
		Windows:    windows,
		CodedBytes: coded,
		IsPalAnim:  true,
		EventIDs:   eventIDs,
		Segments:   segs,
	}
}

func buildClearScreenDS(frameIdx int64, pts uint64, compNum uint16, opt EncodeOptions) DisplaySet {
	pcsBody := encodePCS(opt.CanvasWidth, opt.CanvasHeight, opt.FrameRate.PCSCode, compNum, CompNormal, false, 0, nil)
	segs := []Segment{
		{PTS: pts, DTS: pts, Type: SegPCS, Body: pcsBody},
		{PTS: pts, DTS: pts, Type: SegEND},
	}
	coded := 0
	for _, s := range segs {
		coded += 13 + len(s.Body)
	}
	return DisplaySet{
		FrameIndex: frameIdx,
		PTS:        pts,
		DTS:        pts,
		CompState:  CompNormal,
		CodedBytes: coded,
		Segments:   segs,
	}
}

func encodePCS(w, h int, fpsCode byte, compNum uint16, state byte, palUpdateOnly bool, palID byte, crops []CropRegion) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, uint16(w))
	_ = binary.Write(&buf, binary.BigEndian, uint16(h))
	buf.WriteByte(fpsCode)
	_ = binary.Write(&buf, binary.BigEndian, compNum)
	buf.WriteByte(state)
	if palUpdateOnly {
		buf.WriteByte(0x80)
	} else {
		buf.WriteByte(0x00)
	}
	buf.WriteByte(palID)
	buf.WriteByte(byte(len(crops)))
	for i, c := range crops {
		_ = binary.Write(&buf, binary.BigEndian, uint16(i)) // Object ID
		buf.WriteByte(byte(i))                              // Window ID
		buf.WriteByte(0x00)                                 // Cropped flag (0x00 = uncropped)
		_ = binary.Write(&buf, binary.BigEndian, uint16(c.Rect.X))
		_ = binary.Write(&buf, binary.BigEndian, uint16(c.Rect.Y))
	}
	return buf.Bytes()
}

func encodeWDS(rects []Rect) []byte {
	var buf bytes.Buffer
	buf.WriteByte(byte(len(rects)))
	for i, r := range rects {
		buf.WriteByte(byte(i))
		_ = binary.Write(&buf, binary.BigEndian, uint16(r.X))
		_ = binary.Write(&buf, binary.BigEndian, uint16(r.Y))
		_ = binary.Write(&buf, binary.BigEndian, uint16(r.W))
		_ = binary.Write(&buf, binary.BigEndian, uint16(r.H))
	}
	return buf.Bytes()
}

func encodePDS(palID, version byte, entries []PaletteEntry) []byte {
	buf := make([]byte, 0, 2+len(entries)*5)
	buf = append(buf, palID, version)
	for _, e := range entries {
		buf = append(buf, e.ID, e.Y, e.Cr, e.Cb, e.Alpha)
	}
	return buf
}

func fragmentODS(objID uint16, w, h int, rle []byte, pts, dts uint64) []Segment {
	// First ODS fragment carries 4-byte width/height + 3-byte total data length (len(rle)+4)
	totalDataLen := uint32(len(rle) + 4)
	firstCap := MaxODSPayloadPerSegment - 11
	if len(rle) <= firstCap {
		var buf bytes.Buffer
		_ = binary.Write(&buf, binary.BigEndian, objID)
		buf.WriteByte(0x00) // version
		buf.WriteByte(0xC0) // first & last in sequence
		buf.WriteByte(byte((totalDataLen >> 16) & 0xFF))
		buf.WriteByte(byte((totalDataLen >> 8) & 0xFF))
		buf.WriteByte(byte(totalDataLen & 0xFF))
		_ = binary.Write(&buf, binary.BigEndian, uint16(w))
		_ = binary.Write(&buf, binary.BigEndian, uint16(h))
		buf.Write(rle)
		return []Segment{{PTS: pts, DTS: dts, Type: SegODS, Body: buf.Bytes()}}
	}

	var segs []Segment
	pos := 0
	for pos < len(rle) {
		var buf bytes.Buffer
		_ = binary.Write(&buf, binary.BigEndian, objID)
		buf.WriteByte(0x00)
		isFirst := pos == 0
		chunkSize := MaxODSPayloadPerSegment - 4
		if isFirst {
			chunkSize = firstCap
		}
		end := pos + chunkSize
		if end > len(rle) {
			end = len(rle)
		}
		isLast := end == len(rle)
		var seqFlag byte
		if isFirst {
			seqFlag |= 0x80
		}
		if isLast {
			seqFlag |= 0x40
		}
		buf.WriteByte(seqFlag)
		if isFirst {
			buf.WriteByte(byte((totalDataLen >> 16) & 0xFF))
			buf.WriteByte(byte((totalDataLen >> 8) & 0xFF))
			buf.WriteByte(byte(totalDataLen & 0xFF))
			_ = binary.Write(&buf, binary.BigEndian, uint16(w))
			_ = binary.Write(&buf, binary.BigEndian, uint16(h))
		}
		buf.Write(rle[pos:end])
		segs = append(segs, Segment{PTS: pts, DTS: dts, Type: SegODS, Body: buf.Bytes()})
		pos = end
	}
	return segs
}

// VerifyDisplaySets runs the Virtual Scenarist BD PG Hardware Decoder Verifier over encoded DisplaySets.
func VerifyDisplaySets(sets []DisplaySet, opt EncodeOptions) *VerifyReport {
	rep := &VerifyReport{
		Passed:          true,
		DisplaySetCount: len(sets),
	}
	if len(sets) == 0 {
		rep.Passed = false
		rep.Issues = append(rep.Issues, ComplianceIssue{Code: "PG_EMPTY", Severity: DiagError, Message: "显示集为空"})
	}
	maxBr := opt.MaxBitrateKbps
	if maxBr <= 0 {
		maxBr = 16000
	}

	var prevPTS uint64
	codedBuf := 0
	var lastLeakPTS uint64

	for i, ds := range sets {
		if ds.IsPalAnim {
			rep.PaletteAnimCount++
		}

		// 1. Window count, bounds, and spatial non-overlap checks
		if len(ds.Windows) > MaxWindowsPerEpoch {
			rep.Passed = false
			rep.Issues = append(rep.Issues, ComplianceIssue{
				Severity: DiagError, Code: "PG_TOO_MANY_WINDOWS",
				FrameIndex: ds.FrameIndex, PTS90k: ds.PTS, EventIDs: ds.EventIDs,
				Message:    fmt.Sprintf("Epoch 含 %d 个 Window，超出蓝光上限 2 个", len(ds.Windows)),
				Suggestion: "合并相近屏幕字区域或微调图层布局",
			})
		}
		for a := 0; a < len(ds.Windows); a++ {
			if !ds.Windows[a].Inside(opt.CanvasWidth, opt.CanvasHeight) {
				rep.Passed = false
				rep.Issues = append(rep.Issues, ComplianceIssue{
					Severity: DiagError, Code: "PG_WINDOW_OUT_OF_BOUNDS",
					FrameIndex: ds.FrameIndex, PTS90k: ds.PTS, EventIDs: ds.EventIDs,
					Message:    fmt.Sprintf("Window #%d 越出画布边界 (%+v)", a, ds.Windows[a]),
					Suggestion: "检查 \\pos 或边距设置",
				})
			}
			for b := a + 1; b < len(ds.Windows); b++ {
				if ds.Windows[a].Intersects(ds.Windows[b]) {
					rep.Passed = false
					rep.Issues = append(rep.Issues, ComplianceIssue{
						Severity: DiagError, Code: "PG_WINDOW_OVERLAP",
						FrameIndex: ds.FrameIndex, PTS90k: ds.PTS, EventIDs: ds.EventIDs,
						Message:    "双 Window 空间重叠，Scenarist BD 将拒收",
						Suggestion: "调整屏幕字纵向间距或启用自动布局拆分",
					})
				}
			}
		}

		// 2. Decoded Object Buffer (4 MiB) check
		if ds.ObjectBytes > rep.MaxObjectBufferBytes {
			rep.MaxObjectBufferBytes = ds.ObjectBytes
		}
		if opt.Profile != ProfileStreaming4KSUP && ds.ObjectBytes > MaxDecodedObjectBufferBytes {
			rep.Passed = false
			rep.Issues = append(rep.Issues, ComplianceIssue{
				Severity: DiagError, Code: "PG_OBJECT_BUF_OVERFLOW",
				FrameIndex: ds.FrameIndex, PTS90k: ds.PTS, EventIDs: ds.EventIDs,
				Message:    fmt.Sprintf("Object Buffer 占用 %.2f MiB > 4.00 MiB 上限", float64(ds.ObjectBytes)/(1024*1024)),
				Suggestion: "缩小大面积矢量绘图或拆分图层",
			})
		}

		// 3. PTS/DTS monotonicity & collision check
		if i > 0 && ds.DTS < prevPTS && opt.Profile != ProfileStreaming4KSUP && !opt.AheadBuffering {
			rep.Passed = false
			rep.Issues = append(rep.Issues, ComplianceIssue{
				Severity: DiagError, Code: "PG_DTS_PTS_COLLISION",
				FrameIndex: ds.FrameIndex, PTS90k: ds.PTS, EventIDs: ds.EventIDs,
				Message:    fmt.Sprintf("DTS (%d) 早于上一帧 PTS (%d)，硬件解码来不及", ds.DTS, prevPTS),
				Suggestion: "开启调色板动画或一键智能过水局部降帧",
			})
		}

		// 4. Leaky-bucket Coded Data Buffer & bitrate simulation
		if i > 0 && ds.PTS > lastLeakPTS {
			dtSec := float64(ds.PTS-lastLeakPTS) / float64(ClockRate90kHz)
			drained := int(dtSec * float64(maxBr*1000) / 8.0)
			codedBuf -= drained
			if codedBuf < 0 {
				codedBuf = 0
			}
		}
		codedBuf += ds.CodedBytes
		if codedBuf > rep.MaxCodedBufferBytes {
			rep.MaxCodedBufferBytes = codedBuf
		}

		instKbps := 0
		if i > 0 && ds.PTS > prevPTS {
			dtSec := float64(ds.PTS-prevPTS) / float64(ClockRate90kHz)
			if dtSec > 0 {
				instKbps = int(float64(ds.CodedBytes*8) / (dtSec * 1000.0))
			}
		}
		if instKbps > rep.PeakBitrateKbps {
			rep.PeakBitrateKbps = instKbps
		}
		if opt.Profile != ProfileStreaming4KSUP && codedBuf > MaxCodedDataBufferBytes {
			rep.Passed = false
			rep.Issues = append(rep.Issues, ComplianceIssue{
				Severity: DiagError, Code: "PG_CODED_BUF_UNDERFLOW",
				FrameIndex: ds.FrameIndex, PTS90k: ds.PTS, EventIDs: ds.EventIDs,
				Message:    fmt.Sprintf("Coded Data Buffer 溢出 (%d KiB > 1024 KiB)，峰值 %d kbps", codedBuf/1024, instKbps),
				Suggestion: "启用一键智能过水降级或调色板动画",
			})
		} else if opt.Profile != ProfileStreaming4KSUP && instKbps > maxBr {
			rep.Passed = false
			rep.Issues = append(rep.Issues, ComplianceIssue{
				Severity: DiagWarning, Code: "PG_BITRATE_OVERFLOW",
				FrameIndex: ds.FrameIndex, PTS90k: ds.PTS, EventIDs: ds.EventIDs,
				Message:    fmt.Sprintf("瞬时码率 %d kbps 超出设定红线 %d kbps", instKbps, maxBr),
				Suggestion: "启用局部降帧或切至 HexTree 量化以降低码率",
			})
		}

		rep.BitrateTimeline = append(rep.BitrateTimeline, TimelinePoint{
			TimeSec:       float64(ds.PTS) / float64(ClockRate90kHz),
			BitrateKbps:   instKbps,
			CodedBufBytes: codedBuf,
			ObjBufBytes:   ds.ObjectBytes,
		})

		prevPTS = ds.PTS
		lastLeakPTS = ds.PTS
	}

	return rep
}

// WriteSUP serializes DisplaySets into a standard Blu-ray .sup file ("PG" + 32-bit PTS/DTS + segment).
func WriteSUP(w io.Writer, sets []DisplaySet) error {
	var hdr [13]byte
	hdr[0] = 'P'
	hdr[1] = 'G'
	for _, ds := range sets {
		for _, seg := range ds.Segments {
			binary.BigEndian.PutUint32(hdr[2:6], uint32(seg.PTS))
			binary.BigEndian.PutUint32(hdr[6:10], uint32(seg.DTS))
			hdr[10] = seg.Type
			binary.BigEndian.PutUint16(hdr[11:13], uint16(len(seg.Body)))
			if _, err := w.Write(hdr[:]); err != nil {
				return err
			}
			if len(seg.Body) > 0 {
				if _, err := w.Write(seg.Body); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// WritePESAndMUI serializes DisplaySets into Scenarist BD/UHD compatible MPEG-2 PES (.pes)
// plus Scenarist MUI index (.mui) with configurable Timecode Offset (e.g. "01:00:00:00").
func WritePESAndMUI(pesW, muiW io.Writer, sets []DisplaySet, opt EncodeOptions) error {
	ptsOffset := opt.FrameRate.ParseTimecodeToPTS90k(opt.PESOffsetTC)
	var pesPos uint64

	// Write Scenarist MUI header ("SCENARIST_MUI" metadata header compatible structure)
	var muiBuf bytes.Buffer
	muiBuf.WriteString("MUI\x00")
	_ = binary.Write(&muiBuf, binary.BigEndian, uint32(1)) // version
	_ = binary.Write(&muiBuf, binary.BigEndian, uint16(opt.CanvasWidth))
	_ = binary.Write(&muiBuf, binary.BigEndian, uint16(opt.CanvasHeight))
	muiBuf.WriteByte(opt.FrameRate.PCSCode)
	_ = binary.Write(&muiBuf, binary.BigEndian, uint32(len(sets)))
	_ = binary.Write(&muiBuf, binary.BigEndian, ptsOffset)

	for _, ds := range sets {
		dsOffset := pesPos
		for _, seg := range ds.Segments {
			pts := seg.PTS + ptsOffset
			dts := seg.DTS + ptsOffset

			// MPEG-2 PES Packet Header: start code 00 00 01, stream_id 0xBD (private_stream_1)
			// Payload = 3-byte segment header (type + uint16 len) + seg.Body
			payloadLen := 3 + len(seg.Body)
			hasDTS := dts != pts
			optHdrLen := 5
			flags := byte(0x80) // PTS only
			if hasDTS {
				optHdrLen = 10
				flags = 0xC0 // PTS + DTS
			}
			pesPacketLen := 3 + optHdrLen + payloadLen

			var pkt bytes.Buffer
			pkt.Write([]byte{0x00, 0x00, 0x01, 0xBD})
			_ = binary.Write(&pkt, binary.BigEndian, uint16(pesPacketLen))
			pkt.WriteByte(0x80) // MPEG-2 marker
			pkt.WriteByte(flags)
			pkt.WriteByte(byte(optHdrLen))
			if hasDTS {
				pkt.Write(encodeMPEGTS33(pts, 0x30))
				pkt.Write(encodeMPEGTS33(dts, 0x10))
			} else {
				pkt.Write(encodeMPEGTS33(pts, 0x20))
			}
			pkt.WriteByte(seg.Type)
			_ = binary.Write(&pkt, binary.BigEndian, uint16(len(seg.Body)))
			pkt.Write(seg.Body)

			n, err := pesW.Write(pkt.Bytes())
			if err != nil {
				return err
			}
			pesPos += uint64(n)
		}
		// Record DisplaySet index entry in MUI (PTS, DTS, PES byte offset, CompState)
		_ = binary.Write(&muiBuf, binary.BigEndian, ds.PTS+ptsOffset)
		_ = binary.Write(&muiBuf, binary.BigEndian, ds.DTS+ptsOffset)
		_ = binary.Write(&muiBuf, binary.BigEndian, dsOffset)
		muiBuf.WriteByte(ds.CompState)
	}

	_, err := muiW.Write(muiBuf.Bytes())
	return err
}

func encodeMPEGTS33(ts uint64, prefix byte) []byte {
	ts &= (1 << 33) - 1
	return []byte{
		prefix | byte((ts>>29)&0x0E) | 0x01,
		byte((ts >> 22) & 0xFF),
		byte(((ts >> 14) & 0xFE) | 0x01),
		byte((ts >> 7) & 0xFF),
		byte(((ts << 1) & 0xFE) | 0x01),
	}
}

// WriteBDNXML exports Sony BDN v0.93 XML + 8-bit palettized PNG assets for Scenarist BD Import.
func WriteBDNXML(outDir, xmlFileName string, frames []RenderedFrame, quant Quantizer, opt EncodeOptions) error {
	return writeBDN(outDir, xmlFileName, len(frames), func(i int) (RenderedFrame, error) { return frames[i], nil }, quant, opt)
}

func WriteDocumentBDN(dir, name string, doc *ass.Document, r FrameRenderer, opt EncodeOptions) error {
	timeline := SampleTimeline(doc, opt)
	return writeBDN(dir, name, len(timeline)-1, func(i int) (RenderedFrame, error) {
		idx := timeline[i]
		pix, err := r.RenderCanvasRGBA(doc, frameTime(opt.FrameRate, idx), opt.CanvasWidth, opt.CanvasHeight)
		return RenderedFrame{StartFrame: idx, EndFrame: timeline[i+1], RGBA: pix}, err
	}, nil, opt)
}

func writeBDN(outDir, xmlFileName string, n int, frame func(int) (RenderedFrame, error), quant Quantizer, opt EncodeOptions) error {
	if quant == nil {
		quant = FastGoQuantizer{}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	var xml bytes.Buffer
	vidFmt := fmt.Sprintf("%dp", opt.CanvasHeight)
	dropStr := "false"
	if opt.FrameRate.DropFrame {
		dropStr = "true"
	}
	firstTC, lastTC := "00:00:00:00", "00:00:00:00"
	var events bytes.Buffer
	count := 0
	imgIdx := 0
	for i := 0; i < n; i++ {
		rf, err := frame(i)
		if err != nil {
			return err
		}
		crops := SplitIntoBDWindows(rf.RGBA, opt.CanvasWidth, opt.CanvasHeight)
		if len(crops) == 0 {
			continue
		}
		inTC := opt.FrameRate.FrameToTimecode(rf.StartFrame)
		outTC := opt.FrameRate.FrameToTimecode(rf.EndFrame)
		if count == 0 {
			firstTC = inTC
		}
		lastTC = outTC
		count++
		fmt.Fprintf(&events, "    <Event Forced=\"False\" InTC=\"%s\" OutTC=\"%s\">\n", inTC, outTC)
		for _, c := range crops {
			qb, err := quant.Quantize(c.RGBA, c.Rect.W, c.Rect.H, opt)
			if err != nil {
				return err
			}
			pngName := fmt.Sprintf("%06d.png", imgIdx)
			imgIdx++
			if err := writePalettizedPNG(filepath.Join(outDir, pngName), qb); err != nil {
				return err
			}
			fmt.Fprintf(&events, "      <Graphic Width=\"%d\" Height=\"%d\" X=\"%d\" Y=\"%d\">%s</Graphic>\n",
				c.Rect.W, c.Rect.H, c.Rect.X, c.Rect.Y, pngName)
		}
		fmt.Fprintf(&events, "    </Event>\n")
	}

	if count == 0 {
		return fmt.Errorf("BDN 没有可见字幕")
	}
	fmt.Fprintf(&xml, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	fmt.Fprintf(&xml, "<BDN Version=\"0.93\" xmlns:xsi=\"http://www.w3.org/2001/XMLSchema-instance\" xsi:noNamespaceSchemaLocation=\"BD-03-006-0093b BDN File Format.xsd\">\n")
	fmt.Fprintf(&xml, "  <Description>\n")
	fmt.Fprintf(&xml, "    <Name Title=\"SubForge_BDN\" Content=\"\"/>\n")
	fmt.Fprintf(&xml, "    <Language Code=\"zho\"/>\n")
	fmt.Fprintf(&xml, "    <Format VideoFormat=\"%s\" FrameRate=\"%s\" DropFrame=\"%s\"/>\n", vidFmt, opt.FrameRate.Name, dropStr)
	fmt.Fprintf(&xml, "    <Events LastEventOutTC=\"%s\" FirstEventInTC=\"%s\" ContentInTC=\"00:00:00:00\" ContentOutTC=\"%s\" NumberofEvents=\"%d\" Type=\"Graphic\"/>\n", lastTC, firstTC, lastTC, count)
	fmt.Fprintf(&xml, "  </Description>\n")
	fmt.Fprintf(&xml, "  <Events>\n")

	xml.Write(events.Bytes())
	fmt.Fprintf(&xml, "  </Events>\n</BDN>\n")
	return os.WriteFile(filepath.Join(outDir, xmlFileName), xml.Bytes(), 0o644)
}

func writePalettizedPNG(path string, qb *QuantizedBitmap) error {
	pal := make(color.Palette, 256)
	for i := 0; i < 256; i++ {
		pal[i] = qb.RGBA[i]
	}
	img := &image.Paletted{
		Pix:     qb.Pixels,
		Stride:  qb.Width,
		Rect:    image.Rect(0, 0, qb.Width, qb.Height),
		Palette: pal,
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func hashCropAlphas(crops []CropRegion) uint64 {
	var h uint64 = 14695981039346656037
	for _, c := range crops {
		for i := 3; i < len(c.RGBA); i += 16 {
			v := byte(0)
			if c.RGBA[i] > 0 {
				v = 1
			}
			h ^= uint64(v)
			h *= 1099511628211
		}
	}
	return h
}

func cropsToRects(crops []CropRegion) []Rect {
	out := make([]Rect, len(crops))
	for i, c := range crops {
		out[i] = c.Rect
	}
	return out
}

func rectsEqual(a, b []Rect) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
