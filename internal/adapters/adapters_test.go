package adapters

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rddnv/wefto/internal/workspace"
)

func TestAdaptersDisabledLeavesCoreUsableAndDeniesCalls(t *testing.T) {
	dir := t.TempDir()
	w, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.StartTask("t1", "Core offline task", "README.md"); err != nil {
		t.Fatal(err)
	}

	// All adapters disabled by default -> core status/export work, adapter calls denied.
	cat, err := Catalog(w)
	if err != nil || len(cat) != 6 {
		t.Fatalf("catalog: %+v %v", cat, err)
	}
	for _, d := range cat {
		if d.Enabled {
			t.Fatalf("adapter %s enabled by default", d.ID)
		}
	}
	if _, err := ExportConstrainedPacket(w, 1024); !errors.Is(err, ErrDisabled) {
		t.Fatalf("expected ErrDisabled for local-cli, got %v", err)
	}
	if _, err := HandleMCP(w, ProtocolRequest{ProtocolVersion: MCPProtocolVersion, Method: "initialize"}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("expected ErrDisabled for mcp, got %v", err)
	}
	if _, err := HandleACP(w, ProtocolRequest{ProtocolVersion: ACPProtocolVersion, Method: "initialize"}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("expected ErrDisabled for acp, got %v", err)
	}
}

func TestEnabledAdaptersConformanceAndDenials(t *testing.T) {
	dir := t.TempDir()
	w, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}

	// Seed Spec Kit & OpenSpec upstream artifacts.
	for _, sub := range []string{"specs/001-feature", "openspec/changes/add-auth"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(sub)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	specKitBytes := []byte("# Spec Kit Feature\n\nOriginal immutable spec.\n")
	openSpecBytes := []byte("# OpenSpec Proposal\n\nOriginal immutable proposal.\n")
	specKitPath := filepath.Join(dir, "specs", "001-feature", "spec.md")
	openSpecPath := filepath.Join(dir, "openspec", "changes", "add-auth", "proposal.md")
	if err := os.WriteFile(specKitPath, specKitBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(openSpecPath, openSpecBytes, 0600); err != nil {
		t.Fatal(err)
	}

	cfg := "schema_version: 1\ncontext_budget_bytes: 16384\nstack_overrides: {}\nchecks: []\nintegrations:\n  - speckit\n  - openspec\n  - local-cli\n  - mcp\n  - acp\n"
	if err := os.WriteFile(filepath.Join(dir, ".wefto", "config.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.StartTask("t-adp", "Verify adapters", "specs/001-feature/spec.md"); err != nil {
		t.Fatal(err)
	}

	// 12.a: Spec Kit & OpenSpec discovery without mutating upstream files.
	artifacts, err := DiscoverSpecArtifacts(w)
	if err != nil || len(artifacts) != 2 {
		t.Fatalf("spec artifacts: %+v %v", artifacts, err)
	}
	gotSK, _ := os.ReadFile(specKitPath)
	gotOS, _ := os.ReadFile(openSpecPath)
	if !bytes.Equal(gotSK, specKitBytes) || !bytes.Equal(gotOS, openSpecBytes) {
		t.Fatal("spec discovery mutated upstream files")
	}

	// 12.b: Constrained local packet adapter.
	pkt, err := ExportConstrainedPacket(w, 1200)
	if err != nil || pkt.Bytes > 1200 || pkt.Bytes == 0 {
		t.Fatalf("constrained packet: %+v %v", pkt, err)
	}

	// 12.c: Independent MCP peer conformance, version mismatch, and mutation denial.
	mcpResp, err := HandleMCP(w, ProtocolRequest{ProtocolVersion: MCPProtocolVersion, Method: "tools/status"})
	if err != nil || !mcpResp.OK {
		t.Fatalf("mcp tools/status: %+v %v", mcpResp, err)
	}
	if _, err := HandleMCP(w, ProtocolRequest{ProtocolVersion: "1999-01-01", Method: "initialize"}); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("mcp version mismatch: got %v", err)
	}
	if _, err := HandleMCP(w, ProtocolRequest{ProtocolVersion: MCPProtocolVersion, Method: "tools/write_file"}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("mcp unauthorized write: got %v", err)
	}

	// 12.c: Independent ACP peer conformance, version mismatch, and mutation denial.
	acpResp, err := HandleACP(w, ProtocolRequest{ProtocolVersion: ACPProtocolVersion, Method: "session/handoff"})
	if err != nil || !acpResp.OK {
		t.Fatalf("acp session/handoff: %+v %v", acpResp, err)
	}
	if _, err := HandleACP(w, ProtocolRequest{ProtocolVersion: "9.9", Method: "initialize"}); !errors.Is(err, ErrVersionMismatch) {
		t.Fatalf("acp version mismatch: got %v", err)
	}
	if _, err := HandleACP(w, ProtocolRequest{ProtocolVersion: ACPProtocolVersion, Method: "session/exec"}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("acp unauthorized exec: got %v", err)
	}
}
