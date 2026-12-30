// SPDX-License-Identifier: GPL-3.0-or-later
package media

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/subforge/subforge/internal/ass"
)

// assImage mirrors libass's C struct ASS_Image layout on 64-bit platforms.
type assImage struct {
	W      int32
	H      int32
	Stride int32
	Bitmap *byte
	Color  uint32 // RRGGBBAA (AA = 00 opaque, FF transparent)
	DstX   int32
	DstY   int32
	Next   *assImage
	Type   int32
}

// ASSRenderer renders ASS documents using libass.dll (via purego) when installed,
// and gracefully falls back to a deterministic built-in pure-Go renderer if the DLL is absent.
// It caches parsed ASS_Track handles by zero-alloc streaming fingerprint and reuses immutable
// rendered canvases when libass reports detectChange == 0.
type ASSRenderer struct {
	mu            sync.Mutex
	lib           LibraryHandle
	usingDLL      bool
	assLib        uintptr
	assRend       uintptr
	assTrack      uintptr
	cachedDocFP   uint64
	cachedDocPtr  *ass.Document
	cachedDocVer  uint64
	width         int
	height        int
	msgCbPtr      uintptr
	lastCanvas    []byte
	lastCanvasW   int
	lastCanvasH   int
	hasLastCanvas bool
	filterMode    ass.FilterEngineMode
	glyphs        *GlyphRasterizer
	csri          *CSRIRenderer

	fnLibraryInit     func() uintptr
	fnLibraryDone     func(uintptr)
	fnSetMessageCb    func(uintptr, uintptr, uintptr)
	fnSetExtractFonts func(uintptr, int32)
	fnAddFont         func(uintptr, *byte, *byte, int32)
	fnRendererInit    func(uintptr) uintptr
	fnRendererDone    func(uintptr)
	fnSetFrameSize    func(uintptr, int32, int32)
	fnSetFonts        func(uintptr, *byte, *byte, int32, *byte, int32)
	fnReadMemory      func(uintptr, *byte, uintptr, *byte) uintptr
	fnFreeTrack       func(uintptr)
	fnRenderFrame     func(uintptr, uintptr, int64, *int32) *assImage
}

var quietASSMsgCallback = purego.NewCallback(func(level int32, fmtPtr uintptr, va uintptr, data uintptr) uintptr {
	return 0
})

// NewASSRenderer attempts to bind libass.dll (Windows) or libass.so (Linux) and optional
// csri/VSFilterMod.dll via purego. Never fails if DLLs are absent: uses SubForge's built-in
// TrueType/OpenType glyph rasterizer with full VSFilterMod extension support.
func NewASSRenderer(width, height int) *ASSRenderer {
	if width <= 0 {
		width = 1920
	}
	if height <= 0 {
		height = 1080
	}
	r := &ASSRenderer{
		width:      width,
		height:     height,
		filterMode: ass.FilterEngineSubForgeMod,
		glyphs:     NewGlyphRasterizer(),
		csri:       NewCSRIRenderer(),
	}
	lib, err := OpenLibrary("libass-9.dll", "libass.dll", "ass.dll", "libass.so.9", "libass.so")
	if err != nil {
		return r
	}
	if err := r.bindSymbols(lib); err != nil {
		_ = lib.Close()
		return r
	}
	r.lib = lib
	r.assLib = r.fnLibraryInit()
	if r.assLib == 0 {
		_ = lib.Close()
		return r
	}
	if r.fnSetMessageCb != nil {
		r.msgCbPtr = quietASSMsgCallback
		r.fnSetMessageCb(r.assLib, r.msgCbPtr, 0)
	}
	if r.fnSetExtractFonts != nil {
		r.fnSetExtractFonts(r.assLib, 1)
	}
	r.assRend = r.fnRendererInit(r.assLib)
	if r.assRend == 0 {
		r.fnLibraryDone(r.assLib)
		_ = lib.Close()
		return r
	}
	r.fnSetFrameSize(r.assRend, int32(width), int32(height))
	// ASS_FONTPROVIDER_AUTODETECT = 1 (DirectWrite on Windows, Fontconfig on Linux)
	defFont := append([]byte("sans-serif"), 0)
	r.fnSetFonts(r.assRend, nil, &defFont[0], 1, nil, 1)
	r.usingDLL = true
	return r
}

func (r *ASSRenderer) bindSymbols(lib LibraryHandle) error {
	reg := func(fptr any, name string, required bool) error {
		sym, err := lib.Sym(name)
		if err != nil {
			if !required {
				return nil
			}
			return err
		}
		purego.RegisterFunc(fptr, sym)
		return nil
	}
	for _, pair := range []struct {
		ptr      any
		name     string
		required bool
	}{
		{&r.fnLibraryInit, "ass_library_init", true},
		{&r.fnLibraryDone, "ass_library_done", true},
		{&r.fnSetMessageCb, "ass_set_message_cb", false},
		{&r.fnSetExtractFonts, "ass_set_extract_fonts", false},
		{&r.fnAddFont, "ass_add_font", true},
		{&r.fnRendererInit, "ass_renderer_init", true},
		{&r.fnRendererDone, "ass_renderer_done", true},
		{&r.fnSetFrameSize, "ass_set_frame_size", true},
		{&r.fnSetFonts, "ass_set_fonts", true},
		{&r.fnReadMemory, "ass_read_memory", true},
		{&r.fnFreeTrack, "ass_free_track", true},
		{&r.fnRenderFrame, "ass_render_frame", true},
	} {
		if err := reg(pair.ptr, pair.name, pair.required); err != nil {
			return err
		}
	}
	return nil
}

func (r *ASSRenderer) IsNativeDLL() bool { return r.usingDLL }
func (r *ASSRenderer) IsCSRILoaded() bool {
	return r.csri != nil && r.csri.IsLoaded()
}

func (r *ASSRenderer) FilterMode() ass.FilterEngineMode {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.filterMode == "" {
		return ass.FilterEngineSubForgeMod
	}
	return r.filterMode
}

func (r *ASSRenderer) SetFilterMode(m ass.FilterEngineMode) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m == "" {
		m = ass.FilterEngineSubForgeMod
	}
	r.filterMode = m
	r.hasLastCanvas = false
}

func (r *ASSRenderer) LibraryPath() string {
	if r.lib != nil {
		return r.lib.Path()
	}
	return "builtin-truetype-vsfiltermod"
}

func (r *ASSRenderer) LoadMemoryFont(name string, data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.glyphs != nil && len(data) > 0 {
		r.glyphs.AddMemoryFont(name, data)
	}
	if !r.usingDLL || len(data) == 0 {
		return
	}
	cName := append([]byte(name), 0)
	r.fnAddFont(r.assLib, &cName[0], &data[0], int32(len(data)))
	// Invalidate track & frame caches so new font takes effect
	r.cachedDocFP = 0
	r.cachedDocPtr = nil
	r.hasLastCanvas = false
}

// RenderCanvasRGBA implements pgs.FrameRenderer and composites active subtitles onto a full RGBA canvas.
// Priority:
//  1. External CSRI VSFilterMod.dll when FilterEngineCSRIDLL is selected and DLL is present.
//  2. Native libass.dll + TrueType/OpenType VSFilterMod compositor for Mod-tagged events.
//  3. Built-in zero-DLL TrueType/OpenType glyph rasterizer (with outline, shadow, blur, karaoke & Mod tags).
func (r *ASSRenderer) RenderCanvasRGBA(doc *ass.Document, ms int64, width, height int) ([]byte, error) {
	return r.RenderCanvasInto(doc, ms, width, height, nil)
}

// RenderCanvasInto 允许编码器复用私有画布。返回值只在下次写入该画布之前有效。
func (r *ASSRenderer) RenderCanvasInto(doc *ass.Document, ms int64, width, height int, dst []byte) ([]byte, error) {
	if dst != nil && len(dst) != width*height*4 {
		return nil, fmt.Errorf("字幕画布尺寸不匹配")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if doc != nil && r.filterMode == ass.FilterEngineCSRIDLL && r.csri != nil && r.csri.IsLoaded() {
		if rgba, ok := r.csri.RenderCanvasRGBA(doc, ms, width, height); ok {
			return rgba, nil
		}
	}

	if r.usingDLL {
		base := doc
		var overlay []*ass.Event
		if doc != nil && r.filterMode != ass.FilterEngineLibassStrict {
			for _, ev := range doc.Events {
				if !ev.IsComment && ms >= ev.StartMS && ms < ev.EndMS && ass.ParseVSFilterModTags(ev.RawText).HasModTags {
					overlay = append(overlay, ev)
				}
			}
			if len(overlay) > 0 {
				base = doc.Clone()
				for _, ev := range overlay {
					if _, e := base.FindEventByID(ev.ID); e != nil {
						e.IsComment = true
					}
				}
			}
		}
		canvas := r.renderWithLibassLocked(base, ms, width, height, dst)
		if len(overlay) > 0 && dst == nil {
			canvas = append([]byte(nil), canvas...)
		}
		for _, ev := range overlay {
			if !r.glyphs.RenderEventIntoCanvas(canvas, width, height, doc, ev, ms) && ass.StripTags(ev.RawText) != "" {
				return nil, fmt.Errorf("无法渲染第 %d 条字幕的字体", ev.ID)
			}
		}
		return canvas, nil
	}
	return r.renderFallback(doc, ms, width, height, dst)
}

// docFingerprint computes a fast, zero-allocation FNV-1a 64-bit hash over the ASS document's
// styles, resolution, and events without serializing doc.String().
func docFingerprint(doc *ass.Document) uint64 {
	if doc == nil {
		return 0
	}
	h := fnv.New64a()
	var buf [16]byte
	writeInt := func(v int64) {
		binary.LittleEndian.PutUint64(buf[:8], uint64(v))
		_, _ = h.Write(buf[:8])
	}
	writeStr := func(s string) {
		writeInt(int64(len(s)))
		if len(s) > 0 {
			_, _ = h.Write(unsafe.Slice(unsafe.StringData(s), len(s)))
		}
	}
	for _, kv := range doc.ScriptInfo {
		if !kv.IsComment {
			writeStr(kv.Key)
			writeStr(kv.Value)
		}
	}
	writeInt(int64(len(doc.Styles)))
	for _, st := range doc.Styles {
		writeStr(st.Name)
		writeStr(st.Fontname)
		writeInt(int64(math.Float64bits(st.Fontsize)))
		writeStr(st.PrimaryColour)
		writeStr(st.SecondaryColour)
		writeStr(st.OutlineColour)
		writeStr(st.BackColour)
		for _, v := range [...]int{st.Bold, st.Italic, st.Underline, st.StrikeOut, st.BorderStyle, st.Encoding, st.Alignment} {
			writeInt(int64(v))
		}
		for _, v := range [...]float64{st.ScaleX, st.ScaleY, st.Spacing, st.Angle} {
			writeInt(int64(math.Float64bits(v)))
		}
		writeInt(int64(math.Float64bits(st.Outline)))
		writeInt(int64(math.Float64bits(st.Shadow)))
		writeInt(int64(st.MarginL))
		writeInt(int64(st.MarginR))
		writeInt(int64(st.MarginV))
	}
	writeInt(int64(len(doc.Events)))
	for _, ev := range doc.Events {
		if ev.IsComment {
			continue
		}
		writeInt(int64(ev.Layer))
		writeInt(ev.StartMS)
		writeInt(ev.EndMS)
		writeStr(ev.Style)
		writeStr(ev.Effect)
		writeInt(int64(ev.MarginL))
		writeInt(int64(ev.MarginR))
		writeInt(int64(ev.MarginV))
		writeStr(ev.RawText)
	}
	writeInt(int64(len(doc.Fonts)))
	for _, f := range doc.Fonts {
		writeStr(f.FileName)
		for _, ln := range f.Lines {
			writeStr(ln)
		}
	}
	return h.Sum64()
}

func blankCanvas(dst []byte, width, height int) []byte {
	if dst == nil {
		return make([]byte, width*height*4)
	}
	clear(dst)
	return dst
}

func (r *ASSRenderer) renderWithLibassLocked(doc *ass.Document, ms int64, width, height int, dst []byte) []byte {
	resized := false
	if width != r.width || height != r.height {
		r.width, r.height = width, height
		r.fnSetFrameSize(r.assRend, int32(width), int32(height))
		r.hasLastCanvas = false
		resized = true
	}
	if doc == nil {
		return blankCanvas(dst, width, height)
	}

	// Fast-path: check Document.Version if bumped, else zero-alloc streaming fingerprint
	trackReloaded := false
	needReload := r.assTrack == 0
	var fp uint64
	if !needReload {
		if doc.Version > 0 && r.cachedDocPtr == doc && r.cachedDocVer == doc.Version {
			// Guaranteed unchanged document version
		} else {
			fp = docFingerprint(doc)
			if fp != r.cachedDocFP {
				needReload = true
			}
		}
	}

	if needReload {
		if fp == 0 {
			fp = docFingerprint(doc)
		}
		rawStr := doc.RenderText()
		if len(rawStr) == 0 {
			return blankCanvas(dst, width, height)
		}
		if r.assTrack != 0 {
			r.fnFreeTrack(r.assTrack)
			r.assTrack = 0
		}
		raw := []byte(rawStr)
		r.assTrack = r.fnReadMemory(r.assLib, &raw[0], uintptr(len(raw)), nil)
		r.cachedDocFP = fp
		r.cachedDocPtr = doc
		r.cachedDocVer = doc.Version
		r.hasLastCanvas = false
		trackReloaded = true
	}

	if r.assTrack == 0 {
		return blankCanvas(dst, width, height)
	}

	var detectChange int32
	imgList := r.fnRenderFrame(r.assRend, r.assTrack, ms, &detectChange)
	if dst == nil && !resized && !trackReloaded && detectChange == 0 && r.hasLastCanvas && r.lastCanvasW == width && r.lastCanvasH == height {
		return r.lastCanvas
	}

	canvas := blankCanvas(dst, width, height)
	for img := imgList; img != nil; img = img.Next {
		blendASSImage(canvas, width, height, img)
	}
	if dst != nil {
		r.hasLastCanvas = false
		return canvas
	}
	r.lastCanvas = canvas
	r.lastCanvasW = width
	r.lastCanvasH = height
	r.hasLastCanvas = true
	return canvas
}

func blendASSImage(canvas []byte, cw, ch int, img *assImage) {
	if img == nil || img.Bitmap == nil || img.W <= 0 || img.H <= 0 {
		return
	}
	cr := uint32((img.Color >> 24) & 0xFF)
	cg := uint32((img.Color >> 16) & 0xFF)
	cb := uint32((img.Color >> 8) & 0xFF)
	ca := 255 - uint32(img.Color&0xFF)
	if ca == 0 {
		return
	}

	dstX := int(img.DstX)
	dstY := int(img.DstY)
	w := int(img.W)
	h := int(img.H)
	stride := int(img.Stride)

	// Pre-clamp source/destination rectangle outside the inner pixel loop
	yStart, yEnd := 0, h
	if dstY < 0 {
		yStart = -dstY
	}
	if dstY+yEnd > ch {
		yEnd = ch - dstY
	}
	xStart, xEnd := 0, w
	if dstX < 0 {
		xStart = -dstX
	}
	if dstX+xEnd > cw {
		xEnd = cw - dstX
	}
	if xStart >= xEnd || yStart >= yEnd {
		return
	}

	bitmapSlice := unsafe.Slice(img.Bitmap, stride*h)
	cr8, cg8, cb8 := uint8(cr), uint8(cg), uint8(cb)

	for y := yStart; y < yEnd; y++ {
		srcRow := bitmapSlice[y*stride : y*stride+xEnd]
		dstOff := ((dstY+y)*cw + dstX + xStart) * 4
		for x := xStart; x < xEnd; x++ {
			cov := uint32(srcRow[x])
			if cov == 0 {
				dstOff += 4
				continue
			}
			// Exact division by 255 via multiply-shift: (v*257 + 32768) >> 16
			sa := (cov*ca*257 + 32768) >> 16
			if sa == 0 {
				dstOff += 4
				continue
			}
			da := uint32(canvas[dstOff+3])
			if da == 0 {
				// Fast path (95%+ of subtitle pixels): zero division straight-alpha write
				canvas[dstOff] = cr8
				canvas[dstOff+1] = cg8
				canvas[dstOff+2] = cb8
				canvas[dstOff+3] = uint8(sa)
			} else if sa == 255 {
				canvas[dstOff] = cr8
				canvas[dstOff+1] = cg8
				canvas[dstOff+2] = cb8
				canvas[dstOff+3] = 255
			} else {
				invSA := 255 - sa
				daScaled := (da*invSA*257 + 32768) >> 16
				outA := sa + daScaled
				if outA > 0 {
					canvas[dstOff] = uint8((cr*sa + uint32(canvas[dstOff])*daScaled) / outA)
					canvas[dstOff+1] = uint8((cg*sa + uint32(canvas[dstOff+1])*daScaled) / outA)
					canvas[dstOff+2] = uint8((cb*sa + uint32(canvas[dstOff+2])*daScaled) / outA)
					canvas[dstOff+3] = uint8(outA)
				}
			}
			dstOff += 4
		}
	}
}

// 仅检查实际由内置字形引擎处理的行。原生引擎有各自的字体选择规则。
func (r *ASSRenderer) GlyphWarnings(doc *ass.Document) map[uint64]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.filterMode == ass.FilterEngineCSRIDLL && r.csri != nil && r.csri.IsLoaded() || r.usingDLL && r.filterMode == ass.FilterEngineLibassStrict {
		return nil
	}
	g := r.glyphs
	g.mu.Lock()
	defer g.mu.Unlock()
	g.syncDocumentFonts(doc)
	warnings := make(map[uint64]string)
	for _, ev := range doc.Events {
		if ev.IsComment || r.usingDLL && !ass.ParseVSFilterModTags(ev.RawText).HasModTags {
			continue
		}
		name := doc.FindStyle(ev.Style).Fontname
		for _, tok := range ass.ParseTokens(ev.RawText) {
			for _, tag := range tok.Tags {
				if tag.Name == "fn" && strings.TrimSpace(tag.Args) != "" {
					name = strings.TrimSpace(tag.Args)
				}
			}
		}
		if _, warning := g.fontForTextLocked(name, ass.StripTags(ev.RawText)); warning != "" {
			warnings[ev.ID] = warning
		}
	}
	return warnings
}

// renderFallback renders real TrueType/OpenType CJK/Latin/Japanese glyphs with circular outline,
// shadow, blur, karaoke sweep & VSFilterMod extensions when libass.dll is not installed.
func (r *ASSRenderer) renderFallback(doc *ass.Document, ms int64, width, height int, dst []byte) ([]byte, error) {
	canvas := blankCanvas(dst, width, height)
	if doc != nil {
		for _, ev := range doc.Events {
			if ev.IsComment || ms < ev.StartMS || ms >= ev.EndMS || ass.StripTags(ev.RawText) == "" {
				continue
			}
			if r.glyphs == nil || !r.glyphs.RenderEventIntoCanvas(canvas, width, height, doc, ev, ms) {
				return nil, fmt.Errorf("无法渲染第 %d 条字幕的字体", ev.ID)
			}
		}
	}
	return canvas, nil
}

// MeasureText returns approximate text extents (width, height, descent, extLead) for Lua Automation 4 aegisub.text_extents().
func (r *ASSRenderer) MeasureText(st ass.Style, text string) (width, height, descent, extLead float64) {
	clean := ass.StripTags(text)
	fs := st.Fontsize
	if fs <= 0 {
		fs = 48
	}
	var w float64
	for _, ch := range []rune(clean) {
		if ch > 0x2E80 {
			w += fs * 1.0 // CJK fullwidth
		} else if ch == ' ' {
			w += fs * 0.32
		} else {
			w += fs * 0.56
		}
	}
	return w * (st.ScaleX / 100.0), fs * (st.ScaleY / 100.0), fs * 0.22, fs * 0.08
}

func (r *ASSRenderer) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.csri != nil {
		_ = r.csri.Close()
		r.csri = nil
	}
	if r.usingDLL {
		if r.assTrack != 0 {
			r.fnFreeTrack(r.assTrack)
			r.assTrack = 0
		}
		if r.assRend != 0 {
			r.fnRendererDone(r.assRend)
			r.assRend = 0
		}
		if r.assLib != 0 {
			r.fnLibraryDone(r.assLib)
			r.assLib = 0
		}
		if r.lib != nil {
			_ = r.lib.Close()
		}
		r.usingDLL = false
	}
	return nil
}
