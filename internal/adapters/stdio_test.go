package adapters

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rddnv/wefto/internal/workspace"
)

func TestServeMCPAndACPStdioProtocol(t *testing.T) {
	dir := t.TempDir()
	w, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte("# Spec\nAPI_KEY=SYNTHETIC_MCP_SECRET_55\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("TOKEN=SECRET_ENV_VALUE\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.StartTask("t-rpc", "Test stdio RPC", "spec.md"); err != nil {
		t.Fatal(err)
	}

	// Disabled by default -> fail closed immediately.
	if err := ServeMCP(w, strings.NewReader(""), ioDiscard(), ioDiscard(), "test"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled MCP should fail closed: %v", err)
	}
	if err := ServeACP(w, strings.NewReader(""), ioDiscard(), ioDiscard(), "test"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled ACP should fail closed: %v", err)
	}

	// Enable both mcp and acp in .wefto/config.yaml.
	cfg := "schema_version: 1\ncontext_budget_bytes: 16384\nstack_overrides: {}\nchecks: []\nintegrations:\n  - mcp\n  - acp\n"
	if err := os.WriteFile(filepath.Join(dir, ".wefto", "config.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}

	oversized := `{"jsonrpc":"2.0","id":99,"method":"ping","params":{"pad":"` + strings.Repeat("x", maxRPCFrameBytes+128) + `"}}`
	mcpInput := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"wefto_status","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"wefto_task_finish","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"wefto://file/spec.md"}}`,
		`{"jsonrpc":"2.0","id":7,"method":"resources/read","params":{"uri":"wefto://file/.env"}}`,
		`{"jsonrpc":"2.0","id":8,"method":"resources/read","params":{"uri":"wefto://file/../outside.txt"}}`,
		`not valid json`,
		oversized,
	}, "\n") + "\n"

	var mcpOut, mcpErr bytes.Buffer
	if err := ServeMCP(w, strings.NewReader(mcpInput), &mcpOut, &mcpErr, "v0.1.0-test"); err != nil {
		t.Fatalf("ServeMCP failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(mcpOut.String()), "\n")
	// 11 input lines minus 1 notification = 10 JSON-RPC responses.
	if len(lines) != 10 {
		t.Fatalf("expected 10 MCP responses, got %d:\n%s", len(lines), mcpOut.String())
	}
	decodeResp := func(line string) jsonRPCResponse {
		t.Helper()
		var r jsonRPCResponse
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("invalid JSON-RPC response %q: %v", line, err)
		}
		return r
	}
	if r := decodeResp(lines[0]); r.Error != nil || !strings.Contains(lines[0], MCPProtocolVersion) {
		t.Fatalf("MCP initialize failed: %s", lines[0])
	}
	if r := decodeResp(lines[1]); r.Error == nil || r.Error.Code != rpcErrInvalidParams {
		t.Fatalf("MCP version mismatch should fail with -32602: %s", lines[1])
	}
	if r := decodeResp(lines[2]); r.Error != nil || !strings.Contains(lines[2], "wefto_context_export") {
		t.Fatalf("MCP tools/list failed: %s", lines[2])
	}
	if r := decodeResp(lines[3]); r.Error != nil || !strings.Contains(lines[3], `"active_task":"t-rpc"`) {
		t.Fatalf("MCP wefto_status failed: %s", lines[3])
	}
	if r := decodeResp(lines[4]); r.Error == nil || r.Error.Code != rpcErrPermission {
		t.Fatalf("MCP mutating tool should fail with -32003: %s", lines[4])
	}
	if r := decodeResp(lines[5]); r.Error != nil || strings.Contains(lines[5], "SYNTHETIC_MCP_SECRET_55") || !strings.Contains(lines[5], "[REDACTED]") {
		t.Fatalf("MCP resources/read did not redact secret: %s", lines[5])
	}
	if r := decodeResp(lines[6]); r.Error == nil || r.Error.Code != rpcErrPermission {
		t.Fatalf("MCP sensitive .env read should fail with -32003: %s", lines[6])
	}
	if r := decodeResp(lines[7]); r.Error == nil || r.Error.Code != rpcErrPermission {
		t.Fatalf("MCP traversal read should fail with -32003: %s", lines[7])
	}
	if r := decodeResp(lines[8]); r.Error == nil || r.Error.Code != rpcErrParse {
		t.Fatalf("MCP malformed JSON should fail with -32700: %s", lines[8])
	}
	if r := decodeResp(lines[9]); r.Error == nil || r.Error.Code != rpcErrInvalidRequest {
		t.Fatalf("MCP oversized frame should fail with -32600: %s", lines[9])
	}

	// Independent ACP session.
	acpInput := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"0.1"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"session/status"}`,
		`{"jsonrpc":"2.0","id":3,"method":"session/handoff"}`,
		`{"jsonrpc":"2.0","id":4,"method":"session/context","params":{"budget_bytes":4096}}`,
		`{"jsonrpc":"2.0","id":5,"method":"session/skills"}`,
		`{"jsonrpc":"2.0","id":6,"method":"session/exec","params":{"cmd":"id"}}`,
	}, "\n") + "\n"
	var acpOut, acpErr bytes.Buffer
	if err := ServeACP(w, strings.NewReader(acpInput), &acpOut, &acpErr, "v0.1.0-test"); err != nil {
		t.Fatalf("ServeACP failed: %v", err)
	}
	acpLines := strings.Split(strings.TrimSpace(acpOut.String()), "\n")
	if len(acpLines) != 6 {
		t.Fatalf("expected 6 ACP responses, got %d:\n%s", len(acpLines), acpOut.String())
	}
	if r := decodeResp(acpLines[0]); r.Error != nil || !strings.Contains(acpLines[0], `"wefto-acp"`) {
		t.Fatalf("ACP initialize failed: %s", acpLines[0])
	}
	if r := decodeResp(acpLines[2]); r.Error != nil || !strings.Contains(acpLines[2], "Wefto continuity handoff") {
		t.Fatalf("ACP session/handoff failed: %s", acpLines[2])
	}
	if r := decodeResp(acpLines[5]); r.Error == nil || r.Error.Code != rpcErrPermission {
		t.Fatalf("ACP mutating exec should fail with -32003: %s", acpLines[5])
	}
}

func ioDiscard() *bytes.Buffer { return &bytes.Buffer{} }
