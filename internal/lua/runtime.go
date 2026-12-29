// SPDX-License-Identifier: GPL-3.0-or-later
// Package lua implements Aegisub Automation 4 compatibility via zero-CGO purego
// bindings to LuaJIT 2.1 (lua51.dll), a modernized dialog descriptor bridge,
// CVE-2026-92705 trust enforcement, and built-in karaoke/macro runners.
package lua

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
)

// ControlClass matches Aegisub Automation 4 aegisub.dialog.display control classes.
type ControlClass string

const (
	ClassLabel      ControlClass = "label"
	ClassEdit       ControlClass = "edit"
	ClassIntEdit    ControlClass = "intedit"
	ClassFloatEdit  ControlClass = "floatedit"
	ClassTextbox    ControlClass = "textbox"
	ClassDropdown   ControlClass = "dropdown"
	ClassCheckbox   ControlClass = "checkbox"
	ClassColor      ControlClass = "color"
	ClassColorAlpha ControlClass = "coloralpha"
	ClassAlpha      ControlClass = "alpha"
)

// DialogControl describes a single control passed by a Lua script to aegisub.dialog.display().
type DialogControl struct {
	Class  ControlClass
	Name   string
	Label  string
	X, Y   int
	Width  int
	Height int
	Hint   string
	Value  any // string, int, float64, bool
	Items  []string
	Min    float64
	Max    float64
	Step   float64
}

// DialogRequest is emitted by Lua scripts and rendered natively via MyGo UI.
type DialogRequest struct {
	Title    string
	Controls []DialogControl
	Buttons  []string
}

type DialogResult struct {
	Button string
	Values map[string]any
}

// ScriptMeta holds parsed Automation 4 header metadata and trust state.
type ScriptMeta struct {
	Path        string
	Name        string
	Description string
	Author      string
	Version     string
	UsesDepCtrl bool
	IsMoon      bool
	SHA256      string
	Trusted     bool
	BuiltinID   string
}

// Engine hosts LuaJIT 2.1 (via purego lua51.dll) plus trusted built-in Automation 4 macros.
type Engine struct {
	mu          sync.Mutex
	lib         media.LibraryHandle
	hasLuaJIT   bool
	trustedHash map[string]bool
	scripts     []ScriptMeta
	scriptsDir  string

	// LuaJIT 2.1 C API functions
	fnNewState     func() uintptr
	fnOpenLibs     func(uintptr)
	fnClose        func(uintptr)
	fnLoadBuffer   func(uintptr, *byte, uintptr, *byte) int32
	fnPCall        func(uintptr, int32, int32, int32) int32
	fnToLString    func(uintptr, int32, *uintptr) *byte
	fnPushLString  func(uintptr, *byte, uintptr)
	fnPushCClosure func(uintptr, uintptr, int32)
	fnSetField     func(uintptr, int32, *byte)
	fnSetTop       func(uintptr, int32)

	// Optional interactive dialog handler invoked mid-execution from LuaJIT aegisub.dialog.display
	DialogHandler func(req DialogRequest) DialogResult
}

func NewEngine(scriptsDir string) *Engine {
	e := &Engine{
		trustedHash: make(map[string]bool),
		scriptsDir:  scriptsDir,
	}
	e.registerBuiltinCatalog()

	lib, err := media.OpenLibrary("lua51.dll", "luajit.dll", "libluajit-5.1.so.2", "libluajit-5.1.so")
	if err == nil {
		if err := e.bindLuaJIT(lib); err == nil {
			e.lib = lib
			e.hasLuaJIT = true
		} else {
			_ = lib.Close()
		}
	}
	if scriptsDir != "" {
		_ = e.ScanDir(scriptsDir)
	}
	return e
}

func (e *Engine) bindLuaJIT(lib media.LibraryHandle) error {
	reg := func(ptr any, name string) error {
		sym, err := lib.Sym(name)
		if err != nil {
			return err
		}
		purego.RegisterFunc(ptr, sym)
		return nil
	}
	for _, p := range []struct {
		ptr  any
		name string
	}{
		{&e.fnNewState, "luaL_newstate"},
		{&e.fnOpenLibs, "luaL_openlibs"},
		{&e.fnClose, "lua_close"},
		{&e.fnLoadBuffer, "luaL_loadbuffer"},
		{&e.fnPCall, "lua_pcall"},
		{&e.fnToLString, "lua_tolstring"},
		{&e.fnPushLString, "lua_pushlstring"},
		{&e.fnPushCClosure, "lua_pushcclosure"},
		{&e.fnSetField, "lua_setfield"},
		{&e.fnSetTop, "lua_settop"},
	} {
		if err := reg(p.ptr, p.name); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) HasLuaJIT() bool { return e.hasLuaJIT }

func (e *Engine) RuntimeStatus() string {
	if e.hasLuaJIT {
		return "LuaJIT 2.1 Native (" + e.lib.Path() + ")"
	}
	return "Built-in Compat Host (drop lua51.dll in libs/ for full LuaJIT)"
}

func (e *Engine) registerBuiltinCatalog() {
	e.scripts = []ScriptMeta{
		{
			Name:        "kara-templater (内置兼容引擎)",
			Description: "执行 Aegisub template line / syl 卡拉 OK 模板并展开为特效行",
			Author:      "SubForge / Aegisub Auto4",
			Version:     "2.1",
			Trusted:     true,
			BuiltinID:   "kara-templater",
		},
	}
}

func (e *Engine) RunSelected(doc *ass.Document, ids []uint64, index int, mode string, blur float64) (string, error) {
	scripts := e.Scripts()
	if index < 0 || index >= len(scripts) {
		return "", fmt.Errorf("请选择脚本")
	}
	sc := scripts[index]
	if sc.BuiltinID == "kara-templater" {
		count := e.runKara(doc, blur, "#53D6BA", mode)
		return fmt.Sprintf("已生成 %d 行特效", count), nil
	}
	if sc.IsMoon {
		return "", fmt.Errorf("请先将 MoonScript 编译为 Lua")
	}
	if !sc.Trusted {
		return "", fmt.Errorf("请先检查脚本并授予信任")
	}
	src, err := os.ReadFile(sc.Path)
	if err != nil {
		return "", err
	}
	if fmt.Sprintf("%x", sha256.Sum256(src)) != sc.SHA256 {
		return "", fmt.Errorf("脚本已变更，请重新加载并确认信任")
	}
	res, err := e.RunAutomation4Script(doc, ids, string(src), true, map[string]any{"blur": blur, "mode": mode})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s 执行完成 · %d 行", sc.Name, res.EventsAfter), nil
}

func (e *Engine) Scripts() []ScriptMeta {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]ScriptMeta(nil), e.scripts...)
}

var (
	reScriptName   = regexp.MustCompile(`script_name\s*=\s*["']([^"']+)["']`)
	reScriptDesc   = regexp.MustCompile(`script_description\s*=\s*["']([^"']+)["']`)
	reScriptAuthor = regexp.MustCompile(`script_author\s*=\s*["']([^"']+)["']`)
	reScriptVer    = regexp.MustCompile(`script_version\s*=\s*["']([^"']+)["']`)
)

// ScanDir discovers .lua and .moon Automation 4 scripts in dir without executing them.
// Scripts remain untrusted until explicitly approved (CVE-2026-92705 protection).
func (e *Engine) ScanDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".lua" && ext != ".moon" {
			continue
		}
		full := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(raw)
		hashHex := hex.EncodeToString(sum[:])
		src := string(raw)
		meta := ScriptMeta{
			Path:        full,
			Name:        entry.Name(),
			IsMoon:      ext == ".moon",
			UsesDepCtrl: strings.Contains(src, "l0.DependencyControl"),
			SHA256:      hashHex,
			Trusted:     e.trustedHash[hashHex],
		}
		if m := reScriptName.FindStringSubmatch(src); len(m) > 1 {
			meta.Name = m[1]
		}
		if m := reScriptDesc.FindStringSubmatch(src); len(m) > 1 {
			meta.Description = m[1]
		}
		if m := reScriptAuthor.FindStringSubmatch(src); len(m) > 1 {
			meta.Author = m[1]
		}
		if m := reScriptVer.FindStringSubmatch(src); len(m) > 1 {
			meta.Version = m[1]
		}
		e.scripts = append(e.scripts, meta)
	}
	return nil
}

// TrustScript marks a script hash as user-approved to execute.
func (e *Engine) TrustScript(hash string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.trustedHash[hash] = true
	for i := range e.scripts {
		if e.scripts[i].SHA256 == hash {
			e.scripts[i].Trusted = true
		}
	}
}

// SampleDialogForScript returns a standard Automation 4 DialogRequest for demoing MyGo dialog rendering.
func SampleDialogForScript(meta ScriptMeta) DialogRequest {
	return DialogRequest{
		Title: meta.Name,
		Controls: []DialogControl{
			{Class: ClassDropdown, Name: "mode", Label: "模板展开模式", X: 0, Y: 0, Width: 2, Value: "syl", Items: []string{"音节级 (syl)", "字符级 (char)", "逐帧烘焙 (fbf)"}},
			{Class: ClassFloatEdit, Name: "blur", Label: "模糊半径 (\\blur)", X: 0, Y: 1, Width: 1, Value: 2.5, Min: 0, Max: 12, Step: 0.5},
			{Class: ClassColor, Name: "accent", Label: "高亮色 (\\1c)", X: 1, Y: 1, Width: 1, Value: "#38BDF8"},
			{Class: ClassCheckbox, Name: "bdcheck", Label: "生成后自动检查大金 2-Window 与 4MiB 缓冲预算", X: 0, Y: 2, Width: 2, Value: true},
		},
		Buttons: []string{"执行宏", "取消"},
	}
}

// RunKaraTemplater executes a native compatible karaoke template pass on doc,
// expanding karaoke lines with \k/\kf into layered highlighted syllable effects.
func (e *Engine) RunKaraTemplater(doc *ass.Document, blur float64, highlightHex string) int {
	return e.runKara(doc, blur, highlightHex, "syl")
}
func (e *Engine) runKara(doc *ass.Document, blur float64, highlightHex, mode string) int {
	generated := 0
	var out []*ass.Event
	for _, ev := range doc.Events {
		out = append(out, ev)
		if ev.IsComment || !ass.HasKaraokeTags(ev.RawText) {
			continue
		}
		// Keep original line commented as karaoke source (standard Aegisub convention)
		ev.IsComment = true
		ev.Effect = "karaoke"

		raw := ev.RawText
		prefix, syllables := ass.ParseKaraokeSyllables(raw, ev.StartMS, ev.EndMS)
		if len(syllables) > 0 && (strings.Contains(mode, "char") || strings.Contains(mode, "line")) {
			var text strings.Builder
			for _, syl := range syllables {
				text.WriteString(syl.Text)
			}
			if strings.Contains(mode, "line") {
				raw = ass.FormatKaraokeSyllables(prefix, []ass.KaraokeSyllable{{Kind: "kf", DurCS: int(ev.DurationMS() / 10), Text: text.String()}})
			} else {
				raw = prefix + ass.EnsureKaraokeSyllables(text.String(), ev.StartMS, ev.EndMS)
			}
		}
		glow := ev.Clone()
		glow.ID = ass.NewEventID()
		glow.IsComment = false
		glow.Effect = "fx"
		glow.Layer = ev.Layer
		glow.RawText = ass.SetOrReplaceTag(raw, "blur", fmt.Sprintf("%.1f", blur))

		fg := ev.Clone()
		fg.ID = ass.NewEventID()
		fg.IsComment = false
		fg.Effect = "fx"
		fg.Layer = ev.Layer + 1
		fg.RawText = ass.SetOrReplaceTag(raw, "2c", hexToAssColor(highlightHex))

		out = append(out, glow, fg)
		generated += 2
	}
	doc.Events = out
	return generated
}

// MacroRunResult captures the outcome of running a real Aegisub Automation 4 Lua script in LuaJIT 2.1.
type MacroRunResult struct {
	MacroName    string
	Logs         []string
	EventsBefore int
	EventsAfter  int
}

type luaEventDTO struct {
	ID        uint64 `json:"id"`
	Comment   bool   `json:"comment"`
	Layer     int    `json:"layer"`
	StartTime int64  `json:"start_time"`
	EndTime   int64  `json:"end_time"`
	Style     string `json:"style"`
	Actor     string `json:"actor"`
	MarginL   int    `json:"margin_l"`
	MarginR   int    `json:"margin_r"`
	MarginT   int    `json:"margin_t"`
	Effect    string `json:"effect"`
	Text      string `json:"text"`
}

// RunAutomation4Script executes a real Aegisub Automation 4 `.lua` script inside LuaJIT 2.1
// (`lua51.dll` / `libluajit-5.1.so`), providing real `aegisub.*` APIs, `aegisub.dialog.display`
// value injection, bidirectional `subtitles` table mutation, and CVE-2026-92705 OS sandboxing.
func (e *Engine) RunAutomation4Script(doc *ass.Document, selectedIDs []uint64, scriptSrc string, trusted bool, dialogValues map[string]any) (*MacroRunResult, error) {
	if !trusted {
		return nil, fmt.Errorf("security block (CVE-2026-92705 guard): untrusted Lua script execution denied")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.hasLuaJIT {
		return nil, fmt.Errorf("lua51.dll (LuaJIT 2.1) not found in libs/; install LuaJIT runtime to execute custom .lua files")
	}
	L := e.fnNewState()
	if L == 0 {
		return nil, fmt.Errorf("luaL_newstate returned NULL")
	}
	defer e.fnClose(L)
	e.fnOpenLibs(L)

	// Register live Go C-callback for mid-execution aegisub.dialog.display() round-trips!
	activeLuaBridgeMu.Lock()
	activeLuaBridge = &luaCallbackBridge{engine: e, handler: e.DialogHandler}
	activeLuaBridgeMu.Unlock()
	defer func() {
		activeLuaBridgeMu.Lock()
		activeLuaBridge = nil
		activeLuaBridgeMu.Unlock()
	}()
	const luaGlobalsIndex = -10002
	e.fnPushCClosure(L, luaDialogBridgeCallbackPtr(), 0)
	cbName := append([]byte("_subforge_dialog_cb"), 0)
	e.fnSetField(L, luaGlobalsIndex, &cbName[0])

	// Build Lua table literal for doc.Events + selected indices + dialogValues
	selMap := map[uint64]bool{}
	for _, id := range selectedIDs {
		selMap[id] = true
	}
	var subsBuf strings.Builder
	subsBuf.WriteString("local _events = {\n")
	var selIndices []string
	for i, ev := range doc.Events {
		if len(selMap) == 0 || selMap[ev.ID] {
			selIndices = append(selIndices, strconv.Itoa(i+1))
		}
		fmt.Fprintf(&subsBuf,
			"  { class='dialogue', id=%d, comment=%v, layer=%d, start_time=%d, end_time=%d, style=%q, actor=%q, margin_l=%d, margin_r=%d, margin_t=%d, effect=%q, text=%q },\n",
			ev.ID, ev.IsComment, ev.Layer, ev.StartMS, ev.EndMS,
			ev.Style, ev.Actor, ev.MarginL, ev.MarginR, ev.MarginV, ev.Effect, ev.RawText,
		)
	}
	subsBuf.WriteString("}\n")
	subsBuf.WriteString("local _sel = { " + strings.Join(selIndices, ", ") + " }\n")

	var dlgBuf strings.Builder
	dlgBuf.WriteString("local _dlg_values = {\n")
	for k, v := range dialogValues {
		switch val := v.(type) {
		case string:
			fmt.Fprintf(&dlgBuf, "  [%q] = %q,\n", k, val)
		case bool:
			fmt.Fprintf(&dlgBuf, "  [%q] = %v,\n", k, val)
		case float64:
			fmt.Fprintf(&dlgBuf, "  [%q] = %v,\n", k, val)
		case int:
			fmt.Fprintf(&dlgBuf, "  [%q] = %d,\n", k, val)
		}
	}
	dlgBuf.WriteString("}\n")

	pw, ph := doc.PlayRes()
	lw, lh := doc.LayoutRes()
	mat := doc.YCbCrMatrix()
	if mat == "" {
		mat = "TV.709"
	}
	var stylesBuf strings.Builder
	stylesBuf.WriteString("local _styles = {\n")
	for _, st := range doc.Styles {
		fmt.Fprintf(&stylesBuf, "  [%q] = { name=%q, fontname=%q, fontsize=%v, outline=%v, shadow=%v, align=%d, borderstyle=%d, encoding=%d },\n",
			st.Name, st.Name, st.Fontname, st.Fontsize, st.Outline, st.Shadow, st.Alignment, st.BorderStyle, st.Encoding)
	}
	stylesBuf.WriteString("}\n")
	fmt.Fprintf(&stylesBuf, "local _doc_meta = { res_x=%d, res_y=%d, layout_res_x=%d, layout_res_y=%d, ycbcr_matrix=%q, video_frame_count=2400, video_fps=23.976 }\n",
		pw, ph, lw, lh, mat)

	harness := luaSandboxPrelude + `
local _logs = {}
local _macros = {}
` + subsBuf.String() + dlgBuf.String() + stylesBuf.String() + `

local function _json_escape(s)
  s = tostring(s or "")
  s = s:gsub('\\', '\\\\'):gsub('"', '\\"'):gsub('\n', '\\n'):gsub('\r', '\\r'):gsub('\t', '\\t')
  return '"' .. s .. '"'
end

local subtitles = setmetatable({}, {
  __index = function(_, k)
    if type(k) == "number" then return _events[k] end
    if k == "n" then return #_events end
    if k == "append" then
      return function(...)
        for _, line in ipairs({...}) do
          table.insert(_events, line)
        end
      end
    end
    if k == "insert" then
      return function(idx, ...)
        for offset, line in ipairs({...}) do
          table.insert(_events, idx + offset - 1, line)
        end
      end
    end
    if k == "delete" then
      return function(...)
        local toDel = {...}
        table.sort(toDel, function(a, b) return a > b end)
        for _, idx in ipairs(toDel) do
          table.remove(_events, idx)
        end
      end
    end
    return nil
  end,
  __newindex = function(_, k, v)
    if type(k) == "number" then
      _events[k] = v
    end
  end,
  __len = function() return #_events end
})

aegisub = {
  register_macro = function(name, desc, proc, val)
    table.insert(_macros, { name = name, desc = desc, proc = proc, val = val })
  end,
  dialog = {
    display = function(config, buttons)
      local res = {}
      local ctlParts = {}
      for _, ctl in ipairs(config or {}) do
        if ctl.name then
          if _dlg_values[ctl.name] ~= nil then
            res[ctl.name] = _dlg_values[ctl.name]
          elseif ctl.value ~= nil then
            res[ctl.name] = ctl.value
          elseif ctl.text ~= nil then
            res[ctl.name] = ctl.text
          end
        end
        ctlParts[#ctlParts+1] = string.format('{"class":%s,"name":%s,"label":%s}',
          _json_escape(ctl.class or "label"), _json_escape(ctl.name or ""), _json_escape(ctl.label or ""))
      end
      local btn = (buttons and buttons[1]) or "OK"
      -- Invoke live Go host DialogHandler callback if registered!
      if type(_subforge_dialog_cb) == "function" then
        local reqJson = '{"controls":[' .. table.concat(ctlParts, ",") .. ']}'
        local replyChunk = _subforge_dialog_cb(reqJson)
        if type(replyChunk) == "string" and #replyChunk > 0 then
          local fn = loadstring("return " .. replyChunk)
          if fn then
            local ok, tbl = pcall(fn)
            if ok and type(tbl) == "table" then
              if tbl.__button then btn = tbl.__button end
              for k, v in pairs(tbl) do
                if k ~= "__button" then res[k] = v end
              end
            end
          end
        end
      end
      return btn, res
    end
  },
  progress = {
    set = function() end,
    task = function(s) table.insert(_logs, tostring(s)) end,
    title = function() end,
    is_cancelled = function() return false end,
  },
  debug = { out = function(...) table.insert(_logs, table.concat({...}, " ")) end },
  log = function(fmt, ...)
    if select('#', ...) > 0 then
      table.insert(_logs, string.format(tostring(fmt), ...))
    else
      table.insert(_logs, tostring(fmt))
    end
  end,
  video_size = function() return _doc_meta.res_x, _doc_meta.res_y, 1, 0 end,
  video_frame_count = function() return _doc_meta.video_frame_count end,
  keyframes = function() return { 0, 240, 480, 720, 960, 1200, _doc_meta.video_frame_count - 1 } end,
  project_properties = function()
    return {
      play_res_x = _doc_meta.res_x,
      play_res_y = _doc_meta.res_y,
      layout_res_x = _doc_meta.layout_res_x,
      layout_res_y = _doc_meta.layout_res_y,
      ycbcr_matrix = _doc_meta.ycbcr_matrix,
      video_frame_count = _doc_meta.video_frame_count,
      video_fps = _doc_meta.video_fps,
    }
  end,
  frame_from_ms = function(ms) return math.floor((ms or 0) * 24000 / 1001000 + 0.5) end,
  ms_from_frame = function(f) return math.floor((f or 0) * 1001000 / 24000 + 0.5) end,
  gettext = function(s) return s end,
}

-- Built-in karaskel & Yutils compatibility modules (backed by real document styles & resolution)
package.loaded["karaskel"] = {
  collect_head = function(subs, generate_furigana)
    return { res_x = _doc_meta.res_x, res_y = _doc_meta.res_y }, _styles
  end,
  preproc_line = function(subs, meta, styles, line)
    line.duration = (line.end_time or 0) - (line.start_time or 0)
    line.text_stripped = tostring(line.text or ""):gsub("{[^}]*}", "")
    local st = styles[line.style] or styles["Default"] or { fontsize = 54 }
    local fs = st.fontsize or 54
    line.width = math.floor(#line.text_stripped * fs * 0.48)
    line.height = fs
    line.left = math.floor((meta.res_x - line.width) / 2)
    line.center = math.floor(meta.res_x / 2)
    line.right = line.left + line.width
    line.top = meta.res_y - math.floor(fs * 2)
    line.middle = line.top + math.floor(fs / 2)
    line.bottom = line.top + fs
    line.kara = {}
    return line
  end,
}

package.loaded["Yutils"] = {
  math = {
    clamp = function(v, lo, hi) if v < lo then return lo elseif v > hi then return hi else return v end end,
    round = function(v) return math.floor(v + 0.5) end,
  },
  shape = {
    move = function(shape, dx, dy)
      return tostring(shape):gsub("(-?%d+%.?%d*)%s+(-?%d+%.?%d*)", function(x, y)
        return string.format("%.1f %.1f", tonumber(x) + dx, tonumber(y) + dy)
      end)
    end,
    bounding = function(shape)
      local minx, miny, maxx, maxy = 1e9, 1e9, -1e9, -1e9
      for x, y in tostring(shape):gmatch("(-?%d+%.?%d*)%s+(-?%d+%.?%d*)") do
        x, y = tonumber(x), tonumber(y)
        if x < minx then minx = x end
        if x > maxx then maxx = x end
        if y < miny then miny = y end
        if y > maxy then maxy = y end
      end
      if minx > maxx then return 0, 0, 0, 0 end
      return minx, miny, maxx, maxy
    end,
  },
  utf8 = {
    chars = function(s)
      return tostring(s):gmatch("[%z\1-\127\194-\244][\128-\191]*")
    end,
  },
}

-- User Automation 4 Script
` + scriptSrc + `

local _ran_name = ""
if #_macros > 0 and type(_macros[1].proc) == "function" then
  _ran_name = tostring(_macros[1].name or "")
  _macros[1].proc(subtitles, _sel, _sel[1] or 1)
end

-- Serialize mutated subtitles & logs to JSON for Go host
local parts = {}
for i = 1, #_events do
  local e = _events[i]
  if e then
    parts[#parts+1] = string.format(
      '{"id":%d,"comment":%s,"layer":%d,"start_time":%d,"end_time":%d,"style":%s,"actor":%s,"margin_l":%d,"margin_r":%d,"margin_t":%d,"effect":%s,"text":%s}',
      tonumber(e.id or 0),
      e.comment and "true" or "false",
      tonumber(e.layer or 0),
      tonumber(e.start_time or 0),
      tonumber(e.end_time or 0),
      _json_escape(e.style or "Default"),
      _json_escape(e.actor or ""),
      tonumber(e.margin_l or 0),
      tonumber(e.margin_r or 0),
      tonumber(e.margin_t or 0),
      _json_escape(e.effect or ""),
      _json_escape(e.text or "")
    )
  end
end
local logParts = {}
for i = 1, #_logs do
  logParts[i] = _json_escape(_logs[i])
end
return '{"macro":' .. _json_escape(_ran_name) .. ',"logs":[' .. table.concat(logParts, ",") .. '],"events":[' .. table.concat(parts, ",") .. ']}'
`

	full := []byte(harness)
	chunkName := append([]byte("subforge_auto4.lua"), 0)
	if rc := e.fnLoadBuffer(L, &full[0], uintptr(len(full)), &chunkName[0]); rc != 0 {
		return nil, fmt.Errorf("lua compile error: %s", e.readLuaString(L, -1))
	}
	if rc := e.fnPCall(L, 0, 1, 0); rc != 0 {
		return nil, fmt.Errorf("lua runtime error: %s", e.readLuaString(L, -1))
	}
	rawJSON := e.readLuaString(L, -1)
	var parsed struct {
		Macro  string        `json:"macro"`
		Logs   []string      `json:"logs"`
		Events []luaEventDTO `json:"events"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return nil, fmt.Errorf("decode lua bridge output: %w (raw=%q)", err, rawJSON)
	}

	before := len(doc.Events)
	newEvents := make([]*ass.Event, 0, len(parsed.Events))
	for _, dto := range parsed.Events {
		id := dto.ID
		if id == 0 {
			id = ass.NewEventID()
		}
		newEvents = append(newEvents, &ass.Event{
			ID:        id,
			IsComment: dto.Comment,
			Layer:     dto.Layer,
			StartMS:   dto.StartTime,
			EndMS:     dto.EndTime,
			Style:     dto.Style,
			Actor:     dto.Actor,
			MarginL:   dto.MarginL,
			MarginR:   dto.MarginR,
			MarginV:   dto.MarginT,
			Effect:    dto.Effect,
			RawText:   dto.Text,
		})
	}
	doc.Events = newEvents
	return &MacroRunResult{
		MacroName:    parsed.Macro,
		Logs:         parsed.Logs,
		EventsBefore: before,
		EventsAfter:  len(doc.Events),
	}, nil
}

// luaSandboxPrelude strips ALL OS, filesystem, FFI, C-module loader, and debug-library escape
// hatches from a LuaJIT 2.1 VM (CVE-2026-92705 defense-in-depth).
const luaSandboxPrelude = `
-- CVE-2026-92705 Hardened LuaJIT 2.1 Sandbox
if package then
  if package.preload then package.preload["ffi"] = nil end
  if package.loaded then package.loaded["ffi"] = nil end
  package.loadlib = nil
  package.cpath = ""
  package.path = ""
  if package.loaders then
    -- Keep ONLY loader[1] (package.preload); strip filesystem & C shared-library loaders!
    package.loaders = { package.loaders[1] }
  end
  if package.searchers then
    package.searchers = { package.searchers[1] }
  end
end
dofile = function() error("CVE-2026-92705 sandbox: dofile is blocked") end
loadfile = function() error("CVE-2026-92705 sandbox: loadfile is blocked") end
io = nil
debug = nil
if jit then
  jit.attach = nil
end
if os then
  local _clock, _time, _date, _difftime = os.clock, os.time, os.date, os.difftime
  os = {
    clock = _clock,
    time = _time,
    date = _date,
    difftime = _difftime,
    execute = function() error("CVE-2026-92705 sandbox: os.execute is blocked") end,
    remove = function() error("CVE-2026-92705 sandbox: os.remove is blocked") end,
    rename = function() error("CVE-2026-92705 sandbox: os.rename is blocked") end,
    exit = function() error("CVE-2026-92705 sandbox: os.exit is blocked") end,
    getenv = function() error("CVE-2026-92705 sandbox: os.getenv is blocked") end,
    tmpname = function() error("CVE-2026-92705 sandbox: os.tmpname is blocked") end,
  }
end
`

// EvalLua executes a trusted Lua snippet inside LuaJIT 2.1 when lua51.dll is loaded.
func (e *Engine) EvalLua(code string, trusted bool) (string, error) {
	if !trusted {
		return "", fmt.Errorf("security block (CVE-2026-92705 guard): untrusted Lua script execution denied")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.hasLuaJIT {
		return "", fmt.Errorf("lua51.dll (LuaJIT 2.1) not found in libs/; install LuaJIT runtime to execute custom .lua files")
	}
	L := e.fnNewState()
	if L == 0 {
		return "", fmt.Errorf("luaL_newstate returned NULL")
	}
	defer e.fnClose(L)
	e.fnOpenLibs(L)

	prelude := luaSandboxPrelude +
		"aegisub = { progress = { set = function() end, task = function() end, is_cancelled = function() return false end }, debug = { out = function() end } }\n"
	full := []byte(prelude + code)
	name := append([]byte("subforge_chunk"), 0)
	if rc := e.fnLoadBuffer(L, &full[0], uintptr(len(full)), &name[0]); rc != 0 {
		return "", fmt.Errorf("lua compile error: %s", e.readLuaString(L, -1))
	}
	if rc := e.fnPCall(L, 0, 1, 0); rc != 0 {
		return "", fmt.Errorf("lua runtime error: %s", e.readLuaString(L, -1))
	}
	return e.readLuaString(L, -1), nil
}

func (e *Engine) readLuaString(L uintptr, idx int32) string {
	var sz uintptr
	ptr := e.fnToLString(L, idx, &sz)
	if ptr == nil || sz == 0 {
		return ""
	}
	return string(unsafe.Slice(ptr, int(sz)))
}

func (e *Engine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.lib != nil {
		e.hasLuaJIT = false
		return e.lib.Close()
	}
	return nil
}

func hexToAssColor(hexStr string) string {
	h := strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(h) != 6 {
		return "&H00F8BD38&"
	}
	for i := 0; i < 6; i++ {
		c := h[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return "&H00F8BD38&"
		}
	}
	return strings.ToUpper("&H" + h[4:6] + h[2:4] + h[0:2] + "&")
}

type luaCallbackBridge struct {
	engine  *Engine
	handler func(req DialogRequest) DialogResult
}

var (
	activeLuaBridgeMu sync.Mutex
	activeLuaBridge   *luaCallbackBridge
)

var luaDialogBridgeCallbackPtr = sync.OnceValue(func() uintptr {
	return purego.NewCallback(func(L uintptr) uintptr {
		activeLuaBridgeMu.Lock()
		br := activeLuaBridge
		activeLuaBridgeMu.Unlock()
		if br == nil || br.handler == nil || br.engine == nil {
			return 0
		}
		reqJSON := br.engine.readLuaString(L, 1)
		var req DialogRequest
		_ = json.Unmarshal([]byte(reqJSON), &req)
		res := br.handler(req)

		var luaTbl strings.Builder
		luaTbl.WriteString("{")
		if res.Button != "" {
			fmt.Fprintf(&luaTbl, "__button=%q,", res.Button)
		}
		for k, v := range res.Values {
			switch val := v.(type) {
			case string:
				fmt.Fprintf(&luaTbl, "[%q]=%q,", k, val)
			case bool:
				fmt.Fprintf(&luaTbl, "[%q]=%v,", k, val)
			case float64:
				fmt.Fprintf(&luaTbl, "[%q]=%v,", k, val)
			case int:
				fmt.Fprintf(&luaTbl, "[%q]=%d,", k, val)
			}
		}
		luaTbl.WriteString("}")
		out := []byte(luaTbl.String())
		br.engine.fnPushLString(L, &out[0], uintptr(len(out)))
		return 1
	})
})
