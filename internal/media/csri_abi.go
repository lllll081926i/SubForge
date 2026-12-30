// SPDX-License-Identifier: GPL-3.0-or-later
package media

import (
	"strings"
	"sync"

	"github.com/ebitengine/purego"

	"github.com/subforge/subforge/internal/ass"
)

// VSFilterMod r5.2.6 的 CSRI 仅接受 BGR、BGRX 及 YUV。
const csriBGRX = 0x102

type csriFmt struct {
	Pixfmt uint32
	Width  uint32
	Height uint32
}

type csriFrame struct {
	Pixfmt  uint32
	Planes  [4]*byte
	Strides [4]int
}

// CSRIRenderer dynamically binds an external Windows CSRI plugin (e.g. csri/VSFilterMod.dll)
// via zero-CGO purego when present, exposing csri_open_mem / csri_request_fmt / csri_render.
type CSRIRenderer struct {
	mu           sync.Mutex
	lib          LibraryHandle
	loaded       bool
	renderer     uintptr
	inst         uintptr
	cachedDocFP  uint64
	cachedW      int
	cachedH      int
	fnDefault    func() uintptr
	fnOpenMem    func(uintptr, *byte, uintptr, uintptr) uintptr
	fnRequestFmt func(uintptr, *csriFmt) int32
	fnRender     func(uintptr, *csriFrame, float64)
	fnClose      func(uintptr)
}

// NewCSRIRenderer probes csri/VSFilterMod.dll (and xy-VSFilter.dll) via purego.
// Never fails if no external CSRI DLL is present; IsLoaded() returns false cleanly.
func NewCSRIRenderer() *CSRIRenderer {
	c := &CSRIRenderer{}
	lib, err := OpenLibrary("VSFilterMod.dll", "vsfiltermod64.dll", "VSFilterMod64.dll", "xy-VSFilter.dll")
	if err != nil {
		return c
	}
	reg := func(fptr any, name string) error {
		sym, serr := lib.Sym(name)
		if serr != nil {
			return serr
		}
		purego.RegisterFunc(fptr, sym)
		return nil
	}
	if err := reg(&c.fnDefault, "csri_renderer_default"); err != nil {
		_ = lib.Close()
		return c
	}
	if err := reg(&c.fnOpenMem, "csri_open_mem"); err != nil {
		_ = lib.Close()
		return c
	}
	if err := reg(&c.fnRequestFmt, "csri_request_fmt"); err != nil {
		_ = lib.Close()
		return c
	}
	if err := reg(&c.fnRender, "csri_render"); err != nil {
		_ = lib.Close()
		return c
	}
	if err := reg(&c.fnClose, "csri_close"); err != nil {
		_ = lib.Close()
		return c
	}
	c.renderer = c.fnDefault()
	if c.renderer == 0 {
		_ = lib.Close()
		return c
	}
	c.lib = lib
	c.loaded = true
	return c
}

func (c *CSRIRenderer) IsLoaded() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loaded
}

func (c *CSRIRenderer) LibraryPath() string {
	if c == nil || c.lib == nil {
		return ""
	}
	return c.lib.Path()
}

// RenderCanvasRGBA renders doc at timestamp ms using the loaded external CSRI DLL (VSFilterMod.dll).
func (c *CSRIRenderer) RenderCanvasRGBA(doc *ass.Document, ms int64, width, height int) ([]byte, bool) {
	if c == nil || doc == nil || width <= 0 || height <= 0 {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded || c.renderer == 0 {
		return nil, false
	}

	fp := docFingerprint(doc)
	if c.inst == 0 || fp != c.cachedDocFP || width != c.cachedW || height != c.cachedH {
		if c.inst != 0 {
			c.fnClose(c.inst)
			c.inst = 0
		}
		raw := []byte("\xef\xbb\xbf" + strings.TrimPrefix(doc.RenderText(), "\xef\xbb\xbf"))
		if len(raw) == 0 {
			return nil, false
		}
		c.inst = c.fnOpenMem(c.renderer, &raw[0], uintptr(len(raw)), 0)
		if c.inst == 0 {
			return nil, false
		}
		fmtReq := csriFmt{Pixfmt: csriBGRX, Width: uint32(width), Height: uint32(height)}
		if c.fnRequestFmt(c.inst, &fmtReq) != 0 {
			c.fnClose(c.inst)
			c.inst = 0
			return nil, false
		}
		c.cachedDocFP = fp
		c.cachedW = width
		c.cachedH = height
	}

	// 两次在黑白背景上合成，从色差还原独立透明通道。
	draw := func(bg byte) []byte {
		buf := make([]byte, width*height*4)
		if bg != 0 {
			for i := range buf {
				buf[i] = bg
			}
		}
		frame := csriFrame{Pixfmt: csriBGRX}
		frame.Planes[0] = &buf[0]
		frame.Strides[0] = width * 4
		c.fnRender(c.inst, &frame, float64(ms)/1000)
		return buf
	}
	canvas, white := draw(0), draw(255)
	for i := 0; i < len(canvas); i += 4 {
		a := 255 - max(0, int(white[i+1])-int(canvas[i+1]))
		if a == 0 {
			continue
		}
		straight := func(v byte) byte { return byte(min(255, (int(v)*255+a/2)/a)) }
		canvas[i], canvas[i+1], canvas[i+2], canvas[i+3] = straight(canvas[i+2]), straight(canvas[i+1]), straight(canvas[i]), byte(a)
	}
	return canvas, true
}

func (c *CSRIRenderer) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inst != 0 && c.fnClose != nil {
		c.fnClose(c.inst)
		c.inst = 0
	}
	if c.lib != nil {
		_ = c.lib.Close()
		c.lib = nil
	}
	c.loaded = false
	return nil
}
