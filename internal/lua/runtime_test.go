// SPDX-License-Identifier: GPL-3.0-or-later
package lua_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/lua"
)

func TestLuaSecurityAndKaraTemplater(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "custom_fx.lua")
	src := `
script_name = "Test Macro"
script_description = "Adds blur"
script_author = "Fansub"
script_version = "1.0"
`
	if err := os.WriteFile(scriptPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	eng := lua.NewEngine(dir)
	defer eng.Close()

	// Untrusted script execution must be blocked (CVE-2026-92705)
	if _, err := eng.EvalLua("return 'hi'", false); err == nil {
		t.Fatal("expected CVE-2026-92705 guard to reject untrusted execution")
	}

	// Verify ScanDir parsed script metadata without trusting it automatically
	foundCustom := false
	for _, sc := range eng.Scripts() {
		if sc.Name == "Test Macro" {
			foundCustom = true
			if sc.Trusted {
				t.Fatal("external script must default to untrusted")
			}
			eng.TrustScript(sc.SHA256)
		}
	}
	if !foundCustom {
		t.Fatal("expected ScanDir to discover custom_fx.lua")
	}

	// Verify KaraTemplater expands karaoke lines
	doc := ass.SampleDocument()
	gen := eng.RunKaraTemplater(doc, 2.5, "#38BDF8")
	if gen == 0 {
		t.Fatal("expected KaraTemplater to generate FX lines for sample karaoke event")
	}
}

func TestRealLuaJITAutomation4ExecutionAndSandbox(t *testing.T) {
	eng := lua.NewEngine(t.TempDir())
	defer eng.Close()
	if !eng.HasLuaJIT() {
		t.Skip("libluajit-5.1 not installed on host")
	}

	doc := ass.NewDocument(1920, 1080)
	doc.Events = []*ass.Event{
		{ID: ass.NewEventID(), StartMS: 1000, EndMS: 3000, Style: "Default", RawText: "第一行对白"},
		{ID: ass.NewEventID(), StartMS: 3500, EndMS: 5500, Style: "Default", RawText: "第二行对白"},
	}

	// Real Aegisub Automation 4 Lua script using aegisub.register_macro, aegisub.dialog.display,
	// mutating subtitles[i].text, and calling subtitles.append(...)!
	auto4Script := `
script_name = "Real SubForge Glow & Append"
script_description = "Real LuaJIT 2.1 Automation 4 verification"
script_version = "1.0"

function run_macro(subs, sel, active)
  local btn, res = aegisub.dialog.display({
    { class = "floatedit", name = "blur", value = 1.5 },
    { class = "edit", name = "prefix", value = "[FX]" }
  }, {"Apply", "Cancel"})

  aegisub.log("LuaJIT running with blur=%.1f prefix=%s", res.blur, res.prefix)
  for _, i in ipairs(sel) do
    local line = subs[i]
    line.text = string.format("{\\blur%.1f}%s %s", res.blur, res.prefix, line.text)
    subs[i] = line
  end

  local extra = {
    id = 0, comment = false, layer = 2,
    start_time = 6000, end_time = 8000,
    style = "Default", actor = "LuaJIT",
    effect = "auto4", text = "由真实 LuaJIT 2.1 脚本追加"
  }
  subs.append(extra)
end

aegisub.register_macro(script_name, script_description, run_macro)
`

	res, err := eng.RunAutomation4Script(doc, nil, auto4Script, true, map[string]any{
		"blur":   3.5,
		"prefix": "[LuaJIT]",
	})
	if err != nil {
		t.Fatalf("RunAutomation4Script failed in real LuaJIT: %v", err)
	}
	t.Logf("LuaJIT macro=%q before=%d after=%d logs=%v", res.MacroName, res.EventsBefore, res.EventsAfter, res.Logs)
	if res.EventsAfter != 3 {
		t.Fatalf("expected 3 events after LuaJIT append, got %d", res.EventsAfter)
	}
	if !strings.Contains(doc.Events[0].RawText, `{\blur3.5}[LuaJIT] 第一行对白`) {
		t.Fatalf("expected LuaJIT mutation on event 0, got %q", doc.Events[0].RawText)
	}
	if doc.Events[2].Actor != "LuaJIT" || !strings.Contains(doc.Events[2].RawText, "LuaJIT 2.1") {
		t.Fatalf("expected appended event from LuaJIT, got %+v", doc.Events[2])
	}

	// Verify CVE-2026-92705 sandbox genuinely blocks os.execute & io.popen inside LuaJIT!
	malicious := `
aegisub.register_macro("Evil", "", function(subs, sel)
  os.execute("echo pwned")
end)
`
	if _, err := eng.RunAutomation4Script(doc, nil, malicious, true, nil); err == nil || !strings.Contains(err.Error(), "CVE-2026-92705") {
		t.Fatalf("expected LuaJIT sandbox to block os.execute, got err=%v", err)
	}
}

func TestLuaJITLiveDialogCallbackAndKaraskelYutils(t *testing.T) {
	eng := lua.NewEngine(t.TempDir())
	defer eng.Close()
	if !eng.HasLuaJIT() {
		t.Skip("libluajit-5.1 not installed on host")
	}

	callbackInvoked := false
	eng.DialogHandler = func(req lua.DialogRequest) lua.DialogResult {
		callbackInvoked = true
		return lua.DialogResult{
			Button: "GoLiveOK",
			Values: map[string]any{"tag": "LiveFromGoCallback"},
		}
	}

	doc := ass.NewDocument(1920, 1080)
	doc.Events = []*ass.Event{
		{ID: ass.NewEventID(), StartMS: 1000, EndMS: 3000, Style: "Default", RawText: "星海字幕"},
	}

	script := `
local karaskel = require("karaskel")
local Yutils = require("Yutils")

aegisub.register_macro("Karaskel + Live Dialog", "", function(subs, sel)
  local meta, styles = karaskel.collect_head(subs, false)
  local btn, res = aegisub.dialog.display({{ class="edit", name="tag", label="标签" }}, {"OK"})
  local line = subs[1]
  karaskel.preproc_line(subs, meta, styles, line)
  local moved = Yutils.shape.move("m 0 0 l 10 10", 5, 5)
  line.text = string.format("[%s:%s:cx=%d:shape=%s] %s", btn, res.tag, line.center, moved, line.text)
  subs[1] = line
end)
`
	if _, err := eng.RunAutomation4Script(doc, nil, script, true, nil); err != nil {
		t.Fatalf("RunAutomation4Script(karaskel+callback) failed: %v", err)
	}
	if !callbackInvoked {
		t.Fatalf("expected live Go DialogHandler callback to be invoked mid-execution from LuaJIT")
	}
	if !strings.Contains(doc.Events[0].RawText, "[GoLiveOK:LiveFromGoCallback:cx=960:shape=m 5.0 5.0 l 15.0 15.0]") {
		t.Fatalf("unexpected LuaJIT output: %q", doc.Events[0].RawText)
	}
}

func TestSelectedScriptAndGranularity(t *testing.T) {
	dir := t.TempDir()
	src, err := os.ReadFile("../../scripts/trim.lua")
	if os.Getenv("SUBFORGE_NATIVE") != "" {
		src, err = os.ReadFile("scripts/trim.lua")
	}
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "trim.lua")
	if err := os.WriteFile(path, src, 0644); err != nil {
		t.Fatal(err)
	}
	e := lua.NewEngine(dir)
	defer e.Close()
	var results []string
	for _, mode := range []string{"syl", "char", "line"} {
		d := ass.NewDocument(1920, 1080)
		d.Events = []*ass.Event{{ID: 1, StartMS: 100, EndMS: 2100, RawText: "{\\kf40}星海{\\kf160}上空"}}
		if _, err := e.RunSelected(d, []uint64{1}, 0, mode, 2); err != nil {
			t.Fatal(err)
		}
		results = append(results, d.Events[2].RawText)
	}
	if results[0] == results[1] || results[1] == results[2] || results[0] == results[2] {
		t.Fatal("粒度未生效", results)
	}
	if !e.HasLuaJIT() {
		return
	}
	d := ass.SampleDocument()
	d.Events[0].RawText = "  校对  "
	e.TrustScript(e.Scripts()[1].SHA256)
	if _, err := e.RunSelected(d, []uint64{d.Events[0].ID}, 1, "syl", 2); err != nil || d.Events[0].RawText != "校对" {
		t.Fatal("无法执行所选脚本", err, d.Events[0].RawText)
	}
}
