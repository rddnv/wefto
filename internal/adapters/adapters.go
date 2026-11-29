// Package adapters provides opt-in integration boundaries that translate
// external specs and protocol requests into core workspace operations without
// bypassing workspace contracts or expanding default authority.
package adapters

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const (
	MCPProtocolVersion = "2025-03-26"
	ACPProtocolVersion = "0.1"
)

var (
	ErrDisabled        = errors.New("adapter is not enabled in workspace configuration")
	ErrVersionMismatch = errors.New("unsupported protocol version")
	ErrUnauthorized    = errors.New("capability requires explicit user authorization")
)

type Descriptor struct {
	ID              string   `json:"id"`
	Role            string   `json:"role"`
	ProtocolVersion string   `json:"protocol_version"`
	Enabled         bool     `json:"enabled"`
	Available       bool     `json:"available"`
	Capabilities    []string `json:"capabilities"`
	Permissions     []string `json:"permissions"`
	Limitations     []string `json:"limitations"`
}

type SpecArtifact struct {
	Adapter string `json:"adapter"` // "speckit" or "openspec"
	Path    string `json:"path"`
	Kind    string `json:"kind"`
}

// Catalog returns descriptors for all optional adapters, reflecting which IDs
// are opted in through .wefto/config.yaml integrations.
func Catalog(w *workspace.Workspace) ([]Descriptor, error) {
	records, err := w.ReadRecords()
	if err != nil {
		return nil, err
	}
	enabled := func(id string) bool { return slices.Contains(records.Config.Integrations, id) }
	specArtifacts, _ := DiscoverSpecArtifacts(w)
	hasSpecKit := slices.ContainsFunc(specArtifacts, func(a SpecArtifact) bool { return a.Adapter == "speckit" })
	hasOpenSpec := slices.ContainsFunc(specArtifacts, func(a SpecArtifact) bool { return a.Adapter == "openspec" })

	return []Descriptor{
		{
			ID:              "speckit",
			Role:            "spec-discovery",
			ProtocolVersion: "file-v1",
			Enabled:         enabled("speckit"),
			Available:       hasSpecKit,
			Capabilities:    []string{"read_spec_references"},
			Permissions:     []string{"read_only_workspace"},
			Limitations:     []string{"Read-only discovery; upstream Spec Kit files are never mutated."},
		},
		{
			ID:              "openspec",
			Role:            "spec-discovery",
			ProtocolVersion: "file-v1",
			Enabled:         enabled("openspec"),
			Available:       hasOpenSpec,
			Capabilities:    []string{"read_spec_references"},
			Permissions:     []string{"read_only_workspace"},
			Limitations:     []string{"Read-only discovery; upstream OpenSpec files are never mutated."},
		},
		{
			ID:              "local-cli",
			Role:            "agent-exchange",
			ProtocolVersion: "cli-v1",
			Enabled:         enabled("local-cli"),
			Available:       true,
			Capabilities:    []string{"constrained_context_packet"},
			Permissions:     []string{"read_only_stdout"},
			Limitations:     []string{"Manual/CLI transfer only; no automatic network or agent execution."},
		},
		{
			ID:              "mcp",
			Role:            "protocol-server",
			ProtocolVersion: MCPProtocolVersion,
			Enabled:         enabled("mcp"),
			Available:       true,
			Capabilities:    []string{"resources/read", "tools/status", "tools/context_export"},
			Permissions:     []string{"read_only_by_default"},
			Limitations:     []string{"Mutations and external execution are disabled by default."},
		},
		{
			ID:              "acp",
			Role:            "editor-session",
			ProtocolVersion: ACPProtocolVersion,
			Enabled:         enabled("acp"),
			Available:       true,
			Capabilities:    []string{"session/status", "session/handoff"},
			Permissions:     []string{"read_only_by_default"},
			Limitations:     []string{"Independent from MCP; write and exec capabilities disabled by default."},
		},
		{
			ID:              "github-actions",
			Role:            "ci-runner",
			ProtocolVersion: "cli-v1",
			Enabled:         enabled("github-actions"),
			Available:       fileExists(filepath.Join(w.Path(), ".github", "workflows")),
			Capabilities:    []string{"cli_invocation"},
			Permissions:     []string{"explicit_allow_run_required"},
			Limitations:     []string{"Uses ordinary CLI exit/JSON contracts; no automatic push or deployment."},
		},
	}, nil
}

// DiscoverSpecArtifacts passively locates Spec Kit (specs/, .specify/) and
// OpenSpec (openspec/) Markdown artifacts without modifying upstream files.
func DiscoverSpecArtifacts(w *workspace.Workspace) ([]SpecArtifact, error) {
	records, err := w.ReadRecords()
	if err != nil {
		return nil, err
	}
	allowSpecKit := slices.Contains(records.Config.Integrations, "speckit")
	allowOpenSpec := slices.Contains(records.Config.Integrations, "openspec")

	out := []SpecArtifact{}
	scan := func(adapter, rootRel string) {
		rootAbs := filepath.Join(w.Path(), filepath.FromSlash(rootRel))
		info, err := os.Lstat(rootAbs)
		if err != nil || !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
			return
		}
		_ = filepath.WalkDir(rootAbs, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				return nil
			}
			rel, err := filepath.Rel(w.Path(), p)
			if err != nil {
				return nil
			}
			slash := filepath.ToSlash(rel)
			if _, err := w.Inspect(slash); err != nil {
				return nil
			}
			kind := "document"
			lower := strings.ToLower(d.Name())
			switch {
			case strings.Contains(lower, "spec"):
				kind = "spec"
			case strings.Contains(lower, "plan"):
				kind = "plan"
			case strings.Contains(lower, "task"):
				kind = "tasks"
			case strings.Contains(lower, "proposal"):
				kind = "proposal"
			}
			out = append(out, SpecArtifact{Adapter: adapter, Path: slash, Kind: kind})
			return nil
		})
	}
	if allowSpecKit {
		scan("speckit", "specs")
		scan("speckit", ".specify")
	}
	if allowOpenSpec {
		scan("openspec", "openspec")
	}
	slices.SortFunc(out, func(a, b SpecArtifact) int {
		if a.Adapter != b.Adapter {
			return strings.Compare(a.Adapter, b.Adapter)
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out, nil
}

// ExportConstrainedPacket builds a bounded context packet through the local-cli
// adapter for constrained local models or browser chats.
func ExportConstrainedPacket(w *workspace.Workspace, budgetBytes int) (workspace.ContextExportResult, error) {
	records, err := w.ReadRecords()
	if err != nil {
		return workspace.ContextExportResult{}, err
	}
	if !slices.Contains(records.Config.Integrations, "local-cli") {
		return workspace.ContextExportResult{}, ErrDisabled
	}
	return w.ExportContext(&budgetBytes)
}

// ProtocolRequest / ProtocolResponse model pinned JSON-RPC style exchanges for
// independent MCP and ACP peers.
type ProtocolRequest struct {
	ProtocolVersion string         `json:"protocol_version"`
	Method          string         `json:"method"`
	Params          map[string]any `json:"params,omitempty"`
}

type ProtocolResponse struct {
	ProtocolVersion string         `json:"protocol_version"`
	OK              bool           `json:"ok"`
	Result          map[string]any `json:"result,omitempty"`
	Error           string         `json:"error,omitempty"`
}

// HandleMCP processes one pinned MCP request strictly through read-only core
// workspace operations. Disabled adapters, mismatched protocol versions, and
// unauthorized mutation methods fail closed.
func HandleMCP(w *workspace.Workspace, req ProtocolRequest) (ProtocolResponse, error) {
	records, err := w.ReadRecords()
	if err != nil {
		return ProtocolResponse{ProtocolVersion: MCPProtocolVersion, Error: err.Error()}, err
	}
	if !slices.Contains(records.Config.Integrations, "mcp") {
		return ProtocolResponse{ProtocolVersion: MCPProtocolVersion, Error: ErrDisabled.Error()}, ErrDisabled
	}
	if req.ProtocolVersion != MCPProtocolVersion {
		return ProtocolResponse{ProtocolVersion: MCPProtocolVersion, Error: ErrVersionMismatch.Error()}, ErrVersionMismatch
	}
	switch req.Method {
	case "initialize":
		return ProtocolResponse{
			ProtocolVersion: MCPProtocolVersion,
			OK:              true,
			Result: map[string]any{
				"server":       "wefto-mcp",
				"capabilities": []string{"resources/read", "tools/status", "tools/context_export"},
				"permissions":  []string{"read_only"},
			},
		}, nil
	case "tools/status":
		st, err := w.Status()
		if err != nil {
			return ProtocolResponse{ProtocolVersion: MCPProtocolVersion, Error: err.Error()}, err
		}
		return ProtocolResponse{ProtocolVersion: MCPProtocolVersion, OK: true, Result: map[string]any{"status": st}}, nil
	case "tools/context_export":
		var override *int
		if raw, ok := req.Params["budget_bytes"]; ok {
			if n, ok := asInt(raw); ok {
				override = &n
			}
		}
		exp, err := w.ExportContext(override)
		if err != nil {
			return ProtocolResponse{ProtocolVersion: MCPProtocolVersion, Error: err.Error()}, err
		}
		return ProtocolResponse{ProtocolVersion: MCPProtocolVersion, OK: true, Result: map[string]any{"export": exp}}, nil
	default:
		return ProtocolResponse{ProtocolVersion: MCPProtocolVersion, Error: ErrUnauthorized.Error()}, ErrUnauthorized
	}
}

// HandleACP processes one pinned ACP editor-session request independently of
// MCP, exposing read-only session status and handoff while denying mutations.
func HandleACP(w *workspace.Workspace, req ProtocolRequest) (ProtocolResponse, error) {
	records, err := w.ReadRecords()
	if err != nil {
		return ProtocolResponse{ProtocolVersion: ACPProtocolVersion, Error: err.Error()}, err
	}
	if !slices.Contains(records.Config.Integrations, "acp") {
		return ProtocolResponse{ProtocolVersion: ACPProtocolVersion, Error: ErrDisabled.Error()}, ErrDisabled
	}
	if req.ProtocolVersion != ACPProtocolVersion {
		return ProtocolResponse{ProtocolVersion: ACPProtocolVersion, Error: ErrVersionMismatch.Error()}, ErrVersionMismatch
	}
	switch req.Method {
	case "initialize":
		return ProtocolResponse{
			ProtocolVersion: ACPProtocolVersion,
			OK:              true,
			Result: map[string]any{
				"agent":        "wefto-acp",
				"capabilities": []string{"session/status", "session/handoff"},
				"permissions":  []string{"read_only"},
			},
		}, nil
	case "session/status":
		st, err := w.Status()
		if err != nil {
			return ProtocolResponse{ProtocolVersion: ACPProtocolVersion, Error: err.Error()}, err
		}
		return ProtocolResponse{ProtocolVersion: ACPProtocolVersion, OK: true, Result: map[string]any{"status": st}}, nil
	case "session/handoff":
		res, err := w.Resume()
		if err != nil {
			return ProtocolResponse{ProtocolVersion: ACPProtocolVersion, Error: err.Error()}, err
		}
		return ProtocolResponse{ProtocolVersion: ACPProtocolVersion, OK: true, Result: map[string]any{"resume": res}}, nil
	default:
		return ProtocolResponse{ProtocolVersion: ACPProtocolVersion, Error: ErrUnauthorized.Error()}, ErrUnauthorized
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		return int(n), float64(int(n)) == n
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	default:
		return 0, false
	}
}

func FormatCatalog(descs []Descriptor) string {
	var b strings.Builder
	for _, d := range descs {
		fmt.Fprintf(&b, "Adapter %s (%s, %s): enabled=%t available=%t permissions=%s\n",
			d.ID, d.Role, d.ProtocolVersion, d.Enabled, d.Available, strings.Join(d.Permissions, ","))
	}
	return b.String()
}
