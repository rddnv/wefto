package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func testProtocolStdioCLI(t *testing.T, bin string) {
	execCmd := func(dir, stdinData string, args ...string) (string, string, int) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(stdinData)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if err == nil {
			return stdout.String(), stderr.String(), 0
		}
		var failure *exec.ExitError
		if !errors.As(err, &failure) {
			t.Fatal(err)
		}
		return stdout.String(), stderr.String(), failure.ExitCode()
	}

	root := t.TempDir()
	if _, _, exit := execCmd(root, "", "--json", "init"); exit != 0 {
		t.Fatalf("init exit=%d", exit)
	}
	if err := os.WriteFile(filepath.Join(root, "spec.md"), []byte("# Spec\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, exit := execCmd(root, "", "--json", "task", "start", "--id", "t-proto", "--objective", "Wire stdio", "--acceptance", "spec.md"); exit != 0 {
		t.Fatalf("task start exit=%d", exit)
	}

	// 1. Both mcp and acp disabled by default -> exit 4 while offline CLI still works!
	if _, _, exit := execCmd(root, "", "mcp", "serve"); exit != 4 {
		t.Fatalf("disabled mcp serve exit=%d, want 4", exit)
	}
	if _, _, exit := execCmd(root, "", "acp", "serve"); exit != 4 {
		t.Fatalf("disabled acp serve exit=%d, want 4", exit)
	}
	if _, _, exit := execCmd(root, "", "--json", "status"); exit != 0 {
		t.Fatalf("offline status should succeed with adapters disabled, got %d", exit)
	}

	// Enable mcp and acp, record state.json bytes before sessions to prove zero mutation.
	cfg := "schema_version: 1\ncontext_budget_bytes: 16384\nstack_overrides: {}\nchecks: []\nintegrations:\n  - mcp\n  - acp\n"
	if err := os.WriteFile(filepath.Join(root, ".wefto", "config.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	beforeState, err := os.ReadFile(filepath.Join(root, ".wefto", "state.json"))
	if err != nil {
		t.Fatal(err)
	}

	// 2. Drive compiled `wefto mcp serve` subprocess over real pipes.
	mcpSession := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"wefto_context_export","arguments":{"budget_bytes":4096}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"wefto_mutate","arguments":{}}}`,
	}, "\n") + "\n"
	stdout, stderr, exit := execCmd(root, mcpSession, "mcp", "serve")
	if exit != 0 || stderr != "" {
		t.Fatalf("mcp serve subprocess failed: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	mcpLines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(mcpLines) != 4 || !strings.Contains(mcpLines[0], `"2025-03-26"`) || !strings.Contains(mcpLines[1], "Wefto continuity handoff") ||
		!strings.Contains(mcpLines[2], `"wefto://state"`) || !strings.Contains(mcpLines[3], `-32003`) {
		t.Fatalf("unexpected mcp serve transcript:\n%s", stdout)
	}
	for _, line := range mcpLines {
		var check map[string]any
		if err := json.Unmarshal([]byte(line), &check); err != nil || check["jsonrpc"] != "2.0" {
			t.Fatalf("non-JSON-RPC line from mcp serve: %q", line)
		}
	}

	// 3. Drive compiled `wefto acp serve` subprocess over real pipes.
	acpSession := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"0.1"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"session/status"}`,
		`{"jsonrpc":"2.0","id":3,"method":"session/handoff"}`,
		`{"jsonrpc":"2.0","id":4,"method":"session/write"}`,
	}, "\n") + "\n"
	stdout, stderr, exit = execCmd(root, acpSession, "acp", "serve")
	if exit != 0 || stderr != "" {
		t.Fatalf("acp serve subprocess failed: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	acpLines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(acpLines) != 4 || !strings.Contains(acpLines[0], `"wefto-acp"`) || !strings.Contains(acpLines[1], `"t-proto"`) ||
		!strings.Contains(acpLines[2], "Wefto continuity handoff") || !strings.Contains(acpLines[3], `-32003`) {
		t.Fatalf("unexpected acp serve transcript:\n%s", stdout)
	}

	// Prove zero workspace mutation occurred across both stdio sessions.
	afterState, err := os.ReadFile(filepath.Join(root, ".wefto", "state.json"))
	if err != nil || !bytes.Equal(beforeState, afterState) {
		t.Fatalf("read-only MCP/ACP sessions mutated state.json")
	}
}
