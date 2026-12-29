// SPDX-License-Identifier: GPL-3.0-or-later
package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/lua"
	"github.com/subforge/subforge/internal/mcp"
)

func TestMCPSecurityHardeningGuards(t *testing.T) {
	srv := mcp.NewServer(ass.SampleDocument(), t.TempDir(), t.TempDir())
	defer srv.Close()
	handler := srv.HTTPHandler()

	// 1. Cross-origin CSRF Origin block
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7410/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Host = "127.0.0.1:7410"
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin Origin, got %d", rr.Code)
	}

	// 2. DNS-rebinding Host block
	req2 := httptest.NewRequest(http.MethodPost, "http://rebind.attacker.test:7410/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"ping"}`))
	req2.Host = "rebind.attacker.test:7410"
	req2.Header.Set("Content-Type", "application/json")
	rr2 := httptest.NewRecorder()
	handler.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback Host, got %d", rr2.Code)
	}

	// 3. Non-JSON Content-Type CSRF block
	req3 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7410/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":3,"method":"ping"}`))
	req3.Host = "127.0.0.1:7410"
	req3.Header.Set("Content-Type", "text/plain")
	rr3 := httptest.NewRecorder()
	handler.ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for text/plain Content-Type, got %d", rr3.Code)
	}

	// 4. Signed int overflow guard in subforge_get_document (Offset + Limit must never panic)
	res, err := srv.CallTool(context.Background(), "subforge_get_document", json.RawMessage(`{"offset":1,"limit":9223372036854775807}`))
	if err != nil {
		t.Fatalf("subforge_get_document overflow test failed: %v", err)
	}
	if res == nil {
		t.Fatalf("expected non-nil result")
	}

	// 5. Path traversal guard in subforge_export_scenarist_sup base_name
	args, err := json.Marshal(map[string]string{"out_dir": t.TempDir(), "base_name": "../../escape"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = srv.CallTool(context.Background(), "subforge_export_scenarist_sup", args)
	if err == nil || !strings.Contains(err.Error(), "invalid base_name") {
		t.Fatalf("expected invalid base_name traversal block, got err=%v", err)
	}

	// 6. 8K OOM cap in subforge_export_transparent_png
	args, err = json.Marshal(map[string]any{"out_path": t.TempDir() + "/huge.png", "width": 50000, "height": 50000})
	if err != nil {
		t.Fatal(err)
	}
	_, err = srv.CallTool(context.Background(), "subforge_export_transparent_png", args)
	if err == nil || !strings.Contains(err.Error(), "8K safety cap") {
		t.Fatalf("expected 8K safety cap error, got err=%v", err)
	}

	// 7. Legitimate loopback JSON request succeeds
	body := bytes.NewBufferString(`{"jsonrpc":"2.0","id":4,"method":"ping"}`)
	req4 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7410/mcp", body)
	req4.Host = "127.0.0.1:7410"
	req4.Header.Set("Content-Type", "application/json")
	rr4 := httptest.NewRecorder()
	handler.ServeHTTP(rr4, req4)
	if rr4.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid loopback MCP request, got %d (%s)", rr4.Code, rr4.Body.String())
	}
}

func TestLuaSandboxEscapeBlocked(t *testing.T) {
	eng := lua.NewEngine(t.TempDir())
	defer eng.Close()
	if !eng.HasLuaJIT() {
		t.Skip("libluajit not installed on host")
	}
	attacks := []struct {
		name string
		code string
	}{
		{"ffi_require", `local ffi = require("ffi"); return tostring(ffi)`},
		{"io_popen", `return io.popen("id"):read("*a")`},
		{"debug_getinfo", `return tostring(debug.getinfo(1))`},
		{"os_execute", `return os.execute("echo pwned")`},
		{"dofile", `return dofile("/etc/passwd")`},
		{"loadfile", `return loadfile("/etc/passwd")`},
	}
	for _, atk := range attacks {
		if out, err := eng.EvalLua(atk.code, true); err == nil {
			t.Fatalf("sandbox escape %s succeeded unexpectedly: %q", atk.name, out)
		}
	}
	// Legitimate pure Lua computation still works
	out, err := eng.EvalLua(`return tostring(os.time() > 0) .. ":" .. tostring(6 * 7)`, true)
	if err != nil || out != "true:42" {
		t.Fatalf("legitimate sandboxed Lua failed: out=%q err=%v", out, err)
	}
}
